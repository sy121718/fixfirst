package localdb

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// TestReaderIsolatedFromSaturatedWriterPool 验证写连接池被占满时只读池仍能查询：
// 写池唯一连接被未提交事务持有，并发的写请求只能排队；同一时刻只读池必须完成
// 查询、不报 SQLITE_BUSY，也读不到未提交事务的数据。
func TestReaderIsolatedFromSaturatedWriterPool(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reader-isolation.db")

	writer, err := Open(path)
	if err != nil {
		t.Fatalf("打开写连接失败: %v", err)
	}
	defer writer.Close()
	if got := writer.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("写连接池上限 = %d，期望保持 1", got)
	}

	reader, err := OpenReadOnly(path)
	if err != nil {
		t.Fatalf("打开只读连接池失败: %v", err)
	}
	defer reader.Close()
	if got := reader.Stats().MaxOpenConnections; got != 4 {
		t.Fatalf("只读连接池上限 = %d，期望 4", got)
	}

	// 占住写池唯一连接：事务保持未提交，后续写请求只能排队。
	tx, err := writer.Begin()
	if err != nil {
		t.Fatalf("开启写事务失败: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		`INSERT INTO memory_entries(id, kind, title, text, source, created_at) VALUES('m-pending', 'note', '未提交', 'x', 'test', 2)`,
	); err != nil {
		t.Fatalf("写入未提交数据失败: %v", err)
	}

	// 佐证写池确实饱和：并发写请求在 200ms 内拿不到连接。
	probeCtx, probeCancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer probeCancel()
	if _, err := writer.ExecContext(probeCtx,
		`INSERT INTO memory_entries(id, kind, title, text, source, created_at) VALUES('m-blocked', 'note', '排队', 'x', 'test', 3)`,
	); err == nil {
		t.Fatal("写池未被占满：第二个写请求竟然成功")
	}

	// 只读池必须不受写事务影响：2s 内完成查询。
	readCtx, readCancel := context.WithTimeout(context.Background(), readDuringWriteTimeout)
	defer readCancel()
	var count int
	if err := reader.QueryRowContext(readCtx, `SELECT COUNT(*) FROM memory_entries`).Scan(&count); err != nil {
		t.Fatalf("写池饱和时只读查询失败（被阻塞或报错）: %v", err)
	}
	// 只读连接看到的是已提交视图：未提交事务的插入不应对它可见。
	if count != 0 {
		t.Fatalf("只读查询读到了未提交事务的数据: count = %d，期望 0", count)
	}
}
