package crawl

import (
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
)

func TestTechnicalAuditProducesValidFindings(t *testing.T) {
	page := `<html><head><link rel="canonical" href="/relative">
<script type="application/ld+json">{bad json}</script>
</head><body><h1>Page not found</h1><p>页面不存在</p></body></html>`
	parsed := parseHTML(page, "https://example.com/missing")
	findings := TechnicalAudit(TechnicalInput{
		Parsed:     parsed,
		FinalURL:   "https://example.com/missing",
		Status:     200,
		Canonical:  parseCanonical(parsed, nil, "https://example.com/missing"),
		RobotsText: "User-agent: *\nDisallow: /\nSitemap: /relative.xml",
		RobotsSize: 501 * 1024,
		ObservedAt: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
	})
	if len(findings) == 0 {
		t.Fatal("问题页面应产生 finding")
	}
	ids := map[string]bool{}
	for _, finding := range findings {
		if err := contracts.ValidateFinding(finding); err != nil {
			t.Fatalf("审计 finding 不满足契约: %+v / %v", finding, err)
		}
		ids[finding.Rule] = true
	}
	for _, want := range []string{"SPM-04", "SPM-22", "SPM-40", "SPM-62"} {
		if !ids[want] {
			t.Fatalf("缺少规则 %s 的 finding: %v", want, ids)
		}
	}
}

func TestTechnicalAuditCleanPageHasNoFindings(t *testing.T) {
	page := `<html><head><title>A descriptive and useful page title</title>
<meta name="description" content="` + strings.Repeat("d", 120) + `">
<link rel="canonical" href="https://example.com/page">
<link rel="alternate" hreflang="en" href="https://example.com/page">
<link rel="alternate" hreflang="x-default" href="https://example.com/">
<script type="application/ld+json">{"@context":"https://schema.org","@type":"Article"}</script>
</head><body><h1>真实页面</h1><p>内容内容内容</p></body></html>`
	parsed := parseHTML(page, "https://example.com/page")
	findings := TechnicalAudit(TechnicalInput{
		Parsed:     parsed,
		FinalURL:   "https://example.com/page",
		Status:     200,
		Canonical:  parseCanonical(parsed, nil, "https://example.com/page"),
		ObservedAt: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC),
	})
	if len(findings) != 0 {
		t.Fatalf("正常页面不应产生 finding: %+v", findings)
	}
}

func TestTechnicalAuditDisplayNameOnlyChecks(t *testing.T) {
	page := `<html><head><link rel="alternate" hreflang="en" href="https://example.com/en"></head><body></body></html>`
	parsed := parseHTML(page, "https://example.com/fr")
	findings := TechnicalAudit(TechnicalInput{
		Parsed:     parsed,
		FinalURL:   "https://example.com/fr",
		Status:     200,
		ObservedAt: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC),
	})
	if len(findings) == 0 {
		t.Fatal("缺少自指与 x-default 的 hreflang 集合应产生 finding")
	}
	for _, finding := range findings {
		if finding.Rule == "SPM-27" && finding.Scored {
			t.Fatal("x-default 缺失属于信息性检查，不应计分")
		}
	}
}

// graphJSONLDPage 是 Yoast 风格的合法 @graph 输出，不应再被判为无效结构化数据。
const graphJSONLDPage = `<html><head><title>结构化数据样例页面</title>
<link rel="canonical" href="https://example.com/page">
<link rel="alternate" hreflang="en" href="https://example.com/page">
<link rel="alternate" hreflang="x-default" href="https://example.com/">
<script type="application/ld+json">{"@context":"https://schema.org","@graph":[
{"@type":"WebPage","@id":"https://example.com/page"},
{"@type":"Article","headline":"合法文章","author":{"@type":"Person","name":"作者"},
"datePublished":"2026-01-02","image":"https://example.com/a.jpg"}]}</script>
</head><body><h1>结构化数据样例页面</h1><p>这是一段正常正文内容。</p></body></html>`

func TestTechnicalAuditAcceptsGraphJSONLD(t *testing.T) {
	parsed := parseHTML(graphJSONLDPage, "https://example.com/page")
	findings := TechnicalAudit(TechnicalInput{
		Parsed:     parsed,
		FinalURL:   "https://example.com/page",
		Status:     200,
		Canonical:  parseCanonical(parsed, nil, "https://example.com/page"),
		ObservedAt: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC),
	})
	if len(findings) != 0 {
		t.Fatalf("合法 @graph 页面不应产生 finding: %+v", findings)
	}
}

func TestTechnicalAuditJSONLDWarningsStayOffScoring(t *testing.T) {
	page := `<html><head><title>最小结构化数据页面</title>
<link rel="canonical" href="https://example.com/page">
<script type="application/ld+json">{"@context":"https://schema.org","@type":"Article"}</script>
</head><body><h1>最小结构化数据页面</h1><p>这是一段正常正文内容。</p></body></html>`
	parsed := parseHTML(page, "https://example.com/page")
	blocks := ExtractJSONLD(parsed)
	if len(blocks) != 1 || !blocks[0].Valid {
		t.Fatalf("最小合法 JSON-LD 应判有效: %+v", blocks)
	}
	if len(blocks[0].Warnings) == 0 {
		t.Fatal("缺 Rich Results 字段应记录 warning")
	}
	findings := TechnicalAudit(TechnicalInput{
		Parsed:     parsed,
		FinalURL:   "https://example.com/page",
		Status:     200,
		Canonical:  parseCanonical(parsed, nil, "https://example.com/page"),
		ObservedAt: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC),
	})
	for _, finding := range findings {
		if finding.Rule == "SPM-62" {
			t.Fatalf("Rich Results 字段提示不应产出 SPM-62 finding: %+v", finding)
		}
	}
}

func TestTechnicalAuditFlagsInvalidHreflang(t *testing.T) {
	page := `<html><head><title>语言版本页面</title>
<link rel="canonical" href="https://example.com/page">
<link rel="alternate" hreflang="en-UK" href="https://example.com/page">
<link rel="alternate" hreflang="x-default" href="https://example.com/">
</head><body><h1>语言版本页面</h1><p>这是一段正常正文内容。</p></body></html>`
	parsed := parseHTML(page, "https://example.com/page")
	findings := TechnicalAudit(TechnicalInput{
		Parsed:     parsed,
		FinalURL:   "https://example.com/page",
		Status:     200,
		Canonical:  parseCanonical(parsed, nil, "https://example.com/page"),
		ObservedAt: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC),
	})
	var hit *contracts.Finding
	for index := range findings {
		if findings[index].Rule == "SPM-68" {
			hit = &findings[index]
		}
	}
	if hit == nil {
		t.Fatalf("非法 hreflang 语言码应产出 SPM-68 finding: %+v", findings)
	}
	if err := contracts.ValidateFinding(*hit); err != nil {
		t.Fatalf("SPM-68 finding 不满足契约: %v", err)
	}
	if !strings.Contains(hit.Evidence, "en-uk") {
		t.Fatalf("证据应包含非法语言码: %q", hit.Evidence)
	}
}
