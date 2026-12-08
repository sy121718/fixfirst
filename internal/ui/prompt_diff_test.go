package ui

import (
	"strings"
	"testing"
)

func TestCompressChatPromptKeepsFinalQuestion(t *testing.T) {
	system := "系统规则"
	user := strings.Repeat("较早历史\n", 2000) + "\n问题：最终问题"
	system2, user2 := compressChatPrompt(system, user, 800)
	if !strings.Contains(system2, "压缩") || !strings.Contains(user2, "最终问题") || len(user2) >= len(user) {
		t.Fatalf("压缩结果 system=%q user 长度=%d", system2, len(user2))
	}
	if _, unchanged := compressChatPrompt(system, "\n问题：短问题", 800); unchanged != "\n问题：短问题" {
		t.Fatal("预算充足时不应改写")
	}
}

func TestPromptDiffMarksAddedAndRemovedLines(t *testing.T) {
	diff := promptDiff("第一行\n旧行\n第三行", "第一行\n新行\n第三行")
	var added, removed, same int
	for _, line := range diff {
		switch line.Kind {
		case '+':
			added++
			if line.Text != "新行" {
				t.Fatalf("新增行 = %q", line.Text)
			}
		case '-':
			removed++
			if line.Text != "旧行" {
				t.Fatalf("删除行 = %q", line.Text)
			}
		case ' ':
			same++
		}
	}
	if added != 1 || removed != 1 || same != 2 {
		t.Fatalf("差异统计 = +%d -%d 空格%d", added, removed, same)
	}
	large := strings.Repeat("同\n", 600)
	fallback := promptDiff(large, large+"新")
	if len(fallback) == 0 || fallback[len(fallback)-1].Kind != '+' {
		t.Fatal("大文本差异应退化为整段对照")
	}
}
