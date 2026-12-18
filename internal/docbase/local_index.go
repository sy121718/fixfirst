package docbase

import (
	"context"
	"database/sql/driver"

	"modernc.org/sqlite"

	"mygo-seo/internal/localvec"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("docbase_local_vector_v2", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return localvec.Encode(localvec.VectorV2(args[0].(string))), nil
	})
}

// RebuildLocalIndex 在不调用远端模型的情况下升级当前文档的本地向量。
// 已被引用的分块不重新切分，保留分块 ID、文档版本和原文偏移。
func (s *Store) RebuildLocalIndex(ctx context.Context, siteKey, kbID string) (RebuildResult, error) {
	if reservedSite(siteKey) {
		return RebuildResult{}, errSharedReadOnly
	}
	kbID, err := s.resolveKBIDForRead(ctx, siteKey, kbID)
	if err != nil || kbID == "" {
		return RebuildResult{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RebuildResult{}, err
	}
	defer tx.Rollback()
	// SQLite 在一条写语句内读取、更新，避免块内容或当前版本被并发更换。
	rows, err := tx.QueryContext(ctx, `UPDATE knowledge_chunks SET vector=docbase_local_vector_v2(text),vector_space=?
		WHERE version_id IN (SELECT current_version_id FROM knowledge_documents WHERE site_key=? AND kb_id=? AND deleted_at=0)
		RETURNING document_id`, localvec.SpaceV2, siteKey, kbID)
	if err != nil {
		return RebuildResult{}, err
	}
	result := RebuildResult{Space: localvec.SpaceV2}
	documents := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return RebuildResult{}, err
		}
		documents[id] = true
		result.Chunks++
	}
	if err := rows.Err(); err != nil {
		return RebuildResult{}, err
	}
	if err := rows.Close(); err != nil {
		return RebuildResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return RebuildResult{}, err
	}
	result.Documents = len(documents)
	return result, nil
}
