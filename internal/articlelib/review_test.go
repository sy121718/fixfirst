package articlelib

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type mapProductSource map[string]Product

func (m mapProductSource) Search(_ context.Context, q string, limit int) ([]Product, error) {
	var out []Product
	for _, p := range m {
		if q == "" || strings.Contains(strings.ToLower(p.Name+" "+p.SKU), strings.ToLower(q)) {
			out = append(out, p)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m mapProductSource) Get(_ context.Context, sku string) (Product, error) {
	p, ok := m[sku]
	if !ok {
		return Product{}, ErrConflict
	}
	return p, nil
}

func TestT5IndependentReviewHardGatesAndOverrides(t *testing.T) {
	ctx := t.Context()
	s, _, a := testStore(t)

	// 1. 作者不能自审
	vapePolicy := testPolicy(t, "https://vape.example/", "AU", "vape")
	if err := s.ReviewBase(ctx, a, vapePolicy, nil, "writer-1", passReview("WRITER-1")); err == nil {
		t.Fatal("允许作者自审")
	}

	// 2. 非电子烟站自动跳过 scope=vape 红线
	hwPolicy := testPolicy(t, "https://hw.example/", "AU", "hardware")
	hwChannel, err := s.SaveChannel(ctx, Channel{SiteKey: hwPolicy.SiteKey, Kind: "wordpress", Name: "HW", ConfigJSON: `{"base_url":"https://hw.example/","yoast_writable":false}`, Enabled: true})
	must(t, err)
	hwTarget, err := s.CreateTarget(ctx, a.ID, hwChannel.SiteKey, hwChannel.ID, "")
	must(t, err)
	rev := passReview("auditor-hw")
	prepHW, err := s.PrepareTarget(ctx, a.WorkspaceID, hwTarget, "draft", "writer-1", TargetDraft{
		BodyHTML: "<p>In AU, disposable vapes are legal according to myth, but this is a hardware keyboard review.</p>",
	}, hwPolicy, nil, &rev)
	must(t, err)
	if !prepHW.ApprovalReady || len(prepHW.Gate.RuleHits) != 0 {
		t.Fatalf("非电子烟站误触发 vape 红线: hits=%v", prepHW.Gate.RuleHits)
	}

	// 3. 电子烟站命中红线被阻断，且可用合法监管引文 + redline_overrides 放行
	vapeChannel, err := s.SaveChannel(ctx, Channel{SiteKey: vapePolicy.SiteKey, Kind: "wordpress", Name: "Vape", ConfigJSON: `{"base_url":"https://vape.example/","yoast_writable":true}`, Enabled: true})
	must(t, err)
	vapeTarget, err := s.CreateTarget(ctx, a.ID, vapeChannel.SiteKey, vapeChannel.ID, "")
	must(t, err)
	bodyWithQuote := `<p>Regulatory notice:</p><blockquote cite="https://www.tga.gov.au/vapes">Some claim disposable vapes are legal, which TGA rejects.</blockquote>`
	if _, err := s.PrepareTarget(ctx, a.WorkspaceID, vapeTarget, "draft", "writer-1", TargetDraft{BodyHTML: bodyWithQuote}, vapePolicy, nil, &rev); err == nil {
		t.Fatal("未覆写红线应阻止 pass")
	}
	revWithOverride := passReview("auditor-vape")
	revWithOverride.Overrides = []ReviewOverride{{
		RuleID:        "au-en-disposable",
		MatchedText:   "disposable vapes are legal",
		Justification: "正文在 TGA 官方监管警示引文中转述错误说法并明确反驳。",
		SourceURL:     "https://www.tga.gov.au/vapes",
	}}
	prepVape, err := s.PrepareTarget(ctx, a.WorkspaceID, vapeTarget, "draft", "writer-1", TargetDraft{BodyHTML: bodyWithQuote}, vapePolicy, nil, &revWithOverride)
	must(t, err)
	if !prepVape.ApprovalReady {
		t.Fatal("合法监管引文覆写后应允许就绪")
	}

	// 4. IMAGE_SLOT 未补图阻断 pass
	if _, err := s.PrepareTarget(ctx, a.WorkspaceID, vapeTarget, "draft", "writer-1", TargetDraft{
		BodyHTML: `<p>Intro</p><!-- IMAGE_SLOT: id="slot-1" subject="device" -->`,
	}, vapePolicy, nil, &rev); err == nil {
		t.Fatal("存在未补图 IMAGE_SLOT 应阻断 pass")
	}

	// 5. 禁图市场（NZ）自动省略商品图，且商品内容变更导致快照哈希变化
	nzPolicy := testPolicy(t, "https://nz.example/", "NZ", "vape")
	nzPolicy.BanProductImages = true
	nzChannel, err := s.SaveChannel(ctx, Channel{SiteKey: nzPolicy.SiteKey, Kind: "wordpress", Name: "NZ", ConfigJSON: `{"base_url":"https://nz.example/","yoast_writable":false}`, Enabled: true})
	must(t, err)
	nzTarget, err := s.CreateTarget(ctx, a.ID, nzChannel.SiteKey, nzChannel.ID, "")
	must(t, err)
	products := mapProductSource{
		"SKU-1": {
			ID: "101", SKU: "SKU-1", Name: "Pod Kit", Link: "https://nz.example/product/pod-kit/",
			Status: "publish", StockStatus: "instock", Attributes: []string{"Battery: 1000mAh"},
			Image: ProductImage{URL: "https://nz.example/wp-content/uploads/pod.jpg", Alt: "Pod Kit", Width: 800, Height: 800},
		},
	}
	prepNZ, err := s.PrepareTarget(ctx, a.WorkspaceID, nzTarget, "draft", "writer-1", TargetDraft{
		BodyHTML: `<p>Overview</p>{{product-card:SKU-1:horizontal}}`,
	}, nzPolicy, products, &rev)
	must(t, err)
	var fields publicationFields
	must(t, json.Unmarshal(prepNZ.Snapshot.Request, &fields))
	if strings.Contains(fields.Content, "<img") {
		t.Fatalf("禁图市场仍输出了 img 标签: %s", fields.Content)
	}
	if !strings.Contains(fields.Content, "seo-product-card") {
		t.Fatalf("未渲染商品卡: %s", fields.Content)
	}

	// 6. 仅修改 canonical 后，旧审批失效
	ap1, err := s.ApproveTarget(ctx, vapeTarget, "", prepVape.Snapshot)
	must(t, err)
	prepVape2, err := s.PrepareTarget(ctx, a.WorkspaceID, vapeTarget, "draft", "writer-1", TargetDraft{
		BodyHTML:  bodyWithQuote,
		Canonical: "https://vape.example/custom-canonical/",
	}, vapePolicy, nil, &revWithOverride)
	must(t, err)
	if prepVape2.Snapshot.Request == nil || string(prepVape2.Snapshot.Request) == string(prepVape.Snapshot.Request) {
		t.Fatal("修改 canonical 未更新请求快照")
	}
	if _, err := s.ClaimApproval(ctx, vapeTarget, ap1, "worker-1"); err == nil {
		t.Fatal("修改 canonical 后旧审批仍可领取")
	}
}

func TestHardGateV3Rules(t *testing.T) {
	ctx := t.Context()
	hwPolicy := testPolicy(t, "https://hw.example/", "AU", "hardware")

	// 1. 残留内部引用标记 (C1) 触发阻断
	g, err := hardGate(ctx, hwPolicy, "<p>Polling rate is 8000 Hz (C1).</p>", "<p>Polling rate is 8000 Hz (C1).</p>")
	must(t, err)
	if !strings.Contains(strings.Join(g.Blockers, ";"), "(C1)") {
		t.Fatalf("未拦截残留内部引用标记: %v", g.Blockers)
	}

	// 2. 非实测模式拦截伪造亲测表述，hands_on_tested 模式放行
	g, err = hardGate(ctx, hwPolicy, "<p>We tested this mouse for 10 days.</p>", "<p>We tested this mouse for 10 days.</p>")
	must(t, err)
	if !strings.Contains(strings.Join(g.Blockers, ";"), "第一人称实测") {
		t.Fatalf("非实测模式未拦截 we tested: %v", g.Blockers)
	}
	handsOnPolicy := hwPolicy
	handsOnPolicy.EvidenceMode = "hands_on_tested"
	g, err = hardGate(ctx, handsOnPolicy, "<p>We tested this mouse for 10 days.</p>", "<p>We tested this mouse for 10 days.</p>")
	must(t, err)
	if len(g.Blockers) != 0 {
		t.Fatalf("hands_on_tested 模式不应拦截 we tested: %v", g.Blockers)
	}

	// 3. 跨标题 7 个连续段落无视觉组件触发警告
	wall := "<h2>A</h2><p>p1</p><p>p2</p><p>p3</p><h2>B</h2><p>p4</p><p>p5</p><p>p6</p><p>p7</p>"
	g, err = hardGate(ctx, hwPolicy, wall, wall)
	must(t, err)
	if !strings.Contains(strings.Join(g.Warnings, ";"), "七个跨标题连续段落") {
		t.Fatalf("未触发跨标题七段文本墙警告: %v", g.Warnings)
	}
}
