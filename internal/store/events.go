package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

// JobEvent 是任务事件流中的一项；事件序号在同一任务内单调递增。
type JobEvent struct {
	JobID     string          `json:"jobId"`
	Seq       int64           `json:"seq"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
}

// ReadEvents 从 after 游标之后读取事件，供 UI 恢复与审计使用。
// 事件按站点作用域隔离，跨站读取返回空结果而非报错。
func (s *Store) ReadEvents(ctx context.Context, scope contracts.Scope, jobID string, after int64) ([]JobEvent, error) {
	if err := requireSiteScope(scope); err != nil {
		return nil, err
	}
	var events []JobEvent
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT job_id::text, seq, kind, payload, created_at
			FROM job_events
			WHERE job_id = $1::uuid AND seq > $2
			ORDER BY seq
		`, jobID, after)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var event JobEvent
			var payload []byte
			if err := rows.Scan(&event.JobID, &event.Seq, &event.Kind, &payload, &event.CreatedAt); err != nil {
				return err
			}
			event.Payload = json.RawMessage(payload)
			events = append(events, event)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return events, nil
}
