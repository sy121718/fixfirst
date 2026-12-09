package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/sitefile"
)

// detailRow 的 key 是原始查询、URL 或记录 ID；显示名和排序位置都不能用来下钻。
type detailRow struct {
	kind, key, title, summary string
	metrics                   sitefile.SearchRow
	at                        time.Time
	page                      *sitefile.Page // 某次体检中的证据，不用合并后的页面覆盖它。
}

type detailList struct {
	query, order string
	desc         bool
	page         int
	pageSize     int
	rows, sorted []detailRow
	valid        bool
	// rebuilds 记录真正重新筛选排序的次数，用来证明普通重绘不重建列表。
	rebuilds int
	// rowsSig/rowsSigned 是最近一次按内容标识设置的行集合，供 setRowsIfSignature 判重。
	rowsSig    uint64
	rowsSigned bool
}

var (
	detailSearchOrders = []string{"点击", "展示", "CTR", "平均位置", "名称"}
	detailTimeOrders   = []string{"时间", "名称"}
	detailNameOrders   = []string{"名称"}
)

func (l *detailList) setRows(rows []detailRow) {
	l.rows, l.sorted, l.valid = rows, nil, false
	l.rowsSig, l.rowsSigned = 0, false
}

// setRowsIfSignature 只在行集合的内容标识变化时替换行集合；
// hover、滚动、翻页等普通重绘因此不会触发重新筛选与排序。
func (l *detailList) setRowsIfSignature(sig uint64, rows []detailRow) {
	if l.rowsSigned && l.rowsSig == sig {
		return
	}
	l.setRows(rows)
	l.rowsSig, l.rowsSigned = sig, true
}

func detailMetric(row detailRow, order string) *float64 {
	switch order {
	case "点击":
		return row.metrics.Clicks
	case "展示":
		return row.metrics.Impressions
	case "CTR":
		return row.metrics.CTR
	case "平均位置", "SERP 位次":
		return row.metrics.Position
	}
	return nil
}

// 缺失数值总是排在最后，即使切换升降序也不拿零代替缺失。
func (l *detailList) compare(a, b detailRow) int {
	var order int
	switch l.order {
	case "时间":
		order = a.at.Compare(b.at)
	case "名称", "":
		order = cmp.Compare(a.title, b.title)
	default:
		x, y := detailMetric(a, l.order), detailMetric(b, l.order)
		switch {
		case x == nil && y != nil:
			return 1
		case x != nil && y == nil:
			return -1
		case x != nil && y != nil:
			order = cmp.Compare(*x, *y)
		}
	}
	if l.desc {
		order = -order
	}
	return cmp.Or(order, cmp.Compare(a.title, b.title), cmp.Compare(a.key, b.key))
}

func (l *detailList) setOrder(order string) {
	l.order = order
	l.desc = order == "时间" || order == "点击" || order == "展示" || order == "CTR"
	l.valid, l.page = false, 0
}

// effectiveSize 返回实际每页行数：未设置或非正数时回落到 TaskPageSize。
func (l *detailList) effectiveSize() int {
	if l.pageSize <= 0 {
		return TaskPageSize
	}
	return l.pageSize
}

// window 对当前完整快照先筛选、再排序、最后分页。单纯翻页或重绘不重新排序。
func (l *detailList) window() ([]detailRow, int) {
	if !l.valid {
		l.sorted = l.sorted[:0]
		query := strings.ToLower(strings.TrimSpace(l.query))
		for _, row := range l.rows {
			if query == "" || strings.Contains(strings.ToLower(row.title+" "+row.key+" "+row.summary), query) {
				l.sorted = append(l.sorted, row)
			}
		}
		slices.SortStableFunc(l.sorted, l.compare)
		l.valid = true
		l.rebuilds++
	}
	size := l.effectiveSize()
	n := len(l.sorted)
	l.page = min(max(0, l.page), max(0, (n-1)/size))
	start := l.page * size
	return l.sorted[start:min(n, start+size)], n
}

func detailListWindow(c *ui.Context, name string, l *detailList, orders []string) []detailRow {
	t := c.Theme()
	if l.order == "" {
		l.setOrder(orders[0])
	}
	sectionHeading(c, t, name, "")
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if ui.TextInput(c, &l.query).Label("搜索" + name).Placeholder("搜索" + name).MinWidth(130).Grow(1).Changed() {
			l.valid, l.page = false, 0
		}
		ui.Text(c, "排序").FontSize(12).TextColor(t.TextMuted)
		if ui.Select(c, &l.order, orders).Label(name + "排序").Changed() {
			l.setOrder(l.order)
		}
		direction := "升序"
		if l.desc {
			direction = "降序"
		}
		if ui.Button(c, direction).Label(name + "切换排序方向").Clicked() {
			l.desc, l.valid, l.page = !l.desc, false, 0
		}
	})
	rows, count := l.window()
	size := l.effectiveSize()
	pages := max(1, (count+size-1)/size)
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Textf(c, "%d 条 · 第 %d / %d 页", count, l.page+1, pages).FontSize(12).TextColor(t.TextMuted)
		ui.Spacer(c)
		if pages > 1 {
			if newSize, changed := renderPageSizeSelect(c, t, name+"每页行数", size); changed {
				l.pageSize, l.page = newSize, 0
			}
		}
		if ui.Button(c, "上一页").Label(name + "上一页").Disabled(l.page == 0).Clicked() {
			l.page--
		}
		if ui.Button(c, "下一页").Label(name + "下一页").Disabled(l.page+1 >= pages).Clicked() {
			l.page++
		}
	})
	if count == 0 {
		ui.Text(c, "当前列表没有匹配的记录。").FontSize(13).TextColor(t.TextMuted)
	}
	return rows
}

func renderDetailList(c *ui.Context, name string, l *detailList, orders []string, open func(detailRow)) {
	t := c.Theme()
	rows := detailListWindow(c, name, l, orders)
	if len(rows) == 0 {
		return
	}
	ui.Column(c).FillWidth().Radius(8).Border(1, hairlineColor(t)).Background(cardColor(t)).Children(func() {
		for i, row := range rows {
			if i > 0 {
				ui.Divider(c)
			}
			ui.Row(c).Key(row.kind+"\x00"+row.key).FillWidth().AlignItems(ui.Center).Gap(8).Padding(8, 12).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, row.title).FontSize(14).FontWeight(600).SingleLine().Tooltip(row.title)
					if row.summary != "" {
						ui.Text(c, row.summary).FontSize(12).TextColor(t.TextMuted).MaxLines(2).Tooltip(row.summary)
					}
				})
				if open != nil && row.kind != "" && ui.Button(c, "查看").Label("查看 "+row.title).Clicked() {
					open(row)
				}
			})
		}
	})
}

func detailTime(at time.Time) string {
	if at.IsZero() {
		return "未采集"
	}
	return at.Local().Format("2006-01-02 15:04:05")
}

func detailNumber(n *float64, format func(float64) string) string {
	if n == nil {
		return "未采集"
	}
	return format(*n)
}

func detailSearchSummary(row sitefile.SearchRow) string {
	return fmt.Sprintf("点击 %s · 展示 %s · CTR %s · 平均位置 %s", detailNumber(row.Clicks, formatCount),
		detailNumber(row.Impressions, formatCount), detailNumber(row.CTR, formatPercent), detailNumber(row.Position, formatPosition))
}
