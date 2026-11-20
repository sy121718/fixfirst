package docparse

import (
	"archive/zip"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/unitedrhino/docling"
)

// writeTemp 在临时目录写入文件并返回路径。
func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	return path
}

// writeZip 把多个条目写入一个 zip 文件并返回路径。
func writeZip(t *testing.T, name string, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 zip 失败: %v", err)
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	for entryName, content := range entries {
		entry, err := writer.Create(entryName)
		if err != nil {
			t.Fatalf("创建 zip 条目 %s 失败: %v", entryName, err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatalf("写入 zip 条目 %s 失败: %v", entryName, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	return path
}

func TestSupportedExtensions(t *testing.T) {
	extensions := SupportedExtensions()
	want := []string{".adoc", ".asciidoc", ".bmp", ".chm", ".csv", ".doc", ".docx", ".dwg", ".dxf", ".dxfb", ".eml", ".epub", ".glb", ".htm", ".html", ".jpeg", ".jpg", ".markdown", ".md", ".pdf", ".png", ".pptx", ".svg", ".text", ".txt", ".webp", ".xls", ".xlsx"}
	if len(extensions) != len(want) {
		t.Fatalf("扩展名数量 = %d，期望 %d: %v", len(extensions), len(want), extensions)
	}
	for i, ext := range want {
		if extensions[i] != ext {
			t.Fatalf("扩展名[%d] = %q，期望 %q", i, extensions[i], ext)
		}
	}
}

func TestParseMarkdown(t *testing.T) {
	path := writeTemp(t, "notes.md", "\ufeff# 站点标题\n\n正文第一段。\n\n## 小节\n内容。")
	result, err := Parse(path)
	if err != nil {
		t.Fatalf("解析 Markdown 失败: %v", err)
	}
	if result.Kind != kindMarkdown {
		t.Fatalf("Kind = %q，期望 %q", result.Kind, kindMarkdown)
	}
	if result.Title != "站点标题" {
		t.Fatalf("Title = %q，期望 %q", result.Title, "站点标题")
	}
	if !strings.Contains(result.Text, "正文第一段。") || !strings.Contains(result.Text, "## 小节") {
		t.Fatalf("正文不完整: %q", result.Text)
	}
	if strings.HasPrefix(result.Text, utf8BOM) {
		t.Fatal("正文未去除 BOM")
	}
}

func TestParsePlainText(t *testing.T) {
	path := writeTemp(t, "notes.txt", "第一行标题\r\n第二行内容\r\n")
	result, err := Parse(path)
	if err != nil {
		t.Fatalf("解析纯文本失败: %v", err)
	}
	if result.Kind != kindText {
		t.Fatalf("Kind = %q，期望 %q", result.Kind, kindText)
	}
	if result.Title != "第一行标题" {
		t.Fatalf("Title = %q", result.Title)
	}
	if strings.Contains(result.Text, "\r") {
		t.Fatalf("正文未统一换行: %q", result.Text)
	}
}

func TestParseHTML(t *testing.T) {
	html := `<!DOCTYPE html>
<html><head>
<title>页面标题</title>
<style>body { color: red; }</style>
<script>alert("不应出现")</script>
</head>
<body>
<h1>一级标题</h1>
<p>第一段 <strong>重点</strong> 内容 &amp; 实体。</p>
<ul><li>列表项一</li><li>列表项二</li></ul>
</body></html>`
	path := writeTemp(t, "page.html", html)
	result, err := Parse(path)
	if err != nil {
		t.Fatalf("解析 HTML 失败: %v", err)
	}
	if result.Kind != kindHTML {
		t.Fatalf("Kind = %q，期望 %q", result.Kind, kindHTML)
	}
	if result.Title != "页面标题" {
		t.Fatalf("Title = %q", result.Title)
	}
	for _, want := range []string{"一级标题", "第一段", "重点", "内容 & 实体", "列表项一", "列表项二"} {
		if !strings.Contains(result.Text, want) {
			t.Fatalf("正文缺少 %q: %q", want, result.Text)
		}
	}
	for _, banned := range []string{"alert", "color: red", "页面标题", "body {"} {
		if strings.Contains(result.Text, banned) {
			t.Fatalf("正文不应包含 %q: %q", banned, result.Text)
		}
	}
}

func TestParseDOCX(t *testing.T) {
	document := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>报告</w:t></w:r><w:r><w:t>正文</w:t></w:r></w:p>
    <w:tbl>
      <w:tr><w:tc><w:p><w:r><w:t>名称</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>数值</w:t></w:r></w:p></w:tc></w:tr>
      <w:tr><w:tc><w:p><w:r><w:t>点击</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>42</w:t></w:r></w:p></w:tc></w:tr>
    </w:tbl>
    <w:p><w:r><w:t>收尾 &amp; 实体。</w:t></w:r></w:p>
  </w:body>
</w:document>`
	core := `<?xml version="1.0" encoding="UTF-8"?>
<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties"
 xmlns:dc="http://purl.org/dc/elements/1.1/">
  <dc:title>季度报告</dc:title>
</cp:coreProperties>`
	contentTypes := `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
  <Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>
</Types>`
	rels := `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>
</Relationships>`
	path := writeZip(t, "report.docx", map[string]string{
		"[Content_Types].xml": contentTypes,
		"_rels/.rels":         rels,
		"word/document.xml":   document,
		"docProps/core.xml":   core,
	})
	if _, err := parseDoclingFile(path, kindDOCX, Options{}); err != nil {
		t.Fatalf("Docling 未直接解析 DOCX: %v", err)
	}
	result, err := Parse(path)
	if err != nil {
		t.Fatalf("解析 DOCX 失败: %v", err)
	}
	if result.Kind != kindDOCX {
		t.Fatalf("Kind = %q，期望 %q", result.Kind, kindDOCX)
	}
	if result.Title != "季度报告" {
		t.Fatalf("Title = %q", result.Title)
	}
	for _, want := range []string{"报告正文", "名称", "数值", "点击", "42", "收尾 & 实体。"} {
		if !strings.Contains(result.Text, want) {
			t.Fatalf("正文缺少 %q: %q", want, result.Text)
		}
	}
}

func TestParseCSVWithDocling(t *testing.T) {
	path := writeTemp(t, "items.csv", "名称,数量\n边缘网关,35\n传感器,120\n")
	result, err := Parse(path)
	if err != nil {
		t.Fatalf("解析 CSV 失败: %v", err)
	}
	if result.Kind != kindCSV {
		t.Fatalf("Kind = %q，期望 %q", result.Kind, kindCSV)
	}
	for _, want := range []string{"名称", "数量", "边缘网关", "35", "传感器", "120"} {
		if !strings.Contains(result.Text, want) {
			t.Fatalf("CSV 正文缺少 %q: %q", want, result.Text)
		}
	}
}

func TestParsePPTX(t *testing.T) {
	slide := func(lines ...string) string {
		var body strings.Builder
		for _, line := range lines {
			body.WriteString("<a:p><a:r><a:t>" + line + "</a:t></a:r></a:p>")
		}
		return `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
 xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld><p:spTree><p:sp><p:txBody>` + body.String() + `</p:txBody></p:sp></p:spTree></p:cSld>
</p:sld>`
	}
	path := writeZip(t, "deck.pptx", map[string]string{
		"ppt/slides/slide10.xml": slide("第十页"),
		"ppt/slides/slide2.xml":  slide("第二页第一行", "第二页第二行"),
		"ppt/slides/slide1.xml":  slide("封面标题"),
	})
	result, err := Parse(path)
	if err != nil {
		t.Fatalf("解析 PPTX 失败: %v", err)
	}
	if result.Kind != kindPPTX {
		t.Fatalf("Kind = %q，期望 %q", result.Kind, kindPPTX)
	}
	if result.Title != "封面标题" {
		t.Fatalf("Title = %q", result.Title)
	}
	wantOrder := []string{"封面标题", "第二页第一行", "第二页第二行", "第十页"}
	last := -1
	for _, want := range wantOrder {
		index := strings.Index(result.Text, want)
		if index < 0 {
			t.Fatalf("正文缺少 %q: %q", want, result.Text)
		}
		if index < last {
			t.Fatalf("幻灯片顺序错误: %q 出现在 %q 之前", want, result.Text[:last])
		}
		last = index
	}
}

func TestParsePDFWithoutPdftotext(t *testing.T) {
	// 纯 Go Docling 应先完成解析，不需要系统 pdftotext。
	t.Setenv("PATH", t.TempDir())
	path := writeTemp(t, "sample.pdf", buildMinimalPDF("Hello PDF"))
	result, err := Parse(path)
	if err != nil {
		t.Fatalf("没有 pdftotext 时 Docling 应能解析 PDF: %v", err)
	}
	if result.Kind != kindPDF {
		t.Fatalf("Kind = %q，期望 %q", result.Kind, kindPDF)
	}
	if !strings.Contains(result.Text, "Hello") || !strings.Contains(result.Text, "PDF") {
		t.Fatalf("PDF 正文缺少预期文本: %q", result.Text)
	}
}

func TestParsePDFWithPdftotext(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("系统无 pdftotext，跳过 PDF 正向用例")
	}
	path := writeTemp(t, "sample.pdf", buildMinimalPDF("Hello PDF"))
	result, err := Parse(path)
	if err != nil {
		t.Fatalf("解析 PDF 失败: %v", err)
	}
	if result.Kind != kindPDF {
		t.Fatalf("Kind = %q，期望 %q", result.Kind, kindPDF)
	}
	if !strings.Contains(result.Text, "Hello") || !strings.Contains(result.Text, "PDF") {
		t.Fatalf("PDF 正文缺少预期文本: %q", result.Text)
	}
}

// buildMinimalPDF 生成一页、含一行文本的最小合法 PDF，供正向用例使用。
func buildMinimalPDF(line string) string {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R" +
			" /Resources << /Font << /F1 5 0 R >> >> >>",
		"",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	stream := "BT /F1 24 Tf 72 720 Td (" + line + ") Tj ET"
	objects[3] = fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)

	var builder strings.Builder
	builder.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, body := range objects {
		offsets[i] = builder.Len()
		fmt.Fprintf(&builder, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := builder.Len()
	fmt.Fprintf(&builder, "xref\n0 %d\n", len(objects)+1)
	builder.WriteString("0000000000 65535 f \n")
	for _, offset := range offsets {
		fmt.Fprintf(&builder, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&builder, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return builder.String()
}

func TestParseImageRequiresOCRHook(t *testing.T) {
	path := writeTemp(t, "pixel.png", tinyPNG(t))
	if _, err := Parse(path); err == nil || CodeOf(err) != CodeDependencyMissing {
		t.Fatalf("无 OCR 的图片应返回 dependency_missing，err=%v", err)
	}
}

func TestParseImageWithOCRHook(t *testing.T) {
	path := writeTemp(t, "pixel.png", tinyPNG(t))
	result, err := ParseWithOptions(path, Options{
		OCRHook: func(docling.OCRRequest) (string, error) {
			return "# 图片文字\n\n识别到的内容", nil
		},
	})
	if err != nil {
		t.Fatalf("图片 OCR 解析失败: %v", err)
	}
	if result.Kind != kindImage || !strings.Contains(result.Text, "图片文字") || !strings.Contains(result.Text, "识别到的内容") {
		t.Fatalf("图片 OCR 结果错误：%+v", result)
	}
}

func tinyPNG(t *testing.T) string {
	t.Helper()
	// 1x1 透明 PNG；只用于验证扩展名分发与 OCR 钩子接线。
	const encoded = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestUnsupportedAndMissing(t *testing.T) {
	cases := []struct {
		name string
		path string
		code string
	}{
		{name: "xlsx", path: writeTemp(t, "sheet.xlsx", "not an xlsx"), code: CodeInvalidFile},
		{name: "doc", path: writeTemp(t, "legacy.doc", "legacy"), code: CodeInvalidFile},
		{name: "glb", path: writeTemp(t, "model.glb", "not a glb"), code: CodeInvalidFile},
		{name: "cad", path: writeTemp(t, "drawing.dxf", "not a cad"), code: CodeInvalidFile},
		{name: "unknown", path: writeTemp(t, "data.bin", "x"), code: CodeUnsupportedFormat},
		{name: "missing", path: filepath.Join(t.TempDir(), "absent.md"), code: CodeReadFailed},
		{name: "broken-zip", path: writeTemp(t, "broken.docx", "not a zip"), code: CodeInvalidFile},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.path)
			if code := CodeOf(err); code != tc.code {
				t.Fatalf("错误码 = %q，期望 %q（err=%v）", code, tc.code, err)
			}
		})
	}
}

func TestParseFileTooLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.md")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxFileSize + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	file.Close()
	_, err = Parse(path)
	if code := CodeOf(err); code != CodeFileTooLarge {
		t.Fatalf("错误码 = %q，期望 %q（err=%v）", code, CodeFileTooLarge, err)
	}
}

func TestTruncateTextKeepsUTF8(t *testing.T) {
	text := strings.Repeat("汉", 1000)
	got := truncateText(text, 1001)
	if len(got) > 1001 {
		t.Fatalf("截断后长度 %d 超过上限", len(got))
	}
	if strings.ContainsRune(got, '�') {
		t.Fatal("截断产生了非法 UTF-8")
	}
	if !strings.HasPrefix(text, got) {
		t.Fatal("截断结果不是原文本前缀")
	}
}
