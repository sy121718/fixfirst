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
		Parsed:    parsed,
		FinalURL:  "https://example.com/page",
		Status:    200,
		Canonical: parseCanonical(parsed, nil, "https://example.com/page"),
	})
	if len(findings) != 0 {
		t.Fatalf("正常页面不应产生 finding: %+v", findings)
	}
}

func TestTechnicalAuditDisplayNameOnlyChecks(t *testing.T) {
	page := `<html><head><link rel="alternate" hreflang="en" href="https://example.com/en"></head><body></body></html>`
	parsed := parseHTML(page, "https://example.com/fr")
	findings := TechnicalAudit(TechnicalInput{Parsed: parsed, FinalURL: "https://example.com/fr", Status: 200})
	for _, finding := range findings {
		if finding.Rule == "SPM-27" && finding.Scored {
			t.Fatal("x-default 缺失属于信息性检查，不应计分")
		}
	}
}
