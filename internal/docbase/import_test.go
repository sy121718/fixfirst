package docbase

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/unitedrhino/docling"

	"mygo-seo/internal/docparse"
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
	if err := os.WriteFile(filepath.Join(dir, "slides.ppt"), []byte("not-a-real-xlsx"), 0o600); err != nil {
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

func TestImportDirectoryUsesDoclingParseOptions(t *testing.T) {
	store, _ := openStore(t)
	dir := t.TempDir()
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	data, err := base64.StdEncoding.DecodeString(png)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scan.png"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	store.SetParseOptions(docparse.Options{OCRHook: func(docling.OCRRequest) (string, error) {
		return "# 扫描件\n\n图片中的文字", nil
	}})
	result, err := store.ImportDirectory(context.Background(), "site-a", dir, "reference")
	if err != nil || result.Imported != 1 || len(result.Errors) != 0 {
		t.Fatalf("图片导入结果：%+v %v", result, err)
	}
	docs, err := store.List(context.Background(), "site-a", "")
	if err != nil || len(docs) != 1 || docs[0].Kind != "image" {
		t.Fatalf("图片文档：%v %+v", err, docs)
	}
}
