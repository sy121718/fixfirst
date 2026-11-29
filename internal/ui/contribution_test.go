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
