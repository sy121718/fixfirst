package docparse

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

// maxEntrySize 是压缩包内单个条目解压后的读取上限（64MB），防止 zip bomb。
const maxEntrySize int64 = 64 << 20

// parseDOCX 解析 DOCX：从 word/document.xml 提取段落与表格文本，
// 标题优先取 docProps/core.xml 的 dc:title，否则取首段。
func parseDOCX(path string) (ParseResult, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return ParseResult{}, &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("DOCX 不是有效的 zip 文件: %v", err)}
	}
	defer reader.Close()

	title := coreTitle(&reader.Reader)
	document, err := findZipEntry(&reader.Reader, "word/document.xml")
	if err != nil {
		return ParseResult{}, err
	}
	content, err := readZipEntry(document, maxEntrySize)
	if err != nil {
		return ParseResult{}, err
	}
	text, err := extractDOCXText(content)
	if err != nil {
		return ParseResult{}, &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("DOCX 正文解析失败: %v", err)}
	}

	if title == "" {
		title = firstNonEmptyLine(text)
	}
	return finalize(ParseResult{Title: title, Text: text, Kind: kindDOCX}), nil
}

// extractDOCXText 遍历 WordprocessingML，收集段落与表格文本：
// 段落之间换行，表格单元格以制表符分隔、行之间换行。
func extractDOCXText(content []byte) (string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	var builder strings.Builder
	tableDepth := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "tbl":
				tableDepth++
				builder.WriteString("\n")
			case "tr":
				if tableDepth > 0 {
					builder.WriteString("\n")
				}
			case "t":
				var value string
				if err := decoder.DecodeElement(&value, &element); err != nil {
					return "", err
				}
				builder.WriteString(value)
			case "tab":
				builder.WriteByte('\t')
			case "br", "cr":
				builder.WriteByte('\n')
			}
		case xml.EndElement:
			switch element.Name.Local {
			case "p":
				if tableDepth == 0 {
					builder.WriteString("\n")
				}
			case "tc":
				if tableDepth > 0 {
					builder.WriteByte('\t')
				}
			case "tr":
				if tableDepth > 0 {
					builder.WriteString("\n")
				}
			case "tbl":
				if tableDepth > 0 {
					tableDepth--
				}
				builder.WriteString("\n")
			}
		}
	}
	return normalizeBlockText(builder.String()), nil
}

// findZipEntry 按名称查找 zip 条目，找不到时返回 invalid_file。
func findZipEntry(reader *zip.Reader, name string) (*zip.File, error) {
	for _, file := range reader.File {
		if file.Name == name {
			return file, nil
		}
	}
	return nil, &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("压缩包缺少 %s", name)}
}

// readZipEntry 读取 zip 条目内容，超过上限时返回 file_too_large。
func readZipEntry(file *zip.File, limit int64) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("读取 %s 失败: %v", file.Name, err)}
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("解压 %s 失败: %v", file.Name, err)}
	}
	if int64(len(data)) > limit {
		return nil, &Error{Code: CodeFileTooLarge, Message: fmt.Sprintf("%s 解压后超过 %d 字节限制", file.Name, limit)}
	}
	return data, nil
}

// coreTitle 从 docProps/core.xml 读取 dc:title；缺失或损坏时返回空字符串。
func coreTitle(reader *zip.Reader) string {
	file, err := findZipEntry(reader, "docProps/core.xml")
	if err != nil {
		return ""
	}
	content, err := readZipEntry(file, maxEntrySize)
	if err != nil {
		return ""
	}
	decoder := xml.NewDecoder(bytes.NewReader(content))
	for {
		token, err := decoder.Token()
		if err != nil {
			return ""
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local != "title" {
			continue
		}
		var value string
		if err := decoder.DecodeElement(&value, &start); err != nil {
			return ""
		}
		return strings.TrimSpace(value)
	}
}

// firstNonEmptyLine 返回文本中第一个非空行，用于推断标题。
func firstNonEmptyLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}
