package contract_test

import (
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/skills"
	"mygo-seo/internal/skills/native"
)

// TestNativeSkillBindings 验证 15 个原生 SEO Skill 的每一步都绑定已注册原生操作。
func TestNativeSkillBindings(t *testing.T) {
	registry := native.NewRegistry(native.Deps{})
	workflows := registry.Workflows()
	if len(workflows) != 15 {
		t.Fatalf("原生工作流 = %d，期望 15", len(workflows))
	}
	binder := &skills.Binder{Registry: contracts.NewRegistry()}
	var bindings []skills.Binding
	for _, workflow := range workflows {
		seen := make(map[string]bool)
		for _, step := range workflow.Steps {
			if seen[step] {
				continue
			}
			seen[step] = true
			bindings = append(bindings, skills.Binding{
				Package: workflow.Skill, OperationID: step,
				Purpose: "原生 Skill 工作流步骤",
			})
		}
		entry := "skill." + workflow.Skill
		if !seen[entry] {
			bindings = append(bindings, skills.Binding{
				Package: workflow.Skill, OperationID: entry,
				Purpose: "Skill 工作流入口",
			})
		}
	}
	table, err := binder.Validate(bindings)
	if err != nil {
		t.Fatalf("原生 Skill 绑定校验失败: %v", err)
	}
	if len(table.Packages()) != 15 {
		t.Fatalf("绑定包 = %d，期望 15", len(table.Packages()))
	}
	for _, workflow := range workflows {
		pkgBindings := table.ForPackage(workflow.Skill)
		if len(pkgBindings) == 0 {
			t.Fatalf("%s 没有任何原生绑定", workflow.Skill)
		}
		entry := "skill." + workflow.Skill
		found := false
		for _, binding := range pkgBindings {
			if binding.OperationID == entry {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s 缺少 Skill 入口绑定 %s", workflow.Skill, entry)
		}
	}
	// 被排除的 4 个包不得悄悄绑定到旧脚本或冒充已实现。
	for _, deferred := range []string{"semrush", "relay-image-generation", "namecheap-dns", "alidns-dns"} {
		if len(table.ForPackage(deferred)) != 0 {
			t.Fatalf("被排除的 Skill 不应出现在原生绑定表: %s", deferred)
		}
	}
}
