package ui

import (
	"context"
	"encoding/json"
	"testing"

	"mygo-seo/internal/contracts"
)

type contributionRunner struct {
	calls int
}

func (r *contributionRunner) Contribution(context.Context, contracts.Scope, json.RawMessage) (contracts.Result, error) {
	r.calls++
	return contracts.Result{Data: json.RawMessage(`{"status":"complete","result":{"down":[{"key":"a","change":-3}],"up":[{"key":"b","change":2}],"netChange":-1}}`), Status: contracts.StatusComplete}, nil
}

// TestContributionSourceLoadsResult 验证 UI 依赖接口能拿到并解析拆解结果。
func TestContributionSourceLoadsResult(t *testing.T) {
	runner := &contributionRunner{}
	state := contributionState{siteKey: "site-a", days: 28}
	result, err := runner.Contribution(context.Background(), contracts.Scope{}, json.RawMessage(`{"site":"site-a"}`))
	if err != nil {
		t.Fatal(err)
	}
	var data contributionData
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatal(err)
	}
	state.data = data
	state.loaded = true
	if len(state.data.Result.Down) != 1 || state.data.Result.Down[0].Key != "a" {
		t.Fatalf("跌幅项 = %+v", state.data.Result.Down)
	}
	if runner.calls != 1 {
		t.Fatalf("调用次数 = %d", runner.calls)
	}
}

func TestContributionChoiceIndex(t *testing.T) {
	if got := contributionChoiceIndex(contributionDimensions[:], "page"); got != 1 {
		t.Fatalf("页面维度位置 = %d，期望 1", got)
	}
	if got := contributionChoiceIndex(contributionMetrics[:], "impressions"); got != 1 {
		t.Fatalf("展示指标位置 = %d，期望 1", got)
	}
	if got := contributionChoiceIndex(contributionDimensions[:], "unknown"); got != 0 {
		t.Fatalf("未知维度应回退到 0，实际 %d", got)
	}
	labels := contributionLabels(contributionDimensions[:])
	if len(labels) != 4 || labels[0] != "查询词" || labels[3] != "设备" {
		t.Fatalf("维度标签 = %v", labels)
	}
}
