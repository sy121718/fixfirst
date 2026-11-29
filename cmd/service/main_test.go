package main

import (
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/service"
)

// TestAgentEnabledSwitch 验证 agent 编排只接受显式开启值，默认不启用高成本路径。
func TestAgentEnabledSwitch(t *testing.T) {
	cases := map[string]bool{
		"":     false,
		"0":    false,
		"true": false,
		"yes":  false,
		"1":    true,
	}
	for raw, want := range cases {
		if got := agentEnabled(raw); got != want {
			t.Fatalf("agentEnabled(%q) = %v，期望 %v", raw, got, want)
		}
	}
}

// TestKnowledgeEnabledSwitch 验证 PG 知识库只接受显式开启值，SQLite 路径不受影响。
func TestKnowledgeEnabledSwitch(t *testing.T) {
	cases := map[string]bool{
		"":     false,
		"0":    false,
		"true": false,
		"1":    true,
	}
	for raw, want := range cases {
		if got := knowledgeEnabled(raw); got != want {
			t.Fatalf("knowledgeEnabled(%q) = %v，期望 %v", raw, got, want)
		}
	}
}

// TestParseAgentDAGPlans 验证 agent 计划配置必须显式给出站点与时刻。
func TestParseAgentDAGPlans(t *testing.T) {
	plans, err := parseAgentDAGPlans(`[{"workspaceId":1,"siteId":2,"scheduleKey":"daily-dag","timezone":"UTC","hour":9,"minute":0}]`)
	if err != nil {
		t.Fatalf("解析 agent 计划失败: %v", err)
	}
	if len(plans) != 1 {
		t.Fatalf("计划数 = %d，期望 1", len(plans))
	}
	want := service.AgentDAGPlan{
		Scope:       contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2},
		ScheduleKey: "daily-dag", Timezone: "UTC", Hour: 9, Minute: 0,
	}
	if plans[0] != want {
		t.Fatalf("解析结果 = %+v，期望 %+v", plans[0], want)
	}
	if _, err := parseAgentDAGPlans(`[{"workspaceId":1,"siteId":2,"hour":9}]`); err == nil {
		t.Fatal("缺少计划键与时刻的配置应显式失败")
	}
	if plans, err := parseAgentDAGPlans(""); err != nil || len(plans) != 0 {
		t.Fatalf("空配置应返回空计划: %v, %v", plans, err)
	}
}
