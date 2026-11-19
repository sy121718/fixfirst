package memory

import (
	"os"
	"path/filepath"
	"testing"

	"mygo-seo/internal/localdb"
)

func TestSQLiteMemoryVectorAndNotes(t *testing.T) {
	db, err := localdb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := OpenSQLite(db, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Add(Entry{Kind: "note", Title: "笔记一", Text: "核心关键词与内链建议", Source: "本机笔记"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Add(Entry{Kind: "note", Title: "笔记二", Text: "另一个结论", Source: "本机笔记"}); err != nil {
		t.Fatal(err)
	}
	// 相同 source 的普通笔记不应被去重。
	if got := len(store.Recent(10)); got != 2 {
		t.Fatalf("笔记数 = %d，期望 2", got)
	}
	entry := Entry{Kind: "memory", Title: "任务记忆", Text: "索引覆盖检查完成", Source: "task:1"}
	if _, created, err := store.Add(entry); err != nil || !created {
		t.Fatalf("任务记忆首次写入失败: %v", err)
	}
	if _, created, err := store.Add(entry); err != nil || created {
		t.Fatalf("任务记忆应按来源去重: %v created=%v", err, created)
	}
	var vectors int
	if err := db.QueryRow(`SELECT COUNT(*) FROM memory_entries WHERE length(vector)>0`).Scan(&vectors); err != nil {
		t.Fatal(err)
	}
	if vectors < 3 {
		t.Fatalf("向量数量 = %d，期望至少 3", vectors)
	}
	if hits := store.Search("核心关键词", 10); len(hits) == 0 {
		t.Fatal("关键词召回为空")
	}
	// 相似文本应能通过特征向量进入结果。
	if hits := store.Search("内链建议", 10); len(hits) == 0 {
		t.Fatal("特征向量召回为空")
	}
}

func TestSQLiteImportLegacy(t *testing.T) {
	dir := t.TempDir()
	db, err := localdb.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	legacy := filepath.Join(dir, "memory.json")
	if err := os.WriteFile(legacy, []byte(`{"entries":[{"id":"m1","kind":"note","title":"旧笔记","text":"旧内容","source":"本机笔记","createdAt":"2026-11-01T00:00:00Z"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenSQLite(db, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Recent(10)) != 1 {
		t.Fatalf("旧记忆导入失败")
	}
}
