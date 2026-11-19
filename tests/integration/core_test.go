package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/policy"
	"mygo-seo/internal/store"
)

// TestSiteScopePoolReuse 验证同一连接切换作用域后不泄漏上下文。
func TestSiteScopePoolReuse(t *testing.T) {
	resetDB(t)
	ws1, site1 := seedSite(t, "scope-one")
	ws2, site2 := seedSite(t, "scope-two")
	createJob(t, siteScope(ws1, site1), "ready")
	createJob(t, siteScope(ws2, site2), "ready")

	single, err := store.OpenWithOptions(context.Background(), testDSN, store.OpenOptions{MaxConns: 1})
	if err != nil {
		t.Fatalf("打开单连接池失败: %v", err)
	}
	defer single.Close()

	for i := 0; i < 3; i++ {
		if got := countJobs(t, single, siteScope(ws1, site1)); got != 1 {
			t.Fatalf("第 %d 轮站点一任务数 = %d，期望 1（作用域泄漏）", i+1, got)
		}
		if got := countJobs(t, single, siteScope(ws2, site2)); got != 1 {
			t.Fatalf("第 %d 轮站点二任务数 = %d，期望 1（作用域泄漏）", i+1, got)
		}
		if got := countJobs(t, single, workspaceScope(ws1)); got != 0 {
			t.Fatalf("workspace 作用域读到站点数据: %d", got)
		}
		if got := countJobs(t, single, deviceScope()); got != 0 {
			t.Fatalf("device 作用域读到业务数据: %d", got)
		}
		if got := countWorkspaces(t, single, workspaceScope(ws1)); got != 1 {
			t.Fatalf("workspace 一可见工作区数 = %d，期望 1", got)
		}
		if got := countWorkspaces(t, single, workspaceScope(ws2)); got != 1 {
			t.Fatalf("workspace 二可见工作区数 = %d，期望 1", got)
		}
	}
}

// TestCrossSiteFK 验证组合外键阻止跨站引用。
func TestCrossSiteFK(t *testing.T) {
	resetDB(t)
	ws1, _ := seedSite(t, "fk-one")
	_, site2 := seedSite(t, "fk-two")

	_, err := testAdmin.Exec(context.Background(),
		`INSERT INTO jobs(workspace_id, site_id, state) VALUES ($1, $2, 'draft')`, ws1, site2)
	if err == nil {
		t.Fatalf("跨站任务插入应被组合外键拒绝")
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("期望外键错误 23503，得到 %v", err)
	}
}

// TestApprovalParamHash 验证审批绑定操作、对象、参数哈希与有效期。
func TestApprovalParamHash(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "approval")
	params := json.RawMessage(`{"target":"example.com","url":"https://example.com/a"}`)
	hash, err := policy.HashParams(params)
	if err != nil {
		t.Fatalf("计算参数哈希失败: %v", err)
	}
	var approvalID string
	if err := testAdmin.QueryRow(context.Background(), `
		INSERT INTO approvals(workspace_id, site_id, operation, target, params_hash, status, expires_at)
		VALUES ($1, $2, 'submit.indexnow', 'example.com', $3, 'approved', now() + interval '1 hour')
		RETURNING id::text
	`, ws, site, hash).Scan(&approvalID); err != nil {
		t.Fatalf("插入审批失败: %v", err)
	}

	request := contracts.Request{
		Scope:      siteScope(ws, site),
		Operation:  "submit.indexnow",
		Params:     params,
		ApprovalID: approvalID,
	}
	if err := testStore.CheckApproval(context.Background(), request); err != nil {
		t.Fatalf("匹配的审批被拒绝: %v", err)
	}

	request.Params = json.RawMessage(`{"target":"example.com","url":"https://example.com/b"}`)
	wantCode(t, testStore.CheckApproval(context.Background(), request), contracts.CodeApprovalMismatch)

	request.Params = params
	if _, err := testAdmin.Exec(context.Background(),
		`UPDATE approvals SET expires_at = now() - interval '1 minute' WHERE id = $1::uuid`, approvalID); err != nil {
		t.Fatalf("设置过期失败: %v", err)
	}
	wantCode(t, testStore.CheckApproval(context.Background(), request), contracts.CodeApprovalExpired)

	if _, err := testAdmin.Exec(context.Background(), `
		UPDATE approvals SET status = 'pending', expires_at = now() + interval '1 hour' WHERE id = $1::uuid
	`, approvalID); err != nil {
		t.Fatalf("设置待审批失败: %v", err)
	}
	wantCode(t, testStore.CheckApproval(context.Background(), request), contracts.CodeApprovalMismatch)

	if _, err := testAdmin.Exec(context.Background(), `
		UPDATE approvals SET status = 'approved' WHERE id = $1::uuid
	`, approvalID); err != nil {
		t.Fatalf("恢复审批失败: %v", err)
	}
	otherWS, otherSite := seedSite(t, "approval-other")
	request.Scope = siteScope(otherWS, otherSite)
	wantCode(t, testStore.CheckApproval(context.Background(), request), contracts.CodeApprovalMismatch)

	request.ApprovalID = ""
	wantCode(t, testStore.CheckApproval(context.Background(), request), contracts.CodeApprovalRequired)
}

// TestPauseStopsClaims 验证暂停任务不再被领取。
func TestPauseStopsClaims(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "paused")
	scope := siteScope(ws, site)
	jobID := createJob(t, scope, "paused")
	nodeID := createNode(t, scope, jobID, "pending")

	_, err := testStore.ClaimInScope(context.Background(), scope, "worker-a")
	if !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("暂停任务不应被领取，得到 %v", err)
	}
	if _, err := testAdmin.Exec(context.Background(),
		`UPDATE jobs SET state = 'ready' WHERE id = $1::uuid`, jobID); err != nil {
		t.Fatalf("恢复任务失败: %v", err)
	}
	claimed, err := testStore.ClaimInScope(context.Background(), scope, "worker-a")
	if err != nil {
		t.Fatalf("恢复后领取失败: %v", err)
	}
	if claimed.ID != nodeID || claimed.State != "running" {
		t.Fatalf("领取结果不符: %+v", claimed)
	}

	// 租约过期模拟 worker 崩溃：同一节点可被重新领取，attempts 递增。
	if _, err := testAdmin.Exec(context.Background(),
		`UPDATE job_nodes SET lease_until = now() - interval '1 second' WHERE id = $1::uuid`, nodeID); err != nil {
		t.Fatalf("设置过期租约失败: %v", err)
	}
	reclaimed, err := testStore.ClaimInScope(context.Background(), scope, "worker-b")
	if err != nil {
		t.Fatalf("租约过期后重新领取失败: %v", err)
	}
	if reclaimed.ID != nodeID || reclaimed.Attempts != 2 || reclaimed.Worker != "worker-b" {
		t.Fatalf("租约恢复结果不符: %+v", reclaimed)
	}
}

// TestUnknownOutcomeRequiresReconcile 验证外部写入结果未知时只核对、不盲重试。
func TestUnknownOutcomeRequiresReconcile(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "unknown")
	scope := siteScope(ws, site)
	jobID := createJob(t, scope, "ready")
	nodeID := createNode(t, scope, jobID, "pending")

	var callID string
	if err := testAdmin.QueryRow(context.Background(), `
		INSERT INTO tool_calls(job_node_id, workspace_id, site_id, operation, target, params_hash, status, remote_id)
		VALUES ($1::uuid, $2, $3, 'submit.indexnow', 'example.com', 'hash', 'unknown', 'remote-1')
		RETURNING id::text
	`, nodeID, ws, site).Scan(&callID); err != nil {
		t.Fatalf("插入未知调用失败: %v", err)
	}

	outcome, err := testStore.ReconcileInScope(context.Background(), scope, callID)
	if err != nil {
		t.Fatalf("核对失败: %v", err)
	}
	if outcome.Status != "requires_readback" {
		t.Fatalf("unknown 状态应要求核对，得到 %q", outcome.Status)
	}
	wantCode(t, testStore.RetryToolCallInScope(context.Background(), scope, callID), contracts.CodeUnknownOutcome)

	if _, err := testAdmin.Exec(context.Background(), `
		UPDATE tool_calls SET status = 'succeeded', readback = '{"ok":true}'::jsonb WHERE id = $1::uuid
	`, callID); err != nil {
		t.Fatalf("设置读回结果失败: %v", err)
	}
	outcome, err = testStore.ReconcileInScope(context.Background(), scope, callID)
	if err != nil || outcome.Status != "succeeded" {
		t.Fatalf("读回后状态不符: %+v (%v)", outcome, err)
	}
	if err := testStore.RetryToolCallInScope(context.Background(), scope, callID); err != nil {
		t.Fatalf("已确认成功的调用应允许幂等处理: %v", err)
	}
}

// TestConcurrentClaim 验证两个 worker 只有一个能领取节点。
func TestConcurrentClaim(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "concurrent")
	scope := siteScope(ws, site)
	jobID := createJob(t, scope, "ready")
	createNode(t, scope, jobID, "pending")

	type result struct {
		node *store.JobNode
		err  error
	}
	ch := make(chan result, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			node, err := testStore.ClaimInScope(context.Background(), scope, fmt.Sprintf("worker-%d", index))
			ch <- result{node: node, err: err}
		}(i)
	}
	wg.Wait()
	close(ch)

	claimed, idle := 0, 0
	for outcome := range ch {
		switch {
		case outcome.err == nil:
			claimed++
			if outcome.node == nil {
				t.Fatalf("领取成功但节点为空")
			}
		case errors.Is(outcome.err, store.ErrNoJob):
			idle++
		default:
			t.Fatalf("领取出现非预期错误: %v", outcome.err)
		}
	}
	if claimed != 1 || idle != 1 {
		t.Fatalf("并发领取结果 = %d 成功 / %d 空闲，期望 1/1", claimed, idle)
	}
}

// TestBudgetReservation 验证 numeric 预留、余额上限与结算。
func TestBudgetReservation(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "budget")
	scope := siteScope(ws, site)
	if _, err := testAdmin.Exec(context.Background(), `
		INSERT INTO budgets(workspace_id, site_id, currency, limit_amount)
		VALUES ($1, $2, 'USD', 100)
	`, ws, site); err != nil {
		t.Fatalf("插入预算失败: %v", err)
	}

	reservationID, err := testStore.ReserveBudget(context.Background(), scope, "USD", "60")
	if err != nil {
		t.Fatalf("预留 60 失败: %v", err)
	}
	_, err = testStore.ReserveBudget(context.Background(), scope, "USD", "50")
	wantCode(t, err, contracts.CodeBudgetExceeded)

	if err := testStore.SettleBudget(context.Background(), scope, reservationID, "55"); err != nil {
		t.Fatalf("结算失败: %v", err)
	}
	var reserved, spent float64
	if err := testAdmin.QueryRow(context.Background(), `
		SELECT reserved_amount::float8, spent_amount::float8
		FROM budgets WHERE workspace_id = $1 AND site_id = $2 AND currency = 'USD'
	`, ws, site).Scan(&reserved, &spent); err != nil {
		t.Fatalf("读取预算失败: %v", err)
	}
	if reserved != 0 || spent != 55 {
		t.Fatalf("结算后预算 = reserved %.2f / spent %.2f，期望 0/55", reserved, spent)
	}
	var status string
	if err := testAdmin.QueryRow(context.Background(),
		`SELECT status FROM budget_reservations WHERE id = $1::uuid`, reservationID,
	).Scan(&status); err != nil {
		t.Fatalf("读取预留状态失败: %v", err)
	}
	if status != "settled" {
		t.Fatalf("预留状态 = %q，期望 settled", status)
	}
	wantCode(t, testStore.SettleBudget(context.Background(), scope, reservationID, "0"),
		contracts.CodeReservationNotFound)
	_, err = testStore.ReserveBudget(context.Background(), scope, "USD", "50")
	wantCode(t, err, contracts.CodeBudgetExceeded)
	_, err = testStore.ReserveBudget(context.Background(), scope, "EUR", "1")
	wantCode(t, err, contracts.CodeBudgetMissing)
}

// TestBootstrapOnce 验证首次初始化只发生一次。
func TestBootstrapOnce(t *testing.T) {
	resetDB(t)
	workspaceID, err := testStore.Bootstrap(context.Background(), "主工作区")
	if err != nil {
		t.Fatalf("首次初始化失败: %v", err)
	}
	if workspaceID <= 0 {
		t.Fatalf("工作区 ID 非法: %d", workspaceID)
	}
	_, err = testStore.Bootstrap(context.Background(), "第二次")
	wantCode(t, err, contracts.CodeAlreadyBootstrapped)
}

// TestCreateFirstSite 验证初始化后创建首站与重复键约束。
func TestCreateFirstSite(t *testing.T) {
	resetDB(t)
	workspaceID, err := testStore.Bootstrap(context.Background(), "建站工作区")
	if err != nil {
		t.Fatalf("初始化失败: %v", err)
	}
	siteID, err := testStore.CreateSite(context.Background(), workspaceID, "example.com", "example.com")
	if err != nil {
		t.Fatalf("创建首站失败: %v", err)
	}
	secondID, err := testStore.CreateSite(context.Background(), workspaceID, "other.com", "other.com")
	if err != nil {
		t.Fatalf("创建第二个站点失败: %v", err)
	}
	if siteID == secondID {
		t.Fatalf("站点 ID 不应重复")
	}
	if _, err := testStore.CreateSite(context.Background(), workspaceID, "example.com", "dup.example"); err == nil {
		t.Fatalf("重复 site_key 应被唯一约束拒绝")
	}
	_, err = testStore.CreateSite(context.Background(), 0, "bad", "bad.example")
	wantCode(t, err, contracts.CodeScopeMismatch)
}

// TestScopeRequired 验证缺少作用域或 ID 时显式失败。
func TestScopeRequired(t *testing.T) {
	resetDB(t)
	wantCode(t, testStore.WithScope(context.Background(), contracts.Scope{},
		func(context.Context, pgx.Tx) error { return nil }), contracts.CodeScopeRequired)
	wantCode(t, testStore.WithScope(context.Background(),
		contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1},
		func(context.Context, pgx.Tx) error { return nil }), contracts.CodeScopeMismatch)
	_, err := testStore.CreateJob(context.Background(), contracts.Scope{}, "ready", "")
	wantCode(t, err, contracts.CodeScopeRequired)
	_, claimErr := testStore.Claim(context.Background(), "worker")
	wantCode(t, claimErr, contracts.CodeScopeRequired)

	var jobCount int
	if err := testStore.WithScope(context.Background(), deviceScope(), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&jobCount)
	}); err != nil {
		t.Fatalf("device 作用域查询失败: %v", err)
	}
	if jobCount != 0 {
		t.Fatalf("device 作用域读到业务数据: %d", jobCount)
	}
}

// TestWorkspaceCannotReadSiteData 验证 workspace 作用域不访问站点数据，
// 且应用角色不能自行创建空间。
func TestWorkspaceCannotReadSiteData(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "workspace-isolation")
	createJob(t, siteScope(ws, site), "ready")

	var jobs, sites int
	if err := testStore.WithScope(context.Background(), workspaceScope(ws), func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&jobs); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM sites`).Scan(&sites)
	}); err != nil {
		t.Fatalf("workspace 作用域查询失败: %v", err)
	}
	if jobs != 0 {
		t.Fatalf("workspace 作用域读到站点任务: %d", jobs)
	}
	if sites != 1 {
		t.Fatalf("workspace 作用域应读到所属站点 1 个，得到 %d", sites)
	}
	if got := countJobs(t, testStore, siteScope(ws, site)); got != 1 {
		t.Fatalf("site 作用域任务数 = %d，期望 1", got)
	}

	err := testStore.WithScope(context.Background(), workspaceScope(ws), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO workspaces(name) VALUES ('越权创建')`)
		return err
	})
	if err == nil {
		t.Fatalf("应用角色不应能自行创建空间")
	}

	var bypassRLS, superuser bool
	if err := testAdmin.QueryRow(context.Background(),
		`SELECT rolbypassrls, rolsuper FROM pg_roles WHERE rolname = 'mygo_seo_app'`,
	).Scan(&bypassRLS, &superuser); err != nil {
		t.Fatalf("读取应用角色属性失败: %v", err)
	}
	if bypassRLS || superuser {
		t.Fatalf("应用角色不得拥有 BYPASSRLS 或超级用户")
	}
}
