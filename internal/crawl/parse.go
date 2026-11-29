package crawl

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// parsedLink 是页面中的一条超链接。
type parsedLink struct {
	// Href 是原始 href。
	Href string
	// Resolved 是解析后的绝对地址；无法解析时为空。
	Resolved string
	// Internal 表示与最终 URL 同主机。
	Internal bool
}

// parsedPage 是从 HTML 中一次性提取的页面证据。
type parsedPage struct {
	title           string
	titlePresent    bool
	description     string
	h1s             []string
	headings        []heading
	canonicalLinks  []canonicalCandidate
	alternateLinks  []alternateCandidate
	jsonLDBlocks    []string
	titleAfterHead  bool
	metaRobots      []string
	viewportPresent bool
	hasLang         bool
	links           []parsedLink
	wordCount       int
	textCharacters  int
	textSample      string
}

// heading 是页面中的一个标题元素。
type heading struct {
	Level int
	Text  string
}

// canonicalCandidate 是 HTML 中的一条 canonical 候选。
type canonicalCandidate struct {
	source string
	raw    string
}

// alternateCandidate 是一条 hreflang 声明。
type alternateCandidate struct {
	Lang string
	Href string
}

// parseHTML 解析 HTML 并提取标题、描述、标题层级、canonical、robots 与链接。
func parseHTML(document, baseURL string) *parsedPage {
	page := &parsedPage{}
	root, err := html.Parse(strings.NewReader(document))
	if err != nil {
		return page
	}

	base, baseErr := url.Parse(baseURL)
	if baseErr != nil {
		base = &url.URL{}
	}
	pageHost := strings.ToLower(base.Host)

	var textBuilder strings.Builder
	var walk func(node *html.Node, inHead bool)
	walk = func(node *html.Node, inHead bool) {
		if node.Type == html.ElementNode {
			tag := strings.ToLower(node.Data)
			switch tag {
			case "head":
				inHead = true
			case "body":
				inHead = false
			case "title":
				page.titlePresent = true
				page.title = textOf(node)
				if !inHead {
					page.titleAfterHead = true
				}
			case "meta":
				page.handleMeta(node)
			case "link":
				page.handleLink(node, inHead)
			case "script":
				if strings.EqualFold(attr(node, "type"), "application/ld+json") {
					var raw strings.Builder
					for child := node.FirstChild; child != nil; child = child.NextSibling {
						if child.Type == html.TextNode {
							raw.WriteString(child.Data)
						}
					}
					page.jsonLDBlocks = append(page.jsonLDBlocks, raw.String())
				}
				return
			case "base":
				if href := attr(node, "href"); href != "" {
					if resolved, err := base.Parse(href); err == nil {
						base = resolved
						pageHost = strings.ToLower(base.Host)
					}
				}
			case "a":
				if href := attr(node, "href"); href != "" {
					page.handleAnchor(href, base, pageHost)
				}
			case "h1", "h2", "h3", "h4", "h5", "h6":
				level := int(tag[1] - '0')
				text := normalizeSpace(textOf(node))
				if text != "" {
					page.headings = append(page.headings, heading{Level: level, Text: text})
					if level == 1 {
						page.h1s = append(page.h1s, text)
					}
				}
				textBuilder.WriteString(" " + text)
			case "style", "noscript", "template":
				return
			case "html":
				if attr(node, "lang") != "" {
					page.hasLang = true
				}
			}
		}
		if node.Type == html.TextNode && textBuilder.Len() < 2*1024*1024 {
			text := strings.TrimSpace(node.Data)
			if text != "" {
				textBuilder.WriteString(" " + text)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child, inHead)
		}
	}
	walk(root, false)

	text := strings.Join(strings.Fields(textBuilder.String()), " ")
	page.textCharacters = len([]rune(text))
	page.wordCount = countWords(text)
	if page.textCharacters > 500 {
		page.textSample = text[:500]
	} else {
		page.textSample = text
	}
	return page
}

// handleMeta 读取 description、robots 与 http-equiv 刷新。
func (p *parsedPage) handleMeta(node *html.Node) {
	name := strings.ToLower(strings.TrimSpace(attr(node, "name")))
	httpEquiv := strings.ToLower(strings.TrimSpace(attr(node, "http-equiv")))
	content := attr(node, "content")
	switch {
	case name == "description":
		if p.description == "" {
			p.description = normalizeSpace(content)
		}
	case name == "robots" || name == "googlebot":
		p.metaRobots = append(p.metaRobots, content)
	case name == "viewport":
		if strings.Contains(strings.ToLower(content), "width") {
			p.viewportPresent = true
		}
	case httpEquiv == "refresh":
		// 元刷新会改变落地页面，抓取结果以实际响应为准，这里不额外记录。
	}
}

// handleLink 收集 canonical 与 hreflang 候选；inHead 标识 link 是否位于文档 head 内。
func (p *parsedPage) handleLink(node *html.Node, inHead bool) {
	rel := strings.ToLower(attr(node, "rel"))
	isCanonical := false
	for _, token := range strings.Fields(rel) {
		if token == "canonical" {
			isCanonical = true
		}
	}
	if !isCanonical {
		p.collectAlternates(node)
		return
	}
	raw := strings.TrimSpace(attr(node, "href"))
	source := "html-head"
	if !inHead {
		source = "html-body"
	}
	p.canonicalLinks = append(p.canonicalLinks, canonicalCandidate{source: source, raw: raw})
}

// collectAlternates 收集 link[rel=alternate][hreflang] 声明。
func (p *parsedPage) collectAlternates(node *html.Node) {
	rel := strings.ToLower(attr(node, "rel"))
	isAlternate := false
	for _, token := range strings.Fields(rel) {
		if token == "alternate" {
			isAlternate = true
		}
	}
	if !isAlternate {
		return
	}
	lang := strings.ToLower(strings.TrimSpace(attr(node, "hreflang")))
	if lang == "" {
		return
	}
	p.alternateLinks = append(p.alternateLinks, alternateCandidate{Lang: lang, Href: strings.TrimSpace(attr(node, "href"))})
}

// handleAnchor 记录页面链接，并按主机划分内链与外链。
func (p *parsedPage) handleAnchor(href string, base *url.URL, pageHost string) {
	resolved, err := base.Parse(strings.TrimSpace(href))
	if err != nil || (resolved.Scheme != "http" && resolved.Scheme != "https") {
		return
	}
	resolved.Fragment = ""
	p.links = append(p.links, parsedLink{
		Href:     href,
		Resolved: resolved.String(),
		Internal: strings.ToLower(resolved.Host) == pageHost,
	})
}

// attr 返回元素的属性值。
func attr(node *html.Node, name string) string {
	for _, a := range node.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

// textOf 返回元素内全部文本。
func textOf(node *html.Node) string {
	var builder strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			builder.WriteString(n.Data)
		}
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			if tag == "script" || tag == "style" {
				return
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return strings.TrimSpace(builder.String())
}

// normalizeSpace 合并空白并去首尾空格。
func normalizeSpace(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// countWords 统计中英混合文本的词数：连续字母数字串按一个词计，单个 CJK 字符按一个词计。
func countWords(text string) int {
	count := 0
	inWord := false
	for _, r := range text {
		switch {
		case r >= 0x2E80 && r <= 0x9FFF: // CJK 统一表意文字等
			count++
			inWord = false
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '\'' || r == '-':
			if !inWord {
				count++
				inWord = true
			}
		default:
			inWord = false
		}
	}
	return count
}
