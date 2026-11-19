package contracts

import (
	"encoding/json"
)

// Validate 强制各层级的 ID 约束；零值绝不解释为“全部站点”。
func (s Scope) Validate() error {
	switch s.Level {
	case ScopeDevice:
		if s.WorkspaceID != 0 || s.SiteID != 0 {
			return newScopeError(CodeScopeMismatch, "device 作用域不允许工作区或站点 ID", s)
		}
	case ScopeWorkspace:
		if s.WorkspaceID <= 0 || s.SiteID != 0 {
			return newScopeError(CodeScopeMismatch, "workspace 作用域需要工作区 ID 且站点 ID 必须为 0", s)
		}
	case ScopeSite:
		if s.WorkspaceID <= 0 || s.SiteID <= 0 {
			return newScopeError(CodeScopeMismatch, "site 作用域需要工作区与站点 ID", s)
		}
	case "":
		return newScopeError(CodeScopeRequired, "缺少作用域层级", s)
	default:
		return newScopeError(CodeScopeMismatch, "未知作用域层级: "+string(s.Level), s)
	}
	return nil
}

// Validate 校验操作是否存在、是否已移除、作用域是否匹配，以及参数是否为 JSON 对象。
// 输入参数的逐字段 schema 校验在后续任务按 OperationSpec.InputSchema 执行。
func (r Request) Validate(reg *ManifestRegistry) error {
	if reg == nil {
		return &Error{Code: CodeUnknownOperation, Message: "注册表为空"}
	}
	spec, ok := reg.Lookup(r.Operation)
	if !ok {
		return &Error{
			Code:    CodeUnknownOperation,
			Message: "未注册的操作: " + r.Operation,
			Details: mustJSON(map[string]string{"operation": r.Operation}),
		}
	}
	if spec.Removed {
		return &Error{
			Code:    CodeRemovedOperation,
			Message: "操作已移除: " + spec.Migration,
			Details: mustJSON(map[string]string{
				"operation": r.Operation,
				"migration": spec.Migration,
			}),
		}
	}
	if spec.Group {
		return &Error{
			Code:    CodeGroupNotExecutable,
			Message: "分组入口不可直接执行: " + r.Operation,
			Details: mustJSON(map[string]string{"operation": r.Operation}),
		}
	}
	if err := r.Scope.Validate(); err != nil {
		return err
	}
	if r.Scope.Level != spec.RequiredScope {
		return newScopeError(
			CodeScopeMismatch,
			"操作 "+r.Operation+" 需要 "+string(spec.RequiredScope)+" 作用域",
			r.Scope,
		)
	}
	if _, err := normalizeParams(r.Params); err != nil {
		return err
	}
	return nil
}

func normalizeParams(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return json.RawMessage(`{}`), nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, &Error{
			Code:    CodeInvalidParams,
			Message: "params 必须是 JSON 对象",
			Details: mustJSON(map[string]string{"error": err.Error()}),
		}
	}
	if obj == nil {
		return nil, &Error{Code: CodeInvalidParams, Message: "params 不能为 null"}
	}
	return raw, nil
}

func newScopeError(code, message string, scope Scope) *Error {
	return &Error{
		Code:    code,
		Message: message,
		Details: mustJSON(map[string]any{
			"level":       scope.Level,
			"workspaceId": scope.WorkspaceID,
			"siteId":      scope.SiteID,
		}),
	}
}
