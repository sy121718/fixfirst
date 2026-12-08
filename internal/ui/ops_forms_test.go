package ui

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/rank"
)

type opsDemoSites []Site

func (sites opsDemoSites) ListSites(context.Context) ([]Site, LoadStatus, error) {
	return sites, StatusReady, nil
}

// opsJourney 使用真实桌面渲染与点击，只接入内存中的业务依赖。
type opsJourney struct {
	*ui.Tester
	t *testing.T
	s *Shell
}

func newOpsJourney(t *testing.T, panel string, dep Deps) opsJourney {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	dep.Sites = opsDemoSites{{ID: 1, Key: "a", Label: "演示站 A"}, {ID: 2, Key: "b", Label: "演示站 B"}}
	s := NewShell(dep)
	if err := s.LoadSites(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.siteCacheAt = time.Now()
	s.NavTo(panel)
	v := opsJourney{ui.NewTester(s.Render, 1280, 800), t, s}
	// 自动化与警报的数据走后端快照：先等首屏落地，用例才好按同步语义断言。
	switch panel {
	case PanelAutomation:
		waitSnapshot(t, v.Tester, &s.autoSnap)
	case PanelAlerts:
		waitSnapshot(t, v.Tester, &s.alertsSnap)
	}
	return v
}

// waitSnapshot 渲染到快照落地（成功或失败），其余面板不涉及快照时不会被调用。
func waitSnapshot[T any](t *testing.T, tt *ui.Tester, st *snapshotState[T]) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if snapshotSettled(st) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("快照未在预算内落地")
}

func (v opsJourney) click(label string) {
	v.t.Helper()
	if err := v.Click(label); err != nil {
		v.t.Fatalf("点击 %s 失败：%v", label, err)
	}
	v.Frame()
}

func (v opsJourney) fill(label, value string) {
	v.t.Helper()
	field, ok := v.AccessByRole(ui.RoleTextField, label)
	if !ok {
		v.t.Fatalf("找不到输入框 %s", label)
	}
	r := field.Bounds
	v.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	v.Key(ui.Cmd, ui.KeyA)
	v.Type(value)
	v.Frame()
}

func (v opsJourney) button(label string, disabled bool) ui.Rect {
	v.t.Helper()
	b, ok := v.AccessByRole(ui.RoleButton, label)
	if !ok || b.Disabled != disabled {
		v.t.Fatalf("按钮 %q 应存在且 disabled=%v，实际 %+v", label, disabled, b)
	}
	return b.Bounds
}

func (v opsJourney) waitFor(ready func() bool) {
	v.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			v.t.Fatal("假任务没有返回")
		}
		time.Sleep(time.Millisecond)
	}
	v.Frame()
}

type opsRankStub struct {
	RankSource
	words     map[string][]rank.Keyword
	addErr    error
	duplicate bool
	adds      int
	check     func(context.Context, string) ([]rank.Check, string, error)
}

func (f *opsRankStub) ListKeywords(key string) []rank.Keyword { return f.words[key] }
func (f *opsRankStub) Latest(string) (rank.Check, bool)       { return rank.Check{}, false }
func (f *opsRankStub) Previous(string) (rank.Check, bool)     { return rank.Check{}, false }
func (f *opsRankStub) AddKeyword(site Site, phrase, country, device string) (bool, error) {
	f.adds++
	if f.addErr != nil || f.duplicate {
		return false, f.addErr
	}
	f.words[site.Key] = append(f.words[site.Key], rank.Keyword{Phrase: phrase, Country: country, Device: device})
	return true, nil
}
func (f *opsRankStub) CheckSite(ctx context.Context, key string) ([]rank.Check, string, error) {
	return f.check(ctx, key)
}

func TestOpsRankKeywordJourney(t *testing.T) {
	f := &opsRankStub{words: map[string][]rank.Keyword{}}
	v := newOpsJourney(t, PanelRankings, Deps{Rankings: f})
	v.button("付费检查排名", true)
	if v.HasText("保存关键词") || v.HasText("确认付费并检查") {
		t.Fatal("列表页不应平铺编辑表单")
	}
	v.click("新增关键词")
	v.SetSize(320, 568)
	v.click("保存关键词")
	if !v.HasText("关键词不能为空") || f.adds != 0 {
		t.Fatal("空关键词不应写入")
	}
	v.fill("关键词", "演示词")
	v.click("日本")
	v.click("桌面")
	f.duplicate = true
	v.click("保存关键词")
	if !v.HasText("关键词已存在") {
		t.Fatal("缺少重复关键词反馈")
	}
	f.duplicate, f.addErr = false, errors.New("模拟写入失败")
	v.click("保存关键词")
	if !v.HasText("模拟写入失败") || !v.s.actionOpen(rankKeywordAction) {
		t.Fatal("写入错误必须保留草稿与反馈")
	}
	f.addErr = nil
	v.click("保存关键词")
	v.SetSize(1280, 800)
	if v.s.actionOpen(rankKeywordAction) || !v.HasText("日本 · 桌面") || len(f.words["a"]) != 1 {
		t.Fatalf("重试成功没有返回站点关键词列表：%+v", f.words)
	}
	kw := f.words["a"][0]
	if kw.Phrase != "演示词" || kw.Country != "jp" || kw.Device != "desktop" {
		t.Fatalf("写入的设备、国家或草稿错误：%+v", kw)
	}
	v.button("付费检查排名", false)
	v.click("新增关键词")
	if input, _ := v.AccessByRole(ui.RoleTextField, "关键词"); input.Value != "" {
		t.Fatalf("新操作沿用了刚才的关键词：%q", input.Value)
	}
	v.click("取消")
}

func TestOpsPaidRankJourney(t *testing.T) {
	starts, finish := make(chan string, 4), make(chan error, 4)
	f := &opsRankStub{words: map[string][]rank.Keyword{"a": {{Phrase: "A词"}}, "b": {{Phrase: "B词"}}}}
	f.check = func(ctx context.Context, key string) ([]rank.Check, string, error) {
		starts <- key
		select {
		case err := <-finish:
			return []rank.Check{{}}, "0.031", err
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case <-t.Context().Done():
			return nil, "", t.Context().Err()
		}
	}
	v := newOpsJourney(t, PanelRankings, Deps{Rankings: f})
	const consent, submit = "我确认本次检查会产生 DataForSEO 费用", "确认付费并检查"
	open := func() {
		t.Helper()
		v.click("付费检查排名")
		button := v.button(submit, true)
		v.ClickAt(button.X+button.W/2, button.Y+button.H/2)
		if v.s.rankSnapshot(v.s.currentSite.Key).running || len(starts) != 0 {
			t.Fatal("没有明确勾选费用时不能发起任何付费请求")
		}
		if box, ok := v.AccessByRole(ui.RoleCheckBox, consent); !ok || box.Checked || !v.HasText("预计 $0.02 USD") {
			t.Fatal("每次都必须显示本次费用且默认不授权")
		}
	}
	run := func(key string) {
		t.Helper()
		v.click(consent)
		v.button(submit, false)
		v.click(submit)
		select {
		case got := <-starts:
			if got != key {
				t.Fatalf("账单站点 = %q，期望 %q", got, key)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("已确认提交，但没有发起假检查")
		}
	}
	switchSite := func(id int64) {
		t.Helper()
		if err := v.s.SelectSite(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		v.Frame()
	}
	open()
	v.SetSize(320, 568)
	v.click(consent)
	v.button(submit, false)
	v.click("取消")
	v.SetSize(1280, 800)
	open()
	v.click(consent)
	switchSite(2)
	open()
	run("b")
	finish <- errors.New("演示服务失败")
	v.waitFor(func() bool { return !v.s.rankSnapshot("b").running })
	if !v.HasText("检查失败：演示服务失败") || !v.s.actionOpen(rankCheckAction) {
		t.Fatal("异步失败应保留检查弹窗")
	}
	v.button(submit, true)
	run("b")
	switchSite(1)
	open()
	finish <- nil
	v.waitFor(func() bool { return !v.s.rankSnapshot("b").running })
	if !v.s.actionOpen(rankCheckAction) || v.HasText("费用 0.031 USD") {
		t.Fatal("站点 B 的迟到响应不应关闭站点 A 的弹窗或泄漏费用结果")
	}
	run("a")
	finish <- nil
	v.waitFor(func() bool { return !v.s.rankSnapshot("a").running })
	if v.s.actionOpen(rankCheckAction) || !v.HasText("已检查 1 个关键词，费用 0.031 USD") {
		t.Fatal("成功后应关闭当前检查弹窗并显示本站结果")
	}
	open()
}

type opsScheduleStub struct {
	fakeLocalAutomation
	schedules []automation.Schedule
	addErr    error
	adds      int
	started   string
}

func (f *opsScheduleStub) Presets() []automation.Workflow { return automation.Workflows()[:2] }
func (f *opsScheduleStub) Start(_ context.Context, _ Site, id string) (automation.Task, error) {
	f.started = id
	return automation.Task{ID: "demo-task"}, nil
}
func (f *opsScheduleStub) ListSchedules() []automation.Schedule { return f.schedules }
func (f *opsScheduleStub) AddSchedule(site Site, workflowID, frequency string, hour, minute int) error {
	f.adds++
	if f.addErr != nil {
		return f.addErr
	}
	f.schedules = append(f.schedules, automation.Schedule{ID: "demo-plan", SiteKey: site.Key, SiteLabel: site.Label,
		WorkflowID: workflowID, WorkflowTitle: "演示计划", Frequency: frequency, Hour: hour, Minute: minute, Enabled: true})
	return nil
}
func (f *opsScheduleStub) ToggleSchedule(id string, enabled bool) {
	if f.schedules[0].ID == id {
		f.schedules[0].Enabled = enabled
	}
}

func TestOpsScheduleJourney(t *testing.T) {
	f := &opsScheduleStub{}
	v := newOpsJourney(t, PanelAutomation, Deps{Automation: f})
	if v.HasText("保存计划") {
		t.Fatal("计划表单不应常驻列表")
	}
	v.click("运行 每日搜索机会检查")
	if f.started != "daily-opportunities" || f.adds != 0 {
		t.Fatal("预设应立即运行而不是创建计划")
	}
	v.click("创建计划")
	v.click("每日搜索机会检查")
	v.click("索引覆盖检查")
	v.click("每周一")
	v.fill("运行时间", "26:90")
	v.click("保存计划")
	if f.adds != 0 || !v.HasText("请输入有效的运行时间") {
		t.Fatal("非法时间不应默认为另一个时间写入")
	}
	v.fill("运行时间", "18:45")
	f.addErr = errors.New("演示保存失败")
	v.click("保存计划")
	if !v.HasText("演示保存失败") || !v.s.actionOpen(scheduleCreateAction) {
		t.Fatal("写入失败应保留表单")
	}
	f.addErr = nil
	v.click("保存计划")
	if v.s.actionOpen(scheduleCreateAction) || len(f.schedules) != 1 || f.adds != 2 {
		t.Fatalf("重试未按预期写一次：%+v", f)
	}
	p := f.schedules[0]
	if p.SiteKey != "a" || p.WorkflowID != "index-health" || p.Frequency != "weekly" || p.Hour != 18 || p.Minute != 45 {
		t.Fatalf("草稿参数丢失：%+v", p)
	}
	v.click("暂停")
	if f.schedules[0].Enabled {
		t.Fatal("暂停未生效")
	}
	v.click("启用")
	if !f.schedules[0].Enabled {
		t.Fatal("恢复未生效")
	}
	v.click("创建计划")
	v.fill("运行时间", "07:30")
	v.click("取消")
	v.click("放弃修改")
	if f.adds != 2 || v.s.actionOpen(scheduleCreateAction) {
		t.Fatal("丢弃草稿不应写入")
	}
}

func TestOpsCommandDrawerJourney(t *testing.T) {
	v := newOpsJourney(t, PanelCapabilities, Deps{})
	started, finish := make(chan []string, 1), make(chan struct{})
	v.s.commandRunner = func(args []string, stdout, stderr io.Writer) int {
		started <- args
		select {
		case <-finish:
		case <-t.Context().Done():
		}
		io.WriteString(stdout, "演示 stdout")
		io.WriteString(stderr, "演示审批提示\n"+strings.Repeat("A", 20100))
		return 7
	}
	if v.HasText("运行命令") {
		t.Fatal("命令输入不应平铺到目录")
	}
	v.fill("搜索能力", "不可能命中此测试词")
	v.click("筛选能力类型")
	v.click("报告")
	if !v.HasText("没有匹配的能力") || v.s.capabilitySurface != 2 {
		t.Fatal("目录搜索与类型筛选应直接作用于列表")
	}
	v.click("打开命令台")
	if dialog, ok := v.AccessByRole(ui.RoleDialog, "兼容命令台"); !ok || dialog.Bounds.X <= 0 || dialog.Bounds.X+dialog.Bounds.W != 1280 {
		t.Fatalf("命令台不是右侧抽屉：%+v", dialog)
	}
	v.button("运行命令", true)
	v.fill("CLI 命令", `status "demo site"`)
	v.click("运行命令")
	select {
	case args := <-started:
		if !slices.Equal(args, []string{"status", "demo site"}) {
			t.Fatalf("CLI 参数改变：%q", args)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("点击未调用假 CLI")
	}
	v.button("运行命令", true)
	v.click("关闭")
	if _, running := v.s.commandSnapshot(); !running || v.s.actionOpen(commandConsoleAction) {
		t.Fatal("运行中关闭应只隐藏抽屉")
	}
	close(finish)
	v.waitFor(func() bool { _, running := v.s.commandSnapshot(); return !running })
	v.click("打开命令台")
	if !v.HasText("退出码 7\n演示 stdout\n[stderr]\n演示审批提示") || !v.HasText("…（输出已截断）") {
		t.Fatal("重新打开没有看到原退出码、标准错误与截断输出")
	}
	v.SetSize(320, 568)
	v.click("关闭")
	v.click("筛选能力类型")
	v.click("Skill")
	if v.s.capabilitySurface != 6 {
		t.Fatal("窄屏也应能点到最后一个能力类型")
	}
	v.click("打开命令台")
	v.click("关闭")
}
