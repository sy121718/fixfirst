package reports

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
)

func TestCheckWeightsMatchDocument(t *testing.T) {
	// 文档权重行的逐字副本（docs/integration/03-audit-geo-mapping.md §3.1）。
	// 该文档是阶段 5 的分析输入、未纳入版本库；测试用内置副本守住代码/文档一致性，
	// 若工作区存在该文件则同时核对真实文本。
	const docWeights = "合计 100：`security 8、social 5、robots 4、ai_search_access 8、broken_links 10、internal_links 8、redirects 3、pagespeed 13、onpage 10、readability 8、entity 5、link_profile 7、hreflang 5、duplicate_content 5、content_quality 6、programmatic_seo 4、schema_validation 5、image_seo 3、canonical 7、sitemap 3、local_signals 3、indexnow_probe 2`。"
	line := docWeights
	root := filepath.Clean(filepath.Join("..", ".."))
	raw, err := os.ReadFile(filepath.Join(root, "docs", "integration", "03-audit-geo-mapping.md"))
	if err == nil {
		found := ""
		for _, candidate := range strings.Split(string(raw), "\n") {
			if strings.Contains(candidate, "security 8、social 5") && strings.Contains(candidate, "indexnow_probe 2") {
				found = candidate
				break
			}
		}
		if found == "" {
			t.Fatal("文档中未找到 22 项权重行")
		}
		if found != docWeights {
			t.Fatalf("文档权重行与测试内置副本不一致:\n文档: %s\n副本: %s", found, docWeights)
		}
	}
	re := regexp.MustCompile(`^([a-z_]+) ([0-9]+)$`)
	start := strings.IndexByte(line, '`')
	end := strings.LastIndexByte(line, '`')
	if start < 0 || end <= start {
		t.Fatal("权重行缺少反引号包裹的清单")
	}
	var fromDoc int
	for _, entry := range strings.Split(line[start+1:end], "、") {
		match := re.FindStringSubmatch(strings.TrimSpace(entry))
		if match == nil {
			t.Fatalf("权重清单项格式不符: %q", entry)
		}
		weight, err := strconv.Atoi(match[2])
		if err != nil {
			t.Fatal(err)
		}
		want, ok := CheckWeights[match[1]]
		if !ok {
			t.Fatalf("文档有权重项 %s，代码缺失", match[1])
		}
		if want != weight {
			t.Fatalf("权重 %s: 文档 %d，代码 %d", match[1], weight, want)
		}
		fromDoc += weight
	}
	if len(CheckWeights) != 22 {
		t.Fatalf("权重项数 = %d，期望 22", len(CheckWeights))
	}
	// 上游文档写"合计 100"，但逐项实际为 132（上游 generate_report.py 亦如此）；
	// 代码注释已按真实值 132 修正，并由 TestCheckWeightsCommentMatchesTotal 守护。
	// 本实现保留原始常量并按可用项归一，不按 100 缩放。
	if fromDoc != 132 {
		t.Fatalf("文档权重合计 = %d，期望与上游一致的 132", fromDoc)
	}
	if total := TotalCheckWeight(); total != 132 {
		t.Fatalf("代码权重合计 = %d，期望 132", total)
	}
}

// TestCheckWeightsCommentMatchesTotal 守护 scoring.go 注释里的"合计 N"与常量逐项和一致，
// 防止注释再次漂移回上游文档写错的 100。
func TestCheckWeightsCommentMatchesTotal(t *testing.T) {
	raw, err := os.ReadFile("scoring.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`CheckWeights[^\n]*合计\s*(\d+)`)
	match := re.FindStringSubmatch(string(raw))
	if match == nil {
		t.Fatal("CheckWeights 注释未标注合计数字")
	}
	want := strconv.Itoa(TotalCheckWeight())
	if match[1] != want {
		t.Fatalf("CheckWeights 注释合计 %s，与常量逐项和 %s 不一致", match[1], want)
	}
}

func TestSeverityDeductionWeights(t *testing.T) {
	if SeverityDeduction[string(contracts.SeverityCritical)] != 12 ||
		SeverityDeduction["high"] != 12 ||
		SeverityDeduction["medium"] != 5 ||
		SeverityDeduction["low"] != 1 {
		t.Fatalf("扣点权重不符: %+v", SeverityDeduction)
	}
	if BlockScoreCap != 60 {
		t.Fatalf("P1 封顶 = %d，期望 60", BlockScoreCap)
	}
}

func TestScoreSeparatesSiteAndPageFindings(t *testing.T) {
	site := []contracts.Finding{{Severity: contracts.SeverityHigh, Scored: true}}
	pages := []contracts.Finding{{Severity: contracts.SeverityMedium, Scored: true}}
	// base=0 且站点级高严重度触发 P1 封顶；用 base=100 才能观察归一后的扣分。
	got := ScoreFindings(site, pages, 10, 100)
	if math.Abs(got-BlockScoreCap) > 1e-9 {
		t.Fatalf("分数 = %v，期望封顶 %d", got, BlockScoreCap)
	}
	// 移除 P1 后：站点级扣 5，页面级 10 页归一后只扣 0.5。
	site[0].Severity = contracts.SeverityMedium
	got = ScoreFindings(site, pages, 10, 100)
	if math.Abs(got-94.5) > 1e-9 {
		t.Fatalf("分数 = %v，期望 94.5", got)
	}
	// 同一条页面级 finding 在 1 页站点上扣满。
	got = ScoreFindings(nil, pages, 1, 100)
	if math.Abs(got-95) > 1e-9 {
		t.Fatalf("单页分数 = %v，期望 95", got)
	}
}

func TestScoreDisplayOnlyFindingsDoNotDeduct(t *testing.T) {
	site := []contracts.Finding{
		{Severity: contracts.SeverityCritical, Scored: false, Category: "llms_txt"},
		{Severity: contracts.SeverityMedium, Scored: true, Category: "robots"},
	}
	if got := ScoreFindings(site, nil, 10, 100); got != 95 {
		t.Fatalf("展示项参与扣分: %v", got)
	}
	// 边界：llms.txt / citability / hidden_instructions / ai_bot_access 永远只展示。
	for _, name := range DisplayOnlyChecks {
		if _, ok := CheckWeights[name]; ok {
			t.Fatalf("%s 是展示项，不得进入权重表", name)
		}
	}
}

func TestScoreCapsWhenCriticalFinding(t *testing.T) {
	site := []contracts.Finding{{Severity: contracts.SeverityCritical, Scored: true}}
	if got := ScoreFindings(site, nil, 10, 100); got != BlockScoreCap {
		t.Fatalf("有 P1 时分数 = %v，期望封顶 %d", got, BlockScoreCap)
	}
	if got := ScoreFindings(nil, site, 10, 100); got != BlockScoreCap {
		t.Fatalf("页面级 P1 也应封顶，实际 %v", got)
	}
}

func TestScoreNotScoredWhenTooFewChecks(t *testing.T) {
	status, _, ok := ScoreChecklist([]CheckResult{
		{Category: "robots", Available: true, Score: 100},
		{Category: "canonical", Available: true, Score: 100},
	}, false)
	if ok || status != "not scored" {
		t.Fatalf("少于 5 个可测项应输出 not scored，得到 %q/%v", status, ok)
	}
	status, value, ok := ScoreChecklist([]CheckResult{
		{Category: "robots", Available: true, Score: 80},
		{Category: "canonical", Available: true, Score: 60},
		{Category: "onpage", Available: true, Score: 100},
		{Category: "sitemap", Available: true, Score: 40},
		{Category: "schema_validation", Available: true, Score: 20},
	}, false)
	want := float64(4*80+7*60+10*100+3*40+5*20) / (4 + 7 + 10 + 3 + 5)
	if !ok || status != "complete" || math.Abs(value-want) > 1e-9 {
		t.Fatalf("加权归一计算失败: %q/%v/%v，期望 %v", status, value, ok, want)
	}
}

func TestScoreChecklistSkipsAbsentFeaturesAndNormalizes(t *testing.T) {
	results := []CheckResult{
		{Category: "robots", Available: true, Score: 100},
		{Category: "canonical", Available: true, Score: 50},
		{Category: "hreflang", Available: false, Score: 0},
		{Category: "programmatic_seo", Available: false, Score: 0},
		{Category: "onpage", Available: true, Score: 100},
		{Category: "sitemap", Available: true, Score: 100},
		{Category: "schema_validation", Available: true, Score: 100},
	}
	// 权重：robots 4 + canonical 7 + onpage 10 + sitemap 3 + schema 5 = 29；
	// 加权分 = (4*100 + 7*50 + 10*100 + 3*100 + 5*100)/29。
	status, value, ok := ScoreChecklist(results, false)
	want := float64(4*100+7*50+10*100+3*100+5*100) / 29
	if !ok || status != "complete" || math.Abs(value-want) > 1e-9 {
		t.Fatalf("跳过项归一失败: %q/%v/%v，期望 %v", status, value, ok, want)
	}
}

func TestScoreChecklistCompetitiveModeNeverScores(t *testing.T) {
	results := []CheckResult{}
	for _, name := range []string{"robots", "canonical", "onpage", "sitemap", "schema_validation"} {
		results = append(results, CheckResult{Category: name, Available: true, Score: 100})
	}
	status, value, ok := ScoreChecklist(results, true)
	if ok || status != "not scored" || value != 0 {
		t.Fatalf("竞品模式禁止 /100 分数: %q/%v/%v", status, value, ok)
	}
}

func TestScoreRobotsSubformula(t *testing.T) {
	if got := RobotsScore(true, nil); got != 100 {
		t.Fatalf("有 sitemap 且未屏蔽搜索引擎 = %v，期望 100", got)
	}
	if got := RobotsScore(false, nil); got != 80 {
		t.Fatalf("无 sitemap = %v，期望 80", got)
	}
	if got := RobotsScore(true, []string{"Googlebot", "Bingbot", "YandexBot"}); got != 40 {
		t.Fatalf("屏蔽 3 个搜索引擎 = %v，期望 40", got)
	}
	if got := RobotsScore(false, []string{"Googlebot"}); got != 60 {
		t.Fatalf("无 sitemap 且屏蔽 1 个 = %v，期望 60", got)
	}
}

func TestScoreBrokenLinksSubformula(t *testing.T) {
	if got := BrokenLinksScore(0, 0, 10); got != 100 {
		t.Fatalf("无坏链 = %v，期望 100", got)
	}
	if got := BrokenLinksScore(2, 1, 10); got != 10 {
		t.Fatalf("3/10 坏链 = %v，期望 10", got)
	}
	if got := BrokenLinksScore(9, 1, 10); got != 0 {
		t.Fatalf("全部坏链 = %v，期望 0", got)
	}
	if got := BrokenLinksScore(1, 0, 0); got != 0 {
		t.Fatalf("总页数为 0 = %v，期望 0", got)
	}
}

func TestScoreHreflangSubformula(t *testing.T) {
	if got := HreflangScore(1, 0, 0); got != 70 {
		t.Fatalf("1 critical = %v，期望 70", got)
	}
	if got := HreflangScore(0, 1, 1); got != 80 {
		t.Fatalf("1 high + 1 medium = %v，期望 80", got)
	}
	if got := HreflangScore(3, 3, 3); got != 0 {
		t.Fatalf("大量问题 = %v，期望 0", got)
	}
}

func TestScoreExplainabilityIncludesCategories(t *testing.T) {
	output := ExplainScore([]CheckResult{
		{Category: "robots", Available: true, Score: 80},
		{Category: "llms_txt", Available: true, Score: 0, DisplayOnly: true},
	}, true)
	for _, key := range []string{"categories", "notScored", "displayOnly", "disclaimer"} {
		if _, ok := output[key]; !ok {
			t.Fatalf("可解释输出缺少 %s: %+v", key, output)
		}
	}
	// 报告输出必须明确标注权重是启发式、非官方指标，避免被当作排名承诺。
	disclaimer, _ := output["disclaimer"].(string)
	for _, fact := range []string{"启发式", "非官方", "132"} {
		if !strings.Contains(disclaimer, fact) {
			t.Fatalf("disclaimer 缺少关键事实 %q: %s", fact, disclaimer)
		}
	}
}

// 边界：GEO 伪精确数字只可作为内容建议，不得进入权重表或评分。
func TestGeoPseudoPreciseNumbersNeverEnterWeights(t *testing.T) {
	for _, name := range []string{"citability", "llms_txt", "hidden_instructions", "ai_bot_access", "geo_score"} {
		if _, ok := CheckWeights[name]; ok {
			t.Fatalf("启发式 GEO 项 %s 不得进入评分权重", name)
		}
	}
}
