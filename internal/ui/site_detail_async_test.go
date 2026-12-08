package ui

import (
	"sync"
	"testing"
	"time"

	"mygo-seo/internal/dashboard"
)

// 切站后旧站点的迟到回包不能覆盖新站点的首屏快照。
// 用一道闸门把站点 A 的缓存读取卡住，模拟慢磁盘；切到站点 B 后再放行 A。
func TestSiteDetailLateLocalResultStaysWithItsSite(t *testing.T) {
	db := detailTestDB(t)
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release)
	cache := detailCacheFixture{load: func(key string, days int) (dashboard.Overview, time.Time, bool, error) {
		if key == "sc-domain:example.test" {
			<-gate // A 的读取一直挂到测试放行。
		}
		return dashboard.Overview{}, time.Now(), true, nil
	}}
	s, a, b := detailTestShell(t, db, Deps{Cache: cache})

	s.openSiteDetail(a)
	tt := detailTestUI(s)
	if local := s.siteDetail.local; local != nil {
		t.Fatalf("站点 A 的首屏应停在加载态，实际已就绪：%+v", local.scope)
	}

	s.openSiteDetail(b)
	tt.Frame()
	if local := s.siteDetail.local; local == nil || local.scope.SiteKey != b.Key {
		t.Fatalf("切站后未加载新站点：%+v", local)
	}

	release()
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if local := s.siteDetail.local; local == nil || local.scope.SiteKey != b.Key {
		t.Fatalf("旧站点的迟到回包覆盖了新站点：%+v", local)
	}
}
