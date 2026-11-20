package ui

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/seoteam"
	"mygo-seo/internal/sitefile"
)

// 只使用临时工作区和内存假模型。负责人、模型与用量都从真实的落账事件回看。
type aiFixtureModel func(context.Context, string, string, string) (seoteam.Reply, error)

func (f aiFixtureModel) Chat(ctx context.Context, p, system, user string) (seoteam.Reply, error) {
	return f(ctx, p, system, user)
}

func aiJourneyFixture(t *testing.T) (*Shell, Deps, *atomic.Int32) {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	db, err := localdb.Open(filepath.Join(t.TempDir(), "team-fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	calls := new(atomic.Int32)
	dep := Deps{Sites: auditDemoSites{
		{WorkspaceID: 31, ID: 9, Key: "https://example.test/shop/", Label: "演示商店", Domain: "https://example.test/shop/"},
		{WorkspaceID: 31, ID: 10, Key: "sc-domain:example.test", Label: "同域属性", Domain: "sc-domain:example.test"},
	}, OpenWorkspaceDB: func() (*sql.DB, error) { return db, nil }, TeamProfiles: func() ([]teamProfileOption, error) {
		return []teamProfileOption{{ID: "first", Label: "演示模型 A"}, {ID: "second", Label: "演示模型 B"}}, nil
	},
		TeamEvidence: func(ctx context.Context, site Site, days int, kind, target string) ([]seoteam.Evidence, error) {
			scope := aiScope(site)
			return []seoteam.Evidence{{ID: "E1", Kind: "gsc", Scope: scope, Target: scope.SiteKey, Summary: "clicks=18; impressions=60"}, {ID: "E2", Kind: "audit", Scope: scope, Target: "audit-fixture", Summary: "checked=4; errors=1"}}, nil
		}, TeamModel: aiFixtureModel(func(ctx context.Context, p, system, user string) (seoteam.Reply, error) {
			calls.Add(1)
			if strings.Contains(user, "example.test") || strings.Contains(user, "私有定位") {
				return seoteam.Reply{}, errors.New("本地定位不应外发")
			}
			switch {
			case strings.Contains(system, "你是独立 SEO 复核员") && p == "second":
				return seoteam.Reply{Text: `{"reviews":[{"id":"S1","decision":"accept"},{"id":"T1","decision":"insufficient"}]}`, Model: "actual-b"}, nil
			case p == "first":
				return seoteam.Reply{Text: `{"findings":[{"kind":"fact","point":"observed","priority":"high","evidence_ids":["E1"]}]}`, Model: "actual-a", InputTokens: new(7)}, nil
			case p == "second":
				return seoteam.Reply{Text: `{"findings":[{"kind":"recommendation","point":"check_coverage","evidence_ids":["E2"]}]}`, Model: "actual-b"}, nil
			default:
				return seoteam.Reply{}, errors.New("未授权模型")
			}
		})}
	s := NewShell(dep)
	if err := s.LoadSites(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.NavTo(PanelAI)
	s.aiWork.mode = 1
	return s, dep, calls
}

func aiJourneyTester(s *Shell, w, h int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { ui.Column(c).FillWidth().Padding(10).Gap(6).Children(func() { s.renderPanel(c) }) })
	}, w, h)
}

func aiJourneySelect(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	for _, step := range []struct {
		role  ui.Role
		label string
	}{{ui.RolePopUpButton, label}, {ui.RoleOption, value}} {
		item, ok := tt.AccessByRole(step.role, step.label)
		if !ok {
			t.Fatalf("没有可选控件 %q，文本：%q", step.label, tt.Texts())
		}
		r := item.Bounds
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
	}
}

func aiJourneyConfig(t *testing.T, tt *ui.Tester, team bool) {
	t.Helper()
	auditClick(t, tt, "配置并核对分析")
	requireSettingsButton(t, tt, "DSH Team（不可启用）", true)
	if !tt.HasText("不可启动或发送本站数据") {
		t.Fatal("缺少 DSH 实际未联调的原因")
	}
	requireSettingsButton(t, tt, "核对发送内容", true)
	if team {
		auditClick(t, tt, "原生团队")
		aiJourneySelect(t, tt, "搜索分析员的模型配置", "演示模型 A [first]")
		aiJourneySelect(t, tt, "技术分析员的模型配置", "演示模型 B [second]")
		aiJourneySelect(t, tt, "独立复核员的模型配置", "演示模型 B [second]")
	} else {
		aiJourneySelect(t, tt, "分析员的模型配置", "演示模型 A [first]")
	}
	auditClick(t, tt, "核对发送内容")
}

const aiAgree = "我同意发送以上问题和摘要，并接受本次调用可能产生的未知费用"

func TestAIWorkspaceClickRunAndReplay(t *testing.T) {
	s, dep, calls := aiJourneyFixture(t)
	s.showSiteEvidence(s.sites[0], "query", "私有定位")
	tt := aiJourneyTester(s, 1060, 1200)
	auditClick(t, tt, "用 AI 分析所选行")
	if calls.Load() != 0 || !tt.HasText("准备本站分析") || !tt.HasText("私有定位") {
		t.Fatalf("只读准备未绑定目标：%v", tt.Texts())
	}
	aiJourneyConfig(t, tt, true)
	waitSettingsText(t, tt, "clicks=18")
	if calls.Load() != 0 || !tt.HasText("最多 3 次模型调用") || !tt.HasText("演示模型 B") {
		t.Fatal("审阅未准确披露调用范围")
	}
	requireSettingsButton(t, tt, "确认费用并开始分析", true)
	auditClick(t, tt, aiAgree)
	auditClick(t, tt, "确认费用并开始分析")
	waitSettingsText(t, tt, "调用尝试 3 / 已准许 3")
	if calls.Load() != 3 {
		t.Fatalf("调用数=%d", calls.Load())
	}
	id := s.aiWork.runID
	if id == "" {
		t.Fatal("详情未连接原始 run ID")
	}
	auditClick(t, tt, "打开成员会话 technical")
	waitSettingsText(t, tt, "实际模型：actual-b")
	waitSettingsText(t, tt, "输入 tokens：未提供")
	auditClick(t, tt, "查看任务板")
	waitSettingsText(t, tt, "输入来自：search")
	auditClick(t, tt, "查看依赖链")
	auditClick(t, tt, "放大链路")
	waitSettingsText(t, tt, "120%")
	auditClick(t, tt, "适配画布")
	auditClick(t, tt, "查看链路节点 review")
	waitSettingsText(t, tt, "收到候选交接")
	auditClick(t, tt, "查看SEO 发现")
	waitSettingsText(t, tt, "待核实 ·")
	aiJourneySelect(t, tt, "筛选优先级", "高")
	if tt.HasText("待核实 ·") || !tt.HasText("模型建议优先级：高") {
		t.Fatal("筛选没有使用真实成员提供的优先级")
	}
	auditClick(t, tt, "标记已处理 S1")
	waitSettingsText(t, tt, "已处理 ·")
	auditClick(t, tt, "查看报告")
	waitSettingsText(t, tt, "成员结果与证据")
	auditClick(t, tt, "定位证据 报告 S1 E1")
	if s.panel != PanelSiteDetail || aiScope(s.siteDetail.site) != aiScope(s.sites[0]) {
		t.Fatal("报告未回本站档案")
	}
	// 新窗口没有任何运行句柄，只读同一文件。它不能自动重试或重复外发。
	reopened := NewShell(dep)
	if err := reopened.LoadSites(t.Context()); err != nil {
		t.Fatal(err)
	}
	reopened.NavTo(PanelAI)
	reopened.aiWork.mode = 1
	narrow := aiJourneyTester(reopened, 375, 830)
	waitSettingsText(t, narrow, "查看分析")
	auditClick(t, narrow, "查看分析 "+id)
	waitSettingsText(t, narrow, "选择成员会话")
	aiJourneySelect(t, narrow, "选择成员会话", "技术分析员 · technical")
	waitSettingsText(t, narrow, "实际模型：actual-b")
	if calls.Load() != 3 {
		t.Fatal("离线回放重放了模型调用")
	}
}

func TestAIWorkspaceAuthorizedHistoryAndNoEvidence(t *testing.T) {
	s, _, calls := aiJourneyFixture(t)
	store, err := s.teamRecords()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, scope := range []seoteam.Scope{aiScope(s.sites[0]), aiScope(s.sites[1]), {WorkspaceID: 77, SiteKey: s.sites[0].Key}} {
		id, err := store.Start(t.Context(), seoteam.Request{Scope: scope, Engine: seoteam.EngineSingle, Template: "traffic", Question: "有哪些变化？", Analyst: "first", Confirmed: true, Evidence: []seoteam.Evidence{{Scope: scope, ID: "E1", Kind: "gsc", Summary: "clicks=1"}}}, s.dep.TeamModel)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	tt := aiJourneyTester(s, 390, 900)
	waitSettingsText(t, tt, "查看分析")
	if _, ok := tt.AccessByRole(ui.RoleButton, "查看分析 "+ids[2]); ok {
		t.Fatal("未授权工作区泄露")
	}
	aiJourneySelect(t, tt, "筛选运行站点", aiScopeLabel(aiScope(s.sites[1])))
	waitSettingsText(t, tt, "查看分析")
	if _, ok := tt.AccessByRole(ui.RoleButton, "查看分析 "+ids[0]); ok {
		t.Fatal("域属性看到了同域前缀属性的运行")
	}
	auditClick(t, tt, "跨运行发现")
	waitSettingsText(t, tt, "打开对应运行")
	if tt.HasText("标记已处理") {
		t.Fatal("全局汇总不应修改状态")
	}
	s.dep.TeamEvidence = func(context.Context, Site, int, string, string) ([]seoteam.Evidence, error) { return nil, nil }
	auditClick(t, tt, "准备本站分析")
	aiJourneyConfig(t, tt, false)
	waitSettingsText(t, tt, "没有可用于此目标及时间窗的本机证据")
	requireSettingsButton(t, tt, "确认费用并开始分析", true)
	if calls.Load() != 3 {
		t.Fatal("浏览或准备触发模型")
	}
}

func TestAIWorkspaceCancelAndDiscardLatePreview(t *testing.T) {
	s, _, calls := aiJourneyFixture(t)
	old := s.dep.TeamEvidence
	release := make(chan struct{})
	entered := make(chan struct{})
	s.dep.TeamEvidence = func(ctx context.Context, site Site, d int, k, target string) ([]seoteam.Evidence, error) {
		close(entered)
		<-release
		return old(ctx, site, d, k, target)
	}
	s.openSiteAI(s.sites[0], "query", "私有定位")
	tt := aiJourneyTester(s, 1050, 1100)
	aiJourneyConfig(t, tt, false)
	<-entered
	if err := s.SelectSite(t.Context(), s.sites[1].ID); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	tt.Frame()
	if tt.HasText("私有定位") || calls.Load() != 0 || s.aiWork.draft.preview != nil {
		t.Fatal("切换当前属性后，旧草稿或迟到预览仍然可见")
	}
	s.openSiteAI(s.sites[1], "site", "")
	tt.Frame()
	s.dep.TeamEvidence = old
	entered = make(chan struct{})
	finished := make(chan struct{})
	s.dep.TeamModel = aiFixtureModel(func(ctx context.Context, p, sys, user string) (seoteam.Reply, error) {
		calls.Add(1)
		close(entered)
		<-ctx.Done()
		close(finished)
		return seoteam.Reply{}, ctx.Err()
	})
	aiJourneyConfig(t, tt, false)
	waitSettingsText(t, tt, aiAgree)
	auditClick(t, tt, aiAgree)
	auditClick(t, tt, "确认费用并开始分析")
	<-entered
	waitSettingsText(t, tt, "取消本次分析")
	id := s.aiWork.runID
	s.NavTo(PanelSites)
	tt.Frame()
	s.NavTo(PanelAI)
	s.aiWork.mode = 1
	tt.Frame()
	waitSettingsText(t, tt, "查看分析")
	select {
	case <-finished:
		t.Fatal("离开详情错误地取消了已授权运行")
	default:
	}
	auditClick(t, tt, "查看分析 "+id)
	waitSettingsText(t, tt, "取消本次分析")
	auditClick(t, tt, "取消本次分析")
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("取消没有传到真实运行")
	}
	waitSettingsText(t, tt, "已取消")
	if calls.Load() != 1 {
		t.Fatal("取消后重复调用")
	}
}

func TestAIWorkspaceConfirmationAndRevocation(t *testing.T) {
	s, _, calls := aiJourneyFixture(t)
	s.openSiteAI(s.sites[0], "page", "https://example.test/shop/demo")
	tt := aiJourneyTester(s, 390, 920)
	aiJourneyConfig(t, tt, false)
	waitSettingsText(t, tt, aiAgree)
	dialog, ok := tt.AccessByRole(ui.RoleDialog, "确认本次模型调用")
	if !ok || dialog.Bounds.X+dialog.Bounds.W != 390 {
		t.Fatal("窄窗确认正文和操作未在贴右抽屉内")
	}
	auditClick(t, tt, aiAgree)
	opts := s.dep.TeamProfiles
	s.dep.TeamProfiles = func() ([]teamProfileOption, error) {
		return []teamProfileOption{{ID: "first", Label: "演示模型 A", profile: aicfg.ChatProfile{Model: "changed-route"}}}, nil
	}
	auditClick(t, tt, "确认费用并开始分析")
	waitSettingsText(t, tt, "已选配置被移除或修改")
	if calls.Load() != 0 {
		t.Fatal("配置变化后仍然沿用旧授权")
	}
	auditClick(t, tt, "关闭，不开始")
	s.dep.TeamProfiles = opts
	stopped := make(chan struct{})
	s.dep.TeamModel = aiFixtureModel(func(ctx context.Context, p, sys, msg string) (seoteam.Reply, error) {
		calls.Add(1)
		<-ctx.Done()
		close(stopped)
		return seoteam.Reply{}, ctx.Err()
	})
	aiJourneyConfig(t, tt, false)
	waitSettingsText(t, tt, aiAgree)
	auditClick(t, tt, aiAgree)
	auditClick(t, tt, "确认费用并开始分析")
	waitSettingsText(t, tt, "取消本次分析")
	waitSettingsText(t, tt, "调用尝试 1 /")
	job := s.aiWork.jobs[aiScope(s.sites[0])]
	auditClick(t, tt, "返回运行列表")
	waitSettingsText(t, tt, "查看分析")
	if err := s.applySites(t.Context(), []Site{s.sites[1]}, StatusReady, nil); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("移除授权后仍有进行中的模型请求")
	}
	select {
	case end := <-job.done:
		if end.run.Status != "canceled" {
			t.Fatalf("移除授权后终态：%s", end.run.Status)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消后没有收尾入账")
	}
	if tt.HasText("私有定位") || tt.HasText("https://example.test/shop/") || calls.Load() != 1 {
		t.Fatal("授权移除后仍暴露旧来源或补跑模型")
	}
}

// 用真实本机体检归档和真实证据桥，验证重开窗口后仍能从报告回到同一次送检。
func TestAIWorkspaceReportToArchivedAudit(t *testing.T) {
	s, dep, calls := aiJourneyFixture(t)
	site := s.sites[0]
	scope := sitefile.Scope{WorkspaceID: site.WorkspaceID, SiteKey: site.Key}
	store, err := s.siteRecords()
	if err != nil {
		t.Fatal(err)
	}
	target := site.Key + "fixture"
	audit, err := store.Begin(t.Context(), scope, "audit-page", target)
	if err != nil {
		t.Fatal(err)
	}
	audit.Status, audit.Requested, audit.Checked, audit.Failed = "succeeded", new(1), new(1), new(0)
	err = store.Record(t.Context(), scope, audit, []sitefile.Page{{URL: target, Requested: true, Crawled: true, Checked: true, HTTPStatus: 200}})
	if err != nil {
		t.Fatal(err)
	}
	dep.TeamEvidence = nil
	dep.TeamModel = aiFixtureModel(func(ctx context.Context, p, sys, user string) (seoteam.Reply, error) {
		var in aiMemberInput
		if err := json.Unmarshal([]byte(user), &in); err != nil || len(in.Evidence) == 0 || strings.Contains(user, site.Key) || strings.Contains(user, audit.ID) {
			return seoteam.Reply{}, errors.New("外发不应包含原记录定位")
		}
		calls.Add(1)
		return seoteam.Reply{Text: `{"findings":[{"kind":"fact","point":"observed","evidence_ids":["` + in.Evidence[0].ID + `"]}]}`, Model: "actual-a"}, nil
	})
	s.dep = dep
	s.showSiteEvidence(site, "audit", audit.ID)
	tt := aiJourneyTester(s, 1150, 1200)
	auditClick(t, tt, "用 AI 分析所选行")
	aiJourneyConfig(t, tt, false)
	waitSettingsText(t, tt, aiAgree)
	refID := s.aiWork.draft.preview.req.Evidence[0].ID
	auditClick(t, tt, aiAgree)
	auditClick(t, tt, "确认费用并开始分析")
	waitSettingsText(t, tt, "已校验回复 1 次")
	runID := s.aiWork.runID
	reopened := NewShell(dep)
	if err := reopened.LoadSites(t.Context()); err != nil {
		t.Fatal(err)
	}
	reopened.NavTo(PanelAI)
	reopened.aiWork.mode = 1
	replay := aiJourneyTester(reopened, 1150, 1200)
	waitSettingsText(t, replay, "查看分析")
	auditClick(t, replay, "跨运行发现")
	waitSettingsText(t, replay, target)
	auditType(t, replay, "查找发现", target+"absent")
	waitSettingsText(t, replay, "没有符合这些筛选条件的发现")
	auditType(t, replay, "查找发现", target)
	auditClick(t, replay, "打开来源运行 "+runID+" S1")
	waitSettingsText(t, replay, "调用尝试 1 /")
	auditClick(t, replay, "查看报告")
	auditClick(t, replay, "定位证据 报告 S1 "+refID)
	d := reopened.siteDetail
	if d.site.Key != site.Key || len(d.drawers) != 1 || d.drawers[0].key != audit.ID || d.drawers[0].kind != "run" || calls.Load() != 1 {
		t.Fatalf("原记录回链或只读性错误：scope=%s，抽屉=%d，调用=%d", d.site.Key, len(d.drawers), calls.Load())
	}
}
