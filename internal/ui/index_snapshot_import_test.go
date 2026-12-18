package ui

import (
	"encoding/json"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
)

func TestLookupGA4Binding(t *testing.T) {
	bindings := map[string]string{
		"https://uaevape.store/":      "properties/545055627",
		"https://test.uaevape.store/": "properties/545055627",
		"sc-domain:kinghal.com":       dashboard.BindingNone,
		"https://updvape.com/":        "properties/546076990",
	}

	if got := lookupGA4Binding(bindings, "https://uaevape.store/"); got != "properties/545055627" {
		t.Fatalf("精确匹配失败: %q", got)
	}
	if got := lookupGA4Binding(bindings, "sc-domain:uaevape.store"); got != "properties/545055627" {
		t.Fatalf("sc-domain 等价匹配失败: %q", got)
	}
	if got := lookupGA4Binding(bindings, "sc-domain:kinghal.com"); got != "" {
		t.Fatalf("显式解绑应返回空，得到 %q", got)
	}
	if got := lookupGA4Binding(bindings, "https://unconfigured.example/"); got != "" {
		t.Fatalf("未绑定站点应返回空，得到 %q", got)
	}
}

func TestBuildReportViewDependencyMissingHint(t *testing.T) {
	resFromWarning := contracts.Result{
		Status:   contracts.StatusDependencyMissing,
		Warnings: []string{"Bing Webmaster Tools 未配置；该能力保持 dependency_missing"},
	}
	viewWarning := BuildReportView(resFromWarning)
	if viewWarning.CompletionHint != "Bing Webmaster Tools 未配置；该能力保持 dependency_missing" {
		t.Fatalf("未展示具体 warnings 原因: %q", viewWarning.CompletionHint)
	}

	resFromCaveat := contracts.Result{
		Status: contracts.StatusDependencyMissing,
		Data: json.RawMessage(`{
			"dataStatus":"dependency_missing",
			"caveats":[
				"全站收录只接受 GSC Page Indexing 快照；Sitemap 与 URL Inspection 不是收录状态，不能回填。",
				"未采集：缺少快照依赖，不使用任何回填来源。"
			]
		}`),
	}
	viewCaveat := BuildReportView(resFromCaveat)
	if viewCaveat.CompletionHint != "未采集：缺少快照依赖，不使用任何回填来源。" {
		t.Fatalf("未展示具体 caveats 原因: %q", viewCaveat.CompletionHint)
	}
}
