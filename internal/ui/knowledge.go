package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/docbase"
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
	if s.dep.Documents != nil && s.dep.Memory != nil {
		if ui.Segmented(c, &s.knowledgeTab, "文档资料", "记忆笔记").Label("知识库类型").Changed() {
			// 选择即时写入 s.knowledgeTab。
		}
		if s.knowledgeTab == 0 {
			renderDocumentCenter(c, s)
		} else {
			renderMemoryCenter(c, s)
		}
		return
	}
	if s.dep.Documents != nil {
		renderDocumentCenter(c, s)
		return
	}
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

// renderDocumentCenter 绘制 SQLite 文档知识库：导入、检索、引用与文档列表。
func renderDocumentCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择一个站点",
			"文档资料按站点隔离。", func() {
				if ui.Button(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	}
	if s.docDir == "" {
		s.docDir = s.dep.Documents.DefaultDirectory()
	}
	if s.docNewCategory == "" {
		s.docNewCategory = "reference"
	}
	renderDocCategories(c, s, t)
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.TextInput(c, &s.docQuery).Placeholder("搜索文档内容…").Label("搜索文档").Grow(1)
		tintedBadge(c, "SQLite · 特征向量", t.Accent)
	})
	ui.Text(c, "文档、版本、分块与引用均保存在本机 SQLite；检索为关键词 + 本地特征向量，不是模型语义检索。").
		FontSize(11).TextColor(t.TextMuted)
	ui.Collapsible(c, "导入目录 / 添加文档", &s.docComposerOpen, func() {
		uiCard(c, t, func() {
			sectionHeading(c, t, "导入目录", "支持 .md / .markdown / .txt")
			labels := make([]string, 0, len(docbase.Categories()))
			for _, category := range docbase.Categories() {
				labels = append(labels, category.Name)
			}
			ui.Row(c).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
				ui.Text(c, "导入分类").FontSize(12).TextColor(t.TextMuted)
				selected := docbase.CategoryName(s.docNewCategory)
				if ui.Select(c, &selected, labels).Width(140).Label("导入分类").Changed() {
					for _, category := range docbase.Categories() {
						if category.Name == selected {
							s.docNewCategory = category.ID
						}
					}
				}
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.TextInput(c, &s.docDir).Label("知识库目录").Grow(1)
				if ui.Button(c, "导入目录").Clicked() {
					ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
					result, err := s.dep.Documents.ImportDirectory(ctx, s.currentSite.Key, s.docDir, s.docNewCategory)
					cancel()
					if err != nil {
						s.docNotice = "导入失败：" + err.Error()
					} else {
						s.docNotice = fmt.Sprintf("导入完成：新增 %d，更新 %d，跳过 %d", result.Imported, result.Updated, result.Skipped)
						if len(result.Errors) > 0 {
							s.docNotice += "；" + result.Errors[0]
						}
					}
				}
			})
			ui.Divider(c)
			sectionHeading(c, t, "添加文档", "直接保存为知识库文档")
			ui.TextInput(c, &s.docTitle).Placeholder("文档标题").Label("文档标题")
			ui.TextInput(c, &s.docSourceURL).Placeholder("来源 URL（可选）").Label("来源 URL")
			ui.Row(c).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
				ui.Text(c, "分类").FontSize(12).TextColor(t.TextMuted)
				labels := make([]string, 0, len(docbase.Categories()))
				for _, category := range docbase.Categories() {
					labels = append(labels, category.Name)
				}
				selected := docbase.CategoryName(s.docNewCategory)
				if ui.Select(c, &selected, labels).Width(140).Label("文档分类").Changed() {
					for _, category := range docbase.Categories() {
						if category.Name == selected {
							s.docNewCategory = category.ID
						}
					}
				}
				ui.TextInput(c, &s.docTags).Placeholder("标签，用逗号分隔").Label("文档标签").Width(220)
			})
			ui.TextArea(c, &s.docBody).Placeholder("粘贴正文、规范或研究资料…").Label("文档内容").Height(100)
			if ui.PrimaryButton(c, "保存文档").Clicked() {
				body := strings.TrimSpace(s.docBody)
				if body == "" {
					s.docNotice = "文档内容不能为空"
				} else {
					title := strings.TrimSpace(s.docTitle)
					if title == "" {
						title = "文档 " + time.Now().Format("01-02 15:04")
					}
					document, err := s.dep.Documents.Add(context.Background(), s.currentSite.Key, docbase.DocumentInput{
						Title: title, SourceURL: strings.TrimSpace(s.docSourceURL), Kind: "doc",
						Category: s.docNewCategory, Tags: splitTags(s.docTags), Content: body,
					})
					if err != nil {
						s.docNotice = "保存失败：" + err.Error()
					} else {
						s.docNotice = fmt.Sprintf("已保存：%s（v%d，%d 个分块）", document.Title, document.VersionNo, document.Chunks)
						s.docTitle, s.docSourceURL, s.docBody = "", "", ""
					}
				}
			}
		})
	})
	if s.docNotice != "" {
		ui.Text(c, s.docNotice).FontSize(11).TextColor(t.TextMuted)
	}

	if strings.TrimSpace(s.docQuery) != "" {
		hits, err := s.dep.Documents.Search(context.Background(), s.currentSite.Key, s.docQuery, s.docCategory, 20)
		if err != nil {
			renderStatus(c, t, StatusError, "检索失败："+err.Error())
			return
		}
		sectionHeading(c, t, "检索结果", fmt.Sprintf("%d 条", len(hits)))
		if len(hits) == 0 {
			emptyState(c, t, StatusEmpty, "没有匹配的文档分块",
				"导入文档或更换关键词后再试。", nil)
			return
		}
		ui.Column(c).Gap(8).Children(func() {
			for _, hit := range hits {
				renderDocumentHit(c, t, hit)
			}
		})
		return
	}

	documents, err := s.dep.Documents.List(s.currentSite.Key, s.docCategory)
	if err != nil {
		renderStatus(c, t, StatusError, "文档加载失败："+err.Error())
		return
	}
	heading := "全部文档"
	if s.docCategory != "" {
		heading = docbase.CategoryName(s.docCategory)
	}
	sectionHeading(c, t, heading, fmt.Sprintf("%d 篇", len(documents)))
	if len(documents) == 0 {
		emptyState(c, t, StatusEmpty, "文档知识库为空",
			"把 Markdown/文本文件放进知识库目录并导入，或直接添加文档。", nil)
		return
	}
	ui.Column(c).Gap(8).Children(func() {
		for _, document := range documents {
			document := document
			uiCard(c, t, func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, document.Title).FontSize(14).FontWeight(600).SingleLine()
						ui.Text(c, document.Source).FontSize(10).TextColor(t.TextMuted).SingleLine()
						if len(document.Tags) > 0 {
							ui.Text(c, "标签："+strings.Join(document.Tags, " · ")).FontSize(10).TextColor(t.TextMuted)
						}
					})
					tintedBadge(c, docbase.CategoryName(document.Category), t.Accent)
					tintedBadge(c, fmt.Sprintf("v%d", document.VersionNo), t.TextMuted)
					ui.Text(c, fmt.Sprintf("%d 个分块", document.Chunks)).
						FontSize(11).TextColor(t.TextMuted)
				})
				ui.Row(c).Gap(8).Children(func() {
					if document.SourceURL != "" {
						ui.Text(c, document.SourceURL).FontSize(10).TextColor(t.TextMuted)
					}
					ui.Spacer(c)
					if ui.Button(c, "删除").Padding(2, 8).Radius(6).Clicked() {
						if err := s.dep.Documents.Delete(context.Background(), document.ID); err != nil {
							s.docNotice = "删除失败：" + err.Error()
						} else {
							s.docNotice = "文档已删除（检索立即不可见）"
						}
					}
				})
			})
		}
	})
}

// renderDocumentHit 绘制一条带版本与分块引用的召回结果。
func renderDocumentHit(c *ui.Context, t *ui.Theme, hit docbase.Hit) {
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, hit.Title).FontSize(14).FontWeight(600).Grow(1).MinWidth(0)
			tintedBadge(c, docbase.CategoryName(hit.Category), t.TextMuted)
			tintedBadge(c, fmt.Sprintf("v%d · 分块 %d", hit.Citation.VersionNo, hit.Citation.ChunkNo), t.Accent)
		})
		ui.Text(c, hit.Snippet).FontSize(12).TextColor(t.TextMuted).MaxLines(5)
		citation := fmt.Sprintf("引用：%s · 字符 %d-%d", hit.Source, hit.Citation.Start, hit.Citation.End)
		ui.Text(c, citation).FontSize(10).TextColor(t.TextMuted)
		if hit.SourceURL != "" {
			ui.Text(c, hit.SourceURL).FontSize(10).TextColor(t.TextMuted)
		}
	})
}

// renderDocCategories 绘制知识分类筛选与计数。
func renderDocCategories(c *ui.Context, s *Shell, t *ui.Theme) {
	counts, err := s.dep.Documents.CountByCategory(s.currentSite.Key)
	if err != nil {
		return
	}
	total := 0
	for _, item := range counts {
		total += item.Count
	}
	ui.ScrollHorizontal(c).FillWidth().Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			renderDocCategoryButton(c, s, t, "", "全部", total)
			for _, item := range counts {
				renderDocCategoryButton(c, s, t, item.Category.ID, item.Category.Name, item.Count)
			}
		})
	})
}

func renderDocCategoryButton(c *ui.Context, s *Shell, t *ui.Theme, id, label string, count int) {
	button := ui.Button(c, fmt.Sprintf("%s %d", label, count)).Padding(3, 9).Radius(7)
	if s.docCategory == id {
		button.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
	} else {
		button.Background(ui.Transparent).TextColor(t.TextMuted)
	}
	if button.Clicked() {
		s.docCategory = id
	}
}

// splitTags 把逗号分隔的标签转为切片。
func splitTags(value string) []string {
	var tags []string
	for _, tag := range strings.Split(value, ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}
