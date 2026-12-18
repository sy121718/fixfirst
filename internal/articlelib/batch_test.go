package articlelib

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestT9T10MultiSiteBatchIsolationAndLinkBacktracking(t *testing.T) {
	ctx := t.Context()
	srvA, _ := newFakeWP(t)
	srvB, fakeB := newFakeWP(t)
	s, _, a := testStore(t)

	// 站点 A（正常）与站点 B（公开页回读失败，用于验证单站失败不连带）
	cfgA := WordPressConfig{BaseURL: srvA.URL, YoastWritable: false}
	cfgABytes, _ := json.Marshal(cfgA)
	polA := testPolicy(t, srvA.URL+"/", "AU", "hardware")
	chA, err := s.SaveChannel(ctx, Channel{SiteKey: polA.SiteKey, Kind: "wordpress", Name: "SiteA", ConfigJSON: string(cfgABytes), Enabled: true})
	must(t, err)
	tA, err := s.CreateTarget(ctx, a.ID, chA.SiteKey, chA.ID, "")
	must(t, err)

	cfgB := WordPressConfig{BaseURL: srvB.URL, YoastWritable: false}
	cfgBBytes, _ := json.Marshal(cfgB)
	polB := testPolicy(t, srvB.URL+"/", "AU", "hardware")
	chB, err := s.SaveChannel(ctx, Channel{SiteKey: polB.SiteKey, Kind: "wordpress", Name: "SiteB", ConfigJSON: string(cfgBBytes), Enabled: true})
	must(t, err)
	tB, err := s.CreateTarget(ctx, a.ID, chB.SiteKey, chB.ID, "")
	must(t, err)

	rev := passReview("auditor-batch")
	wpA := WordPress{Config: cfgA, Username: "editor", AppPassword: "super-secret-app-pass", HTTP: srvA.Client()}
	wpB := WordPress{Config: cfgB, Username: "editor", AppPassword: "super-secret-app-pass", HTTP: srvB.Client()}

	// 1. 先批量建草稿（站点 A 与 B 差异化正文）
	prepADraft, err := s.PrepareTarget(ctx, a.WorkspaceID, tA, "draft", "writer-1", TargetDraft{
		Slug:     "site-a-guide",
		BodyHTML: "<p>Site A differentiated content.</p>",
		Source:   "ai", Model: "test-model",
	}, polA, nil, &rev)
	must(t, err)
	apADraft, err := s.ApproveTarget(ctx, tA, "", prepADraft.Snapshot)
	must(t, err)

	prepBDraft, err := s.PrepareTarget(ctx, a.WorkspaceID, tB, "draft", "writer-1", TargetDraft{
		Slug:     "site-b-guide",
		BodyHTML: "<p>Site B differentiated content.</p>",
		Source:   "ai", Model: "test-model",
	}, polB, nil, &rev)
	must(t, err)
	apBDraft, err := s.ApproveTarget(ctx, tB, "", prepBDraft.Snapshot)
	must(t, err)

	draftOutcomes := s.BatchPublish(ctx, "batch-worker-1", []BatchItem{
		{TargetID: tA, ApprovalID: apADraft, SiteKey: polA.SiteKey, Adapter: wpA},
		{TargetID: tB, ApprovalID: apBDraft, SiteKey: polB.SiteKey, Adapter: wpB},
	})
	for _, o := range draftOutcomes {
		if o.Err != nil || o.Status != "draft_confirmed" {
			t.Fatalf("草稿批量失败: %+v", o)
		}
	}

	// 2. 批量正式发布：故意让站点 B 公开页回读失败 -> 站点 B 保持 unknown，站点 A 照常 published
	fakeB.failPublicPage = true
	prepAPub, err := s.PrepareTarget(ctx, a.WorkspaceID, tA, "publish", "writer-1", TargetDraft{
		Slug:     "site-a-guide",
		BodyHTML: "<p>Site A differentiated content.</p>",
		Source:   "ai", Model: "test-model",
	}, polA, nil, &rev)
	must(t, err)
	apAPub, err := s.ApproveTarget(ctx, tA, "", prepAPub.Snapshot)
	must(t, err)

	prepBPub, err := s.PrepareTarget(ctx, a.WorkspaceID, tB, "publish", "writer-1", TargetDraft{
		Slug:     "site-b-guide",
		BodyHTML: "<p>Site B differentiated content.</p>",
		Source:   "ai", Model: "test-model",
	}, polB, nil, &rev)
	must(t, err)
	apBPub, err := s.ApproveTarget(ctx, tB, "", prepBPub.Snapshot)
	must(t, err)

	pubOutcomes := s.BatchPublish(ctx, "batch-worker-2", []BatchItem{
		{TargetID: tA, ApprovalID: apAPub, SiteKey: polA.SiteKey, Adapter: wpA},
		{TargetID: tB, ApprovalID: apBPub, SiteKey: polB.SiteKey, Adapter: wpB},
	})
	if pubOutcomes[0].Err != nil || pubOutcomes[0].Status != "published" || !strings.HasPrefix(pubOutcomes[0].RemoteURL, srvA.URL) {
		t.Fatalf("站点 A 应正常发布: %+v", pubOutcomes[0])
	}
	if pubOutcomes[1].Err == nil || pubOutcomes[1].Status != "unknown" {
		t.Fatalf("站点 B 回读失败应保持 unknown 且不连带站点 A: %+v", pubOutcomes[1])
	}

	// 3. T10 回读链接回溯：可按远端 URL 反查到本地文章与目标，且未确认的站点 B 不出现在已发布链接清单中
	links, err := s.ListPublishedLinks(ctx, a.WorkspaceID, "")
	must(t, err)
	if len(links) != 1 || links[0].TargetID != tA {
		t.Fatalf("已发布链接清单异常: %+v", links)
	}
	found, ok, err := s.FindByRemoteURL(ctx, a.WorkspaceID, links[0].RemoteURL)
	must(t, err)
	if !ok || found.ArticleID != a.ID || found.TargetID != tA {
		t.Fatalf("按远端链接反查失败: ok=%v found=%+v", ok, found)
	}

	// 4. 变体列表与 IMAGE_SLOT 提取
	variants, err := s.ListVariants(ctx, a.ID, "")
	must(t, err)
	if len(variants) < 2 {
		t.Fatalf("应保留多站变体版本，实际 %d", len(variants))
	}
	slots := ExtractImageSlots(`<p>text</p><!-- IMAGE_SLOT: id="slot-1" subject="USB-C port" caption="Bottom USB-C" -->`)
	if len(slots) != 1 || slots[0].ID != "slot-1" || slots[0].Subject != "USB-C port" {
		t.Fatalf("IMAGE_SLOT 提取异常: %+v", slots)
	}
}
