package ui

import (
	"strings"
	"testing"
)

func TestParseResearchPlanFiltersAndCaps(t *testing.T) {
	plan, err := parseResearchPlan("```json\n{\"actions\":[\"keyword_ideas\",\"keyword_competitors\",\"unknown\",\"keyword_ideas\"],\"keywords\":[\" crm \",\"crm\",\"seo\",\"a\",\"b\",\"c\"],\"country\":\"cn\",\"device\":\"mobile\",\"rationale\":\"理由\"}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 2 || plan.Actions[0] != "keyword_ideas" || plan.Actions[1] != "keyword_competitors" {
		t.Fatalf("动作过滤错误：%+v", plan.Actions)
	}
	if len(plan.Keywords) != 5 || plan.Keywords[0] != "crm" {
		t.Fatalf("关键词去重/截断错误：%+v", plan.Keywords)
	}
	if plan.Country != "cn" || plan.Device != "mobile" || plan.Rationale != "理由" {
		t.Fatalf("方案参数错误：%+v", plan)
	}
}

func TestParseResearchPlanRejectsInvalid(t *testing.T) {
	if _, err := parseResearchPlan("not json"); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("非 JSON 未拒绝：%v", err)
	}
	if _, err := parseResearchPlan(`{"actions":["unknown"],"keywords":["crm"]}`); err == nil {
		t.Fatal("未知动作未拒绝")
	}
	if _, err := parseResearchPlan(`{"actions":["keyword_ideas"],"keywords":[]}`); err == nil || !strings.Contains(err.Error(), "关键词") {
		t.Fatalf("缺少关键词未拒绝：%v", err)
	}
}
