package localdb

import (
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
