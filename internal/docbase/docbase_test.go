package docbase

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/localdb"
)

func openStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	return openStoreAt(t, filepath.Join(t.TempDir(), "test.db"))
}

func openStoreAt(t *testing.T, path string) (*Store, *sql.DB) {
	t.Helper()
	db, err := localdb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	return store, db
}

func TestIngestSearchAndVersions(t *testing.T) {
	store, _ := openStore(t)
	ctx := context.Background()
	content := "第一段。核心关键词出现在这里。\n\n第二段介绍内链与内容结构。"
	document, updated, err := store.Ingest(ctx, "site-a", DocumentInput{
		Title: "演示文档", Source: "notes/demo.md", Category: "content", Tags: []string{"SEO", "内容"}, Content: content,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated || document.VersionNo != 1 || document.Chunks == 0 {
		t.Fatalf("首次导入结果: %+v updated=%v", document, updated)
	}
	if document.KBID != DefaultKnowledgeBaseID("site-a") {
		t.Fatalf("空 KBID 应落入默认知识库，得到 %q", document.KBID)
	}
	hits, err := store.Search(ctx, "site-a", "核心关键词", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("关键词召回为空")
	}
	if hits, _ := store.Search(ctx, "site-a", "核心关键词", "brand", 5); len(hits) != 0 {
		t.Fatalf("分类过滤失败: %+v", hits)
	}
	if hits, _ := store.Search(ctx, "site-a", "核心关键词", "content", 5); len(hits) == 0 {
		t.Fatal("分类过滤丢失命中文档")
	}
	if counts, err := store.CountByCategory(ctx, "site-a"); err != nil || len(counts) == 0 {
		t.Fatalf("分类计数失败: %v %+v", err, counts)
	}
	hit := hits[0]
	if hit.Citation.VersionNo != 1 || hit.Citation.ChunkNo < 0 {
		t.Fatalf("引用错误: %+v", hit.Citation)
	}
	runes := []rune(content)
	if hit.Citation.Start < 0 || hit.Citation.End > len(runes) || hit.Citation.Start >= hit.Citation.End {
		t.Fatalf("引用范围无效: %+v", hit.Citation)
	}
	if !strings.Contains(string(runes[hit.Citation.Start:hit.Citation.End]), "核心关键词") {
		t.Fatalf("引用范围未覆盖命中文本")
	}
	if other, err := store.Search(ctx, "site-b", "核心关键词", "", 5); err != nil || len(other) != 0 {
		t.Fatalf("跨站召回必须为空: %v %+v", err, other)
	}

	// 同 source 内容变化生成新版本；旧内容不再进入当前召回。
	newContent := "新版本只讨论页面速度与抓取预算。"
	document, updated, err = store.Ingest(ctx, "site-a", DocumentInput{
		Title: "演示文档", Source: "notes/demo.md", Content: newContent,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated || document.VersionNo != 2 {
		t.Fatalf("版本更新失败: %+v updated=%v", document, updated)
	}
	if hits, _ := store.Search(ctx, "site-a", "核心关键词", "", 5); len(hits) != 0 {
		t.Fatalf("旧版本内容不应召回: %+v", hits)
	}
	if hits, _ := store.Search(ctx, "site-a", "页面速度", "", 5); len(hits) == 0 {
		t.Fatal("新版本内容未召回")
	}
	if err := store.Delete(ctx, document.ID); err != nil {
		t.Fatal(err)
	}
	if hits, _ := store.Search(ctx, "site-a", "页面速度", "", 5); len(hits) != 0 {
		t.Fatal("删除后仍可召回")
	}
}

// TestIngestWithoutSourceKeepsBothDocuments 验证空来源不是版本匹配键。
func TestIngestWithoutSourceKeepsBothDocuments(t *testing.T) {
	store, _ := openStore(t)
	ctx := context.Background()
	first, _, err := store.Ingest(ctx, "site-a", DocumentInput{Title: "第一篇", Content: "第一篇的正文"})
	if err != nil {
		t.Fatal(err)
	}
	second, updated, err := store.Ingest(ctx, "site-a", DocumentInput{Title: "第二篇", Content: "第二篇的正文"})
	if err != nil {
		t.Fatal(err)
	}
	if updated || first.ID == second.ID || second.VersionNo != 1 {
		t.Fatalf("无来源文档应独立保存：first=%s second=%s version=%d updated=%v", first.ID, second.ID, second.VersionNo, updated)
	}
	docs, err := store.List(ctx, "site-a", "")
	if err != nil || len(docs) != 2 {
		t.Fatalf("应可列出两篇文档：%+v, %v", docs, err)
	}
}

// 仅填空白与手写时未填来源等价；相同标题或来源链接也不应合并正文。
func TestHandwrittenBlankSourceDoesNotReplaceOriginal(t *testing.T) {
	store, _ := openStore(t)
	in := DocumentInput{Title: "现场笔记", Source: " \t ", SourceURL: "https://docs.example/guide", Content: "第一份手写资料"}
	first, _, err := store.Ingest(t.Context(), "site-a", in)
	if err != nil {
		t.Fatal(err)
	}
	in.Content = "第二份手写资料"
	second, updated, err := store.Ingest(t.Context(), "site-a", in)
	if err != nil || updated || second.ID == first.ID || second.VersionNo != 1 {
		t.Fatalf("手写资料发生覆盖：first=%s second=%s updated=%t version=%d err=%v", first.ID, second.ID, updated, second.VersionNo, err)
	}
	original, ok, err := store.Get(t.Context(), first.ID)
	if err != nil || !ok || original.VersionNo != 1 || original.SHA256 != first.SHA256 {
		t.Fatalf("首篇手写资料未保持原版本：%+v %v", original, err)
	}
}

func TestImportDirectory(t *testing.T) {
	store, _ := openStore(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("# 文档 A\n\n内容 A 关于索引。"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("内容 B 关于关键词。"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := store.ImportDirectory(context.Background(), "site", dir, "reference")
	if err != nil {
		t.Fatal(err)
	}
	if result.Imported != 2 || len(result.Errors) != 0 {
		t.Fatalf("导入结果: %+v", result)
	}
	docs, err := store.List(context.Background(), "site", "")
	if err != nil || len(docs) != 2 {
		t.Fatalf("文档列表: %v %+v", err, docs)
	}
	for _, doc := range docs {
		if doc.KBID != DefaultKnowledgeBaseID("site") {
			t.Fatalf("导入文档未落入默认知识库: %+v", doc)
		}
	}
}

// TestDefaultKnowledgeBase 覆盖默认库自动创建与默认库删除保护。
func TestDefaultKnowledgeBase(t *testing.T) {
	store, _ := openStore(t)
	ctx := context.Background()
	if _, _, err := store.Ingest(ctx, "site-a", DocumentInput{Source: "a.md", Content: "默认库内容"}); err != nil {
		t.Fatal(err)
	}
	bases, err := store.ListKnowledgeBases(ctx, "site-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(bases) != 1 || bases[0].Name != DefaultKnowledgeBaseName {
		t.Fatalf("默认知识库未自动创建: %+v", bases)
	}
	if bases[0].ID != DefaultKnowledgeBaseID("site-a") {
		t.Fatalf("默认知识库 ID 不稳定: %q", bases[0].ID)
	}
	if err := store.DeleteKnowledgeBase(ctx, "site-a", bases[0].ID); err == nil {
		t.Fatal("默认知识库不应允许删除")
	}
	// 新站点在无文档时也会创建默认库。
	if _, err := store.ListKnowledgeBases(ctx, "site-empty"); err != nil {
		t.Fatal(err)
	}
	emptyBases, _ := store.ListKnowledgeBases(ctx, "site-empty")
	if len(emptyBases) != 1 || emptyBases[0].Name != DefaultKnowledgeBaseName {
		t.Fatalf("空站点默认库未创建: %+v", emptyBases)
	}
}

// TestCreateListDeleteKnowledgeBase 覆盖创建、列举顺序与删除规则。
func TestCreateListDeleteKnowledgeBase(t *testing.T) {
	store, _ := openStore(t)
	ctx := context.Background()
	kb, err := store.CreateKnowledgeBase(ctx, "site-a", "产品资料", "产品文档")
	if err != nil {
		t.Fatal(err)
	}
	if kb.ID == "" || kb.Name != "产品资料" {
		t.Fatalf("创建知识库结果异常: %+v", kb)
	}
	if _, err := store.CreateKnowledgeBase(ctx, "site-a", "产品资料", ""); err == nil {
		t.Fatal("同站点重名知识库应失败")
	}
	if _, err := store.CreateKnowledgeBase(ctx, "site-b", "产品资料", ""); err != nil {
		t.Fatalf("不同站点可使用同名知识库: %v", err)
	}
	bases, err := store.ListKnowledgeBases(ctx, "site-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(bases) != 2 || bases[0].Name != DefaultKnowledgeBaseName {
		t.Fatalf("知识库列举顺序异常: %+v", bases)
	}
	// 空知识库可以删除。
	if err := store.DeleteKnowledgeBase(ctx, "site-a", kb.ID); err != nil {
		t.Fatalf("空知识库应可删除: %v", err)
	}
	bases, _ = store.ListKnowledgeBases(ctx, "site-a")
	if len(bases) != 1 {
		t.Fatalf("删除后列表异常: %+v", bases)
	}
}

// TestKnowledgeBaseIsolation 覆盖按 KB 与跨站点隔离，以及删除保护。
func TestKnowledgeBaseIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "isolation.db")
	store, db := openStoreAt(t, path)
	ctx := context.Background()
	kb, err := store.CreateKnowledgeBase(ctx, "site-a", "隔离库", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Ingest(ctx, "site-a", DocumentInput{KBID: kb.ID, Title: "隔离文档", Source: "same.md", Category: "content", Content: "隔离库的核心关键词"}); err != nil {
		t.Fatal(err)
	}
	// 默认库与隔离库可用相同 source，互不覆盖。
	if _, _, err := store.Ingest(ctx, "site-a", DocumentInput{Source: "same.md", Category: "brand", Content: "默认库的另一段内容"}); err != nil {
		t.Fatalf("不同知识库同 source 应允许: %v", err)
	}
	if hits, _ := store.SearchByKB(ctx, "site-a", kb.ID, "核心关键词", "", 5); len(hits) == 0 {
		t.Fatal("隔离库内应召回")
	}
	if hits, _ := store.Search(ctx, "site-a", "核心关键词", "", 5); len(hits) != 0 {
		t.Fatalf("默认库不应跨库召回: %+v", hits)
	}
	defaultDocs, _ := store.ListByKB(ctx, "site-a", "", "")
	if len(defaultDocs) != 1 || defaultDocs[0].KBID != DefaultKnowledgeBaseID("site-a") {
		t.Fatalf("默认库列表异常: %+v", defaultDocs)
	}
	kbDocs, _ := store.ListByKB(ctx, "site-a", kb.ID, "")
	if len(kbDocs) != 1 || kbDocs[0].KBID != kb.ID {
		t.Fatalf("隔离库列表异常: %+v", kbDocs)
	}
	if counts, err := store.CountByCategoryKB(ctx, "site-a", kb.ID); err != nil || len(counts) == 0 {
		t.Fatalf("隔离库分类计数失败: %v %+v", err, counts)
	}
	// 跨站点访问该知识库必须失败。
	if hits, err := store.SearchByKB(ctx, "site-b", kb.ID, "核心关键词", "", 5); err == nil || len(hits) != 0 {
		t.Fatalf("跨站点知识库访问应失败: %v %+v", err, hits)
	}
	if _, err := store.ListByKB(ctx, "site-b", kb.ID, ""); err == nil {
		t.Fatal("跨站点列出知识库文档应失败")
	}
	// 仍有文档的知识库不可删除。
	if err := store.DeleteKnowledgeBase(ctx, "site-a", kb.ID); err == nil {
		t.Fatal("仍有文档的知识库不应允许删除")
	}
	var errMsg string
	if err := store.DeleteKnowledgeBase(ctx, "site-a", kb.ID); err != nil {
		errMsg = err.Error()
	}
	if !strings.Contains(errMsg, "文档") {
		t.Fatalf("删除错误信息应说明仍有文档: %q", errMsg)
	}
	// 删除文档后才能删除知识库。
	doc := kbDocs[0]
	if err := store.Delete(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteKnowledgeBase(ctx, "site-a", kb.ID); err != nil {
		t.Fatalf("清空文档后应可删除知识库: %v", err)
	}
	// 跨知识库存在同名 source 后，重新初始化数据库必须仍然成功。
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := localdb.Open(path)
	if err != nil {
		t.Fatalf("重新打开数据库失败: %v", err)
	}
	defer reopened.Close()
	if _, err := Open(reopened); err != nil {
		t.Fatalf("跨知识库同名 source 后重新初始化失败: %v", err)
	}
}

// TestBackfillLegacyDocuments 覆盖旧库无 kb_id 时创建默认库并回填，且兼容已存在 kb_id 列。
func TestBackfillLegacyDocuments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	// 构造旧版表：缺少 kb_id，并插入两条旧文档。
	legacyStatements := []string{
		`CREATE TABLE knowledge_documents (
			id TEXT PRIMARY KEY, site_key TEXT NOT NULL, title TEXT NOT NULL, source TEXT NOT NULL,
			source_url TEXT NOT NULL, kind TEXT NOT NULL, category TEXT NOT NULL DEFAULT 'uncategorized',
			tags TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'active',
			current_version_id TEXT NOT NULL, version_no INTEGER NOT NULL, sha256 TEXT NOT NULL,
			created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE knowledge_versions (
			id TEXT PRIMARY KEY, document_id TEXT NOT NULL, version_no INTEGER NOT NULL,
			content TEXT NOT NULL, sha256 TEXT NOT NULL, created_at INTEGER NOT NULL)`,
		`CREATE TABLE knowledge_chunks (
			id TEXT PRIMARY KEY, document_id TEXT NOT NULL, version_id TEXT NOT NULL,
			chunk_no INTEGER NOT NULL, text TEXT NOT NULL, start_offset INTEGER NOT NULL,
			end_offset INTEGER NOT NULL, vector BLOB, vector_space TEXT)`,
		`CREATE TABLE knowledge_runs (id INTEGER PRIMARY KEY AUTOINCREMENT, site_key TEXT NOT NULL, query TEXT NOT NULL, created_at INTEGER NOT NULL)`,
		`CREATE TABLE knowledge_hits (id INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL, chunk_id TEXT NOT NULL, score REAL NOT NULL, keyword_score REAL NOT NULL, vector_score REAL NOT NULL)`,
		`INSERT INTO knowledge_documents VALUES('doc-old-1','legacy-site','旧文档一','old-a.md','','doc','content','',  'active','ver-1',1,'hash','1','1',0)`,
		`INSERT INTO knowledge_documents VALUES('doc-old-2','legacy-site','旧文档二','old-b.md','','doc','brand','',  'active','ver-2',1,'hash','1','1',0)`,
	}
	for _, statement := range legacyStatements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("构造旧表失败: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// 通过 localdb 打开会补齐表，但 kb_id 由 docbase.Open 迁移。
	db, err = localdb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	bases, err := store.ListKnowledgeBases(ctx, "legacy-site")
	if err != nil {
		t.Fatal(err)
	}
	if len(bases) != 1 || bases[0].Name != DefaultKnowledgeBaseName {
		t.Fatalf("旧站点默认库未创建: %+v", bases)
	}
	docs, err := store.List(ctx, "legacy-site", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 2 {
		t.Fatalf("旧文档数量异常: %+v", docs)
	}
	for _, doc := range docs {
		if doc.KBID != bases[0].ID {
			t.Fatalf("旧文档未回填默认知识库: %+v", doc)
		}
	}
	// 重复打开不应重复创建默认库、也不应改写已回填的 kb_id。
	if _, err := Open(db); err != nil {
		t.Fatal(err)
	}
	bases, _ = store.ListKnowledgeBases(ctx, "legacy-site")
	if len(bases) != 1 {
		t.Fatalf("重复迁移产生重复默认库: %+v", bases)
	}
}

// 研究知识库按名称幂等创建；重复调用不能产生同名库。
func TestEnsureResearchKnowledgeBase(t *testing.T) {
	store, _ := openStore(t)
	ctx := context.Background()
	first, err := store.EnsureKnowledgeBase(ctx, "site-a", ResearchKnowledgeBaseName, "研究自动归档")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.EnsureKnowledgeBase(ctx, "site-a", ResearchKnowledgeBaseName, "研究自动归档")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == "" || first.ID != second.ID || second.Name != ResearchKnowledgeBaseName {
		t.Fatalf("研究知识库不幂等：%+v %+v", first, second)
	}
	bases, err := store.ListKnowledgeBases(ctx, "site-a")
	if err != nil || len(bases) != 2 {
		t.Fatalf("研究库与默认库数量错误：%v %+v", err, bases)
	}
	other, err := store.EnsureKnowledgeBase(ctx, "site-b", ResearchKnowledgeBaseName, "研究自动归档")
	if err != nil || other.ID == first.ID {
		t.Fatalf("跨站点研究库未隔离：%v %+v", err, other)
	}
	if _, _, err := store.Ingest(ctx, "site-a", DocumentInput{
		KBID: first.ID, Title: "SERP · example.com", Source: "research:run:r1",
		Kind: "research", Category: "market", Content: "自动生成的研究摘要",
	}); err != nil {
		t.Fatal(err)
	}
	docs, err := store.ListByKB(ctx, "site-a", first.ID, "")
	if err != nil || len(docs) != 1 || docs[0].Source != "research:run:r1" {
		t.Fatalf("研究文档未写入：%v %+v", err, docs)
	}
}
