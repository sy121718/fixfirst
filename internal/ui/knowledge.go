package ui

import (
	"context"

	"github.com/egoist/mygo/ui"
)

// KnowledgeEntry 是资料知识库中的一条可检索记录。
// 检索结果必须带原文与引用，可追溯到证据工件。
type KnowledgeEntry struct {
	ID          string
	Title       string
	Source      string
	Revision    string
	IndexState  string
	Excerpt     string
	Citations   []Citation
	MissingDeps []string
}

// Citation 是知识库条目的引用定位。
type Citation struct {
	ArtifactID int64
	Location   string
	SHA256     string
}

// renderKnowledgeCenter 绘制知识库检索结果：条目原文与引用。
func renderKnowledgeCenter(c *ui.Context, s *Shell) {
	if s.dep.Memory != nil {
		renderMemoryCenter(c, s)
		return
	}
	t := c.Theme()
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择站点",
			"知识库按站点作用域检索。", func() {
				if ui.Button(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	}
	if s.dep.Knowledge == nil {
		emptyState(c, t, StatusDependencyMissing, "知识库数据源未接入",
			"资料检索需要索引与引用来源；未接入前不返回空结果冒充“没有资料”。", nil)
		return
	}
	entries, status, err := s.dep.Knowledge.ListKnowledge(context.Background(), s.currentSite.Scope())
	status = normalizeStatus(status, err, len(entries))
	switch status {
	case StatusError:
		emptyState(c, t, status, "知识库加载失败", errText(err), nil)
		return
	case StatusEmpty:
		emptyState(c, t, status, "知识库暂无条目",
			"导入资料后会在这里显示原文、来源与引用。", nil)
		return
	case StatusDependencyMissing:
		emptyState(c, t, status, "知识库依赖缺失",
			"embedding 或索引尚未就绪。", nil)
		return
	case StatusPartial:
		renderStatus(c, t, status, "部分条目索引未完成，缺失条目不按空结果处理")
	}
	for _, entry := range entries {
		renderKnowledgeEntry(c, t, entry)
	}
}

func renderKnowledgeEntry(c *ui.Context, t *ui.Theme, entry KnowledgeEntry) {
	ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Radius(6).Background(cardColor(t)).
		Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, entry.Title).FontSize(14).FontWeight(600)
				ui.Text(c, entry.Source).TextColor(t.TextMuted)
				ui.Badge(c, "修订 "+orUnknown(entry.Revision))
				ui.Badge(c, "索引："+orUnknown(entry.IndexState))
			})
			if entry.Excerpt != "" {
				ui.Text(c, entry.Excerpt).TextColor(t.TextMuted)
			}
			for _, citation := range entry.Citations {
				ui.Textf(c, "引用：工件 %d · %s · %s",
					citation.ArtifactID, orUnknown(citation.Location), orUnknown(citation.SHA256)).
					TextColor(t.TextMuted)
			}
			for _, dep := range entry.MissingDeps {
				ui.Text(c, "缺失依赖："+dep).TextColor(t.Warning)
			}
		})
}
