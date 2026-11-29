// Package knowledge 实现资料知识库与分站经验记忆。
//
// 三条路径按 ARTEX 参考机制重建，但增加了站点隔离、版本引用和异步 embedding：
//  1. 关键词自动召回：simple 全文 + ILIKE 子串兜底，中文查询必须可命中。
//  2. 主动语义检索：按 embedding space 固定模型/维数，不同空间不混算。
//  3. 终态沉淀：结论先落库并保留证据，embedding 经待补队列异步补齐。
//
// 原文、结论与证据先保存；无 embedding 服务时降级为 keyword_only，仍可检索。
//
// 能力边界：本包是可选的 PostgreSQL 知识库服务，不是桌面产品默认后端。
// 默认知识栈是 SQLite docbase（internal/docbase）；只有常驻服务显式设置
// MYGO_SEO_KNOWLEDGE_ENABLED=1 且配置 PG 时，Engine 才作为可选后端接入 agent 编排。
package knowledge

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

const (
	// outboxTopicChunk 表示文档分块待补向量。
	outboxTopicChunk = "knowledge.chunk.embed"
	// outboxTopicMemory 表示经验记忆待补向量。
	outboxTopicMemory = "knowledge.memory.embed"
	// defaultReindexBatch 是单次重建处理的分块上限。
	defaultReindexBatch = 500
	// maxCandidateScan 是融合检索时每路候选的最大扫描量。
	maxCandidateScan = 200
)

// SpaceSpec 固定一个 embedding 空间的服务与向量参数。
// 同一空间内维度、距离与归一化方式必须一致，否则不得混算距离。
type SpaceSpec struct {
	Provider      string
	Model         string
	Revision      string
	Dimensions    int
	Distance      string
	Normalization string
}

// Embedder 是 embedding 服务适配接口，测试与线上实现共用。
type Embedder interface {
	Space() SpaceSpec
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// Source 是一次资料导入的输入。
type Source struct {
	// Key 是站点内稳定的资料键，重复导入用它定位同一文档。
	Key     string
	DocType string
	Title   string
	Content string
	// SourceURI 记录来源地址或路径，便于审计。
	SourceURI string
	// License 记录资料许可，空值保存为空串而不是省略。
	License string
	// Visibility 为 site/public 参与常规检索；restricted/private 收紧后不可见。
	Visibility string
}

// DocumentVersion 是导入后的版本快照。
type DocumentVersion struct {
	DocumentID   int64
	VersionID    int64
	VersionNo    int
	ChunkCount   int
	SHA256       string
	Deduplicated bool
}

// Query 是一次检索请求。
type Query struct {
	Text string
	// Limit 为返回条数上限，<=0 时取默认 8。
	Limit int
	// SpaceID > 0 时只在该空间做向量检索；0 表示使用当前活动空间。
	SpaceID int64
	// AllowRestricted 由调用方按权限决定是否包含受限资料。
	AllowRestricted bool
}

// Citation 是一条带证据位置的检索结果。
type Citation struct {
	Kind string
	// 文档引用绑定 document_version + chunk + 原文位置。
	DocumentID        int64
	DocumentVersionID int64
	VersionNo         int
	ChunkID           int64
	ChunkNo           int
	StartOffset       int
	EndOffset         int
	// 结论引用绑定记忆与结论。
	MemoryID     int64
	ConclusionID int64
	Title        string
	SourceURI    string
	Snippet      string
	Score        float64
	// Source 标明命中路径：keyword 或 vector。
	Source      string
	WorkspaceID int64
	SiteID      int64
}

// Conclusion 是任务终态沉淀的结论单元。
type Conclusion struct {
	Kind  string
	State string
	Body  string
	Meta  map[string]any
}

// Engine 是知识库操作的入口。
type Engine struct {
	st *store.Store
	em Embedder
}

// New 构造知识库引擎；em 为 nil 表示无 embedding 服务，自动降级 keyword_only。
func New(st *store.Store, em Embedder) *Engine {
	return &Engine{st: st, em: em}
}

// requireSite 复用 store 的作用域校验语义：知识库只接受 site 作用域。
func (e *Engine) requireSite(scope contracts.Scope) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if scope.Level != contracts.ScopeSite {
		return &contracts.Error{
			Code:    contracts.CodeScopeMismatch,
			Message: "知识库操作需要 site 作用域",
		}
	}
	return nil
}

// withScope 在站点事务内执行知识库查询。
func (e *Engine) withScope(ctx context.Context, scope contracts.Scope, fn func(context.Context, pgx.Tx) error) error {
	if err := e.requireSite(scope); err != nil {
		return err
	}
	return e.st.WithScope(ctx, scope, fn)
}

// outboxPayload 描述一条待补 embedding 任务的对象。
type outboxPayload struct {
	ChunkID  int64
	MemoryID int64
}

// enqueueEmbedding 在事务内追加待补 embedding 任务；published_at 为空表示未发布。
func enqueueEmbedding(ctx context.Context, tx pgx.Tx, scope contracts.Scope, topic string, payload outboxPayload) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox(workspace_id, site_id, topic, payload)
		VALUES ($1, $2, $3, jsonb_build_object(
			'chunkId', $4::bigint,
			'memoryId', $5::bigint
		))
	`, scope.WorkspaceID, scope.SiteID, topic, payload.ChunkID, payload.MemoryID); err != nil {
		return fmt.Errorf("追加 embedding 待补任务失败: %w", err)
	}
	return nil
}

// scopeDetails 构造隔离失败时的错误详情。
func scopeDetails(scope contracts.Scope) []byte {
	return []byte(fmt.Sprintf(`{"workspaceId":%d,"siteId":%d}`, scope.WorkspaceID, scope.SiteID))
}

// errNotFound 统一构造“当前站点不存在该对象”的错误，避免跨站探测。
func errNotFound(scope contracts.Scope, what string) error {
	return &contracts.Error{
		Code:    contracts.CodeJobNotFound,
		Message: what + "不存在或不属于当前站点",
		Details: scopeDetails(scope),
	}
}

// isNotFound 判断 pgx 查询无行。
func isNotFound(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

// trimQuery 规范化查询文本；空查询显式报错而不是返回全部资料。
func trimQuery(text string) (string, error) {
	q := strings.TrimSpace(text)
	if q == "" {
		return "", &contracts.Error{
			Code:    contracts.CodeInvalidParams,
			Message: "检索查询不能为空",
		}
	}
	return q, nil
}
