package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/indexing"
)

// TestRunManagedDoesNotShadowCrawlQueue 确保托管的 crawl-queue 降级分支已移除。
// crawl-queue 的真实实现由 cli.go 直接分发，runManaged 再保留同名 case 只会遮蔽真实实现。
func TestRunManagedDoesNotShadowCrawlQueue(t *testing.T) {
	var stdout, stderr bytes.Buffer
	_, handled := runManaged([]string{"crawl-queue", "--url", "https://example.com"}, &stdout, &stderr)
	if handled {
		t.Fatal("runManaged 不应接管 crawl-queue；真实实现由 cli.Run 直接分发")
	}
}

// TestSubmitActionsRegisteredOnDispatcher 确保 CLI 提交动作经 RegisterActions 注册到统一分发器，
// 而不是直接调用 Submitter.Submit 绕过注册。
func TestSubmitActionsRegisteredOnDispatcher(t *testing.T) {
	dispatcher := app.New(contracts.NewRegistry())
	registerSubmitActions(dispatcher, indexing.NewSubmitter(nil))

	req := contracts.Request{
		Operation: indexing.Operation(indexing.ActionIndexNow),
		Scope:     contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2},
		Params:    json.RawMessage(`{"confirm":true}`),
	}
	result, err := dispatcher.Execute(context.Background(), req)
	if err == nil || result.Status != contracts.StatusDependencyMissing {
		t.Fatalf("注册后执行应经 handler 返回 dependency_missing，得到 status=%s err=%v", result.Status, err)
	}
}
