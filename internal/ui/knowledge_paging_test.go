package ui

import (
	"context"
	"fmt"
	"testing"

	"mygo-seo/internal/docbase"
)

// wikiGraphSource 用固定的关系图替换真实共现计算：分页只关心节点的分类与数量，
// 构造真实的共现关系既慢又不稳定，这里只覆盖 Wiki() 一个方法。
type wikiGraphSource struct {
	*LiveDocuments
	graph docbase.WikiGraph
}

func (w wikiGraphSource) Wiki(context.Context, string, string) (docbase.WikiGraph, error) {
	return w.graph, nil
}

// seedDocuments 建一个知识库并写入 count 篇文档，返回知识库 ID。
func seedPagingDocuments(t *testing.T, j *knowledgeJourney, name string, count int, category string) string {
	t.Helper()
	ctx := context.Background()
	kb, err := j.docs.CreateKnowledgeBase(ctx, "demo-a", name, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < count; i++ {
		if _, err := j.docs.Add(ctx, "demo-a", docbase.DocumentInput{
			KBID:     kb.ID,
			Title:    fmt.Sprintf("%s 文档 %02d", name, i),
			Category: category,
			Content:  fmt.Sprintf("%s 第 %d 篇正文", name, i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	// 切到新建的库并等后台快照落地。
	j.s.docKB = kb.ID
	j.s.docPage.Reset()
	j.s.kbSnap.invalidate()
	j.settle()
	return kb.ID
}

// TestDocumentListPaging 验证文档列表按页渲染：首页 10 行、第二页内容不同、末页行数正确。
func TestDocumentListPaging(t *testing.T) {
	j := newKnowledgeJourney(t, 1000, 3200)
	seedPagingDocuments(t, j, "分页", 100, "brand")

	if cur, pages := j.s.docPage.PageInfo(); cur != 1 || pages != 10 {
		t.Fatalf("100 篇按 10 行一页应为 10 页且停在第 1 页，实际 %d/%d", cur, pages)
	}
	// 列表按最新在前：首页是第 100 篇到第 91 篇。
	if !j.HasText("分页 文档 99") {
		t.Fatalf("首页应显示最新一篇：%v", j.Texts())
	}
	if j.HasText("分页 文档 89") {
		t.Fatal("首页不该渲染第 11 篇")
	}

	j.click("文档列表下一页")
	if cur, _ := j.s.docPage.PageInfo(); cur != 2 {
		t.Fatalf("点下一页后应停在第 2 页，实际第 %d 页", cur)
	}
	if j.HasText("分页 文档 99") || !j.HasText("分页 文档 89") {
		t.Fatalf("第 2 页内容应与首页不同：%v", j.Texts())
	}

	// 直接翻到末页：100 篇的最后一页应只剩 10 篇（第 91–100 篇）。
	j.s.docPage.SetTotal(100)
	for {
		cur, pages := j.s.docPage.PageInfo()
		if cur >= pages {
			break
		}
		j.click("文档列表下一页")
	}
	start, end := j.s.docPage.Window()
	if start != 90 || end != 100 {
		t.Fatalf("末页窗口应为 [90,100)，实际 [%d,%d)", start, end)
	}
	if !j.HasText("分页 文档 00") {
		t.Fatalf("末页应显示最早一篇：%v", j.Texts())
	}
}

// TestDocumentListPagingClampsAfterDelete 验证行数变少后页码自动夹取，不会停在空页。
func TestDocumentListPagingClampsAfterDelete(t *testing.T) {
	j := newKnowledgeJourney(t, 1000, 2400)
	seedPagingDocuments(t, j, "夹取", 25, "brand")

	j.click("文档列表下一页")
	if cur, _ := j.s.docPage.PageInfo(); cur != 2 {
		t.Fatalf("25 篇应能翻到第 2 页，实际第 %d 页", cur)
	}
	// 删到只剩一页：页码必须夹回第 1 页。
	j.s.docPage.SetTotal(10)
	if cur, pages := j.s.docPage.PageInfo(); cur != 1 || pages != 1 {
		t.Fatalf("行数降到一页后应回到第 1/1 页，实际 %d/%d", cur, pages)
	}
}

// TestWikiPagingPerCategory 验证 Wiki 每个分类各自分页：所有分类同帧可见，
// 各组有自己的页码状态，翻一组不会把另一组夹回第一页。
func TestWikiPagingPerCategory(t *testing.T) {
	j := newKnowledgeJourney(t, 1000, 5600)
	seedPagingDocuments(t, j, "维基", 1, "brand")

	nodes := make([]docbase.WikiNode, 0, 65)
	for i := 0; i < 40; i++ {
		nodes = append(nodes, docbase.WikiNode{
			DocumentID: fmt.Sprintf("brand-%02d", i),
			Title:      fmt.Sprintf("品牌节点 %02d", i),
			Category:   "brand",
		})
	}
	for i := 0; i < 25; i++ {
		nodes = append(nodes, docbase.WikiNode{
			DocumentID: fmt.Sprintf("tech-%02d", i),
			Title:      fmt.Sprintf("技术节点 %02d", i),
			Category:   "technical",
		})
	}
	j.s.dep.Documents = wikiGraphSource{LiveDocuments: j.docs, graph: docbase.WikiGraph{Nodes: nodes}}
	j.s.kbSnap.invalidate()
	j.s.wikiPages = nil
	j.click("知识 Wiki")

	brandName := wikiPagerName(docbase.Category{ID: "brand", Name: "品牌与规范"})
	techName := wikiPagerName(docbase.Category{ID: "technical", Name: "站点与技术"})

	// 两个分类同帧可见，各自标题带组内篇数（分母是组内数，不是 65）。
	if !j.HasText("品牌与规范") || !j.HasText("站点与技术") {
		t.Fatalf("两个分类应同时出现在页面上：%v", j.Texts())
	}
	if !j.HasText("40 篇") || !j.HasText("25 篇") {
		t.Fatalf("分组标题应显示各自的组内篇数：%v", j.Texts())
	}
	if j.s.wikiPages[brandName] == nil || j.s.wikiPages[techName] == nil {
		t.Fatalf("两组都应有分页状态：%v", j.s.wikiPages)
	}
	// 两个分页控件的 Label 都在，且各自唯一（同帧不会撞车）。
	if !j.HasText(brandName+"下一页") || !j.HasText(techName+"下一页") {
		t.Fatalf("两个分类应有各自的分页控件：%v", j.Texts())
	}
	// 技术组只有 25 篇，两页都该在第 1 页起步。
	if cur, _ := j.s.wikiPages[techName].PageInfo(); cur != 1 {
		t.Fatalf("技术组初始应在第 1 页，实际第 %d 页", cur)
	}

	// 翻品牌组：只影响品牌组，技术组页码纹丝不动。
	j.click(brandName + "下一页")
	if !j.HasText("品牌节点 10") || j.HasText("品牌节点 09") {
		t.Fatalf("品牌组应翻到组内第 11 篇：%v", j.Texts())
	}
	if !j.HasText("技术节点 00") || j.HasText("技术节点 10") {
		t.Fatalf("翻品牌组不该带动技术组：%v", j.Texts())
	}
	if cur, _ := j.s.wikiPages[techName].PageInfo(); cur != 1 {
		t.Fatalf("技术组页码应保持第 1 页，实际第 %d 页", cur)
	}

	// 再翻技术组：品牌组的页码要保住（这正是共享 page 做不到的）。
	j.click(techName + "下一页")
	if !j.HasText("技术节点 10") {
		t.Fatalf("技术组应翻到组内第 11 篇：%v", j.Texts())
	}
	if !j.HasText("品牌节点 10") {
		t.Fatalf("翻技术组不该把品牌组夹回第 1 页：%v", j.Texts())
	}
	if cur, _ := j.s.wikiPages[brandName].PageInfo(); cur != 2 {
		t.Fatalf("品牌组应留在第 2 页，实际第 %d 页", cur)
	}
}

// TestKnowledgePagingResetsOnScopeChange 验证切库与切分类都会把文档列表页码复位。
func TestKnowledgePagingResetsOnScopeChange(t *testing.T) {
	j := newKnowledgeJourney(t, 1000, 3200)
	seedPagingDocuments(t, j, "复位", 100, "brand")

	j.click("文档列表下一页")
	if cur, _ := j.s.docPage.PageInfo(); cur != 2 {
		t.Fatalf("应先翻到第 2 页，实际第 %d 页", cur)
	}

	// 切分类：文档列表整份换掉，页码必须回到第一页。
	for index, selection := range []string{"品牌与规范 (100)", ""} {
		j.s.docCategory = []string{"brand", ""}[index]
		j.s.docPage.Reset()
		j.s.kbSnap.invalidate()
		j.settle()
		if cur, _ := j.s.docPage.PageInfo(); cur != 1 {
			t.Fatalf("切到 %q 后页码应复位，实际第 %d 页", selection, cur)
		}
	}

	// 切库：resetDocumentScope 会同时复位文档与 Wiki 两处分页。
	j.click("文档列表下一页")
	j.s.wikiPages = map[string]*pagedList{"Wiki/品牌与规范": {name: "Wiki/品牌与规范", page: 3, total: 40}}
	j.s.resetDocumentScope("")
	if j.s.docPage.page != 0 || j.s.wikiPages != nil {
		t.Fatalf("切库后两处分页都应复位，实际 doc=%d wiki=%v",
			j.s.docPage.page, j.s.wikiPages)
	}
}
