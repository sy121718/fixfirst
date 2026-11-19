package rank

import (
	"context"
	"path/filepath"
	"testing"
)

type fakeRunner struct {
	results []SerpResult
	cost    string
	calls   int
}

func (f *fakeRunner) Check(context.Context, string, []string, string, string) ([]SerpResult, string, error) {
	f.calls++
	return f.results, f.cost, nil
}

func TestKeywordsAndHistory(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "rank.json"))
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{results: []SerpResult{
		{Phrase: "演示关键词 A", Position: 4, URL: "https://demo.example/a", Found: true},
		{Phrase: "演示关键词 B"},
	}, cost: "0.0400"}
	service := NewService(store, runner)
	site := Site{Key: "demo", Domain: "https://demo.example/", Label: "演示站点"}
	first, created, err := service.AddKeyword(site, "演示关键词 A", "us", "mobile")
	if err != nil || !created {
		t.Fatalf("添加关键词失败: %v created=%v", err, created)
	}
	second, created, err := service.AddKeyword(site, "演示关键词 A", "us", "mobile")
	if err != nil || created || second.ID != first.ID {
		t.Fatalf("重复关键词应返回已有记录: %v created=%v", err, created)
	}
	if _, _, err := service.AddKeyword(site, "演示关键词 B", "us", "mobile"); err != nil {
		t.Fatal(err)
	}
	checks, cost, err := service.CheckSite(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != 2 || cost != "0.0400" {
		t.Fatalf("检查结果 = %+v cost=%s", checks, cost)
	}
	latest, ok := service.Latest(first.ID)
	if !ok || !latest.Found || latest.Position != 4 {
		t.Fatalf("最新检查错误: %+v", latest)
	}
	if _, ok := service.Previous(first.ID); ok {
		t.Fatal("首次检查不应有上一周期")
	}
	if runner.calls != 1 {
		t.Fatalf("SERP 调用次数 = %d", runner.calls)
	}
	if !service.RemoveKeyword(first.ID) {
		t.Fatal("删除关键词失败")
	}
	if len(service.ListKeywords("demo")) != 1 {
		t.Fatalf("删除后关键词数错误")
	}
}
