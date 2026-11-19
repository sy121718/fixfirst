package reports

import (
	"encoding/json"

	"mygo-seo/internal/contracts"
)

// Registrar 注册一组报告处理器；各报告类别在 init 中登记，互不改动同一文件。
type Registrar func(*Runner, DataDeps)

var registrars []Registrar

// AddRegistrar 添加报告类别注册器。
func AddRegistrar(registrar Registrar) {
	registrars = append(registrars, registrar)
}

// RegisterAll 把所有类别注册到执行器；重复报告 ID 会直接 panic。
func RegisterAll(runner *Runner, deps DataDeps) {
	for _, registrar := range registrars {
		registrar(runner, deps)
	}
}

// JSONResult 把结构化报告结果包装为统一 Result。
func JSONResult(status string, data any, warnings []string) (contracts.Result, error) {
	if status == "" {
		status = contracts.StatusComplete
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeInvalidParams,
			Message: "报告结果序列化失败: " + err.Error(),
		}
	}
	return contracts.Result{Status: status, Data: raw, Warnings: warnings}, nil
}
