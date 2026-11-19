package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/aicfg"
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
	if s.dep.Documents != nil {
		tabs := []string{"文档资料", "知识问答", "知识 Wiki"}
		if s.dep.Memory != nil {
			tabs = append(tabs, "记忆笔记")
		}
		if s.knowledgeTab >= len(tabs) {
			s.knowledgeTab = 0
		}
		if ui.Segmented(c, &s.knowledgeTab, tabs...).Label("知识库类型").Changed() {
			s.leaveKnowledgePage()
		}
		switch s.knowledgeTab {
		case 1:
			renderKnowledgeQA(c, s)
		case 2:
			renderKnowledgeWiki(c, s)
		case 3:
			renderMemoryCenter(c, s)
		default:
			renderDocumentCenter(c, s)
		}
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

// resolveDocumentKB 解析当前知识库；列表为空时返回空知识库。
func resolveDocumentKB(s *Shell) (docbase.KnowledgeBase, []docbase.KnowledgeBase, error) {
	bases, err := s.dep.Documents.ListKnowledgeBases(context.Background(), s.currentSite.Key)
	if err != nil {
		return docbase.KnowledgeBase{}, nil, err
	}
	var current docbase.KnowledgeBase
	if len(bases) > 0 {
		current = bases[0]
		for _, base := range bases {
			if base.ID == s.docKB {
				current = base
				break
			}
		}
	}
	if s.docKB != current.ID {
		s.resetDocumentScope(current.ID)
	}
	return current, bases, nil
}

// renderKnowledgeQA 绘制基于知识库检索的文档问答与语义向量重建。
func renderKnowledgeQA(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择一个站点",
			"知识库问答按站点与知识库隔离。", func() {
				if ui.Button(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	}
	current, bases, err := resolveDocumentKB(s)
	if err != nil {
		renderStatus(c, t, StatusError, "知识库加载失败："+err.Error())
		return
	}
	if current.ID == "" {
		emptyState(c, t, StatusDependencyMissing, "没有可用的知识库",
			"先在文档资料页导入文档。", nil)
		return
	}
	renderKnowledgeSelector(c, s, bases, current)
	if s.docKB != current.ID {
		return
	}

	cfg, cfgErr := aicfg.Load()
	canChat := cfgErr == nil && cfg.ChatReady()
	canEmbed := cfgErr == nil && cfg.EmbeddingReady()
	uiCard(c, t, func() {
		sectionHeading(c, t, "知识库问答", "只依据检索到的资料回答，并给出版本/分块引用")
		if cfgErr != nil {
			renderStatus(c, t, StatusError, "读取 AI 配置失败："+cfgErr.Error())
		}
		if !canChat {
			renderStatus(c, t, StatusDependencyMissing,
				"尚未配置对话模型：到设置 → AI 与向量配置 OpenAI 兼容接口或 Ollama；未配置时仍可使用检索与引用。")
			ui.Row(c).Children(func() {
				if ui.Button(c, "去配置 AI").Padding(4, 12).Radius(7).Clicked() {
					s.settingsTab = "ai"
					s.NavTo(PanelSettings)
				}
			})
		}
		if canChat {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.TextInput(c, &s.docQuestion).Placeholder("例如：品牌词在标题中的使用规则是什么？").
					Label("问题").Grow(1)
				_, _, asking := s.docAnswerSnapshot()
				if ui.PrimaryButton(c, "提问").Disabled(asking).Clicked() {
					question := strings.TrimSpace(s.docQuestion)
					if question == "" {
						s.setDocAnswerError("问题不能为空")
					} else {
						s.startDocAsk(c, current.ID, question)
					}
				}
			})
		}
		ui.Row(c).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
			rebuilding, note := s.docRebuildSnapshot()
			if ui.Button(c, "重建语义向量").
				Disabled(rebuilding || !canEmbed).
				Tooltip("按当前 embedding 模型重建当前知识库的向量").Clicked() {
				s.startDocRebuild(c, current.ID)
			}
			if !canEmbed {
				ui.Text(c, "未配置 embedding，检索使用关键词 + 本地特征向量。").
					FontSize(11).TextColor(t.TextMuted)
			}
			if rebuilding {
				ui.Text(c, "正在重建向量…").FontSize(11).TextColor(t.TextMuted)
			}
			if note != "" {
				ui.Text(c, note).FontSize(11).TextColor(t.TextMuted)
			}
		})
		ui.Text(c, "向量按模型空间隔离；切换 embedding 模型后需重建。未配置 rerank 时保持本地混合排序。").
			FontSize(11).TextColor(t.TextMuted)
	})

	answer, answerErr, asking := s.docAnswerSnapshot()
	if asking {
		renderStatus(c, t, StatusLoading, "正在检索资料并生成回答…")
		return
	}
	if answerErr != "" {
		renderStatus(c, t, StatusError, answerErr)
	}
	if answer == nil {
		return
	}
	uiCard(c, t, func() {
		sectionHeading(c, t, "回答", "模型输出可能有误，请以下方引用核对")
		ui.Text(c, answer.Text).FontSize(14)
	})
	sectionHeading(c, t, "引用", fmt.Sprintf("%d 条", len(answer.Hits)))
	ui.Column(c).Gap(8).Children(func() {
		for _, hit := range answer.Hits {
			renderDocumentHit(c, t, hit)
		}
	})
}

// docAnswerSnapshot 读取问答状态快照。
func (s *Shell) docAnswerSnapshot() (*docbase.Answer, string, bool) {
	s.docJobMu.Lock()
	defer s.docJobMu.Unlock()
	return s.docAnswer, s.docAnswerErr, s.docAsking
}

// leaveKnowledgePage 丢弃操作草稿及未完成的回报；保留同库的列表搜索位置。
func (s *Shell) leaveKnowledgePage() {
	s.invalidateDocumentSearch()
	s.knowledgeDraft, s.docWrite = knowledgeDraft{}, nil
	s.docJobMu.Lock()
	s.docAnswerToken++
	s.docRebuildToken++
	s.docAsking, s.docRebuilding = false, false
	s.docJobMu.Unlock()
}

// resetDocumentScope 按新库重新开始浏览，迟到的回答或重建结果不属于新库。
func (s *Shell) resetDocumentScope(kbID string) {
	s.leaveKnowledgePage()
	s.docKB, s.docWikiID, s.docQuery, s.docCategory = kbID, "", "", ""
	s.docQuestion, s.docNotice = "", ""
	// 同库切页可以返回已完成的回答和引用；换库才清除它们。
	s.docJobMu.Lock()
	s.docAnswer, s.docAnswerErr, s.docRebuildNote = nil, "", ""
	s.docJobMu.Unlock()
}

// resetKnowledgeSite 在站点实际切换或被移除时调用，包括还没选中文档库的情况。
func (s *Shell) resetKnowledgeSite() {
	s.resetDocumentScope("")
	s.memoryQuery, s.memoryNotice = "", ""
}

// setDocAnswerError 设置问答错误并清除旧回答。
func (s *Shell) setDocAnswerError(text string) {
	s.docJobMu.Lock()
	s.docAnswerErr = text
	s.docAnswer = nil
	s.docJobMu.Unlock()
}

// startDocAsk 在后台执行检索与问答，完成后刷新界面。
func (s *Shell) startDocAsk(c *ui.Context, kbID, question string) {
	s.docJobMu.Lock()
	if s.docAsking {
		s.docJobMu.Unlock()
		return
	}
	s.docAnswerToken++
	token := s.docAnswerToken
	s.docAsking = true
	s.docAnswer = nil
	s.docAnswerErr = ""
	s.docJobMu.Unlock()
	siteKey, docs := s.currentSite.Key, s.dep.Documents
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		answer, err := docs.Ask(ctx, siteKey, kbID, question, 8)
		s.docJobMu.Lock()
		if token == s.docAnswerToken {
			s.docAsking = false
			if err != nil {
				s.docAnswerErr = "问答失败：" + err.Error()
			} else {
				s.docAnswer = &answer
			}
		}
		s.docJobMu.Unlock()
		c.Invalidate()
	}()
}

// docRebuildSnapshot 读取向量重建状态。
func (s *Shell) docRebuildSnapshot() (bool, string) {
	s.docJobMu.Lock()
	defer s.docJobMu.Unlock()
	return s.docRebuilding, s.docRebuildNote
}

// startDocRebuild 在后台重建当前知识库的语义向量。
func (s *Shell) startDocRebuild(c *ui.Context, kbID string) {
	s.docJobMu.Lock()
	if s.docRebuilding {
		s.docJobMu.Unlock()
		return
	}
	s.docRebuildToken++
	token := s.docRebuildToken
	s.docRebuilding = true
	s.docRebuildNote = ""
	s.docJobMu.Unlock()
	siteKey, docs := s.currentSite.Key, s.dep.Documents
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		result, err := docs.RebuildVectors(ctx, siteKey, kbID)
		s.docJobMu.Lock()
		if token == s.docRebuildToken {
			s.docRebuilding = false
			if err != nil {
				s.docRebuildNote = "重建失败：" + err.Error()
			} else {
				s.docRebuildNote = fmt.Sprintf("已重建 %d 篇文档 / %d 个分块（%s）",
					result.Documents, result.Chunks, result.Space)
			}
		}
		s.docJobMu.Unlock()
		c.Invalidate()
	}()
}

// renderKnowledgeWiki 绘制知识 Wiki：分类索引、文档摘要与本地共现关系。
func renderKnowledgeWiki(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择一个站点",
			"知识 Wiki 按站点与知识库隔离。", func() {
				if ui.Button(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	}
	current, bases, err := resolveDocumentKB(s)
	if err != nil {
		renderStatus(c, t, StatusError, "知识库加载失败："+err.Error())
		return
	}
	if current.ID == "" {
		emptyState(c, t, StatusDependencyMissing, "没有可用的知识库",
			"先在文档资料页导入文档。", nil)
		return
	}
	renderKnowledgeSelector(c, s, bases, current)
	if s.docKB != current.ID {
		return
	}
	graph, err := s.dep.Documents.Wiki(context.Background(), s.currentSite.Key, current.ID)
	if err != nil {
		renderStatus(c, t, StatusError, "关系索引加载失败："+err.Error())
		return
	}
	if len(graph.Nodes) == 0 {
		emptyState(c, t, StatusEmpty, "Wiki 暂无文档",
			"导入资料后会按分类、标签与正文共现词生成关系索引。", nil)
		return
	}
	uiCard(c, t, func() {
		sectionHeading(c, t, "知识 Wiki", "本地共现关系索引，不调用模型")
		metaRow(c, t, "文档", fmt.Sprintf("%d 篇", len(graph.Nodes)), ui.Color{})
		metaRow(c, t, "范围", "标题、标签与各版本正文中的共现词", ui.Color{})
		if graph.Truncated {
			ui.Text(c, fmt.Sprintf("文档超过 %d 篇，关系索引只覆盖前 %d 篇；可用分类或拆分知识库缩小范围。",
				docbase.WikiMaxDocuments, docbase.WikiMaxDocuments)).FontSize(11).TextColor(t.Warning)
		}
		ui.Text(c, "关系用于导航与发现，不作为事实证据；回答与结论仍以文档版本/分块引用为准。").
			FontSize(11).TextColor(t.TextMuted)
	})

	selected := s.findWikiNode(graph, s.docWikiID)
	if selected == nil {
		selected = &graph.Nodes[0]
		s.docWikiID = selected.DocumentID
	}
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.Text(c, selected.Title).FontSize(18).FontWeight(600)
			tintedBadge(c, docbase.CategoryName(selected.Category), t.Accent)
			for _, tag := range selected.Tags {
				tintedBadge(c, tag, t.TextMuted)
			}
		})
		ui.Text(c, selected.Source).FontSize(10).TextColor(t.TextMuted)
		if selected.Summary != "" {
			ui.Text(c, selected.Summary).FontSize(13).TextColor(t.TextMuted).MaxLines(6)
		}
		if len(selected.Terms) > 0 {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
				ui.Text(c, "主题词").FontSize(11).TextColor(t.TextMuted)
				for _, term := range selected.Terms {
					tintedBadge(c, term, t.TextMuted)
				}
			})
		}
		ui.Divider(c)
		if len(selected.Related) == 0 {
			ui.Text(c, "暂无足够共现词形成关联文档。").FontSize(11).TextColor(t.TextMuted)
			return
		}
		ui.Text(c, "关联文档").FontSize(12).FontWeight(600)
		for _, link := range selected.Related {
			link := link
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				if ui.Button(c, link.Title).Padding(2, 8).Radius(6).Clicked() {
					s.docWikiID = link.DocumentID
				}
				ui.Text(c, "共现："+strings.Join(link.Shared, " · ")).FontSize(10).TextColor(t.TextMuted)
				ui.Spacer(c)
				ui.Text(c, fmt.Sprintf("关系 %.2f", link.Score)).FontSize(10).TextColor(t.TextMuted)
			})
		}
	})

	for _, category := range docbase.Categories() {
		var nodes []docbase.WikiNode
		for _, node := range graph.Nodes {
			if node.Category == category.ID {
				nodes = append(nodes, node)
			}
		}
		if len(nodes) == 0 {
			continue
		}
		sectionHeading(c, t, category.Name, fmt.Sprintf("%d 篇", len(nodes)))
		ui.Column(c).Gap(6).Children(func() {
			for _, node := range nodes {
				node := node
				uiCard(c, t, func() {
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, node.Title).FontSize(14).FontWeight(600).SingleLine()
							ui.Text(c, node.Source).FontSize(10).TextColor(t.TextMuted).SingleLine()
							meta := fmt.Sprintf("%d 个关联", len(node.Related))
							if len(node.Terms) > 0 {
								meta += " · " + strings.Join(node.Terms[:minInt(len(node.Terms), 5)], " · ")
							}
							ui.Text(c, meta).FontSize(10).TextColor(t.TextMuted).SingleLine()
						})
						if ui.Button(c, "打开").Padding(2, 8).Radius(6).Clicked() {
							s.docWikiID = node.DocumentID
						}
					})
				})
			}
		})
	}
}

// findWikiNode 按 ID 查找 Wiki 节点。
func (s *Shell) findWikiNode(graph docbase.WikiGraph, id string) *docbase.WikiNode {
	for index := range graph.Nodes {
		if graph.Nodes[index].DocumentID == id {
			return &graph.Nodes[index]
		}
	}
	return nil
}

// wikiDocumentLimit 与 docbase 的 Wiki 文档上限保持一致，用于界面说明。

// minInt 返回两个整数中的较小值。
func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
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
	currentKB, bases, err := resolveDocumentKB(s)
	if err != nil {
		renderStatus(c, t, StatusError, "知识库列表加载失败："+err.Error())
		return
	}
	if currentKB.ID == "" {
		emptyState(c, t, StatusDependencyMissing, "没有可用的知识库",
			"默认知识库尚未创建。请检查本地 SQLite 数据库权限。", nil)
		return
	}
	s.finishDocumentWrite()
	counts, countErr := s.dep.Documents.CountByCategory(context.Background(), s.currentSite.Key, currentKB.ID)
	total := 0
	for _, item := range counts {
		total += item.Count
	}
	busy := s.writingCurrentKB()
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		renderKnowledgeSelector(c, s, bases, currentKB)
		ui.Spacer(c)
		if ui.Button(c, "新建知识库").Disabled(busy).Clicked() {
			s.openKnowledgeForm(actionNewKB)
		}
		if currentKB.Name != docbase.DefaultKnowledgeBaseName {
			if ui.Button(c, "删除空库").Disabled(busy || countErr != nil || total != 0).
				Tooltip("只有空的非默认知识库可删除").Clicked() {
				s.openKnowledgeForm(actionDeleteKB)
			}
		}
		renderDocumentEntries(c, s, "导入目录", "添加文档")
	})
	if s.docKB != currentKB.ID {
		return
	}
	if busy {
		ui.Text(c, "正在写入当前知识库…").FontSize(13).TextColor(t.TextMuted)
	} else if s.docNotice != "" {
		ui.Text(c, s.docNotice).FontSize(13).TextColor(t.TextMuted)
	}
	if countErr != nil {
		renderStatus(c, t, StatusError, "分类计数加载失败："+countErr.Error())
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
		ui.TextInput(c, &s.docQuery).Placeholder("搜索文档内容…").Label("搜索文档").Grow(1).MinWidth(120).
			Tooltip("从本机 SQLite 检索关键词和特征向量；启用模型向量或重排后也会调用对应模型。结果附版本与分块引用。")
		renderDocFilter(c, s, counts)
	})
	renderDocumentList(c, s)
	s.renderDocumentActions(c, currentKB, bases[0].ID)
}

// renderDocumentList 先呈现文档或带引用的检索结果，不把写入字段放进列表。
func renderDocumentList(c *ui.Context, s *Shell) {
	t := c.Theme()

	if query := strings.TrimSpace(s.docQuery); query != "" {
		result, loading := s.documentSearchResult(c, documentSearchKey{site: s.currentSite.Key, kb: s.docKB, category: s.docCategory, query: query})
		if loading {
			renderStatus(c, t, StatusLoading, "正在检索当前知识库…")
			return
		}
		if result.err != nil {
			renderStatus(c, t, StatusError, "检索失败："+result.err.Error())
			if ui.Button(c, "重试检索").Clicked() {
				s.invalidateDocumentSearch()
				c.Invalidate()
			}
			return
		}
		hits := result.hits
		if len(hits) == 0 {
			emptyState(c, t, StatusEmpty, "没有匹配的文档分块", "更换关键词、分类，或清除筛选查看全部文档。", func() {
				if ui.Button(c, "清除筛选").Clicked() {
					s.docQuery, s.docCategory = "", ""
				}
			})
			return
		}
		sectionHeading(c, t, "检索结果", fmt.Sprintf("%d 条", len(hits)))
		ui.Column(c).Gap(8).Children(func() {
			for _, hit := range hits {
				renderDocumentHit(c, t, hit)
			}
		})
		return
	}

	s.invalidateDocumentSearch()
	documents, err := s.dep.Documents.List(context.Background(), s.currentSite.Key, s.docKB, s.docCategory)
	if err != nil {
		renderStatus(c, t, StatusError, "文档加载失败："+err.Error())
		return
	}
	heading := "全部文档"
	if s.docCategory != "" {
		heading = docbase.CategoryName(s.docCategory)
	}
	if len(documents) == 0 {
		if s.docCategory != "" {
			emptyState(c, t, StatusEmpty, "该分类下暂无文档", "可以切换分类或查看全部文档。", func() {
				if ui.Button(c, "清除筛选").Clicked() {
					s.docCategory = ""
				}
			})
		} else {
			emptyState(c, t, StatusEmpty, "文档知识库为空", "添加第一篇文档，或从本机目录导入已有资料。", func() {
				renderDocumentEntries(c, s, "从目录导入", "添加第一篇文档")
			})
		}
		return
	}
	busy := s.writingCurrentKB()
	uiCard(c, t, func() {
		sectionHeading(c, t, heading, fmt.Sprintf("%d 篇", len(documents)))
		for _, document := range documents {
			ui.Divider(c)
			ui.Row(c.Key(document.ID)).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, document.Title).FontSize(16).FontWeight(600).SingleLine().Tooltip(document.Title)
					meta := fmt.Sprintf("%s · v%d · %d 个分块", docbase.CategoryName(document.Category), document.VersionNo, document.Chunks)
					if len(document.Tags) > 0 {
						meta += " · " + strings.Join(document.Tags, " / ")
					}
					ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted).MaxLines(2)
					for _, source := range []string{document.Source, document.SourceURL} {
						if source != "" {
							ui.Text(c, source).FontSize(12).TextColor(t.TextMuted).SingleLine().Tooltip(source)
						}
					}
				})
				if ui.Button(c, "删除").Label("删除文档：" + document.Title).Disabled(busy).Clicked() {
					s.openKnowledgeForm(actionDeleteDoc)
					s.docToDelete = document
				}
			})
		}
	})
}

type documentSearchKey struct{ site, kb, category, query string }

type documentSearchReply struct {
	hits []docbase.Hit
	err  error
}

type documentSearch struct {
	key    documentSearchKey
	cancel context.CancelFunc
	done   <-chan documentSearchReply
	reply  documentSearchReply
}

// invalidateDocumentSearch 取消旧范围的读取并丢弃接收端，服务迟到的回包不会覆盖新结果。
func (s *Shell) invalidateDocumentSearch() {
	if s.docSearch != nil {
		s.docSearch.cancel()
		s.docSearch = nil
	}
}

// documentSearchResult 只缓存当前查询的成功或失败；重绘、编辑草稿都不重新调用模型。
func (s *Shell) documentSearchResult(c *ui.Context, key documentSearchKey) (documentSearchReply, bool) {
	search := s.docSearch
	if search == nil || search.key != key {
		s.invalidateDocumentSearch()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		done := make(chan documentSearchReply, 1)
		search = &documentSearch{key: key, cancel: cancel, done: done}
		s.docSearch = search
		docs := s.dep.Documents
		go func() {
			defer cancel()
			hits, err := docs.Search(ctx, key.site, key.kb, key.query, key.category, 20)
			done <- documentSearchReply{hits: hits, err: err}
			c.Invalidate()
		}()
	}
	if search.done != nil {
		select {
		case search.reply = <-search.done:
			search.done = nil
		default:
			return documentSearchReply{}, true
		}
	}
	return search.reply, false
}

// renderDocumentHit 绘制一条带版本与分块引用的召回结果。
func renderDocumentHit(c *ui.Context, t *ui.Theme, hit docbase.Hit) {
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, hit.Title).FontSize(14).FontWeight(600).Grow(1).MinWidth(0)
			tintedBadge(c, docbase.CategoryName(hit.Category), t.TextMuted)
			if hit.Semantic > 0 {
				tintedBadge(c, "语义", t.Accent)
			}
			tintedBadge(c, fmt.Sprintf("v%d · 分块 %d", hit.Citation.VersionNo, hit.Citation.ChunkNo), t.Accent)
		})
		ui.Text(c, hit.Snippet).FontSize(15).MaxLines(5)
		source := hit.Source
		if source == "" {
			source = hit.DocumentID
		}
		citation := fmt.Sprintf("引用：%s · 字符 %d-%d", source, hit.Citation.Start, hit.Citation.End)
		ui.Text(c, citation).FontSize(12).TextColor(t.TextMuted)
		if hit.SourceURL != "" {
			ui.Text(c, hit.SourceURL).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// renderKnowledgeSelector 只切换资料范围，问答和 Wiki 不提供写入入口。
func renderKnowledgeSelector(c *ui.Context, s *Shell, bases []docbase.KnowledgeBase, current docbase.KnowledgeBase) {
	labels := make([]string, 0, len(bases))
	for _, base := range bases {
		labels = append(labels, base.Name)
	}
	selected := current.Name
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "知识库").FontSize(13)
		if ui.Select(c, &selected, labels).Width(164).Label("当前知识库").Tooltip(current.Description).Changed() {
			for _, base := range bases {
				if base.Name == selected && base.ID != current.ID {
					s.resetDocumentScope(base.ID)
					break
				}
			}
		}
	})
}

// renderDocFilter 只列出有文档的分类；删除最后一篇后仍能清除当前筛选。
func renderDocFilter(c *ui.Context, s *Shell, counts []docbase.CategoryCount) {
	labels, ids := []string{"全部分类"}, []string{""}
	selected := labels[0]
	for _, item := range counts {
		if item.Count == 0 && item.Category.ID != s.docCategory {
			continue
		}
		label := fmt.Sprintf("%s (%d)", item.Category.Name, item.Count)
		labels, ids = append(labels, label), append(ids, item.Category.ID)
		if item.Category.ID == s.docCategory {
			selected = label
		}
	}
	if ui.Select(c, &selected, labels).Width(144).Label("筛选文档分类").Changed() {
		for index, label := range labels {
			if label == selected {
				s.docCategory = ids[index]
				break
			}
		}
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
