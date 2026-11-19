package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"mygo-seo/internal/docbase"
)

// previewDocuments 使用专属临时 SQLite 与演示 Markdown；不读取工作目录，不接入任何模型。
type previewDocuments struct {
	*docbase.Store
	dir string
}

func newPreviewDocuments(db *sql.DB, home string) (*previewDocuments, error) {
	store, err := docbase.Open(db)
	if err != nil {
		return nil, err
	}
	d := &previewDocuments{Store: store, dir: filepath.Join(home, "knowledge")}
	if err := os.Mkdir(d.dir, 0700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(d.dir, "产品发布清单.md"), []byte("# 产品发布清单\n\n核对标题、内链与产品规格后再发布。"), 0600); err != nil {
		return nil, err
	}
	ctx := context.Background()
	const site = "https://demo-a.example/"
	for _, in := range []docbase.DocumentInput{
		{Title: "演示站点内容规范", Source: "knowledge/content.md", Category: "content", Tags: []string{"内链", "标题"}, Content: "页面标题应当简短清晰。保留指向相关产品的内链，统一品牌词的写法。"},
		{Title: "品牌词规范", Source: "knowledge/brand.md", Category: "brand", Tags: []string{"品牌", "术语"}, Content: "品牌词必须使用统一写法。"},
		{Title: "品牌词规范", Source: "knowledge/brand.md", Category: "brand", Tags: []string{"品牌", "术语"}, Content: "品牌词必须使用统一写法，标题中优先出现完整品牌名，避免拆分为多个近似词。"},
	} {
		if _, err := d.Add(ctx, site, in); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// DefaultDirectory 指向仅包含本次演示文件的目录。
func (d *previewDocuments) DefaultDirectory() string { return d.dir }

// ImportDirectory 只接受本次夹具目录，不访问输入的其他路径。
func (d *previewDocuments) ImportDirectory(ctx context.Context, site, kb, dir, category string) (docbase.ImportResult, error) {
	if filepath.Clean(dir) != d.dir {
		return docbase.ImportResult{}, fmt.Errorf("预览只允许导入本次生成的演示目录")
	}
	return d.ImportDirectoryByKB(ctx, site, kb, d.dir, category)
}

// Add 把表单写入临时库，让保存后的列表和版本是真实结果。
func (d *previewDocuments) Add(ctx context.Context, site string, in docbase.DocumentInput) (docbase.Document, error) {
	doc, _, err := d.Ingest(ctx, site, in)
	return doc, err
}

// List 读取当前站点、知识库与分类的演示文档。
func (d *previewDocuments) List(ctx context.Context, site, kb, category string) ([]docbase.Document, error) {
	return d.ListByKB(ctx, site, kb, category)
}

// CountByCategory 统计当前演示库，不用固定计数冒充空态。
func (d *previewDocuments) CountByCategory(ctx context.Context, site, kb string) ([]docbase.CategoryCount, error) {
	return d.CountByCategoryKB(ctx, site, kb)
}

// Search 只在临时库中检索可引用的分块。
func (d *previewDocuments) Search(ctx context.Context, site, kb, query, category string, limit int) ([]docbase.Hit, error) {
	return d.SearchByKB(ctx, site, kb, query, category, limit)
}

// Ask 用真实的本地分块和引用组成固定格式的演示回答，不发送提示词或资料。
func (d *previewDocuments) Ask(ctx context.Context, site, kb, question string, limit int) (docbase.Answer, error) {
	hits, err := d.Search(ctx, site, kb, question, "", limit)
	if err != nil {
		return docbase.Answer{}, err
	}
	if len(hits) == 0 {
		return docbase.Answer{}, docbase.ErrNoResults
	}
	return docbase.Answer{Text: "本地演示回答：《" + hits[0].Title + "》提到，" + hits[0].ChunkText + " [1]", Hits: hits[:1]}, nil
}

// ReloadAI 保持离线，即使画廊旅程打开了 AI 设置。
func (*previewDocuments) ReloadAI() error { return nil }
