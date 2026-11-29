package reports

import (
	"math"
	"sort"
	"strings"

	"mygo-seo/internal/contracts"
)

// CheckWeights 是 22 项加权检查的唯一真源，逐项合计 132（上游文档误写为 100），
// 由 scoring_test.go 对照 docs/integration/03-audit-geo-mapping.md 的权重行守护一致性。
// 权重阈值是上游作者设定，属启发式配置，不是官方规则或统计结论；
// 计算按可用项权重归一（见 ScoreChecklist），不按 100 缩放。
var CheckWeights = map[string]int{
	"security":          8,
	"social":            5,
	"robots":            4,
	"ai_search_access":  8,
	"broken_links":      10,
	"internal_links":    8,
	"redirects":         3,
	"pagespeed":         13,
	"onpage":            10,
	"readability":       8,
	"entity":            5,
	"link_profile":      7,
	"hreflang":          5,
	"duplicate_content": 5,
	"content_quality":   6,
	"programmatic_seo":  4,
	"schema_validation": 5,
	"image_seo":         3,
	"canonical":         7,
	"sitemap":           3,
	"local_signals":     3,
	"indexnow_probe":    2,
}

// DisplayOnlyChecks 是只展示不加权的检查项。
// llms.txt 被 Google 忽略；citability 是代理指标；hidden_instructions 短语匹配会误伤；
// ai_bot_access 已单独计 finding。GEO 伪精确数字（134–167 词等）同样永不进权重。
var DisplayOnlyChecks = []string{"ai_bot_access", "hidden_instructions", "citability", "llms_txt"}

// SeverityDeduction 是每条已计分 finding 的扣点权重；启发式配置，非官方阈值。
var SeverityDeduction = map[string]float64{
	"critical": 12,
	"high":     12,
	"medium":   5,
	"low":      1,
}

// BlockScoreCap 是存在 critical/high（P1）finding 时的分数上限。
const BlockScoreCap = 60

// TotalCheckWeight 返回权重合计，供契约测试与 UI 展示核对。
func TotalCheckWeight() int {
	total := 0
	for _, weight := range CheckWeights {
		total += weight
	}
	return total
}

// ScoreFindings 按站点级直接扣、页面级按页数归一的规则计算 0–100 分数。
// Scored=false 的 finding 只展示，不参与扣分。有 P1 时封顶 60。
func ScoreFindings(site, pages []contracts.Finding, pageCount int, base float64) float64 {
	deduction := 0.0
	blocked := false
	count := func(findings []contracts.Finding, divide bool) {
		for _, f := range findings {
			if !f.Scored {
				continue
			}
			points, ok := SeverityDeduction[string(f.Severity)]
			if !ok {
				continue
			}
			if f.Severity == contracts.SeverityCritical || f.Severity == contracts.SeverityHigh {
				blocked = true
			}
			if divide && pageCount > 0 {
				points /= float64(pageCount)
			}
			deduction += points
		}
	}
	count(site, false)
	count(pages, true)
	score := math.Max(0, math.Min(100, base-deduction))
	if blocked && score > BlockScoreCap {
		score = BlockScoreCap
	}
	return score
}

// CheckResult 是一个可解释的单项检查结果。
// Available=false 表示该特征不存在（如单语站无 hreflang），权重跳过后按剩余项归一。
type CheckResult struct {
	Category    string
	Available   bool
	Score       float64
	DisplayOnly bool
}

// ScoreChecklist 按权重归一计算分类分数。
// 少于 5 个可测项或无站点（competitive）时输出 "not scored"，不造分数。
func ScoreChecklist(results []CheckResult, competitive bool) (status string, score float64, scored bool) {
	if competitive {
		return "not scored", 0, false
	}
	var totalWeight, weighted float64
	available := 0
	for _, result := range results {
		if !result.Available || result.DisplayOnly {
			continue
		}
		weight, ok := CheckWeights[result.Category]
		if !ok {
			continue
		}
		available++
		totalWeight += float64(weight)
		weighted += float64(weight) * math.Max(0, math.Min(100, result.Score))
	}
	if available < 5 || totalWeight == 0 {
		return "not scored", 0, false
	}
	return contracts.StatusComplete, weighted / totalWeight, true
}

// ExplainScore 输出可解释的计分明细：分类权重、未计分项、覆盖状态与免责声明。
func ExplainScore(results []CheckResult, competitive bool) map[string]any {
	status, score, ok := ScoreChecklist(results, competitive)
	categories := make([]map[string]any, 0, len(results))
	displayOnly := []string{}
	for _, result := range results {
		if result.DisplayOnly {
			displayOnly = append(displayOnly, result.Category)
			continue
		}
		weight, has := CheckWeights[result.Category]
		if !has {
			continue
		}
		categories = append(categories, map[string]any{
			"category":  result.Category,
			"weight":    weight,
			"available": result.Available,
			"score":     result.Score,
		})
	}
	sort.Slice(categories, func(i, j int) bool {
		return categories[i]["category"].(string) < categories[j]["category"].(string)
	})
	return map[string]any{
		"status":       status,
		"score":        score,
		"scored":       ok,
		"categories":   categories,
		"displayOnly":  displayOnly,
		"notScored":    !ok,
		"disclaimer":   "22 项权重为启发式配置、非官方指标，逐项合计 132 并按可用项归一；站外因素不在范围内；分数不等于排名承诺",
		"excludeNotes": "llms.txt 被 Google 忽略，永不进权重；GEO 伪精确数字仅作内容建议",
	}
}

// RobotsScore 是 robots 子公式：80 + 20×有 sitemap − 每个被屏蔽搜索引擎 20 分。
func RobotsScore(hasSitemap bool, blockedSearchEngines []string) float64 {
	score := 80
	if hasSitemap {
		score += 20
	}
	score -= 20 * len(blockedSearchEngines)
	return math.Max(0, math.Min(100, float64(score)))
}

// BrokenLinksScore 是坏链子公式：max(0, 100 − (broken+soft404)/total × 300)。
func BrokenLinksScore(broken, soft404, total int) float64 {
	if total <= 0 {
		return 0
	}
	return math.Max(0, 100-float64(broken+soft404)/float64(total)*300)
}

// HreflangScore 是 hreflang 子公式：100 − critical×30 − high×15 − medium×5。
func HreflangScore(critical, high, medium int) float64 {
	return math.Max(0, float64(100-30*critical-15*high-5*medium))
}

// NotScoredText 返回人类可读的未计分文案，供 UI 与 CLI 共用。
func NotScoredText() string {
	return strings.Join([]string{"not scored", "可测项不足或竞品站仅作外部观察，不输出 /100 分数"}, " — ")
}
