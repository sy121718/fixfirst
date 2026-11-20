package researchdata

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/research"
)

type scriptedAdapter struct {
	outcome  research.Outcome
	runErr   error
	polls    []research.Outcome
	pollErrs []error
	polled   int
}

func (a *scriptedAdapter) Name() string { return "dataforseo" }

func (a *scriptedAdapter) Run(context.Context, research.Request) (research.Outcome, error) {
	return a.outcome, a.runErr
}

func (a *scriptedAdapter) Poll(context.Context, research.PollRef) (research.Outcome, error) {
	index := a.polled
	a.polled++
	if index < len(a.pollErrs) && a.pollErrs[index] != nil {
		return research.Outcome{}, a.pollErrs[index]
	}
	if index < len(a.polls) {
		return a.polls[index], nil
	}
	return research.Outcome{Pending: true}, nil
}

func TestExecuteAndContinueAIAnswersAcrossRestart(t *testing.T) {
	store, db := newTestStore(t)
	scope := testScope()
	req, _, estimate, err := Prepare(scope, Input{
		Action: research.ActionAIAnswers, Keywords: []string{"问题一", "问题二"}, Target: "example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	adapter := &scriptedAdapter{outcome: research.Outcome{
		Cost: "0.100000", Currency: "USD", Pending: true, TaskID: "t1",
		Extra: map[string]any{"tasks": []map[string]any{
			{"taskID": "t1", "question": "问题一", "pollPath": "p1", "pending": true, "cost": "0.05"},
			{"taskID": "t2", "question": "问题二", "pollPath": "p2", "pending": true, "cost": "0.05"},
		}},
	}}
	run, err := Execute(t.Context(), store, adapter, scope, req, estimate)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != StatusPending || run.RowsCount != 0 {
		t.Fatalf("pending 运行错误：%+v", run)
	}
	tasks, err := store.Tasks(t.Context(), scope, run.ID)
	if err != nil || len(tasks) != 2 || tasks[0].Status != TaskPending {
		t.Fatalf("任务未保存：%v %+v", err, tasks)
	}
	// 模拟重启后继续：重新打开数据库与存储。
	store2, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	adapter.polls = []research.Outcome{
		{Rows: []map[string]any{{"url": "https://example.com/a", "domain": "example.com", "title": "A"}}, Currency: "USD"},
		{Rows: []map[string]any{{"url": "https://other.test/b", "domain": "other.test", "title": "B"}}, Currency: "USD"},
	}
	updated, err := Continue(t.Context(), store2, adapter, scope, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != StatusSucceeded || updated.RowsCount != 2 || !updated.Terminal() {
		t.Fatalf("续取状态错误：%+v", updated)
	}
	if updated.CostActual != "0.100000" {
		t.Fatalf("费用被改写：%s", updated.CostActual)
	}
	rows, err := store2.Rows(t.Context(), scope, run.ID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("续取结果：%v %d", err, len(rows))
	}
	for _, row := range rows {
		if row.Data["question"] == nil || row.Data["question"] == "" {
			t.Fatalf("问题归属丢失：%+v", row.Data)
		}
	}
	tasks, _ = store2.Tasks(t.Context(), scope, run.ID)
	for _, task := range tasks {
		if task.Status != TaskDone {
			t.Fatalf("任务未完成：%+v", task)
		}
	}
}

func TestContinueUnknownTaskDoesNotFabricateRows(t *testing.T) {
	store, _ := newTestStore(t)
	scope := testScope()
	req, _, estimate, err := Prepare(scope, Input{Action: research.ActionAIAnswers, Keywords: []string{"问题"}, Target: "example.com"})
	if err != nil {
		t.Fatal(err)
	}
	adapter := &scriptedAdapter{
		outcome: research.Outcome{Cost: "0.050000", Currency: "USD", Pending: true, TaskID: "t1",
			Extra: map[string]any{"tasks": []map[string]any{{"taskID": "t1", "question": "问题", "pollPath": "p1", "pending": true}}}},
		pollErrs: []error{&research.TransportError{Provider: "dataforseo", Err: errors.New("network down")}},
	}
	run, err := Execute(t.Context(), store, adapter, scope, req, estimate)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := Continue(t.Context(), store, adapter, scope, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != StatusUnknown || updated.RowsCount != 0 || !strings.Contains(updated.Note, "不会自动重试") {
		t.Fatalf("未知状态不诚实：%+v", updated)
	}
	tasks, _ := store.Tasks(t.Context(), scope, run.ID)
	if len(tasks) != 1 || tasks[0].Status != TaskUnknown {
		t.Fatalf("任务状态错误：%+v", tasks)
	}
}

func TestDiffSemanticsForRepresentativeActions(t *testing.T) {
	now := time.Now().UTC()
	t.Run("serp", func(t *testing.T) {
		before := Run{ID: "a", Action: research.ActionSerp, RequestHash: "h", TargetDomain: "example.com", StartedAt: now}
		after := Run{ID: "b", Action: research.ActionSerp, RequestHash: "h", TargetDomain: "example.com", StartedAt: now.Add(time.Hour)}
		beforeRows := NormalizeRows(research.ActionSerp, []map[string]any{
			{"keyword": "kw", "position": 5, "url": "https://example.com/a", "domain": "example.com"},
			{"keyword": "kw", "position": 8, "url": "https://other.test/x", "domain": "other.test"},
		})
		afterRows := NormalizeRows(research.ActionSerp, []map[string]any{
			{"keyword": "kw", "position": 3, "url": "https://example.com/a", "domain": "example.com"},
			{"keyword": "kw", "position": 9, "url": "https://example.com/new", "domain": "example.com"},
		})
		diff := DiffRuns(before, after, beforeRows, afterRows)
		if diff.Changed != 1 || diff.New != 1 || diff.Removed != 1 || !diff.SameParams {
			t.Fatalf("serp 差异错误：%+v", diff)
		}
		if len(diff.TargetMoves) != 1 || diff.TargetMoves[0].Keyword != "kw" ||
			diff.TargetMoves[0].Before == nil || *diff.TargetMoves[0].Before != 5 ||
			diff.TargetMoves[0].After == nil || *diff.TargetMoves[0].After != 3 {
			t.Fatalf("目标位置变化错误：%+v", diff.TargetMoves)
		}
	})
	t.Run("competitors", func(t *testing.T) {
		before := Run{ID: "a", Action: research.ActionCompetitors, RequestHash: "h", StartedAt: now}
		after := Run{ID: "b", Action: research.ActionCompetitors, RequestHash: "h2", StartedAt: now.Add(time.Hour)}
		beforeRows := NormalizeRows(research.ActionCompetitors, []map[string]any{
			{"domain": "a.test", "shared_keywords": 10, "organic_etv": 20},
			{"domain": "b.test", "shared_keywords": 4, "organic_etv": 5},
		})
		afterRows := NormalizeRows(research.ActionCompetitors, []map[string]any{
			{"domain": "b.test", "shared_keywords": 9, "organic_etv": 8},
			{"domain": "c.test", "shared_keywords": 3, "organic_etv": 2},
		})
		diff := DiffRuns(before, after, beforeRows, afterRows)
		if diff.Changed != 1 || diff.New != 1 || diff.Removed != 1 || diff.SameParams {
			t.Fatalf("竞品差异错误：%+v", diff)
		}
		if len(diff.Notes) == 0 {
			t.Fatal("参数不同未提示")
		}
	})
	t.Run("unknown_metric_counts_as_change", func(t *testing.T) {
		run := Run{ID: "a", Action: research.ActionKeywordMetrics, RequestHash: "h", StartedAt: now}
		other := run
		other.ID = "b"
		beforeRows := NormalizeRows(research.ActionKeywordMetrics, []map[string]any{{"keyword": "kw", "search_volume": 100}})
		afterRows := NormalizeRows(research.ActionKeywordMetrics, []map[string]any{{"keyword": "kw", "search_volume": nil}})
		diff := DiffRuns(run, other, beforeRows, afterRows)
		if diff.Changed != 1 || len(diff.Rows) != 1 || len(diff.Rows[0].Changes) != 1 ||
			!diff.Rows[0].Changes[0].BeforeKnown || diff.Rows[0].Changes[0].AfterKnown {
			t.Fatalf("未知指标未被标记为变化：%+v", diff)
		}
	})
	t.Run("ai_answers_presence", func(t *testing.T) {
		run := Run{ID: "a", Action: research.ActionAIAnswers, RequestHash: "h", StartedAt: now}
		other := run
		other.ID = "b"
		beforeRows := NormalizeRows(research.ActionAIAnswers, []map[string]any{{"question": "q", "url": "https://a.test/1", "domain": "a.test"}})
		afterRows := NormalizeRows(research.ActionAIAnswers, []map[string]any{{"question": "q", "url": "https://b.test/2", "domain": "b.test"}})
		diff := DiffRuns(run, other, beforeRows, afterRows)
		if diff.New != 1 || diff.Removed != 1 || diff.Changed != 0 {
			t.Fatalf("AI 回答差异错误：%+v", diff)
		}
	})
}

func TestMarkdownIncludesRunAndTopRows(t *testing.T) {
	run := Run{ID: "run-1", Action: research.ActionSerp, Target: "example.com", Country: "us", Status: StatusSucceeded, CostActual: "0.02", CostCurrency: "USD", StartedAt: time.Now().UTC(), RowsCount: 1}
	rows := NormalizeRows(research.ActionSerp, []map[string]any{{"keyword": "kw", "position": 2, "url": "https://example.com/a", "domain": "example.com"}})
	text := Markdown(run, rows)
	for _, want := range []string{"run-1", "SERP 结果", "kw", "0.02"} {
		if !strings.Contains(text, want) {
			t.Fatalf("Markdown 缺少 %q：%s", want, text)
		}
	}
}

func TestMarkdownIncludesAIAnswerExcerpts(t *testing.T) {
	run := Run{ID: "run-ai", Action: research.ActionAIAnswers, Target: "example.com", Status: StatusSucceeded, StartedAt: time.Now().UTC(), RowsCount: 1}
	rows := NormalizeRows(research.ActionAIAnswers, []map[string]any{{
		"question": "what is seo", "url": "https://example.com/guide", "domain": "example.com",
		"title": "Guide", "markdown": "SEO 是通过搜索获得流量的实践。",
	}})
	text := Markdown(run, rows)
	if !strings.Contains(text, "回答摘录") || !strings.Contains(text, "SEO 是通过搜索获得流量的实践") {
		t.Fatalf("AI 回答正文未进入知识库摘要：%s", text)
	}
}

func TestPrepareIndexCheckRestrictsToTarget(t *testing.T) {
	scope := Scope{WorkspaceID: 1, SiteKey: "sc-domain:example.com"}
	req, _, _, err := Prepare(scope, Input{
		Action: research.ActionIndexCheck, Target: "https://example.com/a", Keywords: []string{"alpha phrase"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Keywords) != 1 || !strings.HasPrefix(req.Keywords[0], "site:https://example.com/a ") {
		t.Fatalf("索引检查未限定目标：%+v", req.Keywords)
	}
}

func TestPrepareAllThirteenActions(t *testing.T) {
	scope := Scope{WorkspaceID: 1, SiteKey: "sc-domain:example.com"}
	for _, action := range research.AllActions() {
		input := Input{Action: action, Target: "example.com", Keywords: []string{"kw one", "kw two"}, Country: "us"}
		switch action {
		case research.ActionLinkGap:
			input.Competitors = []string{"one.test", "two.test"}
			input.Keywords = nil
		case research.ActionIndexCheck:
			input.Target = "https://example.com/a"
			input.Keywords = []string{"phrase"}
		case research.ActionAIAnswers:
			input.Keywords = []string{"question one", "question two"}
		case research.ActionSerpOverlap:
			input.Keywords = []string{"alpha", "beta"}
		}
		req, spec, estimate, err := Prepare(scope, input)
		if err != nil {
			t.Fatalf("%s Prepare: %v", action, err)
		}
		if req.Action != action || spec.Action != action || estimate == "" {
			t.Fatalf("%s 未正确规范化：%+v %+v estimate=%q", action, req, spec, estimate)
		}
	}
}
