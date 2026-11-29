package crawl

import (
	"encoding/json"
	"net/url"
	"strings"
	"unicode/utf8"
)

// IsSoft404 判定 2xx 响应是否伪装成 404：标题含 404/not found 且正文也提示未找到。
// 由 DOM 解析结果驱动，不使用正则扫描原始 HTML。
func IsSoft404(parsed *parsedPage, status int) bool {
	if status < 200 || status >= 300 || parsed == nil {
		return false
	}
	// 标题或 H1 任一带 404/not found 即视为错误页标题信号。
	title := strings.ToLower(normalizeSpace(parsed.title))
	for _, h1 := range parsed.h1s {
		title += " " + strings.ToLower(h1)
	}
	titleLike404 := strings.Contains(title, "404") || strings.Contains(title, "not found")
	if !titleLike404 {
		return false
	}
	body := strings.ToLower(parsed.textSample)
	return strings.Contains(body, "not found") || strings.Contains(body, "不存在") || strings.Contains(body, "未找到")
}

// HreflangCheck 是单页 hreflang 的自指与 x-default 检查。
type HreflangCheck struct {
	HasSelf     bool
	HasXDefault bool
	Alternates  []alternateCandidate
}

// CheckHreflang 检查 hreflang 集合是否包含自身与 x-default。
func CheckHreflang(parsed *parsedPage, pageURL, lang string) HreflangCheck {
	check := HreflangCheck{Alternates: parsed.alternateLinks}
	normalize := func(raw string) string {
		if u, err := url.Parse(raw); err == nil {
			u.Fragment = ""
			return strings.TrimRight(u.String(), "/")
		}
		return strings.TrimRight(raw, "/")
	}
	self := normalize(pageURL)
	for _, alt := range parsed.alternateLinks {
		if strings.EqualFold(alt.Lang, "x-default") {
			check.HasXDefault = true
		}
		if normalize(alt.Href) == self && (alt.Lang == "" || strings.EqualFold(alt.Lang, lang)) {
			check.HasSelf = true
		}
	}
	return check
}

// parseAlternateTags 返回页面 hreflang 标签的 (语言, 目标 URL) 集合。
func parseAlternateTags(parsed *parsedPage, pageURL string) map[string]string {
	out := map[string]string{}
	for _, alt := range parsed.alternateLinks {
		target := alt.Href
		if u, err := url.Parse(target); err == nil && !u.IsAbs() {
			if base, baseErr := url.Parse(pageURL); baseErr == nil {
				target = base.ResolveReference(u).String()
			}
		}
		out[strings.ToLower(alt.Lang)] = strings.TrimRight(target, "/")
	}
	return out
}

// VerifyHreflangReciprocal 校验两个语言版本的 hreflang 是否双向互指。
func VerifyHreflangReciprocal(a, b map[string]string) bool {
	for lang, target := range a {
		if lang == "x-default" {
			continue
		}
		if back, ok := b[lang]; !ok || back != target {
			return false
		}
	}
	for lang, target := range b {
		if lang == "x-default" {
			continue
		}
		if back, ok := a[lang]; !ok || back != target {
			return false
		}
	}
	return true
}

// CanonicalValidation 是 canonical 的高价值异常集合。
type CanonicalValidation struct {
	Missing         bool
	Multiple        bool
	Relative        bool
	PointsElsewhere bool
}

// ValidateCanonical 基于已有的 canonical 证据做缺失、多重、相对 URL 与跨域指向检查。
// finalURL 为空时不推断指向他处，由调用方传入实际落地地址。
func ValidateCanonical(evidence CanonicalEvidence, finalURL string) CanonicalValidation {
	result := CanonicalValidation{Missing: evidence.Status == "missing"}
	if evidence.Status == "duplicate" || evidence.Status == "conflicting" {
		result.Multiple = true
	}
	for _, candidate := range evidence.Candidates {
		if candidate.Source != "html-head" && candidate.Source != "http-header" {
			continue
		}
		raw := strings.TrimSpace(candidate.Raw)
		if raw == "" {
			continue
		}
		if u, err := url.Parse(raw); err == nil && !u.IsAbs() {
			result.Relative = true
		}
	}
	if result.Relative {
		result.PointsElsewhere = false
	}
	if evidence.URL != "" && (evidence.Mismatch || (finalURL != "" && !samePageURL(evidence.URL, finalURL))) {
		result.PointsElsewhere = true
	}
	return result
}

// MetadataCheck 是 title/description 的长度与存在性检查。
type MetadataCheck struct {
	TitleMissing       bool
	TitleTooLong       bool
	DescriptionMissing bool
	DescriptionTooLong bool
}

// CheckMetadata 按 Unicode 字符数检查 title（>60）与 description（>160）。
func CheckMetadata(parsed *parsedPage) MetadataCheck {
	var check MetadataCheck
	title := normalizeSpace(parsed.title)
	if !parsed.titlePresent || title == "" {
		check.TitleMissing = true
	} else if utf8.RuneCountInString(title) > 60 {
		check.TitleTooLong = true
	}
	description := strings.TrimSpace(parsed.description)
	if description == "" {
		check.DescriptionMissing = true
	} else if utf8.RuneCountInString(description) > 160 {
		check.DescriptionTooLong = true
	}
	return check
}

// JSONLDBlock 是一条 JSON-LD 脚本的校验结果。
type JSONLDBlock struct {
	Valid bool   `json:"valid"`
	Type  string `json:"type,omitempty"`
	Raw   string `json:"raw"`
}

// ExtractJSONLD 从 DOM 中抽取 type=application/ld+json 脚本并校验语法与 @type。
func ExtractJSONLD(parsed *parsedPage) []JSONLDBlock {
	out := make([]JSONLDBlock, 0, len(parsed.jsonLDBlocks))
	for _, raw := range parsed.jsonLDBlocks {
		block := JSONLDBlock{Raw: raw}
		var value map[string]any
		if err := json.Unmarshal([]byte(raw), &value); err == nil {
			if nodeType, ok := value["@type"].(string); ok && nodeType != "" {
				block.Type = nodeType
				block.Valid = true
			}
		}
		out = append(out, block)
	}
	return out
}
