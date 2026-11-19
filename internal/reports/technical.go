package reports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/performance"
)

// 本文件实现 T05 的报告类别 B：抓取、技术、性能。
// 覆盖 audit-page、audit-urls、site-crawl、top-fixes、internal-links、
// crawler-rules、explain-crawl-issue、redirect-trace、performance-audit。
//
// 硬口径：
//   - 证据只来自 reports.DataDeps.Crawl/FetchPage/Performance/IndexSnapshot；
//     依赖为 nil 一律返回 dependency_missing，绝不伪造。
//   - 抓取失败写失败证据，不当作“全通过”；缺失指标保持 nil，不写成 0。
//   - performance-audit 的 lab/field/fetch-fallback 严格分列，
//     fetch-fallback 的耗时不是 TTFB/LCP/CLS/TBT/INP，也不构成分数。

func init() {
	AddRegistrar(registerTechnicalReports)
}

func registerTechnicalReports(runner *Runner, deps DataDeps) {
	runner.Register("audit-page", techAuditPageHandler(deps))
	runner.Register("audit-urls", techAuditURLsHandler(deps))
	runner.Register("site-crawl", techSiteCrawlHandler(deps))
	runner.Register("top-fixes", techTopFixesHandler(deps))
	runner.Register("internal-links", techInternalLinksHandler(deps))
	runner.Register("crawler-rules", techCrawlerRulesHandler())
	runner.Register("explain-crawl-issue", techExplainCrawlIssueHandler())
	runner.Register("redirect-trace", techRedirectTraceHandler(deps))
	runner.Register("performance-audit", techPerformanceAuditHandler(deps))
}

// techEvidence 是一条可追溯的证据；缺失与 0 分开表达。
type techEvidence struct {
	Source     string `json:"source"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
	Location   string `json:"location,omitempty"`
	ObservedAt string `json:"observedAt,omitempty"`
	Rows       int    `json:"rows,omitempty"`
}

// techProvenance 记录报告来源与生成信息，便于回指。
type techProvenance struct {
	ReportID    string         `json:"reportId"`
	GeneratedAt string         `json:"generatedAt"`
	Sources     []string       `json:"sources"`
	Parameters  map[string]any `json:"parameters,omitempty"`
	Method      string         `json:"method,omitempty"`
}

// techEvidenceStatus 描述一项字段级证据是否可用。
type techEvidenceStatus struct {
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// techPageError 是页面级抓取失败证据。
type techPageError struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// techH1Evidence 是 H1 的观测结果；页面未成功解析时为 not_checked。
type techH1Evidence struct {
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// techTitleEvidence 是标题的观测结果；Present 为 nil 表示未观测。
type techTitleEvidence struct {
	Present *bool  `json:"present,omitempty"`
	Value   string `json:"value,omitempty"`
}

// techMetaEvidence 是 meta description 的观测结果；Present 为 nil 表示未观测。
type techMetaEvidence struct {
	Present *bool  `json:"present,omitempty"`
	Value   string `json:"value,omitempty"`
}

// techIndexability 是索引控制信号；nil 表示未观测，不能视为“可索引”。
type techIndexability struct {
	Status   string `json:"status"`
	Noindex  *bool  `json:"noindex,omitempty"`
	Nofollow *bool  `json:"nofollow,omitempty"`
}

// techCrawlPage 是单个 URL 的观测与规则证据。
type techCrawlPage struct {
	URL             string                  `json:"url"`
	FinalURL        string                  `json:"finalUrl"`
	HTTPStatus      int                     `json:"httpStatus"`
	ContentType     string                  `json:"contentType,omitempty"`
	DurationMS      int64                   `json:"durationMs"`
	Title           techTitleEvidence       `json:"title"`
	MetaDescription techMetaEvidence        `json:"metaDescription"`
	H1              techH1Evidence          `json:"h1"`
	Canonical       crawl.CanonicalEvidence `json:"canonical"`
	Indexability    techIndexability        `json:"indexability"`
	RedirectChain   []crawl.RedirectHop     `json:"redirectChain,omitempty"`
	Rules           []crawl.RuleFinding     `json:"rules,omitempty"`
	Render          *crawl.RenderDiff       `json:"render,omitempty"`
	Error           *techPageError          `json:"error,omitempty"`
}

// techCrawlSummary 是一次抓取的计数汇总；计数来自 CrawlResult，不推断缺失值。
type techCrawlSummary struct {
	TotalPages        int            `json:"totalPages"`
	IndexablePages    int            `json:"indexablePages"`
	NonIndexablePages int            `json:"nonIndexablePages"`
	StatusErrors      int            `json:"statusErrors"`
	Attempted         int            `json:"attempted"`
	Fetched           int            `json:"fetched"`
	Failed            int            `json:"failed"`
	Skipped           int            `json:"skipped"`
	HighIssues        int            `json:"highIssues"`
	MediumIssues      int            `json:"mediumIssues"`
	LowIssues         int            `json:"lowIssues"`
	ByStatus          map[string]int `json:"byStatus,omitempty"`
	ByCategory        map[string]int `json:"byCategory,omitempty"`
	AvgResponseMS     *float64       `json:"avgResponseMs,omitempty"`
}

// techIssue 是一条规则命中的扁平证据。
type techIssue struct {
	RuleID   string `json:"ruleId"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Severity string `json:"severity"`
	URL      string `json:"url"`
	Detail   string `json:"detail,omitempty"`
}

// techIssueGroup 是同一规则在多个 URL 上的聚合。
type techIssueGroup struct {
	RuleID         string   `json:"ruleId"`
	Title          string   `json:"title"`
	Category       string   `json:"category"`
	Severity       string   `json:"severity"`
	Recommendation string   `json:"recommendation"`
	Count          int      `json:"count"`
	SampleURLs     []string `json:"sampleUrls"`
}

// techScoreFactors 是 top-fixes 的打分构成；未观测的搜索指标保持 nil。
type techScoreFactors struct {
	Severity          int      `json:"severity"`
	AffectedURLs      int      `json:"affectedUrls"`
	SearchVisibleURLs *int     `json:"searchVisibleUrls,omitempty"`
	Clicks            *float64 `json:"clicks,omitempty"`
	Impressions       *float64 `json:"impressions,omitempty"`
	Sessions          *float64 `json:"sessions,omitempty"`
	AvgPosition       *float64 `json:"avgPosition,omitempty"`
	Effort            string   `json:"effort"`
	EffortScore       int      `json:"effortScore"`
}

// techVerification 是验证建议。
type techVerification struct {
	Command  string `json:"command"`
	Expected string `json:"expected"`
}

// techTopFix 是 top-fixes 的一项聚合结果。
type techTopFix struct {
	techIssueGroup
	Score        int              `json:"score"`
	ScoreFactors techScoreFactors `json:"scoreFactors"`
	WhyThisRanks string           `json:"whyThisRanks"`
	HowToFix     string           `json:"howToFix"`
	HowToVerify  string           `json:"howToVerify"`
	Verification techVerification `json:"verification"`
}

// 上游 top-fixes 的打分常量；搜索可见性在未接入 GSC/GA4 时不参与打分。
var (
	techSeverityScore = map[string]int{"high": 5000, "medium": 1200, "low": 100}
	techSeverityRank  = map[string]int{"high": 3, "medium": 2, "low": 1}
	techAffectedW     = map[string]int{"high": 25, "medium": 15, "low": 2}
	techEffortScore   = map[string]int{"low": 60, "medium": 30, "high": 0}
	techEffortByCat   = map[string]string{
		"canonical":       "medium",
		"content":         "high",
		"agents":          "low",
		"headings":        "low",
		"images":          "medium",
		"indexability":    "medium",
		"international":   "low",
		"metadata":        "low",
		"mobile":          "low",
		"response":        "medium",
		"security":        "medium",
		"social":          "low",
		"structured-data": "medium",
		"performance":     "medium",
	}
)

// techRuleSpec 是 crawler-rules / explain-crawl-issue 的规则说明。
type techRuleSpec struct {
	ID              string
	Title           string
	Category        string
	Severity        string
	Recommendation  string
	EvidenceFields  []string
	WhyItMatters    string
	HowToFix        string
	ImpactIfIgnored string
	HowToVerify     string
}

// techRuleByID 按 ID 查找规则说明。
func techRuleByID(id string) (techRuleSpec, bool) {
	for _, rule := range techRuleCatalog {
		if rule.ID == id {
			return rule, true
		}
	}
	return techRuleSpec{}, false
}

func techNowISO(now time.Time) string {
	return now.UTC().Format(time.RFC3339)
}

func techInvalidParams(err error) (contracts.Result, error) {
	return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
		Code:    contracts.CodeInvalidParams,
		Message: err.Error(),
	}
}

// techFailDependency 把抓取/性能层的错误原样分类返回，不吞掉取消错误。
func techFailDependency(err error) (contracts.Result, error) {
	if err == nil {
		return contracts.Result{Status: contracts.StatusFailed}, nil
	}
	var contractErr *contracts.Error
	if errors.As(err, &contractErr) {
		return contracts.Result{Status: contracts.StatusFailed}, contractErr
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return contracts.Result{Status: contracts.StatusFailed}, err
	}
	return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
		Code:      "crawl_unavailable",
		Message:   err.Error(),
		Retryable: true,
	}
}

// techNumberParam 读取数字参数（schema 允许 number 的字段）。
func techNumberParam(p Params, key string, fallback float64) (float64, error) {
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
	return value, nil
}

// techIntParam 读取整数参数，兼容 JSON number 写法。
func techIntParam(p Params, key string, fallback int) (int, error) {
	value, err := techNumberParam(p, key, float64(fallback))
	if err != nil {
		return 0, err
	}
	return int(math.Trunc(value)), nil
}

// techNormalizeURL 规范化 URL 用于比较：忽略片段。
func techNormalizeURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return strings.TrimSpace(raw)
	}
	parsed.Fragment = ""
	return parsed.String()
}

// techSamePageURL 判断两个 URL 是否指向同一页面：忽略片段与末尾斜杠。
func techSamePageURL(left, right string) bool {
	normalize := func(raw string) string {
		parsed, err := url.Parse(strings.TrimSpace(raw))
		if err != nil {
			return strings.TrimSuffix(strings.TrimSpace(raw), "/")
		}
		parsed.Fragment = ""
		parsed.Path = strings.TrimSuffix(parsed.Path, "/")
		return parsed.String()
	}
	return normalize(left) == normalize(right)
}

// techStartURL 把站点参数转换为抓取起点：支持 sc-domain:、URL 与裸域名。
func techStartURL(site string) (string, error) {
	value := strings.TrimSpace(site)
	if value == "" {
		return "", fmt.Errorf("site 不能为空")
	}
	if strings.HasPrefix(value, "sc-domain:") {
		domain := strings.TrimPrefix(value, "sc-domain:")
		if domain == "" {
			return "", fmt.Errorf("sc-domain 缺少域名")
		}
		return "https://" + domain + "/", nil
	}
	if !strings.HasPrefix(strings.ToLower(value), "http://") && !strings.HasPrefix(strings.ToLower(value), "https://") {
		value = "https://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("site 不是有效站点: %s", site)
	}
	return parsed.Scheme + "://" + parsed.Host + "/", nil
}

// techHasRule 判断页面证据中是否命中某规则。
func techHasRule(evidence crawl.PageEvidence, ruleID string) bool {
	for _, finding := range evidence.Rules {
		if finding.ID == ruleID {
			return true
		}
	}
	return false
}

// techPageAnalyzed 判断页面是否已完成 HTML 解析与规则评估。
func techPageAnalyzed(evidence crawl.PageEvidence) bool {
	if evidence.ErrorCode != "" || evidence.HTTPStatus < 200 || evidence.HTTPStatus >= 300 {
		return false
	}
	lower := strings.ToLower(evidence.ContentType)
	return strings.Contains(lower, "text/html") || strings.Contains(lower, "application/xhtml+xml")
}

// techH1For 从规则证据还原 H1 观测；无法解析时为 not_checked。
func techH1For(evidence crawl.PageEvidence) techH1Evidence {
	switch {
	case techHasRule(evidence, "h1_missing"):
		return techH1Evidence{Status: "missing", Detail: "规则 h1_missing 命中：页面有 0 个 H1"}
	case techHasRule(evidence, "h1_multiple"):
		return techH1Evidence{Status: "multiple", Detail: "规则 h1_multiple 命中：页面有多个 H1"}
	case techPageAnalyzed(evidence):
		return techH1Evidence{Status: "present"}
	default:
		return techH1Evidence{Status: "not_checked"}
	}
}

// techTitleFor 从规则与标题字段还原标题观测。
func techTitleFor(evidence crawl.PageEvidence) techTitleEvidence {
	present := true
	absent := false
	switch {
	case techHasRule(evidence, "missing_title"):
		return techTitleEvidence{Present: &absent}
	case techHasRule(evidence, "empty_title"):
		return techTitleEvidence{Present: &present}
	case !techPageAnalyzed(evidence):
		return techTitleEvidence{}
	case evidence.Title != "":
		value := evidence.Title
		return techTitleEvidence{Present: &present, Value: value}
	default:
		return techTitleEvidence{Present: &absent}
	}
}

// techMetaFor 从规则与描述字段还原 meta description 观测。
func techMetaFor(evidence crawl.PageEvidence) techMetaEvidence {
	present := true
	absent := false
	switch {
	case techHasRule(evidence, "missing_meta_description"):
		return techMetaEvidence{Present: &absent}
	case techHasRule(evidence, "empty_meta_description"):
		return techMetaEvidence{Present: &present}
	case !techPageAnalyzed(evidence):
		return techMetaEvidence{}
	case evidence.MetaDescription != "":
		value := evidence.MetaDescription
		return techMetaEvidence{Present: &present, Value: value}
	default:
		return techMetaEvidence{Present: &absent}
	}
}

// techIndexabilityFor 还原 noindex/nofollow；未解析的页面保持未观测。
func techIndexabilityFor(evidence crawl.PageEvidence) techIndexability {
	if !techPageAnalyzed(evidence) {
		return techIndexability{Status: "not_checked"}
	}
	noindex := techHasRule(evidence, "noindex")
	nofollow := techHasRule(evidence, "nofollow")
	return techIndexability{Status: "observed", Noindex: &noindex, Nofollow: &nofollow}
}

// techPageFromEvidence 把 PageEvidence 转为报告用页面记录。
func techPageFromEvidence(evidence crawl.PageEvidence) techCrawlPage {
	page := techCrawlPage{
		URL:             evidence.RequestedURL,
		FinalURL:        evidence.FinalURL,
		HTTPStatus:      evidence.HTTPStatus,
		ContentType:     evidence.ContentType,
		DurationMS:      evidence.DurationMS,
		Title:           techTitleFor(evidence),
		MetaDescription: techMetaFor(evidence),
		H1:              techH1For(evidence),
		Canonical:       evidence.Canonical,
		Indexability:    techIndexabilityFor(evidence),
		RedirectChain:   evidence.RedirectChain,
		Rules:           evidence.Rules,
		Render:          evidence.Render,
	}
	if evidence.ErrorCode != "" {
		page.Error = &techPageError{Code: evidence.ErrorCode, Message: evidence.ErrorMessage}
	}
	return page
}

// techFindings 展开一次抓取中所有规则命中。
func techFindings(result crawl.CrawlResult) []techIssue {
	issues := make([]techIssue, 0)
	titles := map[string][]string{}
	for _, evidence := range result.Pages {
		for _, finding := range evidence.Rules {
			issues = append(issues, techIssue{
				RuleID:   finding.ID,
				Title:    finding.Title,
				Category: finding.Category,
				Severity: finding.Severity,
				URL:      evidence.RequestedURL,
				Detail:   finding.Detail,
			})
		}
		title := strings.ToLower(strings.Join(strings.Fields(evidence.Title), " "))
		if title != "" && evidence.HTTPStatus >= 200 && evidence.HTTPStatus < 300 {
			titles[title] = append(titles[title], evidence.RequestedURL)
		}
	}
	for title, urls := range titles {
		if len(urls) < 2 {
			continue
		}
		sort.Strings(urls)
		sample := urls
		if len(sample) > 5 {
			sample = sample[:5]
		}
		issues = append(issues, techIssue{
			RuleID: "duplicate_title", Title: "Duplicate title across URLs",
			Category: "metadata", Severity: "medium", URL: urls[0],
			Detail: fmt.Sprintf("%d 个 URL 共用同一 title（%q）；例如：%s",
				len(urls), title, strings.Join(sample, "、")),
		})
	}
	return issues
}

// techSummarize 统计一次抓取；httpStatus 为 0 的页面计入 failed 而不是状态码 0。
func techSummarize(result crawl.CrawlResult) techCrawlSummary {
	summary := techCrawlSummary{
		TotalPages: len(result.Pages),
		Attempted:  result.PagesRead,
		Skipped:    len(result.Skipped),
		ByStatus:   map[string]int{},
		ByCategory: map[string]int{},
	}
	var durationTotal int64
	var durationCount int
	for _, evidence := range result.Pages {
		if evidence.ErrorCode != "" || evidence.HTTPStatus == 0 {
			summary.Failed++
		} else {
			summary.Fetched++
		}
		if evidence.HTTPStatus != 0 {
			summary.ByStatus[strconv.Itoa(evidence.HTTPStatus)]++
		} else {
			summary.ByStatus["no-response"]++
		}
		if evidence.HTTPStatus >= 400 {
			summary.StatusErrors++
		}
		if techPageAnalyzed(evidence) {
			if techHasRule(evidence, "noindex") {
				summary.NonIndexablePages++
			} else {
				summary.IndexablePages++
			}
		}
		if evidence.DurationMS > 0 {
			durationTotal += evidence.DurationMS
			durationCount++
		}
		for _, finding := range evidence.Rules {
			summary.ByCategory[finding.Category]++
			switch finding.Severity {
			case "high":
				summary.HighIssues++
			case "medium":
				summary.MediumIssues++
			case "low":
				summary.LowIssues++
			}
		}
	}
	if durationCount > 0 {
		average := float64(durationTotal) / float64(durationCount)
		summary.AvgResponseMS = &average
	}
	return summary
}

// techGroupFindings 按规则聚合 findings；排序保证稳定：
// 严重度降序、数量降序、规则 ID 升序。
func techGroupFindings(issues []techIssue, category string) []techIssueGroup {
	groups := make(map[string]*techIssueGroup)
	for _, issue := range issues {
		if category != "" && issue.Category != category {
			continue
		}
		group, ok := groups[issue.RuleID]
		if !ok {
			recommendation := "fix"
			if rule, found := techRuleByID(issue.RuleID); found {
				recommendation = rule.Recommendation
			}
			group = &techIssueGroup{
				RuleID:         issue.RuleID,
				Title:          issue.Title,
				Category:       issue.Category,
				Severity:       issue.Severity,
				Recommendation: recommendation,
				SampleURLs:     []string{},
			}
			groups[issue.RuleID] = group
		}
		group.Count++
		if len(group.SampleURLs) < 10 {
			group.SampleURLs = append(group.SampleURLs, issue.URL)
		}
	}
	out := make([]techIssueGroup, 0, len(groups))
	for _, group := range groups {
		out = append(out, *group)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if techSeverityRank[out[i].Severity] != techSeverityRank[out[j].Severity] {
			return techSeverityRank[out[i].Severity] > techSeverityRank[out[j].Severity]
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].RuleID < out[j].RuleID
	})
	return out
}

// techBuildTopFixes 把分组转换为 top-fixes 队列。
// 未接入 GSC/GA4 时不把搜索可见性写成 0，而是保持 nil 并在说明中标注未观测。
func techBuildTopFixes(groups []techIssueGroup, limit int) []techTopFix {
	fixes := make([]techTopFix, 0, len(groups))
	for _, group := range groups {
		severityScore, ok := techSeverityScore[group.Severity]
		if !ok {
			severityScore = techSeverityScore["low"]
		}
		affectedWeight, ok := techAffectedW[group.Severity]
		if !ok {
			affectedWeight = techAffectedW["low"]
		}
		effort, ok := techEffortByCat[group.Category]
		if !ok {
			effort = "medium"
		}
		score := severityScore + group.Count*affectedWeight + techEffortScore[effort]
		factors := techScoreFactors{
			Severity:     severityScore,
			AffectedURLs: group.Count,
			Effort:       effort,
			EffortScore:  techEffortScore[effort],
		}
		rule, found := techRuleByID(group.RuleID)
		howToFix := ""
		howToVerify := ""
		if found {
			howToFix = rule.HowToFix
			howToVerify = rule.HowToVerify
		}
		fixes = append(fixes, techTopFix{
			techIssueGroup: group,
			Score:          score,
			ScoreFactors:   factors,
			WhyThisRanks: fmt.Sprintf(
				"未接入 Search Console/Analytics 关联，搜索可见性与点击未观测（不按 0 计）。"+
					"严重度 %s；%d 个 URL 受影响；预估修复成本 %s。",
				group.Severity, group.Count, effort),
			HowToFix:    howToFix,
			HowToVerify: howToVerify,
			Verification: techVerification{
				Command:  "seo crawl --max-pages 100",
				Expected: howToVerify,
			},
		})
	}
	sort.SliceStable(fixes, func(i, j int) bool {
		if fixes[i].Score != fixes[j].Score {
			return fixes[i].Score > fixes[j].Score
		}
		if techSeverityRank[fixes[i].Severity] != techSeverityRank[fixes[j].Severity] {
			return techSeverityRank[fixes[i].Severity] > techSeverityRank[fixes[j].Severity]
		}
		if fixes[i].Count != fixes[j].Count {
			return fixes[i].Count > fixes[j].Count
		}
		return fixes[i].RuleID < fixes[j].RuleID
	})
	if limit > 0 && len(fixes) > limit {
		fixes = fixes[:limit]
	}
	return fixes
}

// techFilterRecommendation 按 fix/review 语义拆分分组。
func techFilterRecommendation(groups []techIssueGroup, recommendation string) []techIssueGroup {
	out := make([]techIssueGroup, 0, len(groups))
	for _, group := range groups {
		if group.Recommendation == recommendation {
			out = append(out, group)
		}
	}
	return out
}

// ===== audit-page =====

// techAuditPageReport 是单页审计结果。
type techAuditPageReport struct {
	SchemaVersion    int                  `json:"schemaVersion"`
	URL              string               `json:"url"`
	FetchedAt        string               `json:"fetchedAt"`
	DataStatus       string               `json:"dataStatus"`
	Page             techCrawlPage        `json:"page"`
	FetchDiagnostics techFetchDiagnostics `json:"fetchDiagnostics"`
	Metrics          *techPageMetrics     `json:"metrics"`
	Issues           []techIssue          `json:"issues"`
	Recommendations  []techRecommendation `json:"recommendations"`
	Warnings         []string             `json:"warnings"`
	Caveats          []string             `json:"caveats"`
	Evidence         []techEvidence       `json:"evidence"`
	Provenance       techProvenance       `json:"provenance"`
}

// techFetchDiagnostics 描述抓取跳转与耗时。
type techFetchDiagnostics struct {
	HTTPStatus    int                 `json:"httpStatus"`
	FinalURL      string              `json:"finalUrl"`
	RedirectChain []crawl.RedirectHop `json:"redirectChain,omitempty"`
	DurationMS    int64               `json:"durationMs"`
	ErrorCode     string              `json:"errorCode,omitempty"`
	ErrorMessage  string              `json:"errorMessage,omitempty"`
	RequestedURL  string              `json:"requestedUrl"`
	ContentType   string              `json:"contentType,omitempty"`
}

// techPageMetrics 保留给 GSC 行级指标；当前未接入时为 nil 而不是 0。
type techPageMetrics struct {
	Status      string   `json:"status"`
	Clicks      *float64 `json:"clicks,omitempty"`
	Impressions *float64 `json:"impressions,omitempty"`
	CTR         *float64 `json:"ctr,omitempty"`
	Position    *float64 `json:"position,omitempty"`
}

// techRecommendation 是页面级建议，与观测证据分开。
type techRecommendation struct {
	Principle   string `json:"principle"`
	EvidenceRef string `json:"evidenceRef"`
	Action      string `json:"action"`
	Effort      string `json:"effort"`
	Confidence  string `json:"confidence"`
}

func techAuditPageHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.FetchPage == nil {
			return MissingDependency("页面抓取 (FetchPage)")
		}
		params, err := ParseParams(raw)
		if err != nil {
			return techInvalidParams(err)
		}
		rawURL, err := params.RequiredString("url")
		if err != nil {
			return techInvalidParams(err)
		}
		if _, err := url.Parse(rawURL); err != nil {
			return techInvalidParams(fmt.Errorf("url 不是有效地址: %s", rawURL))
		}
		js, err := params.Bool("js", false)
		if err != nil {
			return techInvalidParams(err)
		}

		evidence, fetchErr := deps.FetchPage(ctx, rawURL, crawl.CrawlOptions{})
		if fetchErr != nil {
			if ctx.Err() != nil {
				return techFailDependency(fetchErr)
			}
			// 页面级错误由 PageEvidence 承载；只有整次失败才返回错误。
			if evidence.ErrorCode == "" {
				return techFailDependency(fetchErr)
			}
		}

		now := deps.NowOr()
		page := techPageFromEvidence(evidence)
		dataStatus := contracts.StatusComplete
		warnings := make([]string, 0, 2)
		if evidence.ErrorCode != "" {
			if evidence.HTTPStatus == 0 {
				dataStatus = contracts.StatusFailed
			} else {
				dataStatus = contracts.StatusPartial
			}
			warnings = append(warnings, evidence.ErrorCode+": "+evidence.ErrorMessage)
		}
		if js {
			warnings = append(warnings, "js=true 未启用：Go 抓取器需要注入 JS 渲染器，本次仅提供静态 HTML 证据")
		}

		report := techAuditPageReport{
			SchemaVersion: 1,
			URL:           rawURL,
			FetchedAt:     techNowISO(now),
			DataStatus:    dataStatus,
			Page:          page,
			FetchDiagnostics: techFetchDiagnostics{
				HTTPStatus:    evidence.HTTPStatus,
				FinalURL:      evidence.FinalURL,
				RedirectChain: evidence.RedirectChain,
				DurationMS:    evidence.DurationMS,
				ErrorCode:     evidence.ErrorCode,
				ErrorMessage:  evidence.ErrorMessage,
				RequestedURL:  evidence.RequestedURL,
				ContentType:   evidence.ContentType,
			},
			Metrics:         &techPageMetrics{Status: "not_queried"},
			Issues:          techPageIssues(evidence),
			Recommendations: techPageRecommendations(evidence),
			Warnings:        warnings,
			Caveats: []string{
				"单页结论不支持全站推断。",
				"抓取到的版本不等于 Google 索引的版本。",
				"标题宽度未计算；即使计算也只是审阅估计，不是 Google 的固定限制。",
				"当前抓取证据不暴露页面级链接明细，links 证据标记为 unavailable。",
			},
			Evidence: []techEvidence{
				{
					Source:     "crawl.FetchPage",
					Status:     "observed",
					Detail:     "页面抓取与规则证据",
					Location:   evidence.FinalURL,
					ObservedAt: techNowISO(now),
					Rows:       1,
				},
			},
			Provenance: techProvenance{
				ReportID:    "audit-page",
				GeneratedAt: techNowISO(now),
				Sources:     []string{"crawl.FetchPage"},
				Parameters:  map[string]any{"url": rawURL, "js": js},
				Method:      "单 URL 抓取、canonical 解析与爬虫规则评估",
			},
		}
		return JSONResult(dataStatus, report, warnings)
	}
}

// techPageMetricsFor 只在请求了 site 关联时给出未查询标记；否则保持 nil。
func techPageMetricsFor(params Params) *techPageMetrics {
	if site, ok := params.String("site"); ok && site != "" {
		return &techPageMetrics{Status: "not_queried"}
	}
	return nil
}

// techPageIssues 把规则命中展开为单页 issues。
func techPageIssues(evidence crawl.PageEvidence) []techIssue {
	issues := make([]techIssue, 0, len(evidence.Rules))
	for _, finding := range evidence.Rules {
		issues = append(issues, techIssue{
			RuleID:   finding.ID,
			Title:    finding.Title,
			Category: finding.Category,
			Severity: finding.Severity,
			URL:      evidence.FinalURL,
			Detail:   finding.Detail,
		})
	}
	return issues
}

// techPageRecommendations 依据观测证据生成建议；不猜测像素宽度或排名影响。
func techPageRecommendations(evidence crawl.PageEvidence) []techRecommendation {
	recommendations := make([]techRecommendation, 0, 3)
	switch {
	case techHasRule(evidence, "empty_title"):
		recommendations = append(recommendations, techRecommendation{
			Principle:   "C.2",
			EvidenceRef: "HTML 文档存在空 <title> 元素。",
			Action:      "填入准确描述该页面主题的标题。",
			Effort:      "S",
			Confidence:  "high",
		})
	case techHasRule(evidence, "missing_title"):
		recommendations = append(recommendations, techRecommendation{
			Principle:   "C.2",
			EvidenceRef: "HTML 文档没有 <title> 元素。",
			Action:      "添加一个简洁、可描述页面主题的标题。",
			Effort:      "S",
			Confidence:  "high",
		})
	}
	if techHasRule(evidence, "h1_missing") {
		recommendations = append(recommendations, techRecommendation{
			Principle:   "C.4",
			EvidenceRef: "抽取的文档没有 H1。",
			Action:      "为主要可见主题添加一个描述性 H1。",
			Effort:      "S",
			Confidence:  "high",
		})
	}
	if techHasRule(evidence, "canonical_missing") {
		recommendations = append(recommendations, techRecommendation{
			Principle:   "C.7",
			EvidenceRef: "未检测到 canonical link。",
			Action:      "如存在重复或参数变体，统一声明首选 canonical；否则无需修改。",
			Effort:      "S",
			Confidence:  "medium",
		})
	}
	return recommendations
}

// ===== audit-urls =====

// techAuditURLsReport 是选定 URL 列表审计结果。
type techAuditURLsReport struct {
	SchemaVersion      int              `json:"schemaVersion"`
	GeneratedAt        string           `json:"generatedAt"`
	DataStatus         string           `json:"dataStatus"`
	Requested          []string         `json:"requested"`
	Summary            techCrawlSummary `json:"summary"`
	Selection          techSelection    `json:"selection"`
	TopFixes           []techTopFix     `json:"topFixes"`
	ReviewObservations []techTopFix     `json:"reviewObservations"`
	Issues             []techIssue      `json:"issues,omitempty"`
	Pages              []techCrawlPage  `json:"pages,omitempty"`
	Warnings           []string         `json:"warnings"`
	Caveats            []string         `json:"caveats"`
	Evidence           []techEvidence   `json:"evidence"`
	Provenance         techProvenance   `json:"provenance"`
}

// techSelection 描述请求与保留数量差异。
type techSelection struct {
	Requested int `json:"requested"`
	Attempted int `json:"attempted"`
	Fetched   int `json:"fetched"`
	Failed    int `json:"failed"`
	Retained  int `json:"retained"`
	Omitted   int `json:"omitted"`
	Skipped   int `json:"skipped"`
}

func techAuditURLsHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.Crawl == nil {
			return MissingDependency("站点抓取 (Crawl)")
		}
		params, err := ParseParams(raw)
		if err != nil {
			return techInvalidParams(err)
		}
		urls, err := params.Strings("urls")
		if err != nil {
			return techInvalidParams(err)
		}
		if len(urls) == 0 {
			return techInvalidParams(fmt.Errorf("缺少必填参数 urls"))
		}
		maxPages, err := techIntParam(params, "maxPages", len(urls))
		if err != nil {
			return techInvalidParams(err)
		}
		if maxPages < 1 {
			maxPages = len(urls)
		}
		concurrency, err := techIntParam(params, "concurrency", 0)
		if err != nil {
			return techInvalidParams(err)
		}
		includePages, err := params.Bool("includePages", false)
		if err != nil {
			return techInvalidParams(err)
		}
		includeIssues, err := params.Bool("includeIssues", false)
		if err != nil {
			return techInvalidParams(err)
		}

		result, err := deps.Crawl(ctx, scope, crawl.CrawlOptions{
			Seeds:       urls,
			MaxPages:    maxPages,
			MaxDepth:    0,
			Concurrency: concurrency,
		})
		if err != nil {
			return techFailDependency(err)
		}

		now := deps.NowOr()
		summary := techSummarize(result)
		findings := techFindings(result)
		groups := techGroupFindings(findings, "")
		fixGroups := techFilterRecommendation(groups, "fix")
		reviewGroups := techFilterRecommendation(groups, "review")

		report := techAuditURLsReport{
			SchemaVersion: 1,
			GeneratedAt:   techNowISO(now),
			DataStatus:    result.Status,
			Requested:     urls,
			Summary:       summary,
			Selection: techSelection{
				Requested: len(urls),
				Attempted: result.PagesRead,
				Fetched:   summary.Fetched,
				Failed:    summary.Failed,
				Retained:  len(result.Pages),
				Omitted:   maxInt(len(urls)-result.PagesRead, 0),
				Skipped:   len(result.Skipped),
			},
			TopFixes:           techBuildTopFixes(fixGroups, 0),
			ReviewObservations: techBuildTopFixes(reviewGroups, 0),
			Warnings:           append([]string{}, result.Warnings...),
			Caveats: []string{
				"成功的样本不能证明同一模板在其他 URL 上也正常。",
				"请求失败可能是瞬时网络问题，不等于持久缺陷。",
				"有上限的审计不构成全站覆盖。",
				"修正后应重跑完全相同的 URL 列表；被请求列表丢弃的 URL 不算已验证。",
			},
			Evidence: []techEvidence{
				{
					Source:     "crawl.Crawl",
					Status:     result.Status,
					Detail:     "URL 列表抓取与规则证据",
					ObservedAt: techNowISO(now),
					Rows:       len(result.Pages),
				},
			},
			Provenance: techProvenance{
				ReportID:    "audit-urls",
				GeneratedAt: techNowISO(now),
				Sources:     []string{"crawl.Crawl"},
				Parameters:  map[string]any{"urls": len(urls), "maxPages": maxPages},
				Method:      "固定 URL 列表抓取，逐页规则评估后按规则聚合",
			},
		}
		if includeIssues {
			report.Issues = findings
		}
		if includePages {
			report.Pages = techPagesFromResult(result)
		}
		return JSONResult(result.Status, report, report.Warnings)
	}
}

func techPagesFromResult(result crawl.CrawlResult) []techCrawlPage {
	pages := make([]techCrawlPage, 0, len(result.Pages))
	for _, evidence := range result.Pages {
		pages = append(pages, techPageFromEvidence(evidence))
	}
	return pages
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ===== site-crawl =====

// techCrawlConfig 是本次抓取的有效配置。
type techCrawlConfig struct {
	URL           string   `json:"url"`
	Strategy      string   `json:"strategy"`
	Mode          string   `json:"mode"`
	SitemapURL    string   `json:"sitemapUrl,omitempty"`
	MaxPages      int      `json:"maxPages"`
	MaxDepth      int      `json:"maxDepth"`
	Concurrency   int      `json:"concurrency"`
	RespectRobots bool     `json:"respectRobots"`
	JS            bool     `json:"js"`
	UseSitemap    bool     `json:"useSitemap"`
	Include       []string `json:"include,omitempty"`
	Exclude       []string `json:"exclude,omitempty"`
}

// techSiteCrawlReport 是站点抓取汇总。
type techSiteCrawlReport struct {
	SchemaVersion      int                `json:"schemaVersion"`
	GeneratedAt        string             `json:"generatedAt"`
	DataStatus         string             `json:"dataStatus"`
	RequestStatus      string             `json:"requestEvidenceStatus"`
	Config             techCrawlConfig    `json:"config"`
	Summary            techCrawlSummary   `json:"summary"`
	PageLimitReached   bool               `json:"pageLimitReached"`
	Skipped            []crawl.SkipRecord `json:"skipped,omitempty"`
	Failures           []techPageError    `json:"failures,omitempty"`
	TopFixes           []techTopFix       `json:"topFixes"`
	ReviewObservations []techTopFix       `json:"reviewObservations"`
	Pages              []techCrawlPage    `json:"pages,omitempty"`
	Issues             []techIssue        `json:"issues,omitempty"`
	Warnings           []string           `json:"warnings"`
	Caveats            []string           `json:"caveats"`
	Evidence           []techEvidence     `json:"evidence"`
	Provenance         techProvenance     `json:"provenance"`
}

func techSiteCrawlHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.Crawl == nil {
			return MissingDependency("站点抓取 (Crawl)")
		}
		params, err := ParseParams(raw)
		if err != nil {
			return techInvalidParams(err)
		}
		startURL, _ := params.String("url")
		sitemapURL, _ := params.String("sitemapUrl")
		if startURL == "" && sitemapURL == "" {
			return techInvalidParams(fmt.Errorf("需要 url 或 sitemapUrl"))
		}
		if startURL == "" {
			parsed, parseErr := url.Parse(sitemapURL)
			if parseErr != nil || parsed.Host == "" {
				return techInvalidParams(fmt.Errorf("sitemapUrl 不是有效地址"))
			}
			startURL = parsed.Scheme + "://" + parsed.Host + "/"
		}
		health, err := params.Bool("health", false)
		if err != nil {
			return techInvalidParams(err)
		}
		maxPages, err := techIntParam(params, "maxPages", 500)
		if err != nil || maxPages < 1 {
			return techInvalidParams(fmt.Errorf("maxPages 必须是正整数"))
		}
		maxDepth, err := techIntParam(params, "maxDepth", 16)
		if err != nil || maxDepth < 0 {
			return techInvalidParams(fmt.Errorf("maxDepth 必须是非负整数"))
		}
		concurrency, err := techIntParam(params, "concurrency", 0)
		if err != nil {
			return techInvalidParams(err)
		}
		includePages, err := params.Bool("includePages", false)
		if err != nil {
			return techInvalidParams(err)
		}
		includeIssues, err := params.Bool("includeIssues", false)
		if err != nil {
			return techInvalidParams(err)
		}
		js, err := params.Bool("js", false)
		if err != nil {
			return techInvalidParams(err)
		}
		useSitemap, err := params.Bool("useSitemap", true)
		if err != nil {
			return techInvalidParams(err)
		}
		respectRobots, err := params.Bool("respectRobots", true)
		if err != nil {
			return techInvalidParams(err)
		}
		include, err := params.Strings("include")
		if err != nil {
			return techInvalidParams(err)
		}
		exclude, err := params.Strings("exclude")
		if err != nil {
			return techInvalidParams(err)
		}

		warnings := make([]string, 0, 4)
		caveats := []string{
			"partial 或有页数上限的抓取不支持“全通过”或确定的零结论。",
			"抓取不是索引状态、流量来源，也不保证完整站点覆盖。",
			"health 通道在 Go 抓取器中仍读取页面体；它只改变策略标记，不能据此声称“只检查响应”。",
			"User-Agent 可以被伪造；不要仅凭爬虫身份要求放宽防火墙。",
		}
		seeds := []string{startURL}
		if health && sitemapURL != "" {
			if deps.SitemapURLs == nil {
				caveats = append(caveats, "SitemapURLs 未配置；health 通道回退为从站点根开始的常规抓取。")
			} else {
				sitemapSeeds, sitemapErr := deps.SitemapURLs(ctx, scope, sitemapURL)
				if sitemapErr != nil {
					warnings = append(warnings, "读取 sitemap 失败，回退到站点根: "+sitemapErr.Error())
				} else if len(sitemapSeeds) > 0 {
					if len(sitemapSeeds) > maxPages {
						sitemapSeeds = sitemapSeeds[:maxPages]
					}
					seeds = sitemapSeeds
				}
			}
		}
		if js {
			warnings = append(warnings, "js=true 未启用：需要注入 JS 渲染器；本次证据来自静态 HTML")
		}
		if !respectRobots {
			warnings = append(warnings, "respectRobots=false 未被支持：Go 抓取器始终遵守 robots.txt")
		}
		if len(include) > 0 || len(exclude) > 0 {
			caveats = append(caveats, "include/exclude 尚未在 Go 抓取器中实现，本次结果未按该条件过滤。")
		}

		result, err := deps.Crawl(ctx, scope, crawl.CrawlOptions{
			Seeds:       seeds,
			MaxPages:    maxPages,
			MaxDepth:    maxDepth,
			Concurrency: concurrency,
		})
		if err != nil {
			return techFailDependency(err)
		}

		now := deps.NowOr()
		summary := techSummarize(result)
		pageLimitReached := summary.Attempted >= maxPages
		if pageLimitReached {
			caveats = append(caveats, fmt.Sprintf("已达到 MaxPages=%d，结果不代表站点其余部分。", maxPages))
		}
		findings := techFindings(result)
		groups := techGroupFindings(findings, "")
		failures := make([]techPageError, 0)
		for _, evidence := range result.Pages {
			if evidence.ErrorCode != "" {
				failures = append(failures, techPageError{Code: evidence.ErrorCode, Message: evidence.ErrorMessage})
			}
		}
		strategy := "full"
		mode := "site"
		if health {
			strategy = "health"
			mode = "sitemap"
		}

		report := techSiteCrawlReport{
			SchemaVersion: 1,
			GeneratedAt:   techNowISO(now),
			DataStatus:    result.Status,
			RequestStatus: techRequestStatus(result),
			Config: techCrawlConfig{
				URL:           startURL,
				Strategy:      strategy,
				Mode:          mode,
				SitemapURL:    sitemapURL,
				MaxPages:      maxPages,
				MaxDepth:      maxDepth,
				Concurrency:   concurrency,
				RespectRobots: true,
				JS:            false,
				UseSitemap:    useSitemap,
				Include:       include,
				Exclude:       exclude,
			},
			Summary:            summary,
			PageLimitReached:   pageLimitReached,
			Skipped:            result.Skipped,
			Failures:           failures,
			TopFixes:           techBuildTopFixes(techFilterRecommendation(groups, "fix"), 0),
			ReviewObservations: techBuildTopFixes(techFilterRecommendation(groups, "review"), 0),
			Warnings:           append([]string{}, result.Warnings...),
			Caveats:            caveats,
			Evidence: []techEvidence{
				{
					Source:     "crawl.Crawl",
					Status:     result.Status,
					Detail:     "站点抓取与规则证据",
					ObservedAt: techNowISO(now),
					Rows:       len(result.Pages),
				},
			},
			Provenance: techProvenance{
				ReportID:    "site-crawl",
				GeneratedAt: techNowISO(now),
				Sources:     []string{"crawl.Crawl"},
				Parameters: map[string]any{
					"url":      startURL,
					"health":   health,
					"maxPages": maxPages,
					"maxDepth": maxDepth,
				},
				Method: "受限广度优先抓取，遵守 robots 与 Crawl-delay，逐页规则评估",
			},
		}
		report.Warnings = append(report.Warnings, warnings...)
		if includeIssues {
			report.Issues = findings
		}
		if includePages {
			report.Pages = techPagesFromResult(result)
		}
		return JSONResult(result.Status, report, report.Warnings)
	}
}

// techRequestStatus 描述请求证据完整性。
func techRequestStatus(result crawl.CrawlResult) string {
	if result.Status == contracts.StatusComplete {
		return "complete"
	}
	if len(result.Skipped) > 0 || result.PagesRead > 0 {
		return "partial"
	}
	return "unavailable"
}

// ===== top-fixes =====

// techTopFixesReport 是技术修复队列。
type techTopFixesReport struct {
	SchemaVersion int              `json:"schemaVersion"`
	GeneratedAt   string           `json:"generatedAt"`
	DataStatus    string           `json:"dataStatus"`
	URL           string           `json:"url"`
	Summary       techCrawlSummary `json:"summary"`
	DataSources   techDataSources  `json:"dataSources"`
	TopFixes      []techTopFix     `json:"topFixes"`
	Warnings      []string         `json:"warnings"`
	Caveats       []string         `json:"caveats"`
	Evidence      []techEvidence   `json:"evidence"`
	Provenance    techProvenance   `json:"provenance"`
}

// techDataSources 明确各数据源状态；未接入的源标为 unavailable，不按 0 计。
type techDataSources struct {
	Crawl         techEvidenceStatus `json:"crawl"`
	SearchConsole techEvidenceStatus `json:"searchConsole"`
	Analytics     techEvidenceStatus `json:"analytics"`
}

func techTopFixesHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.Crawl == nil {
			return MissingDependency("站点抓取 (Crawl)")
		}
		params, err := ParseParams(raw)
		if err != nil {
			return techInvalidParams(err)
		}
		rawURL, err := params.RequiredString("url")
		if err != nil {
			return techInvalidParams(err)
		}
		category, _ := params.String("category")
		limit, err := techIntParam(params, "limit", 10)
		if err != nil || limit < 1 {
			return techInvalidParams(fmt.Errorf("limit 必须是正整数"))
		}
		maxPages, err := techIntParam(params, "maxPages", 500)
		if err != nil || maxPages < 1 {
			return techInvalidParams(fmt.Errorf("maxPages 必须是正整数"))
		}
		maxDepth, err := techIntParam(params, "maxDepth", 16)
		if err != nil || maxDepth < 0 {
			return techInvalidParams(fmt.Errorf("maxDepth 必须是非负整数"))
		}

		result, err := deps.Crawl(ctx, scope, crawl.CrawlOptions{
			Seeds:    []string{rawURL},
			MaxPages: maxPages,
			MaxDepth: maxDepth,
		})
		if err != nil {
			return techFailDependency(err)
		}

		now := deps.NowOr()
		findings := techFindings(result)
		groups := techGroupFindings(findings, category)
		fixes := techBuildTopFixes(techFilterRecommendation(groups, "fix"), limit)

		report := techTopFixesReport{
			SchemaVersion: 1,
			GeneratedAt:   techNowISO(now),
			DataStatus:    result.Status,
			URL:           rawURL,
			Summary:       techSummarize(result),
			DataSources: techDataSources{
				Crawl:         techEvidenceStatus{Status: result.Status, Detail: "站点抓取已执行"},
				SearchConsole: techEvidenceStatus{Status: "unavailable", Detail: "未接入 GSC 关联；搜索可见性未观测，不按 0 计"},
				Analytics:     techEvidenceStatus{Status: "unavailable", Detail: "未接入 Analytics 关联；会话/转化未观测，不按 0 计"},
			},
			TopFixes: fixes,
			Warnings: append([]string{}, result.Warnings...),
			Caveats: []string{
				"排序只在本次保留的合格 finding 内有效，抓取或分类可能被上限截断。",
				"缺失的提供方关联保持 unavailable；只有数据源完整时数值 0 才有意义。",
				"这不是排名、流量或收入的预测。",
			},
			Evidence: []techEvidence{
				{
					Source:     "crawl.Crawl",
					Status:     result.Status,
					Detail:     "技术抓取证据",
					ObservedAt: techNowISO(now),
					Rows:       len(result.Pages),
				},
			},
			Provenance: techProvenance{
				ReportID:    "top-fixes",
				GeneratedAt: techNowISO(now),
				Sources:     []string{"crawl.Crawl"},
				Parameters:  map[string]any{"url": rawURL, "category": category, "limit": limit},
				Method:      "规则命中按严重度、受影响 URL 数、修复成本打分排序",
			},
		}
		return JSONResult(result.Status, report, report.Warnings)
	}
}

// ===== internal-links =====

// techInternalLinkTarget 是目标页核验证据。
type techInternalLinkTarget struct {
	URL               string `json:"url"`
	Crawled           bool   `json:"crawled"`
	HTTPStatus        int    `json:"httpStatus,omitempty"`
	FinalURL          string `json:"finalUrl,omitempty"`
	Indexable         *bool  `json:"indexable,omitempty"`
	CanonicalURL      string `json:"canonicalUrl,omitempty"`
	CanonicalMismatch bool   `json:"canonicalMismatch"`
	Status            string `json:"status"`
	Reason            string `json:"reason,omitempty"`
}

// techInternalLinkSummary 是内链审计的覆盖计数。
type techInternalLinkSummary struct {
	PagesCrawled      int `json:"pagesCrawled"`
	URLsObserved      int `json:"urlsObserved"`
	CandidatesChecked int `json:"candidatesChecked"`
	Failed            int `json:"failed"`
	Unchecked         int `json:"unchecked"`
	Exclusions        int `json:"exclusions"`
	GapsFound         int `json:"gapsFound"`
}

// techLinkGap 是一条缺口证据；没有图证据时不会凭空生成。
type techLinkGap struct {
	TargetURL string `json:"targetUrl"`
	Reason    string `json:"reason"`
}

// techInternalLinksReport 是内链报告。
type techInternalLinksReport struct {
	SchemaVersion     int                     `json:"schemaVersion"`
	GeneratedAt       string                  `json:"generatedAt"`
	DataStatus        string                  `json:"dataStatus"`
	Mode              string                  `json:"mode"`
	Site              string                  `json:"site"`
	Target            *techInternalLinkTarget `json:"target,omitempty"`
	Aliases           []techLinkAlias         `json:"aliases"`
	LinkGraph         techEvidenceStatus      `json:"linkGraph"`
	AnchorEvidence    techEvidenceStatus      `json:"anchorEvidence"`
	PlacementEvidence techEvidenceStatus      `json:"placementEvidence"`
	Summary           techInternalLinkSummary `json:"summary"`
	Gaps              []techLinkGap           `json:"gaps"`
	Warnings          []string                `json:"warnings"`
	Caveats           []string                `json:"caveats"`
	Evidence          []techEvidence          `json:"evidence"`
	Provenance        techProvenance          `json:"provenance"`
}

// techLinkAlias 是重定向或 canonical 指向的另一地址。
type techLinkAlias struct {
	URL   string `json:"url"`
	Final string `json:"final"`
	Kind  string `json:"kind"`
}

func techInternalLinksHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.Crawl == nil {
			return MissingDependency("站点抓取 (Crawl)")
		}
		params, err := ParseParams(raw)
		if err != nil {
			return techInvalidParams(err)
		}
		site, err := params.RequiredString("site")
		if err != nil {
			return techInvalidParams(err)
		}
		startURL, err := techStartURL(site)
		if err != nil {
			return techInvalidParams(err)
		}
		targetRaw, _ := params.String("targetUrl")
		var targetURL string
		if targetRaw != "" {
			parsed, parseErr := url.Parse(targetRaw)
			if parseErr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				return techInvalidParams(fmt.Errorf("targetUrl 必须是 http(s) 绝对地址"))
			}
			targetURL = techNormalizeURL(targetRaw)
		}
		maxPages, err := techIntParam(params, "maxPages", 500)
		if err != nil {
			return techInvalidParams(err)
		}
		if maxPages < 1 {
			maxPages = 500
		}
		if maxPages > 5000 {
			maxPages = 5000
		}

		seeds := []string{startURL}
		if targetURL != "" {
			seeds = []string{targetURL, startURL}
		}
		result, err := deps.Crawl(ctx, scope, crawl.CrawlOptions{
			Seeds:    seeds,
			MaxPages: maxPages,
			MaxDepth: 16,
		})
		if err != nil {
			return techFailDependency(err)
		}

		now := deps.NowOr()
		mode := "site"
		if targetURL != "" {
			mode = "url"
		}
		aliases := techLinkAliases(result)
		target := techCheckLinkTarget(result, targetURL)
		gaps := make([]techLinkGap, 0, 1)
		if target != nil && target.Status != "linkable" {
			gaps = append(gaps, techLinkGap{TargetURL: target.URL, Reason: target.Status})
		}

		dataStatus := result.Status
		if target != nil && target.Status != "linkable" {
			dataStatus = contracts.StatusPartial
		}

		report := techInternalLinksReport{
			SchemaVersion: 1,
			GeneratedAt:   techNowISO(now),
			DataStatus:    dataStatus,
			Mode:          mode,
			Site:          site,
			Target:        target,
			Aliases:       aliases,
			LinkGraph: techEvidenceStatus{
				Status: "unavailable",
				Detail: "当前抓取证据只暴露页面级规则与 canonical/redirect，不暴露链接边；无法据此证明缺口或锚文本",
			},
			AnchorEvidence: techEvidenceStatus{
				Status: "unavailable",
				Detail: "抓取证据未导出页面正文句子与锚文本，不生成锚文本或放置建议",
			},
			PlacementEvidence: techEvidenceStatus{
				Status: "unavailable",
				Detail: "抓取证据未导出正文段落，不生成放置句子或相似度推断",
			},
			Summary: techInternalLinkSummary{
				PagesCrawled:      len(result.Pages),
				URLsObserved:      len(result.Pages) + len(result.Skipped),
				CandidatesChecked: 0,
				Failed:            countFailedPages(result),
				Unchecked:         len(result.Skipped),
				Exclusions:        countNonIndexable(result),
				GapsFound:         len(gaps),
			},
			Gaps:     gaps,
			Warnings: append([]string{}, result.Warnings...),
			Caveats: []string{
				"抓取证据不包含链接图、锚文本和正文段落；absence 不代表页面之间没有链接。",
				"查询重叠不等于应该加链接，也不证明加链接会提升排名。",
				"优先级是启发式，不是影响估算。",
				"未接入决策模型，判分与放置建议不生成。",
			},
			Evidence: []techEvidence{
				{
					Source:     "crawl.Crawl",
					Status:     result.Status,
					Detail:     "抓取页面、canonical 与重定向证据",
					ObservedAt: techNowISO(now),
					Rows:       len(result.Pages),
				},
			},
			Provenance: techProvenance{
				ReportID:    "internal-links",
				GeneratedAt: techNowISO(now),
				Sources:     []string{"crawl.Crawl"},
				Parameters:  map[string]any{"site": site, "targetUrl": targetURL, "maxPages": maxPages},
				Method:      "抓取页面证据与 canonical/redirect 别名关系；链接图与锚文本证据不可得",
			},
		}
		return JSONResult(dataStatus, report, report.Warnings)
	}
}

// techLinkAliases 从重定向链与 canonical 还原别名关系。
func techLinkAliases(result crawl.CrawlResult) []techLinkAlias {
	aliases := make([]techLinkAlias, 0)
	seen := map[string]bool{}
	for _, evidence := range result.Pages {
		for _, hop := range evidence.RedirectChain {
			key := "redirect|" + hop.From + "|" + hop.Location
			if seen[key] {
				continue
			}
			seen[key] = true
			aliases = append(aliases, techLinkAlias{URL: hop.From, Final: hop.Location, Kind: "redirect"})
		}
		if evidence.Canonical.Status == "single" && evidence.Canonical.Mismatch && evidence.Canonical.URL != "" {
			key := "canonical|" + evidence.RequestedURL + "|" + evidence.Canonical.URL
			if !seen[key] {
				seen[key] = true
				aliases = append(aliases, techLinkAlias{URL: evidence.RequestedURL, Final: evidence.Canonical.URL, Kind: "canonical"})
			}
		}
	}
	sort.SliceStable(aliases, func(i, j int) bool {
		if aliases[i].URL != aliases[j].URL {
			return aliases[i].URL < aliases[j].URL
		}
		return aliases[i].Final < aliases[j].Final
	})
	return aliases
}

// techCheckLinkTarget 核验目标页是否可被链接。
func techCheckLinkTarget(result crawl.CrawlResult, targetURL string) *techInternalLinkTarget {
	if targetURL == "" {
		return nil
	}
	target := &techInternalLinkTarget{URL: targetURL, Status: "target-not-crawled"}
	for _, evidence := range result.Pages {
		if !techSamePageURL(evidence.RequestedURL, targetURL) && !techSamePageURL(evidence.FinalURL, targetURL) {
			continue
		}
		target.Crawled = true
		target.HTTPStatus = evidence.HTTPStatus
		target.FinalURL = evidence.FinalURL
		target.CanonicalURL = evidence.Canonical.URL
		target.CanonicalMismatch = evidence.Canonical.Mismatch
		if techPageAnalyzed(evidence) {
			indexable := !techHasRule(evidence, "noindex")
			target.Indexable = &indexable
		}
		switch {
		case evidence.ErrorCode != "" || evidence.HTTPStatus >= 400:
			target.Status = "target-not-linkable"
			target.Reason = "目标页抓取失败或返回错误状态"
		case target.Indexable != nil && !*target.Indexable:
			target.Status = "target-not-linkable"
			target.Reason = "目标页声明 noindex"
		case evidence.Canonical.Mismatch && evidence.Canonical.URL != "":
			target.Status = "target-not-linkable"
			target.Reason = "目标页 canonical 指向其他页面"
		default:
			target.Status = "linkable"
		}
		return target
	}
	target.Reason = "目标页不在本次抓取结果中，无法核验可链接性"
	return target
}

func countFailedPages(result crawl.CrawlResult) int {
	count := 0
	for _, evidence := range result.Pages {
		if evidence.ErrorCode != "" || evidence.HTTPStatus >= 400 {
			count++
		}
	}
	return count
}

func countNonIndexable(result crawl.CrawlResult) int {
	count := 0
	for _, evidence := range result.Pages {
		if techHasRule(evidence, "noindex") {
			count++
		}
	}
	return count
}

// ===== crawler-rules =====

// techRuleCatalogEntry 是清单中的一条规则。
type techRuleCatalogEntry struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Severity        string   `json:"severity"`
	Recommendation  string   `json:"recommendation"`
	EvidenceFields  []string `json:"evidenceFields"`
	WhyItMatters    string   `json:"whyItMatters"`
	HowToFix        string   `json:"howToFix"`
	ImpactIfIgnored string   `json:"impactIfIgnored"`
	HowToVerify     string   `json:"howToVerify"`
}

// techCrawlerRulesReport 是规则目录。
type techCrawlerRulesReport struct {
	SchemaVersion       int                    `json:"schemaVersion"`
	GeneratedAt         string                 `json:"generatedAt"`
	DataStatus          string                 `json:"dataStatus"`
	Category            string                 `json:"category,omitempty"`
	Rules               []techRuleCatalogEntry `json:"rules"`
	RuleIDs             []string               `json:"ruleIds"`
	AvailableCategories []string               `json:"availableCategories"`
	Caveats             []string               `json:"caveats"`
	Evidence            []techEvidence         `json:"evidence"`
	Provenance          techProvenance         `json:"provenance"`
}

func techCrawlerRulesHandler() Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		params, err := ParseParams(raw)
		if err != nil {
			return techInvalidParams(err)
		}
		category, _ := params.String("category")
		now := time.Now()
		report := techCrawlerRulesReport{
			SchemaVersion:       1,
			GeneratedAt:         techNowISO(now),
			DataStatus:          contracts.StatusComplete,
			Category:            category,
			Rules:               []techRuleCatalogEntry{},
			RuleIDs:             []string{},
			AvailableCategories: techRuleCategories(),
			Caveats: []string{
				"列出规则不代表站点触发了它，也不代表该约定是搜索引擎的硬性要求。",
				"默认严重度是通用分诊元数据，不是实际优先级。",
				"名称相近的规则不保证来自同一套判定语义。",
			},
			Evidence: []techEvidence{
				{
					Source:     "internal/crawl/rules.go",
					Status:     "available",
					Detail:     "Go 抓取器实际可产出的规则集合",
					ObservedAt: techNowISO(now),
				},
			},
			Provenance: techProvenance{
				ReportID:    "crawler-rules",
				GeneratedAt: techNowISO(now),
				Sources:     []string{"internal/crawl/rules.go", "upstream rules.ts"},
				Parameters:  map[string]any{"category": category},
				Method:      "静态规则目录；不执行抓取",
			},
		}
		for _, rule := range techRuleCatalog {
			if category != "" && rule.Category != category {
				continue
			}
			report.Rules = append(report.Rules, techCatalogEntry(rule))
			report.RuleIDs = append(report.RuleIDs, rule.ID)
		}
		if len(report.Rules) == 0 {
			report.DataStatus = contracts.StatusEmpty
		}
		return JSONResult(report.DataStatus, report, nil)
	}
}

func techCatalogEntry(rule techRuleSpec) techRuleCatalogEntry {
	fields := rule.EvidenceFields
	if fields == nil {
		fields = []string{}
	}
	return techRuleCatalogEntry{
		ID:              rule.ID,
		Title:           rule.Title,
		Category:        rule.Category,
		Severity:        rule.Severity,
		Recommendation:  rule.Recommendation,
		EvidenceFields:  fields,
		WhyItMatters:    rule.WhyItMatters,
		HowToFix:        rule.HowToFix,
		ImpactIfIgnored: rule.ImpactIfIgnored,
		HowToVerify:     rule.HowToVerify,
	}
}

func techRuleCategories() []string {
	seen := map[string]bool{}
	categories := make([]string, 0)
	for _, rule := range techRuleCatalog {
		if seen[rule.Category] {
			continue
		}
		seen[rule.Category] = true
		categories = append(categories, rule.Category)
	}
	sort.Strings(categories)
	return categories
}

// ===== explain-crawl-issue =====

// techExplainIssueReport 是单条规则解释。
type techExplainIssueReport struct {
	SchemaVersion   int            `json:"schemaVersion"`
	GeneratedAt     string         `json:"generatedAt"`
	DataStatus      string         `json:"dataStatus"`
	RuleID          string         `json:"ruleId"`
	Title           string         `json:"title"`
	Category        string         `json:"category"`
	Severity        string         `json:"severity"`
	Recommendation  string         `json:"recommendation"`
	EvidenceFields  []string       `json:"evidenceFields"`
	WhyItMatters    string         `json:"whyItMatters"`
	HowToFix        string         `json:"howToFix"`
	ImpactIfIgnored string         `json:"impactIfIgnored"`
	HowToVerify     string         `json:"howToVerify"`
	Caveats         []string       `json:"caveats"`
	Evidence        []techEvidence `json:"evidence"`
	Provenance      techProvenance `json:"provenance"`
}

func techExplainCrawlIssueHandler() Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		params, err := ParseParams(raw)
		if err != nil {
			return techInvalidParams(err)
		}
		ruleID, err := params.RequiredString("ruleId")
		if err != nil {
			return techInvalidParams(err)
		}
		rule, ok := techRuleByID(ruleID)
		if !ok {
			return techInvalidParams(fmt.Errorf("未知规则: %s", ruleID))
		}
		now := time.Now()
		entry := techCatalogEntry(rule)
		report := techExplainIssueReport{
			SchemaVersion:   1,
			GeneratedAt:     techNowISO(now),
			DataStatus:      contracts.StatusComplete,
			RuleID:          entry.ID,
			Title:           entry.Title,
			Category:        entry.Category,
			Severity:        entry.Severity,
			Recommendation:  entry.Recommendation,
			EvidenceFields:  entry.EvidenceFields,
			WhyItMatters:    entry.WhyItMatters,
			HowToFix:        entry.HowToFix,
			ImpactIfIgnored: entry.ImpactIfIgnored,
			HowToVerify:     entry.HowToVerify,
			Caveats: []string{
				"说明描述的是被检查的条件，不代表搜索引擎处罚或必然的排名影响。",
				"默认严重度是通用优先级元数据，不是实际紧急程度。",
				"规则定义本身不证明任何页面触发过它，需结合抓取证据核对。",
			},
			Evidence: []techEvidence{
				{
					Source:     "internal/reports/technical.go",
					Status:     "available",
					Detail:     "规则定义与证据字段",
					ObservedAt: techNowISO(now),
				},
			},
			Provenance: techProvenance{
				ReportID:    "explain-crawl-issue",
				GeneratedAt: techNowISO(now),
				Sources:     []string{"internal/reports/technical.go"},
				Parameters:  map[string]any{"ruleId": ruleID},
				Method:      "静态规则说明",
			},
		}
		return JSONResult(contracts.StatusComplete, report, nil)
	}
}

// ===== redirect-trace =====

// techRedirectStep 是一条重定向跳转。
type techRedirectStep struct {
	Index      int    `json:"index"`
	URL        string `json:"url"`
	Status     int    `json:"status"`
	Location   string `json:"location,omitempty"`
	NextURL    string `json:"nextUrl,omitempty"`
	DurationMS int64  `json:"durationMs"`
}

// techRedirectSummary 是重定向链的结论。
type techRedirectSummary struct {
	Hops           int      `json:"hops"`
	FinalStatus    *int     `json:"finalStatus"`
	Outcome        string   `json:"outcome"`
	FinalIndexable *bool    `json:"finalIndexable,omitempty"`
	Issues         []string `json:"issues"`
}

// techRedirectFinalPage 是最终页检查。
type techRedirectFinalPage struct {
	URL             string `json:"url"`
	Title           string `json:"title,omitempty"`
	Canonical       string `json:"canonical,omitempty"`
	CanonicalStatus string `json:"canonicalStatus,omitempty"`
	MetaRobots      string `json:"metaRobots,omitempty"`
	Indexable       *bool  `json:"indexable"`
}

// techRedirectTraceReport 是重定向跟踪结果。
type techRedirectTraceReport struct {
	SchemaVersion int                    `json:"schemaVersion"`
	GeneratedAt   string                 `json:"generatedAt"`
	DataStatus    string                 `json:"dataStatus"`
	URL           string                 `json:"url"`
	FinalURL      string                 `json:"finalUrl"`
	Summary       techRedirectSummary    `json:"summary"`
	Chain         []techRedirectStep     `json:"chain"`
	FinalPage     *techRedirectFinalPage `json:"finalPage,omitempty"`
	Warnings      []string               `json:"warnings"`
	Caveats       []string               `json:"caveats"`
	Evidence      []techEvidence         `json:"evidence"`
	Provenance    techProvenance         `json:"provenance"`
}

func techRedirectTraceHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.FetchPage == nil {
			return MissingDependency("页面抓取 (FetchPage)")
		}
		params, err := ParseParams(raw)
		if err != nil {
			return techInvalidParams(err)
		}
		rawURL, err := params.RequiredString("url")
		if err != nil {
			return techInvalidParams(err)
		}
		maxHopsFloat, err := techNumberParam(params, "maxHops", 10)
		if err != nil {
			return techInvalidParams(err)
		}
		maxHops := int(math.Trunc(maxHopsFloat))
		if maxHops < 1 {
			return techInvalidParams(fmt.Errorf("maxHops 必须大于 0"))
		}

		evidence, fetchErr := deps.FetchPage(ctx, rawURL, crawl.CrawlOptions{MaxRedirects: maxHops})
		if fetchErr != nil && evidence.ErrorCode == "" {
			return techFailDependency(fetchErr)
		}
		now := deps.NowOr()

		chain := make([]techRedirectStep, 0, len(evidence.RedirectChain))
		for index, hop := range evidence.RedirectChain {
			chain = append(chain, techRedirectStep{
				Index:    index + 1,
				URL:      hop.From,
				Status:   hop.Status,
				Location: hop.Location,
				NextURL:  hop.Location,
			})
		}
		if evidence.FinalURL != "" && evidence.HTTPStatus != 0 {
			chain = append(chain, techRedirectStep{
				Index:      len(chain) + 1,
				URL:        evidence.FinalURL,
				Status:     evidence.HTTPStatus,
				DurationMS: evidence.DurationMS,
			})
		}

		outcome := "done"
		switch evidence.ErrorCode {
		case crawl.CodeRedirectLoop:
			outcome = "loop"
		case crawl.CodeTooManyRedirects:
			outcome = "too_many"
		case crawl.CodeTimeout:
			outcome = "timeout"
		case "":
		default:
			outcome = "error"
		}

		var finalStatus *int
		if evidence.HTTPStatus != 0 {
			value := evidence.HTTPStatus
			finalStatus = &value
		}
		var finalPage *techRedirectFinalPage
		var finalIndexable *bool
		if evidence.HTTPStatus > 0 && techPageAnalyzed(evidence) {
			indexable := !techHasRule(evidence, "noindex")
			finalIndexable = &indexable
			metaRobots := ""
			if techHasRule(evidence, "noindex") {
				metaRobots = "noindex"
			}
			if techHasRule(evidence, "nofollow") {
				if metaRobots != "" {
					metaRobots += ", "
				}
				metaRobots += "nofollow"
			}
			finalPage = &techRedirectFinalPage{
				URL:             evidence.FinalURL,
				Title:           evidence.Title,
				Canonical:       evidence.Canonical.URL,
				CanonicalStatus: evidence.Canonical.Status,
				MetaRobots:      metaRobots,
				Indexable:       finalIndexable,
			}
		}

		issues := techRedirectIssues(evidence, outcome, finalIndexable)
		warnings := make([]string, 0, 2)
		if evidence.ErrorCode != "" {
			warnings = append(warnings, evidence.ErrorCode+": "+evidence.ErrorMessage)
		}
		if fetchErr != nil {
			warnings = append(warnings, fetchErr.Error())
		}

		dataStatus := contracts.StatusComplete
		if outcome != "done" {
			if len(chain) > 0 || evidence.HTTPStatus != 0 {
				dataStatus = contracts.StatusPartial
			} else {
				dataStatus = contracts.StatusFailed
			}
		}

		report := techRedirectTraceReport{
			SchemaVersion: 1,
			GeneratedAt:   techNowISO(now),
			DataStatus:    dataStatus,
			URL:           rawURL,
			FinalURL:      evidence.FinalURL,
			Summary: techRedirectSummary{
				Hops:           len(evidence.RedirectChain),
				FinalStatus:    finalStatus,
				Outcome:        outcome,
				FinalIndexable: finalIndexable,
				Issues:         issues,
			},
			Chain:     chain,
			FinalPage: finalPage,
			Warnings:  warnings,
			Caveats: []string{
				"跟踪是执行机器与时刻的单次观测；CDN、地域、Cookie 或后续部署可能不同。",
				"指向他处的 canonical 或 302 可能是有意设计。",
				"JS 渲染影响最终页抽取，不影响 HTTP 跳转链。",
				"抓取证据只记录整条链的总耗时，不提供逐跳耗时；chain 中的 durationMs 只在最终页有值。",
				"未解析成功时 finalPage 缺省，索引性保持未观测，不视为可索引。",
			},
			Evidence: []techEvidence{
				{
					Source:     "crawl.FetchPage",
					Status:     dataStatus,
					Detail:     fmt.Sprintf("重定向链 %d 跳", len(evidence.RedirectChain)),
					Location:   evidence.FinalURL,
					ObservedAt: techNowISO(now),
					Rows:       len(chain),
				},
			},
			Provenance: techProvenance{
				ReportID:    "redirect-trace",
				GeneratedAt: techNowISO(now),
				Sources:     []string{"crawl.FetchPage"},
				Parameters:  map[string]any{"url": rawURL, "maxHops": maxHops},
				Method:      "逐跳跟随重定向并核对最终页 canonical 与索引信号",
			},
		}
		return JSONResult(dataStatus, report, warnings)
	}
}

// techRedirectIssues 汇总重定向链问题。
func techRedirectIssues(evidence crawl.PageEvidence, outcome string, finalIndexable *bool) []string {
	issues := make([]string, 0, 4)
	switch outcome {
	case "loop":
		issues = append(issues, "redirect-loop")
	case "too_many":
		issues = append(issues, "too-many-redirects")
	}
	if evidence.ErrorCode == crawl.CodeRedirectInvalid {
		issues = append(issues, "redirect-without-location")
	}
	if evidence.HTTPStatus >= 400 && evidence.HTTPStatus < 500 {
		issues = append(issues, "final-4xx")
	}
	if evidence.HTTPStatus >= 500 {
		issues = append(issues, "final-5xx")
	}
	if finalIndexable != nil && !*finalIndexable {
		issues = append(issues, "non-indexable-final")
	}
	if evidence.Canonical.Status == "single" && evidence.Canonical.Mismatch && evidence.Canonical.URL != "" {
		issues = append(issues, "canonical-mismatch")
	}
	return issues
}

// ===== performance-audit =====

// techPerformanceReport 是性能审计结果；lab/field/fallback 严格分列。
type techPerformanceReport struct {
	SchemaVersion     int                                `json:"schemaVersion"`
	GeneratedAt       string                             `json:"generatedAt"`
	DataStatus        string                             `json:"dataStatus"`
	URL               string                             `json:"url"`
	FinalURL          string                             `json:"finalUrl,omitempty"`
	Strategy          string                             `json:"strategy"`
	RequestedStrategy string                             `json:"requestedStrategy,omitempty"`
	Source            string                             `json:"source"`
	LabDataStatus     performance.LabStatus              `json:"labDataStatus"`
	Score             *int                               `json:"score,omitempty"`
	LabMetrics        map[string]performance.LabMetric   `json:"labMetrics,omitempty"`
	LabWarnings       []string                           `json:"labWarnings,omitempty"`
	FieldDataStatus   performance.FieldStatus            `json:"fieldDataStatus"`
	FieldMetrics      map[string]performance.FieldMetric `json:"fieldMetrics,omitempty"`
	FieldData         *performance.FieldData             `json:"fieldData,omitempty"`
	Fallback          *performance.FallbackEvidence      `json:"fallback,omitempty"`
	Caveats           []string                           `json:"caveats"`
	Evidence          []techEvidence                     `json:"evidence"`
	Provenance        techProvenance                     `json:"provenance"`
}

func techPerformanceAuditHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.Performance == nil {
			return MissingDependency("性能审计 (Performance)")
		}
		params, err := ParseParams(raw)
		if err != nil {
			return techInvalidParams(err)
		}
		rawURL, err := params.RequiredString("url")
		if err != nil {
			return techInvalidParams(err)
		}
		strategy, _ := params.String("strategy")
		if strategy == "" {
			strategy = "mobile"
		}
		if strategy != "mobile" && strategy != "desktop" {
			return techInvalidParams(fmt.Errorf("strategy 必须是 mobile 或 desktop"))
		}

		result, err := deps.Performance(ctx, rawURL)
		if err != nil {
			return techFailDependency(err)
		}
		now := deps.NowOr()

		source := "fetch-fallback"
		if result.Lab.Status == "available" {
			source = "lighthouse"
		}
		caveats := append([]string{}, result.Caveats...)
		if strategy == "desktop" && result.Strategy != "desktop" {
			caveats = append(caveats, "desktop 策略尚未在 Go 运行时实现；本次实际按 mobile 运行，不把两者当作等价人群。")
		}
		caveats = append(caveats,
			"Lighthouse 是单次受控 lab 运行，分数与耗时可能在多次运行间波动，不是 field Core Web Vitals。",
			"fetch-fallback 的 DurationMS 是完整本地抓取流程耗时，不是 TTFB、LCP、CLS、TBT 或 INP，也不构成分数。",
			"不要把 lab 与 field 合并成新分数；源站级 CrUX 不等于页面级证据。",
		)

		warnings := make([]string, 0)
		if result.Lab.Status != "available" {
			warnings = append(warnings, result.Lab.Reason)
		}

		report := techPerformanceReport{
			SchemaVersion:     1,
			GeneratedAt:       techNowISO(now),
			DataStatus:        result.Status,
			URL:               result.URL,
			FinalURL:          result.Lab.FinalURL,
			Strategy:          result.Strategy,
			RequestedStrategy: strategy,
			Source:            source,
			LabDataStatus:     result.Lab.LabStatus,
			Score:             result.Lab.Score,
			LabMetrics:        result.Lab.Metrics,
			LabWarnings:       result.Lab.RunWarnings,
			FieldDataStatus:   result.Field.FieldStatus,
			FieldMetrics:      result.Field.Metrics,
			FieldData:         result.Field.Data,
			Fallback:          result.Fallback,
			Caveats:           caveats,
			Evidence: []techEvidence{
				{
					Source:     "performance.Performance",
					Status:     result.Status,
					Detail:     "lab/field/fallback 分列结果",
					ObservedAt: techNowISO(now),
				},
			},
			Provenance: techProvenance{
				ReportID:    "performance-audit",
				GeneratedAt: techNowISO(now),
				Sources:     []string{"performance.Performance"},
				Parameters:  map[string]any{"url": rawURL, "strategy": strategy},
				Method:      "Lighthouse lab 与 CrUX field 分离获取；lab 不可用时仅保留未评分 HTTP 回退证据",
			},
		}
		if report.FinalURL == "" && result.Fallback != nil {
			report.FinalURL = result.Fallback.FinalURL
		}
		return JSONResult(result.Status, report, warnings)
	}
}

// techRuleCatalog 是 Go 抓取器实际可产出的 22 条规则及其证据要求。
// 规则 ID、标题与严重度来自 internal/crawl/rules.go；说明文字参考上游 rules.ts。
var techRuleCatalog = []techRuleSpec{
	{
		ID:              "missing_title",
		Title:           "Title missing",
		Category:        "metadata",
		Severity:        "high",
		Recommendation:  "fix",
		EvidenceFields:  []string{"response.status", "page.title"},
		WhyItMatters:    "The title is the main search-result headline and one of the clearest page-topic signals. Without it, search engines invent a label and users get a weaker reason to click.",
		HowToFix:        "Add one descriptive title that names the page topic and matches the main query intent. Keep it useful for humans first.",
		ImpactIfIgnored: "The page can look vague in search results, earn lower CTR, and send weaker relevance signals.",
		HowToVerify:     "Re-run `seo audit-page --url <url>` and confirm the title is present in the page audit output.",
	},
	{
		ID:              "empty_title",
		Title:           "Title empty",
		Category:        "metadata",
		Severity:        "high",
		Recommendation:  "fix",
		EvidenceFields:  []string{"response.status", "page.title", "page.titlePresent"},
		WhyItMatters:    "The page has a <title> element with no text. Search engines treat it like a missing title and write their own headline for the result.",
		HowToFix:        "Fill the title element with a descriptive title that names the page topic. An empty title usually means a template field or CMS value is blank.",
		ImpactIfIgnored: "The page can look vague in search results, earn lower CTR, and send weaker relevance signals.",
		HowToVerify:     "Re-run the crawl and confirm the title element has text.",
	},
	{
		ID:              "h1_missing",
		Title:           "Missing H1",
		Category:        "headings",
		Severity:        "low",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.h1", "page.h1Count"},
		WhyItMatters:    "A descriptive main heading helps readers and assistive technology identify the page topic and navigate its content.",
		HowToFix:        "Add one clear H1 near the top of the main content. Make it describe the specific page, not just a generic section label.",
		ImpactIfIgnored: "The visible document outline may be less clear to readers and assistive technology.",
		HowToVerify:     "Re-run the crawl and confirm an H1 describes the page’s main visible topic.",
	},
	{
		ID:              "h1_multiple",
		Title:           "Multiple H1 headings",
		Category:        "headings",
		Severity:        "low",
		Recommendation:  "review",
		EvidenceFields:  []string{"page.h1", "page.h1Count"},
		WhyItMatters:    "Multiple H1 headings are valid HTML. Keeping one H1 is a common convention that keeps the visible document outline clear for readers and assistive technology. This is a convention heuristic, not a search-engine requirement.",
		HowToFix:        "Review the headings before changing anything. If one heading describes the whole page, keep it as the H1 and move the others to H2 or below so the outline stays consistent.",
		ImpactIfIgnored: "The visible document outline may be harder to scan, and templates can drift into inconsistent heading use.",
		HowToVerify:     "Re-run the crawl and confirm h1Count matches the intended heading structure.",
	},
	{
		ID:              "missing_meta_description",
		Title:           "Meta description missing",
		Category:        "metadata",
		Severity:        "medium",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.metaDescription"},
		WhyItMatters:    "The meta description is often used as search-result copy. Without it, search engines choose their own snippet.",
		HowToFix:        "Write a concise, unique description that explains the page value and matches the main search intent.",
		ImpactIfIgnored: "Search snippets may be generic or less persuasive, especially on pages that already rank.",
		HowToVerify:     "Re-run the crawl and confirm the page has a meta description.",
	},
	{
		ID:              "empty_meta_description",
		Title:           "Meta description empty",
		Category:        "metadata",
		Severity:        "medium",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.metaDescription"},
		WhyItMatters:    "The page has a meta description tag with no content, so search engines choose their own snippet. An empty tag usually means a template field or CMS value is blank.",
		HowToFix:        "Fill the content attribute with a concise, unique description, or fix the template value that leaves it blank.",
		ImpactIfIgnored: "Search snippets may be generic or less persuasive, especially on pages that already rank.",
		HowToVerify:     "Re-run the crawl and confirm the meta description has content.",
	},
	{
		ID:              "canonical_missing",
		Title:           "Canonical missing",
		Category:        "canonical",
		Severity:        "low",
		Recommendation:  "review",
		EvidenceFields:  []string{"page.canonicalCandidates", "page.canonicalStatus"},
		WhyItMatters:    "The page did not declare a canonical. That is often fine for a unique URL. It matters when parameter, protocol, pagination, or duplicate-content variants need a preferred URL.",
		HowToFix:        "First check whether equivalent URL variants exist. Add a self-referencing canonical only when the site uses canonical tags as part of a deliberate duplicate-URL strategy.",
		ImpactIfIgnored: "A unique page may need no action. If duplicate variants exist, search engines can choose a different preferred URL.",
		HowToVerify:     "Re-run the crawl and confirm the canonical field is present and points to the preferred URL.",
	},
	{
		ID:              "canonical_conflict",
		Title:           "Canonical declarations conflict",
		Category:        "canonical",
		Severity:        "high",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.canonicalCandidates", "page.canonicalStatus"},
		WhyItMatters:    "Different canonical targets in HTML or HTTP headers give search engines contradictory consolidation signals.",
		HowToFix:        "Choose one preferred absolute URL and make every canonical declaration agree, or remove the extra declaration source.",
		ImpactIfIgnored: "Search engines may ignore the declarations or select a different canonical than the site intended.",
		HowToVerify:     "Re-run the crawl and confirm canonicalStatus is single with one intended target.",
	},
	{
		ID:              "canonical_multiple",
		Title:           "Canonical declared more than once",
		Category:        "canonical",
		Severity:        "low",
		Recommendation:  "review",
		EvidenceFields:  []string{"page.canonicalCandidates", "page.canonicalStatus"},
		WhyItMatters:    "Repeated canonical declarations are error-prone even when they currently point to the same URL.",
		HowToFix:        "Keep one canonical method per response where practical. If HTML and HTTP headers are both required, keep their targets identical.",
		ImpactIfIgnored: "A future template or header change can create a hidden canonical conflict.",
		HowToVerify:     "Re-run the crawl and confirm canonicalStatus is single.",
	},
	{
		ID:              "canonical_outside_head",
		Title:           "Canonical outside document head",
		Category:        "canonical",
		Severity:        "medium",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.canonicalCandidates", "page.canonicalStatus"},
		WhyItMatters:    "Google only accepts an HTML canonical link element in the document head.",
		HowToFix:        "Move the canonical link element into a valid head section and keep one absolute preferred URL.",
		ImpactIfIgnored: "The body declaration may be ignored, leaving the page without the intended canonical signal.",
		HowToVerify:     "Re-run the crawl and confirm the canonical candidate source is html-head.",
	},
	{
		ID:              "canonical_invalid",
		Title:           "Canonical URL invalid",
		Category:        "canonical",
		Severity:        "high",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.canonicalRaw", "page.canonical"},
		WhyItMatters:    "A malformed or non-HTTP canonical cannot identify a valid preferred page and may be ignored by search engines.",
		HowToFix:        "Replace it with one absolute HTTP or HTTPS URL for the intended preferred page.",
		ImpactIfIgnored: "Search engines receive unusable consolidation evidence and may choose a different canonical on their own.",
		HowToVerify:     "Re-run the page audit and confirm the canonical resolves to the intended HTTP or HTTPS URL.",
	},
	{
		ID:              "canonical_mismatch",
		Title:           "Canonical differs from final URL",
		Category:        "canonical",
		Severity:        "medium",
		Recommendation:  "review",
		EvidenceFields:  []string{"page.canonical", "page.finalUrl"},
		WhyItMatters:    "A canonical pointing somewhere else tells search engines that another URL may be the preferred page. That is useful when intentional and risky when accidental.",
		HowToFix:        "If this page should rank, make the canonical self-referencing. If another URL is preferred, make sure internal links and redirects also point there.",
		ImpactIfIgnored: "Search engines may consolidate signals into the wrong URL or drop this URL from search results.",
		HowToVerify:     "Re-run the page audit and confirm the canonical matches the fetched final URL, or inspect the preferred target instead.",
	},
	{
		ID:              "redirected_url",
		Title:           "URL redirects elsewhere",
		Category:        "response",
		Severity:        "low",
		Recommendation:  "review",
		EvidenceFields:  []string{"page.url", "page.finalUrl", "page.status"},
		WhyItMatters:    "This crawl reached the page through a redirect. A direct redirect can be intentional. It becomes worth fixing when internal links, canonicals, or sitemap entries still point to the old URL.",
		HowToFix:        "Check why the old URL was requested. Update internal links, canonicals, and sitemap entries to the final URL when appropriate. Keep one direct 301 when the old URL must remain supported.",
		ImpactIfIgnored: "An avoidable redirect adds a request and can turn into a chain later. An intentional direct redirect needs no change.",
		HowToVerify:     "Re-run the crawl and confirm the requested URL is the same as the final URL, or that the redirect is intentional.",
	},
	{
		ID:              "redirect_chain",
		Title:           "Redirect chain",
		Category:        "response",
		Severity:        "low",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.redirectChain"},
		WhyItMatters:    "Multiple redirect hops slow users and crawlers, and each hop is another place a migration can break.",
		HowToFix:        "Point internal links, canonicals, and sitemap URLs directly at the final destination. Keep only one necessary 301 from old URLs.",
		ImpactIfIgnored: "Pages load slower, crawl paths are less clear, and future redirects can turn into loops or dead ends.",
		HowToVerify:     "Re-run the crawl and confirm fetchDiagnostics.redirectChain has zero or one hop.",
	},
	{
		ID:              "client_error",
		Title:           "Client error response",
		Category:        "response",
		Severity:        "high",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.status"},
		WhyItMatters:    "A 4xx URL is a dead end for users and search engines. Internal links to 4xx pages waste crawl attention and leak authority.",
		HowToFix:        "Restore the page, update links to the correct URL, or add one direct 301 to the best replacement.",
		ImpactIfIgnored: "Users hit broken pages and search engines may drop the URL or reduce trust in nearby internal links.",
		HowToVerify:     "Re-run the crawl and confirm the URL returns a 2xx status or redirects once to a useful replacement.",
	},
	{
		ID:              "server_error",
		Title:           "Server error response",
		Category:        "response",
		Severity:        "high",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.status"},
		WhyItMatters:    "A 5xx means the server failed to deliver the page. Persistent 5xx errors can slow crawling and remove pages from search.",
		HowToFix:        "Check application logs, hosting health, upstream services, and cache/CDN rules. Return 200 when fixed, or 503 only for planned maintenance.",
		ImpactIfIgnored: "Search engines may crawl less often and users cannot reach the affected pages.",
		HowToVerify:     "Re-run the crawl and confirm the affected URL no longer returns a 5xx status.",
	},
	{
		ID:              "soft_404",
		Title:           "Soft 404",
		Category:        "response",
		Severity:        "high",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.status", "page.title", "page.textSample"},
		WhyItMatters:    "Known-nonexistent URLs returned a successful response or redirected to another successful page. Search engines and users cannot reliably distinguish missing content from a real page.",
		HowToFix:        "Return 404 or 410 for missing URLs. If a replacement exists, redirect only the specific retired URL to its closest relevant replacement rather than sending every unknown path to a generic page.",
		ImpactIfIgnored: "Missing URLs can remain in crawl queues, waste crawl attention, and create confusing search or monitoring evidence.",
		HowToVerify:     "Request several made-up paths, including one at the site root and one nested path, and confirm each returns 404 or 410 without redirecting to a generic successful page.",
	},
	{
		ID:              "slow_response",
		Title:           "Slow response",
		Category:        "performance",
		Severity:        "low",
		Recommendation:  "review",
		EvidenceFields:  []string{"page.durationMs"},
		WhyItMatters:    "The crawler observed a slow HTML response. One request is a diagnostic sample, not a field performance verdict, but repeated slow responses are worth investigating.",
		HowToFix:        "Repeat the check and use the performance report before changing anything. If the delay persists, check server timing, cache headers, database queries, CDN caching, and origin health.",
		ImpactIfIgnored: "Persistent slow HTML can delay users and crawlers. A one-off slow sample may be network or origin variance.",
		HowToVerify:     "Re-run the crawl and compare repeated response times. Use field data where available for a user-experience decision.",
	},
	{
		ID:              "noindex",
		Title:           "Page is noindex",
		Category:        "indexability",
		Severity:        "high",
		Recommendation:  "review",
		EvidenceFields:  []string{"page.metaRobots", "page.headers.x-robots-tag"},
		WhyItMatters:    "Noindex tells search engines not to show the page in search results. It is useful when intentional and risky when accidental.",
		HowToFix:        "Remove the noindex directive if the page should rank. Leave it in place only for intentionally private or low-value pages.",
		ImpactIfIgnored: "The page cannot earn organic search traffic while the noindex directive remains.",
		HowToVerify:     "Re-run the crawl or URL Inspection and confirm no effective meta robots or X-Robots-Tag noindex remains, including the equivalent none directive.",
	},
	{
		ID:              "nofollow",
		Title:           "Page is nofollow",
		Category:        "indexability",
		Severity:        "medium",
		Recommendation:  "review",
		EvidenceFields:  []string{"page.metaRobots", "page.headers.x-robots-tag"},
		WhyItMatters:    "Nofollow asks crawlers not to follow links from the page. On important pages, that can block discovery and weaken internal authority flow.",
		HowToFix:        "Remove nofollow from meta robots or X-Robots-Tag unless the page is intentionally isolated from link discovery.",
		ImpactIfIgnored: "Internal links on the page may pass weaker discovery and authority signals.",
		HowToVerify:     "Re-run the crawl and confirm the effective meta robots and X-Robots-Tag rules no longer block following, including through the equivalent none directive.",
	},
	{
		ID:              "viewport_missing",
		Title:           "Viewport meta missing",
		Category:        "mobile",
		Severity:        "low",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.viewportPresent"},
		WhyItMatters:    "The viewport tag lets mobile browsers render responsive layouts correctly.",
		HowToFix:        "Add `<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">` to the document head.",
		ImpactIfIgnored: "Mobile users may get a zoomed-out desktop page and mobile-first search quality can suffer.",
		HowToVerify:     "Re-run the crawl and confirm hasViewport is true.",
	},
	{
		ID:              "lang_missing",
		Title:           "HTML lang attribute missing",
		Category:        "international",
		Severity:        "low",
		Recommendation:  "fix",
		EvidenceFields:  []string{"page.hasLang"},
		WhyItMatters:    "The html lang attribute helps browsers, screen readers, search engines, and translators understand the page language.",
		HowToFix:        "Set the language on the root html element, for example `<html lang=\"en\">`.",
		ImpactIfIgnored: "Accessibility and language targeting signals are weaker.",
		HowToVerify:     "Re-run the crawl and confirm the lang field is populated.",
	},
}
