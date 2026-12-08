package ui

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
)

// pagingAutomation 是分页用例的自动化任务源：只提供任务列表，调度与预设留空。
type pagingAutomation struct {
	tasks []automation.Task
}

func (f *pagingAutomation) Presets() []automation.Workflow { return nil }

func (f *pagingAutomation) List() []automation.Task { return f.tasks }

func (f *pagingAutomation) ListForSite(string) []automation.Task { return f.tasks }

func (f *pagingAutomation) Get(string) (automation.Task, bool) { return automation.Task{}, false }

func (f *pagingAutomation) Start(context.Context, Site, string) (automation.Task, error) {
	return automation.Task{}, nil
}

func (f *pagingAutomation) SetOnChange(func()) {}

func (f *pagingAutomation) ListSchedules() []automation.Schedule { return nil }

func (f *pagingAutomation) AddSchedule(Site, string, string, int, int) error { return nil }

func (f *pagingAutomation) ToggleSchedule(string, bool) {}

func (f *pagingAutomation) EnsureScheduler() {}

func (f *pagingAutomation) StopScheduler() {}

// newAutomationPanel 造一个 200 条任务的面板：前 10 条运行中、接下来 40 条失败、
// 其余已完成，这样三个筛选组分别有 10 / 40 / 150 条，便于验证分组与分页的交叉。
// 行内容用 SiteLabel 的 "site-NNN · " 前缀区分：详情卡只显示裸 SiteLabel，
// 因此带 " · " 的串只可能来自列表行，不会与详情串混淆。
func newAutomationPanel(t *testing.T) (opsJourney, *pagingAutomation) {
	t.Helper()
	source := &pagingAutomation{tasks: make([]automation.Task, 0, 200)}
	for i := 0; i < 200; i++ {
		status := automation.StatusComplete
		switch {
		case i < 10:
			status = automation.StatusRunning
		case i < 50:
			status = automation.StatusFailed
		}
		id := fmt.Sprintf("task-%03d", i)
		source.tasks = append(source.tasks, automation.Task{
			ID:        id,
			Title:     id,
			SiteLabel: fmt.Sprintf("site-%03d", i),
			Status:    status,
			CreatedAt: time.Date(2026, 12, 1, 9, 0, i%60, 0, time.UTC),
		})
	}
	journey := newOpsJourney(t, PanelAutomation, Deps{Automation: source})
	// 统计卡+调度区+预设+20 行列表把翻页条顶到 y≈2900，点击需要它落在窗口内。
	journey.SetSize(1280, 3200)
	journey.Frame()
	return journey, source
}

// clickSegment 点筛选段控件里的某一项：段项是 radio，靠角色 + 名字定位，
// 避免与统计卡上的同名文本（"失败"/"已完成"）撞名。
func (v opsJourney) clickSegment(label string) {
	v.t.Helper()
	radio, ok := v.AccessByRole(ui.RoleRadio, label)
	if !ok {
		v.t.Fatalf("找不到筛选段 %q", label)
	}
	v.ClickAt(radio.Bounds.X+radio.Bounds.W/2, radio.Bounds.Y+radio.Bounds.H/2)
	v.Frame()
}

// nextPage 点一次"下一页"并渲染一帧：点击在渲染期被消费，内容要下一帧才更新。
func (v opsJourney) nextAutoPage() {
	v.t.Helper()
	if err := v.Click("任务列表下一页"); err != nil {
		v.t.Fatalf("点击下一页失败：%v", err)
	}
	v.Frame()
}

// lastPage 逐页翻到末页。
func (v opsJourney) lastAutoPage() {
	v.t.Helper()
	for v.s.autoPage.page < v.s.autoPage.lastPage() {
		v.nextAutoPage()
	}
}

// 200 条任务：首页 20 行、第 2 页换一批、末页窗口落在 [180,200)。
func TestAutomationTaskListPaginates(t *testing.T) {
	v, _ := newAutomationPanel(t)

	if start, end := v.s.autoPage.Window(); start != 0 || end != 20 {
		t.Fatalf("首页窗口 = [%d,%d)，期望 [0,20)", start, end)
	}
	if !v.HasText("200 条 · 第 1 / 10 页") {
		t.Fatal("首页未显示总条数与页码")
	}
	if !v.HasText("site-000 · ") || v.HasText("site-020 · ") {
		t.Fatal("首页渲染的行不在 [0,20) 窗口内")
	}

	v.nextAutoPage()
	if start, end := v.s.autoPage.Window(); start != 20 || end != 40 {
		t.Fatalf("第 2 页窗口 = [%d,%d)，期望 [20,40)", start, end)
	}
	if v.HasText("site-000 · ") || !v.HasText("site-020 · ") || !v.HasText("site-039 · ") {
		t.Fatal("第 2 页没有换成 [20,40) 的行")
	}
	if v.HasText("site-040 · ") {
		t.Fatal("第 2 页渲染到了窗口之外的行")
	}
	if !v.HasText("200 条 · 第 2 / 10 页") {
		t.Fatal("翻页后页码没有更新")
	}

	v.lastAutoPage()
	if start, end := v.s.autoPage.Window(); start != 180 || end != 200 {
		t.Fatalf("末页窗口 = [%d,%d)，期望 [180,200)", start, end)
	}
	if !v.HasText("site-199 · ") || v.HasText("site-179 · ") {
		t.Fatal("末页渲染的行不在 [180,200) 窗口内")
	}
	if !v.HasText("200 条 · 第 10 / 10 页") {
		t.Fatal("末页页码显示错误")
	}
}

// 切筛选组必须回到第 1 页：先在第 3 页，切到只有 3 页的"失败"组，
// 若不复位就会停在空页上（列表空白 + 页码 3/3）。
func TestAutomationFilterResetsPage(t *testing.T) {
	v, _ := newAutomationPanel(t)

	v.nextAutoPage()
	v.nextAutoPage()
	if start, end := v.s.autoPage.Window(); start != 40 || end != 60 {
		t.Fatalf("切筛选前窗口 = [%d,%d)，期望 [40,60)", start, end)
	}

	v.clickSegment("失败")
	if got := v.s.automationFilter; got != 3 {
		t.Fatalf("筛选组 = %d，期望 3（失败）", got)
	}
	if v.s.autoPage.page != 0 {
		t.Fatalf("切筛选组后页码 = %d，期望复位到 0", v.s.autoPage.page)
	}
	if start, end := v.s.autoPage.Window(); start != 0 || end != 20 {
		t.Fatalf("切筛选组后窗口 = [%d,%d)，期望 [0,20)", start, end)
	}
	if !v.HasText("40 条 · 第 1 / 2 页") {
		t.Fatal("切筛选组后页码或总条数没有刷新")
	}
	if !v.HasText("site-010 · ") || v.HasText("site-000 · ") {
		t.Fatal("失败组应从 task-010 开始，列表里不该出现全部组的首行")
	}
}

// 末页不满一页：150 条已完成任务 → 8 页，第 8 页只有 10 行（[140,150)）。
func TestAutomationLastPageRowsPartial(t *testing.T) {
	v, _ := newAutomationPanel(t)

	v.clickSegment("已完成")
	if got := v.s.automationFilter; got != 2 {
		t.Fatalf("筛选组 = %d，期望 2（已完成）", got)
	}
	v.lastAutoPage()
	start, end := v.s.autoPage.Window()
	if start != 140 || end != 150 {
		t.Fatalf("末页窗口 = [%d,%d)，期望 [140,150) 即 10 行", start, end)
	}
	// 已完成组是 task-050..task-199 共 150 条：末页窗口 [140,150) 对应 task-190..task-199。
	if !v.HasText("site-190 · ") || !v.HasText("site-199 · ") || v.HasText("site-189 · ") {
		t.Fatal("末页渲染的行不在已完成组的 [140,150) 窗口内")
	}
	if !v.HasText("150 条 · 第 8 / 8 页") {
		t.Fatal("末页页码显示错误")
	}
}

// compact 与宽屏共用同一个窗口：只是布局变了，页码不能跳。
func TestAutomationLayoutSwitchKeepsPage(t *testing.T) {
	v, _ := newAutomationPanel(t)

	v.nextAutoPage()
	v.nextAutoPage()
	if v.s.autoPage.page != 2 {
		t.Fatalf("翻页后页码 = %d，期望 2", v.s.autoPage.page)
	}

	v.SetSize(320, 1400)
	v.Frame()
	if v.s.autoPage.page != 2 {
		t.Fatalf("切到 compact 后页码 = %d，期望仍是 2", v.s.autoPage.page)
	}
	if start, end := v.s.autoPage.Window(); start != 40 || end != 60 {
		t.Fatalf("compact 下窗口 = [%d,%d)，期望与宽屏一致 [40,60)", start, end)
	}
	if !v.HasText("site-040 · ") || v.HasText("site-020 · ") {
		t.Fatal("compact 布局渲染的行与宽屏不是同一个窗口")
	}

	v.SetSize(1280, 3200)
	v.Frame()
	if v.s.autoPage.page != 2 {
		t.Fatalf("切回宽屏后页码 = %d，期望仍是 2", v.s.autoPage.page)
	}
	if start, end := v.s.autoPage.Window(); start != 40 || end != 60 {
		t.Fatalf("切回宽屏后窗口 = [%d,%d)，期望 [40,60)", start, end)
	}
}
