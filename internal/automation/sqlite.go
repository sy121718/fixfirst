package automation

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// OpenSQLite 使用嵌入式 SQLite 存储任务与计划；legacyPath 存在时导入旧 JSON。
func OpenSQLite(db *sql.DB, legacyPath string) (*Store, error) {
	store := &Store{db: db}
	if legacyPath != "" {
		if err := store.importLegacy(legacyPath); err != nil {
			return nil, err
		}
	}
	return store, nil
}

// importLegacy 在数据库为空时导入旧 automation-tasks.json。
func (s *Store) importLegacy(path string) error {
	var count int
	if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM automation_tasks) + (SELECT COUNT(*) FROM automation_schedules)`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var payload struct {
		Tasks     []Task     `json:"tasks"`
		Schedules []Schedule `json:"schedules"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("导入旧自动化数据失败: %w", err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, task := range payload.Tasks {
		raw, _ := json.Marshal(task)
		if _, err := tx.Exec(`INSERT OR IGNORE INTO automation_tasks(id,payload,status,created_at,updated_at) VALUES(?,?,?,?,?)`,
			task.ID, string(raw), string(task.Status), task.CreatedAt.UnixNano(), task.UpdatedAt.UnixNano()); err != nil {
			return err
		}
	}
	for _, schedule := range payload.Schedules {
		raw, _ := json.Marshal(schedule)
		enabled := 0
		if schedule.Enabled {
			enabled = 1
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO automation_schedules(id,payload,enabled,next_run) VALUES(?,?,?,?)`,
			schedule.ID, string(raw), enabled, schedule.NextRun.UnixNano()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) createSQL(task Task) (Task, error) {
	s.seq++
	if task.ID == "" {
		task.ID = fmt.Sprintf("%d-%d", time.Now().UnixNano(), s.seq)
	}
	now := time.Now().UTC()
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now
	raw, err := json.Marshal(task)
	if err != nil {
		return Task{}, err
	}
	if _, err := s.db.Exec(`INSERT INTO automation_tasks(id,payload,status,created_at,updated_at) VALUES(?,?,?,?,?)`,
		task.ID, string(raw), string(task.Status), task.CreatedAt.UnixNano(), task.UpdatedAt.UnixNano()); err != nil {
		return Task{}, err
	}
	return task, nil
}

func (s *Store) updateSQL(id string, mutate func(*Task)) (Task, bool) {
	raw, err := s.taskPayload(id)
	if err != nil {
		return Task{}, false
	}
	var task Task
	if err := json.Unmarshal(raw, &task); err != nil {
		return Task{}, false
	}
	mutate(&task)
	task.UpdatedAt = time.Now().UTC()
	encoded, _ := json.Marshal(task)
	if _, err := s.db.Exec(`UPDATE automation_tasks SET payload=?, status=?, updated_at=? WHERE id=?`,
		string(encoded), string(task.Status), task.UpdatedAt.UnixNano(), id); err != nil {
		return Task{}, false
	}
	return task, true
}

func (s *Store) taskPayload(id string) ([]byte, error) {
	var payload string
	if err := s.db.QueryRow(`SELECT payload FROM automation_tasks WHERE id=?`, id).Scan(&payload); err != nil {
		return nil, err
	}
	return []byte(payload), nil
}

func (s *Store) listSQL() []Task {
	return s.listFilteredSQL("", 0)
}

// listForSiteSQL 只反序列化目标站点的任务，避免档案首屏为其他站点付出解析成本。
// siteKey 为空时返回空：档案只按完整属性键读取，不用空值退化成全表。
func (s *Store) listForSiteSQL(siteKey string) []Task {
	if siteKey == "" {
		return nil
	}
	return s.listFilteredSQL(siteKey, 0)
}

// listFilteredSQL 在数据库侧按站点过滤；workspaceID 大于零时同时限定工作区。
func (s *Store) listFilteredSQL(siteKey string, workspaceID int64) []Task {
	query := `SELECT payload FROM automation_tasks ORDER BY created_at DESC`
	var args []any
	switch {
	case siteKey != "" && workspaceID > 0:
		query = `SELECT payload FROM automation_tasks WHERE json_extract(payload,'$.siteKey')=? AND json_extract(payload,'$.workspaceId')=? ORDER BY created_at DESC`
		args = []any{siteKey, workspaceID}
	case siteKey != "":
		query = `SELECT payload FROM automation_tasks WHERE json_extract(payload,'$.siteKey')=? ORDER BY created_at DESC`
		args = []any{siteKey}
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		var payload string
		if rows.Scan(&payload) != nil {
			continue
		}
		var task Task
		if json.Unmarshal([]byte(payload), &task) == nil {
			out = append(out, task)
		}
	}
	return out
}

func (s *Store) getSQL(id string) (Task, bool) {
	raw, err := s.taskPayload(id)
	if err != nil {
		return Task{}, false
	}
	var task Task
	if json.Unmarshal(raw, &task) != nil {
		return Task{}, false
	}
	return task, true
}

func (s *Store) addScheduleSQL(schedule Schedule, now time.Time) (Schedule, error) {
	s.seq++
	schedule.ID = fmt.Sprintf("plan-%d-%d", now.UnixNano(), s.seq)
	schedule.Enabled = true
	schedule.NextRun = nextRun(schedule, now)
	raw, err := json.Marshal(schedule)
	if err != nil {
		return Schedule{}, err
	}
	enabled := 0
	if schedule.Enabled {
		enabled = 1
	}
	if _, err := s.db.Exec(`INSERT INTO automation_schedules(id,payload,enabled,next_run) VALUES(?,?,?,?)`,
		schedule.ID, string(raw), enabled, schedule.NextRun.UnixNano()); err != nil {
		return Schedule{}, err
	}
	return schedule, nil
}

func (s *Store) listSchedulesSQL() []Schedule {
	rows, err := s.db.Query(`SELECT payload FROM automation_schedules ORDER BY next_run ASC`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Schedule
	for rows.Next() {
		var payload string
		if rows.Scan(&payload) != nil {
			continue
		}
		var schedule Schedule
		if json.Unmarshal([]byte(payload), &schedule) == nil {
			out = append(out, schedule)
		}
	}
	return out
}

func (s *Store) toggleScheduleSQL(id string, enabled bool, now time.Time) bool {
	var payload string
	if err := s.db.QueryRow(`SELECT payload FROM automation_schedules WHERE id=?`, id).Scan(&payload); err != nil {
		return false
	}
	var schedule Schedule
	if json.Unmarshal([]byte(payload), &schedule) != nil {
		return false
	}
	schedule.Enabled = enabled
	if enabled {
		schedule.NextRun = nextRun(schedule, now)
	}
	raw, _ := json.Marshal(schedule)
	flag := 0
	if enabled {
		flag = 1
	}
	_, err := s.db.Exec(`UPDATE automation_schedules SET payload=?, enabled=?, next_run=? WHERE id=?`,
		string(raw), flag, schedule.NextRun.UnixNano(), id)
	return err == nil
}

func (s *Store) dueSchedulesSQL(now time.Time) []Schedule {
	rows, err := s.db.Query(`SELECT payload FROM automation_schedules WHERE enabled=1 AND next_run>0 AND next_run<=? ORDER BY next_run ASC`, now.UnixNano())
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Schedule
	for rows.Next() {
		var payload string
		if rows.Scan(&payload) != nil {
			continue
		}
		var schedule Schedule
		if json.Unmarshal([]byte(payload), &schedule) == nil {
			out = append(out, schedule)
		}
	}
	return out
}

func (s *Store) markScheduleRunSQL(id string, now time.Time) {
	var payload string
	if err := s.db.QueryRow(`SELECT payload FROM automation_schedules WHERE id=?`, id).Scan(&payload); err != nil {
		return
	}
	var schedule Schedule
	if json.Unmarshal([]byte(payload), &schedule) != nil {
		return
	}
	schedule.LastRun = now
	schedule.NextRun = nextRun(schedule, now)
	raw, _ := json.Marshal(schedule)
	_, _ = s.db.Exec(`UPDATE automation_schedules SET payload=?, next_run=? WHERE id=?`,
		string(raw), schedule.NextRun.UnixNano(), id)
}
