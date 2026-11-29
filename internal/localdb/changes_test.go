package localdb

import (
	"path/filepath"
	"testing"
)

func TestQuotaLedgerTracksDailyUsage(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	used, err := InspectQuota(db, "site-a", "2026-11-29")
	if err != nil {
		t.Fatal(err)
	}
	if used != 0 {
		t.Fatalf("初始用量 = %d，期望 0", used)
	}
	if err := RecordInspection(db, "site-a", "2026-11-29", 3); err != nil {
		t.Fatal(err)
	}
	used, err = InspectQuota(db, "site-a", "2026-11-29")
	if err != nil {
		t.Fatal(err)
	}
	if used != 3 {
		t.Fatalf("用量 = %d，期望 3", used)
	}
	used, err = InspectQuota(db, "site-a", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	if used != 0 {
		t.Fatalf("次日用量 = %d，期望 0", used)
	}
}

func TestChangeLogAppendAndList(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := AppendChange(db, "site-a", "new_page", "/new", 1000, `{"clicks":5}`); err != nil {
		t.Fatal(err)
	}
	if err := AppendChange(db, "site-a", "decay", "/old", 2000, `{"clicks":-3}`); err != nil {
		t.Fatal(err)
	}
	items, err := ListChanges(db, "site-a", "decay", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].RefID != "/old" || items[0].Detail != `{"clicks":-3}` {
		t.Fatalf("变更列表 = %+v", items)
	}
	all, err := ListChanges(db, "site-a", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("全部变更数 = %d，期望 2", len(all))
	}
	if all[0].DetectedAt < all[1].DetectedAt {
		t.Fatal("变更应按时间倒序")
	}
}
