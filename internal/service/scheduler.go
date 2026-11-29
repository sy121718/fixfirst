package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

// 计划类型。
const (
	// KindDailyCheck 是每日检查。
	KindDailyCheck = "daily_check"
	// KindWeeklyAudit 是每周审计。
	KindWeeklyAudit = "weekly_audit"
	// KindIndexSnapshot 是索引快照。
	KindIndexSnapshot = "index_snapshot"
	// KindAgentDAG 是显式的 agent 只读 DAG 编排计划。
	KindAgentDAG = "agent_dag"
)

// ScheduleSpec 是一条持久计划；唯一键为工作区 + 站点 + 类型 + 计划键。
type ScheduleSpec struct {
	Scope       contracts.Scope
	Kind        string
	ScheduleKey string
	Timezone    string
	Hour        int
	Minute      int
	// Weekday 只在每周计划中使用；每日计划忽略。
	Weekday time.Weekday
	Enabled bool
}

// ScheduledJob 是一次到期运行的只读描述，交给执行器。
type ScheduledJob struct {
	RunID      string
	ScheduleID string
	Scope      contracts.Scope
	Kind       string
	PeriodKey  string
	Scheduled  time.Time
	// SiteDomain 是站点域名，供报告定位 Search Console 属性。
	SiteDomain string
}

// Executor 执行一次到期计划并返回运行状态（succeeded / failed / dependency_missing）。
type Executor interface {
	Execute(ctx context.Context, job ScheduledJob) (status string, err error)
}

// ExecutorFunc 适配函数为执行器。
type ExecutorFunc func(ctx context.Context, job ScheduledJob) (string, error)

// Execute 实现 Executor。
func (f ExecutorFunc) Execute(ctx context.Context, job ScheduledJob) (string, error) {
	return f(ctx, job)
}

// WeeklyExecutor 让周审计可直接作为执行器注入。
type WeeklyExecutor struct {
	weekly *Weekly
}

// Execute 运行周审计并把状态转换为运行记录状态。
// 非 weekly_audit 计划没有对应执行器时保持 dependency_missing，不借用周审计冒充成功。
func (w WeeklyExecutor) Execute(ctx context.Context, job ScheduledJob) (string, error) {
	if job.Kind != KindWeeklyAudit {
		return contracts.StatusDependencyMissing, nil
	}
	return w.weekly.Run(ctx, job.Scope, job.SiteDomain, job.Scheduled)
}

// Scheduler 按持久计划运行到期任务；去重依赖数据库唯一键，不依赖进程内状态。
type Scheduler struct {
	store   *store.Store
	sites   []contracts.Scope
	domains map[[2]int64]string
	exec    Executor
	machine *machineBinding
}

type machineBinding struct {
	verifier    MachineVerifier
	workspaceID int64
	machineID   string
	token       string
}

// SchedulerOption 配置调度器。
type SchedulerOption func(*Scheduler)

// WithSites 限定调度器处理的站点；未指定的站点不会被扫描。
func WithSites(sites ...contracts.Scope) SchedulerOption {
	return func(s *Scheduler) {
		s.sites = append([]contracts.Scope(nil), sites...)
	}
}

// WithExecutor 注入到期运行的执行器。
func WithExecutor(exec Executor) SchedulerOption {
	return func(s *Scheduler) {
		s.exec = exec
	}
}

// WithWeekly 使用周审计作为唯一执行器；缺少 T05 时返回 dependency_missing。
func WithWeekly(weekly *Weekly) SchedulerOption {
	return func(s *Scheduler) {
		s.exec = WeeklyExecutor{weekly: weekly}
	}
}

// WithMachine 要求每次 Tick 先认证机器；撤销后调度不再领取任何任务。
func WithMachine(verifier MachineVerifier, workspaceID int64, machineID, token string) SchedulerOption {
	return func(s *Scheduler) {
		s.machine = &machineBinding{verifier: verifier, workspaceID: workspaceID, machineID: machineID, token: token}
	}
}

// NewScheduler 创建调度器。
func NewScheduler(st *store.Store, opts ...SchedulerOption) *Scheduler {
	s := &Scheduler{
		store:   st,
		domains: make(map[[2]int64]string),
		// 未注入执行器时不得假装成功：显式记录 dependency_missing。
		exec: ExecutorFunc(func(context.Context, ScheduledJob) (string, error) {
			return contracts.StatusDependencyMissing, nil
		}),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// UpsertSchedule 按唯一键写入或更新计划，返回计划 ID。
func (s *Scheduler) UpsertSchedule(ctx context.Context, spec ScheduleSpec) (string, error) {
	if err := spec.Scope.Validate(); err != nil {
		return "", err
	}
	if spec.Scope.Level != contracts.ScopeSite {
		return "", &contracts.Error{Code: contracts.CodeScopeMismatch, Message: "计划需要 site 作用域"}
	}
	if strings.TrimSpace(spec.Kind) == "" || strings.TrimSpace(spec.ScheduleKey) == "" {
		return "", &contracts.Error{Code: CodeScheduleInvalid, Message: "计划需要类型与计划键"}
	}
	if _, err := loadLocation(spec.Timezone); err != nil {
		return "", err
	}
	if spec.Hour < 0 || spec.Hour > 23 || spec.Minute < 0 || spec.Minute > 59 {
		return "", &contracts.Error{Code: CodeScheduleInvalid, Message: "计划时间超出范围"}
	}
	timezone := spec.Timezone
	if timezone == "" {
		timezone = "UTC"
	}
	weekday := int(spec.Weekday)
	var id string
	err := s.store.WithScope(ctx, spec.Scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO scheduled_jobs(workspace_id, site_id, kind, schedule_key,
			  timezone, hour, minute, weekday, enabled)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (workspace_id, site_id, kind, schedule_key) DO UPDATE
			SET timezone = EXCLUDED.timezone, hour = EXCLUDED.hour, minute = EXCLUDED.minute,
			    weekday = EXCLUDED.weekday, enabled = EXCLUDED.enabled, updated_at = now()
			RETURNING id::text
		`, spec.Scope.WorkspaceID, spec.Scope.SiteID, spec.Kind, spec.ScheduleKey,
			timezone, spec.Hour, spec.Minute, weekday, spec.Enabled).Scan(&id)
	})
	if err != nil {
		return "", fmt.Errorf("写入计划失败: %w", err)
	}
	return id, nil
}

// loadLocation 解析时区；空值按 UTC，未知时区显式失败。
func loadLocation(name string) (*time.Location, error) {
	if name == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, &contracts.Error{
			Code: CodeScheduleInvalid, Message: "未知时区: " + name,
			Details: mustJSON(map[string]string{"timezone": name}),
		}
	}
	return loc, nil
}

type storedSchedule struct {
	ID          string
	Scope       contracts.Scope
	Kind        string
	ScheduleKey string
	Timezone    string
	Hour        int
	Minute      int
	Weekday     time.Weekday
}

// periodAt 计算计划在 now 之前最近的周期起点与周期键。
// 每日按本地日历日去重，每周按本地周一去重，因此 DST 缺失/重复小时都不会双跑；
// now 已越过目标时刻即触发，缺失小时内不会漏跑。
func (s storedSchedule) periodAt(now time.Time) (time.Time, string, error) {
	loc, err := loadLocation(s.Timezone)
	if err != nil {
		return time.Time{}, "", err
	}
	local := now.In(loc)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	if s.Kind == KindWeeklyAudit {
		offset := (int(day.Weekday()) - int(s.Weekday) + 7) % 7
		day = day.AddDate(0, 0, -offset)
	}
	target := time.Date(day.Year(), day.Month(), day.Day(), s.Hour, s.Minute, 0, 0, loc)
	if local.Before(target) {
		if s.Kind == KindWeeklyAudit {
			day = day.AddDate(0, 0, -7)
		} else {
			day = day.AddDate(0, 0, -1)
		}
		target = time.Date(day.Year(), day.Month(), day.Day(), s.Hour, s.Minute, 0, 0, loc)
	}
	// 夏令时前拨时目标本地时刻可能不存在；Go 会回退到跳变前的那一刻，
	// 此时向前找到墙钟首次越过目标时刻的瞬间，保证不漏跑。
	if target.Hour() != s.Hour || target.Minute() != s.Minute {
		target = firstWallCrossing(target, loc, s.Hour, s.Minute)
	}
	period := fmt.Sprintf("%s:%s:%s", s.Kind, s.ScheduleKey, day.Format("2006-01-02"))
	return target, period, nil
}

// firstWallCrossing 从 start 起按分钟前进，返回本地墙钟首次不早于 h:mi 的瞬间。
func firstWallCrossing(start time.Time, loc *time.Location, h, mi int) time.Time {
	targetWall := h*60 + mi
	candidate := start
	for i := 0; i < 24*60; i++ {
		wall := candidate.In(loc)
		wallMinute := wall.Hour()*60 + wall.Minute()
		if wallMinute >= targetWall && candidate.After(start) {
			return candidate
		}
		candidate = candidate.Add(time.Minute)
	}
	return start
}

// Tick 处理所有到期计划；未配置站点时明确返回“暂停/无执行器”。
// 去重由 scheduled_job_runs(schedule_id, period_key) 唯一键承担，多进程同时 Tick 也只会运行一次。
func (s *Scheduler) Tick(ctx context.Context, now time.Time) error {
	if s.machine != nil {
		if _, err := s.machine.verifier.Authenticate(ctx, s.machine.workspaceID, s.machine.machineID, s.machine.token); err != nil {
			return err
		}
	}
	if len(s.sites) == 0 {
		return &contracts.Error{
			Code:    CodeServicePaused,
			Message: "暂停：没有配置站点或运行中的服务，桌面关闭后计划任务不会继续",
			Details: mustJSON(map[string]any{"paused": true, "executor": false}),
		}
	}
	sorted := append([]contracts.Scope(nil), s.sites...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].WorkspaceID != sorted[j].WorkspaceID {
			return sorted[i].WorkspaceID < sorted[j].WorkspaceID
		}
		return sorted[i].SiteID < sorted[j].SiteID
	})
	seen := make(map[[2]int64]bool, len(sorted))
	for _, scope := range sorted {
		key := [2]int64{scope.WorkspaceID, scope.SiteID}
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := s.loadDomain(ctx, scope); err != nil {
			return err
		}
		if err := s.tickScope(ctx, scope, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scheduler) tickScope(ctx context.Context, scope contracts.Scope, now time.Time) error {
	schedules, err := s.loadSchedules(ctx, scope)
	if err != nil {
		return err
	}
	for _, schedule := range schedules {
		target, period, err := schedule.periodAt(now)
		if err != nil {
			return err
		}
		if now.Before(target) {
			continue
		}
		runID, claimed, err := s.claimRun(ctx, schedule, period, now)
		if err != nil {
			return err
		}
		if !claimed {
			continue
		}
		job := ScheduledJob{
			RunID: runID, ScheduleID: schedule.ID, Scope: scope,
			Kind: schedule.Kind, PeriodKey: period, Scheduled: target,
			SiteDomain: s.domains[[2]int64{scope.WorkspaceID, scope.SiteID}],
		}
		status, execErr := s.exec.Execute(ctx, job)
		if execErr != nil {
			status = "failed"
			_ = s.finishRun(ctx, scope, runID, status, execErr.Error())
			return fmt.Errorf("执行计划 %s 失败: %w", schedule.ScheduleKey, execErr)
		}
		if status == "" {
			status = "succeeded"
		}
		if err := s.finishRun(ctx, scope, runID, status, ""); err != nil {
			return err
		}
	}
	return nil
}

// loadDomain 读取站点域名，供报告定位 Search Console 属性；读取失败不阻断其他计划。
func (s *Scheduler) loadDomain(ctx context.Context, scope contracts.Scope) error {
	key := [2]int64{scope.WorkspaceID, scope.SiteID}
	if _, ok := s.domains[key]; ok {
		return nil
	}
	var domain string
	err := s.store.WithScope(ctx, workspaceScope(scope.WorkspaceID), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT domain FROM sites WHERE workspace_id = $1 AND id = $2`,
			scope.WorkspaceID, scope.SiteID,
		).Scan(&domain)
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			s.domains[key] = ""
			return nil
		}
		return fmt.Errorf("读取站点域名失败: %w", err)
	}
	s.domains[key] = domain
	return nil
}

func (s *Scheduler) loadSchedules(ctx context.Context, scope contracts.Scope) ([]storedSchedule, error) {
	var out []storedSchedule
	err := s.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text, kind, schedule_key, timezone, hour, minute, weekday
			FROM scheduled_jobs
			WHERE workspace_id = $1 AND site_id = $2 AND enabled
			ORDER BY kind, schedule_key
		`, scope.WorkspaceID, scope.SiteID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item := storedSchedule{Scope: scope}
			var weekday int
			if err := rows.Scan(&item.ID, &item.Kind, &item.ScheduleKey, &item.Timezone,
				&item.Hour, &item.Minute, &weekday); err != nil {
				return err
			}
			item.Weekday = time.Weekday(weekday)
			out = append(out, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("读取计划失败: %w", err)
	}
	return out, nil
}

// claimRun 原子插入运行记录；唯一键冲突表示该周期已被处理（包括其他进程）。
func (s *Scheduler) claimRun(ctx context.Context, schedule storedSchedule, period string, now time.Time) (string, bool, error) {
	var runID string
	claimed := false
	err := s.store.WithScope(ctx, schedule.Scope, func(ctx context.Context, tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO scheduled_job_runs(workspace_id, site_id, schedule_id, period_key, status, started_at)
			VALUES ($1, $2, $3::uuid, $4, 'running', $5)
			ON CONFLICT (schedule_id, period_key) DO NOTHING
			RETURNING id::text
		`, schedule.Scope.WorkspaceID, schedule.Scope.SiteID, schedule.ID, period, now).Scan(&runID)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		claimed = true
		return nil
	})
	if err != nil {
		return "", false, fmt.Errorf("领取计划运行失败: %w", err)
	}
	return runID, claimed, nil
}

func (s *Scheduler) finishRun(ctx context.Context, scope contracts.Scope, runID, status, detail string) error {
	payload, _ := json.Marshal(map[string]string{"error": detail})
	return s.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE scheduled_job_runs
			SET status = $3, detail = $4::jsonb, finished_at = now()
			WHERE id = $1::uuid AND workspace_id = $2
		`, runID, scope.WorkspaceID, status, string(payload))
		return err
	})
}
