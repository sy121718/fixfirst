package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/bing"
	"mygo-seo/internal/providers/clicky"
	"mygo-seo/internal/providers/google"
	"mygo-seo/internal/providers/simpleanalytics"
	"mygo-seo/internal/store"
)

// TestSimpleAnalyticsSourceNameMatchesContract 确保提供方标识与冻结契约的 simple-analytics 一致。
func TestSimpleAnalyticsSourceNameMatchesContract(t *testing.T) {
	if providers.SimpleAnalyticsSource != "simple-analytics" {
		t.Fatalf("提供方标识 = %q，期望契约名 simple-analytics", providers.SimpleAnalyticsSource)
	}
	registry := contracts.NewRegistry()
	spec, ok := registry.Lookup("cli.analytics.simple-analytics.report")
	if !ok {
		t.Fatal("契约中应存在 analytics simple-analytics report")
	}
	if spec.ID != "cli.analytics.simple-analytics.report" {
		t.Fatalf("契约 ID 不符: %s", spec.ID)
	}
}

// t03Server 启动一个测试替身 HTTP 服务，测试结束时自动关闭。
func t03Server(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

// t03WriteJSON 输出测试替身响应。
func t03WriteJSON(t *testing.T, w http.ResponseWriter, status int, value any) {
	t.Helper()
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Errorf("写入测试响应失败: %v", err)
	}
}

// t03StaticToken 是固定访问令牌的 TokenStore 替身。
type t03StaticToken struct {
	token string
}

// AccessToken 返回固定令牌。
func (s t03StaticToken) AccessToken(context.Context, int64) (string, error) {
	return s.token, nil
}

// Refresh 对固定令牌替身不做任何事。
func (s t03StaticToken) Refresh(context.Context, int64) error {
	return nil
}

// t03Fetch 调用提供方并返回结果；意外错误直接失败。
func t03Fetch(t *testing.T, p providers.Provider, scope contracts.Scope, input string) providers.Dataset {
	t.Helper()
	ds, err := p.Fetch(context.Background(), scope, json.RawMessage(input))
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	return ds
}

// t03Date 解析 YYYY-MM-DD 日期。
func t03Date(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		t.Fatalf("解析日期 %q 失败: %v", value, err)
	}
	return parsed
}

// TestMissingIsNotZero 验证缺凭据返回 dependency_missing、空结果返回 empty，
// 且上游缺失的指标不被写成 0。
func TestMissingIsNotZero(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "t03-missing")
	scope := siteScope(ws, site)
	ctx := context.Background()

	missing := []struct {
		name  string
		p     providers.Provider
		input string
	}{
		{"gsc", google.NewGSC(google.GSCConfig{}), `{"kind":"search"}`},
		{"ga4", google.NewGA4(google.GA4Config{}), `{"kind":"landing-pages"}`},
		{"bing", bing.New(bing.Config{}), `{"kind":"traffic","siteUrl":"example.com"}`},
		{"clicky", clicky.New(clicky.Config{}), `{"type":"pages"}`},
		{"simpleanalytics", simpleanalytics.New(simpleanalytics.Config{}), `{"hostname":"example.com"}`},
	}
	for _, c := range missing {
		t.Run(c.name, func(t *testing.T) {
			ds, err := c.p.Fetch(ctx, scope, json.RawMessage(c.input))
			if err != nil {
				t.Fatalf("缺凭据应返回 dependency_missing 而不是错误: %v", err)
			}
			if ds.Status != contracts.StatusDependencyMissing {
				t.Fatalf("状态 = %q，期望 dependency_missing", ds.Status)
			}
			if len(ds.Rows) != 0 {
				t.Fatalf("缺凭据不得伪造行，得到 %d 行", len(ds.Rows))
			}
			if len(ds.Warnings) == 0 {
				t.Fatalf("缺凭据必须给出警告说明")
			}
		})
	}

	t.Run("empty_response", func(t *testing.T) {
		srv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
			t03WriteJSON(t, w, http.StatusOK, map[string]any{"rows": []any{}})
		})
		gsc := google.NewGSC(google.GSCConfig{
			BaseURL:      srv.URL,
			Property:     "sc-domain:example.com",
			TokenStore:   t03StaticToken{token: "token-a"},
			ConnectionID: 1,
		})
		ds := t03Fetch(t, gsc, scope, `{"kind":"search"}`)
		if ds.Status != contracts.StatusEmpty {
			t.Fatalf("空结果状态 = %q，期望 empty", ds.Status)
		}
		if len(ds.Rows) != 0 {
			t.Fatalf("空结果行数 = %d，期望 0", len(ds.Rows))
		}
	})

	t.Run("missing_metric_is_not_zero", func(t *testing.T) {
		srv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
			t03WriteJSON(t, w, http.StatusOK, map[string]any{
				"rows": []any{
					map[string]any{
						"keys":        []string{"full", "https://example.com/a"},
						"clicks":      3,
						"impressions": 10,
						"ctr":         0.3,
						"position":    2,
					},
					map[string]any{
						"keys":   []string{"partial", "https://example.com/b"},
						"clicks": 1,
					},
				},
			})
		})
		gsc := google.NewGSC(google.GSCConfig{
			BaseURL:      srv.URL,
			Property:     "sc-domain:example.com",
			TokenStore:   t03StaticToken{token: "token-a"},
			ConnectionID: 1,
		})
		ds := t03Fetch(t, gsc, scope, `{"kind":"search"}`)
		if len(ds.Rows) != 2 {
			t.Fatalf("行数 = %d，期望 2", len(ds.Rows))
		}
		if got := ds.Rows[0].Metrics["impressions"]; got != 10 {
			t.Fatalf("第一行 impressions = %v，期望 10", got)
		}
		for _, name := range []string{"impressions", "ctr", "position"} {
			if _, ok := ds.Rows[1].Metrics[name]; ok {
				t.Fatalf("缺失指标 %s 不应被写成 %v", name, ds.Rows[1].Metrics[name])
			}
		}
		if ds.Status != contracts.StatusPartial {
			t.Fatalf("缺指标行状态 = %q，期望 partial", ds.Status)
		}
		if len(ds.Warnings) == 0 {
			t.Fatalf("缺指标行必须给出警告")
		}
	})
}

// TestRefreshSingleFlight 验证同一连接并发刷新只发出一次令牌请求。
func TestRefreshSingleFlight(t *testing.T) {
	var hits int32
	tokenSrv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		time.Sleep(40 * time.Millisecond)
		t03WriteJSON(t, w, http.StatusOK, map[string]any{
			"access_token": "tok-1",
			"expires_in":   3600,
		})
	})

	var clockMu sync.Mutex
	current := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return current
	}
	tokens := providers.NewOAuthTokenStore(providers.OAuthTokenConfig{
		Endpoint: tokenSrv.URL,
		HTTP:     tokenSrv.Client(),
		Now:      clock,
		Credentials: func(connectionID int64) (providers.OAuthCredentials, bool) {
			if connectionID != 7 && connectionID != 8 {
				return providers.OAuthCredentials{}, false
			}
			return providers.OAuthCredentials{
				ClientID:     "client",
				ClientSecret: "secret",
				RefreshToken: "refresh",
			}, true
		},
	})

	const workers = 16
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errCh <- tokens.Refresh(context.Background(), 7)
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("并发刷新失败: %v", err)
		}
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("并发刷新请求数 = %d，期望 1", got)
	}

	token, err := tokens.AccessToken(context.Background(), 7)
	if err != nil || token != "tok-1" {
		t.Fatalf("缓存令牌 = %q (%v)，期望 tok-1", token, err)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("缓存命中仍发起请求，请求数 = %d", got)
	}

	// 另一个连接独立刷新一次。
	var wg2 sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			_ = tokens.Refresh(context.Background(), 8)
		}()
	}
	wg2.Wait()
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("第二个连接的刷新请求数 = %d，期望总计 2", got)
	}

	// 令牌过期后并发取值仍只刷新一次。
	clockMu.Lock()
	current = current.Add(2 * time.Hour)
	clockMu.Unlock()
	var wg3 sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg3.Add(1)
		go func() {
			defer wg3.Done()
			_, _ = tokens.AccessToken(context.Background(), 7)
		}()
	}
	wg3.Wait()
	if got := atomic.LoadInt32(&hits); got != 3 {
		t.Fatalf("过期后并发刷新请求数 = %d，期望总计 3", got)
	}

	// 未知连接不发起网络请求，直接返回 dependency_missing。
	wantCode(t, tokens.Refresh(context.Background(), 99), providers.CodeDependencyMissing)

	// 刷新被拒绝时，所有等待者拿到 auth_expired，且只请求一次。
	var rejectHits int32
	rejectSrv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&rejectHits, 1)
		time.Sleep(20 * time.Millisecond)
		t03WriteJSON(t, w, http.StatusUnauthorized, map[string]any{"error": "invalid_grant"})
	})
	rejectStore := providers.NewOAuthTokenStore(providers.OAuthTokenConfig{
		Endpoint: rejectSrv.URL,
		HTTP:     rejectSrv.Client(),
		Credentials: func(int64) (providers.OAuthCredentials, bool) {
			return providers.OAuthCredentials{ClientID: "c", ClientSecret: "s", RefreshToken: "r"}, true
		},
	})
	var wg4 sync.WaitGroup
	rejectErrCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg4.Add(1)
		go func() {
			defer wg4.Done()
			rejectErrCh <- rejectStore.Refresh(context.Background(), 1)
		}()
	}
	wg4.Wait()
	close(rejectErrCh)
	for err := range rejectErrCh {
		wantCode(t, err, providers.CodeAuthExpired)
	}
	if got := atomic.LoadInt32(&rejectHits); got != 1 {
		t.Fatalf("被拒刷新请求数 = %d，期望 1", got)
	}
}

// TestWrongProperty 验证属性不匹配与上游 HTTP 错误的显式分类。
func TestWrongProperty(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "t03-property")
	scope := siteScope(ws, site)
	ctx := context.Background()

	var hits int32
	okSrv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		t03WriteJSON(t, w, http.StatusOK, map[string]any{"rows": []any{}})
	})
	gsc := google.NewGSC(google.GSCConfig{
		BaseURL:      okSrv.URL,
		Property:     "sc-domain:example.com",
		TokenStore:   t03StaticToken{token: "token-a"},
		ConnectionID: 1,
	})

	_, err := gsc.Fetch(ctx, scope, json.RawMessage(`{"kind":"search","property":"https://other.example/"}`))
	wantCode(t, err, providers.CodeWrongProperty)
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Fatalf("属性不匹配仍访问了上游，请求数 = %d", got)
	}

	_, err = gsc.Fetch(ctx, scope, json.RawMessage(`{"kind":"inspection","url":"https://other.example/page"}`))
	wantCode(t, err, providers.CodeWrongProperty)

	ga4 := google.NewGA4(google.GA4Config{
		BaseURL:      okSrv.URL,
		Property:     "111",
		TokenStore:   t03StaticToken{token: "token-a"},
		ConnectionID: 1,
	})
	_, err = ga4.Fetch(ctx, scope, json.RawMessage(`{"kind":"landing-pages","property":"properties/222"}`))
	wantCode(t, err, providers.CodeWrongProperty)

	statusCases := []struct {
		name   string
		status int
		code   string
	}{
		{"unauthorized", http.StatusUnauthorized, providers.CodeAuthExpired},
		{"forbidden", http.StatusForbidden, providers.CodeAccessDenied},
		{"rate_limited", http.StatusTooManyRequests, providers.CodeRateLimited},
	}
	for _, tc := range statusCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("retry-after", "30")
				t03WriteJSON(t, w, tc.status, map[string]any{"error": map[string]string{"message": "denied"}})
			})
			provider := google.NewGSC(google.GSCConfig{
				BaseURL:      srv.URL,
				Property:     "sc-domain:example.com",
				TokenStore:   t03StaticToken{token: "token-a"},
				ConnectionID: 1,
			})
			_, err := provider.Fetch(ctx, scope, json.RawMessage(`{"kind":"search"}`))
			wantCode(t, err, tc.code)
		})
	}

	t.Run("timeout", func(t *testing.T) {
		slow := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
			t03WriteJSON(t, w, http.StatusOK, map[string]any{"rows": []any{}})
		})
		provider := google.NewGSC(google.GSCConfig{
			BaseURL:      slow.URL,
			Property:     "sc-domain:example.com",
			TokenStore:   t03StaticToken{token: "token-a"},
			ConnectionID: 1,
			HTTP:         &http.Client{Timeout: 30 * time.Millisecond},
		})
		_, err := provider.Fetch(ctx, scope, json.RawMessage(`{"kind":"search"}`))
		wantCode(t, err, providers.CodeTimeout)
	})
}

// TestPagination 验证 GSC startRow 与 GA4 offset/limit 的分页行为。
func TestPagination(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "t03-pagination")
	scope := siteScope(ws, site)

	t.Run("gsc_start_row", func(t *testing.T) {
		fixture := []map[string]any{
			{"keys": []string{"q1", "https://example.com/1"}, "clicks": 1, "impressions": 10, "ctr": 0.1, "position": 1},
			{"keys": []string{"q2", "https://example.com/2"}, "clicks": 2, "impressions": 20, "ctr": 0.1, "position": 2},
			{"keys": []string{"q3", "https://example.com/3"}, "clicks": 3, "impressions": 30, "ctr": 0.1, "position": 3},
			{"keys": []string{"q4", "https://example.com/4"}, "clicks": 4, "impressions": 40, "ctr": 0.1, "position": 4},
			{"keys": []string{"q5", "https://example.com/5"}, "clicks": 5, "impressions": 50, "ctr": 0.1, "position": 5},
		}
		var mu sync.Mutex
		var offsets []int
		srv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				StartRow int `json:"startRow"`
				RowLimit int `json:"rowLimit"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("解析分页请求失败: %v", err)
			}
			mu.Lock()
			offsets = append(offsets, body.StartRow)
			mu.Unlock()
			end := body.StartRow + body.RowLimit
			if body.StartRow > len(fixture) {
				body.StartRow = len(fixture)
			}
			if end > len(fixture) {
				end = len(fixture)
			}
			t03WriteJSON(t, w, http.StatusOK, map[string]any{"rows": fixture[body.StartRow:end]})
		})
		gsc := google.NewGSC(google.GSCConfig{
			BaseURL:      srv.URL,
			Property:     "sc-domain:example.com",
			TokenStore:   t03StaticToken{token: "token-a"},
			ConnectionID: 1,
			PageSize:     2,
		})
		ds := t03Fetch(t, gsc, scope, `{"kind":"search","rowLimit":10}`)
		if len(ds.Rows) != 5 {
			t.Fatalf("GSC 分页行数 = %d，期望 5", len(ds.Rows))
		}
		mu.Lock()
		defer mu.Unlock()
		if len(offsets) != 3 || offsets[0] != 0 || offsets[1] != 2 || offsets[2] != 4 {
			t.Fatalf("GSC startRow 序列 = %v，期望 [0 2 4]", offsets)
		}
		if got := ds.Rows[4].Keys[0]; got != "q5" {
			t.Fatalf("最后一行 key = %q，期望 q5", got)
		}
		if ds.Status != contracts.StatusComplete {
			t.Fatalf("GSC 分页状态 = %q，期望 complete", ds.Status)
		}
	})

	t.Run("ga4_offset_limit", func(t *testing.T) {
		fixture := []string{"1", "2", "3", "4", "5"}
		var mu sync.Mutex
		var offsets []int
		srv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Limit  int `json:"limit"`
				Offset int `json:"offset"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("解析 GA4 分页请求失败: %v", err)
			}
			mu.Lock()
			offsets = append(offsets, body.Offset)
			mu.Unlock()
			start := body.Offset
			if start > len(fixture) {
				start = len(fixture)
			}
			end := start + body.Limit
			if end > len(fixture) {
				end = len(fixture)
			}
			rows := make([]map[string]any, 0, end-start)
			for _, value := range fixture[start:end] {
				rows = append(rows, map[string]any{
					"dimensionValues": []map[string]string{{"value": "/p" + value}},
					"metricValues":    []map[string]string{{"value": value}},
				})
			}
			t03WriteJSON(t, w, http.StatusOK, map[string]any{
				"rowCount":         len(fixture),
				"dimensionHeaders": []map[string]string{{"name": "page"}},
				"metricHeaders":    []map[string]string{{"name": "sessions"}},
				"rows":             rows,
			})
		})
		ga4 := google.NewGA4(google.GA4Config{
			BaseURL:      srv.URL,
			Property:     "123",
			TokenStore:   t03StaticToken{token: "token-a"},
			ConnectionID: 1,
			PageSize:     2,
		})
		ds := t03Fetch(t, ga4, scope, `{"kind":"report","dimensions":["page"],"metrics":["sessions"],"limit":10}`)
		if len(ds.Rows) != 5 {
			t.Fatalf("GA4 分页行数 = %d，期望 5", len(ds.Rows))
		}
		mu.Lock()
		defer mu.Unlock()
		if len(offsets) != 3 || offsets[0] != 0 || offsets[1] != 2 || offsets[2] != 4 {
			t.Fatalf("GA4 offset 序列 = %v，期望 [0 2 4]", offsets)
		}
	})
}

// TestDateTimezone 验证 GSC 边界日按 America/Los_Angeles 计算，
// 且报告日期窗口与采集时间分开保存。
func TestDateTimezone(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("加载 GSC 时区失败: %v", err)
	}

	now := time.Date(2026, 11, 19, 3, 0, 0, 0, time.UTC) // 洛杉矶 2026-11-18 19:00
	r, err := google.FinalDateRange(28, now, loc)
	if err != nil {
		t.Fatalf("计算日期窗口失败: %v", err)
	}
	if r.EndDate != "2026-11-14" {
		t.Fatalf("边界日 endDate = %s，期望 2026-11-14（洛杉矶日期减 4 天）", r.EndDate)
	}
	if r.StartDate != "2026-10-18" {
		t.Fatalf("28 天窗口 startDate = %s，期望 2026-10-18", r.StartDate)
	}

	// UTC 已进入次日，但洛杉矶仍是前一天，窗口不得提前一天。
	later := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	rLater, err := google.FinalDateRange(28, later, loc)
	if err != nil {
		t.Fatalf("计算次日窗口失败: %v", err)
	}
	if rLater.EndDate != "2026-11-15" {
		t.Fatalf("跨时区 endDate = %s，期望 2026-11-15", rLater.EndDate)
	}

	resetDB(t)
	ws, site := seedSite(t, "t03-dates")
	scope := siteScope(ws, site)
	ctx := context.Background()

	srv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
		t03WriteJSON(t, w, http.StatusOK, map[string]any{"rows": []any{}})
	})
	gsc := google.NewGSC(google.GSCConfig{
		BaseURL:      srv.URL,
		Property:     "sc-domain:example.com",
		TokenStore:   t03StaticToken{token: "token-a"},
		ConnectionID: 1,
		Now:          func() time.Time { return now },
		Location:     loc,
	})
	ds := t03Fetch(t, gsc, scope, `{"kind":"search","rowLimit":1}`)
	if ds.Range != r {
		t.Fatalf("数据集窗口 = %+v，期望 %+v", ds.Range, r)
	}
	if !ds.ObservedAt.Equal(now) {
		t.Fatalf("观测时间 = %v，期望 %v", ds.ObservedAt, now)
	}

	id, err := testStore.SaveCollection(ctx, scope, store.Collection{
		Provider:   ds.Source,
		Kind:       "search",
		Source:     ds.Source,
		Status:     ds.Status,
		RangeStart: t03Date(t, ds.Range.StartDate),
		RangeEnd:   t03Date(t, ds.Range.EndDate),
		Dimensions: ds.Dimensions,
		ObservedAt: ds.ObservedAt,
		Warnings:   ds.Warnings,
	}, []store.CollectionRow{
		{Keys: []string{"q", "https://example.com/a"}, Metrics: map[string]float64{"clicks": 1, "impressions": 5}},
	})
	if err != nil {
		t.Fatalf("保存集合失败: %v", err)
	}
	loaded, err := testStore.GetCollection(ctx, scope, id)
	if err != nil {
		t.Fatalf("读取集合失败: %v", err)
	}
	if got := loaded.RangeEnd.Format("2006-01-02"); got != "2026-11-14" {
		t.Fatalf("持久化报告日期 = %s，期望 2026-11-14", got)
	}
	if !loaded.ObservedAt.Equal(now) {
		t.Fatalf("持久化观测时间 = %v，期望 %v", loaded.ObservedAt, now)
	}
	if !loaded.RangeEnd.Before(loaded.ObservedAt) {
		t.Fatalf("报告日期 %v 必须早于采集时间 %v", loaded.RangeEnd, loaded.ObservedAt)
	}

	// 站点隔离：其他站点读不到该集合。
	otherWS, otherSite := seedSite(t, "t03-dates-other")
	if _, err := testStore.GetCollection(ctx, siteScope(otherWS, otherSite), id); err == nil {
		t.Fatalf("跨站点读取集合应失败")
	}

	// 非法日期顺序显式失败。
	_, err = gsc.Fetch(ctx, scope, json.RawMessage(`{"kind":"search","startDate":"2026-11-20","endDate":"2026-11-01"}`))
	wantCode(t, err, providers.CodeInvalidInput)
	_, err = gsc.Fetch(ctx, scope, json.RawMessage(`{"kind":"search","startDate":"2026-13-01","endDate":"2026-11-01"}`))
	wantCode(t, err, providers.CodeInvalidInput)
}

// TestGA4LandingPagesContract 验证保留上游固定 landing-pages 行为：
// 维度、指标、渠道过滤、排序与分页参数固定，任意维度必须显式声明。
func TestGA4LandingPagesContract(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "t03-ga4")
	scope := siteScope(ws, site)
	ctx := context.Background()

	var mu sync.Mutex
	var captured map[string]any
	var capturedAuth string
	srv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/properties/123:runReport" {
			t.Errorf("GA4 请求路径 = %s", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("解析 GA4 请求失败: %v", err)
		}
		mu.Lock()
		captured = body
		capturedAuth = r.Header.Get("authorization")
		mu.Unlock()
		t03WriteJSON(t, w, http.StatusOK, map[string]any{
			"rowCount":         3,
			"dimensionHeaders": []map[string]string{{"name": "landingPage"}},
			"metricHeaders": []map[string]string{
				{"name": "sessions"},
				{"name": "totalUsers"},
				{"name": "engagedSessions"},
				{"name": "keyEvents"},
			},
			"rows": []map[string]any{
				{
					"dimensionValues": []map[string]string{{"value": "/a"}},
					"metricValues": []map[string]string{
						{"value": "12"}, {"value": "10"}, {"value": "7"}, {"value": "3"},
					},
				},
				{
					"dimensionValues": []map[string]string{{"value": "/b"}},
					"metricValues": []map[string]string{
						{"value": "4"}, {"value": "4"},
					},
				},
				{
					"dimensionValues": []map[string]string{{"value": "/c"}},
					"metricValues": []map[string]string{
						{"value": "1"}, {"value": "1"}, {"value": "0"}, {"value": "0"},
					},
				},
			},
		})
	})
	ga4 := google.NewGA4(google.GA4Config{
		BaseURL:      srv.URL,
		Property:     "123",
		TokenStore:   t03StaticToken{token: "t03-token"},
		ConnectionID: 1,
	})
	ds := t03Fetch(t, ga4, scope, `{"kind":"landing-pages"}`)

	mu.Lock()
	defer mu.Unlock()
	if captured == nil {
		t.Fatalf("未捕获 GA4 请求")
	}
	if capturedAuth != "Bearer t03-token" {
		t.Fatalf("GA4 鉴权头 = %q", capturedAuth)
	}
	dims, _ := captured["dimensions"].([]any)
	if len(dims) != 1 {
		t.Fatalf("GA4 维度数量 = %d，期望 1", len(dims))
	}
	if name, _ := dims[0].(map[string]any)["name"].(string); name != "landingPage" {
		t.Fatalf("GA4 固定维度 = %q，期望 landingPage", name)
	}
	metrics, _ := captured["metrics"].([]any)
	wantMetrics := []string{"sessions", "totalUsers", "engagedSessions", "keyEvents"}
	if len(metrics) != len(wantMetrics) {
		t.Fatalf("GA4 指标数量 = %d，期望 %d", len(metrics), len(wantMetrics))
	}
	for i, want := range wantMetrics {
		got, _ := metrics[i].(map[string]any)["name"].(string)
		if got != want {
			t.Fatalf("GA4 指标[%d] = %q，期望 %q", i, got, want)
		}
	}
	filter, _ := captured["dimensionFilter"].(map[string]any)["filter"].(map[string]any)
	if filter["fieldName"] != "sessionDefaultChannelGroup" {
		t.Fatalf("GA4 过滤字段 = %v", filter["fieldName"])
	}
	if value, _ := filter["stringFilter"].(map[string]any)["value"].(string); value != "Organic Search" {
		t.Fatalf("GA4 渠道过滤 = %q，期望 Organic Search", value)
	}
	order, _ := captured["orderBys"].([]any)
	if len(order) != 1 {
		t.Fatalf("GA4 排序数量 = %d", len(order))
	}
	if metricName, _ := order[0].(map[string]any)["metric"].(map[string]any)["metricName"].(string); metricName != "sessions" {
		t.Fatalf("GA4 排序指标 = %q", metricName)
	}
	if desc, _ := order[0].(map[string]any)["desc"].(bool); !desc {
		t.Fatalf("GA4 排序应为降序")
	}
	if limit, _ := captured["limit"].(float64); limit != 1000 {
		t.Fatalf("GA4 默认 limit = %v，期望 1000", limit)
	}

	if ds.Source != providers.GA4Source {
		t.Fatalf("数据源 = %q", ds.Source)
	}
	if len(ds.Dimensions) != 1 || ds.Dimensions[0] != "landingPage" {
		t.Fatalf("数据集维度 = %v", ds.Dimensions)
	}
	if len(ds.Rows) != 3 {
		t.Fatalf("GA4 行数 = %d，期望 3", len(ds.Rows))
	}
	if got := ds.Rows[0].Metrics["keyEvents"]; got != 3 {
		t.Fatalf("第一行 keyEvents = %v，期望 3", got)
	}
	for _, name := range []string{"engagedSessions", "keyEvents"} {
		if _, ok := ds.Rows[1].Metrics[name]; ok {
			t.Fatalf("缺失指标 %s 不应被写成 %v", name, ds.Rows[1].Metrics[name])
		}
	}
	if ds.Status != contracts.StatusPartial {
		t.Fatalf("缺指标状态 = %q，期望 partial", ds.Status)
	}
	if len(ds.Warnings) == 0 {
		t.Fatalf("缺指标必须给出警告")
	}

	// 任意维度必须显式声明，不能借助固定 landing-pages 契约隐式读取。
	_, err := ga4.Fetch(ctx, scope, json.RawMessage(`{"kind":"report"}`))
	wantCode(t, err, providers.CodeInvalidInput)
}

// TestGSCDynamicProperty 验证未固定属性时按请求属性读取，
// 固定属性时仍拒绝跨属性请求；这是桌面切换 GSC 属性的前提。
func TestGSCDynamicProperty(t *testing.T) {
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
	var gotPath string
	srv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		t03WriteJSON(t, w, http.StatusOK, map[string]any{"rows": []any{}})
	})
	gsc := google.NewGSC(google.GSCConfig{
		BaseURL:    srv.URL,
		TokenStore: t03StaticToken{token: "token-a"},
	})
	ds, err := gsc.Fetch(context.Background(), scope, json.RawMessage(
		`{"kind":"search","property":"https://example.com/","startDate":"2026-11-01","endDate":"2026-11-10"}`))
	if err != nil {
		t.Fatalf("未固定属性时应按请求属性读取: %v", err)
	}
	if ds.Status != contracts.StatusEmpty && ds.Status != contracts.StatusComplete {
		t.Fatalf("状态 = %q，期望 empty 或 complete", ds.Status)
	}
	if gotPath != "/sites/https:%2F%2Fexample.com%2F/searchAnalytics/query" {
		t.Fatalf("请求路径 = %q，未使用请求属性", gotPath)
	}

	fixed := google.NewGSC(google.GSCConfig{
		BaseURL:    srv.URL,
		Property:   "sc-domain:example.com",
		TokenStore: t03StaticToken{token: "token-a"},
	})
	_, err = fixed.Fetch(context.Background(), scope, json.RawMessage(
		`{"kind":"search","property":"https://other.example/","startDate":"2026-11-01","endDate":"2026-11-10"}`))
	wantCode(t, err, providers.CodeWrongProperty)
}

// TestGA4DynamicProperty 验证未固定属性时按请求属性读取，
// 固定属性时仍拒绝跨属性请求。
func TestGA4DynamicProperty(t *testing.T) {
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
	var gotPath string
	srv := t03Server(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		t03WriteJSON(t, w, http.StatusOK, map[string]any{
			"dimensionHeaders": []any{map[string]string{"name": "landingPage"}},
			"metricHeaders":    []any{map[string]string{"name": "sessions"}},
			"rows":             []any{},
		})
	})
	ga4 := google.NewGA4(google.GA4Config{BaseURL: srv.URL, TokenStore: t03StaticToken{token: "token-a"}})
	_, err := ga4.Fetch(context.Background(), scope, json.RawMessage(
		`{"kind":"report","property":"properties/123","dimensions":["landingPage"],"metrics":["sessions"],"startDate":"2026-11-01","endDate":"2026-11-10"}`))
	if err != nil {
		t.Fatalf("未固定属性时应按请求属性读取: %v", err)
	}
	if gotPath != "/v1beta/properties/123:runReport" {
		t.Fatalf("请求路径 = %q，未使用请求属性", gotPath)
	}

	fixed := google.NewGA4(google.GA4Config{
		BaseURL: srv.URL, Property: "properties/999",
		TokenStore: t03StaticToken{token: "token-a"},
	})
	_, err = fixed.Fetch(context.Background(), scope, json.RawMessage(
		`{"kind":"report","property":"properties/123","dimensions":["landingPage"],"metrics":["sessions"],"startDate":"2026-11-01","endDate":"2026-11-10"}`))
	wantCode(t, err, providers.CodeWrongProperty)
}
