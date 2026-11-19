package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/memory"
)

// renderMemoryCenter 绘制本地资料、笔记与任务记忆的关键词召回。
func renderMemoryCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
		ui.TextInput(c, &s.memoryQuery).Placeholder("搜索笔记与任务记忆…").Label("搜索记忆").Grow(1).MinWidth(120).
			Tooltip("在本机 SQLite 中按关键词与本地特征向量召回，保留来源。")
		sync := ui.Button(c, "同步已完成任务").
			Disabled(s.dep.Automation == nil)
		if sync.Clicked() && s.dep.Automation != nil {
			added, err := s.dep.Memory.SyncTasks(s.dep.Automation.List())
			if err != nil {
				s.memoryNotice = "同步失败：" + err.Error()
			} else if added == 0 {
				s.memoryNotice = "已完成任务都已写入记忆"
			} else {
				s.memoryNotice = fmt.Sprintf("新增 %d 条任务记忆", added)
			}
		}
		if ui.PrimaryButton(c, "写笔记").Clicked() {
			s.openKnowledgeForm(actionAddNote)
		}
	})
	if s.memoryNotice != "" {
		ui.Text(c, s.memoryNotice).FontSize(13).TextColor(t.TextMuted)
	}
	hits := s.dep.Memory.Search(s.memoryQuery, 30)
	if len(hits) == 0 {
		emptyState(c, t, StatusEmpty, "没有匹配的记忆",
			"更换关键词、写一条笔记，或同步已完成的自动化任务。", nil)
	} else {
		sectionHeading(c, t, "召回结果", fmt.Sprintf("%d 条", len(hits)))
		ui.Column(c).Gap(8).Children(func() {
			for _, hit := range hits {
				renderMemoryHit(c, t, hit)
			}
		})
	}
	if !s.actionOpen(actionAddNote) {
		return
	}
	spec := actionSpec{ID: actionAddNote, Title: "写本机笔记", Drawer: true, Dirty: s.memoryTitle != "" || s.memoryBody != ""}
	s.renderKnowledgeForm(c, spec, "保存笔记", func() {
		formField(c, t, "标题（可选）", func() {
			ui.TextInput(c, &s.memoryTitle).FillWidth().Label("笔记标题").Placeholder("留空时按保存时间命名")
		})
		formField(c, t, "笔记正文", func() {
			ui.TextArea(c, &s.memoryBody).FillWidth().Height(260).FontSize(16).Label("笔记内容").Placeholder("记录结论、来源或下次要记得的上下文…")
		})
	}, func() {
		body := strings.TrimSpace(s.memoryBody)
		if body == "" {
			s.knowledgeError = "笔记内容不能为空"
			return
		}
		title := strings.TrimSpace(s.memoryTitle)
		if title == "" {
			title = "笔记 " + time.Now().Format("01-02 15:04")
		}
		if _, _, err := s.dep.Memory.Add(memory.Entry{Kind: "note", Title: title, Text: body, Source: "本机笔记"}); err != nil {
			s.knowledgeError = "保存失败：" + err.Error()
			return
		}
		s.memoryNotice = "笔记已保存"
		s.closeAction()
	})
}

// renderMemoryHit 绘制一条召回结果与来源。
func renderMemoryHit(c *ui.Context, t *ui.Theme, hit memory.Hit) {
	entry := hit.Entry
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			tintedBadge(c, memoryKindLabel(entry.Kind), memoryKindColor(t, entry.Kind))
			ui.Text(c, entry.Title).FontSize(14).FontWeight(600).Grow(1).MinWidth(0).MaxLines(2)
			ui.Text(c, formatTaskTime(entry.CreatedAt)).FontSize(10).TextColor(t.TextMuted)
		})
		ui.Text(c, hit.Snippet).FontSize(12).TextColor(t.TextMuted).MaxLines(5)
		ui.Text(c, "来源："+entry.Source).FontSize(10).TextColor(t.TextMuted)
	})
}

func memoryKindLabel(kind string) string {
	switch kind {
	case "doc":
		return "资料"
	case "memory":
		return "任务记忆"
	case "reference":
		return "SEO 规范"
	default:
		return "笔记"
	}
}

func memoryKindColor(t *ui.Theme, kind string) ui.Color {
	switch kind {
	case "doc":
		return t.Accent
	case "memory":
		return t.Success
	case "reference":
		return t.Accent
	default:
		return t.Warning
	}
}
