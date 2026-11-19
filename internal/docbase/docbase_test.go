package docbase

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/localdb"
)

func TestIngestSearchAndVersions(t *testing.T) {
	db, err := localdb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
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

func TestImportDirectory(t *testing.T) {
	db, err := localdb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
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
}
