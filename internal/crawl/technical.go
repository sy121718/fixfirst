package crawl

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

// soft404ShortBodyWords 是"正文极短"的词数上限：低于它的页面才允许用弱信号判定软 404。
const soft404ShortBodyWords = 80

// 软 404 判定短语表。全部命中面来自 DOM 解析结果（标题、H1、正文样本），
// 不使用正则扫描原始 HTML。
var (
	// soft404StrongHeadPhrases 是只会出现在错误页上的标题/H1 短语。
	soft404StrongHeadPhrases = []string{
		"page not found", "404 not found", "404 page not found", "404 error page",
		"page could not be found", "this page could not be found",
		"the page you are looking for could not be found",
		"page does not exist", "page doesn't exist", "page has been removed",
		"页面不存在", "该页面不存在", "此页面不存在", "找不到该页面", "找不到页面",
		"页面未找到", "页面已被删除", "页面走丢了",
	}
	// soft404WeakHeadPhrases 是可能合法出现在技术文章标题里的弱信号。
	soft404WeakHeadPhrases = []string{"404", "not found", "不存在", "找不到", "未找到"}
	// soft404NoContentPhrases 是正文中明确表示"没有内容"的提示。
	soft404NoContentPhrases = []string{
		"0 results", "no results found", "no results", "product not found",
		"no products found", "nothing found", "this page could not be found",
		"该页面不存在", "此页面不存在", "该商品不存在", "商品不存在", "商品已下架",
		"商品已删除", "内容不存在", "内容已被删除",
	}
)

// IsSoft404 判定 2xx 响应是否伪装成 404。
// 判定完全由 DOM 解析结果驱动，分三档：
//  1. 标题/H1 命中错误页专用短语，且正文出现未找到提示或正文极短；
//  2. 标题/H1 只有弱信号（如标题里出现 404），必须同时满足正文极短 + 明确无内容提示，
//     从而避免把"HTTP 404 错误如何排查"这类正常技术文章判成软 404；
//  3. 标题无任何信号，仅当正文极短且命中明确无内容提示（如"商品已下架"）时成立。
func IsSoft404(parsed *parsedPage, status int) bool {
	if status < 200 || status >= 300 || parsed == nil {
		return false
	}
	head := strings.ToLower(normalizeSpace(parsed.title))
	for _, h1 := range parsed.h1s {
		head += " " + strings.ToLower(normalizeSpace(h1))
	}
	body := strings.ToLower(parsed.textSample)
	shortBody := parsed.wordCount < soft404ShortBodyWords
	noContent := containsAnyPhrase(body, soft404NoContentPhrases)

	if containsAnyPhrase(head, soft404StrongHeadPhrases) {
		return shortBody || noContent || containsAnyPhrase(body, soft404WeakHeadPhrases)
	}
	// 弱标题信号（例如"HTTP 404 错误如何排查"这类技术文章）或标题完全无信号时，
	// 必须同时满足正文极短与明确无内容提示，否则一律不判软 404。
	return shortBody && noContent
}

// containsAnyPhrase 判断文本是否包含短语表中的任一条（调用方负责大小写归一）。
func containsAnyPhrase(text string, phrases []string) bool {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

// HreflangCheck 是单页 hreflang 的自指、x-default 与语言码合法性检查。
type HreflangCheck struct {
	HasSelf     bool
	HasXDefault bool
	Alternates  []alternateCandidate
	// InvalidLangs 是不符合 BCP 47 的语言码（去重、按出现顺序）。
	InvalidLangs []string
}

// CheckHreflang 检查 hreflang 集合是否包含自身、x-default，以及语言码是否合法。
func CheckHreflang(parsed *parsedPage, pageURL, lang string) HreflangCheck {
	check := HreflangCheck{}
	if parsed == nil {
		return check
	}
	check.Alternates = parsed.alternateLinks
	self := normalizeHreflangURL(pageURL)
	base, baseErr := url.Parse(pageURL)
	for _, alt := range parsed.alternateLinks {
		if strings.EqualFold(alt.Lang, "x-default") {
			check.HasXDefault = true
		}
		href := alt.Href
		// Link 响应头允许相对地址，比较前先按页面地址解析。
		if baseErr == nil && base != nil && !strings.HasPrefix(strings.TrimSpace(href), "http") {
			if resolved, err := base.Parse(strings.TrimSpace(href)); err == nil {
				href = resolved.String()
			}
		}
		// 自指判定：lang 为空表示调用方未指定页面语言，此时任何指向页面自身的
		// alternate 都算自指，否则带显式语言码的自指声明会被漏判成 SPM-26。
		if normalizeHreflangURL(href) == self && (lang == "" || alt.Lang == "" || strings.EqualFold(alt.Lang, lang)) {
			check.HasSelf = true
		}
		if !IsValidHreflang(alt.Lang) && !containsString(check.InvalidLangs, alt.Lang) {
			check.InvalidLangs = append(check.InvalidLangs, alt.Lang)
		}
	}
	return check
}

// hreflangPrimaryCodes 是合法的两字母语言主标签（ISO 639-1）。
const hreflangPrimaryCodes = " aa ab ae af ak am an ar as av ay az ba be bg bh bi bm bn bo br bs ca ce ch co cr cs cu cv cy da de dv dz ee el en eo es et eu fa ff fi fj fo fr fy ga gd gl gn gu gv ha he hi ho hr ht hu hy hz ia id ie ig ii ik io is it iu ja jv ka kg ki kj kk kl km kn ko kr ks ku kv kw ky la lb lg li ln lo lt lu lv mg mh mi mk ml mn mr ms mt my na nb nd ne ng nl nn no nr nv ny oc oj om or os pa pi pl ps pt qu rm rn ro ru rw sa sc sd se sg sh si sk sl sm sn so sq sr ss st su sv sw ta te tg th ti tk tl tn to tr ts tt tw ty ug uk ur uz ve vi vo wa wo xh yi yo za zh zu "

// hreflangRegionCodes 是合法的两字母地区子标签（ISO 3166-1 alpha-2）。
// 注意 UK 不在其中（英国为 GB），这是 en-UK 必须被判非法的原因。
const hreflangRegionCodes = " AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW "

// IsValidHreflang 按 BCP 47 结构做浅层校验，用于拦截企业最常见的错误写法。
// 合法示例：x-default、en、en-US、zh-Hans、zh-Hant-TW、es-419；
// 非法示例：en-UK（UK 不是 ISO 3166-1 地区码）、zh_CN（下划线）、空串。
func IsValidHreflang(lang string) bool {
	raw := strings.TrimSpace(lang)
	if raw == "" {
		return false
	}
	if strings.EqualFold(raw, "x-default") {
		return true
	}
	for _, r := range raw {
		if isASCIIAlnumRune(r) || r == '-' {
			continue
		}
		// 下划线、空格、逗号等一律非法。
		return false
	}
	parts := strings.Split(strings.ToLower(raw), "-")
	if len(parts) > 8 {
		return false
	}
	primary := parts[0]
	switch {
	case len(primary) == 2 && isASCIIAlpha(primary):
		if !strings.Contains(hreflangPrimaryCodes, " "+primary+" ") {
			return false
		}
	case len(primary) == 3 && isASCIIAlpha(primary):
		// ISO 639-2/3 三字母语言码：结构合法即可。
	default:
		return false
	}
	for index := 1; index < len(parts); index++ {
		part := parts[index]
		if part == "" {
			return false
		}
		switch {
		case len(part) == 2 && isASCIIAlpha(part):
			// 地区子标签必须是 ISO 3166-1 alpha-2。
			if !strings.Contains(hreflangRegionCodes, " "+strings.ToUpper(part)+" ") {
				return false
			}
		case len(part) == 3 && isASCIIAlnum(part):
			// UN M.49 地区码（es-419）或三字母扩展子标签。
		case len(part) == 4 && isASCIIAlpha(part):
			// 文字子标签（Hans/Hant/Latn）。
		case len(part) >= 5 && len(part) <= 8 && isASCIIAlnum(part):
			// 变体子标签。
		case len(part) == 1 && isASCIIAlnum(part):
			// 扩展或私有用法起点（如 u、t、x），后续子标签按宽松处理。
		default:
			return false
		}
	}
	return true
}

// isASCIIAlpha 判断字符串是否为纯 ASCII 字母。
func isASCIIAlpha(value string) bool {
	for _, r := range value {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return value != ""
}

// isASCIIAlnum 判断字符串是否只由 ASCII 字母或数字组成。
func isASCIIAlnum(value string) bool {
	for _, r := range value {
		if !isASCIIAlnumRune(r) {
			return false
		}
	}
	return value != ""
}

// isASCIIAlnumRune 判断单个字符是否为 ASCII 字母或数字。
func isASCIIAlnumRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// containsString 判断字符串切片中是否存在该值。
func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// normalizeHreflangURL 归一化 hreflang 目标地址：去片段、主机小写、去尾部斜杠。
func normalizeHreflangURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Scheme != "" {
		parsed.Fragment = ""
		parsed.Host = strings.ToLower(parsed.Host)
		return strings.TrimRight(parsed.String(), "/")
	}
	return strings.TrimRight(raw, "/")
}

// parseAlternateTags 返回页面 hreflang 标签的 (语言, 目标 URL) 集合。
// 重复语言码以最后一次声明为准。
func parseAlternateTags(parsed *parsedPage, pageURL string) map[string]string {
	out := map[string]string{}
	if parsed == nil {
		return out
	}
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

// VerifyHreflangReciprocal 校验两个语言版本页面是否双向互指。
// a、b 分别是两个页面的 hreflang 声明（语言码 -> 目标 URL），aURL、bURL 是两个页面自身地址。
//
// 判定语义（修正旧实现的"两侧严格全等"误判）：
//   - a 中每一条（x-default 除外）指向 bURL 的声明，b 必须存在一条指回 aURL 的声明，反向同理；
//   - 与对方无关的额外语言项（例如某侧多声明了第三方语言版本）不参与判定；
//   - 同一语言码在两侧都声明时必须指向同一地址，重复语言码以最后一次声明为准。
func VerifyHreflangReciprocal(a, b map[string]string, aURL, bURL string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	aSelf := normalizeHreflangURL(aURL)
	bSelf := normalizeHreflangURL(bURL)
	if aSelf == "" || bSelf == "" {
		return false
	}
	aToB := declaresHreflangTarget(a, bSelf)
	bToA := declaresHreflangTarget(b, aSelf)
	switch {
	case !aToB && !bToA:
		// 两侧都没有互指声明，无法构成一个语言组。
		return false
	case aToB != bToA:
		// 只有一侧声明了对方：单向 hreflang，Google 会丢弃整组。
		return false
	}
	for lang, target := range a {
		if strings.EqualFold(lang, "x-default") {
			continue
		}
		if back, ok := b[lang]; ok && normalizeHreflangURL(back) != normalizeHreflangURL(target) {
			return false
		}
	}
	return true
}

// declaresHreflangTarget 判断该组声明中是否存在（x-default 除外）指向 target 的条目。
func declaresHreflangTarget(tags map[string]string, target string) bool {
	for lang, href := range tags {
		if strings.EqualFold(lang, "x-default") {
			continue
		}
		if normalizeHreflangURL(href) == target {
			return true
		}
	}
	return false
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

// 字体宽度表：以 0.1px（deci-pixel）为单位累计，避免浮点误差。
// 基准是 Google 桌面端 SERP 标题字号（常规 Latin ≈ 10px/字符）。
const (
	pixelWidthNarrowDeci    = 50  // i l t 1 . , 等窄字符 ≈ 5.0px
	pixelWidthSpaceDeci     = 50  // 空白 ≈ 5.0px
	pixelWidthRegularDeci   = 100 // 常规 Latin 与数字 ≈ 10.0px
	pixelWidthUpperDeci     = 110 // 常规大写 ≈ 11.0px
	pixelWidthWideDeci      = 130 // W M Q G @ 等宽字符 ≈ 13.0px
	pixelWidthFullWidthDeci = 190 // CJK/全角 ≈ 19.0px，约为常规 Latin 的 1.9 倍
)

// narrowPixelRunes 与 widePixelRunes 是窄/宽字符集合。
const (
	narrowPixelRunes = "iljtfI1.,:;'!|()[]{}"
	widePixelRunes   = "MWQG@%&mw"
)

// Google 桌面端 SERP 的显示上限（字符阈值沿用旧语义，像素阈值对应真实截断宽度）。
const (
	titleCharLimit            = 60
	descriptionCharLimit      = 160
	titlePixelLimitDeci       = 6000 // 约 600px（Google 桌面端 580–600px 区间）
	descriptionPixelLimitDeci = 9600 // 约 960px（按描述字号折算，对应 920–960px 区间）
	// descriptionScaleNum/Den 把标题字号宽度折算到描述字号（约 0.6 倍）。
	descriptionScaleNum = 3
	descriptionScaleDen = 5
)

// EstimatePixelWidth 估算文本在 SERP 标题字号下的渲染宽度（像素，四舍五入）。
// 区分窄字符、常规 Latin/数字、宽大写与 CJK/全角字符（按约 1.9 倍基准宽计）。
func EstimatePixelWidth(text string) int {
	return (pixelWidthDeci(text) + 5) / 10
}

// pixelWidthDeci 返回文本的累计宽度（0.1px）。
func pixelWidthDeci(text string) int {
	total := 0
	for _, r := range text {
		total += runePixelWidthDeci(r)
	}
	return total
}

// runePixelWidthDeci 返回单个字符的宽度（0.1px）。
func runePixelWidthDeci(r rune) int {
	switch {
	case r == ' ' || r == '\t' || r == '\n' || r == '\r':
		return pixelWidthSpaceDeci
	case isFullWidthRune(r):
		return pixelWidthFullWidthDeci
	case strings.ContainsRune(narrowPixelRunes, r):
		return pixelWidthNarrowDeci
	case strings.ContainsRune(widePixelRunes, r):
		return pixelWidthWideDeci
	case r >= 'A' && r <= 'Z':
		return pixelWidthUpperDeci
	default:
		return pixelWidthRegularDeci
	}
}

// isFullWidthRune 判断字符是否属于 CJK/全角/emoji 等宽字符区段。
func isFullWidthRune(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115F, // 谚文字母
		r >= 0x2E80 && r <= 0x303E,   // CJK 部首与 CJK 符号
		r >= 0x3041 && r <= 0x33FF,   // 假名、注音、CJK 兼容
		r >= 0x3400 && r <= 0x4DBF,   // CJK 扩展 A
		r >= 0x4E00 && r <= 0x9FFF,   // CJK 统一表意文字
		r >= 0xA000 && r <= 0xA4CF,   // 彝文
		r >= 0xAC00 && r <= 0xD7A3,   // 谚文音节
		r >= 0xF900 && r <= 0xFAFF,   // CJK 兼容表意
		r >= 0xFE30 && r <= 0xFE6F,   // CJK 兼容形式
		r >= 0xFF00 && r <= 0xFF60,   // 全角 ASCII
		r >= 0xFFE0 && r <= 0xFFE6,   // 全角符号
		r >= 0x1F300 && r <= 0x1FAFF, // emoji
		r >= 0x20000 && r <= 0x3FFFD: // CJK 扩展 B 及以后
		return true
	}
	return false
}

// MetadataCheck 是 title/description 的存在性、字符数与像素宽度检查。
type MetadataCheck struct {
	TitleMissing       bool
	TitleTooLong       bool
	DescriptionMissing bool
	DescriptionTooLong bool
	// TitleChars / DescriptionChars 是归一化空白后的 Unicode 字符数。
	TitleChars       int
	DescriptionChars int
	// TitlePixelWidth 是标题字号下的估算像素宽度。
	TitlePixelWidth int
	// DescriptionPixelWidth 是描述在其字号下的估算像素宽度（标题基准宽度的 0.6 倍）。
	DescriptionPixelWidth int
}

// CheckMetadata 同时按 Unicode 字符数（>60 / >160）与估算像素宽度检查 title 与 description。
// 任一维度超限即命中 TitleTooLong / DescriptionTooLong，避免中文长标题因字符数偏少而漏报。
func CheckMetadata(parsed *parsedPage) MetadataCheck {
	var check MetadataCheck
	if parsed == nil {
		check.TitleMissing = true
		check.DescriptionMissing = true
		return check
	}
	title := normalizeSpace(parsed.title)
	titleDeci := pixelWidthDeci(title)
	check.TitleChars = utf8.RuneCountInString(title)
	check.TitlePixelWidth = (titleDeci + 5) / 10
	if !parsed.titlePresent || title == "" {
		check.TitleMissing = true
	} else if check.TitleChars > titleCharLimit || titleDeci > titlePixelLimitDeci {
		check.TitleTooLong = true
	}

	description := strings.TrimSpace(parsed.description)
	descriptionDeci := pixelWidthDeci(description) * descriptionScaleNum / descriptionScaleDen
	check.DescriptionChars = utf8.RuneCountInString(description)
	check.DescriptionPixelWidth = (descriptionDeci + 5) / 10
	if description == "" {
		check.DescriptionMissing = true
	} else if check.DescriptionChars > descriptionCharLimit || descriptionDeci > descriptionPixelLimitDeci {
		check.DescriptionTooLong = true
	}
	return check
}

// JSON-LD 校验失败的分类标签，写入 JSONLDBlock.Error。
const (
	// JSONLDErrorInvalidJSON 表示 JSON 语法错误。
	JSONLDErrorInvalidJSON = "invalid_json"
	// JSONLDErrorMissingContext 表示缺少有效 @context。
	JSONLDErrorMissingContext = "missing_context"
	// JSONLDErrorMissingType 表示展开后仍未提取到任何 @type。
	JSONLDErrorMissingType = "missing_type"
)

// JSONLDBlock 是一条 JSON-LD 脚本的校验结果。
type JSONLDBlock struct {
	// Valid 表示 JSON 语法有效、存在有效 @context 且至少提取到一个 @type。
	Valid bool `json:"valid"`
	// Type 是首个提取到的 @type，保留旧字段语义。
	Type string `json:"type,omitempty"`
	// Raw 是脚本原始内容。
	Raw string `json:"raw"`
	// Types 是 @graph/数组展开并去重后的全部 @type。
	Types []string `json:"types,omitempty"`
	// Context 是首个有效 @context 值。
	Context string `json:"context,omitempty"`
	// Error 是失败原因：invalid_json / missing_context / missing_type。
	Error string `json:"error,omitempty"`
	// Warnings 记录 Rich Results 必填/推荐字段缺失等提示，不计入语法失败。
	Warnings []string `json:"warnings,omitempty"`
}

// jsonLDNode 是展开 @graph 与顶层数组后的一条实体节点。
type jsonLDNode struct {
	// props 是节点自身的属性集合。
	props map[string]any
	// types 是节点声明的 @type。
	types []string
}

// jsonLDRichResultSpec 是一类 Rich Results 类型的关键属性要求。
type jsonLDRichResultSpec struct {
	Type  string
	Props []string
}

// jsonLDRichResultSpecs 是常见 Rich Results 类型的核心必填/推荐属性；
// 缺失只产出 Warnings，不判为语法失败。
var jsonLDRichResultSpecs = []jsonLDRichResultSpec{
	{Type: "Article", Props: []string{"headline", "author", "datePublished", "image"}},
	{Type: "NewsArticle", Props: []string{"headline", "author", "datePublished", "image"}},
	{Type: "BlogPosting", Props: []string{"headline", "author", "datePublished", "image"}},
	{Type: "Product", Props: []string{"name", "offers"}},
	{Type: "BreadcrumbList", Props: []string{"itemListElement"}},
	{Type: "FAQPage", Props: []string{"mainEntity"}},
	{Type: "Organization", Props: []string{"name", "url"}},
}

// ExtractJSONLD 从 DOM 中抽取 type=application/ld+json 脚本并逐条校验。
// 支持四种合规结构：顶层对象 + 字符串 @type、@type 字符串数组、
// 顶层对象 + @graph 递归展开、顶层 JSON 数组。
func ExtractJSONLD(parsed *parsedPage) []JSONLDBlock {
	if parsed == nil {
		return nil
	}
	out := make([]JSONLDBlock, 0, len(parsed.jsonLDBlocks))
	for _, raw := range parsed.jsonLDBlocks {
		out = append(out, parseJSONLDBlock(raw))
	}
	return out
}

// parseJSONLDBlock 解析并校验单条 JSON-LD 脚本。
func parseJSONLDBlock(raw string) JSONLDBlock {
	block := JSONLDBlock{Raw: raw}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		block.Error = JSONLDErrorInvalidJSON
		return block
	}
	nodes, context := expandJSONLD(value, "")
	for _, node := range nodes {
		for _, nodeType := range node.types {
			if !containsString(block.Types, nodeType) {
				block.Types = append(block.Types, nodeType)
			}
		}
	}
	block.Context = context
	if len(block.Types) > 0 {
		block.Type = block.Types[0]
	}
	block.Warnings = jsonLDRichResultWarnings(nodes)
	switch {
	case block.Context == "":
		block.Error = JSONLDErrorMissingContext
	case len(block.Types) == 0:
		block.Error = JSONLDErrorMissingType
	default:
		block.Valid = true
	}
	return block
}

// expandJSONLD 递归展开顶层数组与 @graph，返回全部带 @type 的实体节点与首个有效 @context。
func expandJSONLD(value any, inheritedContext string) ([]jsonLDNode, string) {
	var nodes []jsonLDNode
	context := inheritedContext
	var walk func(item any)
	walk = func(item any) {
		switch node := item.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			if nodeContext := jsonLDContextValue(node["@context"]); nodeContext != "" && context == "" {
				context = nodeContext
			}
			if graph, ok := node["@graph"]; ok {
				walk(graph)
			}
			if types := jsonLDTypeList(node["@type"]); len(types) > 0 {
				nodes = append(nodes, jsonLDNode{props: node, types: types})
			}
		}
	}
	walk(value)
	return nodes, context
}

// jsonLDContextValue 归一化 @context：字符串、字符串数组或带 @vocab 的对象。
func jsonLDContextValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []any:
		for _, item := range typed {
			if text := jsonLDContextValue(item); text != "" {
				return text
			}
		}
	case map[string]any:
		if vocab, ok := typed["@vocab"].(string); ok && strings.TrimSpace(vocab) != "" {
			return strings.TrimSpace(vocab)
		}
		if len(typed) > 0 {
			return "inline"
		}
	}
	return ""
}

// jsonLDTypeList 归一化 @type：字符串或字符串数组。
func jsonLDTypeList(value any) []string {
	switch typed := value.(type) {
	case string:
		if trimmed := strings.TrimSpace(typed); trimmed != "" {
			return []string{trimmed}
		}
	case []any:
		var types []string
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				continue
			}
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				types = append(types, trimmed)
			}
		}
		return types
	}
	return nil
}

// jsonLDRichResultWarnings 汇总各实体节点的 Rich Results 字段缺失提示。
func jsonLDRichResultWarnings(nodes []jsonLDNode) []string {
	var warnings []string
	for _, node := range nodes {
		for _, nodeType := range node.types {
			for _, spec := range jsonLDRichResultSpecs {
				if !strings.EqualFold(nodeType, spec.Type) {
					continue
				}
				for _, prop := range spec.Props {
					if !jsonLDHasValue(node.props, prop) {
						warnings = appendUniqueString(warnings, fmt.Sprintf("%s 缺少必填属性 %s", spec.Type, prop))
					}
				}
				if strings.EqualFold(spec.Type, "Product") {
					if offers, ok := node.props["offers"]; ok {
						warnings = appendUniqueStrings(warnings, productOfferWarnings(offers))
					}
				}
			}
		}
	}
	return warnings
}

// productOfferWarnings 检查 Product.offers 下的 price/availability（offers 可为对象或对象数组）。
func productOfferWarnings(value any) []string {
	var warnings []string
	check := func(offer map[string]any) {
		if !jsonLDHasValue(offer, "price") && !jsonLDHasValue(offer, "priceSpecification") {
			warnings = appendUniqueString(warnings, "Product.offers 缺少 price 或 priceSpecification")
		}
		if !jsonLDHasValue(offer, "availability") {
			warnings = appendUniqueString(warnings, "Product.offers 缺少 availability")
		}
	}
	switch typed := value.(type) {
	case map[string]any:
		check(typed)
	case []any:
		for _, item := range typed {
			if offer, ok := item.(map[string]any); ok {
				check(offer)
			}
		}
	}
	return warnings
}

// jsonLDHasValue 判断对象中是否存在非空属性。
func jsonLDHasValue(props map[string]any, key string) bool {
	value, ok := props[key]
	if !ok || value == nil {
		return false
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) != ""
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	}
	return true
}

// appendUniqueString 去重追加一条字符串。
func appendUniqueString(list []string, value string) []string {
	if containsString(list, value) {
		return list
	}
	return append(list, value)
}

// appendUniqueStrings 去重追加多条字符串。
func appendUniqueStrings(list []string, values []string) []string {
	for _, value := range values {
		list = appendUniqueString(list, value)
	}
	return list
}
