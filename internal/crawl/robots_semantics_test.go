package crawl

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
)

// robotsFixture 启动一个只服务 /robots.txt 的测试源站，返回已初始化的 engine
// 与一个同源目标页 URL，用于验证 robots 判定链路（fetchRobots → lookup）。
func robotsFixture(t *testing.T, status int, body string) (*engine, *url.URL) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)

	target, err := url.Parse(server.URL + "/page")
	if err != nil {
		t.Fatalf("解析目标 URL 失败: %v", err)
	}
	return newEngine(CrawlOptions{}), target
}

// assertRobotsDecision 校验一次 robots 判定的语义。
// deferred 为真时必须 Allowed==false、Reason 非空且没有命中任何 Allow/Disallow 规则
// （说明拒绝来自“暂不可判定”，而不是被某条规则禁止）。
func assertRobotsDecision(t *testing.T, label string, decision *robotsDecision, deferred, allowed bool) {
	t.Helper()
	if decision == nil {
		t.Fatalf("%s: decision 不应为 nil", label)
	}
	if decision.Deferred != deferred {
		t.Fatalf("%s: Deferred = %v, 期望 %v（decision=%+v）", label, decision.Deferred, deferred, decision)
	}
	if decision.Allowed != allowed {
		t.Fatalf("%s: Allowed = %v, 期望 %v（decision=%+v）", label, decision.Allowed, allowed, decision)
	}
	if deferred {
		if decision.Reason == "" {
			t.Fatalf("%s: Deferred 为真时 Reason 不能为空", label)
		}
		if decision.MatchedLine != "" {
			t.Fatalf("%s: Deferred 判定不应命中具体规则，MatchedLine = %q", label, decision.MatchedLine)
		}
	}
}

// TestRobotsHTTPStatusSemantics 覆盖 200 / 404 / 410 / 429 / 500 / 503 六种响应。
// 429 与 5xx 必须产出 deferred（Allowed=false 且 Reason 非空），4xx（除 429）按
// RFC 9309 §2.3.1 视为无 robots 限制；并分别校验 fetchRobots 原始判定与经
// lookup() 返回的判定，后者正是丢弃 Deferred/Reason 的 Bug 所在路径。
func TestRobotsHTTPStatusSemantics(t *testing.T) {
	cases := []struct {
		name         string
		status       int
		body         string
		wantDeferred bool
		wantAllowed  bool
	}{
		{
			name:        "200 正常规则不延迟",
			status:      http.StatusOK,
			body:        "User-agent: *\nDisallow: /private\n",
			wantAllowed: true,
		},
		{
			name:        "404 视为无 robots 限制",
			status:      http.StatusNotFound,
			body:        "<html>not found</html>",
			wantAllowed: true,
		},
		{
			name:        "410 视为无 robots 限制",
			status:      http.StatusGone,
			body:        "gone",
			wantAllowed: true,
		},
		{
			name:         "429 限流必须暂缓抓取",
			status:       http.StatusTooManyRequests,
			body:         "User-agent: *\nDisallow: /\n",
			wantDeferred: true,
		},
		{
			name:         "500 服务端错误必须暂缓抓取",
			status:       http.StatusInternalServerError,
			body:         "boom",
			wantDeferred: true,
		},
		{
			name:         "503 服务不可用必须暂缓抓取",
			status:       http.StatusServiceUnavailable,
			body:         "",
			wantDeferred: true,
		},
		{
			// 即使 5xx 响应体里恰好带了 Disallow，也不能当作规则解析。
			name:         "503 且响应体含 Disallow 仍按暂缓处理",
			status:       http.StatusServiceUnavailable,
			body:         "User-agent: *\nDisallow: /\n",
			wantDeferred: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, target := robotsFixture(t, tc.status, tc.body)
			origin := target.Scheme + "://" + target.Host

			// 第一层：fetchRobots 自身语义。
			raw, _, _, err := newRobotsCache().fetchRobots(context.Background(), e, origin, target)
			if err != nil {
				t.Fatalf("fetchRobots 返回 error: %v", err)
			}
			assertRobotsDecision(t, "fetchRobots", raw, tc.wantDeferred, tc.wantAllowed)

			// 第二层：lookup 必须原样带出 Deferred/Reason/Status。
			got, err := newRobotsCache().lookup(context.Background(), e, target)
			if err != nil {
				t.Fatalf("lookup 返回 error: %v", err)
			}
			assertRobotsDecision(t, "lookup", got, tc.wantDeferred, tc.wantAllowed)
			if got.Status != tc.status {
				t.Fatalf("lookup: Status = %d, 期望 %d", got.Status, tc.status)
			}
			if !tc.wantDeferred && got.Reason != "" {
				t.Fatalf("lookup: 非延迟判定不应带 Reason, 实际 %q", got.Reason)
			}
		})
	}
}

// TestRobotsNormalRulesStillApply 确认修好延迟短路后，200 场景仍按路径规则判定，
// 不会因为新增的优先检查把正常 robots.txt 一律放行。
func TestRobotsNormalRulesStillApply(t *testing.T) {
	e, target := robotsFixture(t, http.StatusOK, "User-agent: *\nDisallow: /private\n")
	blocked, _ := url.Parse(target.Scheme + "://" + target.Host + "/private/secret")
	decision, err := newRobotsCache().lookup(context.Background(), e, blocked)
	if err != nil {
		t.Fatalf("lookup 返回 error: %v", err)
	}
	if decision.Deferred {
		t.Fatalf("200 robots.txt 不应延迟: %+v", decision)
	}
	if decision.Allowed {
		t.Fatalf("Disallow /private 应禁止 %s: %+v", blocked, decision)
	}
	if decision.MatchedLine == "" {
		t.Fatal("被禁止时应带命中规则原文")
	}
}

// TestRobotsUnreachableOriginIsDeferred 覆盖连接被拒（端口关闭）场景：
// 网络失败不得 fail-open，必须暂缓抓取且不返回 error。
func TestRobotsUnreachableOriginIsDeferred(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	origin := server.URL
	server.Close() // 监听关闭后该端口不再接受连接

	target, err := url.Parse(origin + "/page")
	if err != nil {
		t.Fatalf("解析目标 URL 失败: %v", err)
	}
	decision, err := newRobotsCache().lookup(context.Background(), newEngine(CrawlOptions{}), target)
	if err != nil {
		t.Fatalf("连接被拒不应视为抓取被取消: %v", err)
	}
	assertRobotsDecision(t, "连接被拒", decision, true, false)
	if decision.Status != 0 {
		t.Fatalf("网络错误时 Status 应为 0, 实际 %d", decision.Status)
	}
}

// TestRobotsTimeoutIsDeferred 覆盖超时场景：请求超时同样属于“暂不可判定”。
func TestRobotsTimeoutIsDeferred(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // 挂起到客户端超时取消
	}))
	t.Cleanup(server.Close)

	target, err := url.Parse(server.URL + "/page")
	if err != nil {
		t.Fatalf("解析目标 URL 失败: %v", err)
	}
	e := newEngine(CrawlOptions{RequestTimeout: 150 * time.Millisecond})
	decision, err := newRobotsCache().lookup(context.Background(), e, target)
	if err != nil {
		t.Fatalf("robots 请求超时不应视为抓取被取消: %v", err)
	}
	assertRobotsDecision(t, "连接超时", decision, true, false)
}

// TestRobotsBodyReadFailureIsDeferred 覆盖“拿到状态行但响应体读取失败”：
// 规则无法判定，同样必须暂缓而不是放行。
func TestRobotsBodyReadFailureIsDeferred(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", "64")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "User-agent: *\n") // 短于声明长度，读取得到 unexpected EOF
	}))
	t.Cleanup(server.Close)

	target, err := url.Parse(server.URL + "/page")
	if err != nil {
		t.Fatalf("解析目标 URL 失败: %v", err)
	}
	decision, err := newRobotsCache().lookup(context.Background(), newEngine(CrawlOptions{}), target)
	if err != nil {
		t.Fatalf("读取失败不应视为抓取被取消: %v", err)
	}
	assertRobotsDecision(t, "响应体读取失败", decision, true, false)
}

// TestRobotsDeferredIsCachedPerOrigin 确认延迟判定同样被源站级缓存复用：
// 5xx 不会在每次 lookup 时重新请求，也不会退化成放行。
func TestRobotsDeferredIsCachedPerOrigin(t *testing.T) {
	var hits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)

	target, err := url.Parse(server.URL + "/page")
	if err != nil {
		t.Fatalf("解析目标 URL 失败: %v", err)
	}
	cache := newRobotsCache()
	e := newEngine(CrawlOptions{})
	for i := 0; i < 3; i++ {
		decision, err := cache.lookup(context.Background(), e, target)
		if err != nil {
			t.Fatalf("第 %d 次 lookup 返回 error: %v", i+1, err)
		}
		assertRobotsDecision(t, "缓存复用", decision, true, false)
	}
	if hits != 1 {
		t.Fatalf("robots.txt 只应请求一次, 实际 %d 次", hits)
	}
}

// TestCrawlSkipsOriginWhenRobotsDeferred 走完整抓取链路（queue → fetch →
// robots.lookup），确认 5xx 的 robots.txt 会产出 robots_deferred 跳过记录，
// 且目标页从未被请求 —— 即 fetch.go 的消费方保护真正生效。
func TestCrawlSkipsOriginWhenRobotsDeferred(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/robots.txt":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/a":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<html><head><title>A</title></head><body>ok</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
	result, err := Crawl(context.Background(), scope, CrawlOptions{
		Seeds:          []string{server.URL + "/a"},
		MaxPages:       3,
		RequestTimeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("抓取不应整体失败: %v", err)
	}

	mu.Lock()
	aHits := hits["/a"]
	mu.Unlock()
	if aHits != 0 {
		t.Fatalf("robots.txt 5xx 时目标页仍被请求了 %d 次", aHits)
	}

	deferred := false
	for _, skip := range result.Skipped {
		if skip.Reason != "robots_deferred" || !strings.HasSuffix(skip.URL, "/a") {
			continue
		}
		deferred = true
		if skip.Detail == "" {
			t.Fatal("robots_deferred 跳过记录应带原因说明")
		}
	}
	if !deferred {
		t.Fatalf("缺少 robots_deferred 跳过记录: %+v", result.Skipped)
	}
}

// TestRobotsContextCancelStillReturnsError 确认主动取消仍按取消处理，
// 不会被误判成“延迟抓取”而掩盖上层的中断信号。
func TestRobotsContextCancelStillReturnsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "User-agent: *\n")
	}))
	t.Cleanup(server.Close)

	target, err := url.Parse(server.URL + "/page")
	if err != nil {
		t.Fatalf("解析目标 URL 失败: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newRobotsCache().lookup(ctx, newEngine(CrawlOptions{}), target); err == nil {
		t.Fatal("主动取消应返回 context 取消错误")
	}
}
