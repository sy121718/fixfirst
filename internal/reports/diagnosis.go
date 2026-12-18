package reports

// 本文件实现“机会与诊断”类别中的诊断与工作流报告：
// traffic-anomaly、segment-impact、search-performance-overview、
// refresh-priorities、update-correlation、update-postmortem。
// 数据只来自 DataDeps.GSC 与 DataDeps.GA4；缺失依赖返回 dependency_missing。
// Google 更新的时间重叠只作为时序上下文，不建立因果，也不承诺排名。

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
)

const (
	diagStepMinDaysBefore = 7
	diagStepMinDaysAfter  = 3
	diagStepLocalDays     = 7
	diagStepMinLocalShift = 2.0
	diagStepMinZScore     = 3.0
	diagStepCapDays       = 0.05
	diagZThreshold        = 2.0
)

// ---------- 通用小工具 ----------

// diagMean 计算均值。
func diagMean(values []float64) float64 {
	return oppMean(values)
}

// diagStdDev 计算总体标准差。
func diagStdDev(values []float64) float64 {
	return oppStdDev(values)
}

// diagShiftDate 按天平移日期；与 oppShiftDate 等价。
func diagShiftDate(date string, days int) string {
	return oppShiftDate(date, days)
}

// diagCalendarDays 返回闭区间日历天数。
func diagCalendarDays(start, end string) int {
	return oppCalendarDays(start, end)
}

// diagNumberParam 读取数字并夹取到 [min,max]。
func diagNumberParam(params Params, key string, fallback, min, max float64) (float64, error) {
	value, err := oppNumber(params, key, fallback)
	if err != nil {
		return 0, err
	}
	if value < min {
		value = min
	}
	if value > max {
		value = max
	}
	return value, nil
}

// diagIntParam 读取数字并向下取整为整数，夹取到 [min,max]。
func diagIntParam(params Params, key string, fallback, min, max int) (int, error) {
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

// diagCoverage 是各诊断报告共用的覆盖信息。
type diagCoverage map[string]any

// diagResult 把诊断报告包装为统一 Result。
func diagResult(status string, data any, warnings []string) (contracts.Result, error) {
	return oppJSONResult(status, data, warnings)
}

// ---------- 每日异常检测 ----------

// diagAnomaly 是单个指标的异常判定。
type diagAnomaly struct {
	Site               string   `json:"site"`
	Metric             string   `json:"metric"`
	BaselineStart      string   `json:"baselineStart"`
	BaselineEnd        string   `json:"baselineEnd"`
	ComparisonStart    string   `json:"comparisonStart"`
	ComparisonEnd      string   `json:"comparisonEnd"`
	BaselineMean       float64  `json:"baselineMean"`
	ComparisonMean     float64  `json:"comparisonMean"`
	BaselineTotal      float64  `json:"baselineTotal"`
	ComparisonTotal    float64  `json:"comparisonTotal"`
	PercentChange      *float64 `json:"percentChange"`
	ZScore             *float64 `json:"zScore"`
	SignificanceMethod string   `json:"significanceMethod"`
	Direction          string   `json:"direction"`
	Significant        bool     `json:"significant"`
	Detection          string   `json:"detection"`
	ChangeDate         *string  `json:"changeDate"`
}

// diagDailyPoint 是聚合后的日值。
type diagDailyPoint struct {
	Date        string
	Clicks      float64
	Impressions float64
}

// diagDailyAggregate 校验并按日期聚合每日行；缺日期不补 0。
func diagDailyAggregate(rows []GSCRow, start, end string) ([]diagDailyPoint, int, int) {
	byDate := make(map[string]*diagDailyPoint)
	invalid := 0
	duplicates := 0
	order := make([]string, 0)
	for _, row := range rows {
		date := strings.TrimSpace(row.Date)
		if _, err := time.Parse("2006-01-02", date); err != nil || date < start || date > end {
			invalid++
			continue
		}
		if !row.HasClicks || !row.HasImpr || row.Clicks < 0 || row.Impressions < 0 {
			invalid++
			continue
		}
		point, ok := byDate[date]
		if !ok {
			point = &diagDailyPoint{Date: date}
			byDate[date] = point
			order = append(order, date)
		} else {
			duplicates++
		}
		point.Clicks += row.Clicks
		point.Impressions += row.Impressions
	}
	sort.Strings(order)
	out := make([]diagDailyPoint, 0, len(order))
	for _, date := range order {
		out = append(out, *byDate[date])
	}
	return out, invalid, duplicates
}

// diagCapped 对最高与最低 capDays 比例的值做截断，避免单日尖峰主导判定。
func diagCapped(values []float64) []float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	last := len(sorted) - 1
	if last < 0 {
		return nil
	}
	low := sorted[int(math.Floor(float64(last)*diagStepCapDays))]
	high := sorted[int(math.Ceil(float64(last)*(1-diagStepCapDays)))]
	out := make([]float64, len(values))
	for index, value := range values {
		if value < low {
			value = low
		}
		if value > high {
			value = high
		}
		out[index] = value
	}
	return out
}

// diagSumSquaredDeviations 计算平方偏差和。
func diagSumSquaredDeviations(values []float64) float64 {
	average := diagMean(values)
	total := 0.0
	for _, value := range values {
		total += (value - average) * (value - average)
	}
	return total
}

// diagFindStepChange 在日序列中寻找最可能的水平突变；平局取最早切分。
func diagFindStepChange(observed []float64) (int, bool, bool) {
	count := len(observed)
	if count < diagStepMinDaysBefore+diagStepMinDaysAfter {
		return 0, false, false
	}
	values := diagCapped(observed)
	sums := make([]float64, count+1)
	for index, value := range values {
		sums[index+1] = sums[index] + value
	}
	total := sums[count]
	index := -1
	best := 0.0
	for split := diagStepMinDaysBefore; split <= count-diagStepMinDaysAfter; split++ {
		before := sums[split] / float64(split)
		after := (total - sums[split]) / float64(count-split)
		score := math.Abs(after-before) * math.Sqrt(float64(split*(count-split))/float64(count))
		if score > best {
			best = score
			index = split
		}
	}
	if index < 0 {
		return 0, false, false
	}
	before := values[:index]
	after := values[index:]
	shift := diagMean(after) - diagMean(before)
	pooled := math.Sqrt((diagSumSquaredDeviations(before) + diagSumSquaredDeviations(after)) / float64(count))
	if pooled == 0 {
		if shift == 0 {
			return 0, false, false
		}
		return index, true, true
	}
	localEnd := index + diagStepLocalDays
	if localEnd > len(values) {
		localEnd = len(values)
	}
	localStart := index - diagStepLocalDays
	if localStart < 0 {
		localStart = 0
	}
	localShift := oppMedian(values[index:localEnd]) - oppMedian(values[localStart:index])
	sudden := math.Abs(localShift) >= diagStepMinLocalShift*pooled && math.Signbit(localShift) == math.Signbit(shift)
	beforeStdDev := diagStdDev(before)
	sustained := beforeStdDev == 0 || math.Abs(shift)/(beforeStdDev/math.Sqrt(float64(len(after)))) >= diagStepMinZScore
	if sudden && sustained {
		return index, false, true
	}
	return 0, false, false
}

// diagPercentChange 返回相对变化；基数为 0 时按上游规则处理。
func diagPercentChange(baseline, comparison float64) *float64 {
	if baseline == 0 {
		if comparison == 0 {
			value := 0.0
			return &value
		}
		return nil
	}
	value := (comparison - baseline) / baseline * 100
	return &value
}

// diagCompareSegments 比较两段日值并给出显著性与方向。
func diagCompareSegments(site, metric string, baseline, comparison []float64,
	baselineStart, baselineEnd, comparisonStart, comparisonEnd string,
	step *struct {
		ChangeDate string
		Flat       bool
	}) diagAnomaly {
	baselineMean := diagMean(baseline)
	comparisonMean := diagMean(comparison)
	baselineTotal := 0.0
	for _, value := range baseline {
		baselineTotal += value
	}
	comparisonTotal := 0.0
	for _, value := range comparison {
		comparisonTotal += value
	}
	stdDev := diagStdDev(baseline)
	standardError := stdDev / math.Sqrt(float64(len(comparison)))
	var zScore *float64
	if standardError > 0 {
		value := (comparisonMean - baselineMean) / standardError
		zScore = &value
	}
	outsideFlat := zScore == nil && comparisonMean != baselineMean
	significant := step != nil || outsideFlat || (zScore != nil && math.Abs(*zScore) >= diagZThreshold)
	direction := "normal"
	if significant {
		if comparisonMean < baselineMean {
			direction = "drop"
		} else {
			direction = "spike"
		}
	}
	method := "none"
	detection := "recent-window"
	if step != nil {
		detection = "step-change"
		if step.Flat {
			method = "outside-flat-baseline"
		} else {
			method = "step-change"
		}
	} else if significant && outsideFlat {
		method = "outside-flat-baseline"
	} else if significant {
		method = "z-score"
	}
	percentChange := diagPercentChange(baselineMean, comparisonMean)
	anomaly := diagAnomaly{
		Site: site, Metric: metric,
		BaselineStart: baselineStart, BaselineEnd: baselineEnd,
		ComparisonStart: comparisonStart, ComparisonEnd: comparisonEnd,
		BaselineMean: oppRound(baselineMean, 3), ComparisonMean: oppRound(comparisonMean, 3),
		BaselineTotal: oppRound(baselineTotal, 3), ComparisonTotal: oppRound(comparisonTotal, 3),
		SignificanceMethod: method, Direction: direction, Significant: significant, Detection: detection,
	}
	if percentChange != nil {
		anomaly.PercentChange = floatPtr(oppRound(*percentChange, 3))
	}
	if zScore != nil {
		anomaly.ZScore = floatPtr(oppRound(*zScore, 3))
	}
	if step != nil {
		value := step.ChangeDate
		anomaly.ChangeDate = &value
	} else {
		anomaly.ChangeDate = nil
	}
	return anomaly
}

// floatPtr 返回浮点指针。
func floatPtr(value float64) *float64 {
	return &value
}

// diagAnomalyAnalysis 是异常检测结果。
type diagAnomalyAnalysis struct {
	Anomalies []diagAnomaly
	Coverage  diagCoverage
	Status    string
	Warnings  []string
}

// diagAnalyzeTraffic 对日值序列做持续突变与近期窗口检测。
func diagAnalyzeTraffic(site string, rows []GSCRow, rng oppRange, recentDays int) (diagAnomalyAnalysis, error) {
	expectedDays := diagCalendarDays(rng.StartDate, rng.EndDate)
	comparisonStart := diagShiftDate(rng.EndDate, -(recentDays - 1))
	baselineEnd := diagShiftDate(comparisonStart, -1)
	baselineExpected := diagCalendarDays(rng.StartDate, baselineEnd)
	if rng.EndDate < rng.StartDate || comparisonStart < rng.StartDate || baselineExpected < 14 {
		return diagAnomalyAnalysis{}, oppInvalidParams(fmt.Sprintf("窗口至少需要 %d 天：最近 %d 天之前的 14 天基线", recentDays+14, recentDays))
	}
	points, invalid, duplicates := diagDailyAggregate(rows, rng.StartDate, rng.EndDate)
	baselinePoints := make([]diagDailyPoint, 0)
	comparisonPoints := make([]diagDailyPoint, 0)
	for _, point := range points {
		if point.Date <= baselineEnd {
			baselinePoints = append(baselinePoints, point)
		}
		if point.Date >= comparisonStart {
			comparisonPoints = append(comparisonPoints, point)
		}
	}
	if len(baselinePoints) < 14 || len(comparisonPoints) < 3 {
		return diagAnomalyAnalysis{}, oppInvalidParams(fmt.Sprintf("每日数据不足：基线 %d 天、对比 %d 天，至少需要 14 与 3 天", len(baselinePoints), len(comparisonPoints)))
	}
	stepCaveats := make([]string, 0)
	anomalies := make([]diagAnomaly, 0, 2)
	for _, metric := range []string{"clicks", "impressions"} {
		values := make([]float64, len(points))
		for index, point := range points {
			if metric == "clicks" {
				values[index] = point.Clicks
			} else {
				values[index] = point.Impressions
			}
		}
		index, flat, ok := diagFindStepChange(values)
		if ok && index < len(points) {
			changeDate := points[index].Date
			if index-1 >= 0 {
				gap := diagCalendarDays(points[index-1].Date, changeDate) - 2
				if gap > 0 {
					stepCaveats = append(stepCaveats, fmt.Sprintf("%s 的突变日期前有 %d 个缺失日，突变可能始于其中一天", metric, gap))
				}
			}
			stepCaveats = append(stepCaveats, fmt.Sprintf("%s 在 %s 发生水平突变，因此基线为此前所有观测日、对比为自该日起的所有观测日", metric, changeDate))
			anomalies = append(anomalies, diagCompareSegments(site, metric, values[:index], values[index:],
				rng.StartDate, diagShiftDate(changeDate, -1), changeDate, rng.EndDate,
				&struct {
					ChangeDate string
					Flat       bool
				}{ChangeDate: changeDate, Flat: flat}))
			continue
		}
		baselineValues := make([]float64, len(baselinePoints))
		comparisonValues := make([]float64, len(comparisonPoints))
		for position, point := range baselinePoints {
			if metric == "clicks" {
				baselineValues[position] = point.Clicks
			} else {
				baselineValues[position] = point.Impressions
			}
		}
		for position, point := range comparisonPoints {
			if metric == "clicks" {
				comparisonValues[position] = point.Clicks
			} else {
				comparisonValues[position] = point.Impressions
			}
		}
		anomalies = append(anomalies, diagCompareSegments(site, metric, baselineValues, comparisonValues,
			rng.StartDate, baselineEnd, comparisonStart, rng.EndDate, nil))
	}
	missingDays := expectedDays - len(points)
	caveats := append([]string(nil), stepCaveats...)
	if missingDays > 0 {
		caveats = append(caveats, fmt.Sprintf("%d 个请求的日历日没有返回聚合，未按 0 填充", missingDays))
	}
	if invalid > 0 {
		caveats = append(caveats, fmt.Sprintf("%d 行日期非法或指标缺失，已排除", invalid))
	}
	if duplicates > 0 {
		caveats = append(caveats, fmt.Sprintf("%d 行重复日期已聚合", duplicates))
	}
	status := "complete"
	if missingDays > 0 || invalid > 0 {
		status = "partial"
	}
	coverage := diagCoverage{
		"status":         status,
		"requestedStart": rng.StartDate,
		"requestedEnd":   rng.EndDate,
		"returnedRows":   len(rows),
		"observedDays":   len(points),
		"invalidRows":    invalid,
		"duplicateRows":  duplicates,
		"expectedDays":   expectedDays,
		"missingDays":    missingDays,
		"baseline": map[string]any{
			"start": rng.StartDate, "end": baselineEnd, "expectedDays": baselineExpected,
			"observedDays": len(baselinePoints), "missingDays": baselineExpected - len(baselinePoints),
		},
		"comparison": map[string]any{
			"start": comparisonStart, "end": rng.EndDate, "expectedDays": recentDays,
			"observedDays": len(comparisonPoints), "missingDays": recentDays - len(comparisonPoints),
		},
		"caveats": caveats,
	}
	return diagAnomalyAnalysis{Anomalies: anomalies, Coverage: coverage, Status: status, Warnings: caveats}, nil
}

// diagFetchDaily 读取每日 GSC 行。
func diagFetchDaily(ctx context.Context, deps DataDeps, scope contracts.Scope, site string, rng oppRange, refresh bool) (GSCData, error) {
	return deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate,
		Days:       diagCalendarDays(rng.StartDate, rng.EndDate),
		Dimensions: []string{"date"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	})
}

// diagChangeWindow 返回用于核对的日期窗口：首个显著突变的日期，否则近期对比窗口。
func diagChangeWindow(anomalies []diagAnomaly) (string, string, bool) {
	for _, anomaly := range anomalies {
		if anomaly.Significant && anomaly.Detection == "step-change" && anomaly.ChangeDate != nil {
			return *anomaly.ChangeDate, *anomaly.ChangeDate, true
		}
	}
	if len(anomalies) > 0 {
		first := anomalies[0]
		return first.ComparisonStart, first.ComparisonEnd, true
	}
	return "", "", false
}

// ---------- traffic-anomaly ----------

// runTrafficAnomaly 执行 traffic-anomaly 报告。
func runTrafficAnomaly(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := diagNumberParam(params, "days", 90, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	recentDays, err := diagNumberParam(params, "recentDays", 7, 1, 90)
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	rng := oppFinalRange(int(days), now)
	data, err := diagFetchDaily(ctx, deps, scope, site, rng, refresh)
	if err != nil {
		return contracts.Result{}, err
	}
	analysis, err := diagAnalyzeTraffic(site, data.Rows, rng, int(recentDays))
	if err != nil {
		switch {
		case data.Status == contracts.StatusPartial:
			status := "partial"
			warnings := append([]string(nil), data.Warnings...)
			report := struct {
				oppBase
				Anomalies []diagAnomaly  `json:"anomalies"`
				Detection map[string]any `json:"detection"`
				Coverage  map[string]any `json:"coverage"`
			}{
				oppBase: oppBaseFields("traffic-anomaly", site, now, rng, int(days), status, oppSourceInfo(data, []string{"date"}, rng),
					[]string{"GSC 每日行不足以完成异常检测，保持 partial 而不是全通过。"}, []diagAnomaly{}, map[string]any{"reason": err.Error()},
					[]string{"异常检测需要足够的每日数据；缺失日不补 0。"},
					[]string{"valid_daily_row", "date_aggregation", "step_change", "recent_window"}, warnings),
				Anomalies: []diagAnomaly{},
				Detection: map[string]any{"error": err.Error()},
			}
			return diagResult(status, report, warnings)
		}
		return contracts.Result{}, err
	}
	warnings := append([]string(nil), data.Warnings...)
	warnings = append(warnings, analysis.Warnings...)
	if data.PossiblyTruncated {
		warnings = append(warnings, "GSC 每日行达到上限，结果可能被截断")
	}
	report := struct {
		oppBase
		Anomalies []diagAnomaly  `json:"anomalies"`
		Rows      int            `json:"rows"`
		Selection map[string]any `json:"selection"`
		Coverage  map[string]any `json:"coverage"`
		Detection map[string]any `json:"detection"`
	}{
		oppBase: oppBaseFields("traffic-anomaly", site, now, rng, int(days), analysis.Status, oppSourceInfo(data, []string{"date"}, rng),
			[]string{
				fmt.Sprintf("GSC 每日行 %d 条，窗口 %s 至 %s。", len(data.Rows), rng.StartDate, rng.EndDate),
				"持续突变采用最佳切分启发式；否则比较最近 recentDays 天与此前窗口。",
			},
			analysis.Anomalies, analysis.Coverage,
			[]string{
				fmt.Sprintf("窗口 %d 天，最近对比窗口 %d 天。", int(days), int(recentDays)),
				"每日缺失日期不补 0；缺失日会降低数据可信度。",
				"异常判定是统计启发式，不是因果结论。",
			},
			[]string{"valid_daily_row", "date_aggregation", "step_change", "recent_window"},
			warnings),
		Anomalies: analysis.Anomalies,
		Rows:      len(data.Rows),
		Selection: map[string]any{
			"sourceRows": len(data.Rows), "observedDays": analysis.Coverage["observedDays"],
			"expectedDays": analysis.Coverage["expectedDays"], "missingDays": analysis.Coverage["missingDays"],
		},
		Coverage: analysis.Coverage,
		Detection: map[string]any{
			"method": "best-split", "recentDays": int(recentDays),
			"minDaysBefore": diagStepMinDaysBefore, "minDaysAfter": diagStepMinDaysAfter,
			"localDays": diagStepLocalDays, "minLocalShiftInStdDevs": diagStepMinLocalShift,
			"minZScore": diagStepMinZScore, "capDays": diagStepCapDays, "heuristic": true,
		},
	}
	return diagResult(analysis.Status, report, warnings)
}

// ---------- segment-impact ----------

// diagSegmentRow 是单个维度的保留值。
type diagSegmentRow struct {
	Key         string   `json:"key"`
	Clicks      float64  `json:"clicks"`
	Impressions float64  `json:"impressions"`
	Position    *float64 `json:"position"`
}

// diagSegmentItem 是前后匹配的分段变化。
type diagSegmentItem struct {
	Key               string   `json:"key"`
	EvidenceScope     string   `json:"evidenceScope"`
	BeforeClicks      float64  `json:"beforeClicks"`
	AfterClicks       float64  `json:"afterClicks"`
	ClickDelta        float64  `json:"clickDelta"`
	BeforeImpressions float64  `json:"beforeImpressions"`
	AfterImpressions  float64  `json:"afterImpressions"`
	ImpressionDelta   float64  `json:"impressionDelta"`
	BeforePosition    *float64 `json:"beforePosition"`
	AfterPosition     *float64 `json:"afterPosition"`
	PositionDelta     *float64 `json:"positionDelta"`
}

// diagUnmatched 是只在一个窗口出现的分段。
type diagUnmatched struct {
	Key         string   `json:"key"`
	RetainedIn  string   `json:"retainedIn"`
	Reason      string   `json:"reason"`
	Clicks      float64  `json:"clicks"`
	Impressions float64  `json:"impressions"`
	Position    *float64 `json:"position"`
}

// diagRetainedSegment 是保留行聚合结果。
type diagRetainedSegment struct {
	Rows            map[string]diagSegmentRow
	InvalidRows     int
	DuplicateRows   int
	ConflictingRows int
}

// diagRetainedRows 校验单维度行并处理重复与冲突。
func diagRetainedRows(rows []GSCRow) diagRetainedSegment {
	retained := diagRetainedSegment{Rows: make(map[string]diagSegmentRow)}
	conflicted := make(map[string]bool)
	for _, row := range rows {
		key := strings.TrimSpace(row.Query)
		if row.Query == "" {
			key = strings.TrimSpace(row.Page)
		}
		if row.Country != "" {
			key = row.Country
		}
		if row.Device != "" {
			key = row.Device
		}
		if key == "" || !row.HasClicks || !row.HasImpr || row.Clicks < 0 || row.Impressions < 0 {
			retained.InvalidRows++
			continue
		}
		var position *float64
		if row.HasPosition && row.Impressions > 0 {
			value := oppRound(row.Position, 3)
			position = &value
		} else if row.Impressions > 0 && row.Position <= 0 {
			retained.InvalidRows++
			continue
		}
		value := diagSegmentRow{Key: key, Clicks: row.Clicks, Impressions: row.Impressions, Position: position}
		existing, ok := retained.Rows[key]
		if ok {
			samePosition := (existing.Position == nil && value.Position == nil) ||
				(existing.Position != nil && value.Position != nil && *existing.Position == *value.Position)
			if existing.Clicks == value.Clicks && existing.Impressions == value.Impressions && samePosition {
				retained.DuplicateRows++
			} else {
				retained.ConflictingRows++
				delete(retained.Rows, key)
				conflicted[key] = true
			}
			continue
		}
		if conflicted[key] {
			continue
		}
		retained.Rows[key] = value
	}
	return retained
}

// diagCompareRetained 生成匹配与未匹配分段。
func diagCompareRetained(beforeRows, afterRows []GSCRow) (diagRetainedSegment, diagRetainedSegment, []diagSegmentItem, []diagUnmatched) {
	before := diagRetainedRows(beforeRows)
	after := diagRetainedRows(afterRows)
	matched := make([]diagSegmentItem, 0)
	unmatched := make([]diagUnmatched, 0)
	for key, row := range before.Rows {
		afterRow, ok := after.Rows[key]
		if !ok {
			unmatched = append(unmatched, diagUnmatched{Key: key, RetainedIn: "before", Reason: "not-retained-in-other-window", Clicks: row.Clicks, Impressions: row.Impressions, Position: row.Position})
			continue
		}
		var positionDelta *float64
		if row.Position != nil && afterRow.Position != nil {
			value := oppRound(*afterRow.Position-*row.Position, 3)
			positionDelta = &value
		}
		matched = append(matched, diagSegmentItem{
			Key: key, EvidenceScope: "matched-retained-segment",
			BeforeClicks: row.Clicks, AfterClicks: afterRow.Clicks, ClickDelta: oppRound(afterRow.Clicks-row.Clicks, 3),
			BeforeImpressions: row.Impressions, AfterImpressions: afterRow.Impressions, ImpressionDelta: oppRound(afterRow.Impressions-row.Impressions, 3),
			BeforePosition: row.Position, AfterPosition: afterRow.Position, PositionDelta: positionDelta,
		})
	}
	for key, row := range after.Rows {
		if _, ok := before.Rows[key]; !ok {
			unmatched = append(unmatched, diagUnmatched{Key: key, RetainedIn: "after", Reason: "not-retained-in-other-window", Clicks: row.Clicks, Impressions: row.Impressions, Position: row.Position})
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		left, right := math.Abs(matched[i].ClickDelta), math.Abs(matched[j].ClickDelta)
		if left != right {
			return left > right
		}
		return oppCompareText(matched[i].Key, matched[j].Key) < 0
	})
	sort.SliceStable(unmatched, func(i, j int) bool {
		if unmatched[i].Clicks != unmatched[j].Clicks {
			return unmatched[i].Clicks > unmatched[j].Clicks
		}
		if unmatched[i].RetainedIn != unmatched[j].RetainedIn {
			return oppCompareText(unmatched[i].RetainedIn, unmatched[j].RetainedIn) < 0
		}
		return oppCompareText(unmatched[i].Key, unmatched[j].Key) < 0
	})
	return before, after, matched, unmatched
}

// diagDimensionFromParams 读取 dimension 参数。
func diagDimensionFromParams(params Params) (string, error) {
	dimension := "page"
	if value, ok := params.String("dimension"); ok && value != "" {
		dimension = value
	}
	switch dimension {
	case "page", "query", "country", "device":
		return dimension, nil
	default:
		return "", oppInvalidParams("dimension 必须是 page、query、country 或 device")
	}
}

// diagSegmentRanges 解析当前与对比窗口。
func diagSegmentRanges(params Params, now time.Time) (oppRange, oppRange, int, error) {
	days, err := diagIntParam(params, "days", 28, 1, 240)
	if err != nil {
		return oppRange{}, oppRange{}, 0, err
	}
	after := oppFinalRange(days, now)
	startDate, hasStart := params.String("startDate")
	endDate, hasEnd := params.String("endDate")
	if hasStart || hasEnd {
		if !hasStart || !hasEnd {
			return oppRange{}, oppRange{}, 0, oppInvalidParams("startDate 与 endDate 必须同时提供")
		}
		if _, errStart := time.Parse("2006-01-02", startDate); errStart != nil {
			return oppRange{}, oppRange{}, 0, oppInvalidParams("startDate 必须是 YYYY-MM-DD")
		}
		if _, errEnd := time.Parse("2006-01-02", endDate); errEnd != nil {
			return oppRange{}, oppRange{}, 0, oppInvalidParams("endDate 必须是 YYYY-MM-DD")
		}
		after = oppRange{StartDate: startDate, EndDate: endDate}
	}
	afterDays := diagCalendarDays(after.StartDate, after.EndDate)
	if afterDays < 1 || afterDays > 240 {
		return oppRange{}, oppRange{}, 0, oppInvalidParams("分段窗口必须在 1 至 240 天之间")
	}
	compareDays, err := diagIntParam(params, "compareDays", afterDays, 1, 240)
	if err != nil {
		return oppRange{}, oppRange{}, 0, err
	}
	if compareDays != afterDays {
		return oppRange{}, oppRange{}, 0, oppInvalidParams(fmt.Sprintf("compareDays 必须等于当前 %d 天窗口；分段影响需要等长相邻窗口", afterDays))
	}
	before := oppAdjacentRange(after, compareDays)
	if before.StartDate < oppRetentionStart(now) {
		return oppRange{}, oppRange{}, 0, oppInvalidParams(fmt.Sprintf("对比窗口早于 GSC 约 16 个月的历史保留起点 %s", oppRetentionStart(now)))
	}
	return before, after, afterDays, nil
}

// diagFetchDimension 读取某维度的 GSC 行。
func diagFetchDimension(ctx context.Context, deps DataDeps, scope contracts.Scope, site, dimension string,
	rng oppRange, maxRows int, refresh bool) (GSCData, error) {
	return deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate,
		Days:       diagCalendarDays(rng.StartDate, rng.EndDate),
		Dimensions: []string{dimension}, SearchType: "web", RowLimit: maxRows, Refresh: refresh,
	})
}

// diagBuildSegment 是 segment-impact 的分析核心。
func diagBuildSegment(site, dimension string, beforeRange, afterRange oppRange, beforeDays, afterDays int,
	beforeData, afterData GSCData, limit, unmatchedLimit, maxRows int, now time.Time) map[string]any {
	before, after, matched, unmatched := diagCompareRetained(beforeData.Rows, afterData.Rows)
	beforeTruncated := len(beforeData.Rows) >= maxRows || beforeData.PossiblyTruncated
	afterTruncated := len(afterData.Rows) >= maxRows || afterData.PossiblyTruncated
	unmatchedBefore := 0
	for _, item := range unmatched {
		if item.RetainedIn == "before" {
			unmatchedBefore++
		}
	}
	unmatchedAfter := len(unmatched) - unmatchedBefore
	hasPartial := beforeTruncated || afterTruncated || before.InvalidRows > 0 || after.InvalidRows > 0 ||
		before.DuplicateRows > 0 || after.DuplicateRows > 0 || before.ConflictingRows > 0 || after.ConflictingRows > 0 ||
		len(unmatched) > 0 || len(beforeData.Rows) == 0 || len(afterData.Rows) == 0
	status := "complete"
	switch {
	case len(beforeData.Rows) == 0 && len(afterData.Rows) == 0:
		status = "empty"
	case len(beforeData.Rows) == 0 || len(afterData.Rows) == 0 || len(matched) == 0:
		status = "unavailable"
	case hasPartial:
		status = "partial"
	}
	selection := map[string]any{
		"beforeSourceRows": len(beforeData.Rows), "afterSourceRows": len(afterData.Rows),
		"beforeInvalidRows": before.InvalidRows, "afterInvalidRows": after.InvalidRows,
		"beforeDuplicateRows": before.DuplicateRows, "afterDuplicateRows": after.DuplicateRows,
		"beforeConflictingRows": before.ConflictingRows, "afterConflictingRows": after.ConflictingRows,
		"matchedRows": len(matched), "unmatchedBeforeRows": unmatchedBefore, "unmatchedAfterRows": unmatchedAfter,
		"returnedRows": min(len(matched), limit), "limitedRows": max(0, len(matched)-limit),
		"returnedUnmatchedRows": min(len(unmatched), unmatchedLimit),
		"limitedUnmatchedRows":  max(0, len(unmatched)-unmatchedLimit),
	}
	warnings := make([]string, 0)
	if beforeTruncated || afterTruncated {
		warnings = append(warnings, fmt.Sprintf("至少一个 GSC 窗口达到 %d 行安全上限，结果可能被截断", maxRows))
	}
	if len(unmatched) > 0 {
		warnings = append(warnings, fmt.Sprintf("%d 个分段只在一个窗口出现，未按 0 计算，也未作为赢家或输家排序", len(unmatched)))
	}
	if before.InvalidRows > 0 || after.InvalidRows > 0 {
		warnings = append(warnings, fmt.Sprintf("前窗口 %d 行、后窗口 %d 行维度或指标非法，已排除", before.InvalidRows, after.InvalidRows))
	}
	if before.DuplicateRows > 0 || after.DuplicateRows > 0 {
		warnings = append(warnings, fmt.Sprintf("前窗口 %d 行、后窗口 %d 行完全重复，已去重", before.DuplicateRows, after.DuplicateRows))
	}
	if before.ConflictingRows > 0 || after.ConflictingRows > 0 {
		warnings = append(warnings, fmt.Sprintf("前窗口 %d 行、后窗口 %d 行重复但冲突，已排除", before.ConflictingRows, after.ConflictingRows))
	}
	returnedItems := matched
	if len(returnedItems) > limit {
		returnedItems = returnedItems[:limit]
	}
	unmatchedItems := unmatched
	if len(unmatchedItems) > unmatchedLimit {
		unmatchedItems = unmatchedItems[:unmatchedLimit]
	}
	return map[string]any{
		"schemaVersion": 2,
		"site":          site,
		"dimension":     dimension,
		"before":        beforeRange,
		"after":         afterRange,
		"rangeDays":     map[string]any{"before": beforeDays, "after": afterDays},
		"generatedAt":   now.UTC().Format(time.RFC3339),
		"dataStatus":    status,
		"selection":     selection,
		"summary": map[string]any{
			"matchedRows": len(matched), "returnedRows": min(len(matched), limit),
			"unmatchedRows": len(unmatched),
		},
		"source": map[string]any{
			"provider": "google-search-console", "dimension": dimension,
			"completeness": func() string {
				if beforeTruncated || afterTruncated {
					return "possibly-truncated"
				}
				return "retained-rows-only"
			}(),
			"before": map[string]any{"rowsFetched": len(beforeData.Rows), "maxRows": maxRows, "possiblyTruncated": beforeTruncated},
			"after":  map[string]any{"rowsFetched": len(afterData.Rows), "maxRows": maxRows, "possiblyTruncated": afterTruncated},
		},
		"items":             returnedItems,
		"unmatchedSegments": unmatchedItems,
		"warnings":          warnings,
		"caveats": []string{
			"只有两个 GSC 响应都保留的分段才计算变化；一个窗口缺失不等于流量为 0。",
			"平均位置是曝光加权的供应商数据，只在两个保留行都有曝光时比较。",
			"分段数据是观测值，可指导排查，但不建立排名、需求或 CTR 变化的原因。",
		},
	}
}

// runSegmentImpact 执行 segment-impact 报告。
func runSegmentImpact(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	dimension, err := diagDimensionFromParams(params)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := diagIntParam(params, "limit", 25, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	unmatchedLimit, err := diagIntParam(params, "unmatchedLimit", 25, 0, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	maxRows, err := diagIntParam(params, "maxRows", 100000, 1, 250000)
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	beforeRange, afterRange, days, err := diagSegmentRanges(params, now)
	if err != nil {
		return contracts.Result{}, err
	}
	beforeData, err := diagFetchDimension(ctx, deps, scope, site, dimension, beforeRange, maxRows, refresh)
	if err != nil {
		return contracts.Result{}, err
	}
	afterData, err := diagFetchDimension(ctx, deps, scope, site, dimension, afterRange, maxRows, refresh)
	if err != nil {
		return contracts.Result{}, err
	}
	report := diagBuildSegment(site, dimension, beforeRange, afterRange, days, days, beforeData, afterData, limit, unmatchedLimit, maxRows, now)
	status, _ := report["dataStatus"].(string)
	warnings, _ := report["warnings"].([]string)
	return diagResult(status, report, warnings)
}

// ---------- search-performance-overview ----------

// runSearchPerformanceOverview 执行 search-performance-overview 报告。
func runSearchPerformanceOverview(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := diagNumberParam(params, "days", 28, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	recentDays, err := diagNumberParam(params, "recentDays", 7, 1, 90)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := diagIntParam(params, "limit", 10, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	rng := oppFinalRange(int(days), now)
	daily, err := diagFetchDaily(ctx, deps, scope, site, rng, refresh)
	if err != nil {
		return contracts.Result{}, err
	}
	analysis, analysisErr := diagAnalyzeTraffic(site, daily.Rows, rng, int(recentDays))
	previousRange := oppAdjacentRange(rng, int(days))
	queryData, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: int(days),
		Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	pageData, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: int(days),
		Dimensions: []string{"page"}, SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	topQueries := oppTopDimensions(queryData.Rows, "query", limit)
	topPages := oppTopDimensions(pageData.Rows, "page", limit)
	status := "complete"
	if daily.Status == contracts.StatusPartial || queryData.Status == contracts.StatusPartial || pageData.Status == contracts.StatusPartial ||
		daily.PossiblyTruncated || queryData.PossiblyTruncated || pageData.PossiblyTruncated {
		status = "partial"
	}
	if len(daily.Rows) == 0 && len(queryData.Rows) == 0 && len(pageData.Rows) == 0 {
		status = "empty"
	}
	if analysisErr != nil {
		if status == "complete" {
			status = "partial"
		}
	}
	warnings := append([]string(nil), daily.Warnings...)
	if analysisErr != nil {
		warnings = append(warnings, "每日数据不足以完成异常检测："+analysisErr.Error())
	}
	warnings = append(warnings, analysis.Warnings...)
	nextReports := []string{}
	if len(analysis.Anomalies) > 0 {
		for _, anomaly := range analysis.Anomalies {
			if anomaly.Significant {
				nextReports = append(nextReports, "traffic-anomaly", "segment-impact")
				break
			}
		}
	}
	if len(topQueries) > 0 {
		nextReports = append(nextReports, "quick-wins", "striking-distance")
	}
	if len(topPages) > 0 {
		nextReports = append(nextReports, "decaying-pages")
	}
	nextReports = uniqueStrings(nextReports)
	report := struct {
		oppBase
		Range       oppRange         `json:"range"`
		Comparison  map[string]any   `json:"comparison"`
		Anomalies   []diagAnomaly    `json:"anomalies"`
		TopQueries  []map[string]any `json:"topQueries"`
		TopPages    []map[string]any `json:"topPages"`
		NextReports []string         `json:"nextReports"`
	}{
		oppBase: oppBaseFields("search-performance-overview", site, now, rng, int(days), status,
			oppSourceInfo(daily, []string{"date", "query", "page"}, rng),
			[]string{
				fmt.Sprintf("窗口 %s 至 %s，最近对比 %d 天。", rng.StartDate, rng.EndDate, int(recentDays)),
				"概览按每日异常与顶部查询/页面定位变化，再建议更聚焦的报告。",
			},
			map[string]any{"anomalies": analysis.Anomalies, "topQueries": topQueries, "topPages": topPages},
			map[string]any{
				"observedDays": analysis.Coverage["observedDays"],
				"missingDays":  analysis.Coverage["missingDays"],
				"nextReports":  nextReports,
			},
			[]string{
				"概览不是全站审计；它只指出变化位置与下一份需要查看的报告。",
				"异常判定与排序均为启发式，不代表因果。",
			},
			[]string{"valid_daily_row", "date_aggregation", "step_change", "top_dimensions", "next_report_selection"},
			warnings),
		Range:       rng,
		Comparison:  map[string]any{"previous": previousRange},
		Anomalies:   analysis.Anomalies,
		TopQueries:  topQueries,
		TopPages:    topPages,
		NextReports: nextReports,
	}
	return diagResult(status, report, warnings)
}

// oppTopDimensions 按点击与曝光排序取顶部维度值。
func oppTopDimensions(rows []GSCRow, field string, limit int) []map[string]any {
	type agg struct {
		key         string
		clicks      float64
		impressions float64
		weighted    float64
	}
	groups := make(map[string]*agg)
	for _, row := range rows {
		key := strings.TrimSpace(row.Query)
		if field == "page" {
			key = strings.TrimSpace(row.Page)
		}
		if key == "" || !row.HasClicks || !row.HasImpr || row.Impressions <= 0 {
			continue
		}
		current, ok := groups[key]
		if !ok {
			current = &agg{key: key}
			groups[key] = current
		}
		current.clicks += row.Clicks
		current.impressions += row.Impressions
		if row.HasPosition {
			current.weighted += row.Position * row.Impressions
		}
	}
	values := make([]*agg, 0, len(groups))
	for _, current := range groups {
		values = append(values, current)
	}
	sort.SliceStable(values, func(i, j int) bool {
		if values[i].clicks != values[j].clicks {
			return values[i].clicks > values[j].clicks
		}
		if values[i].impressions != values[j].impressions {
			return values[i].impressions > values[j].impressions
		}
		return oppCompareText(values[i].key, values[j].key) < 0
	})
	if len(values) > limit {
		values = values[:limit]
	}
	out := make([]map[string]any, 0, len(values))
	for _, current := range values {
		position := 0.0
		if current.impressions > 0 {
			position = current.weighted / current.impressions
		}
		entry := map[string]any{
			"clicks": oppRound(current.clicks, 3), "impressions": oppRound(current.impressions, 3),
			"position": oppRound(position, 2),
		}
		if field == "page" {
			entry["page"] = current.key
		} else {
			entry["query"] = current.key
		}
		out = append(out, entry)
	}
	return out
}

// uniqueStrings 去重并保留顺序。
func uniqueStrings(values []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// ---------- 优先级评分 ----------

// diagSourceWeight 是不同机会来源的权重。
var diagSourceWeight = map[string]float64{
	"decay": 1.25, "quick-win": 1.15, "striking-distance": 1.0, "cannibalization": 0.9, "diagnosis": 0.75,
}

// diagConfidenceWeight 是置信度权重。
var diagConfidenceWeight = map[string]float64{"high": 1.2, "medium": 1.0, "low": 0.7}

// diagEffortWeight 是工作量权重。
var diagEffortWeight = map[string]float64{"S": 1.15, "M": 1.0, "L": 0.8}

// diagBoundedLogScore 是对影响做有界对数映射。
func diagBoundedLogScore(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0
	}
	return math.Min(100, math.Log1p(value)*12)
}

// diagScore 计算启发式优先级分数与分解。
func diagScore(source string, impact float64, confidence, effort string, templateCount int) (float64, map[string]float64) {
	impactScore := diagBoundedLogScore(impact)
	sourceWeight := diagSourceWeight[source]
	if sourceWeight == 0 {
		sourceWeight = 1
	}
	confidenceWeight := diagConfidenceWeight[confidence]
	if confidenceWeight == 0 {
		confidenceWeight = 1
	}
	effortWeight := diagEffortWeight[effort]
	if effortWeight == 0 {
		effortWeight = 1
	}
	template := 1.0
	if templateCount > 1 {
		template = math.Min(1.6, 1+math.Log1p(float64(templateCount-1))/8)
	}
	final := impactScore * sourceWeight * confidenceWeight * effortWeight * template
	return oppRound(final, 2), map[string]float64{
		"impact": oppRound(impactScore, 2), "source": oppRound(sourceWeight, 2),
		"confidence": oppRound(confidenceWeight, 2), "effort": oppRound(effortWeight, 2),
		"template": oppRound(template, 2),
	}
}

// diagPriorityItem 是刷新优先级队列中的一项。
type diagPriorityItem struct {
	Source         string             `json:"source"`
	Title          string             `json:"title"`
	Target         string             `json:"target"`
	Category       string             `json:"category"`
	Impact         float64            `json:"impact"`
	ImpactKind     string             `json:"impactKind"`
	Confidence     string             `json:"confidence"`
	Effort         string             `json:"effort"`
	Score          float64            `json:"score"`
	ScoreBreakdown map[string]float64 `json:"scoreBreakdown"`
	Action         string             `json:"action"`
	Evidence       string             `json:"evidence"`
}

// diagPriorityCategory 按来源与验证结果归类。
func diagPriorityCategory(source string) string {
	switch source {
	case "cannibalization":
		return "authority"
	case "diagnosis":
		return "strategy"
	case "decay":
		return "content"
	default:
		return "serp"
	}
}

// ---------- refresh-priorities ----------

// runRefreshPriorities 执行 refresh-priorities 报告。
// 组合 striking-distance、quick-wins、decaying-pages 与 cannibalisation 的候选，形成排序后的复核队列。
func runRefreshPriorities(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := diagNumberParam(params, "days", 28, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := diagIntParam(params, "limit", 25, 1, 100)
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
	if _, ok := params.String("googleAnalyticsPropertyId"); ok && deps.GA4 == nil {
		// GA4 是可选增强；缺少时不伪造会话数，也不阻断队列。
	}
	now := deps.NowOr()
	rng := oppFinalRange(int(days), now)
	queryData, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate, Days: int(days),
		Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: 100000, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	previousRange := oppAdjacentRange(rng, int(days))
	previousData, err := deps.GSC(ctx, scope, GSCQuery{
		Site: site, StartDate: previousRange.StartDate, EndDate: previousRange.EndDate, Days: int(days),
		Dimensions: []string{"query", "page"}, SearchType: "web", RowLimit: 100000, Refresh: refresh,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	striking := oppAnalyzeStriking(queryData.Rows, site, 0, false, limit, nil, includeBrand)
	quick := oppAnalyzeQuickWins(queryData.Rows, site, 0, false, limit, nil, includeBrand)
	decay := oppAnalyzeDecay(queryData.Rows, previousData.Rows, oppDecayFilters{
		Site: site, MinDropPct: 20, MinPreviousClicks: 2, MinClickLoss: 1, Limit: limit, IncludeBrand: includeBrand,
	})
	cannibal := diagAnalyzeCannibal(queryData.Rows, site, includeBrand, limit)
	items := make([]diagPriorityItem, 0)
	add := func(source, title, target, impactKind, confidence, effort, action, evidence string, impact float64, templateCount int) {
		score, breakdown := diagScore(source, impact, confidence, effort, templateCount)
		items = append(items, diagPriorityItem{
			Source: source, Title: title, Target: target, Category: diagPriorityCategory(source),
			Impact: oppRound(impact, 2), ImpactKind: impactKind, Confidence: confidence, Effort: effort,
			Score: score, ScoreBreakdown: breakdown, Action: action, Evidence: evidence,
		})
	}
	groupCount := make(map[string]int)
	for _, group := range striking.Groups {
		groupCount[group.ID] = group.UniqueURLs
	}
	for _, item := range striking.Items {
		add("striking-distance", item.Query, item.URL, "heuristic_priority_score",
			item.Recommendation.Confidence, "M", item.Recommendation.Action, item.Recommendation.EvidenceRef,
			item.Priority.Score, groupCount[item.Template.ID])
	}
	for _, item := range quick.Items {
		add("quick-win", item.Query, item.URL, "heuristic_ctr_click_shortfall",
			item.Recommendation.Confidence, "S", item.Recommendation.Action, item.Recommendation.EvidenceRef,
			item.EstimatedCtrClickShortfall, 1)
	}
	for _, item := range decay.Items {
		add("decay", item.Query, item.URL, "observed_retained_query_clicks",
			"medium", item.Recommendation.Effort, item.Recommendation.Action, item.Recommendation.EvidenceRef,
			item.ClickLoss, 1)
	}
	for _, item := range cannibal {
		add("cannibalization", item.Query, item.SuggestedOwnerURL, "heuristic_multi_url_exposure",
			"low", "M", item.Recommendation.Action, item.Recommendation.EvidenceRef,
			item.Priority.Score, item.PageCount)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		if items[i].Impact != items[j].Impact {
			return items[i].Impact > items[j].Impact
		}
		if items[i].Source != items[j].Source {
			return oppCompareText(items[i].Source, items[j].Source) < 0
		}
		return oppCompareText(items[i].Title, items[j].Title) < 0
	})
	eligible := len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	status := "complete"
	if queryData.Status == contracts.StatusPartial || previousData.Status == contracts.StatusPartial {
		status = "partial"
	}
	if len(queryData.Rows) == 0 && len(previousData.Rows) == 0 {
		status = "empty"
	} else if status == "complete" && len(items) == 0 {
		status = "filtered"
	}
	warnings := oppWarnings(queryData, 0)
	warnings = append(warnings, oppWarnings(previousData, 0)...)
	diagnosis := map[string]any{
		"strikingDistance": map[string]any{"items": len(striking.Items), "selection": striking.Selection},
		"quickWins":        map[string]any{"items": len(quick.Items), "selection": quick.Selection},
		"decay":            map[string]any{"items": len(decay.Items), "selection": decay.Selection},
		"cannibalization":  map[string]any{"items": len(cannibal)},
	}
	report := struct {
		oppBase
		Range      oppRange           `json:"range"`
		Comparison map[string]any     `json:"comparison"`
		Summary    map[string]any     `json:"summary"`
		Queue      []diagPriorityItem `json:"queue"`
		Diagnosis  map[string]any     `json:"diagnosis"`
	}{
		oppBase: oppBaseFields("refresh-priorities", site, now, rng, int(days), status,
			oppSourceInfo(queryData, []string{"query", "page"}, rng),
			[]string{
				fmt.Sprintf("窗口 %s 至 %s，对比窗口 %s 至 %s。", rng.StartDate, rng.EndDate, previousRange.StartDate, previousRange.EndDate),
				"队列合并 striking-distance、quick-wins、decay 与 cannibalization 的候选，按启发式分数排序。",
			},
			map[string]any{"queue": items, "diagnosis": diagnosis},
			map[string]any{
				"eligibleItems": eligible, "returnedItems": len(items),
				"minImpressions": quick.Policy.Effective,
			},
			[]string{
				"分数是排序启发式，不是点击、排名或收入预测。",
				"缺少 GA4 时队列不引入会话排序；不会用 0 代替缺失会话。",
				"内容验证未执行；候选是排查提示，不是内容结论。",
			},
			[]string{"gsc_query_page_rows", "striking_distance", "quick_wins", "decay", "cannibalization", "priority_scoring", "limit"},
			warnings),
		Range:      rng,
		Comparison: map[string]any{"previous": previousRange},
		Summary: map[string]any{
			"eligibleItems": eligible, "returnedItems": len(items),
			"brandFiltering": oppBrandFiltering(includeBrand),
		},
		Queue:     items,
		Diagnosis: diagnosis,
	}
	return diagResult(status, report, warnings)
}

// diagAnalyzeCannibal 是 refresh-priorities 复用的轻量 cannibalisation 分析。
func diagAnalyzeCannibal(rows []GSCRow, site string, includeBrand bool, limit int) []oppCannibalItem {
	terms, _ := oppBrandTerms(site, nil)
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
	for _, row := range rows {
		pair, ok := oppRowPair(row, true)
		if !ok || pair.Query == "" {
			continue
		}
		normalizedURL, ok := oppNormalizeURL(pair.URL)
		if !ok {
			continue
		}
		key := oppNormalizeQuery(pair.Query)
		group, ok := groups[key]
		if !ok {
			group = &queryGroup{query: pair.Query, pages: make(map[string]*pageAgg)}
			groups[key] = group
		}
		page, ok := group.pages[normalizedURL]
		if !ok {
			page = &pageAgg{}
			group.pages[normalizedURL] = page
		}
		page.clicks += pair.Clicks
		page.position = (page.position*page.impressions + pair.Position*pair.Impressions) / (page.impressions + pair.Impressions)
		page.impressions += pair.Impressions
	}
	items := make([]oppCannibalItem, 0)
	for _, group := range groups {
		if len(group.pages) < 2 {
			continue
		}
		if !includeBrand && oppIsBrandQuery(group.query, terms) {
			continue
		}
		total := 0.0
		for _, page := range group.pages {
			total += page.impressions
		}
		material := make([]oppCannibalPage, 0)
		for pageURL, page := range group.pages {
			share := page.impressions / total
			if page.impressions < 10 || share < 0.1 {
				continue
			}
			material = append(material, oppCannibalPage{
				URL: pageURL, Clicks: page.clicks, Impressions: page.impressions,
				CTR: page.clicks / page.impressions, Position: page.position, ImpressionShare: share,
			})
		}
		if len(material) < 2 {
			continue
		}
		largest := 0.0
		for _, page := range material {
			if page.ImpressionShare > largest {
				largest = page.ImpressionShare
			}
		}
		if largest > 0.8 {
			continue
		}
		owner := append([]oppCannibalPage(nil), material...)
		sort.SliceStable(owner, func(i, j int) bool {
			if owner[i].Clicks != owner[j].Clicks {
				return owner[i].Clicks > owner[j].Clicks
			}
			return owner[i].Impressions > owner[j].Impressions
		})
		items = append(items, oppCannibalItem{
			Query: group.query, Pages: material, PageCount: len(material),
			PageExposureImpressions: total, LargestPageShare: largest,
			SecondaryExposureShare: 1 - largest, SuggestedOwnerURL: owner[0].URL,
			Priority: oppPriority{
				Method: "demand_impressions_x_secondary_exposure",
				Score:  oppRound(total*(1-largest), 3), Heuristic: true,
			},
			Recommendation: oppRecommendation{
				Principle:   "C.6",
				EvidenceRef: fmt.Sprintf("GSC 保留 %d 个 %q 的实质性 URL。", len(material), group.query),
				Action:      "比较这些 URL 的意图与技术状态；若意图相同，选择首选页面并统一内链与 canonical。",
			},
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Priority.Score > items[j].Priority.Score
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

// ---------- update-correlation ----------

// diagRankingUpdate 是一条官方 Google Ranking 更新记录；仅作时序上下文，不代表因果。
type diagRankingUpdate struct {
	ID    string
	Name  string
	Start string
	End   string
	Type  string
}

// diagRankingHistory 由上游 ranking-history.ts（Google Search Status Dashboard 的公开 Ranking 历史）生成，只保留 Ranking 事件。
// RANKING_HISTORY_CHECKED = 2026-12-12
var diagRankingHistory = []diagRankingUpdate{
	{ID: "december-2026-core-update", Name: "December 2026 core update", Start: "2026-12-01", End: "", Type: "core"},
	{ID: "XhUDXP7A67iHCD2kmbVu", Name: "September 2026 spam update", Start: "2026-09-24", End: "2026-10-08", Type: "spam"},
	{ID: "LEubPCm2octf2uMqCFKE", Name: "August 2026 spam update", Start: "2026-08-18", End: "2026-08-21", Type: "spam"},
	{ID: "YUX1peHev5a4fkxLDiUQ", Name: "June 2026 spam update", Start: "2026-06-24", End: "2026-06-26", Type: "spam"},
	{ID: "wdAXJk6LRRihEjpzEeWE", Name: "May 2026 core update", Start: "2026-05-21", End: "2026-06-02", Type: "core"},
	{ID: "7eTbAa2jWdToLkraZj5y", Name: "March 2026 core update", Start: "2026-03-27", End: "2026-04-08", Type: "core"},
	{ID: "VbnSXAH4SmEcxPtx4YSD", Name: "March 2026 spam update", Start: "2026-03-24", End: "2026-03-25", Type: "spam"},
	{ID: "mYbNTqV1ytDc2fA8hUz4", Name: "February 2026 Discover update", Start: "2026-02-05", End: "2026-02-27", Type: "discover"},
	{ID: "DsirqJ1gpPRgVQeccPRv", Name: "December 2025 core update", Start: "2025-12-11", End: "2025-12-29", Type: "core"},
	{ID: "a7Aainy6E9rZsmfq82xt", Name: "August 2025 spam update", Start: "2025-08-26", End: "2025-09-22", Type: "spam"},
	{ID: "riq1AuqETW46NfBCe5NT", Name: "June 2025 core update", Start: "2025-06-30", End: "2025-07-17", Type: "core"},
	{ID: "zpmwuSwifjDjfrVdaZUx", Name: "March 2025 core update", Start: "2025-03-13", End: "2025-03-27", Type: "core"},
	{ID: "UUq2WSouY7PhSm8zvtD1", Name: "December 2024 spam update", Start: "2024-12-19", End: "2024-12-26", Type: "spam"},
	{ID: "V9nDKuo6nWKh2ThBALgA", Name: "December 2024 core update", Start: "2024-12-12", End: "2024-12-18", Type: "core"},
	{ID: "G7rp11wqTaTGn6JjiPF3", Name: "November 2024 core update", Start: "2024-11-11", End: "2024-12-05", Type: "core"},
	{ID: "42XCLGtpuCZkzqe4dc6S", Name: "Ranking is experiencing an ongoing issue.", Start: "2024-08-16", End: "2024-08-20", Type: "ranking"},
	{ID: "gVx6b2o78zke7GrMidGy", Name: "August 2024 core update", Start: "2024-08-15", End: "2024-09-03", Type: "core"},
	{ID: "QdUeCQx3LRVbzQ3E7FiD", Name: "June 2024 spam update", Start: "2024-06-20", End: "2024-06-27", Type: "spam"},
	{ID: "iXz2PJfodvyjaVUeqxZE", Name: "March 2024 spam update", Start: "2024-03-05", End: "2024-03-20", Type: "spam"},
	{ID: "1jW2F89qC2NxJBWGiKxE", Name: "March 2024 core update", Start: "2024-03-05", End: "2024-04-19", Type: "core"},
	{ID: "VqRTcmyQCwfpuYeaVNfn", Name: "November 2023 reviews update", Start: "2023-11-08", End: "2023-12-07", Type: "ranking"},
	{ID: "WtY1CQgfqrr2cjxKbyUk", Name: "November 2023 core update", Start: "2023-11-02", End: "2023-11-28", Type: "core"},
	{ID: "VKyoS53ULWzSp8BoDxqk", Name: "October 2023 core update", Start: "2023-10-05", End: "2023-10-19", Type: "core"},
	{ID: "fCUAy6TvbDMkkLAGcwkj", Name: "Ranking is experiencing an ongoing issue", Start: "2023-10-05", End: "2023-10-31", Type: "ranking"},
	{ID: "NzcEhGMDhbQEdXCS35xL", Name: "October 2023 spam update", Start: "2023-10-04", End: "2023-10-20", Type: "spam"},
	{ID: "53diuQvcEsgzqXTPBb8p", Name: "September 2023 helpful content update", Start: "2023-09-14", End: "2023-09-28", Type: "ranking"},
	{ID: "nBtYtBeex4GYBbdDS2LX", Name: "August 2023 core update", Start: "2023-08-22", End: "2023-09-07", Type: "core"},
	{ID: "5XRfC46rorevFt8yN8iR", Name: "April 2023 reviews update", Start: "2023-04-12", End: "2023-04-25", Type: "ranking"},
	{ID: "Cou8Tr74r7EXNthuEsaG", Name: "March 2023 core update", Start: "2023-03-15", End: "2023-03-28", Type: "core"},
	{ID: "NDjZ11MEUJb5i62hy5aN", Name: "February 2023 product reviews update", Start: "2023-02-21", End: "2023-03-07", Type: "ranking"},
	{ID: "CxXUEK28vCKqkNocPhKR", Name: "December 2022 link spam update", Start: "2022-12-14", End: "2023-01-12", Type: "spam"},
	{ID: "XMdX5PmbMvKW4fv3CRvn", Name: "December 2022 helpful content update", Start: "2022-12-05", End: "2023-01-12", Type: "ranking"},
	{ID: "SAeYuxVSo39HHotQNXHr", Name: "October 2022 spam update", Start: "2022-10-19", End: "2022-10-21", Type: "spam"},
	{ID: "ZYwuBXDhkwaoop2V5epM", Name: "September 2022 product reviews update", Start: "2022-09-20", End: "2022-09-26", Type: "ranking"},
	{ID: "Y2Cg5k2xLJvfNqR58kEt", Name: "September 2022 core update", Start: "2022-09-12", End: "2022-09-26", Type: "core"},
	{ID: "sbKc4YSptrSxcUZFDKwU", Name: "August 2022 helpful content update", Start: "2022-08-25", End: "2022-09-09", Type: "ranking"},
	{ID: "Xiid524od7fpCak86sNS", Name: "July 2022 product reviews update", Start: "2022-07-27", End: "2022-08-02", Type: "ranking"},
	{ID: "GHwLLtDS64a7nDng8xhD", Name: "May 2022 core update", Start: "2022-05-25", End: "2022-06-09", Type: "core"},
	{ID: "iYWoNu4QXRsQUrzxrbLv", Name: "March 2022 product reviews update", Start: "2022-03-23", End: "2022-04-06", Type: "ranking"},
	{ID: "zDCQR5mxLU3ZrQeQvwqN", Name: "Page experience update for desktop", Start: "2022-02-22", End: "2022-03-03", Type: "ranking"},
	{ID: "hgwP7ei5H1uKbYSeZrBZ", Name: "December 2021 product reviews update", Start: "2021-12-01", End: "2021-12-21", Type: "ranking"},
	{ID: "FncPfR7zRSZ3diemah4o", Name: "November 2021 core update", Start: "2021-11-17", End: "2021-11-30", Type: "core"},
	{ID: "AFdXceQVsh1GEfKFvHyD", Name: "November 2021 spam update", Start: "2021-11-03", End: "2021-11-11", Type: "spam"},
}

// diagOverlappingUpdates 返回与窗口（含 padding）重叠的更新。
func diagOverlappingUpdates(start, end string, paddingDays int) []map[string]any {
	startTime, errStart := time.Parse("2006-01-02", start)
	endTime, errEnd := time.Parse("2006-01-02", end)
	if errStart != nil || errEnd != nil {
		return nil
	}
	padding := float64(paddingDays) * 86400
	windowStart := float64(startTime.Unix()) - padding
	windowEnd := float64(endTime.Unix()) + padding
	out := make([]map[string]any, 0)
	for _, update := range diagRankingHistory {
		updateStart, err := time.Parse("2006-01-02", update.Start)
		if err != nil {
			continue
		}
		updateEnd := updateStart
		if update.End != "" {
			if parsed, errEnd := time.Parse("2006-01-02", update.End); errEnd == nil {
				updateEnd = parsed
			}
		}
		if float64(updateStart.Unix()) <= windowEnd && float64(updateEnd.Unix()) >= windowStart {
			out = append(out, map[string]any{
				"id": update.ID, "name": update.Name, "start": update.Start,
				"end": update.End, "type": update.Type, "product": "Ranking",
			})
		}
	}
	return out
}

// diagMovementIsLarge 判断点击与曝光是否同时大幅同向变化。
func diagMovementIsLarge(anomalies []diagAnomaly) bool {
	significant := make([]diagAnomaly, 0)
	for _, anomaly := range anomalies {
		if anomaly.Significant {
			significant = append(significant, anomaly)
		}
	}
	if len(significant) < 2 {
		return false
	}
	directions := make(map[string]bool)
	for _, anomaly := range significant {
		directions[anomaly.Direction] = true
	}
	if len(directions) != 1 || directions["normal"] {
		return false
	}
	var clicks, impressions *diagAnomaly
	for index := range significant {
		if significant[index].Metric == "clicks" {
			clicks = &significant[index]
		}
		if significant[index].Metric == "impressions" {
			impressions = &significant[index]
		}
	}
	if clicks == nil || impressions == nil || clicks.PercentChange == nil || impressions.PercentChange == nil {
		return false
	}
	clickChange := math.Abs(*clicks.PercentChange)
	impressionChange := math.Abs(*impressions.PercentChange)
	strongestZ := 0.0
	outsideFlat := false
	for _, anomaly := range significant {
		if anomaly.ZScore != nil && math.Abs(*anomaly.ZScore) > strongestZ {
			strongestZ = math.Abs(*anomaly.ZScore)
		}
		if anomaly.SignificanceMethod == "outside-flat-baseline" {
			outsideFlat = true
		}
	}
	return (strongestZ >= 3 || outsideFlat) && math.Min(clickChange, impressionChange) >= 45 && math.Max(clickChange, impressionChange) >= 60
}

// diagStrongestSignal 返回最强信号。
func diagStrongestSignal(anomalies []diagAnomaly) *diagAnomaly {
	sorted := append([]diagAnomaly(nil), anomalies...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Significant != sorted[j].Significant {
			return sorted[i].Significant
		}
		left, right := 0.0, 0.0
		if sorted[i].ZScore != nil {
			left = math.Abs(*sorted[i].ZScore)
		}
		if sorted[j].ZScore != nil {
			right = math.Abs(*sorted[j].ZScore)
		}
		if left != right {
			return left > right
		}
		leftChange, rightChange := 0.0, 0.0
		if sorted[i].PercentChange != nil {
			leftChange = math.Abs(*sorted[i].PercentChange)
		}
		if sorted[j].PercentChange != nil {
			rightChange = math.Abs(*sorted[j].PercentChange)
		}
		if leftChange != rightChange {
			return leftChange > rightChange
		}
		return oppCompareText(sorted[i].Metric, sorted[j].Metric) < 0
	})
	if len(sorted) == 0 {
		return nil
	}
	return &sorted[0]
}

// diagUpdateCorrelation 计算更新相关性解释。
func diagUpdateCorrelation(site string, anomalies []diagAnomaly, overlapping []map[string]any, confounders []string,
	days, recentDays, paddingDays int) map[string]any {
	significant := 0
	for _, anomaly := range anomalies {
		if anomaly.Significant {
			significant++
		}
	}
	strongest := diagStrongestSignal(anomalies)
	largeMovement := diagMovementIsLarge(anomalies)
	classification := "no-update-overlap"
	if significant > 0 && len(overlapping) > 0 {
		classification = "significant-movement-with-update-overlap"
	} else if len(overlapping) > 0 {
		classification = "update-overlap-without-significant-movement"
	}
	direction := "normal"
	if strongest != nil {
		direction = strongest.Direction
	}
	movement := "did not move enough to call an anomaly"
	if direction == "drop" {
		if largeMovement {
			movement = "collapsed"
		} else {
			movement = "dropped"
		}
	} else if direction == "spike" {
		if largeMovement {
			movement = "surged"
		} else {
			movement = "grew"
		}
	}
	names := make([]string, 0, len(overlapping))
	for _, update := range overlapping {
		if name, ok := update["name"].(string); ok {
			names = append(names, name)
		}
	}
	summary := fmt.Sprintf("%s 在该窗口没有官方 Google 排名更新的重叠。", site)
	if len(overlapping) > 0 {
		if significant > 0 {
			summary = fmt.Sprintf("%s 在 %s 期间发生变化，时间上与更新窗口重叠；重叠只是时序上下文，不建立因果。", site, strings.Join(names, "、"))
		} else {
			summary = fmt.Sprintf("%s 与 %s 重叠，但该窗口没有检测到显著的 GSC 变化。", site, strings.Join(names, "、"))
		}
	}
	actions := []string{}
	if significant > 0 && len(overlapping) > 0 {
		if len(confounders) > 0 {
			actions = append(actions, "先排查重叠的站点变更（下架、屏蔽、重定向、部署或跟踪变化），再做分段对比。")
		}
		actions = append(actions, "运行 update-postmortem 与 segment-impact，找出赢得或失去的模板、查询、国家与设备，但不假设原因。")
		if direction == "drop" {
			actions = append(actions, "对骤降先避免大范围改写，先定位失去曝光的模板，再检查收录、意图与 SERP 变化。")
		} else {
			actions = append(actions, "对上涨先记录获胜模板并用内链强化，不要先改已经提升的页面。")
		}
	} else if len(overlapping) > 0 {
		actions = append(actions, "该对比没有检测到显著变化；把重叠保留为上下文，不要得出更新影响结论。")
	} else {
		actions = append(actions, "若流量变化，先排查站点变更、季节性、收录与分段变化，再寻找更新原因。")
	}
	evidence := make([]string, 0, len(anomalies)+2)
	for _, anomaly := range anomalies {
		evidence = append(evidence, diagAnomalyEvidence(anomaly))
	}
	if len(overlapping) > 0 {
		evidence = append(evidence, fmt.Sprintf("%d 个官方 Ranking 更新窗口与变化日期或对比窗口重叠：%s。", len(overlapping), strings.Join(names, "、")))
	} else {
		evidence = append(evidence, "没有官方 Ranking 更新窗口与变化日期或对比窗口重叠。")
	}
	evidence = append(evidence, "研究将更新重叠视为时序上下文，不是原因。")
	return map[string]any{
		"classification":     classification,
		"attribution":        "not-established",
		"confidence":         "none",
		"overlappingUpdates": overlapping,
		"confounders":        confounders,
		"summary":            summary,
		"movement":           movement,
		"evidence":           evidence,
		"caveats": []string{
			fmt.Sprintf("GSC 窗口 %d 天；最近对比窗口 %d 天。", days, recentDays),
			fmt.Sprintf("更新重叠 padding 为变化日期前后 %d 天（无突变时用近期对比窗口）。", paddingDays),
			"来源仅限 Google Search Status Dashboard 的官方 Ranking 事件；第三方波动与未经确认的传闻不纳入。",
			"即使重叠且没有记录站点变更，更新窗口重叠也不能建立因果。",
		},
		"actions": actions,
		"source": map[string]any{
			"name":    "Google Search Status Dashboard Ranking incidents",
			"url":     "https://status.search.google.com/products/ranking",
			"product": "Ranking",
		},
	}
}

// diagAnomalyEvidence 生成单条异常的证据文本。
func diagAnomalyEvidence(anomaly diagAnomaly) string {
	metric := "Click"
	if anomaly.Metric == "impressions" {
		metric = "Impressions"
	}
	change := "幅度未知"
	if anomaly.PercentChange != nil {
		change = fmt.Sprintf("%.1f%% 相对基线", math.Abs(*anomaly.PercentChange))
	}
	if anomaly.Direction == "normal" {
		return fmt.Sprintf("%s 变化 %s（每日 %.0f → %.0f）。", metric, change, anomaly.BaselineMean, anomaly.ComparisonMean)
	}
	direction := "下降"
	if anomaly.Direction == "spike" {
		direction = "上升"
	}
	return fmt.Sprintf("%s %s %s（每日 %.0f → %.0f）。", metric, direction, change, anomaly.BaselineMean, anomaly.ComparisonMean)
}

// runUpdateCorrelation 执行 update-correlation 报告。
func runUpdateCorrelation(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := diagNumberParam(params, "days", 90, 1, 548)
	if err != nil {
		return contracts.Result{}, err
	}
	recentDays, err := diagNumberParam(params, "recentDays", 7, 1, 90)
	if err != nil {
		return contracts.Result{}, err
	}
	paddingDays, err := diagNumberParam(params, "paddingDays", 3, 0, 30)
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	rng := oppFinalRange(int(days), now)
	data, err := diagFetchDaily(ctx, deps, scope, site, rng, refresh)
	if err != nil {
		return contracts.Result{}, err
	}
	analysis, analysisErr := diagAnalyzeTraffic(site, data.Rows, rng, int(recentDays))
	if analysisErr != nil {
		if data.Status != contracts.StatusPartial {
			return contracts.Result{}, analysisErr
		}
	}
	windowStart, windowEnd, hasWindow := diagChangeWindow(analysis.Anomalies)
	overlapping := []map[string]any{}
	if hasWindow {
		overlapping = diagOverlappingUpdates(windowStart, windowEnd, int(paddingDays))
	}
	correlation := diagUpdateCorrelation(site, analysis.Anomalies, overlapping, nil, int(days), int(recentDays), int(paddingDays))
	status := analysis.Status
	if analysisErr != nil && status == "complete" {
		status = "partial"
	}
	warnings := append([]string(nil), data.Warnings...)
	if analysisErr != nil {
		warnings = append(warnings, "每日数据不足以完成异常检测："+analysisErr.Error())
	}
	warnings = append(warnings, analysis.Warnings...)
	report := struct {
		oppBase
		Anomalies      []diagAnomaly    `json:"anomalies"`
		Overlapping    []map[string]any `json:"overlappingUpdates"`
		Classification string           `json:"classification"`
		Attribution    string           `json:"attribution"`
		Confidence     string           `json:"confidence"`
		Confounders    []string         `json:"confounders"`
		Summary        string           `json:"summary"`
		Movement       string           `json:"movement"`
		Correlation    map[string]any   `json:"correlation"`
	}{
		oppBase: oppBaseFields("update-correlation", site, now, rng, int(days), status,
			oppSourceInfo(data, []string{"date"}, rng),
			[]string{
				fmt.Sprintf("窗口 %s 至 %s。", rng.StartDate, rng.EndDate),
				"把变化日期或近期对比窗口与官方 Ranking 更新记录叠加；重叠只表示时序，不表示因果。",
			},
			map[string]any{"anomalies": analysis.Anomalies, "overlappingUpdates": overlapping},
			analysis.Coverage,
			[]string{
				"Google 更新的发布日期可能与实际波动不同步；重叠不是因果证据。",
				"官方更新记录是内置的公开事件摘要，不包含第三方波动或传闻。",
				"排名、排名更新与流量变化之间不存在保证关系。",
			},
			[]string{"valid_daily_row", "date_aggregation", "step_change", "update_overlap"},
			warnings),
		Anomalies:      analysis.Anomalies,
		Overlapping:    overlapping,
		Classification: correlation["classification"].(string),
		Attribution:    correlation["attribution"].(string),
		Confidence:     correlation["confidence"].(string),
		Confounders:    []string{},
		Summary:        correlation["summary"].(string),
		Movement:       correlation["movement"].(string),
		Correlation:    correlation,
	}
	return diagResult(status, report, warnings)
}

// ---------- update-postmortem ----------

// diagPostmortemInsight 是单个维度的复盘洞察。
type diagPostmortemInsight struct {
	Dimension     string           `json:"dimension"`
	DataStatus    string           `json:"dataStatus"`
	Coverage      map[string]any   `json:"coverage"`
	UnmatchedRows int              `json:"unmatchedRows"`
	Summary       string           `json:"summary"`
	Winner        *diagSegmentItem `json:"winner,omitempty"`
	Loser         *diagSegmentItem `json:"loser,omitempty"`
}

// diagSegmentSplit 是把匹配分段拆分为赢家/输家。
func diagSegmentSplit(report map[string]any) ([]diagSegmentItem, []diagSegmentItem) {
	items, _ := report["items"].([]diagSegmentItem)
	winners := make([]diagSegmentItem, 0)
	losers := make([]diagSegmentItem, 0)
	for _, item := range items {
		if item.ClickDelta > 0 {
			winners = append(winners, item)
		} else if item.ClickDelta < 0 {
			losers = append(losers, item)
		}
	}
	sort.SliceStable(winners, func(i, j int) bool {
		if winners[i].ClickDelta != winners[j].ClickDelta {
			return winners[i].ClickDelta > winners[j].ClickDelta
		}
		return oppCompareText(winners[i].Key, winners[j].Key) < 0
	})
	sort.SliceStable(losers, func(i, j int) bool {
		if losers[i].ClickDelta != losers[j].ClickDelta {
			return losers[i].ClickDelta < losers[j].ClickDelta
		}
		return oppCompareText(losers[i].Key, losers[j].Key) < 0
	})
	return winners, losers
}

// diagInsightSummary 生成单维度洞察摘要。
func diagInsightSummary(dimension, status string, winner, loser *diagSegmentItem, unmatched int) string {
	if status == "unavailable" || status == "empty" {
		return fmt.Sprintf("%s：没有可用的匹配保留分段变化。", dimension)
	}
	suffix := ""
	if status == "partial" {
		suffix = fmt.Sprintf(" 证据为 partial；%d 个单窗口行未按 0 计算。", unmatched)
	}
	if winner != nil && loser != nil {
		return fmt.Sprintf("%s：最大赢家 %s 增加 %.0f 次点击；最大输家 %s 减少 %.0f 次点击。%s", dimension, dimensionLabel(dimension, winner.Key), winner.ClickDelta, dimensionLabel(dimension, loser.Key), math.Abs(loser.ClickDelta), suffix)
	}
	if winner != nil {
		return fmt.Sprintf("%s：最大赢家 %s 增加 %.0f 次点击；返回行中没有实质输家。%s", dimension, dimensionLabel(dimension, winner.Key), winner.ClickDelta, suffix)
	}
	if loser != nil {
		return fmt.Sprintf("%s：最大输家 %s 减少 %.0f 次点击；返回行中没有实质赢家。%s", dimension, dimensionLabel(dimension, loser.Key), math.Abs(loser.ClickDelta), suffix)
	}
	return fmt.Sprintf("%s：返回的匹配保留分段中没有实质赢家或输家。%s", dimension, suffix)
}

// dimensionLabel 简化页面标签。
func dimensionLabel(dimension, key string) string {
	if dimension == "page" {
		return strings.TrimPrefix(strings.TrimPrefix(key, "https://"), "http://")
	}
	return key
}

// runUpdatePostmortem 执行 update-postmortem 报告。
func runUpdatePostmortem(ctx context.Context, scope contracts.Scope, raw json.RawMessage, deps DataDeps) (contracts.Result, error) {
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := diagNumberParam(params, "days", 28, 1, 240)
	if err != nil {
		return contracts.Result{}, err
	}
	recentDays, err := diagNumberParam(params, "recentDays", 7, 1, 90)
	if err != nil {
		return contracts.Result{}, err
	}
	limit, err := diagIntParam(params, "limit", 20, 1, 100)
	if err != nil {
		return contracts.Result{}, err
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	confounders, err := oppStringsParam(params, "knownConfounders")
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	rng := oppFinalRange(int(days), now)
	previousRange := oppAdjacentRange(rng, int(days))
	if previousRange.StartDate < oppRetentionStart(now) {
		return contracts.Result{}, oppInvalidParams("对比窗口早于 GSC 约 16 个月的历史保留起点")
	}
	// 更新相关性分析。
	daily, err := diagFetchDaily(ctx, deps, scope, site, rng, refresh)
	if err != nil {
		return contracts.Result{}, err
	}
	analysis, analysisErr := diagAnalyzeTraffic(site, daily.Rows, rng, int(recentDays))
	overlapping := []map[string]any{}
	if windowStart, windowEnd, ok := diagChangeWindow(analysis.Anomalies); ok {
		overlapping = diagOverlappingUpdates(windowStart, windowEnd, 3)
	}
	correlation := diagUpdateCorrelation(site, analysis.Anomalies, overlapping, confounders, int(days), int(recentDays), 3)
	// 四个维度各自的前后分段。
	dimensions := []string{"page", "query", "device", "country"}
	insights := make([]diagPostmortemInsight, 0, len(dimensions))
	segments := make(map[string]any)
	for _, dimension := range dimensions {
		beforeData, err := diagFetchDimension(ctx, deps, scope, site, dimension, previousRange, oppMaxSourceRows, refresh)
		if err != nil {
			return contracts.Result{}, err
		}
		afterData, err := diagFetchDimension(ctx, deps, scope, site, dimension, rng, oppMaxSourceRows, refresh)
		if err != nil {
			return contracts.Result{}, err
		}
		report := diagBuildSegment(site, dimension, previousRange, rng, int(days), int(days), beforeData, afterData, limit, 25, oppMaxSourceRows, now)
		segments[dimension] = report
		status, _ := report["dataStatus"].(string)
		winners, losers := diagSegmentSplit(report)
		var winner, loser *diagSegmentItem
		if len(winners) > 0 {
			copyItem := winners[0]
			winner = &copyItem
		}
		if len(losers) > 0 {
			copyItem := losers[0]
			loser = &copyItem
		}
		unmatched := 0
		if summary, ok := report["summary"].(map[string]any); ok {
			if value, ok := summary["unmatchedRows"].(int); ok {
				unmatched = value
			}
		}
		coverage := map[string]any{}
		if source, ok := report["source"].(map[string]any); ok {
			coverage["source"] = source
		}
		insights = append(insights, diagPostmortemInsight{
			Dimension: dimension, DataStatus: status, Coverage: coverage, UnmatchedRows: unmatched,
			Summary: diagInsightSummary(dimension, status, winner, loser, unmatched),
			Winner:  winner, Loser: loser,
		})
	}
	status := "complete"
	segmentUnavailable := true
	for _, insight := range insights {
		if insight.DataStatus != "empty" && insight.DataStatus != "unavailable" {
			segmentUnavailable = false
		}
		if insight.DataStatus == "partial" || insight.DataStatus == "unavailable" {
			status = "partial"
		}
	}
	if analysisErr != nil {
		status = "partial"
	}
	if daily.Status == contracts.StatusPartial || len(daily.Rows) == 0 {
		if len(daily.Rows) == 0 {
			status = "empty"
		} else if status == "complete" {
			status = "partial"
		}
	}
	pageInsight := insights[0]
	queryInsight := insights[1]
	pageMovement := "页面分段证据不可用"
	if pageInsight.DataStatus != "empty" && pageInsight.DataStatus != "unavailable" {
		if pageInsight.Winner != nil {
			pageMovement = fmt.Sprintf("最大返回页面增加 %.0f 次点击", pageInsight.Winner.ClickDelta)
		} else if pageInsight.Loser != nil {
			pageMovement = fmt.Sprintf("最大返回页面减少 %.0f 次点击", math.Abs(pageInsight.Loser.ClickDelta))
		} else {
			pageMovement = "返回行中没有实质页面变化"
		}
	}
	queryMovement := "查询分段证据不可用"
	if queryInsight.DataStatus != "empty" && queryInsight.DataStatus != "unavailable" {
		if queryInsight.Winner != nil {
			queryMovement = fmt.Sprintf("最大返回查询增加 %.0f 次点击", queryInsight.Winner.ClickDelta)
		} else if queryInsight.Loser != nil {
			queryMovement = fmt.Sprintf("最大返回查询减少 %.0f 次点击", math.Abs(queryInsight.Loser.ClickDelta))
		} else {
			queryMovement = "返回行中没有实质查询变化"
		}
	}
	summary := fmt.Sprintf("原因未建立；%s；%s。", pageMovement, queryMovement)
	actions := []map[string]any{}
	actions = append(actions, map[string]any{
		"title": "按模板梳理变化", "confidence": "medium",
		"action": "把顶部页面与查询变化按模板分组；保留获胜模式、排查失利模板，但不要把时间重叠当作更新效果的证明。",
	})
	if len(confounders) > 0 {
		actions = append(actions, map[string]any{
			"title": "先测试重叠的站点变更", "confidence": "medium",
			"action": "先排查已知重叠变更，再比较变化与未变化的区块；把更新窗口保留为时序上下文。",
		})
	}
	if pageInsight.Loser != nil || queryInsight.Loser != nil {
		actions = append(actions, map[string]any{
			"title": "先分诊最大输家", "confidence": "medium",
			"action": "对失利的页面与查询检查是曝光下降、平均位置恶化还是 CTR 下降，以区分排名/收录损失与摘要或 SERP 布局问题。",
		})
	}
	warnings := append([]string(nil), daily.Warnings...)
	if analysisErr != nil {
		warnings = append(warnings, "每日数据不足以完成更新相关性分析："+analysisErr.Error())
	}
	warnings = append(warnings, analysis.Warnings...)
	if segmentUnavailable {
		warnings = append(warnings, "四个分段维度都没有可用的匹配保留分段，分段步骤状态为 skipped")
	}
	report := struct {
		oppBase
		Update      map[string]any          `json:"update"`
		Anomalies   []diagAnomaly           `json:"anomalies"`
		Insights    []diagPostmortemInsight `json:"insights"`
		Segments    map[string]any          `json:"segments"`
		Confounders []string                `json:"confounders"`
		Summary     string                  `json:"summary"`
		Actions     []map[string]any        `json:"actions"`
		Steps       []map[string]any        `json:"steps"`
	}{
		oppBase: oppBaseFields("update-postmortem", site, now, rng, int(days), status,
			oppSourceInfo(daily, []string{"date", "page", "query", "device", "country"}, rng),
			[]string{
				fmt.Sprintf("窗口 %s 至 %s，对比窗口 %s 至 %s。", rng.StartDate, rng.EndDate, previousRange.StartDate, previousRange.EndDate),
				"围绕已确认更新窗口，比较四个维度匹配保留分段的变化；原因未建立。",
			},
			map[string]any{"insights": insights, "segments": segments},
			map[string]any{"dimensions": dimensions},
			[]string{
				"只有两个窗口都保留的分段才计算变化；单窗口缺失不按 0 计算。",
				"更新窗口重叠只是时序上下文；复盘不建立更新与流量变化之间的因果。",
				"分段变化是观测值，需要结合站点变更、季节性等混杂因素解读。",
			},
			[]string{"daily_anomaly", "update_overlap", "segment_page", "segment_query", "segment_device", "segment_country", "insights"},
			warnings),
		Update:      correlation,
		Anomalies:   analysis.Anomalies,
		Insights:    insights,
		Segments:    segments,
		Confounders: confounders,
		Summary:     summary,
		Actions:     actions,
		Steps: []map[string]any{
			{"tool": "gsc_traffic_anomaly", "status": "completed", "summary": "已检测日值异常并核对更新重叠。"},
			{"tool": "segment_impact", "status": func() string {
				if segmentUnavailable {
					return "skipped"
				}
				return "completed"
			}(), "summary": "已按页面、查询、设备、国家比较匹配保留分段。"},
		},
	}
	return diagResult(status, report, warnings)
}

// init 注册诊断类报告处理器。
func init() {
	AddRegistrar(func(runner *Runner, deps DataDeps) {
		runner.Register("traffic-anomaly", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runTrafficAnomaly(ctx, scope, raw, deps)
		})
		runner.Register("segment-impact", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runSegmentImpact(ctx, scope, raw, deps)
		})
		runner.Register("search-performance-overview", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runSearchPerformanceOverview(ctx, scope, raw, deps)
		})
		runner.Register("refresh-priorities", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runRefreshPriorities(ctx, scope, raw, deps)
		})
		runner.Register("update-correlation", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runUpdateCorrelation(ctx, scope, raw, deps)
		})
		runner.Register("update-postmortem", func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
			return runUpdatePostmortem(ctx, scope, raw, deps)
		})
	})
}
