package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

// Ingest 导入一份资料：先保存原文与分块，再排队异步补齐 embedding。
// 同一 doc_key 内容未变时返回已有版本（幂等），内容变化时生成新版本并切换 current。
func (e *Engine) Ingest(ctx context.Context, scope contracts.Scope, source Source) (DocumentVersion, error) {
	key := strings.TrimSpace(source.Key)
	if key == "" {
		return DocumentVersion{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "资料键不能为空"}
	}
	if strings.TrimSpace(source.Content) == "" {
		return DocumentVersion{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "资料原文不能为空"}
	}
	docType := defaultString(strings.TrimSpace(source.DocType), "note")
	visibility := defaultString(strings.TrimSpace(source.Visibility), "site")
	sum := sha256.Sum256([]byte(source.Content))
	digest := hex.EncodeToString(sum[:])

	var result DocumentVersion
	err := e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		documentID, err := upsertDocument(ctx, tx, scope, key, docType, source, visibility)
		if err != nil {
			return err
		}
		// 同文档已有同 hash 版本：幂等返回，并把该版本重新置为 current。
		var existingVersionID int64
		var existingVersionNo int
		err = tx.QueryRow(ctx, `
			SELECT id, version_no FROM document_versions
			WHERE document_id = $1 AND content_sha256 = $2
		`, documentID, digest).Scan(&existingVersionID, &existingVersionNo)
		if err != nil && !isNotFound(err) {
			return fmt.Errorf("查询既有版本失败: %w", err)
		}
		if err == nil {
			if _, err := tx.Exec(ctx, `
				UPDATE document_versions SET is_current = false
				WHERE document_id = $1 AND is_current AND id <> $2
			`, documentID, existingVersionID); err != nil {
				return fmt.Errorf("切换当前版本失败: %w", err)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE document_versions SET is_current = true WHERE id = $1
			`, existingVersionID); err != nil {
				return fmt.Errorf("标记当前版本失败: %w", err)
			}
			var chunkCount int
			if err := tx.QueryRow(ctx,
				`SELECT count(*) FROM chunks WHERE document_version_id = $1`, existingVersionID,
			).Scan(&chunkCount); err != nil {
				return err
			}
			result = DocumentVersion{
				DocumentID:   documentID,
				VersionID:    existingVersionID,
				VersionNo:    existingVersionNo,
				ChunkCount:   chunkCount,
				SHA256:       digest,
				Deduplicated: true,
			}
			return nil
		}

		// 新增版本：旧 current 先降级，避免唯一索引冲突。
		if _, err := tx.Exec(ctx,
			`UPDATE document_versions SET is_current = false WHERE document_id = $1 AND is_current`,
			documentID,
		); err != nil {
			return fmt.Errorf("降级旧版本失败: %w", err)
		}
		var versionNo int
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(MAX(version_no), 0) + 1 FROM document_versions WHERE document_id = $1`,
			documentID,
		).Scan(&versionNo); err != nil {
			return fmt.Errorf("计算版本号失败: %w", err)
		}
		var versionID int64
		observedAt := time.Now().UTC()
		if err := tx.QueryRow(ctx, `
			INSERT INTO document_versions(
				workspace_id, site_id, document_id, version_no, content, content_sha256,
				source_uri, license, observed_at, is_current)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true)
			RETURNING id
		`, scope.WorkspaceID, scope.SiteID, documentID, versionNo, source.Content, digest,
			source.SourceURI, source.License, observedAt,
		).Scan(&versionID); err != nil {
			return fmt.Errorf("写入文档版本失败: %w", err)
		}

		spans := chunkText(source.Content)
		if len(spans) == 0 {
			return &contracts.Error{Code: contracts.CodeInvalidParams, Message: "资料分块为空"}
		}
		chunkIDs := make([]int64, 0, len(spans))
		for i, span := range spans {
			var chunkID int64
			if err := tx.QueryRow(ctx, `
				INSERT INTO chunks(
					workspace_id, site_id, document_version_id, chunk_no, content, start_offset, end_offset)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				RETURNING id
			`, scope.WorkspaceID, scope.SiteID, versionID, i, span.Text, span.Start, span.End,
			).Scan(&chunkID); err != nil {
				return fmt.Errorf("写入分块失败: %w", err)
			}
			chunkIDs = append(chunkIDs, chunkID)
		}
		// embedding 异步补齐：无服务时仍保留待补任务，不丢结论也不丢原文。
		for _, chunkID := range chunkIDs {
			if err := enqueueEmbedding(ctx, tx, scope, outboxTopicChunk, outboxPayload{ChunkID: chunkID}); err != nil {
				return err
			}
		}
		result = DocumentVersion{
			DocumentID: documentID,
			VersionID:  versionID,
			VersionNo:  versionNo,
			ChunkCount: len(chunkIDs),
			SHA256:     digest,
		}
		return nil
	})
	if err != nil {
		return DocumentVersion{}, err
	}
	return result, nil
}

// upsertDocument 按站点内 doc_key 创建或更新资料头。
func upsertDocument(ctx context.Context, tx pgx.Tx, scope contracts.Scope, key, docType string, source Source, visibility string) (int64, error) {
	var documentID int64
	err := tx.QueryRow(ctx, `
		INSERT INTO documents(workspace_id, site_id, doc_key, doc_type, title, source_uri, license, visibility)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (workspace_id, site_id, doc_key) DO UPDATE
		SET doc_type = EXCLUDED.doc_type,
		    title = EXCLUDED.title,
		    source_uri = EXCLUDED.source_uri,
		    license = EXCLUDED.license,
		    visibility = EXCLUDED.visibility,
		    deleted_at = NULL,
		    updated_at = now()
		RETURNING id
	`, scope.WorkspaceID, scope.SiteID, key, docType, source.Title, source.SourceURI, source.License, visibility,
	).Scan(&documentID)
	if err != nil {
		return 0, fmt.Errorf("写入资料头失败: %w", err)
	}
	return documentID, nil
}

// DeleteDocument 软删除资料；检索按 deleted_at 立即过滤，历史与向量记录保留。
func (e *Engine) DeleteDocument(ctx context.Context, scope contracts.Scope, documentID int64) error {
	return e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE documents SET deleted_at = now(), updated_at = now()
			WHERE id = $1 AND deleted_at IS NULL
		`, documentID)
		if err != nil {
			return fmt.Errorf("删除资料失败: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errNotFound(scope, "资料")
		}
		return nil
	})
}

// SetVisibility 调整资料可见范围；收紧为 restricted/private 后检索立即不可见。
func (e *Engine) SetVisibility(ctx context.Context, scope contracts.Scope, documentID int64, visibility string) error {
	switch visibility {
	case "site", "public", "restricted", "private":
	default:
		return &contracts.Error{Code: contracts.CodeInvalidParams, Message: "未知的可见范围: " + visibility}
	}
	return e.withScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE documents SET visibility = $2, updated_at = now()
			WHERE id = $1 AND deleted_at IS NULL
		`, documentID, visibility)
		if err != nil {
			return fmt.Errorf("更新可见范围失败: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errNotFound(scope, "资料")
		}
		return nil
	})
}

// defaultString 返回非空值或默认值。
func defaultString(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
