package sitefile

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestHistoryPropertyURL(t *testing.T) {
	for _, tc := range []struct{ key, input, want string }{
		{"sc-domain:example.test", "http://sub.example.test/a/?q=1&q=2#top", "http://sub.example.test/a/?q=1&q=2"},
		{"sc-domain:example.test", "https://notexample.test/page", ""},
		{"sc-domain:example.test", "https://example.test.evil.test/", ""},
		{"https://example.test/shop", "https://example.test/shop?color=red#top", "https://example.test/shop?color=red"},
		{"https://example.test/shop", "https://example.test/shopping", ""},
		{"https://example.test/shop", "https://example.test/shop/p/?a=1;choice=red+blue#preview", "https://example.test/shop/p/?a=1;choice=red+blue"},
		{"https://example.test/shop/", "https://example.test/shop", ""},
		{"https://example.test/shop?q=red", "https://example.test/shop/sub?q=red", ""},
		{"https://example.test/shop?q=red", "https://example.test/shop?q=red&sort=a", "https://example.test/shop?q=red&sort=a"},
		{"https://example.test/shop?", "https://example.test/shop", ""},
		{"https://example.test/shop/", "https://example.test/shop/p/", "https://example.test/shop/p/"},
		{"https://example.test/shop/", "https://example.test/shop/%2e%2e/private", ""},
		{"https://example.test/shop/", "https://example.test/shop%2fprivate", ""},
		{"https://example.test/shop/", "http://example.test/shop/p", ""},
		{"https://example.test/shop/", "https://www.example.test/shop/p", ""},
		{"https://example.test:8443/shop/", "https://example.test/shop/p", ""},
		{"sc-domain:example.test", "https://user:pass@example.test/a", ""},
		{"sc-domain:example.test", "https://example.test/a?access_token=fixture", ""},
		{"sc-domain:example.test", "ftp://example.test/a", ""},
	} {
		got, ok := (Scope{WorkspaceID: 1, SiteKey: tc.key}).PageURL(tc.input)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s : %s => %q, %v; want %q", tc.key, tc.input, got, ok, tc.want)
		}
	}
}

// 规则中的二次 URL 不绕过归档筛选；失效前缀写入整批回滚。
func TestHistoryAtomicScopeAndCredentialEvidence(t *testing.T) {
	s, db := openHistoryFixture(t, filepath.Join(t.TempDir(), "atomic.db"))
	ctx := t.Context()
	a := Scope{WorkspaceID: 1, SiteKey: "https://demo.test/shop/"}
	b := Scope{WorkspaceID: 1, SiteKey: "sc-domain:demo.test"}
	r, err := s.Begin(ctx, a, "audit-page", a.SiteKey+"p")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Record(ctx, b, r, []Page{{URL: a.SiteKey + "p"}}); err == nil {
		t.Fatal("使用同一 ID 跨属性写入")
	}
	r.Status = "succeeded"
	if err = s.Record(ctx, a, r, []Page{{URL: a.SiteKey + "p", Requested: true}, {URL: "https://demo.test/shopping/"}}); err == nil {
		t.Fatal("越界请求写入")
	}
	if pages, err := s.Pages(ctx, a, r.ID); err != nil || len(pages) != 0 {
		t.Fatalf("失败事务留下部分清单: %v", pages)
	}
	secretURL := "https://demo.test/target?access_token=do-not-store-fixture"
	p := Page{URL: a.SiteKey + "p", FinalURL: secretURL, Canonical: secretURL, HTTPStatus: 200, Checked: true, Crawled: true, Evidence: []Issue{{RuleID: "redirect", Detail: "重定向到 " + secretURL}}}
	if err = s.Record(ctx, a, r, []Page{p}); err != nil {
		t.Fatal(err)
	}
	var leaked int
	if err = db.QueryRow(`SELECT count(*) FROM site_history_pages WHERE instr(facts, 'do-not-store-fixture')>0`).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatal("规则或地址泄露了临时签名", err)
	}
}

func openHistoryFixture(t *testing.T, path string) (*Store, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	s, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	return s, db
}

// 失败、另一前缀、另一个工作区和同请求的重试不能覆盖有效证据。
func TestHistoryScopedRunsPagesAndReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.db")
	s, db := openHistoryFixture(t, path)
	a := Scope{WorkspaceID: 8, SiteKey: "https://example.test/shop/"}
	b := Scope{WorkspaceID: 8, SiteKey: "sc-domain:example.test"}
	other := Scope{WorkspaceID: 9, SiteKey: a.SiteKey}
	url := "https://example.test/shop/051/"
	start := func(scope Scope, kind, target string) Run {
		t.Helper()
		r, err := s.Begin(ctx, scope, kind, target)
		if err != nil || r.ID == "" || r.StartedAt.IsZero() || r.Status != "running" || !r.FinishedAt.IsZero() {
			t.Fatalf("begin: %+v, %v", r, err)
		}
		return r
	}
	save := func(scope Scope, r Run, pages ...Page) {
		t.Helper()
		if err := s.Record(ctx, scope, r, pages); err != nil {
			t.Fatal(err)
		}
	}
	r := start(a, "audit-urls", "https://example.test/shop/sitemap.xml")
	var discovered []Page
	for i := 1; i <= 55; i++ {
		discovered = append(discovered, Page{URL: fmt.Sprintf("https://example.test/shop/%03d/", i), Discovered: true, Requested: i <= 51})
	}
	r.Discovered, r.Requested = new(55), new(51)
	save(a, r, discovered...)
	page := Page{URL: url + "#frag", FinalURL: "https://example.test/item", Canonical: "https://example.test/canonical/", HTTPStatus: 200, Crawled: true, Checked: true, Status: "succeeded", Issues: []string{"missing_title"}}
	r.Status, r.Checked = "partial", new(1)
	save(a, r, page)
	if err := s.Record(ctx, a, r, nil); err == nil {
		t.Fatal("已结束运行被重复写入")
	}
	for _, scope := range []Scope{b, other} {
		if err := s.Record(ctx, scope, r, nil); err == nil {
			t.Fatal("跨站修改运行")
		}
		if pages, err := s.Pages(ctx, scope, r.ID); err != nil || len(pages) != 0 {
			t.Fatalf("跨站读页: %+v, %v", pages, err)
		}
	}
	failed := start(a, "audit-page", url)
	failed.Status = "failed"
	save(a, failed, Page{URL: url, Requested: true, Crawled: true, Status: "failed"})
	inspection := start(a, "url-inspection", url)
	inspection.Status = "succeeded"
	save(a, inspection, Page{URL: url, Requested: true, Checked: true, Inspected: true, Verdict: "PASS", Status: "succeeded"})
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, _ = openHistoryFixture(t, path)
	pages, err := s.Pages(ctx, a, "")
	if err != nil || len(pages) != 55 {
		t.Fatalf("unique pages: %d, %v", len(pages), err)
	}
	p := pages[50]
	if p.URL != url || !p.Discovered || !p.Requested || !p.Checked || !p.Inspected || !p.Crawled || p.Verdict != "PASS" || p.Canonical != page.Canonical || p.FinalURL != page.FinalURL || p.HTTPStatus != 200 || len(p.Issues) != 1 {
		t.Fatalf("有效事实或来源丢失: %+v", p)
	}
	slice, err := s.PagesPage(ctx, a, r.ID, 50, 2)
	if err != nil || len(slice) != 2 || slice[0].URL != url || len(slice[0].Issues) != 1 || slice[1].Requested {
		t.Fatalf("第 51 页: %+v, %v", slice, err)
	}
	history, err := s.PageHistory(ctx, a, url+"#frag")
	if err != nil || len(history) != 3 || history[0].ID != inspection.ID || history[2].Checked == nil || *history[2].Checked != 1 || history[2].FinishedAt.IsZero() {
		t.Fatalf("逐页运行: %+v, %v", history, err)
	}
	if history[0].Discovered != nil || history[1].ID == history[2].ID {
		t.Fatal("未采集填零或重试复用了运行编号")
	}
	// 时间窗口读取只返回下界之后的运行，且按时间倒序。
	past, err := s.RunsSince(ctx, a, time.Now().AddDate(0, 0, -1), 10)
	if err != nil || len(past) == 0 {
		t.Fatalf("一天窗口应包含刚才的运行：%+v, %v", past, err)
	}
	future, err := s.RunsSince(ctx, a, time.Now().Add(time.Hour), 10)
	if err != nil || len(future) != 0 {
		t.Fatalf("未来窗口不应有运行：%+v, %v", future, err)
	}
	if past[0].StartedAt.Before(past[len(past)-1].StartedAt) {
		t.Fatal("窗口内运行未按时间倒序")
	}
	window, err := s.RunsPage(ctx, a, 1, 1)
	if err != nil || len(window) != 1 || window[0].ID != failed.ID {
		t.Fatalf("运行分页: %+v, %v", window, err)
	}
	for _, scope := range []Scope{b, other} {
		if runs, err := s.PageHistory(ctx, scope, url); err != nil || len(runs) != 0 {
			t.Fatalf("跨属性/工作区: %+v, %v", runs, err)
		}
	}
}
