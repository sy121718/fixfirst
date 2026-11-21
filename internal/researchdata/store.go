package researchdata

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mygo-seo/internal/research"
)

const runColumns = `id,batch_id,view,provider,action,target,target_domain,scope_mode,country,language,device,depth,row_limit,params_json,request_hash,status,partial,rows_count,cost_estimated,cost_actual,cost_currency,cost_source,missing_json,warnings_json,note,kb_status,kb_doc_id,kb_version_no,kb_error,task_id,started_at,finished_at`

var schema = []string{
	`CREATE TABLE IF NOT EXISTS research_runs (
		workspace_id INTEGER NOT NULL,
		site_key TEXT NOT NULL,
		id TEXT NOT NULL,
		batch_id TEXT NOT NULL DEFAULT '',
		view TEXT NOT NULL DEFAULT '',
		provider TEXT NOT NULL,
		action TEXT NOT NULL,
		target TEXT NOT NULL DEFAULT '',
		target_domain TEXT NOT NULL DEFAULT '',
		scope_mode TEXT NOT NULL DEFAULT '',
		country TEXT NOT NULL DEFAULT '',
		language TEXT NOT NULL DEFAULT '',
		device TEXT NOT NULL DEFAULT '',
		depth INTEGER NOT NULL DEFAULT 0,
		row_limit INTEGER NOT NULL DEFAULT 0,
		params_json TEXT NOT NULL DEFAULT '{}',
		request_hash TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		partial INTEGER NOT NULL DEFAULT 0,
		rows_count INTEGER NOT NULL DEFAULT 0,
		cost_estimated TEXT NOT NULL DEFAULT '',
		cost_actual TEXT NOT NULL DEFAULT '',
		cost_currency TEXT NOT NULL DEFAULT 'USD',
		cost_source TEXT NOT NULL DEFAULT 'unknown',
		missing_json TEXT NOT NULL DEFAULT '[]',
		warnings_json TEXT NOT NULL DEFAULT '[]',
		note TEXT NOT NULL DEFAULT '',
		kb_status TEXT NOT NULL DEFAULT '',
		kb_doc_id TEXT NOT NULL DEFAULT '',
		kb_version_no INTEGER NOT NULL DEFAULT 0,
		kb_error TEXT NOT NULL DEFAULT '',
		task_id TEXT NOT NULL DEFAULT '',
		started_at INTEGER NOT NULL,
		finished_at INTEGER,
		PRIMARY KEY(workspace_id, site_key, id)
	)`,
	`CREATE INDEX IF NOT EXISTS research_runs_time ON research_runs(workspace_id, site_key, started_at DESC, id DESC)`,
	`CREATE INDEX IF NOT EXISTS research_runs_action ON research_runs(workspace_id, site_key, action, started_at DESC)`,
	`CREATE INDEX IF NOT EXISTS research_runs_hash ON research_runs(workspace_id, site_key, request_hash, started_at DESC)`,
	`CREATE TABLE IF NOT EXISTS research_rows (
		workspace_id INTEGER NOT NULL,
		site_key TEXT NOT NULL,
		run_id TEXT NOT NULL,
		row_no INTEGER NOT NULL,
		action TEXT NOT NULL,
		entity_key TEXT NOT NULL,
		keyword TEXT NOT NULL DEFAULT '',
		url TEXT NOT NULL DEFAULT '',
		domain TEXT NOT NULL DEFAULT '',
		position INTEGER,
		volume INTEGER,
		data_json TEXT NOT NULL DEFAULT '{}',
		PRIMARY KEY(workspace_id, site_key, run_id, row_no),
		FOREIGN KEY (workspace_id, site_key, run_id) REFERENCES research_runs(workspace_id, site_key, id)
	)`,
	`CREATE INDEX IF NOT EXISTS research_rows_entity ON research_rows(workspace_id, site_key, run_id, entity_key)`,
	`CREATE INDEX IF NOT EXISTS research_rows_keyword ON research_rows(workspace_id, site_key, keyword, run_id)`,
	`CREATE INDEX IF NOT EXISTS research_rows_url ON research_rows(workspace_id, site_key, url, run_id)`,
	`CREATE INDEX IF NOT EXISTS research_rows_domain ON research_rows(workspace_id, site_key, domain, run_id)`,
	`CREATE TABLE IF NOT EXISTS research_tasks (
		workspace_id INTEGER NOT NULL,
		site_key TEXT NOT NULL,
		run_id TEXT NOT NULL,
		task_id TEXT NOT NULL,
		question TEXT NOT NULL DEFAULT '',
		poll_path TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'pending',
		cost TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		PRIMARY KEY(workspace_id, site_key, run_id, task_id),
		FOREIGN KEY (workspace_id, site_key, run_id) REFERENCES research_runs(workspace_id, site_key, id)
	)`,
	`CREATE TABLE IF NOT EXISTS research_projects (
		id TEXT PRIMARY KEY,
		workspace_id INTEGER NOT NULL,
		domain TEXT NOT NULL,
		site_key TEXT NOT NULL,
		label TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		last_used_at INTEGER NOT NULL,
		UNIQUE(workspace_id, domain)
	)`,
	`CREATE INDEX IF NOT EXISTS research_projects_recent ON research_projects(workspace_id, last_used_at DESC, id DESC)`,
	`CREATE TABLE IF NOT EXISTS research_batches (
		id TEXT PRIMARY KEY,
		workspace_id INTEGER NOT NULL,
		site_key TEXT NOT NULL,
		title TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		actions_json TEXT NOT NULL DEFAULT '[]',
		plan_json TEXT NOT NULL DEFAULT '{}',
		cost_estimated TEXT NOT NULL DEFAULT '',
		cost_actual TEXT NOT NULL DEFAULT '',
		cost_currency TEXT NOT NULL DEFAULT 'USD',
		note TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		finished_at INTEGER
	)`,
	`CREATE INDEX IF NOT EXISTS research_batches_recent ON research_batches(workspace_id, site_key, created_at DESC, id DESC)`,
}

// migrationStatements 为已有磁盘数据库补列；重复列错误直接忽略。
var migrationStatements = []string{
	`ALTER TABLE research_runs ADD COLUMN batch_id TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE research_runs ADD COLUMN view TEXT NOT NULL DEFAULT ''`,
}

// Store 是本机研究快照存储。
type Store struct{ db *sql.DB }

// Open 打开并确保研究表存在。
func Open(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("研究数据数据库不能为空")
	}
	for _, statement := range schema {
		if _, err := db.Exec(statement); err != nil {
			return nil, fmt.Errorf("初始化研究数据表失败: %w", err)
		}
	}
	for _, statement := range migrationStatements {
		if _, err := db.Exec(statement); err != nil && !isDuplicateColumn(err) {
			return nil, fmt.Errorf("升级研究数据表失败: %w", err)
		}
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS research_runs_batch ON research_runs(workspace_id, site_key, batch_id, started_at DESC)`); err != nil {
		return nil, fmt.Errorf("创建研究批次索引失败: %w", err)
	}
	return &Store{db: db}, nil
}

func isDuplicateColumn(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "duplicate column name") ||
		strings.Contains(err.Error(), "duplicate column"))
}

// Begin 写入一次 running 运行；网络调用必须在事务之外。
func (s *Store) Begin(ctx context.Context, scope Scope, req research.Request, estimate string) (Run, error) {
	return s.BeginWithOptions(ctx, scope, req, estimate, "", "")
}

// BeginWithOptions 写入带批次与展示视图的运行；view 只影响本机展示，不进入缓存键。
func (s *Store) BeginWithOptions(ctx context.Context, scope Scope, req research.Request, estimate, batchID, view string) (Run, error) {
	if !scope.Valid() {
		return Run{}, fmt.Errorf("研究运行缺少工作区或站点")
	}
	if strings.TrimSpace(req.Action) == "" {
		return Run{}, fmt.Errorf("研究运行缺少动作")
	}
	params, err := json.Marshal(req)
	if err != nil {
		return Run{}, fmt.Errorf("保存研究参数失败: %w", err)
	}
	now := time.Now().UTC()
	run := Run{
		WorkspaceID: scope.WorkspaceID, SiteKey: scope.SiteKey, ID: rand.Text(),
		BatchID: strings.TrimSpace(batchID), View: strings.TrimSpace(view),
		Provider: req.Provider, Action: req.Action, Target: req.Target,
		TargetDomain: research.BareDomain(req.Target), ScopeMode: req.ScopeMode,
		Country: req.Country, Language: req.Language, Device: req.Device,
		Depth: req.Depth, Limit: req.Limit, ParamsJSON: string(params),
		RequestHash: research.CacheKey(req), Status: StatusRunning,
		CostEstimated: estimate, CostCurrency: currencyOr(req.Currency),
		CostSource: "unknown", StartedAt: now,
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO research_runs
		(workspace_id,site_key,id,batch_id,view,provider,action,target,target_domain,scope_mode,country,language,device,depth,row_limit,params_json,request_hash,status,cost_estimated,cost_currency,cost_source,started_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		run.WorkspaceID, run.SiteKey, run.ID, run.BatchID, run.View, run.Provider, run.Action, run.Target, run.TargetDomain,
		run.ScopeMode, run.Country, run.Language, run.Device, run.Depth, run.Limit, run.ParamsJSON,
		run.RequestHash, run.Status, run.CostEstimated, run.CostCurrency, run.CostSource, now.UnixNano())
	if err != nil {
		return Run{}, fmt.Errorf("创建研究运行失败: %w", err)
	}
	return run, nil
}

// Finish 写入一次运行快照；会替换该运行的结果行与任务，保持重试幂等。
func (s *Store) Finish(ctx context.Context, scope Scope, runID string, input FinishInput) (Run, error) {
	if !scope.Valid() {
		return Run{}, fmt.Errorf("研究运行缺少工作区或站点")
	}
	status := input.Status
	if !validStatus(status) {
		return Run{}, fmt.Errorf("未知研究状态: %s", status)
	}
	rows := NormalizeRows(input.Result.Action, input.Result.Rows)
	note := strings.TrimSpace(input.Note)
	partial := input.Result.Partial || status == StatusPartial
	if len(rows) > MaxStoredRows {
		rows = rows[:MaxStoredRows]
		partial = true
		note = joinNote(note, fmt.Sprintf("结果超过 %d 行，仅保存前 %d 行", MaxStoredRows, MaxStoredRows))
	}
	missing, _ := json.Marshal(stringList(input.Result.Missing))
	warnings, _ := json.Marshal(stringList(input.Result.Notes))
	actual, currency, source := "", "USD", "unknown"
	if input.Result.Cost != nil {
		actual = input.Result.Cost.Actual
		if input.Result.Cost.Currency != "" {
			currency = input.Result.Cost.Currency
		}
		if actual != "" && input.Result.Cost.Source != "" {
			source = input.Result.Cost.Source
		}
	}
	terminal := input.Terminal && status != StatusPending && status != StatusRunning
	var finished any
	if terminal {
		finished = time.Now().UTC().UnixNano()
	}
	taskID := ""
	if len(input.Tasks) > 0 {
		taskID = input.Tasks[0].TaskID
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback()
	updated, err := tx.ExecContext(ctx, `UPDATE research_runs SET status=?,partial=?,rows_count=?,cost_actual=?,cost_currency=?,cost_source=?,
		missing_json=?,warnings_json=?,note=?,task_id=?,finished_at=? WHERE workspace_id=? AND site_key=? AND id=?`,
		status, boolInt(partial), len(rows), actual, currency, source, string(missing), string(warnings), note, taskID, finished,
		scope.WorkspaceID, scope.SiteKey, runID)
	if err != nil {
		return Run{}, err
	}
	if affected, _ := updated.RowsAffected(); affected != 1 {
		return Run{}, fmt.Errorf("找不到此站点下仍在写入的研究运行")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM research_rows WHERE workspace_id=? AND site_key=? AND run_id=?`, scope.WorkspaceID, scope.SiteKey, runID); err != nil {
		return Run{}, err
	}
	now := time.Now().UTC().UnixNano()
	for _, row := range rows {
		data, err := json.Marshal(row.Data)
		if err != nil {
			return Run{}, fmt.Errorf("保存研究结果失败: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO research_rows
			(workspace_id,site_key,run_id,row_no,action,entity_key,keyword,url,domain,position,volume,data_json)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			scope.WorkspaceID, scope.SiteKey, runID, row.RowNo, input.Result.Action, row.EntityKey,
			row.Keyword, row.URL, row.Domain, nullableInt(row.Position), nullableInt(row.Volume), string(data)); err != nil {
			return Run{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM research_tasks WHERE workspace_id=? AND site_key=? AND run_id=?`, scope.WorkspaceID, scope.SiteKey, runID); err != nil {
		return Run{}, err
	}
	for _, task := range input.Tasks {
		created := task.CreatedAt.UnixNano()
		if task.CreatedAt.IsZero() {
			created = now
		}
		updated := task.UpdatedAt.UnixNano()
		if task.UpdatedAt.IsZero() {
			updated = now
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO research_tasks
			(workspace_id,site_key,run_id,task_id,question,poll_path,status,cost,error,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			scope.WorkspaceID, scope.SiteKey, runID, task.TaskID, task.Question, task.PollPath,
			task.Status, task.Cost, task.Error, created, updated); err != nil {
			return Run{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Run{}, err
	}
	return s.Get(ctx, scope, runID)
}

// SetKB 记录运行的知识库归档状态；失败只影响归档，不影响研究结果。
func (s *Store) SetKB(ctx context.Context, scope Scope, runID, status, docID string, version int, errText string) (Run, error) {
	_, err := s.db.ExecContext(ctx, `UPDATE research_runs SET kb_status=?,kb_doc_id=?,kb_version_no=?,kb_error=?
		WHERE workspace_id=? AND site_key=? AND id=?`, status, docID, version, errText, scope.WorkspaceID, scope.SiteKey, runID)
	if err != nil {
		return Run{}, err
	}
	return s.Get(ctx, scope, runID)
}

// MarkInterrupted 把超过截止时间仍在 running 的运行标为中断；不会重放调用。
func (s *Store) MarkInterrupted(ctx context.Context, scope Scope, cutoff time.Time) (int, error) {
	const note = "运行超过预期未结束，可能已产生费用；不会自动重试"
	result, err := s.db.ExecContext(ctx, `UPDATE research_runs SET status=?,finished_at=?,note=CASE WHEN note='' THEN ? ELSE note || '；' || ? END
		WHERE workspace_id=? AND site_key=? AND status=? AND started_at<?`,
		StatusInterrupted, time.Now().UTC().UnixNano(), note, note,
		scope.WorkspaceID, scope.SiteKey, StatusRunning, cutoff.UTC().UnixNano())
	if err != nil {
		return 0, err
	}
	count, _ := result.RowsAffected()
	return int(count), nil
}

// Recent 返回最近的运行，用于每个动作的“最近结果”。
func (s *Store) Recent(ctx context.Context, scope Scope, limit int) ([]Run, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+` FROM research_runs
		WHERE workspace_id=? AND site_key=? ORDER BY started_at DESC, id DESC LIMIT ?`,
		scope.WorkspaceID, scope.SiteKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(scope, rows)
}

// LatestByAction 返回每个动作最近的一次运行；不依赖固定条数截断。
func (s *Store) LatestByAction(ctx context.Context, scope Scope) ([]Run, error) {
	if !scope.Valid() {
		return nil, fmt.Errorf("研究记录缺少工作区或站点")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+` FROM research_runs r
		WHERE r.workspace_id=? AND r.site_key=? AND r.id=(
			SELECT x.id FROM research_runs x
			WHERE x.workspace_id=r.workspace_id AND x.site_key=r.site_key AND x.action=r.action
			ORDER BY x.started_at DESC, x.id DESC LIMIT 1
		) ORDER BY r.started_at DESC, r.id DESC`, scope.WorkspaceID, scope.SiteKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(scope, rows)
}

// Runs 按动作与时间筛选运行历史。
func (s *Store) Runs(ctx context.Context, scope Scope, filter Filter) ([]Run, error) {
	if !scope.Valid() {
		return nil, fmt.Errorf("研究历史缺少工作区或站点")
	}
	limit := filter.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	query := `SELECT ` + runColumns + ` FROM research_runs WHERE workspace_id=? AND site_key=?`
	args := []any{scope.WorkspaceID, scope.SiteKey}
	if filter.Action != "" {
		query += ` AND action=?`
		args = append(args, filter.Action)
	}
	if !filter.Since.IsZero() {
		query += ` AND started_at>=?`
		args = append(args, filter.Since.UTC().UnixNano())
	}
	query += ` ORDER BY started_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(scope, rows)
}

// Get 返回一次运行。
func (s *Store) Get(ctx context.Context, scope Scope, runID string) (Run, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+runColumns+` FROM research_runs
		WHERE workspace_id=? AND site_key=? AND id=?`, scope.WorkspaceID, scope.SiteKey, runID)
	run, err := scanRun(scope, row)
	if err == sql.ErrNoRows {
		return Run{}, fmt.Errorf("找不到此站点下的研究运行")
	}
	return run, err
}

// Rows 返回一次运行的全部已保存结果行。
func (s *Store) Rows(ctx context.Context, scope Scope, runID string) ([]Row, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT row_no,action,entity_key,keyword,url,domain,position,volume,data_json
		FROM research_rows WHERE workspace_id=? AND site_key=? AND run_id=? ORDER BY row_no`,
		scope.WorkspaceID, scope.SiteKey, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Row, 0)
	for rows.Next() {
		var item Row
		var position, volume sql.NullInt64
		var data string
		if err := rows.Scan(&item.RowNo, &item.Action, &item.EntityKey, &item.Keyword, &item.URL, &item.Domain, &position, &volume, &data); err != nil {
			return nil, err
		}
		if position.Valid {
			value := position.Int64
			item.Position = &value
		}
		if volume.Valid {
			value := volume.Int64
			item.Volume = &value
		}
		item.Data = map[string]any{}
		if data != "" {
			_ = json.Unmarshal([]byte(data), &item.Data)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// Tasks 返回一次运行的全部异步任务。
func (s *Store) Tasks(ctx context.Context, scope Scope, runID string) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT task_id,question,poll_path,status,cost,error,created_at,updated_at
		FROM research_tasks WHERE workspace_id=? AND site_key=? AND run_id=? ORDER BY created_at`,
		scope.WorkspaceID, scope.SiteKey, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Task, 0)
	for rows.Next() {
		var task Task
		var created, updated int64
		if err := rows.Scan(&task.TaskID, &task.Question, &task.PollPath, &task.Status, &task.Cost, &task.Error, &created, &updated); err != nil {
			return nil, err
		}
		task.CreatedAt = time.Unix(0, created).UTC()
		task.UpdatedAt = time.Unix(0, updated).UTC()
		out = append(out, task)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanRuns(scope Scope, rows *sql.Rows) ([]Run, error) {
	out := make([]Run, 0)
	for rows.Next() {
		run, err := scanRun(scope, rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func scanRun(scope Scope, row scanner) (Run, error) {
	var run Run
	var partial int
	var missing, warnings string
	var started int64
	var finished sql.NullInt64
	err := row.Scan(&run.ID, &run.BatchID, &run.View, &run.Provider, &run.Action, &run.Target, &run.TargetDomain, &run.ScopeMode,
		&run.Country, &run.Language, &run.Device, &run.Depth, &run.Limit, &run.ParamsJSON, &run.RequestHash,
		&run.Status, &partial, &run.RowsCount, &run.CostEstimated, &run.CostActual, &run.CostCurrency,
		&run.CostSource, &missing, &warnings, &run.Note, &run.KBStatus, &run.KBDocID, &run.KBVersionNo,
		&run.KBError, &run.TaskID, &started, &finished)
	if err != nil {
		return Run{}, err
	}
	run.WorkspaceID, run.SiteKey = scope.WorkspaceID, scope.SiteKey
	run.Partial = partial != 0
	run.StartedAt = time.Unix(0, started).UTC()
	if finished.Valid {
		value := time.Unix(0, finished.Int64).UTC()
		run.FinishedAt = &value
	}
	_ = json.Unmarshal([]byte(missing), &run.Missing)
	_ = json.Unmarshal([]byte(warnings), &run.Warnings)
	return run, nil
}

func validStatus(status string) bool {
	switch status {
	case StatusRunning, StatusPending, StatusSucceeded, StatusPartial, StatusFailed, StatusUnknown, StatusInterrupted:
		return true
	}
	return false
}

func currencyOr(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return "USD"
	}
	return value
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func nullableInt(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func stringList(values []string) []string {
	if values == nil {
		return []string{}
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		out = append(out, value)
	}
	return out
}

func joinNote(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "；" + b
}
