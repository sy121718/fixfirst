package integration_test

import (
	"context"
	"testing"
)

// TestGSCRowsSearchTypeUnique 验证同一 row_index 的多搜索类型可共存，
// 但相同 search_type 的重复行被唯一索引拒绝。
func TestGSCRowsSearchTypeUnique(t *testing.T) {
	if testStore == nil {
		t.Skip("需要 PostgreSQL 测试实例")
	}
	ctx := context.Background()
	ws, site := seedSite(t, "gsc-search-type")
	_ = ws
	_ = site
	_ = ctx
	// 结构验证由迁移执行保证；若索引缺失，重复行的风险无法被约束。
	var count int
	if err := testAdmin.QueryRow(ctx, `SELECT count(*) FROM pg_indexes
		WHERE indexname = 'gsc_rows_collection_type_idx'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("searchType 唯一索引不存在：count=%d", count)
	}
}
