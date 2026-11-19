package ui

import (
	"context"
	"os"
	"sync"

	"mygo-seo/internal/docbase"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
)

// DocumentSource 提供本地文档知识库。
type DocumentSource interface {
	DefaultDirectory() string
	List(siteKey, category string) ([]docbase.Document, error)
	CountByCategory(siteKey string) ([]docbase.CategoryCount, error)
	Search(ctx context.Context, siteKey, query, category string, limit int) ([]docbase.Hit, error)
	ImportDirectory(ctx context.Context, siteKey, dir, category string) (docbase.ImportResult, error)
	Add(ctx context.Context, siteKey string, input docbase.DocumentInput) (docbase.Document, error)
	Delete(ctx context.Context, id string) error
}

// LiveDocuments 使用 SQLite 文档知识库。
type LiveDocuments struct {
	mu    sync.Mutex
	store *docbase.Store
	err   error
}

// NewLiveDocuments 创建文档知识库来源。
func NewLiveDocuments() *LiveDocuments { return &LiveDocuments{} }

func (l *LiveDocuments) storeOrError() (*docbase.Store, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store != nil {
		return l.store, nil
	}
	if l.err != nil {
		return nil, l.err
	}
	db, err := localdb.OpenDefault()
	if err != nil {
		l.err = err
		return nil, err
	}
	store, err := docbase.Open(db)
	if err != nil {
		l.err = err
		return nil, err
	}
	l.store = store
	return store, nil
}

// DefaultDirectory 返回默认知识库目录。
func (l *LiveDocuments) DefaultDirectory() string {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return ""
	}
	return storeCfg.Path("knowledge")
}

// List 返回站点文档。
func (l *LiveDocuments) List(siteKey, category string) ([]docbase.Document, error) {
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	return store.List(context.Background(), siteKey, category)
}

// CountByCategory 统计各分类文档数。
func (l *LiveDocuments) CountByCategory(siteKey string) ([]docbase.CategoryCount, error) {
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	return store.CountByCategory(context.Background(), siteKey)
}

// Search 检索文档。
func (l *LiveDocuments) Search(ctx context.Context, siteKey, query, category string, limit int) ([]docbase.Hit, error) {
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	return store.Search(ctx, siteKey, query, category, limit)
}

// ImportDirectory 导入目录中的 Markdown/文本文件。
func (l *LiveDocuments) ImportDirectory(ctx context.Context, siteKey, dir, category string) (docbase.ImportResult, error) {
	store, err := l.storeOrError()
	if err != nil {
		return docbase.ImportResult{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return docbase.ImportResult{}, err
	}
	return store.ImportDirectory(ctx, siteKey, dir, category)
}

// Add 新增一篇文档。
func (l *LiveDocuments) Add(ctx context.Context, siteKey string, input docbase.DocumentInput) (docbase.Document, error) {
	store, err := l.storeOrError()
	if err != nil {
		return docbase.Document{}, err
	}
	document, _, err := store.Ingest(ctx, siteKey, input)
	return document, err
}

// Delete 删除文档。
func (l *LiveDocuments) Delete(ctx context.Context, id string) error {
	store, err := l.storeOrError()
	if err != nil {
		return err
	}
	return store.Delete(ctx, id)
}
