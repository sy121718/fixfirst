package ui

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/seoteam"
)

type aiEdge struct{ from, to, kind string }

// 父边来自事件账本，交接边来自真实成员输出编号与复核输入的交集，不按角色或时间臆造链路。
func aiEdges(events []seoteam.Event) []aiEdge {
	known := map[string]bool{}
	producer := map[string]string{}
	for _, e := range events {
		known[e.ID] = true
		for _, item := range aiOutput(e) {
			if item.ID != "" && item.Decision == "" {
				producer[item.ID] = e.ID
			}
		}
	}
	var edges []aiEdge
	for _, e := range events {
		if e.ParentID != "" && known[e.ParentID] && e.ParentID != e.ID {
			edges = append(edges, aiEdge{e.ParentID, e.ID, "父任务"})
		}
		for _, item := range aiInput(e).Candidates {
			from := producer[item.ID]
			edge := aiEdge{from, e.ID, "输入来自"}
			if from != "" && from != e.ID && !slices.Contains(edges, edge) {
				edges = append(edges, edge)
			}
		}
	}
	return edges
}

func (s *Shell) renderAIGraph(c *ui.Context, d *seoteam.Detail) {
	p := &s.aiWork.aiWorkspacePage
	if len(d.Events) == 0 {
		aiNote(c, "没有已记录的节点，依赖链为空。")
		return
	}
	edges := aiEdges(d.Events)
	levels := map[string]int{}
	var rows [][]seoteam.Event
	cols := 1
	// 事件按开始时间排序：输出先落账，之后才会交接。不递归，残缺历史仍可独立点开。
	for _, e := range d.Events {
		level := 0
		for _, edge := range edges {
			if edge.to == e.ID {
				if parent, ok := levels[edge.from]; ok {
					level = max(level, parent+1)
				}
			}
		}
		for len(rows) <= level {
			rows = append(rows, nil)
		}
		levels[e.ID] = level
		rows[level] = append(rows[level], e)
		cols = max(cols, len(rows[level]))
	}
	const nw, nh, gx, gy, pad float32 = 142, 44, 26, 28, 8
	natural := 2*pad + float32(cols)*(nw+gx) - gx
	before := p.zoom
	if before == 0 {
		before = p.fitZoom
	}
	if before == 0 {
		before = 1
	}
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		if ui.Button(c, "缩小链路").Clicked() {
			p.zoom = max(.35, before-.2)
		}
		if ui.Button(c, "放大链路").Clicked() {
			p.zoom = min(2, before+.2)
		}
		if ui.Button(c, "适配画布").Clicked() {
			p.zoom = 0
		}
	})
	viewport := ui.ScrollHorizontal(c.Key("ai-dependency-view")).FillWidth().MinWidth(0)
	w := viewport.Bounds().W
	if w <= 0 {
		w, _ = c.Size()
		if !compactLayout(c) {
			w -= 300
		} else {
			w -= 40
		}
	}
	fit := min(float32(1), max(float32(1), w-4)/natural)
	p.fitZoom = fit
	z := p.zoom
	if z == 0 {
		z = fit
	}
	height := 2*pad + float32(len(rows))*(nh+gy) - gy
	pos := map[string]ui.Rect{}
	for i, row := range rows {
		left := pad + float32(cols-len(row))*(nw+gx)/2
		for j, e := range row {
			pos[e.ID] = ui.Rect{X: (left + float32(j)*(nw+gx)) * z, Y: (pad + float32(i)*(nh+gy)) * z, W: nw * z, H: nh * z}
		}
	}
	t := c.Theme()
	viewport.Height(height*z + 8).Children(func() {
		ui.Box(c).Size(natural*z, height*z).Shrink(0).Label("成员任务依赖画布").Draw(func(pen *ui.Painter, r ui.Rect) {
			for _, edge := range edges {
				a, b := pos[edge.from], pos[edge.to]
				x1, y1, x2, y2 := r.X+a.X+a.W/2, r.Y+a.Y+a.H, r.X+b.X+b.W/2, r.Y+b.Y
				color := t.TextMuted
				if edge.kind == "输入来自" {
					color = t.Accent
				}
				mid := (y1 + y2) / 2
				pen.Line(x1, y1, x1, mid, 1.5, color)
				pen.Line(x1, mid, x2, mid, 1.5, color)
				pen.Line(x2, mid, x2, y2, 1.5, color)
			}
		}).Children(func() {
			for _, e := range d.Events {
				r := pos[e.ID]
				b := ui.Button(c.Key(e.ID), aiRole(e.Role)).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Padding(2).FontSize(max(9, 13*z)).Label("查看链路节点 " + e.ID)
				if e.ID == p.node {
					b.Background(t.Accent.Alpha(.14)).TextColor(t.Accent)
				}
				if b.Clicked() {
					p.node, p.showPayload = e.ID, false
				}
			}
		})
	})
	aiNote(c, fmt.Sprintf("缩放 %.0f%% · %d 个真实节点，%d 条父任务或输入交接关系。", 100*z, len(d.Events), len(edges)))
	if e, ok := aiEvent(d, p.node); ok {
		s.renderAIEvent(c, d, e)
	} else {
		aiNote(c, "点选节点查看负责成员、实际模型、时间、公开输出和引用。")
	}
}
