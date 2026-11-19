package rank

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"mygo-seo/internal/localdb"
)

func TestSQLiteRankStore(t *testing.T) {
	db, err := localdb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := OpenSQLite(db, "")
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{results: []SerpResult{
		{Phrase: "演示关键词", Position: 3, URL: "https://demo.example/a", Found: true},
	}, cost: "0.0200"}
	service := NewService(store, runner)
	site := Site{Key: "demo", Domain: "https://demo.example/", Label: "演示"}
	if _, created, err := service.AddKeyword(site, "演示关键词", "us", "mobile"); err != nil || !created {
		t.Fatalf("添加失败: %v", err)
	}
	if _, _, err := service.AddKeyword(site, "演示关键词", "us", "mobile"); err != nil {
		t.Fatal(err)
	}
	if len(service.ListKeywords("demo")) != 1 {
		t.Fatalf("关键词去重失败")
	}
	if _, _, err := service.CheckSite(context.Background(), "demo"); err != nil {
		t.Fatal(err)
	}
	kws := service.ListKeywords("demo")
	latest, ok := service.Latest(kws[0].ID)
	if !ok || latest.Position != 3 {
		t.Fatalf("最新排名错误: %+v", latest)
	}
	if _, ok := service.Previous(kws[0].ID); ok {
		t.Fatal("首次检查不应有上一周期")
	}
	// 再检查一次会形成历史。
	time.Sleep(2 * time.Millisecond)
	if _, _, err := service.CheckSite(context.Background(), "demo"); err != nil {
		t.Fatal(err)
	}
	if _, ok := service.Previous(kws[0].ID); !ok {
		t.Fatal("第二次检查后应有上一周期")
	}
	if history := store.History(kws[0].ID, 10); len(history) != 2 {
		t.Fatalf("历史记录 = %d", len(history))
	}
	if !service.RemoveKeyword(kws[0].ID) {
		t.Fatal("删除关键词失败")
	}
}
