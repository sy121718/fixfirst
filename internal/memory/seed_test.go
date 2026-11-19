package memory

import (
	"path/filepath"
	"testing"

	"mygo-seo/internal/localdb"
)

func TestSeedIsIdempotentAndUpdatesText(t *testing.T) {
	db, err := localdb.Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := OpenSQLite(db, "")
	if err != nil {
		t.Fatal(err)
	}
	entry := Entry{ID: "seed-test-1", Kind: "reference", Title: "规范", Text: "第一版内容", Source: "seed:test"}
	added, err := store.Seed([]Entry{entry})
	if err != nil || added != 1 {
		t.Fatalf("首次写入: added=%d err=%v", added, err)
	}
	added, err = store.Seed([]Entry{entry})
	if err != nil || added != 0 {
		t.Fatalf("重复写入应幂等: added=%d err=%v", added, err)
	}
	entry.Text = "第二版内容"
	if _, err := store.Seed([]Entry{entry}); err != nil {
		t.Fatal(err)
	}
	hits := store.Search("第二版内容", 5)
	if len(hits) != 1 || hits[0].Entry.Text != "第二版内容" {
		t.Fatalf("种子正文未更新: %+v", hits)
	}
}
