package docbase

import (
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/localdb"
	"mygo-seo/internal/localvec"
)

func TestOfflineSearchAndLegacyLocalIndexRebuild(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "legacy.db")
	writer, err := localdb.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	s, err := Open(writer)
	if err != nil {
		t.Fatal(err)
	}
	input := DocumentInput{Title: "政策", Source: "policy.md", Content: "# 退货\n\n有效的退款政策。"}
	_, _, err = s.Ingest(ctx, "site-a", input)
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.Search(ctx, "site-a", "退款政策", "", 10)
	if err != nil || len(old) != 1 {
		t.Fatalf("初始检索条数=%d, %v", len(old), err)
	}
	_, err = writer.Exec(`UPDATE knowledge_chunks SET vector=?,vector_space=?`, localvec.Encode(localvec.Vector(input.Content)), localvec.Space)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := localdb.OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	ro, err := OpenReadOnly(reader)
	if err != nil {
		t.Fatal(err)
	}
	provider := &fakeAI{rerank: true}
	ro.SetAI(provider)
	s.SetAI(provider)
	hits, err := ro.Search(ctx, "site-a", "退款政策", "", 10)
	if err != nil || len(hits) != 1 || hits[0].Vector != 0 {
		t.Fatalf("旧向量参与 v2 搜索: %+v, %v", hits, err)
	}
	result, err := s.RebuildLocalIndex(ctx, "site-a", "")
	if err != nil || result.Space != localvec.SpaceV2 || result.Chunks != 1 || result.Documents != 1 {
		t.Fatalf("重建: %+v, %v", result, err)
	}
	hits, err = ro.Search(ctx, "site-a", "退款政策", "", 10)
	if err != nil || len(hits) != 1 || hits[0].Vector <= 0 || hits[0].Citation != old[0].Citation {
		t.Fatalf("重建后引用或索引不正确: %+v, %v", hits, err)
	}
	var runs int
	if err := reader.QueryRow(`SELECT count(*) FROM knowledge_runs`).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if runs != 0 || provider.embedCalls != 0 || provider.rerankCalls != 0 {
		t.Fatalf("离线路径写库或调用了模型: %d/%d/%d", runs, provider.embedCalls, provider.rerankCalls)
	}
}

func TestChunkOverlapAndHeading(t *testing.T) {
	chunks := chunkContent("# 政策\n## 退款\n" + strings.Repeat("退款有效。", 300))
	if len(chunks) < 2 || !strings.HasPrefix(chunks[1].Text, "政策 / 退款\n") || chunks[0].End-chunks[1].Start != 100 {
		t.Fatalf("分块缺少标题或重叠：%d 块", len(chunks))
	}
}
