package crawl

import (
	"strings"
	"testing"
)

const soft404Page = `<html><head><title>404 - Page Not Found</title></head>
<body><h1>Page not found</h1><p>抱歉，页面不存在或已被移动。</p></body></html>`

const soft404OKPage = `<html><head><title>产品详情 - Example</title></head>
<body><h1>产品详情</h1><p>这是真实的产品页面，包含大量描述文字。</p></body></html>`

func TestSoft404FromDOM(t *testing.T) {
	if !IsSoft404(parseHTML(soft404Page, "https://example.com/missing"), 200) {
		t.Fatal("2xx 且标题/正文像 404 应判定软 404")
	}
	if IsSoft404(parseHTML(soft404OKPage, "https://example.com/product"), 200) {
		t.Fatal("正常页面不应判定软 404")
	}
	if IsSoft404(parseHTML(soft404Page, "https://example.com/missing"), 404) {
		t.Fatal("真 404 不是软 404")
	}
}

func TestHreflangSelfReferenceAndXDefault(t *testing.T) {
	page := `<html><head>
<link rel="alternate" hreflang="en" href="https://example.com/en/page">
<link rel="alternate" hreflang="de" href="https://example.com/de/page">
</head><body></body></html>`
	check := CheckHreflang(parseHTML(page, "https://example.com/fr/page"), "https://example.com/fr/page", "fr")
	if check.HasSelf {
		t.Fatal("缺少自身 hreflang 应被检出")
	}
	if check.HasXDefault {
		t.Fatal("缺少 x-default 应被检出")
	}

	page = `<html><head>
<link rel="alternate" hreflang="en" href="https://example.com/en/page">
<link rel="alternate" hreflang="x-default" href="https://example.com/">
</head><body></body></html>`
	check = CheckHreflang(parseHTML(page, "https://example.com/en/page"), "https://example.com/en/page", "en")
	if !check.HasSelf || !check.HasXDefault {
		t.Fatalf("含自身与 x-default 的 hreflang 应通过: %+v", check)
	}
}

func TestHreflangReciprocal(t *testing.T) {
	en := `<html><head>
<link rel="alternate" hreflang="en" href="https://example.com/en/page">
<link rel="alternate" hreflang="de" href="https://example.com/de/page">
</head><body></body></html>`
	deMissing := `<html><head>
<link rel="alternate" hreflang="de" href="https://example.com/de/page">
</head><body></body></html>`
	deOK := `<html><head>
<link rel="alternate" hreflang="en" href="https://example.com/en/page">
<link rel="alternate" hreflang="de" href="https://example.com/de/page">
</head><body></body></html>`

	enTags := parseAlternateTags(parseHTML(en, "https://example.com/en/page"), "https://example.com/en/page")
	if VerifyHreflangReciprocal(enTags, parseAlternateTags(parseHTML(deMissing, "https://example.com/de/page"), "https://example.com/de/page")) {
		t.Fatal("单向 hreflang 应判定互指失败")
	}
	if !VerifyHreflangReciprocal(enTags, parseAlternateTags(parseHTML(deOK, "https://example.com/de/page"), "https://example.com/de/page")) {
		t.Fatal("双向 hreflang 应判定互指成功")
	}
}

func TestCanonicalValidation(t *testing.T) {
	page := `<html><head><link rel="canonical" href="https://example.com/canonical"></head><body></body></html>`
	evidence := parseCanonical(parseHTML(page, "https://example.com/page"), nil, "https://example.com/page")
	result := ValidateCanonical(evidence, "https://example.com/page")
	if result.Missing || result.Multiple || result.Relative {
		t.Fatalf("标准 canonical 不应命中异常: %+v", result)
	}
	if !result.PointsElsewhere {
		t.Fatal("canonical 指向他处应被检出")
	}

	relative := `<html><head><link rel="canonical" href="/relative"></head><body></body></html>`
	result = ValidateCanonical(parseCanonical(parseHTML(relative, "https://example.com/page"), nil, "https://example.com/page"), "https://example.com/page")
	if !result.Relative {
		t.Fatal("相对 canonical 应被检出")
	}
}

func TestTitleAndDescriptionChecksUseRunes(t *testing.T) {
	page := `<html><head><title>` + strings.Repeat("长", 61) + `</title>
<meta name="description" content="` + strings.Repeat("描述", 100) + `"></head><body></body></html>`
	parsed := parseHTML(page, "https://example.com/")
	check := CheckMetadata(parsed)
	if !check.TitleTooLong || !check.DescriptionTooLong {
		t.Fatalf("中日韩字符按 rune 计数应命中过长: %+v", check)
	}

	page = `<html><head><title>` + strings.Repeat("a", 30) + `</title>
<meta name="description" content="` + strings.Repeat("b", 120) + `"></head><body></body></html>`
	check = CheckMetadata(parseHTML(page, "https://example.com/"))
	if check.TitleTooLong || check.DescriptionTooLong {
		t.Fatalf("合格长度不应命中: %+v", check)
	}
}

func TestStreamingTitleAfterHead(t *testing.T) {
	page := `<html><head></head><body><title>流式标题</title><h1>正文</h1></body></html>`
	parsed := parseHTML(page, "https://example.com/")
	if !parsed.titleAfterHead {
		t.Fatal("head 结束后的 title 应被检测（AI 爬虫可能读不到）")
	}
	normal := `<html><head><title>普通标题</title></head><body></body></html>`
	if parseHTML(normal, "https://example.com/").titleAfterHead {
		t.Fatal("正常 title 不应命中")
	}
}

func TestJSONLDFromDOM(t *testing.T) {
	page := `<html><head><script type="application/ld+json">{"@context":"https://schema.org","@type":"Article","headline":"x"}</script></head>
<body></body></html>`
	blocks := ExtractJSONLD(parseHTML(page, "https://example.com/"))
	if len(blocks) != 1 || !blocks[0].Valid || blocks[0].Type != "Article" {
		t.Fatalf("合法 JSON-LD 解析不符: %+v", blocks)
	}

	bad := `<html><head><script type="application/ld+json">{bad json}</script></head><body></body></html>`
	blocks = ExtractJSONLD(parseHTML(bad, "https://example.com/"))
	if len(blocks) != 1 || blocks[0].Valid {
		t.Fatalf("非法 JSON-LD 应被检出: %+v", blocks)
	}

	noType := `<html><head><script type="application/ld+json">{"name":"x"}</script></head><body></body></html>`
	blocks = ExtractJSONLD(parseHTML(noType, "https://example.com/"))
	if len(blocks) != 1 || blocks[0].Valid || blocks[0].Type != "" {
		t.Fatalf("无 @type 的 JSON-LD 应被检出: %+v", blocks)
	}

	// 普通 JS 不能被当作 JSON-LD。
	js := `<html><head><script>var a = 1;</script></head><body></body></html>`
	if len(ExtractJSONLD(parseHTML(js, "https://example.com/"))) != 0 {
		t.Fatal("普通 script 不应作为 JSON-LD")
	}
}
