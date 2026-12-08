package crawl

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
)

func TestIsValidHreflangAcceptsSystematicTags(t *testing.T) {
	valid := []string{"x-default", "en", "en-US", "en-GB", "zh-Hans", "zh-Hant-TW", "es-419",
		"de-DE", "pt-BR", "fil", "ja-JP", "en-us", "fr-CA"}
	for _, lang := range valid {
		if !IsValidHreflang(lang) {
			t.Fatalf("%q 应判为合法 BCP 47", lang)
		}
	}
}

func TestIsValidHreflangRejectsInvalidTags(t *testing.T) {
	invalid := []string{"", "   ", "en-UK", "zh_CN", "english-US", "en--US", "-en", "en-", "e", "en US"}
	for _, lang := range invalid {
		if IsValidHreflang(lang) {
			t.Fatalf("%q 应判为非法 BCP 47", lang)
		}
	}
}

func TestCheckHreflangReportsInvalidLangs(t *testing.T) {
	page := `<html><head>
<link rel="alternate" hreflang="en-UK" href="https://example.com/en/page">
<link rel="alternate" hreflang="zh_CN" href="https://example.com/zh/page">
<link rel="alternate" hreflang="en" href="https://example.com/en/page">
</head><body></body></html>`
	check := CheckHreflang(parseHTML(page, "https://example.com/en/page"), "https://example.com/en/page", "en")
	if len(check.InvalidLangs) != 2 || check.InvalidLangs[0] != "en-uk" || check.InvalidLangs[1] != "zh_cn" {
		t.Fatalf("非法语言码应被完整暴露: %v", check.InvalidLangs)
	}
	if !check.HasSelf {
		t.Fatal("合法自指声明应被识别")
	}
}

// headerLinkPage 是没有 HTML hreflang 的页面，用于验证响应头来源。
const headerLinkPage = `<html><head><title>Example</title></head><body></body></html>`

func TestMergeHreflangFromHeader(t *testing.T) {
	parsed := parseHTML(headerLinkPage, "https://example.com/en/page")
	header := http.Header{}
	header.Add("Link", `</en/page>; rel="alternate"; hreflang="en", </de/page>; rel="alternate"; hreflang="de"`)
	header.Add("Link", `<https://example.com/en/page>; rel="canonical"`)
	MergeHreflangFromHeader(parsed, header)

	if len(parsed.alternateLinks) != 2 {
		t.Fatalf("应提取 2 条 hreflang，实得 %d 条: %+v", len(parsed.alternateLinks), parsed.alternateLinks)
	}
	for _, alt := range parsed.alternateLinks {
		if alt.Source != "http-header" {
			t.Fatalf("来源标记应为 http-header: %+v", alt)
		}
	}
	check := CheckHreflang(parsed, "https://example.com/en/page", "en")
	if !check.HasSelf {
		t.Fatal("Link 头中的自指声明应参与判定")
	}
	tags := parseAlternateTags(parsed, "https://example.com/en/page")
	if tags["en"] != "https://example.com/en/page" || tags["de"] != "https://example.com/de/page" {
		t.Fatalf("Link 头解析结果不符: %v", tags)
	}
}

func TestMergeHreflangFromHeaderDeduplicatesHTML(t *testing.T) {
	page := `<html><head>
<link rel="alternate" hreflang="en" href="https://example.com/en/page">
</head><body></body></html>`
	parsed := parseHTML(page, "https://example.com/en/page")
	if len(parsed.alternateLinks) != 1 || parsed.alternateLinks[0].Source != "html-head" {
		t.Fatalf("HTML head 声明应标记 html-head: %+v", parsed.alternateLinks)
	}
	header := http.Header{}
	header.Add("Link", `<https://example.com/en/page>; rel="alternate"; hreflang="en"`)
	MergeHreflangFromHeader(parsed, header)
	if len(parsed.alternateLinks) != 1 {
		t.Fatalf("重复声明应被去重: %+v", parsed.alternateLinks)
	}

	// nil 头部与 nil 页面不应 panic。
	MergeHreflangFromHeader(parsed, nil)
	MergeHreflangFromHeader(nil, header)
}

func TestHreflangReciprocalWithExtraLanguage(t *testing.T) {
	// en 页声明 en/de/fr，de 页只声明 en/de：第三方语言不参与这一对的判定。
	en := map[string]string{
		"en": "https://example.com/en/page",
		"de": "https://example.com/de/page",
		"fr": "https://example.com/fr/page",
	}
	de := map[string]string{
		"en": "https://example.com/en/page",
		"de": "https://example.com/de/page",
	}
	if !VerifyHreflangReciprocal(en, de, "https://example.com/en/page", "https://example.com/de/page") {
		t.Fatal("某侧多声明第三方语言不应判为互指失败")
	}
	if !VerifyHreflangReciprocal(de, en, "https://example.com/de/page", "https://example.com/en/page") {
		t.Fatal("反向调用同样应通过")
	}
}

func TestHreflangReciprocalOneWayAndConflict(t *testing.T) {
	oneWay := map[string]string{"de": "https://example.com/de/page"}
	both := map[string]string{
		"en": "https://example.com/en/page",
		"de": "https://example.com/de/page",
	}
	if VerifyHreflangReciprocal(oneWay, both, "https://example.com/de/page", "https://example.com/en/page") {
		t.Fatal("只有一侧声明对方应判互指失败")
	}
	conflict := map[string]string{
		"en": "https://example.com/en/other",
		"de": "https://example.com/de/page",
	}
	if VerifyHreflangReciprocal(both, conflict, "https://example.com/en/page", "https://example.com/de/page") {
		t.Fatal("同一语言码指向不同地址应判互指失败")
	}
	if VerifyHreflangReciprocal(nil, both, "https://example.com/en/page", "https://example.com/de/page") {
		t.Fatal("空集合应判互指失败")
	}
	if VerifyHreflangReciprocal(both, both, "", "") {
		t.Fatal("缺少页面自身地址应判互指失败")
	}
}

// TestFetchPageMergesLinkHeaderHreflang 端到端验证只在 HTTP Link 头声明 hreflang 的响应
// 会随抓取/分析链路进入检查结果，来源标记为 http-header，且自指与 BCP 47 校验都生效。
func TestFetchPageMergesLinkHeaderHreflang(t *testing.T) {
	var pageURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/page" {
			http.NotFound(w, r)
			return
		}
		// HTML 中没有任何 rel=alternate，hreflang 只存在于响应头。
		// 三条声明都指向页面自身：en-UK 非法、zh-Hans 合法、ja-jp 合法（地区子标签小写）。
		w.Header().Add("Link", "<"+pageURL+">; rel=\"alternate\"; hreflang=\"en-UK\"")
		w.Header().Add("Link", "<"+pageURL+">; rel=\"alternate\"; hreflang=\"zh-Hans\"")
		w.Header().Add("Link", "<"+pageURL+">; rel=\"alternate\"; hreflang=\"ja-jp\"")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html lang="en"><head><title>Header only hreflang</title>` +
			`<meta name="description" content="Link 头 hreflang 端到端用例"></head>` +
			`<body><h1>Header only hreflang</h1><p>正文内容。</p></body></html>`))
	}))
	defer server.Close()
	pageURL = server.URL + "/page"

	evidence, err := FetchPage(context.Background(), pageURL, CrawlOptions{})
	if err != nil {
		t.Fatalf("FetchPage 失败: %v", err)
	}
	if evidence.ErrorCode != "" {
		t.Fatalf("抓取返回错误码 %q: %s", evidence.ErrorCode, evidence.ErrorMessage)
	}
	if evidence.parsed == nil {
		t.Fatal("analyze 未填充 parsed")
	}
	if len(evidence.parsed.alternateLinks) != 3 {
		t.Fatalf("Link 头候选数 = %d，want 3（HTML 中没有 rel=alternate）", len(evidence.parsed.alternateLinks))
	}
	for _, alt := range evidence.parsed.alternateLinks {
		if alt.Source != "http-header" {
			t.Fatalf("候选来源 = %q，want http-header", alt.Source)
		}
	}

	check := CheckHreflang(evidence.parsed, evidence.FinalURL, "")
	if !check.HasSelf {
		t.Fatalf("Link 头指向页面自身应判为自指，候选中没有自指项: %+v", check.Alternates)
	}
	if check.HasXDefault {
		t.Fatal("响应头未声明 x-default，不应判为存在")
	}
	// 解析层按 BCP 47 大小写不敏感把语言码归一为小写，所以非法值以小写形式报出；
	// ja-jp（合法的小写地区子标签）不得出现在非法列表里。
	if len(check.InvalidLangs) != 1 || check.InvalidLangs[0] != "en-uk" {
		t.Fatalf("InvalidLangs = %v，want [en-uk]", check.InvalidLangs)
	}

	// 走完整审计链路，确认 Link 头里的非法语言码同样产出 SPM-68。
	findings := TechnicalAudit(TechnicalInput{
		Parsed:     evidence.parsed,
		FinalURL:   evidence.FinalURL,
		Status:     evidence.HTTPStatus,
		Canonical:  evidence.Canonical,
		ObservedAt: time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC),
	})
	found68 := false
	for _, finding := range findings {
		if finding.Rule != "SPM-68" {
			continue
		}
		found68 = true
		if err := contracts.ValidateFinding(finding); err != nil {
			t.Fatalf("SPM-68 finding 不满足契约: %+v / %v", finding, err)
		}
	}
	if !found68 {
		t.Fatalf("HTTP Link 头的非法语言码应产出 SPM-68，实际 findings: %+v", findings)
	}
}
