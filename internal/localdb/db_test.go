package localdb

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOpenCreatesSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err == nil && info.Mode().Perm() != 0o600 {
			t.Fatalf("数据库权限 = %o，期望 600", info.Mode().Perm())
		}
	}
	for _, table := range []string{
		"automation_tasks", "automation_schedules", "memory_entries",
		"rank_keywords", "rank_checks",
		"research_runs", "research_rows", "research_tasks", "research_projects", "research_batches",
		"ai_chat_sessions", "ai_chat_messages",
	} {
		var name string
		if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err != nil {
			t.Fatalf("缺少表 %s: %v", table, err)
		}
	}
	for _, column := range []string{"batch_id", "view"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('research_runs') WHERE name=?`, column).Scan(&count); err != nil || count != 1 {
			t.Fatalf("research_runs 缺少列 %s: %v", column, err)
		}
	}
}

func TestOpenMigratesLegacyResearchRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`CREATE TABLE research_runs (
		workspace_id INTEGER NOT NULL,
		site_key TEXT NOT NULL,
		id TEXT NOT NULL,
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
	)`)
	if err != nil {
		raw.Close()
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("旧库升级失败：%v", err)
	}
	defer db.Close()
	for _, column := range []string{"batch_id", "view"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('research_runs') WHERE name=?`, column).Scan(&count); err != nil || count != 1 {
			t.Fatalf("旧库缺少列 %s: %v", column, err)
		}
	}
}
