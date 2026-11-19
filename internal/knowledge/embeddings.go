package knowledge

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"sort"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

// EncodeVector 把 float32 切片编码为小端字节，作为 BYTEA 存储格式。
func EncodeVector(vec []float32) []byte {
	out := make([]byte, 4*len(vec))
	for i, v := range vec {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(v))
	}
	return out
}

// DecodeVector 解码 EncodeVector 写入的字节串。
func DecodeVector(b []byte) ([]float32, error) {
	if len(b)%4 != 0 {
		return nil, fmt.Errorf("向量字节长度 %d 不是 4 的倍数", len(b))
	}
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out, nil
}

// Cosine 计算两个向量的余弦相似度；维数不同或零向量返回 0。
func Cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// normalizeSpec 补齐空间默认值并校验必填项。
func normalizeSpec(spec SpaceSpec) (SpaceSpec, error) {
	spec.Provider = defaultString(spec.Provider, "local")
	if spec.Model == "" {
		return spec, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "embedding 空间缺少模型名"}
	}
	if spec.Dimensions <= 0 {
		return spec, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "embedding 空间维数必须大于 0"}
	}
	spec.Distance = defaultString(spec.Distance, "cosine")
	if spec.Distance != "cosine" {
		return spec, &contracts.Error{
			Code:    contracts.CodeInvalidParams,
			Message: "当前只支持 cosine 距离，得到 " + spec.Distance,
		}
	}
	spec.Normalization = defaultString(spec.Normalization, "none")
	return spec, nil
}

// EnsureSpace 返回与当前 embedder 参数完全匹配的空间；不存在时创建并登记新空间。
// 换模型会创建新空间，旧空间保留可回滚。
func (e *Engine) EnsureSpace(ctx context.Context, scope contracts.Scope) (int64, error) {
	if e.em == nil {
		return 0, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "未配置 embedding 服务，检索降级为 keyword_only",
		}
	}
	spec, err := normalizeSpec(e.em.Space())
	if err != nil {
		return 0, err
	}
	var spaceID int64
	err = e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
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
	return spaceID, nil
}

// ensureSpaceTx 在事务内按固定参数查找或创建空间；已有活动状态不被重置，
// 由 activateSpace 在向量补齐或重建完成后切换。
func ensureSpaceTx(ctx context.Context, tx pgx.Tx, scope contracts.Scope, spec SpaceSpec) (int64, error) {
	var spaceID int64
	err := tx.QueryRow(ctx, `
		INSERT INTO embedding_spaces(
			workspace_id, site_id, provider, model, revision, dimensions, distance, normalization, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'building')
		ON CONFLICT (workspace_id, site_id, provider, model, revision, dimensions, distance, normalization)
		DO UPDATE SET updated_at = now()
		RETURNING id
	`, scope.WorkspaceID, scope.SiteID, spec.Provider, spec.Model, spec.Revision,
		spec.Dimensions, spec.Distance, spec.Normalization,
	).Scan(&spaceID)
	if err != nil {
		return 0, fmt.Errorf("登记 embedding 空间失败: %w", err)
	}
	return spaceID, nil
}

// activateSpace 把指定空间置为 active，其余同站点空间置为 inactive（保留回滚）。
func activateSpace(ctx context.Context, tx pgx.Tx, scope contracts.Scope, spaceID int64) error {
	if _, err := tx.Exec(ctx, `
		UPDATE embedding_spaces SET status = 'inactive', updated_at = now()
		WHERE workspace_id = $1 AND site_id = $2 AND id <> $3 AND status <> 'inactive'
	`, scope.WorkspaceID, scope.SiteID, spaceID); err != nil {
		return fmt.Errorf("停用旧空间失败: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE embedding_spaces SET status = 'active', updated_at = now()
		WHERE workspace_id = $1 AND site_id = $2 AND id = $3 AND status <> 'active'
	`, scope.WorkspaceID, scope.SiteID, spaceID); err != nil {
		return fmt.Errorf("激活空间失败: %w", err)
	}
	return nil
}

// SetActiveSpace 显式切换当前活动空间，用于换模型后切回旧索引（回滚）。
func (e *Engine) SetActiveSpace(ctx context.Context, scope contracts.Scope, spaceID int64) error {
	return e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM embedding_spaces
			WHERE workspace_id = $1 AND site_id = $2 AND id = $3)
		`, scope.WorkspaceID, scope.SiteID, spaceID).Scan(&exists); err != nil {
			return fmt.Errorf("查询空间失败: %w", err)
		}
		if !exists {
			return errNotFound(scope, "embedding 空间")
		}
		return activateSpace(ctx, tx, scope, spaceID)
	})
}

// activeSpace 返回当前活动空间；没有可用空间时返回 0 并继续走关键词路径。
func activeSpace(ctx context.Context, tx pgx.Tx, scope contracts.Scope) (int64, SpaceSpec, error) {
	var (
		spaceID int64
		spec    SpaceSpec
	)
	err := tx.QueryRow(ctx, `
		SELECT id, provider, model, revision, dimensions, distance, normalization
		FROM embedding_spaces
		WHERE workspace_id = $1 AND site_id = $2 AND status = 'active'
		ORDER BY id DESC LIMIT 1
	`, scope.WorkspaceID, scope.SiteID).Scan(
		&spaceID, &spec.Provider, &spec.Model, &spec.Revision,
		&spec.Dimensions, &spec.Distance, &spec.Normalization,
	)
	if isNotFound(err) {
		return 0, SpaceSpec{}, nil
	}
	if err != nil {
		return 0, SpaceSpec{}, fmt.Errorf("读取活动空间失败: %w", err)
	}
	return spaceID, spec, nil
}

// spaceByID 读取指定空间参数。
func spaceByID(ctx context.Context, tx pgx.Tx, scope contracts.Scope, spaceID int64) (SpaceSpec, bool, error) {
	var spec SpaceSpec
	err := tx.QueryRow(ctx, `
		SELECT provider, model, revision, dimensions, distance, normalization
		FROM embedding_spaces
		WHERE workspace_id = $1 AND site_id = $2 AND id = $3
	`, scope.WorkspaceID, scope.SiteID, spaceID).Scan(
		&spec.Provider, &spec.Model, &spec.Revision,
		&spec.Dimensions, &spec.Distance, &spec.Normalization,
	)
	if isNotFound(err) {
		return SpaceSpec{}, false, nil
	}
	if err != nil {
		return SpaceSpec{}, false, fmt.Errorf("读取空间失败: %w", err)
	}
	return spec, true, nil
}

// sameSpec 判断两个空间参数是否完全一致；不一致不混算距离。
func sameSpec(a, b SpaceSpec) bool {
	return a.Provider == b.Provider &&
		a.Model == b.Model &&
		a.Revision == b.Revision &&
		a.Dimensions == b.Dimensions &&
		a.Distance == b.Distance &&
		a.Normalization == b.Normalization
}

// reindexOne 用当前 embedder 为一篇文档重建指定空间的向量；重复执行幂等。
func (e *Engine) reindexOne(ctx context.Context, scope contracts.Scope, versionID int64, spec SpaceSpec, spaceID int64) (int, error) {
	type chunkRow struct {
		id      int64
		content string
	}
	var rows []chunkRow
	if err := e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		query, err := tx.Query(ctx,
			`SELECT id, content FROM chunks WHERE document_version_id = $1 ORDER BY chunk_no`, versionID)
		if err != nil {
			return err
		}
		defer query.Close()
		for query.Next() {
			var row chunkRow
			if err := query.Scan(&row.id, &row.content); err != nil {
				return err
			}
			rows = append(rows, row)
		}
		return query.Err()
	}); err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	texts := make([]string, len(rows))
	for i, row := range rows {
		texts[i] = row.content
	}
	vectors, err := e.em.Embed(ctx, texts)
	if err != nil {
		return 0, err
	}
	if len(vectors) != len(rows) {
		return 0, fmt.Errorf("embedding 返回 %d 个向量，期望 %d", len(vectors), len(rows))
	}
	written := 0
	err = e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		for i, row := range rows {
			if len(vectors[i]) != spec.Dimensions {
				return fmt.Errorf("向量维数 %d 与空间维数 %d 不一致", len(vectors[i]), spec.Dimensions)
			}
			if err := upsertChunkVector(ctx, tx, scope, spaceID, row.id, vectors[i]); err != nil {
				return err
			}
			written++
		}
		return activateSpace(ctx, tx, scope, spaceID)
	})
	if err != nil {
		return 0, err
	}
	return written, nil
}

// upsertChunkVector 写入或更新分块向量；按 (space_id, chunk_id) 幂等。
func upsertChunkVector(ctx context.Context, tx pgx.Tx, scope contracts.Scope, spaceID, chunkID int64, vec []float32) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO chunk_embeddings(workspace_id, site_id, space_id, chunk_id, dim, embedding)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (space_id, chunk_id) WHERE chunk_id IS NOT NULL
		DO UPDATE SET dim = EXCLUDED.dim, embedding = EXCLUDED.embedding, updated_at = now()
	`, scope.WorkspaceID, scope.SiteID, spaceID, chunkID, len(vec), EncodeVector(vec))
	if err != nil {
		return fmt.Errorf("写入分块向量失败: %w", err)
	}
	return nil
}

// upsertMemoryVector 写入或更新记忆向量；按 (space_id, memory_id) 幂等。
func upsertMemoryVector(ctx context.Context, tx pgx.Tx, scope contracts.Scope, spaceID, memoryID int64, vec []float32) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO chunk_embeddings(workspace_id, site_id, space_id, memory_id, dim, embedding)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (space_id, memory_id) WHERE memory_id IS NOT NULL
		DO UPDATE SET dim = EXCLUDED.dim, embedding = EXCLUDED.embedding, updated_at = now()
	`, scope.WorkspaceID, scope.SiteID, spaceID, memoryID, len(vec), EncodeVector(vec))
	if err != nil {
		return fmt.Errorf("写入记忆向量失败: %w", err)
	}
	return nil
}

// modelMatches 判断空间是否由当前 embedder 的模型产生。
func modelMatches(spaceSpec, embedderSpec SpaceSpec) bool {
	return sameSpec(spaceSpec, embedderSpec)
}

// vectorCandidate 是从存储读出的候选向量。
type vectorCandidate struct {
	id      int64 // chunk_id 或 memory_id
	vec     []float32
	payload any
}

// topVectors 在 Go 侧计算余弦并按分数降序取前 limit 条。
func topVectors(query []float32, candidates []vectorCandidate, limit int) []vectorCandidate {
	type scored struct {
		cand  vectorCandidate
		score float64
	}
	scores := make([]scored, 0, len(candidates))
	for _, cand := range candidates {
		if len(cand.vec) != len(query) {
			// 维数不同（混入其他模型）不可比，直接跳过。
			continue
		}
		scores = append(scores, scored{cand: cand, score: Cosine(query, cand.vec)})
	}
	sort.SliceStable(scores, func(i, j int) bool { return scores[i].score > scores[j].score })
	if limit > 0 && len(scores) > limit {
		scores = scores[:limit]
	}
	out := make([]vectorCandidate, len(scores))
	for i, s := range scores {
		out[i] = s.cand
	}
	return out
}
