package seoteam

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Start 阻塞至本次运行落账；UI 可放入 goroutine，取消传入 ctx 即停止后续步骤。
// 入账后即便部分完成、取消或失败仍返回运行 ID 和错误；此 ID 可用于离线回放。
func (s *Store) Start(ctx context.Context, req Request, runner Runner) (string, error) {
	r, err := s.StartTracked(ctx, req, runner, nil)
	return r.ID, err
}

// StartTracked 与 Start 同样阻塞，另在运行头已提交且尚未调用模型时通知真实 ID。
// started 可为 nil；非空时在无锁状态下同步调用一次，宜立即返回。
func (s *Store) StartTracked(ctx context.Context, req Request, runner Runner, started func(string)) (Run, error) {
	req.Evidence = slices.Clone(req.Evidence)
	single, budget, err := checkRequest(req)
	if err != nil {
		return Run{}, err
	}
	if runner == nil {
		return Run{}, errors.New("未提供已授权的模型适配器")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	r := Run{ID: "run-" + rand.Text(), Scope: req.Scope, Template: req.Template, Question: req.Question,
		Engine: EngineNative, StartedAt: time.Now(), MaxCalls: budget}
	if single {
		r.Engine = EngineSingle
	}
	if err := s.begin(ctx, r, req.Evidence); err != nil {
		return Run{}, err
	}
	if started != nil {
		started(r.ID)
	}

	roles := []assignment{{"search", req.Analyst, "S", "search"}, {"technical", req.Technical, "T", "technical"}}
	for i, custom := range req.Custom {
		roles = append(roles, assignment{custom.Name, custom.Profile, fmt.Sprintf("C%d-", i+1), fmt.Sprintf("custom-%d", i+1)})
	}
	if single {
		roles = []assignment{{"single", req.Analyst, "S", "single"}}
	}
	calls := make([]outcome, len(roles))
	var wg sync.WaitGroup
	for i, a := range roles {
		input := roleEvidence(a.role, req.Evidence)
		if len(input) == 0 {
			calls[i] = skipped(a.role, "没有该角色获准使用的证据，未调用")
			continue
		}
		wg.Go(func() { calls[i] = s.call(ctx, runner, r.ID, req, a, input, nil) })
	}
	wg.Wait()

	var candidates []candidate
	sources := make(map[string]string)
	for _, c := range calls {
		for _, f := range c.candidates {
			candidates = append(candidates, f)
			sources[f.ID] = c.event.Role
		}
	}
	approved := make(map[string]string)
	if single {
		for _, c := range candidates {
			approved[c.ID] = "accept"
		}
	} else {
		reviewer := skipped("review", "无可复核候选，未调用")
		if len(candidates) != 0 {
			needed := make(map[string]bool)
			for _, c := range candidates {
				for _, id := range c.Refs {
					needed[id] = true
				}
			}
			var input []brief
			for _, b := range roleEvidence("review", req.Evidence) {
				if needed[b.ID] {
					input = append(input, b)
				}
			}
			reviewer = s.call(ctx, runner, r.ID, req, assignment{"review", req.Reviewer, "R", "review"}, input, candidates)
		}
		calls = append(calls, reviewer)
		for _, v := range reviewer.verdicts {
			approved[v.ID] = v.Decision
		}
	}
	evidence := make(map[string]Evidence)
	for _, e := range req.Evidence {
		evidence[e.ID] = e
	}
	var findings []Finding
	unresolved := false
	for _, c := range candidates {
		decision := approved[c.ID]
		if decision != "accept" {
			unresolved = true
		}
		if decision == "reject" {
			continue
		}
		findings = append(findings, materialize(c, sources[c.ID], evidence, decision == "accept"))
	}
	for _, c := range calls {
		if c.event.Kind == "call" {
			r.CallCount++
		}
	}
	r.Engine = actualEngine(single, calls)
	r.Status, err = terminal(ctx, calls, unresolved)
	r.Report = report(r, single, calls, findings, unresolved)
	ended := time.Now()
	r.EndedAt = &ended
	// 调用方取消后仍须用独立的短时上下文完成事务，不启动任何新的外部操作。
	writeCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	if saveErr := s.finish(writeCtx, r, statusLabel[r.Status], findings); saveErr != nil {
		return Run{ID: r.ID, Scope: r.Scope}, fmt.Errorf("运行结束未能写入 SQLite: %w", saveErr)
	}
	return r, err
}

type assignment struct {
	role, profile, prefix, id string
}
type outcome struct {
	event      Event
	candidates []candidate
	verdicts   []verdict
}

func clipToolOutput(text string) string {
	const max = 4000
	if len(text) <= max {
		return text
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

func skipped(role, reason string) outcome {
	return outcome{event: Event{Role: role, Status: "skipped", Summary: reason}}
}

var roleLabel = map[string]string{"search": "搜索表现分析员", "technical": "技术证据分析员", "review": "独立上下文复核员", "single": "原生单模型分析"}
var statusLabel = map[string]string{"completed": "已完成", "partial": "部分完成", "failed": "失败", "canceled": "已取消", "timeout": "超时", "skipped": "跳过"}

func (s *Store) call(ctx context.Context, runner Runner, runID string, req Request, a assignment, input []brief, candidates []candidate) outcome {
	if ctx.Err() != nil {
		return skipped(a.role, "已取消或超时，未发起调用")
	}
	system := RoleSystemPrompt(a.role, req.RolePrompts[a.role])
	e := Event{ID: a.id, ParentID: "workflow", Kind: "call", Role: a.role, Profile: a.profile,
		System: system, User: message(req, input, candidates), StartedAt: time.Now()}
	if err := s.transaction(ctx, func(tx *sql.Tx) error { return insertEvent(tx, runID, e) }); err != nil {
		return outcome{event: Event{Role: a.role, Status: "failed", Summary: "未能记账，未发起调用"}}
	}
	var reply Reply
	var callErr error
	if withOptions, ok := runner.(RunnerWithOptions); ok {
		reply, callErr = withOptions.ChatWithOptions(ctx, a.profile, e.System, e.User, CallOptions{Role: a.role})
	} else {
		reply, callErr = runner.Chat(ctx, a.profile, e.System, e.User)
	}
	ended := time.Now()
	e.EndedAt, e.DurationMS = &ended, ended.Sub(e.StartedAt).Milliseconds()
	for i, log := range reply.Tools {
		status, summary := "completed", "工具 "+log.Name
		if log.Error != "" {
			status, summary = "failed", "工具 "+log.Name+" 失败"
		}
		toolEvent := Event{
			ID: fmt.Sprintf("%s-t%d", a.id, i+1), ParentID: a.id, Kind: "tool", Role: a.role,
			Profile: a.profile, Status: status, Summary: summary,
			Output:    clipToolOutput("参数：" + log.Args + "\n结果：" + log.Result),
			StartedAt: e.StartedAt, EndedAt: &ended,
		}
		_ = s.transaction(ctx, func(tx *sql.Tx) error {
			if err := insertEvent(tx, runID, toolEvent); err != nil {
				return err
			}
			return endEvent(tx, runID, toolEvent)
		})
	}
	if modelName.MatchString(reply.Model) && !strings.Contains(reply.Model, "://") && !sensitive.MatchString(reply.Model) {
		e.Model = reply.Model
	}
	e.InputTokens, e.OutputTokens = usage(reply.InputTokens), usage(reply.OutputTokens)
	var out outcome
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(callErr, context.DeadlineExceeded):
		e.Status, e.Summary = "timeout", "模型调用超时；未重试"
	case errors.Is(ctx.Err(), context.Canceled) || errors.Is(callErr, context.Canceled):
		e.Status, e.Summary = "canceled", "模型调用已取消；未重试"
	case callErr != nil:
		// 适配器错误可能含响应体、地址、密钥；不持久化也不返还原文。
		e.Status, e.Summary = "failed", "模型调用失败；未重试或改用其他配置"
	default:
		var err error
		var checked any
		if a.role == "review" {
			out.verdicts, err = review(reply.Text, candidates)
			checked = out.verdicts
		} else {
			out.candidates, err = analyze(reply.Text, a.role, a.prefix, input)
			checked = out.candidates
		}
		if err != nil {
			e.Status, e.Summary = "failed", err.Error() // 仅使用本地协议校验的固定错误。
		} else {
			b, _ := json.Marshal(checked)
			e.Status, e.Summary, e.Output = "completed", "已校验结构化输出", string(b)
		}
	}
	writeCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	if err := s.transaction(writeCtx, func(tx *sql.Tx) error { return endEvent(tx, runID, e) }); err != nil {
		e.Status, e.Summary = "failed", "未能记录调用结束；未采信输出"
		out = outcome{}
	}
	out.event = e
	return out
}

func usage(v *int) *int {
	if v == nil || *v < 0 {
		return nil
	}
	n := *v
	return &n
}

// actualEngine 只凭适配器实际返回的模型标识验证多模型；不同配置 ID 不等于不同模型。
func actualEngine(single bool, calls []outcome) string {
	if single {
		return EngineSingle
	}
	known := make(map[string]bool)
	unknown := false
	for _, c := range calls {
		if c.event.Kind != "call" {
			continue
		}
		if c.event.Model == "" {
			unknown = true
		} else {
			known[c.event.Model] = true
		}
	}
	if len(known) > 1 {
		return EngineTeam
	}
	if len(known) == 1 && !unknown {
		return EngineSingle
	}
	return EngineNative
}

func terminal(ctx context.Context, calls []outcome, unresolved bool) (string, error) {
	success, failed, expired, canceled := 0, 0, 0, 0
	for _, c := range calls {
		switch c.event.Status {
		case "completed":
			success++
		case "failed":
			failed++
		case "timeout":
			expired++
		case "canceled":
			canceled++
		}
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || success == 0 && expired > 0 && failed+canceled == 0:
		return "timeout", context.DeadlineExceeded
	case errors.Is(ctx.Err(), context.Canceled) || success == 0 && canceled > 0 && failed+expired == 0:
		return "canceled", context.Canceled
	case success == 0 && failed+expired+canceled > 0:
		return "failed", errors.New("分析失败；见本次事件记录")
	case success < len(calls) || unresolved:
		return "partial", errors.New("分析部分完成；请查看缺失、失败或复核冲突说明")
	default:
		return "completed", nil
	}
}

func report(r Run, single bool, calls []outcome, fs []Finding, unresolved bool) string {
	var b strings.Builder
	mode := "原生多配置（模型身份未核实）"
	switch r.Engine {
	case EngineTeam:
		mode = "原生多模型（调用元数据已核对）"
	case EngineSingle:
		mode = "原生单模型"
	}
	fmt.Fprintf(&b, "%s · %s\n", mode, statusLabel[r.Status])
	if single {
		b.WriteString("仅单配置分析，没有独立复核。\n")
	} else if r.Engine == EngineSingle {
		b.WriteString("已选配置的实际调用仅识别出同一模型，不视为多模型团队。\n")
	}
	for _, c := range calls {
		label := roleLabel[c.event.Role]
		if label == "" {
			label = c.event.Role
		}
		fmt.Fprintf(&b, "%s：%s；%s。\n", label, statusLabel[c.event.Status], c.event.Summary)
	}
	if unresolved {
		b.WriteString("存在未认可、冲突或未完成复核的候选，不作为事实。\n")
	}
	labels := map[string]string{"fact": "事实", "hypothesis": "待验证", "recommendation": "建议"}
	if len(fs) == 0 {
		b.WriteString("没有可列入报告的发现。\n")
	}
	for _, f := range fs {
		fmt.Fprintf(&b, "%s（%s）：%s。%s", labels[f.Kind], f.ID, f.Title, f.Summary)
		if len(f.EvidenceIDs) != 0 {
			fmt.Fprintf(&b, " [证据 %s]", strings.Join(f.EvidenceIDs, ", "))
		}
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}
