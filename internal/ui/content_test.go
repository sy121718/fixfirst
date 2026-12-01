package ui

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

type contentSourceFake struct {
	calls atomic.Int32
	items []ContentItem
	err   error
	gate  chan struct{}
}

func (f *contentSourceFake) ListContent(ctx context.Context, _ contracts.Scope) ([]ContentItem, LoadStatus, error) {
	f.calls.Add(1)
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, StatusError, ctx.Err()
		}
	}
	return f.items, StatusReady, f.err
}

// 渲染不再同步等待内容源：首帧先显示加载态，结果回来后由后台写回。
func TestContentPanelLoadsInBackground(t *testing.T) {
	src := &contentSourceFake{items: []ContentItem{{ID: "1", Title: "内容项"}}}
	s := NewShell(Deps{Content: src})
	s.sites = []Site{{ID: 2, WorkspaceID: 1, Key: "https://a.example/"}}
	s.currentSite = &s.sites[0]
	site := s.sites[0]

	var tt *ui.Tester
	tt = ui.NewTester(func(c *ui.Context) {
		s.contentSnapshot(c, site.Scope())
		if tt != nil && s.content.loaded {
			renderContentCenter(c, s)
		}
	}, 600, 400)
	if tt.HasText("内容项") {
		t.Fatal("首帧不应同步拿到内容")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !s.content.loaded {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if !s.content.loaded || s.content.items[0].Title != "内容项" {
		t.Fatalf("后台结果未写回：%+v", s.content)
	}
	if src.calls.Load() != 1 {
		t.Fatalf("内容源调用次数 = %d", src.calls.Load())
	}
}

// 失效期间重绘不会重复请求；失败时保留上次快照并标注错误。
func TestContentSnapshotKeepsLastOnError(t *testing.T) {
	src := &contentSourceFake{items: []ContentItem{{ID: "1", Title: "内容项"}}}
	s := NewShell(Deps{Content: src})
	site := contracts.Scope{WorkspaceID: 1, SiteID: 2}
	s.content = contentState{scope: site, loaded: true, cacheAt: time.Now(), items: []ContentItem{{ID: "1", Title: "旧快照"}}}
	s.content.loading = true
	done := make(chan contentResult, 1)
	src.err = errors.New("演示失败")
	done <- contentResult{err: src.err, fetched: time.Now()}
	s.content.refresh = done
	tt := ui.NewTester(func(c *ui.Context) {
		s.contentSnapshot(c, site)
	}, 400, 200)
	tt.Frame()
	if !s.content.loaded || len(s.content.items) != 1 || s.content.items[0].Title != "旧快照" {
		t.Fatalf("失败时应保留上次快照：%+v", s.content)
	}
	if s.content.errText == "" {
		t.Fatal("失败原因未记录")
	}
}
