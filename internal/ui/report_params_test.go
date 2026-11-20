package ui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

func TestFillReportParamsUsesBoundGA4AndRejectsMissing(t *testing.T) {
	site := Site{GA4Property: "properties/123"}
	values := map[string]json.RawMessage{}
	if err := fillReportParams(site, "ai-referrals", values); err != nil {
		t.Fatal(err)
	}
	if !paramPresent(values, "property") {
		t.Fatal("未自动带入已绑定的 GA4 属性")
	}
	if err := fillReportParams(Site{}, "ai-referrals", map[string]json.RawMessage{}); err == nil || !strings.Contains(err.Error(), "GA4") {
		t.Fatalf("缺少 GA4 时未给出中文错误：%v", err)
	}
	if err := fillReportParams(site, "content-optimization", map[string]json.RawMessage{}); err == nil || !strings.Contains(err.Error(), "页面 URL") {
		t.Fatalf("缺少 URL 时未给出中文错误：%v", err)
	}
	if err := fillReportParams(site, "quick-wins", map[string]json.RawMessage{}); err != nil {
		t.Fatalf("只需 site 的报告不应被拦截：%v", err)
	}
}

func TestReportMissingFieldsAndChineseLabels(t *testing.T) {
	if got := reportMissingFields("ai-referrals", Site{}); len(got) != 1 || got[0] != "property" {
		t.Fatalf("AI 引荐流量缺参 = %v", got)
	}
	if got := reportMissingFields("ai-referrals", Site{GA4Property: "properties/1"}); len(got) != 0 {
		t.Fatalf("已绑定 GA4 仍缺参 = %v", got)
	}
	if got := reportMissingFields("content-optimization", Site{}); len(got) != 1 || got[0] != "url" {
		t.Fatalf("内容优化缺参 = %v", got)
	}
	if got := reportMissingFields("explain-crawl-issue", Site{}); len(got) != 1 || got[0] != "ruleId" {
		t.Fatalf("抓取问题解释缺参 = %v", got)
	}
	for _, spec := range reports.Catalog() {
		label, ok := reportLabels[spec.ID]
		if !ok || label.Name == "" || label.Description == "" {
			t.Fatalf("报告 %s 缺少中文名称或说明", spec.ID)
		}
	}
	if reportTitle("ai-referrals") != "AI 引荐流量" {
		t.Fatalf("报告标题未中文化：%s", reportTitle("ai-referrals"))
	}
}

func TestFriendlyErrorTranslatesReportParams(t *testing.T) {
	title, _ := friendlyError("缺少必填字段 property")
	if title != "报告参数不完整" {
		t.Fatalf("缺参错误标题 = %s", title)
	}
	title, _ = friendlyError("google analytics property not found")
	if title != "GA4 数据不可用" {
		t.Fatalf("GA4 错误标题 = %s", title)
	}
}

func TestReportCatalogUsesChineseNames(t *testing.T) {
	_, tt := auditJourney(t, Deps{Reports: auditDemoReports(func(context.Context, contracts.Request) (contracts.Result, error) {
		return contracts.Result{Status: contracts.StatusComplete, Data: mustJSON(map[string]any{"status": "complete"})}, nil
	})}, 1000)
	if !tt.HasText("AI 引荐流量") {
		t.Fatal("目录没有显示中文报告名")
	}
	if tt.HasText("AI referral traffic") {
		t.Fatal("目录仍显示英文报告名")
	}
}

func TestReportURLFormRequiresSitePage(t *testing.T) {
	calls := make(chan contracts.Request, 1)
	_, tt := auditJourney(t, Deps{Reports: auditDemoReports(func(_ context.Context, req contracts.Request) (contracts.Result, error) {
		calls <- req
		return contracts.Result{Status: contracts.StatusComplete, Data: mustJSON(map[string]any{"status": "complete"})}, nil
	})}, 1000)
	auditClick(t, tt, "运行 页面机会")
	if !tt.HasText("页面 URL") {
		t.Fatal("页面机会没有打开 URL 参数抽屉")
	}
	auditType(t, tt, "页面 URL", "ftp://not-a-page")
	if b, ok := tt.AccessByRole(ui.RoleButton, "运行报告"); !ok || !b.Disabled {
		t.Fatal("无效 URL 仍可提交")
	}
	auditType(t, tt, "页面 URL", "https://a.example/page")
	auditClick(t, tt, "运行报告")
	req := auditReceive(t, calls)
	var params map[string]any
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params["url"] != "https://a.example/page" || params["site"] != "sc-domain:a.example" {
		t.Fatalf("报告参数错误：%+v", params)
	}
}

func TestReportPropertyFormLetsUserEnterGA4(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	calls := make(chan contracts.Request, 1)
	dep := Deps{
		Reports: auditDemoReports(func(_ context.Context, req contracts.Request) (contracts.Result, error) {
			calls <- req
			return contracts.Result{Status: contracts.StatusComplete, Data: mustJSON(map[string]any{"status": "complete"})}, nil
		}),
		Sites: auditDemoSites{{WorkspaceID: 1, ID: 1, Key: "demo-a", Domain: "sc-domain:a.example", Label: "演示 A"}},
	}
	s := NewShell(dep)
	if err := s.SelectSite(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	s.NavTo(PanelReports)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).FillWidth().FillHeight().Children(func() {
			ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() { renderReportCenter(c, s) })
		})
	}, 1000, 760)
	tt.Frame()
	auditClick(t, tt, "运行 AI 引荐流量")
	if !tt.HasText("GA4 属性 ID") {
		t.Fatal("未绑定 GA4 时没有打开属性输入抽屉")
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, "运行报告"); !ok || !b.Disabled {
		t.Fatal("未填写 GA4 属性仍可提交")
	}
	auditType(t, tt, "GA4 属性 ID", "properties/999")
	auditClick(t, tt, "运行报告")
	req := auditReceive(t, calls)
	var params map[string]any
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params["property"] != "properties/999" {
		t.Fatalf("未使用用户填写的 GA4 属性：%+v", params)
	}
}
