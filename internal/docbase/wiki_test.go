package docbase

import (
	"context"
	"strings"
	"testing"
)

func TestWikiBuildsRelatedDocuments(t *testing.T) {
	store, _ := openStore(t)
	ctx := context.Background()
	inputs := []DocumentInput{
		{Title: "标题规范", Source: "title.md", Category: "content", Tags: []string{"标题", "内链"},
			Content: "标题需要覆盖核心关键词。正文内链使用描述性锚文本，标题与内链共同影响页面结构。"},
		{Title: "页面结构", Source: "structure.md", Category: "content", Tags: []string{"标题", "内链"},
			Content: "页面结构包含标题层级与内链布局。标题与内链需要保持描述性，避免堆砌关键词。"},
		{Title: "财务报销", Source: "finance.md", Category: "reference", Tags: []string{"报销"},
			Content: "报销流程需要发票与审批，和网站内容无关。"},
	}
	for _, input := range inputs {
		if _, _, err := store.Ingest(ctx, "site-a", input); err != nil {
			t.Fatal(err)
		}
	}
	graph, err := store.Wiki(ctx, "site-a", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) != 3 {
		t.Fatalf("Wiki 节点数 = %d", len(graph.Nodes))
	}
	related := map[string][]string{}
	for _, node := range graph.Nodes {
		for _, link := range node.Related {
			related[node.Title] = append(related[node.Title], link.Title)
			if len(link.Shared) == 0 {
				t.Fatalf("%s → %s 缺少共现词", node.Title, link.Title)
			}
		}
	}
	if !containsTitle(related["标题规范"], "页面结构") || !containsTitle(related["页面结构"], "标题规范") {
		t.Fatalf("相关文档关系缺失: %+v", related)
	}
	if containsTitle(related["财务报销"], "标题规范") || containsTitle(related["标题规范"], "财务报销") {
		t.Fatalf("无关文档不应关联: %+v", related)
	}
	for _, node := range graph.Nodes {
		if node.Title == "标题规范" && !strings.Contains(node.Summary, "标题") {
			t.Fatalf("摘要缺失: %+v", node)
		}
	}
}

func containsTitle(titles []string, want string) bool {
	for _, title := range titles {
		if title == want {
			return true
		}
	}
	return false
}
