package docbase

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mygo-seo/internal/localdb"
)

func TestSharedReferenceIsolation(t *testing.T) {
	s, db := openStore(t)
	ctx := t.Context()
	root := t.TempDir()
	dir := filepath.Join(root, "knowledge")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fresh.md", "expired.md", "isolated.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# 退款\n\n退款政策"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	entry := func(id, market, status string) referenceEntry {
		return referenceEntry{Title: id, Path: "knowledge/" + id + ".md", Category: "regulation", URL: "https://example.com/rules",
			ReferenceMetadata: ReferenceMetadata{ID: id, Market: market, FactClass: "regulation", SourceGrade: "A", TTLDays: 90, LastVerified: now.AddDate(0, 0, -1).Format(time.DateOnly), Freshness: status}}
	}
	index, err := json.Marshal(map[string]any{"entries": []referenceEntry{entry("fresh", "AU", "fresh"), entry("expired", "AU", "expired"), entry("isolated", "NZ", "fresh")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), index, 0600); err != nil {
		t.Fatal(err)
	}
	provider := &fakeAI{rerank: true}
	s.SetAI(provider)
	for range 2 {
		result, err := s.ImportSharedReferences(ctx, root)
		if err != nil || len(result.Errors) != 0 {
			t.Fatalf("共享导入: %+v, %v", result, err)
		}
	}
	if provider.embedCalls != 0 || provider.rerankCalls != 0 {
		t.Fatal("共享导入访问了模型")
	}
	s.SetAI(nil)
	if _, _, err := s.Ingest(ctx, "site-a", DocumentInput{Title: "退款", Source: "legacy", Content: "退款政策"}); err != nil {
		t.Fatal(err)
	}
	other := entry("other", "AU", "fresh")
	kb, err := s.EnsureKnowledgeBase(ctx, "site-b", "已核验", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.importReference(ctx, "site-b", kb.ID, other, "退款政策"); err != nil {
		t.Fatal(err)
	}
	scope := ReferenceScope{SiteKey: "site-a", Market: "AU"}
	hits, err := s.SearchReferences(ctx, scope, "退款政策", 20)
	if err != nil || len(hits) != 1 || hits[0].Reference.ID != "fresh" || hits[0].Reference.SnapshotSHA256 == "" {
		t.Fatalf("共享搜索: %+v, %v", hits, err)
	}
	for _, id := range []string{"expired", "isolated", "other", "legacy"} {
		if _, err := s.GetReference(ctx, scope, id); err == nil {
			t.Fatalf("越界或过期资料可读取: %s", id)
		}
	}
	doc, err := s.GetReference(ctx, scope, "fresh")
	if err != nil || doc.KBID != SharedKnowledgeBaseID {
		t.Fatalf("共享读取: %+v, %v", doc, err)
	}
	if err := s.Delete(ctx, doc.DocumentID); err == nil {
		t.Fatal("共享条目可删除")
	}
	if _, _, err := s.Ingest(ctx, SharedSiteKey, DocumentInput{Title: "外部写入", Content: "内容"}); err == nil {
		t.Fatal("普通写入口可写共享库")
	}
	var versions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM knowledge_versions WHERE document_id=?`, doc.DocumentID).Scan(&versions); err != nil || versions != 1 {
		t.Fatalf("重复导入产生 %d 个版本: %v", versions, err)
	}
}

func TestOpenReadOnlyDirectWithoutPriorDocbaseOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fresh.db")
	readDB, err := localdb.OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer readDB.Close()
	if _, err := OpenReadOnly(readDB); err != nil {
		t.Fatalf("未先调 docbase.Open 时只读打开失败: %v", err)
	}
}
