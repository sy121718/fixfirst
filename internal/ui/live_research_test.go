package ui

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/docbase"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/research"
	"mygo-seo/internal/researchdata"
)

type chatOnlyProvider struct{}

func (chatOnlyProvider) EmbeddingReady() bool { return false }
func (chatOnlyProvider) ChatReady() bool      { return true }
func (chatOnlyProvider) RerankReady() bool    { return false }
func (chatOnlyProvider) Embed(context.Context, []string) ([][]float32, string, error) {
	return nil, "", errors.New("embedding must not be called without embedding config")
}
func (chatOnlyProvider) Chat(context.Context, string, string) (string, error) {
	return "", errors.New("not used")
}
func (chatOnlyProvider) Rerank(context.Context, string, []string) ([]int, error) {
	return nil, errors.New("not used")
}

type failingEmbedProvider struct{}

func (failingEmbedProvider) EmbeddingReady() bool { return true }
func (failingEmbedProvider) ChatReady() bool      { return false }
func (failingEmbedProvider) RerankReady() bool    { return false }
func (failingEmbedProvider) Embed(context.Context, []string) ([][]float32, string, error) {
	return nil, "", errors.New("fixture embedding failure")
}
func (failingEmbedProvider) Chat(context.Context, string, string) (string, error) {
	return "", errors.New("not used")
}
func (failingEmbedProvider) Rerank(context.Context, string, []string) ([]int, error) {
	return nil, errors.New("not used")
}

func researchArchiveFixture(t *testing.T, provider docbase.AIProvider) (*LiveResearch, *researchdata.Store, Site, researchdata.Run) {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	db, err := localdb.Open(t.TempDir() + "/research.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	oldDB := openResearchDB
	openResearchDB = func() (*sql.DB, error) { return db, nil }
	oldAI := loadResearchAIProvider
	loadResearchAIProvider = func() (docbase.AIProvider, error) { return provider, nil }
	t.Cleanup(func() { openResearchDB, loadResearchAIProvider = oldDB, oldAI })

	live := NewLiveResearch()
	store, err := live.storeOrError()
	if err != nil {
		t.Fatal(err)
	}
	site := Site{ID: 1, WorkspaceID: 1, Key: "sc-domain:example.com", Label: "演示"}
	scope := researchdata.Scope{WorkspaceID: 1, SiteKey: site.Key}
	req, _, estimate, err := researchdata.Prepare(scope, researchdata.Input{
		Action: research.ActionRankedKeywords, Target: "example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Begin(t.Context(), scope, req, estimate)
	if err != nil {
		t.Fatal(err)
	}
	result := research.BuildResult(req, research.Outcome{Rows: []map[string]any{
		{"keyword": "existing keyword", "position": 4, "url": "https://example.com/a", "domain": "example.com", "search_volume": 120},
	}, Cost: "0.050000", Currency: "USD"}, time.Now().UTC())
	run, err = store.Finish(t.Context(), scope, run.ID, researchdata.FinishInput{Status: researchdata.StatusSucceeded, Result: result, Terminal: true})
	if err != nil {
		t.Fatal(err)
	}
	return live, store, site, run
}

func TestResearchArchiveWritesLocalVectors(t *testing.T) {
	live, _, site, run := researchArchiveFixture(t, nil)
	updated, err := live.archive(t.Context(), site, run, false)
	if err != nil {
		t.Fatal(err)
	}
	if updated.KBStatus != researchdata.KBStatusLocalOnly || updated.KBDocID == "" {
		t.Fatalf("归档状态错误：%+v", updated)
	}
	if updated.KBVersionNo != 1 {
		t.Fatalf("归档版本错误：%+v", updated)
	}
	db, err := openResearchDB()
	if err != nil {
		t.Fatal(err)
	}
	var kbName, docID string
	if err := db.QueryRow(`SELECT b.name, d.id FROM knowledge_documents d JOIN knowledge_bases b ON b.id=d.kb_id
		WHERE d.source=?`, "research:run:"+run.ID).Scan(&kbName, &docID); err != nil {
		t.Fatalf("研究文档未写入：%v", err)
	}
	if kbName != docbase.ResearchKnowledgeBaseName {
		t.Fatalf("归档到了错误的知识库：%s", kbName)
	}
	var chunksWithVector int
	if err := db.QueryRow(`SELECT COUNT(*) FROM knowledge_chunks c
		JOIN knowledge_documents d ON d.current_version_id=c.version_id
		WHERE d.id=? AND length(c.vector)>0`, docID).Scan(&chunksWithVector); err != nil {
		t.Fatal(err)
	}
	if chunksWithVector == 0 {
		t.Fatal("研究摘要没有本地向量")
	}
	var content string
	if err := db.QueryRow(`SELECT content FROM knowledge_versions v JOIN knowledge_documents d ON d.current_version_id=v.id WHERE d.id=?`, docID).Scan(&content); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, run.ID) || !strings.Contains(content, "existing keyword") {
		t.Fatalf("归档内容缺少运行或结果：%s", content)
	}
}

func TestResearchArchiveFallsBackWhenEmbeddingFails(t *testing.T) {
	live, _, site, run := researchArchiveFixture(t, failingEmbedProvider{})
	updated, err := live.archive(t.Context(), site, run, false)
	if err != nil {
		t.Fatalf("embedding 失败应回退本地向量: %v", err)
	}
	if updated.KBStatus != researchdata.KBStatusLocalOnly || updated.KBDocID == "" {
		t.Fatalf("回退状态错误：%+v", updated)
	}
}

type liveResearchAdapter struct {
	outcome research.Outcome
	err     error
}

func (a liveResearchAdapter) Name() string { return "dataforseo" }
func (a liveResearchAdapter) Run(context.Context, research.Request) (research.Outcome, error) {
	return a.outcome, a.err
}
func (a liveResearchAdapter) Poll(context.Context, research.PollRef) (research.Outcome, error) {
	return research.Outcome{Pending: true}, nil
}

func liveResearchRunFixture(t *testing.T, adapter research.Adapter) (*LiveResearch, Site, *sql.DB) {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	db, err := localdb.Open(t.TempDir() + "/run.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	oldDB, oldAI, oldAdapter := openResearchDB, loadResearchAIProvider, newResearchAdapter
	openResearchDB = func() (*sql.DB, error) { return db, nil }
	loadResearchAIProvider = func() (docbase.AIProvider, error) { return nil, nil }
	newResearchAdapter = func() (research.Adapter, error) { return adapter, nil }
	t.Cleanup(func() { openResearchDB, loadResearchAIProvider, newResearchAdapter = oldDB, oldAI, oldAdapter })
	return NewLiveResearch(), Site{ID: 1, WorkspaceID: 1, Key: "sc-domain:example.com", Label: "演示"}, db
}

func TestLiveResearchRunPersistsAndArchives(t *testing.T) {
	adapter := liveResearchAdapter{outcome: research.Outcome{
		Rows: []map[string]any{{"keyword": "kw", "position": 3, "url": "https://example.com/a", "domain": "example.com"}},
		Cost: "0.020000", Currency: "USD",
	}}
	live, site, db := liveResearchRunFixture(t, adapter)
	run, err := live.Run(t.Context(), site, ResearchDraft{
		Action: research.ActionSerp, Keywords: "kw", Target: "example.com", Country: "us", Device: research.DeviceDesktop,
	})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != researchdata.StatusSucceeded || run.RowsCount != 1 || run.KBStatus != researchdata.KBStatusLocalOnly {
		t.Fatalf("研究运行未正确落库或归档：%+v", run)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM research_rows WHERE workspace_id=1 AND site_key=? AND run_id=?`, site.Key, run.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("研究结果行未保存：%v %d", err, count)
	}
}

func TestLiveResearchTransportFailureStaysUnknown(t *testing.T) {
	adapter := liveResearchAdapter{err: &research.TransportError{Provider: "dataforseo", Err: errors.New("network down")}}
	live, site, _ := liveResearchRunFixture(t, adapter)
	run, err := live.Run(t.Context(), site, ResearchDraft{
		Action: research.ActionSerp, Keywords: "kw", Target: "example.com", Country: "us", Device: research.DeviceDesktop,
	})
	if err == nil {
		t.Fatal("传输失败必须返回错误")
	}
	if run.ID == "" || run.Status != researchdata.StatusUnknown || run.CostActual != "" || strings.Contains(run.Note, "自动重试") == false {
		t.Fatalf("未知结果不诚实：%+v", run)
	}
}

func TestResearchArchiveDoesNotClaimSemanticVectorsForChatOnlyProvider(t *testing.T) {
	live, _, site, run := researchArchiveFixture(t, chatOnlyProvider{})
	updated, err := live.archive(t.Context(), site, run, false)
	if err != nil {
		t.Fatalf("chat-only 配置应正常归档本地向量: %v", err)
	}
	if updated.KBStatus != researchdata.KBStatusLocalOnly {
		t.Fatalf("没有 embedding 时不能宣称语义向量：%+v", updated)
	}
}
