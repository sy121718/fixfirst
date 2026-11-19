package native

import (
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
		for _, question := range questions {
			outcome, researchErr := wfResearch(ctx, deps, in, "ai_answers", question)
			if researchErr != nil {
				return contracts.Result{}, researchErr
			}
			records = append(records, GeoRecord{
				Date:     deps.NowOr().Format("2006-01-02"),
				Question: question,
				Source:   string(outcome.Data),
			})
			warnings = append(warnings, "研究行尚未归一化为提及/引用布尔值；需按提供方 schema 解析")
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
type GeoWeek struct {
	Week         string  `json:"week"`
	Questions    int     `json:"questions"`
	Mentions     int     `json:"mentions"`
	Citations    int     `json:"citations"`
	MentionRate  float64 `json:"mentionRate"`
	CitationRate float64 `json:"citationRate"`
}

// GeoRates 是总体比例。
type GeoRates struct {
	Questions    int     `json:"questions"`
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
		if record.Mentioned {
			bucket.Mentions++
			summary.Totals.Mentions++
		} else {
			summary.Unclassified++
		}
		if record.Cited {
			bucket.Citations++
			summary.Totals.Citations++
		}
		for _, competitor := range record.Competitors {
			Name := strings.TrimSpace(competitor)
			if Name != "" {
				competitors[Name]++
			}
		}
	}
	weeks := make([]string, 0, len(byWeek))
	for week := range byWeek {
		weeks = append(weeks, week)
	}
	sort.Strings(weeks)
	for _, week := range weeks {
		bucket := byWeek[week]
		bucket.MentionRate = rate(bucket.Mentions, bucket.Questions)
		bucket.CitationRate = rate(bucket.Citations, bucket.Questions)
		summary.Weeks = append(summary.Weeks, *bucket)
	}
	summary.Totals.MentionRate = rate(summary.Totals.Mentions, summary.Totals.Questions)
	summary.Totals.CitationRate = rate(summary.Totals.Citations, summary.Totals.Questions)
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
			fmt.Sprintf("%d 条记录未标记是否提及；汇总比例只覆盖已标记记录的可解析口径", summary.Unclassified))
	}
	return summary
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
