package seoteam

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

type chatFunc func(context.Context, string, string, string) (Reply, error)

func (f chatFunc) Chat(ctx context.Context, profile, system, user string) (Reply, error) {
	return f(ctx, profile, system, user)
}

func testDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func testStore(t *testing.T) (*sql.DB, *Store) {
	t.Helper()
	db := testDB(t, filepath.Join(t.TempDir(), "team.db"))
	s, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	return db, s
}

func teamRequest() Request {
	scope := Scope{WorkspaceID: 12, SiteKey: "https://site.example/blog/"}
	return Request{Scope: scope, Template: "overview", Question: "应优先复核哪些指标？", Engine: EngineNative,
		Analyst: "search-profile", Technical: "technical-profile", Reviewer: "review-profile", Confirmed: true,
		Evidence: []Evidence{
			{Scope: scope, ID: "E1", Kind: "gsc", Target: scope.SiteKey, Summary: "clicks=18; impressions=120"},
			{Scope: scope, ID: "E2", Kind: "audit", Target: scope.SiteKey, Summary: "issues=3"},
		}}
}

const searchReply = `{"findings":[{"kind":"fact","point":"observed","evidence_ids":["E1"]}]}`
const techReply = `{"findings":[{"kind":"recommendation","point":"check_coverage","evidence_ids":["E2"]}]}`
const reviewReply = `{"reviews":[{"id":"S1","decision":"accept"},{"id":"T1","decision":"accept"}]}`

type optionsChat struct {
	role, system string
	reply        string
	tools        []ToolLog
}

func (c *optionsChat) Chat(context.Context, string, string, string) (Reply, error) {
	return Reply{Text: c.reply, Tools: c.tools}, nil
}

func (c *optionsChat) ChatWithOptions(_ context.Context, _, system, _ string, opts CallOptions) (Reply, error) {
	c.role, c.system = opts.Role, system
	return Reply{Text: c.reply, Tools: c.tools}, nil
}

func TestToolLogsArePersisted(t *testing.T) {
	_, s := testStore(t)
	req := teamRequest()
	req.Engine = EngineSingle
	req.Technical, req.Reviewer = "", ""
	runner := &optionsChat{reply: searchReply, tools: []ToolLog{{Name: "use_skill", Args: `{"name":"geo"}`, Result: "技能说明"}}}
	runID, err := s.Start(t.Context(), req, runner)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := s.Detail(t.Context(), req.Scope, runID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range detail.Events {
		if event.Kind == "tool" && event.ParentID == "single" {
			found = true
			if event.Status != "completed" || !strings.Contains(event.Summary, "use_skill") || !strings.Contains(event.Output, "技能说明") {
				t.Fatalf("工具事件 = %+v", event)
			}
		}
	}
	if !found {
		t.Fatalf("缺少工具事件: %+v", detail.Events)
	}
}

func TestRolePromptCompositionAndOptions(t *testing.T) {
	system := RoleSystemPrompt("search", "额外要求：只核对 E1。")
	if !strings.Contains(system, "额外要求：只核对 E1。") || strings.Index(system, "只返回 JSON") < strings.Index(system, "额外要求") {
		t.Fatalf("角色提示词应在固定协议之前: %s", system)
	}
	if review := RoleSystemPrompt("review", ""); !strings.Contains(review, "独立 SEO 复核员") {
		t.Fatal("复核角色应使用复核协议")
	}
	if got := RenderRolePrompt("站点 {{site}} / {{unknown}}", map[string]string{"site": "A"}); got != "站点 A / {{unknown}}" {
		t.Fatalf("变量渲染 = %q", got)
	}
	if err := ValidateRolePrompts(map[string]string{"search": "不要输出密码或密钥"}); err != nil {
		t.Fatal("普通中文要求应允许", err)
	}
	if err := ValidateRolePrompts(map[string]string{"search": "访问 https://example.test"}); err == nil {
		t.Fatal("角色提示词不能含链接")
	}
	if err := ValidateRolePrompts(map[string]string{"other": "x"}); err == nil {
		t.Fatal("未知角色应被拒绝")
	}
	if err := ValidateRolePrompts(map[string]string{"补充分析员": "只补充转化路径"}, "补充分析员"); err != nil {
		t.Fatal("自定义角色提示词应被允许", err)
	}

	_, s := testStore(t)
	req := teamRequest()
	req.Engine = EngineSingle
	req.Technical, req.Reviewer = "", ""
	req.RolePrompts = map[string]string{"single": "单模型附加要求"}
	runner := &optionsChat{reply: searchReply}
	if _, err := s.Start(t.Context(), req, runner); err != nil {
		t.Fatal(err)
	}
	if runner.role != "single" || !strings.Contains(runner.system, "单模型附加要求") {
		t.Fatalf("引擎未把角色提示词和选项交给适配器: role=%s system=%s", runner.role, runner.system)
	}
}

type customRunner struct {
	mu    sync.Mutex
	roles []string
	sys   map[string]string
}

func (r *customRunner) Chat(context.Context, string, string, string) (Reply, error) {
	return Reply{}, errors.New("应走 ChatWithOptions")
}

func (r *customRunner) ChatWithOptions(_ context.Context, _, system, _ string, opts CallOptions) (Reply, error) {
	r.mu.Lock()
	r.roles = append(r.roles, opts.Role)
	if r.sys == nil {
		r.sys = map[string]string{}
	}
	r.sys[opts.Role] = system
	r.mu.Unlock()
	switch opts.Role {
	case "review":
		return Reply{Text: `{"reviews":[{"id":"S1","decision":"accept"},{"id":"T1","decision":"accept"},{"id":"C1-1","decision":"accept"}]}`}, nil
	case "technical":
		return Reply{Text: techReply}, nil
	default:
		return Reply{Text: searchReply}, nil
	}
}

func TestCustomRoleParticipatesWithUniqueCandidateIDs(t *testing.T) {
	_, s := testStore(t)
	req := teamRequest()
	req.Engine = EngineTeam
	req.Custom = []CustomRoleRun{{Name: "转化路径分析员", Profile: "custom-profile"}}
	req.RolePrompts = map[string]string{"转化路径分析员": "只补充转化路径"}
	req.MaxCalls = 4
	runner := &customRunner{}
	runID, err := s.Start(t.Context(), req, runner)
	if err != nil {
		t.Fatal(err)
	}
	runner.mu.Lock()
	roles := append([]string(nil), runner.roles...)
	systems := make(map[string]string, len(runner.sys))
	for role, system := range runner.sys {
		systems[role] = system
	}
	runner.mu.Unlock()
	seen := map[string]bool{}
	for _, role := range roles {
		seen[role] = true
	}
	if !seen["转化路径分析员"] || !seen["search"] || !seen["technical"] || !seen["review"] {
		t.Fatalf("实际调用角色 = %+v", runner.roles)
	}
	if !strings.Contains(systems["转化路径分析员"], "只补充转化路径") {
		t.Fatal("自定义角色提示词未进入系统提示")
	}
	detail, err := s.Detail(t.Context(), req.Scope, runID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, finding := range detail.Findings {
		if finding.ID == "C1-1" && finding.Role == "转化路径分析员" {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少自定义角色发现: %+v", detail.Findings)
	}
	if detail.Run.CallCount != 4 || !strings.Contains(detail.Run.Report, "转化路径分析员") {
		t.Fatalf("运行记录 = %+v", detail.Run)
	}
}

func TestOptionalPriorityOnlyAcceptsPublicEnum(t *testing.T) {
	for _, token := range []string{`"high"`, `"medium"`, `"low"`, `""`, `null`, `2`, `"do not persist this"`} {
		text := strings.Replace(searchReply, `"kind":`, `"priority":`+token+`,"kind":`, 1)
		_, err := analyze(text, "search", "S", []brief{{ID: "E1"}})
		valid := token == `"high"` || token == `"medium"` || token == `"low"`
		if (err == nil) != valid || (err != nil && strings.Contains(err.Error(), token)) {
			t.Fatalf("priority=%s 校验不符或返回了原文: %v", token, err)
		}
	}
}

func TestNativeTeamCallsAndOfflineDetail(t *testing.T) {
	db, s := testStore(t)
	req := teamRequest()
	arrived := make(chan struct{}, 2)
	gate := make(chan struct{})
	var mu sync.Mutex
	payloads := make(map[string][2]string)
	r := chatFunc(func(ctx context.Context, p, sys, msg string) (Reply, error) {
		mu.Lock()
		payloads[p] = [2]string{sys, msg}
		mu.Unlock()
		switch p {
		case req.Analyst, req.Technical:
			arrived <- struct{}{}
			select {
			case <-gate:
			case <-ctx.Done():
				return Reply{}, ctx.Err()
			}
			if p == req.Analyst {
				return Reply{Text: searchReply, Model: "actual-a", InputTokens: new(5), OutputTokens: new(0)}, nil
			}
			return Reply{Text: strings.Replace(techReply, `"kind":`, `"priority":"high","kind":`, 1), Model: "actual-b"}, nil
		case req.Reviewer:
			return Reply{Text: reviewReply, Model: "actual-c"}, nil
		default:
			return Reply{}, errors.New("未授权路由")
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := s.Start(ctx, req, r); done <- err }()
	for range 2 {
		select {
		case <-arrived:
		case <-ctx.Done():
			t.Fatal("两位分析员未并行到达假模型")
		}
	}
	runs, err := s.Runs(ctx, req.Scope)
	if err != nil || len(runs) != 1 || runs[0].Status != "running" || runs[0].CallCount != 2 {
		t.Fatalf("运行中快照: %+v %v", runs, err)
	}
	close(gate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	s, err = Open(db)
	if err != nil {
		t.Fatal(err)
	}
	id := runs[0].ID
	d, err := s.Detail(ctx, req.Scope, id)
	if err != nil || d.Run.Status != "completed" || d.Run.Engine != EngineTeam || d.Run.CallCount != 3 || len(d.Findings) != 2 || len(d.Events) != 4 || len(d.Evidence) != 2 || !strings.Contains(d.Run.Report, "E1") {
		t.Fatalf("离线回放: %+v %v", d, err)
	}
	for _, e := range d.Events {
		if e.Status != "completed" || e.EndedAt == nil || e.EndedAt.Before(e.StartedAt) || e.DurationMS < 0 {
			t.Fatalf("事件时钟: %+v", e)
		}
		if e.Kind != "call" {
			continue
		}
		if e.ParentID == "" || payloads[e.Profile] != [2]string{e.System, e.User} || strings.Contains(e.User, req.Scope.SiteKey) {
			t.Fatalf("实际请求/父事件/不必要标识: %+v", e)
		}
		switch e.Profile {
		case req.Analyst:
			if strings.Contains(e.Output, `"priority"`) {
				t.Fatal("模型未报优先级，不能推断或补默认值")
			}
			if strings.Contains(e.User, "E2") || e.Model != "actual-a" || e.InputTokens == nil || *e.InputTokens != 5 || e.OutputTokens == nil || *e.OutputTokens != 0 {
				t.Fatalf("搜索路由或真实用量: %+v", e)
			}
		case req.Technical:
			if !strings.Contains(e.Output, `"priority":"high"`) {
				t.Fatal("已校验的模型建议无法离线回放")
			}
			if strings.Contains(e.User, "E1") || e.InputTokens != nil || e.OutputTokens != nil {
				t.Fatalf("技术上下文/未知用量: %+v", e)
			}
		case req.Reviewer:
			if !strings.Contains(e.User, `"priority":"high"`) {
				t.Fatal("复核没有收到该候选的实际建议优先级")
			}
			if !strings.Contains(e.User, "S1") || !strings.Contains(e.User, "T1") || strings.Contains(e.User, searchReply) {
				t.Fatalf("独立复核上下文: %+v", e)
			}
		}
	}
	if err := s.SetFindingState(ctx, req.Scope, id, d.Findings[0].ID, "accepted"); err != nil {
		t.Fatal(err)
	}
	d, err = s.Detail(ctx, req.Scope, id)
	if err != nil || d.Findings[0].State != "accepted" {
		t.Fatalf("发现状态: %+v %v", d.Findings, err)
	}
}
