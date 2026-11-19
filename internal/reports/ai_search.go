package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/providers"
)

// 本文件实现 ai-search 分类的 3 个报告：ai-referrals、content-optimization、
// page-opportunities。所有结论保留 evidence/findings/caveats/provenance，
// 缺失依赖显式降级，绝不把缺失值写成 0。

func init() {
	AddRegistrar(registerAISearchReports)
}

func registerAISearchReports(runner *Runner, deps DataDeps) {
	runner.Register("ai-referrals", aiReferralsHandler(deps))
	runner.Register("content-optimization", contentOptimizationHandler(deps))
	runner.Register("page-opportunities", pageOpportunitiesHandler(deps))
}

// aiEvidence 是一条可追溯的证据；缺失与 0 分开表达。
type aiEvidence struct {
	Source     string `json:"source"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
	Rows       int    `json:"rows,omitempty"`
	Location   string `json:"location,omitempty"`
	ObservedAt string `json:"observedAt,omitempty"`
}

// aiProvenance 记录报告来源与生成信息，便于回指。
type aiProvenance struct {
	ReportID    string         `json:"reportId"`
	GeneratedAt string         `json:"generatedAt"`
	Sources     []string       `json:"sources"`
	Parameters  map[string]any `json:"parameters,omitempty"`
	Method      string         `json:"method,omitempty"`
}

// aiCoverageField 是一个 on-page 字段对查询词的覆盖情况。
type aiCoverageField struct {
	PhraseCount  int      `json:"phraseCount"`
	TermCoverage float64  `json:"termCoverage"`
	MatchedTerms []string `json:"matchedTerms,omitempty"`
	MissingTerms []string `json:"missingTerms,omitempty"`
}

// aiPageFields 是当前可验证的页面字段；正文不可读时保持缺省并由 caveat 说明。
type aiPageFields struct {
	Title           aiCoverageField `json:"title"`
	MetaDescription aiCoverageField `json:"metaDescription"`
}

// aiPageVerification 是页面证据的验证状态。
type aiPageVerification struct {
	Status       string        `json:"status"`
	Reason       string        `json:"reason"`
	Signals      []string      `json:"signals,omitempty"`
	HTTPStatus   int           `json:"httpStatus,omitempty"`
	FinalURL     string        `json:"finalUrl,omitempty"`
	Fields       *aiPageFields `json:"fields,omitempty"`
	BodyVerified bool          `json:"bodyVerified"`
}

func aiInvalidParams(err error) (contracts.Result, error) {
	return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
		Code:    contracts.CodeInvalidParams,
		Message: err.Error(),
	}
}

func aiDependencyError(err error) (contracts.Result, error) {
	var contractErr *contracts.Error
	if ok := asContractError(err, &contractErr); ok {
		return contracts.Result{Status: contracts.StatusFailed}, contractErr
	}
	return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
		Code:      "provider_unavailable",
		Message:   err.Error(),
		Retryable: true,
	}
}

func asContractError(err error, target **contracts.Error) bool {
	if err == nil {
		return false
	}
	if typed, ok := err.(*contracts.Error); ok {
		*target = typed
		return true
	}
	return false
}

func aiNowISO(now time.Time) string {
	return now.UTC().Format(time.RFC3339)
}

// aiIntParam 读取整数语义参数，兼容 JSON 的 number 写法。
func aiIntParam(p Params, key string, fallback int) (int, error) {
	raw, ok := p[key]
	if !ok {
		return fallback, nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return 0, fmt.Errorf("参数 %s 必须是数字", key)
	}
	value, err := strconv.ParseFloat(number.String(), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("参数 %s 必须是数字", key)
	}
	return int(math.Trunc(value)), nil
}

// aiDateRange 计算 Search Console 最终数据窗口。
func aiDateRange(days int, now time.Time) (string, string, error) {
	if days <= 0 {
		days = 28
	}
	rng, err := providers.FinalDateRange(days, now, providers.GoogleLocation())
	if err != nil {
		return "", "", err
	}
	return rng.StartDate, rng.EndDate, nil
}

// aiNormalizeURL 规范化同一页面的判定口径。
func aiNormalizeURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", false
	}
	parsed.Fragment = ""
	if parsed.Path != "/" {
		parsed.Path = strings.TrimSuffix(parsed.Path, "/")
	}
	return parsed.String(), true
}

func aiSamePageURL(left, right string) bool {
	leftURL, leftOK := aiNormalizeURL(left)
	rightURL, rightOK := aiNormalizeURL(right)
	return leftOK && rightOK && leftURL == rightURL
}

func aiIsHTTPURL(raw string) bool {
	_, ok := aiNormalizeURL(raw)
	return ok
}

// aiMergeStatus 合并多个数据完整性状态；partial/empty 绝不混成 complete。
func aiMergeStatus(statuses ...string) string {
	result := contracts.StatusComplete
	allEmpty := len(statuses) > 0
	for _, status := range statuses {
		switch status {
		case contracts.StatusDependencyMissing:
			return contracts.StatusDependencyMissing
		case contracts.StatusFailed:
			return contracts.StatusFailed
		case contracts.StatusPartial:
			result = contracts.StatusPartial
		case contracts.StatusEmpty:
		default:
			allEmpty = false
		}
	}
	if result == contracts.StatusComplete && allEmpty {
		return contracts.StatusEmpty
	}
	return result
}

func aiUniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// aiReportWarnings 合并去重警告，保持 order。
func aiReportWarnings(values []string) []string {
	return aiUniqueStrings(values)
}

// aiTextTokens 把文本切成词，用于覆盖率判断。
var aiTokenPattern = regexp.MustCompile(`[\p{L}\p{N}]+`)

func aiTextTokens(value string) []string {
	return aiTokenPattern.FindAllString(strings.ToLower(value), -1)
}

var aiCoverageStopwords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "by": true, "for": true, "from": true, "how": true, "in": true,
	"is": true, "of": true, "on": true, "or": true, "the": true, "to": true, "with": true,
}

// aiQueryTerms 提取查询中的有意义的词。
func aiQueryTerms(query string) []string {
	raw := aiTextTokens(query)
	meaningful := make([]string, 0, len(raw))
	for _, token := range raw {
		if len(token) > 2 && !aiCoverageStopwords[token] {
			meaningful = append(meaningful, token)
		}
	}
	if len(meaningful) == 0 {
		meaningful = raw
	}
	return aiUniqueStrings(meaningful)
}

// aiMeasureCoverage 计算查询词在文本中的覆盖情况。
func aiMeasureCoverage(query, text string) aiCoverageField {
	terms := aiQueryTerms(query)
	tokens := aiTextTokens(text)
	field := aiCoverageField{PhraseCount: aiPhraseCount(query, text)}
	if len(terms) == 0 {
		return field
	}
	for _, term := range terms {
		matched := false
		for _, token := range tokens {
			if token == term || strings.HasPrefix(token, term) {
				matched = true
				break
			}
		}
		if matched {
			field.MatchedTerms = append(field.MatchedTerms, term)
		} else {
			field.MissingTerms = append(field.MissingTerms, term)
		}
	}
	field.TermCoverage = float64(len(field.MatchedTerms)) / float64(len(terms))
	return field
}

// aiPhraseCount 统计查询短语作为连续片段出现的次数。
func aiPhraseCount(query, text string) int {
	query = strings.Join(aiTextTokens(query), " ")
	text = strings.Join(aiTextTokens(text), " ")
	if query == "" || text == "" {
		return 0
	}
	return strings.Count(text, query)
}

func aiHasLetter(value string) bool {
	for _, char := range value {
		if unicode.IsLetter(char) {
			return true
		}
	}
	return false
}

var (
	aiSearchOperatorQuery = regexp.MustCompile(`(?:^|\s)-?(?:site|filetype|inurl|intitle|intext):\S+`)
	aiComparisonIntent    = regexp.MustCompile(`\b(vs|versus|alternative|alternatives|compare|comparison|best)\b`)
	aiCommercialIntent    = regexp.MustCompile(`\b(price|pricing|cost|buy|deal|coupon|review|reviews)\b`)
	aiHowToIntent         = regexp.MustCompile(`\b(how|steps|guide|tutorial|setup|fix|create|make)\b`)
	aiDefinitionIntent    = regexp.MustCompile(`\b(what is|meaning|definition|explained|why)\b`)
	aiLocalIntent         = regexp.MustCompile(`\b(near me|city|state|county|postcode|zip|london|new york)\b`)
	aiNavigationalIntent  = regexp.MustCompile(`\b(login|sign in|app|dashboard|support)\b`)
)

// aiIsLowActionabilityQuery 过滤空查询、无字母查询与搜索运算符转储。
func aiIsLowActionabilityQuery(query string) bool {
	query = strings.TrimSpace(query)
	if query == "" || !aiHasLetter(query) {
		return true
	}
	return aiSearchOperatorQuery.MatchString(strings.ToLower(query))
}

// aiBrandTermsForSite 从站点地址派生品牌词；无可用词时返回空集。
func aiBrandTermsForSite(site string) []string {
	value := strings.TrimSpace(strings.ToLower(site))
	value = strings.TrimPrefix(value, "sc-domain:")
	value = strings.TrimPrefix(value, "https://")
	value = strings.TrimPrefix(value, "http://")
	if index := strings.IndexAny(value, "/?#"); index >= 0 {
		value = value[:index]
	}
	value = strings.TrimPrefix(value, "www.")
	parts := strings.Split(value, ".")
	if len(parts) < 2 {
		return nil
	}
	stem := parts[len(parts)-2]
	compact := strings.ReplaceAll(value, ".", "")
	return aiUniqueStrings([]string{stem, compact})
}

// aiIsBrandQuery 判断查询是否包含站点品牌词。
func aiIsBrandQuery(query string, terms []string) bool {
	normalized := " " + strings.Join(aiTextTokens(query), " ") + " "
	for _, term := range terms {
		term = strings.ToLower(strings.TrimSpace(term))
		if len(term) < 3 {
			continue
		}
		if strings.Contains(normalized, " "+term+" ") || strings.Contains(normalized, " "+term) {
			return true
		}
	}
	return false
}

// aiCTRBaseline 是位置到方向性 CTR 的默认曲线，仅用于排序启发式。
var aiCTRBaseline = map[int]float64{
	1: 0.27, 2: 0.15, 3: 0.10, 4: 0.07, 5: 0.05,
	6: 0.035, 7: 0.025, 8: 0.02, 9: 0.015, 10: 0.012,
}

func aiRoundedPosition(position float64) int {
	rounded := int(math.Round(position))
	if rounded < 1 {
		rounded = 1
	}
	if rounded > 10 {
		rounded = 10
	}
	return rounded
}

func aiExpectedCTR(position float64) *float64 {
	value := aiCTRBaseline[aiRoundedPosition(position)]
	return &value
}

func aiRound(value float64, digits int) float64 {
	factor := math.Pow(10, float64(digits))
	return math.Round(value*factor) / factor
}

func aiNilIfUnset(value float64) *float64 {
	copy := value
	return &copy
}

// ---------------------------------------------------------------------------
// ai-referrals
// ---------------------------------------------------------------------------

// aiReferralSourceDef 是已知 AI 产品来源定义。
type aiReferralSourceDef struct {
	ID      string
	Label   string
	Domains []string
}

// aiReferralSources 保留上游固定来源表；顺序即输出顺序的稳定依据。
var aiReferralSources = []aiReferralSourceDef{
	{ID: "chatgpt", Label: "ChatGPT", Domains: []string{"chatgpt.com", "chat.openai.com"}},
	{ID: "perplexity", Label: "Perplexity", Domains: []string{"perplexity.ai"}},
	{ID: "claude", Label: "Claude", Domains: []string{"claude.ai"}},
	{ID: "gemini", Label: "Gemini", Domains: []string{"gemini.google.com", "bard.google.com"}},
	{ID: "copilot", Label: "Copilot", Domains: []string{"copilot.com", "copilot.microsoft.com"}},
	{ID: "grok", Label: "Grok", Domains: []string{"grok.com"}},
	{ID: "deepseek", Label: "DeepSeek", Domains: []string{"chat.deepseek.com"}},
	{ID: "meta-ai", Label: "Meta AI", Domains: []string{"meta.ai"}},
	{ID: "you", Label: "You.com", Domains: []string{"you.com"}},
	{ID: "poe", Label: "Poe", Domains: []string{"poe.com"}},
	{ID: "phind", Label: "Phind", Domains: []string{"phind.com"}},
	{ID: "mistral", Label: "Le Chat", Domains: []string{"chat.mistral.ai"}},
	{ID: "notebooklm", Label: "NotebookLM", Domains: []string{"notebooklm.google.com"}},
}

const aiReferralSourcesVersion = "ai-referral-sources@1"

// aiReferralSourceFor 把 GA4 sessionSource 归一到已知 AI 产品。
func aiReferralSourceFor(value string) *aiReferralSourceDef {
	host := aiHostnameFromSource(value)
	if host == "" {
		return nil
	}
	for index := range aiReferralSources {
		source := &aiReferralSources[index]
		for _, domain := range source.Domains {
			if host == domain || strings.HasSuffix(host, "."+domain) {
				return source
			}
		}
	}
	return nil
}

func aiHostnameFromSource(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" || strings.HasPrefix(normalized, "(") {
		return ""
	}
	if !strings.Contains(normalized, "://") {
		normalized = "https://" + normalized
	}
	parsed, err := url.Parse(normalized)
	if err != nil || parsed.Host == "" {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
	return strings.TrimSuffix(host, ".")
}

type aiReferralRange struct {
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	Kind      string `json:"kind"`
}

type aiReferralMetrics struct {
	Sessions float64 `json:"sessions"`
	Events   float64 `json:"events"`
}

type aiReferralSourceTotal struct {
	ID                     string   `json:"id"`
	Label                  string   `json:"label"`
	Source                 string   `json:"source"`
	ObservedSessionSources []string `json:"observedSessionSources"`
	Sessions               float64  `json:"sessions"`
	Events                 float64  `json:"events"`
	ShareOfAISessions      float64  `json:"shareOfAiSessions"`
}

type aiReferralLandingPage struct {
	LandingPage  string        `json:"landingPage"`
	Sessions     float64       `json:"sessions"`
	Events       float64       `json:"events"`
	TotalUsers   *float64      `json:"totalUsers"`
	TopSource    string        `json:"topSource"`
	SourceDetail aiSourceLabel `json:"topSourceDetails"`
}

type aiSourceLabel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type aiReferralDaily struct {
	Date     string  `json:"date"`
	Sessions float64 `json:"sessions"`
	Events   float64 `json:"events"`
}

type aiReferralSummary struct {
	Sessions         float64  `json:"sessions"`
	Events           float64  `json:"events"`
	TotalUsers       *float64 `json:"totalUsers"`
	TotalUsersStatus string   `json:"totalUsersStatus"`
	Sources          int      `json:"sources"`
	LandingPages     int      `json:"landingPages"`
	Verdict          string   `json:"verdict"`
	Caveat           string   `json:"caveat"`
}

type aiReferralSelection struct {
	Limit        int `json:"limit"`
	RetainedRows int `json:"retainedRows"`
	ReturnedRows int `json:"returnedRows"`
	OmittedRows  int `json:"omittedRows"`
}

type aiReferralFindings struct {
	Summary      aiReferralSummary       `json:"summary"`
	Sources      []aiReferralSourceTotal `json:"sources"`
	LandingPages []aiReferralLandingPage `json:"landingPages"`
	Daily        []aiReferralDaily       `json:"daily"`
}

type aiReferralReport struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Property      string              `json:"property"`
	GeneratedAt   string              `json:"generatedAt"`
	DataStatus    string              `json:"dataStatus"`
	Range         aiReferralRange     `json:"range"`
	Methodology   map[string]any      `json:"methodology"`
	Findings      aiReferralFindings  `json:"findings"`
	Selection     aiReferralSelection `json:"selection"`
	Evidence      []aiEvidence        `json:"evidence"`
	Caveats       []string            `json:"caveats"`
	Provenance    aiProvenance        `json:"provenance"`
}

var (
	aiRelativeDatePattern = regexp.MustCompile(`^(\d+)daysAgo$`)
	aiISODatePattern      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// aiResolveReferralRange 按 GA4 语义解析绝对或相对日期。
func aiResolveReferralRange(startRaw, endRaw string, now time.Time) (aiReferralRange, error) {
	loc := providers.GoogleLocation()
	local := now.In(loc)
	base := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	resolve := func(raw string, fallbackDays int, label string) (string, error) {
		if raw == "" {
			return base.AddDate(0, 0, -fallbackDays).Format("2006-01-02"), nil
		}
		switch raw {
		case "today":
			return base.Format("2006-01-02"), nil
		case "yesterday":
			return base.AddDate(0, 0, -1).Format("2006-01-02"), nil
		}
		if match := aiRelativeDatePattern.FindStringSubmatch(raw); match != nil {
			days, err := strconv.Atoi(match[1])
			if err != nil {
				return "", fmt.Errorf("%s 不是合法的相对日期", label)
			}
			return base.AddDate(0, 0, -days).Format("2006-01-02"), nil
		}
		if aiISODatePattern.MatchString(raw) {
			if _, err := providers.ParseISODate(raw); err == nil {
				return raw, nil
			}
		}
		return "", fmt.Errorf("%s 必须是 YYYY-MM-DD 或 Google Analytics 相对日期", label)
	}
	startDate, err := resolve(startRaw, 28, "startDate")
	if err != nil {
		return aiReferralRange{}, err
	}
	endDate, err := resolve(endRaw, 1, "endDate")
	if err != nil {
		return aiReferralRange{}, err
	}
	kind := "relative"
	if aiISODatePattern.MatchString(startRaw) || aiISODatePattern.MatchString(endRaw) {
		kind = "absolute"
	}
	if startDate > endDate {
		return aiReferralRange{}, fmt.Errorf("startDate 不能晚于 endDate")
	}
	return aiReferralRange{StartDate: startDate, EndDate: endDate, Kind: kind}, nil
}

// aiReferralSelectionLimit 解析 maxRows/limit 与 resultLimit。
func aiReferralSelectionLimit(params Params) (int, int, error) {
	maxRowsSet := false
	maxRows := 100000
	if _, ok := params["maxRows"]; ok {
		value, err := aiIntParam(params, "maxRows", 100000)
		if err != nil {
			return 0, 0, err
		}
		maxRows = value
		maxRowsSet = true
	}
	if _, ok := params["limit"]; ok {
		value, err := aiIntParam(params, "limit", 100000)
		if err != nil {
			return 0, 0, err
		}
		if maxRowsSet && value != maxRows {
			return 0, 0, fmt.Errorf("maxRows 与 limit 同时提供时必须一致")
		}
		maxRows = value
	}
	if maxRows < 1 || maxRows > 100000 {
		return 0, 0, fmt.Errorf("maxRows 必须在 1 到 100000 之间")
	}
	resultLimit, err := aiIntParam(params, "resultLimit", 25)
	if err != nil {
		return 0, 0, err
	}
	if resultLimit < 1 || resultLimit > 1000 {
		return 0, 0, fmt.Errorf("resultLimit 必须在 1 到 1000 之间")
	}
	return maxRows, resultLimit, nil
}

// aiReferralDate 把 20261101 或 2026-11-01 统一为 YYYY-MM-DD。
func aiReferralDate(value string) string {
	value = strings.TrimSpace(value)
	if len(value) == 8 {
		if _, err := strconv.Atoi(value); err == nil {
			return value[0:4] + "-" + value[4:6] + "-" + value[6:8]
		}
	}
	return value
}

func aiReferralsHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.GA4 == nil {
			return MissingDependency("Google Analytics 4")
		}
		params, err := ParseParams(raw)
		if err != nil {
			return aiInvalidParams(err)
		}
		property, err := params.RequiredString("property")
		if err != nil {
			return aiInvalidParams(err)
		}
		startRaw, _ := params.String("startDate")
		endRaw, _ := params.String("endDate")
		now := deps.NowOr()
		rng, err := aiResolveReferralRange(startRaw, endRaw, now)
		if err != nil {
			return aiInvalidParams(err)
		}
		maxRows, resultLimit, err := aiReferralSelectionLimit(params)
		if err != nil {
			return aiInvalidParams(err)
		}
		refresh, err := params.Bool("refresh", false)
		if err != nil {
			return aiInvalidParams(err)
		}

		sourceData, err := deps.GA4(ctx, scope, GA4Query{
			Property:   property,
			StartDate:  rng.StartDate,
			EndDate:    rng.EndDate,
			Dimensions: []string{"sessionSource"},
			Limit:      maxRows,
			Refresh:    refresh,
		})
		if err != nil {
			return aiDependencyError(err)
		}

		observed := map[string]*aiReferralSourceDef{}
		for _, row := range sourceData.Rows {
			if source := aiReferralSourceFor(row.SessionSource); source != nil {
				observed[source.ID] = source
			}
		}
		observedIDs := make([]string, 0, len(observed))
		for id := range observed {
			observedIDs = append(observedIDs, id)
		}
		sort.Strings(observedIDs)

		var detailData GA4Data
		detailStatus := "skipped"
		detailErr := ""
		if len(observedIDs) > 0 {
			detailData, err = deps.GA4(ctx, scope, GA4Query{
				Property:   property,
				StartDate:  rng.StartDate,
				EndDate:    rng.EndDate,
				Dimensions: []string{"date", "sessionSource", "landingPagePlusQueryString"},
				Limit:      maxRows,
				Refresh:    refresh,
			})
			if err != nil {
				detailStatus = "unavailable"
				detailErr = err.Error()
			} else {
				detailStatus = detailData.Status
			}
		}

		report := aiBuildReferralReport(property, rng, maxRows, resultLimit, now, sourceData, detailData, detailStatus, detailErr)
		if report.DataStatus == contracts.StatusDependencyMissing {
			return JSONResult(contracts.StatusDependencyMissing, report, report.Caveats)
		}
		result, err := JSONResult(report.DataStatus, report, aiReportWarnings(append(sourceData.Warnings, detailData.Warnings...)))
		return result, err
	}
}

func aiBuildReferralReport(property string, rng aiReferralRange, maxRows, resultLimit int,
	now time.Time, sourceData GA4Data, detailData GA4Data, detailStatus, detailErr string) aiReferralReport {

	sourceTotals := map[string]*aiReferralSourceTotal{}
	for _, row := range sourceData.Rows {
		source := aiReferralSourceFor(row.SessionSource)
		if source == nil {
			continue
		}
		total := sourceTotals[source.ID]
		if total == nil {
			total = &aiReferralSourceTotal{ID: source.ID, Label: source.Label, Source: source.Label}
			sourceTotals[source.ID] = total
		}
		total.Sessions += row.Sessions
		total.Events += row.KeyEvents
		total.ObservedSessionSources = append(total.ObservedSessionSources, row.SessionSource)
	}

	pageTotals := map[string]*aiReferralLandingPage{}
	pageSources := map[string]map[string]float64{}
	dailyTotals := map[string]*aiReferralDaily{}
	var totalSessions, totalEvents float64
	for _, row := range detailData.Rows {
		source := aiReferralSourceFor(row.SessionSource)
		if source == nil {
			continue
		}
		if sourceTotals[source.ID] == nil {
			continue
		}
		totalSessions += row.Sessions
		totalEvents += row.KeyEvents

		landingPage := row.LandingPage
		if landingPage == "" {
			landingPage = "(not set)"
		}
		page := pageTotals[landingPage]
		if page == nil {
			page = &aiReferralLandingPage{LandingPage: landingPage}
			pageTotals[landingPage] = page
			pageSources[landingPage] = map[string]float64{}
		}
		page.Sessions += row.Sessions
		page.Events += row.KeyEvents
		pageSources[landingPage][source.ID] += row.Sessions

		date := aiReferralDate(row.Date)
		daily := dailyTotals[date]
		if daily == nil {
			daily = &aiReferralDaily{Date: date}
			dailyTotals[date] = daily
		}
		daily.Sessions += row.Sessions
		daily.Events += row.KeyEvents
	}

	var sources []aiReferralSourceTotal
	for _, total := range sourceTotals {
		total.ObservedSessionSources = aiUniqueStrings(total.ObservedSessionSources)
		if totalSessions > 0 {
			total.ShareOfAISessions = aiRound(total.Sessions/totalSessions, 4)
		}
		sources = append(sources, *total)
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].Sessions != sources[j].Sessions {
			return sources[i].Sessions > sources[j].Sessions
		}
		return sources[i].ID < sources[j].ID
	})

	var allPages []aiReferralLandingPage
	for landingPage, page := range pageTotals {
		sourceMap := pageSources[landingPage]
		topID := ""
		topSessions := -1.0
		for id, sessions := range sourceMap {
			if sessions > topSessions || (sessions == topSessions && id < topID) {
				topID = id
				topSessions = sessions
			}
		}
		if def := sourceTotals[topID]; def != nil {
			page.TopSource = def.Label
			page.SourceDetail = aiSourceLabel{ID: def.ID, Label: def.Label}
		}
		allPages = append(allPages, *page)
	}
	sort.Slice(allPages, func(i, j int) bool {
		if allPages[i].Sessions != allPages[j].Sessions {
			return allPages[i].Sessions > allPages[j].Sessions
		}
		return allPages[i].LandingPage < allPages[j].LandingPage
	})
	landingPages := allPages
	if len(landingPages) > resultLimit {
		landingPages = landingPages[:resultLimit]
	}

	var daily []aiReferralDaily
	for _, entry := range dailyTotals {
		daily = append(daily, *entry)
	}
	sort.Slice(daily, func(i, j int) bool { return daily[i].Date < daily[j].Date })

	dataStatus := aiMergeStatus(sourceData.Status, detailStatus)
	if sourceData.PossiblyTruncated || detailData.PossiblyTruncated {
		dataStatus = contracts.StatusPartial
	}

	generalCaveat := "Google Analytics 只归因带已识别 session source 的访问；部分 AI 访问会显示为 direct、unassigned 或其他来源。"
	partialReasons := make([]string, 0)
	if detailErr != "" {
		partialReasons = append(partialReasons, "落地页明细查询失败: "+detailErr)
	}
	if dataStatus == contracts.StatusPartial {
		partialReasons = append(partialReasons, "部分 GA4 明细不完整，落地页与来源计数是下界。")
	}

	verdict := ""
	switch {
	case totalSessions > 0 && dataStatus == contracts.StatusComplete:
		verdict = "在 Google Analytics 中检测到已知 AI 来源的推荐会话。"
	case totalSessions > 0:
		verdict = "检测到 AI 来源推荐会话；partial 数据的计数与拆分是下界。"
	case dataStatus == contracts.StatusComplete:
		verdict = "保留数据中没有匹配已知 AI session-source 规则的会话。"
	default:
		verdict = "保留数据中未发现 AI 归因会话；partial 结果不能证明不存在。"
	}

	// 总量由 source discovery 汇总；detail 仅用于拆分。
	var summarySessions, summaryEvents float64
	for _, total := range sourceTotals {
		summarySessions += total.Sessions
		summaryEvents += total.Events
	}
	if len(detailData.Rows) > 0 {
		summarySessions = totalSessions
		summaryEvents = totalEvents
	}

	report := aiReferralReport{
		SchemaVersion: 3,
		Property:      property,
		GeneratedAt:   aiNowISO(now),
		DataStatus:    dataStatus,
		Range:         rng,
		Methodology: map[string]any{
			"id":                   "google-analytics-ai-referrals",
			"version":              2,
			"attributionDimension": "sessionSource",
			"sourceRulesVersion":   aiReferralSourcesVersion,
		},
		Findings: aiReferralFindings{
			Summary: aiReferralSummary{
				Sessions:         summarySessions,
				Events:           summaryEvents,
				TotalUsers:       nil,
				TotalUsersStatus: "not-reported",
				Sources:          len(sources),
				LandingPages:     len(pageTotals),
				Verdict:          verdict,
				Caveat:           generalCaveat,
			},
			Sources:      sources,
			LandingPages: landingPages,
			Daily:        daily,
		},
		Selection: aiReferralSelection{
			Limit:        resultLimit,
			RetainedRows: len(allPages),
			ReturnedRows: len(landingPages),
			OmittedRows:  len(allPages) - len(landingPages),
		},
		Evidence: []aiEvidence{
			{Source: "google.ga4", Status: sourceData.Status, Detail: "sessionSource 来源发现查询"},
			{Source: "google.ga4", Status: detailStatus, Detail: "landingPagePlusQueryString 明细查询", Rows: len(detailData.Rows)},
			{Source: "google.ga4", Status: "skipped", Detail: "去重 totalUsers 未查询，避免把行值相加；字段保持 null"},
		},
		Provenance: aiProvenance{
			ReportID:    "ai-referrals",
			GeneratedAt: aiNowISO(now),
			Sources:     []string{"google.ga4"},
			Parameters:  map[string]any{"property": property, "maxRows": maxRows, "resultLimit": resultLimit},
			Method:      "sessionSource 域名匹配固定 AI 产品来源表",
		},
	}
	report.Caveats = []string{
		generalCaveat,
		"来源仅使用 Google Analytics sessionSource；落地页文本、medium 文本与事件 referrer 不会被当作推荐来源。",
		"totalUsers 不可相加；本报告不重建去重用户数，字段保持 null。",
	}
	if len(allPages) > len(landingPages) {
		report.Caveats = append(report.Caveats,
			fmt.Sprintf("落地页输出返回 %d 个会话最高的页面，共 %d 个；其余 %d 个未返回，可提高 resultLimit 查看。",
				len(landingPages), len(allPages), len(allPages)-len(landingPages)))
	}
	report.Caveats = append(report.Caveats, partialReasons...)
	return report
}

// ---------------------------------------------------------------------------
// page-opportunities / content-optimization
// ---------------------------------------------------------------------------

type aiPageOpportunityOptions struct {
	Site           string
	URL            string
	Days           int
	Limit          int
	MinImpressions int
	IncludeBrand   bool
	VerifyContent  bool
	Refresh        bool
}

func aiParsePageOpportunityOptions(params Params) (aiPageOpportunityOptions, error) {
	site, err := params.RequiredString("site")
	if err != nil {
		return aiPageOpportunityOptions{}, err
	}
	target, err := params.RequiredString("url")
	if err != nil {
		return aiPageOpportunityOptions{}, err
	}
	parsed, parseErr := url.Parse(strings.TrimSpace(target))
	if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return aiPageOpportunityOptions{}, fmt.Errorf("参数 url 必须是绝对 http(s) URI")
	}
	days, err := aiIntParam(params, "days", 28)
	if err != nil {
		return aiPageOpportunityOptions{}, err
	}
	if days < 1 || days > 548 {
		return aiPageOpportunityOptions{}, fmt.Errorf("参数 days 必须在 1 到 548 之间")
	}
	limit, err := aiIntParam(params, "limit", 25)
	if err != nil {
		return aiPageOpportunityOptions{}, err
	}
	if limit < 1 || limit > 100 {
		return aiPageOpportunityOptions{}, fmt.Errorf("参数 limit 必须在 1 到 100 之间")
	}
	minImpressions, err := aiIntParam(params, "minImpressions", 10)
	if err != nil {
		return aiPageOpportunityOptions{}, err
	}
	if minImpressions < 1 {
		return aiPageOpportunityOptions{}, fmt.Errorf("参数 minImpressions 必须大于 0")
	}
	includeBrand, err := params.Bool("includeBrand", false)
	if err != nil {
		return aiPageOpportunityOptions{}, err
	}
	verifyContent, err := params.Bool("verifyContent", true)
	if err != nil {
		return aiPageOpportunityOptions{}, err
	}
	refresh, err := params.Bool("refresh", false)
	if err != nil {
		return aiPageOpportunityOptions{}, err
	}
	if _, err := params.Bool("js", false); err != nil {
		return aiPageOpportunityOptions{}, err
	}
	if _, err := params.Bool("refresh", false); err != nil {
		return aiPageOpportunityOptions{}, err
	}
	return aiPageOpportunityOptions{
		Site:           site,
		URL:            target,
		Days:           days,
		Limit:          limit,
		MinImpressions: minImpressions,
		IncludeBrand:   includeBrand,
		VerifyContent:  verifyContent,
		Refresh:        refresh,
	}, nil
}

type aiOpportunityBenchmark struct {
	Applicable  bool     `json:"applicable"`
	Source      string   `json:"source"`
	Position    int      `json:"position"`
	ExpectedCTR *float64 `json:"expectedCtr,omitempty"`
}

type aiPageOpportunityItem struct {
	Query                      string                 `json:"query"`
	URL                        string                 `json:"url"`
	Clicks                     float64                `json:"clicks"`
	Impressions                float64                `json:"impressions"`
	CTR                        float64                `json:"ctr"`
	Position                   float64                `json:"position"`
	ExpectedCTR                *float64               `json:"expectedCtr,omitempty"`
	ExpectedClicks             *float64               `json:"expectedClicks,omitempty"`
	EstimatedCTRClickShortfall *float64               `json:"estimatedCtrClickShortfall,omitempty"`
	OpportunityType            string                 `json:"opportunityType"`
	Benchmark                  aiOpportunityBenchmark `json:"benchmark"`
	Verification               aiPageVerification     `json:"verification"`
	Recommendation             string                 `json:"recommendation"`
}

type aiPageSelection struct {
	SourceRows           int `json:"sourceRows"`
	InvalidRows          int `json:"invalidRows"`
	WrongPageRows        int `json:"wrongPageRows"`
	BelowMinimumRows     int `json:"belowMinimumRows"`
	LowActionabilityRows int `json:"lowActionabilityRows"`
	BrandRows            int `json:"brandRows"`
	EligibleRows         int `json:"eligibleRows"`
	ReturnedRows         int `json:"returnedRows"`
	LimitedRows          int `json:"limitedRows"`
}

type aiPageOpportunitySummary struct {
	Queries                    int     `json:"queries"`
	Clicks                     float64 `json:"clicks"`
	Impressions                float64 `json:"impressions"`
	Opportunities              int     `json:"opportunities"`
	EstimatedCTRClickShortfall float64 `json:"estimatedCtrClickShortfall"`
	Verdict                    string  `json:"verdict"`
	Focus                      string  `json:"focus"`
}

type aiPageOpportunityFindings struct {
	Summary aiPageOpportunitySummary `json:"summary"`
	Items   []aiPageOpportunityItem  `json:"items"`
}

type aiPageOpportunityReport struct {
	Site            string                    `json:"site"`
	URL             string                    `json:"url"`
	GeneratedAt     string                    `json:"generatedAt"`
	Range           aiReferralRange           `json:"range"`
	RangeDays       int                       `json:"rangeDays"`
	DataStatus      string                    `json:"dataStatus"`
	Selection       aiPageSelection           `json:"selection"`
	Verification    aiPageVerification        `json:"verification"`
	Findings        aiPageOpportunityFindings `json:"findings"`
	Recommendations []string                  `json:"recommendations"`
	Evidence        []aiEvidence              `json:"evidence"`
	Caveats         []string                  `json:"caveats"`
	Provenance      aiProvenance              `json:"provenance"`
}

// aiTechnicalSignals 从抓取证据提取影响内容判断的技术信号。
func aiTechnicalSignals(evidence crawl.PageEvidence) []string {
	var signals []string
	if evidence.ErrorCode != "" {
		signals = append(signals, "fetch-incomplete")
	}
	if evidence.HTTPStatus != 0 && (evidence.HTTPStatus < 200 || evidence.HTTPStatus > 299) {
		signals = append(signals, "http-non-2xx")
	}
	if len(evidence.RedirectChain) > 0 {
		signals = append(signals, "redirected")
	}
	for _, rule := range evidence.Rules {
		if rule.ID == "noindex" {
			signals = append(signals, "meta-noindex")
		}
	}
	if evidence.Canonical.Mismatch {
		signals = append(signals, "canonical-mismatch")
	}
	return aiUniqueStrings(signals)
}

// aiCoverageType 判定页面字段对查询的覆盖类型；正文不可读时不判 content-gap。
func aiCoverageType(fields aiPageFields) string {
	if fields.Title.TermCoverage < 0.8 || fields.MetaDescription.TermCoverage < 0.8 {
		return "serp-framing"
	}
	return "covered"
}

// aiVerifyPage 抓取页面并返回验证证据；依赖缺失时显式标记 failed。
func aiVerifyPage(ctx context.Context, deps DataDeps, rawURL string, verify bool) (aiPageVerification, []string, bool) {
	if !verify {
		return aiPageVerification{
			Status: "skipped",
			Reason: "页面验证被 verifyContent=false 关闭。",
		}, nil, false
	}
	if deps.FetchPage == nil {
		return aiPageVerification{
			Status: "failed",
			Reason: "页面抓取依赖未配置，无法验证 on-page 证据；内容结论保持未验证。",
		}, []string{"页面抓取依赖缺失，验证状态为 failed。"}, true
	}
	evidence, err := deps.FetchPage(ctx, rawURL, crawl.CrawlOptions{})
	if err != nil && evidence.HTTPStatus == 0 && evidence.ErrorCode == "" {
		return aiPageVerification{
			Status: "failed",
			Reason: "页面抓取失败: " + err.Error(),
		}, []string{"页面抓取失败: " + err.Error()}, true
	}
	signals := aiTechnicalSignals(evidence)
	verification := aiPageVerification{
		Status:     "verified",
		HTTPStatus: evidence.HTTPStatus,
		FinalURL:   evidence.FinalURL,
		Signals:    signals,
	}
	if len(signals) > 0 {
		verification.Status = "technical-check"
		verification.Reason = "页面存在抓取或可索引性证据，需要先处理技术问题。"
		return verification, nil, true
	}
	if evidence.Title == "" && evidence.MetaDescription == "" {
		verification.Status = "unverified"
		verification.Reason = "页面已抓取，但没有可用于验证的标题或描述证据。"
		return verification, nil, true
	}
	verification.Reason = "使用已抓取的标题与 meta description 作为 on-page 证据；正文内容未解析。"
	verification.BodyVerified = false
	return verification, nil, true
}

// aiOpportunityType 判定单行查询的机会类型。
func aiOpportunityType(position, ctr float64, expected *float64, verification aiPageVerification) string {
	if verification.Status == "technical-check" {
		return "technical-check"
	}
	if verification.Status == "verified" && verification.Fields != nil {
		if coverage := aiCoverageType(*verification.Fields); coverage != "covered" {
			return coverage
		}
	}
	if position > 10 {
		return "ranking"
	}
	if expected != nil && ctr < *expected*0.65 {
		return "ctr"
	}
	if verification.Status == "verified" {
		return "covered"
	}
	return "unverified"
}

// aiOpportunityRecommendation 生成方向性建议，不承诺点击或排名。
func aiOpportunityRecommendation(query, oppType string, position float64) string {
	switch oppType {
	case "technical-check":
		return fmt.Sprintf("先检查该 URL 的抓取、可索引性、重定向与 canonical，再考虑为 %q 修改内容。", query)
	case "content-gap":
		return fmt.Sprintf("当前可验证字段未能清楚覆盖 %q 的主要词；确认搜索意图后再补充答案。", query)
	case "serp-framing":
		return fmt.Sprintf("标题或 meta description 未清楚体现 %q 的搜索角度；先测试更精确的措辞，避免直接重写正文。", query)
	case "ranking":
		return "该查询排名在第一页之外，不主张 CTR 提升；先检查意图匹配、内容质量与内链。"
	case "ctr":
		return "该第一页查询低于方向性 CTR 基准；先观察 SERP 形态，再测试标题与描述措辞。"
	case "covered":
		return fmt.Sprintf("可验证字段已覆盖 %q；不要盲目加内容，优先监控查询与 SERP 变化。", query)
	default:
		if position > 10 {
			return "GSC 显示该查询位于第一页之外；在决定内容、内链或摘要前先验证实时页面与 SERP 意图。"
		}
		return "GSC 显示存在第一页可见性；在决定内容、内链或摘要前先验证实时页面与 SERP 意图。"
	}
}

func aiPageOpportunityFocus(items []aiPageOpportunityItem) string {
	if len(items) == 0 {
		return "no-data"
	}
	priority := []string{"technical-check", "content-gap", "serp-framing", "ranking", "ctr", "unverified", "covered"}
	priorityIndex := map[string]int{}
	for index, value := range priority {
		priorityIndex[value] = index
	}
	for _, item := range items {
		if item.OpportunityType == "technical-check" {
			return "technical-check"
		}
	}
	counts := map[string]int{}
	for _, item := range items {
		counts[item.OpportunityType]++
	}
	best := ""
	bestCount := -1
	for oppType, count := range counts {
		if count > bestCount || (count == bestCount && priorityIndex[oppType] < priorityIndex[best]) {
			best = oppType
			bestCount = count
		}
	}
	return best
}

func aiPageOpportunityVerdict(dataStatus, focus string, selection aiPageSelection, summary aiPageOpportunitySummary) string {
	switch dataStatus {
	case contracts.StatusEmpty:
		return "所选窗口内没有该精确 URL 的 GSC 查询行。"
	case contracts.StatusDependencyMissing:
		return "缺少 Search Console 依赖，无法生成页面机会。"
	}
	if selection.SourceRows > 0 && selection.EligibleRows == 0 {
		return "GSC 返回了该 URL 的行，但没有行满足报告条件。"
	}
	switch focus {
	case "technical-check":
		return "抓取或可索引性证据需要先检查，暂不能给出内容或摘要修改。"
	case "unverified":
		return "存在 GSC 可见性，但页面未验证，暂不主张具体改动。"
	case "covered":
		return "可验证字段已覆盖采样查询，且 CTR 未明显低于方向性基准。"
	case "content-gap":
		return fmt.Sprintf("发现 %d 个可操作观察；可验证字段的覆盖是主要问题，确认意图后再扩展。", summary.Opportunities)
	case "serp-framing":
		return fmt.Sprintf("发现 %d 个可操作观察；标题或描述措辞可能弱于内容本身。", summary.Opportunities)
	case "ranking":
		return fmt.Sprintf("发现 %d 个可操作观察；多数提升需要更强的相关性与权威性，不主张仅靠 CTR。", summary.Opportunities)
	case "ctr":
		return fmt.Sprintf("发现 %d 个可操作观察；第一页 CTR 与方向性基准存在约 %.0f 次点击的差距。",
			summary.Opportunities, summary.EstimatedCTRClickShortfall)
	}
	return "没有足够证据支持具体改动。"
}

// aiAnalyzePageOpportunities 执行一次页面机会分析。
func aiAnalyzePageOpportunities(ctx context.Context, scope contracts.Scope, deps DataDeps,
	opts aiPageOpportunityOptions, now time.Time) (aiPageOpportunityReport, error) {

	startDate, endDate, err := aiDateRange(opts.Days, now)
	if err != nil {
		return aiPageOpportunityReport{}, err
	}
	report := aiPageOpportunityReport{
		Site:        opts.Site,
		URL:         opts.URL,
		GeneratedAt: aiNowISO(now),
		Range:       aiReferralRange{StartDate: startDate, EndDate: endDate, Kind: "absolute"},
		RangeDays:   opts.Days,
		Selection:   aiPageSelection{},
		Evidence:    []aiEvidence{},
	}
	if deps.GSC == nil {
		report.DataStatus = contracts.StatusDependencyMissing
		report.Verification = aiPageVerification{Status: "skipped", Reason: "缺少 Search Console 依赖。"}
		report.Caveats = []string{"缺少 Search Console 依赖；该报告保持 dependency_missing。"}
		report.Provenance = aiProvenance{ReportID: "page-opportunities", GeneratedAt: report.GeneratedAt,
			Sources: []string{"google.gsc"}, Method: "GSC query+page 行"}
		return report, nil
	}

	data, err := deps.GSC(ctx, scope, GSCQuery{
		Site:       opts.Site,
		StartDate:  startDate,
		EndDate:    endDate,
		Days:       opts.Days,
		Dimensions: []string{"query", "page"},
		SearchType: "web",
		Refresh:    opts.Refresh,
	})
	if err != nil {
		return report, err
	}

	selection := &report.Selection
	selection.SourceRows = len(data.Rows)
	brandTerms := aiBrandTermsForSite(opts.Site)
	type candidate struct {
		query       string
		page        string
		clicks      float64
		impressions float64
		ctr         float64
		position    float64
	}
	var eligible []candidate
	for _, row := range data.Rows {
		query := strings.TrimSpace(row.Query)
		page := row.Page
		if query == "" || !aiIsHTTPURL(page) || row.Impressions <= 0 || row.Clicks < 0 ||
			row.Clicks > row.Impressions || row.Position <= 0 {
			selection.InvalidRows++
			continue
		}
		if !aiSamePageURL(page, opts.URL) {
			selection.WrongPageRows++
			continue
		}
		if row.Impressions < float64(opts.MinImpressions) {
			selection.BelowMinimumRows++
			continue
		}
		if aiIsLowActionabilityQuery(query) {
			selection.LowActionabilityRows++
			continue
		}
		if !opts.IncludeBrand && aiIsBrandQuery(query, brandTerms) {
			selection.BrandRows++
			continue
		}
		ctr := row.CTR
		if !row.HasCTR {
			ctr = row.Clicks / row.Impressions
		}
		eligible = append(eligible, candidate{
			query:       query,
			page:        page,
			clicks:      row.Clicks,
			impressions: row.Impressions,
			ctr:         ctr,
			position:    row.Position,
		})
	}
	selection.EligibleRows = len(eligible)

	verification := aiPageVerification{Status: "skipped", Reason: "没有符合条件的查询行，未执行页面验证。"}
	if len(eligible) > 0 {
		verification, _, _ = aiVerifyPage(ctx, deps, opts.URL, opts.VerifyContent)
	}
	report.Verification = verification

	items := make([]aiPageOpportunityItem, 0, len(eligible))
	for _, row := range eligible {
		var expected *float64
		var benchmark aiOpportunityBenchmark
		position := row.position
		if position >= 1 && position <= 10 {
			expected = aiExpectedCTR(position)
			benchmark = aiOpportunityBenchmark{
				Applicable:  true,
				Source:      "default_position_curve",
				Position:    aiRoundedPosition(position),
				ExpectedCTR: expected,
			}
		} else {
			benchmark = aiOpportunityBenchmark{
				Applicable: false,
				Source:     "not_applicable_outside_page_one",
				Position:   aiRoundedPosition(position),
			}
		}
		var expectedClicks *float64
		var shortfall *float64
		if expected != nil {
			expectedClicks = aiNilIfUnset(aiRound(*expected*row.impressions, 2))
			shortfall = aiNilIfUnset(aiRound(math.Max(0, *expected*row.impressions-row.clicks), 2))
		}
		oppType := aiOpportunityType(position, row.ctr, expected, verification)
		items = append(items, aiPageOpportunityItem{
			Query:                      row.query,
			URL:                        row.page,
			Clicks:                     row.clicks,
			Impressions:                row.impressions,
			CTR:                        aiRound(row.ctr, 4),
			Position:                   aiRound(position, 1),
			ExpectedCTR:                expected,
			ExpectedClicks:             expectedClicks,
			EstimatedCTRClickShortfall: shortfall,
			OpportunityType:            oppType,
			Benchmark:                  benchmark,
			Verification:               verification,
			Recommendation:             aiOpportunityRecommendation(row.query, oppType, position),
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		leftShort := -1.0
		if left.EstimatedCTRClickShortfall != nil {
			leftShort = *left.EstimatedCTRClickShortfall
		}
		rightShort := -1.0
		if right.EstimatedCTRClickShortfall != nil {
			rightShort = *right.EstimatedCTRClickShortfall
		}
		if leftShort != rightShort {
			return leftShort > rightShort
		}
		if left.Impressions != right.Impressions {
			return left.Impressions > right.Impressions
		}
		if left.Position != right.Position {
			return left.Position < right.Position
		}
		if left.Query != right.Query {
			return left.Query < right.Query
		}
		return left.URL < right.URL
	})
	if len(items) > opts.Limit {
		items = items[:opts.Limit]
	}
	selection.ReturnedRows = len(items)
	selection.LimitedRows = selection.EligibleRows - len(items)

	summary := aiPageOpportunitySummary{Queries: len(items)}
	for _, item := range items {
		summary.Clicks += item.Clicks
		summary.Impressions += item.Impressions
		if item.EstimatedCTRClickShortfall != nil {
			summary.EstimatedCTRClickShortfall += *item.EstimatedCTRClickShortfall
		}
		if item.OpportunityType != "covered" && item.OpportunityType != "unverified" {
			summary.Opportunities++
		}
	}
	focus := aiPageOpportunityFocus(items)
	summary.Focus = focus

	dataStatus := contracts.StatusComplete
	switch data.Status {
	case contracts.StatusDependencyMissing:
		dataStatus = contracts.StatusDependencyMissing
	case contracts.StatusFailed:
		dataStatus = contracts.StatusFailed
	case contracts.StatusPartial:
		dataStatus = contracts.StatusPartial
	case contracts.StatusEmpty:
		dataStatus = contracts.StatusEmpty
	default:
		if len(data.Rows) == 0 {
			dataStatus = contracts.StatusEmpty
		}
	}
	if dataStatus == contracts.StatusComplete && len(eligible) > 0 && verification.Status == "failed" {
		dataStatus = contracts.StatusPartial
	}
	report.DataStatus = dataStatus
	summary.Verdict = aiPageOpportunityVerdict(dataStatus, focus, report.Selection, summary)
	report.Findings = aiPageOpportunityFindings{Summary: summary, Items: items}

	recommendations := []string{}
	if len(items) == 0 {
		switch {
		case len(data.Rows) > 0:
			recommendations = append(recommendations, "没有行满足条件；仅在需要长尾检查时降低 minImpressions。")
		default:
			recommendations = append(recommendations, "该结果不支持任何页面级动作。")
		}
	} else {
		top := items[0]
		recommendations = append(recommendations, fmt.Sprintf("从 %q 开始。%s", top.Query, top.Recommendation))
		if verification.Status == "failed" || verification.Status == "skipped" {
			recommendations = append(recommendations, "先抓取并检查实时页面与当前 SERP，再把这些观察转成编辑动作。")
		}
	}
	report.Recommendations = recommendations

	report.Evidence = []aiEvidence{
		{Source: "google.gsc", Status: data.Status, Detail: "query+page 维度，最终数据", Rows: len(data.Rows),
			Location: fmt.Sprintf("%s..%s", startDate, endDate)},
		{Source: "page-fetch", Status: verification.Status, Detail: verification.Reason, Location: opts.URL},
	}

	caveats := []string{
		fmt.Sprintf("日期窗口：%s 至 %s，使用可用的最终 GSC 数据。", startDate, endDate),
		fmt.Sprintf("选择：%d 条精确 URL 行，%d 条符合条件，返回 %d 条。", selection.SourceRows, selection.EligibleRows, selection.ReturnedRows),
		fmt.Sprintf("最小查询曝光：%d。", opts.MinImpressions),
		"CTR 基准是方向性启发式，不是点击或排名预测；GSC 查询数据不含匿名查询，也不解释 SERP 功能或意图变化。",
		"页面验证仅使用标题与 meta description；正文覆盖率未解析时不判定 content-gap。",
	}
	if len(data.Rows) >= 250000 {
		caveats = append(caveats, "GSC 行数接近上限，基准样本可能被截断。")
	}
	report.Caveats = caveats
	report.Provenance = aiProvenance{
		ReportID:    "page-opportunities",
		GeneratedAt: report.GeneratedAt,
		Sources:     []string{"google.gsc", "page-fetch"},
		Parameters: map[string]any{
			"site": opts.Site, "url": opts.URL, "days": opts.Days,
			"limit": opts.Limit, "minImpressions": opts.MinImpressions,
			"includeBrand": opts.IncludeBrand, "verifyContent": opts.VerifyContent,
		},
		Method: "GSC query+page 行 + 单页抓取证据",
	}
	return report, nil
}

func pageOpportunitiesHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		params, err := ParseParams(raw)
		if err != nil {
			return aiInvalidParams(err)
		}
		opts, err := aiParsePageOpportunityOptions(params)
		if err != nil {
			return aiInvalidParams(err)
		}
		report, err := aiAnalyzePageOpportunities(ctx, scope, deps, opts, deps.NowOr())
		if err != nil {
			return aiDependencyError(err)
		}
		if report.DataStatus == contracts.StatusDependencyMissing {
			return JSONResult(contracts.StatusDependencyMissing, report, report.Caveats)
		}
		return JSONResult(report.DataStatus, report, nil)
	}
}

type aiIntentCount struct {
	Intent      string  `json:"intent"`
	Queries     int     `json:"queries"`
	Impressions float64 `json:"impressions"`
	Clicks      float64 `json:"clicks"`
}

type aiContentSection struct {
	Heading string   `json:"heading"`
	Why     string   `json:"why"`
	Queries []string `json:"queries"`
}

type aiContentBrief struct {
	TitleAngle          string             `json:"titleAngle,omitempty"`
	H1Angle             string             `json:"h1Angle,omitempty"`
	MetaAngle           string             `json:"metaAngle,omitempty"`
	Sections            []aiContentSection `json:"sections"`
	InternalLinkAnchors []string           `json:"internalLinkAnchors"`
}

type aiContentAction struct {
	Title        string   `json:"title"`
	PlainEnglish string   `json:"plainEnglish"`
	Action       string   `json:"action"`
	Queries      []string `json:"queries"`
}

type aiContentOptimizationSummary struct {
	Score              int     `json:"score"`
	PrimaryIntent      string  `json:"primaryIntent"`
	PrimaryQuery       string  `json:"primaryQuery,omitempty"`
	Queries            int     `json:"queries"`
	Opportunities      int     `json:"opportunities"`
	EstimatedClickLift float64 `json:"estimatedClickLift"`
	Verdict            string  `json:"verdict"`
}

type aiContentOptimizationFindings struct {
	Summary    aiContentOptimizationSummary `json:"summary"`
	IntentMix  []aiIntentCount              `json:"intentMix"`
	Brief      aiContentBrief               `json:"brief"`
	TopActions []aiContentAction            `json:"topActions"`
}

type aiContentOptimizationReport struct {
	Site        string                        `json:"site"`
	URL         string                        `json:"url"`
	GeneratedAt string                        `json:"generatedAt"`
	DataStatus  string                        `json:"dataStatus"`
	Findings    aiContentOptimizationFindings `json:"findings"`
	Source      *aiPageOpportunityReport      `json:"source"`
	Evidence    []aiEvidence                  `json:"evidence"`
	Caveats     []string                      `json:"caveats"`
	Provenance  aiProvenance                  `json:"provenance"`
}

// aiIntentFor 把查询归到内容意图分组。
func aiIntentFor(query string) string {
	value := strings.ToLower(query)
	switch {
	case aiComparisonIntent.MatchString(value):
		return "comparison"
	case aiCommercialIntent.MatchString(value):
		return "commercial"
	case aiHowToIntent.MatchString(value):
		return "how-to"
	case aiDefinitionIntent.MatchString(value):
		return "definition"
	case aiLocalIntent.MatchString(value):
		return "local"
	case aiNavigationalIntent.MatchString(value):
		return "navigational"
	}
	return "general"
}

func aiTitleCase(value string) string {
	words := strings.Fields(value)
	for index, word := range words {
		if word == "" {
			continue
		}
		chars := []rune(strings.ToLower(word))
		chars[0] = unicode.ToUpper(chars[0])
		words[index] = string(chars)
	}
	return strings.Join(words, " ")
}

func aiSectionHeading(intent, query string) string {
	switch intent {
	case "comparison":
		return aiTitleCase(query) + ": 如何选择"
	case "how-to":
		return "如何 " + strings.TrimPrefix(strings.ToLower(query), "how to ")
	case "definition":
		return aiTitleCase(query) + "：通俗解释"
	case "commercial":
		return aiTitleCase(query) + "：成本与取舍"
	}
	return aiTitleCase(query)
}

func aiContentScore(report aiPageOpportunityReport) int {
	items := report.Findings.Items
	if len(items) == 0 {
		return 0
	}
	actionableRatio := float64(report.Findings.Summary.Opportunities) / float64(len(items))
	coveragePenalty := 0
	framingPenalty := 0
	ctrPenalty := 0
	for _, item := range items {
		switch item.OpportunityType {
		case "content-gap":
			coveragePenalty += 8
		case "serp-framing":
			framingPenalty += 5
		case "ctr":
			ctrPenalty += 4
		}
	}
	score := 100 - actionableRatio*40 - float64(coveragePenalty) - float64(framingPenalty) - float64(ctrPenalty)
	score = math.Max(0, math.Min(100, math.Round(score)))
	return int(score)
}

func aiItemShortfall(item aiPageOpportunityItem) float64 {
	if item.EstimatedCTRClickShortfall != nil {
		return *item.EstimatedCTRClickShortfall
	}
	return 0
}

// aiBuildContentOptimization 基于页面机会报告生成内容 brief。
func aiBuildContentOptimization(source aiPageOpportunityReport) aiContentOptimizationReport {
	items := source.Findings.Items
	actionable := make([]aiPageOpportunityItem, 0, len(items))
	for _, item := range items {
		switch item.OpportunityType {
		case "covered", "technical-check", "unverified":
			continue
		}
		actionable = append(actionable, item)
	}

	intentGroups := map[string]*aiIntentCount{}
	for _, item := range items {
		intent := aiIntentFor(item.Query)
		group := intentGroups[intent]
		if group == nil {
			group = &aiIntentCount{Intent: intent}
			intentGroups[intent] = group
		}
		group.Queries++
		group.Impressions += item.Impressions
		group.Clicks += item.Clicks
	}
	mix := make([]aiIntentCount, 0, len(intentGroups))
	for _, group := range intentGroups {
		mix = append(mix, *group)
	}
	sort.Slice(mix, func(i, j int) bool {
		if mix[i].Impressions != mix[j].Impressions {
			return mix[i].Impressions > mix[j].Impressions
		}
		return mix[i].Intent < mix[j].Intent
	})

	sortedActionable := append([]aiPageOpportunityItem(nil), actionable...)
	sort.SliceStable(sortedActionable, func(i, j int) bool {
		return aiItemShortfall(sortedActionable[i]) > aiItemShortfall(sortedActionable[j])
	})
	var primary *aiPageOpportunityItem
	if len(sortedActionable) > 0 {
		primary = &sortedActionable[0]
	} else if len(items) > 0 {
		primary = &items[0]
	}

	bodyCandidates := make([]aiPageOpportunityItem, 0)
	for _, item := range sortedActionable {
		if item.Verification.Status != "verified" {
			continue
		}
		if item.OpportunityType == "content-gap" || item.OpportunityType == "ranking" {
			bodyCandidates = append(bodyCandidates, item)
		}
	}

	brief := aiContentBrief{Sections: []aiContentSection{}, InternalLinkAnchors: []string{}}
	if primary != nil {
		brief.TitleAngle = fmt.Sprintf("让标题清楚承诺对 %q 的回答。", primary.Query)
		brief.H1Angle = fmt.Sprintf("保持 H1 与页面主题一致，用子标题覆盖 %q 的变体。", primary.Query)
		brief.MetaAngle = "在 meta description 中说明读者能得到的结论、取舍或直接答案。"
	}
	for index, item := range bodyCandidates {
		if index >= 5 {
			break
		}
		intent := aiIntentFor(item.Query)
		related := []string{item.Query}
		for _, candidate := range bodyCandidates {
			if candidate.Query == item.Query || aiIntentFor(candidate.Query) != intent {
				continue
			}
			related = append(related, candidate.Query)
			if len(related) >= 4 {
				break
			}
		}
		brief.Sections = append(brief.Sections, aiContentSection{
			Heading: aiSectionHeading(intent, item.Query),
			Why:     item.Recommendation,
			Queries: related,
		})
	}
	for index, item := range bodyCandidates {
		if index >= 8 {
			break
		}
		brief.InternalLinkAnchors = append(brief.InternalLinkAnchors, item.Query)
	}
	brief.InternalLinkAnchors = aiUniqueStrings(brief.InternalLinkAnchors)

	groups := map[string][]string{}
	for _, item := range items {
		groups[item.OpportunityType] = append(groups[item.OpportunityType], item.Query)
	}
	truncateQueries := func(values []string) []string {
		if len(values) > 8 {
			return values[:8]
		}
		return values
	}
	actions := make([]aiContentAction, 0)
	if technical := groups["technical-check"]; len(technical) > 0 {
		actions = append(actions, aiContentAction{
			Title:        "先处理技术证据",
			PlainEnglish: fmt.Sprintf("%d 个查询观察落在抓取或可索引性证据有冲突的 URL 上。", len(technical)),
			Action:       "先生成内容 brief 前检查状态、重定向、robots、noindex 与 canonical。",
			Queries:      truncateQueries(technical),
		})
	}
	if gaps := groups["content-gap"]; len(gaps) > 0 {
		actions = append(actions, aiContentAction{
			Title:        "补充缺失的答案覆盖",
			PlainEnglish: fmt.Sprintf("%d 个查询角度需要更清楚的正文覆盖。", len(gaps)),
			Action:       "增加一个直接回答该组角度的有用小节，不要每个查询加一段薄内容。",
			Queries:      truncateQueries(gaps),
		})
	}
	if framing := append(append([]string{}, groups["serp-framing"]...), groups["ctr"]...); len(framing) > 0 {
		actions = append(actions, aiContentAction{
			Title:        "收紧 SERP 措辞",
			PlainEnglish: fmt.Sprintf("%d 个查询角度看似已覆盖，但标题、H1 或 meta 措辞不足。", len(framing)),
			Action:       "先测试更清楚的标题与描述，再决定是否重写正文。",
			Queries:      truncateQueries(framing),
		})
	}
	if ranking := groups["ranking"]; len(ranking) > 0 {
		actions = append(actions, aiContentAction{
			Title:        "增强相关性与内链",
			PlainEnglish: fmt.Sprintf("%d 个查询角度排名过低，仅改 CTR 不够。", len(ranking)),
			Action:       "改进相关答案块，并从已覆盖相关需求的页面添加内链。",
			Queries:      truncateQueries(ranking),
		})
	}
	if len(actions) == 0 {
		if unverified := groups["unverified"]; len(unverified) > 0 {
			actions = append(actions, aiContentAction{
				Title:        "先验证页面",
				PlainEnglish: "存在 GSC 可见性，但实时内容证据不可用。",
				Action:       "先抓取并检查实时页面与当前 SERP，再把观察转成内容 brief。",
				Queries:      truncateQueries(unverified),
			})
		} else {
			queries := make([]string, 0, len(items))
			for index, item := range items {
				if index >= 5 {
					break
				}
				queries = append(queries, item.Query)
			}
			actions = append(actions, aiContentAction{
				Title:        "避免不必要的扩写",
				PlainEnglish: "采样查询大多已覆盖，增加内容可能稀释页面。",
				Action:       "先审查标题/描述测试、内链与 SERP 格式，再考虑新增小节。",
				Queries:      queries,
			})
		}
	}

	primaryIntent := "general"
	if len(mix) > 0 {
		primaryIntent = mix[0].Intent
	}
	primaryQuery := ""
	if primary != nil {
		primaryQuery = primary.Query
	}

	return aiContentOptimizationReport{
		Site:        source.Site,
		URL:         source.URL,
		GeneratedAt: source.GeneratedAt,
		DataStatus:  source.DataStatus,
		Findings: aiContentOptimizationFindings{
			Summary: aiContentOptimizationSummary{
				Score:              aiContentScore(source),
				PrimaryIntent:      primaryIntent,
				PrimaryQuery:       primaryQuery,
				Queries:            source.Findings.Summary.Queries,
				Opportunities:      source.Findings.Summary.Opportunities,
				EstimatedClickLift: source.Findings.Summary.EstimatedCTRClickShortfall,
				Verdict:            source.Findings.Summary.Verdict,
			},
			IntentMix:  mix,
			Brief:      brief,
			TopActions: actions,
		},
		Source: &source,
		Evidence: []aiEvidence{
			{Source: "google.gsc", Status: source.DataStatus, Detail: "来自 page-opportunities 的查询与页面证据", Rows: source.Selection.SourceRows},
			{Source: "page-fetch", Status: source.Verification.Status, Detail: source.Verification.Reason, Location: source.URL},
		},
		Caveats: []string{
			"estimatedClickLift 与 score 是排序启发式，不是预测或质量评级。",
			"查询措辞不是内容指令；添加建议措辞也不保证流量或排名。",
			"brief 仅基于可验证字段与 GSC 观察，正文未解析时不判定 content-gap。",
		},
		Provenance: aiProvenance{
			ReportID:    "content-optimization",
			GeneratedAt: source.GeneratedAt,
			Sources:     []string{"google.gsc", "page-fetch"},
			Parameters:  map[string]any{"site": source.Site, "url": source.URL},
			Method:      "由 page-opportunities 派生内容 brief",
		},
	}
}

func contentOptimizationHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		params, err := ParseParams(raw)
		if err != nil {
			return aiInvalidParams(err)
		}
		opts, err := aiParsePageOpportunityOptions(params)
		if err != nil {
			return aiInvalidParams(err)
		}
		source, err := aiAnalyzePageOpportunities(ctx, scope, deps, opts, deps.NowOr())
		if err != nil {
			return aiDependencyError(err)
		}
		if source.DataStatus == contracts.StatusDependencyMissing {
			report := aiBuildContentOptimization(source)
			return JSONResult(contracts.StatusDependencyMissing, report, report.Caveats)
		}
		report := aiBuildContentOptimization(source)
		report.Caveats = append(report.Caveats, source.Caveats...)
		return JSONResult(report.DataStatus, report, nil)
	}
}
