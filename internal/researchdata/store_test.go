package researchdata

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/localdb"
	"mygo-seo/internal/research"
)

func newTestStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db, err := localdb.Open(t.TempDir() + "/research.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	return store, db
}

func testScope() Scope {
	return Scope{WorkspaceID: 7, SiteKey: "sc-domain:example.com"}
}

func testRequest(t *testing.T, scope Scope, action string, keywords []string) research.Request {
	t.Helper()
	req, _, _, err := Prepare(scope, Input{
		Action: action, Keywords: keywords, Target: "example.com",
		Country: "us", Device: research.DeviceDesktop,
	})
	if err != nil {
		t.Fatalf("Prepare(%s): %v", action, err)
	}
	return req
}

func finishWith(t *testing.T, store *Store, scope Scope, req research.Request, rows []map[string]any, cost string) Run {
	t.Helper()
	run, err := store.Begin(t.Context(), scope, req, "0.02")
	if err != nil {
		t.Fatal(err)
	}
	result := research.BuildResult(req, research.Outcome{Rows: rows, Cost: cost, Currency: "USD"}, time.Now().UTC())
	run, err = store.Finish(t.Context(), scope, run.ID, FinishInput{
		Status: StatusSucceeded, Result: result, Terminal: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestStoreRoundTripAndScopeIsolation(t *testing.T) {
	store, _ := newTestStore(t)
	scope := testScope()
	req := testRequest(t, scope, research.ActionSerp, []string{"seo tool"})
	run := finishWith(t, store, scope, req, []map[string]any{
		{"keyword": "seo tool", "position": 3, "url": "https://example.com/a", "domain": "example.com", "title": "A"},
		{"keyword": "seo tool", "position": 7, "url": "https://other.test/b", "domain": "other.test", "title": "B"},
	}, "0.020000")
	if run.RowsCount != 2 || run.CostActual != "0.020000" || run.CostSource != "endpoint" || run.Status != StatusSucceeded {
		t.Fatalf("运行字段错误：%+v", run)
	}
	rows, err := store.Rows(t.Context(), scope, run.ID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("结果行：%v %d", err, len(rows))
	}
	if rows[0].Position == nil || *rows[0].Position != 3 || rows[0].EntityKey == "" {
		t.Fatalf("位置或实体键错误：%+v", rows[0])
	}
	other := Scope{WorkspaceID: 7, SiteKey: "sc-domain:other.test"}
	if _, err := store.Get(t.Context(), other, run.ID); err == nil {
		t.Fatal("另一属性读到了运行")
	}
	if list, err := store.Runs(t.Context(), other, Filter{}); err != nil || len(list) != 0 {
		t.Fatalf("另一属性读到历史：%v %d", err, len(list))
	}
	list, err := store.Runs(t.Context(), scope, Filter{Action: research.ActionSerp, Since: time.Now().Add(-time.Hour)})
	if err != nil || len(list) != 1 || list[0].ID != run.ID {
		t.Fatalf("历史读取失败：%v %+v", err, list)
	}
}

func TestStoreUnknownCostStaysUnknown(t *testing.T) {
	store, _ := newTestStore(t)
	scope := testScope()
	req := testRequest(t, scope, research.ActionKeywordMetrics, []string{"kw"})
	run := finishWith(t, store, scope, req, []map[string]any{{"keyword": "kw", "search_volume": nil}}, "")
	if run.CostActual != "" || run.CostSource != "unknown" {
		t.Fatalf("未知费用被改写：%+v", run)
	}
	rows, err := store.Rows(t.Context(), scope, run.ID)
	if err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	if got := rows[0].Data["search_volume"]; got != "unknown" {
		t.Fatalf("未知搜索量 = %v", got)
	}
}

func TestStoreTruncatesAndMarksPartial(t *testing.T) {
	store, _ := newTestStore(t)
	scope := testScope()
	req := testRequest(t, scope, research.ActionKeywordMetrics, []string{"seed"})
	rows := make([]map[string]any, 0, MaxStoredRows+1)
	for i := 0; i < MaxStoredRows+1; i++ {
		rows = append(rows, map[string]any{"keyword": "kw-" + strings.Repeat("x", i%5) + "-" + itoa(i), "search_volume": i})
	}
	run, err := store.Begin(t.Context(), scope, req, "0.10")
	if err != nil {
		t.Fatal(err)
	}
	result := research.BuildResult(req, research.Outcome{Rows: rows, Cost: "0.10", Currency: "USD"}, time.Now().UTC())
	run, err = store.Finish(t.Context(), scope, run.ID, FinishInput{Status: StatusSucceeded, Result: result, Terminal: true})
	if err != nil {
		t.Fatal(err)
	}
	if !run.Partial || run.RowsCount != MaxStoredRows || !strings.Contains(run.Note, "仅保存前") {
		t.Fatalf("截断状态错误：%+v", run)
	}
}

func TestStoreScrubsCredentialURLsAndRejectsBadTarget(t *testing.T) {
	store, db := newTestStore(t)
	scope := testScope()
	if _, _, _, err := Prepare(scope, Input{Action: research.ActionIndexCheck, Target: "https://example.com/a?access_token=secret", Keywords: []string{"phrase"}}); err == nil {
		t.Fatal("带凭据的页面 URL 被接受")
	}
	req := testRequest(t, scope, research.ActionRankedKeywords, nil)
	run := finishWith(t, store, scope, req, []map[string]any{
		{"keyword": "kw", "position": 2, "url": "https://example.com/a?access_token=do-not-store&ok=1", "domain": "example.com"},
	}, "0.05")
	var payload string
	if err := db.QueryRow(`SELECT data_json FROM research_rows WHERE workspace_id=? AND site_key=? AND run_id=?`, scope.WorkspaceID, scope.SiteKey, run.ID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload, "do-not-store") || strings.Contains(payload, "access_token") {
		t.Fatalf("凭据参数进入结果：%s", payload)
	}
	if !strings.Contains(payload, "ok=1") {
		t.Fatalf("普通查询参数被误删：%s", payload)
	}
	var data map[string]any
	_ = json.Unmarshal([]byte(payload), &data)
	if data["url"] == "" {
		t.Fatal("结果 URL 丢失")
	}
}

func TestStoreMarksStaleRunningInterrupted(t *testing.T) {
	store, db := newTestStore(t)
	scope := testScope()
	req := testRequest(t, scope, research.ActionSerp, []string{"kw"})
	run, err := store.Begin(t.Context(), scope, req, "0.02")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).UTC().UnixNano()
	if _, err := db.Exec(`UPDATE research_runs SET started_at=? WHERE id=?`, old, run.ID); err != nil {
		t.Fatal(err)
	}
	count, err := store.MarkInterrupted(t.Context(), scope, time.Now().Add(-15*time.Minute))
	if err != nil || count != 1 {
		t.Fatalf("标记中断失败：%v %d", err, count)
	}
	got, err := store.Get(t.Context(), scope, run.ID)
	if err != nil || got.Status != StatusInterrupted {
		t.Fatalf("状态 = %s, %v", got.Status, err)
	}
}

func TestPrepareTargetsAndLimits(t *testing.T) {
	domainScope := Scope{WorkspaceID: 1, SiteKey: "sc-domain:example.com"}
	prefixScope := Scope{WorkspaceID: 2, SiteKey: "https://example.com/blog/"}
	cases := []struct {
		name    string
		scope   Scope
		input   Input
		wantErr bool
	}{
		{"域属性裸域", domainScope, Input{Action: research.ActionCompetitors, Target: "example.com"}, false},
		{"域属性页面", domainScope, Input{Action: research.ActionIndexCheck, Target: "https://example.com/a", Keywords: []string{"x"}}, false},
		{"域属性跨站", domainScope, Input{Action: research.ActionCompetitors, Target: "evil.test"}, true},
		{"前缀页面", prefixScope, Input{Action: research.ActionRankedKeywords, Target: "https://example.com/blog/post"}, false},
		{"前缀外页面", prefixScope, Input{Action: research.ActionRankedKeywords, Target: "https://example.com/other"}, true},
		{"前缀裸域拒绝", prefixScope, Input{Action: research.ActionCompetitors, Target: "example.com"}, true},
		{"AI 无问题", domainScope, Input{Action: research.ActionAIAnswers, Target: "example.com"}, true},
		{"链接缺口竞品不足", domainScope, Input{Action: research.ActionLinkGap, Target: "example.com", Competitors: []string{"a.test"}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, err := Prepare(tc.scope, tc.input)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	for value > 0 {
		pos--
		buf[pos] = byte('0' + value%10)
		value /= 10
	}
	return string(buf[pos:])
}

func TestLatestByActionSelectsNewestPerAction(t *testing.T) {
	store, _ := newTestStore(t)
	scope := testScope()
	serpReq := testRequest(t, scope, research.ActionSerp, []string{"kw"})
	old := finishWith(t, store, scope, serpReq, []map[string]any{{"keyword": "kw", "position": 5, "url": "https://example.com/a", "domain": "example.com"}}, "0.02")
	time.Sleep(2 * time.Millisecond)
	newer := finishWith(t, store, scope, serpReq, []map[string]any{{"keyword": "kw", "position": 3, "url": "https://example.com/a", "domain": "example.com"}}, "0.02")
	rankedReq := testRequest(t, scope, research.ActionRankedKeywords, nil)
	ranked := finishWith(t, store, scope, rankedReq, []map[string]any{{"keyword": "kw", "position": 2, "url": "https://example.com/a", "domain": "example.com"}}, "0.05")
	runs, err := store.LatestByAction(t.Context(), scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("每个动作应只返回最新一次：%+v", runs)
	}
	seen := map[string]string{}
	for _, run := range runs {
		seen[run.Action] = run.ID
	}
	if seen[research.ActionSerp] != newer.ID || seen[research.ActionRankedKeywords] != ranked.ID {
		t.Fatalf("最新运行选择错误：%+v (old=%s)", seen, old.ID)
	}
}
