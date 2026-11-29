package reports

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"mygo-seo/internal/crawl"
	"mygo-seo/internal/localdb"
)

func driftSnapshotInput(title, description, canonical, robots, sitemaps, h1 string) DriftInput {
	page := `<html><head><title>` + title + `</title>
<meta name="description" content="` + description + `">
<link rel="canonical" href="` + canonical + `">
<h1>` + h1 + `</h1></head><body></body></html>`
	return DriftInput{
		HTML: page,
		Canonical: crawl.CanonicalEvidence{
			Status: "single",
			URL:    canonical,
		},
		RobotsText: robots,
		Sitemaps:   []string{sitemaps},
	}
}

func TestDriftCanonicalHashIgnoresWhitespace(t *testing.T) {
	a := DriftSnapshotOf(driftSnapshotInput("标题 一", "描述", "https://example.com/", "", "", "H1"))
	b := DriftSnapshotOf(driftSnapshotInput("标题一", "描述", "https://example.com/", "", "", "H1"))
	if a.Hash != b.Hash {
		t.Fatalf("规范化后空白应不影响哈希: %s vs %s", a.Hash, b.Hash)
	}
	c := DriftSnapshotOf(driftSnapshotInput("标题 二", "描述", "https://example.com/", "", "", "H1"))
	if a.Hash == c.Hash {
		t.Fatal("不同内容应产生不同哈希")
	}
}

func TestDriftDetectsSixChangeKinds(t *testing.T) {
	base := driftSnapshotInput("原标题", "原描述", "https://example.com/a", "User-agent: *\nDisallow: /old", "https://example.com/sitemap.xml", "原 H1")
	current := driftSnapshotInput("新标题", "新描述", "https://example.com/b", "User-agent: *\nDisallow: /new", "https://example.com/sitemap2.xml", "新 H1")
	changes := DiffDrift(DriftSnapshotOf(base), DriftSnapshotOf(current))
	if len(changes) != 6 {
		t.Fatalf("变更数 = %d，期望 6: %+v", len(changes), changes)
	}
	kinds := map[string]bool{}
	for _, change := range changes {
		kinds[change.Kind] = true
		if change.Severity == "" || change.Before == change.After {
			t.Fatalf("变更缺少严重度或无实际差异: %+v", change)
		}
	}
	for _, kind := range []string{"title", "meta", "canonical", "robots", "sitemap", "h1"} {
		if !kinds[kind] {
			t.Fatalf("缺少 %s 类变更: %v", kind, kinds)
		}
	}
}

func TestDriftNoChange(t *testing.T) {
	in := driftSnapshotInput("标题", "描述", "https://example.com/a", "User-agent: *", "https://example.com/sitemap.xml", "H1")
	if changes := DiffDrift(DriftSnapshotOf(in), DriftSnapshotOf(in)); len(changes) != 0 {
		t.Fatalf("相同快照不应有变更: %+v", changes)
	}
}

func TestDriftBaselineSilentAndHistory(t *testing.T) {
	db, err := localdb.Open(filepath.Join(t.TempDir(), "drift.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	in := driftSnapshotInput("标题", "描述", "https://example.com/a", "", "", "H1")
	snapshot := DriftSnapshotOf(in)

	// 首轮只写基线，不产生伪异动。
	changes, err := RecordDrift(db, "site-a", "https://example.com/page", snapshot, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Fatalf("基线首轮不应报异动: %+v", changes)
	}
	stored, err := LoadDriftBaseline(db, "site-a", "https://example.com/page")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Hash != snapshot.Hash {
		t.Fatalf("基线哈希不符: %s vs %s", stored.Hash, snapshot.Hash)
	}

	// 次轮对比产生变更并写入 change_log。
	in = driftSnapshotInput("新标题", "描述", "https://example.com/a", "", "", "H1")
	changes, err = RecordDrift(db, "site-a", "https://example.com/page", DriftSnapshotOf(in), stored)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Kind != "title" {
		t.Fatalf("变更不符: %+v", changes)
	}
	log, err := localdb.ListChanges(db, "site-a", "drift:title", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 1 {
		t.Fatalf("change_log 未写入: %+v", log)
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(log[0].Detail), &detail); err != nil {
		t.Fatal(err)
	}
	if detail["before"] == nil || detail["after"] == nil {
		t.Fatalf("变更 detail 缺少前后值: %+v", detail)
	}
}
