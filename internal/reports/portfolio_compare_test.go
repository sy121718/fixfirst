package reports

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
)

func TestServicePortfolioCompare(t *testing.T) {
	deps := DataDeps{
		Now: func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
		GSC: func(_ context.Context, _ contracts.Scope, q GSCQuery) (GSCData, error) {
			clicks := 10.0
			if q.EndDate < "2026-11-01" {
				clicks = 20.0
			}
			return GSCData{Rows: []GSCRow{
				{Clicks: clicks, Impressions: 100, HasClicks: true, HasImpr: true},
			}, Status: contracts.StatusComplete, Source: "test"}, nil
		},
	}
	svc := NewService(deps)
	params, _ := json.Marshal(map[string]any{
		"sites": []string{"https://a.example", "https://b.example"}, "days": 28,
	})
	result, err := svc.PortfolioCompare(context.Background(), contracts.Scope{WorkspaceID: 1, SiteID: 1}, params)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Status string `json:"status"`
		Total  struct {
			Clicks          float64 `json:"clicks"`
			PreviousClicks  float64 `json:"previousClicks"`
			Change          float64 `json:"change"`
		} `json:"total"`
		Sites []struct {
			Site   string  `json:"site"`
			Change float64 `json:"change"`
		} `json:"sites"`
	}
	if err := json.Unmarshal(result.Data, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Sites) != 2 {
		t.Fatalf("站点数 = %d，期望 2", len(body.Sites))
	}
	if body.Total.Change >= 0 {
		t.Fatalf("总变化应为负：%v", body.Total.Change)
	}
}
