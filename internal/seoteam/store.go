package seoteam

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// 随机标识只区分本进程与其他执行者，不能据此判断另一个进程是否存活。
var processOwner = rand.Text()

// 给遵守 ctx 的模型调用预留独立的本地收尾时间；不能在调用刚超时时就抢先恢复。
const recoveryGrace = 30 * time.Second

// Store 是本机 SQLite 运行账本；锁只覆盖本实例的短 SQLite 操作，不覆盖任何模型调用。
type Store struct {
	db *sql.DB
	mu sync.Mutex
}

// Open 建表，只将明确超过最迟收尾时间的外部运行标为中断，不推测结束时间、不重放。
// 未过期或缺少截止信息的外部运行保持原样；调用方持有并关闭 db。
func Open(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("SEO 运行账本需要 SQLite 连接")
	}
	s := &Store{db: db}
	err := s.transaction(context.Background(), func(tx *sql.Tx) error {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS seoteam_runs (
			 id TEXT PRIMARY KEY, owner TEXT NOT NULL DEFAULT '', workspace_id INTEGER NOT NULL, site_key TEXT NOT NULL, template TEXT NOT NULL,
			 question TEXT NOT NULL, engine TEXT NOT NULL, status TEXT NOT NULL, started_at INTEGER NOT NULL,
			 recover_after INTEGER, ended_at INTEGER, max_calls INTEGER NOT NULL, evidence TEXT NOT NULL, report TEXT NOT NULL DEFAULT '')`,
			`CREATE INDEX IF NOT EXISTS seoteam_runs_scope ON seoteam_runs(workspace_id, site_key, started_at DESC)`,
			`CREATE TABLE IF NOT EXISTS seoteam_events (
			 run_id TEXT NOT NULL REFERENCES seoteam_runs(id), id TEXT NOT NULL, parent_id TEXT NOT NULL,
			 kind TEXT NOT NULL, role TEXT NOT NULL, status TEXT NOT NULL, profile TEXT NOT NULL,
			 model TEXT NOT NULL DEFAULT '', system_msg TEXT NOT NULL, user_msg TEXT NOT NULL,
			 summary TEXT NOT NULL DEFAULT '', output TEXT NOT NULL DEFAULT '', started_at INTEGER NOT NULL,
			 ended_at INTEGER, duration_ms INTEGER, input_tokens INTEGER, output_tokens INTEGER, PRIMARY KEY(run_id,id))`,
			`CREATE TABLE IF NOT EXISTS seoteam_findings (
			 run_id TEXT NOT NULL REFERENCES seoteam_runs(id), id TEXT NOT NULL, role TEXT NOT NULL,
			 kind TEXT NOT NULL, title TEXT NOT NULL, summary TEXT NOT NULL, evidence_ids TEXT NOT NULL,
			 state TEXT NOT NULL, PRIMARY KEY(run_id,id))`,
		} {
			if _, err := tx.Exec(stmt); err != nil {
				return err
			}
		}
		// 老运行没有可信期限，新增可空列但绝不从 started_at 猜测或回填期限。
		var hasDeadline bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('seoteam_runs') WHERE name='recover_after')`).Scan(&hasDeadline); err != nil {
			return err
		}
		if !hasDeadline {
			if _, err := tx.Exec(`ALTER TABLE seoteam_runs ADD COLUMN recover_after INTEGER`); err != nil {
				return err
			}
		}
		const expired = `status='running' AND owner<>? AND typeof(recover_after)='integer' AND recover_after>started_at AND recover_after<=?`
		now := time.Now().UnixNano()
		if _, err := tx.Exec(`UPDATE seoteam_events SET status='interrupted', summary='最迟收尾时间已过，无结束记录；未重放。'
		 WHERE status='running' AND run_id IN (SELECT id FROM seoteam_runs WHERE `+expired+`)`, processOwner, now); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE seoteam_runs SET status='interrupted', report='最迟收尾时间已过，无运行终态记录；未重放任何调用。' WHERE `+expired, processOwner, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) begin(ctx context.Context, r Run, evidence []Evidence) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		return errors.New("新运行必须具备明确截止时间")
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		snapshot, err := json.Marshal(evidence)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO seoteam_runs(id,owner,workspace_id,site_key,template,question,engine,status,started_at,recover_after,max_calls,evidence)
		 VALUES(?,?,?,?,?,?,?,'running',?,?,?,?)`, r.ID, processOwner, r.Scope.WorkspaceID, r.Scope.SiteKey, r.Template, r.Question, r.Engine, r.StartedAt.UnixNano(), deadline.Add(recoveryGrace).UnixNano(), r.MaxCalls, string(snapshot))
		if err != nil {
			return err
		}
		return insertEvent(tx, r.ID, Event{ID: "workflow", Kind: "workflow", Role: "workflow", StartedAt: r.StartedAt})
	})
}

func insertEvent(tx *sql.Tx, runID string, e Event) error {
	res, err := tx.Exec(`INSERT INTO seoteam_events(run_id,id,parent_id,kind,role,status,profile,system_msg,user_msg,started_at)
	 SELECT id,?,?,?,?,'running',?,?,?,? FROM seoteam_runs WHERE id=? AND status='running'`,
		e.ID, e.ParentID, e.Kind, e.Role, e.Profile, e.System, e.User, e.StartedAt.UnixNano(), runID)
	return changed(res, err)
}

func endEvent(tx *sql.Tx, runID string, e Event) error {
	res, err := tx.Exec(`UPDATE seoteam_events SET status=?,model=?,summary=?,output=?,ended_at=?,duration_ms=?,input_tokens=?,output_tokens=?
	 WHERE run_id=? AND id=? AND status='running'`, e.Status, e.Model, e.Summary, e.Output, e.EndedAt.UnixNano(), e.DurationMS, e.InputTokens, e.OutputTokens, runID, e.ID)
	return changed(res, err)
}

func (s *Store) finish(ctx context.Context, r Run, summary string, findings []Finding) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE seoteam_runs SET engine=?,status=?,ended_at=?,report=? WHERE id=? AND status='running'`, r.Engine, r.Status, r.EndedAt.UnixNano(), r.Report, r.ID)
		if err := changed(res, err); err != nil {
			return err
		}
		// 所有成员此时已返回；单次结束记账失败的事件不能遗留为“执行中”。
		if _, err := tx.Exec(`UPDATE seoteam_events SET status='failed', summary='调用结束记录未写全；未采信输出。' WHERE run_id=? AND kind='call' AND status='running'`, r.ID); err != nil {
			return err
		}
		for _, f := range findings {
			refs, err := json.Marshal(f.EvidenceIDs)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO seoteam_findings(run_id,id,role,kind,title,summary,evidence_ids,state) VALUES(?,?,?,?,?,?,?,?)`, r.ID, f.ID, f.Role, f.Kind, f.Title, f.Summary, string(refs), f.State); err != nil {
				return err
			}
		}
		return endEvent(tx, r.ID, Event{ID: "workflow", Status: r.Status, EndedAt: r.EndedAt, DurationMS: r.EndedAt.Sub(r.StartedAt).Milliseconds(), Summary: summary})
	})
}

// changed 对于不存在、已结束或不属于此范围的记录，统一返回不存在，避免探测其他站点。
func changed(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return sql.ErrNoRows
	}
	return err
}

const runSelect = `SELECT r.id,r.workspace_id,r.site_key,r.template,r.question,r.engine,
 CASE WHEN r.status='running' AND r.owner<>? THEN 'unconfirmed' ELSE r.status END,r.started_at,r.ended_at,r.max_calls,r.report,
 (SELECT count(*) FROM seoteam_events e WHERE e.run_id=r.id AND e.kind='call') FROM seoteam_runs r WHERE r.workspace_id=? AND r.site_key=?`

type scanner interface{ Scan(...any) error }

func scanRun(row scanner) (Run, error) {
	var r Run
	var start int64
	var end sql.NullInt64
	err := row.Scan(&r.ID, &r.Scope.WorkspaceID, &r.Scope.SiteKey, &r.Template, &r.Question, &r.Engine, &r.Status, &start, &end, &r.MaxCalls, &r.Report, &r.CallCount)
	r.StartedAt, r.EndedAt = fromNanos(start, end)
	return r, err
}

func fromNanos(start int64, end sql.NullInt64) (time.Time, *time.Time) {
	var ended *time.Time
	if end.Valid {
		t := time.Unix(0, end.Int64).UTC()
		ended = &t
	}
	return time.Unix(0, start).UTC(), ended
}

// Runs 只列出此工作区、此完整属性的运行，最新在前。
func (s *Store) Runs(ctx context.Context, scope Scope) ([]Run, error) {
	if err := checkScope(scope); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, runSelect+` ORDER BY r.started_at DESC,r.id`, processOwner, scope.WorkspaceID, scope.SiteKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

// Detail 在同一事务内先核对工作区和完整属性，再读取该运行的证据、事件、发现和报告。
func (s *Store) Detail(ctx context.Context, scope Scope, id string) (Detail, error) {
	if err := checkScope(scope); err != nil {
		return Detail{}, err
	}
	var d Detail
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		d.Run, err = scanRun(tx.QueryRow(runSelect+` AND r.id=?`, processOwner, scope.WorkspaceID, scope.SiteKey, id))
		if err != nil {
			return err
		}
		var snapshot string
		if err := tx.QueryRow(`SELECT evidence FROM seoteam_runs WHERE id=?`, id).Scan(&snapshot); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(snapshot), &d.Evidence); err != nil {
			return err
		}
		for _, e := range d.Evidence {
			if e.Scope != scope {
				return errors.New("证据快照与所选工作区或完整属性不一致，拒绝回放")
			}
		}
		d.Events, err = readEvents(tx, id, d.Run.Status)
		if err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT id,role,kind,title,summary,evidence_ids,state FROM seoteam_findings WHERE run_id=? ORDER BY id`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f Finding
			var refs string
			if err := rows.Scan(&f.ID, &f.Role, &f.Kind, &f.Title, &f.Summary, &refs, &f.State); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(refs), &f.EvidenceIDs); err != nil {
				return err
			}
			d.Findings = append(d.Findings, f)
		}
		return rows.Err()
	})
	if err != nil {
		return Detail{}, err
	}
	return d, nil
}

func readEvents(tx *sql.Tx, runID, runStatus string) ([]Event, error) {
	rows, err := tx.Query(`SELECT id,parent_id,kind,role,status,profile,model,system_msg,user_msg,summary,output,started_at,ended_at,coalesce(duration_ms,0),input_tokens,output_tokens
	 FROM seoteam_events WHERE run_id=? ORDER BY started_at,id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var e Event
		var start int64
		var end sql.NullInt64
		if err := rows.Scan(&e.ID, &e.ParentID, &e.Kind, &e.Role, &e.Status, &e.Profile, &e.Model, &e.System, &e.User, &e.Summary, &e.Output, &start, &end, &e.DurationMS, &e.InputTokens, &e.OutputTokens); err != nil {
			return nil, err
		}
		e.StartedAt, e.EndedAt = fromNanos(start, end)
		if runStatus == "unconfirmed" && e.Status == "running" {
			e.Status, e.Summary = "unconfirmed", "由其他进程发起，尚无结束记录；当前状态未确认。"
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// SetFindingState 只更新指定工作区、完整属性、运行内的发现，不修改原始报告或事件。
func (s *Store) SetFindingState(ctx context.Context, scope Scope, runID, findingID, state string) error {
	if err := checkScope(scope); err != nil {
		return err
	}
	if state != "open" && state != "accepted" && state != "dismissed" {
		return errors.New("无效的发现跟进状态")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE seoteam_findings SET state=? WHERE run_id=? AND id=? AND EXISTS
	 (SELECT 1 FROM seoteam_runs r WHERE r.id=seoteam_findings.run_id AND r.workspace_id=? AND r.site_key=?)`, state, runID, findingID, scope.WorkspaceID, scope.SiteKey)
	return changed(res, err)
}
