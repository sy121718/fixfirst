package skills_test

import (
	"errors"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/skills"
)

// Packages 为 nil 时必须按冻结清单校验，不能静默跳过包名校验。
func TestBinderNilPackagesUsesFrozenList(t *testing.T) {
	binder := &skills.Binder{Registry: contracts.NewRegistry()}
	frozen := contracts.FrozenSkillPackages()
	if len(frozen) != 19 {
		t.Fatalf("冻结 Skill 包数 = %d，期望 19", len(frozen))
	}
	table, err := binder.Validate([]skills.Binding{
		{Package: frozen[0], OperationID: "skill." + frozen[0]},
	})
	if err != nil {
		t.Fatalf("冻结包绑定应通过校验: %v", err)
	}
	if len(table.ForPackage(frozen[0])) != 1 {
		t.Fatalf("冻结包绑定未写入表: %+v", table)
	}

	_, err = binder.Validate([]skills.Binding{
		{Package: "not-a-frozen-skill", OperationID: "skill.seo"},
	})
	if err == nil || !hasCode(err, skills.CodeSkillPackageUnknown) {
		t.Fatalf("未冻结包应被拒绝，得到 %v", err)
	}
}

// 显式传入的包集合仍按调用方集合校验。
func TestBinderExplicitPackages(t *testing.T) {
	binder := &skills.Binder{
		Registry: contracts.NewRegistry(),
		Packages: map[string]bool{"custom": true},
	}
	if _, err := binder.Validate([]skills.Binding{
		{Package: "custom", OperationID: "skill.seo"},
	}); err != nil {
		t.Fatalf("显式包集合校验失败: %v", err)
	}
	if _, err := binder.Validate([]skills.Binding{
		{Package: "seo", OperationID: "skill.seo"},
	}); err == nil || !hasCode(err, skills.CodeSkillPackageUnknown) {
		t.Fatalf("显式集合外的包应被拒绝，得到 %v", err)
	}
}

// hasCode 判断错误码，避免依赖 agent 包的辅助函数。
func hasCode(err error, code string) bool {
	var apiErr *contracts.Error
	return errors.As(err, &apiErr) && apiErr.Code == code
}
