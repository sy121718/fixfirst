package researchdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/research"
	"mygo-seo/internal/sitefile"
)

var competitorHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// Prepare 校验并规范化一次研究草稿；不发起任何网络请求。
func Prepare(scope Scope, in Input) (research.Request, research.ActionSpec, string, error) {
	if !scope.Valid() {
		return research.Request{}, research.ActionSpec{}, "", fmt.Errorf("请先选择工作区站点")
	}
	spec, ok := research.Spec(in.Action)
	if !ok {
		return research.Request{}, research.ActionSpec{}, "", fmt.Errorf("未知研究动作")
	}
	keywords := cleanList(in.Keywords)
	competitors := []string(nil)
	if in.Action == research.ActionLinkGap {
		for _, raw := range in.Competitors {
			host, err := competitorDomain(raw)
			if err != nil {
				return research.Request{}, research.ActionSpec{}, "", err
			}
			competitors = append(competitors, host)
		}
	}
	target, scopeMode, err := resolveTarget(scope, in, spec)
	if err != nil {
		return research.Request{}, research.ActionSpec{}, "", err
	}
	req := research.Request{
		Scope:    contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: scope.WorkspaceID},
		Provider: research.ProviderDataForSEO, Action: in.Action,
		Keywords: keywords, Target: target, ScopeMode: scopeMode,
		Country: in.Country, Language: in.Language, Device: in.Device,
		Depth: in.Depth, Limit: in.Limit, Competitors: competitors, Currency: "USD",
		View: in.View, AllowExternal: in.AllowExternal,
	}
	normalized, spec, err := research.Normalize(req)
	if err != nil {
		return research.Request{}, research.ActionSpec{}, "", err
	}
	if normalized.Action == research.ActionAIAnswers && len(normalized.Keywords) == 0 {
		return research.Request{}, research.ActionSpec{}, "", fmt.Errorf("AI 回答需要至少一个问题")
	}
	if normalized.Action == research.ActionIndexCheck && len(normalized.Keywords) > 0 && normalized.Target != "" {
		phrase := normalized.Keywords[0]
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(phrase)), "site:") {
			normalized.Keywords = []string{"site:" + normalized.Target + " " + phrase}
		}
	}
	estimate := research.DefaultEstimates.Estimate(normalized)
	return normalized, spec, estimate, nil
}

// BuildPreview 返回费用确认界面需要的可读参数。
func BuildPreview(normalized research.Request, estimate string) Preview {
	notes := make([]string, 0, 2)
	if normalized.Action == research.ActionAIAnswers {
		notes = append(notes, "每个问题单独成任务；继续获取结果不计费")
	}
	if normalized.Action == research.ActionLinkGap {
		notes = append(notes, "会为目标和每个竞品分别读取外链，实际费用可能高于估算")
	}
	if normalized.Action == research.ActionIndexCheck {
		notes = append(notes, "查询会自动加 site: 限定到目标 URL；检查的是 SERP 是否出现，不等同于 Google 官方索引状态")
	}
	if normalized.Action == research.ActionSerp && normalized.Device == research.DeviceMobile {
		notes = append(notes, "移动设备会使用移动端 SERP；与桌面结果不可直接混比")
	}
	return Preview{
		Action: normalized.Action, View: normalized.View, Target: normalized.Target, ScopeMode: normalized.ScopeMode,
		Country: normalized.Country, Language: normalized.Language, Device: normalized.Device,
		Keywords: append([]string(nil), normalized.Keywords...), Competitors: append([]string(nil), normalized.Competitors...),
		Depth: normalized.Depth, Limit: normalized.Limit, Estimate: estimate, Notes: notes,
		AllowExternal: normalized.AllowExternal,
	}
}

// Execute 执行一次研究并写入本机快照。网络调用不在 SQLite 事务内。
func Execute(ctx context.Context, store *Store, adapter research.Adapter, scope Scope, req research.Request, estimate string) (Run, error) {
	return ExecuteWithOptions(ctx, store, adapter, scope, req, estimate, "", "")
}

// ExecuteWithOptions 执行一次研究并记录批次/展示视图；view 不参与缓存键。
func ExecuteWithOptions(ctx context.Context, store *Store, adapter research.Adapter, scope Scope, req research.Request, estimate, batchID, view string) (Run, error) {
	if adapter == nil {
		return Run{}, fmt.Errorf("DataForSEO 未配置，无法运行研究")
	}
	run, err := store.BeginWithOptions(ctx, scope, req, estimate, batchID, view)
	if err != nil {
		return Run{}, err
	}
	observedAt := time.Now().UTC()
	outcome, runErr := adapter.Run(ctx, req)
	outcome.Rows = decorateRows(req, outcome.Rows)
	result := research.BuildResult(req, outcome, observedAt)
	tasks := tasksFromOutcome(outcome, observedAt)
	status := statusFor(outcome, runErr, result, tasks)
	note := statusNote(outcome, status, runErr)
	terminal := status != StatusPending && status != StatusRunning
	run, err = store.Finish(ctx, scope, run.ID, FinishInput{
		Status: status, Result: result, Tasks: tasks, Note: note, Terminal: terminal,
	})
	if err != nil {
		return Run{}, err
	}
	return run, runErr
}

// Continue 免费轮询未完成的异步任务并合并结果；重启后仍可继续。
func Continue(ctx context.Context, store *Store, adapter research.Adapter, scope Scope, runID string) (Run, error) {
	if adapter == nil {
		return Run{}, fmt.Errorf("DataForSEO 未配置，无法继续获取")
	}
	run, err := store.Get(ctx, scope, runID)
	if err != nil {
		return Run{}, err
	}
	rows, err := store.Rows(ctx, scope, runID)
	if err != nil {
		return Run{}, err
	}
	tasks, err := store.Tasks(ctx, scope, runID)
	if err != nil {
		return Run{}, err
	}
	if len(tasks) == 0 {
		return run, nil
	}
	req := requestFromRun(run)
	merged := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if row.Data != nil {
			merged = append(merged, row.Data)
		}
	}
	totalCost := run.CostActual
	partial := run.Partial
	missing := append([]string(nil), run.Missing...)
	warnings := append([]string(nil), run.Warnings...)
	taskErrors := make([]string, 0)
	for i := range tasks {
		task := &tasks[i]
		if task.Status != TaskPending && task.Status != TaskUnknown {
			continue
		}
		outcome, pollErr := adapter.Poll(ctx, research.PollRef{
			TaskID: task.TaskID, Action: run.Action,
			Metadata: map[string]any{"pollPath": task.PollPath},
		})
		task.UpdatedAt = time.Now().UTC()
		if pollErr != nil {
			var transport *research.TransportError
			if errors.As(pollErr, &transport) {
				task.Status = TaskUnknown
			} else {
				task.Status = TaskFailed
			}
			task.Error = clip(pollErr.Error(), 300)
			taskErrors = append(taskErrors, task.Error)
			continue
		}
		if outcome.Cost != "" {
			totalCost = addCost(totalCost, outcome.Cost)
			task.Cost = addCost(task.Cost, outcome.Cost)
		}
		if outcome.Pending {
			task.Status = TaskPending
			continue
		}
		task.Status = TaskDone
		task.Error = ""
		partial = partial || outcome.Partial
		missing = append(missing, outcome.Missed...)
		missing = append(missing, outcome.NoData...)
		warnings = append(warnings, outcome.Warnings...)
		for _, row := range outcome.Rows {
			if task.Question != "" {
				if _, exists := row["question"]; !exists {
					row["question"] = task.Question
				}
			}
			merged = append(merged, row)
		}
	}
	merged = decorateRows(req, merged)
	status := continuedStatus(tasks, partial, len(merged), len(taskErrors))
	result := research.BuildResult(req, research.Outcome{
		Rows: merged, Cost: totalCost, Currency: run.CostCurrency,
		Partial: partial, Missed: missing, Warnings: warnings, TaskID: run.TaskID,
	}, time.Now().UTC())
	note := joinNote(run.Note, continuedNote(status, len(taskErrors)))
	terminal := status != StatusPending && status != StatusRunning
	return store.Finish(ctx, scope, run.ID, FinishInput{
		Status: status, Result: result, Tasks: tasks, Note: note, Terminal: terminal,
	})
}

// decorateRows 为不返回关键词的动作补上本次请求的短语，便于展示与检索。
func decorateRows(req research.Request, rows []map[string]any) []map[string]any {
	if req.Action != research.ActionIndexCheck || len(req.Keywords) == 0 {
		return rows
	}
	for _, row := range rows {
		if value, ok := row["keyword"].(string); !ok || value == "" {
			row["keyword"] = req.Keywords[0]
		}
	}
	return rows
}

func continuedStatus(tasks []Task, partial bool, rows, errors int) string {
	pending, unknown, failed := false, false, false
	for _, task := range tasks {
		switch task.Status {
		case TaskPending:
			pending = true
		case TaskUnknown:
			unknown = true
		case TaskFailed:
			failed = true
		}
	}
	switch {
	case pending:
		return StatusPending
	case unknown:
		return StatusUnknown
	case failed && rows == 0:
		return StatusFailed
	case failed || partial:
		return StatusPartial
	default:
		return StatusSucceeded
	}
}

func continuedNote(status string, errors int) string {
	switch status {
	case StatusPending:
		return "仍有提供方任务等待结果；继续获取不计费"
	case StatusUnknown:
		return "任务结果未知，可能已产生费用；不会自动重试"
	case StatusPartial:
		if errors > 0 {
			return "部分任务未完成；已有结果保留"
		}
		return "结果不完整或存在缺失"
	}
	return ""
}

func statusFor(outcome research.Outcome, runErr error, result research.Result, tasks []Task) string {
	if runErr != nil {
		var transport *research.TransportError
		if errors.As(runErr, &transport) {
			return StatusUnknown
		}
		if outcome.Cost != "" || outcome.TaskID != "" || len(outcome.Rows) > 0 || len(tasks) > 0 {
			return StatusUnknown
		}
		return StatusFailed
	}
	if outcome.Pending || hasPending(tasks) {
		return StatusPending
	}
	if result.Partial || (len(result.Missing) > 0 && len(result.Rows) > 0) {
		return StatusPartial
	}
	if len(result.Rows) == 0 && len(result.Missing) > 0 {
		return StatusPartial
	}
	return StatusSucceeded
}

// HasResumableTasks 报告一次运行是否还有可免费继续获取的任务。
func HasResumableTasks(tasks []Task) bool {
	for _, task := range tasks {
		if task.Status == TaskPending || task.Status == TaskUnknown {
			return true
		}
	}
	return false
}

func hasPending(tasks []Task) bool {
	for _, task := range tasks {
		if task.Status == TaskPending {
			return true
		}
	}
	return false
}

func statusNote(outcome research.Outcome, status string, runErr error) string {
	if runErr != nil {
		var transport *research.TransportError
		if errors.As(runErr, &transport) {
			return "传输失败，结果未知，可能已计费；不会自动重试：" + clip(runErr.Error(), 300)
		}
		return "提供方返回错误：" + clip(runErr.Error(), 300)
	}
	switch status {
	case StatusPending:
		return "等待提供方任务结果；继续获取不计费"
	case StatusUnknown:
		return "结果未知，可能已计费；不会自动重试"
	case StatusPartial:
		return "结果不完整或存在缺失；已保存可用部分"
	}
	if len(outcome.Rows) == 0 {
		return "提供方未返回结果"
	}
	return ""
}

func tasksFromOutcome(outcome research.Outcome, now time.Time) []Task {
	raw, ok := outcome.Extra["tasks"].([]map[string]any)
	if ok && len(raw) > 0 {
		tasks := make([]Task, 0, len(raw))
		for _, item := range raw {
			task := Task{
				TaskID: textValue(item, "taskID"), Question: textValue(item, "question"),
				PollPath: textValue(item, "pollPath"), Cost: textValue(item, "cost"),
				CreatedAt: now, UpdatedAt: now,
			}
			if pending, _ := item["pending"].(bool); pending {
				task.Status = TaskPending
			} else {
				task.Status = TaskDone
			}
			if task.TaskID == "" {
				continue
			}
			if task.PollPath == "" {
				task.PollPath = "v3/serp/google/organic/task_get/advanced/" + task.TaskID
			}
			tasks = append(tasks, task)
		}
		return tasks
	}
	if outcome.TaskID == "" || !outcome.Pending {
		return nil
	}
	task := Task{
		TaskID: outcome.TaskID, PollPath: textValue(outcome.Extra, "pollPath"),
		CreatedAt: now, UpdatedAt: now, Status: TaskPending,
	}
	if questions, _ := outcome.Extra["questions"].([]string); len(questions) > 0 {
		task.Question = questions[0]
	}
	if task.PollPath == "" {
		task.PollPath = "v3/serp/google/organic/task_get/advanced/" + task.TaskID
	}
	return []Task{task}
}

func requestFromRun(run Run) research.Request {
	var req research.Request
	if run.ParamsJSON != "" {
		_ = json.Unmarshal([]byte(run.ParamsJSON), &req)
	}
	if req.Action == "" {
		req = research.Request{
			Provider: research.ProviderDataForSEO, Action: run.Action, Target: run.Target,
			ScopeMode: run.ScopeMode, Country: run.Country, Language: run.Language,
			Device: run.Device, Depth: run.Depth, Limit: run.Limit, Currency: run.CostCurrency,
		}
	}
	return req
}

func resolveTarget(scope Scope, in Input, spec research.ActionSpec) (string, string, error) {
	candidate := strings.TrimSpace(in.Target)
	if domain := ResearchDomain(scope.SiteKey); domain != "" {
		return resolveProjectTarget(scope, in, spec, candidate, domain)
	}
	if candidate == "" && !spec.IsURL {
		candidate = defaultTarget(scope.SiteKey)
	}
	if candidate == "" {
		return "", "", fmt.Errorf("请填写要研究的页面 URL")
	}
	if in.AllowExternal {
		return resolveExternalTarget(spec, candidate)
	}
	if spec.IsURL {
		page, ok := (sitefile.Scope{WorkspaceID: scope.WorkspaceID, SiteKey: scope.SiteKey}).PageURL(candidate)
		if !ok {
			return "", "", fmt.Errorf("页面 URL 不属于当前站点属性")
		}
		return page, research.ResolveScope(page, in.ScopeMode), nil
	}
	if strings.Contains(candidate, "://") {
		page, ok := (sitefile.Scope{WorkspaceID: scope.WorkspaceID, SiteKey: scope.SiteKey}).PageURL(candidate)
		if !ok {
			return "", "", fmt.Errorf("目标地址不属于当前站点属性")
		}
		return page, research.ResolveScope(page, in.ScopeMode), nil
	}
	host := normalizeHost(candidate)
	if host == "" || strings.ContainsAny(candidate, "/?#@") || !competitorHost.MatchString(host) {
		return "", "", fmt.Errorf("目标必须是当前站点的域名或该属性下的页面 URL")
	}
	if domain, ok := strings.CutPrefix(scope.SiteKey, "sc-domain:"); ok {
		domain = strings.ToLower(strings.TrimSuffix(domain, "/"))
		if host != domain && !strings.HasSuffix(host, "."+domain) {
			return "", "", fmt.Errorf("目标域名不属于当前站点属性")
		}
		return host, research.ScopeDomain, nil
	}
	// URL 前缀属性只有在前缀为根路径时才接受裸域名，避免把范围扩大到属性之外。
	prefix, err := url.Parse(scope.SiteKey)
	if err != nil || (prefix.Scheme != "http" && prefix.Scheme != "https") {
		return "", "", fmt.Errorf("当前站点属性无法解析")
	}
	if prefix.Path != "" && prefix.Path != "/" {
		return "", "", fmt.Errorf("该站点是 URL 前缀属性，请填写前缀下的页面或前缀 URL")
	}
	if !strings.EqualFold(prefix.Hostname(), host) {
		return "", "", fmt.Errorf("目标域名不属于当前站点属性")
	}
	return host, research.ScopeDomain, nil
}

// resolveProjectTarget 让本地研究项目接受自己的域名/子域/页面。
func resolveProjectTarget(scope Scope, in Input, spec research.ActionSpec, candidate, domain string) (string, string, error) {
	if candidate == "" && !spec.IsURL {
		candidate = domain
	}
	if candidate == "" {
		return "", "", fmt.Errorf("请填写要研究的页面 URL")
	}
	if in.AllowExternal {
		return resolveExternalTarget(spec, candidate)
	}
	if spec.IsURL && !strings.Contains(candidate, "://") {
		return "", "", fmt.Errorf("请填写要研究的页面 URL")
	}
	if strings.Contains(candidate, "://") {
		parsed, err := url.Parse(candidate)
		if err != nil || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return "", "", fmt.Errorf("目标必须是 http(s) 页面 URL")
		}
		host := normalizeHost(parsed.Hostname())
		if host != domain && !strings.HasSuffix(host, "."+domain) {
			return "", "", fmt.Errorf("页面 URL 不属于当前研究项目")
		}
		page := sanitizeURL(candidate)
		if page == "" {
			return "", "", fmt.Errorf("目标必须是 http(s) 页面 URL")
		}
		return page, research.ResolveScope(page, in.ScopeMode), nil
	}
	host := normalizeHost(candidate)
	if host == "" || strings.ContainsAny(candidate, "/?#@") || !competitorHost.MatchString(host) {
		return "", "", fmt.Errorf("目标必须是研究项目的域名或该域下的页面 URL")
	}
	if host != domain && !strings.HasSuffix(host, "."+domain) {
		return "", "", fmt.Errorf("目标域名不属于当前研究项目")
	}
	return host, research.ScopeDomain, nil
}

// resolveExternalTarget 只放行显式竞品分析白名单中的动作。
func resolveExternalTarget(spec research.ActionSpec, candidate string) (string, string, error) {
	if !externalTargetAllowed(spec.Action) {
		return "", "", fmt.Errorf("该动作不允许分析外部竞品域名")
	}
	host, err := competitorDomain(candidate)
	if err != nil {
		return "", "", err
	}
	if net.ParseIP(host) != nil || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return "", "", fmt.Errorf("竞品目标只接受公开域名，不接受 IP 或 localhost")
	}
	return host, research.ScopeDomain, nil
}

func externalTargetAllowed(action string) bool {
	switch action {
	case research.ActionRankedKeywords, research.ActionBacklinks,
		research.ActionPagesByBacklinks, research.ActionTopPages, research.ActionMentions:
		return true
	}
	return false
}

func defaultTarget(siteKey string) string {
	siteKey = strings.TrimSpace(siteKey)
	if domain := ResearchDomain(siteKey); domain != "" {
		return domain
	}
	if domain, ok := strings.CutPrefix(siteKey, "sc-domain:"); ok {
		return strings.TrimSuffix(domain, "/")
	}
	return siteKey
}

func competitorDomain(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("竞品域名不能为空")
	}
	host := raw
	if strings.Contains(raw, "://") {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.User != nil {
			return "", fmt.Errorf("竞品域名格式不正确")
		}
		host = parsed.Hostname()
	}
	host = normalizeHost(host)
	if !competitorHost.MatchString(host) {
		return "", fmt.Errorf("竞品必须是纯域名，例如 example.com")
	}
	return host, nil
}

func cleanList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		out = append(out, clip(value, 300))
	}
	return out
}

func textValue(data map[string]any, key string) string {
	value, ok := data[key]
	if !ok || value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func addCost(a, b string) string {
	if b == "" {
		return a
	}
	if a == "" {
		return b
	}
	total, err := research.AddAmount(a, b)
	if err != nil {
		return a
	}
	return total
}
