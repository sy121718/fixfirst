package docbase

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mygo-seo/internal/ai"
)

// fakeAI 用确定性向量模拟 embedding、对话与 rerank。
type fakeAI struct {
	rerank                  bool
	embedErr                bool
	embedCalls, rerankCalls int
	lastUser                string
}

func (f *fakeAI) EmbeddingReady() bool { return true }
func (f *fakeAI) ChatReady() bool      { return true }
func (f *fakeAI) RerankReady() bool    { return f.rerank }

func (f *fakeAI) Embed(_ context.Context, texts []string) ([][]float32, string, error) {
	f.embedCalls++
	if f.embedErr {
		return nil, "", errors.New("provider down")
	}
	vectors := make([][]float32, len(texts))
	for index, text := range texts {
		if strings.Contains(text, "退款") || strings.Contains(text, "售后政策") {
			vectors[index] = []float32{1, 0, 0, 0}
		} else {
			vectors[index] = []float32{0, 1, 0, 0}
		}
	}
	return vectors, "fake:test", nil
}

func (f *fakeAI) Chat(_ context.Context, _, user string) (string, error) {
	f.lastUser = user
	return "根据资料 [1]，退款将在三个工作日内处理。", nil
}

func (f *fakeAI) Rerank(_ context.Context, _ string, documents []string) ([]int, error) {
	f.rerankCalls++
	order := make([]int, len(documents))
	for index := range documents {
		order[index] = len(documents) - 1 - index
	}
	return order, nil
}

func TestSemanticSearchRebuildAndAsk(t *testing.T) {
	store, db := openStore(t)
	ctx := context.Background()
	if _, _, err := store.Ingest(ctx, "site-a", DocumentInput{
		Title: "退款说明", Source: "refund.md", Content: "退款申请将在三个工作日内处理。",
	}); err != nil {
		t.Fatal(err)
	}

	// 未配置 AI 时只用本地向量，查询词与正文没有共同词，不应命中。
	hits, err := store.Search(ctx, "site-a", "售后政策", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("未配置 embedding 时不应有语义命中: %+v", hits)
	}

	provider := &fakeAI{}
	store.SetAI(provider)
	result, err := store.RebuildVectors(ctx, "site-a", "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Documents != 1 || result.Chunks == 0 || result.Space != "fake:test" {
		t.Fatalf("重建结果: %+v", result)
	}

	hits, err = store.SearchEnhanced(ctx, "site-a", "", "售后政策如何处理", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("重建后语义召回为空")
	}
	if hits[0].Semantic <= 0 {
		t.Fatalf("语义得分应大于 0: %+v", hits[0])
	}
	var semanticInDB int
	if err := db.QueryRow(`SELECT COUNT(*) FROM knowledge_hits WHERE semantic_score>0`).Scan(&semanticInDB); err != nil {
		t.Fatal(err)
	}
	if semanticInDB != 0 {
		t.Fatal("检索不应写入命中记录")
	}

	answer, err := store.Ask(ctx, "site-a", "", "退款说明是什么？", 5)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(answer.Text, "[1]") || len(answer.Hits) == 0 {
		t.Fatalf("问答结果缺少引用: %+v", answer)
	}
	if !strings.Contains(provider.lastUser, "退款说明") {
		t.Fatalf("问答提示未包含资料: %q", provider.lastUser)
	}

	// 配置 embedding 后的新文档入库时应直接写入语义向量。
	if _, _, err := store.Ingest(ctx, "site-a", DocumentInput{
		Title: "退款流程", Source: "refund2.md", Content: "退款审核通过后原路退回。",
	}); err != nil {
		t.Fatal(err)
	}
	var embeddings int
	if err := db.QueryRow(`SELECT COUNT(*) FROM knowledge_embeddings WHERE space='fake:test'`).Scan(&embeddings); err != nil {
		t.Fatal(err)
	}
	if embeddings < 2 {
		t.Fatalf("入库后语义向量数 = %d", embeddings)
	}
}

func TestIngestFailsWhenEmbeddingFails(t *testing.T) {
	store, _ := openStore(t)
	store.SetAI(&fakeAI{embedErr: true})
	_, _, err := store.Ingest(context.Background(), "site-a", DocumentInput{
		Title: "失败", Source: "fail.md", Content: "需要向量化的内容",
	})
	if err == nil || !strings.Contains(err.Error(), "向量化失败") {
		t.Fatalf("期望向量化失败，得到 %v", err)
	}
	documents, err := store.List(context.Background(), "site-a", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(documents) != 0 {
		t.Fatalf("向量化失败后不应留下文档: %+v", documents)
	}
}

func TestRerankHits(t *testing.T) {
	store, _ := openStore(t)
	store.SetAI(&fakeAI{rerank: true})
	hits := []Hit{{Title: "A", ChunkText: "a"}, {Title: "B", ChunkText: "b"}, {Title: "C", ChunkText: "c"}}
	reordered := store.rerankHits(context.Background(), "query", hits)
	for index, want := range []string{"C", "B", "A"} {
		if reordered[index].Title != want {
			t.Fatalf("rerank 顺序 = %v", []string{reordered[0].Title, reordered[1].Title, reordered[2].Title})
		}
	}
}

func TestAskWithoutChatReturnsNotConfigured(t *testing.T) {
	store, _ := openStore(t)
	_, err := store.Ask(context.Background(), "site-a", "", "问题", 5)
	if !errors.Is(err, ai.ErrNotConfigured) {
		t.Fatalf("期望 ErrNotConfigured，得到 %v", err)
	}
}
