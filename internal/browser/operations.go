package browser

import (
	"encoding/json"

	"mygo-seo/internal/contracts"
)

// OperationPrefix 是浏览器桥操作在统一 Dispatcher 中的固定前缀。
const OperationPrefix = "browser."

// P0 注册的全部操作；只读，绝不包含 click/type/navigate 等写操作。
var p0Operations = []string{
	"status", "install", "tabs.list", "dom.read", "dom.snapshot", "render", "visual.audit",
}

// Operation 返回带前缀的完整操作 ID。
func Operation(name string) string { return OperationPrefix + name }

// browserSchema 为操作生成 JSON Schema；逐字段校验由 handler 完成。
func browserSchema(props map[string]any, required ...string) json.RawMessage {
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	raw, _ := json.Marshal(schema)
	return raw
}

// Specs 返回 P0 浏览器操作的契约；ID 与 Operation 一致（browser.<name>）。
func Specs() []contracts.OperationSpec {
	devicePerms := []string{"local_admin"}
	sitePerms := []string{"remote_client", "site_read"}
	commit := contracts.FrozenBaseline().Commit
	spec := func(name string, scope contracts.ScopeLevel, perms []string, schema json.RawMessage) contracts.OperationSpec {
		return contracts.OperationSpec{
			ID: Operation(name), Surface: contracts.SurfaceBrowser, Operation: Operation(name),
			InputSchema: schema, OutputContract: "browser.result.v1",
			RequiredScope: scope, RequiresDB: scope != contracts.ScopeDevice,
			Permissions: perms, SourceCommit: commit,
			SourceLocator: "docs/design/browser-bridge-architecture.md §4.7（P0 只读）",
			MappingStatus: "extended",
		}
	}
	return []contracts.OperationSpec{
		spec("status", contracts.ScopeDevice, devicePerms, browserSchema(map[string]any{})),
		spec("install", contracts.ScopeDevice, devicePerms, browserSchema(map[string]any{
			"enable": map[string]any{"type": "boolean", "description": "安装或卸载 host manifest"},
		})),
		spec("tabs.list", contracts.ScopeSite, sitePerms, browserSchema(map[string]any{
			"siteId": map[string]any{"type": "integer"},
		}, "siteId")),
		spec("dom.read", contracts.ScopeSite, sitePerms, browserSchema(map[string]any{
			"siteId": map[string]any{"type": "integer"}, "tabId": map[string]any{"type": "integer"},
			"domain": map[string]any{"type": "string"}, "selector": map[string]any{"type": "string"},
			"maxChars": map[string]any{"type": "integer"}, "mode": map[string]any{"type": "string"},
		}, "siteId", "tabId", "domain")),
		spec("dom.snapshot", contracts.ScopeSite, sitePerms, browserSchema(map[string]any{
			"siteId": map[string]any{"type": "integer"}, "tabId": map[string]any{"type": "integer"},
			"domain": map[string]any{"type": "string"},
		}, "siteId", "tabId", "domain")),
		spec("render", contracts.ScopeSite, sitePerms, browserSchema(map[string]any{
			"siteId": map[string]any{"type": "integer"}, "url": map[string]any{"type": "string"},
			"domain": map[string]any{"type": "string"}, "maxChars": map[string]any{"type": "integer"},
		}, "siteId", "url", "domain")),
		spec("visual.audit", contracts.ScopeSite, sitePerms, browserSchema(map[string]any{
			"siteId":           map[string]any{"type": "integer"},
			"tabId":            map[string]any{"type": "integer"},
			"domain":           map[string]any{"type": "string"},
			"selector":         map[string]any{"type": "string"},
			"role":             map[string]any{"type": "string"},
			"checkInteractive": map[string]any{"type": "boolean"},
		}, "siteId", "tabId", "domain")),
	}
}

// RegisterSpecs 把 P0 操作追加到桌面装配的目录；重复注册由 add 的 panic 保护。
func RegisterSpecs(registry *contracts.ManifestRegistry) {
	if registry == nil {
		return
	}
	registry.AddBrowserSpecs(Specs())
}
