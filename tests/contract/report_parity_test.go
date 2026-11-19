package contract_test

import (
	"testing"
)

// parityCase 是单个报告的一致性用例；各报告类别在 init 中登记。
type parityCase struct {
	Name string
	Run  func(*testing.T)
}

var parityCases []parityCase

func addParityCase(name string, run func(*testing.T)) {
	parityCases = append(parityCases, parityCase{Name: name, Run: run})
}

// TestReportParity 运行所有已登记的报告一致性用例。
// 每个类别必须使用冻结输入与期望输出，不忽略排序、浮点容差或时间归一化。
func TestReportParity(t *testing.T) {
	if len(parityCases) == 0 {
		t.Fatalf("没有登记任何报告一致性用例")
	}
	seen := make(map[string]bool, len(parityCases))
	for _, c := range parityCases {
		if seen[c.Name] {
			t.Fatalf("重复的报告一致性用例: %s", c.Name)
		}
		seen[c.Name] = true
		c := c
		t.Run(c.Name, c.Run)
	}
}
