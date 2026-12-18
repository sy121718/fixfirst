// Package docbase 实现基于 SQLite 的本地文档知识库：
// 文档、版本、分块、引用与关键词/本地特征向量混合召回。
package docbase

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/docparse"
	"mygo-seo/internal/localvec"
)

// Category 是知识库的固定分类。
type Category struct {
	ID          string
	Name        string
	Description string
}

// Categories 返回知识库分类；保持固定顺序，便于界面与检索过滤。
func Categories() []Category {
	return []Category{
		{ID: "brand", Name: "品牌与规范", Description: "品牌词、语气、术语与内容规范"},
		{ID: "product", Name: "产品与业务", Description: "产品、服务、定价与业务事实"},
		{ID: "content", Name: "内容与 SEO", Description: "选题、关键词、内容 brief 与页面策略"},
		{ID: "technical", Name: "站点与技术", Description: "抓取、索引、性能与技术整改资料"},
		{ID: "market", Name: "市场与竞品", Description: "SERP、竞品、AI 回答与市场研究"},
		{ID: "experience", Name: "经验与复盘", Description: "任务结论、复盘与可复用经验"},
		{ID: "reference", Name: "外部资料", Description: "文档、规范、文章与其他外部材料"},
		{ID: "uncategorized", Name: "未分类", Description: "尚未归类的资料"},
	}
}

// CategoryName 返回分类显示名。
func CategoryName(id string) string {
	for _, category := range Categories() {
		if category.ID == id {
			return category.Name
		}
	}
	return "未分类"
}

func normalizeCategory(id string) string {
	for _, category := range Categories() {
		if category.ID == id {
			return id
		}
	}
	return "uncategorized"
}

// DefaultKnowledgeBaseName 是每个站点自动创建的默认知识库名称。
const DefaultKnowledgeBaseName = "默认知识库"

// ResearchKnowledgeBaseName 是本机研究结果自动归档的知识库名称。
const ResearchKnowledgeBaseName = "SEO 研究数据"

// DefaultKnowledgeBaseID 返回站点默认知识库的确定性 ID。
func DefaultKnowledgeBaseID(siteKey string) string {
	return "kb-default-" + siteKey
}

// KnowledgeBase 是一个站点下的知识库容器。
type KnowledgeBase struct {
	ID          string
	SiteKey     string
	Name        string
	Description string
	CreatedAt   time.Time
}

// Document 是知识库文档的当前版本摘要。
type Document struct {
	ID        string
	SiteKey   string
	KBID      string
	Title     string
	Source    string
	SourceURL string
	Kind      string
	Category  string
	Tags      []string
	Status    string
	VersionNo int
	Chunks    int
	SHA256    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// DocumentInput 是导入或新增文档的输入。
type DocumentInput struct {
	// KBID 是目标知识库；为空时使用站点默认知识库。
	KBID      string
	Title     string
	Source    string
	SourceURL string
	Kind      string
	Category  string
	Tags      []string
	Content   string
}

// ImportResult 是一次目录导入的结果。
type ImportResult struct {
	Imported int
	Updated  int
	Skipped  int
	Errors   []string
}

// Citation 是一条可追溯到版本与分块的引用。
type Citation struct {
	DocumentID string
	VersionID  string
	VersionNo  int
	ChunkID    string
	ChunkNo    int
	Start      int
	End        int
}

// Hit 是一条召回结果。
type Hit struct {
	Reference  ReferenceMetadata
	DocumentID string
	Title      string
	Source     string
	SourceURL  string
	Category   string
	Citation   Citation
	ChunkText  string
	Snippet    string
	Score      float64
	Keyword    float64
	Vector     float64
	Semantic   float64
}

// Store 是 SQLite 文档知识库。
type Store struct {
	db       *sql.DB
	readOnly bool

	aiMu sync.RWMutex
	ai   AIProvider

	parseMu      sync.RWMutex
	parseOptions docparse.Options
}

// SetParseOptions 设置文档导入使用的 Docling OCR/视觉钩子；零值不调用模型。
func (s *Store) SetParseOptions(options docparse.Options) {
	s.parseMu.Lock()
	s.parseOptions = options
	s.parseMu.Unlock()
}

func (s *Store) currentParseOptions() docparse.Options {
	s.parseMu.RLock()
	defer s.parseMu.RUnlock()
	return s.parseOptions
}

// Open 初始化文档库。
func Open(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("知识库数据库未打开")
	}
	store := &Store{db: db}
	for _, statement := range []string{
		`ALTER TABLE knowledge_documents ADD COLUMN category TEXT NOT NULL DEFAULT 'uncategorized'`,
		`ALTER TABLE knowledge_documents ADD COLUMN tags TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE knowledge_documents ADD COLUMN status TEXT NOT NULL DEFAULT 'active'`,
		`ALTER TABLE knowledge_documents ADD COLUMN kb_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE knowledge_hits ADD COLUMN semantic_score REAL NOT NULL DEFAULT 0`,
	} {
		_, _ = db.Exec(statement) // 已存在时忽略。
	}
	if _, err := db.Exec(referenceSchema); err != nil {
		return nil, err
	}
	if err := store.backfillKnowledgeBases(); err != nil {
		return nil, err
	}
	// source 唯一性按知识库隔离：替换旧版仅按站点的唯一索引。
	for _, statement := range []string{
		`DROP INDEX IF EXISTS knowledge_documents_source`,
		`CREATE INDEX IF NOT EXISTS knowledge_documents_kb ON knowledge_documents(site_key, kb_id, deleted_at)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS knowledge_documents_kb_source ON knowledge_documents(site_key, kb_id, source) WHERE source <> '' AND deleted_at=0`,
	} {
		if _, err := db.Exec(statement); err != nil {
			return nil, err
		}
	}
	return store, nil
}

// OpenReadOnly 用已迁移完成的只读连接池构造知识库 store。
//
// 前提：表结构（含 kb_id/category/semantic_score 等列）已由写连接的 Open 迁移完成。
// 这里跳过全部 DDL 与回填写入——query_only 连接上这些语句会被拒绝——只做内存结构
// 初始化；关键列缺失时返回明确错误，而不是把旧结构静默当成空库。
func OpenReadOnly(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("知识库数据库未打开")
	}
	var probe int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM knowledge_documents WHERE kb_id IS NOT NULL AND category IS NOT NULL`,
	).Scan(&probe); err != nil {
		return nil, fmt.Errorf("知识库表结构未初始化（knowledge_documents.kb_id/category 缺失）: %w", err)
	}
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM knowledge_hits WHERE semantic_score >= 0`,
	).Scan(&probe); err != nil {
		return nil, fmt.Errorf("知识库表结构未初始化（knowledge_hits.semantic_score 缺失）: %w", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM knowledge_reference_metadata WHERE expires_at IS NOT NULL AND snapshot_sha256 IS NOT NULL`).Scan(&probe); err != nil {
		return nil, fmt.Errorf("知识库来源元数据尚未初始化: %w", err)
	}
	return &Store{db: db, readOnly: true}, nil
}

// backfillKnowledgeBases 为每个站点创建默认知识库，并把旧文档回填到默认库。
// 已存在默认库的站点不会重复创建，已有 kb_id 的文档不会被覆盖。
func (s *Store) backfillKnowledgeBases() error {
	rows, err := s.db.Query(`SELECT DISTINCT site_key FROM knowledge_documents WHERE site_key<>'' AND site_key<>'_shared'`)
	if err != nil {
		return err
	}
	var siteKeys []string
	for rows.Next() {
		var siteKey string
		if err := rows.Scan(&siteKey); err != nil {
			rows.Close()
			return err
		}
		siteKeys = append(siteKeys, siteKey)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, siteKey := range siteKeys {
		id, err := s.ensureDefaultKB(siteKey)
		if err != nil {
			return err
		}
		if _, err := s.db.Exec(`UPDATE knowledge_documents SET kb_id=? WHERE site_key=? AND (kb_id IS NULL OR kb_id='')`, id, siteKey); err != nil {
			return err
		}
	}
	return nil
}

// ensureDefaultKB 确保站点存在默认知识库并返回其 ID。
// 若站点已有同名未删除知识库（历史数据），复用其 ID。
func (s *Store) ensureDefaultKB(siteKey string) (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM knowledge_bases WHERE site_key=? AND deleted_at=0 AND name=?`,
		siteKey, DefaultKnowledgeBaseName).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return "", err
	}
	id = DefaultKnowledgeBaseID(siteKey)
	if _, err := s.db.Exec(`INSERT INTO knowledge_bases(id,site_key,name,description,created_at,deleted_at)
		VALUES(?,?,?,'站点默认知识库',?,0)`,
		id, siteKey, DefaultKnowledgeBaseName, time.Now().UTC().UnixNano()); err != nil {
		// 并发创建时回退到再次读取。
		if scanErr := s.db.QueryRow(`SELECT id FROM knowledge_bases WHERE site_key=? AND deleted_at=0 AND name=?`,
			siteKey, DefaultKnowledgeBaseName).Scan(&id); scanErr == nil {
			return id, nil
		}
		return "", err
	}
	return id, nil
}

// EnsureKnowledgeBase 按名称确保知识库存在；并发创建时回读已有库。
func (s *Store) EnsureKnowledgeBase(ctx context.Context, siteKey, name, description string) (KnowledgeBase, error) {
	if reservedSite(siteKey) {
		return KnowledgeBase{}, errSharedReadOnly
	}
	siteKey = strings.TrimSpace(siteKey)
	name = strings.TrimSpace(name)
	if siteKey == "" || name == "" {
		return KnowledgeBase{}, fmt.Errorf("站点标识和知识库名称不能为空")
	}
	if existing, err := s.findKnowledgeBase(ctx, siteKey, name); err == nil {
		return existing, nil
	} else if err != sql.ErrNoRows {
		return KnowledgeBase{}, err
	}
	created, err := s.CreateKnowledgeBase(ctx, siteKey, name, description)
	if err == nil {
		return created, nil
	}
	if existing, findErr := s.findKnowledgeBase(ctx, siteKey, name); findErr == nil {
		return existing, nil
	}
	return KnowledgeBase{}, err
}

func (s *Store) findKnowledgeBase(ctx context.Context, siteKey, name string) (KnowledgeBase, error) {
	var kb KnowledgeBase
	var created int64
	if err := s.db.QueryRowContext(ctx, `SELECT id,site_key,name,description,created_at FROM knowledge_bases
		WHERE site_key=? AND name=? AND deleted_at=0`, siteKey, name).
		Scan(&kb.ID, &kb.SiteKey, &kb.Name, &kb.Description, &created); err != nil {
		return KnowledgeBase{}, err
	}
	kb.CreatedAt = time.Unix(0, created).UTC()
	return kb, nil
}

// CreateKnowledgeBase 为站点创建一个知识库。
// 名称在同一站点内（未删除）必须唯一；创建前会确保默认知识库存在。
func (s *Store) CreateKnowledgeBase(ctx context.Context, siteKey, name, description string) (KnowledgeBase, error) {
	if reservedSite(siteKey) {
		return KnowledgeBase{}, errSharedReadOnly
	}
	siteKey = strings.TrimSpace(siteKey)
	if siteKey == "" {
		return KnowledgeBase{}, fmt.Errorf("站点标识不能为空")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return KnowledgeBase{}, fmt.Errorf("知识库名称不能为空")
	}
	if _, err := s.ensureDefaultKB(siteKey); err != nil {
		return KnowledgeBase{}, err
	}
	now := time.Now().UTC()
	id := fmt.Sprintf("kb-%d", now.UnixNano())
	if _, err := s.db.ExecContext(ctx, `INSERT INTO knowledge_bases(id,site_key,name,description,created_at,deleted_at) VALUES(?,?,?,?,?,0)`,
		id, siteKey, name, strings.TrimSpace(description), now.UnixNano()); err != nil {
		return KnowledgeBase{}, fmt.Errorf("创建知识库失败（名称可能重复）: %w", err)
	}
	return KnowledgeBase{ID: id, SiteKey: siteKey, Name: name, Description: strings.TrimSpace(description), CreatedAt: now}, nil
}

// ListKnowledgeBases 返回站点下未删除的知识库；默认知识库始终存在并排在首位。
func (s *Store) ListKnowledgeBases(ctx context.Context, siteKey string) ([]KnowledgeBase, error) {
	siteKey = strings.TrimSpace(siteKey)
	if siteKey == "" {
		return nil, nil
	}
	defaultID := DefaultKnowledgeBaseID(siteKey)
	if !s.readOnly {
		var err error
		defaultID, err = s.ensureDefaultKB(siteKey)
		if err != nil {
			return nil, err
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,site_key,name,description,created_at FROM knowledge_bases
		WHERE site_key=? AND deleted_at=0 ORDER BY (id=?) DESC, created_at ASC, name ASC`, siteKey, defaultID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KnowledgeBase
	hasDefault := false
	for rows.Next() {
		var kb KnowledgeBase
		var created int64
		if err := rows.Scan(&kb.ID, &kb.SiteKey, &kb.Name, &kb.Description, &created); err != nil {
			return nil, err
		}
		if kb.ID == defaultID {
			hasDefault = true
		}
		kb.CreatedAt = time.Unix(0, created).UTC()
		out = append(out, kb)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if s.readOnly && !hasDefault {
		out = append([]KnowledgeBase{{
			ID:      defaultID,
			SiteKey: siteKey,
			Name:    DefaultKnowledgeBaseName,
		}}, out...)
	}
	return out, nil
}

// DeleteKnowledgeBase 软删除知识库；禁止删除默认库或仍有未删除文档的库。
func (s *Store) DeleteKnowledgeBase(ctx context.Context, siteKey, id string) error {
	if reservedSite(siteKey) {
		return errSharedReadOnly
	}
	siteKey = strings.TrimSpace(siteKey)
	id = strings.TrimSpace(id)
	if siteKey == "" || id == "" {
		return fmt.Errorf("站点或知识库标识不能为空")
	}
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT name FROM knowledge_bases WHERE id=? AND site_key=? AND deleted_at=0`,
		id, siteKey).Scan(&name)
	if err == sql.ErrNoRows {
		return fmt.Errorf("知识库不存在")
	}
	if err != nil {
		return err
	}
	if name == DefaultKnowledgeBaseName {
		return fmt.Errorf("默认知识库不可删除")
	}
	var documentCount int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_documents WHERE site_key=? AND kb_id=? AND deleted_at=0`,
		siteKey, id).Scan(&documentCount); err != nil {
		return err
	}
	if documentCount > 0 {
		return fmt.Errorf("知识库仍有 %d 篇文档，无法删除", documentCount)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE knowledge_bases SET deleted_at=? WHERE id=? AND site_key=?`, time.Now().UnixNano(), id, siteKey)
	return err
}

// defaultKBID 只读地返回站点默认知识库 ID；不存在时返回空字符串。
func (s *Store) defaultKBID(ctx context.Context, siteKey string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM knowledge_bases WHERE site_key=? AND deleted_at=0 AND name=?`,
		siteKey, DefaultKnowledgeBaseName).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return id, err
}

// validateKBID 校验知识库存在、属于该站点且未删除。
func (s *Store) validateKBID(ctx context.Context, siteKey, kbID string) error {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_bases WHERE id=? AND site_key=? AND deleted_at=0`,
		kbID, siteKey).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return fmt.Errorf("知识库不存在或不属于该站点")
	}
	return nil
}

// resolveKBIDForRead 解析读路径的 kb_id：为空时取默认库，不存在则返回空字符串表示无数据。
func (s *Store) resolveKBIDForRead(ctx context.Context, siteKey, kbID string) (string, error) {
	kbID = strings.TrimSpace(kbID)
	if kbID == "" {
		return s.defaultKBID(ctx, siteKey)
	}
	if s.readOnly && kbID == DefaultKnowledgeBaseID(siteKey) {
		return s.defaultKBID(ctx, siteKey)
	}
	if err := s.validateKBID(ctx, siteKey, kbID); err != nil {
		return "", err
	}
	return kbID, nil
}

// resolveKBIDForWrite 解析写路径的 kb_id：为空时确保并返回默认库，显式指定时校验归属。
func (s *Store) resolveKBIDForWrite(ctx context.Context, siteKey, kbID string) (string, error) {
	if reservedSite(siteKey) {
		return "", errSharedReadOnly
	}
	kbID = strings.TrimSpace(kbID)
	if kbID == "" {
		return s.ensureDefaultKB(siteKey)
	}
	if err := s.validateKBID(ctx, siteKey, kbID); err != nil {
		return "", err
	}
	return kbID, nil
}

// Ingest 导入或更新一篇文档；同一 source 内容变化时创建新版本。
// KBID 为空时使用站点默认知识库；同一文档的 source 在知识库内唯一。
func (s *Store) Ingest(ctx context.Context, siteKey string, input DocumentInput) (Document, bool, error) {
	kbID, err := s.resolveKBIDForWrite(ctx, siteKey, input.KBID)
	if err != nil {
		return Document{}, false, err
	}
	return s.ingestByID(ctx, siteKey, kbID, input, true)
}

func (s *Store) ingestByID(ctx context.Context, siteKey, kbID string, input DocumentInput, useProvider bool) (Document, bool, error) {
	var err error
	input.Title = strings.TrimSpace(input.Title)
	// 手写资料没有版本匹配键；对真实文件路径则保留原值（包括合法空格）。
	if strings.TrimSpace(input.Source) == "" {
		input.Source = ""
	}
	input.Content = strings.TrimSpace(input.Content)
	if input.Content == "" {
		return Document{}, false, fmt.Errorf("文档内容不能为空")
	}
	if input.Title == "" {
		input.Title = "未命名文档"
	}
	if input.Kind == "" {
		input.Kind = "doc"
	}
	input.Category = normalizeCategory(input.Category)
	tagJSON, _ := json.Marshal(normalizeTags(input.Tags))
	sum := sha256.Sum256([]byte(input.Content))
	hash := hex.EncodeToString(sum[:])
	now := time.Now().UTC()

	var id, versionID, currentHash string
	var versionNo int
	// 只有非空来源标识同一文档；多篇手写文档都可以没有来源。
	err = s.db.QueryRowContext(ctx, `SELECT id, current_version_id, version_no, sha256 FROM knowledge_documents
		WHERE site_key=? AND kb_id=? AND source<>'' AND source=? AND deleted_at=0`, siteKey, kbID, input.Source).Scan(&id, &versionID, &versionNo, &currentHash)
	switch {
	case err == sql.ErrNoRows:
		chunks, prepErr := s.prepareChunks(ctx, input.Content, useProvider)
		if prepErr != nil {
			return Document{}, false, prepErr
		}
		id = fmt.Sprintf("doc-%d", time.Now().UnixNano())
		versionNo = 1
		versionID = fmt.Sprintf("ver-%d-1", time.Now().UnixNano())
		tx, txErr := s.db.BeginTx(ctx, nil)
		if txErr != nil {
			return Document{}, false, txErr
		}
		defer tx.Rollback()
		if _, txErr := tx.ExecContext(ctx, `INSERT INTO knowledge_documents
			(id,site_key,kb_id,title,source,source_url,kind,category,tags,status,current_version_id,version_no,sha256,created_at,updated_at,deleted_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0)`,
			id, siteKey, kbID, input.Title, input.Source, input.SourceURL, input.Kind, input.Category, string(tagJSON), "active",
			versionID, versionNo, hash, now.UnixNano(), now.UnixNano()); txErr != nil {
			return Document{}, false, txErr
		}
		if _, txErr := tx.ExecContext(ctx, `INSERT INTO knowledge_versions(id,document_id,version_no,content,sha256,created_at) VALUES(?,?,?,?,?,?)`,
			versionID, id, versionNo, input.Content, hash, now.UnixNano()); txErr != nil {
			return Document{}, false, txErr
		}
		if txErr := insertChunksTx(ctx, tx, id, versionID, chunks, now); txErr != nil {
			return Document{}, false, txErr
		}
		if txErr := tx.Commit(); txErr != nil {
			return Document{}, false, txErr
		}
		document, _, err := s.Get(ctx, id)
		return document, false, err
	case err != nil:
		return Document{}, false, err
	}
	if currentHash == hash {
		_, _ = s.db.ExecContext(ctx, `UPDATE knowledge_documents SET title=?,source_url=?,kind=?,category=?,tags=?,updated_at=? WHERE id=?`,
			input.Title, input.SourceURL, input.Kind, input.Category, string(tagJSON), now.UnixNano(), id)
		document, _, err := s.Get(ctx, id)
		return document, false, err
	}
	chunks, err := s.prepareChunks(ctx, input.Content, useProvider)
	if err != nil {
		return Document{}, false, err
	}
	versionNo++
	versionID = fmt.Sprintf("ver-%d-%d", time.Now().UnixNano(), versionNo)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Document{}, false, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO knowledge_versions(id,document_id,version_no,content,sha256,created_at) VALUES(?,?,?,?,?,?)`,
		versionID, id, versionNo, input.Content, hash, now.UnixNano()); err != nil {
		return Document{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE knowledge_documents SET title=?,source_url=?,kind=?,category=?,tags=?,current_version_id=?,version_no=?,sha256=?,updated_at=? WHERE id=?`,
		input.Title, input.SourceURL, input.Kind, input.Category, string(tagJSON), versionID, versionNo, hash, now.UnixNano(), id); err != nil {
		return Document{}, false, err
	}
	if err := insertChunksTx(ctx, tx, id, versionID, chunks, now); err != nil {
		return Document{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Document{}, false, err
	}
	document, _, err := s.Get(ctx, id)
	return document, true, err
}

func insertChunksTx(ctx context.Context, tx *sql.Tx, documentID, versionID string, chunks []preparedChunk, now time.Time) error {
	for index, chunk := range chunks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO knowledge_chunks
			(id,document_id,version_id,chunk_no,text,start_offset,end_offset,vector,vector_space)
			VALUES(?,?,?,?,?,?,?,?,?)`,
			chunk.ID, documentID, versionID, index, chunk.Text, chunk.Start, chunk.End,
			chunk.Vector, localvec.SpaceV2); err != nil {
			return err
		}
		if len(chunk.AIVector) == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO knowledge_embeddings(chunk_id,space,dim,vector,created_at)
			VALUES(?,?,?,?,?)
			ON CONFLICT(chunk_id,space) DO UPDATE SET dim=excluded.dim,vector=excluded.vector,created_at=excluded.created_at`,
			chunk.ID, chunk.AISpace, len(chunk.AIVector)/4, chunk.AIVector, now.UnixNano()); err != nil {
			return err
		}
	}
	return nil
}

// chunkDraft 是一个分块及其在原文中的字符位置。
type chunkDraft struct {
	Text       string
	Start, End int
}

// chunkContent 按约 700 个字符切分，保留 Markdown 标题路径和约 100 字符重叠。
func chunkContent(content string) []chunkDraft {
	runes := []rune(content)
	const target = 700
	var out []chunkDraft
	var headings [6]string
	lineEnd := 0
	for start := 0; start < len(runes); {
		end := start + target
		if end > len(runes) {
			end = len(runes)
		}
		if end < len(runes) {
			for i := end; i > start+target/2; i-- {
				switch runes[i-1] {
				case '\n', '。', '！', '？', '.', '!', '?':
					end = i
					goto found
				}
			}
		}
	found:
		text := strings.TrimSpace(string(runes[start:end]))
		if text != "" {
			// 只扫描原文完整行，不把重叠窗口中的半行误认作新标题。
			for lineEnd <= start && lineEnd < len(runes) {
				lineStart := lineEnd
				for lineEnd < len(runes) && runes[lineEnd] != '\n' {
					lineEnd++
				}
				line := strings.TrimSpace(string(runes[lineStart:lineEnd]))
				lineEnd++
				rest := strings.TrimLeft(line, "#")
				depth := len(line) - len(rest)
				if depth >= 1 && depth <= len(headings) && strings.HasPrefix(rest, " ") {
					headings[depth-1] = strings.TrimSpace(rest)
					clear(headings[depth:])
				}
			}
			var path []string
			for _, title := range headings {
				if title != "" {
					path = append(path, title)
				}
			}
			if len(path) > 0 {
				text = strings.Join(path, " / ") + "\n" + text
			}
			trimmedStart := start
			for trimmedStart < end && (runes[trimmedStart] == '\n' || runes[trimmedStart] == ' ' || runes[trimmedStart] == '\t') {
				trimmedStart++
			}
			out = append(out, chunkDraft{Text: text, Start: trimmedStart, End: end})
		}
		if end == len(runes) {
			break
		}
		start = end - 100
	}
	return out
}

// Get 读取文档。
func (s *Store) Get(ctx context.Context, id string) (Document, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT d.id,d.site_key,d.kb_id,d.title,d.source,d.source_url,d.kind,d.category,d.tags,d.status,d.version_no,d.sha256,d.created_at,d.updated_at,
		(SELECT COUNT(*) FROM knowledge_chunks c WHERE c.version_id=d.current_version_id)
		FROM knowledge_documents d WHERE d.id=? AND d.deleted_at=0`, id)
	var document Document
	var created, updated int64
	var tagsJSON string
	if err := row.Scan(&document.ID, &document.SiteKey, &document.KBID, &document.Title, &document.Source, &document.SourceURL,
		&document.Kind, &document.Category, &tagsJSON, &document.Status, &document.VersionNo, &document.SHA256, &created, &updated, &document.Chunks); err != nil {
		if err == sql.ErrNoRows {
			return Document{}, false, nil
		}
		return Document{}, false, err
	}
	document.Tags = decodeTags(tagsJSON)
	document.CreatedAt = time.Unix(0, created).UTC()
	document.UpdatedAt = time.Unix(0, updated).UTC()
	return document, true, nil
}

// List 返回站点默认知识库中的文档，保持向后兼容。
func (s *Store) List(ctx context.Context, siteKey, category string) ([]Document, error) {
	return s.ListByKB(ctx, siteKey, "", category)
}

// ListByKB 返回指定知识库中的文档；kbID 为空时使用站点默认知识库。
func (s *Store) ListByKB(ctx context.Context, siteKey, kbID, category string) ([]Document, error) {
	resolvedKBID, err := s.resolveKBIDForRead(ctx, siteKey, kbID)
	if err != nil {
		return nil, err
	}
	if resolvedKBID == "" {
		return nil, nil
	}
	if category != "" {
		category = normalizeCategory(category)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT d.id,d.site_key,d.kb_id,d.title,d.source,d.source_url,d.kind,d.category,d.tags,d.status,d.version_no,d.sha256,d.created_at,d.updated_at,
		(SELECT COUNT(*) FROM knowledge_chunks c WHERE c.version_id=d.current_version_id)
		FROM knowledge_documents d WHERE d.site_key=? AND d.kb_id=? AND d.deleted_at=0 AND (?='' OR d.category=?) ORDER BY d.updated_at DESC`, siteKey, resolvedKBID, category, category)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Document
	for rows.Next() {
		var document Document
		var created, updated int64
		var tagsJSON string
		if err := rows.Scan(&document.ID, &document.SiteKey, &document.KBID, &document.Title, &document.Source, &document.SourceURL,
			&document.Kind, &document.Category, &tagsJSON, &document.Status, &document.VersionNo, &document.SHA256, &created, &updated, &document.Chunks); err != nil {
			return nil, err
		}
		document.Tags = decodeTags(tagsJSON)
		document.CreatedAt = time.Unix(0, created).UTC()
		document.UpdatedAt = time.Unix(0, updated).UTC()
		out = append(out, document)
	}
	return out, rows.Err()
}

// Delete 软删除文档；检索立即不可见。
func (s *Store) Delete(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE knowledge_documents SET deleted_at=? WHERE id=? AND site_key<>?`, time.Now().UnixNano(), id, SharedSiteKey)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		var site string
		if err := s.db.QueryRowContext(ctx, `SELECT site_key FROM knowledge_documents WHERE id=?`, id).Scan(&site); err == nil && reservedSite(site) {
			return errSharedReadOnly
		}
	}
	return nil
}

// ImportDirectory 把目录中的文档导入站点默认知识库，保持向后兼容。
func (s *Store) ImportDirectory(ctx context.Context, siteKey, dir, category string) (ImportResult, error) {
	return s.ImportDirectoryByKB(ctx, siteKey, "", dir, category)
}

// ImportDirectoryByKB 用 docparse 解析目录中的 Markdown、HTML、DOCX、PPTX 与 PDF，
// 再导入指定知识库。不支持的扩展名计入跳过；解析失败逐文件记录，不伪造内容。
func (s *Store) ImportDirectoryByKB(ctx context.Context, siteKey, kbID, dir, category string) (ImportResult, error) {
	var result ImportResult
	resolvedKBID, err := s.resolveKBIDForWrite(ctx, siteKey, kbID)
	if err != nil {
		return result, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return result, err
	}
	supported := make(map[string]bool)
	for _, ext := range docparse.SupportedExtensions() {
		supported[ext] = true
	}
	parseOptions := s.currentParseOptions()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if !supported[ext] {
			result.Skipped++
			continue
		}
		path := filepath.Join(dir, entry.Name())
		parsed, err := docparse.ParseWithOptions(path, parseOptions)
		if err != nil {
			if docparse.CodeOf(err) == docparse.CodeUnsupportedFormat {
				result.Skipped++
				continue
			}
			result.Errors = append(result.Errors, entry.Name()+"："+err.Error())
			continue
		}
		content := strings.TrimSpace(parsed.Text)
		if content == "" {
			result.Errors = append(result.Errors, entry.Name()+"：未提取到可入库文本")
			continue
		}
		title := strings.TrimSpace(parsed.Title)
		if title == "" {
			title = strings.TrimSuffix(entry.Name(), ext)
		}
		kind := parsed.Kind
		if kind == "" {
			kind = "doc"
		}
		_, updated, err := s.Ingest(ctx, siteKey, DocumentInput{
			KBID: resolvedKBID, Title: title, Source: path, SourceURL: "", Kind: kind, Category: category, Content: content,
		})
		if err != nil {
			result.Errors = append(result.Errors, entry.Name()+"："+err.Error())
			continue
		}
		if updated {
			result.Updated++
		} else {
			result.Imported++
		}
	}
	return result, nil
}

// Search 在站点默认知识库内执行关键词与本地特征向量的混合召回，保持向后兼容。
func (s *Store) Search(ctx context.Context, siteKey, query, category string, limit int) ([]Hit, error) {
	return s.SearchByKB(ctx, siteKey, "", query, category, limit)
}

// SearchByKB 在指定知识库内执行混合召回；kbID 为空时使用站点默认知识库。
func (s *Store) SearchByKB(ctx context.Context, siteKey, kbID, query, category string, limit int) ([]Hit, error) {
	return s.searchByKB(ctx, siteKey, kbID, query, category, limit, false)
}

// SearchEnhanced 只供已取得外发授权的调用：向模型发送查询词及排序候选正文。
// 增强请求出错时仍返回本地召回结果，不写入检索日志。
func (s *Store) SearchEnhanced(ctx context.Context, siteKey, kbID, query, category string, limit int) ([]Hit, error) {
	return s.searchByKB(ctx, siteKey, kbID, query, category, limit, true)
}

func (s *Store) searchByKB(ctx context.Context, siteKey, kbID, query, category string, limit int, enhanced bool) ([]Hit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	resolvedKBID, err := s.resolveKBIDForRead(ctx, siteKey, kbID)
	if err != nil {
		return nil, err
	}
	if resolvedKBID == "" {
		return nil, nil
	}
	if category != "" {
		category = normalizeCategory(category)
	}
	return s.runSearch(ctx, query, limit, enhanced, `d.site_key=? AND d.kb_id=? AND d.deleted_at=0 AND (?='' OR d.category=?)`, siteKey, resolvedKBID, category, category)
}

func (s *Store) runSearch(ctx context.Context, query string, limit int, enhanced bool, filter string, values ...any) ([]Hit, error) {
	terms := localvec.Terms(query)
	queryVector := localvec.VectorV2(query)
	var queryAI []float32
	var aiSpace string
	if enhanced {
		queryAI, aiSpace, _ = s.queryEmbedding(ctx, query)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT d.id,d.title,d.source,d.source_url,d.current_version_id,d.version_no,d.category,
		c.id,c.chunk_no,c.text,c.start_offset,c.end_offset,CASE WHEN c.vector_space=? THEN c.vector END,e.vector,
		COALESCE(m.reference_id,''),COALESCE(m.market,''),COALESCE(m.fact_class,''),COALESCE(m.source_grade,''),COALESCE(m.expires_at,''),COALESCE(m.snapshot_sha256,'')
		FROM knowledge_chunks c JOIN knowledge_documents d ON d.current_version_id=c.version_id
		LEFT JOIN knowledge_bases b ON b.id=d.kb_id AND b.site_key=d.site_key
		LEFT JOIN knowledge_embeddings e ON e.chunk_id=c.id AND e.space=?
		LEFT JOIN knowledge_reference_metadata m ON m.document_id=d.id AND m.content_sha256=d.sha256
		WHERE `+filter, append([]any{localvec.SpaceV2, aiSpace}, values...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []Hit
	for rows.Next() {
		var (
			documentID, title, source, sourceURL, versionID, docCategory string
			versionNo, chunkNo, start, end                               int
			chunkID, text                                                string
			vector, aiVector                                             []byte
			reference                                                    ReferenceMetadata
		)
		if err := rows.Scan(&documentID, &title, &source, &sourceURL, &versionID, &versionNo, &docCategory,
			&chunkID, &chunkNo, &text, &start, &end, &vector, &aiVector, &reference.ID, &reference.Market, &reference.FactClass, &reference.SourceGrade, &reference.ExpiresAt, &reference.SnapshotSHA256); err != nil {
			return nil, err
		}
		keywordScore := 0.0
		lowerText := strings.ToLower(text)
		lowerTitle := strings.ToLower(title)
		for _, term := range terms {
			keywordScore += float64(strings.Count(lowerText, term)) + float64(strings.Count(lowerTitle, term))*2
		}
		vectorScore := 0.0
		chunkVector := localvec.Decode(vector)
		if len(queryVector) > 0 && len(chunkVector) == len(queryVector) {
			if similarity := localvec.Cosine(queryVector, chunkVector); similarity > 0.2 {
				vectorScore = similarity
			}
		}
		semanticScore := 0.0
		if len(queryAI) > 0 && len(aiVector) > 0 {
			if similarity := localvec.Cosine(queryAI, localvec.Decode(aiVector)); similarity > 0.15 {
				semanticScore = similarity
			}
		}
		score := keywordScore + vectorScore + semanticScore
		if score <= 0 {
			continue
		}
		hits = append(hits, Hit{
			DocumentID: documentID, Title: title, Source: source, SourceURL: sourceURL, Category: docCategory,
			Citation: Citation{DocumentID: documentID, VersionID: versionID, VersionNo: versionNo,
				ChunkID: chunkID, ChunkNo: chunkNo, Start: start, End: end},
			ChunkText: text,
			Snippet:   localvec.Snippet(text, terms, 220),
			Reference: reference,
			Score:     score, Keyword: keywordScore, Vector: vectorScore, Semantic: semanticScore,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	fuseHits(hits)
	if enhanced {
		hits = s.rerankHits(ctx, query, hits)
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// fuseHits 用倒数排名合并信号，避免词频和余弦相似度的量纲差异。
func fuseHits(hits []Hit) {
	for i := range hits {
		hits[i].Score = 0
	}
	for _, score := range []func(Hit) float64{
		func(h Hit) float64 { return h.Keyword },
		func(h Hit) float64 { return h.Vector },
		func(h Hit) float64 { return h.Semantic },
	} {
		sort.Slice(hits, func(i, j int) bool {
			if a, b := score(hits[i]), score(hits[j]); a != b {
				return a > b
			}
			return hits[i].Citation.ChunkID < hits[j].Citation.ChunkID
		})
		rank := 1
		for i := range hits {
			if score(hits[i]) <= 0 {
				break
			}
			if i > 0 && score(hits[i]) != score(hits[i-1]) {
				rank = i + 1
			}
			hits[i].Score += 1 / float64(60+rank)
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].Title != hits[j].Title {
			return hits[i].Title < hits[j].Title
		}
		return hits[i].Citation.ChunkID < hits[j].Citation.ChunkID
	})
}

// CategoryCount 返回分类与文档数。
type CategoryCount struct {
	Category Category
	Count    int
}

// CountByCategory 统计站点默认知识库各分类文档数，保持向后兼容。
func (s *Store) CountByCategory(ctx context.Context, siteKey string) ([]CategoryCount, error) {
	return s.CountByCategoryKB(ctx, siteKey, "")
}

// CountByCategoryKB 统计指定知识库各分类文档数；kbID 为空时使用站点默认知识库。
func (s *Store) CountByCategoryKB(ctx context.Context, siteKey, kbID string) ([]CategoryCount, error) {
	resolvedKBID, err := s.resolveKBIDForRead(ctx, siteKey, kbID)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	rows, err := s.db.QueryContext(ctx, `SELECT category, COUNT(*) FROM knowledge_documents WHERE site_key=? AND kb_id=? AND deleted_at=0 GROUP BY category`, siteKey, resolvedKBID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var category string
		var count int
		if rows.Scan(&category, &count) == nil {
			counts[category] = count
		}
	}
	var out []CategoryCount
	for _, category := range Categories() {
		out = append(out, CategoryCount{Category: category, Count: counts[category.ID]})
	}
	return out, nil
}

// normalizeTags 去空、去重并保留顺序。
func normalizeTags(tags []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	return out
}

func decodeTags(raw string) []string {
	if raw == "" {
		return nil
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil
	}
	return tags
}
