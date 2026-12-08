package localdb

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// readDuringWriteTimeout 是读路径的硬超时：读被写事务阻塞即判失败。
const readDuringWriteTimeout = 2 * time.Second

// countMemoryEntries 执行一次读查询，供并发读场景复用。
func countMemoryEntries(ctx context.Context, db *sql.DB) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM memory_entries`).Scan(&count)
	return count, err
}

// TestReadOnlyPoolReadsDuringUncommittedWrite 验证写连接持有未提交写事务期间，
// 只读连接池仍能并发读取：查询成功、无 SQLITE_BUSY、且不被写事务阻塞。
func TestReadOnlyPoolReadsDuringUncommittedWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rw.db")

	write, err := Open(path)
	if err != nil {
		t.Fatalf("打开写连接失败: %v", err)
	}
	defer write.Close()
	if got := write.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("写连接池上限 = %d，期望保持 1", got)
	}
	if _, err := write.Exec(
		`INSERT INTO memory_entries(id, kind, title, text, source, created_at) VALUES('m-committed', 'note', '已提交', 'x', 'test', 1)`,
	); err != nil {
		t.Fatalf("写入基线数据失败: %v", err)
	}

	read, err := OpenReadOnly(path)
	if err != nil {
		t.Fatalf("打开只读连接池失败: %v", err)
	}
	defer read.Close()
	if got := read.Stats().MaxOpenConnections; got != 4 {
		t.Fatalf("只读连接池上限 = %d，期望 4", got)
	}

	// 写事务真正持有写锁（已写入但未提交），此时读路径不得被阻塞。
	tx, err := write.Begin()
	if err != nil {
		t.Fatalf("开启写事务失败: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		`INSERT INTO memory_entries(id, kind, title, text, source, created_at) VALUES('m-pending', 'note', '未提交', 'y', 'test', 2)`,
	); err != nil {
		t.Fatalf("写事务内写入失败: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), readDuringWriteTimeout)
	defer cancel()
	got, err := countMemoryEntries(ctx, read)
	if err != nil {
		t.Fatalf("写事务持有期间只读查询失败（被阻塞或报错）: %v", err)
	}
	if got != 1 {
		t.Fatalf("只读查询计数 = %d，期望 1（不应看到未提交写入）", got)
	}

	// 并发读：4 条只读连接各自持有读事务并在一道屏障上汇合，
	// 既证明不被写事务阻塞，也证明只读池真的并发（而不是排队复用一条连接）。
	const readers = 4
	var (
		mu        sync.Mutex
		failures  []error
		acquired  sync.WaitGroup
		completed sync.WaitGroup
		barrier   = make(chan struct{})
	)
	record := func(err error) {
		mu.Lock()
		failures = append(failures, err)
		mu.Unlock()
	}
	acquired.Add(readers)
	completed.Add(readers)
	for i := 0; i < readers; i++ {
		go func(idx int) {
			defer completed.Done()
			readerCtx, readerCancel := context.WithTimeout(context.Background(), readDuringWriteTimeout)
			defer readerCancel()
			tx, err := read.BeginTx(readerCtx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				record(fmt.Errorf("并发读 #%d 打开读事务失败: %w", idx, err))
				acquired.Done()
				return
			}
			defer tx.Rollback()
			var count int
			if err := tx.QueryRowContext(readerCtx, `SELECT COUNT(*) FROM memory_entries`).Scan(&count); err != nil {
				record(fmt.Errorf("并发读 #%d 查询失败: %w", idx, err))
				acquired.Done()
				return
			}
			if count != 1 {
				record(fmt.Errorf("并发读 #%d 计数 = %d，期望 1（不应看到未提交写入）", idx, count))
			}
			acquired.Done()
			<-barrier
		}(i)
	}
	allAcquired := make(chan struct{})
	go func() {
		acquired.Wait()
		close(allAcquired)
	}()
	select {
	case <-allAcquired:
	case <-time.After(readDuringWriteTimeout):
		t.Fatalf("只读连接池未能在 %s 内同时提供 %d 条读连接", readDuringWriteTimeout, readers)
	}
	close(barrier)
	completed.Wait()
	for _, failure := range failures {
		t.Fatalf("%v", failure)
	}

	// 回滚后读计数保持稳定，证明读走的是已提交快照。
	if err := tx.Rollback(); err != nil {
		t.Fatalf("回滚写事务失败: %v", err)
	}
	afterCtx, afterCancel := context.WithTimeout(context.Background(), readDuringWriteTimeout)
	defer afterCancel()
	after, err := countMemoryEntries(afterCtx, read)
	if err != nil {
		t.Fatalf("回滚后只读查询失败: %v", err)
	}
	if after != 1 {
		t.Fatalf("回滚后只读查询计数 = %d，期望 1", after)
	}
}

// TestOpenReadOnlyEnsuresSchema 验证只读池在空库上初始化时已完成表迁移，且写操作被拒绝。
func TestOpenReadOnlyEnsuresSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fresh.db")

	read, err := OpenReadOnly(path)
	if err != nil {
		t.Fatalf("打开只读连接池失败: %v", err)
	}
	defer read.Close()

	for _, table := range []string{
		"automation_tasks", "automation_schedules", "memory_entries", "rank_keywords", "rank_checks",
		"knowledge_documents", "knowledge_bases", "api_cache", "gsc_quota", "change_log",
		"research_runs", "research_projects", "research_batches", "ai_chat_sessions", "ai_chat_messages",
	} {
		var name string
		if err := read.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err != nil {
			t.Fatalf("只读池缺少表 %s: %v", table, err)
		}
	}

	var mode string
	if err := read.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatalf("读取 journal_mode 失败: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q，期望 wal", mode)
	}

	// query_only(1) 生效：只读池不接受写入。
	if _, err := read.Exec(
		`INSERT INTO memory_entries(id, kind, title, text, source, created_at) VALUES('m-ro', 'note', '只读', 'z', 'test', 3)`,
	); err == nil {
		t.Fatal("只读连接池不应允许写入")
	}
}

// TestOpenReadOnlyDefaultMigratesOnce 验证默认只读入口复用默认库并完成迁移。
//
// 注意：该用例会触发包级 defaultOnce，务必用 MYGO_SEO_HOME 隔离到临时目录，
// 避免触碰真实用户数据库。
func TestOpenReadOnlyDefaultMigratesOnce(t *testing.T) {
	// 隔离本机配置目录，避免触碰真实用户数据库。
	t.Setenv("MYGO_SEO_HOME", t.TempDir())

	read, err := OpenReadOnlyDefault()
	if err != nil {
		t.Fatalf("打开默认只读连接池失败: %v", err)
	}
	second, err := OpenReadOnlyDefault()
	if err != nil {
		t.Fatalf("再次打开默认只读连接池失败: %v", err)
	}
	if read != second {
		t.Fatal("默认只读连接池应为单例")
	}
	var name string
	if err := read.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name='automation_tasks'`).Scan(&name); err != nil {
		t.Fatalf("默认只读池缺少 automation_tasks 表: %v", err)
	}
	if got := read.Stats().MaxOpenConnections; got != 4 {
		t.Fatalf("默认只读连接池上限 = %d，期望 4", got)
	}
}
