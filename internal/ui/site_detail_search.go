package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/sitefile"
)

// DetailSearchSource 按工作区、完整属性、范围和精确等值条件读取 GSC 明细快照。
type DetailSearchSource interface {
	Cached(ctx context.Context, site Site, days int, dimension, filterDimension, filter string) (sitefile.SearchSnapshot, bool, error)
	Refresh(ctx context.Context, site Site, days int, dimension, filterDimension, filter string) (sitefile.SearchSnapshot, error)
}

type detailSearchSpec struct{ dimension, filterDimension, filter string }
type detailSearchResult struct {
	snapshot sitefile.SearchSnapshot
	err      error
}

type detailSearch struct {
	snapshot      sitefile.SearchSnapshot
	cached, found bool
	notice        string
	next          time.Time
	timer         *time.Timer
	cancel        context.CancelFunc
	pending       <-chan detailSearchResult
}

func (d *detailSearch) stop() {
	if d.cancel != nil {
		d.cancel()
		d.cancel, d.pending = nil, nil
	}
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}

// update 只在 UI 线程发布快照。每次请求独占一条缓冲通道，取消后旧线程即使晚回也无法写入新视图。
func (d *detailSearch) update(src DetailSearchSource, site Site, days int, spec detailSearchSpec, now time.Time, invalidate func()) (changed bool) {
	if src == nil {
		d.notice = "GSC 明细数据源未接入。"
		return false
	}
	if !d.cached {
		d.cached = true
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		snap, found, err := src.Cached(ctx, site, days, spec.dimension, spec.filterDimension, spec.filter)
		cancel()
		if err != nil {
			d.notice = "读取本地快照失败：" + err.Error()
		} else if found {
			d.snapshot, d.found, changed = snap, true, true
			d.next = snap.FetchedAt.Add(siteRefreshInterval)
		}
	}
	if d.pending != nil {
		select {
		case result := <-d.pending:
			d.stop()
			// 即使提供方返回沿用旧采集时间的快照，或刷新失败，也不能每帧重新发起。
			d.next = now.Add(siteRefreshInterval)
			if result.err != nil {
				// 提供方可能随错误返回同一作用域内最后一份可用快照。
				if !result.snapshot.FetchedAt.IsZero() && (!d.found || !result.snapshot.FetchedAt.Before(d.snapshot.FetchedAt)) {
					d.snapshot, d.found, changed = result.snapshot, true, true
				}
				d.notice = "GSC 更新失败：" + result.err.Error()
			} else {
				d.snapshot, d.found, d.notice, changed = result.snapshot, true, "", true
			}
		default:
			return changed
		}
	}
	if now.Before(d.next) {
		if d.timer == nil && invalidate != nil {
			d.timer = time.AfterFunc(d.next.Sub(now), invalidate)
		}
		return changed
	}
	d.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	ch := make(chan detailSearchResult, 1)
	d.pending, d.cancel = ch, cancel
	go func() {
		defer cancel()
		snap, err := src.Refresh(ctx, site, days, spec.dimension, spec.filterDimension, spec.filter)
		ch <- detailSearchResult{snap, err}
		if invalidate != nil {
			invalidate()
		}
	}()
	return changed
}

func (d *detailSearch) render(c *ui.Context) {
	t := c.Theme()
	if d.found {
		snap := d.snapshot
		text := fmt.Sprintf("GSC 快照 · %s 至 %s · 采集于 %s", orUnknown(snap.Start), orUnknown(snap.End), detailTime(snap.FetchedAt))
		if snap.Partial {
			text += " · 数据不完整"
		}
		ui.Text(c, text).FontSize(12).TextColor(t.TextMuted)
		if snap.Note != "" {
			settingsNote(c, snap.Note, t.TextMuted)
		}
	}
	if d.pending != nil {
		settingsNote(c, "正在后台更新 GSC 明细…", t.TextMuted)
	}
	if d.notice != "" {
		settingsNote(c, d.notice, t.Warning)
		if d.pending == nil && ui.Button(c, "重试读取明细").Clicked() {
			d.stop()
			d.next = time.Time{}
			c.Invalidate()
		}
	}
}
