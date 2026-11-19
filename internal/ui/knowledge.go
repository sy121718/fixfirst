package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/docbase"
	"mygo-seo/internal/docparse"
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
			// 选择即时写入 s.knowledgeTab。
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
		s.docKB = current.ID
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
	renderDocKnowledgeBase(c, s, t, bases, current)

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

// clearDocAnswer 清除问答结果，并让仍在执行的回答作废。
func (s *Shell) clearDocAnswer() {
	s.docJobMu.Lock()
	s.docAnswerToken++
	s.docAnswer = nil
	s.docAnswerErr = ""
	s.docAsking = false
	s.docJobMu.Unlock()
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
	siteKey := s.currentSite.Key
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		answer, err := s.dep.Documents.Ask(ctx, siteKey, kbID, question, 8)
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
	siteKey := s.currentSite.Key
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		result, err := s.dep.Documents.RebuildVectors(ctx, siteKey, kbID)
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
	renderDocKnowledgeBase(c, s, t, bases, current)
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
	if s.docDir == "" {
		s.docDir = s.dep.Documents.DefaultDirectory()
	}
	if s.docNewCategory == "" {
		s.docNewCategory = "reference"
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
	renderDocKnowledgeBase(c, s, t, bases, currentKB)
	renderDocCategories(c, s, t)
	aiCfg, aiCfgErr := aicfg.Load()
	semantic := aiCfgErr == nil && aiCfg.EmbeddingReady()
	searchBadge := "SQLite · 关键词 + 特征向量"
	searchNote := "文档、版本、分块与引用均保存在本机 SQLite；检索为关键词 + 本地特征向量。"
	if semantic {
		searchBadge = "SQLite · " + aiCfg.EmbeddingModel
		searchNote = "文档、版本、分块与引用均保存在本机 SQLite；检索为关键词 + 模型语义向量 + 本地特征向量" +
			"，配置 rerank 时再做一次排序。"
	}
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.TextInput(c, &s.docQuery).Placeholder("搜索文档内容…").Label("搜索文档").Grow(1)
		tintedBadge(c, searchBadge, t.Accent)
	})
	ui.Text(c, searchNote).FontSize(11).TextColor(t.TextMuted)
	ui.Collapsible(c, "导入目录 / 添加文档", &s.docComposerOpen, func() {
		uiCard(c, t, func() {
			sectionHeading(c, t, "导入目录", "支持 "+strings.Join(docparse.SupportedExtensions(), " / "))
			ui.Text(c, "DOCX/PPTX 在本地解析；PDF 需要系统 pdftotext，缺失时逐文件返回 dependency_missing。").
				FontSize(11).TextColor(t.TextMuted)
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
					result, err := s.dep.Documents.ImportDirectory(ctx, s.currentSite.Key, s.docKB, s.docDir, s.docNewCategory)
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
						KBID: s.docKB, Title: title, SourceURL: strings.TrimSpace(s.docSourceURL), Kind: "doc",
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
		hits, err := s.dep.Documents.Search(context.Background(), s.currentSite.Key, s.docKB, s.docQuery, s.docCategory, 20)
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

	documents, err := s.dep.Documents.List(context.Background(), s.currentSite.Key, s.docKB, s.docCategory)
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
			if hit.Semantic > 0 {
				tintedBadge(c, "语义", t.Accent)
			}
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

// renderDocKnowledgeBase 绘制知识库容器选择与创建/删除入口。
func renderDocKnowledgeBase(c *ui.Context, s *Shell, t *ui.Theme, bases []docbase.KnowledgeBase, current docbase.KnowledgeBase) {
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
			tintedBadge(c, "知识库", t.Accent)
			labels := make([]string, 0, len(bases))
			for _, base := range bases {
				labels = append(labels, base.Name)
			}
			selected := current.Name
			if ui.Select(c, &selected, labels).Width(200).Label("当前知识库").Changed() {
				for _, base := range bases {
					if base.Name == selected {
						s.docKB = base.ID
						s.clearDocAnswer()
						break
					}
				}
			}
			ui.Spacer(c)
			if current.Name != docbase.DefaultKnowledgeBaseName {
				if ui.Button(c, "删除当前知识库").Padding(2, 8).Radius(6).
					Tooltip("仅空知识库可删除；默认知识库不可删除").Clicked() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					err := s.dep.Documents.DeleteKnowledgeBase(ctx, s.currentSite.Key, current.ID)
					cancel()
					if err != nil {
						s.docKBNotice = "删除失败：" + err.Error()
					} else {
						s.docKBNotice = "知识库已删除"
						s.docKB = bases[0].ID
						s.clearDocAnswer()
					}
				}
			}
		})
		if current.Description != "" {
			ui.Text(c, current.Description).FontSize(11).TextColor(t.TextMuted)
		}
		if s.docKBNotice != "" {
			ui.Text(c, s.docKBNotice).FontSize(11).TextColor(t.TextMuted)
		}
	})
	ui.Collapsible(c, "新建知识库", &s.docKBCreateOpen, func() {
		uiCard(c, t, func() {
			sectionHeading(c, t, "新建知识库", "按品牌、产品线或项目拆分资料")
			ui.TextInput(c, &s.docKBName).Placeholder("例如：品牌规范、2026 产品资料").
				Label("知识库名称")
			ui.TextInput(c, &s.docKBDescription).Placeholder("用途说明（可选）").
				Label("知识库说明")
			ui.Row(c).Gap(8).Children(func() {
				if ui.PrimaryButton(c, "创建").Clicked() {
					name := strings.TrimSpace(s.docKBName)
					if name == "" {
						s.docKBNotice = "知识库名称不能为空"
						return
					}
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					base, err := s.dep.Documents.CreateKnowledgeBase(ctx, s.currentSite.Key, name, s.docKBDescription)
					cancel()
					if err != nil {
						s.docKBNotice = "创建失败：" + err.Error()
						return
					}
					s.docKB = base.ID
					s.clearDocAnswer()
					s.docKBName, s.docKBDescription = "", ""
					s.docKBCreateOpen = false
					s.docKBNotice = "已创建知识库：" + base.Name
				}
				if ui.Button(c, "取消").Clicked() {
					s.docKBNotice = ""
					s.docKBCreateOpen = false
				}
			})
		})
	})
}

// renderDocCategories 绘制知识分类筛选与计数。
func renderDocCategories(c *ui.Context, s *Shell, t *ui.Theme) {
	counts, err := s.dep.Documents.CountByCategory(context.Background(), s.currentSite.Key, s.docKB)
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
