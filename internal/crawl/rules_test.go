package crawl

import (
	"strings"
	"testing"
)

func ruleIDs(findings []RuleFinding) map[string]bool {
	out := map[string]bool{}
	for _, finding := range findings {
		out[finding.ID] = true
	}
	return out
}

func TestMetadataThresholds(t *testing.T) {
	long := ruleIDs(evaluateRules(ruleInput{
		status: 200,
		parsed: &parsedPage{
			title:        strings.Repeat("a", 61),
			titlePresent: true, description: strings.Repeat("b", 161),
			h1s: []string{"headline"}, viewportPresent: true, hasLang: true, wordCount: 120,
		},
	}))
	for _, id := range []string{"title_long", "meta_description_long", "thin_content"} {
		if !long[id] {
			t.Fatalf("缺少规则 %s: %+v", id, long)
		}
	}

	short := ruleIDs(evaluateRules(ruleInput{
		status: 200,
		parsed: &parsedPage{
			title:        "short",
			titlePresent: true, description: "too short",
			h1s: []string{"headline"}, viewportPresent: true, hasLang: true, wordCount: 20,
		},
	}))
	for _, id := range []string{"title_short", "meta_description_short", "thin_content"} {
		if !short[id] {
			t.Fatalf("缺少规则 %s: %+v", id, short)
		}
	}

	ok := ruleIDs(evaluateRules(ruleInput{
		status: 200,
		parsed: &parsedPage{
			title:        strings.Repeat("a", 45),
			titlePresent: true, description: strings.Repeat("b", 130),
			h1s: []string{"headline"}, viewportPresent: true, hasLang: true, wordCount: 500,
		},
	}))
	for _, id := range []string{"title_long", "title_short", "meta_description_long", "meta_description_short", "thin_content"} {
		if ok[id] {
			t.Fatalf("合格页面不应命中 %s", id)
		}
	}
}

func TestAISnippetRestrictions(t *testing.T) {
	parsed := parseHTML(`<html lang="en"><head><meta name="robots" content="index, nosnippet, max-snippet:0"><title>Example Page Title With Enough Length</title><meta name="description" content="`+strings.Repeat("a", 120)+`"><meta name="viewport" content="width=device-width"></head><body><h1>Heading</h1><div data-nosnippet>Private block</div><p>`+strings.Repeat("word ", 210)+`</p></body></html>`, "https://example.com/p")
	signals := evaluateMetaRobots(nil, parsed)
	if !signals.Nosnippet || signals.MaxSnippet != "0" || parsed.dataNosnippetCount != 1 {
		t.Fatalf("未正确解析 AI 摘录控制信号: signals=%+v dataNosnippet=%d", signals, parsed.dataNosnippetCount)
	}
	ids := ruleIDs(evaluateRules(ruleInput{
		status:  200,
		parsed:  parsed,
		signals: signals,
	}))
	if !ids["ai_snippet_restricted"] {
		t.Fatalf("期望命中 ai_snippet_restricted: %+v", ids)
	}
}
