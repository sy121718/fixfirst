package skills

import (
	"sort"
	"strings"

	"mygo-seo/internal/contracts"
)

// 绑定表相关错误码。
const (
	// CodeSkillPackageUnknown 表示绑定引用了不在冻结清单中的 Skill 包。
	CodeSkillPackageUnknown = "skill_package_unknown"
	// CodeSkillDuplicateBinding 表示同一操作在一个包内被重复绑定。
	CodeSkillDuplicateBinding = "skill_duplicate_binding"
)

// Binder 校验 Skill 包到原生操作的绑定。
// 绑定必须指向已注册的原生 operation ID；禁止指向旧脚本、上游 CLI 或 MCP 旧工具。
type Binder struct {
	// Registry 是统一契约注册表；为 nil 时拒绝所有绑定。
	Registry OperationLookup
	// Packages 是可接受的 Skill 包名集合；nil 表示按冻结清单 19 包校验。
	// 非 nil 的空集合表示拒绝所有包。
	Packages map[string]bool
}

// OperationLookup 是最小注册表接口，与 agent 包保持一致以避免循环依赖。
type OperationLookup interface {
	Lookup(operation string) (contracts.OperationSpec, bool)
}

// bindingSurface 是允许绑定的操作表面；旧脚本与外部 CLI 不在其中。
var bindingSurface = map[contracts.Surface]bool{
	contracts.SurfaceCLI:      true,
	contracts.SurfaceReport:   true,
	contracts.SurfaceMCP:      true,
	contracts.SurfaceSection:  true,
	contracts.SurfaceResearch: true,
	contracts.SurfaceSubmit:   true,
	contracts.SurfaceSkill:    true,
}

// legacyExtensions 是旧脚本文件后缀；操作 ID 命中即视为旧执行依赖。
var legacyExtensions = []string{".py", ".mjs", ".cjs", ".js", ".sh", ".ts"}

// legacyPrefixes 是上游 CLI 或外部运行时的命令特征前缀（后接分隔符才命中，
// 避免 "semrush" 之类合法名字被 "sh" 误伤）。
var legacyPrefixes = []string{"python", "python3", "node", "npx", "npm", "bash", "sh", "seoskill"}

// Binding 是 Skill 包到原生操作的映射单元。
type Binding struct {
	// Package 是 Skill 包名。
	Package string `json:"package"`
	// OperationID 是原生 operation ID。
	OperationID string `json:"operationId"`
	// Purpose 是绑定目的说明（对应旧脚本职责）。
	Purpose string `json:"purpose,omitempty"`
}

// BindingTable 是一个已校验的绑定表。
type BindingTable struct {
	byPackage map[string][]Binding
}

// Bindings 返回全部绑定的稳定排序副本。
func (t *BindingTable) Bindings() []Binding {
	if t == nil {
		return nil
	}
	var out []Binding
	for _, list := range t.byPackage {
		out = append(out, list...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Package == out[j].Package {
			return out[i].OperationID < out[j].OperationID
		}
		return out[i].Package < out[j].Package
	})
	return out
}

// ForPackage 返回某 Skill 包的绑定副本。
func (t *BindingTable) ForPackage(pkg string) []Binding {
	if t == nil {
		return nil
	}
	return append([]Binding(nil), t.byPackage[pkg]...)
}

// Packages 返回已绑定的 Skill 包名，按字典序排序。
func (t *BindingTable) Packages() []string {
	if t == nil {
		return nil
	}
	names := make([]string, 0, len(t.byPackage))
	for name := range t.byPackage {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Validate 校验绑定表：包名必须在冻结清单内，操作必须已注册且属于允许表面，
// 操作 ID 不得伪装成旧脚本或上游 CLI，且同一包内不得重复绑定同一操作。
func (b *Binder) Validate(bindings []Binding) (*BindingTable, error) {
	if b.Registry == nil {
		return nil, &contracts.Error{
			Code:    CodeSkillUnboundOperation,
			Message: "没有契约注册表，无法校验 Skill 绑定",
		}
	}
	table := &BindingTable{byPackage: make(map[string][]Binding)}
	seen := make(map[string]map[string]bool)
	// nil 按冻结清单校验，不能静默跳过包名校验；显式集合按调用方集合校验。
	allowed := b.Packages
	if allowed == nil {
		allowed = make(map[string]bool)
		for _, pkg := range contracts.FrozenSkillPackages() {
			allowed[pkg] = true
		}
	}
	for _, binding := range bindings {
		if strings.TrimSpace(binding.Package) == "" {
			return nil, &contracts.Error{Code: CodeSkillPackageUnknown, Message: "绑定缺少 Skill 包名"}
		}
		if !allowed[binding.Package] {
			return nil, &contracts.Error{
				Code:    CodeSkillPackageUnknown,
				Message: "绑定引用了不在冻结清单中的 Skill 包: " + binding.Package,
			}
		}
		if isLegacyReference(binding.OperationID) {
			return nil, &contracts.Error{
				Code:    CodeSkillLegacyBinding,
				Message: "绑定不得指向旧脚本或上游 CLI: " + binding.OperationID,
				Details: mustRaw(map[string]string{"package": binding.Package, "operation": binding.OperationID}),
			}
		}
		spec, ok := b.Registry.Lookup(binding.OperationID)
		if !ok {
			return nil, &contracts.Error{
				Code:    CodeSkillUnboundOperation,
				Message: "绑定指向未注册的原生操作: " + binding.OperationID,
				Details: mustRaw(map[string]string{"package": binding.Package, "operation": binding.OperationID}),
			}
		}
		if !bindingSurface[spec.Surface] {
			return nil, &contracts.Error{
				Code:    CodeSkillUnboundOperation,
				Message: "绑定指向不可执行的表面: " + string(spec.Surface),
			}
		}
		if spec.Removed || spec.Group {
			return nil, &contracts.Error{
				Code:    CodeSkillUnboundOperation,
				Message: "绑定指向已移除或分组的操作: " + binding.OperationID,
			}
		}
		perPackage := seen[binding.Package]
		if perPackage == nil {
			perPackage = make(map[string]bool)
			seen[binding.Package] = perPackage
		}
		if perPackage[binding.OperationID] {
			return nil, &contracts.Error{
				Code:    CodeSkillDuplicateBinding,
				Message: "同一包内重复绑定操作: " + binding.OperationID,
			}
		}
		perPackage[binding.OperationID] = true
		table.byPackage[binding.Package] = append(table.byPackage[binding.Package], binding)
	}
	return table, nil
}

// isLegacyReference 检测操作 ID 是否伪装成旧脚本或上游 CLI 命令。
func isLegacyReference(operation string) bool {
	lower := strings.ToLower(strings.TrimSpace(operation))
	if lower == "" {
		return true
	}
	// 原生 operation 只允许字母、数字、点、下划线与连字符。
	for _, r := range lower {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
		default:
			return true
		}
	}
	if strings.HasPrefix(lower, "cli.process") || strings.HasPrefix(lower, "cli.shell") {
		return true
	}
	for _, ext := range legacyExtensions {
		if strings.HasSuffix(lower, ext) || strings.Contains(lower, ext+"/") {
			return true
		}
	}
	for _, prefix := range legacyPrefixes {
		if lower == prefix ||
			strings.HasPrefix(lower, prefix+".") ||
			strings.HasPrefix(lower, prefix+" ") ||
			strings.HasPrefix(lower, prefix+"-") ||
			strings.HasPrefix(lower, prefix+"_") {
			return true
		}
	}
	// 上游 CLI 子命令形如 "seo reports run"，带空格即非原生 operation ID，
	// 上面的字符白名单已经会拒绝，这里无需额外分支。
	return false
}
