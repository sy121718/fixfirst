package knowledge

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

const (
	// defaultRetrieveLimit 是未指定条数时的返回上限。
	defaultRetrieveLimit = 8
	// keywordCandidateLimit 是关键词路径的候选上限。
	keywordCandidateLimit = 100
	// snippetRunes 是引用片段的长度（按 rune 计，中文不截断成乱码）。
	snippetRunes = 240
	// minKeywordScore 是 ILIKE 子串命中的基础分。
	minKeywordScore = 0.2
	// minVectorScore 是纳入向量结果的余弦下限；低于此值视为无关命中。
	minVectorScore = 0.05
)

// keywordCandidate 是关键词路径返回的候选。
type keywordCandidate struct {
	kind              string
	documentID        int64
	documentVersionID int64
	versionNo         int
	chunkID           int64
	chunkNo           int
	startOffset       int
	endOffset         int
	memoryID          int64
	conclusionID      int64
	title             string
	sourceURI         string
	content           string
	score             float64
	source            string
}

// Retrieve 按“范围过滤 → 关键词/向量 → 融合排序”的顺序检索，并写入检索记录。
//
// 范围过滤（站点、未删除、可见范围、当前版本）始终先于排序执行，因此跨站零泄漏、
// 删除或收紧权限后立即不可见。无 embedding 服务或空间不匹配时降级 keyword_only。
func (e *Engine) Retrieve(ctx context.Context, scope contracts.Scope, query Query) ([]Citation, error) {
	text, err := trimQuery(query.Text)
	if err != nil {
		return nil, err
	}
	limit := query.Limit
	if limit <= 0 {
		limit = defaultRetrieveLimit
	}

	// 决定本次使用的向量空间；模型不匹配时不允许混算。
	var (
		useVector bool
		spaceID   int64
		queryVec  []float32
	)
	if e.em != nil {
		spec, specErr := normalizeSpec(e.em.Space())
		if specErr != nil {
			return nil, specErr
		}
		useVector, spaceID = e.resolveVectorSpace(ctx, scope, spec, query.SpaceID)
		if useVector {
			vecs, embedErr := e.em.Embed(ctx, []string{text})
			if embedErr != nil || len(vecs) != 1 || len(vecs[0]) != spec.Dimensions {
				// embedding 服务瞬时失败时降级关键词，不丢检索能力。
				useVector = false
			} else {
				queryVec = vecs[0]
			}
		}
	}

	keywordHits, err := e.keywordSearch(ctx, scope, text, query.AllowRestricted)
	if err != nil {
		return nil, err
	}
	var vectorHits []keywordCandidate
	if useVector {
		vectorHits, err = e.vectorSearch(ctx, scope, spaceID, queryVec, query.AllowRestricted)
		if err != nil {
			return nil, err
		}
	}

	mode := "keyword_only"
	if useVector {
		mode = "hybrid"
	}
	citations := fuseCandidates(keywordHits, vectorHits, limit)
	// 每条引用显式带出作用域，调用方无需再从请求推断。
	for i := range citations {
		citations[i].WorkspaceID = scope.WorkspaceID
		citations[i].SiteID = scope.SiteID
	}
	return citations, e.recordRun(ctx, scope, text, mode, spaceID, citations)
}

// resolveVectorSpace 判断当前 embedder 能否使用目标空间。
// 目标空间不存在、没有向量或模型参数不一致时返回 false（降级关键词）。
func (e *Engine) resolveVectorSpace(ctx context.Context, scope contracts.Scope, spec SpaceSpec, requested int64) (bool, int64) {
	var (
		found    bool
		hasVec   bool
		targetID int64
	)
	err := e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		if requested > 0 {
			spaceSpec, ok, err := spaceByID(ctx, tx, scope, requested)
			if err != nil {
				return err
			}
			if !ok || !modelMatches(spaceSpec, spec) {
				return nil
			}
			targetID = requested
			found = true
		} else {
			id, activeSpec, err := activeSpace(ctx, tx, scope)
			if err != nil {
				return err
			}
			if id == 0 || !modelMatches(activeSpec, spec) {
				return nil
			}
			targetID = id
			found = true
		}
		if !found {
			return nil
		}
		return tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM chunk_embeddings
				WHERE workspace_id = $1 AND site_id = $2 AND space_id = $3
			)
		`, scope.WorkspaceID, scope.SiteID, targetID).Scan(&hasVec)
	})
	if err != nil {
		return false, 0
	}
	if !found || !hasVec {
		return false, 0
	}
	return true, targetID
}

// keywordSearch 先用 simple 全文，再用 ILIKE 子串兜底（中文必须命中）。
// 可见范围与删除过滤写在查询里，先于排序执行。
func (e *Engine) keywordSearch(ctx context.Context, scope contracts.Scope, text string, allowRestricted bool) ([]keywordCandidate, error) {
	var out []keywordCandidate
	visibility := "d.visibility IN ('site', 'public') AND d.deleted_at IS NULL"
	if allowRestricted {
		visibility = "d.deleted_at IS NULL"
	}
	err := e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, fmt.Sprintf(`
			WITH hits AS (
				SELECT c.id AS chunk_id,
				       c.document_version_id,
				       c.chunk_no,
				       c.content,
				       c.start_offset,
				       c.end_offset,
				       d.id AS document_id,
				       d.title,
				       d.source_uri,
				       v.version_no,
				       ts_rank(c.tsv, plainto_tsquery('simple', $1)) AS fts_rank,
				       CASE WHEN c.content ILIKE $2 THEN 1 ELSE 0 END AS substring_hit
				FROM chunks c
				JOIN document_versions v ON v.id = c.document_version_id
				JOIN documents d ON d.id = v.document_id
				WHERE c.workspace_id = $3 AND c.site_id = $4
				  AND v.is_current
				  AND %s
				  AND (c.tsv @@ plainto_tsquery('simple', $1) OR c.content ILIKE $2)
				ORDER BY fts_rank DESC, c.chunk_no
				LIMIT $5
			)
			SELECT chunk_id, document_version_id, chunk_no, content, start_offset, end_offset,
			       document_id, title, source_uri, version_no, fts_rank, substring_hit
			FROM hits
		`, visibility), text, "%"+escapeLike(text)+"%", scope.WorkspaceID, scope.SiteID, keywordCandidateLimit)
		if err != nil {
			return fmt.Errorf("关键词检索失败: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var cand keywordCandidate
			var ftsRank float64
			var substring int
			if err := rows.Scan(&cand.chunkID, &cand.documentVersionID, &cand.chunkNo, &cand.content,
				&cand.startOffset, &cand.endOffset, &cand.documentID, &cand.title, &cand.sourceURI,
				&cand.versionNo, &ftsRank, &substring); err != nil {
				return err
			}
			cand.kind = "document"
			cand.source = "keyword"
			cand.score = ftsRank*10 + float64(substring)*minKeywordScore
			out = append(out, cand)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		// 结论关键词召回：同样先做站点过滤。
		conclusionRows, err := tx.Query(ctx, `
			SELECT m.id, m.conclusion_id, m.body
			FROM memories m
			WHERE m.workspace_id = $1 AND m.site_id = $2
			  AND (to_tsvector('simple', m.body) @@ plainto_tsquery('simple', $3) OR m.body ILIKE $4)
			ORDER BY m.created_at DESC
			LIMIT $5
		`, scope.WorkspaceID, scope.SiteID, text, "%"+escapeLike(text)+"%", keywordCandidateLimit)
		if err != nil {
			return fmt.Errorf("结论关键词检索失败: %w", err)
		}
		defer conclusionRows.Close()
		for conclusionRows.Next() {
			var cand keywordCandidate
			var conclusionID *int64
			if err := conclusionRows.Scan(&cand.memoryID, &conclusionID, &cand.content); err != nil {
				return err
			}
			cand.kind = "conclusion"
			cand.source = "keyword"
			if conclusionID != nil {
				cand.conclusionID = *conclusionID
			}
			cand.score = minKeywordScore * 1.5
			cand.title = "经验结论"
			out = append(out, cand)
		}
		return conclusionRows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// vectorSearch 在单个 space 内按分块与记忆向量做 Go 余弦排序。
// space_id 过滤先于距离计算，不同空间不混算。
func (e *Engine) vectorSearch(ctx context.Context, scope contracts.Scope, spaceID int64, queryVec []float32, allowRestricted bool) ([]keywordCandidate, error) {
	var out []keywordCandidate
	visibility := "d.visibility IN ('site', 'public') AND d.deleted_at IS NULL"
	if allowRestricted {
		visibility = "d.deleted_at IS NULL"
	}
	err := e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, fmt.Sprintf(`
			SELECT ce.chunk_id, c.document_version_id, c.chunk_no, c.content,
			       c.start_offset, c.end_offset, d.id, d.title, d.source_uri, v.version_no, ce.embedding
			FROM chunk_embeddings ce
			JOIN chunks c ON c.id = ce.chunk_id
			JOIN document_versions v ON v.id = c.document_version_id
			JOIN documents d ON d.id = v.document_id
			WHERE ce.workspace_id = $1 AND ce.site_id = $2
			  AND ce.space_id = $3
			  AND ce.chunk_id IS NOT NULL
			  AND v.is_current
			  AND %s
			ORDER BY ce.id
			LIMIT $4
		`, visibility), scope.WorkspaceID, scope.SiteID, spaceID, maxCandidateScan*5)
		if err != nil {
			return fmt.Errorf("读取分块向量失败: %w", err)
		}
		var chunkCands []vectorCandidate
		for rows.Next() {
			var (
				cand keywordCandidate
				blob []byte
			)
			if err := rows.Scan(&cand.chunkID, &cand.documentVersionID, &cand.chunkNo, &cand.content,
				&cand.startOffset, &cand.endOffset, &cand.documentID, &cand.title, &cand.sourceURI,
				&cand.versionNo, &blob); err != nil {
				rows.Close()
				return err
			}
			cand.kind = "document"
			vec, err := DecodeVector(blob)
			if err != nil {
				rows.Close()
				return err
			}
			chunkCands = append(chunkCands, vectorCandidate{id: cand.chunkID, vec: vec, payload: cand})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		memoryRows, err := tx.Query(ctx, `
			SELECT ce.memory_id, m.conclusion_id, m.body, ce.embedding
			FROM chunk_embeddings ce
			JOIN memories m ON m.id = ce.memory_id
			WHERE ce.workspace_id = $1 AND ce.site_id = $2
			  AND ce.space_id = $3
			  AND ce.memory_id IS NOT NULL
			ORDER BY ce.id
			LIMIT $4
		`, scope.WorkspaceID, scope.SiteID, spaceID, maxCandidateScan)
		if err != nil {
			return fmt.Errorf("读取记忆向量失败: %w", err)
		}
		var memCands []vectorCandidate
		for memoryRows.Next() {
			var (
				memoryID     int64
				conclusionID *int64
				body         string
				blob         []byte
			)
			if err := memoryRows.Scan(&memoryID, &conclusionID, &body, &blob); err != nil {
				memoryRows.Close()
				return err
			}
			vec, err := DecodeVector(blob)
			if err != nil {
				memoryRows.Close()
				return err
			}
			cand := keywordCandidate{kind: "conclusion", memoryID: memoryID, content: body, title: "经验结论"}
			if conclusionID != nil {
				cand.conclusionID = *conclusionID
			}
			memCands = append(memCands, vectorCandidate{id: memoryID, vec: vec, payload: cand})
		}
		memoryRows.Close()
		if err := memoryRows.Err(); err != nil {
			return err
		}

		// 分块向量距离与记忆向量距离只在同一空间内比较。
		for _, hit := range topVectors(queryVec, chunkCands, maxCandidateScan) {
			cand := hit.payload.(keywordCandidate)
			cand.source = "vector"
			cand.score = Cosine(queryVec, hit.vec)
			if cand.score < minVectorScore {
				continue
			}
			out = append(out, cand)
		}
		for _, hit := range topVectors(queryVec, memCands, maxCandidateScan) {
			cand := hit.payload.(keywordCandidate)
			cand.source = "vector"
			cand.score = Cosine(queryVec, hit.vec)
			if cand.score < minVectorScore {
				continue
			}
			out = append(out, cand)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// fuseCandidates 合并关键词与向量候选：同一对象取最高分并保留来源标记。
func fuseCandidates(keyword, vector []keywordCandidate, limit int) []Citation {
	type key struct {
		kind    string
		id      int64 // chunkID 或 memoryID
		version int64
	}
	best := make(map[key]keywordCandidate)
	vectorScore := make(map[key]float64)
	order := make([]key, 0, len(keyword)+len(vector))
	candidateKey := func(cand keywordCandidate) key {
		if cand.kind == "conclusion" {
			return key{kind: cand.kind, id: cand.memoryID}
		}
		return key{kind: cand.kind, id: cand.chunkID, version: cand.documentVersionID}
	}
	consider := func(cand keywordCandidate) {
		k := candidateKey(cand)
		if prev, ok := best[k]; ok {
			if cand.score > prev.score {
				best[k] = cand
			}
			return
		}
		best[k] = cand
		order = append(order, k)
	}
	for _, cand := range keyword {
		consider(cand)
	}
	for _, cand := range vector {
		k := candidateKey(cand)
		if prev, ok := vectorScore[k]; !ok || cand.score > prev {
			vectorScore[k] = cand.score
		}
		consider(cand)
	}
	// 同一对象同时被关键词与向量命中时，来源标记为 vector，分数取向量余弦，
	// 保留语义相关性排序；仅有向量命中或仅有关键词命中时按各自分数。
	for k, score := range vectorScore {
		cand := best[k]
		cand.source = "vector"
		cand.score = score
		best[k] = cand
	}

	citations := make([]Citation, 0, len(best))
	for _, k := range order {
		cand := best[k]
		citations = append(citations, Citation{
			Kind:              cand.kind,
			DocumentID:        cand.documentID,
			DocumentVersionID: cand.documentVersionID,
			VersionNo:         cand.versionNo,
			ChunkID:           cand.chunkID,
			ChunkNo:           cand.chunkNo,
			StartOffset:       cand.startOffset,
			EndOffset:         cand.endOffset,
			MemoryID:          cand.memoryID,
			ConclusionID:      cand.conclusionID,
			Title:             cand.title,
			SourceURI:         cand.sourceURI,
			Snippet:           clipRunes(cand.content, snippetRunes),
			Score:             cand.score,
			Source:            cand.source,
		})
	}
	sort.SliceStable(citations, func(i, j int) bool {
		if citations[i].Score != citations[j].Score {
			return citations[i].Score > citations[j].Score
		}
		return citations[i].Kind < citations[j].Kind
	})
	if limit > 0 && len(citations) > limit {
		citations = citations[:limit]
	}
	return citations
}

// recordRun 写检索记录与命中明细；hit 绑定版本、分块与原文位置。
func (e *Engine) recordRun(ctx context.Context, scope contracts.Scope, text, mode string, spaceID int64, citations []Citation) error {
	return e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		var runID int64
		var spaceArg any
		if spaceID > 0 {
			spaceArg = spaceID
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO retrieval_runs(workspace_id, site_id, query, mode, space_id)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id
		`, scope.WorkspaceID, scope.SiteID, text, mode, spaceArg).Scan(&runID); err != nil {
			return fmt.Errorf("写入检索记录失败: %w", err)
		}
		for i, citation := range citations {
			var (
				versionID    any
				chunkID      any
				memoryID     any
				conclusionID any
			)
			if citation.Kind == "document" {
				versionID = citation.DocumentVersionID
				chunkID = citation.ChunkID
			} else {
				memoryID = citation.MemoryID
				if citation.ConclusionID > 0 {
					conclusionID = citation.ConclusionID
				}
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO retrieval_hits(
					workspace_id, site_id, run_id, rank, kind, document_version_id, chunk_id,
					memory_id, conclusion_id, score, source)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			`, scope.WorkspaceID, scope.SiteID, runID, i+1, citation.Kind, versionID, chunkID,
				memoryID, conclusionID, citation.Score, citation.Source); err != nil {
				return fmt.Errorf("写入检索命中失败: %w", err)
			}
		}
		return nil
	})
}

// escapeLike 转义 ILIKE 通配符，避免查询串成为注入面。
func escapeLike(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		switch r {
		case '%', '_', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// clipRunes 按 rune 截断并补省略号。
func clipRunes(s string, n int) string {
	rs := []rune(strings.TrimSpace(s))
	if n <= 0 || len(rs) <= n {
		return string(rs)
	}
	return string(rs[:n]) + "…"
}

// Reindex 用当前 embedder 为指定文档的当前版本重建向量；重复执行幂等。
func (e *Engine) Reindex(ctx context.Context, scope contracts.Scope, documentID int64) (int, error) {
	if e.em == nil {
		return 0, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "未配置 embedding 服务，无法重建向量",
		}
	}
	spec, err := normalizeSpec(e.em.Space())
	if err != nil {
		return 0, err
	}
	var (
		versionID int64
		spaceID   int64
	)
	err = e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT id FROM document_versions
			WHERE document_id = $1 AND is_current AND workspace_id = $2 AND site_id = $3
		`, documentID, scope.WorkspaceID, scope.SiteID).Scan(&versionID); err != nil {
			if isNotFound(err) {
				return errNotFound(scope, "资料当前版本")
			}
			return err
		}
		id, err := ensureSpaceTx(ctx, tx, scope, spec)
		if err != nil {
			return err
		}
		spaceID = id
		return nil
	})
	if err != nil {
		return 0, err
	}
	return e.reindexOne(ctx, scope, versionID, spec, spaceID)
}

// ReindexSite 用当前 embedder 为全站当前版本重建向量，返回处理的分块总数。
func (e *Engine) ReindexSite(ctx context.Context, scope contracts.Scope) (int, error) {
	if e.em == nil {
		return 0, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "未配置 embedding 服务，无法重建向量",
		}
	}
	spec, err := normalizeSpec(e.em.Space())
	if err != nil {
		return 0, err
	}
	var versionIDs []int64
	err = e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT v.id
			FROM document_versions v
			JOIN documents d ON d.id = v.document_id
			WHERE v.workspace_id = $1 AND v.site_id = $2
			  AND v.is_current AND d.deleted_at IS NULL
			ORDER BY v.id
			LIMIT $3
		`, scope.WorkspaceID, scope.SiteID, defaultReindexBatch)
		if err != nil {
			return fmt.Errorf("读取待重建版本失败: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			versionIDs = append(versionIDs, id)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, err
	}
	if len(versionIDs) == 0 {
		return 0, nil
	}
	var spaceID int64
	if err := e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		id, err := ensureSpaceTx(ctx, tx, scope, spec)
		if err != nil {
			return err
		}
		spaceID = id
		return nil
	}); err != nil {
		return 0, err
	}
	total := 0
	for _, versionID := range versionIDs {
		n, err := e.reindexOne(ctx, scope, versionID, spec, spaceID)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}
