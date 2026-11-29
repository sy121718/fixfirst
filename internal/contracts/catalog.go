package contracts

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// catalog_data.json 与 docs/reference/contract-manifest.json 保持字节一致，
// 由契约测试防止漂移；二进制因此无需依赖运行目录中的文档文件。
//
//go:embed catalog_data.json
var catalogData []byte

type helpFlag struct {
	Name        string `json:"name"`
	ValueName   string `json:"valueName"`
	Type        string `json:"type"`
	Default     string `json:"default,omitempty"`
	Description string `json:"description"`
}

type helpArgument struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type helpEntry struct {
	Path          string         `json:"path"`
	TopLevel      string         `json:"topLevel"`
	Depth         int            `json:"depth"`
	IsGroup       bool           `json:"isGroup"`
	Usage         string         `json:"usage"`
	Arguments     []helpArgument `json:"arguments"`
	Flags         []helpFlag     `json:"flags"`
	HelpSHA256    string         `json:"helpSha256"`
	SourceLocator string         `json:"sourceLocator"`
}

type reportEntry struct {
	ID            string `json:"id"`
	Category      string `json:"category"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	DescribeRef   string `json:"describeRef"`
	SourceLocator string `json:"sourceLocator"`
}

type removedEntry struct {
	ID            string `json:"id"`
	RemovedIn     string `json:"removedIn"`
	Replacement   string `json:"replacement"`
	Migration     string `json:"migration"`
	SourceLocator string `json:"sourceLocator"`
}

type renamedEntry struct {
	Replacement string `json:"replacement"`
	Notice      string `json:"notice"`
}

type removedCommandEntry struct {
	Command     string `json:"command"`
	Replacement string `json:"replacement"`
	Notice      string `json:"notice"`
}

type removedFlagEntry struct {
	Command string `json:"command"`
	Flag    string `json:"flag"`
	Notice  string `json:"notice"`
}

type manifestData struct {
	Schema   string         `json:"schema"`
	Baseline Baseline       `json:"baseline"`
	Counts   map[string]int `json:"counts"`
	CLI      struct {
		Commands           []string                `json:"commands"`
		Aliases            map[string]string       `json:"aliases"`
		Renamed            map[string]renamedEntry `json:"renamed"`
		RemovedCommands    []removedCommandEntry   `json:"removedCommands"`
		RemovedFlags       []removedFlagEntry      `json:"removedFlags"`
		HelpEntries        []helpEntry             `json:"helpEntries"`
		CapabilityRemovals []removedEntry          `json:"capabilityRemovals"`
	} `json:"cli"`
	Reports              []reportEntry `json:"reports"`
	MCPTools             []string      `json:"mcpTools"`
	ReportSections       []string      `json:"reportSections"`
	HostedReportSections []string      `json:"hostedReportSections"`
	ResearchActions      []string      `json:"researchActions"`
	SubmitActions        []string      `json:"submitActions"`
	SkillPackages        []string      `json:"skillPackages"`
}

var frozenManifest = mustLoadManifest()

func mustLoadManifest() *manifestData {
	var m manifestData
	if err := json.Unmarshal(catalogData, &m); err != nil {
		panic(fmt.Sprintf("契约清单解析失败: %v", err))
	}
	if m.Baseline.Commit == "" || m.Schema == "" {
		panic("契约清单缺少基线信息")
	}
	return &m
}

// FrozenBaseline 返回冻结的上游基线；调用方不得修改返回值。
func FrozenBaseline() Baseline {
	return frozenManifest.Baseline
}

// FrozenSkillPackages 返回冻结的 Skill 包清单副本；调用方可安全修改。
// 供 Binder 在 Packages 为 nil 时按冻结清单校验包名。
func FrozenSkillPackages() []string {
	return append([]string(nil), frozenManifest.SkillPackages...)
}

// ManifestRegistry 是只读的冻结操作目录。
type ManifestRegistry struct {
	specs    []OperationSpec
	byID     map[string]OperationSpec
	aliases  map[string]string
	counts   map[string]int
	commands []string
}

// NewRegistry 从内置冻结清单构建目录。
func NewRegistry() *ManifestRegistry {
	m := frozenManifest
	r := &ManifestRegistry{
		byID:     make(map[string]OperationSpec),
		aliases:  make(map[string]string, len(m.CLI.Aliases)),
		counts:   make(map[string]int, len(m.Counts)),
		commands: append([]string(nil), m.CLI.Commands...),
	}
	for k, v := range m.CLI.Aliases {
		r.aliases[k] = v
	}
	for k, v := range m.Counts {
		r.counts[k] = v
	}

	commit := m.Baseline.Commit

	for _, h := range m.CLI.HelpEntries {
		p := cliPolicy(h.Path)
		deprecated := false
		migration := ""
		if renamed, ok := m.CLI.Renamed[h.Path]; ok {
			deprecated = true
			migration = renamed.Notice
		}
		r.add(OperationSpec{
			ID:        "cli." + strings.ReplaceAll(h.Path, " ", "."),
			Surface:   SurfaceCLI,
			Operation: h.Path,
			InputSchema: mustJSON(map[string]any{
				"kind":       "cli_help",
				"usage":      h.Usage,
				"arguments":  h.Arguments,
				"flags":      h.Flags,
				"helpSha256": h.HelpSHA256,
			}),
			OutputContract: "cli.json.v1",
			RequiredScope:  p.scope,
			RequiresDB:     p.db,
			Permissions:    p.perms,
			SourceCommit:   commit,
			SourceLocator:  h.SourceLocator,
			MappingStatus:  "planned",
			Group:          h.IsGroup,
			Deprecated:     deprecated,
			Migration:      migration,
		})
	}

	for _, rep := range m.Reports {
		r.add(OperationSpec{
			ID:             "report." + rep.ID,
			Surface:        SurfaceReport,
			Operation:      rep.ID,
			InputSchema:    mustJSON(map[string]any{"kind": "report_describe", "describeRef": rep.DescribeRef}),
			OutputContract: "report.result.v1",
			RequiredScope:  ScopeSite,
			RequiresDB:     true,
			Permissions:    []string{"site_read"},
			SourceCommit:   commit,
			SourceLocator:  rep.SourceLocator,
			MappingStatus:  "planned",
		})
	}

	for _, tool := range m.MCPTools {
		p := mcpPolicy(tool)
		r.add(OperationSpec{
			ID:             "mcp." + tool,
			Surface:        SurfaceMCP,
			Operation:      tool,
			InputSchema:    mustJSON(map[string]any{"kind": "mcp_tool", "tool": tool}),
			OutputContract: "mcp.tool_result.v1",
			RequiredScope:  p.scope,
			RequiresDB:     p.db,
			Permissions:    p.perms,
			SourceCommit:   commit,
			SourceLocator:  "packages/mcp/src/index.ts:81-84",
			MappingStatus:  "planned",
		})
	}

	for _, section := range m.ReportSections {
		r.add(OperationSpec{
			ID:             "section." + section,
			Surface:        SurfaceSection,
			Operation:      section,
			InputSchema:    mustJSON(map[string]any{"kind": "report_section", "section": section, "hosted": false}),
			OutputContract: "report.section.v1",
			RequiredScope:  ScopeSite,
			RequiresDB:     true,
			Permissions:    []string{"site_read"},
			SourceCommit:   commit,
			SourceLocator:  "packages/core/src/commands/report.ts:78-115",
			MappingStatus:  "planned",
		})
	}

	for _, section := range m.HostedReportSections {
		r.add(OperationSpec{
			ID:             "section." + section,
			Surface:        SurfaceSection,
			Operation:      section,
			InputSchema:    mustJSON(map[string]any{"kind": "report_section", "section": section, "hosted": true}),
			OutputContract: "report.section.v1",
			RequiredScope:  ScopeSite,
			RequiresDB:     true,
			Permissions:    []string{"site_read"},
			SourceCommit:   commit,
			SourceLocator:  "packages/core/src/commands/audit.ts:113（托管 weekly-audit）",
			MappingStatus:  "planned",
		})
	}

	for _, action := range m.ResearchActions {
		r.add(OperationSpec{
			ID:             "research." + action,
			Surface:        SurfaceResearch,
			Operation:      action,
			InputSchema:    mustJSON(map[string]any{"kind": "research_action", "action": action}),
			OutputContract: "research.result.v1",
			RequiredScope:  ScopeSite,
			RequiresDB:     true,
			Permissions:    []string{"site_read", "budget_approval"},
			SourceCommit:   commit,
			SourceLocator:  "docs/02-capability-matrix.md:190",
			MappingStatus:  "planned",
		})
	}

	for _, action := range m.SubmitActions {
		r.add(OperationSpec{
			ID:             "submit." + action,
			Surface:        SurfaceSubmit,
			Operation:      action,
			InputSchema:    mustJSON(map[string]any{"kind": "submit_action", "action": action}),
			OutputContract: "submit.result.v1",
			RequiredScope:  ScopeSite,
			RequiresDB:     true,
			Permissions:    []string{"site_write", "budget_approval"},
			SourceCommit:   commit,
			SourceLocator:  "docs/02-capability-matrix.md:192",
			MappingStatus:  "planned",
		})
	}

	for _, pkg := range m.SkillPackages {
		r.add(OperationSpec{
			ID:             "skill." + pkg,
			Surface:        SurfaceSkill,
			Operation:      pkg,
			InputSchema:    mustJSON(map[string]any{"kind": "skill_package", "package": pkg}),
			OutputContract: "skill.package.v1",
			RequiredScope:  ScopeWorkspace,
			RequiresDB:     true,
			Permissions:    []string{"workspace_admin"},
			SourceCommit:   commit,
			SourceLocator:  "docs/02-capability-matrix.md:221-241",
			MappingStatus:  "planned",
		})
	}

	// 已移除命令保留迁移入口，命中时返回明确说明，不复活为现行功能。
	for _, rem := range m.CLI.RemovedCommands {
		r.add(OperationSpec{
			ID:        "removed.command." + strings.ReplaceAll(rem.Command, " ", "."),
			Surface:   SurfaceRemoved,
			Operation: rem.Command,
			InputSchema: mustJSON(map[string]any{
				"kind":        "removed_command",
				"replacement": rem.Replacement,
			}),
			OutputContract: "removed.migration.v1",
			RequiredScope:  ScopeDevice,
			RequiresDB:     false,
			Permissions:    []string{"local_admin"},
			SourceCommit:   commit,
			SourceLocator:  "packages/cli/src/renames.ts:REMOVED",
			MappingStatus:  "removed",
			Removed:        true,
			Migration:      rem.Notice,
		})
	}

	for _, rem := range m.CLI.CapabilityRemovals {
		r.add(OperationSpec{
			ID:             "removed." + rem.ID,
			Surface:        SurfaceRemoved,
			Operation:      rem.ID,
			InputSchema:    mustJSON(map[string]any{"kind": "removed_operation"}),
			OutputContract: "removed.migration.v1",
			RequiredScope:  ScopeDevice,
			RequiresDB:     false,
			Permissions:    []string{"local_admin"},
			SourceCommit:   commit,
			SourceLocator:  rem.SourceLocator,
			MappingStatus:  "removed",
			Removed:        true,
			Migration:      rem.Migration,
		})
	}

	return r
}

func (r *ManifestRegistry) add(spec OperationSpec) {
	if _, exists := r.byID[spec.ID]; exists {
		panic("重复的操作 ID: " + spec.ID)
	}
	r.specs = append(r.specs, spec)
	r.byID[spec.ID] = spec
}

// Catalog 返回目录副本，调用方修改不影响注册表。
func (r *ManifestRegistry) Catalog() []OperationSpec {
	out := make([]OperationSpec, len(r.specs))
	copy(out, r.specs)
	return out
}

// Lookup 按操作 ID 查找契约。
func (r *ManifestRegistry) Lookup(operation string) (OperationSpec, bool) {
	spec, ok := r.byID[operation]
	return spec, ok
}

// Aliases 返回冻结的别名关系副本。
func (r *ManifestRegistry) Aliases() map[string]string {
	out := make(map[string]string, len(r.aliases))
	for k, v := range r.aliases {
		out[k] = v
	}
	return out
}

// Counts 返回冻结清单中的计数副本。
func (r *ManifestRegistry) Counts() map[string]int {
	out := make(map[string]int, len(r.counts))
	for k, v := range r.counts {
		out[k] = v
	}
	return out
}

// Commands 返回冻结的 59 个顶层命令副本。
func (r *ManifestRegistry) Commands() []string {
	return append([]string(nil), r.commands...)
}

type opPolicy struct {
	scope ScopeLevel
	db    bool
	perms []string
}

// cliPolicy 按具体子动作声明作用域，不按顶层命令统一猜测。
func cliPolicy(path string) opPolicy {
	top := strings.SplitN(path, " ", 2)[0]

	switch {
	case path == "reports list" || path == "reports describe":
		return opPolicy{ScopeDevice, false, []string{"local_admin"}}
	case path == "reports run":
		return opPolicy{ScopeSite, true, []string{"site_read"}}
	case path == "site new":
		return opPolicy{ScopeWorkspace, true, []string{"workspace_admin"}}
	case path == "site guide" || path == "site check":
		return opPolicy{ScopeSite, true, []string{"site_read"}}
	case strings.HasSuffix(path, " report") &&
		(strings.HasPrefix(path, "analytics ") || strings.HasPrefix(path, "providers ")):
		return opPolicy{ScopeSite, true, []string{"site_read"}}
	case strings.HasPrefix(path, "providers run"):
		return opPolicy{ScopeSite, true, []string{"site_read", "budget_approval"}}
	}

	switch top {
	case "doctor", "privacy", "telemetry", "reset", "cache", "logs", "mcp", "feedback", "setup":
		return opPolicy{ScopeDevice, false, []string{"local_admin"}}
	case "init", "start":
		// 首次 bootstrap 使用狭窄的 device 级初始化事务。
		return opPolicy{ScopeDevice, true, []string{"local_admin", "bootstrap"}}
	case "status":
		return opPolicy{ScopeWorkspace, true, workspacePerms(path)}
	case "auth", "sites", "login", "logout", "skill", "providers", "analytics":
		return opPolicy{ScopeWorkspace, true, workspacePerms(path)}
	case "reports":
		return opPolicy{ScopeDevice, false, []string{"local_admin"}}
	case "site":
		return opPolicy{ScopeWorkspace, true, workspacePerms(path)}
	case "submit":
		return opPolicy{ScopeSite, true, []string{"site_write", "budget_approval"}}
	case "research":
		return opPolicy{ScopeSite, true, []string{"site_read", "budget_approval"}}
	default:
		return opPolicy{ScopeSite, true, []string{"site_read"}}
	}
}

func workspacePerms(path string) []string {
	for _, verb := range []string{
		"login", "logout", "connect", "disconnect", "install", "remove",
		"use", "setup-client", "refresh",
	} {
		if strings.Contains(path, verb) {
			return []string{"workspace_admin"}
		}
	}
	return []string{"workspace_member"}
}

func mcpPolicy(tool string) opPolicy {
	base := []string{"remote_client"}
	switch tool {
	case "seo_sites", "seo_list_providers", "seo_describe_provider":
		return opPolicy{ScopeWorkspace, true, append(base, "workspace_member")}
	case "seo_submit":
		return opPolicy{ScopeSite, true, append(base, "site_write", "budget_approval")}
	case "seo_research", "seo_run_provider":
		return opPolicy{ScopeSite, true, append(base, "site_read", "budget_approval")}
	default:
		return opPolicy{ScopeSite, true, append(base, "site_read")}
	}
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("冻结契约序列化失败: %v", err))
	}
	return b
}
