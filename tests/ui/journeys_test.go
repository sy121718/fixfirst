// Package ui_test 验证 MyGo 桌面操作面的核心用户旅程。
// 测试只使用假实现，不连接 PostgreSQL，也不访问网络。
package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	mygoui "github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/ui"
)

// 下面的夹具是明确的演示数据：每个值都带 Demo 标记，真实站点不会混入。

func demoScope(siteID int64) contracts.Scope {
	return contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 7, SiteID: siteID}
}

func demoSites() []ui.Site {
	return []ui.Site{
		{ID: 1, WorkspaceID: 7, Key: "demo-a", Domain: "demo-a.example", Label: "演示站点 A", Connection: "已连接", DataDate: "2026-11-01"},
		{ID: 2, WorkspaceID: 7, Key: "demo-b", Domain: "demo-b.example", Label: "演示站点 B", Connection: "已连接", DataDate: "2026-11-02"},
	}
}

// fakeSiteSource 返回标记清楚的演示站点。
type fakeSiteSource struct {
	sites  []ui.Site
	status ui.LoadStatus
	err    error
}

func (f *fakeSiteSource) ListSites(context.Context) ([]ui.Site, ui.LoadStatus, error) {
	return f.sites, f.status, f.err
}

// fakeTaskSource 记录调用范围，验证切站必须重载。
type fakeTaskSource struct {
	tasks    []ui.Task
	status   ui.LoadStatus
	err      error
	calls    int
	lastSite int64
}

func (f *fakeTaskSource) ListTasks(_ context.Context, scope contracts.Scope) ([]ui.Task, ui.LoadStatus, error) {
	f.calls++
	f.lastSite = scope.SiteID
	return f.tasks, f.status, f.err
}

// fakeEventSource 按 after 游标返回事件，并且只返回序号更大的事件。
type fakeEventSource struct {
	events []ui.JobEvent
	calls  []int64
}

func (f *fakeEventSource) ReadEvents(_ context.Context, _ contracts.Scope, _ string, after int64) ([]ui.JobEvent, error) {
	f.calls = append(f.calls, after)
	var out []ui.JobEvent
	for _, ev := range f.events {
		if ev.Seq > after {
			out = append(out, ev)
		}
	}
	return out, nil
}

// fakeApprovalSource 返回一条绑定站点/对象/字段/动作的审批。
type fakeApprovalSource struct {
	approval ui.Approval
	removed  bool
}

func (f *fakeApprovalSource) ListApprovals(_ context.Context, _ contracts.Scope) ([]ui.Approval, error) {
	if f.removed {
		return nil, nil
	}
	return []ui.Approval{f.approval}, nil
}

func (f *fakeApprovalSource) RemoveApproval(_ context.Context, _ contracts.Scope, _ string) error {
	f.removed = true
	return nil
}

// fakeReportRunner 返回 partial 报告并记录最后一次请求参数。
type fakeReportRunner struct {
	result contracts.Result
	err    error
	last   contracts.Request
}

func (f *fakeReportRunner) RunReport(_ context.Context, req contracts.Request) (contracts.Result, error) {
	f.last = req
	return f.result, f.err
}

// TestSiteSwitchClearsContext 验证切站后任务上下文被清空并重新按新站点加载。
func TestSiteSwitchClearsContext(t *testing.T) {
	sites := &fakeSiteSource{sites: demoSites(), status: ui.StatusReady}
	tasks := &fakeTaskSource{
		tasks:  []ui.Task{{ID: "job-a", SiteID: 1, Goal: "演示任务 A", State: contracts.JobRunning}},
		status: ui.StatusReady,
	}
	events := &fakeEventSource{events: []ui.JobEvent{
		{JobID: "job-a", Seq: 1, Kind: "started"},
		{JobID: "job-a", Seq: 2, Kind: "running"},
	}}
	shell := ui.NewShell(ui.Deps{
		Sites: sites, Tasks: tasks, Events: events,
	})

	// 选中站点 A，打开任务 A，读到游标 2。
	if err := shell.SelectSite(context.Background(), 1); err != nil {
		t.Fatalf("选择站点 A 失败: %v", err)
	}
	if err := shell.SelectTask(context.Background(), "job-a"); err != nil {
		t.Fatalf("选择任务失败: %v", err)
	}
	if got := shell.View().Cursor; got != 2 {
		t.Fatalf("任务 A 游标应为 2，实际 %d", got)
	}

	// 切到站点 B：任务列表、选中任务、事件与游标都必须被清空。
	if err := shell.SelectSite(context.Background(), 2); err != nil {
		t.Fatalf("切换到站点 B 失败: %v", err)
	}
	v := shell.View()
	if v.Site == nil || v.Site.ID != 2 {
		t.Fatalf("当前站点应为 2，实际 %+v", v.Site)
	}
	if v.SelectedTaskID != "" {
		t.Errorf("切站后不应保留选中任务，实际 %q", v.SelectedTaskID)
	}
	if len(v.Tasks) != 0 {
		t.Errorf("切站后任务列表应为空，实际 %+v", v.Tasks)
	}
	if v.Cursor != 0 || len(v.Events) != 0 {
		t.Errorf("切站后事件与游标应为空，实际 cursor=%d events=%+v", v.Cursor, v.Events)
	}
	// 任务源必须被新站点再次调用（站点 A 一次、站点 B 一次）。
	if tasks.calls < 2 || tasks.lastSite != 2 {
		t.Errorf("切站应重新按站点 2 加载任务，calls=%d lastSite=%d", tasks.calls, tasks.lastSite)
	}
}

// TestResumeEventCursor 验证从 after 游标继续读取且不重复已有事件。
func TestResumeEventCursor(t *testing.T) {
	sites := &fakeSiteSource{sites: demoSites(), status: ui.StatusReady}
	tasks := &fakeTaskSource{status: ui.StatusReady}
	events := &fakeEventSource{}
	shell := ui.NewShell(ui.Deps{Sites: sites, Tasks: tasks, Events: events})

	if err := shell.SelectSite(context.Background(), 1); err != nil {
		t.Fatalf("选择站点失败: %v", err)
	}
	if err := shell.SelectTask(context.Background(), "job-1"); err != nil {
		t.Fatalf("选择任务失败: %v", err)
	}

	headed := []ui.JobEvent{
		{JobID: "job-1", Seq: 1, Kind: "started"},
		{JobID: "job-1", Seq: 2, Kind: "running"},
	}
	events.events = headed
	if err := shell.Resume(context.Background()); err != nil {
		t.Fatalf("首次恢复失败: %v", err)
	}
	if got := shell.View().Cursor; got != 2 {
		t.Fatalf("首次恢复后游标应为 2，实际 %d", got)
	}
	if n := len(shell.View().Events); n != 2 {
		t.Fatalf("首次恢复事件数应为 2，实际 %d", n)
	}

	// 追加事件，并以游标 2 继续；游标必须单调且无重复。
	events.events = append(events.events, ui.JobEvent{JobID: "job-1", Seq: 3, Kind: "tool_call"})
	if err := shell.Resume(context.Background()); err != nil {
		t.Fatalf("再次恢复失败: %v", err)
	}
	v := shell.View()
	if v.Cursor != 3 {
		t.Fatalf("恢复后游标应为 3，实际 %d", v.Cursor)
	}
	if len(v.Events) != 3 {
		t.Fatalf("事件数应为 3，实际 %d", len(v.Events))
	}
	seen := map[int64]bool{}
	for _, ev := range v.Events {
		if seen[ev.Seq] {
			t.Fatalf("事件序号 %d 重复", ev.Seq)
		}
		seen[ev.Seq] = true
	}
	// 最后一次读取必须从游标 2 开始，而不是 0。
	if len(events.calls) < 2 || events.calls[len(events.calls)-1] != 2 {
		t.Fatalf("最后读取应从 after=2 开始，实际调用 %v", events.calls)
	}

	// 再次恢复且没有新事件：不得重复加载，游标保持不变。
	if err := shell.Resume(context.Background()); err != nil {
		t.Fatalf("空恢复失败: %v", err)
	}
	if got := shell.View().Cursor; got != 3 {
		t.Fatalf("空恢复后游标应保持 3，实际 %d", got)
	}
	if n := len(shell.View().Events); n != 3 {
		t.Fatalf("空恢复不得重复事件，实际 %d", n)
	}
}

// TestApprovalShowsExactDiff 验证审批必须展示站点、对象、字段、动作与参数 diff。
func TestApprovalShowsExactDiff(t *testing.T) {
	diff := ui.ApprovalDiff{
		Site:      "演示站点 A（demo-a.example）",
		Object:    "https://demo-a.example/blog/demo-post",
		Field:     "title",
		Action:    "update",
		ParamsOld: map[string]any{"title": "旧标题（演示）"},
		ParamsNew: map[string]any{"title": "新标题（演示）"},
	}
	approval := ui.Approval{
		ID:       "approval-1",
		SiteID:   1,
		Title:    "演示：更新文章标题",
		Action:   "update",
		Object:   diff.Object,
		Field:    diff.Field,
		Params:   json.RawMessage(`{"title":"新标题（演示）"}`),
		Diff:     diff,
		IssuedBy: "演示审批人",
	}
	shell := ui.NewShell(ui.Deps{
		Sites:     &fakeSiteSource{sites: demoSites(), status: ui.StatusReady},
		Tasks:     &fakeTaskSource{status: ui.StatusReady},
		Events:    &fakeEventSource{},
		Approvals: &fakeApprovalSource{approval: approval},
	})
	if err := shell.SelectSite(context.Background(), 1); err != nil {
		t.Fatalf("选择站点失败: %v", err)
	}
	if err := shell.LoadApprovals(context.Background()); err != nil {
		t.Fatalf("加载审批失败: %v", err)
	}

	tt := mygoui.NewTester(shell.Render, 1280, 800)
	if err := tt.Click("审批"); err != nil {
		t.Fatalf("打开审批分区失败: %v; texts=%q", err, tt.Texts())
	}
	if err := tt.Click("审阅"); err != nil {
		t.Fatalf("打开审批审阅失败: %v; texts=%q", err, tt.Texts())
	}
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"演示站点 A（demo-a.example）",
		"https://demo-a.example/blog/demo-post",
		"title",
		"update",
		"旧标题（演示）",
		"新标题（演示）",
	} {
		if !strings.Contains(texts, want) {
			t.Errorf("审批界面缺少 %q；文本为 %q", want, texts)
		}
	}

	display := ui.DescribeApprovalDiff(diff)
	for _, want := range []string{"站点", "对象", "字段", "动作", "title", "旧标题（演示）", "新标题（演示）"} {
		if !strings.Contains(display, want) {
			t.Errorf("审批 diff 文本缺少 %q：%q", want, display)
		}
	}

	// 批准后审批记录必须从待审列表移除。
	if err := shell.ResolveApproval(context.Background(), "approval-1", ui.ApprovalApprove); err != nil {
		t.Fatalf("批准审批失败: %v", err)
	}
	if n := len(shell.View().Approvals); n != 0 {
		t.Fatalf("批准后待审列表应为空，实际 %d", n)
	}
}

// TestPartialVisible 验证 partial 不显示为 0，也不显示为全通过。
func TestPartialVisible(t *testing.T) {
	body := `{"status":"partial","indexed":120,"notIndexed":null,"total":null,"sources":[{"name":"gsc","state":"ok"}]}`
	view := ui.BuildReportView(contracts.Result{
		Data:   json.RawMessage(body),
		Status: contracts.StatusPartial,
		Warnings: []string{
			"GA4 未连接，缺失来源不按 0 计。",
		},
	})
	if view.Status != contracts.StatusPartial {
		t.Fatalf("报告状态应为 partial，实际 %q", view.Status)
	}
	if view.Badge != "部分数据" {
		t.Errorf("partial 徽标应为“部分数据”，实际 %q", view.Badge)
	}
	if view.CompletionHint != "未达全通过" {
		t.Errorf("partial 不得显示为全通过，实际 %q", view.CompletionHint)
	}

	tt := mygoui.NewTester(view.Render, 900, 600)
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "部分数据") {
		t.Errorf("界面缺少 partial 标记：%q", texts)
	}
	if !strings.Contains(texts, "未达全通过") {
		t.Errorf("界面不得显示为全通过：%q", texts)
	}
	// 缺失字段（null）必须显示为“未采集”，不能显示成 0。
	if !strings.Contains(texts, "未采集") {
		t.Errorf("partial 缺失字段应显示“未采集”：%q", texts)
	}
	if strings.Contains(texts, "notIndexed 0") || strings.Contains(texts, "total 0") {
		t.Errorf("缺失字段不得显示为 0：%q", texts)
	}
}

// TestReportParametersMatchSchema 验证参数表单字段与契约 flags 及默认值一致。
func TestReportParametersMatchSchema(t *testing.T) {
	reg := contracts.NewRegistry()
	spec, ok := reg.Lookup("cli.report")
	if !ok {
		t.Fatal("契约缺少 report 操作")
	}
	form, err := ui.NewParamForm(spec)
	if err != nil {
		t.Fatalf("生成参数表单失败: %v", err)
	}

	var schema struct {
		Flags []struct {
			Name    string `json:"name"`
			Type    string `json:"type"`
			Default string `json:"default"`
		} `json:"flags"`
	}
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		t.Fatalf("解析契约 flags 失败: %v", err)
	}
	if len(schema.Flags) == 0 {
		t.Fatal("契约 report 必须有 flags")
	}
	if len(form.Fields) != len(schema.Flags) {
		t.Fatalf("表单字段数 %d 与契约 flags 数 %d 不一致", len(form.Fields), len(schema.Flags))
	}
	for i, flag := range schema.Flags {
		field := form.Fields[i]
		wantName := strings.TrimPrefix(flag.Name, "--")
		if field.Name != wantName {
			t.Errorf("第 %d 个字段名应为 %q，实际 %q", i, wantName, field.Name)
		}
		if field.Kind != flag.Type {
			t.Errorf("字段 %q 类型应为 %q，实际 %q", field.Name, flag.Type, field.Kind)
		}
		if field.Default != flag.Default {
			t.Errorf("字段 %q 默认值应为 %q，实际 %q", field.Name, flag.Default, field.Default)
		}
	}

	// 表单渲染后应显示每个字段的标题与默认值。
	tt := mygoui.NewTester(form.Render, 900, 800)
	texts := strings.Join(tt.Texts(), "\n")
	for _, field := range form.Fields {
		if !strings.Contains(texts, field.Name) {
			t.Errorf("参数表单缺少字段 %q：%q", field.Name, texts)
		}
	}

	// 提交表单应产出只包含默认值的 JSON 参数。
	runner := &fakeReportRunner{result: contracts.Result{Status: contracts.StatusEmpty}}
	if err := form.Submit(context.Background(), runner, demoScope(1)); err != nil {
		t.Fatalf("提交参数表单失败: %v", err)
	}
	if runner.last.Operation != "report" {
		t.Errorf("提交操作应为 report，实际 %q", runner.last.Operation)
	}
	if runner.last.Scope != demoScope(1) {
		t.Errorf("提交作用域应为站点 1，实际 %+v", runner.last.Scope)
	}
	var params map[string]any
	if err := json.Unmarshal(runner.last.Params, &params); err != nil {
		t.Fatalf("提交参数不是合法 JSON: %v", err)
	}
	for _, field := range form.Fields {
		if _, ok := params[field.Name]; !ok {
			t.Errorf("提交参数缺少字段 %q：%v", field.Name, params)
		}
	}
}

// TestEventLogBounded 验证长任务的流式日志有界，且模型文本不改变任务状态。
func TestEventLogBounded(t *testing.T) {
	sites := &fakeSiteSource{sites: demoSites(), status: ui.StatusReady}
	tasks := &fakeTaskSource{
		tasks: []ui.Task{{
			ID: "job-long", SiteID: 1, Goal: "演示长任务", State: contracts.JobRunning,
			Text: "模型声称已完成", CompletionFrom: "store",
		}},
		status: ui.StatusReady,
	}
	events := &fakeEventSource{}
	for seq := int64(1); seq <= int64(ui.MaxEventRows)+50; seq++ {
		events.events = append(events.events, ui.JobEvent{JobID: "job-long", Seq: seq, Kind: "tick"})
	}
	shell := ui.NewShell(ui.Deps{Sites: sites, Tasks: tasks, Events: events})
	if err := shell.SelectSite(context.Background(), 1); err != nil {
		t.Fatalf("选择站点失败: %v", err)
	}
	if err := shell.SelectTask(context.Background(), "job-long"); err != nil {
		t.Fatalf("选择任务失败: %v", err)
	}
	v := shell.View()
	if len(v.Events) != ui.MaxEventRows {
		t.Fatalf("事件日志应有界为 %d，实际 %d", ui.MaxEventRows, len(v.Events))
	}
	if v.Cursor != int64(ui.MaxEventRows)+50 {
		t.Errorf("游标应推进到最新序号，实际 %d", v.Cursor)
	}
	// 模型文本不能把运行中的任务显示成完成。
	if v.Task == nil || v.Task.State != contracts.JobRunning {
		t.Fatalf("任务状态应仍为 running，实际 %+v", v.Task)
	}
}

// TestPanelsDistinguishStates 验证 loading/empty/error/offline/dependency_missing 的区分。
func TestPanelsDistinguishStates(t *testing.T) {
	cases := []struct {
		status ui.LoadStatus
		want   string
	}{
		{ui.StatusLoading, "加载中"},
		{ui.StatusEmpty, "无数据"},
		{ui.StatusError, "加载失败"},
		{ui.StatusOffline, "离线"},
		{ui.StatusDependencyMissing, "依赖缺失"},
		{ui.StatusWaitingApproval, "等待审批"},
		{ui.StatusPartial, "部分数据"},
	}
	for _, tc := range cases {
		if got := ui.StatusLabel(tc.status); got != tc.want {
			t.Errorf("%s 的标签应为 %q，实际 %q", tc.status, tc.want, got)
		}
	}
	// 未知状态不得折算为就绪。
	if got := ui.StatusLabel(ui.LoadStatus("weird")); got == "就绪" {
		t.Errorf("未知状态不得显示为就绪")
	}

	// 缺依赖时站点面板必须显示 dependency_missing，而不是空列表伪装成无数据。
	shell := ui.NewShell(ui.Deps{})
	tt := mygoui.NewTester(shell.Render, 900, 600)
	if !tt.HasText("依赖缺失") {
		t.Errorf("缺站点源时应显示依赖缺失：%q", tt.Texts())
	}
}

// TestTaskPagination 验证任务长列表按页展示，不会一屏铺开全部任务。
func TestTaskPagination(t *testing.T) {
	sites := &fakeSiteSource{sites: demoSites(), status: ui.StatusReady}
	var tasks []ui.Task
	for i := 0; i < ui.TaskPageSize+3; i++ {
		tasks = append(tasks, ui.Task{
			ID: "job-" + itoa(i), SiteID: 1, Goal: "演示任务 " + itoa(i),
			State: contracts.JobRunning,
		})
	}
	src := &fakeTaskSource{tasks: tasks, status: ui.StatusReady}
	shell := ui.NewShell(ui.Deps{Sites: sites, Tasks: src, Events: &fakeEventSource{}})
	if err := shell.SelectSite(context.Background(), 1); err != nil {
		t.Fatalf("选择站点失败: %v", err)
	}
	shell.NavTo(ui.PanelTasks)
	tt := mygoui.NewTester(shell.Render, 1000, 2400)
	if !tt.HasText("第 1 / 2 页") {
		t.Errorf("应显示分页：%q", tt.Texts())
	}
	if err := tt.Click("下一页"); err != nil {
		t.Fatalf("翻页失败: %v", err)
	}
	if !tt.HasText("第 2 / 2 页") {
		t.Errorf("应翻到第二页：%q", tt.Texts())
	}
}

// TestReportTableRendering 验证对象数组渲染为列一致的表格，而不是 Go map 字符串。
func TestReportTableRendering(t *testing.T) {
	body := `{"status":"complete","rows":[
		{"query":"演示关键词","clicks":12,"ctr":0.5,"page":"https://demo-a.example/a"},
		{"query":"演示关键词二","clicks":8,"ctr":0.4,"page":"https://demo-a.example/b"}
	],"summary":{"indexed":2}}`
	view := ui.BuildReportView(contracts.Result{
		Data:   json.RawMessage(body),
		Status: contracts.StatusComplete,
	})
	if len(view.Tables) != 2 {
		t.Fatalf("应生成两张表（rows/summary），实际 %d", len(view.Tables))
	}
	var rows *ui.ReportTable
	for i := range view.Tables {
		if view.Tables[i].Key == "rows" {
			rows = &view.Tables[i]
		}
	}
	if rows == nil {
		t.Fatal("缺少 rows 表")
	}
	wantColumns := []string{"query", "page", "clicks", "ctr"}
	if strings.Join(rows.Columns, ",") != strings.Join(wantColumns, ",") {
		t.Errorf("列顺序应为 %v，实际 %v", wantColumns, rows.Columns)
	}
	if len(rows.Rows) != 2 || rows.Total != 2 {
		t.Fatalf("rows 表应有 2 行，实际 rows=%d total=%d", len(rows.Rows), rows.Total)
	}
	tt := mygoui.NewTester(view.Render, 900, 600)
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"演示关键词", "12", "rows", "summary"} {
		if !strings.Contains(texts, want) {
			t.Errorf("表格缺少 %q：%q", want, texts)
		}
	}
	if strings.Contains(texts, "map[") {
		t.Errorf("不得把 Go map 直接倾倒到界面：%q", texts)
	}
}

// TestSiteLoadErrorIsActionable 验证网络失败时给出可读原因与重试入口。
func TestSiteLoadErrorIsActionable(t *testing.T) {
	shell := ui.NewShell(ui.Deps{Sites: &fakeSiteSource{
		status: ui.StatusError,
		err:    errors.New(`provider_unavailable: GSC sites 网络请求失败: Get "https://www.googleapis.com/webmasters/v3/sites": EOF`),
	}})
	shell.NavTo(ui.PanelSites)
	tt := mygoui.NewTester(shell.Render, 1180, 760)
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"无法连接 Google", "网络或代理不可用", "重试"} {
		if !strings.Contains(texts, want) {
			t.Errorf("失败状态缺少 %q：%q", want, texts)
		}
	}
	if strings.Contains(texts, "provider_unavailable:") {
		t.Errorf("原始上游错误不应直接铺在标题区：%q", texts)
	}
}

// itoa 避免为测试引入额外依赖。
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf []byte
	for i > 0 {
		buf = append([]byte{byte('0' + i%10)}, buf...)
		i /= 10
	}
	return string(buf)
}
