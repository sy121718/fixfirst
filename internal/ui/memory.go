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
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.TextInput(c, &s.memoryQuery).Placeholder("搜索笔记与任务记忆…").
			Label("搜索记忆").Grow(1)
		tintedBadge(c, "本地关键词 + 特征向量", t.Accent)
	})
	ui.Text(c, "SQLite 存储；关键词与本地特征向量共同排序，并保留来源。特征向量用于相似度，不是模型语义检索。").
		FontSize(11).TextColor(t.TextMuted)
	ui.Row(c).Gap(8).Children(func() {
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
		if s.memoryNotice != "" {
			ui.Text(c, s.memoryNotice).FontSize(11).TextColor(t.TextMuted)
		}
	})
	ui.Collapsible(c, "添加笔记", &s.memoryComposerOpen, func() {
		uiCard(c, t, func() {
			ui.TextInput(c, &s.memoryTitle).Placeholder("标题（可选）").Label("笔记标题")
			ui.TextArea(c, &s.memoryBody).Placeholder("记录结论、来源或需要下次记得的上下文…").
				Label("笔记内容").Height(100)
			if ui.PrimaryButton(c, "保存笔记").Clicked() {
				body := strings.TrimSpace(s.memoryBody)
				if body == "" {
					s.memoryNotice = "笔记内容不能为空"
				} else {
					title := strings.TrimSpace(s.memoryTitle)
					if title == "" {
						title = "笔记 " + time.Now().Format("01-02 15:04")
					}
					entry := memory.Entry{
						Kind: "note", Title: title, Text: body,
						Source: "本机笔记",
					}
					if _, _, err := s.dep.Memory.Add(entry); err != nil {
						s.memoryNotice = "保存失败：" + err.Error()
					} else {
						s.memoryNotice = "笔记已保存"
						s.memoryTitle = ""
						s.memoryBody = ""
					}
				}
			}
		})
	})

	hits := s.dep.Memory.Search(s.memoryQuery, 30)
	sectionHeading(c, t, "召回结果", fmt.Sprintf("%d 条", len(hits)))
	if len(hits) == 0 {
		emptyState(c, t, StatusEmpty, "没有匹配的记忆",
			"先添加一条笔记，或同步已完成的自动化任务。", nil)
		return
	}
	ui.Column(c).Gap(8).Children(func() {
		for _, hit := range hits {
			renderMemoryHit(c, t, hit)
		}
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
