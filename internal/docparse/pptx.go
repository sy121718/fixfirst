package docparse

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strings"
)

// parsePPTX 解析 PPTX：按文件名排序遍历 ppt/slides/*.xml，逐页提取文本；
// 标题取 docProps/core.xml 的 dc:title，否则取第一页首行。
func parsePPTX(path string) (ParseResult, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return ParseResult{}, &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("PPTX 不是有效的 zip 文件: %v", err)}
	}
	defer reader.Close()

	title := coreTitle(&reader.Reader)
	slides := make([]*zip.File, 0, 16)
	for _, file := range reader.File {
		if isSlidePath(file.Name) {
			slides = append(slides, file)
		}
	}
	if len(slides) == 0 {
		return ParseResult{}, &Error{Code: CodeInvalidFile, Message: "压缩包内没有 ppt/slides/*.xml"}
	}
	sort.Slice(slides, func(i, j int) bool { return compareSlides(slides[i].Name, slides[j].Name) < 0 })

	var builder strings.Builder
	for _, slide := range slides {
		content, err := readZipEntry(slide, maxEntrySize)
		if err != nil {
			return ParseResult{}, err
		}
		text, err := extractPPTXText(content)
		if err != nil {
			return ParseResult{}, &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("幻灯片 %s 解析失败: %v", slide.Name, err)}
		}
		if text == "" {
			continue
		}
		if builder.Len() > 0 {
			builder.WriteString("\n")
		}
		builder.WriteString(text)
	}

	text := normalizeBlockText(builder.String())
	if title == "" {
		title = firstNonEmptyLine(text)
	}
	return finalize(ParseResult{Title: title, Text: text, Kind: kindPPTX}), nil
}

// compareSlides 按幻灯片序号排序（slide2 在 slide10 之前）；序号相同或
// 无法解析时按文件名排序，保证结果稳定。
func compareSlides(left, right string) int {
	leftNo, leftOK := slideNumber(left)
	rightNo, rightOK := slideNumber(right)
	if leftOK && rightOK && leftNo != rightNo {
		if leftNo < rightNo {
			return -1
		}
		return 1
	}
	return strings.Compare(left, right)
}

// slideNumber 从 ppt/slides/slideN.xml 中提取 N。
func slideNumber(name string) (int, bool) {
	base := strings.TrimSuffix(strings.TrimPrefix(name, "ppt/slides/slide"), ".xml")
	if base == "" {
		return 0, false
	}
	number := 0
	for _, r := range base {
		if r < '0' || r > '9' {
			return 0, false
		}
		number = number*10 + int(r-'0')
	}
	return number, true
}

// isSlidePath 判断条目是否为幻灯片正文 XML（排除备注、布局与母版）。
func isSlidePath(name string) bool {
	if !strings.HasPrefix(name, "ppt/slides/") || !strings.HasSuffix(name, ".xml") {
		return false
	}
	base := strings.TrimPrefix(name, "ppt/slides/")
	return !strings.Contains(base, "/") && strings.HasPrefix(base, "slide")
}

// extractPPTXText 提取幻灯片中的 <a:t> 文本，段落与换行按行输出。
func extractPPTXText(content []byte) (string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	var builder strings.Builder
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
			case "t":
				var value string
				if err := decoder.DecodeElement(&value, &element); err != nil {
					return "", err
				}
				builder.WriteString(value)
			case "br":
				builder.WriteByte('\n')
			}
		case xml.EndElement:
			if element.Name.Local == "p" {
				builder.WriteByte('\n')
			}
		}
	}
	return normalizeBlockText(builder.String()), nil
}
