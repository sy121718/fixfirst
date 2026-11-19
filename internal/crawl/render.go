package crawl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// RenderRequest 是渲染器的输入。
type RenderRequest struct {
	// URL 是待渲染的页面地址。
	URL string
}

// RenderOutput 是渲染器的输出。
type RenderOutput struct {
	// HTML 是执行 JavaScript 后的 DOM 序列化结果。
	HTML string
	// FinalURL 是浏览器实际落地的地址；为空时沿用请求 URL。
	FinalURL string
}

// Renderer 是 JS 渲染接口。产品运行链只依赖该接口：
// 默认实现不内嵌浏览器，未注入时返回 dependency_missing。
type Renderer interface {
	// RenderPage 渲染单个页面并返回完整 DOM。
	RenderPage(ctx context.Context, req RenderRequest) (RenderOutput, error)
}

var (
	rendererMu      sync.RWMutex
	browserRenderer Renderer
)

// SetBrowserRenderer 注入或清除 JS 渲染器；传 nil 表示恢复为“无浏览器”状态。
// 供本地 Chromium/CDP 适配器与测试替身使用。
func SetBrowserRenderer(renderer Renderer) {
	rendererMu.Lock()
	defer rendererMu.Unlock()
	browserRenderer = renderer
}

func currentRenderer() Renderer {
	rendererMu.RLock()
	defer rendererMu.RUnlock()
	return browserRenderer
}

// DocumentSnapshot 是文档的轻量指纹，用于比较渲染前后差异。
type DocumentSnapshot struct {
	// Title 是文档标题。
	Title string `json:"title"`
	// MetaDescription 是描述。
	MetaDescription string `json:"metaDescription,omitempty"`
	// CanonicalStatus 是 canonical 判定状态。
	CanonicalStatus string `json:"canonicalStatus"`
	// CanonicalURL 是选中的 canonical 地址。
	CanonicalURL string `json:"canonicalUrl,omitempty"`
	// Headings 是标题层级列表，按级别与文本逐项比较。
	Headings []HeadingSnapshot `json:"headings,omitempty"`
	// LinkCount 是有效链接总数。
	LinkCount int `json:"linkCount"`
	// InternalLinks 是同主机链接数。
	InternalLinks int `json:"internalLinks"`
	// ExternalLinks 是跨主机链接数。
	ExternalLinks int `json:"externalLinks"`
	// LinksFingerprint 是排序后链接地址集合的稳定哈希。
	LinksFingerprint string `json:"linksFingerprint,omitempty"`
	// Content 是正文文本统计。
	Content ContentFingerprint `json:"content"`
}

// HeadingSnapshot 是快照中的一条标题。
type HeadingSnapshot struct {
	// Level 是标题级别 1-6。
	Level int `json:"level"`
	// Text 是规范化后的标题文本。
	Text string `json:"text"`
}

// ContentFingerprint 是正文文本的可比较摘要。
type ContentFingerprint struct {
	// Characters 是正文字符数。
	Characters int `json:"characters"`
	// WordCount 是正文词数。
	WordCount int `json:"wordCount"`
	// Fingerprint 是标题与正文统计的稳定哈希，用于快速判断内容是否变化。
	Fingerprint string `json:"fingerprint"`
}

// RenderDiff 保存原始 HTML 与渲染后 DOM 的差异证据。
type RenderDiff struct {
	// Raw 是原始 HTML 的快照。
	Raw DocumentSnapshot `json:"raw"`
	// Rendered 是渲染后 DOM 的快照。
	Rendered DocumentSnapshot `json:"rendered"`
	// Changed 是发生变化的字段名列表。
	Changed []string `json:"changed"`
}

// snapshotDocument 从 HTML 生成文档快照。
func snapshotDocument(document, finalURL string) DocumentSnapshot {
	parsed := parseHTML(document, finalURL)
	canonical := parseCanonical(parsed, nil, finalURL)
	snapshot := DocumentSnapshot{
		Title:           normalizeSpace(parsed.title),
		MetaDescription: normalizeSpace(parsed.description),
		CanonicalStatus: canonical.Status,
		CanonicalURL:    canonical.URL,
		Content: ContentFingerprint{
			Characters:  parsed.textCharacters,
			WordCount:   parsed.wordCount,
			Fingerprint: crawlFingerprint(parsed),
		},
	}
	for _, item := range parsed.headings {
		snapshot.Headings = append(snapshot.Headings, HeadingSnapshot{Level: item.Level, Text: item.Text})
	}
	urls := make([]string, 0, len(parsed.links))
	for _, link := range parsed.links {
		urls = append(urls, link.Resolved)
		snapshot.LinkCount++
		if link.Internal {
			snapshot.InternalLinks++
		} else {
			snapshot.ExternalLinks++
		}
	}
	sort.Strings(urls)
	sum := sha256.Sum256([]byte(strings.Join(urls, "\n")))
	snapshot.LinksFingerprint = hex.EncodeToString(sum[:8])
	return snapshot
}

// diffSnapshots 比较两个快照，返回变化的字段名。
func diffSnapshots(raw, rendered DocumentSnapshot) []string {
	changed := make([]string, 0, 8)
	if raw.Title != rendered.Title {
		changed = append(changed, "title")
	}
	if raw.MetaDescription != rendered.MetaDescription {
		changed = append(changed, "metaDescription")
	}
	if raw.CanonicalStatus != rendered.CanonicalStatus || raw.CanonicalURL != rendered.CanonicalURL {
		changed = append(changed, "canonical")
	}
	if len(raw.Headings) != len(rendered.Headings) {
		changed = append(changed, "headings")
	} else {
		for index := range raw.Headings {
			if raw.Headings[index] != rendered.Headings[index] {
				changed = append(changed, "headings")
				break
			}
		}
	}
	if raw.LinkCount != rendered.LinkCount || raw.InternalLinks != rendered.InternalLinks ||
		raw.ExternalLinks != rendered.ExternalLinks || raw.LinksFingerprint != rendered.LinksFingerprint {
		changed = append(changed, "links")
	}
	if raw.Content.WordCount != rendered.Content.WordCount || raw.Content.Fingerprint != rendered.Content.Fingerprint {
		changed = append(changed, "content")
	}
	return changed
}

// Render 抓取原始 HTML 并通过注入的渲染器获取渲染后 DOM，返回两者差异。
// 未注入渲染器时返回 dependency_missing，绝不伪造渲染结果。
func Render(ctx context.Context, rawURL string) (PageEvidence, error) {
	engine := newEngine(CrawlOptions{})
	evidence, _, err := engine.fetch(ctx, rawURL, false)
	if err != nil {
		return evidence, err
	}
	if evidence.ErrorCode != "" {
		return evidence, &Error{
			Code:    evidence.ErrorCode,
			Message: evidence.ErrorMessage,
		}
	}
	if evidence.HTTPStatus == 0 {
		return evidence, &Error{Code: CodeConnectionError, Message: "页面未返回响应"}
	}

	renderer := currentRenderer()
	if renderer == nil {
		return evidence, &Error{
			Code:    CodeDependencyMissing,
			Message: "未配置 JS 渲染器（Chromium/CDP）；仅可进行 HTTP 抓取分析",
		}
	}

	output, renderErr := renderer.RenderPage(ctx, RenderRequest{URL: evidence.RequestedURL})
	if renderErr != nil {
		if ctx.Err() != nil {
			return evidence, ctx.Err()
		}
		return evidence, &Error{Code: CodeRenderFailed, Message: fmt.Sprintf("JS 渲染失败: %v", renderErr)}
	}
	finalURL := output.FinalURL
	if finalURL == "" {
		finalURL = evidence.FinalURL
	}

	raw := snapshotDocument(evidence.html, evidence.FinalURL)
	rendered := snapshotDocument(output.HTML, finalURL)
	evidence.Render = &RenderDiff{
		Raw:      raw,
		Rendered: rendered,
		Changed:  diffSnapshots(raw, rendered),
	}
	// 渲染后的文档也进入常规解析，使 canonical、规则与标题证据与 DOM 一致。
	renderedEvidence := evidence
	renderedEvidence.html = output.HTML
	renderedEvidence.FinalURL = finalURL
	engine.analyze(&renderedEvidence)
	evidence.Title = renderedEvidence.Title
	evidence.MetaDescription = renderedEvidence.MetaDescription
	evidence.Canonical = renderedEvidence.Canonical
	evidence.Rules = renderedEvidence.Rules
	return evidence, nil
}
