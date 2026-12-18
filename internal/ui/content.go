package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

// contentState 是内容面板的只读快照；只由界面线程访问。
type contentState struct {
	items   []ContentItem
	loaded  bool
	loading bool
	cacheAt time.Time
	errText string
	scope   contracts.Scope
	refresh chan contentResult
}

type contentResult struct {
	items   []ContentItem
	fetched time.Time
	err     error
}

// contentCacheTTL 是内容快照的后台刷新周期。
const contentCacheTTL = 2 * time.Minute

// contentCacheKey 按授权、工作区与站点隔离缓存，不复用其他账号或属性的内容项。
func contentCacheKey(scope contracts.Scope) string {
	return fmt.Sprintf("content-v1|%s|%d|%d", currentOverviewGrant(), scope.WorkspaceID, scope.SiteID)
}

// ContentCache 是内容快照的可选本地缓存；未实现时内容面板只在内存里保留上次结果。
type ContentCache interface {
	LoadContent(scope contracts.Scope) ([]ContentItem, time.Time, bool)
	SaveContent(scope contracts.Scope, items []ContentItem)
}

// loadContentCache 读取上次成功的内容快照；缓存不可用时按未命中处理。
func (s *Shell) loadContentCache(scope contracts.Scope) ([]ContentItem, time.Time, bool) {
	cache, ok := s.dep.Cache.(ContentCache)
	if !ok || cache == nil {
		return nil, time.Time{}, false
	}
	return cache.LoadContent(scope)
}

// saveContentCache 把一次成功读取写入本地缓存；失败不影响界面。
func (s *Shell) saveContentCache(scope contracts.Scope, items []ContentItem) {
	cache, ok := s.dep.Cache.(ContentCache)
	if !ok || cache == nil {
		return
	}
	cache.SaveContent(scope, items)
}

// contentSnapshot 返回当前快照；首次进入、切站或过期时触发后台刷新。
func (s *Shell) contentSnapshot(c *ui.Context, scope contracts.Scope) *contentState {
	st := &s.content
	if st.scope != scope {
		*st = contentState{scope: scope}
	}
	select {
	case result := <-st.refresh:
		st.loading = false
		if result.err != nil {
			// 刷新失败保留上次快照，只记错误；没有旧快照时才回到未加载。
			st.errText = result.err.Error()
			break
		}
		st.loaded = true
		st.items = result.items
		st.cacheAt = result.fetched
		st.errText = ""
	default:
	}
	if !st.loaded {
		if cached, at, ok := s.loadContentCache(scope); ok {
			st.items, st.cacheAt, st.loaded = cached, at, true
		}
	}
	if !st.loading && (!st.loaded || time.Since(st.cacheAt) > contentCacheTTL) && s.dep.Content != nil {
		s.refreshContent(c)
	}
	return st
}

// refreshContent 在后台读取内容项并写回缓存；结果通过 channel 回到界面线程。
func (s *Shell) refreshContent(c *ui.Context) {
	if s.dep.Content == nil || s.content.loading {
		return
	}
	st := &s.content
	st.loading = true
	scope := st.scope
	done := make(chan contentResult, 1)
	st.refresh = done
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		items, _, itemErr := s.dep.Content.ListContent(ctx, scope)
		s.saveContentCache(scope, items)
		done <- contentResult{items: items, fetched: time.Now(), err: itemErr}
		c.Invalidate()
	}()
}

type ContentItem struct {
	ID            string
	URL           string
	Title         string
	WriterState   string
	AuditorState  string
	SpecSnapshot  string
	Sources       []string
	Revision      string
	PreviewText   string
	PublishState  string
	ReadbackURL   string
	WaitingReason string
}

// renderContentCenter 绘制内容/GEO 面板；接入本地文章库时提供“本地文章库 / 站点内容”切换。
// 只有拿到审批与读回结果后才显示为已发布；模型文本不作为完成依据。
func renderContentCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.dep.Articles != nil {
		if s.contentTab == "" {
			s.contentTab = "library"
		}
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if s.contentTab == "library" {
				if primaryButton(c, "本地文章库").Clicked() {
					s.contentTab = "library"
				}
			} else if ui.Button(c, "本地文章库").Clicked() {
				s.contentTab = "library"
			}
			if s.contentTab == "geo" {
				if primaryButton(c, "站点内容 / GEO").Clicked() {
					s.contentTab = "geo"
				}
			} else if ui.Button(c, "站点内容 / GEO").Clicked() {
				s.contentTab = "geo"
			}
		})
		if s.contentTab == "library" {
			renderArticleLibrary(c, s)
			return
		}
	}
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择站点",
			"内容工作项按站点作用域管理。", func() {
				if ui.Button(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	}
	if s.dep.Content == nil {
		emptyState(c, t, StatusDependencyMissing, "内容数据源未接入",
			"写作、独立审核与发布读回需要内容提供方；未接入前不伪造工作项。", nil)
		return
	}
	// 内容源的生产实现会读取 GSC 站点列表，不能在每帧同步调用：
	// 先显示上次快照，进入面板或超时才在后台刷新。
	state := s.contentSnapshot(c, s.currentSite.Scope())
	if state.loading && !state.loaded {
		emptyState(c, t, StatusLoading, "正在读取内容工作项", "后台读取完成后自动更新。", nil)
		return
	}
	if state.errText != "" && !state.loaded {
		emptyState(c, t, StatusError, "内容加载失败", state.errText, func() {
			if ui.Button(c, "重试").Clicked() {
				s.refreshContent(c)
			}
		})
		return
	}
	if !state.loaded {
		return
	}
	if len(state.items) == 0 {
		emptyState(c, t, StatusEmpty, "当前站点没有内容工作项",
			"新的内容任务会显示 writer、auditor 与发布状态。", nil)
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Spacer(c)
		if state.loading {
			ui.Text(c, "正在刷新…").FontSize(11).TextColor(t.TextMuted)
		} else if !state.cacheAt.IsZero() {
			ui.Text(c, "缓存于 "+state.cacheAt.Local().Format("15:04")).FontSize(11).TextColor(t.TextMuted)
		}
		if ui.Button(c, "刷新").Disabled(state.loading).Clicked() {
			s.refreshContent(c)
		}
	})
	if state.errText != "" {
		ui.Text(c, "上次刷新失败："+state.errText).FontSize(11).TextColor(t.Warning)
	}
	for _, item := range state.items {
		renderContentItem(c, t, item)
	}
}

func renderContentItem(c *ui.Context, t *ui.Theme, item ContentItem) {
	ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Radius(6).Background(cardColor(t)).
		Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, item.Title).FontSize(14).FontWeight(600)
				ui.Text(c, item.URL).TextColor(t.TextMuted)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Badge(c, "writer："+orUnknown(item.WriterState))
				ui.Badge(c, "auditor："+orUnknown(item.AuditorState))
				ui.Badge(c, "发布："+orUnknown(item.PublishState))
				if item.PublishState == "waiting_approval" {
					ui.Badge(c, StatusLabel(StatusWaitingApproval)).TextColor(t.Warning)
				}
			})
			ui.Text(c, "规范快照："+orUnknown(item.SpecSnapshot)).TextColor(t.TextMuted)
			ui.Text(c, "修订："+orUnknown(item.Revision)).TextColor(t.TextMuted)
			if len(item.Sources) > 0 {
				ui.Text(c, "来源："+joinStrings(item.Sources, "；")).TextColor(t.TextMuted)
			}
			if item.PreviewText != "" {
				ui.Text(c, "预览："+item.PreviewText).TextColor(t.TextMuted)
			}
			if item.ReadbackURL != "" {
				ui.Text(c, "读回："+item.ReadbackURL).TextColor(t.Success)
			} else {
				ui.Text(c, "读回：未完成").TextColor(t.TextMuted)
			}
			if item.WaitingReason != "" {
				ui.Text(c, "等待："+item.WaitingReason).TextColor(t.Warning)
			}
		})
}

// errText 返回错误文本，空错误返回明确说明而不是空串。
func errText(err error) string {
	if err == nil {
		return "未知错误"
	}
	return err.Error()
}
