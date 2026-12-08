package native

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"mygo-seo/internal/contracts"
)

// GeoRecord 是一条 GEO 问答监测记录。
type GeoRecord struct {
	Week        string   `json:"week,omitempty"`
	Date        string   `json:"date,omitempty"`
	Question    string   `json:"question"`
	Mentioned   bool     `json:"mentioned,omitempty"`
	Cited       bool     `json:"cited,omitempty"`
	Competitors []string `json:"competitors,omitempty"`
	Source      string   `json:"source,omitempty"`
	// Classified 显式标注该行是否已完成「提及/引用」归一化。
	// 为 nil 时按兼容口径推断：无 Source 的手工录入或旧 JSON 输入视为已分类，
	// 携带 Source 却没有任何解析结论的原始响应视为未分类。
	Classified *bool `json:"classified,omitempty"`
}

// isClassified 判断该记录是否可参与提及/引用比例统计。
func (r GeoRecord) isClassified() bool {
	if r.Classified != nil {
		return *r.Classified
	}
	return strings.TrimSpace(r.Source) == ""
}

// boolPtr 返回布尔值指针，供 Classified 这种「三态」字段使用。
func boolPtr(value bool) *bool {
	return &value
}

func init() {
	AddFactory(func(deps Deps) []Workflow {
		return []Workflow{{
			Skill: "geo",
			Steps: []string{"research.ai_answers", "research.mentions", "skill.geo"},
			Run: func(ctx context.Context, in Input) (contracts.Result, error) {
				return runGeo(ctx, deps, in)
			},
		}}
	})
}

// runGeo 汇总 GEO 问答监测：提及率、引用率、竞品占位与跨周趋势。
// 没有 records 时可用研究提供方采集问答，但缺少可解析结果时显式降级。
func runGeo(ctx context.Context, deps Deps, in Input) (contracts.Result, error) {
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	site, err := params.RequiredString("site")
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	var records []GeoRecord
	if raw, ok := params["records"]; ok && len(raw) > 0 {
		if err := json.Unmarshal(raw, &records); err != nil {
			return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "records 必须是监测记录数组: " + err.Error()}
		}
	}
	warnings := []string{}
	if len(records) == 0 {
		questions, _ := stringList(params, "questions")
		if len(questions) == 0 {
			if question, _ := params.String("question"); question != "" {
				questions = []string{question}
			}
		}
		if len(questions) == 0 || deps.Research == nil {
			return Missing("GEO 监测记录或研究提供方")
		}
		aliases, _ := stringList(params, "brand")
		if len(aliases) == 0 {
			// 兼容 brandAliases 写法；两处都缺省时只按主域判定提及。
			aliases, _ = stringList(params, "brandAliases")
		}
		for _, question := range questions {
			outcome, researchErr := wfResearch(ctx, deps, in, "ai_answers", question)
			if researchErr != nil {
				return contracts.Result{}, researchErr
			}
			record, parsed := normalizeAIAnswersRecord(site, aliases, question, deps.NowOr().Format("2006-01-02"), outcome.Data)
			if !parsed {
				warnings = append(warnings, fmt.Sprintf(
					"问答 %q 的 ai_answers 响应无法识别为引用行列表，已标记为未分类并保留原始响应", question))
			} else if rows, enumerable := parseAIAnswerRows(outcome.Data); enumerable && len(rows) == 0 && outcome.Status != contracts.StatusComplete {
				// 提供方结果未就绪时，空行列表不等于「明确未提及」，显式降级为未分类而不是静默计入负面口径。
				record.Classified = boolPtr(false)
				warnings = append(warnings, fmt.Sprintf(
					"问答 %q 的研究结果未就绪（%s），已标记为未分类", question, outcome.Status))
			}
			warnings = append(warnings, outcome.Warnings...)
			records = append(records, record)
		}
	}
	summary := summarizeGeo(site, records)
	status := contracts.StatusComplete
	if len(records) == 0 {
		status = contracts.StatusEmpty
	} else if summary.Unclassified > 0 {
		status = contracts.StatusPartial
		warnings = append(warnings, "存在未归一化的问答记录，比例仅覆盖可解析行")
	}
	return JSON(status, summary, warnings)
}

// GeoSummary 是 GEO 汇总结果。
type GeoSummary struct {
	Site         string             `json:"site"`
	Weeks        []GeoWeek          `json:"weeks"`
	Totals       GeoRates           `json:"totals"`
	Trend        *GeoTrend          `json:"trend,omitempty"`
	Competitors  []GeoSitePlacement `json:"competitors,omitempty"`
	Unclassified int                `json:"unclassified"`
	Caveats      []string           `json:"caveats"`
}

// GeoWeek 是单周汇总。
// Questions 是该周全部监测行数，Classified 是可参与比例计算的已分类行数。
type GeoWeek struct {
	Week         string  `json:"week"`
	Questions    int     `json:"questions"`
	Classified   int     `json:"classified"`
	Mentions     int     `json:"mentions"`
	Citations    int     `json:"citations"`
	MentionRate  float64 `json:"mentionRate"`
	CitationRate float64 `json:"citationRate"`
}

// GeoRates 是总体比例；分母为已分类行数，未分类行单独计入 Unclassified。
type GeoRates struct {
	Questions    int     `json:"questions"`
	Classified   int     `json:"classified"`
	Mentions     int     `json:"mentions"`
	Citations    int     `json:"citations"`
	MentionRate  float64 `json:"mentionRate"`
	CitationRate float64 `json:"citationRate"`
}

// GeoTrend 是最近两周对比。
type GeoTrend struct {
	FromWeek      string  `json:"fromWeek"`
	ToWeek        string  `json:"toWeek"`
	MentionDelta  float64 `json:"mentionDelta"`
	CitationDelta float64 `json:"citationDelta"`
}

// GeoSitePlacement 是竞品占位次数。
type GeoSitePlacement struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func summarizeGeo(site string, records []GeoRecord) GeoSummary {
	summary := GeoSummary{Site: site, Caveats: []string{
		"提及/引用来自监测记录；未记录或未解析的行不计为负面结果。",
		"竞品占位是出现次数，不是市场份额。",
	}}
	byWeek := make(map[string]*GeoWeek)
	competitors := make(map[string]int)
	for _, record := range records {
		week := record.Week
		if week == "" {
			week = weekOf(record.Date)
		}
		if week == "" {
			week = "unknown"
		}
		bucket := byWeek[week]
		if bucket == nil {
			bucket = &GeoWeek{Week: week}
			byWeek[week] = bucket
		}
		bucket.Questions++
		summary.Totals.Questions++
		for _, competitor := range record.Competitors {
			Name := strings.TrimSpace(competitor)
			if Name != "" {
				competitors[Name]++
			}
		}
		// 未分类行（解析失败/结果未就绪）不进入提及与引用口径，避免被当成负面结论。
		if !record.isClassified() {
			summary.Unclassified++
			continue
		}
		bucket.Classified++
		summary.Totals.Classified++
		if record.Mentioned {
			bucket.Mentions++
			summary.Totals.Mentions++
		}
		if record.Cited {
			bucket.Citations++
			summary.Totals.Citations++
		}
	}
	weeks := make([]string, 0, len(byWeek))
	for week := range byWeek {
		weeks = append(weeks, week)
	}
	sort.Strings(weeks)
	for _, week := range weeks {
		bucket := byWeek[week]
		bucket.MentionRate = rate(bucket.Mentions, bucket.Classified)
		bucket.CitationRate = rate(bucket.Citations, bucket.Classified)
		summary.Weeks = append(summary.Weeks, *bucket)
	}
	summary.Totals.MentionRate = rate(summary.Totals.Mentions, summary.Totals.Classified)
	summary.Totals.CitationRate = rate(summary.Totals.Citations, summary.Totals.Classified)
	if len(summary.Weeks) >= 2 {
		from := summary.Weeks[len(summary.Weeks)-2]
		to := summary.Weeks[len(summary.Weeks)-1]
		summary.Trend = &GeoTrend{
			FromWeek: from.Week, ToWeek: to.Week,
			MentionDelta:  to.MentionRate - from.MentionRate,
			CitationDelta: to.CitationRate - from.CitationRate,
		}
	}
	names := make([]string, 0, len(competitors))
	for name := range competitors {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if competitors[names[i]] != competitors[names[j]] {
			return competitors[names[i]] > competitors[names[j]]
		}
		return names[i] < names[j]
	})
	for _, name := range names {
		summary.Competitors = append(summary.Competitors, GeoSitePlacement{Name: name, Count: competitors[name]})
	}
	if summary.Unclassified > 0 {
		summary.Caveats = append(summary.Caveats,
			fmt.Sprintf("%d 条记录未完成归一化；提及/引用比例的分母只覆盖 %d 条已分类记录（共 %d 条监测行）",
				summary.Unclassified, summary.Totals.Classified, summary.Totals.Questions))
	}
	return summary
}

// normalizeAIAnswersRecord 把 research.ai_answers 的原始响应归一化为一条监测记录。
// 第二个返回值表示是否识别出可解析的引用行列表；为 false 时记录被显式标记为未分类，
// 且保留原始响应以便追溯，绝不会把解析失败伪装成「未提及」。
func normalizeAIAnswersRecord(site string, brandAliases []string, question, date string, raw json.RawMessage) (GeoRecord, bool) {
	record := GeoRecord{
		Date:       date,
		Question:   question,
		Source:     string(raw),
		Classified: boolPtr(false),
	}
	rows, parsed := parseAIAnswerRows(raw)
	if !parsed {
		return record, false
	}
	root := normalizeSiteRoot(site)
	competitors := make(map[string]struct{})
	haystack := make([]string, 0, len(rows)*2)
	cited := false
	for _, row := range rows {
		urlHost := hostOf(aiAnswerField(row, "url"))
		domainHost := hostOf(aiAnswerField(row, "domain"))
		if domainHost == "" {
			domainHost = urlHost
		}
		if siteHostMatches(urlHost, root) || siteHostMatches(domainHost, root) {
			cited = true
		} else if domainHost != "" {
			competitors[domainHost] = struct{}{}
		}
		haystack = append(haystack, aiAnswerField(row, "title"), aiAnswerField(row, "markdown"))
	}
	names := make([]string, 0, len(competitors))
	for name := range competitors {
		names = append(names, name)
	}
	sort.Strings(names)

	record.Cited = cited
	record.Competitors = names
	record.Mentioned = cited || textMentionsBrand(strings.Join(haystack, "\n"), root, brandAliases)
	record.Classified = boolPtr(true)
	return record, true
}

// parseAIAnswerRows 兼容 {rows:[...]}、{"data":{"rows":[...]}} 与直接数组 [...] 三种包络。
// rows 为 null 或空数组时返回空行集（可解析），只有结构无法识别才返回 false。
func parseAIAnswerRows(raw json.RawMessage) ([]map[string]any, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, false
	}
	switch trimmed[0] {
	case '[':
		var rows []map[string]any
		if err := json.Unmarshal(trimmed, &rows); err != nil {
			return nil, false
		}
		return rows, true
	case '{':
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &envelope); err != nil {
			return nil, false
		}
		if rowsRaw, exists := envelope["rows"]; exists {
			var rows []map[string]any
			if err := json.Unmarshal(rowsRaw, &rows); err != nil {
				return nil, false
			}
			return rows, true
		}
		if dataRaw, exists := envelope["data"]; exists {
			if rows, ok := parseAIAnswerRows(dataRaw); ok {
				return rows, true
			}
		}
		return nil, false
	default:
		return nil, false
	}
}

// aiAnswerField 以容错方式读取引用行字段；非字符串值一律视为空。
func aiAnswerField(row map[string]any, key string) string {
	value, _ := row[key].(string)
	return strings.TrimSpace(value)
}

// normalizeSiteRoot 把 sc-domain:example.com 或 https://www.example.com/ 归一化为裸主域。
func normalizeSiteRoot(site string) string {
	value := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(site)), "sc-domain:")
	return strings.TrimPrefix(hostOf(value), "www.")
}

// hostOf 从 URL、裸域名或 host:port 中提取小写 host，忽略路径、端口与用户信息。
func hostOf(value string) string {
	host := strings.ToLower(strings.TrimSpace(value))
	if index := strings.Index(host, "://"); index >= 0 {
		host = host[index+3:]
	} else {
		host = strings.TrimPrefix(host, "//")
	}
	if index := strings.IndexAny(host, "/?#"); index >= 0 {
		host = host[:index]
	}
	if index := strings.LastIndex(host, "@"); index >= 0 {
		host = host[index+1:]
	}
	if index := strings.LastIndex(host, ":"); index >= 0 {
		host = host[:index]
	}
	return strings.Trim(host, ".")
}

// siteHostMatches 判定 host 是否等于主域或为其子域。
func siteHostMatches(host, root string) bool {
	if host == "" || root == "" {
		return false
	}
	return host == root || strings.HasSuffix(host, "."+root)
}

// textMentionsBrand 判断正文/标题是否命中主域或品牌别名（不区分大小写）。
func textMentionsBrand(text, root string, aliases []string) bool {
	haystack := strings.ToLower(text)
	if haystack == "" {
		return false
	}
	for _, token := range append([]string{root}, aliases...) {
		trimmed := strings.ToLower(strings.TrimSpace(token))
		if trimmed != "" && strings.Contains(haystack, trimmed) {
			return true
		}
	}
	return false
}

func rate(part, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(part) / float64(total)
}

func weekOf(date string) string {
	if len(date) >= 10 {
		return date[:10]
	}
	return date
}
