package crawl

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// crawlMetaSignals 是从 meta robots 与 X-Robots-Tag 合并出的索引与生成式 AI 摘录控制信号。
type crawlMetaSignals struct {
	// Noindex 表示页面要求不索引。
	Noindex bool
	// Nofollow 表示页面要求不跟踪链接。
	Nofollow bool
	// Nosnippet 表示禁止摘录并阻止正文作为 Google AI Overviews / AI Mode 直接输入。
	Nosnippet bool
	// MaxSnippet 记录 max-snippet:<n> 指令（如 "0" 或 "160"）。
	MaxSnippet string
}

// evaluateMetaRobots 合并 meta[name=robots/googlebot] 与 X-Robots-Tag 的指令。
func evaluateMetaRobots(headers map[string]string, parsed *parsedPage) crawlMetaSignals {
	var signals crawlMetaSignals
	apply := func(raw string) {
		for _, token := range splitDirectives(raw) {
			switch {
			case token == "noindex" || token == "none":
				signals.Noindex = true
			case token == "nofollow":
				signals.Nofollow = true
			case token == "nosnippet":
				signals.Nosnippet = true
			case strings.HasPrefix(token, "max-snippet:"):
				signals.MaxSnippet = strings.TrimPrefix(token, "max-snippet:")
			}
		}
	}
	for _, value := range parsed.metaRobots {
		apply(value)
	}
	for key, value := range headers {
		if key != "x-robots-tag" && key != "X-Robots-Tag" {
			continue
		}
		apply(value)
	}
	return signals
}

// splitDirectives 按逗号与空白拆分指令并转小写。
func splitDirectives(value string) []string {
	var tokens []string
	for _, field := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	}) {
		token := strings.ToLower(strings.TrimSpace(field))
		if token != "" {
			tokens = append(tokens, token)
		}
	}
	return tokens
}

// parseCanonical 从 HTML canonical 候选与 Link 响应头中选择有效 canonical。
// 只接受 head 中的 canonical 与 Link 头；body 中的声明记录为 outside-head-only。
func parseCanonical(parsed *parsedPage, headers map[string]string, baseURL string) CanonicalEvidence {
	evidence := CanonicalEvidence{Status: "missing"}
	base, baseErr := url.Parse(baseURL)
	if baseErr != nil {
		base = &url.URL{}
	}

	var valid []string
	bodyOnly := false

	for _, candidate := range parsed.canonicalLinks {
		resolved, ok := resolveCanonical(candidate.raw, base)
		evidence.Candidates = append(evidence.Candidates, CanonicalCandidate{
			Source:   candidate.source,
			Raw:      candidate.raw,
			Resolved: resolved,
		})
		if !ok {
			if len(evidence.Candidates) > 0 {
				evidence.Candidates[len(evidence.Candidates)-1].IgnoredReason = "invalid-url"
			}
			continue
		}
		if candidate.source == "html-body" {
			bodyOnly = true
			evidence.Candidates[len(evidence.Candidates)-1].IgnoredReason = "outside-head"
			continue
		}
		valid = append(valid, resolved)
	}

	if headers != nil {
		if link := headerValue(headers, "link"); link != "" {
			for _, raw := range crawlHeaderCanonicals(link) {
				resolved, ok := resolveCanonical(raw, base)
				candidate := CanonicalCandidate{Source: "http-header", Raw: raw, Resolved: resolved}
				if !ok {
					candidate.IgnoredReason = "invalid-url"
				}
				evidence.Candidates = append(evidence.Candidates, candidate)
				if ok {
					valid = append(valid, resolved)
				}
			}
		}
	}

	distinct := make(map[string]bool)
	for _, item := range valid {
		distinct[item] = true
	}
	switch {
	case len(distinct) > 1:
		evidence.Status = "conflicting"
	case len(distinct) == 1:
		evidence.Status = "single"
		if len(valid) > 1 {
			evidence.Status = "duplicate"
		}
		evidence.URL = valid[0]
	case bodyOnly:
		evidence.Status = "outside-head-only"
	case len(evidence.Candidates) > 0:
		evidence.Status = "invalid"
	}
	return evidence
}

// resolveCanonical 解析 canonical 原值，只接受无片段的有效 http(s) 地址。
func resolveCanonical(raw string, base *url.URL) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	resolved, err := base.Parse(raw)
	if err != nil || (resolved.Scheme != "http" && resolved.Scheme != "https") || resolved.Host == "" {
		return "", false
	}
	if resolved.Fragment != "" {
		return resolved.String(), false
	}
	return resolved.String(), true
}

// headerValue 按不区分大小写读取响应头。
func headerValue(headers map[string]string, name string) string {
	lower := strings.ToLower(name)
	for key, value := range headers {
		if strings.ToLower(key) == lower {
			return value
		}
	}
	return ""
}

// crawlHeaderCanonicals 从 Link 头中提取 rel=canonical 的目标地址。
func crawlHeaderCanonicals(header string) []string {
	var targets []string
	depth := 0
	start := 0
	var segments []string
	for index := 0; index < len(header); index++ {
		switch header[index] {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				segments = append(segments, header[start:index])
				start = index + 1
			}
		}
	}
	segments = append(segments, header[start:])

	for _, segment := range segments {
		open := strings.IndexByte(segment, '<')
		close := strings.IndexByte(segment, '>')
		if open < 0 || close < open {
			continue
		}
		target := strings.TrimSpace(segment[open+1 : close])
		params := strings.ToLower(segment[close+1:])
		if !linkRelIsCanonical(params) {
			continue
		}
		targets = append(targets, target)
	}
	return targets
}

// linkRelIsCanonical 判断 Link 参数部分是否声明 rel=canonical。
func linkRelIsCanonical(params string) bool {
	for _, part := range strings.Split(params, ";") {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(strings.ToLower(key)) != "rel" {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		for _, token := range strings.Fields(strings.ToLower(value)) {
			if token == "canonical" {
				return true
			}
		}
	}
	return false
}

// crawlFingerprint 生成标题与正文统计的稳定哈希，用于渲染差异比较。
func crawlFingerprint(parsed *parsedPage) string {
	var builder strings.Builder
	for _, heading := range parsed.headings {
		builder.WriteString(heading.Text)
		builder.WriteByte('\n')
	}
	builder.WriteString(fmt.Sprintf("%d:%d", parsed.textCharacters, parsed.wordCount))
	sum := sha256.Sum256([]byte(builder.String()))
	return hex.EncodeToString(sum[:8])
}

// ruleInput 是规则评估所需的页面证据。
type ruleInput struct {
	status    int
	headers   map[string]string
	parsed    *parsedPage
	canonical CanonicalEvidence
	signals   crawlMetaSignals
	chain     []RedirectHop
	duration  time.Duration
	requested string
	finalURL  string
}

// rule 描述一条规则元数据。
type rule struct {
	id       string
	category string
	severity string
	title    string
}

// 规则集合仅保留技术审计核心项；阈值与上游 rules.ts 的默认严重度一致。
var (
	ruleMissingTitle      = rule{"missing_title", "metadata", "high", "Title missing"}
	ruleEmptyTitle        = rule{"empty_title", "metadata", "high", "Title empty"}
	ruleTitleLong         = rule{"title_long", "metadata", "low", "Title longer than 60 characters"}
	ruleTitleShort        = rule{"title_short", "metadata", "low", "Title shorter than 30 characters"}
	ruleMetaLong          = rule{"meta_description_long", "metadata", "low", "Meta description longer than 160 characters"}
	ruleMetaShort         = rule{"meta_description_short", "metadata", "low", "Meta description shorter than 110 characters"}
	ruleThinContent       = rule{"thin_content", "content", "low", "Thin content under 200 words"}
	ruleH1Missing         = rule{"h1_missing", "headings", "low", "Missing H1"}
	ruleH1Multiple        = rule{"h1_multiple", "headings", "low", "Multiple H1 headings"}
	ruleMetaMissing       = rule{"missing_meta_description", "metadata", "medium", "Meta description missing"}
	ruleMetaEmpty         = rule{"empty_meta_description", "metadata", "medium", "Meta description empty"}
	ruleCanonicalMissing  = rule{"canonical_missing", "canonical", "low", "Canonical missing"}
	ruleCanonicalConflict = rule{"canonical_conflict", "canonical", "high", "Canonical declarations conflict"}
	ruleCanonicalMultiple = rule{"canonical_multiple", "canonical", "low", "Canonical declared more than once"}
	ruleCanonicalOutside  = rule{"canonical_outside_head", "canonical", "medium", "Canonical outside document head"}
	ruleCanonicalInvalid  = rule{"canonical_invalid", "canonical", "high", "Canonical URL invalid"}
	ruleCanonicalMismatch = rule{"canonical_mismatch", "canonical", "medium", "Canonical differs from final URL"}
	ruleRedirectedURL     = rule{"redirected_url", "response", "low", "URL redirects elsewhere"}
	ruleRedirectChain     = rule{"redirect_chain", "response", "low", "Redirect chain"}
	ruleClientError       = rule{"client_error", "response", "high", "Client error response"}
	ruleServerError       = rule{"server_error", "response", "high", "Server error response"}
	ruleSoft404           = rule{"soft_404", "response", "high", "Soft 404"}
	ruleSlowResponse      = rule{"slow_response", "performance", "low", "Slow response"}
	ruleNoIndex           = rule{"noindex", "indexability", "high", "Page is noindex"}
	ruleNoFollow          = rule{"nofollow", "indexability", "medium", "Page is nofollow"}
	ruleAISnippetRestrict = rule{"ai_snippet_restricted", "indexability", "low", "Snippet / Generative AI grounding restricted"}
	ruleViewportMissing   = rule{"viewport_missing", "mobile", "low", "Viewport meta missing"}
	ruleLangMissing       = rule{"lang_missing", "international", "low", "HTML lang attribute missing"}
)

const (
	crawlSlowResponse = 2000 * time.Millisecond
	crawlLargeHTML    = 2 * 1024 * 1024
)

// evaluateRules 对页面状态码、标题、canonical、robots 与响应行为逐项评估，
// 每条命中都附带具体证据，避免只给出布尔通过/失败。
func evaluateRules(in ruleInput) []RuleFinding {
	var findings []RuleFinding
	add := func(r rule, detail string) {
		findings = append(findings, RuleFinding{
			ID:       r.id,
			Category: r.category,
			Severity: r.severity,
			Title:    r.title,
			Detail:   detail,
		})
	}

	switch {
	case in.status >= 200 && in.status < 300:
		if in.parsed != nil {
			title := normalizeSpace(in.parsed.title)
			if title == "" {
				if in.parsed.titlePresent {
					add(ruleEmptyTitle, "<title> 元素存在但内容为空")
				} else {
					add(ruleMissingTitle, "未找到 <title> 元素")
				}
			} else if length := utf8.RuneCountInString(title); length > 60 {
				add(ruleTitleLong, fmt.Sprintf("title 长度 %d 字符，超过 60", length))
			} else if length < 30 {
				add(ruleTitleShort, fmt.Sprintf("title 长度 %d 字符，少于 30", length))
			}
			if len(in.parsed.h1s) == 0 {
				add(ruleH1Missing, "页面有 0 个 H1")
			} else if len(in.parsed.h1s) > 1 {
				add(ruleH1Multiple, fmt.Sprintf("页面有 %d 个 H1", len(in.parsed.h1s)))
			}
			if in.parsed.description == "" {
				add(ruleMetaMissing, "未声明 meta description")
			} else if length := utf8.RuneCountInString(strings.TrimSpace(in.parsed.description)); length > 160 {
				add(ruleMetaLong, fmt.Sprintf("meta description 长度 %d 字符，超过 160", length))
			} else if length < 110 {
				add(ruleMetaShort, fmt.Sprintf("meta description 长度 %d 字符，少于 110", length))
			}
			if in.parsed.wordCount < 200 {
				add(ruleThinContent, fmt.Sprintf("正文约 %d 个词，少于 200", in.parsed.wordCount))
			}
			if !in.parsed.viewportPresent {
				add(ruleViewportMissing, "meta viewport 缺失或未设置 width")
			}
			if !in.parsed.hasLang {
				add(ruleLangMissing, "<html> 缺少 lang 属性")
			}
		}
		canonicalRule(in, add)
		if in.signals.Noindex {
			add(ruleNoIndex, "meta robots 或 X-Robots-Tag 声明 noindex")
		}
		if in.signals.Nofollow {
			add(ruleNoFollow, "meta robots 或 X-Robots-Tag 声明 nofollow")
		}
		var snippetParts []string
		if in.signals.Nosnippet {
			snippetParts = append(snippetParts, "nosnippet")
		}
		if in.signals.MaxSnippet == "0" {
			snippetParts = append(snippetParts, "max-snippet:0")
		}
		if in.parsed != nil && in.parsed.dataNosnippetCount > 0 {
			snippetParts = append(snippetParts, fmt.Sprintf("data-nosnippet (%d 处元素)", in.parsed.dataNosnippetCount))
		}
		if len(snippetParts) > 0 {
			add(ruleAISnippetRestrict, "存在摘录与 Google 生成式 AI 输入限制："+strings.Join(snippetParts, "、")+"（不影响核心索引，但限制对应内容进入 AI Overviews/AI Mode）")
		}
		// 软 404：2xx 但正文提示“未找到”，且标题像错误页。
		if in.parsed != nil {
			lowerTitle := strings.ToLower(normalizeSpace(in.parsed.title))
			if (strings.Contains(lowerTitle, "404") || strings.Contains(lowerTitle, "not found")) &&
				strings.Contains(strings.ToLower(in.parsed.textSample), "page not found") {
				add(ruleSoft404, "状态码 2xx 但标题与正文像 404 页面: "+in.parsed.title)
			}
		}
	case in.status >= 400 && in.status < 500:
		add(ruleClientError, fmt.Sprintf("最终响应 HTTP %d", in.status))
	case in.status >= 500:
		add(ruleServerError, fmt.Sprintf("最终响应 HTTP %d", in.status))
	}

	if len(in.chain) > 0 {
		add(ruleRedirectChain, fmt.Sprintf("经过 %d 次重定向，最终地址 %s", len(in.chain), in.finalURL))
		if !samePageURL(in.requested, in.finalURL) {
			add(ruleRedirectedURL, fmt.Sprintf("%s 重定向到 %s", in.requested, in.finalURL))
		}
	}
	if in.duration > crawlSlowResponse {
		add(ruleSlowResponse, fmt.Sprintf("页面抓取耗时 %dms，超过 %dms", in.duration.Milliseconds(), crawlSlowResponse.Milliseconds()))
	}
	return findings
}

// canonicalRule 依据 canonical 证据生成对应规则。
func canonicalRule(in ruleInput, add func(rule, string)) {
	switch in.canonical.Status {
	case "conflicting":
		targets := make([]string, 0, len(in.canonical.Candidates))
		for _, candidate := range in.canonical.Candidates {
			if candidate.Resolved != "" && candidate.IgnoredReason == "" {
				targets = append(targets, candidate.Resolved)
			}
		}
		add(ruleCanonicalConflict, "canonical 指向多个不同目标: "+strings.Join(targets, ", "))
	case "duplicate":
		add(ruleCanonicalMultiple, fmt.Sprintf("canonical 被声明 %d 次，均指向 %s", len(in.canonical.Candidates), in.canonical.URL))
	case "outside-head-only":
		add(ruleCanonicalOutside, "canonical 仅出现在 head 之外，Google 不采用")
	case "invalid":
		add(ruleCanonicalInvalid, "canonical 无法解析为有效的 http(s) 地址")
	case "missing":
		add(ruleCanonicalMissing, "未声明 canonical")
	case "single":
		if in.canonical.Mismatch {
			add(ruleCanonicalMismatch, fmt.Sprintf("canonical %s 与最终 URL %s 不一致", in.canonical.URL, in.finalURL))
		}
	}
}
