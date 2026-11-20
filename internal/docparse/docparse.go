// Package docparse 为本地知识库提供文档解析：把 Markdown、纯文本、HTML、
// PDF、DOCX/PPTX/DOC、XLSX/XLS/CSV、EML、EPUB、CHM、AsciiDoc、图片/SVG、
// CAD(DWG/DXF) 与 GLB 转换为可入库的 Markdown/纯文本。复杂格式优先使用纯 Go 的 Docling，
// 不要求 Python 服务；单个输入文件上限 10MB，标题与正文各自不超过 2MB。
//
// 图片的文字识别需要注入 OCRHook；SVG/CAD/GLB 由 Docling 纯 Go 规则解析。
// PDF/DOCX/PPTX 若 Docling 解析失败，会回退到原有轻量解析器；PDF 的回退仍
// 可能依赖系统 pdftotext，缺失时返回 dependency_missing，不伪造文本。
package docparse

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/unitedrhino/docling"
)

const (
	// maxFileSize 是允许解析的单个文件大小上限（10MB）。
	maxFileSize int64 = 10 << 20
	// maxTextSize 是返回标题或正文的字节上限（2MB）。
	maxTextSize = 2 << 20
	// utf8BOM 是 UTF-8 文件的字节顺序标记。
	utf8BOM = "\ufeff"
)

// 解析结果中的 Kind 取值。
const (
	kindMarkdown = "markdown"
	kindText     = "text"
	kindHTML     = "html"
	kindDOCX     = "docx"
	kindPPTX     = "pptx"
	kindPDF      = "pdf"
	kindXLSX     = "xlsx"
	kindXLS      = "xls"
	kindCSV      = "csv"
	kindDOC      = "doc"
	kindEPUB     = "epub"
	kindCHM      = "chm"
	kindEML      = "eml"
	kindImage    = "image"
	kindSVG      = "svg"
	kindCAD      = "cad"
	kindGLB      = "glb"
	kindAsciiDoc = "asciidoc"
)

// 错误码，便于调用方按类别处理失败。
const (
	// CodeDependencyMissing 表示回退解析所需的外部依赖（如 pdftotext）缺失。
	CodeDependencyMissing = "dependency_missing"
	// CodeUnsupportedFormat 表示扩展名或格式暂不支持。
	CodeUnsupportedFormat = "unsupported_format"
	// CodeFileTooLarge 表示文件或压缩包内条目超过大小限制。
	CodeFileTooLarge = "file_too_large"
	// CodeInvalidFile 表示文件结构损坏或缺少必要内容。
	CodeInvalidFile = "invalid_file"
	// CodeReadFailed 表示读取文件或调用外部工具失败。
	CodeReadFailed = "read_failed"
)

// supportedExtensions 是扩展名到 Kind 的映射。
var supportedExtensions = map[string]string{
	".md":       kindMarkdown,
	".markdown": kindMarkdown,
	".txt":      kindText,
	".text":     kindText,
	".html":     kindHTML,
	".htm":      kindHTML,
	".docx":     kindDOCX,
	".pptx":     kindPPTX,
	".pdf":      kindPDF,
	".xlsx":     kindXLSX,
	".xls":      kindXLS,
	".csv":      kindCSV,
	".doc":      kindDOC,
	".epub":     kindEPUB,
	".chm":      kindCHM,
	".eml":      kindEML,
	".png":      kindImage,
	".jpg":      kindImage,
	".jpeg":     kindImage,
	".bmp":      kindImage,
	".webp":     kindImage,
	".svg":      kindSVG,
	".dwg":      kindCAD,
	".dxf":      kindCAD,
	".dxfb":     kindCAD,
	".glb":      kindGLB,
	".adoc":     kindAsciiDoc,
	".asciidoc": kindAsciiDoc,
}

// ParseResult 是一次文档解析的结果。
type ParseResult struct {
	// Title 是文档标题；纯文本取首行或首个 Markdown 标题，HTML 取 <title>。
	Title string
	// Text 是提取出的正文文本。
	Text string
	// Kind 是文档类型，取值 markdown、text、html、docx、pptx、pdf、xlsx、
	// xls、csv、doc、epub、chm、eml、asciidoc、image、svg、cad、glb。
	Kind string
}

// Error 描述解析失败的原因，Code 便于上层按类别处理。
type Error struct {
	Code    string
	Message string
}

// Error 实现 error 接口。
func (e *Error) Error() string {
	return e.Code + ": " + e.Message
}

// CodeOf 返回 err 对应的错误码；err 不是本包错误时返回空字符串。
func CodeOf(err error) string {
	var target *Error
	if errors.As(err, &target) {
		return target.Code
	}
	return ""
}

// SupportedExtensions 返回本包支持的扩展名（含点号、已排序）。
func SupportedExtensions() []string {
	extensions := make([]string, 0, len(supportedExtensions))
	for ext := range supportedExtensions {
		extensions = append(extensions, ext)
	}
	sort.Strings(extensions)
	return extensions
}

// Options 是 Docling 的可选增强；零值不调用任何模型。
// OCRHook 用于扫描页/图片文字识别，PDFVisualHook 用于疑难页、图片表格和公式的
// 结构化增强。两个钩子都由调用方注入，docparse 自身不读取凭据、不发网络请求。
type Options struct {
	OCRHook           docling.OCRHook
	PDFVisualHook     docling.PDFVisualHook
	PDFVisualAlways   bool
	MaxPDFVisualPages int
	GarbageThreshold  float64
}

// Parse 解析指定路径的文件，按扩展名选择解析器。复杂格式优先走 Docling，
// 原有解析器只作为失败回退；不启用 OCR/视觉增强。
//
// 返回的错误均为 *Error，可用 CodeOf 判断错误类别。
func Parse(path string) (ParseResult, error) {
	return ParseWithOptions(path, Options{})
}

// ParseWithOptions 与 Parse 相同，但可注入 Docling OCR/视觉增强钩子。
// 图片没有 OCRHook 时返回 dependency_missing；SVG/CAD/GLB 由纯 Go 规则解析。
func ParseWithOptions(path string, options Options) (ParseResult, error) {
	info, err := os.Stat(path)
	if err != nil {
		return ParseResult{}, &Error{Code: CodeReadFailed, Message: fmt.Sprintf("读取文件失败: %v", err)}
	}
	if info.IsDir() {
		return ParseResult{}, &Error{Code: CodeInvalidFile, Message: "路径是目录，无法解析"}
	}
	if info.Size() > maxFileSize {
		return ParseResult{}, &Error{
			Code:    CodeFileTooLarge,
			Message: fmt.Sprintf("文件大小 %d 字节，超过 10MB 限制", info.Size()),
		}
	}

	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".md", ".markdown":
		return parseTextFile(path, kindMarkdown)
	case ".txt", ".text":
		return parseTextFile(path, kindText)
	case ".html", ".htm":
		return parseHTMLFile(path)
	case ".docx":
		return parseDoclingWithFallback(path, kindDOCX, options, parseDOCX)
	case ".pptx":
		return parseDoclingWithFallback(path, kindPPTX, options, parsePPTX)
	case ".pdf":
		return parseDoclingWithFallback(path, kindPDF, options, parsePDF)
	case ".xlsx":
		return parseDoclingFile(path, kindXLSX, options)
	case ".xls":
		return parseDoclingFile(path, kindXLS, options)
	case ".csv":
		return parseDoclingFile(path, kindCSV, options)
	case ".doc":
		return parseDoclingFile(path, kindDOC, options)
	case ".epub":
		return parseDoclingFile(path, kindEPUB, options)
	case ".chm":
		return parseDoclingFile(path, kindCHM, options)
	case ".eml":
		return parseDoclingFile(path, kindEML, options)
	case ".png", ".jpg", ".jpeg", ".bmp", ".webp":
		if options.OCRHook == nil {
			return ParseResult{}, &Error{
				Code:    CodeDependencyMissing,
				Message: "图片解析需要启用文档 OCR 并配置多模态模型；不会伪造图片文字",
			}
		}
		return parseDoclingFile(path, supportedExtensions[ext], options)
	case ".svg", ".dwg", ".dxf", ".dxfb", ".glb", ".adoc", ".asciidoc":
		return parseDoclingFile(path, supportedExtensions[ext], options)
	case ".ppt":
		return ParseResult{}, &Error{
			Code:    CodeUnsupportedFormat,
			Message: "暂不支持旧版 .ppt，请转换为 PPTX 或 PDF 后重试",
		}
	default:
		return ParseResult{}, &Error{
			Code:    CodeUnsupportedFormat,
			Message: fmt.Sprintf("不支持的扩展名 %q，支持: %s", ext, strings.Join(SupportedExtensions(), ", ")),
		}
	}
}

// parseDoclingWithFallback 先用纯 Go Docling 解析复杂文档，失败时回退到
// 已有的轻量解析器；Docling 成功时不再依赖 pdftotext 等外部命令。
func parseDoclingWithFallback(path, kind string, options Options, fallback func(string) (ParseResult, error)) (ParseResult, error) {
	parsed, err := parseDoclingFile(path, kind, options)
	if err == nil {
		return parsed, nil
	}
	fallbackResult, fallbackErr := fallback(path)
	if fallbackErr == nil {
		return fallbackResult, nil
	}
	return ParseResult{}, err
}

// parseDoclingFile 用 Docling 的统一入口解析并导出 Markdown 正文。
func parseDoclingFile(path, kind string, options Options) (result ParseResult, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = ParseResult{}
			err = &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("Docling 解析失败: %v", recovered)}
		}
	}()
	data, err := readFile(path)
	if err != nil {
		return ParseResult{}, err
	}
	document, err := docling.ParseByExtWithOptions(filepath.Base(path), data, docling.ParseOptions{
		OCRHook:           options.OCRHook,
		PDFVisualHook:     options.PDFVisualHook,
		PDFVisualAlways:   options.PDFVisualAlways,
		MaxPDFVisualPages: options.MaxPDFVisualPages,
		GarbageThreshold:  options.GarbageThreshold,
	})
	if err != nil {
		return ParseResult{}, &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("Docling 解析失败: %v", err)}
	}
	text := document.ToMarkdown()
	title := doclingTitle(document)
	if title == "" {
		title = firstTextTitle(text, kind)
	}
	return finalize(ParseResult{Title: title, Text: text, Kind: kind}), nil
}

// doclingTitle 优先使用文档元数据标题，其次取首个标题/章节标题。
func doclingTitle(document *docling.DoclingDocument) string {
	if document == nil {
		return ""
	}
	if document.Meta != nil && strings.TrimSpace(document.Meta.Title) != "" {
		return strings.TrimSpace(document.Meta.Title)
	}
	for _, item := range document.Texts {
		if item.Label != docling.LabelTitle && item.Label != docling.LabelSectionHeader {
			continue
		}
		if text := strings.TrimSpace(item.Text); text != "" {
			return text
		}
	}
	return ""
}

// parseTextFile 直接读取 Markdown/纯文本，只去除 UTF-8 BOM 并统一换行。
func parseTextFile(path, kind string) (ParseResult, error) {
	data, err := readFile(path)
	if err != nil {
		return ParseResult{}, err
	}
	text := strings.TrimPrefix(string(data), utf8BOM)
	return finalize(ParseResult{
		Title: firstTextTitle(text, kind),
		Text:  text,
		Kind:  kind,
	}), nil
}

// readFile 读取完整文件，失败时返回本包错误。
func readFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &Error{Code: CodeReadFailed, Message: fmt.Sprintf("读取文件失败: %v", err)}
	}
	return data, nil
}

// finalize 统一换行、修正非法 UTF-8，并按 2MB 上限截断标题与正文。
func finalize(result ParseResult) ParseResult {
	result.Text = truncateText(ensureUTF8(normalizeNewlines(result.Text)), maxTextSize)
	result.Title = truncateText(ensureUTF8(collapseWhitespace(normalizeNewlines(result.Title))), maxTextSize)
	return result
}

// normalizeNewlines 把 CRLF 与 CR 统一为 LF。
func normalizeNewlines(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// ensureUTF8 把非法 UTF-8 字节替换为替换符，保证输出可安全入库。
func ensureUTF8(text string) string {
	if utf8.ValidString(text) {
		return text
	}
	return strings.ToValidUTF8(text, "�")
}

// truncateText 按字节截断且不截断半个 UTF-8 字符。
func truncateText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := text[:limit]
	for len(cut) > 0 {
		r, size := utf8.DecodeLastRuneInString(cut)
		if r != utf8.RuneError || size > 1 {
			break
		}
		cut = cut[:len(cut)-1]
	}
	return cut
}

// collapseWhitespace 把连续空白折叠为单个空格并去掉首尾空白。
func collapseWhitespace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// normalizeBlockText 清理 HTML/DOCX/PPTX 的提取结果：
// 逐行折叠空白（保留制表符作为表格列分隔），去掉多余空行。
func normalizeBlockText(text string) string {
	lines := strings.Split(normalizeNewlines(text), "\n")
	cleaned := make([]string, 0, len(lines))
	blank := false
	for _, line := range lines {
		line = cleanLine(line)
		if line == "" {
			if blank || len(cleaned) == 0 {
				continue
			}
			blank = true
			cleaned = append(cleaned, "")
			continue
		}
		blank = false
		cleaned = append(cleaned, line)
	}
	for len(cleaned) > 0 && cleaned[len(cleaned)-1] == "" {
		cleaned = cleaned[:len(cleaned)-1]
	}
	return strings.Join(cleaned, "\n")
}

// cleanLine 折叠一行的空白，但保留制表符分隔的表格列。
func cleanLine(line string) string {
	cells := strings.Split(line, "\t")
	for i, cell := range cells {
		cells[i] = strings.Join(strings.Fields(cell), " ")
	}
	for len(cells) > 0 && cells[len(cells)-1] == "" {
		cells = cells[:len(cells)-1]
	}
	return strings.Join(cells, "\t")
}

// firstTextTitle 从纯文本中推断标题：Markdown 优先取第一个 ATX 标题，
// 否则取首个非空行。
func firstTextTitle(text, kind string) string {
	var fallback string
	for _, line := range strings.Split(normalizeNewlines(text), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if kind == kindMarkdown {
			if heading := atxHeading(line); heading != "" {
				return heading
			}
		}
		if fallback == "" {
			fallback = line
		}
	}
	return fallback
}

// atxHeading 提取 Markdown ATX 标题（# 标题）；不是标题时返回空字符串。
func atxHeading(line string) string {
	level := 0
	for level < len(line) && level < 6 && line[level] == '#' {
		level++
	}
	if level == 0 || level >= len(line) {
		return ""
	}
	if line[level] != ' ' && line[level] != '\t' {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(line[level:]), "#"))
}
