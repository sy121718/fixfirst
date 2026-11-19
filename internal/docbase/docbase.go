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
	"time"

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

// Document 是知识库文档的当前版本摘要。
type Document struct {
	ID        string
	SiteKey   string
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
}

// Store 是 SQLite 文档知识库。
type Store struct {
	db *sql.DB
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
	} {
		_, _ = db.Exec(statement) // 已存在时忽略。
	}
	return store, nil
}

// Ingest 导入或更新一篇文档；同一 source 内容变化时创建新版本。
func (s *Store) Ingest(ctx context.Context, siteKey string, input DocumentInput) (Document, bool, error) {
	input.Title = strings.TrimSpace(input.Title)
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
	err := s.db.QueryRowContext(ctx, `SELECT id, current_version_id, version_no, sha256 FROM knowledge_documents
		WHERE site_key=? AND source=? AND deleted_at=0`, siteKey, input.Source).Scan(&id, &versionID, &versionNo, &currentHash)
	switch {
	case err == sql.ErrNoRows:
		id = fmt.Sprintf("doc-%d", time.Now().UnixNano())
		versionNo = 1
		versionID = fmt.Sprintf("ver-%d-1", time.Now().UnixNano())
		tx, txErr := s.db.BeginTx(ctx, nil)
		if txErr != nil {
			return Document{}, false, txErr
		}
		defer tx.Rollback()
		if _, txErr := tx.ExecContext(ctx, `INSERT INTO knowledge_documents
			(id,site_key,title,source,source_url,kind,category,tags,status,current_version_id,version_no,sha256,created_at,updated_at,deleted_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,0)`,
			id, siteKey, input.Title, input.Source, input.SourceURL, input.Kind, input.Category, string(tagJSON), "active",
			versionID, versionNo, hash, now.UnixNano(), now.UnixNano()); txErr != nil {
			return Document{}, false, txErr
		}
		if _, txErr := tx.ExecContext(ctx, `INSERT INTO knowledge_versions(id,document_id,version_no,content,sha256,created_at) VALUES(?,?,?,?,?,?)`,
			versionID, id, versionNo, input.Content, hash, now.UnixNano()); txErr != nil {
			return Document{}, false, txErr
		}
		if txErr := insertChunksTx(ctx, tx, id, versionID, input.Content, now); txErr != nil {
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
	if err := insertChunksTx(ctx, tx, id, versionID, input.Content, now); err != nil {
		return Document{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Document{}, false, err
	}
	document, _, err := s.Get(ctx, id)
	return document, true, err
}

func insertChunksTx(ctx context.Context, tx *sql.Tx, documentID, versionID, content string, now time.Time) error {
	for index, chunk := range chunkContent(content) {
		id := fmt.Sprintf("chunk-%d-%d", time.Now().UnixNano(), index)
		if _, err := tx.ExecContext(ctx, `INSERT INTO knowledge_chunks
			(id,document_id,version_id,chunk_no,text,start_offset,end_offset,vector,vector_space)
			VALUES(?,?,?,?,?,?,?,?,?)`,
			id, documentID, versionID, index, chunk.Text, chunk.Start, chunk.End,
			localvec.Encode(localvec.Vector(chunk.Text)), localvec.Space); err != nil {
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

// chunkContent 按约 700 个字符切分，并尽量落在段落/句子边界。
func chunkContent(content string) []chunkDraft {
	runes := []rune(content)
	const target = 700
	var out []chunkDraft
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
			trimmedStart := start
			for trimmedStart < end && (runes[trimmedStart] == '\n' || runes[trimmedStart] == ' ' || runes[trimmedStart] == '\t') {
				trimmedStart++
			}
			out = append(out, chunkDraft{Text: text, Start: trimmedStart, End: end})
		}
		start = end
	}
	return out
}

// Get 读取文档。
func (s *Store) Get(ctx context.Context, id string) (Document, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT d.id,d.site_key,d.title,d.source,d.source_url,d.kind,d.category,d.tags,d.status,d.version_no,d.sha256,d.created_at,d.updated_at,
		(SELECT COUNT(*) FROM knowledge_chunks c WHERE c.version_id=d.current_version_id)
		FROM knowledge_documents d WHERE d.id=? AND d.deleted_at=0`, id)
	var document Document
	var created, updated int64
	var tagsJSON string
	if err := row.Scan(&document.ID, &document.SiteKey, &document.Title, &document.Source, &document.SourceURL,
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

// List 返回站点文档。
func (s *Store) List(ctx context.Context, siteKey, category string) ([]Document, error) {
	if category != "" {
		category = normalizeCategory(category)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT d.id,d.site_key,d.title,d.source,d.source_url,d.kind,d.category,d.tags,d.status,d.version_no,d.sha256,d.created_at,d.updated_at,
		(SELECT COUNT(*) FROM knowledge_chunks c WHERE c.version_id=d.current_version_id)
		FROM knowledge_documents d WHERE d.site_key=? AND d.deleted_at=0 AND (?='' OR d.category=?) ORDER BY d.updated_at DESC`, siteKey, category, category)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Document
	for rows.Next() {
		var document Document
		var created, updated int64
		var tagsJSON string
		if err := rows.Scan(&document.ID, &document.SiteKey, &document.Title, &document.Source, &document.SourceURL,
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
	_, err := s.db.ExecContext(ctx, `UPDATE knowledge_documents SET deleted_at=? WHERE id=?`, time.Now().UnixNano(), id)
	return err
}

// ImportDirectory 导入目录中的 Markdown/文本文件。
func (s *Store) ImportDirectory(ctx context.Context, siteKey, dir, category string) (ImportResult, error) {
	var result ImportResult
	entries, err := os.ReadDir(dir)
	if err != nil {
		return result, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".md" && ext != ".markdown" && ext != ".txt" {
			result.Skipped++
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil || info.Size() > 2<<20 {
			result.Errors = append(result.Errors, entry.Name()+"：文件过大或不可读")
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			result.Errors = append(result.Errors, entry.Name()+"："+err.Error())
			continue
		}
		title := strings.TrimSuffix(entry.Name(), ext)
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "# ") {
				title = strings.TrimSpace(strings.TrimPrefix(line, "# "))
				break
			}
		}
		_, updated, err := s.Ingest(ctx, siteKey, DocumentInput{
			Title: title, Source: path, SourceURL: "", Kind: "doc", Category: category, Content: string(data),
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

// Search 执行关键词与本地特征向量的混合召回。
func (s *Store) Search(ctx context.Context, siteKey, query, category string, limit int) ([]Hit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	terms := localvec.Terms(query)
	queryVector := localvec.Vector(query)
	if category != "" {
		category = normalizeCategory(category)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT d.id,d.title,d.source,d.source_url,d.current_version_id,d.version_no,d.category,
		c.id,c.chunk_no,c.text,c.start_offset,c.end_offset,c.vector
		FROM knowledge_chunks c JOIN knowledge_documents d ON d.current_version_id=c.version_id
		WHERE d.site_key=? AND d.deleted_at=0 AND (?='' OR d.category=?)`, siteKey, category, category)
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
			vector                                                       []byte
		)
		if err := rows.Scan(&documentID, &title, &source, &sourceURL, &versionID, &versionNo, &docCategory,
			&chunkID, &chunkNo, &text, &start, &end, &vector); err != nil {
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
				vectorScore = similarity * 6
			}
		}
		score := keywordScore + vectorScore
		if score <= 0 {
			continue
		}
		// 标题命中额外加权。
		if keywordScore == 0 && vectorScore == 0 {
			continue
		}
		hits = append(hits, Hit{
			DocumentID: documentID, Title: title, Source: source, SourceURL: sourceURL, Category: docCategory,
			Citation: Citation{DocumentID: documentID, VersionID: versionID, VersionNo: versionNo,
				ChunkID: chunkID, ChunkNo: chunkNo, Start: start, End: end},
			ChunkText: text,
			Snippet:   localvec.Snippet(text, terms, 220),
			Score:     score, Keyword: keywordScore, Vector: vectorScore,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Title < hits[j].Title
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	s.recordRun(ctx, siteKey, query, hits)
	return hits, nil
}

func (s *Store) recordRun(ctx context.Context, siteKey, query string, hits []Hit) {
	// 同一查询 30 秒内只记录一次，避免逐字输入产生大量检索记录。
	cutoff := time.Now().Add(-30 * time.Second).UnixNano()
	var recent int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_runs WHERE site_key=? AND query=? AND created_at>?`,
		siteKey, query, cutoff).Scan(&recent); err == nil && recent > 0 {
		return
	}
	run, err := s.db.ExecContext(ctx, `INSERT INTO knowledge_runs(site_key,query,created_at) VALUES(?,?,?)`,
		siteKey, query, time.Now().UnixNano())
	if err != nil {
		return
	}
	runID, _ := run.LastInsertId()
	for _, hit := range hits {
		_, _ = s.db.ExecContext(ctx, `INSERT INTO knowledge_hits(run_id,chunk_id,score,keyword_score,vector_score) VALUES(?,?,?,?,?)`,
			runID, hit.Citation.ChunkID, hit.Score, hit.Keyword, hit.Vector)
	}
}

// CategoryCount 返回分类与文档数。
type CategoryCount struct {
	Category Category
	Count    int
}

// CountByCategory 统计站点各分类文档数。
func (s *Store) CountByCategory(ctx context.Context, siteKey string) ([]CategoryCount, error) {
	counts := map[string]int{}
	rows, err := s.db.QueryContext(ctx, `SELECT category, COUNT(*) FROM knowledge_documents WHERE site_key=? AND deleted_at=0 GROUP BY category`, siteKey)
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
