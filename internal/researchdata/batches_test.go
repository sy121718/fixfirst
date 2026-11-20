package researchdata

import (
	"strings"
	"testing"

	"mygo-seo/internal/research"
)

func TestPrepareBatchSharedInputsAndProblems(t *testing.T) {
	scope := Scope{WorkspaceID: 1, SiteKey: "research:example.com"}
	preview, err := PrepareBatch(scope, BatchDraft{
		Target: "example.com", Keywords: []string{"crm"}, Country: "us",
		Actions: []BatchAction{
			{Action: research.ActionSerp, View: "keyword_competitors"},
			{Action: research.ActionRankedKeywords},
			{Action: research.ActionBacklinks, Target: "competitor.test", External: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Problems() != 0 || len(preview.Items) != 3 {
		t.Fatalf("批次预览错误：+%v", preview)
	}
	if preview.Items[0].Label != "关键词竞品" || preview.Items[2].Label != "外链域名 · competitor.test" {
		t.Fatalf("动作标签错误：%+v", preview.Items)
	}
	if preview.Estimate == "" {
		t.Fatal("批次没有预估费用")
	}
	if preview.Items[0].Request.Keywords[0] != "crm" || preview.Items[2].Request.Target != "competitor.test" {
		t.Fatalf("共享输入未传入：%+v", preview.Items)
	}

	bad, err := PrepareBatch(scope, BatchDraft{
		Target: "example.com", Keywords: []string{"crm"},
		Actions: []BatchAction{{Action: research.ActionLinkGap}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if bad.Problems() != 1 || bad.ValidActions() != nil && len(bad.ValidActions()) != 0 {
		t.Fatalf("缺少竞品的动作未被标记：+%v", bad)
	}
}

func TestBatchStoreRequiresConfirmationAndLinksRuns(t *testing.T) {
	store, _ := newTestStore(t)
	scope := Scope{WorkspaceID: 1, SiteKey: "research:example.com"}
	if _, err := store.BeginBatch(t.Context(), scope, BatchInput{Actions: []BatchAction{{Action: research.ActionSerp}}}); err == nil {
		t.Fatal("未确认的批次被创建")
	}
	batch, err := store.BeginBatch(t.Context(), scope, BatchInput{
		Title: "关键词研究", Confirmed: true, PlanJSON: `{"recipe":"keyword"}`,
		Actions:       []BatchAction{{Action: research.ActionSerp, View: "keyword_competitors", Keywords: []string{"crm"}}},
		CostEstimated: "0.04",
	})
	if err != nil || batch.Status != BatchStatusRunning {
		t.Fatalf("创建批次失败：%+v %v", batch, err)
	}
	req, _, estimate, err := Prepare(scope, Input{Action: research.ActionSerp, Keywords: []string{"crm"}, View: "keyword_competitors"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.BeginWithOptions(t.Context(), scope, req, estimate, batch.ID, "keyword_competitors")
	if err != nil || run.BatchID != batch.ID || run.View != "keyword_competitors" {
		t.Fatalf("运行未关联批次：%+v %v", run, err)
	}
	runs, err := store.RunsByBatch(t.Context(), scope, batch.ID)
	if err != nil || len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("批次运行查询错误：%v %+v", err, runs)
	}
	finished, err := store.FinishBatch(t.Context(), scope, batch.ID, BatchStatusComplete, "0.04", "")
	if err != nil || finished.Status != BatchStatusComplete || finished.FinishedAt == nil || finished.CostActual != "0.04" {
		t.Fatalf("批次收尾错误：%+v %v", finished, err)
	}
	if _, err := store.GetBatch(t.Context(), Scope{WorkspaceID: 2, SiteKey: scope.SiteKey}, batch.ID); err == nil {
		t.Fatal("其他工作区读到了批次")
	}
	if !strings.Contains(strings.Join([]string{finished.ActionsJSON, finished.PlanJSON}, ""), "keyword_competitors") {
		t.Fatalf("批次方案没有保存：%+v", finished)
	}
}
