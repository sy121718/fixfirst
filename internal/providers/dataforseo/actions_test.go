package dataforseo

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"mygo-seo/internal/research"
)

func testAdapter(t *testing.T, handler http.HandlerFunc) *Adapter {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewAdapter(NewClient(Options{BaseURL: server.URL + "/", Login: "fixture", Password: "fixture"}))
}

// 提供方在未返回任务时失败，不能因空任务读取费用而崩溃。
func TestSerpFailureWithoutTaskDoesNotPanic(t *testing.T) {
	adapter := testAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	outcome, err := adapter.Run(t.Context(), research.Request{
		Provider: research.ProviderDataForSEO, Action: research.ActionSerp,
		Keywords: []string{"kw"}, Country: "us", Language: "en", Device: research.DeviceDesktop, Depth: 10,
	})
	if err != nil {
		t.Fatalf("单关键词失败应汇总为缺失而不是中断: %v", err)
	}
	if len(outcome.Missed) != 1 || outcome.Missed[0] != "kw" || outcome.Cost != "" {
		t.Fatalf("失败结果不诚实：%+v", outcome)
	}
}

func TestKeywordIdeasFailureWithoutTaskDoesNotPanic(t *testing.T) {
	adapter := testAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	outcome, err := adapter.Run(t.Context(), research.Request{
		Provider: research.ProviderDataForSEO, Action: research.ActionKeywordIdeas,
		Keywords: []string{"seed"}, Country: "us", Language: "en", Limit: 10,
	})
	if err != nil {
		t.Fatalf("失败应汇总为缺失: %v", err)
	}
	if len(outcome.Missed) != 1 || outcome.Cost != "" {
		t.Fatalf("失败结果不诚实：%+v", outcome)
	}
}

func TestAIAnswersKeepsEverySubmittedTask(t *testing.T) {
	var count atomic.Int32
	adapter := testAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/serp/google/organic/task_post" {
			http.NotFound(w, r)
			return
		}
		id := count.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if id == 1 {
			_, _ = w.Write([]byte(`{"status_code":20000,"tasks":[{"id":"t1","status_code":20100,"status_message":"Created.","cost":0.01}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"status_code":20000,"tasks":[{"id":"t2","status_code":20100,"status_message":"Created.","cost":0.01}]}`))
	})
	outcome, err := adapter.Run(t.Context(), research.Request{
		Provider: research.ProviderDataForSEO, Action: research.ActionAIAnswers,
		Keywords: []string{"问题一", "问题二"}, Target: "example.com", Country: "us", Language: "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	tasks, ok := outcome.Extra["tasks"].([]map[string]any)
	if !ok || len(tasks) != 2 {
		t.Fatalf("任务未全部保留：%+v", outcome.Extra)
	}
	if tasks[0]["question"] != "问题一" || tasks[1]["question"] != "问题二" ||
		tasks[0]["taskID"] != "t1" || tasks[1]["taskID"] != "t2" {
		t.Fatalf("任务归属错误：%+v", tasks)
	}
	if !outcome.Pending || outcome.TaskID != "t1" || outcome.Cost != "0.02" {
		t.Fatalf("待处理状态或费用错误：%+v", outcome)
	}
}

// 中途失败时，已提交的付费任务不能被丢掉。
func TestAIAnswersKeepsSubmittedTasksOnMidwayFailure(t *testing.T) {
	var count atomic.Int32
	adapter := testAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status_code":20000,"tasks":[{"id":"t1","status_code":20100,"status_message":"Created.","cost":0.01}]}`))
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	outcome, err := adapter.Run(t.Context(), research.Request{
		Provider: research.ProviderDataForSEO, Action: research.ActionAIAnswers,
		Keywords: []string{"问题一", "问题二"}, Target: "example.com", Country: "us", Language: "en",
	})
	if err == nil {
		t.Fatal("中途失败应返回错误")
	}
	tasks, ok := outcome.Extra["tasks"].([]map[string]any)
	if !ok || len(tasks) != 1 || tasks[0]["taskID"] != "t1" {
		t.Fatalf("已提交任务丢失：%+v", outcome.Extra)
	}
	if !outcome.Pending || outcome.Cost != "0.01" {
		t.Fatalf("已付费状态丢失：%+v", outcome)
	}
}

// 13 个动作都能从统一适配器分发，且解析空结果不会中断或崩溃。
func TestAllActionsDispatchWithFixture(t *testing.T) {
	adapter := testAdapter(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status_code":20000,"tasks":[{"id":"fixture-task","status_code":20000,"status_message":"Ok.","cost":0.001,"result":[{}]}]}`))
	})
	requests := map[string]research.Request{
		research.ActionKeywordMetrics:   {Keywords: []string{"a", "b"}},
		research.ActionRankedKeywords:   {Target: "example.com"},
		research.ActionSerp:             {Keywords: []string{"a"}},
		research.ActionCompetitors:      {Target: "example.com"},
		research.ActionBacklinks:        {Target: "example.com"},
		research.ActionLinkGap:          {Target: "example.com", Competitors: []string{"one.test", "two.test"}},
		research.ActionAIAnswers:        {Target: "example.com", Keywords: []string{"question"}},
		research.ActionTopPages:         {Target: "example.com"},
		research.ActionPagesByBacklinks: {Target: "example.com"},
		research.ActionKeywordIdeas:     {Keywords: []string{"seed"}},
		research.ActionSerpOverlap:      {Keywords: []string{"a", "b"}},
		research.ActionIndexCheck:       {Target: "https://example.com/a", Keywords: []string{"phrase"}},
		research.ActionMentions:         {Target: "example.com"},
	}
	for _, action := range research.AllActions() {
		req, ok := requests[action]
		if !ok {
			t.Fatalf("缺少 %s 的测试请求", action)
		}
		req.Provider = research.ProviderDataForSEO
		req.Action = action
		req.Country = "us"
		req.Language = "en"
		req.Device = research.DeviceDesktop
		req.Limit = 10
		req.Depth = 10
		if _, err := adapter.Run(t.Context(), req); err != nil {
			t.Fatalf("%s 分发失败：%v", action, err)
		}
	}
}
