package docparse

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// blockTags 是需要在前后换行的块级元素。
var blockTags = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true,
	"dd": true, "div": true, "dl": true, "dt": true, "fieldset": true,
	"figcaption": true, "figure": true, "footer": true, "form": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"header": true, "hr": true, "li": true, "main": true, "nav": true,
	"ol": true, "p": true, "pre": true, "section": true, "table": true,
	"tbody": true, "td": true, "tfoot": true, "th": true, "thead": true,
	"tr": true, "ul": true,
}

// skipTags 是正文提取时需要跳过的元素；head 不在此列，以便读取其 <title>。
var skipTags = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true,
	"title": true, "meta": true, "link": true,
	"svg": true, "canvas": true, "iframe": true,
}

// parseHTMLFile 解析 HTML：<title> 作为标题，<body> 文本作为正文，
// 跳过 script/style 等非正文元素。
func parseHTMLFile(path string) (ParseResult, error) {
	file, err := os.Open(path)
	if err != nil {
		return ParseResult{}, &Error{Code: CodeReadFailed, Message: fmt.Sprintf("打开文件失败: %v", err)}
	}
	defer file.Close()

	root, err := html.Parse(io.LimitReader(file, maxFileSize))
	if err != nil {
		return ParseResult{}, &Error{Code: CodeInvalidFile, Message: fmt.Sprintf("HTML 解析失败: %v", err)}
	}

	var title, text strings.Builder
	var walk func(node *html.Node, inBody bool)
	walk = func(node *html.Node, inBody bool) {
		if node.Type == html.ElementNode {
			tag := strings.ToLower(node.Data)
			if tag == "title" {
				title.WriteString(textContent(node))
				return
			}
			if skipTags[tag] {
				return
			}
			if tag == "body" {
				inBody = true
			}
			if inBody && blockTags[tag] {
				text.WriteString("\n")
			}
		}
		if inBody && node.Type == html.TextNode {
			text.WriteString(collapseInlineWhitespace(node.Data))
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child, inBody)
		}
		if node.Type == html.ElementNode && inBody && blockTags[strings.ToLower(node.Data)] {
			text.WriteString("\n")
		}
	}
	walk(root, false)

	return finalize(ParseResult{
		Title: strings.TrimSpace(title.String()),
		Text:  normalizeBlockText(text.String()),
		Kind:  kindHTML,
	}), nil
}

// collapseInlineWhitespace 把文本节点内的连续空白折叠为单个空格，
// 保留首尾各一个空格，避免相邻行内元素粘连。
func collapseInlineWhitespace(text string) string {
	var builder strings.Builder
	space := false
	for _, r := range text {
		if unicode.IsSpace(r) {
			if !space {
				builder.WriteByte(' ')
				space = true
			}
			continue
		}
		builder.WriteRune(r)
		space = false
	}
	return builder.String()
}

// textContent 提取节点内的全部文本，用于 <title>。
func textContent(node *html.Node) string {
	var builder strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			builder.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return normalizeBlockText(builder.String())
}
