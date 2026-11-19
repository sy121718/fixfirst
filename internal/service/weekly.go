package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// ReportRunner 是周审计依赖的可注入报告执行接口；T05 由 internal/reports.Runner 实现。
type ReportRunner interface {
	Run(ctx context.Context, scope contracts.Scope, id string, params json.RawMessage) (contracts.Result, error)
}

// Weekly 运行主报告与托管周审计；与调度器共用运行记录状态。
type Weekly struct {
	reports ReportRunner
}

// NewWeekly 创建周审计执行器；runner 为 nil 时所有运行保持 dependency_missing。
func NewWeekly(runner ReportRunner) *Weekly {
	return &Weekly{reports: runner}
}

// Run 依次执行主报告与周审计 section；site 是该站点的 Search Console 属性或域名。
// 无报告执行器时返回 dependency_missing；结果不完整或出错时保留真实状态，不伪造通过。
func (w *Weekly) Run(ctx context.Context, scope contracts.Scope, site string, at time.Time) (string, error) {
	if w == nil || w.reports == nil {
		return contracts.StatusDependencyMissing, nil
	}
	if err := scope.Validate(); err != nil {
		return contracts.StatusFailed, err
	}
	params, err := json.Marshal(map[string]any{
		"site":    site,
		"section": "weekly-audit",
		"asOf":    at.UTC().Format(time.RFC3339),
	})
	if err != nil {
		return contracts.StatusFailed, fmt.Errorf("序列化周审计参数失败: %w", err)
	}
	result, err := w.reports.Run(ctx, scope, "search-performance-overview", params)
	if err != nil {
		return contracts.StatusFailed, err
	}
	switch result.Status {
	case contracts.StatusComplete:
		return "succeeded", nil
	case "":
		return contracts.StatusFailed, &contracts.Error{
			Code: contracts.CodeInvalidParams, Message: "报告返回了空状态，无法判定周审计结果",
		}
	default:
		// partial / empty / dependency_missing 原样记录，绝不改写成 succeeded。
		return result.Status, nil
	}
}

// ReportRunnerAdapter 把 *reports.Runner 适配为 ReportRunner。
type ReportRunnerAdapter struct {
	Runner *reports.Runner
}

// Run 实现 ReportRunner。
func (a ReportRunnerAdapter) Run(ctx context.Context, scope contracts.Scope, id string, params json.RawMessage) (contracts.Result, error) {
	if a.Runner == nil {
		return reports.MissingDependency("报告执行器")
	}
	return a.Runner.Run(ctx, scope, id, params)
}

// RunRecord 是计划的运行记录快照。
type RunRecord struct {
	ID         string
	ScheduleID string
	PeriodKey  string
	Status     string
	StartedAt  time.Time
	FinishedAt *time.Time
}

// Runs 读取站点最近的运行记录，供 UI 与审计使用。
func (s *Scheduler) Runs(ctx context.Context, scope contracts.Scope, limit int) ([]RunRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []RunRecord
	err := s.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text, schedule_id::text, period_key, status, started_at, finished_at
			FROM scheduled_job_runs
			WHERE workspace_id = $1 AND site_id = $2
			ORDER BY started_at DESC
			LIMIT $3
		`, scope.WorkspaceID, scope.SiteID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var record RunRecord
			var finished *time.Time
			if err := rows.Scan(&record.ID, &record.ScheduleID, &record.PeriodKey, &record.Status,
				&record.StartedAt, &finished); err != nil {
				return err
			}
			record.FinishedAt = finished
			out = append(out, record)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("读取运行记录失败: %w", err)
	}
	return out, nil
}
