package articlelib

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/skills"
)

func testRules(t *testing.T, market, industry string) skills.Rules {
	t.Helper()
	root := filepath.Join(t.TempDir(), "content-auditor")
	redlines := filepath.Join(root, "references", "market-redlines")
	must(t, os.MkdirAll(redlines, 0o755))
	must(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: content-auditor\ndescription: test\nversion: 3.0.0\n---\n# Auditor\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(redlines, "common.json"), []byte(`[{"rule_id":"common-zh-fake","scope":"vape","pattern":"包治百病","reason":"禁止夸大宣传"}]`), 0o644))
	must(t, os.WriteFile(filepath.Join(redlines, "common-en.json"), []byte(`[{"rule_id":"common-en-safe","scope":"vape","pattern":"(?<!not\\s)\\b100% safe\\b","negation_exempt":true,"reason":"no absolute safety claim"}]`), 0o644))
	must(t, os.WriteFile(filepath.Join(redlines, "ymyl-scope.json"), []byte(`{"patterns":[{"rule_id":"ymyl-en-cessation","pattern":"\\bquit smoking\\b","reason":"clinical YMYL"}]}`), 0o644))
	must(t, os.WriteFile(filepath.Join(redlines, "AU.json"), []byte(`[{"rule_id":"au-en-disposable","scope":"vape","pattern":"\\bdisposable vapes are legal\\b","negation_exempt":true,"reason":"AU bans disposables"}]`), 0o644))
	must(t, os.WriteFile(filepath.Join(redlines, "NZ.json"), []byte(`[{"rule_id":"nz-en-disposable","scope":"vape","pattern":"\\bdisposable vapes are legal\\b","negation_exempt":true,"reason":"NZ bans disposables"}]`), 0o644))
	pkg, err := skills.NewLoader().Load(root)
	must(t, err)
	rules, err := skills.LoadRules(pkg, market, industry)
	must(t, err)
	return rules
}

func passReview(reviewer string) EditorialReview {
	checks := map[string]string{}
	for _, c := range ReviewChecks() {
		checks[c] = "已核验通过，符合目标站规范与事实依据。"
	}
	return EditorialReview{Reviewer: reviewer, Verdict: "pass", Checks: checks}
}

func testPolicy(t *testing.T, site, market, industry string) SitePolicy {
	t.Helper()
	siteKey, err := NormalizeSiteKey(site)
	must(t, err)
	base := siteKey
	if domain, ok := strings.CutPrefix(siteKey, "sc-domain:"); ok {
		base = "https://" + domain + "/"
	}
	return SitePolicy{
		SiteKey:    siteKey,
		BaseURL:    base,
		Market:     market,
		Industry:   industry,
		StyleGuide: "factual",
		Rules:      testRules(t, market, industry),
		VerifyLink: func(context.Context, string) error { return nil },
	}
}

func testStore(t *testing.T) (*Store, string, Article) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workspace.db")
	db, err := localdb.Open(path)
	must(t, err)
	t.Cleanup(func() { db.Close() })
	s := NewStore(db)
	a, err := s.CreateArticle(t.Context(), Article{WorkspaceID: 1, Title: "测试稿", Slug: "test-post", Format: "technical_explainer", BodyHTML: "<p>正文</p>"})
	must(t, err)
	policy := testPolicy(t, "https://example.com/", "AU", "hardware")
	must(t, s.ReviewBase(t.Context(), a, policy, nil, "writer-1", passReview("auditor-1")))
	a, err = s.GetArticle(t.Context(), a.WorkspaceID, a.ID)
	must(t, err)
	return s, path, a
}

func testTarget(t *testing.T, s *Store, a Article, site string) (string, ApprovalSnapshot) {
	t.Helper()
	ctx := t.Context()
	policy := testPolicy(t, site, "AU", "hardware")
	cfg := `{"base_url":"` + policy.BaseURL + `","yoast_writable":false}`
	c, err := s.SaveChannel(ctx, Channel{SiteKey: site, Kind: "wordpress", Name: "测试渠道", ConfigJSON: cfg, CredentialRef: "publish-secret-ref", Enabled: true})
	must(t, err)
	target, err := s.CreateTarget(ctx, a.ID, c.SiteKey, c.ID, "")
	must(t, err)
	rev := passReview("auditor-2")
	prepared, err := s.PrepareTarget(ctx, a.WorkspaceID, target, "draft", "writer-1", TargetDraft{PrimaryCanonical: "https://example.com/test-post"}, policy, nil, &rev)
	must(t, err)
	if !prepared.ApprovalReady {
		t.Fatalf("目标稿未就绪: blockers=%v hits=%v", prepared.Gate.Blockers, prepared.Gate.RuleHits)
	}
	return target, prepared.Snapshot
}

func TestApprovalVersionAndConcurrentClaim(t *testing.T) {
	ctx := t.Context()
	s, path, a := testStore(t)
	target, snapshot := testTarget(t, s, a, "https://example.com")
	other, _ := testTarget(t, s, a, "sc-domain:other.example")
	if target == other {
		t.Fatal("两个站点不应共享目标")
	}
	first, err := s.ApproveTarget(ctx, target, "", snapshot)
	must(t, err)
	must(t, s.RevokeApproval(ctx, target, first))
	second, err := s.ApproveTarget(ctx, target, "", snapshot)
	must(t, err)
	if first == second {
		t.Fatal("重批复用了旧审批版本")
	}
	_, err = s.ClaimApproval(ctx, target, first, "old-worker")
	wantConflict(t, err)

	otherPool, err := localdb.Open(path)
	must(t, err)
	defer otherPool.Close()
	reader, err := localdb.OpenReadOnly(path)
	must(t, err)
	defer reader.Close()
	race(t, ctx, s, NewStore(otherPool), func(ctx context.Context, s *Store) error {
		claim, err := s.ClaimApproval(ctx, target, second, "worker")
		if err == nil && (claim.IdempotencyKey == "" || claim.Snapshot.ChannelID != snapshot.ChannelID || string(claim.Snapshot.Request) != string(snapshot.Request)) {
			return errors.New("未返回已确认的请求快照和幂等键")
		}
		return err
	}, func() {
		if _, err := NewStore(reader).GetArticle(ctx, a.WorkspaceID, a.ID); err != nil {
			t.Error(err)
		}
	})
	must(t, NewStore(otherPool).RecoverPublishing(ctx, "worker"))
	var status, key string
	must(t, reader.QueryRow(`SELECT status,idempotency_key FROM publish_targets WHERE id=?`, target).Scan(&status, &key))
	if status != "unknown" || key == "" {
		t.Fatalf("恢复状态 = %q, 幂等键为空 = %v", status, key == "")
	}
	_, err = s.ClaimApproval(ctx, target, second, "worker-2")
	wantConflict(t, err)
}

func TestEditMarksVariantStaleAndRevokesOnlyUnclaimed(t *testing.T) {
	ctx := t.Context()
	s, _, a := testStore(t)
	target, snapshot := testTarget(t, s, a, "https://example.com")
	inProgress, second := testTarget(t, s, a, "https://other.example")
	_, err := s.db.Exec(`INSERT INTO article_variants (id,article_id,site_key,version,body_html,variant_sha256,rendered_sha256,source,base_sha256,created_at,status) VALUES ('v',?,?,99,'正文','src','html','manual',?,0,'approved')`, a.ID, snapshot.SiteKey, a.BaseSHA256)
	must(t, err)
	id, err := s.ApproveTarget(ctx, target, "", snapshot)
	must(t, err)
	inProgressID, err := s.ApproveTarget(ctx, inProgress, "", second)
	must(t, err)
	_, err = s.ClaimApproval(ctx, inProgress, inProgressID, "active")
	must(t, err)
	a.Slug = "new-slug"
	must(t, s.EditArticle(ctx, a))
	a.Title = "旧窗口保存"
	wantConflict(t, s.EditArticle(ctx, a))
	_, err = s.ApproveTarget(ctx, target, "", snapshot)
	wantConflict(t, err)
	_, err = s.ClaimApproval(ctx, target, id, "old")
	wantConflict(t, err)
	var variantStatus, publishStatus, approvalID string
	must(t, s.db.QueryRow(`SELECT status FROM article_variants WHERE id='v'`).Scan(&variantStatus))
	must(t, s.db.QueryRow(`SELECT status,approval_id FROM publish_targets WHERE id=?`, inProgress).Scan(&publishStatus, &approvalID))
	if variantStatus != "stale" || publishStatus != "publishing" || approvalID != inProgressID {
		t.Fatalf("变体=%s，发布=%s，审批是否保留=%v", variantStatus, publishStatus, approvalID == inProgressID)
	}
}

func TestStageRecoveryAndCommit(t *testing.T) {
	ctx := t.Context()
	s, path, a := testStore(t)
	run, err := s.StartRun(ctx, a.ID)
	must(t, err)
	pool, err := localdb.Open(path)
	must(t, err)
	defer pool.Close()
	recovered := NewStore(pool)
	race(t, ctx, s, recovered, func(ctx context.Context, s *Store) error {
		_, err := s.ClaimStage(ctx, run, "topic", 0, "sha", "first")
		return err
	}, nil)
	must(t, recovered.RecoverStages(ctx, "first"))
	claim, err := recovered.ClaimStage(ctx, run, "topic", 0, "sha", "second")
	must(t, err)
	if claim.Attempt != 2 {
		t.Fatalf("恢复 attempt = %d", claim.Attempt)
	}
	must(t, recovered.MarkStageInFlight(ctx, claim))
	must(t, recovered.RecoverStages(ctx, "second"))
	_, err = s.ClaimStage(ctx, run, "topic", 0, "sha", "third")
	wantConflict(t, err)
	must(t, recovered.CommitStage(ctx, claim, []byte(`{"topic":"测试"}`), "brief"))
	_, err = s.ClaimStage(ctx, run, "topic", 0, "sha", "third")
	wantConflict(t, err)
	_, err = recovered.ClaimStage(ctx, run, "brief", 0, "sha", "third")
	must(t, err)
}

func TestSecretsAndSiteKey(t *testing.T) {
	for _, invalid := range []string{"_shared", "sc-domain:_SHARED", "https://_shared/", "https://user:password@example.com/"} {
		if _, err := NormalizeSiteKey(invalid); err == nil {
			t.Errorf("接受了无效属性 %q", invalid)
		}
	}
	got, err := NormalizeSiteKey("https://Example.Com/Foo/")
	must(t, err)
	if got != "https://example.com/Foo/" {
		t.Fatalf("站点键 = %q", got)
	}
	cfg := &localcfg.Store{Root: t.TempDir()}
	s := NewFileSecretStore(cfg)
	must(t, s.Put("publish", "local-secret"))
	info, err := os.Stat(cfg.Path(secretFile))
	must(t, err)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("凭据模式 = %o", info.Mode().Perm())
	}
	status, err := s.Configured("publish")
	must(t, err)
	value, err := s.Get("publish")
	must(t, err)
	if !status || value != "local-secret" {
		t.Fatal("未恢复独立存储的凭据")
	}
	must(t, s.Put("publish", ""))
	if _, err := s.Get("publish"); err == nil {
		t.Fatal("已删除的凭据仍可读取")
	}
}

func TestReadOnlyPoolMigratesArticleTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	must(t, err)
	_, err = legacy.Exec(`CREATE TABLE legacy_data (value TEXT); INSERT INTO legacy_data VALUES ('keep')`)
	must(t, err)
	must(t, legacy.Close())
	reader, err := localdb.OpenReadOnly(path)
	must(t, err)
	defer reader.Close()
	var value string
	must(t, reader.QueryRow(`SELECT value FROM legacy_data`).Scan(&value))
	if value != "keep" {
		t.Fatalf("旧库数据 = %q", value)
	}
	if _, err := reader.Exec(`DELETE FROM articles`); err == nil {
		t.Fatal("只读池允许写入文章表")
	}
}

func race(t *testing.T, ctx context.Context, left, right *Store, work func(context.Context, *Store) error, read func()) {
	t.Helper()
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, s := range []*Store{left, right} {
		wg.Go(func() {
			<-start
			results <- work(ctx, s)
		})
	}
	close(start)
	if read != nil {
		read()
	}
	wg.Wait()
	close(results)
	wins := 0
	for err := range results {
		if err == nil {
			wins++
		} else {
			wantConflict(t, err)
		}
	}
	if wins != 1 {
		t.Fatalf("并发成功次数 = %d", wins)
	}
}

func wantConflict(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("预期状态冲突，实际 %v", err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
