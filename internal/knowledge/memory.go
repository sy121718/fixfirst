package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

// RecordConclusion 沉淀一条任务终态结论：先保存结论与证据，再排队异步补 embedding。
// 同站同节点同类型同正文幂等；embedding 失败或无服务都不影响结论落库。
func (e *Engine) RecordConclusion(ctx context.Context, scope contracts.Scope, nodeID string, conclusion Conclusion) error {
	body := conclusion.Body
	if len(body) == 0 {
		return &contracts.Error{Code: contracts.CodeInvalidParams, Message: "结论正文不能为空"}
	}
	kind := defaultString(conclusion.Kind, "note")
	sum := sha256.Sum256([]byte(body))
	digest := hex.EncodeToString(sum[:])
	meta, err := marshalMeta(conclusion.Meta)
	if err != nil {
		return err
	}
	return e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		var conclusionID int64
		err := tx.QueryRow(ctx, `
			INSERT INTO conclusions(workspace_id, site_id, node_id, kind, state, body, body_sha256, meta)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb)
			ON CONFLICT (workspace_id, site_id, node_id, kind, state, body_sha256)
			DO UPDATE SET meta = conclusions.meta
			RETURNING id
		`, scope.WorkspaceID, scope.SiteID, nodeID, kind, conclusion.State, body, digest, meta,
		).Scan(&conclusionID)
		if err != nil {
			return fmt.Errorf("写入结论失败: %w", err)
		}
		memoryID, err := upsertMemory(ctx, tx, scope, conclusionID, kind, body, digest, meta)
		if err != nil {
			return err
		}
		return enqueueMemoryIfPending(ctx, tx, scope, memoryID)
	})
}

// upsertMemory 按站点正文 hash 去重写入长期记忆，返回记忆 ID。
func upsertMemory(ctx context.Context, tx pgx.Tx, scope contracts.Scope, conclusionID int64, kind, body, digest, meta string) (int64, error) {
	var memoryID int64
	err := tx.QueryRow(ctx, `
		INSERT INTO memories(workspace_id, site_id, conclusion_id, agent, kind, body, body_sha256, meta)
		VALUES ($1, $2, $3, 'worker', $4, $5, $6, $7::jsonb)
		ON CONFLICT (workspace_id, site_id, body_sha256)
		DO UPDATE SET meta = memories.meta
		RETURNING id
	`, scope.WorkspaceID, scope.SiteID, conclusionID, kind, body, digest, meta,
	).Scan(&memoryID)
	if err != nil {
		return 0, fmt.Errorf("写入长期记忆失败: %w", err)
	}
	return memoryID, nil
}

// enqueueMemoryIfPending 仅在记忆没有未处理的 embedding 队列项时入队，保证重复终态幂等。
func enqueueMemoryIfPending(ctx context.Context, tx pgx.Tx, scope contracts.Scope, memoryID int64) error {
	var pending bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM outbox
			WHERE workspace_id = $1 AND site_id = $2
			  AND topic = 'knowledge.memory.embed'
			  AND published_at IS NULL
			  AND (payload->>'memoryId')::bigint = $3
		)
	`, scope.WorkspaceID, scope.SiteID, memoryID).Scan(&pending); err != nil {
		return fmt.Errorf("查询记忆待补状态失败: %w", err)
	}
	if pending {
		return nil
	}
	return enqueueEmbedding(ctx, tx, scope, outboxTopicMemory, outboxPayload{MemoryID: memoryID})
}

// marshalMeta 把元数据序列化为 JSON；nil 保存为空对象。
func marshalMeta(meta map[string]any) (string, error) {
	if meta == nil {
		return "{}", nil
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: "结论元数据无法序列化: " + err.Error()}
	}
	return string(b), nil
}

// pendingItem 是一条待补 embedding 的队列项。
type pendingItem struct {
	outboxID int64
	chunkID  int64
	memoryID int64
	content  string
}

// EmbedPending 处理待补 embedding 队列，最多处理 limit 条，返回实际写入数。
// 无 embedding 服务时显式返回 0，不消费队列（保留待补状态）。
func (e *Engine) EmbedPending(ctx context.Context, scope contracts.Scope, limit int) (int, error) {
	if e.em == nil {
		return 0, nil
	}
	if limit <= 0 {
		limit = 100
	}
	spec, err := normalizeSpec(e.em.Space())
	if err != nil {
		return 0, err
	}

	var items []pendingItem
	err = e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT o.id,
			       COALESCE((o.payload->>'chunkId')::bigint, 0),
			       COALESCE((o.payload->>'memoryId')::bigint, 0),
			       CASE WHEN COALESCE((o.payload->>'chunkId')::bigint, 0) > 0
			            THEN COALESCE(c.content, '')
			            ELSE COALESCE(m.body, '') END
			FROM outbox o
			LEFT JOIN chunks c ON c.id = COALESCE((o.payload->>'chunkId')::bigint, 0)
			LEFT JOIN memories m ON m.id = COALESCE((o.payload->>'memoryId')::bigint, 0)
			WHERE o.workspace_id = $1 AND o.site_id = $2
			  AND o.published_at IS NULL
			  AND o.topic IN ('knowledge.chunk.embed', 'knowledge.memory.embed')
			ORDER BY o.id
			FOR UPDATE OF o SKIP LOCKED
			LIMIT $3
		`, scope.WorkspaceID, scope.SiteID, limit)
		if err != nil {
			return fmt.Errorf("读取 embedding 队列失败: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var item pendingItem
			if err := rows.Scan(&item.outboxID, &item.chunkID, &item.memoryID, &item.content); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, nil
	}

	// 过滤已失效的队列项（对象已删除时正文为空）；失效项也要标记已处理。
	valid := make([]pendingItem, 0, len(items))
	texts := make([]string, 0, len(items))
	for _, item := range items {
		if item.content == "" {
			continue
		}
		valid = append(valid, item)
		texts = append(texts, item.content)
	}
	if len(valid) == 0 {
		return 0, e.markPublished(ctx, scope, items)
	}
	vectors, err := e.em.Embed(ctx, texts)
	if err != nil {
		return 0, err
	}
	if len(vectors) != len(valid) {
		return 0, fmt.Errorf("embedding 返回 %d 个向量，期望 %d", len(vectors), len(valid))
	}

	written := 0
	err = e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		spaceID, err := ensureSpaceTx(ctx, tx, scope, spec)
		if err != nil {
			return err
		}
		for i, item := range valid {
			if len(vectors[i]) != spec.Dimensions {
				return fmt.Errorf("向量维数 %d 与空间维数 %d 不一致", len(vectors[i]), spec.Dimensions)
			}
			if item.chunkID > 0 {
				if err := upsertChunkVector(ctx, tx, scope, spaceID, item.chunkID, vectors[i]); err != nil {
					return err
				}
			} else {
				if err := upsertMemoryVector(ctx, tx, scope, spaceID, item.memoryID, vectors[i]); err != nil {
					return err
				}
			}
			written++
		}
		if _, err := tx.Exec(ctx, `
			UPDATE outbox SET published_at = now()
			WHERE workspace_id = $1 AND site_id = $2 AND id = ANY($3::bigint[])
		`, scope.WorkspaceID, scope.SiteID, outboxIDs(items)); err != nil {
			return fmt.Errorf("标记 embedding 队列已处理失败: %w", err)
		}
		return activateSpace(ctx, tx, scope, spaceID)
	})
	if err != nil {
		return 0, err
	}
	return written, nil
}

// markPublished 标记队列项已处理（对象已失效时使用）。
func (e *Engine) markPublished(ctx context.Context, scope contracts.Scope, items []pendingItem) error {
	return e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE outbox SET published_at = now()
			WHERE workspace_id = $1 AND site_id = $2 AND id = ANY($3::bigint[])
		`, scope.WorkspaceID, scope.SiteID, outboxIDs(items))
		return err
	})
}

// outboxIDs 提取队列 ID 数组。
func outboxIDs(items []pendingItem) []int64 {
	ids := make([]int64, len(items))
	for i, item := range items {
		ids[i] = item.outboxID
	}
	return ids
}
