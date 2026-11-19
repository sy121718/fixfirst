package contract_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
)

type baselineFile struct {
	Version      string   `json:"version"`
	Tag          string   `json:"tag"`
	Commit       string   `json:"commit"`
	Repository   string   `json:"repository"`
	CommandCount int      `json:"commandCount"`
	ReportCount  int      `json:"reportCount"`
	HelpEntries  int      `json:"helpEntries"`
	Commands     []string `json:"commands"`
	ReportIDs    []string `json:"reportIds"`
	CapturedAt   string   `json:"capturedAt"`
	Method       string   `json:"method"`
}

type reportsFile struct {
	Reports []struct {
		ID          string `json:"id"`
		Category    string `json:"category"`
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"reports"`
}

type flagAlias struct {
	Command  string `json:"command"`
	Alias    string `json:"alias"`
	Target   string `json:"target"`
	Evidence string `json:"evidence"`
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

type capabilityRemoval struct {
	ID            string `json:"id"`
	RemovedIn     string `json:"removedIn"`
	Replacement   string `json:"replacement"`
	Migration     string `json:"migration"`
	SourceLocator string `json:"sourceLocator"`
}

type manifestFile struct {
	Schema   string             `json:"schema"`
	Baseline contracts.Baseline `json:"baseline"`
	Counts   map[string]int     `json:"counts"`
	CLI      struct {
		Commands           []string                `json:"commands"`
		Aliases            map[string]string       `json:"aliases"`
		FlagAliases        []flagAlias             `json:"flagAliases"`
		Renamed            map[string]renamedEntry `json:"renamed"`
		RemovedCommands    []removedCommandEntry   `json:"removedCommands"`
		RemovedFlags       []removedFlagEntry      `json:"removedFlags"`
		CapabilityRemovals []capabilityRemoval     `json:"capabilityRemovals"`
	} `json:"cli"`
	SourceVerification struct {
		Method          string `json:"method"`
		MCPRegistration struct {
			StandardTools               int  `json:"standardTools"`
			SharedTools                 int  `json:"sharedTools"`
			LocalExtraTools             int  `json:"localExtraTools"`
			ProviderExtensionTools      int  `json:"providerExtensionTools"`
			LegacyReportToolsRegistered bool `json:"legacyReportToolsRegistered"`
		} `json:"mcpRegistration"`
		ReportRegistry struct {
			Categories int `json:"categories"`
			Reports    int `json:"reports"`
		} `json:"reportRegistry"`
		HiddenCommandAliases []struct {
			From     string `json:"from"`
			To       string `json:"to"`
			Evidence string `json:"evidence"`
		} `json:"hiddenCommandAliases"`
		FlagAliases        []flagAlias `json:"flagAliases"`
		RenamedCommands    int         `json:"renamedCommands"`
		RemovedCommands    int         `json:"removedCommands"`
		RemovedFlags       int         `json:"removedFlags"`
		CapabilityRemovals int         `json:"capabilityRemovals"`
		HiddenFlagsFound   bool        `json:"hiddenFlagsFound"`
	} `json:"sourceVerification"`
}

type behaviorCase struct {
	Args     []string `json:"args"`
	ExitCode int      `json:"exitCode"`
	Stdout   string   `json:"stdout"`
	Stderr   string   `json:"stderr"`
}

type behaviorFixture struct {
	Schema string         `json:"schema"`
	Cases  []behaviorCase `json:"cases"`
}

type reportDescribeFile struct {
	Report struct {
		ID          string `json:"id"`
		Category    string `json:"category"`
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"report"`
}

var expectedMCPTools = []string{
	"seo_sites", "seo_next", "seo_report", "seo_page", "seo_compare",
	"seo_index", "seo_submit", "seo_research", "seo_data", "seo_lint",
	"seo_crawl", "seo_internal_links", "seo_list_providers",
	"seo_describe_provider", "seo_run_provider",
}

var expectedSections = []string{
	"overview", "quick-wins", "low-ctr", "striking-distance", "second-page",
	"content-decay", "cannibalization", "traffic-drop", "ai-queries",
	"image-search", "bing", "issues", "google-updates", "progress", "teardown",
}

var expectedResearchActions = []string{
	"keyword_metrics", "ranked_keywords", "serp", "competitors", "backlinks",
	"link_gap", "ai_answers", "top_pages", "pages_by_backlinks",
	"keyword_ideas", "serp_overlap", "index_check", "mentions",
}

var expectedSubmitActions = []string{
	"indexnow_key", "indexnow", "indexmysite",
	"indexmysite_status", "indexmysite_approve", "indexmysite_connect",
}

var expectedSkills = []string{
	"seo", "seo-daily-monitoring", "seo-site-onboarding", "wp-gsc-seo",
	"content-writer", "content-auditor", "keyword-research", "serp-analysis",
	"competitor-analysis", "content-gap-analysis", "on-page-seo-checker",
	"geo", "geo-content-optimizer", "semrush", "pagespeed-audit",
	"avoid-ai-writing", "relay-image-generation", "namecheap-dns", "alidns-dns",
}

var expectedRemoved = []string{
	"removed.llms-txt-geo-readiness",
	"removed.rank-tracking",
	"removed.monthly-narrative-report",
	"removed.report-discovery-tools",
}

var expectedRenamed = map[string]string{
	"refresh-priorities":  "seo report",
	"query-cluster":       "seo report",
	"quick-wins":          "seo report --section quick-wins",
	"ctr-underperformers": "seo report --section low-ctr",
	"striking-distance":   "seo report --section striking-distance",
	"second-page":         "seo report --section second-page",
	"decaying":            "seo report --section content-decay",
	"cannibal":            "seo report --section cannibalization",
	"traffic-anomaly":     "seo report --section traffic-drop",
	"page-opportunities":  "seo page --url <url>",
	"audit-page":          "seo page --url <url>",
	"url-inspect":         "seo page --url <url>",
	"segment-impact":      "seo compare --date <date>",
	"update-correlate":    "seo compare --date <date>",
	"update-postmortem":   "seo compare --date <date>",
	"link-recover":        "seo index",
	"gsc-query":           "seo data",
}

var expectedRemovedCommands = []string{
	"agent-readiness",
	"ai-readiness",
	"community-intent",
	"entity-readiness",
	"llms",
	"monthly-report",
	"okf",
	"pseo",
	"report-narrative",
	"seo-to-ai-query",
	"server-logs",
	"links",
	"export knowledge",
	"export monthly",
	"export narrative",
	"export pseo",
	"indexnow",
	"providers semrush",
	"providers limits",
	"providers spend",
	"providers dataforseo limits",
	"providers dataforseo spend",
	"providers ahrefs limits",
	"change-log",
	"client",
	"project",
	"projects",
	"content-groups",
	"crawl-diff",
	"crawl-reports",
	"diagnose",
	"diagnose-property",
	"export diagnose",
	"index-watch",
	"monitoring",
	"schedule",
	"technical-watch",
	"tests",
}

// TestFrozenCatalog 冻结 59 顶层命令、128 帮助入口、28 报告、15 MCP 工具、
// 15 主报告 sections、13 research 动作、6 submit 动作、19 Skills 与移除项。
func TestFrozenCatalog(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	ref := filepath.Join(root, "docs", "reference")

	baseline := readJSON[baselineFile](t, filepath.Join(ref, "baseline.json"))
	help := readJSON[map[string]string](t, filepath.Join(ref, "upstream-help.json"))
	upstreamReports := readJSON[reportsFile](t, filepath.Join(ref, "upstream-reports.json"))

	docsManifest := readFile(t, filepath.Join(ref, "contract-manifest.json"))
	embeddedManifest := readFile(t, filepath.Join(root, "internal", "contracts", "catalog_data.json"))
	if !bytes.Equal(docsManifest, embeddedManifest) {
		t.Fatalf("docs 清单与内置清单不一致，请重新生成契约清单")
	}

	var mf manifestFile
	if err := json.Unmarshal(docsManifest, &mf); err != nil {
		t.Fatalf("解析契约清单失败: %v", err)
	}
	if mf.Schema != "mygo-seo/contract-manifest/v1" {
		t.Fatalf("清单 schema 不符: %q", mf.Schema)
	}

	reg := contracts.NewRegistry()
	specs := reg.Catalog()

	bySurface := make(map[contracts.Surface][]contracts.OperationSpec)
	for _, spec := range specs {
		bySurface[spec.Surface] = append(bySurface[spec.Surface], spec)
	}

	t.Run("基线信息", func(t *testing.T) {
		fb := contracts.FrozenBaseline()
		if fb.Tag != "v0.24.0" || fb.Commit != "dc76da230f2b21c1272db22097ce07bbc95bcf2d" {
			t.Fatalf("冻结基线不符: %+v", fb)
		}
		if fb.Tag != baseline.Tag || fb.Commit != baseline.Commit ||
			fb.UpstreamRepository != baseline.Repository || fb.PackageVersion != baseline.Version {
			t.Fatalf("内置基线与 baseline.json 不一致")
		}
		if mf.Baseline != fb {
			t.Fatalf("清单基线与内置基线不一致")
		}
	})

	t.Run("计数", func(t *testing.T) {
		counts := reg.Counts()
		want := map[string]int{
			"cliTopLevelCommands":  59,
			"cliHelpEntries":       128,
			"reports":              28,
			"mcpTools":             15,
			"reportSections":       15,
			"hostedReportSections": 1,
			"researchActions":      13,
			"submitActions":        6,
			"skillPackages":        19,
			"renamedCommands":      17,
			"removedCommands":      38,
			"removedFlags":         14,
			"capabilityRemovals":   4,
			"removed":              42,
		}
		for k, v := range want {
			if counts[k] != v {
				t.Errorf("计数 %s = %d，期望 %d", k, counts[k], v)
			}
		}
		if len(specs) != 267 {
			t.Fatalf("操作总数 = %d，期望 267", len(specs))
		}
		if len(help) != 128 {
			t.Fatalf("help 条目 = %d，期望 128", len(help))
		}
	})

	t.Run("59 个顶层命令与 128 个帮助入口", func(t *testing.T) {
		cliSpecs := bySurface[contracts.SurfaceCLI]
		if len(cliSpecs) != 128 {
			t.Fatalf("CLI 契约 = %d，期望 128", len(cliSpecs))
		}
		if len(baseline.Commands) != 59 || baseline.CommandCount != 59 {
			t.Fatalf("baseline 命令数不符")
		}
		if !equalStrings(mf.CLI.Commands, baseline.Commands) {
			t.Fatalf("清单命令顺序与 baseline 不一致")
		}

		helpPaths := make(map[string]bool, len(help))
		for p := range help {
			helpPaths[p] = true
		}
		specPaths := make(map[string]bool, len(cliSpecs))
		topLevel := make(map[string]bool)
		groupCount := 0
		for _, spec := range cliSpecs {
			if specPaths[spec.Operation] {
				t.Fatalf("重复 CLI 入口: %s", spec.Operation)
			}
			specPaths[spec.Operation] = true
			if !helpPaths[spec.Operation] {
				t.Fatalf("契约路径不在冻结帮助中: %s", spec.Operation)
			}
			if !strings.Contains(spec.Operation, " ") {
				topLevel[spec.Operation] = true
			}
			if spec.Group {
				groupCount++
			}
			text, ok := help[spec.Operation]
			if !ok {
				continue
			}
			sum := sha256.Sum256([]byte(text))
			var schema struct {
				HelpSHA256 string `json:"helpSha256"`
				Flags      []struct {
					Name string `json:"name"`
					Type string `json:"type"`
				} `json:"flags"`
			}
			if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
				t.Fatalf("%s 的输入 schema 不是合法 JSON: %v", spec.Operation, err)
			}
			if schema.HelpSHA256 != hex.EncodeToString(sum[:]) {
				t.Errorf("%s 的帮助哈希不匹配（帮助文本已漂移）", spec.Operation)
			}
		}
		for p := range helpPaths {
			if !specPaths[p] {
				t.Fatalf("冻结帮助入口缺少契约: %s", p)
			}
		}
		commandSet := stringSet(baseline.Commands)
		for cmd := range topLevel {
			if !commandSet[cmd] {
				t.Fatalf("顶层入口不在 59 命令中: %s", cmd)
			}
		}
		if len(topLevel) != 59 {
			t.Fatalf("顶层入口 = %d，期望 59", len(topLevel))
		}
		if groupCount != 13 {
			t.Fatalf("分组入口 = %d，期望 13", groupCount)
		}
	})

	t.Run("别名与移除项独立", func(t *testing.T) {
		aliases := reg.Aliases()
		if len(aliases) != 2 || aliases["init"] != "start" || aliases["status"] != "doctor" {
			t.Fatalf("别名集合不符: %v", aliases)
		}
		commandSet := stringSet(baseline.Commands)
		for from, to := range aliases {
			if from == to {
				t.Fatalf("别名自指: %s", from)
			}
			if !commandSet[from] || !commandSet[to] {
				t.Fatalf("别名端点不在命令集中: %s -> %s", from, to)
			}
		}

		removedSpecs := bySurface[contracts.SurfaceRemoved]
		if len(removedSpecs) != 42 {
			t.Fatalf("移除项 = %d，期望 38 命令 + 4 能力", len(removedSpecs))
		}
		var commandRemovals, capabilityRemovals []contracts.OperationSpec
		for _, spec := range removedSpecs {
			if strings.HasPrefix(spec.ID, "removed.command.") {
				commandRemovals = append(commandRemovals, spec)
			} else {
				capabilityRemovals = append(capabilityRemovals, spec)
			}
			if spec.Migration == "" {
				t.Errorf("%s 缺少迁移说明", spec.ID)
			}
			if !spec.Removed || spec.MappingStatus != "removed" {
				t.Errorf("%s 的移除标记不一致", spec.ID)
			}
			if commandSet[spec.Operation] {
				t.Errorf("移除项与现行命令重名: %s", spec.Operation)
			}
			for _, rid := range baseline.ReportIDs {
				if spec.Operation == rid {
					t.Errorf("移除项与现行报告重名: %s", spec.Operation)
				}
			}
		}
		if len(commandRemovals) != 38 {
			t.Fatalf("移除命令 = %d，期望 38", len(commandRemovals))
		}
		if len(capabilityRemovals) != 4 {
			t.Fatalf("能力移除 = %d，期望 4", len(capabilityRemovals))
		}
		if !equalStringSets(specOperations(commandRemovals), expectedRemovedCommands) {
			t.Fatalf("移除命令集合不符: %v", specOperations(commandRemovals))
		}
		if !equalStringSets(specIDs(capabilityRemovals), expectedRemoved) {
			t.Fatalf("能力移除集合不符: %v", specIDs(capabilityRemovals))
		}

		if len(mf.CLI.RemovedCommands) != 38 {
			t.Fatalf("清单移除命令 = %d，期望 38", len(mf.CLI.RemovedCommands))
		}
		for _, entry := range mf.CLI.RemovedCommands {
			if entry.Command == "" || entry.Notice == "" {
				t.Errorf("移除命令证据不完整: %+v", entry)
			}
			if !strings.Contains(entry.Notice, "was removed") {
				t.Errorf("%s 的迁移文案缺少移除说明", entry.Command)
			}
		}

		if len(mf.CLI.RemovedFlags) != 14 {
			t.Fatalf("移除标志 = %d，期望 14", len(mf.CLI.RemovedFlags))
		}
		globalFlags := make(map[string]bool)
		internalLinkFlags := 0
		for _, entry := range mf.CLI.RemovedFlags {
			if entry.Command == "*" {
				globalFlags[entry.Flag] = true
			}
			if entry.Command == "internal-links" {
				internalLinkFlags++
			}
			if entry.Notice == "" {
				t.Errorf("移除标志 %s 缺少迁移说明", entry.Flag)
			}
		}
		if len(globalFlags) != 2 || !globalFlags["--project"] || !globalFlags["--client"] {
			t.Fatalf("全局移除标志不符: %v", globalFlags)
		}
		if internalLinkFlags != 12 {
			t.Fatalf("internal-links 移除标志 = %d，期望 12", internalLinkFlags)
		}

		for _, alias := range aliases {
			for _, spec := range removedSpecs {
				if strings.HasSuffix(spec.Operation, alias) {
					t.Errorf("别名与移除项混用: %s", spec.ID)
				}
			}
		}
	})

	t.Run("17 个弃用命令映射", func(t *testing.T) {
		if len(mf.CLI.Renamed) != 17 {
			t.Fatalf("弃用命令 = %d，期望 17", len(mf.CLI.Renamed))
		}
		commandSet := stringSet(baseline.Commands)
		deprecatedCount := 0
		for _, spec := range bySurface[contracts.SurfaceCLI] {
			if spec.Deprecated {
				deprecatedCount++
			}
		}
		if deprecatedCount != 17 {
			t.Fatalf("契约为弃用的命令 = %d，期望 17", deprecatedCount)
		}
		for command, expectedReplacement := range expectedRenamed {
			entry, ok := mf.CLI.Renamed[command]
			if !ok {
				t.Fatalf("缺少弃用映射: %s", command)
			}
			if entry.Replacement != expectedReplacement {
				t.Fatalf("%s 的新入口 = %q，期望 %q", command, entry.Replacement, expectedReplacement)
			}
			if !commandSet[command] {
				t.Fatalf("弃用命令不在 59 命令中: %s", command)
			}
			spec, ok := reg.Lookup("cli." + strings.ReplaceAll(command, " ", "."))
			if !ok {
				t.Fatalf("弃用命令缺少契约: %s", command)
			}
			if !spec.Deprecated || spec.Removed {
				t.Fatalf("%s 的弃用标记不一致", command)
			}
			if spec.Migration != entry.Notice || !strings.Contains(spec.Migration, "stops working in 1.0.0") {
				t.Fatalf("%s 的迁移文案不符: %q", command, spec.Migration)
			}
		}
		for command := range mf.CLI.Renamed {
			if _, ok := expectedRenamed[command]; !ok {
				t.Fatalf("出现未冻结的弃用命令: %s", command)
			}
		}
	})

	t.Run("源码核对", func(t *testing.T) {
		sv := mf.SourceVerification
		if sv.Method == "" {
			t.Fatalf("缺少源码核对方法说明")
		}
		if sv.MCPRegistration.StandardTools != 15 ||
			sv.MCPRegistration.SharedTools != 10 ||
			sv.MCPRegistration.LocalExtraTools != 2 ||
			sv.MCPRegistration.ProviderExtensionTools != 3 {
			t.Fatalf("MCP 注册核对口径不符: %+v", sv.MCPRegistration)
		}
		if sv.MCPRegistration.StandardTools !=
			sv.MCPRegistration.SharedTools+sv.MCPRegistration.LocalExtraTools+sv.MCPRegistration.ProviderExtensionTools {
			t.Fatalf("MCP 工具分项与总数不一致")
		}
		if sv.MCPRegistration.LegacyReportToolsRegistered {
			t.Fatalf("本地 MCP 不应注册旧报告工具集")
		}
		if sv.ReportRegistry.Categories != 8 || sv.ReportRegistry.Reports != 28 {
			t.Fatalf("报告注册核对口径不符: %+v", sv.ReportRegistry)
		}
		if sv.RenamedCommands != 17 || sv.RemovedCommands != 38 ||
			sv.RemovedFlags != 14 || sv.CapabilityRemovals != 4 {
			t.Fatalf("弃用/移除源码核对口径不符: %+v", sv)
		}
		if len(sv.HiddenCommandAliases) < 2 {
			t.Fatalf("隐藏命令别名核对不足: %d", len(sv.HiddenCommandAliases))
		}
		aliases := reg.Aliases()
		for _, hidden := range sv.HiddenCommandAliases {
			if hidden.From == "" || hidden.To == "" || hidden.Evidence == "" {
				t.Fatalf("隐藏别名证据不完整: %+v", hidden)
			}
			if aliases[hidden.From] != hidden.To {
				t.Fatalf("源码核对的别名未进入冻结集合: %s -> %s", hidden.From, hidden.To)
			}
		}
		if len(sv.FlagAliases) < 4 {
			t.Fatalf("标志别名核对不足: %d", len(sv.FlagAliases))
		}
		commandSet := stringSet(baseline.Commands)
		for _, flag := range sv.FlagAliases {
			if flag.Command == "" || flag.Alias == "" || flag.Target == "" || flag.Evidence == "" {
				t.Fatalf("标志别名证据不完整: %+v", flag)
			}
			if !commandSet[flag.Command] {
				t.Fatalf("标志别名挂在不存在的命令上: %s", flag.Command)
			}
		}
		if len(mf.CLI.FlagAliases) != len(sv.FlagAliases) {
			t.Fatalf("CLI 标志别名与源码核对结果不一致")
		}
	})

	t.Run("冻结行为夹具", func(t *testing.T) {
		fixture := readJSON[behaviorFixture](t, filepath.Join(ref, "upstream-behavior.json"))
		if fixture.Schema != "mygo-seo/upstream-behavior/v1" {
			t.Fatalf("行为夹具 schema 不符: %q", fixture.Schema)
		}
		if len(fixture.Cases) != 5 {
			t.Fatalf("行为夹具用例 = %d，期望 5", len(fixture.Cases))
		}
		byCommand := make(map[string]behaviorCase, len(fixture.Cases))
		for _, c := range fixture.Cases {
			key := strings.Join(c.Args, " ")
			byCommand[key] = c
		}
		version, ok := byCommand["--version"]
		if !ok || version.ExitCode != 0 || !strings.Contains(version.Stdout, "0.24.0") {
			t.Fatalf("--version 行为不符: %+v", version)
		}
		unknown, ok := byCommand["no-such-command"]
		if !ok || unknown.ExitCode != 2 || !strings.Contains(unknown.Stderr, "Unknown command") {
			t.Fatalf("未知命令行为不符: %+v", unknown)
		}
		renamed, ok := byCommand["quick-wins"]
		if !ok || renamed.ExitCode != 2 ||
			!strings.Contains(renamed.Stderr, "stops working in 1.0.0") ||
			!strings.Contains(renamed.Stderr, "No site given") {
			t.Fatalf("弃用命令行为不符: %+v", renamed)
		}
		missing, ok := byCommand["reports run"]
		if !ok || missing.ExitCode != 2 ||
			!strings.Contains(missing.Stderr, "Missing required positional argument: ID") {
			t.Fatalf("缺参行为不符: %+v", missing)
		}
		mcpTest, ok := byCommand["mcp serve --test"]
		if !ok || mcpTest.ExitCode != 0 ||
			!strings.Contains(mcpTest.Stdout, "constructed successfully") {
			t.Fatalf("MCP 构造行为不符: %+v", mcpTest)
		}
	})

	t.Run("28 个报告", func(t *testing.T) {
		reportSpecs := bySurface[contracts.SurfaceReport]
		if len(reportSpecs) != 28 || len(upstreamReports.Reports) != 28 {
			t.Fatalf("报告数不符")
		}
		if !equalStringSets(specOperations(reportSpecs), baseline.ReportIDs) {
			t.Fatalf("报告 ID 集合与 baseline 不一致")
		}
		categories := make(map[string]bool)
		byID := make(map[string]struct {
			Category    string
			Name        string
			Description string
		}, len(upstreamReports.Reports))
		for _, r := range upstreamReports.Reports {
			byID[r.ID] = struct {
				Category    string
				Name        string
				Description string
			}{r.Category, r.Name, r.Description}
			categories[r.Category] = true
		}
		if len(categories) != 8 {
			t.Fatalf("报告分类数 = %d，期望 8", len(categories))
		}
		for _, spec := range reportSpecs {
			want, ok := byID[spec.Operation]
			if !ok {
				t.Fatalf("契约含未知报告: %s", spec.Operation)
			}
			var schema struct {
				DescribeRef string `json:"describeRef"`
			}
			if err := json.Unmarshal(spec.InputSchema, &schema); err != nil || schema.DescribeRef == "" {
				t.Fatalf("%s 缺少 describeRef", spec.Operation)
			}
			describe := readJSON[reportDescribeFile](t, filepath.Join(root, schema.DescribeRef))
			if describe.Report.ID != spec.Operation ||
				describe.Report.Category != want.Category ||
				describe.Report.Name != want.Name ||
				describe.Report.Description != want.Description {
				t.Errorf("%s 的 describe 与上游报告目录不一致", spec.Operation)
			}
			if spec.RequiredScope != contracts.ScopeSite || !spec.RequiresDB {
				t.Errorf("%s 必须是 site 作用域且依赖数据库", spec.Operation)
			}
		}
	})

	t.Run("15 个 MCP 工具", func(t *testing.T) {
		mcpSpecs := bySurface[contracts.SurfaceMCP]
		if len(mcpSpecs) != 15 {
			t.Fatalf("MCP 工具 = %d，期望 15", len(mcpSpecs))
		}
		if !equalStringSets(specOperations(mcpSpecs), expectedMCPTools) {
			t.Fatalf("MCP 工具集合不符: %v", specOperations(mcpSpecs))
		}
		for _, spec := range mcpSpecs {
			if spec.RequiredScope == contracts.ScopeDevice {
				t.Errorf("MCP 远程调用方不得获得 device 作用域: %s", spec.Operation)
			}
			if !contains(spec.Permissions, "remote_client") {
				t.Errorf("%s 缺少 remote_client 权限标记", spec.Operation)
			}
		}
	})

	t.Run("主报告 sections", func(t *testing.T) {
		sectionSpecs := bySurface[contracts.SurfaceSection]
		if len(sectionSpecs) != 16 {
			t.Fatalf("sections = %d，期望 15 + weekly-audit", len(sectionSpecs))
		}
		got := specOperations(sectionSpecs)
		if !equalStringSets(got, append(append([]string{}, expectedSections...), "weekly-audit")) {
			t.Fatalf("sections 集合不符: %v", got)
		}
		for _, spec := range sectionSpecs {
			var schema struct {
				Hosted bool `json:"hosted"`
			}
			if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
				t.Fatalf("%s schema 非法", spec.Operation)
			}
			if schema.Hosted != (spec.Operation == "weekly-audit") {
				t.Errorf("%s 的托管标记错误", spec.Operation)
			}
		}
	})

	t.Run("research 与 submit 动作", func(t *testing.T) {
		research := bySurface[contracts.SurfaceResearch]
		if len(research) != 13 || !equalStringSets(specOperations(research), expectedResearchActions) {
			t.Fatalf("research 动作不符: %v", specOperations(research))
		}
		for _, spec := range research {
			if !contains(spec.Permissions, "budget_approval") {
				t.Errorf("%s 缺少预算审批权限", spec.Operation)
			}
		}
		submit := bySurface[contracts.SurfaceSubmit]
		if len(submit) != 6 || !equalStringSets(specOperations(submit), expectedSubmitActions) {
			t.Fatalf("submit 动作不符: %v", specOperations(submit))
		}
		for _, spec := range submit {
			if !contains(spec.Permissions, "site_write") || !contains(spec.Permissions, "budget_approval") {
				t.Errorf("%s 缺少写入或预算审批权限", spec.Operation)
			}
		}
	})

	t.Run("19 个 Skills", func(t *testing.T) {
		skills := bySurface[contracts.SurfaceSkill]
		if len(skills) != 19 || !equalStringSets(specOperations(skills), expectedSkills) {
			t.Fatalf("Skills 集合不符: %v", specOperations(skills))
		}
		for _, spec := range skills {
			if spec.RequiredScope != contracts.ScopeWorkspace || !spec.RequiresDB {
				t.Errorf("%s 必须是 workspace 作用域且依赖数据库", spec.Operation)
			}
		}
	})

	t.Run("每条契约完整且唯一", func(t *testing.T) {
		seen := make(map[string]bool, len(specs))
		for _, spec := range specs {
			if seen[spec.ID] {
				t.Errorf("重复操作 ID: %s", spec.ID)
			}
			seen[spec.ID] = true
			if !strings.HasPrefix(spec.ID, string(spec.Surface)+".") {
				t.Errorf("%s 的 ID 前缀与 surface 不符", spec.ID)
			}
			if spec.Operation == "" || spec.SourceLocator == "" || spec.OutputContract == "" {
				t.Errorf("%s 缺少操作名、来源定位或输出契约", spec.ID)
			}
			if spec.SourceCommit != baseline.Commit {
				t.Errorf("%s 的来源提交不是固定基线", spec.ID)
			}
			switch spec.RequiredScope {
			case contracts.ScopeDevice, contracts.ScopeWorkspace, contracts.ScopeSite:
			default:
				t.Errorf("%s 的作用域非法: %q", spec.ID, spec.RequiredScope)
			}
			var schema map[string]any
			if err := json.Unmarshal(spec.InputSchema, &schema); err != nil || len(schema) == 0 {
				t.Errorf("%s 的输入 schema 必须是非空 JSON 对象", spec.ID)
			}
			if len(spec.Permissions) == 0 {
				t.Errorf("%s 缺少调用方权限", spec.ID)
			}
			for _, perm := range spec.Permissions {
				if perm == "" {
					t.Errorf("%s 含空权限项", spec.ID)
				}
			}
			if spec.MappingStatus != "planned" && spec.MappingStatus != "removed" {
				t.Errorf("%s 的映射状态非法: %q", spec.ID, spec.MappingStatus)
			}
			if spec.Removed && spec.MappingStatus != "removed" {
				t.Errorf("%s 的移除状态不一致", spec.ID)
			}
			if spec.Deprecated {
				if spec.Surface != contracts.SurfaceCLI || spec.Removed || spec.Migration == "" {
					t.Errorf("%s 的弃用标记不一致", spec.ID)
				}
			}
			if spec.Removed && spec.Surface != contracts.SurfaceRemoved {
				t.Errorf("%s 的移除项必须使用 removed 表面", spec.ID)
			}
			if spec.Group && spec.Surface != contracts.SurfaceCLI {
				t.Errorf("%s 只有 CLI 分组可以标记 Group", spec.ID)
			}
			if spec.RequiredScope != contracts.ScopeDevice && !spec.RequiresDB {
				t.Errorf("%s 的 workspace/site 操作必须依赖数据库", spec.ID)
			}
			if spec.RequiredScope == contracts.ScopeDevice && spec.RequiresDB &&
				spec.Operation != "init" && spec.Operation != "start" {
				t.Errorf("%s 的 device 操作不得访问业务表（仅首次 bootstrap 例外）", spec.ID)
			}
		}
	})

	t.Run("作用域校验", func(t *testing.T) {
		scopeCases := []struct {
			name  string
			scope contracts.Scope
			code  string
		}{
			{"空层级", contracts.Scope{}, contracts.CodeScopeRequired},
			{"未知层级", contracts.Scope{Level: "global"}, contracts.CodeScopeMismatch},
			{"device 携带工作区", contracts.Scope{Level: contracts.ScopeDevice, WorkspaceID: 1}, contracts.CodeScopeMismatch},
			{"device 携带站点", contracts.Scope{Level: contracts.ScopeDevice, SiteID: 1}, contracts.CodeScopeMismatch},
			{"workspace 缺 ID", contracts.Scope{Level: contracts.ScopeWorkspace}, contracts.CodeScopeMismatch},
			{"workspace 携带站点", contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: 1, SiteID: 2}, contracts.CodeScopeMismatch},
			{"site 缺站点", contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1}, contracts.CodeScopeMismatch},
			{"site 缺工作区", contracts.Scope{Level: contracts.ScopeSite, SiteID: 1}, contracts.CodeScopeMismatch},
			{"合法 device", contracts.Scope{Level: contracts.ScopeDevice}, ""},
			{"合法 workspace", contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: 1}, ""},
			{"合法 site", contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}, ""},
		}
		for _, tc := range scopeCases {
			err := tc.scope.Validate()
			if tc.code == "" {
				if err != nil {
					t.Errorf("%s: 期望通过，得到 %v", tc.name, err)
				}
				continue
			}
			wantCode(t, err, tc.code, tc.name)
		}
	})

	t.Run("请求校验", func(t *testing.T) {
		site := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 7, SiteID: 9}
		workspace := contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: 7}
		device := contracts.Scope{Level: contracts.ScopeDevice}

		if err := (contracts.Request{
			Scope:     site,
			Operation: "cli.quick-wins",
			Params:    json.RawMessage(`{"site":"example.com","days":28}`),
		}).Validate(reg); err != nil {
			t.Fatalf("合法请求被拒绝: %v", err)
		}
		if err := (contracts.Request{
			Scope:     workspace,
			Operation: "cli.quick-wins",
		}).Validate(reg); err == nil {
			t.Fatalf("site 操作不应接受 workspace 作用域")
		} else {
			wantCode(t, err, contracts.CodeScopeMismatch, "作用域层级不匹配")
		}

		wantCode(t, (contracts.Request{Scope: site, Operation: "cli.analytics"}).Validate(reg),
			contracts.CodeGroupNotExecutable, "分组不可执行")
		wantCode(t, (contracts.Request{Scope: site, Operation: "cli.no-such-operation"}).Validate(reg),
			contracts.CodeUnknownOperation, "未知操作")
		wantCode(t, (contracts.Request{Scope: device, Operation: "removed.rank-tracking"}).Validate(reg),
			contracts.CodeRemovedOperation, "移除项")
		wantCode(t, (contracts.Request{Scope: site, Operation: "cli.quick-wins", Params: json.RawMessage(`{"`)}).Validate(reg),
			contracts.CodeInvalidParams, "非法 JSON 参数")
		wantCode(t, (contracts.Request{Scope: site, Operation: "cli.quick-wins", Params: json.RawMessage(`null`)}).Validate(reg),
			contracts.CodeInvalidParams, "null 参数")
		wantCode(t, (contracts.Request{Scope: site, Operation: "cli.quick-wins", Params: json.RawMessage(`[]`)}).Validate(reg),
			contracts.CodeInvalidParams, "数组参数")
		wantCode(t, (contracts.Request{Scope: contracts.Scope{Level: contracts.ScopeSite}, Operation: "cli.quick-wins"}).Validate(reg),
			contracts.CodeScopeMismatch, "缺少站点 ID")
		wantCode(t, (contracts.Request{Scope: device, Operation: "mcp.seo_report"}).Validate(reg),
			contracts.CodeScopeMismatch, "MCP 不接受 device")
		wantCode(t, (contracts.Request{Scope: workspace, Operation: "cli.init"}).Validate(reg),
			contracts.CodeScopeMismatch, "bootstrap 不接受 workspace")
	})
}

func wantCode(t *testing.T, err error, code, label string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: 期望错误 %s，得到 nil", label, code)
	}
	var apiErr *contracts.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("%s: 错误类型不是 *contracts.Error: %T", label, err)
	}
	if apiErr.Code != code {
		t.Fatalf("%s: 错误码 = %s，期望 %s（%v）", label, apiErr.Code, code, err)
	}
}

func specOperations(specs []contracts.OperationSpec) []string {
	out := make([]string, 0, len(specs))
	for _, spec := range specs {
		out = append(out, spec.Operation)
	}
	return out
}

func specIDs(specs []contracts.OperationSpec) []string {
	out := make([]string, 0, len(specs))
	for _, spec := range specs {
		out = append(out, spec.ID)
	}
	return out
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return data
}

func readJSON[T any](t *testing.T, path string) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(readFile(t, path), &out); err != nil {
		t.Fatalf("解析 %s 失败: %v", path, err)
	}
	return out
}

func stringSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		out[item] = true
	}
	return out
}

func equalStringSets(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	as, bs := stringSet(a), stringSet(b)
	if len(as) != len(bs) {
		return false
	}
	for k := range as {
		if !bs[k] {
			return false
		}
	}
	return true
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
