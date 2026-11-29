-- GSC 明细行按 (collection, row_index, search_type) 唯一，防止多搜索类型重复计数。
-- 已有库可能存在同一 row_index 的多 searchType 行，先去重再建约束。
DELETE FROM gsc_rows a USING gsc_rows b
WHERE a.id > b.id
  AND a.collection_id = b.collection_id
  AND a.row_index = b.row_index
  AND a.search_type = b.search_type;

CREATE UNIQUE INDEX IF NOT EXISTS gsc_rows_collection_type_idx
  ON gsc_rows (workspace_id, site_id, collection_id, search_type, row_index);
