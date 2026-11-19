// seoapp 是 MyGo SEO 的兼容 CLI 入口。
// T01 只提供冻结契约的只读查看能力；业务命令在后续任务接入统一 Dispatcher。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"mygo-seo/internal/contracts"
)

const productVersion = "0.1.0-dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	reg := contracts.NewRegistry()
	if len(args) == 0 {
		printHelp(stdout, reg)
		return 0
	}

	switch args[0] {
	case "help", "-h", "--help":
		printHelp(stdout, reg)
		return 0
	case "version", "--version":
		return runVersion(args[1:], stdout, stderr, reg)
	case "catalog":
		return runCatalog(args[1:], stdout, stderr, reg)
	}

	// 只按位置参数匹配冻结入口；标志位解析交给后续任务的命令层。
	words := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		words = append(words, arg)
	}
	operation := "cli." + strings.Join(words, ".")
	if spec, ok := reg.Lookup(operation); ok {
		if spec.Group {
			fmt.Fprintf(stderr, "group_not_executable: %s 是分组入口，请选择子命令\n", operation)
			return 2
		}
		fmt.Fprintf(stderr, "not_implemented: %s 尚未接入统一 Dispatcher\n", operation)
		return 2
	}

	fmt.Fprintf(stderr, "unknown_command: %s\n", strings.Join(args, " "))
	fmt.Fprintf(stderr, "运行 seoapp help 查看冻结命令目录。\n")
	return 2
}

func runVersion(args []string, stdout, stderr io.Writer, reg *contracts.ManifestRegistry) int {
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
			Operations: len(reg.Catalog()),
			Upstream:   baseline,
		}
		if err := encodeJSON(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "json_encode_failed: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "mygo-seo %s\n", productVersion)
	fmt.Fprintf(stdout, "上游基线 %s (%s)\n", baseline.Tag, baseline.Commit)
	fmt.Fprintf(stdout, "冻结契约 %d 项\n", len(reg.Catalog()))
	return 0
}

func runCatalog(args []string, stdout, stderr io.Writer, reg *contracts.ManifestRegistry) int {
	specs := reg.Catalog()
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

func printHelp(stdout io.Writer, reg *contracts.ManifestRegistry) {
	baseline := contracts.FrozenBaseline()
	fmt.Fprintf(stdout, "MyGo SEO 兼容 CLI（T01 契约壳）\n\n")
	fmt.Fprintf(stdout, "用法:\n")
	fmt.Fprintf(stdout, "  seoapp help\n")
	fmt.Fprintf(stdout, "  seoapp version [--json]\n")
	fmt.Fprintf(stdout, "  seoapp catalog [--json]\n")
	fmt.Fprintf(stdout, "  seoapp <command> [options]\n\n")
	fmt.Fprintf(stdout, "上游基线: %s (%s)\n", baseline.Tag, baseline.Commit)
	fmt.Fprintf(stdout, "顶层命令 (%d):\n", len(reg.Commands()))
	for _, command := range reg.Commands() {
		fmt.Fprintf(stdout, "  %s\n", command)
	}
	fmt.Fprintf(stdout, "\n业务命令尚未接入；本程序不会调用旧脚本或上游 SEO CLI。\n")
}

func hasFlag(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag {
			return true
		}
	}
	return false
}

func encodeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}
