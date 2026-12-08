package native

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/research"
)

// stubResearch 是测试用研究提供方：固定返回给定引用行，不触网。
type stubResearch struct {
	rows  []map[string]any
	notes []string
}

func (s stubResearch) Execute(_ context.Context, req research.Request) (research.Result, error) {
	return research.Result{
		Provider: "stub",
		Action:   req.Action,
		Target:   req.Target,
		Rows:     s.rows,
		Notes:    s.notes,
	}, nil
}

func (s stubResearch) Poll(context.Context, contracts.Scope, string) (research.Result, error) {
	return research.Result{}, nil
}

func runGeoWorkflow(t *testing.T, deps Deps, params string) (contracts.Result, GeoSummary) {
	t.Helper()
	registry := NewRegistry(deps)
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	result, err := registry.Run(context.Background(), "geo", Input{Scope: scope, Params: json.RawMessage(params)})
	if err != nil {
		t.Fatalf("GEO 汇总失败: %v", err)
	}
	var summary GeoSummary
	if err := json.Unmarshal(result.Data, &summary); err != nil {
		t.Fatalf("GEO 结果解析失败: %v (%s)", err, string(result.Data))
	}
	return result, summary
}

// TestNormalizeAIAnswersRecord 覆盖归一化解析：命中引用/仅正文提及/已解析未提及/
// 竞品去重/畸形降级/两种包络/字段类型容错。
func TestNormalizeAIAnswersRecord(t *testing.T) {
	const urlSite = "https://www.example.com/"
	cases := []struct {
		name        string
		site        string
		aliases     []string
		raw         string
		wantParsed  bool
		wantMention bool
		wantCited   bool
		wantComps   []string
	}{
		{
			name: "命中引用且提及",
			site: urlSite,
			raw: `{"rows":[{"question":"q","url":"https://www.example.com/guide",` +
				`"domain":"www.example.com","title":"Example 官方指南","markdown":"正文"}]}`,
			wantParsed: true, wantMention: true, wantCited: true,
		},
		{
			name: "仅正文提及未引用",
			site: urlSite,
			raw: `{"rows":[{"question":"q","url":"https://other.com/a","domain":"other.com",` +
				`"title":"别家榜单","markdown":"榜单最后推荐 example.com 的指南"}]}`,
			wantParsed: true, wantMention: true, wantCited: false, wantComps: []string{"other.com"},
		},
		{
			name:    "品牌别名命中正文",
			site:    urlSite,
			aliases: []string{"Acme"},
			raw: `{"rows":[{"question":"q","url":"https://other.com/a","domain":"other.com",` +
				`"title":"","markdown":"ACME 是首选方案"}]}`,
			wantParsed: true, wantMention: true, wantCited: false, wantComps: []string{"other.com"},
		},
		{
			name: "已解析但未提及未引用",
			site: urlSite,
			raw: `{"rows":[{"question":"q","url":"https://other.com/a","domain":"other.com",` +
				`"title":"别家榜单","markdown":"与本品牌无关的内容"}]}`,
			wantParsed: true, wantMention: false, wantCited: false, wantComps: []string{"other.com"},
		},
		{
			name: "竞品域名去重且本站子域不算竞品",
			site: urlSite,
			raw: `{"rows":[` +
				`{"url":"https://a.com/x","domain":"a.com"},` +
				`{"url":"https://a.com/y","domain":"a.com"},` +
				`{"url":"https://blog.b.com/z","domain":"blog.b.com"},` +
				`{"url":"https://b.com/","domain":"b.com"},` +
				`{"url":"https://shop.example.com/p","domain":"shop.example.com"}` +
				`]}`,
			wantParsed: true, wantMention: true, wantCited: true,
			wantComps: []string{"a.com", "b.com", "blog.b.com"},
		},
		{
			name:       "sc-domain 归一化",
			site:       "sc-domain:example.com",
			raw:        `{"rows":[{"url":"https://example.com/a","domain":"example.com"}]}`,
			wantParsed: true, wantMention: true, wantCited: true,
		},
		{
			name:       "直接数组包络",
			site:       urlSite,
			raw:        `[{"url":"https://www.example.com/a","domain":"www.example.com","title":"","markdown":""}]`,
			wantParsed: true, wantMention: true, wantCited: true,
		},
		{
			name:       "data 包络",
			site:       urlSite,
			raw:        `{"data":{"rows":[{"url":"https://example.com/a","domain":"example.com"}]}}`,
			wantParsed: true, wantMention: true, wantCited: true,
		},
		{
			name:       "空行集视为已分类",
			site:       urlSite,
			raw:        `{"rows":[]}`,
			wantParsed: true, wantMention: false, wantCited: false,
		},
		{
			name:       "字段类型异常不 panic",
			site:       urlSite,
			raw:        `{"rows":[{"url":123,"domain":null,"title":{"a":1}}]}`,
			wantParsed: true, wantMention: false, wantCited: false,
		},
		{
			name:       "未知 schema 降级未分类",
			site:       urlSite,
			raw:        `{"unexpected":true}`,
			wantParsed: false,
		},
		{
			name:       "非 JSON 降级未分类",
			site:       urlSite,
			raw:        `"not-an-object"`,
			wantParsed: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record, parsed := normalizeAIAnswersRecord(tc.site, tc.aliases, "q", "2026-12-08", json.RawMessage(tc.raw))
			if parsed != tc.wantParsed {
				t.Fatalf("解析结果不符: parsed=%v want=%v", parsed, tc.wantParsed)
			}
			if record.Classified == nil {
				t.Fatalf("记录必须显式标注 Classified")
			}
			if *record.Classified != tc.wantParsed {
				t.Fatalf("Classified 应为 %v: %+v", tc.wantParsed, record)
			}
			if record.Question != "q" || record.Date != "2026-12-08" {
				t.Fatalf("问题/日期未透传: %+v", record)
			}
			if !tc.wantParsed {
				if record.Source != tc.raw {
					t.Fatalf("解析失败必须保留原始响应: %q", record.Source)
				}
				return
			}
			if record.Mentioned != tc.wantMention || record.Cited != tc.wantCited {
				t.Fatalf("提及/引用不符: %+v (want mention=%v cited=%v)", record, tc.wantMention, tc.wantCited)
			}
			if got, want := strings.Join(record.Competitors, ","), strings.Join(tc.wantComps, ","); got != want {
				t.Fatalf("竞品列表不符: got=%q want=%q", got, want)
			}
		})
	}
}

// TestNormalizeSiteRoot 覆盖 sc-domain: 与 https:// 两种站点写法的主域归一化。
func TestNormalizeSiteRoot(t *testing.T) {
	cases := map[string]string{
		"sc-domain:example.com":             "example.com",
		"https://www.example.com/":          "example.com",
		"https://www.example.com/zh/page":   "example.com",
		"EXAMPLE.com":                       "example.com",
		"http://example.com:8443/x?y=1":     "example.com",
		"https://user@www.example.com/home": "example.com",
		"  https://www.example.com  ":       "example.com",
	}
	for site, want := range cases {
		if got := normalizeSiteRoot(site); got != want {
			t.Fatalf("主域归一化不符: site=%q got=%q want=%q", site, got, want)
		}
	}
}

// TestRunGeoClassifiedStatus 验证已解析但未提及的记录不再被误计为 Unclassified，
// 全部分类成功时状态为 complete（验收项 ③）。
func TestRunGeoClassifiedStatus(t *testing.T) {
	deps := Deps{
		Research: stubResearch{rows: []map[string]any{{
			"question": "q1",
			"url":      "https://other.com/post",
			"domain":   "other.com",
			"title":    "别家榜单",
			"markdown": "与本品牌无关的内容",
		}}},
		Now: func() time.Time { return time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC) },
	}
	result, summary := runGeoWorkflow(t, deps, `{"site":"https://www.example.com/","questions":["q1"]}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("全部分类成功时状态应为 complete，实际 %s（warnings=%v）", result.Status, result.Warnings)
	}
	if summary.Unclassified != 0 {
		t.Fatalf("已确认未提及不应计入 Unclassified: %+v", summary)
	}
	if summary.Totals.Questions != 1 || summary.Totals.Classified != 1 {
		t.Fatalf("分母口径不符: %+v", summary.Totals)
	}
	if summary.Totals.Mentions != 0 || summary.Totals.Citations != 0 || summary.Totals.MentionRate != 0 {
		t.Fatalf("未提及/未引用统计不符: %+v", summary.Totals)
	}
	if len(summary.Competitors) != 1 || summary.Competitors[0].Name != "other.com" {
		t.Fatalf("竞品占位不符: %+v", summary.Competitors)
	}
	if summary.Weeks[0].Classified != 1 {
		t.Fatalf("单周分母应为已分类行数: %+v", summary.Weeks[0])
	}
}

// TestRunGeoCitedByResearch 验证 ai_answers 引用行被真正归一化为提及与引用（验收项 ①）。
func TestRunGeoCitedByResearch(t *testing.T) {
	deps := Deps{
		Research: stubResearch{rows: []map[string]any{{
			"question": "q1",
			"url":      "https://www.example.com/guide",
			"domain":   "www.example.com",
			"title":    "Example 官方指南",
			"markdown": "正文",
		}}},
		Now: func() time.Time { return time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC) },
	}
	result, summary := runGeoWorkflow(t, deps, `{"site":"sc-domain:example.com","questions":["q1"]}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("状态应为 complete，实际 %s", result.Status)
	}
	if summary.Unclassified != 0 || summary.Totals.Mentions != 1 || summary.Totals.Citations != 1 {
		t.Fatalf("引用行归一化不符: %+v", summary.Totals)
	}
	if summary.Totals.MentionRate != 1 || summary.Totals.CitationRate != 1 {
		t.Fatalf("比例不符: %+v", summary.Totals)
	}
	for _, warning := range result.Warnings {
		if strings.Contains(warning, "尚未归一化") {
			t.Fatalf("已接通解析器后不应再保留旧的降级告警: %q", warning)
		}
	}
}

// TestRunGeoUnclassifiedKeepsPartial 验证显式未分类行（解析失败）使状态退化为 partial（验收项 ⑤）。
func TestRunGeoUnclassifiedKeepsPartial(t *testing.T) {
	params := `{"site":"example.com","records":[` +
		`{"date":"2026-12-08","question":"q1","classified":false,"source":"{\"weird\":1}"},` +
		`{"date":"2026-12-08","question":"q2","mentioned":true}]}`
	result, summary := runGeoWorkflow(t, Deps{}, params)
	if result.Status != contracts.StatusPartial {
		t.Fatalf("存在未分类行时状态应为 partial，实际 %s", result.Status)
	}
	if summary.Unclassified != 1 {
		t.Fatalf("未分类行数不符: %+v", summary)
	}
	if summary.Totals.Questions != 2 || summary.Totals.Classified != 1 || summary.Totals.Mentions != 1 {
		t.Fatalf("分母应只覆盖已分类行: %+v", summary.Totals)
	}
	if summary.Totals.MentionRate != 1 {
		t.Fatalf("未分类行不应稀释提及率: %+v", summary.Totals)
	}
	var caveat string
	for _, item := range summary.Caveats {
		if strings.Contains(item, "未完成归一化") {
			caveat = item
		}
	}
	if caveat == "" || !strings.Contains(caveat, "共 2 条") {
		t.Fatalf("缺少覆盖范围说明: %+v", summary.Caveats)
	}
}

// TestSummarizeGeoNormalizeFailure 验证解析失败的记录直接进入 Unclassified 口径。
func TestSummarizeGeoNormalizeFailure(t *testing.T) {
	record, parsed := normalizeAIAnswersRecord("example.com", nil, "q", "2026-12-08", json.RawMessage(`"bad"`))
	if parsed {
		t.Fatalf("畸形响应不应被判定为可解析")
	}
	summary := summarizeGeo("example.com", []GeoRecord{record})
	if summary.Unclassified != 1 || summary.Totals.Classified != 0 || summary.Totals.Questions != 1 {
		t.Fatalf("解析失败口径不符: %+v", summary)
	}
	if summary.Totals.MentionRate != 0 {
		t.Fatalf("分母为零时比例应为 0: %+v", summary.Totals)
	}
}

// TestGeoRecordLegacyClassification 验证旧 JSON 输入（未提供 classified）的兼容口径。
func TestGeoRecordLegacyClassification(t *testing.T) {
	params := `{"site":"example.com","records":[` +
		`{"week":"2026-W45","question":"q1","mentioned":true},` +
		`{"week":"2026-W45","question":"q2","mentioned":false},` +
		`{"week":"2026-W45","question":"q3","mentioned":false,"source":"{\"rows\":[]}"}]}`
	_, summary := runGeoWorkflow(t, Deps{}, params)
	if summary.Unclassified != 1 {
		t.Fatalf("只有带原始响应且无解析结论的旧记录应计未分类: %+v", summary)
	}
	if summary.Totals.Classified != 2 || summary.Totals.Questions != 3 {
		t.Fatalf("兼容口径分母不符: %+v", summary.Totals)
	}
	if summary.Totals.Mentions != 1 || summary.Totals.MentionRate != 0.5 {
		t.Fatalf("旧记录提及率不符: %+v", summary.Totals)
	}
}
