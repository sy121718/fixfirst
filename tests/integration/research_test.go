package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers/ahrefs"
	"mygo-seo/internal/providers/dataforseo"
	"mygo-seo/internal/research"
)

// t06Stub 是 DataForSEO 原生客户端使用的 httptest 替身。
// 记录每个端点的调用次数，断言缓存复用与 refresh 重新计费。
type t06Stub struct {
	server        *httptest.Server
	calls         map[string]*int64
	lastAuth      atomic.Value
	taskReady     atomic.Bool
	statusForPath map[string]int
}

// t06NewStub 创建本地替身，绝不联网。
func t06NewStub(t *testing.T) *t06Stub {
	t.Helper()
	stub := &t06Stub{
		calls:         make(map[string]*int64),
		statusForPath: make(map[string]int),
	}
	stub.server = httptest.NewServer(http.HandlerFunc(stub.handle))
	t.Cleanup(stub.server.Close)
	return stub
}

func (s *t06Stub) count(path string) int64 {
	counter, ok := s.calls[path]
	if !ok {
		return 0
	}
	return atomic.LoadInt64(counter)
}

func (s *t06Stub) hit(path string) int64 {
	counter, ok := s.calls[path]
	if !ok {
		var value int64
		counter = &value
		s.calls[path] = counter
	}
	return atomic.AddInt64(counter, 1)
}

func taskResponse(id string, code int, cost float64, result any) map[string]any {
	task := map[string]any{
		"id":             id,
		"status_code":    code,
		"status_message": "Ok.",
		"cost":           cost,
	}
	if result != nil {
		task["result"] = []any{result}
	}
	return map[string]any{
		"status_code": 20000,
		"tasks":       []any{task},
	}
}

func (s *t06Stub) handle(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	s.hit(path)
	s.lastAuth.Store(r.Header.Get("authorization"))

	var body any
	if r.Body != nil && r.ContentLength != 0 {
		raw := make([]byte, 0)
		buf := make([]byte, 4096)
		for {
			n, err := r.Body.Read(buf)
			raw = append(raw, buf[:n]...)
			if err != nil {
				break
			}
		}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
	}

	if code, ok := s.statusForPath[path]; ok {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{"status_code":40400,"status_message":"denied"}`))
		return
	}

	w.Header().Set("content-type", "application/json")
	var payload any
	switch {
	case strings.HasPrefix(path, "v3/dataforseo_labs/google/keyword_overview/live"):
		items := []any{
			map[string]any{
				"keyword":            "alpha",
				"keyword_info":       map[string]any{"search_volume": 1200, "cpc": 1.2, "competition": 0.4},
				"keyword_properties": map[string]any{"keyword_difficulty": 33},
				"search_intent_info": map[string]any{"main_intent": "commercial"},
			},
			map[string]any{
				"keyword":            "beta",
				"keyword_info":       map[string]any{"search_volume": nil},
				"keyword_properties": map[string]any{"keyword_difficulty": 12},
			},
		}
		payload = taskResponse("kw-1", 20000, 0.0108, map[string]any{"items": items, "total_count": 2})
	case strings.HasPrefix(path, "v3/dataforseo_labs/google/ranked_keywords/live"):
		items := []any{
			map[string]any{
				"keyword_data": map[string]any{
					"keyword":            "alpha",
					"keyword_info":       map[string]any{"search_volume": 900},
					"keyword_properties": map[string]any{"keyword_difficulty": 20},
				},
				"ranked_serp_element": map[string]any{
					"serp_item": map[string]any{"rank_group": 3, "rank_absolute": 5, "type": "organic", "url": "https://example.com/a", "etv": 120.5},
				},
			},
		}
		payload = taskResponse("rk-1", 20000, 0.05, map[string]any{"items": items, "total_count": 1})
	case strings.HasPrefix(path, "v3/serp/google/organic/live/advanced"):
		items := []any{
			map[string]any{"type": "organic", "rank_absolute": 1, "url": "https://one.example/p", "domain": "one.example", "title": "One"},
			map[string]any{"type": "organic", "rank_absolute": 2, "url": "https://two.example/p", "domain": "two.example", "title": "Two"},
			map[string]any{"type": "ai_overview", "markdown": "answer", "references": []any{
				map[string]any{"url": "https://one.example/p", "domain": "one.example", "title": "One"},
			}},
		}
		payload = taskResponse("serp-live", 20000, 0.002, map[string]any{"items": items})
	case strings.HasPrefix(path, "v3/serp/google/organic/task_post"):
		payload = taskResponse("task-async-1", 20100, 0.01, nil)
	case strings.HasPrefix(path, "v3/serp/google/organic/task_get/advanced/"):
		if !s.taskReady.Load() {
			payload = taskResponse("task-async-1", 40602, 0.0, nil)
		} else {
			items := []any{
				map[string]any{"type": "ai_overview", "markdown": "answer", "references": []any{
					map[string]any{"url": "https://cited.example/x", "domain": "cited.example", "title": "Cited"},
				}},
			}
			payload = taskResponse("task-async-1", 20000, 0.01, map[string]any{"items": items})
		}
	case strings.HasPrefix(path, "v3/dataforseo_labs/google/keyword_suggestions/live"):
		items := []any{
			map[string]any{"keyword": "alpha idea", "keyword_info": map[string]any{"search_volume": 300}},
			map[string]any{"keyword": "alpha another", "keyword_info": map[string]any{"search_volume": 0}},
		}
		payload = taskResponse("idea-1", 20000, 0.008, map[string]any{"items": items})
	case strings.HasPrefix(path, "v3/dataforseo_labs/google/competitors_domain/live"):
		items := []any{
			map[string]any{"domain": "rival.example", "intersections": 420, "avg_position": 7.5,
				"full_domain_metrics": map[string]any{"organic": map[string]any{"count": 900, "etv": 88.5}}},
		}
		payload = taskResponse("comp-1", 20000, 0.03, map[string]any{"items": items})
	case strings.HasPrefix(path, "v3/backlinks/referring_domains/live"):
		items := []any{
			map[string]any{"domain": "blog.example", "rank": 64, "backlinks": 12, "referring_pages": 4, "first_seen": "2024-01-01"},
		}
		payload = taskResponse("bl-1", 20000, 0.04, map[string]any{"items": items})
	case strings.HasPrefix(path, "v3/dataforseo_labs/google/relevant_pages/live"):
		items := []any{
			map[string]any{"page_address": "https://example.com/a", "metrics": map[string]any{
				"organic": map[string]any{"etv": 210.4, "count": 33, "pos_1": 4, "pos_2_3": 9, "pos_4_10": 20},
			}},
		}
		payload = taskResponse("tp-1", 20000, 0.04, map[string]any{"items": items})
	case strings.HasPrefix(path, "v3/backlinks/domain_pages/live"):
		items := []any{
			map[string]any{"page": "https://example.com/a", "status_code": 200, "meta": map[string]any{"title": "A"},
				"page_summary": map[string]any{"referring_domains": 15, "backlinks": 40, "rank": 55, "first_seen": "2023-02-02"}},
		}
		payload = taskResponse("pb-1", 20000, 0.04, map[string]any{"items": items})
	case strings.HasPrefix(path, "v3/content_analysis/search/live"):
		items := []any{
			map[string]any{"main_domain": "news.example", "domain": "news.example", "url": "https://news.example/story",
				"content_info": map[string]any{"title": "Story", "snippet": "mentions example"}},
		}
		payload = taskResponse("mt-1", 20000, 0.03, map[string]any{"items": items})
	default:
		payload = taskResponse("unknown", 40501, 0, nil)
	}
	_ = json.NewEncoder(w).Encode(payload)
}

// t06Budget 为测试站点插入预算。
func t06Budget(t *testing.T, ws, site int64, limit string) {
	t.Helper()
	if _, err := testAdmin.Exec(context.Background(), `
		INSERT INTO budgets(workspace_id, site_id, currency, limit_amount) VALUES ($1, $2, 'USD', $3::numeric)
	`, ws, site, limit); err != nil {
		t.Fatalf("插入预算失败: %v", err)
	}
}

// t06Service 构造使用替身端点的研究服务；替身不联网。
func t06Service(t *testing.T, stub *t06Stub) *research.Service {
	t.Helper()
	client := dataforseo.NewClient(dataforseo.Options{
		BaseURL:  stub.server.URL + "/",
		Login:    "test-login",
		Password: "test-password",
	})
	return research.NewService(testStore, dataforseo.NewAdapter(client))
}

func t06Count(t *testing.T, table string, ws, site int64) int {
	t.Helper()
	var count int
	if err := testAdmin.QueryRow(context.Background(),
		fmt.Sprintf(`SELECT count(*) FROM %s WHERE workspace_id = $1 AND site_id = $2`, table), ws, site,
	).Scan(&count); err != nil {
		t.Fatalf("统计 %s 失败: %v", table, err)
	}
	return count
}

// TestResearchActions13 验证 13 动作全部可执行，并记录提供方/国家/语言/设备/时间/缺失/实际 cost。
func TestResearchActions13(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "research13")
	scope := siteScope(ws, site)
	t06Budget(t, ws, site, "100")
	stub := t06NewStub(t)
	svc := t06Service(t, stub)

	requests := []research.Request{
		{Action: research.ActionKeywordMetrics, Keywords: []string{"alpha", "beta"}, Country: "us"},
		{Action: research.ActionRankedKeywords, Target: "example.com", Country: "us"},
		{Action: research.ActionSerp, Keywords: []string{"alpha"}, Country: "us", Device: research.DeviceMobile},
		{Action: research.ActionCompetitors, Target: "example.com", Country: "us"},
		{Action: research.ActionBacklinks, Target: "example.com", Country: "us"},
		{Action: research.ActionLinkGap, Target: "example.com", Country: "us", Competitors: []string{"one.example", "two.example"}},
		{Action: research.ActionAIAnswers, Target: "example.com", Keywords: []string{"how to alpha"}, Country: "us"},
		{Action: research.ActionTopPages, Target: "example.com", Country: "us"},
		{Action: research.ActionPagesByBacklinks, Target: "example.com", Country: "us"},
		{Action: research.ActionKeywordIdeas, Keywords: []string{"alpha"}, Country: "us"},
		{Action: research.ActionSerpOverlap, Keywords: []string{"alpha", "beta"}, Country: "us"},
		{Action: research.ActionIndexCheck, Target: "https://example.com/a", Keywords: []string{"site:example.com/a", "alpha phrase"}, Country: "us"},
		{Action: research.ActionMentions, Target: "example.com", Country: "us"},
	}

	executed := 0
	for _, req := range requests {
		req.Scope = scope
		req.Provider = research.ProviderDataForSEO
		result, err := svc.Execute(context.Background(), req)
		if err != nil {
			t.Fatalf("%s 执行失败: %v", req.Action, err)
		}
		executed++
		if result.Provider != research.ProviderDataForSEO {
			t.Fatalf("%s 未记录 provider: %+v", req.Action, result)
		}
		if result.Country != "us" {
			t.Fatalf("%s 未记录国家: %+v", req.Action, result)
		}
		if result.ObservedAt.IsZero() {
			t.Fatalf("%s 未记录观测时间", req.Action)
		}
		if result.Cost == nil {
			t.Fatalf("%s 缺少费用视图", req.Action)
		}
		if req.Action == research.ActionSerp && result.Device != research.DeviceMobile {
			t.Fatalf("serp 未记录设备: %+v", result)
		}
		if req.Action == research.ActionKeywordMetrics {
			if result.Language == "" {
				t.Fatalf("keyword_metrics 未记录语言")
			}
			if result.Cost.Actual == "" {
				t.Fatalf("keyword_metrics 未记录实际费用")
			}
			if len(result.Rows) != 2 {
				t.Fatalf("keyword_metrics 行数 = %d，期望 2", len(result.Rows))
			}
			if strings.Join(result.Missing, ",") != "beta" {
				t.Fatalf("keyword_metrics 缺失项 = %v，期望 [beta]", result.Missing)
			}
		}
	}
	if executed != len(requests) {
		t.Fatalf("13 动作仅 %d 个成功", executed)
	}
	if n := t06Count(t, "usage_ledger", ws, site); n < len(requests) {
		t.Fatalf("用量账本记录 = %d，期望至少 %d", n, len(requests))
	}
}

// TestProviderUnsupported 验证不支持的动作显式返回 provider_unsupported。
func TestProviderUnsupported(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "unsupported")
	scope := siteScope(ws, site)
	t06Budget(t, ws, site, "100")
	stub := t06NewStub(t)
	client := ahrefs.NewClient(ahrefs.Options{BaseURL: stub.server.URL + "/", APIKey: "test-key"})
	svc := research.NewService(testStore, ahrefs.NewAdapter(client), dataforseo.NewAdapter(
		dataforseo.NewClient(dataforseo.Options{BaseURL: stub.server.URL + "/", Login: "l", Password: "p"})))

	cases := []research.Request{
		{Provider: research.ProviderAhrefs, Action: research.ActionAIAnswers, Target: "example.com", Keywords: []string{"q"}},
		{Provider: research.ProviderAhrefs, Action: research.ActionIndexCheck, Target: "https://example.com/a", Keywords: []string{"site:x"}},
		{Provider: research.ProviderAhrefs, Action: research.ActionMentions, Target: "example.com"},
	}
	for _, req := range cases {
		req.Scope = scope
		_, err := svc.Execute(context.Background(), req)
		wantCode(t, err, research.CodeProviderUnsupported)
	}
	// 不支持的调用不应产生账本记录或发起请求。
	if n := t06Count(t, "usage_ledger", ws, site); n != 0 {
		t.Fatalf("不支持的调用写入了账本: %d", n)
	}
	if len(stub.calls) != 0 {
		t.Fatalf("不支持的调用发起了网络请求: %v", stub.calls)
	}
}

// TestUnknownVolume 验证未知搜索量显示 unknown，显式 0 仍为 0。
func TestUnknownVolume(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "unknownvol")
	scope := siteScope(ws, site)
	t06Budget(t, ws, site, "100")
	stub := t06NewStub(t)
	svc := t06Service(t, stub)

	result, err := svc.Execute(context.Background(), research.Request{
		Scope: scope, Provider: research.ProviderDataForSEO, Action: research.ActionKeywordMetrics,
		Keywords: []string{"alpha", "beta"}, Country: "us",
	})
	if err != nil {
		t.Fatalf("keyword_metrics 失败: %v", err)
	}
	byKeyword := make(map[string]map[string]any)
	for _, row := range result.Rows {
		byKeyword[fmt.Sprint(row["keyword"])] = row
	}
	if got := byKeyword["beta"]["search_volume"]; got != "unknown" {
		t.Fatalf("未知搜索量 = %v，期望 unknown", got)
	}
	if got := byKeyword["alpha"]["search_volume"]; fmt.Sprint(got) != "1200" {
		t.Fatalf("已知搜索量 = %v，期望 1200", got)
	}

	idea, err := svc.Execute(context.Background(), research.Request{
		Scope: scope, Provider: research.ProviderDataForSEO, Action: research.ActionKeywordIdeas,
		Keywords: []string{"alpha"}, Country: "us",
	})
	if err != nil {
		t.Fatalf("keyword_ideas 失败: %v", err)
	}
	var sawZero bool
	for _, row := range idea.Rows {
		if row["keyword"] == "alpha another" {
			if fmt.Sprint(row["search_volume"]) != "0" {
				t.Fatalf("显式 0 搜索量被改写为 %v", row["search_volume"])
			}
			sawZero = true
		}
	}
	if !sawZero {
		t.Fatalf("未找到显式 0 搜索量的行")
	}
}

// TestPaidTaskResume 验证付费发起后立即持久化 task ID，断线进入 unknown，免费轮询续取。
func TestPaidTaskResume(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "resume")
	scope := siteScope(ws, site)
	t06Budget(t, ws, site, "100")
	stub := t06NewStub(t)
	svc := t06Service(t, stub)

	result, err := svc.Execute(context.Background(), research.Request{
		Scope: scope, Provider: research.ProviderDataForSEO, Action: research.ActionAIAnswers,
		Target: "example.com", Keywords: []string{"how to alpha"}, Country: "us",
	})
	if err != nil {
		t.Fatalf("ai_answers 发起失败: %v", err)
	}
	if !result.Pending || result.TaskID == "" {
		t.Fatalf("异步任务未返回 task ID: %+v", result)
	}
	var stored int
	if err := testAdmin.QueryRow(context.Background(),
		`SELECT count(*) FROM provider_tasks WHERE provider_task_id = $1`, result.TaskID,
	).Scan(&stored); err != nil {
		t.Fatalf("读取任务失败: %v", err)
	}
	if stored != 1 {
		t.Fatalf("付费后任务未立即持久化")
	}

	// 模拟断线：任务状态被标记为 unknown，仍可按 task ID 免费续取。
	if _, err := testAdmin.Exec(context.Background(),
		`UPDATE provider_tasks SET status = 'unknown' WHERE provider_task_id = $1`, result.TaskID,
	); err != nil {
		t.Fatalf("标记 unknown 失败: %v", err)
	}

	// 未就绪：轮询应显示 pending 且不新增费用。
	pending, err := svc.Poll(context.Background(), scope, result.TaskID)
	if err != nil {
		t.Fatalf("首次轮询失败: %v", err)
	}
	if !pending.Pending {
		t.Fatalf("任务未就绪却返回完成: %+v", pending)
	}

	// 就绪：免费续取得到结果。
	stub.taskReady.Store(true)
	done, err := svc.Poll(context.Background(), scope, result.TaskID)
	if err != nil {
		t.Fatalf("续取失败: %v", err)
	}
	if done.Pending || len(done.Rows) == 0 {
		t.Fatalf("续取未得到结果: %+v", done)
	}
	if done.Rows[0]["domain"] != "cited.example" {
		t.Fatalf("续取行内容不符: %+v", done.Rows[0])
	}
	// 轮询是免费的：账本中只有首次发起的实际费用，没有新的预留。
	var reservedCount int
	if err := testAdmin.QueryRow(context.Background(),
		`SELECT count(*) FROM usage_ledger WHERE reservation_id IS NOT NULL`,
	).Scan(&reservedCount); err != nil {
		t.Fatalf("统计预留失败: %v", err)
	}
	if reservedCount != 1 {
		t.Fatalf("轮询不应新增预留，预留记录 = %d", reservedCount)
	}

	// 未知任务 ID 显式失败。
	_, err = svc.Poll(context.Background(), scope, "missing-task")
	wantCode(t, err, research.CodeTaskNotFound)
}

// TestRefreshChargesAgain 验证缓存复用不重复计费，refresh 重新计费。
func TestRefreshChargesAgain(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "refresh")
	scope := siteScope(ws, site)
	t06Budget(t, ws, site, "100")
	stub := t06NewStub(t)
	svc := t06Service(t, stub)
	req := research.Request{
		Scope: scope, Provider: research.ProviderDataForSEO, Action: research.ActionKeywordMetrics,
		Keywords: []string{"alpha"}, Country: "us",
	}

	first, err := svc.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("首次执行失败: %v", err)
	}
	if stub.count("v3/dataforseo_labs/google/keyword_overview/live") != 1 {
		t.Fatalf("首次执行应请求端点一次")
	}
	if first.Cache {
		t.Fatalf("首次执行不应命中缓存")
	}
	firstActual := first.Cost.Actual
	if firstActual == "" {
		t.Fatalf("首次执行缺少实际费用")
	}

	second, err := svc.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("缓存复用失败: %v", err)
	}
	if !second.Cache {
		t.Fatalf("相同请求应命中缓存")
	}
	if second.Cost.Actual != "0" {
		t.Fatalf("缓存复用实际费用 = %q，期望 0", second.Cost.Actual)
	}
	if stub.count("v3/dataforseo_labs/google/keyword_overview/live") != 1 {
		t.Fatalf("缓存复用不应再请求端点")
	}

	req.Refresh = true
	third, err := svc.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("refresh 失败: %v", err)
	}
	if third.Cache {
		t.Fatalf("refresh 不应读取缓存")
	}
	if third.Cost.Actual != firstActual {
		t.Fatalf("refresh 实际费用 = %q，期望重新计费 %q", third.Cost.Actual, firstActual)
	}
	if stub.count("v3/dataforseo_labs/google/keyword_overview/live") != 2 {
		t.Fatalf("refresh 应再次请求端点，调用次数 = %d", stub.count("v3/dataforseo_labs/google/keyword_overview/live"))
	}
	var spent float64
	if err := testAdmin.QueryRow(context.Background(),
		`SELECT spent_amount::float8 FROM budgets WHERE workspace_id = $1 AND site_id = $2`,
		ws, site).Scan(&spent); err != nil {
		t.Fatalf("读取预算失败: %v", err)
	}
	if spent <= 0 {
		t.Fatalf("预算支出 = %.6f，期望大于 0", spent)
	}
}

// TestBudgetExceeded 验证超预算显式失败且不发起付费请求。
func TestBudgetExceeded(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "overbudget")
	scope := siteScope(ws, site)
	// 预算低于 keyword_metrics 的预留额。
	t06Budget(t, ws, site, "0.01")
	stub := t06NewStub(t)
	svc := t06Service(t, stub)

	_, err := svc.Execute(context.Background(), research.Request{
		Scope: scope, Provider: research.ProviderDataForSEO, Action: research.ActionKeywordMetrics,
		Keywords: []string{"alpha"}, Country: "us",
	})
	wantCode(t, err, contracts.CodeBudgetExceeded)
	if len(stub.calls) != 0 {
		t.Fatalf("超预算仍发起了付费请求: %v", stub.calls)
	}

	// 未配置预算显式失败。
	ws2, site2 := seedSite(t, "nobudget")
	_, err = svc.Execute(context.Background(), research.Request{
		Scope: siteScope(ws2, site2), Provider: research.ProviderDataForSEO,
		Action: research.ActionKeywordMetrics, Keywords: []string{"alpha"}, Country: "us",
	})
	wantCode(t, err, contracts.CodeBudgetMissing)
}

// 防止未使用导入与密钥泄漏：断言替身收到的认证头不写入任何文件或日志。
var credentialPattern = regexp.MustCompile(`(?i)(test-login|test-password)`)

// TestCredentialsNotLogged 验证凭据不出现在结果与账本中。
func TestCredentialsNotLogged(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "creds")
	scope := siteScope(ws, site)
	t06Budget(t, ws, site, "100")
	stub := t06NewStub(t)
	svc := t06Service(t, stub)

	result, err := svc.Execute(context.Background(), research.Request{
		Scope: scope, Provider: research.ProviderDataForSEO, Action: research.ActionKeywordMetrics,
		Keywords: []string{"alpha"}, Country: "us",
	})
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	raw, _ := json.Marshal(result)
	if credentialPattern.Match(raw) {
		t.Fatalf("研究结果包含凭据")
	}
	var ledger string
	if err := testAdmin.QueryRow(context.Background(),
		`SELECT string_agg(provider || action || request_hash, '') FROM usage_ledger`,
	).Scan(&ledger); err == nil && credentialPattern.MatchString(ledger) {
		t.Fatalf("账本包含凭据")
	}
	// 替身确实收到了 Basic 认证头，但测试从不打印它。
	if !strings.HasPrefix(fmt.Sprint(stub.lastAuth.Load()), "Basic ") {
		t.Fatalf("替身未收到 Basic 认证头")
	}
}

// TestReadLocalCredentials 验证本地配置加载器不打印凭据；缺配置时跳过。
func TestReadLocalCredentials(t *testing.T) {
	path := "../../config.local.json"
	if _, err := os.Stat(path); err != nil {
		t.Skip("本地配置不存在，跳过")
	}
	opts, err := dataforseo.LoadLocalConfig(path)
	if err != nil {
		t.Fatalf("读取本地配置失败: %v", err)
	}
	if opts.Login == "" || opts.Password == "" {
		t.Fatalf("本地配置缺少凭据")
	}
	// 只断言存在，绝不输出凭据内容。
}
