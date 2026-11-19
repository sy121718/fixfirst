package ui

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/providers"
)

type liveSearchTransport func(*http.Request) (*http.Response, error)

func (f liveSearchTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 所有授权和配置均为临时目录中的虚构值，所有 HTTP 都由内存 transport 响应。
func newLiveSearchFixture(t *testing.T) (*liveDetailSearch, *localcfg.Store, Site, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MYGO_SEO_HOME", filepath.Join(home, "config"))
	t.Setenv("MYGO_SEARCH_FIXTURE_SECRET", "fixture-only")
	cfg, err := localcfg.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SaveSettings(localcfg.Settings{DefaultAccount: "unrelated-default", Auth: localcfg.AuthConfig{ClientID: "fixture-client", CredentialRef: "env:MYGO_SEARCH_FIXTURE_SECRET"}}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SaveTokens(localcfg.Tokens{AccessToken: "fixture-access-A", RefreshToken: "fixture-refresh-A"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "search.db")
	db, err := localdb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	src := NewLiveDetailSearch().(*liveDetailSearch)
	src.openDB = func() (*sql.DB, error) { return db, nil }
	src.http = &http.Client{Transport: liveSearchTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("只读缓存时不该发起 HTTP")
		return nil, nil
	})}
	site := Site{ID: 72, WorkspaceID: 53, Key: "https://demo.invalid/A/", Domain: "demo.invalid", Label: "虚构站点"}
	return src, cfg, site, path
}

func fakeLiveSearchHTTP(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func fullLiveSearchPage(n int) string {
	var b strings.Builder
	b.WriteString(`{"rows":[`)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"keys":["fixture-%d"],"clicks":1,"impressions":5,"ctr":0.2,"position":2}`, i)
	}
	b.WriteString(`]}`)
	return b.String()
}

func TestLiveSearchPinsWindowAndOfflineFailureKeepsLastSuccess(t *testing.T) {
	src, cfg, site, path := newLiveSearchFixture(t)
	ctx := context.Background()
	// 洛杉矶 3 月 7 日 23:59:59；第一页返回时跨到当地次日。
	start := time.Date(2026, 3, 8, 7, 59, 59, 0, time.UTC)
	now := start
	src.now = func() time.Time { return now }
	if _, ok, err := src.Cached(ctx, site, 7, "query", "", ""); ok || err != nil {
		t.Fatal(ok, err)
	}
	calls := 0
	failStatus := 0
	src.http.Transport = liveSearchTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer fixture-access-A" || !strings.Contains(r.URL.EscapedPath(), "https:%2F%2Fdemo.invalid%2FA%2F") {
			t.Fatal("请求丢失原始属性或授权")
		}
		var b struct {
			StartDate, EndDate string
			StartRow, RowLimit int
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		wantStart, wantEnd := "2026-02-25", "2026-03-03"
		if failStatus != 0 {
			wantStart, wantEnd = "2026-02-26", "2026-03-04"
		}
		if b.StartDate != wantStart || b.EndDate != wantEnd || b.StartRow != calls%2*1000 || b.RowLimit != 1000 {
			t.Fatalf("跨日翻页重算了范围或游标: %+v", b)
		}
		calls++
		now = start.Add(2 * time.Second)
		if b.StartRow == 0 {
			return fakeLiveSearchHTTP(200, fullLiveSearchPage(1000)), nil
		}
		if failStatus != 0 {
			return fakeLiveSearchHTTP(failStatus, `{"fixture":"error"}`), nil
		}
		return fakeLiveSearchHTTP(200, `{"rows":[{"keys":["fixture-last"],"ctr":0}]}`), nil
	})
	got, err := src.Refresh(ctx, site, 7, "query", "", "")
	if err != nil || calls != 2 || got.Start != "2026-02-25" || got.End != "2026-03-03" || !got.FetchedAt.Equal(start) || len(got.Rows) != 1001 {
		t.Fatalf("完整刷新: rows=%d range=%s..%s calls=%d err=%v", len(got.Rows), got.Start, got.End, calls, err)
	}
	for _, status := range []int{http.StatusTooManyRequests, http.StatusForbidden} {
		failStatus = status
		old, err := src.Refresh(ctx, site, 7, "query", "", "")
		code := providers.CodeRateLimited
		if status == http.StatusForbidden {
			code = providers.CodeAccessDenied
		}
		if !providers.HasCode(err, code) || !old.FetchedAt.Equal(start) || old.Start != got.Start || old.End != got.End || len(old.Rows) != 1001 || old.Partial {
			t.Fatalf("次日中途失败丢掉旧快照或误报日期: status=%d range=%s..%s err=%v", status, old.Start, old.End, err)
		}
	}
	db, _ := src.openDB()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := localdb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	restarted := NewLiveDetailSearch().(*liveDetailSearch)
	restarted.now = src.now
	restarted.openDB = func() (*sql.DB, error) { return reopened, nil }
	restarted.http = &http.Client{Transport: liveSearchTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("离线重启读取发了请求")
		return nil, nil
	})}
	// 即使授权需要更新、刷新令牌的配置已不可用，读缓存也不依赖 OAuth 客户端或网络。
	if err := cfg.SaveTokens(localcfg.Tokens{AccessToken: "fixture-rotated-access", RefreshToken: "fixture-refresh-A", Expiry: "2001-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SaveSettings(localcfg.Settings{DefaultAccount: "unrelated-default"}); err != nil {
		t.Fatal(err)
	}
	site.ID++ // 列表重新排序不影响完整属性键。
	old, ok, err := restarted.Cached(ctx, site, 7, "query", "", "")
	if !ok || err != nil || old.End != got.End || len(old.Rows) != 1001 || len(old.Note) <= len(got.Note) {
		t.Fatalf("重启未读出带旧日期的快照: ok=%v end=%s err=%v", ok, old.End, err)
	}
	var account string
	if err := reopened.QueryRow(`SELECT account FROM site_search_snapshots`).Scan(&account); err != nil || strings.Contains(account, "fixture-") || account == "unrelated-default" {
		t.Fatal("账号键为空、包含凭据或误用默认账号", err)
	}
	if err := cfg.SaveTokens(localcfg.Tokens{AccessToken: "fixture-access-B", RefreshToken: "fixture-refresh-B"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := restarted.Cached(ctx, site, 7, "query", "", ""); ok || err != nil {
		t.Fatal("无邮箱的另一账号读到了旧授权快照", err)
	}
	if err := cfg.ClearTokens(); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := restarted.Cached(ctx, site, 7, "query", "", ""); ok || err != nil {
		t.Fatal("退出登录后仍读到快照", err)
	}
}

func TestLiveSearchLateRefreshKeepsNewestComplete(t *testing.T) {
	src, _, site, _ := newLiveSearchFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	at := time.Date(2026, 11, 10, 18, 0, 0, 0, time.UTC)
	var starts, calls atomic.Int32
	src.now = func() time.Time { return at.Add(time.Duration(starts.Add(1)) * time.Second) }
	entered, release := make(chan struct{}), make(chan struct{})
	src.http.Transport = liveSearchTransport(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(entered)
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			return fakeLiveSearchHTTP(200, `{"rows":[{"keys":["fixture-late"]}]}`), nil
		}
		return fakeLiveSearchHTTP(200, `{"rows":[{"keys":["fixture-new"]}]}`), nil
	})
	late := make(chan error, 1)
	read := func() error {
		snap, err := src.Refresh(ctx, site, 7, "query", "", "")
		if err == nil && (len(snap.Rows) != 1 || snap.Rows[0].Value != "fixture-new") {
			return fmt.Errorf("迟到内容替换了最新完整快照")
		}
		return err
	}
	go func() { late <- read() }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// 旧请求停在网络阶段，不应占用 SQLite 连接或阻止新快照发布。
	err := read()
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-late:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	snap, ok, err := src.Cached(ctx, site, 7, "query", "", "")
	if err != nil || !ok || len(snap.Rows) != 1 || snap.Rows[0].Value != "fixture-new" || calls.Load() != 2 {
		t.Fatal("迟到响应影响了离线缓存", err)
	}
}

func TestLiveSearchLateOAuthCannotOverwriteNewAccount(t *testing.T) {
	src, cfg, site, _ := newLiveSearchFixture(t)
	t.Setenv("SEO_OAUTH_TOKEN_URL", "https://fixture.invalid/token")
	expired := localcfg.Tokens{AccessToken: "fixture-stale-A", RefreshToken: "fixture-refresh-A", Expiry: "2001-01-01T00:00:00Z"}
	if err := cfg.SaveTokens(expired); err != nil {
		t.Fatal(err)
	}
	newGrant := localcfg.Tokens{AccessToken: "fixture-access-B", RefreshToken: "fixture-refresh-B"}
	src.http.Transport = liveSearchTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://fixture.invalid/token" || r.FormValue("refresh_token") != expired.RefreshToken {
			t.Fatal("不应把已替换的授权送去 GSC 或请求其它端点")
		}
		if err := cfg.SaveTokens(newGrant); err != nil {
			t.Fatal(err)
		}
		return fakeLiveSearchHTTP(200, `{"access_token":"fixture-late-A","expires_in":3600}`), nil
	})
	if snap, err := src.Refresh(context.Background(), site, 90, "page", "", ""); err == nil || !snap.FetchedAt.IsZero() {
		t.Fatal("迟到的授权响应没有被丢弃", err)
	}
	current, err := cfg.LoadTokens()
	if err != nil || current != newGrant {
		t.Fatal("迟到的 OAuth 响应覆盖了新账号", err)
	}
}

func TestLiveSearchAccountSwitchDropsLateResponse(t *testing.T) {
	src, cfg, site, _ := newLiveSearchFixture(t)
	ctx := context.Background()
	old, err := cfg.LoadTokens()
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	src.http.Transport = liveSearchTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "Bearer fixture-access-A" {
			t.Fatal("一次采集中混入另一账号的访问令牌")
		}
		if calls == 1 {
			if err := cfg.SaveTokens(localcfg.Tokens{AccessToken: "fixture-access-B", RefreshToken: "fixture-refresh-B"}); err != nil {
				t.Fatal(err)
			}
			return fakeLiveSearchHTTP(200, fullLiveSearchPage(1000)), nil
		}
		return fakeLiveSearchHTTP(200, `{}`), nil
	})
	snap, err := src.Refresh(ctx, site, 28, "page", "query", "synthetic term")
	if err == nil || !snap.FetchedAt.IsZero() || calls != 2 {
		t.Fatalf("账号已切换却交付了旧响应: calls=%d err=%v", calls, err)
	}
	for _, grant := range []localcfg.Tokens{{AccessToken: "fixture-access-B", RefreshToken: "fixture-refresh-B"}, old} {
		if err := cfg.SaveTokens(grant); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := src.Cached(ctx, site, 28, "page", "query", "synthetic term"); ok || err != nil {
			t.Fatal("晚到响应被错误发布", err)
		}
	}
}
