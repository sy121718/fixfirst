package integration_test

import (
	"context"
	"crypto/sha256"
	"math"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/knowledge"
)

// kbFakeEmbedder 是测试用假 embedding 服务：不联网，可注入确定的向量函数。
type kbFakeEmbedder struct {
	spec knowledge.SpaceSpec
	fn   func(string) []float32
}

// Space 返回固定的空间描述，用于验证模型/维数隔离。
func (f *kbFakeEmbedder) Space() knowledge.SpaceSpec { return f.spec }

// Embed 按注入函数逐条生成向量；未注入时使用稳定的词袋向量。
func (f *kbFakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		if f.fn != nil {
			out[i] = f.fn(text)
		} else {
			out[i] = kbBagVector(f.spec.Model, text, f.spec.Dimensions)
		}
	}
	return out, nil
}

// kbDefaultSpec 构造测试用的完整空间描述。
func kbDefaultSpec(model string, dim int) knowledge.SpaceSpec {
	return knowledge.SpaceSpec{
		Provider:      "fake",
		Model:         model,
		Revision:      "rev-1",
		Dimensions:    dim,
		Distance:      "cosine",
		Normalization: "none",
	}
}

// kbBagVector 生成稳定的词袋向量：共享词/二元组越多，余弦越高。
func kbBagVector(model, text string, dim int) []float32 {
	out := make([]float32, dim)
	add := func(token string) {
		sum := sha256.Sum256([]byte(model + "\x00" + token))
		for i := 0; i < dim; i++ {
			out[i] += float32(int(sum[i%len(sum)])-128) / 128
		}
	}
	for _, token := range kbTokens(text) {
		add(token)
	}
	var norm float64
	for _, v := range out {
		norm += float64(v * v)
	}
	if norm > 0 {
		n := float32(math.Sqrt(norm))
		for i := range out {
			out[i] /= n
		}
	}
	return out
}

// kbTokens 把文本拆成空白词与中文二元组，避免中文只靠整句。
func kbTokens(text string) []string {
	lower := strings.ToLower(text)
	fields := strings.Fields(lower)
	tokens := make([]string, 0, len(fields)*4)
	tokens = append(tokens, fields...)
	runes := []rune(lower)
	for i := 0; i+1 < len(runes); i++ {
		a, b := runes[i], runes[i+1]
		if a < 128 && b < 128 {
			continue
		}
		if a == ' ' || b == ' ' {
			continue
		}
		tokens = append(tokens, string(runes[i:i+2]))
	}
	return tokens
}

// kbAxisVector 生成第 axis 根轴上的单位向量。
func kbAxisVector(axis, dim int) []float32 {
	vec := make([]float32, dim)
	if axis >= 0 && axis < dim {
		vec[axis] = 1
	}
	return vec
}

// kbIngest 调用导入并断言成功。
func kbIngest(t *testing.T, eng *knowledge.Engine, scope contracts.Scope, src knowledge.Source) knowledge.DocumentVersion {
	t.Helper()
	version, err := eng.Ingest(context.Background(), scope, src)
	if err != nil {
		t.Fatalf("导入资料 %q 失败: %v", src.Key, err)
	}
	if version.VersionID <= 0 || version.DocumentID <= 0 {
		t.Fatalf("导入返回非法版本: %+v", version)
	}
	return version
}

// kbRetrieve 调用检索并断言成功。
func kbRetrieve(t *testing.T, eng *knowledge.Engine, scope contracts.Scope, query knowledge.Query) []knowledge.Citation {
	t.Helper()
	citations, err := eng.Retrieve(context.Background(), scope, query)
	if err != nil {
		t.Fatalf("检索 %q 失败: %v", query.Text, err)
	}
	return citations
}

// kbEmbedAll 反复处理异步 embedding 队列，直到没有待处理项。
func kbEmbedAll(t *testing.T, eng *knowledge.Engine, scope contracts.Scope) int {
	t.Helper()
	total := 0
	for i := 0; i < 20; i++ {
		n, err := eng.EmbedPending(context.Background(), scope, 50)
		if err != nil {
			t.Fatalf("处理 embedding 队列失败: %v", err)
		}
		total += n
		if n == 0 {
			break
		}
	}
	return total
}

// kbLatestRunMode 读取最近一次检索记录的模式。
func kbLatestRunMode(t *testing.T, ws, site int64) string {
	t.Helper()
	var mode string
	if err := testAdmin.QueryRow(context.Background(), `
		SELECT mode FROM retrieval_runs
		WHERE workspace_id = $1 AND site_id = $2
		ORDER BY id DESC LIMIT 1
	`, ws, site).Scan(&mode); err != nil {
		t.Fatalf("读取检索模式失败: %v", err)
	}
	return mode
}

// kbCountRows 执行固定表的计数查询。
func kbCountRows(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := testAdmin.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("计数查询失败: %v", err)
	}
	return n
}

// kbCitationDocIDs 提取引用中的文档 ID 集合。
func kbCitationDocIDs(citations []knowledge.Citation) map[int64]bool {
	ids := make(map[int64]bool, len(citations))
	for _, citation := range citations {
		ids[citation.DocumentID] = true
	}
	return ids
}

// TestNoEmbeddingStillPersists 验证无 embedding 服务时原文与结论仍持久化且可按关键词检索。
func TestNoEmbeddingStillPersists(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "kb-noembed")
	scope := siteScope(ws, site)
	eng := knowledge.New(testStore, nil)

	content := "本站点的中文索引指南：搜索引擎优化需要中文分词与召回。"
	version := kbIngest(t, eng, scope, knowledge.Source{
		Key:     "cn-guide",
		Title:   "中文索引指南",
		DocType: "research",
		Content: content,
	})
	if version.ChunkCount <= 0 {
		t.Fatalf("导入后分块数为 %d，期望至少 1", version.ChunkCount)
	}
	var stored string
	if err := testAdmin.QueryRow(context.Background(),
		`SELECT content FROM document_versions WHERE id = $1`, version.VersionID,
	).Scan(&stored); err != nil {
		t.Fatalf("读取原文失败: %v", err)
	}
	if stored != content {
		t.Fatalf("原文不一致: %q", stored)
	}

	citations := kbRetrieve(t, eng, scope, knowledge.Query{Text: "中文分词", Limit: 5})
	if len(citations) == 0 {
		t.Fatalf("无 embedding 时关键词检索应有结果")
	}
	if citations[0].Kind != "document" || citations[0].DocumentVersionID != version.VersionID {
		t.Fatalf("关键词引用不符: %+v", citations[0])
	}
	if mode := kbLatestRunMode(t, ws, site); mode != "keyword_only" {
		t.Fatalf("无 embedding 时检索模式 = %q，期望 keyword_only", mode)
	}

	body := "已确认：本站的中文索引由 GSC 快照决定，不依赖 Sitemap 回填。"
	if err := eng.RecordConclusion(context.Background(), scope, "node-noembed", knowledge.Conclusion{
		Kind:  "intent-result",
		State: "succeeded",
		Body:  body,
	}); err != nil {
		t.Fatalf("无 embedding 时记录结论失败: %v", err)
	}
	if n := kbCountRows(t,
		`SELECT count(*) FROM conclusions WHERE workspace_id = $1 AND site_id = $2`, ws, site,
	); n != 1 {
		t.Fatalf("结论持久化条数 = %d，期望 1", n)
	}
	conclusions := kbRetrieve(t, eng, scope, knowledge.Query{Text: "GSC 快照", Limit: 5})
	if len(conclusions) == 0 || conclusions[0].Kind != "conclusion" {
		t.Fatalf("无 embedding 时结论应可按关键词召回: %+v", conclusions)
	}
	if n := kbCountRows(t, `SELECT count(*) FROM outbox WHERE published_at IS NULL`); n < 2 {
		t.Fatalf("无 embedding 时仍应为原文与结论保留待补队列，实际 %d", n)
	}
}

// TestConclusionIdempotent 验证重复终态写入与重复向量补算均幂等。
func TestConclusionIdempotent(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "kb-conclusion-idem")
	scope := siteScope(ws, site)
	eng := knowledge.New(testStore, &kbFakeEmbedder{spec: kbDefaultSpec("model-a", 8)})

	first := knowledge.Conclusion{Kind: "intent-result", State: "succeeded", Body: "结论：页面 A 的标题过短。"}
	for i := 0; i < 2; i++ {
		if err := eng.RecordConclusion(context.Background(), scope, "node-1", first); err != nil {
			t.Fatalf("第 %d 次记录结论失败: %v", i+1, err)
		}
	}
	if n := kbCountRows(t,
		`SELECT count(*) FROM conclusions WHERE workspace_id = $1 AND site_id = $2`, ws, site,
	); n != 1 {
		t.Fatalf("重复结论条数 = %d，期望 1", n)
	}

	second := knowledge.Conclusion{Kind: "intent-result", State: "succeeded", Body: "结论：页面 B 缺少内链。"}
	if err := eng.RecordConclusion(context.Background(), scope, "node-1", second); err != nil {
		t.Fatalf("记录不同结论失败: %v", err)
	}
	if n := kbCountRows(t,
		`SELECT count(*) FROM conclusions WHERE workspace_id = $1 AND site_id = $2`, ws, site,
	); n != 2 {
		t.Fatalf("不同结论条数 = %d，期望 2", n)
	}

	third := knowledge.Conclusion{Kind: "note", State: "blocked", Body: "结论：抓取被 robots 阻断。"}
	for i := 0; i < 2; i++ {
		if err := eng.RecordConclusion(context.Background(), scope, "", third); err != nil {
			t.Fatalf("空节点结论第 %d 次写入失败: %v", i+1, err)
		}
	}
	if n := kbCountRows(t,
		`SELECT count(*) FROM conclusions WHERE workspace_id = $1 AND site_id = $2`, ws, site,
	); n != 3 {
		t.Fatalf("含空节点结论条数 = %d，期望 3", n)
	}

	kbEmbedAll(t, eng, scope)
	kbEmbedAll(t, eng, scope)
	if n := kbCountRows(t,
		`SELECT count(*) FROM memories WHERE workspace_id = $1 AND site_id = $2`, ws, site,
	); n != 3 {
		t.Fatalf("重复补算后记忆条数 = %d，期望 3", n)
	}
	citations := kbRetrieve(t, eng, scope, knowledge.Query{Text: "标题过短", Limit: 5})
	if len(citations) == 0 || citations[0].Kind != "conclusion" {
		t.Fatalf("结论应可召回: %+v", citations)
	}
}

// TestCrossSiteRecall 验证资料与结论的召回严格按站点隔离，含向量路径。
func TestCrossSiteRecall(t *testing.T) {
	resetDB(t)
	wsA, siteA := seedSite(t, "kb-cross-a")
	wsB, siteB := seedSite(t, "kb-cross-b")
	scopeA := siteScope(wsA, siteA)
	scopeB := siteScope(wsB, siteB)
	eng := knowledge.New(testStore, &kbFakeEmbedder{spec: kbDefaultSpec("model-cross", 8)})

	content := "共享的中文知识：内部链接审计需要检查孤岛页面。"
	verA := kbIngest(t, eng, scopeA, knowledge.Source{Key: "shared", Title: "A 站资料", Content: content})
	verB := kbIngest(t, eng, scopeB, knowledge.Source{Key: "shared", Title: "B 站资料", Content: content})
	kbEmbedAll(t, eng, scopeA)
	kbEmbedAll(t, eng, scopeB)

	citesA := kbRetrieve(t, eng, scopeA, knowledge.Query{Text: "内部链接", Limit: 10})
	citesB := kbRetrieve(t, eng, scopeB, knowledge.Query{Text: "内部链接", Limit: 10})
	if len(citesA) == 0 || len(citesB) == 0 {
		t.Fatalf("两站均应命中自身资料: A=%d B=%d", len(citesA), len(citesB))
	}
	for _, citation := range citesA {
		if citation.DocumentID != verA.DocumentID {
			t.Fatalf("A 站检索泄漏文档 %d（期望 %d）", citation.DocumentID, verA.DocumentID)
		}
	}
	for _, citation := range citesB {
		if citation.DocumentID != verB.DocumentID {
			t.Fatalf("B 站检索泄漏文档 %d（期望 %d）", citation.DocumentID, verB.DocumentID)
		}
	}

	for _, scope := range []contracts.Scope{scopeA, scopeB} {
		if err := eng.RecordConclusion(context.Background(), scope, "node-shared", knowledge.Conclusion{
			Kind:  "intent-result",
			State: "succeeded",
			Body:  "结论：孤岛页面优先补内链，站点不得跨域共享。",
		}); err != nil {
			t.Fatalf("记录站点结论失败: %v", err)
		}
	}
	kbEmbedAll(t, eng, scopeA)
	kbEmbedAll(t, eng, scopeB)

	notesA := kbRetrieve(t, eng, scopeA, knowledge.Query{Text: "孤岛页面", Limit: 10})
	notesB := kbRetrieve(t, eng, scopeB, knowledge.Query{Text: "孤岛页面", Limit: 10})
	if len(notesA) == 0 || len(notesB) == 0 {
		t.Fatalf("两站结论均应命中: A=%d B=%d", len(notesA), len(notesB))
	}
	for _, citation := range notesA {
		if citation.WorkspaceID != wsA || citation.SiteID != siteA {
			t.Fatalf("A 站引用带错作用域: %+v", citation)
		}
	}
	for _, citation := range notesB {
		if citation.WorkspaceID != wsB || citation.SiteID != siteB {
			t.Fatalf("B 站引用带错作用域: %+v", citation)
		}
	}
}

// TestEmbeddingSpaceIsolation 验证同维数不同模型的空间不混算，且模型不匹配时降级。
func TestEmbeddingSpaceIsolation(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "kb-space")
	scope := siteScope(ws, site)

	specA := kbDefaultSpec("model-a", 4)
	specB := kbDefaultSpec("model-b", 4)
	embA := &kbFakeEmbedder{spec: specA, fn: func(text string) []float32 {
		if strings.Contains(text, "隔离") {
			return kbAxisVector(0, 4)
		}
		return kbAxisVector(1, 4)
	}}
	embB := &kbFakeEmbedder{spec: specB, fn: func(text string) []float32 {
		if strings.Contains(text, "隔离") {
			return kbAxisVector(1, 4)
		}
		return kbAxisVector(0, 4)
	}}
	engA := knowledge.New(testStore, embA)
	engB := knowledge.New(testStore, embB)

	version := kbIngest(t, engA, scope, knowledge.Source{
		Key:     "space-doc",
		Title:   "空间隔离",
		Content: "隔离测试：站点私有资料不能跨模型混算。",
	})
	spaceA, err := engA.EnsureSpace(context.Background(), scope)
	if err != nil {
		t.Fatalf("创建空间 A 失败: %v", err)
	}
	kbEmbedAll(t, engA, scope)
	spaceB, err := engB.EnsureSpace(context.Background(), scope)
	if err != nil {
		t.Fatalf("创建空间 B 失败: %v", err)
	}
	if spaceA == spaceB {
		t.Fatalf("不同模型不应复用同一空间: %d", spaceA)
	}
	if _, err := engB.Reindex(context.Background(), scope, version.DocumentID); err != nil {
		t.Fatalf("空间 B 重建失败: %v", err)
	}

	if n := kbCountRows(t, `SELECT count(*) FROM chunk_embeddings WHERE space_id = $1`, spaceA); n != version.ChunkCount {
		t.Fatalf("空间 A 向量数 = %d，期望 %d", n, version.ChunkCount)
	}
	if n := kbCountRows(t, `SELECT count(*) FROM chunk_embeddings WHERE space_id = $1`, spaceB); n != version.ChunkCount {
		t.Fatalf("空间 B 向量数 = %d，期望 %d", n, version.ChunkCount)
	}

	citesA := kbRetrieve(t, engA, scope, knowledge.Query{Text: "隔离", Limit: 5, SpaceID: spaceA})
	if len(citesA) == 0 {
		t.Fatalf("空间 A 应有结果")
	}
	if citesA[0].Source != "vector" || citesA[0].Score < 0.99 {
		t.Fatalf("空间 A 应使用自身向量: %+v", citesA[0])
	}
	citesB := kbRetrieve(t, engB, scope, knowledge.Query{Text: "隔离", Limit: 5, SpaceID: spaceB})
	if len(citesB) == 0 {
		t.Fatalf("空间 B 应有结果")
	}
	if citesB[0].Source != "vector" || citesB[0].Score < 0.99 {
		t.Fatalf("空间 B 应使用自身向量: %+v", citesB[0])
	}

	// 用模型 A 查询空间 B：模型不匹配，必须降级为关键词，不得混算向量。
	mixed := kbRetrieve(t, engA, scope, knowledge.Query{Text: "隔离", Limit: 5, SpaceID: spaceB})
	for _, citation := range mixed {
		if citation.Source == "vector" {
			t.Fatalf("模型 A 不得在空间 B 上做向量检索: %+v", citation)
		}
	}
	if mode := kbLatestRunMode(t, ws, site); mode != "keyword_only" {
		t.Fatalf("模型不匹配时模式 = %q，期望 keyword_only", mode)
	}
}

// TestDeletedSourceInvisible 验证删除文档或收紧可见范围后立即失去检索可见性。
func TestDeletedSourceInvisible(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "kb-deleted")
	scope := siteScope(ws, site)
	eng := knowledge.New(testStore, &kbFakeEmbedder{spec: kbDefaultSpec("model-del", 8)})

	doomed := kbIngest(t, eng, scope, knowledge.Source{
		Key:     "doomed",
		Title:   "旧价格页",
		Content: "删除测试：旧价格页已被废弃，不应再被召回。",
	})
	restricted := kbIngest(t, eng, scope, knowledge.Source{
		Key:     "restricted",
		Title:   "内部策略",
		Content: "权限测试：内部策略页面仅供站点管理员查看。",
	})
	kbEmbedAll(t, eng, scope)

	if cites := kbRetrieve(t, eng, scope, knowledge.Query{Text: "删除测试", Limit: 5}); len(cites) == 0 {
		t.Fatalf("删除前应能命中")
	}
	if cites := kbRetrieve(t, eng, scope, knowledge.Query{Text: "权限测试", Limit: 5}); len(cites) == 0 {
		t.Fatalf("收紧前应能命中")
	}

	if err := eng.DeleteDocument(context.Background(), scope, doomed.DocumentID); err != nil {
		t.Fatalf("删除文档失败: %v", err)
	}
	if cites := kbRetrieve(t, eng, scope, knowledge.Query{Text: "删除测试", Limit: 5}); len(cites) != 0 {
		t.Fatalf("删除后仍被召回 %d 条", len(cites))
	}
	if n := kbCountRows(t, `SELECT count(*) FROM chunk_embeddings WHERE workspace_id = $1 AND site_id = $2`, ws, site); n == 0 {
		t.Fatalf("删除后向量记录应保留（仅检索不可见）")
	}

	if err := eng.SetVisibility(context.Background(), scope, restricted.DocumentID, "restricted"); err != nil {
		t.Fatalf("收紧可见范围失败: %v", err)
	}
	if cites := kbRetrieve(t, eng, scope, knowledge.Query{Text: "权限测试", Limit: 5}); len(cites) != 0 {
		t.Fatalf("权限收紧后仍被召回 %d 条", len(cites))
	}

	if err := eng.SetVisibility(context.Background(), scope, restricted.DocumentID, "site"); err != nil {
		t.Fatalf("恢复可见范围失败: %v", err)
	}
	if cites := kbRetrieve(t, eng, scope, knowledge.Query{Text: "权限测试", Limit: 5}); len(cites) == 0 {
		t.Fatalf("恢复可见后应重新命中")
	}
}

// TestChineseKeywordSearch 用 30 个中文固定问题验证关键词检索可命中。
func TestChineseKeywordSearch(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "kb-chinese")
	scope := siteScope(ws, site)
	eng := knowledge.New(testStore, nil)

	docs := []struct {
		key     string
		content string
	}{
		{"cn-guide", "中文搜索引擎优化指南：关键词研究应从搜索意图出发。"},
		{"cn-index", "索引覆盖诊断：Google Search Console 页面索引报告需要证据。"},
		{"cn-content", "内容优化清单：标题、描述、内链与结构化数据。"},
		{"cn-links", "内链审计：孤岛页面与锚文本分布。"},
		{"cn-local", "本地 SEO：Google 商家资料与地图排名。"},
		{"cn-crawl", "抓取预算：服务器响应时间与 robots 规则。"},
	}
	ids := make(map[string]int64, len(docs))
	for _, doc := range docs {
		version := kbIngest(t, eng, scope, knowledge.Source{Key: doc.key, Title: doc.key, Content: doc.content})
		ids[doc.key] = version.DocumentID
	}

	queries := []struct{ query, key string }{
		{"中文搜索", "cn-guide"}, {"搜索引擎", "cn-guide"}, {"搜索意图", "cn-guide"},
		{"关键词研究", "cn-guide"}, {"索引覆盖", "cn-index"}, {"页面索引", "cn-index"},
		{"页面索引报告", "cn-index"}, {"索引报告", "cn-index"}, {"内容优化", "cn-content"},
		{"结构化数据", "cn-content"}, {"内链审计", "cn-links"}, {"孤岛页面", "cn-links"},
		{"锚文本", "cn-links"}, {"本地", "cn-local"}, {"商家资料", "cn-local"},
		{"地图排名", "cn-local"}, {"抓取预算", "cn-crawl"}, {"服务器响应时间", "cn-crawl"},
		{"robots", "cn-crawl"}, {"标题", "cn-content"}, {"描述", "cn-content"},
		{"证据", "cn-index"}, {"指南", "cn-guide"}, {"出发", "cn-guide"},
		{"清单", "cn-content"}, {"分布", "cn-links"}, {"规则", "cn-crawl"},
		{"时间", "cn-crawl"}, {"页面", "cn-index"}, {"报告", "cn-index"},
	}
	if len(queries) != 30 {
		t.Fatalf("固定中文问题数 = %d，期望 30", len(queries))
	}
	passed := 0
	for _, item := range queries {
		citations := kbRetrieve(t, eng, scope, knowledge.Query{Text: item.query, Limit: 10})
		if len(citations) == 0 {
			t.Errorf("中文查询 %q 未命中", item.query)
			continue
		}
		found := false
		for _, citation := range citations {
			if citation.DocumentID == ids[item.key] {
				found = true
				break
			}
			if citation.SiteID != site || citation.WorkspaceID != ws {
				t.Fatalf("中文查询 %q 越站泄漏: %+v", item.query, citation)
			}
		}
		if !found {
			t.Errorf("中文查询 %q 未命中期望文档 %s", item.query, item.key)
			continue
		}
		passed++
	}
	if passed != 30 {
		t.Fatalf("中文关键词检索通过 %d/30", passed)
	}
}

// TestCitationVersion 验证引用绑定最新 document_version、chunk 与原文位置。
func TestCitationVersion(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "kb-version")
	scope := siteScope(ws, site)
	eng := knowledge.New(testStore, nil)

	v1 := kbIngest(t, eng, scope, knowledge.Source{Key: "guide", Title: "指南", Content: "版本一：旧标题与旧描述。"})
	if v1.VersionNo != 1 {
		t.Fatalf("首个版本号 = %d，期望 1", v1.VersionNo)
	}
	c1 := kbRetrieve(t, eng, scope, knowledge.Query{Text: "旧标题", Limit: 5})
	if len(c1) == 0 {
		t.Fatalf("版本一应可命中")
	}
	if c1[0].DocumentVersionID != v1.VersionID || c1[0].VersionNo != 1 || c1[0].ChunkID <= 0 {
		t.Fatalf("版本一引用不符: %+v", c1[0])
	}

	v2 := kbIngest(t, eng, scope, knowledge.Source{Key: "guide", Title: "指南", Content: "版本二：新标题与更新描述。"})
	if v2.VersionNo != 2 || v2.VersionID == v1.VersionID {
		t.Fatalf("第二版本不符: %+v", v2)
	}
	c2 := kbRetrieve(t, eng, scope, knowledge.Query{Text: "新标题", Limit: 5})
	if len(c2) == 0 {
		t.Fatalf("版本二应可命中")
	}
	if c2[0].DocumentVersionID != v2.VersionID || c2[0].VersionNo != 2 {
		t.Fatalf("版本二引用不符: %+v", c2[0])
	}
	if old := kbRetrieve(t, eng, scope, knowledge.Query{Text: "旧标题", Limit: 5}); len(old) != 0 {
		t.Fatalf("旧版本不应再被召回 %d 条", len(old))
	}

	var chunkContent, full string
	var start, end int
	if err := testAdmin.QueryRow(context.Background(), `
		SELECT content, start_offset, end_offset FROM chunks WHERE id = $1
	`, c2[0].ChunkID).Scan(&chunkContent, &start, &end); err != nil {
		t.Fatalf("读取分块失败: %v", err)
	}
	if err := testAdmin.QueryRow(context.Background(),
		`SELECT content FROM document_versions WHERE id = $1`, v2.VersionID,
	).Scan(&full); err != nil {
		t.Fatalf("读取版本原文失败: %v", err)
	}
	if start < 0 || end > len(full) || start >= end || full[start:end] != chunkContent {
		t.Fatalf("分块原文位置不符: [%d:%d] %q vs %q", start, end, full, chunkContent)
	}
	if !strings.Contains(chunkContent, "新标题") {
		t.Fatalf("分块内容缺少查询词: %q", chunkContent)
	}
	if c2[0].Snippet == "" {
		t.Fatalf("引用缺少片段")
	}

	if n := kbCountRows(t,
		`SELECT count(*) FROM document_versions WHERE document_id = $1`, v2.DocumentID,
	); n != 2 {
		t.Fatalf("历史版本数 = %d，期望 2（旧版本保留）", n)
	}

	dup := kbIngest(t, eng, scope, knowledge.Source{Key: "guide", Title: "指南", Content: "版本二：新标题与更新描述。"})
	if dup.VersionID != v2.VersionID || !dup.Deduplicated {
		t.Fatalf("重复导入应幂等返回同一版本: %+v", dup)
	}
}

// TestModelChangeReindex 验证换模型建新空间、旧空间保留可回滚、重建幂等。
func TestModelChangeReindex(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "kb-reindex")
	scope := siteScope(ws, site)

	engA := knowledge.New(testStore, &kbFakeEmbedder{spec: kbDefaultSpec("model-a", 8)})
	version := kbIngest(t, engA, scope, knowledge.Source{
		Key:     "reindex-doc",
		Title:   "模型重建",
		Content: "模型重建：语义检索需要固定空间，换模型后建立新索引并保留回滚。",
	})
	spaceA, err := engA.EnsureSpace(context.Background(), scope)
	if err != nil {
		t.Fatalf("创建空间 A 失败: %v", err)
	}
	kbEmbedAll(t, engA, scope)

	engB := knowledge.New(testStore, &kbFakeEmbedder{spec: kbDefaultSpec("model-b", 8)})
	spaceB, err := engB.EnsureSpace(context.Background(), scope)
	if err != nil {
		t.Fatalf("创建空间 B 失败: %v", err)
	}
	if spaceA == spaceB {
		t.Fatalf("换模型应创建新空间")
	}
	reindexed, err := engB.Reindex(context.Background(), scope, version.DocumentID)
	if err != nil {
		t.Fatalf("重建失败: %v", err)
	}
	if reindexed != version.ChunkCount {
		t.Fatalf("重建分块数 = %d，期望 %d", reindexed, version.ChunkCount)
	}
	if n := kbCountRows(t, `SELECT count(*) FROM chunk_embeddings WHERE space_id = $1`, spaceA); n != version.ChunkCount {
		t.Fatalf("旧空间向量被破坏: %d/%d", n, version.ChunkCount)
	}
	if n := kbCountRows(t, `SELECT count(*) FROM chunk_embeddings WHERE space_id = $1`, spaceB); n != version.ChunkCount {
		t.Fatalf("新空间向量数 = %d，期望 %d", n, version.ChunkCount)
	}
	var statusA, statusB string
	if err := testAdmin.QueryRow(context.Background(), `
		SELECT (SELECT status FROM embedding_spaces WHERE id = $1),
		       (SELECT status FROM embedding_spaces WHERE id = $2)
	`, spaceA, spaceB).Scan(&statusA, &statusB); err != nil {
		t.Fatalf("读取空间状态失败: %v", err)
	}
	if statusA != "inactive" || statusB != "active" {
		t.Fatalf("空间状态 A=%s B=%s，期望 inactive/active", statusA, statusB)
	}

	// 默认检索应使用新模型空间。
	citesB := kbRetrieve(t, engB, scope, knowledge.Query{Text: "模型重建", Limit: 5})
	if len(citesB) == 0 || citesB[0].Source != "vector" {
		t.Fatalf("换模型后默认检索应使用新空间向量: %+v", citesB)
	}

	// 重建幂等：重复重建不增加向量。
	if _, err := engB.Reindex(context.Background(), scope, version.DocumentID); err != nil {
		t.Fatalf("重复重建失败: %v", err)
	}
	if n := kbCountRows(t, `SELECT count(*) FROM chunk_embeddings WHERE space_id = $1`, spaceB); n != version.ChunkCount {
		t.Fatalf("重复重建后向量数 = %d，期望 %d", n, version.ChunkCount)
	}

	// 回滚到旧空间后，仍可检索且数据完整。
	if err := engA.SetActiveSpace(context.Background(), scope, spaceA); err != nil {
		t.Fatalf("回滚空间失败: %v", err)
	}
	citesA := kbRetrieve(t, engA, scope, knowledge.Query{Text: "模型重建", Limit: 5})
	if len(citesA) == 0 || citesA[0].Source != "vector" {
		t.Fatalf("回滚后应使用旧空间向量: %+v", citesA)
	}
	if n := kbCountRows(t, `SELECT count(*) FROM chunk_embeddings WHERE space_id = $1`, spaceA); n != version.ChunkCount {
		t.Fatalf("回滚后旧空间数据不完整: %d/%d", n, version.ChunkCount)
	}
}
