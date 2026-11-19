// Package extensions 实现 npm provider-sdk v1 的独立 JS worker 宿主。
//
// 安全边界：
//   - 只接受精确版本、清单 hash 与 npm integrity 完全匹配的包；
//   - 包目录与入口必须位于安装目录内，路径穿越与符号链接越界一律拒绝；
//   - 安装时不执行 npm install / install scripts，也不做 shell 插值；
//   - 扩展被禁用时明确报告能力缺失，不声称原版扩展兼容。
package extensions

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"mygo-seo/internal/contracts"
)

// CodeDisabled 表示扩展宿主被禁用；调用方据此显示能力缺失。
const CodeDisabled = "extension_disabled"

// 校验用的格式约束，与上游 provider 契约保持一致。
var (
	// IDPattern 约束扩展标识为 kebab-case。
	IDPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	// packagePattern 约束 npm 包名（含可选 scope）。
	packagePattern = regexp.MustCompile(`^(?:@[a-z0-9][a-z0-9._-]*/[a-z0-9][a-z0-9._-]*|[a-z0-9][a-z0-9._-]*)$`)
	// versionPattern 约束精确版本，禁止 range 与 tag。
	versionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)
	// integrityPattern 约束 Subresource Integrity 摘要。
	integrityPattern = regexp.MustCompile(`^sha(?:256|384|512)-[A-Za-z0-9+/=]+$`)
	// providerAPIVersion 是本宿主支持的 provider-sdk 版本。
	providerAPIVersion = 1
)

// Record 是一条已安装扩展记录；Integrity 是 package.json 的 SRI 摘要。
type Record struct {
	// ID 是扩展标识。
	ID string `json:"id"`
	// Package 是 npm 包名。
	Package string `json:"package"`
	// Version 是精确版本。
	Version string `json:"version"`
	// Integrity 是 package.json 的 sha256 SRI 摘要。
	Integrity string `json:"integrity"`
	// Enabled 表示是否启用；禁用时宿主不加载、不执行。
	Enabled bool `json:"enabled"`
}

// manifest 是 package.json 中与本宿主相关的子集。
type manifest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	SEO     struct {
		APIVersion int      `json:"apiVersion"`
		Providers  []string `json:"providers"`
	} `json:"seo"`
}

// Verified 是校验通过的扩展，包含解析后的真实路径。
type Verified struct {
	// Record 是原始记录。
	Record Record
	// PackageDir 是解析后的包目录真实路径。
	PackageDir string
	// Entries 是解析后的入口文件真实路径。
	Entries []string
}

// Integrity 计算 package.json 字节的 sha256 SRI 摘要。
func Integrity(packageJSON []byte) string {
	sum := sha256.Sum256(packageJSON)
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}

// VerifyPackage 校验记录与磁盘上的包完全一致，并确保所有路径都在安装目录内。
func VerifyPackage(packagesDir string, rec Record) (Verified, error) {
	if !IDPattern.MatchString(rec.ID) {
		return Verified{}, invalid("扩展 ID 非法", map[string]string{"id": rec.ID})
	}
	if !packagePattern.MatchString(rec.Package) {
		return Verified{}, invalid("npm 包名非法", map[string]string{"package": rec.Package})
	}
	if !versionPattern.MatchString(rec.Version) {
		return Verified{}, invalid("必须是精确版本，禁止 range 或 tag", map[string]string{"version": rec.Version})
	}
	if !integrityPattern.MatchString(rec.Integrity) {
		return Verified{}, invalid("integrity 摘要格式非法", nil)
	}

	root, err := realPath(packagesDir)
	if err != nil {
		return Verified{}, invalid("安装目录不可用: "+err.Error(), nil)
	}
	pkgDir := filepath.Join(root, "node_modules", filepath.FromSlash(rec.Package))
	resolvedDir, err := realPath(pkgDir)
	if err != nil {
		return Verified{}, invalid("扩展包不存在或不可解析: "+err.Error(), nil)
	}
	if !inside(root, resolvedDir) {
		return Verified{}, invalid("扩展包解析到安装目录之外", map[string]string{"path": resolvedDir})
	}

	packageJSON, err := os.ReadFile(filepath.Join(resolvedDir, "package.json"))
	if err != nil {
		return Verified{}, invalid("读取 package.json 失败: "+err.Error(), nil)
	}
	if got := Integrity(packageJSON); got != rec.Integrity {
		return Verified{}, invalid("package.json 的 integrity 与记录不一致", map[string]string{"expected": rec.Integrity, "actual": got})
	}
	var parsed manifest
	if err := json.Unmarshal(packageJSON, &parsed); err != nil {
		return Verified{}, invalid("package.json 无法解析: "+err.Error(), nil)
	}
	if parsed.Name != rec.Package {
		return Verified{}, invalid("包名与记录不一致", map[string]string{"expected": rec.Package, "actual": parsed.Name})
	}
	if parsed.Version != rec.Version {
		return Verified{}, invalid("版本与记录不一致", map[string]string{"expected": rec.Version, "actual": parsed.Version})
	}
	if parsed.SEO.APIVersion != providerAPIVersion {
		return Verified{}, invalid("provider-sdk 版本不受支持", map[string]int{"apiVersion": parsed.SEO.APIVersion})
	}
	if len(parsed.SEO.Providers) == 0 || len(parsed.SEO.Providers) > 16 {
		return Verified{}, invalid("入口数量必须在 1–16 之间", nil)
	}

	entries := make([]string, 0, len(parsed.SEO.Providers))
	for _, entry := range parsed.SEO.Providers {
		if !strings.HasPrefix(entry, "./") || strings.Contains(entry, "..") {
			return Verified{}, invalid("入口必须是包内相对路径", map[string]string{"entry": entry})
		}
		entryPath := filepath.Join(resolvedDir, filepath.FromSlash(entry))
		resolvedEntry, err := realPath(entryPath)
		if err != nil {
			return Verified{}, invalid("入口不存在或不可解析: "+err.Error(), map[string]string{"entry": entry})
		}
		if !inside(resolvedDir, resolvedEntry) {
			return Verified{}, invalid("入口解析到包目录之外", map[string]string{"entry": entry})
		}
		entries = append(entries, resolvedEntry)
	}
	return Verified{Record: rec, PackageDir: resolvedDir, Entries: entries}, nil
}

// Result 是扩展动作执行结果。
type Result struct {
	// Data 是 worker 返回的 JSON。
	Data json.RawMessage `json:"data,omitempty"`
	// Status 是执行状态。
	Status string `json:"status"`
}

// Runner 以显式参数执行 Node worker，禁止 shell 拼接。
// 参数依次为 node 路径、worker 路径与后续 argv；input 通过 stdin 传入由实现约定。
type Runner interface {
	Run(ctx context.Context, nodePath, workerPath string, args ...string) (stdout, stderr []byte, err error)
}

// Host 是独立 JS worker 宿主；只有显式注册且启用的扩展才能执行动作。
type Host struct {
	// PackagesDir 是 provider 包安装根目录。
	PackagesDir string
	// Records 是已安装扩展记录。
	Records []Record
	// NodePath 是 node 可执行文件路径。
	NodePath string
	// WorkerPath 是宿主 worker 脚本路径。
	WorkerPath string
	// Runner 执行 worker；为空时判定能力缺失。
	Runner Runner
}

// Run 在独立 worker 中执行已注册动作；未启用时明确报告禁用。
func (h *Host) Run(ctx context.Context, id, action string, input json.RawMessage) (Result, error) {
	var record *Record
	for i := range h.Records {
		if h.Records[i].ID == id {
			record = &h.Records[i]
			break
		}
	}
	if record == nil {
		return Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeUnknownOperation,
			Message: "未安装的扩展: " + id,
		}
	}
	if !record.Enabled {
		return Result{Status: contracts.StatusDependencyMissing}, &contracts.Error{
			Code:    CodeDisabled,
			Message: "扩展宿主已禁用，不提供原版扩展兼容能力: " + id,
		}
	}
	verified, err := VerifyPackage(h.PackagesDir, *record)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	if h.Runner == nil || h.NodePath == "" || h.WorkerPath == "" {
		return Result{Status: contracts.StatusDependencyMissing}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "JS worker 运行时未配置，扩展动作不可用",
		}
	}

	// 显式参数数组，不经 shell；input 作为独立 argv 传入，交由 worker 解析。
	args := []string{"--action", action, "--input", string(input)}
	args = append(args, verified.Entries...)
	stdout, stderr, err := h.Runner.Run(ctx, h.NodePath, h.WorkerPath, args...)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    "extension_runtime_error",
			Message: "扩展 worker 执行失败: " + err.Error() + summarize(stderr),
		}
	}
	var data json.RawMessage
	if err := json.Unmarshal(stdout, &data); err != nil {
		return Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    "extension_invalid_output",
			Message: "扩展 worker 输出不是合法 JSON: " + err.Error(),
		}
	}
	return Result{Data: data, Status: contracts.StatusComplete}, nil
}

// CommandRunner 用 os/exec 直接执行 node 与 worker，参数以数组传递，不经过 shell。
type CommandRunner struct{}

// Run 执行 node workerPath args...，返回 stdout/stderr。
func (CommandRunner) Run(ctx context.Context, nodePath, workerPath string, args ...string) ([]byte, []byte, error) {
	full := append([]string{workerPath}, args...)
	cmd := exec.CommandContext(ctx, nodePath, full...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return []byte(stdout.String()), []byte(stderr.String()), err
}

func realPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// inside 判断 child 是否等于或位于 parent 之内。
func inside(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")
}

func invalid(message string, details any) *contracts.Error {
	raw := json.RawMessage(`{}`)
	if details != nil {
		if b, err := json.Marshal(details); err == nil {
			raw = b
		}
	}
	return &contracts.Error{Code: contracts.CodeInvalidParams, Message: message, Details: raw}
}

func summarize(stderr []byte) string {
	text := strings.TrimSpace(string(stderr))
	if text == "" {
		return ""
	}
	if len(text) > 300 {
		text = text[:300]
	}
	return "：" + text
}
