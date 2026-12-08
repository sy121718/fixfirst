package ui

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/docbase"
)

// 知识库页签序号：与 renderKnowledgeCenter 的 segmented 顺序一致。
const (
	knowledgeTabDocs = 0
	knowledgeTabQA   = 1
	knowledgeTabWiki = 2
	knowledgeTabMemo = 3
)

// knowledgeSnapshot 是知识库页一次后台加载的只读数据集合。
//
// 四个 tab 只各取自己需要的那部分，其余字段留零值：
//
//	文档资料（0）：知识库列表 + 分类计数 + 文档列表 + AI 配置（导入表单要用）
//	知识问答（1）：知识库列表 + AI 配置（本机读盘）
//	知识 Wiki（2）：知识库列表 + 共现关系图
//	记忆笔记（3）：不读这里，走 memorySnapshot
//
// 每个字段自带错误而不是整份快照一个 err：分类计数失败不该把已经拿到的
// 文档列表一起藏起来。整体失败（例如数据源 panic）才由 snapshotState 的
// errText 表达。
type knowledgeSnapshot struct {
	bases    []docbase.KnowledgeBase
	basesErr error

	aiCfg aicfg.Config
	aiErr error

	wiki    docbase.WikiGraph
	wikiErr error

	counts    []docbase.CategoryCount
	countsErr error

	documents []docbase.Document
	docsErr   error

	// kbID 是本次取数实际使用的知识库；空字符串表示当时站点下还没有知识库。
	kbID string
}

// knowledgeSnapshotKey 把作用域编码成快照 key：tab、站点、知识库、分类。
//
// tab 进 key 是为了让"切 tab 只重载该 tab 需要的数据"，同时保证来回切 tab
// 时不会看到上一个 tab 的数据。分类进 key 让文档列表按筛选条件独立加载。
func knowledgeSnapshotKey(tab int, siteKey, kbID, category string) string {
	return fmt.Sprintf("kb|%d|%s|%s|%s", tab, siteKey, kbID, category)
}

// loadKnowledge 在后台取数：不碰 *ui.Context，也不修改任何 Shell 字段。
func (s *Shell) loadKnowledge(ctx context.Context, tab int, siteKey, kbID, category string) (knowledgeSnapshot, error) {
	snap := knowledgeSnapshot{kbID: kbID}
	docs := s.dep.Documents
	if docs == nil {
		return snap, nil
	}
	// 知识问答要 AI 配置判断对话/向量是否就绪，文档资料的导入表单要显示视觉
	// 增强开关——两处都在这里读盘，render 与表单闭包都不再每帧碰配置文件。
	if tab == knowledgeTabDocs || tab == knowledgeTabQA {
		snap.aiCfg, snap.aiErr = aicfg.Load()
	}
	bases, err := docs.ListKnowledgeBases(ctx, siteKey)
	if err != nil {
		// 知识库列表是四个 tab 的共同前置，拿不到就到此为止，由面板显示原因。
		snap.basesErr = err
		return snap, nil
	}
	snap.bases = bases
	if kbID == "" && len(bases) > 0 {
		// 首屏还没选中库时直接按默认库取数，省掉"先拿列表、下一帧再拿数据"的
		// 第二轮加载；面板随后把 docKB 收敛到同一个库，key 不再变化。
		kbID = bases[0].ID
		snap.kbID = kbID
	}
	if kbID == "" {
		// 站点下还没有知识库：计数/文档/关系图都无从取起，交给面板提示先导入。
		return snap, nil
	}
	switch tab {
	case knowledgeTabQA:
		// 问答页只需要知识库列表与 AI 配置，上面已经取好。
	case knowledgeTabWiki:
		snap.wiki, snap.wikiErr = docs.Wiki(ctx, siteKey, kbID)
	default:
		snap.counts, snap.countsErr = docs.CountByCategory(ctx, siteKey, kbID)
		snap.documents, snap.docsErr = docs.List(ctx, siteKey, kbID, category)
	}
	return snap, nil
}

// refreshKnowledge 每帧调用，零 I/O：首帧或作用域变化时启动一次后台加载。
func (s *Shell) refreshKnowledge(c *ui.Context, tab int, siteKey, kbID, category string) {
	key := knowledgeSnapshotKey(tab, siteKey, kbID, category)
	snapshotRefresh(s, c, &s.kbSnap, key, func(ctx context.Context) (knowledgeSnapshot, error) {
		return s.loadKnowledge(ctx, tab, siteKey, kbID, category)
	})
}

// knowledgeReady 读取知识库快照，并按加载态决定这一帧能否继续渲染内容。
//
// 返回 false 表示已经画出了加载态/错误态，调用方应立即 return：绝不把
// "还没加载"伪装成"没有资料"。
func knowledgeReady(c *ui.Context, s *Shell, t *ui.Theme, loadingText string) (knowledgeSnapshot, bool) {
	snap, status, errText := s.kbSnap.peek()
	switch status {
	case StatusLoading:
		renderStatus(c, t, StatusLoading, loadingText)
		return snap, false
	case StatusError:
		renderStatus(c, t, StatusError, "知识库加载失败："+errText)
		if ui.Button(c, "重试").Clicked() {
			s.kbSnap.invalidate()
		}
		return snap, false
	}
	return snap, true
}
