package researchdata

import (
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/research"
)

func TestKeywordCompetitorsAggregatesAndExcludesTarget(t *testing.T) {
	rows := NormalizeRows(research.ActionSerp, []map[string]any{
		{"keyword": "kw a", "position": 2, "url": "https://a.test/1", "domain": "a.test"},
		{"keyword": "kw b", "position": 5, "url": "https://a.test/2", "domain": "a.test"},
		{"keyword": "kw a", "position": 7, "url": "https://b.test/1", "domain": "b.test"},
		{"keyword": "kw a", "position": 1, "url": "https://example.com/x", "domain": "example.com"},
		{"keyword": "kw a", "position": 2, "url": "https://www.example.com/y", "domain": "www.example.com"},
		{"keyword": "kw c", "position": 0, "url": "https://ignored.test/x", "domain": "ignored.test"},
	})
	competitors := KeywordCompetitors(rows, "example.com")
	if len(competitors) != 2 {
		t.Fatalf("竞品数 = %d: %+v", len(competitors), competitors)
	}
	if competitors[0].Domain != "a.test" || competitors[0].KeywordCount != 2 || competitors[0].BestPosition != 2 {
		t.Fatalf("竞品排序/聚合错误：%+v", competitors[0])
	}
	if competitors[0].AvgPosition != 3.5 || competitors[0].Appearances != 2 {
		t.Fatalf("平均位置错误：%+v", competitors[0])
	}
	if !strings.Contains(competitors[0].Keywords, "kw a") || !strings.Contains(competitors[0].URL, "a.test") {
		t.Fatalf("样例字段错误：%+v", competitors[0])
	}
	if competitors[1].Domain != "b.test" || competitors[1].KeywordCount != 1 {
		t.Fatalf("第二竞品错误：%+v", competitors[1])
	}
}

func TestKeywordCompetitorsMarkdown(t *testing.T) {
	rows := NormalizeRows(research.ActionSerp, []map[string]any{
		{"keyword": "kw", "position": 2, "url": "https://a.test/1", "domain": "a.test"},
	})
	text := KeywordCompetitorsMarkdown(rows, "example.com")
	if !strings.Contains(text, "竞品站点") || !strings.Contains(text, "a.test") {
		t.Fatalf("竞品摘要缺失：%s", text)
	}
	if KeywordCompetitorsMarkdown(rows, "a.test") != "" {
		t.Fatal("只有被排除的站点时不应生成摘要")
	}
}

func TestPrepareExternalCompetitorTargets(t *testing.T) {
	gsc := Scope{WorkspaceID: 1, SiteKey: "sc-domain:example.com"}
	project := Scope{WorkspaceID: 1, SiteKey: "research:example.com"}
	for _, scope := range []Scope{gsc, project} {
		req, _, _, err := Prepare(scope, Input{
			Action: research.ActionRankedKeywords, Target: "competitor.test", AllowExternal: true,
		})
		if err != nil || req.Target != "competitor.test" {
			t.Fatalf("显式竞品目标被拒绝：%+v %v", req, err)
		}
		if _, _, _, err := Prepare(scope, Input{Action: research.ActionRankedKeywords, Target: "competitor.test"}); err == nil {
			t.Fatal("未显式允许时接受了外部竞品")
		}
		if _, _, _, err := Prepare(scope, Input{Action: research.ActionIndexCheck, Target: "https://competitor.test/a", Keywords: []string{"x"}, AllowExternal: true}); err == nil {
			t.Fatal("非白名单动作接受了外部目标")
		}
	}
	if _, _, _, err := Prepare(project, Input{Action: research.ActionBacklinks, Target: "localhost", AllowExternal: true}); err == nil {
		t.Fatal("localhost 竞品目标被接受")
	}
}

func TestPrepareResearchProjectTargets(t *testing.T) {
	scope := Scope{WorkspaceID: 1, SiteKey: "research:example.com"}
	req, _, _, err := Prepare(scope, Input{Action: research.ActionCompetitors})
	if err != nil || req.Target != "example.com" {
		t.Fatalf("研究项目默认目标错误：%+v %v", req, err)
	}
	if _, _, _, err := Prepare(scope, Input{Action: research.ActionIndexCheck, Target: "https://blog.example.com/a", Keywords: []string{"phrase"}}); err != nil {
		t.Fatalf("项目子域页面被拒绝：%v", err)
	}
	if _, _, _, err := Prepare(scope, Input{Action: research.ActionRankedKeywords, Target: "other.test"}); err == nil {
		t.Fatal("项目接受了非项目域名")
	}
}

func TestMarkdownIncludesCompetitorSummaryForView(t *testing.T) {
	run := Run{ID: "run-comp", Action: research.ActionSerp, View: "keyword_competitors", Target: "a.test", TargetDomain: "a.test", Status: StatusSucceeded, StartedAt: time.Now().UTC(), RowsCount: 2}
	rows := NormalizeRows(research.ActionSerp, []map[string]any{
		{"keyword": "kw", "position": 2, "url": "https://one.test/a", "domain": "one.test"},
		{"keyword": "kw", "position": 4, "url": "https://a.test/a", "domain": "a.test"},
	})
	text := Markdown(run, rows)
	if !strings.Contains(text, "竞品站点") || !strings.Contains(text, "| one.test | 1 | 2 | 2.0 |") || strings.Contains(text, "| a.test | 1 |") {
		t.Fatalf("竞品归档摘要错误：%s", text)
	}
}
