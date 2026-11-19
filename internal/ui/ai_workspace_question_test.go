package ui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/seoteam"
)

func TestAIWorkspaceQuestionReview(t *testing.T) {
	s, _, calls := aiJourneyFixture(t)
	var reads atomic.Int32
	old := s.dep.TeamEvidence
	s.dep.TeamEvidence = func(ctx context.Context, site Site, days int, kind, target string) ([]seoteam.Evidence, error) {
		reads.Add(1)
		return old(ctx, site, days, kind, target)
	}
	s.openSiteAI(s.sites[0], "page", s.sites[0].Key+"demo")
	tt := aiJourneyTester(s, 1070, 1150)
	if _, ok := tt.AccessByRole(ui.RoleTextField, "分析问题"); ok {
		t.Fatal("准备页默认不应展开问题表单")
	}
	auditClick(t, tt, "配置并核对分析")
	aiJourneySelect(t, tt, "分析员的模型配置", "演示模型 A [first]")
	if !tt.HasText("不要填 URL、原始数据行、凭据") {
		t.Fatal("未提示问题和数据边界")
	}
	for _, bad := range []string{"打开 https://fixture.invalid/record", "clicks=13;impressions=50", "Bearer fixture-only-token", strings.Repeat("长", 172)} {
		auditType(t, tt, "分析问题", bad)
		requireSettingsButton(t, tt, "核对发送内容", true)
	}
	if reads.Load() != 0 || calls.Load() != 0 {
		t.Fatal("不安全问题触发了证据读取或模型调用")
	}
	auditType(t, tt, "分析问题", "")
	auditClick(t, tt, "核对发送内容")
	waitSettingsText(t, tt, aiAgree)
	if !tt.HasText("将发送的问题：最近 28 天，哪些页面或搜索机会值得先改，证据和下一步是什么？") {
		t.Fatal("未填自定义问题时改变了原模板")
	}
	auditClick(t, tt, aiAgree)
	auditClick(t, tt, "返回配置")
	const custom = "应优先复核品牌词还是非品牌词带来的访问变化？"
	auditType(t, tt, "分析问题", custom)
	auditClick(t, tt, "核对发送内容")
	waitSettingsText(t, tt, aiAgree)
	if !tt.HasText("将发送的问题：" + custom) {
		t.Fatal("没有显示将要发送的确切问题")
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, "分析问题"); ok {
		t.Fatal("核对页仍允许更改已冻结问题")
	}
	requireSettingsButton(t, tt, "确认费用并开始分析", true)
	if calls.Load() != 0 {
		t.Fatal("打开预览或返回重选触发了外发")
	}
	auditClick(t, tt, aiAgree)
	auditClick(t, tt, "确认费用并开始分析")
	waitSettingsText(t, tt, "已校验回复 1 次")
	store, err := s.teamRecords()
	if err != nil {
		t.Fatal(err)
	}
	d, err := store.Detail(t.Context(), aiScope(s.sites[0]), s.aiWork.runID)
	if err != nil || d.Run.Question != custom || calls.Load() != 1 {
		t.Fatalf("最终入账的问题或调用数不符：%+v，%v", d.Run, err)
	}
	for _, e := range d.Events {
		if e.Kind == "call" && aiInput(e).Question != custom {
			t.Fatal("实际发送的问题与最后确认的版本不同")
		}
	}
}

// 追问是独立一次付费许可；不复制原会话、不换站、不重新采集或发送其他成员的资料。
func TestAIWorkspaceFollowupUsesMemberSnapshot(t *testing.T) {
	s, _, seedCalls := aiJourneyFixture(t)
	sc := aiScope(s.sites[0])
	store, err := s.teamRecords()
	if err != nil {
		t.Fatal(err)
	}
	initial := seoteam.Request{Scope: sc, Template: "traffic", Question: "本次表现如何？", Engine: seoteam.EngineTeam, Analyst: "first", Technical: "second", Reviewer: "second", Confirmed: true, Evidence: []seoteam.Evidence{{ID: "E1", Scope: sc, Kind: "gsc", Target: sc.SiteKey, Summary: "clicks=18"}, {ID: "E2", Scope: sc, Kind: "audit", Target: "audit-saved", Summary: "checked=7; errors=1"}}}
	oldID, _ := store.Start(t.Context(), initial, s.dep.TeamModel)
	if oldID == "" || seedCalls.Load() != 3 {
		t.Fatal("无法建立原团队夹具")
	}
	var charged, reads atomic.Int32
	const question = "根据上次体检摘要，该先复核哪项检查？"
	s.dep.TeamEvidence = func(context.Context, Site, int, string, string) ([]seoteam.Evidence, error) {
		reads.Add(1)
		return nil, errors.New("追问不能读取新资料")
	}
	s.dep.TeamModel = aiFixtureModel(func(ctx context.Context, profile, sys, user string) (seoteam.Reply, error) {
		charged.Add(1)
		var in aiMemberInput
		if json.Unmarshal([]byte(user), &in) != nil || in.Question != question || len(in.Evidence) != 1 || in.Evidence[0].ID != "E2" || in.Evidence[0].Summary != "checked=7; errors=1" || len(in.Candidates) != 0 || profile != "first" || strings.Contains(user, oldID) || strings.Contains(user, "clicks=18") || strings.Contains(user, "audit-saved") {
			return seoteam.Reply{}, errors.New("发送范围超过本次追问许可")
		}
		return seoteam.Reply{Text: `{"findings":[{"kind":"fact","point":"observed","evidence_ids":["E2"]}]}`, Model: "followup-model"}, nil
	})
	tt := aiJourneyTester(s, 390, 950)
	waitSettingsText(t, tt, "查看分析")
	auditClick(t, tt, "查看分析 "+oldID)
	waitSettingsText(t, tt, "选择成员会话")
	aiJourneySelect(t, tt, "选择成员会话", "技术分析员 · technical")
	auditClick(t, tt, "基于本次证据追问")
	if !tt.HasText("不查新数据") || tt.HasText("原生团队") {
		t.Fatal("追问没有锁定为独立单模型任务")
	}
	requireSettingsButton(t, tt, "核对发送内容", true)
	auditType(t, tt, "分析问题", question)
	aiJourneySelect(t, tt, "分析员的模型配置", "演示模型 A [first]")
	auditClick(t, tt, "核对发送内容")
	waitSettingsText(t, tt, aiAgree)
	if !tt.HasText("最多 1 次模型调用") || !tt.HasText("checked=7; errors=1") || tt.HasText("clicks=18") || reads.Load() != 0 || charged.Load() != 0 {
		t.Fatal("预览使用了错误范围、读取了新数据或产生费用")
	}
	requireSettingsButton(t, tt, "确认费用并开始分析", true)
	auditClick(t, tt, aiAgree)
	auditClick(t, tt, "确认费用并开始分析")
	waitSettingsText(t, tt, "已校验回复 1 次")
	d, err := store.Detail(t.Context(), sc, s.aiWork.runID)
	if err != nil || oldID == d.Run.ID || d.Run.Engine != seoteam.EngineSingle || d.Run.Question != question || len(d.Evidence) != 1 || d.Evidence[0] != initial.Evidence[1] || charged.Load() != 1 || reads.Load() != 0 {
		t.Fatalf("新的运行未严格复用成员证据：%+v，%v", d, err)
	}
	prior, err := store.Detail(t.Context(), sc, oldID)
	if err != nil || prior.Run.Question != initial.Question || prior.Run.CallCount != 3 || len(prior.Evidence) != 2 {
		t.Fatal("追问覆盖了原团队历史")
	}
}
