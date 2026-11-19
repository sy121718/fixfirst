package docbase

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestImportDirectoryParsesHTMLAndSkipsUnsupported(t *testing.T) {
	store, _ := openStore(t)
	dir := t.TempDir()
	html := `<html><head><title>HTML 规范</title></head><body>` +
		`<h1>内链规范</h1><p>内链需要在正文中使用描述性锚文本。</p>` +
		`<script>alert('不应进入正文')</script></body></html>`
	if err := os.WriteFile(filepath.Join(dir, "guide.html"), []byte(html), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "table.xlsx"), []byte("not-a-real-xlsx"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := store.ImportDirectory(context.Background(), "site-a", dir, "content")
	if err != nil {
		t.Fatal(err)
	}
	if result.Imported != 1 || result.Skipped != 1 || len(result.Errors) != 0 {
		t.Fatalf("导入结果: %+v", result)
	}
	documents, err := store.List(context.Background(), "site-a", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(documents) != 1 {
		t.Fatalf("文档数 = %d", len(documents))
	}
	if documents[0].Title != "HTML 规范" || documents[0].Kind != "html" {
		t.Fatalf("HTML 解析结果: %+v", documents[0])
	}
	hits, err := store.Search(context.Background(), "site-a", "描述性锚文本", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("HTML 正文没有被索引")
	}
}
