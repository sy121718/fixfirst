package contract_test

import (
	"context"
	"encoding/json"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/reports"
)

type fakeDatasetProvider struct {
	dataset providers.Dataset
	inputs  []json.RawMessage
}

func (f *fakeDatasetProvider) Fetch(_ context.Context, _ contracts.Scope, input json.RawMessage) (providers.Dataset, error) {
	f.inputs = append(f.inputs, input)
	return f.dataset, nil
}

// TestProductionDepsAdapters 验证 T03 Dataset 能转换成报告层 GSC/GA4/Bing 数据。
func TestProductionDepsAdapters(t *testing.T) {
	gscFake := &fakeDatasetProvider{dataset: providers.Dataset{
		Source: "gsc", Dimensions: []string{"query", "page"},
		Status: contracts.StatusComplete,
		Range:  providers.DateRange{StartDate: "2026-10-01", EndDate: "2026-10-28"},
		Rows: []providers.Row{{
			Keys: []string{"example query", "https://example.com/a"},
			Metrics: map[string]float64{
				"clicks": 2, "impressions": 1000, "ctr": 0.002, "position": 5,
			},
		}},
	}}
	ga4Fake := &fakeDatasetProvider{dataset: providers.Dataset{
		Source: "ga4", Dimensions: []string{"landingPage"},
		Status: contracts.StatusComplete,
		Rows: []providers.Row{{
			Keys: []string{"https://example.com/a"},
			Metrics: map[string]float64{
				"sessions": 10, "totalUsers": 9, "engagedSessions": 5, "keyEvents": 1,
			},
		}},
	}}
	bingFake := &fakeDatasetProvider{dataset: providers.Dataset{
		Source: "bing", Dimensions: []string{"query"},
		Status: contracts.StatusComplete,
		Rows: []providers.Row{{
			Keys:    []string{"example query"},
			Metrics: map[string]float64{"clicks": 1, "impressions": 100, "position": 4},
		}},
	}}
	deps := reports.ProductionDeps(reports.ProductionConfig{GSC: gscFake, GA4: ga4Fake, Bing: bingFake})
	service := reports.NewService(deps)
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}

	result, err := service.RunReport(context.Background(), scope, "quick-wins",
		json.RawMessage(`{"site":"sc-domain:example.com"}`))
	if err != nil {
		t.Fatalf("quick-wins 适配执行失败: %v", err)
	}
	if result.Status == contracts.StatusDependencyMissing || len(result.Data) == 0 {
		t.Fatalf("GSC 适配未生效: %+v", result)
	}
	if len(gscFake.inputs) != 1 {
		t.Fatalf("GSC 提供方调用次数 = %d", len(gscFake.inputs))
	}
	var gscInput map[string]any
	if err := json.Unmarshal(gscFake.inputs[0], &gscInput); err != nil {
		t.Fatalf("GSC 输入非法: %v", err)
	}
	if gscInput["property"] != "sc-domain:example.com" || gscInput["type"] != "web" {
		t.Fatalf("GSC 输入映射不符: %+v", gscInput)
	}

	aiResult, err := service.RunReport(context.Background(), scope, "ai-referrals",
		json.RawMessage(`{"property":"properties/123","startDate":"2026-10-01","endDate":"2026-10-28"}`))
	if err != nil {
		t.Fatalf("ai-referrals 适配执行失败: %v", err)
	}
	if aiResult.Status == contracts.StatusDependencyMissing || len(ga4Fake.inputs) == 0 {
		t.Fatalf("GA4 适配未生效: %+v", aiResult)
	}

	bingResult, err := service.Sections.RunSection(context.Background(), scope, "bing",
		json.RawMessage(`{"site":"example.com"}`))
	if err != nil {
		t.Fatalf("bing section 执行失败: %v", err)
	}
	if bingResult.Status == contracts.StatusDependencyMissing || len(bingFake.inputs) == 0 {
		t.Fatalf("Bing 适配未生效: %+v", bingResult)
	}
}
