package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/docbase"
	"mygo-seo/internal/docparse"
)

const (
	actionNewKB     = "knowledge.new"
	actionDeleteKB  = "knowledge.delete"
	actionAddDoc    = "document.add"
	actionImportDoc = "document.import"
	actionDeleteDoc = "document.delete"
	actionAddNote   = "memory.add"
	defaultCategory = "reference"
)

// knowledgeForms 区分编辑草稿和列表状态；打开表单不重启当前检索。
type knowledgeForms struct {
	knowledgeDraft
	docWrite  *documentWrite   // 当前表单提交的操作；离开后不再展示其回报。
	docWrites []*documentWrite // 已提交但尚未消费的操作；回到原库仍需刷新数据。
	docSearch *documentSearch
}

type knowledgeDraft struct {
	docKBName, docKBDescription              string
	docTitle, docSourceURL, docTags, docBody string
	docNewCategory                           string
	docDir, docInitialDir, docImportCategory string
	memoryTitle, memoryBody                  string
	docToDelete                              docbase.Document
	knowledgeError                           string
}

type documentWrite struct {
	site, kb, action string
	done             <-chan documentWriteResult
}

type documentWriteResult struct {
	notice  string
	failed  bool
	changed bool
}

// openKnowledgeForm 每次打开都重新初始化草稿；导入目录与手写文档不共用分类。
func (s *Shell) openKnowledgeForm(id string) {
	if id != actionAddNote && s.writingCurrentKB() {
		return
	}
	s.knowledgeDraft = knowledgeDraft{}
	switch id {
	case actionAddDoc:
		s.docNewCategory = defaultCategory
	case actionImportDoc:
		s.docInitialDir = s.dep.Documents.DefaultDirectory()
		s.docDir, s.docImportCategory = s.docInitialDir, defaultCategory
	}
	s.openAction(id)
}

// renderDocumentEntries 供工具栏与空库共用，入口只打开对应操作，不直接写入。
func renderDocumentEntries(c *ui.Context, s *Shell, importLabel, addLabel string) {
	busy := s.writingCurrentKB()
	if ui.Button(c, importLabel).Disabled(busy).Clicked() {
		s.openKnowledgeForm(actionImportDoc)
	}
	if primaryButton(c, addLabel).Disabled(busy).Clicked() {
		s.openKnowledgeForm(actionAddDoc)
	}
}

func (s *Shell) renderKnowledgeForm(c *ui.Context, spec actionSpec, submitLabel string, fields, submit func()) {
	busy := s.docWrite != nil
	if busy {
		spec.Dirty, spec.CloseLabel = false, "关闭"
	}
	s.renderAction(c, spec, func() {
		if busy {
			ui.Text(c, "正在写入当前知识库。关闭窗口不会中止已提交的操作。").FontSize(15)
			return
		}
		if s.knowledgeError != "" {
			ui.Text(c, s.knowledgeError).FillWidth().FontSize(13).TextColor(c.Theme().Danger)
		}
		fields()
	}, func() {
		if primaryButton(c, submitLabel).Disabled(busy).Clicked() {
			submit()
		}
	})
}

// renderDocumentActions 只为当前操作挂载字段；共享操作层校验页面、站点和目标库。
func (s *Shell) renderDocumentActions(c *ui.Context, kb docbase.KnowledgeBase, defaultKB string) {
	t := c.Theme()
	siteKey, docs := s.currentSite.Key, s.dep.Documents
	// 视觉增强开关来自知识库快照（tab 0 已读盘），表单闭包不再每帧读配置。
	snap, _, _ := s.kbSnap.peek()
	switch {
	case s.actionOpen(actionNewKB):
		spec := actionSpec{ID: actionNewKB, Title: "新建知识库", Dirty: s.docKBName != "" || s.docKBDescription != ""}
		s.renderKnowledgeForm(c, spec, "创建知识库", func() {
			formField(c, t, "名称", func() {
				ui.TextInput(c, &s.docKBName).FillWidth().Label("知识库名称").Placeholder("例如：品牌规范")
			})
			formField(c, t, "用途说明（可选）", func() {
				ui.TextInput(c, &s.docKBDescription).FillWidth().Label("知识库说明")
			})
		}, func() {
			name := strings.TrimSpace(s.docKBName)
			if name == "" {
				s.knowledgeError = "知识库名称不能为空"
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			base, err := docs.CreateKnowledgeBase(ctx, siteKey, name, s.docKBDescription)
			if err != nil {
				s.knowledgeError = "创建失败：" + err.Error()
				return
			}
			s.closeAction()
			s.resetDocumentScope(base.ID)
			s.docNotice = "已创建知识库：" + base.Name
		})
	case s.actionOpen(actionAddDoc):
		dirty := s.docTitle != "" || s.docSourceURL != "" || s.docTags != "" || s.docBody != "" || s.docNewCategory != defaultCategory
		spec := actionSpec{ID: actionAddDoc, Title: "添加文档 · " + kb.Name, Drawer: true, Dirty: dirty}
		s.renderKnowledgeForm(c, spec, "保存文档", func() {
			formField(c, t, "标题（可选）", func() {
				ui.TextInput(c, &s.docTitle).FillWidth().Label("文档标题").Placeholder("留空时按保存时间命名")
			})
			formField(c, t, "来源 URL（可选）", func() {
				ui.TextInput(c, &s.docSourceURL).FillWidth().Label("来源 URL")
			})
			formField(c, t, "分类", func() { renderWriteCategory(c, "文档分类", &s.docNewCategory) })
			formField(c, t, "标签（可选）", func() {
				ui.TextInput(c, &s.docTags).FillWidth().Label("文档标签").Placeholder("用英文逗号分隔")
			})
			formField(c, t, "正文", func() {
				ui.TextArea(c, &s.docBody).FillWidth().Height(240).FontSize(16).Label("文档内容").Placeholder("粘贴正文、规范或研究资料…")
			})
		}, func() {
			body := strings.TrimSpace(s.docBody)
			if body == "" {
				s.knowledgeError = "文档内容不能为空"
				return
			}
			title := strings.TrimSpace(s.docTitle)
			if title == "" {
				title = "文档 " + time.Now().Format("01-02 15:04")
			}
			input := docbase.DocumentInput{KBID: kb.ID, Title: title, SourceURL: strings.TrimSpace(s.docSourceURL),
				Kind: "doc", Category: s.docNewCategory, Tags: splitTags(s.docTags), Content: body}
			s.startDocumentWrite(c, actionAddDoc, func(ctx context.Context) documentWriteResult {
				doc, err := docs.Add(ctx, siteKey, input)
				if err != nil {
					return documentWriteResult{notice: "保存失败：" + err.Error(), failed: true}
				}
				return documentWriteResult{notice: fmt.Sprintf("已保存：%s（v%d，%d 个分块）", doc.Title, doc.VersionNo, doc.Chunks), changed: true}
			})
		})
	case s.actionOpen(actionImportDoc):
		spec := actionSpec{ID: actionImportDoc, Title: "导入目录 · " + kb.Name,
			Dirty: s.docDir != s.docInitialDir || s.docImportCategory != defaultCategory}
		s.renderKnowledgeForm(c, spec, "开始导入", func() {
			formField(c, t, "本机目录", func() {
				ui.TextInput(c, &s.docDir).FillWidth().Label("知识库目录")
			})
			formField(c, t, "分类", func() { renderWriteCategory(c, "导入分类", &s.docImportCategory) })
			ui.Text(c, "支持 "+strings.Join(docparse.SupportedExtensions(), " / ")+"；复杂格式由内置 Docling 解析。扫描件/图片需先在设置 → AI 提供方启用文档 OCR/视觉增强；SVG/CAD/GLB 为纯 Go 解析。相同路径的文件更新版本。").FontSize(13).TextColor(t.TextMuted)
			if snap.aiErr == nil && snap.aiCfg.DoclingVision {
				settingsNote(c, "已启用文档 OCR/视觉增强：扫描页/疑难页会发送到已配置的多模态模型，OCR 与视觉各自最多 20 页。", t.Warning)
			}
		}, func() {
			dir, category := strings.TrimSpace(s.docDir), s.docImportCategory
			if dir == "" {
				s.knowledgeError = "导入目录不能为空"
				return
			}
			s.startDocumentWrite(c, actionImportDoc, func(ctx context.Context) documentWriteResult {
				result, err := docs.ImportDirectory(ctx, siteKey, kb.ID, dir, category)
				notice := fmt.Sprintf("已导入 %d，更新 %d，跳过 %d", result.Imported, result.Updated, result.Skipped)
				if err != nil || len(result.Errors) > 0 {
					if err != nil {
						result.Errors = append(result.Errors, err.Error())
					}
					return documentWriteResult{notice: notice + "；导入未全部完成：\n" + strings.Join(result.Errors, "\n"),
						failed: true, changed: result.Imported > 0 || result.Updated > 0}
				}
				return documentWriteResult{notice: notice, changed: true}
			})
		})
	case s.actionOpen(actionDeleteKB), s.actionOpen(actionDeleteDoc):
		deleteKB := s.actionOpen(actionDeleteKB)
		doc := s.docToDelete
		id, kind, name := actionDeleteDoc, "文档", doc.Title
		detail := "删除后将不再出现在文档列表和检索结果中。"
		if deleteKB {
			id, kind, name = actionDeleteKB, "知识库", kb.Name
			detail = "只有空的非默认知识库可以删除。"
		}
		s.renderKnowledgeForm(c, actionSpec{ID: id, Title: "删除" + kind + " · " + name}, "确认删除"+kind, func() {
			ui.Text(c, "确定删除「"+name+"」？"+detail).FontSize(15)
		}, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var err error
			if deleteKB {
				err = docs.DeleteKnowledgeBase(ctx, siteKey, kb.ID)
			} else if doc.ID == "" || doc.SiteKey != siteKey || doc.KBID != kb.ID {
				s.knowledgeError = "文档不属于当前站点或知识库"
				return
			} else {
				err = docs.Delete(ctx, doc.ID)
			}
			if err != nil {
				s.knowledgeError = "删除失败：" + err.Error()
				return
			}
			s.closeAction()
			if deleteKB {
				s.resetDocumentScope(defaultKB)
			} else {
				s.invalidateDocumentSearch()
				// 少一行就少一行：先把页码夹到剩下的范围里，重载完成前也不会停在空页。
				s.docPage.SetTotal(max(0, s.docPage.total-1))
				s.kbSnap.invalidate()
			}
			s.docNotice = "已删除" + kind + "：" + name
		})
	}
}

func renderWriteCategory(c *ui.Context, label string, id *string) {
	categories := docbase.Categories()
	labels := make([]string, 0, len(categories))
	for _, category := range categories {
		labels = append(labels, category.Name)
	}
	selected := docbase.CategoryName(*id)
	if ui.Select(c, &selected, labels).FillWidth().Label(label).Changed() {
		for _, category := range categories {
			if category.Name == selected {
				*id = category.ID
				break
			}
		}
	}
}

// startDocumentWrite 把可能解析文件或调用向量模型的写入移出界面线程。
// 调用方捕获提交时的站点、知识库及输入；工作线程不读取或修改 Shell。
func (s *Shell) startDocumentWrite(c *ui.Context, id string, work func(context.Context) documentWriteResult) {
	if s.docWrite != nil || !s.actionOpen(id) {
		return
	}
	done := make(chan documentWriteResult, 1)
	s.docWrite = &documentWrite{site: s.currentSite.Key, kb: s.docKB, action: id, done: done}
	s.docWrites = append(s.docWrites, s.docWrite)
	s.docNotice, s.knowledgeError = "", ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		done <- work(ctx)
		c.Invalidate()
	}()
}

// writingCurrentKB 在返回仍有写入的原库时，也防止重复提交或误删看似空的库。
func (s *Shell) writingCurrentKB() bool {
	return slices.ContainsFunc(s.docWrites, func(job *documentWrite) bool {
		return s.currentSite != nil && job.site == s.currentSite.Key && job.kb == s.docKB
	})
}

// finishDocumentWrite 在界面线程消费回包。已经离开的表单只刷新匹配库的数据，不展示旧提示。
func (s *Shell) finishDocumentWrite() {
	for i := len(s.docWrites) - 1; i >= 0; i-- {
		job := s.docWrites[i]
		var result documentWriteResult
		select {
		case result = <-job.done:
			s.docWrites = slices.Delete(s.docWrites, i, i+1)
		default:
			continue
		}
		if result.changed && job.site == s.currentSite.Key && job.kb == s.docKB {
			s.invalidateDocumentSearch()
			// 导入/新增改变了分类计数、文档列表与共现关系：立即作废快照，
			// 让下一帧就重新读取，而不是等用户下次进面板。
			s.kbSnap.invalidate()
		}
		if job != s.docWrite {
			continue
		}
		s.docWrite = nil
		if s.actionOpen(job.action) {
			if result.failed {
				s.knowledgeError, s.docNotice = result.notice, ""
				continue
			}
			s.closeAction()
		}
		s.docNotice = result.notice
	}
}
