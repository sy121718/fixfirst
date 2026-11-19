package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/research"
	"mygo-seo/internal/service"
	"mygo-seo/internal/store"
)

// t10Count 统计满足条件的行数，供 T10 用例断言持久化证据。
func t10Count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := testAdmin.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("统计失败: %v (sql=%s)", err, sql)
	}
	return n
}

// t10Budget 为站点写入预算，付费任务发起前必须已配置。
func t10Budget(t *testing.T, ws, site int64, limit string) {
	t.Helper()
	if _, err := testAdmin.Exec(context.Background(), `
		INSERT INTO budgets(workspace_id, site_id, currency, limit_amount) VALUES ($1, $2, 'USD', $3::numeric)
	`, ws, site, limit); err != nil {
		t.Fatalf("插入预算失败: %v", err)
	}
}

// t10Scheduler 构造仅处理指定站点的调度器。
func t10Scheduler(sites []contracts.Scope, exec service.Executor) *service.Scheduler {
	return service.NewScheduler(testStore,
		service.WithSites(sites...),
		service.WithExecutor(exec),
	)
}

// t10DailySpec 构造每日计划；kind 为 daily_check 时忽略 weekday。
func t10DailySpec(scope contracts.Scope, key, timezone string, hour, minute int) service.ScheduleSpec {
	return service.ScheduleSpec{
		Scope: scope, Kind: service.KindDailyCheck, ScheduleKey: key,
		Timezone: timezone, Hour: hour, Minute: minute, Weekday: time.Monday, Enabled: true,
	}
}

// t10WeeklySpec 构造每周计划。
func t10WeeklySpec(scope contracts.Scope, key, timezone string, weekday time.Weekday, hour, minute int) service.ScheduleSpec {
	return service.ScheduleSpec{
		Scope: scope, Kind: service.KindWeeklyAudit, ScheduleKey: key,
		Timezone: timezone, Hour: hour, Minute: minute, Weekday: weekday, Enabled: true,
	}
}

// TestScheduleDedup 验证按工作区/站点/计划唯一键去重，且同一周期只运行一次。
func TestScheduleDedup(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "sched")
	scope := siteScope(ws, site)

	var calls int32
	sched := t10Scheduler([]contracts.Scope{scope}, service.ExecutorFunc(
		func(ctx context.Context, job service.ScheduledJob) (string, error) {
			atomic.AddInt32(&calls, 1)
			return "succeeded", nil
		}))

	spec := t10WeeklySpec(scope, "primary", "UTC", time.Monday, 9, 0)
	id1, err := sched.UpsertSchedule(context.Background(), spec)
	if err != nil {
		t.Fatalf("写入计划失败: %v", err)
	}
	id2, err := sched.UpsertSchedule(context.Background(), spec)
	if err != nil {
		t.Fatalf("重复写入计划失败: %v", err)
	}
	if id1 != id2 {
		t.Fatalf("同一计划唯一键应复用同一行: %s != %s", id1, id2)
	}
	if n := t10Count(t, `SELECT count(*) FROM scheduled_jobs WHERE workspace_id=$1 AND site_id=$2`, ws, site); n != 1 {
		t.Fatalf("计划唯一键未去重，行数 = %d", n)
	}

	// 2026-11-16 是周一：到点后同一时刻重复 Tick 只运行一次。
	monday := time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		if err := sched.Tick(context.Background(), monday); err != nil {
			t.Fatalf("第 %d 次 Tick 失败: %v", i+1, err)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("同一周期执行次数 = %d，期望 1", got)
	}
	// 同一 ISO 周内再次 Tick 不重复运行。
	if err := sched.Tick(context.Background(), monday.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("同周 Tick 失败: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("同周重复执行次数 = %d，期望 1", got)
	}
	// 下一周的周一再次运行。
	if err := sched.Tick(context.Background(), monday.AddDate(0, 0, 7)); err != nil {
		t.Fatalf("下周 Tick 失败: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("跨周执行次数 = %d，期望 2", got)
	}
	if n := t10Count(t, `SELECT count(*) FROM scheduled_job_runs WHERE workspace_id=$1 AND site_id=$2 AND status='succeeded'`, ws, site); n != 2 {
		t.Fatalf("成功运行记录 = %d，期望 2", n)
	}

	// T05 未完成（没有报告执行器）时周审计记录 dependency_missing，不伪造结果。
	ws2, site2 := seedSite(t, "sched-nodep")
	scope2 := siteScope(ws2, site2)
	noDep := service.NewScheduler(testStore,
		service.WithSites(scope2),
		service.WithWeekly(service.NewWeekly(nil)),
	)
	if _, err := noDep.UpsertSchedule(context.Background(), t10WeeklySpec(scope2, "primary", "UTC", time.Monday, 9, 0)); err != nil {
		t.Fatalf("写入无依赖计划失败: %v", err)
	}
	if err := noDep.Tick(context.Background(), monday); err != nil {
		t.Fatalf("无依赖 Tick 失败: %v", err)
	}
	if n := t10Count(t, `SELECT count(*) FROM scheduled_job_runs WHERE workspace_id=$1 AND site_id=$2 AND status='dependency_missing'`, ws2, site2); n != 1 {
		t.Fatalf("dependency_missing 记录 = %d，期望 1", n)
	}
	if n := t10Count(t, `SELECT count(*) FROM scheduled_job_runs WHERE workspace_id=$1 AND site_id=$2 AND status='succeeded'`, ws2, site2); n != 0 {
		t.Fatalf("缺少 T05 时不得记录成功，实际 = %d", n)
	}
}

// TestDSTSchedule 验证夏令时缺失小时不漏跑、重复小时不双跑。
func TestDSTSchedule(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "dst-spring")
	scope := siteScope(ws, site)
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("加载时区失败: %v", err)
	}

	var calls int32
	sched := t10Scheduler([]contracts.Scope{scope}, service.ExecutorFunc(
		func(ctx context.Context, job service.ScheduledJob) (string, error) {
			atomic.AddInt32(&calls, 1)
			return "succeeded", nil
		}))
	// 2026-03-08 02:30 在纽约不存在（时钟跳到 03:00）。
	if _, err := sched.UpsertSchedule(context.Background(),
		t10DailySpec(scope, "daily", "America/New_York", 2, 30)); err != nil {
		t.Fatalf("写入计划失败: %v", err)
	}
	// 目标时刻前不运行。
	before := time.Date(2026, 3, 8, 1, 45, 0, 0, ny)
	if err := sched.Tick(context.Background(), before); err != nil {
		t.Fatalf("Tick 失败: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("缺失小时之前的执行次数 = %d，期望 0", got)
	}
	// 进入跳变后的第一个有效时刻：必须补跑一次。
	after := time.Date(2026, 3, 8, 3, 5, 0, 0, ny)
	if err := sched.Tick(context.Background(), after); err != nil {
		t.Fatalf("Tick 失败: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("缺失小时补跑次数 = %d，期望 1", got)
	}
	// 同一本地日期再次 Tick 不重复。
	if err := sched.Tick(context.Background(), time.Date(2026, 3, 8, 4, 0, 0, 0, ny)); err != nil {
		t.Fatalf("Tick 失败: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("缺失小时重复执行次数 = %d，期望 1", got)
	}

	// 2026-11-01 01:30 在纽约出现两次，只能运行一次。
	ws2, site2 := seedSite(t, "dst-fall")
	scope2 := siteScope(ws2, site2)
	var fallCalls int32
	fall := t10Scheduler([]contracts.Scope{scope2}, service.ExecutorFunc(
		func(ctx context.Context, job service.ScheduledJob) (string, error) {
			atomic.AddInt32(&fallCalls, 1)
			return "succeeded", nil
		}))
	if _, err := fall.UpsertSchedule(context.Background(),
		t10DailySpec(scope2, "daily", "America/New_York", 1, 30)); err != nil {
		t.Fatalf("写入秋令计划失败: %v", err)
	}
	first := time.Date(2026, 11, 1, 1, 30, 0, 0, ny) // EDT 第一次
	second := first.Add(time.Hour)                   // EST 第二次
	if err := fall.Tick(context.Background(), first); err != nil {
		t.Fatalf("秋季首次 Tick 失败: %v", err)
	}
	if err := fall.Tick(context.Background(), second); err != nil {
		t.Fatalf("秋季重复小时 Tick 失败: %v", err)
	}
	if got := atomic.LoadInt32(&fallCalls); got != 1 {
		t.Fatalf("重复小时执行次数 = %d，期望 1", got)
	}
	if n := t10Count(t, `SELECT count(*) FROM scheduled_job_runs WHERE workspace_id=$1 AND site_id=$2`, ws2, site2); n != 1 {
		t.Fatalf("重复小时运行记录 = %d，期望 1", n)
	}
}

// TestQuotaInspection 验证 URL Inspection 按站点/日期计数，超额显式失败并保留额度证据。
func TestQuotaInspection(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "quota")
	scope := siteScope(ws, site)
	const day = "2026-11-19"

	quota := service.NewQuota(testStore)
	if err := quota.Configure(context.Background(), scope, service.QuotaURLInspection, day, 2); err != nil {
		t.Fatalf("配置配额失败: %v", err)
	}
	for i := 1; i <= 2; i++ {
		usage, err := quota.ConsumeInspection(context.Background(), scope, day, 1)
		if err != nil {
			t.Fatalf("第 %d 次消耗失败: %v", i, err)
		}
		if usage.Used != i || usage.Limit != 2 {
			t.Fatalf("第 %d 次用量 = %+v", i, usage)
		}
	}
	_, err := quota.ConsumeInspection(context.Background(), scope, day, 1)
	wantCode(t, err, service.CodeQuotaExceeded)
	var apiErr *contracts.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("配额错误类型不符: %T", err)
	}
	var evidence map[string]any
	if err := json.Unmarshal(apiErr.Details, &evidence); err != nil {
		t.Fatalf("额度证据不是 JSON: %v", err)
	}
	if evidence["used"] != float64(2) || evidence["limit"] != float64(2) || evidence["requested"] != float64(1) {
		t.Fatalf("额度证据不完整: %+v", evidence)
	}
	// 超额失败不得推进计数：证据行保持 2/2。
	var used, limit int
	if err := testAdmin.QueryRow(context.Background(), `
		SELECT used, limit_amount FROM quota_usage
		WHERE workspace_id=$1 AND site_id=$2 AND quota_kind=$3 AND quota_day=$4::date
	`, ws, site, service.QuotaURLInspection, day).Scan(&used, &limit); err != nil {
		t.Fatalf("读取配额失败: %v", err)
	}
	if used != 2 || limit != 2 {
		t.Fatalf("超额后配额 = %d/%d，期望 2/2", used, limit)
	}
	// 不同日期独立计数：次日需按日配置额度，已用计数从 0 开始。
	if err := quota.Configure(context.Background(), scope, service.QuotaURLInspection, "2026-11-20", 2); err != nil {
		t.Fatalf("配置次日配额失败: %v", err)
	}
	next, err := quota.ConsumeInspection(context.Background(), scope, "2026-11-20", 1)
	if err != nil {
		t.Fatalf("次日本应可消耗: %v", err)
	}
	if next.Used != 1 {
		t.Fatalf("次日用量 = %d，期望 1", next.Used)
	}
	// 未配置配额的日期显式失败，不视为无限额度。
	_, err = quota.ConsumeInspection(context.Background(), scope, "2026-11-21", 1)
	wantCode(t, err, service.CodeQuotaExceeded)
}

// t10Adapter 是研究提供方的本地假实现，不联网、不产生真实费用。
type t10Adapter struct {
	ready atomic.Bool
	polls int32
}

// Name 返回提供方标识。
func (a *t10Adapter) Name() string { return research.ProviderDataForSEO }

// Run 发起一个异步任务，返回已付费的任务 ID 与未知费用。
func (a *t10Adapter) Run(ctx context.Context, req research.Request) (research.Outcome, error) {
	return research.Outcome{
		Pending: true, TaskID: "task-t10", Cost: "0.05", Currency: "USD",
		Extra: map[string]any{"provider": research.ProviderDataForSEO},
	}, nil
}

// Poll 免费续取：未就绪返回 pending，就绪返回行。
func (a *t10Adapter) Poll(ctx context.Context, ref research.PollRef) (research.Outcome, error) {
	atomic.AddInt32(&a.polls, 1)
	if !a.ready.Load() {
		return research.Outcome{Pending: true, TaskID: ref.TaskID}, nil
	}
	return research.Outcome{
		Rows: []map[string]any{{"url": "https://example.com/a"}},
		Cost: "0.05", Currency: "USD", TaskID: ref.TaskID, Cacheable: true,
	}, nil
}

// TestResumePaidTask 验证复用研究服务的免费轮询续取，不重复计费、不新建任务。
func TestResumePaidTask(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "resume-t10")
	scope := siteScope(ws, site)
	t10Budget(t, ws, site, "100")

	adapter := &t10Adapter{}
	researchSvc := research.NewService(testStore, adapter)
	result, err := researchSvc.Execute(context.Background(), research.Request{
		Scope: scope, Provider: research.ProviderDataForSEO, Action: research.ActionAIAnswers,
		Target: "example.com", Keywords: []string{"alpha"}, Country: "us",
	})
	if err != nil {
		t.Fatalf("发起付费任务失败: %v", err)
	}
	if !result.Pending || result.TaskID == "" {
		t.Fatalf("未返回可续取的任务: %+v", result)
	}

	tasks := service.NewLongTasks(researchSvc)
	first, err := tasks.ResumePaidTask(context.Background(), scope, result.TaskID)
	if err != nil {
		t.Fatalf("首次续取失败: %v", err)
	}
	if !first.Pending {
		t.Fatalf("任务未就绪却返回完成: %+v", first)
	}
	adapter.ready.Store(true)
	done, err := tasks.ResumePaidTask(context.Background(), scope, result.TaskID)
	if err != nil {
		t.Fatalf("续取失败: %v", err)
	}
	if done.Pending || len(done.Rows) == 0 {
		t.Fatalf("续取未得到结果: %+v", done)
	}
	// 断线续取不重复计费：只有首次发起产生预留。
	if n := t10Count(t, `SELECT count(*) FROM usage_ledger WHERE workspace_id=$1 AND site_id=$2 AND reservation_id IS NOT NULL`, ws, site); n != 1 {
		t.Fatalf("轮询不应新增预留，预留记录 = %d", n)
	}
	if n := t10Count(t, `SELECT count(*) FROM provider_tasks WHERE workspace_id=$1 AND site_id=$2 AND provider_task_id='task-t10'`, ws, site); n != 1 {
		t.Fatalf("轮询不应新建提供方任务，任务数 = %d", n)
	}
	if got := atomic.LoadInt32(&adapter.polls); got != 2 {
		t.Fatalf("轮询次数 = %d，期望 2", got)
	}
	// 未知任务显式失败，不虚构结果。
	_, err = tasks.ResumePaidTask(context.Background(), scope, "missing-task")
	wantCode(t, err, research.CodeTaskNotFound)
}

// TestWebhookSignature 验证 HMAC-SHA256 签名、版本轮换与秘密不外泄。
func TestWebhookSignature(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "webhook")
	scope := siteScope(ws, site)
	secretV1 := []byte("t10-webhook-secret-one")
	ring := service.NewSecretRing(1, secretV1)

	var requests []service.WebhookRequest
	notify := service.NewNotify(testStore, func(ctx context.Context, req service.WebhookRequest) error {
		requests = append(requests, req)
		return nil
	}, ring)

	ctx := store.WithScopeContext(context.Background(), scope)
	eventID, err := notify.Enqueue(context.Background(), scope, service.Event{
		Key: "weekly.audit.done", Endpoint: "https://example.invalid/hook",
		Payload: map[string]any{"site": "example.com", "openFindings": 3},
	})
	if err != nil {
		t.Fatalf("入队通知失败: %v", err)
	}
	again, err := notify.Enqueue(context.Background(), scope, service.Event{
		Key: "weekly.audit.done", Endpoint: "https://example.invalid/hook",
		Payload: map[string]any{"site": "example.com", "openFindings": 3},
	})
	if err != nil {
		t.Fatalf("重复入队失败: %v", err)
	}
	if again != eventID {
		t.Fatalf("同一事件键应复用 outbox 行: %s != %s", again, eventID)
	}
	if n := t10Count(t, `SELECT count(*) FROM notification_outbox WHERE workspace_id=$1 AND site_id=$2`, ws, site); n != 1 {
		t.Fatalf("通知去重失败，行数 = %d", n)
	}
	if err := notify.Deliver(ctx, eventID); err != nil {
		t.Fatalf("投递失败: %v", err)
	}
	if len(requests) != 1 {
		t.Fatalf("投递请求数 = %d，期望 1", len(requests))
	}
	if !t10VerifyRequest(t, requests[0], secretV1, 1) {
		t.Fatalf("v1 签名校验失败")
	}

	// 轮换密钥：新事件用新版本签名，旧事件仍可按旧版本核对。
	newVersion := ring.Rotate([]byte("t10-webhook-secret-two"))
	if newVersion != 2 {
		t.Fatalf("轮换后的版本 = %d，期望 2", newVersion)
	}
	event2, err := notify.Enqueue(context.Background(), scope, service.Event{
		Key: "index.dropped", Endpoint: "https://example.invalid/hook", Payload: map[string]any{"count": 1},
	})
	if err != nil {
		t.Fatalf("轮换后入队失败: %v", err)
	}
	if err := notify.Deliver(ctx, event2); err != nil {
		t.Fatalf("轮换后投递失败: %v", err)
	}
	if len(requests) != 2 {
		t.Fatalf("投递请求数 = %d，期望 2", len(requests))
	}
	if !t10VerifyRequest(t, requests[1], []byte("t10-webhook-secret-two"), 2) {
		t.Fatalf("v2 签名校验失败")
	}
	if t10VerifyRequest(t, requests[1], secretV1, 2) {
		t.Fatalf("新版本签名不应由旧密钥验证通过")
	}
	if !t10VerifyRequest(t, requests[0], secretV1, 1) {
		t.Fatalf("旧事件签名在轮换后仍应可核对")
	}

	// 秘密不得出现在字符串化输出中。
	for _, text := range []string{fmt.Sprintf("%v", ring), fmt.Sprintf("%v", notify), fmt.Sprintf("%+v", requests)} {
		if strings.Contains(text, string(secretV1)) || strings.Contains(text, "t10-webhook-secret-two") {
			t.Fatalf("字符串化输出泄露秘密: %s", text)
		}
	}
}

// t10VerifyRequest 按请求头中的时间戳与版本核对签名。
func t10VerifyRequest(t *testing.T, req service.WebhookRequest, secret []byte, version int) bool {
	t.Helper()
	if req.Headers[service.HeaderSecretVersion] != strconv.Itoa(version) {
		return false
	}
	ts, err := strconv.ParseInt(req.Headers[service.HeaderTimestamp], 10, 64)
	if err != nil {
		return false
	}
	return service.VerifyWebhookVersioned(secret, version, ts, req.Body, req.Headers[service.HeaderSignature])
}

// TestNotificationRetry 验证失败重试、指数退避与送达后状态。
func TestNotificationRetry(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "notify-retry")
	scope := siteScope(ws, site)
	ring := service.NewSecretRing(1, []byte("t10-retry-secret"))

	base := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	now := base
	var calls int32
	notify := service.NewNotify(testStore, func(ctx context.Context, req service.WebhookRequest) error {
		if atomic.AddInt32(&calls, 1) <= 2 {
			return errors.New("transport down")
		}
		return nil
	}, ring,
		service.WithNotifyClock(func() time.Time { return now }),
		service.WithRetryPolicy(5, time.Second),
	)

	eventID, err := notify.Enqueue(context.Background(), scope, service.Event{
		Key: "quota.warning", Endpoint: "https://example.invalid/hook", Payload: map[string]any{"used": 90},
	})
	if err != nil {
		t.Fatalf("入队失败: %v", err)
	}
	ctx := store.WithScopeContext(context.Background(), scope)

	if err := notify.Deliver(ctx, eventID); err == nil {
		t.Fatalf("第一次投递应失败")
	}
	if got := t10Count(t, `SELECT attempts FROM notification_outbox WHERE id=$1::uuid`, eventID); got != 1 {
		t.Fatalf("第一次失败后 attempts = %d，期望 1", got)
	}
	if got := t10NextAttempt(t, eventID); !got.Equal(base.Add(time.Second)) {
		t.Fatalf("首次退避时间 = %v，期望 %v", got, base.Add(time.Second))
	}

	// 未到退避时间不得重发。
	now = base.Add(500 * time.Millisecond)
	err = notify.Deliver(ctx, eventID)
	wantCode(t, err, service.CodeNotificationNotDue)
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("退避窗口内不应重发，调用次数 = %d", got)
	}

	// 到达退避时间后再次失败，退避翻倍。
	now = base.Add(time.Second)
	if err := notify.Deliver(ctx, eventID); err == nil {
		t.Fatalf("第二次投递应失败")
	}
	if got := t10Count(t, `SELECT attempts FROM notification_outbox WHERE id=$1::uuid`, eventID); got != 2 {
		t.Fatalf("第二次失败后 attempts = %d，期望 2", got)
	}
	if got := t10NextAttempt(t, eventID); !got.Equal(base.Add(3 * time.Second)) {
		t.Fatalf("第二次退避时间 = %v，期望 %v", got, base.Add(3*time.Second))
	}

	// 第三次成功：状态 delivered、记录送达时间。
	now = base.Add(3 * time.Second)
	if err := notify.Deliver(ctx, eventID); err != nil {
		t.Fatalf("第三次投递应成功: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("投递调用次数 = %d，期望 3", got)
	}
	var status string
	var deliveredAt time.Time
	if err := testAdmin.QueryRow(context.Background(), `
		SELECT status, COALESCE(delivered_at, to_timestamp(0))
		FROM notification_outbox WHERE id=$1::uuid
	`, eventID).Scan(&status, &deliveredAt); err != nil {
		t.Fatalf("读取通知状态失败: %v", err)
	}
	if status != "delivered" || !deliveredAt.Equal(base.Add(3*time.Second)) {
		t.Fatalf("送达状态 = %s @ %v，期望 delivered @ %v", status, deliveredAt, base.Add(3*time.Second))
	}
}

// t10NextAttempt 读取退避时间。
func t10NextAttempt(t *testing.T, eventID string) time.Time {
	t.Helper()
	var next time.Time
	if err := testAdmin.QueryRow(context.Background(), `
		SELECT COALESCE(next_attempt_at, to_timestamp(0)) FROM notification_outbox WHERE id=$1::uuid
	`, eventID).Scan(&next); err != nil {
		t.Fatalf("读取退避时间失败: %v", err)
	}
	return next
}

// TestMachineRevoked 验证绑定、轮换、撤销，以及撤销后不能同步或调度。
func TestMachineRevoked(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "machine")
	scope := siteScope(ws, site)

	accounts := service.NewAccounts(testStore)
	cred, err := accounts.Bind(context.Background(), ws, "desktop-a")
	if err != nil {
		t.Fatalf("绑定机器失败: %v", err)
	}
	if _, err := accounts.Authenticate(context.Background(), ws, cred.MachineID, cred.Token); err != nil {
		t.Fatalf("绑定后认证失败: %v", err)
	}
	rotated, err := accounts.Rotate(context.Background(), ws, cred.MachineID, cred.Token)
	if err != nil {
		t.Fatalf("凭据轮换失败: %v", err)
	}
	if rotated.Version != 2 || rotated.Token == cred.Token {
		t.Fatalf("轮换结果异常: %+v", rotated)
	}
	_, err = accounts.Authenticate(context.Background(), ws, cred.MachineID, cred.Token)
	wantCode(t, err, service.CodeCredentialInvalid)
	if _, err := accounts.Authenticate(context.Background(), ws, rotated.MachineID, rotated.Token); err != nil {
		t.Fatalf("轮换后新凭据认证失败: %v", err)
	}

	// 撤销前调度与同步均可用。
	executed := int32(0)
	sched := service.NewScheduler(testStore,
		service.WithSites(scope),
		service.WithExecutor(service.ExecutorFunc(func(ctx context.Context, job service.ScheduledJob) (string, error) {
			atomic.AddInt32(&executed, 1)
			return "succeeded", nil
		})),
		service.WithMachine(accounts, ws, rotated.MachineID, rotated.Token),
	)
	if _, err := sched.UpsertSchedule(context.Background(), t10DailySpec(scope, "daily", "UTC", 8, 0)); err != nil {
		t.Fatalf("写入计划失败: %v", err)
	}
	syncer := service.NewSync(testStore, accounts)
	batch := service.SyncBatch{
		Scope: scope, MachineID: rotated.MachineID, Token: rotated.Token,
		Records: []service.SyncRecord{{
			Entity: "site", EntityID: "example.com", Version: 1,
			UpdatedAt: time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC),
			Payload:   json.RawMessage(`{"title":"before"}`),
		}},
	}
	if _, err := syncer.Apply(context.Background(), batch); err != nil {
		t.Fatalf("撤销前同步失败: %v", err)
	}

	if err := accounts.Revoke(context.Background(), ws, rotated.MachineID); err != nil {
		t.Fatalf("撤销失败: %v", err)
	}
	_, err = accounts.Authenticate(context.Background(), ws, rotated.MachineID, rotated.Token)
	wantCode(t, err, service.CodeMachineRevoked)
	_, err = accounts.Rotate(context.Background(), ws, rotated.MachineID, rotated.Token)
	wantCode(t, err, service.CodeMachineRevoked)

	// 撤销后同步被拒绝。
	_, err = syncer.Apply(context.Background(), batch)
	wantCode(t, err, service.CodeMachineRevoked)

	// 撤销后调度不领取任务。
	err = sched.Tick(context.Background(), time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC))
	wantCode(t, err, service.CodeMachineRevoked)
	if got := atomic.LoadInt32(&executed); got != 0 {
		t.Fatalf("撤销后仍执行了 %d 次任务", got)
	}
	if n := t10Count(t, `SELECT count(*) FROM scheduled_job_runs WHERE workspace_id=$1 AND site_id=$2`, ws, site); n != 0 {
		t.Fatalf("撤销后不应产生运行记录，实际 = %d", n)
	}
}

// TestSyncConflict 验证版本/时间戳冲突不静默覆盖，且重复批次幂等。
func TestSyncConflict(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "sync")
	scope := siteScope(ws, site)
	accounts := service.NewAccounts(testStore)
	cred, err := accounts.Bind(context.Background(), ws, "desktop-sync")
	if err != nil {
		t.Fatalf("绑定机器失败: %v", err)
	}
	syncer := service.NewSync(testStore, accounts)
	base := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)

	apply := func(version int64, updatedAt time.Time, payload string) service.SyncResult {
		t.Helper()
		result, err := syncer.Apply(context.Background(), service.SyncBatch{
			Scope: scope, MachineID: cred.MachineID, Token: cred.Token,
			Records: []service.SyncRecord{{
				Entity: "settings", EntityID: "example.com", Version: version,
				UpdatedAt: updatedAt, Payload: json.RawMessage(payload),
			}},
		})
		if err != nil {
			t.Fatalf("同步 v%d 失败: %v", version, err)
		}
		return result
	}

	first := apply(1, base, `{"theme":"light"}`)
	if first.Applied != 1 || len(first.Conflicts) != 0 {
		t.Fatalf("首次同步结果异常: %+v", first)
	}
	// 幂等：同版本同内容不重复写入。
	repeat := apply(1, base, `{"theme":"light"}`)
	if repeat.Applied != 0 || repeat.Unchanged != 1 || len(repeat.Conflicts) != 0 {
		t.Fatalf("重复批次不幂等: %+v", repeat)
	}
	// 同版本不同内容：版本冲突，本地不覆盖。
	conflict := apply(1, base, `{"theme":"dark"}`)
	if conflict.Applied != 0 || len(conflict.Conflicts) != 1 || conflict.Conflicts[0].Reason != service.SyncConflictVersion {
		t.Fatalf("同版本冲突未显式报告: %+v", conflict)
	}
	if got := t10SyncPayload(t, ws, site); got != `{"theme": "light"}` {
		t.Fatalf("同版本冲突后本地被覆盖: %s", got)
	}

	// 更高版本且时间更新：应用。
	newer := apply(2, base.Add(time.Hour), `{"theme":"dark"}`)
	if newer.Applied != 1 {
		t.Fatalf("更高版本未被应用: %+v", newer)
	}
	// 更高版本但时间更旧：时间戳冲突，不覆盖。
	stale := apply(3, base.Add(-time.Hour), `{"theme":"sepia"}`)
	if stale.Applied != 0 || len(stale.Conflicts) != 1 || stale.Conflicts[0].Reason != service.SyncConflictTimestamp {
		t.Fatalf("时间戳冲突未显式报告: %+v", stale)
	}
	if got := t10SyncPayload(t, ws, site); got != `{"theme": "dark"}` {
		t.Fatalf("时间戳冲突后本地被覆盖: %s", got)
	}
	if n := t10Count(t, `SELECT count(*) FROM sync_conflicts WHERE workspace_id=$1 AND site_id=$2`, ws, site); n != 2 {
		t.Fatalf("冲突审计记录 = %d，期望 2", n)
	}
}

// t10SyncPayload 读取同步记录中的本地内容。
func t10SyncPayload(t *testing.T, ws, site int64) string {
	t.Helper()
	var payload string
	if err := testAdmin.QueryRow(context.Background(), `
		SELECT payload::text FROM sync_records
		WHERE workspace_id=$1 AND site_id=$2 AND entity='settings' AND entity_id='example.com'
	`, ws, site).Scan(&payload); err != nil {
		t.Fatalf("读取同步记录失败: %v", err)
	}
	return payload
}
