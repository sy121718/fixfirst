package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"mygo-seo/internal/localdb"
)

// TestReadOnlyPoolServesLiveStoresUnderSaturatedWriter 验证排名与自动化的只读路径
// 走独立只读池：写池唯一连接被未提交事务占住时，两条读方法仍须在 2s 内返回。
// localdb 的默认开库是包级单例，因此用子进程隔离，父进程负责布置 HOME。
func TestReadOnlyPoolServesLiveStoresUnderSaturatedWriter(t *testing.T) {
	if os.Getenv("MYGO_READPOOL_CHILD") != "1" {
		home := t.TempDir()
		cmd := exec.Command(os.Args[0],
			"-test.run=TestReadOnlyPoolServesLiveStoresUnderSaturatedWriter",
			"-test.v", "-test.timeout=90s")
		cmd.Env = append(os.Environ(),
			"HOME="+home,
			"MYGO_SEO_HOME="+filepath.Join(home, "config"),
			"MYGO_READPOOL_CHILD=1",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("子进程失败: %v\n%s", err, out)
		}
		return
	}

	writer, err := localdb.OpenDefault()
	if err != nil {
		t.Fatalf("打开写连接失败: %v", err)
	}
	if got := writer.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("写连接池上限 = %d，期望保持 1", got)
	}

	// 占住写池唯一连接：事务保持未提交，后续读写都只能排队。
	tx, err := writer.Begin()
	if err != nil {
		t.Fatalf("开启写事务失败: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		`INSERT INTO rank_keywords(id, site_key, site_label, domain, phrase, country, device, created_at)
		 VALUES('k-pending','sc-domain:pending.test','待提交','pending.test','queue','US','desktop',1)`,
	); err != nil {
		t.Fatalf("写入未提交数据失败: %v", err)
	}

	// 佐证写池确实饱和：第二个写请求在 200ms 内拿不到连接。
	probeDone := make(chan error, 1)
	go func() {
		_, err := writer.Exec(
			`INSERT INTO rank_keywords(id, site_key, site_label, domain, phrase, country, device, created_at)
			 VALUES('k-blocked','sc-domain:pending.test','待提交','pending.test','queue2','US','desktop',2)`)
		probeDone <- err
	}()
	select {
	case err := <-probeDone:
		t.Fatalf("写池未被占满：第二个写请求竟然返回: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	rankings := NewLiveRankings()
	automation := &LiveAutomation{}
	documents := NewLiveDocuments()
	done := make(chan string, 5)
	go func() {
		_ = rankings.ListKeywords("sc-domain:pending.test")
		done <- "rankings.ListKeywords"
	}()
	go func() {
		_ = automation.ListSchedules()
		done <- "automation.ListSchedules"
	}()
	go func() {
		_, _ = documents.ListKnowledgeBases(context.Background(), "sc-domain:pending.test")
		done <- "documents.ListKnowledgeBases"
	}()
	go func() {
		_, _ = documents.List(context.Background(), "sc-domain:pending.test", "", "")
		done <- "documents.List"
	}()
	go func() {
		_, _ = documents.Wiki(context.Background(), "sc-domain:pending.test", "")
		done <- "documents.Wiki"
	}()
	for i := 0; i < 5; i++ {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("只读路径被饱和的写池阻塞：读仍在挤单写连接")
		}
	}
}
