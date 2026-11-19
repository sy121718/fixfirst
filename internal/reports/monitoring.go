package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
)

// 本文件实现 monitoring 分类的 index-coverage、link-recovery，以及 setup 分类的
// setup-check。index-coverage 只接受 GSC Page Indexing 快照；缺失时显示未采集，
// 绝不用 Sitemap、URL Inspection 或 site: 查询回填。

func init() {
	AddRegistrar(registerMonitoringReports)
}

func registerMonitoringReports(runner *Runner, deps DataDeps) {
	runner.Register("index-coverage", indexCoverageHandler(deps))
	runner.Register("link-recovery", linkRecoveryHandler(deps))
	runner.Register("setup-check", setupCheckHandler(deps))
}

// ---------------------------------------------------------------------------
// index-coverage
// ---------------------------------------------------------------------------

type aiIndexConservation struct {
	Indexed    int    `json:"indexed"`
	NotIndexed int    `json:"notIndexed"`
	Total      int    `json:"total"`
	ReasonSum  int    `json:"reasonSum"`
	Consistent bool   `json:"consistent"`
	Note       string `json:"note,omitempty"`
}

type aiIndexSnapshotView struct {
	Available  bool           `json:"available"`
	Collected  bool           `json:"collected"`
	Indexed    *int           `json:"indexed,omitempty"`
	NotIndexed *int           `json:"notIndexed,omitempty"`
	Total      *int           `json:"total,omitempty"`
	Reasons    map[string]int `json:"reasons,omitempty"`
	ReportDate string         `json:"reportDate,omitempty"`
	ObservedAt string         `json:"observedAt,omitempty"`
	Source     string         `json:"source,omitempty"`
	Scope      string         `json:"scope,omitempty"`
	Evidence   string         `json:"evidence,omitempty"`
	Note       string         `json:"note"`
}

type aiSitemapExposure struct {
	Available     bool     `json:"available"`
	URLs          int      `json:"urls"`
	UniqueURLs    int      `json:"uniqueUrls"`
	DiscoveryHint bool     `json:"discoveryHint"`
	Samples       []string `json:"samples,omitempty"`
	Note          string   `json:"note"`
}

type aiIndexCoverageFindings struct {
	Snapshot     aiIndexSnapshotView  `json:"snapshot"`
	Conservation *aiIndexConservation `json:"conservation,omitempty"`
	Exposure     *aiSitemapExposure   `json:"sitemapExposure,omitempty"`
}

type aiIndexCoverageReport struct {
	Site        string                  `json:"site"`
	URL         string                  `json:"url,omitempty"`
	GeneratedAt string                  `json:"generatedAt"`
	DataStatus  string                  `json:"dataStatus"`
	Findings    aiIndexCoverageFindings `json:"findings"`
	Warnings    []string                `json:"warnings,omitempty"`
	Caveats     []string                `json:"caveats"`
	Evidence    []aiEvidence            `json:"evidence"`
	Provenance  aiProvenance            `json:"provenance"`
}

const aiIndexCoverageBaseCaveat = "全站收录只接受 GSC Page Indexing 快照；Sitemap 与 URL Inspection 不是收录状态，不能回填。"

func indexCoverageHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		params, err := ParseParams(raw)
		if err != nil {
			return aiInvalidParams(err)
		}
		site, err := params.RequiredString("site")
		if err != nil {
			return aiInvalidParams(err)
		}
		startURL, _ := params.String("url")
		if _, ok := params["sitemaps"]; ok {
			if _, err := params.Strings("sitemaps"); err != nil {
				return aiInvalidParams(err)
			}
		}
		if _, err := params.Int("days", 90); err != nil {
			return aiInvalidParams(err)
		}
		if _, err := params.Int("rowLimit", 100000); err != nil {
			return aiInvalidParams(err)
		}
		if _, err := params.Int("maxSitemapUrls", 100000); err != nil {
			return aiInvalidParams(err)
		}
		if _, err := params.Int("itemsPerSection", 100); err != nil {
			return aiInvalidParams(err)
		}
		if _, err := params.Int("templateClusters", 50); err != nil {
			return aiInvalidParams(err)
		}
		if _, err := params.Int("templateSamples", 5); err != nil {
			return aiInvalidParams(err)
		}
		if _, err := params.Bool("refresh", false); err != nil {
			return aiInvalidParams(err)
		}
		if startURL == "" {
			startURL = aiIndexStartURL(site)
		}

		now := deps.NowOr()
		report := aiIndexCoverageReport{
			Site:        site,
			URL:         startURL,
			GeneratedAt: aiNowISO(now),
			Caveats:     []string{aiIndexCoverageBaseCaveat},
			Evidence:    []aiEvidence{},
			Provenance: aiProvenance{
				ReportID:    "index-coverage",
				GeneratedAt: aiNowISO(now),
				Sources:     []string{"google.gsc.page-indexing"},
				Parameters:  map[string]any{"site": site, "url": startURL},
				Method:      "只读 GSC Page Indexing 快照；Sitemap 仅用于页面暴露对比",
			},
		}

		// 缺少快照依赖：显式 dependency_missing，绝不猜测。
		if deps.IndexSnapshot == nil {
			report.DataStatus = contracts.StatusDependencyMissing
			report.Findings.Snapshot = aiIndexSnapshotView{
				Available: false,
				Collected: false,
				Note:      "缺少 GSC Page Indexing 快照依赖，收录状态保持未采集。",
			}
			report.Caveats = append(report.Caveats, "未采集：缺少快照依赖，不使用任何回填来源。")
			report.Evidence = append(report.Evidence, aiEvidence{Source: "google.gsc.page-indexing", Status: contracts.StatusDependencyMissing})
			return JSONResult(contracts.StatusDependencyMissing, report, report.Warnings)
		}

		snapshot, snapshotErr := deps.IndexSnapshot(ctx, scope, site)
		if snapshotErr != nil {
			return aiDependencyError(snapshotErr)
		}
		if !snapshot.Available {
			// 未采集：显示未采集并返回 empty；Sitemap 仍需作为独立暴露信息读取，
			// 但不参与任何收录总数或通过判断。
			report.DataStatus = contracts.StatusEmpty
			report.Findings.Snapshot = aiIndexSnapshotView{
				Available: false,
				Collected: false,
				Note:      "GSC Page Indexing 快照未采集；该报告不推断部分或全量收录。",
			}
			report.Caveats = append(report.Caveats,
				"未采集：Page Indexing 快照不可用，indexed/not_indexed/total/原因均保持未采集，不被回填为 0。")
			report.Findings.Exposure = aiLoadSitemapExposure(ctx, deps, scope, site, &report)
			report.Evidence = append(report.Evidence,
				aiEvidence{Source: "google.gsc.page-indexing", Status: contracts.StatusEmpty, Detail: "快照未采集"})
			return JSONResult(contracts.StatusEmpty, report, report.Warnings)
		}

		view := aiIndexSnapshotView{
			Available:  true,
			Collected:  true,
			Indexed:    aiIndexIntPtr(snapshot.Indexed),
			NotIndexed: aiIndexIntPtr(snapshot.NotIndexed),
			Total:      aiIndexIntPtr(snapshot.Total),
			ReportDate: snapshot.ReportDate,
			Source:     snapshot.Source,
			Scope:      snapshot.Scope,
			Evidence:   snapshot.Evidence,
			Note:       "来自 GSC Page Indexing 快照。",
		}
		if !snapshot.ObservedAt.IsZero() {
			view.ObservedAt = aiNowISO(snapshot.ObservedAt)
		}
		if len(snapshot.Reasons) > 0 {
			view.Reasons = make(map[string]int, len(snapshot.Reasons))
			for reason, count := range snapshot.Reasons {
				view.Reasons[reason] = count
			}
		}
		report.Findings.Snapshot = view

		// 总数与原因守恒：只校验与提示，绝不修正或丢弃原始值。
		reasonSum := 0
		for _, count := range snapshot.Reasons {
			reasonSum += count
		}
		conservation := &aiIndexConservation{
			Indexed:    snapshot.Indexed,
			NotIndexed: snapshot.NotIndexed,
			Total:      snapshot.Total,
			ReasonSum:  reasonSum,
		}
		consistent := snapshot.Indexed+snapshot.NotIndexed == snapshot.Total
		if len(snapshot.Reasons) > 0 && reasonSum != snapshot.NotIndexed {
			consistent = false
		}
		conservation.Consistent = consistent
		report.Findings.Conservation = conservation

		report.DataStatus = contracts.StatusComplete
		switch {
		case !consistent:
			conservation.Note = "快照总数与原因不守恒，保留原始值并标记 partial。"
			report.DataStatus = contracts.StatusPartial
			report.Warnings = append(report.Warnings, "GSC Page Indexing 快照不守恒: indexed+notIndexed != total 或原因合计 != notIndexed")
		case snapshot.Total == 0:
			conservation.Note = "快照总数为 0；这是已采集的零值，不是缺失。"
		default:
			conservation.Note = "总数与原因守恒。"
		}
		if snapshot.ReportDate == "" {
			report.Warnings = append(report.Warnings, "快照缺少报告更新日，无法判断时效。")
		}

		report.Findings.Exposure = aiLoadSitemapExposure(ctx, deps, scope, site, &report)
		report.Caveats = append(report.Caveats,
			"快照只是 GSC Page Indexing 的观测，不是逐 URL 的当前索引判定；需要单 URL 状态时使用 URL Inspection。",
			"Sitemap 成员关系是发现提示，不能证明 Google 已抓取或已收录。")
		report.Evidence = append(report.Evidence, aiEvidence{
			Source:     "google.gsc.page-indexing",
			Status:     report.DataStatus,
			Detail:     "Page Indexing 快照",
			Location:   snapshot.Evidence,
			ObservedAt: view.ObservedAt,
		})
		return JSONResult(report.DataStatus, report, report.Warnings)
	}
}

func aiIndexIntPtr(value int) *int {
	copy := value
	return &copy
}

// aiIndexStartURL 推断抓取/展示用的起始 URL；sc-domain 属性使用首页。
func aiIndexStartURL(site string) string {
	value := strings.TrimSpace(site)
	if strings.HasPrefix(value, "sc-domain:") {
		return "https://" + strings.TrimPrefix(value, "sc-domain:") + "/"
	}
	return value
}

// aiLoadSitemapExposure 只把 Sitemap 当作页面暴露信息，绝不用于收录回填。
func aiLoadSitemapExposure(ctx context.Context, deps DataDeps, scope contracts.Scope, site string, report *aiIndexCoverageReport) *aiSitemapExposure {
	if deps.SitemapURLs == nil {
		return &aiSitemapExposure{
			Available:     false,
			DiscoveryHint: true,
			Note:          "未配置 Sitemap 读取依赖；页面暴露对比不可用。",
		}
	}
	urls, err := deps.SitemapURLs(ctx, scope, site)
	if err != nil {
		report.Warnings = append(report.Warnings, "Sitemap 读取失败，页面暴露对比不可用: "+err.Error())
		return &aiSitemapExposure{
			Available:     false,
			DiscoveryHint: true,
			Note:          "Sitemap 读取失败；不影响收录快照。",
		}
	}
	unique := map[string]bool{}
	for _, raw := range urls {
		normalized, ok := aiNormalizeURL(raw)
		if !ok {
			continue
		}
		unique[normalized] = true
	}
	samples := make([]string, 0, 5)
	for value := range unique {
		samples = append(samples, value)
		if len(samples) >= 5 {
			break
		}
	}
	sort.Strings(samples)
	exposure := &aiSitemapExposure{
		Available:     true,
		URLs:          len(urls),
		UniqueURLs:    len(unique),
		DiscoveryHint: true,
		Samples:       samples,
		Note:          "Sitemap 只表示站点暴露的地址，不代表收录状态，也不用于计算收录比例。",
	}
	report.Evidence = append(report.Evidence, aiEvidence{
		Source: "sitemap", Status: contracts.StatusComplete, Detail: "页面暴露对比", Rows: len(urls),
	})
	return exposure
}

// ---------------------------------------------------------------------------
// link-recovery
// ---------------------------------------------------------------------------

const (
	aiLinkRecoveryDefaultDays           = 90
	aiLinkRecoveryDefaultLimit          = 50
	aiLinkRecoveryDefaultMinClicks      = 1
	aiLinkRecoveryDefaultMinImpressions = 100
)

type aiLinkRecommendation struct {
	Principle      string `json:"principle"`
	EvidenceRef    string `json:"evidenceRef"`
	Action         string `json:"action"`
	Effort         string `json:"effort"`
	Confidence     string `json:"confidence"`
	ImpactEstimate string `json:"impactEstimate"`
}

type aiLinkRecoveryItem struct {
	URL            string               `json:"url"`
	FinalURL       string               `json:"finalUrl,omitempty"`
	Clicks         float64              `json:"clicks"`
	Impressions    float64              `json:"impressions"`
	Position       float64              `json:"position"`
	Issue          string               `json:"issue"`
	Issues         []string             `json:"issues"`
	Severity       string               `json:"severity"`
	HTTPStatus     int                  `json:"httpStatus,omitempty"`
	ErrorCode      string               `json:"errorCode,omitempty"`
	Recommendation aiLinkRecommendation `json:"recommendation"`
	EvidenceStatus string               `json:"evidenceStatus"`
	EvidenceDetail string               `json:"evidenceDetail,omitempty"`
}

type aiLinkRecoverySummary struct {
	Checked           int     `json:"checked"`
	Recoverable       int     `json:"recoverable"`
	High              int     `json:"high"`
	Medium            int     `json:"medium"`
	Low               int     `json:"low"`
	ClicksAtRisk      float64 `json:"clicksAtRisk"`
	ImpressionsAtRisk float64 `json:"impressionsAtRisk"`
	FailedChecks      int     `json:"failedChecks"`
}

type aiLinkRecoveryFindings struct {
	Summary aiLinkRecoverySummary `json:"summary"`
	Items   []aiLinkRecoveryItem  `json:"items"`
}

type aiLinkRecoveryReport struct {
	Site        string                 `json:"site"`
	GeneratedAt string                 `json:"generatedAt"`
	DataStatus  string                 `json:"dataStatus"`
	Range       aiReferralRange        `json:"range"`
	Findings    aiLinkRecoveryFindings `json:"findings"`
	Warnings    []string               `json:"warnings,omitempty"`
	Caveats     []string               `json:"caveats"`
	Evidence    []aiEvidence           `json:"evidence"`
	Provenance  aiProvenance           `json:"provenance"`
}

var aiLinkIssuePriority = []string{
	"final-5xx", "final-4xx", "redirect-loop", "too-many-redirects",
	"non-indexable-final", "canonical-mismatch", "redirect-without-location",
}

// aiLinkIssues 从页面抓取证据提取失败或降级原因。
func aiLinkIssues(evidence crawl.PageEvidence) []string {
	issues := []string{}
	switch {
	case evidence.HTTPStatus >= 500:
		issues = append(issues, "final-5xx")
	case evidence.HTTPStatus >= 400:
		issues = append(issues, "final-4xx")
	}
	switch evidence.ErrorCode {
	case crawl.CodeRedirectLoop:
		issues = append(issues, "redirect-loop")
	case crawl.CodeTooManyRedirects:
		issues = append(issues, "too-many-redirects")
	case crawl.CodeRedirectInvalid:
		if evidence.HTTPStatus >= 300 && evidence.HTTPStatus < 400 {
			issues = append(issues, "redirect-without-location")
		}
	}
	for _, rule := range evidence.Rules {
		if rule.ID == "noindex" {
			issues = append(issues, "non-indexable-final")
		}
		if rule.ID == "canonical_mismatch" {
			issues = append(issues, "canonical-mismatch")
		}
	}
	return aiUniqueStrings(issues)
}

func aiLinkPrimaryIssue(issues []string) string {
	for _, priority := range aiLinkIssuePriority {
		for _, issue := range issues {
			if issue == priority {
				return priority
			}
		}
	}
	if len(issues) > 0 {
		return issues[0]
	}
	return ""
}

func aiLinkSeverity(issue string, clicks, impressions float64) string {
	switch issue {
	case "final-5xx", "final-4xx":
		if clicks >= 10 || impressions >= 500 {
			return "high"
		}
		return "medium"
	case "redirect-loop", "too-many-redirects":
		return "high"
	case "non-indexable-final":
		if clicks >= 5 || impressions >= 250 {
			return "high"
		}
		return "medium"
	}
	if clicks >= 10 || impressions >= 500 {
		return "medium"
	}
	return "low"
}

// aiLinkRecommendationFor 生成恢复建议，不承诺流量恢复。
func aiLinkRecommendationFor(issue, url, finalURL string, clicks, impressions float64) aiLinkRecommendation {
	impact := fmt.Sprintf("检查窗口内 %s 次点击与 %s 次曝光。",
		aiFormatNumber(clicks), aiFormatNumber(impressions))
	switch issue {
	case "final-4xx":
		return aiLinkRecommendation{
			Principle: "有搜索价值的 URL 不应指向死页。", EvidenceRef: url,
			Action: "该搜索可见 URL 现在落到死页。若页面应存在则恢复；否则加一个指向最接近可用替代页的直接 301。",
			Effort: "S", Confidence: "high", ImpactEstimate: impact,
		}
	case "final-5xx":
		return aiLinkRecommendation{
			Principle: "搜索可见 URL 的服务器错误会浪费已有需求。", EvidenceRef: url,
			Action: "先修复服务器响应；恢复为稳定 200 或有意 301 后再验证。",
			Effort: "S", Confidence: "high", ImpactEstimate: impact,
		}
	case "redirect-loop", "too-many-redirects", "redirect-without-location":
		return aiLinkRecommendation{
			Principle: "重定向链必须干净地落到可抓取目标。", EvidenceRef: url,
			Action: "重定向路径损坏。用一条直接 301 从旧 URL 指向预期的在线目标。",
			Effort: "M", Confidence: "high", ImpactEstimate: impact,
		}
	case "non-indexable-final":
		return aiLinkRecommendation{
			Principle: "恢复搜索价值的 URL 需要可索引的最终目标。", EvidenceRef: finalURL,
			Action: "最终目标不可索引。移除误加的 noindex/robots 阻断，或把旧 URL 指向可索引的等价页面。",
			Effort: "S", Confidence: "high", ImpactEstimate: impact,
		}
	default:
		return aiLinkRecommendation{
			Principle: "canonical 应与重定向选定的最终 URL 一致。", EvidenceRef: finalURL,
			Action: "重定向目标与 canonical 不一致。让 canonical 匹配最终地址，或把原始 URL 直接重定向到 canonical 页面。",
			Effort: "S", Confidence: "medium", ImpactEstimate: impact,
		}
	}
}

func aiFormatNumber(value float64) string {
	rounded := int64(math.Round(value))
	text := fmt.Sprintf("%d", rounded)
	negative := strings.HasPrefix(text, "-")
	if negative {
		text = text[1:]
	}
	var builder strings.Builder
	for index, char := range text {
		if index > 0 && (len(text)-index)%3 == 0 {
			builder.WriteByte(',')
		}
		builder.WriteRune(char)
	}
	if negative {
		return "-" + builder.String()
	}
	return builder.String()
}

func linkRecoveryHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.GSC == nil {
			return MissingDependency("Search Console")
		}
		if deps.FetchPage == nil {
			return MissingDependency("页面抓取")
		}
		params, err := ParseParams(raw)
		if err != nil {
			return aiInvalidParams(err)
		}
		site, err := params.RequiredString("site")
		if err != nil {
			return aiInvalidParams(err)
		}
		days, err := aiIntParam(params, "days", aiLinkRecoveryDefaultDays)
		if err != nil {
			return aiInvalidParams(err)
		}
		if days < 1 {
			return aiInvalidParams(fmt.Errorf("参数 days 必须大于 0"))
		}
		limit, err := aiIntParam(params, "limit", aiLinkRecoveryDefaultLimit)
		if err != nil {
			return aiInvalidParams(err)
		}
		if limit < 1 {
			return aiInvalidParams(fmt.Errorf("参数 limit 必须大于 0"))
		}
		minClicks, err := aiIntParam(params, "minClicks", aiLinkRecoveryDefaultMinClicks)
		if err != nil {
			return aiInvalidParams(err)
		}
		if minClicks < 0 {
			return aiInvalidParams(fmt.Errorf("参数 minClicks 不能为负"))
		}
		minImpressions, err := aiIntParam(params, "minImpressions", aiLinkRecoveryDefaultMinImpressions)
		if err != nil {
			return aiInvalidParams(err)
		}
		if minImpressions < 0 {
			return aiInvalidParams(fmt.Errorf("参数 minImpressions 不能为负"))
		}
		refresh, err := params.Bool("refresh", false)
		if err != nil {
			return aiInvalidParams(err)
		}
		if _, err := params.Bool("js", false); err != nil {
			return aiInvalidParams(err)
		}

		now := deps.NowOr()
		startDate, endDate, err := aiDateRange(days, now)
		if err != nil {
			return aiDependencyError(err)
		}
		data, err := deps.GSC(ctx, scope, GSCQuery{
			Site:       site,
			StartDate:  startDate,
			EndDate:    endDate,
			Days:       days,
			Dimensions: []string{"page"},
			SearchType: "web",
			Refresh:    refresh,
		})
		if err != nil {
			return aiDependencyError(err)
		}

		report := aiLinkRecoveryReport{
			Site:        site,
			GeneratedAt: aiNowISO(now),
			Range:       aiReferralRange{StartDate: startDate, EndDate: endDate, Kind: "absolute"},
			Caveats:     []string{},
			Evidence:    []aiEvidence{},
			Provenance: aiProvenance{
				ReportID:    "link-recovery",
				GeneratedAt: aiNowISO(now),
				Sources:     []string{"google.gsc", "page-fetch"},
				Parameters: map[string]any{
					"site": site, "days": days, "limit": limit,
					"minClicks": minClicks, "minImpressions": minImpressions,
				},
				Method: "GSC 历史点击 + 当前页面抓取失败证据",
			},
		}

		type candidate struct {
			url         string
			clicks      float64
			impressions float64
			position    float64
		}
		var candidates []candidate
		for _, row := range data.Rows {
			if !aiIsHTTPURL(row.Page) {
				continue
			}
			if row.Clicks < float64(minClicks) && row.Impressions < float64(minImpressions) {
				continue
			}
			candidates = append(candidates, candidate{
				url: row.Page, clicks: row.Clicks, impressions: row.Impressions, position: row.Position,
			})
		}
		sort.Slice(candidates, func(i, j int) bool {
			if candidates[i].clicks != candidates[j].clicks {
				return candidates[i].clicks > candidates[j].clicks
			}
			return candidates[i].impressions > candidates[j].impressions
		})
		if len(candidates) > limit {
			candidates = candidates[:limit]
		}

		items := make([]aiLinkRecoveryItem, 0)
		failedChecks := 0
		warnings := make([]string, 0)
		for _, item := range candidates {
			evidence, fetchErr := deps.FetchPage(ctx, item.url, crawl.CrawlOptions{})
			issues := aiLinkIssues(evidence)
			evidenceStatus := "checked"
			detail := ""
			if fetchErr != nil && len(issues) == 0 {
				evidenceStatus = "check-failed"
				detail = fetchErr.Error()
				failedChecks++
				warnings = append(warnings, fmt.Sprintf("%s 抓取失败: %v", item.url, fetchErr))
				continue
			}
			if len(issues) == 0 {
				continue
			}
			primary := aiLinkPrimaryIssue(issues)
			items = append(items, aiLinkRecoveryItem{
				URL:            item.url,
				FinalURL:       evidence.FinalURL,
				Clicks:         item.clicks,
				Impressions:    item.impressions,
				Position:       aiRound(item.position, 1),
				Issue:          primary,
				Issues:         issues,
				Severity:       aiLinkSeverity(primary, item.clicks, item.impressions),
				HTTPStatus:     evidence.HTTPStatus,
				ErrorCode:      evidence.ErrorCode,
				Recommendation: aiLinkRecommendationFor(primary, item.url, evidence.FinalURL, item.clicks, item.impressions),
				EvidenceStatus: evidenceStatus,
				EvidenceDetail: detail,
			})
		}

		summary := aiLinkRecoverySummary{Checked: len(candidates), Recoverable: len(items), FailedChecks: failedChecks}
		for _, item := range items {
			switch item.Severity {
			case "high":
				summary.High++
			case "medium":
				summary.Medium++
			case "low":
				summary.Low++
			}
			summary.ClicksAtRisk += item.Clicks
			summary.ImpressionsAtRisk += item.Impressions
		}
		report.Findings = aiLinkRecoveryFindings{Summary: summary, Items: items}
		report.Warnings = aiReportWarnings(append(data.Warnings, warnings...))

		report.DataStatus = data.Status
		if data.Status == "" {
			report.DataStatus = contracts.StatusComplete
		}
		if len(data.Rows) == 0 {
			report.DataStatus = contracts.StatusEmpty
		}
		if failedChecks > 0 && report.DataStatus == contracts.StatusComplete {
			report.DataStatus = contracts.StatusPartial
		}

		report.Caveats = []string{
			fmt.Sprintf("窗口 %s 至 %s：clicksAtRisk 与 impressionsAtRisk 描述检查期，不是损失或恢复预测。", startDate, endDate),
			"历史可见性只用于排序候选，不能证明修复该 URL 会恢复流量。",
			fmt.Sprintf("只检查了按点击/曝光选出的最多 %d 个候选；失败检查与选择上限都会限制覆盖。", limit),
			"最终判定来自当前抓取证据；抓取失败不等于 URL 在 Google 中失效。",
		}
		report.Evidence = []aiEvidence{
			{Source: "google.gsc", Status: data.Status, Detail: "page 维度历史点击", Rows: len(data.Rows),
				Location: fmt.Sprintf("%s..%s", startDate, endDate)},
			{Source: "page-fetch", Status: "checked", Detail: "候选 URL 当前抓取证据", Rows: len(candidates)},
		}
		return JSONResult(report.DataStatus, report, report.Warnings)
	}
}

// ---------------------------------------------------------------------------
// setup-check
// ---------------------------------------------------------------------------

type aiSetupCheck struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

type aiSetupFindings struct {
	OK         bool           `json:"ok"`
	LoggedIn   bool           `json:"loggedIn"`
	ConfigOK   bool           `json:"configOk"`
	DefaultsOK bool           `json:"defaultsOk"`
	Scopes     []string       `json:"scopes"`
	Missing    []string       `json:"missing"`
	Checks     []aiSetupCheck `json:"checks"`
}

type aiSetupReport struct {
	GeneratedAt string          `json:"generatedAt"`
	DataStatus  string          `json:"dataStatus"`
	Findings    aiSetupFindings `json:"findings"`
	Warnings    []string        `json:"warnings,omitempty"`
	Caveats     []string        `json:"caveats"`
	Evidence    []aiEvidence    `json:"evidence"`
	Provenance  aiProvenance    `json:"provenance"`
}

var aiRequiredGoogleScopes = []string{
	"https://www.googleapis.com/auth/webmasters.readonly",
	"https://www.googleapis.com/auth/analytics.readonly",
}

func setupCheckHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if _, err := ParseParams(raw); err != nil {
			return aiInvalidParams(err)
		}
		if deps.SetupStatus == nil {
			return MissingDependency("本机设置状态")
		}
		now := deps.NowOr()
		status, err := deps.SetupStatus(ctx, scope, "")
		if err != nil {
			return aiDependencyError(err)
		}

		granted := map[string]bool{}
		for _, grantedScope := range status.Scopes {
			granted[strings.TrimSpace(grantedScope)] = true
		}
		checks := []aiSetupCheck{}
		addCheck := func(id, label, checkStatus, detail, fix string) {
			checks = append(checks, aiSetupCheck{ID: id, Label: label, Status: checkStatus, Detail: detail, Fix: fix})
		}

		if status.LoggedIn {
			addCheck("google-login", "Google 登录", "pass", "已存在 Google 登录。", "")
		} else {
			addCheck("google-login", "Google 登录", "fail", "未找到 Google 登录。", "运行完成 Google 授权登录后重试。")
		}
		for _, requiredScope := range aiRequiredGoogleScopes {
			if granted[requiredScope] {
				addCheck("scope:"+requiredScope, "授权 scope "+requiredScope, "pass", "已授予。", "")
			} else {
				addCheck("scope:"+requiredScope, "授权 scope "+requiredScope, "fail",
					"缺少 scope "+requiredScope+"。", "重新授权并勾选该 scope。")
			}
		}
		if status.ConfigOK {
			addCheck("local-config", "本地配置", "pass", "本地配置已就绪。", "")
		} else {
			addCheck("local-config", "本地配置", "fail", "本地配置缺失或不完整。", "补齐本地配置后再运行报告。")
		}
		if status.DefaultsOK {
			addCheck("saved-defaults", "保存的默认值", "pass", "默认值已保存。", "")
		} else {
			addCheck("saved-defaults", "保存的默认值", "warn",
				"缺少保存的默认值；显式参数可以替代，通常是警告而非失败。", "按需保存站点或属性默认值。")
		}

		missing := aiUniqueStrings(status.Missing)
		if len(missing) > 0 {
			addCheck("missing", "缺少的配置项", "fail", "缺少: "+strings.Join(missing, ", "), "逐项补齐后再运行报告。")
		}

		ok := true
		for _, check := range checks {
			if check.Status == "fail" {
				ok = false
			}
		}

		report := aiSetupReport{
			GeneratedAt: aiNowISO(now),
			DataStatus:  contracts.StatusComplete,
			Findings: aiSetupFindings{
				OK:         ok,
				LoggedIn:   status.LoggedIn,
				ConfigOK:   status.ConfigOK,
				DefaultsOK: status.DefaultsOK,
				Scopes:     aiUniqueStrings(status.Scopes),
				Missing:    missing,
				Checks:     checks,
			},
			Caveats: []string{
				"通过只表示本机前置条件看起来存在，不代表令牌仍被 Google 接受，也不代表账号能访问目标属性。",
				"缺少保存的默认值通常是警告，因为显式参数可以替代。",
				"setup 通过不是排名、收录或站点健康的证据。",
			},
			Evidence: []aiEvidence{{Source: "local-setup", Status: contracts.StatusComplete, Detail: "本地配置与登录状态"}},
			Provenance: aiProvenance{
				ReportID:    "setup-check",
				GeneratedAt: aiNowISO(now),
				Sources:     []string{"local-setup"},
				Method:      "读取本地登录、scope、配置与默认值状态",
			},
		}
		if !ok {
			report.Warnings = append(report.Warnings, "存在 fail 检查；按 fix 处理后重跑 setup-check。")
		}
		return JSONResult(report.DataStatus, report, report.Warnings)
	}
}
