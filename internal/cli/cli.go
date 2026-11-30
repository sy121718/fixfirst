// Package cli 实现 seoapp 的兼容命令表面；业务能力统一经 Dispatcher 接入。
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/version"
)

const productVersion = version.Current

// Run 执行一次 CLI 调用并返回退出码；stdout 只放结果，stderr 只放诊断。
func Run(args []string, stdout, stderr io.Writer) int {
	registry := contracts.NewRegistry()
	warnDeprecated(args, stderr, registry)
	if len(args) == 0 {
		printHelp(stdout, registry)
		return 0
	}

	switch args[0] {
	case "help", "-h", "--help":
		printHelp(stdout, registry)
		return 0
	case "version", "--version":
		return runVersion(args[1:], stdout, stderr, registry)
	case "catalog":
		return runCatalog(args[1:], stdout, stderr, registry)
	case "reports":
		return runReports(args[1:], stdout, stderr)
	case "report":
		return runMainReport(args[1:], stdout, stderr)
	}

	if args[0] == "content" && len(args) > 1 && args[1] == "optimize" {
		return runReportCommand("content-optimization", args[1:], stdout, stderr)
	}
	if args[0] == "crawl-queue" {
		return runCrawlQueue(args[1:], stdout, stderr)
	}
	if reportID, ok := reportCommandIDs[args[0]]; ok {
		return runReportCommand(reportID, args[1:], stdout, stderr)
	}
	if code, handled := runManaged(args, stdout, stderr); handled {
		return code
	}

	words := positionalWords(args)
	operation := "cli." + strings.Join(words, ".")
	if spec, ok := registry.Lookup(operation); ok {
		if spec.Group {
			fmt.Fprintf(stderr, "group_not_executable: %s 是分组入口，请选择子命令\n", operation)
			return 2
		}
		message := "操作尚未接入统一 Dispatcher: " + operation
		if hasFlag(args, "--json") {
			writeJSONError(stdout, "NOT_IMPLEMENTED", message)
			return 3
		}
		fmt.Fprintf(stderr, "not_implemented: %s\n", message)
		return 2
	}

	fmt.Fprintf(stderr, "unknown_command: %s\n", strings.Join(args, " "))
	fmt.Fprintf(stderr, "运行 seoapp help 查看冻结命令目录。\n")
	return 2
}

// warnDeprecated 在 CLI 分发前统一打印弃用提示，只写 stderr，不改变执行行为与退出码。
// 命令名来自冻结契约的 cli.<name>；export 的子命令同样按顶层命令名判断。
func warnDeprecated(args []string, stderr io.Writer, registry *contracts.ManifestRegistry) {
	words := commandWords(args)
	if len(words) == 0 {
		return
	}
	names := []string{words[0]}
	if words[0] == "export" && len(words) > 1 {
		names = append(names, words[1])
	}
	for _, name := range names {
		spec, ok := registry.Lookup("cli." + strings.ReplaceAll(name, " ", "."))
		if ok && spec.Deprecated && !spec.Removed {
			fmt.Fprintln(stderr, spec.Migration)
		}
	}
}

func runVersion(args []string, stdout, stderr io.Writer, registry *contracts.ManifestRegistry) int {
	baseline := contracts.FrozenBaseline()
	if hasFlag(args, "--json") {
		payload := struct {
			Product    string             `json:"product"`
			Version    string             `json:"version"`
			Operations int                `json:"operations"`
			Upstream   contracts.Baseline `json:"upstream"`
		}{
			Product:    "mygo-seo",
			Version:    productVersion,
			Operations: len(registry.Catalog()),
			Upstream:   baseline,
		}
		if err := encodeJSON(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "json_encode_failed: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "fixfirst %s\n", productVersion)
	fmt.Fprintf(stdout, "上游基线 %s (%s)\n", baseline.Tag, baseline.Commit)
	fmt.Fprintf(stdout, "冻结契约 %d 项\n", len(registry.Catalog()))
	return 0
}

func runCatalog(args []string, stdout, stderr io.Writer, registry *contracts.ManifestRegistry) int {
	specs := registry.Catalog()
	if hasFlag(args, "--json") {
		if err := encodeJSON(stdout, specs); err != nil {
			fmt.Fprintf(stderr, "json_encode_failed: %v\n", err)
			return 1
		}
		return 0
	}
	order := []contracts.Surface{
		contracts.SurfaceCLI, contracts.SurfaceReport, contracts.SurfaceMCP,
		contracts.SurfaceSection, contracts.SurfaceResearch, contracts.SurfaceSubmit,
		contracts.SurfaceSkill, contracts.SurfaceRemoved,
	}
	bySurface := make(map[contracts.Surface][]contracts.OperationSpec)
	for _, spec := range specs {
		bySurface[spec.Surface] = append(bySurface[spec.Surface], spec)
	}
	for _, surface := range order {
		items := bySurface[surface]
		fmt.Fprintf(stdout, "%s (%d)\n", surface, len(items))
		for _, spec := range items {
			fmt.Fprintf(stdout, "  %s\t%s\t%s\n", spec.ID, spec.RequiredScope, spec.MappingStatus)
		}
	}
	return 0
}

func printHelp(stdout io.Writer, registry *contracts.ManifestRegistry) {
	baseline := contracts.FrozenBaseline()
	fmt.Fprintf(stdout, "FixFirst 兼容 CLI（T01 契约壳）\n\n")
	fmt.Fprintf(stdout, "用法:\n")
	fmt.Fprintf(stdout, "  seoapp help\n")
	fmt.Fprintf(stdout, "  seoapp version [--json]\n")
	fmt.Fprintf(stdout, "  seoapp catalog [--json]\n")
	fmt.Fprintf(stdout, "  seoapp reports list|describe|run\n")
	fmt.Fprintf(stdout, "  seoapp <command> [options]\n\n")
	fmt.Fprintf(stdout, "上游基线: %s (%s)\n", baseline.Tag, baseline.Commit)
	fmt.Fprintf(stdout, "顶层命令 (%d):\n", len(registry.Commands()))
	for _, command := range registry.Commands() {
		fmt.Fprintf(stdout, "  %s\n", command)
	}
	fmt.Fprintf(stdout, "\n业务命令尚未全部接入；本程序不会调用旧脚本或上游 SEO CLI。\n")
}

func positionalWords(args []string) []string {
	words := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		words = append(words, arg)
	}
	return words
}

// hasFlag 识别 --flag 与 --flag=true 两种写法；--flag=false 视为未启用。
func hasFlag(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag {
			return true
		}
		if value, ok := strings.CutPrefix(arg, flag+"="); ok {
			enabled, err := strconv.ParseBool(value)
			if err == nil && enabled {
				return true
			}
		}
	}
	return false
}

func flagValue(args []string, name string) (string, bool) {
	for index, arg := range args {
		if arg == name && index+1 < len(args) {
			return args[index+1], true
		}
		if strings.HasPrefix(arg, name+"=") {
			return strings.TrimPrefix(arg, name+"="), true
		}
	}
	return "", false
}

func encodeJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(value)
}
