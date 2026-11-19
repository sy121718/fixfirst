package memory

import (
	"path/filepath"
	"testing"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
)

func TestSearchChineseAndEnglish(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "memory.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = store.Add(Entry{
		Kind: "note", Title: "演示站点 SEO 结论", Text: "首页标题需要覆盖核心关键词，并补充内链。",
		Source: "本机笔记",
	})
	if err != nil {
		t.Fatal(err)
	}
	if hits := store.Search("核心关键词", 10); len(hits) != 1 {
		t.Fatalf("中文关键词召回 = %d，期望 1", len(hits))
	}
	if hits := store.Search("SEO", 10); len(hits) != 1 {
		t.Fatalf("英文关键词召回 = %d，期望 1", len(hits))
	}
	if hits := store.Search("不存在的词", 10); len(hits) != 0 {
		t.Fatalf("无关查询不应召回: %+v", hits)
	}
}

func TestTaskMemoryIsDeduplicated(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "memory.json"))
	if err != nil {
		t.Fatal(err)
	}
	task := automation.Task{
		ID: "task-1", Title: "每日检查", SiteLabel: "演示站点",
		WorkflowTitle: "每日搜索机会检查", Status: automation.StatusComplete,
		Result: &contracts.Result{
			Status: contracts.StatusComplete,
			Data:   []byte(`{"rows":[{"query":"敏感查询"}],"indexed":120,"notIndexed":null}`),
		},
		Evidence: []automation.Evidence{
			{Label: "报告数据", Detail: "rows: 1"},
			{Label: "提示", Detail: "演示结论"},
		},
	}
	entry, ok := EntryFromTask(task)
	if !ok {
		t.Fatal("已完成任务应生成记忆")
	}
	if entry.Title == "" || entry.Source != "task:task-1" {
		t.Fatalf("任务记忆字段错误: %+v", entry)
	}
	if contains(entry.Text, "敏感查询") {
		t.Fatalf("任务记忆不应保存原始查询行: %q", entry.Text)
	}
	first, created, err := store.Add(entry)
	if err != nil || !created {
		t.Fatalf("首次写入失败: %v created=%v", err, created)
	}
	second, created, err := store.Add(entry)
	if err != nil || created || second.ID != first.ID {
		t.Fatalf("同来源记忆应去重: %v created=%v id=%s/%s", err, created, first.ID, second.ID)
	}
}

func contains(text, part string) bool {
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
