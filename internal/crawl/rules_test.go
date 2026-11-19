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
