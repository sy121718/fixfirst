package integration_test

import (
	"context"
	"testing"

	"mygo-seo/internal/contracts"
)

// TestEventCursorResume 验证事件游标恢复与跨站不可见。
func TestEventCursorResume(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "events")
	scope := siteScope(ws, site)
	jobID := createJob(t, scope, "ready")
	nodeID := createNode(t, scope, jobID, "pending")

	if err := testStore.TransitionInScope(context.Background(), scope, nodeID, 0, contracts.JobRunning); err != nil {
		t.Fatalf("第一次推进失败: %v", err)
	}
	if err := testStore.TransitionInScope(context.Background(), scope, nodeID, 1, contracts.JobSucceeded); err != nil {
		t.Fatalf("第二次推进失败: %v", err)
	}

	all, err := testStore.ReadEvents(context.Background(), scope, jobID, 0)
	if err != nil {
		t.Fatalf("读取事件失败: %v", err)
	}
	if len(all) != 2 || all[0].Seq != 1 || all[1].Seq != 2 {
		t.Fatalf("事件游标不符: %+v", all)
	}
	tail, err := testStore.ReadEvents(context.Background(), scope, jobID, 1)
	if err != nil {
		t.Fatalf("续读事件失败: %v", err)
	}
	if len(tail) != 1 || tail[0].Seq != 2 {
		t.Fatalf("续读结果不符: %+v", tail)
	}

	otherWS, otherSite := seedSite(t, "events-other")
	leaked, err := testStore.ReadEvents(context.Background(), siteScope(otherWS, otherSite), jobID, 0)
	if err != nil {
		t.Fatalf("跨站读取不应报错: %v", err)
	}
	if len(leaked) != 0 {
		t.Fatalf("跨站事件泄漏: %+v", leaked)
	}
}
