package reports

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
)

func TestServiceContributionUsesBothPeriods(t *testing.T) {
	var starts []string
	deps := DataDeps{
		Now: func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
		GSC: func(_ context.Context, _ contracts.Scope, q GSCQuery) (GSCData, error) {
			starts = append(starts, q.StartDate)
			rows := []GSCRow{{Query: "a", Clicks: 10, Impressions: 100, HasClicks: true, HasImpr: true}}
			if len(starts) == 2 {
				rows[0].Clicks = 20
			}
			return GSCData{Rows: rows, Status: contracts.StatusComplete, Source: "test"}, nil
		},
	}
	svc := NewService(deps)
	result, err := svc.Contribution(context.Background(), contracts.Scope{WorkspaceID: 1, SiteID: 1},
		json.RawMessage(`{"site":"https://example.com","days":28,"dimension":"query","metric":"clicks"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(starts) != 2 {
		t.Fatalf("GSC 调用次数 = %d，期望当期与上一期各一次", len(starts))
	}
	var body struct {
		Status string `json:"status"`
		Result struct {
			Down []struct {
				Key string `json:"key"`
			} `json:"down"`
		} `json:"result"`
	}
	if err := json.Unmarshal(result.Data, &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != contracts.StatusComplete {
		t.Fatalf("status = %s", body.Status)
	}
	if len(body.Result.Down) != 1 || body.Result.Down[0].Key != "a" {
		t.Fatalf("跌幅项 = %+v", body.Result.Down)
	}
}
