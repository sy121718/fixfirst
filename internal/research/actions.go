// Package research 实现 13 个研究动作的统一调度、异步任务续取与费用计量。
// 所有动作记录提供方、国家、语言、设备、观测时间、缺失项与实际费用；
// 未知搜索量显示为 unknown，缺失不等于 0。
package research

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"mygo-seo/internal/contracts"
)

// 提供方标识。
const (
	ProviderDataForSEO = "dataforseo"
	ProviderAhrefs     = "ahrefs"
)

// 13 个研究动作的冻结名称。
const (
	ActionKeywordMetrics   = "keyword_metrics"
	ActionRankedKeywords   = "ranked_keywords"
	ActionSerp             = "serp"
	ActionCompetitors      = "competitors"
	ActionBacklinks        = "backlinks"
	ActionLinkGap          = "link_gap"
	ActionAIAnswers        = "ai_answers"
	ActionTopPages         = "top_pages"
	ActionPagesByBacklinks = "pages_by_backlinks"
	ActionKeywordIdeas     = "keyword_ideas"
	ActionSerpOverlap      = "serp_overlap"
	ActionIndexCheck       = "index_check"
	ActionMentions         = "mentions"
)

// 研究相关错误码；与 contracts 的错误结构兼容，但不修改 T01 冻结集合。
const (
	// CodeProviderUnsupported 表示所选提供方不支持该动作。
	CodeProviderUnsupported = "provider_unsupported"
	// CodeProviderNotConfigured 表示缺少该提供方的凭据。
	CodeProviderNotConfigured = "provider_not_configured"
	// CodeProviderError 表示提供方返回错误。
	CodeProviderError = "provider_error"
	// CodeProviderAuth 表示凭据被拒绝。
	CodeProviderAuth = "provider_auth"
	// CodeProviderRateLimited 表示被提供方限流。
	CodeProviderRateLimited = "provider_rate_limited"
	// CodeTaskNotFound 表示提供方任务不存在。
	CodeTaskNotFound = "provider_task_not_found"
)

// 目标范围模式。
const (
	ScopeDomain = "domain"
	ScopePrefix = "prefix"
	ScopeExact  = "exact"
)

// 设备。
const (
	DeviceDesktop = "desktop"
	DeviceMobile  = "mobile"
)

// ActionSpec 描述一个研究动作的输入约束与提供方支持情况。
type ActionSpec struct {
	Action        string
	NeedsKeywords bool
	NeedsTarget   bool
	IsURL         bool
	DataForSEO    bool
	Ahrefs        bool
	// Volume 表示行内搜索量未知时必须显示 unknown 而不是 0。
	Volume bool
	// Device 表示该动作把设备写入请求与结果。
	Device bool
	// MaxKeywords 是单次请求最多接受的关键词数量，0 表示不限制。
	MaxKeywords int
}

var actionOrder = []string{
	ActionKeywordMetrics,
	ActionRankedKeywords,
	ActionSerp,
	ActionCompetitors,
	ActionBacklinks,
	ActionLinkGap,
	ActionAIAnswers,
	ActionTopPages,
	ActionPagesByBacklinks,
	ActionKeywordIdeas,
	ActionSerpOverlap,
	ActionIndexCheck,
	ActionMentions,
}

var actionSpecs = map[string]ActionSpec{
	ActionKeywordMetrics:   {Action: ActionKeywordMetrics, NeedsKeywords: true, DataForSEO: true, Ahrefs: true, Volume: true, MaxKeywords: 700},
	ActionRankedKeywords:   {Action: ActionRankedKeywords, NeedsTarget: true, DataForSEO: true, Ahrefs: true, Volume: true},
	ActionSerp:             {Action: ActionSerp, NeedsKeywords: true, DataForSEO: true, Ahrefs: true, Device: true, MaxKeywords: 5},
	ActionCompetitors:      {Action: ActionCompetitors, NeedsTarget: true, DataForSEO: true, Ahrefs: true},
	ActionBacklinks:        {Action: ActionBacklinks, NeedsTarget: true, DataForSEO: true, Ahrefs: true},
	ActionLinkGap:          {Action: ActionLinkGap, NeedsTarget: true, DataForSEO: true, Ahrefs: true},
	ActionAIAnswers:        {Action: ActionAIAnswers, NeedsTarget: true, DataForSEO: true, MaxKeywords: 10},
	ActionTopPages:         {Action: ActionTopPages, NeedsTarget: true, DataForSEO: true, Ahrefs: true},
	ActionPagesByBacklinks: {Action: ActionPagesByBacklinks, NeedsTarget: true, DataForSEO: true, Ahrefs: true},
	ActionKeywordIdeas:     {Action: ActionKeywordIdeas, NeedsKeywords: true, DataForSEO: true, Ahrefs: true, Volume: true, MaxKeywords: 5},
	ActionSerpOverlap:      {Action: ActionSerpOverlap, NeedsKeywords: true, DataForSEO: true, Ahrefs: true, MaxKeywords: 10},
	ActionIndexCheck:       {Action: ActionIndexCheck, IsURL: true, DataForSEO: true, Device: true},
	ActionMentions:         {Action: ActionMentions, NeedsTarget: true, DataForSEO: true},
}

// AllActions 返回 13 个动作的冻结顺序。
func AllActions() []string {
	return append([]string(nil), actionOrder...)
}

// Spec 返回动作定义。
func Spec(action string) (ActionSpec, bool) {
	spec, ok := actionSpecs[action]
	return spec, ok
}

// Request 是一次研究请求。
type Request struct {
	Scope       contracts.Scope
	Provider    string
	Action      string
	Keywords    []string
	Target      string
	ScopeMode   string
	Country     string
	Language    string
	Device      string
	Depth       int
	Limit       int
	Competitors []string
	Brand       []string
	Currency    string
	Refresh     bool
	// View 是桌面端派生展示视图（如 keyword_competitors），不参与缓存键。
	View string `json:"view,omitempty"`
	// AllowExternal 只用于桌面端显式竞品动作；提供方请求不读取该字段。
	AllowExternal bool `json:"allowExternal,omitempty"`
}

// PollRef 是一次免费的提供方任务查询。
type PollRef struct {
	TaskID   string
	Action   string
	Metadata map[string]any
}

// Outcome 是提供方一次调用或一次任务查询的结果。
type Outcome struct {
	Rows      []map[string]any
	Cost      string // 十进制美元字符串；空表示提供方未报告费用（unknown）
	Currency  string
	Partial   bool
	Missed    []string
	NoData    []string
	TaskID    string
	Pending   bool
	Extra     map[string]any
	Cacheable bool
	Warnings  []string
}

// Adapter 是研究提供方客户端的最小接口。
type Adapter interface {
	// Name 返回提供方标识。
	Name() string
	// Run 执行一次研究动作；异步动作返回 Pending 与任务信息。
	Run(ctx context.Context, req Request) (Outcome, error)
	// Poll 免费读取一个已付费任务。
	Poll(ctx context.Context, ref PollRef) (Outcome, error)
}

// TransportError 表示与提供方之间的传输失败，结果未知。
type TransportError struct {
	Provider string
	Err      error
}

// Error 实现 error 接口。
func (e *TransportError) Error() string {
	return fmt.Sprintf("%s 传输失败: %v", e.Provider, e.Err)
}

// Unwrap 暴露底层错误。
func (e *TransportError) Unwrap() error { return e.Err }

// ProviderError 构造提供方结构化错误。
func ProviderError(code, provider, message string, retryable bool) *contracts.Error {
	return &contracts.Error{
		Code:      code,
		Message:   fmt.Sprintf("%s: %s", provider, message),
		Retryable: retryable,
		Details:   mustJSON(map[string]string{"provider": provider}),
	}
}

// InvalidParams 构造参数错误。
func InvalidParams(message string) *contracts.Error {
	return &contracts.Error{Code: contracts.CodeInvalidParams, Message: message}
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

// Normalize 应用默认值并按动作校验必填项；返回错误时不得发起付费调用。
func Normalize(req Request) (Request, ActionSpec, error) {
	spec, ok := Spec(req.Action)
	if !ok {
		return Request{}, ActionSpec{}, InvalidParams("未知研究动作: " + req.Action)
	}
	if req.Provider != ProviderDataForSEO && req.Provider != ProviderAhrefs {
		return Request{}, ActionSpec{}, InvalidParams("未知研究提供方: " + req.Provider)
	}
	supported := spec.DataForSEO
	if req.Provider == ProviderAhrefs {
		supported = spec.Ahrefs
	}
	if !supported {
		return Request{}, ActionSpec{}, ProviderError(CodeProviderUnsupported, req.Provider,
			"不支持动作 "+req.Action, false)
	}
	req.Keywords = dedupeStrings(req.Keywords)
	req.Competitors = dedupeStrings(req.Competitors)
	if spec.NeedsKeywords && len(req.Keywords) == 0 {
		return Request{}, ActionSpec{}, InvalidParams(req.Action + " 需要 keywords")
	}
	if spec.MaxKeywords > 0 && len(req.Keywords) > spec.MaxKeywords {
		req.Keywords = req.Keywords[:spec.MaxKeywords]
	}
	if spec.NeedsTarget && strings.TrimSpace(req.Target) == "" {
		return Request{}, ActionSpec{}, InvalidParams(req.Action + " 需要 target")
	}
	if spec.IsURL {
		if strings.TrimSpace(req.Target) == "" {
			return Request{}, ActionSpec{}, InvalidParams(req.Action + " 需要 target 页面 URL")
		}
		if len(req.Keywords) == 0 {
			return Request{}, ActionSpec{}, InvalidParams(req.Action + " 需要 keywords 作为页面短语")
		}
	}
	if req.Action == ActionLinkGap {
		if len(req.Competitors) < 2 || len(req.Competitors) > 5 {
			return Request{}, ActionSpec{}, InvalidParams("link_gap 需要 2 到 5 个 competitors")
		}
	}
	if req.Action == ActionSerpOverlap && len(req.Keywords) < 2 {
		return Request{}, ActionSpec{}, InvalidParams("serp_overlap 需要至少 2 个 keywords")
	}
	if req.Country == "" {
		req.Country = "us"
	}
	req.Country = strings.ToLower(req.Country)
	if req.Currency == "" {
		req.Currency = "USD"
	}
	req.Currency = strings.ToUpper(req.Currency)
	if req.Limit <= 0 {
		req.Limit = 100
	}
	if req.Limit > 1000 {
		req.Limit = 1000
	}
	if req.Depth <= 0 {
		req.Depth = 20
	}
	if req.Depth > 100 {
		req.Depth = 100
	}
	if spec.Device {
		if req.Device == "" {
			req.Device = DeviceDesktop
		}
		if req.Device != DeviceDesktop && req.Device != DeviceMobile {
			return Request{}, ActionSpec{}, InvalidParams("device 只能是 desktop 或 mobile")
		}
		if req.Device == DeviceMobile && req.Provider == ProviderAhrefs {
			return Request{}, ActionSpec{}, ProviderError(CodeProviderUnsupported, req.Provider,
				"serp 不支持 mobile 设备", false)
		}
	} else {
		req.Device = ""
	}
	if req.Language == "" {
		req.Language = LanguageFor(req.Provider, req.Country)
	}
	if req.Target != "" {
		req.ScopeMode = ResolveScope(req.Target, req.ScopeMode)
	}
	return req, spec, nil
}

// LanguageFor 返回提供方在该国家使用的主语言；Ahrefs 只按国家查询，返回空。
func LanguageFor(provider, country string) string {
	if provider != ProviderDataForSEO {
		return ""
	}
	if lang, ok := countryLanguages[strings.ToLower(country)]; ok {
		return lang
	}
	return "en"
}

// CountryName 返回 DataForSEO 接受的国家名称；未知国家回退为原值。
func CountryName(country string) string {
	if name, ok := countryNames[strings.ToLower(country)]; ok {
		return name
	}
	return country
}

var countryLanguages = map[string]string{
	"ae": "ar", "ar": "es", "at": "de", "au": "en", "be": "nl", "br": "pt",
	"ca": "en", "ch": "de", "cl": "es", "cn": "zh", "co": "es", "cz": "cs",
	"de": "de", "dk": "da", "eg": "ar", "es": "es", "fi": "fi", "fr": "fr",
	"gb": "en", "gr": "el", "hk": "en", "hu": "hu", "id": "id", "ie": "en",
	"il": "he", "in": "en", "it": "it", "jp": "ja", "kr": "ko", "mx": "es",
	"my": "en", "ng": "en", "nl": "nl", "no": "nb", "nz": "en", "pe": "es",
	"ph": "en", "pl": "pl", "pt": "pt", "ro": "ro", "ru": "ru", "sa": "ar",
	"se": "sv", "sg": "en", "th": "th", "tr": "tr", "tw": "zh-TW", "ua": "uk",
	"us": "en", "vn": "vi", "za": "en",
}

var countryNames = map[string]string{
	"ae": "United Arab Emirates", "ar": "Argentina", "at": "Austria",
	"au": "Australia", "be": "Belgium", "br": "Brazil", "ca": "Canada",
	"ch": "Switzerland", "cl": "Chile", "cn": "China", "co": "Colombia",
	"cz": "Czechia", "de": "Germany", "dk": "Denmark", "eg": "Egypt",
	"es": "Spain", "fi": "Finland", "fr": "France", "gb": "United Kingdom",
	"gr": "Greece", "hk": "Hong Kong", "hu": "Hungary", "id": "Indonesia",
	"ie": "Ireland", "il": "Israel", "in": "India", "it": "Italy",
	"jp": "Japan", "kr": "South Korea", "mx": "Mexico", "my": "Malaysia",
	"ng": "Nigeria", "nl": "Netherlands", "no": "Norway", "nz": "New Zealand",
	"pe": "Peru", "ph": "Philippines", "pl": "Poland", "pt": "Portugal",
	"ro": "Romania", "ru": "Russia", "sa": "Saudi Arabia", "se": "Sweden",
	"sg": "Singapore", "th": "Thailand", "tr": "Türkiye", "tw": "Taiwan",
	"ua": "Ukraine", "us": "United States", "vn": "Vietnam", "za": "South Africa",
}

// TargetParts 是按范围模式拆解后的目标。
type TargetParts struct {
	Scope string
	Host  string
	Path  string
	Page  string
}

// ParseTarget 拆解目标主机、路径与绝对 URL。
func ParseTarget(target, mode string) TargetParts {
	bare := strings.TrimSpace(target)
	bare = strings.TrimPrefix(bare, "https://")
	bare = strings.TrimPrefix(bare, "http://")
	slash := strings.Index(bare, "/")
	host := bare
	path := "/"
	if slash >= 0 {
		host = bare[:slash]
		path = bare[slash:]
	}
	host = strings.ToLower(host)
	scope := ResolveScope(target, mode)
	if scope == ScopePrefix && !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return TargetParts{
		Scope: scope,
		Host:  host,
		Path:  path,
		Page:  "https://" + host + path,
	}
}

// ResolveScope 推断目标范围：裸域名为 domain，以 / 结尾的路径为 prefix，其余为 exact。
func ResolveScope(target, mode string) string {
	switch mode {
	case ScopeDomain, ScopePrefix, ScopeExact:
		return mode
	}
	bare := strings.TrimSpace(target)
	bare = strings.TrimPrefix(bare, "https://")
	bare = strings.TrimPrefix(bare, "http://")
	if !strings.Contains(bare, "/") {
		return ScopeDomain
	}
	if strings.HasSuffix(bare, "/") {
		return ScopePrefix
	}
	return ScopeExact
}

// BareDomain 去掉协议、路径与结尾斜杠。
func BareDomain(target string) string {
	bare := strings.TrimSpace(target)
	bare = strings.TrimPrefix(bare, "https://")
	bare = strings.TrimPrefix(bare, "http://")
	if i := strings.Index(bare, "/"); i >= 0 {
		bare = bare[:i]
	}
	return strings.ToLower(strings.TrimSuffix(bare, "/"))
}

// HostOf 返回 URL 的主机名；解析失败返回空。
func HostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// LikePrefix 构造 DataForSEO 的 like 过滤模式。
func LikePrefix(host, path string) string {
	return "%" + host + path + "%"
}

// CacheKey 计算请求缓存键；不含 Refresh 与 offset，保证复用不重复计费。
func CacheKey(req Request) string {
	payload := struct {
		Provider    string   `json:"provider"`
		Action      string   `json:"action"`
		Target      string   `json:"target"`
		Scope       string   `json:"scope"`
		Keywords    []string `json:"keywords"`
		Country     string   `json:"country"`
		Language    string   `json:"language"`
		Device      string   `json:"device"`
		Depth       int      `json:"depth"`
		Limit       int      `json:"limit"`
		Competitors []string `json:"competitors"`
		Brand       []string `json:"brand"`
	}{
		Provider: req.Provider, Action: req.Action, Target: req.Target,
		Scope: req.ScopeMode, Keywords: req.Keywords, Country: req.Country,
		Language: req.Language, Device: req.Device, Depth: req.Depth,
		Limit: req.Limit, Competitors: req.Competitors, Brand: req.Brand,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// BasicAuth 构造 DataForSEO 的 Basic 认证头；只在内存中使用，禁止记录。
func BasicAuth(login, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(login+":"+password))
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
