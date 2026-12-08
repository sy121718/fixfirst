package ui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/docbase"
	"mygo-seo/internal/docparse"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"

	"github.com/unitedrhino/docling/llmocr"
)

// DocumentSource 提供本地文档知识库。
type DocumentSource interface {
	DefaultDirectory() string
	ListKnowledgeBases(ctx context.Context, siteKey string) ([]docbase.KnowledgeBase, error)
	CreateKnowledgeBase(ctx context.Context, siteKey, name, description string) (docbase.KnowledgeBase, error)
	DeleteKnowledgeBase(ctx context.Context, siteKey, id string) error
	List(ctx context.Context, siteKey, kbID, category string) ([]docbase.Document, error)
	CountByCategory(ctx context.Context, siteKey, kbID string) ([]docbase.CategoryCount, error)
	Search(ctx context.Context, siteKey, kbID, query, category string, limit int) ([]docbase.Hit, error)
	ImportDirectory(ctx context.Context, siteKey, kbID, dir, category string) (docbase.ImportResult, error)
	Add(ctx context.Context, siteKey string, input docbase.DocumentInput) (docbase.Document, error)
	Delete(ctx context.Context, id string) error
	Ask(ctx context.Context, siteKey, kbID, question string, limit int) (docbase.Answer, error)
	RebuildVectors(ctx context.Context, siteKey, kbID string) (docbase.RebuildResult, error)
	Wiki(ctx context.Context, siteKey, kbID string) (docbase.WikiGraph, error)
	ReloadAI() error
}

// LiveDocuments 使用 SQLite 文档知识库。
type LiveDocuments struct {
	mu    sync.Mutex
	store *docbase.Store
	err   error
	// 读路径用独立只读池，写路径仍走单写连接。
	readStore *docbase.Store
	readErr   error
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
	if provider, providerErr := loadAIProvider(); providerErr == nil && provider != nil {
		store.SetAI(provider)
	}
	if options, optionsErr := loadDoclingOptions(); optionsErr == nil {
		store.SetParseOptions(options)
	}
	l.store = store
	return store, nil
}

// readStoreOrError 返回只读知识库句柄；显式注入的 store 优先，不得越过它开默认库。
func (l *LiveDocuments) readStoreOrError() (*docbase.Store, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store != nil {
		return l.store, nil
	}
	if l.readStore != nil {
		return l.readStore, nil
	}
	if l.readErr != nil {
		return nil, l.readErr
	}
	db, err := localdb.OpenReadOnlyDefault()
	if err != nil {
		l.readErr = err
		return nil, err
	}
	// 表结构由写连接迁移完成；只读池上跳过全部 DDL 与回填。
	store, err := docbase.OpenReadOnly(db)
	if err != nil {
		l.readErr = err
		return nil, err
	}
	l.readStore = store
	return store, nil
}

// doclingModelPageLimit 限制单次导入发送给多模态模型的页数，避免未知费用失控。
const doclingModelPageLimit = 20

// loadDoclingOptions 把已保存的 AI 配置转换为 Docling 的按需 OCR/视觉钩子。
// 只有用户在设置中显式启用 DoclingVision 时才会创建钩子；默认零值不调用模型。
func loadDoclingOptions() (docparse.Options, error) {
	cfg, err := aicfg.Load()
	if err != nil {
		return docparse.Options{}, err
	}
	if !cfg.DoclingVision {
		return docparse.Options{}, nil
	}
	if !cfg.ChatReady() {
		return docparse.Options{}, fmt.Errorf("文档 OCR/视觉增强需要配置对话模型")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	apiKey := cfg.APIKey
	switch cfg.Backend {
	case "ollama":
		if baseURL == "" {
			baseURL = ai.DefaultOllamaBaseURL
		}
		if !strings.HasSuffix(baseURL, "/v1") {
			baseURL += "/v1"
		}
		if apiKey == "" {
			apiKey = "ollama"
		}
	default:
		if baseURL == "" {
			baseURL = llmocr.DefaultBaseURL
		}
		if !strings.HasSuffix(baseURL, "/v1") {
			baseURL += "/v1"
		}
	}
	client, err := llmocr.NewOpenAIClient(llmocr.OpenAIConfig{
		BaseURL: baseURL, APIKey: apiKey, Model: cfg.ChatModel,
		Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second,
	})
	if err != nil {
		return docparse.Options{}, err
	}
	return docparse.Options{
		OCRHook:           llmocr.NewOCRHook(client, llmocr.Options{MaxPages: doclingModelPageLimit}),
		PDFVisualHook:     llmocr.NewPDFVisualHook(client, llmocr.Options{MaxPages: doclingModelPageLimit}),
		MaxPDFVisualPages: doclingModelPageLimit,
		GarbageThreshold:  0.3,
	}, nil
}

// loadAIProvider 按本地 AI 配置创建知识库客户端；未配置时返回 nil。
func loadAIProvider() (docbase.AIProvider, error) {
	cfg, err := aicfg.Load()
	if err != nil {
		return nil, err
	}
	if !cfg.EmbeddingReady() && !cfg.ChatReady() && !cfg.RerankReady() {
		return nil, nil
	}
	client, err := ai.New(cfg.ClientConfig())
	if err != nil {
		return nil, err
	}
	return client, nil
}

// DefaultDirectory 返回默认知识库目录。
func (l *LiveDocuments) DefaultDirectory() string {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return ""
	}
	return storeCfg.Path("knowledge")
}

// ListKnowledgeBases 返回站点的知识库容器。
func (l *LiveDocuments) ListKnowledgeBases(ctx context.Context, siteKey string) ([]docbase.KnowledgeBase, error) {
	store, err := l.readStoreOrError()
	if err != nil {
		return nil, err
	}
	return store.ListKnowledgeBases(ctx, siteKey)
}

// CreateKnowledgeBase 创建知识库容器。
func (l *LiveDocuments) CreateKnowledgeBase(ctx context.Context, siteKey, name, description string) (docbase.KnowledgeBase, error) {
	store, err := l.storeOrError()
	if err != nil {
		return docbase.KnowledgeBase{}, err
	}
	return store.CreateKnowledgeBase(ctx, siteKey, name, description)
}

// DeleteKnowledgeBase 软删除空的知识库容器。
func (l *LiveDocuments) DeleteKnowledgeBase(ctx context.Context, siteKey, id string) error {
	store, err := l.storeOrError()
	if err != nil {
		return err
	}
	return store.DeleteKnowledgeBase(ctx, siteKey, id)
}

// List 返回指定知识库的文档。
func (l *LiveDocuments) List(ctx context.Context, siteKey, kbID, category string) ([]docbase.Document, error) {
	store, err := l.readStoreOrError()
	if err != nil {
		return nil, err
	}
	return store.ListByKB(ctx, siteKey, kbID, category)
}

// CountByCategory 统计指定知识库各分类文档数。
func (l *LiveDocuments) CountByCategory(ctx context.Context, siteKey, kbID string) ([]docbase.CategoryCount, error) {
	store, err := l.readStoreOrError()
	if err != nil {
		return nil, err
	}
	return store.CountByCategoryKB(ctx, siteKey, kbID)
}

// Search 在指定知识库中检索文档。
func (l *LiveDocuments) Search(ctx context.Context, siteKey, kbID, query, category string, limit int) ([]docbase.Hit, error) {
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	return store.SearchByKB(ctx, siteKey, kbID, query, category, limit)
}

// ImportDirectory 导入目录中的文档文件。
func (l *LiveDocuments) ImportDirectory(ctx context.Context, siteKey, kbID, dir, category string) (docbase.ImportResult, error) {
	store, err := l.storeOrError()
	if err != nil {
		return docbase.ImportResult{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return docbase.ImportResult{}, err
	}
	return store.ImportDirectoryByKB(ctx, siteKey, kbID, dir, category)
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

// Ask 基于检索结果完成知识库问答。
func (l *LiveDocuments) Ask(ctx context.Context, siteKey, kbID, question string, limit int) (docbase.Answer, error) {
	store, err := l.storeOrError()
	if err != nil {
		return docbase.Answer{}, err
	}
	return store.Ask(ctx, siteKey, kbID, question, limit)
}

// RebuildVectors 重建知识库语义向量。
func (l *LiveDocuments) RebuildVectors(ctx context.Context, siteKey, kbID string) (docbase.RebuildResult, error) {
	store, err := l.storeOrError()
	if err != nil {
		return docbase.RebuildResult{}, err
	}
	return store.RebuildVectors(ctx, siteKey, kbID)
}

// Wiki 构建知识库的本地关系索引。
func (l *LiveDocuments) Wiki(ctx context.Context, siteKey, kbID string) (docbase.WikiGraph, error) {
	store, err := l.readStoreOrError()
	if err != nil {
		return docbase.WikiGraph{}, err
	}
	return store.Wiki(ctx, siteKey, kbID)
}

// ReloadAI 重新读取 AI 配置并应用到当前知识库。
func (l *LiveDocuments) ReloadAI() error {
	provider, err := loadAIProvider()
	if err != nil {
		return err
	}
	store, err := l.storeOrError()
	if err != nil {
		return err
	}
	store.SetAI(provider)
	options, err := loadDoclingOptions()
	if err != nil {
		return err
	}
	store.SetParseOptions(options)
	return nil
}
