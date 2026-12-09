package ui

import (
	"strconv"

	"github.com/egoist/mygo/ui"
)

// pagedList 是面板长列表共用的分页状态：只记录页码、每页行数与总行数。
// 数据的筛选、排序与快照仍由调用方负责，翻页本身不重新取数，
// 因此它可以直接放在渲染路径上，不引入任何 I/O。
type pagedList struct {
	// name 是翻页控件的可访问名；同一页面有多个分页控件时用它区分。
	name     string
	page     int
	pageSize int
	total    int
	// sizes 非空时，翻页条提供每页行数选择；选项即 sizes 的值。
	sizes []int
}

// newPagedList 建立分页状态；total 是筛选后的总行数。
func newPagedList(name string, total int) *pagedList {
	return &pagedList{name: name, total: total}
}

// effectiveSize 返回实际每页行数：未设置或非正数时回落到 TaskPageSize。
func (p *pagedList) effectiveSize() int {
	if p.pageSize <= 0 {
		return TaskPageSize
	}
	return p.pageSize
}

// lastPage 返回最后一页的页码（从 0 开始）；不足一页时为 0。
func (p *pagedList) lastPage() int {
	size := p.effectiveSize()
	if p.total <= size {
		return 0
	}
	return (p.total - 1) / size
}

// clamp 把页码夹取到合法范围并返回。
func (p *pagedList) clamp() int {
	p.page = min(max(p.page, 0), p.lastPage())
	return p.page
}

// Window 返回当前页在总行数里的半开区间 [start, end)。
// 页码越界时先夹取到合法范围；没有行时返回 (0, 0)。
func (p *pagedList) Window() (start, end int) {
	page := p.clamp()
	if p.total <= 0 {
		return 0, 0
	}
	size := p.effectiveSize()
	start = page * size
	return start, min(p.total, start+size)
}

// Prev 翻到上一页；已在首页时不动。
func (p *pagedList) Prev() {
	p.clamp()
	if p.page > 0 {
		p.page--
	}
}

// Next 翻到下一页；已在末页时不动。
func (p *pagedList) Next() {
	if p.clamp() < p.lastPage() {
		p.page++
	}
}

// PageInfo 返回当前页码（从 1 开始）与总页数（至少 1，便于直接展示）。
func (p *pagedList) PageInfo() (cur, pages int) {
	page := p.clamp()
	pages = p.lastPage() + 1
	if pages < 1 {
		pages = 1
	}
	return page + 1, pages
}

// Reset 回到第一页；筛选、排序或内容变化后调用。
func (p *pagedList) Reset() {
	p.page = 0
}

// SetTotal 更新总行数并把页码夹取到合法范围；列表内容变化后调用。
func (p *pagedList) SetTotal(total int) {
	p.total = total
	p.clamp()
}

// renderPager 绘制翻页控件，视觉与站点档案列表的翻页条一致，
// 返回本次是否发生翻页。没有行或只有一页时不渲染任何控件。
func renderPager(c *ui.Context, t *ui.Theme, p *pagedList) bool {
	cur, pages := p.PageInfo()
	if p.total <= 0 || pages <= 1 {
		return false
	}
	name := p.name
	if name == "" {
		name = "列表"
	}
	changed := false
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Textf(c, "%d 条 · 第 %d / %d 页", p.total, cur, pages).FontSize(12).TextColor(t.TextMuted)
		ui.Spacer(c)
		if renderPageSizeChoice(c, t, p) {
			changed = true
		}
		if ui.Button(c, "上一页").Label(name + "上一页").Disabled(cur <= 1).Clicked() {
			p.Prev()
			changed = true
		}
		if ui.Button(c, "下一页").Label(name + "下一页").Disabled(cur >= pages).Clicked() {
			p.Next()
			changed = true
		}
	})
	return changed
}

// renderPageSizeChoice 绘制每页行数选择；页大小变化时回到第一页并返回 true。
// sizes 为空时不渲染，保持未接入选择器的列表原样。
func renderPageSizeChoice(c *ui.Context, t *ui.Theme, p *pagedList) bool {
	if len(p.sizes) == 0 {
		return false
	}
	labels := make([]string, len(p.sizes))
	selected := ""
	for i, size := range p.sizes {
		labels[i] = strconv.Itoa(size)
		if size == p.effectiveSize() {
			selected = labels[i]
		}
	}
	if selected == "" {
		// 非标准页大小（如性能基准的整表渲染）不改变现有选择。
		selected = labels[0]
	}
	changed := false
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "每页").FontSize(12).TextColor(t.TextMuted)
		if ui.Select(c, &selected, labels).Width(72).Label(p.name + "每页行数").Changed() {
			size, err := strconv.Atoi(selected)
			if err == nil && size > 0 {
				p.pageSize = size
				p.Reset()
				changed = true
			}
		}
		ui.Text(c, "条").FontSize(12).TextColor(t.TextMuted)
	})
	return changed
}
