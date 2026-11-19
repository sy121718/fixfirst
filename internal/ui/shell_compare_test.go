package ui

import "testing"

func TestCompareSelectionDefaultsAndToggle(t *testing.T) {
	shell := NewShell(Deps{})
	shell.sites = []Site{{Key: "https://a.example/", Label: "A"}, {Key: "https://b.example/", Label: "B"}}
	shell.currentSite = &shell.sites[0]
	shell.syncCompareSelection()
	if got := shell.compareSites(); len(got) != 1 || got[0].Label != "A" {
		t.Fatalf("默认对比站点 = %+v", got)
	}
	shell.setCompareSelected("https://b.example/", true)
	if got := shell.compareSites(); len(got) != 2 {
		t.Fatalf("多选失败 = %+v", got)
	}
	shell.setCompareSelected("https://a.example/", false)
	if got := shell.compareSites(); len(got) != 2 {
		t.Fatalf("当前站点不应被取消: %+v", got)
	}
	shell.currentSite = &shell.sites[1]
	shell.setCompareSelected("https://a.example/", false)
	if got := shell.compareSites(); len(got) != 1 || got[0].Label != "B" {
		t.Fatalf("取消选择失败 = %+v", got)
	}
}

func TestAuditURLFilterAndLimit(t *testing.T) {
	urls := []string{
		"https://a.example/product",
		"https://a.example/?add-to-cart=1",
		"https://a.example/shop?orderby=price",
		"https://a.example/blog/feed/",
		"https://a.example/page?utm_source=x",
	}
	filtered, excluded := filterAuditURLs(urls)
	if len(filtered) != 1 || filtered[0] != "https://a.example/product" || excluded != 4 {
		t.Fatalf("过滤结果 = %+v excluded=%d", filtered, excluded)
	}
	if auditPageLimit("") != 2000 || auditPageLimit("50") != 50 || auditPageLimit("999999") != 10000 {
		t.Fatalf("页数上限解析错误")
	}
	if siteBaseURL(&Site{Domain: "sc-domain:example.com"}) != "https://example.com" {
		t.Fatalf("sc-domain 转换错误")
	}
}
