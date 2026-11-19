package reports

// 本文件实现“机会与诊断”类别中的机会类报告：
// quick-wins、ctr-underperformers、striking-distance、second-page、
// cannibalisation、query-clusters、decaying-pages。
// 所有数据只来自 DataDeps.GSC；缺失依赖返回 dependency_missing，不伪造数据。

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"

	"mygo-seo/internal/contracts"
)

// oppCTRBaseline 是内置的位置 CTR 曲线（启发式，不是 Google 承诺值）。
var oppCTRBaseline = map[int]float64{
	1: 0.27, 2: 0.15, 3: 0.1, 4: 0.07, 5: 0.05,
	6: 0.035, 7: 0.025, 8: 0.02, 9: 0.015, 10: 0.012,
}

const (
	oppCTRSplitPosition      = 4.0
	oppSecondPageMinPosition = 10.0
	oppSecondPageMaxPosition = 20.0
	oppMaxSourceRows         = 100000
	oppMaxSegmentRows        = 250000
	oppFallbackCurveSource   = "builtin_position_ctr_curve_v1"
)

// ---------- 参数与错误 ----------

// oppInvalidParams 构造统一非法参数错误。
func oppInvalidParams(message string) error {
	return &contracts.Error{Code: contracts.CodeInvalidParams, Message: message}
}

// oppParamsSite 解析参数对象并读取必填 site。
func oppParamsSite(raw json.RawMessage) (Params, string, error) {
	params, err := ParseParams(raw)
	if err != nil {
		return nil, "", oppInvalidParams(err.Error())
	}
	site, err := params.RequiredString("site")
	if err != nil {
		return nil, "", oppInvalidParams(err.Error())
	}
	return params, site, nil
}

// oppNumber 读取数字参数；缺省返回 fallback。
func oppNumber(params Params, key string, fallback float64) (float64, error) {
	raw, ok := params[key]
	if !ok {
		return fallback, nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return 0, oppInvalidParams("参数 " + key + " 必须是数字")
	}
	value, err := number.Float64()
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, oppInvalidParams("参数 " + key + " 必须是数字")
	}
	return value, nil
}

// oppInt 读取整数参数并夹取到 [min,max]；上游用 floor 处理小数。
func oppInt(params Params, key string, fallback, min, max int) (int, error) {
	value, err := oppNumber(params, key, float64(fallback))
	if err != nil {
		return 0, err
	}
	number := int(math.Floor(value))
	if number < min {
		number = min
	}
	if number > max {
		number = max
	}
	return number, nil
}

// oppOptionalInt 判断参数是否显式提供；用于 minImpressions 这类“显式优先”的阈值。
func oppOptionalInt(params Params, key string, min, max int) (int, bool, error) {
	if _, ok := params[key]; !ok {
		return 0, false, nil
	}
	value, err := oppInt(params, key, min, min, max)
	if err != nil {
		return 0, false, err
	}
	return value, true, nil
}

// oppBoolParam 读取布尔参数。
func oppBoolParam(params Params, key string, fallback bool) (bool, error) {
	value, err := params.Bool(key, fallback)
	if err != nil {
		return false, oppInvalidParams(err.Error())
	}
	return value, nil
}

// oppStringsParam 读取字符串数组参数。
func oppStringsParam(params Params, key string) ([]string, error) {
	values, err := params.Strings(key)
	if err != nil {
		return nil, oppInvalidParams(err.Error())
	}
	return values, nil
}

// oppRequireGSC 检查 GSC 依赖；缺失时返回 dependency_missing。
func oppRequireGSC(deps DataDeps) (contracts.Result, bool, error) {
	if deps.GSC == nil {
		result, err := MissingDependency("GSC")
		return result, true, err
	}
	return contracts.Result{}, false, nil
}

// ---------- 通用数据结构 ----------

// oppRange 是报告使用的 GSC 日期窗口。
type oppRange struct {
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

// oppSource 描述数据来源与完整性。
type oppSource struct {
	Provider          string   `json:"provider"`
	Status            string   `json:"status,omitempty"`
	Dimensions        []string `json:"dimensions"`
	SearchType        string   `json:"searchType"`
	RowsFetched       int      `json:"rowsFetched"`
	PossiblyTruncated bool     `json:"possiblyTruncated"`
	StartDate         string   `json:"startDate"`
	EndDate           string   `json:"endDate"`
	Warnings          []string `json:"warnings,omitempty"`
}

// oppProvenance 记录输入范围与筛选顺序。
type oppProvenance struct {
	InputScope     string         `json:"inputScope"`
	SelectionOrder []string       `json:"selectionOrder"`
	Selection      map[string]any `json:"selection"`
}

// oppFindings 保留上游 findings/coverage 语义。
type oppFindings struct {
	DataStatus string         `json:"dataStatus"`
	Coverage   map[string]any `json:"coverage"`
	Items      any            `json:"items"`
}

// oppBase 是各报告共用的输出字段。
type oppBase struct {
	SchemaVersion int           `json:"schemaVersion"`
	Report        string        `json:"report"`
	Site          string        `json:"site"`
	GeneratedAt   string        `json:"generatedAt"`
	Range         oppRange      `json:"range"`
	RangeDays     int           `json:"rangeDays,omitempty"`
	DataStatus    string        `json:"dataStatus"`
	Source        oppSource     `json:"source"`
	Evidence      []string      `json:"evidence"`
	Findings      oppFindings   `json:"findings"`
	Caveats       []string      `json:"caveats"`
	Provenance    oppProvenance `json:"provenance"`
	Warnings      []string      `json:"warnings,omitempty"`
}

// oppBaseFields 组装公共字段。
func oppBaseFields(report, site string, now time.Time, rng oppRange, days int, status string, src oppSource,
	evidence []string, items any, coverage map[string]any, caveats []string, order []string,
	warnings []string) oppBase {
	return oppBase{
		SchemaVersion: 1,
		Report:        report,
		Site:          site,
		GeneratedAt:   now.UTC().Format(time.RFC3339),
		Range:         rng,
		RangeDays:     days,
		DataStatus:    status,
		Source:        src,
		Evidence:      evidence,
		Findings:      oppFindings{DataStatus: status, Coverage: coverage, Items: items},
		Caveats:       caveats,
		Provenance: oppProvenance{
			InputScope:     "gsc_query_rows",
			SelectionOrder: order,
			Selection:      coverage,
		},
		Warnings: warnings,
	}
}

// oppResultStatus 把报告 dataStatus 映射为契约 Status。
func oppResultStatus(dataStatus string) string {
	switch dataStatus {
	case "empty":
		return contracts.StatusEmpty
	case "partial", "unavailable", "insufficient-data":
		return contracts.StatusPartial
	default:
		return contracts.StatusComplete
	}
}

// oppJSONResult 将报告数据包装为统一 Result。
func oppJSONResult(dataStatus string, data any, warnings []string) (contracts.Result, error) {
	return JSONResult(oppResultStatus(dataStatus), data, warnings)
}

// ---------- 日期窗口 ----------

// oppPacific 是 GSC final 数据所依据的时区；缺失时回退固定 UTC-8。
var oppPacific = func() *time.Location {
	if location, err := time.LoadLocation("America/Los_Angeles"); err == nil {
		return location
	}
	return time.FixedZone("PST", -8*3600)
}()

// oppShiftDate 按日历天平移 YYYY-MM-DD。
func oppShiftDate(date string, days int) string {
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return parsed.AddDate(0, 0, days).Format("2006-01-02")
}

// oppLatestFinalDate 返回考虑 GSC final 延迟后的最新日期。
func oppLatestFinalDate(now time.Time) string {
	pacific := now.In(oppPacific)
	year, month, day := pacific.Date()
	base := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return base.AddDate(0, 0, -4).Format("2006-01-02")
}

// oppFinalRange 返回以最新 final 日期为终点的窗口。
func oppFinalRange(days int, now time.Time) oppRange {
	end := oppLatestFinalDate(now)
	return oppRange{StartDate: oppShiftDate(end, -(days - 1)), EndDate: end}
}

// oppCalendarDays 返回闭区间天数。
func oppCalendarDays(start, end string) int {
	begin, errStart := time.Parse("2006-01-02", start)
	finish, errEnd := time.Parse("2006-01-02", end)
	if errStart != nil || errEnd != nil {
		return 0
	}
	return int(finish.Sub(begin).Hours()/24) + 1
}

// oppAdjacentRange 返回紧邻当前窗口之前的等长窗口。
func oppAdjacentRange(current oppRange, days int) oppRange {
	end := oppShiftDate(current.StartDate, -1)
	return oppRange{StartDate: oppShiftDate(end, -(days - 1)), EndDate: end}
}

// oppPriorYear 返回去年同日（2 月 29 日回退到 2 月 28 日）。
func oppPriorYear(date string) string {
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	year, month, day := parsed.Date()
	targetYear := year - 1
	lastDay := time.Date(targetYear, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(targetYear, month, day, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

// oppYearOverYearRange 返回去年同期等长窗口。
func oppYearOverYearRange(current oppRange, days int) oppRange {
	end := oppPriorYear(current.EndDate)
	return oppRange{StartDate: oppShiftDate(end, -(days - 1)), EndDate: end}
}

// oppRetentionStart 返回 GSC 16 个月保留窗口的起点。
func oppRetentionStart(now time.Time) string {
	latest := oppLatestFinalDate(now)
	parsed, _ := time.Parse("2006-01-02", latest)
	extended := parsed.AddDate(0, 0, 4)
	return extended.AddDate(0, -16, 0).Format("2006-01-02")
}

// ---------- 数值与文本工具 ----------

// oppRound 保留固定小数位。
func oppRound(value float64, digits int) float64 {
	factor := math.Pow(10, float64(digits))
	return math.Round(value*factor) / factor
}

// oppCompareText 按码点顺序比较文本。
func oppCompareText(left, right string) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

// oppNormalizeQuery 归一化查询文本（小写、压缩空白）；不改变原始展示文本。
func oppNormalizeQuery(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")
}

// oppNormalizeURL 归一化 http(s) URL 并移除 fragment。
func oppNormalizeURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return "", false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", false
	}
	parsed.Fragment = ""
	return parsed.String(), true
}

// oppTokens 按非字母数字切分并小写，过滤单字符。
func oppTokens(value string) []string {
	fields := strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if len([]rune(field)) > 1 {
			out = append(out, field)
		}
	}
	return out
}

// oppMean 计算均值。
func oppMean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sum := 0.0
	for _, value := range values {
		sum += value
	}
	return sum / float64(len(values))
}

// oppStdDev 计算总体标准差。
func oppStdDev(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	average := oppMean(values)
	sum := 0.0
	for _, value := range values {
		sum += (value - average) * (value - average)
	}
	return math.Sqrt(sum / float64(len(values)))
}

// oppMedian 计算中位数。
func oppMedian(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

// oppPercentile 使用与上游一致的 ceil 索引计算百分位。
func oppPercentile(values []float64, pct float64) (float64, bool) {
	if len(values) == 0 {
		return 0, false
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	index := int(math.Ceil((pct/100)*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	if index > len(sorted)-1 {
		index = len(sorted) - 1
	}
	return sorted[index], true
}

// ---------- 行校验与聚合 ----------

// oppPair 是校验后的 query/page 或单维度行。
type oppPair struct {
	Query       string
	URL         string
	Clicks      float64
	Impressions float64
	CTR         float64
	Position    float64
}

// oppRowPair 校验一行 GSC 数据；缺失指标不补 0，直接判定为不可用。
// needPosition 为 true 时，缺少平均位置的行同样不可用。
func oppRowPair(row GSCRow, needPosition bool) (oppPair, bool) {
	if !row.HasClicks || !row.HasImpr {
		return oppPair{}, false
	}
	clicks := row.Clicks
	impressions := row.Impressions
	if impressions <= 0 || clicks < 0 || clicks > impressions {
		return oppPair{}, false
	}
	ctr := row.CTR
	if row.HasCTR {
		if ctr < 0 || ctr > 1 {
			return oppPair{}, false
		}
	} else {
		// CTR 可由点击与曝光推导，推导值不是缺失值。
		ctr = clicks / impressions
	}
	pair := oppPair{
		Query:       strings.TrimSpace(row.Query),
		URL:         row.Page,
		Clicks:      clicks,
		Impressions: impressions,
		CTR:         ctr,
	}
	if needPosition {
		if !row.HasPosition || row.Position < 1 {
			return pair, false
		}
		pair.Position = row.Position
	}
	return pair, true
}

// oppPrepared 是 query/page 行的聚合结果与来源统计。
type oppPrepared struct {
	Rows         []oppPair
	SourceRows   int
	InvalidRows  int
	ValidRows    int
	Duplicate    int
	FragmentRows int
}

// oppPreparePairs 校验 query/page 行、折叠 #fragment 并按 query+URL 聚合。
func oppPreparePairs(rows []GSCRow) oppPrepared {
	type group struct {
		pair        oppPair
		clicks      float64
		impressions float64
		weighted    float64
		count       int
	}
	out := oppPrepared{SourceRows: len(rows)}
	groups := make(map[string]*group)
	for _, row := range rows {
		page := strings.TrimSpace(row.Page)
		if index := strings.IndexByte(page, '#'); index >= 0 {
			page = page[:index]
			if _, ok := oppRowPair(row, true); ok {
				out.FragmentRows++
			}
		}
		copyRow := row
		copyRow.Page = page
		pair, ok := oppRowPair(copyRow, true)
		if !ok || pair.Query == "" {
			out.InvalidRows++
			continue
		}
		normalizedURL, ok := oppNormalizeURL(pair.URL)
		if !ok {
			out.InvalidRows++
			continue
		}
		pair.URL = normalizedURL
		out.ValidRows++
		key := oppNormalizeQuery(pair.Query) + "\x00" + normalizedURL
		current, exists := groups[key]
		if !exists {
			groups[key] = &group{
				pair:        pair,
				clicks:      pair.Clicks,
				impressions: pair.Impressions,
				weighted:    pair.Position * pair.Impressions,
				count:       1,
			}
			continue
		}
		if oppCompareText(pair.Query, current.pair.Query) < 0 {
			current.pair.Query = pair.Query
		}
		current.clicks += pair.Clicks
		current.impressions += pair.Impressions
		current.weighted += pair.Position * pair.Impressions
		current.count++
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out.Rows = make([]oppPair, 0, len(keys))
	for _, key := range keys {
		current := groups[key]
		if current.count > 1 {
			current.pair.Clicks = current.clicks
			current.pair.Impressions = current.impressions
			current.pair.CTR = current.clicks / current.impressions
			current.pair.Position = oppRound(current.weighted/current.impressions, 6)
		}
		out.Rows = append(out.Rows, current.pair)
	}
	out.Duplicate = out.ValidRows - len(out.Rows)
	return out
}

// oppRetainedImpressions 汇总有效正曝光。
func oppRetainedImpressions(rows []GSCRow) float64 {
	total := 0.0
	for _, row := range rows {
		if row.HasImpr && row.Impressions > 0 {
			total += row.Impressions
		}
	}
	return total
}

// oppMinImpressionsPolicy 描述最小曝光策略。
type oppMinImpressionsPolicy struct {
	Effective        int     `json:"effective"`
	Source           string  `json:"source"`
	BasisImpressions float64 `json:"basisImpressions"`
	Share            float64 `json:"share"`
	Floor            int     `json:"floor"`
	Ceiling          int     `json:"ceiling"`
	Heuristic        bool    `json:"heuristic"`
}

// oppResolveMinImpressions 解析显式或按站点曝光缩放的阈值。
func oppResolveMinImpressions(explicit int, hasExplicit bool, basis float64, floor, ceiling, minimum int) oppMinImpressionsPolicy {
	policy := oppMinImpressionsPolicy{
		BasisImpressions: basis,
		Share:            0.0002,
		Floor:            floor,
		Ceiling:          ceiling,
		Heuristic:        true,
	}
	if hasExplicit {
		value := explicit
		if value < minimum {
			value = minimum
		}
		policy.Effective = value
		policy.Source = "explicit"
		return policy
	}
	scaled := int(math.Ceil(basis * policy.Share))
	if scaled < floor {
		scaled = floor
	}
	if scaled > ceiling {
		scaled = ceiling
	}
	policy.Effective = scaled
	policy.Source = "scaled-default"
	return policy
}

// oppCompleteness 计算基础完整性；invalid 行或上游 partial 都视为 partial。
func oppCompleteness(data GSCData, invalid int) string {
	if len(data.Rows) == 0 {
		return "empty"
	}
	if data.Status == contracts.StatusPartial || data.Status == "partial" || data.PossiblyTruncated || invalid > 0 {
		return "partial"
	}
	return "complete"
}

// oppSourceInfo 组装来源信息。
func oppSourceInfo(data GSCData, dimensions []string, rng oppRange) oppSource {
	return oppSource{
		Provider:          "google-search-console",
		Status:            data.Status,
		Dimensions:        dimensions,
		SearchType:        "web",
		RowsFetched:       len(data.Rows),
		PossiblyTruncated: data.PossiblyTruncated,
		StartDate:         rng.StartDate,
		EndDate:           rng.EndDate,
		Warnings:          data.Warnings,
	}
}

// oppWarnings 合并上游警告与本地 partial 提示。
func oppWarnings(data GSCData, invalid int) []string {
	warnings := append([]string(nil), data.Warnings...)
	if data.PossiblyTruncated {
		warnings = append(warnings, fmt.Sprintf("GSC 返回行数达到上限 %d，较低排名的行可能缺失", oppMaxSourceRows))
	}
	if invalid > 0 {
		warnings = append(warnings, fmt.Sprintf("%d 行缺少指标或维度非法，已排除而不是按 0 计算", invalid))
	}
	return warnings
}

// ---------- 品牌与查询质量 ----------

// oppNormalizeBrandText 归一化品牌文本。
func oppNormalizeBrandText(value string) string {
	lower := strings.ToLower(value)
	lower = strings.TrimPrefix(lower, "sc-domain:")
	lower = strings.TrimPrefix(lower, "https://")
	lower = strings.TrimPrefix(lower, "http://")
	var builder strings.Builder
	lastSpace := false
	for _, r := range lower {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			builder.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.Join(strings.Fields(builder.String()), " ")
}

// oppHostLabels 拆分站点主机名。
func oppHostLabels(site string) []string {
	value := strings.ToLower(strings.TrimSpace(site))
	value = strings.TrimPrefix(value, "sc-domain:")
	value = strings.TrimPrefix(value, "https://")
	value = strings.TrimPrefix(value, "http://")
	host := strings.Split(value, "/")[0]
	host = strings.Split(host, ":")[0]
	host = strings.TrimPrefix(host, "www.")
	return strings.FieldsFunc(host, func(r rune) bool { return r == '.' })
}

// oppRegistrable 返回可注册域与主干；仅用小集合处理常见国家二级域。
func oppRegistrable(site string) (domain, stem, suffix string, ok bool) {
	parts := oppHostLabels(site)
	if len(parts) < 2 {
		return "", "", "", false
	}
	secondLevels := map[string]bool{"ac": true, "co": true, "com": true, "edu": true, "gov": true, "net": true, "org": true}
	depth := 1
	last := parts[len(parts)-1]
	secondLast := parts[len(parts)-2]
	if len(last) == 2 && secondLevels[secondLast] && len(parts) > 2 {
		depth = 2
	}
	stemIndex := len(parts) - depth - 1
	if stemIndex < 0 {
		return "", "", "", false
	}
	stem = parts[stemIndex]
	suffix = strings.Join(parts[len(parts)-depth:], ".")
	return stem + "." + suffix, stem, suffix, true
}

// oppBrandTerms 解析品牌词：显式提供优先，否则使用站点主机形态。
func oppBrandTerms(site string, provided []string) ([]string, string) {
	if len(provided) > 0 {
		return provided, "provided"
	}
	domain, stem, suffix, ok := oppRegistrable(site)
	if !ok {
		return nil, "host-forms"
	}
	terms := []string{domain}
	if stem != "" {
		terms = append(terms, stem, stem+" "+suffix, stem+suffix, stem+"-"+suffix)
	}
	seen := make(map[string]bool)
	out := make([]string, 0, len(terms))
	for _, term := range terms {
		normalized := oppNormalizeBrandText(term)
		if normalized == "" || seen[normalized] {
			continue
		}
		seen[normalized] = true
		out = append(out, normalized)
	}
	return out, "host-forms"
}

// oppTokenStem 去掉常见复数后缀。
func oppTokenStem(token string) string {
	if len(token) > 3 && strings.HasSuffix(token, "s") {
		return token[:len(token)-1]
	}
	return token
}

// oppTokensMatch 判断两个词根是否等价。
func oppTokensMatch(left, right string) bool {
	return left == right || oppTokenStem(left) == oppTokenStem(right)
}

// oppIncludesSequence 判断词序列是否连续出现。
func oppIncludesSequence(queryTokens, termTokens []string) bool {
	if len(termTokens) == 0 || len(termTokens) > len(queryTokens) {
		return false
	}
	for start := 0; start <= len(queryTokens)-len(termTokens); start++ {
		matched := true
		for offset, termToken := range termTokens {
			if !oppTokensMatch(queryTokens[start+offset], termToken) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// oppIsBrandQuery 判断查询是否为品牌词（启发式）。
func oppIsBrandQuery(query string, terms []string) bool {
	normalized := oppNormalizeBrandText(query)
	if normalized == "" || len(terms) == 0 {
		return false
	}
	queryTokens := strings.Split(normalized, " ")
	compactQuery := strings.ReplaceAll(normalized, " ", "")
	boundaries := map[int]bool{0: true}
	offset := 0
	for _, token := range queryTokens {
		offset += len(token)
		boundaries[offset] = true
	}
	aligned := func(compactTerm string) bool {
		index := strings.Index(compactQuery, compactTerm)
		for index != -1 {
			if boundaries[index] && boundaries[index+len(compactTerm)] {
				return true
			}
			next := strings.Index(compactQuery[index+1:], compactTerm)
			if next == -1 {
				break
			}
			index = index + 1 + next
		}
		return false
	}
	for _, term := range terms {
		normalizedTerm := oppNormalizeBrandText(term)
		if normalizedTerm == "" {
			continue
		}
		compactTerm := strings.ReplaceAll(normalizedTerm, " ", "")
		termTokens := strings.Split(normalizedTerm, " ")
		nonASCII := false
		for _, r := range compactTerm {
			if r > unicode.MaxASCII {
				nonASCII = true
				break
			}
		}
		compactMatch := false
		if nonASCII {
			compactMatch = len([]rune(compactTerm)) >= 2 && strings.Contains(compactQuery, compactTerm)
		} else {
			compactMatch = len(compactTerm) >= 6 && aligned(compactTerm)
		}
		if len(termTokens) == 1 {
			for _, queryToken := range queryTokens {
				if oppTokensMatch(queryToken, normalizedTerm) {
					return true
				}
			}
			if compactMatch {
				return true
			}
			continue
		}
		if oppIncludesSequence(queryTokens, termTokens) || compactMatch {
			return true
		}
	}
	return false
}

// oppLowActionability 判断查询是否低可执行性（脚本、搜索运算符、纯数字等）。
func oppLowActionability(query string) bool {
	tokens := oppTokens(query)
	if len(tokens) == 0 {
		return true
	}
	hasLetter := false
	for _, r := range query {
		if unicode.IsLetter(r) {
			hasLetter = true
			break
		}
	}
	if !hasLetter {
		return true
	}
	lower := strings.ToLower(query)
	if strings.Contains(lower, "site:") || strings.Contains(lower, "filetype:") ||
		strings.Contains(lower, "inurl:") || strings.Contains(lower, "intitle:") ||
		strings.Contains(lower, "x_keyword_search") || strings.Contains(lower, "min_faves") ||
		strings.Contains(lower, "filter:") || strings.Contains(lower, " since:") ||
		strings.Contains(lower, " until:") {
		return true
	}
	if len(tokens) == 1 {
		onlyDigits := true
		for _, r := range tokens[0] {
			if !unicode.IsDigit(r) {
				onlyDigits = false
				break
			}
		}
		if onlyDigits {
			return true
		}
	}
	// 形如 example.com 的纯域名词条不可执行。
	trimmed := strings.TrimSpace(lower)
	if !strings.ContainsAny(trimmed, " ") && strings.Contains(trimmed, ".") {
		parts := strings.Split(trimmed, ".")
		if len(parts) == 2 && len(parts[1]) >= 2 {
			valid := true
			for _, r := range parts[0] {
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' {
					valid = false
					break
				}
			}
			if valid {
				return true
			}
		}
	}
	return false
}

// oppQueryFlagged 是启发式查询标记：被标记的行排在未标记行之后。
func oppQueryFlagged(query, site string) bool {
	trimmed := strings.TrimSpace(query)
	if len(trimmed) >= 5 {
		// 四位以上数字前缀，如 "12264: keyword"。
		colon := strings.Index(trimmed, ": ")
		if colon >= 4 {
			digits := true
			for _, r := range trimmed[:colon] {
				if !unicode.IsDigit(r) {
					digits = false
					break
				}
			}
			if digits {
				return true
			}
		}
	}
	for _, token := range strings.Fields(trimmed) {
		if strings.Contains(token, "_") {
			return true
		}
	}
	if len(oppTokens(trimmed)) >= 20 {
		return true
	}
	// 两词查询的最后一个词若像域名后缀且不是本站，标记为其它导航。
	tokens := oppTokens(trimmed)
	if len(tokens) == 2 {
		suffixes := map[string]bool{"com": true, "gg": true, "io": true, "net": true, "org": true, "sh": true, "xyz": true}
		if suffixes[tokens[1]] {
			hosts := oppHostLabels(site)
			own := false
			for _, host := range hosts {
				if host == tokens[0] {
					own = true
					break
				}
			}
			if !own {
				return true
			}
		}
	}
	return false
}

// ---------- 站点 CTR 曲线 ----------

// oppCtrBenchmark 是单个位置的目标 CTR 与证据。
type oppCtrBenchmark struct {
	CTR                  float64 `json:"ctr"`
	Source               string  `json:"source"`
	PeerRows             int     `json:"peerRows"`
	PeerImpressions      float64 `json:"peerImpressions"`
	QualifiedImpressions float64 `json:"qualifiedPeerImpressions"`
	URLSamples           int     `json:"urlSamples"`
	PositiveURLSamples   int     `json:"positiveUrlSamples"`
	Confidence           string  `json:"confidence"`
	ExcludedTargetRows   int     `json:"excludedTargetRows,omitempty"`
}

// oppCtrCurve 是站点 CTR 曲线的启发式实现；样本不足时回退内置曲线。
type oppCtrCurve struct {
	buckets  map[int][]oppPair
	cache    map[string]map[int]oppCtrBenchmark
	position map[int]oppCtrBenchmark
}

// oppRoundPosition 夹取到位置 1–10。
func oppRoundPosition(position float64) int {
	rounded := int(math.Round(position))
	if rounded < 1 {
		rounded = 1
	}
	if rounded > 10 {
		rounded = 10
	}
	return rounded
}

// oppBuildCtrCurve 构建曲线并计算 1–10 的无排除基准。
func oppBuildCtrCurve(rows []oppPair) *oppCtrCurve {
	curve := &oppCtrCurve{
		buckets:  make(map[int][]oppPair),
		cache:    make(map[string]map[int]oppCtrBenchmark),
		position: make(map[int]oppCtrBenchmark),
	}
	for _, row := range rows {
		bucket := oppRoundPosition(row.Position)
		curve.buckets[bucket] = append(curve.buckets[bucket], row)
	}
	raw := make(map[int]oppCtrBenchmark)
	for position := 1; position <= 10; position++ {
		raw[position] = oppBucketBenchmark(curve.buckets[position], position, "")
	}
	previous := math.Inf(1)
	for position := 1; position <= 10; position++ {
		benchmark := raw[position]
		if benchmark.CTR > previous {
			benchmark.CTR = previous
			benchmark.Source += "_monotonic_smoothed"
		}
		previous = benchmark.CTR
		curve.position[position] = benchmark
	}
	return curve
}

// oppBucketBenchmark 计算一个位置桶的 p75 基准；excludeURL 非空时排除该 URL。
func oppBucketBenchmark(rows []oppPair, position int, excludeURL string) oppCtrBenchmark {
	fallback := oppCTRBaseline[position]
	samples := make(map[string]*struct {
		clicks      float64
		impressions float64
	})
	for _, row := range rows {
		if excludeURL != "" && row.URL == excludeURL {
			continue
		}
		current, ok := samples[row.URL]
		if !ok {
			current = &struct {
				clicks      float64
				impressions float64
			}{}
			samples[row.URL] = current
		}
		current.clicks += row.Clicks
		current.impressions += row.Impressions
	}
	qualifiedImpressions := 0.0
	ctrSamples := make([]float64, 0, len(samples))
	positiveSamples := 0
	for _, sample := range samples {
		if sample.impressions < 30 {
			continue
		}
		ctr := sample.clicks / sample.impressions
		ctrSamples = append(ctrSamples, ctr)
		qualifiedImpressions += sample.impressions
		if ctr > 0 {
			positiveSamples++
		}
	}
	benchmark := oppCtrBenchmark{
		CTR:                  fallback,
		Source:               oppFallbackCurveSource,
		PeerRows:             len(rows),
		QualifiedImpressions: qualifiedImpressions,
		URLSamples:           len(ctrSamples),
		PositiveURLSamples:   positiveSamples,
		Confidence:           "fallback",
	}
	for _, row := range rows {
		benchmark.PeerImpressions += row.Impressions
	}
	if qualifiedImpressions >= 1000 && len(ctrSamples) >= 5 && positiveSamples >= 3 {
		if raw, ok := oppPercentile(ctrSamples, 75); ok {
			floor := fallback * 0.5
			cap := fallback * 1.5
			ctr := raw
			if ctr < floor {
				ctr = floor
			}
			if ctr > cap {
				ctr = cap
			}
			benchmark.CTR = oppRound(ctr, 4)
			benchmark.Source = "site_gsc_position_bucket_robust_p75_all_samples"
			if raw < floor {
				benchmark.Source += "_floored"
			} else if raw > cap {
				benchmark.Source += "_capped"
			}
			benchmark.Confidence = "site-data"
		}
	}
	return benchmark
}

// forPosition 返回某个位置的基准（无目标排除）。
func (curve *oppCtrCurve) forPosition(position float64) oppCtrBenchmark {
	bucket := oppRoundPosition(position)
	if benchmark, ok := curve.position[bucket]; ok {
		return benchmark
	}
	return oppBucketBenchmark(nil, bucket, "")
}

// forURL 返回排除目标 URL 后的基准；按 URL 缓存，保持同一行得到同一期望 CTR。
func (curve *oppCtrCurve) forURL(target oppPair) oppCtrBenchmark {
	bucket := oppRoundPosition(target.Position)
	if cached, ok := curve.cache[target.URL]; ok {
		if benchmark, ok := cached[bucket]; ok {
			return benchmark
		}
	}
	raw := make(map[int]oppCtrBenchmark)
	for position := 1; position <= 10; position++ {
		benchmark := oppBucketBenchmark(curve.buckets[position], position, target.URL)
		if benchmark.Source != oppFallbackCurveSource {
			benchmark.Source += "_leave_target_url_out"
		}
		raw[position] = benchmark
	}
	previous := math.Inf(1)
	results := make(map[int]oppCtrBenchmark)
	for position := 1; position <= 10; position++ {
		benchmark := raw[position]
		if benchmark.CTR > previous {
			benchmark.CTR = previous
			benchmark.Source += "_monotonic_smoothed"
		}
		previous = benchmark.CTR
		results[position] = benchmark
	}
	curve.cache[target.URL] = results
	return results[bucket]
}

// oppUniqueURLs 统计不同 URL 数。
func oppUniqueURLs(rows []oppPair) int {
	seen := make(map[string]bool)
	for _, row := range rows {
		seen[row.URL] = true
	}
	return len(seen)
}

// ---------- 页面模板与优先级 ----------

// oppTemplate 是简化页面模板标记；仅用于分组，不是站点专属规则。
type oppTemplate struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Confidence string `json:"confidence"`
}

// oppPageTemplate 按首个路径段生成通用模板标记。
func oppPageTemplate(rawURL string) oppTemplate {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return oppTemplate{ID: "path:unknown", Label: "Unknown pages", Confidence: "low"}
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) == 0 || segments[0] == "" {
		return oppTemplate{ID: "path:root", Label: "Homepage", Confidence: "high"}
	}
	segment := segments[0]
	return oppTemplate{ID: "path:" + segment, Label: "/" + segment + "/ pages", Confidence: "low"}
}

// oppPriority 是启发式优先级；不表示承诺的点击或排名提升。
type oppPriority struct {
	Method             string  `json:"method"`
	Score              float64 `json:"score"`
	Heuristic          bool    `json:"heuristic"`
	EstimatedClickLift bool    `json:"estimatedClickLift"`
}

// oppRecommendation 是报告里的行动建议。
type oppRecommendation struct {
	Principle   string `json:"principle,omitempty"`
	EvidenceRef string `json:"evidenceRef"`
	Action      string `json:"action"`
	Effort      string `json:"effort,omitempty"`
	Confidence  string `json:"confidence"`
}

// oppPositionProximity 返回位置接近度，夹取到 [0.1,1]。
func oppPositionProximity(position float64) float64 {
	value := (21 - position) / 10
	if value < 0.1 {
		value = 0.1
	}
	if value > 1 {
		value = 1
	}
	return oppRound(value, 4)
}

// oppExpectedCtr 返回内置位置曲线值（用于聚类等轻量场景）。
func oppExpectedCtr(position float64) float64 {
	bucket := oppRoundPosition(position)
	if value, ok := oppCTRBaseline[bucket]; ok {
		return value
	}
	return 0.01
}

// ---------- quick-wins ----------

// oppQuickWinItem 是单条 quick-wins 机会。
type oppQuickWinItem struct {
	Query                      string            `json:"query"`
	URL                        string            `json:"url"`
	Template                   oppTemplate       `json:"template"`
	Position                   float64           `json:"position"`
	Clicks                     float64           `json:"clicks"`
	Impressions                float64           `json:"impressions"`
	CTR                        float64           `json:"ctr"`
	TargetCtr                  float64           `json:"targetCtr"`
	Benchmark                  oppCtrBenchmark   `json:"benchmark"`
	QueryFlags                 []string          `json:"queryFlags"`
	EstimatedCtrClickShortfall float64           `json:"estimatedCtrClickShortfall"`
	Priority                   oppPriority       `json:"priority"`
	Finding                    string            `json:"finding"`
	Recommendation             oppRecommendation `json:"recommendation"`
}

// oppQuickWinsBasis 是 quick-wins 的纯分析结果。
type oppQuickWinsBasis struct {
	Items         []oppQuickWinItem
	Selection     map[string]any
	Policy        oppMinImpressionsPolicy
	Curve         *oppCtrCurve
	TotalShort    float64
	ReturnedShort float64
}

// oppAnalyzeQuickWins 从 query/page 行计算 quick-wins。
func oppAnalyzeQuickWins(rows []GSCRow, site string, explicitMin int, hasExplicit bool, limit int,
	brandTerms []string, includeBrand bool) oppQuickWinsBasis {
	prepared := oppPreparePairs(rows)
	terms, _ := oppBrandTerms(site, brandTerms)
	benchmarkRows := make([]oppPair, 0, len(prepared.Rows))
	selection := map[string]any{
		"sourceRows":                   prepared.SourceRows,
		"invalidRows":                  prepared.InvalidRows,
		"validRows":                    prepared.ValidRows,
		"duplicateRows":                prepared.Duplicate,
		"fragmentRows":                 prepared.FragmentRows,
		"aggregatedRows":               len(prepared.Rows),
		"outsideBenchmarkPositionRows": 0,
		"lowActionabilityRows":         0,
		"brandRows":                    0,
		"benchmarkRows":                0,
		"outsideCandidatePositionRows": 0,
		"belowMinimumRows":             0,
		"atOrAboveTargetRows":          0,
		"eligibleRows":                 0,
		"returnedRows":                 0,
		"limitedRows":                  0,
		"flaggedRows":                  0,
	}
	for _, row := range prepared.Rows {
		position := row.Position
		if position > 10 {
			selection["outsideBenchmarkPositionRows"] = selection["outsideBenchmarkPositionRows"].(int) + 1
			continue
		}
		if oppLowActionability(row.Query) {
			selection["lowActionabilityRows"] = selection["lowActionabilityRows"].(int) + 1
			continue
		}
		if !includeBrand && oppIsBrandQuery(row.Query, terms) {
			selection["brandRows"] = selection["brandRows"].(int) + 1
			continue
		}
		benchmarkRows = append(benchmarkRows, row)
	}
	selection["benchmarkRows"] = len(benchmarkRows)
	curve := oppBuildCtrCurve(benchmarkRows)
	policy := oppResolveMinImpressions(explicitMin, hasExplicit, oppRetainedImpressions(rows), 30, 200, 0)
	items := make([]oppQuickWinItem, 0)
	for _, row := range benchmarkRows {
		if row.Position < oppCTRSplitPosition {
			selection["outsideCandidatePositionRows"] = selection["outsideCandidatePositionRows"].(int) + 1
			continue
		}
		if row.Impressions < float64(policy.Effective) {
			selection["belowMinimumRows"] = selection["belowMinimumRows"].(int) + 1
			continue
		}
		benchmark := curve.forURL(row)
		if row.CTR >= benchmark.CTR {
			selection["atOrAboveTargetRows"] = selection["atOrAboveTargetRows"].(int) + 1
			continue
		}
		shortfall := oppRound(math.Max(0, benchmark.CTR-row.CTR)*row.Impressions, 2)
		flags := []string{}
		if oppQueryFlagged(row.Query, site) {
			flags = append(flags, "flagged")
			selection["flaggedRows"] = selection["flaggedRows"].(int) + 1
		}
		benchmark.ExcludedTargetRows = 1
		items = append(items, oppQuickWinItem{
			Query:                      row.Query,
			URL:                        row.URL,
			Template:                   oppPageTemplate(row.URL),
			Position:                   row.Position,
			Clicks:                     row.Clicks,
			Impressions:                row.Impressions,
			CTR:                        row.CTR,
			TargetCtr:                  benchmark.CTR,
			Benchmark:                  benchmark,
			QueryFlags:                 flags,
			EstimatedCtrClickShortfall: shortfall,
			Priority: oppPriority{
				Method:             "impressions_x_target_ctr_shortfall",
				Score:              shortfall,
				Heuristic:          true,
				EstimatedClickLift: false,
			},
			Finding: "ctr-target-shortfall",
			Recommendation: oppRecommendation{
				Principle:   "C.3",
				EvidenceRef: fmt.Sprintf("GSC 平均位置 %.1f、%v 次曝光、CTR %.4f，对照启发式目标 %.4f（%s）。", row.Position, row.Impressions, row.CTR, benchmark.CTR, benchmark.Source),
				Action:      "先核对实时 SERP、查询意图、标题与摘要，再决定是否修改文案；CTR 差距本身不能证明原因。",
				Effort:      "S",
				Confidence:  "low",
			},
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if (len(left.QueryFlags) > 0) != (len(right.QueryFlags) > 0) {
			return len(left.QueryFlags) == 0
		}
		if left.EstimatedCtrClickShortfall != right.EstimatedCtrClickShortfall {
			return left.EstimatedCtrClickShortfall > right.EstimatedCtrClickShortfall
		}
		if left.Impressions != right.Impressions {
			return left.Impressions > right.Impressions
		}
		if cmp := oppCompareText(left.Query, right.Query); cmp != 0 {
			return cmp < 0
		}
		return oppCompareText(left.URL, right.URL) < 0
	})
	total := 0.0
	for _, item := range items {
		total += item.EstimatedCtrClickShortfall
	}
	eligible := len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	returned := 0.0
	for _, item := range items {
		returned += item.EstimatedCtrClickShortfall
	}
	selection["eligibleRows"] = eligible
	selection["returnedRows"] = len(items)
	selection["limitedRows"] = eligible - len(items)
	return oppQuickWinsBasis{
		Items:         items,
		Selection:     selection,
		Policy:        policy,
		Curve:         curve,
		TotalShort:    oppRound(total, 2),
		ReturnedShort: oppRound(returned, 2),
	}
}

// runQuickWins 执行 quick-wins 报告。
func runQuickWins(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := oppInt(params, "days", 28, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := oppInt(params, "limit", 25, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	explicitMin, hasExplicit, err := oppOptionalInt(params, "minImpressions", 0, 1000000000)
	if err != nil {
		return contracts.Result{}, err
	}
	includeBrand, err := oppBoolParam(params, "includeBrand", false)
	if err != nil {
		return contracts.Result{}, err
	}
	brandTerms, err := oppStringsParam(params, "brandTerms")
	if err != nil {
		return contracts.Result{}, err
	}
	verify, err := oppBoolParam(params, "verifyContent", false)
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	rng := oppFinalRange(days, now)
	data, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: days,
		Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	analysis := oppAnalyzeQuickWins(data.Rows, site, explicitMin, hasExplicit, limit, brandTerms, includeBrand)
	status := oppCompleteness(data, analysis.Selection["invalidRows"].(int))
	if status == "complete" && len(analysis.Items) == 0 {
		status = "filtered"
	}
	warnings := oppWarnings(data, analysis.Selection["invalidRows"].(int))
	if verify {
		warnings = append(warnings, "本次实现只读取 GSC；verifyContent 未执行页面核验，结果保持未验证状态")
	}
	terms, termSource := oppBrandTerms(site, brandTerms)
	report := struct {
		oppBase
		Summary map[string]any    `json:"summary"`
		Items   []oppQuickWinItem `json:"items"`
	}{
		oppBase: oppBaseFields("quick-wins", site, now, rng, days, status, oppSourceInfo(data, []string{"query", "page"}, rng),
			[]string{
				fmt.Sprintf("GSC query/page 行 %d 条，窗口 %s 至 %s。", len(data.Rows), rng.StartDate, rng.EndDate),
				"目标 CTR 来自同站位置 1–10 的 URL 样本 p75；样本不足时使用内置位置曲线，均为启发式。",
			},
			analysis.Items,
			analysis.Selection,
			[]string{
				fmt.Sprintf("日期窗口：%s 至 %s（%d 天），使用 GSC final 数据。", rng.StartDate, rng.EndDate, days),
				"仅检查平均位置 4–10 的行；位置低于 4 的行属于 ctr-underperformers，使用同一站点 CTR 曲线。",
				fmt.Sprintf("最小曝光：%d（%s）。", analysis.Policy.Effective, analysis.Policy.Source),
			},
			[]string{"valid_row", "fragment_and_duplicate_merge", "benchmark_position", "query_quality", "brand", "candidate_position", "minimum_impressions", "target_ctr_shortfall", "query_flag_ranking", "limit"},
			warnings),
		Summary: map[string]any{
			"eligibleRows":                       analysis.Selection["eligibleRows"],
			"returnedRows":                       analysis.Selection["returnedRows"],
			"estimatedCtrClickShortfall":         analysis.TotalShort,
			"returnedEstimatedCtrClickShortfall": analysis.ReturnedShort,
			"brandFiltering":                     oppBrandFiltering(includeBrand),
			"brandTerms":                         terms,
			"brandTermSource":                    termSource,
		},
		Items: analysis.Items,
	}
	return oppJSONResult(status, report, warnings)
}

// oppBrandFiltering 返回品牌过滤状态文案。
func oppBrandFiltering(includeBrand bool) string {
	if includeBrand {
		return "included"
	}
	return "excluded"
}

// ---------- ctr-underperformers ----------

// oppCTRUnderperformerItem 是单条 CTR 低效项。
type oppCTRUnderperformerItem struct {
	Query          string            `json:"query"`
	URL            string            `json:"url"`
	Position       float64           `json:"position"`
	Impressions    float64           `json:"impressions"`
	ActualCtr      float64           `json:"actualCtr"`
	ExpectedCtr    float64           `json:"expectedCtr"`
	Clicks         float64           `json:"clicks"`
	ExpectedClicks float64           `json:"expectedClicks"`
	ClickShortfall float64           `json:"clickShortfall"`
	QueryFlags     []string          `json:"queryFlags"`
	Benchmark      oppCtrBenchmark   `json:"benchmark"`
	Recommendation oppRecommendation `json:"recommendation"`
}

// runCTRUnderperformers 执行 ctr-underperformers 报告。
func runCTRUnderperformers(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := oppInt(params, "days", 28, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := oppInt(params, "limit", 25, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	explicitMin, hasExplicit, err := oppOptionalInt(params, "minImpressions", 1, 1000000000)
	if err != nil {
		return contracts.Result{}, err
	}
	includeBrand, err := oppBoolParam(params, "includeBrand", false)
	if err != nil {
		return contracts.Result{}, err
	}
	brandTerms, err := oppStringsParam(params, "brandTerms")
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	rng := oppFinalRange(days, now)
	data, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: days,
		Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	prepared := oppPreparePairs(data.Rows)
	terms, _ := oppBrandTerms(site, brandTerms)
	benchmarkRows := make([]oppPair, 0, len(prepared.Rows))
	selection := map[string]any{
		"sourceRows":                   prepared.SourceRows,
		"invalidRows":                  prepared.InvalidRows,
		"validRows":                    prepared.ValidRows,
		"duplicateRows":                prepared.Duplicate,
		"fragmentRows":                 prepared.FragmentRows,
		"outsidePageOneRows":           0,
		"lowActionabilityRows":         0,
		"brandRows":                    0,
		"benchmarkRows":                0,
		"outsideCandidatePositionRows": 0,
		"belowMinimumRows":             0,
		"eligibleUnderperformers":      0,
		"returnedUnderperformers":      0,
		"limitedUnderperformers":       0,
		"flaggedRows":                  0,
	}
	for _, row := range prepared.Rows {
		if row.Position > 10 {
			selection["outsidePageOneRows"] = selection["outsidePageOneRows"].(int) + 1
			continue
		}
		if oppLowActionability(row.Query) {
			selection["lowActionabilityRows"] = selection["lowActionabilityRows"].(int) + 1
			continue
		}
		if !includeBrand && oppIsBrandQuery(row.Query, terms) {
			selection["brandRows"] = selection["brandRows"].(int) + 1
			continue
		}
		benchmarkRows = append(benchmarkRows, row)
	}
	selection["benchmarkRows"] = len(benchmarkRows)
	curve := oppBuildCtrCurve(benchmarkRows)
	policy := oppResolveMinImpressions(explicitMin, hasExplicit, oppRetainedImpressions(data.Rows), 30, 200, 1)
	items := make([]oppCTRUnderperformerItem, 0)
	for _, row := range benchmarkRows {
		if row.Position >= oppCTRSplitPosition {
			selection["outsideCandidatePositionRows"] = selection["outsideCandidatePositionRows"].(int) + 1
			continue
		}
		if row.Impressions < float64(policy.Effective) {
			selection["belowMinimumRows"] = selection["belowMinimumRows"].(int) + 1
			continue
		}
		benchmark := curve.forURL(row)
		if row.CTR >= benchmark.CTR*0.6 {
			continue
		}
		expectedClicks := benchmark.CTR * row.Impressions
		shortfall := oppRound(math.Max(0, expectedClicks-row.Clicks), 3)
		flags := []string{}
		if oppQueryFlagged(row.Query, site) {
			flags = append(flags, "flagged")
			selection["flaggedRows"] = selection["flaggedRows"].(int) + 1
		}
		benchmark.ExcludedTargetRows = 1
		items = append(items, oppCTRUnderperformerItem{
			Query: row.Query, URL: row.URL, Position: row.Position, Impressions: row.Impressions,
			ActualCtr: row.CTR, ExpectedCtr: benchmark.CTR, Clicks: row.Clicks,
			ExpectedClicks: oppRound(expectedClicks, 3), ClickShortfall: shortfall,
			QueryFlags: flags, Benchmark: benchmark,
			Recommendation: oppRecommendation{
				Principle:   "C.3",
				EvidenceRef: fmt.Sprintf("查询 %q 观测 CTR %.3f，低于启发式基准 %.3f（位置 %d），本窗口计算缺口 %.0f 次点击。", row.Query, row.CTR, benchmark.CTR, oppRoundPosition(row.Position), shortfall),
				Action:      fmt.Sprintf("先复核 %q 的实时 SERP、意图、标题和摘要；只有复核发现不匹配时才修改 SERP 文案。", row.Query),
				Effort:      "S",
				Confidence:  "low",
			},
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if left.ClickShortfall != right.ClickShortfall {
			return left.ClickShortfall > right.ClickShortfall
		}
		if cmp := oppCompareText(left.Query, right.Query); cmp != 0 {
			return cmp < 0
		}
		return oppCompareText(left.URL, right.URL) < 0
	})
	total := 0.0
	for _, item := range items {
		total += item.ClickShortfall
	}
	eligible := len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	returned := 0.0
	for _, item := range items {
		returned += item.ClickShortfall
	}
	selection["eligibleUnderperformers"] = eligible
	selection["returnedUnderperformers"] = len(items)
	selection["limitedUnderperformers"] = eligible - len(items)
	status := oppCompleteness(data, prepared.InvalidRows)
	if status == "complete" && len(items) == 0 {
		status = "filtered"
	}
	warnings := oppWarnings(data, prepared.InvalidRows)
	report := struct {
		oppBase
		MinImpressionsPolicy oppMinImpressionsPolicy    `json:"minImpressionsPolicy"`
		Summary              map[string]any             `json:"summary"`
		Items                []oppCTRUnderperformerItem `json:"items"`
	}{
		oppBase: oppBaseFields("ctr-underperformers", site, now, rng, days, status, oppSourceInfo(data, []string{"query", "page"}, rng),
			[]string{
				fmt.Sprintf("GSC query/page 行 %d 条，窗口 %s 至 %s。", len(data.Rows), rng.StartDate, rng.EndDate),
				"期望 CTR 使用与 quick-wins 相同的站点 CTR 曲线；阈值是观测 CTR 低于 0.6 倍期望，属启发式。",
			},
			items, selection,
			[]string{
				fmt.Sprintf("日期窗口：%s 至 %s（%d 天）。", rng.StartDate, rng.EndDate, days),
				fmt.Sprintf("只检查平均位置低于 %d 且曝光不少于 %d 的行。", int(oppCTRSplitPosition), policy.Effective),
				"点击缺口是方向性启发式，不是流量预测。",
			},
			[]string{"fragment_and_duplicate_merge", "valid_row", "position", "minimum_impressions", "target_ctr_shortfall", "limit"},
			warnings),
		MinImpressionsPolicy: policy,
		Summary: map[string]any{
			"underperformers":         eligible,
			"returnedUnderperformers": len(items),
			"estimatedClickShortfall": oppRound(total, 3),
			"returnedClickShortfall":  oppRound(returned, 3),
			"minImpressions":          policy.Effective,
			"limit":                   limit,
		},
		Items: items,
	}
	return oppJSONResult(status, report, warnings)
}

// ---------- striking-distance ----------

// oppStrikingItem 是单条 striking-distance 机会。
type oppStrikingItem struct {
	Query          string            `json:"query"`
	URL            string            `json:"url"`
	Template       oppTemplate       `json:"template"`
	Clicks         float64           `json:"clicks"`
	Impressions    float64           `json:"impressions"`
	CTR            float64           `json:"ctr"`
	Position       float64           `json:"position"`
	QueryFlags     []string          `json:"queryFlags"`
	Priority       oppPriority       `json:"priority"`
	Recommendation oppRecommendation `json:"recommendation"`
}

// oppStrikingGroup 是按模板聚合的 striking-distance 分组。
type oppStrikingGroup struct {
	ID                         string      `json:"id"`
	Label                      string      `json:"label"`
	Template                   oppTemplate `json:"template"`
	RowCount                   int         `json:"rowCount"`
	UniqueURLs                 int         `json:"uniqueUrls"`
	UniqueQueries              int         `json:"uniqueQueries"`
	TotalImpressions           float64     `json:"totalImpressions"`
	BestPosition               float64     `json:"bestPosition"`
	ImpressionWeightedPosition float64     `json:"impressionWeightedPosition"`
	SampleQueries              []string    `json:"sampleQueries"`
	SampleURLs                 []string    `json:"sampleUrls"`
}

// oppStrikingBasis 是 striking-distance 的纯分析结果。
type oppStrikingBasis struct {
	Items     []oppStrikingItem
	Groups    []oppStrikingGroup
	Selection map[string]any
	Policy    oppMinImpressionsPolicy
}

// oppAnalyzeStriking 从 query/page 行计算位置 11–20 的机会。
func oppAnalyzeStriking(rows []GSCRow, site string, explicitMin int, hasExplicit bool, limit int,
	brandTerms []string, includeBrand bool) oppStrikingBasis {
	prepared := oppPreparePairs(rows)
	terms, _ := oppBrandTerms(site, brandTerms)
	selection := map[string]any{
		"sourceRows":           prepared.SourceRows,
		"invalidRows":          prepared.InvalidRows,
		"validRows":            prepared.ValidRows,
		"duplicateRows":        prepared.Duplicate,
		"fragmentRows":         prepared.FragmentRows,
		"outsidePositionRows":  0,
		"belowMinimumRows":     0,
		"lowActionabilityRows": 0,
		"brandRows":            0,
		"sitelinkRows":         0,
		"eligibleRows":         0,
		"returnedRows":         0,
		"limitedRows":          0,
	}
	policy := oppResolveMinImpressions(explicitMin, hasExplicit, oppRetainedImpressions(rows), 10, 100, 0)
	candidates := make([]oppPair, 0, len(prepared.Rows))
	for _, row := range prepared.Rows {
		if row.Position <= oppSecondPageMinPosition || row.Position > oppSecondPageMaxPosition {
			selection["outsidePositionRows"] = selection["outsidePositionRows"].(int) + 1
			continue
		}
		if row.Impressions < float64(policy.Effective) {
			selection["belowMinimumRows"] = selection["belowMinimumRows"].(int) + 1
			continue
		}
		if oppLowActionability(row.Query) {
			selection["lowActionabilityRows"] = selection["lowActionabilityRows"].(int) + 1
			continue
		}
		if !includeBrand && oppIsBrandQuery(row.Query, terms) {
			selection["brandRows"] = selection["brandRows"].(int) + 1
			continue
		}
		candidates = append(candidates, row)
	}
	// 同一查询、相同曝光与位置且出现 3 次以上，视为 sitelinks，不是独立页面机会。
	counts := make(map[string]int)
	key := func(row oppPair) string {
		return fmt.Sprintf("%s\n%v\n%v", row.Query, row.Impressions, row.Position)
	}
	for _, row := range candidates {
		counts[key(row)]++
	}
	kept := candidates[:0]
	for _, row := range candidates {
		if counts[key(row)] >= 3 {
			selection["sitelinkRows"] = selection["sitelinkRows"].(int) + 1
			continue
		}
		kept = append(kept, row)
	}
	selection["eligibleRows"] = len(kept)
	items := make([]oppStrikingItem, 0, len(kept))
	for _, row := range kept {
		proximity := oppPositionProximity(row.Position)
		flags := []string{}
		if oppQueryFlagged(row.Query, site) {
			flags = append(flags, "flagged")
		}
		items = append(items, oppStrikingItem{
			Query: row.Query, URL: row.URL, Template: oppPageTemplate(row.URL),
			Clicks: row.Clicks, Impressions: row.Impressions, CTR: row.CTR, Position: row.Position,
			QueryFlags: flags,
			Priority: oppPriority{
				Method:             "impressions_x_position_proximity",
				Score:              oppRound(row.Impressions*proximity, 2),
				Heuristic:          true,
				EstimatedClickLift: false,
			},
			Recommendation: oppRecommendation{
				EvidenceRef: fmt.Sprintf("GSC 报告 %q 在 %s 有 %v 次曝光、平均位置 %.2f。", row.Query, row.URL, row.Impressions, row.Position),
				Action:      fmt.Sprintf("先检查 %s 的收录、canonical、查询覆盖、竞争 URL 和相关内链，再决定修改。", row.URL),
				Confidence:  "low",
			},
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if (len(left.QueryFlags) > 0) != (len(right.QueryFlags) > 0) {
			return len(left.QueryFlags) == 0
		}
		if left.Priority.Score != right.Priority.Score {
			return left.Priority.Score > right.Priority.Score
		}
		if left.Impressions != right.Impressions {
			return left.Impressions > right.Impressions
		}
		if left.Position != right.Position {
			return left.Position < right.Position
		}
		if cmp := oppCompareText(left.Query, right.Query); cmp != 0 {
			return cmp < 0
		}
		return oppCompareText(left.URL, right.URL) < 0
	})
	groups := oppStrikingGroups(items)
	eligible := len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	selection["returnedRows"] = len(items)
	selection["limitedRows"] = eligible - len(items)
	return oppStrikingBasis{Items: items, Groups: groups, Selection: selection, Policy: policy}
}

// oppStrikingGroups 按页面模板聚合。
func oppStrikingGroups(items []oppStrikingItem) []oppStrikingGroup {
	type accumulator struct {
		group    oppStrikingGroup
		urlSet   map[string]bool
		querySet map[string]bool
		weighted float64
	}
	groups := make(map[string]*accumulator)
	order := make([]string, 0)
	for _, item := range items {
		current, ok := groups[item.Template.ID]
		if !ok {
			current = &accumulator{
				group: oppStrikingGroup{
					ID: item.Template.ID, Label: item.Template.Label, Template: item.Template,
					BestPosition: item.Position,
				},
				urlSet:   make(map[string]bool),
				querySet: make(map[string]bool),
			}
			groups[item.Template.ID] = current
			order = append(order, item.Template.ID)
		}
		current.group.RowCount++
		current.group.TotalImpressions += item.Impressions
		current.weighted += item.Position * item.Impressions
		if item.Position < current.group.BestPosition {
			current.group.BestPosition = item.Position
		}
		current.urlSet[item.URL] = true
		current.querySet[item.Query] = true
		if len(current.group.SampleQueries) < 5 && !current.querySet[item.Query] {
			current.group.SampleQueries = append(current.group.SampleQueries, item.Query)
		}
		if len(current.group.SampleURLs) < 3 {
			exists := false
			for _, sample := range current.group.SampleURLs {
				if sample == item.URL {
					exists = true
					break
				}
			}
			if !exists {
				current.group.SampleURLs = append(current.group.SampleURLs, item.URL)
			}
		}
	}
	out := make([]oppStrikingGroup, 0, len(groups))
	for _, id := range order {
		current := groups[id]
		current.group.UniqueURLs = len(current.urlSet)
		current.group.UniqueQueries = len(current.querySet)
		current.group.TotalImpressions = oppRound(current.group.TotalImpressions, 3)
		if current.group.TotalImpressions > 0 {
			current.group.ImpressionWeightedPosition = oppRound(current.weighted/current.group.TotalImpressions, 2)
		}
		if len(current.group.SampleQueries) > 5 {
			current.group.SampleQueries = current.group.SampleQueries[:5]
		}
		out = append(out, current.group)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TotalImpressions != out[j].TotalImpressions {
			return out[i].TotalImpressions > out[j].TotalImpressions
		}
		if out[i].UniqueURLs != out[j].UniqueURLs {
			return out[i].UniqueURLs > out[j].UniqueURLs
		}
		return oppCompareText(out[i].ID, out[j].ID) < 0
	})
	return out
}

// runStrikingDistance 执行 striking-distance 报告。
func runStrikingDistance(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := oppInt(params, "days", 28, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := oppInt(params, "limit", 25, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	explicitMin, hasExplicit, err := oppOptionalInt(params, "minImpressions", 0, 1000000000)
	if err != nil {
		return contracts.Result{}, err
	}
	includeBrand, err := oppBoolParam(params, "includeBrand", false)
	if err != nil {
		return contracts.Result{}, err
	}
	brandTerms, err := oppStringsParam(params, "brandTerms")
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	rng := oppFinalRange(days, now)
	data, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: days,
		Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	analysis := oppAnalyzeStriking(data.Rows, site, explicitMin, hasExplicit, limit, brandTerms, includeBrand)
	status := oppCompleteness(data, analysis.Selection["invalidRows"].(int))
	if status == "complete" && len(analysis.Items) == 0 {
		status = "filtered"
	}
	warnings := oppWarnings(data, analysis.Selection["invalidRows"].(int))
	report := struct {
		oppBase
		MinImpressionsPolicy oppMinImpressionsPolicy `json:"minImpressionsPolicy"`
		Summary              map[string]any          `json:"summary"`
		Groups               []oppStrikingGroup      `json:"groups"`
		Items                []oppStrikingItem       `json:"items"`
	}{
		oppBase: oppBaseFields("striking-distance", site, now, rng, days, status, oppSourceInfo(data, []string{"query", "page"}, rng),
			[]string{
				fmt.Sprintf("GSC query/page 行 %d 条，窗口 %s 至 %s。", len(data.Rows), rng.StartDate, rng.EndDate),
				"位置严格大于 10 且不超过 20；优先级为曝光乘以位置接近度，是启发式。",
			},
			analysis.Items, analysis.Selection,
			[]string{
				fmt.Sprintf("日期窗口：%s 至 %s（%d 天）。", rng.StartDate, rng.EndDate, days),
				fmt.Sprintf("最小曝光：%d（%s）。", analysis.Policy.Effective, analysis.Policy.Source),
				"平均位置不是稳定排名；优先级分数不代表承诺的点击提升。",
			},
			[]string{"fragment_and_duplicate_merge", "valid_row", "position", "minimum_impressions", "query_quality", "brand", "sitelinks", "query_flag_ranking", "limit"},
			warnings),
		MinImpressionsPolicy: analysis.Policy,
		Summary: map[string]any{
			"eligibleRows":   analysis.Selection["eligibleRows"],
			"returnedRows":   analysis.Selection["returnedRows"],
			"groups":         len(analysis.Groups),
			"minImpressions": analysis.Policy.Effective,
		},
		Groups: analysis.Groups,
		Items:  analysis.Items,
	}
	return oppJSONResult(status, report, warnings)
}

// ---------- second-page ----------

// oppSecondPageQuery 是页面下的查询明细。
type oppSecondPageQuery struct {
	Query       string  `json:"query"`
	Clicks      float64 `json:"clicks"`
	Impressions float64 `json:"impressions"`
	CTR         float64 `json:"ctr"`
	Position    float64 `json:"position"`
}

// oppSecondPageItem 是按页面聚合的机会。
type oppSecondPageItem struct {
	URL            string               `json:"url"`
	PrimaryQuery   string               `json:"primaryQuery"`
	Template       oppTemplate          `json:"template"`
	Queries        []oppSecondPageQuery `json:"queries"`
	QueryCount     int                  `json:"queryCount"`
	Clicks         float64              `json:"clicks"`
	Impressions    float64              `json:"impressions"`
	CTR            float64              `json:"ctr"`
	Position       float64              `json:"position"`
	Priority       oppPriority          `json:"priority"`
	Finding        string               `json:"finding"`
	Recommendation oppRecommendation    `json:"recommendation"`
}

// runSecondPage 执行 second-page 报告；参数名使用 schema 中的 range。
func runSecondPage(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := oppInt(params, "range", 28, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := oppInt(params, "limit", 10, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	minImpressions, err := oppInt(params, "minImpressions", 50, 0, 1000000000)
	if err != nil {
		return contracts.Result{}, err
	}
	includeBrand, err := oppBoolParam(params, "includeBrand", false)
	if err != nil {
		return contracts.Result{}, err
	}
	brandTerms, err := oppStringsParam(params, "brandTerms")
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	rng := oppFinalRange(days, now)
	data, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: days,
		Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	prepared := oppPreparePairs(data.Rows)
	terms, _ := oppBrandTerms(site, brandTerms)
	selection := map[string]any{
		"sourceRows":          prepared.SourceRows,
		"invalidRows":         prepared.InvalidRows,
		"outsidePositionRows": 0,
		"brandRows":           0,
		"eligibleRows":        0,
		"sourcePages":         0,
		"belowMinimumPages":   0,
		"eligiblePages":       0,
		"returnedPages":       0,
		"limitedPages":        0,
	}
	grouped := make(map[string][]oppPair)
	for _, row := range prepared.Rows {
		if row.Position <= oppSecondPageMinPosition || row.Position > oppSecondPageMaxPosition {
			selection["outsidePositionRows"] = selection["outsidePositionRows"].(int) + 1
			continue
		}
		if !includeBrand && oppIsBrandQuery(row.Query, terms) {
			selection["brandRows"] = selection["brandRows"].(int) + 1
			continue
		}
		grouped[row.URL] = append(grouped[row.URL], row)
		selection["eligibleRows"] = selection["eligibleRows"].(int) + 1
	}
	selection["sourcePages"] = len(grouped)
	items := make([]oppSecondPageItem, 0, len(grouped))
	for pageURL, rows := range grouped {
		queries := make([]oppSecondPageQuery, 0, len(rows))
		clicks, impressions, weighted := 0.0, 0.0, 0.0
		for _, row := range rows {
			queries = append(queries, oppSecondPageQuery{
				Query: row.Query, Clicks: oppRound(row.Clicks, 3), Impressions: oppRound(row.Impressions, 3),
				CTR: oppRound(row.CTR, 4), Position: oppRound(row.Position, 2),
			})
			clicks += row.Clicks
			impressions += row.Impressions
			weighted += row.Position * row.Impressions
		}
		sort.SliceStable(queries, func(i, j int) bool {
			if queries[i].Impressions != queries[j].Impressions {
				return queries[i].Impressions > queries[j].Impressions
			}
			if queries[i].Position != queries[j].Position {
				return queries[i].Position < queries[j].Position
			}
			if queries[i].Clicks != queries[j].Clicks {
				return queries[i].Clicks > queries[j].Clicks
			}
			return oppCompareText(queries[i].Query, queries[j].Query) < 0
		})
		if impressions < float64(minImpressions) {
			selection["belowMinimumPages"] = selection["belowMinimumPages"].(int) + 1
			continue
		}
		position := weighted / impressions
		proximity := oppPositionProximity(position)
		items = append(items, oppSecondPageItem{
			URL: pageURL, PrimaryQuery: queries[0].Query, Template: oppPageTemplate(pageURL),
			Queries: queries, QueryCount: len(queries),
			Clicks: oppRound(clicks, 3), Impressions: oppRound(impressions, 3),
			CTR: oppRound(clicks/impressions, 4), Position: oppRound(position, 2),
			Priority: oppPriority{
				Method:             "impressions_x_position_proximity",
				Score:              oppRound(impressions*proximity, 2),
				Heuristic:          true,
				EstimatedClickLift: false,
			},
			Finding: "unverified",
			Recommendation: oppRecommendation{
				EvidenceRef: fmt.Sprintf("GSC 报告 %v 次合格曝光，按曝光加权的平均位置为 %.2f（%s）。", impressions, position, pageURL),
				Action:      fmt.Sprintf("先检查 %s 的收录、canonical、查询覆盖、竞争 URL 与相关内链，再从占比最高的查询 %q 开始。", pageURL, queries[0].Query),
				Confidence:  "low",
			},
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Priority.Score != items[j].Priority.Score {
			return items[i].Priority.Score > items[j].Priority.Score
		}
		if items[i].Impressions != items[j].Impressions {
			return items[i].Impressions > items[j].Impressions
		}
		if items[i].Position != items[j].Position {
			return items[i].Position < items[j].Position
		}
		return oppCompareText(items[i].URL, items[j].URL) < 0
	})
	selection["eligiblePages"] = len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	selection["returnedPages"] = len(items)
	selection["limitedPages"] = selection["eligiblePages"].(int) - len(items)
	status := oppCompleteness(data, prepared.InvalidRows)
	if status == "complete" && len(items) == 0 {
		status = "filtered"
	}
	warnings := oppWarnings(data, prepared.InvalidRows)
	report := struct {
		oppBase
		Summary map[string]any      `json:"summary"`
		Items   []oppSecondPageItem `json:"items"`
	}{
		oppBase: oppBaseFields("second-page", site, now, rng, days, status, oppSourceInfo(data, []string{"query", "page"}, rng),
			[]string{
				fmt.Sprintf("GSC query/page 行 %d 条，窗口 %s 至 %s。", len(data.Rows), rng.StartDate, rng.EndDate),
				"按页面聚合位置 11–20 的查询，页面位置按曝光加权。",
			},
			items, selection,
			[]string{
				fmt.Sprintf("日期窗口：%s 至 %s（%d 天）。", rng.StartDate, rng.EndDate, days),
				fmt.Sprintf("页面最小曝光 %d，在页面聚合之后应用。", minImpressions),
				"优先级是需求与位置接近度的确定性启发式，不是点击或排名提升估计。",
			},
			[]string{"valid_row", "position", "brand", "page_aggregation", "minimum_page_impressions", "priority", "limit"},
			warnings),
		Summary: map[string]any{
			"eligiblePages": selection["eligiblePages"],
			"returnedPages": selection["returnedPages"],
			"sourcePages":   selection["sourcePages"],
		},
		Items: items,
	}
	return oppJSONResult(status, report, warnings)
}

// ---------- cannibalisation ----------

// oppCannibalPage 是同一查询下的页面份额。
type oppCannibalPage struct {
	URL             string      `json:"url"`
	Clicks          float64     `json:"clicks"`
	Impressions     float64     `json:"impressions"`
	CTR             float64     `json:"ctr"`
	Position        float64     `json:"position"`
	ImpressionShare float64     `json:"impressionShare"`
	Template        oppTemplate `json:"template"`
}

// oppCannibalItem 是查询级 URL 重叠项。
type oppCannibalItem struct {
	Query                   string            `json:"query"`
	Pages                   []oppCannibalPage `json:"pages"`
	PageCount               int               `json:"pageCount"`
	MaterialPageClicks      float64           `json:"materialPageClicks"`
	MaterialPageImpressions float64           `json:"materialPageExposureImpressions"`
	PageExposureImpressions float64           `json:"pageExposureImpressions"`
	HHI                     float64           `json:"hhi"`
	SplitScore              float64           `json:"splitScore"`
	LargestPageShare        float64           `json:"largestPageShare"`
	SecondaryExposureShare  float64           `json:"secondaryExposureShare"`
	SuggestedOwnerURL       string            `json:"suggestedOwnerUrl"`
	Priority                oppPriority       `json:"priority"`
	Recommendation          oppRecommendation `json:"recommendation"`
}

// oppCannibalSuppression 是品牌查询压制记录。
type oppCannibalSuppression struct {
	Query    string `json:"query"`
	Reason   string `json:"reason"`
	URLCount int    `json:"urlCount"`
}

// runCannibalisation 执行 cannibalisation 报告。
func runCannibalisation(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := oppInt(params, "days", 28, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := oppInt(params, "limit", 25, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	minImpressions, err := oppInt(params, "minImpressions", 50, 0, 1000000000)
	if err != nil {
		return contracts.Result{}, err
	}
	includeBrand, err := oppBoolParam(params, "includeBrand", false)
	if err != nil {
		return contracts.Result{}, err
	}
	brandTerms, err := oppStringsParam(params, "brandTerms")
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	rng := oppFinalRange(days, now)
	data, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: days,
		Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	terms, _ := oppBrandTerms(site, brandTerms)
	selection := map[string]any{
		"sourceRows":              0,
		"invalidRows":             0,
		"validRows":               0,
		"queryGroups":             0,
		"lowActionabilityQueries": 0,
		"brandQueries":            0,
		"belowMinimumQueries":     0,
		"singlePageQueries":       0,
		"incidentalPages":         0,
		"dominantQueries":         0,
		"eligibleClusters":        0,
		"returnedClusters":        0,
		"limitedClusters":         0,
	}
	selection["sourceRows"] = len(data.Rows)
	type pageAgg struct {
		clicks      float64
		impressions float64
		position    float64
	}
	type queryGroup struct {
		query string
		pages map[string]*pageAgg
	}
	groups := make(map[string]*queryGroup)
	for _, row := range data.Rows {
		pair, ok := oppRowPair(row, true)
		if !ok || pair.Query == "" {
			selection["invalidRows"] = selection["invalidRows"].(int) + 1
			continue
		}
		normalizedURL, ok := oppNormalizeURL(pair.URL)
		if !ok {
			selection["invalidRows"] = selection["invalidRows"].(int) + 1
			continue
		}
		key := oppNormalizeQuery(pair.Query)
		group, ok := groups[key]
		if !ok {
			group = &queryGroup{query: pair.Query, pages: make(map[string]*pageAgg)}
			groups[key] = group
		}
		if oppCompareText(pair.Query, group.query) < 0 {
			group.query = pair.Query
		}
		page, ok := group.pages[normalizedURL]
		if !ok {
			page = &pageAgg{}
			group.pages[normalizedURL] = page
		}
		page.clicks += pair.Clicks
		page.position = (page.position*page.impressions + pair.Position*pair.Impressions) / (page.impressions + pair.Impressions)
		page.impressions += pair.Impressions
		selection["validRows"] = selection["validRows"].(int) + 1
	}
	selection["queryGroups"] = len(groups)
	items := make([]oppCannibalItem, 0)
	suppressed := make([]oppCannibalSuppression, 0)
	for _, group := range groups {
		totalImpressions := 0.0
		for _, page := range group.pages {
			totalImpressions += page.impressions
		}
		if oppLowActionability(group.query) {
			selection["lowActionabilityQueries"] = selection["lowActionabilityQueries"].(int) + 1
			continue
		}
		if !includeBrand && oppIsBrandQuery(group.query, terms) {
			selection["brandQueries"] = selection["brandQueries"].(int) + 1
			if len(group.pages) >= 2 {
				suppressed = append(suppressed, oppCannibalSuppression{Query: group.query, Reason: "brand_query", URLCount: len(group.pages)})
			}
			continue
		}
		if totalImpressions < float64(minImpressions) {
			selection["belowMinimumQueries"] = selection["belowMinimumQueries"].(int) + 1
			continue
		}
		if len(group.pages) < 2 {
			selection["singlePageQueries"] = selection["singlePageQueries"].(int) + 1
			continue
		}
		material := make([]oppCannibalPage, 0, len(group.pages))
		for pageURL, page := range group.pages {
			share := page.impressions / totalImpressions
			if page.impressions < 10 || share < 0.1 {
				selection["incidentalPages"] = selection["incidentalPages"].(int) + 1
				continue
			}
			material = append(material, oppCannibalPage{
				URL: pageURL, Clicks: page.clicks, Impressions: page.impressions,
				CTR: page.clicks / page.impressions, Position: page.position,
				ImpressionShare: share, Template: oppPageTemplate(pageURL),
			})
		}
		if len(material) < 2 {
			selection["dominantQueries"] = selection["dominantQueries"].(int) + 1
			continue
		}
		materialImpressions := 0.0
		for _, page := range material {
			materialImpressions += page.Impressions
		}
		largestShare := 0.0
		for index := range material {
			material[index].Impressions = oppRound(material[index].Impressions, 3)
			material[index].Clicks = oppRound(material[index].Clicks, 3)
			material[index].CTR = oppRound(material[index].CTR, 4)
			material[index].Position = oppRound(material[index].Position, 2)
			material[index].ImpressionShare = oppRound(materialImpressionsShare(material[index], materialImpressions), 4)
			if material[index].ImpressionShare > largestShare {
				largestShare = material[index].ImpressionShare
			}
		}
		if largestShare > 0.8 {
			selection["dominantQueries"] = selection["dominantQueries"].(int) + 1
			continue
		}
		sort.SliceStable(material, func(i, j int) bool {
			if material[i].ImpressionShare != material[j].ImpressionShare {
				return material[i].ImpressionShare > material[j].ImpressionShare
			}
			if material[i].Clicks != material[j].Clicks {
				return material[i].Clicks > material[j].Clicks
			}
			return oppCompareText(material[i].URL, material[j].URL) < 0
		})
		owner := append([]oppCannibalPage(nil), material...)
		sort.SliceStable(owner, func(i, j int) bool {
			if owner[i].Clicks != owner[j].Clicks {
				return owner[i].Clicks > owner[j].Clicks
			}
			if owner[i].Impressions != owner[j].Impressions {
				return owner[i].Impressions > owner[j].Impressions
			}
			if owner[i].Position != owner[j].Position {
				return owner[i].Position < owner[j].Position
			}
			return oppCompareText(owner[i].URL, owner[j].URL) < 0
		})
		hhi := 0.0
		for _, page := range material {
			hhi += page.ImpressionShare * page.ImpressionShare
		}
		secondary := 1 - largestShare
		items = append(items, oppCannibalItem{
			Query: group.query, Pages: material, PageCount: len(material),
			MaterialPageClicks:      oppRound(sumCannibalClicks(material), 3),
			MaterialPageImpressions: oppRound(materialImpressions, 3),
			PageExposureImpressions: oppRound(totalImpressions, 3),
			HHI:                     oppRound(hhi, 4),
			SplitScore:              oppRound(1-hhi, 4),
			LargestPageShare:        oppRound(largestShare, 4),
			SecondaryExposureShare:  oppRound(secondary, 4),
			SuggestedOwnerURL:       owner[0].URL,
			Priority: oppPriority{
				Method:             "demand_impressions_x_secondary_exposure",
				Score:              oppRound(totalImpressions*secondary, 3),
				Heuristic:          true,
				EstimatedClickLift: false,
			},
			Recommendation: oppRecommendation{
				Principle:   "C.6",
				EvidenceRef: fmt.Sprintf("GSC 保留 %d 个 %q 的实质性 URL，页面曝光 %v，最大页面份额 %.1f%%。", len(material), group.query, totalImpressions, largestShare*100),
				Action:      fmt.Sprintf("比较这些 URL 的意图与技术状态；若意图相同，选择首选页面并对齐内链、canonical 与页面焦点。%s 只是按点击、曝光与位置给出的首个复核候选。", owner[0].URL),
				Effort:      "M",
				Confidence:  "low",
			},
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Priority.Score != items[j].Priority.Score {
			return items[i].Priority.Score > items[j].Priority.Score
		}
		if items[i].PageExposureImpressions != items[j].PageExposureImpressions {
			return items[i].PageExposureImpressions > items[j].PageExposureImpressions
		}
		return oppCompareText(items[i].Query, items[j].Query) < 0
	})
	sort.SliceStable(suppressed, func(i, j int) bool {
		if suppressed[i].Query != suppressed[j].Query {
			return oppCompareText(suppressed[i].Query, suppressed[j].Query) < 0
		}
		return oppCompareText(suppressed[i].Reason, suppressed[j].Reason) < 0
	})
	if len(suppressed) > 100 {
		suppressed = suppressed[:100]
	}
	selection["eligibleClusters"] = len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	selection["returnedClusters"] = len(items)
	selection["limitedClusters"] = selection["eligibleClusters"].(int) - len(items)
	status := oppCompleteness(data, selection["invalidRows"].(int))
	if status == "complete" && len(items) == 0 {
		status = "filtered"
	}
	warnings := oppWarnings(data, selection["invalidRows"].(int))
	report := struct {
		oppBase
		Summary    map[string]any           `json:"summary"`
		Items      []oppCannibalItem        `json:"items"`
		Suppressed []oppCannibalSuppression `json:"suppressed"`
	}{
		oppBase: oppBaseFields("cannibalisation", site, now, rng, days, status, oppSourceInfo(data, []string{"query", "page"}, rng),
			[]string{
				fmt.Sprintf("GSC query/page 行 %d 条，窗口 %s 至 %s。", len(data.Rows), rng.StartDate, rng.EndDate),
				"同一查询被多个页面获得曝光时，按页面曝光份额与最大份额计算重叠启发式。",
			},
			items, selection,
			[]string{
				fmt.Sprintf("日期窗口：%s 至 %s（%d 天）。", rng.StartDate, rng.EndDate, days),
				"页面需至少 10 次曝光且份额不低于 10%；最大份额超过 80% 视为单一主导页面，不列为重叠。",
				"份额与优先级均为观测加启发式，不证明页面在竞价或重复内容。",
			},
			[]string{"valid_row", "query_group", "query_quality", "brand", "minimum_impressions", "multi_page", "material_pages", "dominant_share", "priority", "limit"},
			warnings),
		Summary: map[string]any{
			"eligibleClusters":  selection["eligibleClusters"],
			"returnedClusters":  selection["returnedClusters"],
			"queryGroups":       selection["queryGroups"],
			"suppressedQueries": len(suppressed),
		},
		Items:      items,
		Suppressed: suppressed,
	}
	return oppJSONResult(status, report, warnings)
}

// materialImpressionsShare 返回页面在实质性页面中的份额。
func materialImpressionsShare(page oppCannibalPage, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return page.Impressions / total
}

// sumCannibalClicks 汇总页面点击。
func sumCannibalClicks(pages []oppCannibalPage) float64 {
	total := 0.0
	for _, page := range pages {
		total += page.Clicks
	}
	return total
}

// ---------- query-clusters ----------

// oppClusterQuery 是聚类中的查询明细。
type oppClusterQuery struct {
	Query       string  `json:"query"`
	Clicks      float64 `json:"clicks"`
	Impressions float64 `json:"impressions"`
	Position    float64 `json:"position"`
}

// oppClusterPage 是聚类涉及的页面。
type oppClusterPage struct {
	URL         string  `json:"url"`
	Impressions float64 `json:"impressions"`
	Clicks      float64 `json:"clicks"`
}

// oppCluster 是一个查询聚类。
type oppCluster struct {
	Label              string            `json:"label"`
	Intent             string            `json:"intent"`
	Queries            []oppClusterQuery `json:"queries"`
	TopPages           []oppClusterPage  `json:"topPages"`
	Totals             map[string]any    `json:"totals"`
	Benchmark          map[string]any    `json:"benchmark"`
	EstimatedClickLift *float64          `json:"estimatedClickLift,omitempty"`
	OpportunityScore   float64           `json:"opportunityScore"`
	Summary            string            `json:"summary"`
	Recommendation     string            `json:"recommendation"`
}

// oppClusterIgnored 是聚类时忽略的停用词。
var oppClusterIgnored = map[string]bool{
	"and": true, "are": true, "best": true, "can": true, "for": true, "from": true,
	"how": true, "near": true, "the": true, "to": true, "vs": true, "what": true,
	"when": true, "where": true, "with": true, "your": true,
}

// oppClusterTokens 返回聚类用词。
func oppClusterTokens(query string) []string {
	out := make([]string, 0)
	for _, token := range oppTokens(query) {
		if oppClusterIgnored[token] {
			continue
		}
		out = append(out, token)
	}
	return out
}

// oppJaccard 计算集合 Jaccard 相似度。
func oppJaccard(left, right []string) float64 {
	leftSet := make(map[string]bool)
	for _, token := range left {
		leftSet[token] = true
	}
	rightSet := make(map[string]bool)
	for _, token := range right {
		rightSet[token] = true
	}
	intersection := 0
	for token := range leftSet {
		if rightSet[token] {
			intersection++
		}
	}
	union := len(leftSet)
	for token := range rightSet {
		if !leftSet[token] {
			union++
		}
	}
	if union == 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}

// oppClusterIntent 按词表分类查询意图（启发式）。
func oppClusterIntent(query string) string {
	tokens := make(map[string]bool)
	for _, token := range oppTokens(query) {
		tokens[token] = true
	}
	if tokens["buy"] || tokens["price"] || (tokens["near"] && tokens["me"]) {
		return "transactional"
	}
	for _, token := range []string{"vs", "review", "best", "top", "compare"} {
		if tokens[token] {
			return "commercial"
		}
	}
	for _, token := range []string{"how", "what", "why", "guide"} {
		if tokens[token] {
			return "informational"
		}
	}
	return "mixed"
}

// oppClusterInputRow 是聚合后的查询行。
type oppClusterInputRow struct {
	Query       string
	Impressions float64
	Clicks      float64
	Position    float64
	Tokens      []string
	Pages       map[string]*oppClusterPage
}

// oppClusterRows 按上游相似的种子+Jaccard 算法聚类。
func oppClusterRows(rows []oppClusterInputRow) [][]oppClusterInputRow {
	if len(rows) <= 1 {
		out := make([][]oppClusterInputRow, 0, len(rows))
		for _, row := range rows {
			out = append(out, []oppClusterInputRow{row})
		}
		return out
	}
	buckets := make(map[string][]int)
	for index, row := range rows {
		for _, token := range row.Tokens {
			buckets[token] = append(buckets[token], index)
		}
	}
	maxBucket := int(math.Max(20, math.Min(250, math.Floor(float64(len(rows))*0.08))))
	seedOrder := make([]int, len(rows))
	for index := range rows {
		seedOrder[index] = index
	}
	sort.SliceStable(seedOrder, func(i, j int) bool {
		left, right := rows[seedOrder[i]], rows[seedOrder[j]]
		if left.Impressions != right.Impressions {
			return left.Impressions > right.Impressions
		}
		return oppCompareText(left.Query, right.Query) < 0
	})
	assigned := make(map[int]bool)
	clusters := make([][]oppClusterInputRow, 0)
	for _, seedIndex := range seedOrder {
		if assigned[seedIndex] {
			continue
		}
		seed := rows[seedIndex]
		candidates := make(map[int]bool)
		for _, token := range seed.Tokens {
			bucket := buckets[token]
			if len(bucket) == 0 || len(bucket) > maxBucket {
				continue
			}
			for _, candidate := range bucket {
				if candidate != seedIndex && !assigned[candidate] {
					candidates[candidate] = true
				}
			}
		}
		candidateList := make([]int, 0, len(candidates))
		for candidate := range candidates {
			candidateList = append(candidateList, candidate)
		}
		sort.SliceStable(candidateList, func(i, j int) bool {
			left, right := rows[candidateList[i]], rows[candidateList[j]]
			if left.Impressions != right.Impressions {
				return left.Impressions > right.Impressions
			}
			return oppCompareText(left.Query, right.Query) < 0
		})
		cluster := []oppClusterInputRow{seed}
		assigned[seedIndex] = true
		for _, candidate := range candidateList {
			if oppJaccard(seed.Tokens, rows[candidate].Tokens) >= 0.5 {
				cluster = append(cluster, rows[candidate])
				assigned[candidate] = true
			}
		}
		clusters = append(clusters, cluster)
	}
	return clusters
}

// runQueryClusters 执行 query-clusters 报告。
func runQueryClusters(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := oppInt(params, "days", 28, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := oppInt(params, "limit", 25, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	minImpressions, err := oppInt(params, "minImpressions", 25, 1, 1000000000)
	if err != nil {
		return contracts.Result{}, err
	}
	includeBrand, err := oppBoolParam(params, "includeBrand", false)
	if err != nil {
		return contracts.Result{}, err
	}
	brandTerms, err := oppStringsParam(params, "brandTerms")
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	requestedScope, _ := params.String("scope")
	now := deps.NowOr()
	rng := oppFinalRange(days, now)
	data, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: days,
		Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	terms, _ := oppBrandTerms(site, brandTerms)
	aggregated := make(map[string]*oppClusterInputRow)
	invalid := 0
	for _, row := range data.Rows {
		pair, ok := oppRowPair(row, true)
		if !ok || pair.Query == "" {
			invalid++
			continue
		}
		normalized := oppNormalizeQuery(pair.Query)
		current, ok := aggregated[normalized]
		if !ok {
			current = &oppClusterInputRow{
				Query: pair.Query, Tokens: oppClusterTokens(pair.Query),
				Pages: make(map[string]*oppClusterPage),
			}
			aggregated[normalized] = current
		}
		current.Position = (current.Position*current.Impressions + pair.Position*pair.Impressions) / (current.Impressions + pair.Impressions)
		current.Impressions += pair.Impressions
		current.Clicks += pair.Clicks
		if pageURL, ok := oppNormalizeURL(pair.URL); ok {
			page, ok := current.Pages[pageURL]
			if !ok {
				page = &oppClusterPage{URL: pageURL}
				current.Pages[pageURL] = page
			}
			page.Impressions += pair.Impressions
			page.Clicks += pair.Clicks
		}
	}
	rows := make([]oppClusterInputRow, 0, len(aggregated))
	selection := map[string]any{
		"sourceRows":          len(data.Rows),
		"invalidRows":         invalid,
		"queryRows":           len(aggregated),
		"brandQueries":        0,
		"belowMinimumQueries": 0,
		"clusteredQueries":    0,
		"eligibleClusters":    0,
		"returnedClusters":    0,
		"limitedClusters":     0,
	}
	for _, row := range aggregated {
		if !includeBrand && oppIsBrandQuery(row.Query, terms) {
			selection["brandQueries"] = selection["brandQueries"].(int) + 1
			continue
		}
		if row.Impressions < float64(minImpressions) {
			selection["belowMinimumQueries"] = selection["belowMinimumQueries"].(int) + 1
			continue
		}
		rows = append(rows, *row)
	}
	clusters := oppClusterRows(rows)
	type ranked struct {
		cluster oppCluster
		rows    int
	}
	rankedClusters := make([]ranked, 0)
	for _, clusterRows := range clusters {
		if len(clusterRows) == 1 && clusterRows[0].Impressions < float64(minImpressions*3) {
			continue
		}
		impressions, clicks, weighted := 0.0, 0.0, 0.0
		for _, row := range clusterRows {
			impressions += row.Impressions
			clicks += row.Clicks
			weighted += row.Position * row.Impressions
		}
		position := 0.0
		if impressions > 0 {
			position = weighted / impressions
		}
		ctr := 0.0
		if impressions > 0 {
			ctr = clicks / impressions
		}
		expected := oppExpectedCtr(position)
		var lift *float64
		score := 0.0
		if position <= 10 {
			value := oppRound(math.Max(0, expected-ctr)*impressions, 2)
			lift = &value
			score = value
		} else if len(clusterRows) > 1 {
			score = oppRound(impressions*0.03, 2)
		}
		label := ""
		sorted := append([]oppClusterInputRow(nil), clusterRows...)
		sort.SliceStable(sorted, func(i, j int) bool {
			if sorted[i].Impressions != sorted[j].Impressions {
				return sorted[i].Impressions > sorted[j].Impressions
			}
			return oppCompareText(sorted[i].Query, sorted[j].Query) < 0
		})
		for _, row := range sorted {
			if label == "" {
				label = row.Query
			}
		}
		pages := make(map[string]*oppClusterPage)
		for _, row := range clusterRows {
			for pageURL, page := range row.Pages {
				current, ok := pages[pageURL]
				if !ok {
					current = &oppClusterPage{URL: pageURL}
					pages[pageURL] = current
				}
				current.Impressions += page.Impressions
				current.Clicks += page.Clicks
			}
		}
		topPages := make([]oppClusterPage, 0, len(pages))
		intents := make(map[string]bool)
		queries := make([]oppClusterQuery, 0, len(clusterRows))
		for _, row := range sorted {
			queries = append(queries, oppClusterQuery{
				Query: row.Query, Clicks: oppRound(row.Clicks, 3),
				Impressions: oppRound(row.Impressions, 3), Position: oppRound(row.Position, 2),
			})
			intents[oppClusterIntent(row.Query)] = true
		}
		for _, page := range pages {
			topPages = append(topPages, *page)
		}
		sort.SliceStable(topPages, func(i, j int) bool {
			if topPages[i].Impressions != topPages[j].Impressions {
				return topPages[i].Impressions > topPages[j].Impressions
			}
			return oppCompareText(topPages[i].URL, topPages[j].URL) < 0
		})
		intent := "mixed"
		if len(intents) == 1 {
			for value := range intents {
				intent = value
			}
		}
		topNPages := topPages
		if len(topNPages) > 5 {
			topNPages = topNPages[:5]
		}
		totals := map[string]any{
			"queries": len(clusterRows), "impressions": oppRound(impressions, 3),
			"clicks": oppRound(clicks, 3), "averagePosition": oppRound(position, 2),
			"ctr": oppRound(ctr, 4),
		}
		cluster := oppCluster{
			Label: label, Intent: intent, Queries: queries, TopPages: topNPages,
			Totals: totals,
			Benchmark: map[string]any{
				"expectedCtr": oppRound(expected, 4), "source": oppFallbackCurveSource, "heuristic": true,
			},
			EstimatedClickLift: lift,
			OpportunityScore:   score,
			Summary:            fmt.Sprintf("%d 个查询、%v 次曝光、%v 次点击，平均位置 %.1f。", len(clusterRows), impressions, clicks, position),
			Recommendation:     oppClusterRecommendation(label, intent, position, impressions, clicks, expected),
		}
		rankedClusters = append(rankedClusters, ranked{cluster: cluster, rows: len(clusterRows)})
		selection["clusteredQueries"] = selection["clusteredQueries"].(int) + len(clusterRows)
	}
	sort.SliceStable(rankedClusters, func(i, j int) bool {
		if rankedClusters[i].cluster.OpportunityScore != rankedClusters[j].cluster.OpportunityScore {
			return rankedClusters[i].cluster.OpportunityScore > rankedClusters[j].cluster.OpportunityScore
		}
		left, right := rankedClusters[i].cluster, rankedClusters[j].cluster
		leftImpr, _ := left.Totals["impressions"].(float64)
		rightImpr, _ := right.Totals["impressions"].(float64)
		if leftImpr != rightImpr {
			return leftImpr > rightImpr
		}
		return oppCompareText(left.Label, right.Label) < 0
	})
	selection["eligibleClusters"] = len(rankedClusters)
	items := make([]oppCluster, 0, len(rankedClusters))
	for _, entry := range rankedClusters {
		items = append(items, entry.cluster)
	}
	if len(items) > limit {
		items = items[:limit]
	}
	selection["returnedClusters"] = len(items)
	selection["limitedClusters"] = selection["eligibleClusters"].(int) - len(items)
	status := oppCompleteness(data, invalid)
	if status == "complete" && len(items) == 0 {
		status = "filtered"
	}
	warnings := oppWarnings(data, invalid)
	report := struct {
		oppBase
		Summary map[string]any `json:"summary"`
		Items   []oppCluster   `json:"items"`
	}{
		oppBase: oppBaseFields("query-clusters", site, now, rng, days, status, oppSourceInfo(data, []string{"query", "page"}, rng),
			[]string{
				fmt.Sprintf("GSC query/page 行 %d 条，窗口 %s 至 %s。", len(data.Rows), rng.StartDate, rng.EndDate),
				"按查询词 Jaccard 相似度聚类（阈值 0.5），忽略常见停用词；聚类是启发式分组。",
			},
			items, selection,
			[]string{
				fmt.Sprintf("日期窗口：%s 至 %s（%d 天）。", rng.StartDate, rng.EndDate, days),
				fmt.Sprintf("单查询聚类需至少 %d 次曝光；多查询聚类需至少 %d 次曝光。", minImpressions, minImpressions),
				"意图与机会分数均为启发式，不代表搜索需求已被满足或未满足。",
			},
			[]string{"valid_row", "query_aggregation", "brand", "minimum_impressions", "token_clustering", "cluster_ranking", "limit"},
			warnings),
		Summary: map[string]any{
			"clusters":         selection["eligibleClusters"],
			"returnedClusters": selection["returnedClusters"],
			"clusteredQueries": selection["clusteredQueries"],
			"minImpressions":   minImpressions,
			"requestedScope":   requestedScope,
		},
		Items: items,
	}
	return oppJSONResult(status, report, warnings)
}

// oppClusterRecommendation 生成聚类建议。
func oppClusterRecommendation(label, intent string, position, impressions, clicks, expected float64) string {
	if len(label) == 0 {
		return "该聚类没有可展示的代表查询。"
	}
	if position > 10 {
		return fmt.Sprintf("%q 聚类主要位于第一页之外；先加强页面围绕该意图的部分与相关内链，再按 CTR 问题处理。", label)
	}
	if impressions >= 500 && clicks == 0 {
		return fmt.Sprintf("%q 聚类有需求但没有点击；检查排名页面是否真正回答了该聚类意图。", label)
	}
	if impressions > 0 && clicks/impressions < expected {
		return fmt.Sprintf("%q 聚类低于启发式 CTR 基准；先复核主导意图（%s）下的 SERP 呈现。", label, intent)
	}
	return fmt.Sprintf("%q 聚类已经获得点击；用它优化页面结构、FAQ 与内链，而不是新建重复页面。", label)
}

// ---------- decaying-pages ----------

// oppDecayMetrics 是前后窗口指标。
type oppDecayMetrics struct {
	Clicks      float64 `json:"clicks"`
	Impressions float64 `json:"impressions"`
	CTR         float64 `json:"ctr"`
	Position    float64 `json:"position"`
}

// oppDecayItem 是单条点击下滑项。
type oppDecayItem struct {
	Query          string            `json:"query"`
	URL            string            `json:"url"`
	Template       oppTemplate       `json:"template"`
	ClickLoss      float64           `json:"clickLoss"`
	DropPct        float64           `json:"dropPct"`
	Current        oppDecayMetrics   `json:"current"`
	Previous       oppDecayMetrics   `json:"previous"`
	Diagnosis      string            `json:"diagnosis"`
	Signals        []string          `json:"signals"`
	EvidenceScope  string            `json:"evidenceScope"`
	Recommendation oppRecommendation `json:"recommendation"`
}

// oppDecayFilters 是 decaying-pages 的筛选条件。
type oppDecayFilters struct {
	Site              string
	MinDropPct        float64
	MinPreviousClicks float64
	MinClickLoss      float64
	Limit             int
	BrandTerms        []string
	IncludeBrand      bool
}

// oppDecayBasis 是 decay 的纯分析结果。
type oppDecayBasis struct {
	Items        []oppDecayItem
	Selection    map[string]any
	BrandTerms   []string
	BrandSource  string
	TotalLoss    float64
	ReturnedLoss float64
}

// oppAggregateDecay 归一化并聚合 query+URL 行。
func oppAggregateDecay(rows []GSCRow) ([]oppPair, int) {
	type group struct {
		pair        oppPair
		clicks      float64
		impressions float64
		weighted    float64
	}
	groups := make(map[string]*group)
	invalid := 0
	for _, row := range rows {
		pair, ok := oppRowPair(row, true)
		if !ok || pair.Query == "" {
			invalid++
			continue
		}
		normalizedURL, ok := oppNormalizeURL(pair.URL)
		if !ok {
			invalid++
			continue
		}
		key := oppNormalizeQuery(pair.Query) + "\x00" + normalizedURL
		current, ok := groups[key]
		if !ok {
			current = &group{pair: pair}
			groups[key] = current
		}
		if oppCompareText(pair.Query, current.pair.Query) < 0 {
			current.pair.Query = pair.Query
		}
		current.pair.URL = normalizedURL
		current.clicks += pair.Clicks
		current.impressions += pair.Impressions
		current.weighted += pair.Position * pair.Impressions
	}
	out := make([]oppPair, 0, len(groups))
	for _, current := range groups {
		current.pair.Clicks = current.clicks
		current.pair.Impressions = current.impressions
		current.pair.CTR = current.clicks / current.impressions
		current.pair.Position = current.weighted / current.impressions
		out = append(out, current.pair)
	}
	return out, invalid
}

// oppAnalyzeDecay 比较两个窗口的保留行，只统计观测到的下滑。
func oppAnalyzeDecay(currentRows, previousRows []GSCRow, filters oppDecayFilters) oppDecayBasis {
	current, currentInvalid := oppAggregateDecay(currentRows)
	previous, previousInvalid := oppAggregateDecay(previousRows)
	selection := map[string]any{
		"currentSourceRows":      len(currentRows),
		"previousSourceRows":     len(previousRows),
		"currentInvalidRows":     currentInvalid,
		"previousInvalidRows":    previousInvalid,
		"currentAggregatedRows":  len(current),
		"previousAggregatedRows": len(previous),
		"lowEvidenceRows":        0,
		"lowActionabilityRows":   0,
		"brandRows":              0,
		"currentRowNotRetained":  0,
		"urlShiftRows":           0,
		"belowClickLossRows":     0,
		"belowDropRows":          0,
		"eligibleRows":           0,
		"returnedRows":           0,
		"limitedRows":            0,
	}
	currentByKey := make(map[string]oppPair)
	currentURLsByQuery := make(map[string]map[string]bool)
	for _, row := range current {
		currentByKey[oppNormalizeQuery(row.Query)+"\x00"+row.URL] = row
		key := oppNormalizeQuery(row.Query)
		if currentURLsByQuery[key] == nil {
			currentURLsByQuery[key] = make(map[string]bool)
		}
		currentURLsByQuery[key][row.URL] = true
	}
	terms, source := oppBrandTerms(filters.Site, filters.BrandTerms)
	items := make([]oppDecayItem, 0)
	for _, previousRow := range previous {
		if previousRow.Clicks <= 0 || previousRow.Clicks < filters.MinPreviousClicks {
			selection["lowEvidenceRows"] = selection["lowEvidenceRows"].(int) + 1
			continue
		}
		if oppLowActionability(previousRow.Query) {
			selection["lowActionabilityRows"] = selection["lowActionabilityRows"].(int) + 1
			continue
		}
		if !filters.IncludeBrand && oppIsBrandQuery(previousRow.Query, terms) {
			selection["brandRows"] = selection["brandRows"].(int) + 1
			continue
		}
		key := oppNormalizeQuery(previousRow.Query) + "\x00" + previousRow.URL
		currentRow, ok := currentByKey[key]
		if !ok {
			normalized := oppNormalizeQuery(previousRow.Query)
			if len(currentURLsByQuery[normalized]) > 0 {
				selection["urlShiftRows"] = selection["urlShiftRows"].(int) + 1
			} else {
				selection["currentRowNotRetained"] = selection["currentRowNotRetained"].(int) + 1
			}
			continue
		}
		clickLoss := previousRow.Clicks - currentRow.Clicks
		if clickLoss <= 0 || clickLoss < filters.MinClickLoss {
			selection["belowClickLossRows"] = selection["belowClickLossRows"].(int) + 1
			continue
		}
		dropPct := clickLoss / previousRow.Clicks * 100
		if dropPct < filters.MinDropPct {
			selection["belowDropRows"] = selection["belowDropRows"].(int) + 1
			continue
		}
		signals := []string{"click_decline"}
		if currentRow.Position > previousRow.Position+1 {
			signals = append(signals, "position_decline")
		}
		if currentRow.Impressions >= previousRow.Impressions*0.9 && currentRow.CTR < previousRow.CTR*0.8 {
			signals = append(signals, "ctr_decline")
		}
		if currentRow.Impressions < previousRow.Impressions*0.9 {
			signals = append(signals, "impression_decline")
		}
		diagnosis := "lost_clicks"
		if containsSignal(signals, "position_decline") {
			diagnosis = "lost_position"
		} else if containsSignal(signals, "ctr_decline") {
			diagnosis = "lost_ctr"
		} else if containsSignal(signals, "impression_decline") {
			diagnosis = "lost_impressions"
		}
		item := oppDecayItem{
			Query: previousRow.Query, URL: previousRow.URL, Template: oppPageTemplate(previousRow.URL),
			ClickLoss: oppRound(clickLoss, 3), DropPct: oppRound(dropPct, 1),
			Current: oppDecayMetrics{
				Clicks: oppRound(currentRow.Clicks, 3), Impressions: oppRound(currentRow.Impressions, 3),
				CTR: oppRound(currentRow.CTR, 4), Position: oppRound(currentRow.Position, 2),
			},
			Previous: oppDecayMetrics{
				Clicks: oppRound(previousRow.Clicks, 3), Impressions: oppRound(previousRow.Impressions, 3),
				CTR: oppRound(previousRow.CTR, 4), Position: oppRound(previousRow.Position, 2),
			},
			Diagnosis: diagnosis, Signals: signals, EvidenceScope: "retained-query-page-row",
		}
		item.Recommendation = oppDecayRecommendation(item)
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if left.ClickLoss != right.ClickLoss {
			return left.ClickLoss > right.ClickLoss
		}
		if left.Previous.Clicks != right.Previous.Clicks {
			return left.Previous.Clicks > right.Previous.Clicks
		}
		if cmp := oppCompareText(left.Query, right.Query); cmp != 0 {
			return cmp < 0
		}
		return oppCompareText(left.URL, right.URL) < 0
	})
	total := 0.0
	for _, item := range items {
		total += item.ClickLoss
	}
	eligible := len(items)
	if len(items) > filters.Limit {
		items = items[:filters.Limit]
	}
	returned := 0.0
	for _, item := range items {
		returned += item.ClickLoss
	}
	selection["eligibleRows"] = eligible
	selection["returnedRows"] = len(items)
	selection["limitedRows"] = eligible - len(items)
	return oppDecayBasis{
		Items: items, Selection: selection, BrandTerms: terms, BrandSource: source,
		TotalLoss: oppRound(total, 3), ReturnedLoss: oppRound(returned, 3),
	}
}

// containsSignal 判断信号列表是否包含指定项。
func containsSignal(signals []string, target string) bool {
	for _, signal := range signals {
		if signal == target {
			return true
		}
	}
	return false
}

// oppDecayRecommendation 根据诊断生成建议。
func oppDecayRecommendation(item oppDecayItem) oppRecommendation {
	var action string
	switch item.Diagnosis {
	case "lost_position":
		action = "先检查收录、canonical、竞争 URL、SERP 意图、内容变化与内链，再决定是否更新页面。"
	case "lost_ctr":
		action = "先复核实时 SERP 与查询意图，再检查标题和摘要；不要仅凭 CTR 下降改写正文。"
	case "lost_impressions":
		action = "先检查季节性、需求、SERP 特性、页面收录与 URL 变更，再判断是否为内容质量问题。"
	default:
		action = "点击下降但位置、CTR、曝光都没有单一强信号；先按设备、国家与搜索外观拆分。"
	}
	principle := "C.8"
	effort := "M"
	if item.Diagnosis == "lost_ctr" {
		principle = "C.3"
		effort = "S"
	}
	return oppRecommendation{
		Principle: principle, Effort: effort, Confidence: "medium",
		EvidenceRef: fmt.Sprintf("查询 %q 在 %s 的保留行：点击 %.1f → %.1f（下降 %.1f%%）。信号：%s。", item.Query, item.URL, item.Previous.Clicks, item.Current.Clicks, item.DropPct, strings.Join(item.Signals, ", ")),
		Action:      action,
	}
}

// runDecayingPages 执行 decaying-pages 报告。
func runDecayingPages(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := oppInt(params, "days", 28, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := oppInt(params, "limit", 25, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	includeBrand, err := oppBoolParam(params, "includeBrand", false)
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	comparison := "previous-period"
	if value, ok := params.String("comparison"); ok && value != "" {
		comparison = value
	}
	if comparison != "previous-period" && comparison != "year-over-year" {
		return contracts.Result{}, oppInvalidParams("comparison 必须是 previous-period 或 year-over-year")
	}
	minDropPct, err := oppNumber(params, "minDropPct", 20)
	if err != nil {
		return contracts.Result{}, err
	}
	minPreviousClicks, err := oppNumber(params, "minPreviousClicks", 2)
	if err != nil {
		return contracts.Result{}, err
	}
	minClickLoss, err := oppNumber(params, "minClickLoss", 1)
	if err != nil {
		return contracts.Result{}, err
	}
	brandTerms, err := oppStringsParam(params, "brandTerms")
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	currentRange := oppFinalRange(days, now)
	var previousRange oppRange
	if comparison == "year-over-year" {
		previousRange = oppYearOverYearRange(currentRange, days)
	} else {
		previousRange = oppAdjacentRange(currentRange, days)
	}
	if previousRange.StartDate < oppRetentionStart(now) {
		return contracts.Result{}, oppInvalidParams(fmt.Sprintf("对比窗口早于 GSC 约 16 个月的历史保留起点 %s；请缩短窗口", oppRetentionStart(now)))
	}
	query := func(rng oppRange) (GSCData, error) {
		return deps.GSC(ctx, scope, GSCQuery{
			Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: days,
			Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
		})
	}
	current, err := query(currentRange)
	if err != nil {
		return contracts.Result{}, err
	}
	previous, err := query(previousRange)
	if err != nil {
		return contracts.Result{}, err
	}
	analysis := oppAnalyzeDecay(current.Rows, previous.Rows, oppDecayFilters{
		Site: site, MinDropPct: minDropPct, MinPreviousClicks: minPreviousClicks,
		MinClickLoss: minClickLoss, Limit: limit, BrandTerms: brandTerms, IncludeBrand: includeBrand,
	})
	invalid := analysis.Selection["currentInvalidRows"].(int) + analysis.Selection["previousInvalidRows"].(int)
	status := "complete"
	switch {
	case len(current.Rows) == 0 && len(previous.Rows) == 0:
		status = "empty"
	case len(current.Rows) == 0 || len(previous.Rows) == 0 || current.PossiblyTruncated || previous.PossiblyTruncated ||
		invalid > 0 || analysis.Selection["currentRowNotRetained"].(int) > 0:
		status = "partial"
	case len(analysis.Items) == 0:
		status = "filtered"
	}
	warnings := oppWarnings(current, 0)
	warnings = append(warnings, oppWarnings(previous, 0)...)
	if analysis.Selection["currentRowNotRetained"].(int) > 0 {
		warnings = append(warnings, fmt.Sprintf("%d 个上期 query/page 行在当前窗口未被保留，已排除而不是按 0 计算", analysis.Selection["currentRowNotRetained"].(int)))
	}
	if invalid > 0 {
		warnings = append(warnings, fmt.Sprintf("%d 行前后窗口数据缺少指标或维度非法，已排除", invalid))
	}
	if len(current.Rows) == 0 && len(previous.Rows) > 0 {
		warnings = append(warnings, "当前窗口没有保留行，无法推断下滑")
	}
	coverage := analysis.Selection
	source := struct {
		oppSource
		Completeness string         `json:"completeness"`
		Current      map[string]any `json:"current"`
		Previous     map[string]any `json:"previous"`
	}{
		oppSource: oppSourceInfo(current, []string{"query", "page"}, currentRange),
		Completeness: func() string {
			if current.PossiblyTruncated || previous.PossiblyTruncated {
				return "possibly-truncated"
			}
			return "retained-query-rows-only"
		}(),
		Current:  map[string]any{"rowsFetched": len(current.Rows), "possiblyTruncated": current.PossiblyTruncated, "startDate": currentRange.StartDate, "endDate": currentRange.EndDate},
		Previous: map[string]any{"rowsFetched": len(previous.Rows), "possiblyTruncated": previous.PossiblyTruncated, "startDate": previousRange.StartDate, "endDate": previousRange.EndDate},
	}
	base := oppBaseFields("decaying-pages", site, now, currentRange, days, status, source.oppSource,
		[]string{
			fmt.Sprintf("当前窗口 %s 至 %s，对比窗口 %s 至 %s。", currentRange.StartDate, currentRange.EndDate, previousRange.StartDate, previousRange.EndDate),
			"只统计两个窗口都保留的 query/page 行；缺失行不按 0 计算。",
		},
		analysis.Items, coverage,
		[]string{
			"GSC 只返回保留的查询行；匿名与低量行可能缺失，缺失不等于 0。",
			"查询迁移到其它 URL 时计为 URL 变更并排除在内容衰减动作之外。",
			"信号用于指导排查，不构成因果结论。",
		},
		[]string{"window_aggregation", "valid_row", "click_loss", "drop_threshold", "query_quality", "brand", "diagnosis", "limit"},
		warnings)
	report := struct {
		oppBase
		Comparison string         `json:"comparison"`
		Ranges     map[string]any `json:"ranges"`
		Filters    map[string]any `json:"filters"`
		Coverage   map[string]any `json:"coverage"`
		Summary    map[string]any `json:"summary"`
		Items      []oppDecayItem `json:"items"`
	}{
		oppBase:    base,
		Comparison: comparison,
		Ranges: map[string]any{
			"current": currentRange, "previous": previousRange,
		},
		Filters: map[string]any{
			"minDropPct": minDropPct, "minPreviousClicks": minPreviousClicks,
			"minClickLoss": minClickLoss, "limit": limit, "brand": oppBrandFiltering(includeBrand),
		},
		Coverage: coverage,
		Summary: map[string]any{
			"eligibleRows":                           analysis.Selection["eligibleRows"],
			"returnedRows":                           analysis.Selection["returnedRows"],
			"observedRetainedQueryClickLoss":         analysis.TotalLoss,
			"returnedObservedRetainedQueryClickLoss": analysis.ReturnedLoss,
			"brandTerms":                             analysis.BrandTerms,
			"brandTermSource":                        analysis.BrandSource,
			"dataCompleteness":                       source.Completeness,
		},
		Items: analysis.Items,
	}
	return oppJSONResult(status, report, warnings)
}

// init 注册机会类报告处理器。
func init() {
	AddRegistrar(func(runner *Runner, deps DataDeps) {
		runner.Register("quick-wins", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runQuickWins(ctx, scope, raw, deps)
		})
		runner.Register("ctr-underperformers", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runCTRUnderperformers(ctx, scope, raw, deps)
		})
		runner.Register("striking-distance", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runStrikingDistance(ctx, scope, raw, deps)
		})
		runner.Register("second-page", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runSecondPage(ctx, scope, raw, deps)
		})
		runner.Register("cannibalisation", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runCannibalisation(ctx, scope, raw, deps)
		})
		runner.Register("query-clusters", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runQueryClusters(ctx, scope, raw, deps)
		})
		runner.Register("decaying-pages", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runDecayingPages(ctx, scope, raw, deps)
		})
	})
}
