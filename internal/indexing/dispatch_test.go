package indexing

import (
	"context"
	"testing"

	"mygo-seo/internal/contracts"
)

// TestRegisterActions 确保六个提交动作都能注册并映射到正确的 handler。
func TestRegisterActions(t *testing.T) {
	registered := make(map[string]func(context.Context, contracts.Request) (contracts.Result, error))
	RegisterActions(func(op string, handler func(context.Context, contracts.Request) (contracts.Result, error)) {
		registered[op] = handler
	}, NewSubmitter(nil))
	if len(registered) != len(Actions) {
		t.Fatalf("注册动作数 = %d，期望 %d", len(registered), len(Actions))
	}
	for _, action := range Actions {
		handler, ok := registered[Operation(action)]
		if !ok {
			t.Errorf("未注册动作 %s", action)
			continue
		}
		// 无数据库连接时必须显式 dependency_missing，而不是静默成功。
		result, err := handler(context.Background(), contracts.Request{
			Scope:     contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2},
			Operation: Operation(action),
			Params:    nil,
		})
		if err == nil || result.Status != contracts.StatusDependencyMissing {
			t.Errorf("动作 %s 无数据库连接时应 dependency_missing，得到 status=%s err=%v", action, result.Status, err)
		}
	}
}
