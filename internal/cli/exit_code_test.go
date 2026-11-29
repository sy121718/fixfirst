package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
)

// TestWriteResultExitCodeByStatus 固定 status 到退出码的映射：
// complete=0，partial/empty/dependency_missing=3，failed=2。
func TestWriteResultExitCodeByStatus(t *testing.T) {
	cases := []struct {
		status string
		want   int
	}{
		{contracts.StatusComplete, 0},
		{contracts.StatusPartial, 3},
		{contracts.StatusEmpty, 3},
		{contracts.StatusDependencyMissing, 3},
		{contracts.StatusFailed, 2},
	}
	for _, tc := range cases {
		t.Run(tc.status, func(t *testing.T) {
			for _, args := range [][]string{nil, {"--json"}} {
				var stdout, stderr bytes.Buffer
				code := writeResult(args, &stdout, &stderr, contracts.Result{
					Status: tc.status, Warnings: []string{"诊断信息"},
				})
				if code != tc.want {
					t.Fatalf("status=%s args=%v 退出码 = %d，期望 %d", tc.status, args, code, tc.want)
				}
				if stderr.Len() != 0 {
					t.Errorf("writeResult 不应写 stderr: %s", stderr.String())
				}
				if args == nil {
					if !strings.Contains(stdout.String(), "status: "+tc.status) {
						t.Errorf("文本输出缺少 status: %s", stdout.String())
					}
					continue
				}
				var envelope resultEnvelope
				if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil || envelope.Status != tc.status {
					t.Errorf("JSON 信封不符: %v / %s", err, stdout.String())
				}
			}
		})
	}
}

// TestHasFlagJSONTrue 验证 --json 与 --json=true 两种写法都能被识别。
func TestHasFlagJSONTrue(t *testing.T) {
	for _, args := range [][]string{
		{"--json"},
		{"--json=true"},
	} {
		if !hasFlag(args, "--json") {
			t.Errorf("%v 应识别为 --json", args)
		}
	}
	if hasFlag([]string{"--json=false"}, "--json") {
		t.Error("--json=false 不应识别为 --json")
	}
}

// TestFailOn 验证 --fail-on 对目标状态返回 1，对其他状态不改变原始退出码。
func TestFailOn(t *testing.T) {
	cases := []struct {
		args   []string
		status string
		want   int
	}{
		{[]string{"--fail-on", "partial"}, contracts.StatusPartial, 1},
		{[]string{"--fail-on", "partial"}, contracts.StatusComplete, 0},
		{[]string{"--fail-on=dependency_missing"}, contracts.StatusDependencyMissing, 1},
		{[]string{"--fail-on", "dependency_missing"}, contracts.StatusEmpty, 3},
		{nil, contracts.StatusPartial, 3},
	}
	for _, tc := range cases {
		var stdout, stderr bytes.Buffer
		code := writeResult(tc.args, &stdout, &stderr, contracts.Result{Status: tc.status})
		if code != tc.want {
			t.Errorf("args=%v status=%s 退出码 = %d，期望 %d", tc.args, tc.status, code, tc.want)
		}
	}

	// 非法取值显式报错，不静默放行。
	var stdout, stderr bytes.Buffer
	code := writeResult([]string{"--fail-on", "critical"}, &stdout, &stderr, contracts.Result{Status: contracts.StatusComplete})
	if code != 2 {
		t.Errorf("非法 --fail-on 应退出 2，得到 %d", code)
	}
	if !strings.Contains(stderr.String(), "invalid_fail_on") {
		t.Errorf("非法 --fail-on 应在 stderr 说明: %s", stderr.String())
	}
}
