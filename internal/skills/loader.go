// Package skills 以本地文件为规范源加载 Skill 包，生成版本快照并维护原生工具绑定。
//
// Skills 是可执行的工具绑定包，与知识库资料严格分开。加载时拒绝路径穿越与
// 符号链接越界；包内文件按内容计算 hash，任一文件变化都会反映到包 hash 上。
package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mygo-seo/internal/contracts"
)

// 加载与校验相关的稳定错误码。
const (
	// CodeSkillPathEscape 表示文件路径或符号链接越出包根目录。
	CodeSkillPathEscape = "skill_path_escape"
	// CodeSkillManifestMissing 表示缺少 SKILL.md。
	CodeSkillManifestMissing = "skill_manifest_missing"
	// CodeSkillManifestInvalid 表示 SKILL.md 前置元数据非法。
	CodeSkillManifestInvalid = "skill_manifest_invalid"
	// CodeSkillNotFound 表示包目录不存在。
	CodeSkillNotFound = "skill_not_found"
	// CodeSkillUnboundOperation 表示绑定指向未注册的原生操作。
	CodeSkillUnboundOperation = "skill_unbound_operation"
	// CodeSkillLegacyBinding 表示绑定指向旧脚本或上游 CLI。
	CodeSkillLegacyBinding = "skill_legacy_binding"
)

// Manifest 是 SKILL.md 前置元数据中的关键字段。
type Manifest struct {
	// Name 是包名，必须与目录名一致。
	Name string
	// Description 是包用途说明。
	Description string
	// Version 是包版本；缺省为空。
	Version string
	// License 是许可证标识；缺省为空。
	License string
}

// File 是包内一个文件的内容摘要。
type File struct {
	// Path 是相对包根的斜杠分隔路径。
	Path string
	// SHA256 是文件内容的十六进制摘要。
	SHA256 string
	// Size 是文件字节数。
	Size int64
}

// SkillPackage 是加载后的 Skill 包。
type SkillPackage struct {
	// Name 是包名。
	Name string
	// Root 是包根绝对路径。
	Root string
	// Manifest 是解析后的前置元数据。
	Manifest Manifest
	// Version 是生效版本（Manifest.Version 的副本，便于快照）。
	Version string
	// Hash 是包内容 hash，对排序后的文件摘要再次取 SHA-256。
	Hash string
	// Files 是包内文件清单，按路径排序。
	Files []File
	// SKILL 是 SKILL.md 的正文（不含前置元数据块）。
	SKILL string
}

// Loader 加载本地 Skill 包。
type Loader struct {
	// MaxFileSize 是单文件大小上限；<=0 使用默认 8 MiB。
	MaxFileSize int64
}

// NewLoader 创建加载器。
func NewLoader() *Loader {
	return &Loader{MaxFileSize: 8 << 20}
}

// Load 加载指定目录的 Skill 包。目录本身可为符号链接，但包内任何文件解析后的
// 真实路径都必须位于包根内，否则返回 CodeSkillPathEscape。
func (l *Loader) Load(path string) (SkillPackage, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return SkillPackage{}, &contracts.Error{Code: CodeSkillNotFound, Message: "解析包路径失败: " + err.Error()}
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return SkillPackage{}, &contracts.Error{Code: CodeSkillNotFound, Message: "Skill 包不存在: " + abs}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		abs, err = filepath.EvalSymlinks(abs)
		if err != nil {
			return SkillPackage{}, &contracts.Error{Code: CodeSkillNotFound, Message: "解析符号链接失败: " + err.Error()}
		}
		// 解析链接后必须重新取目标本身的类型，不能沿用链接的 Lstat 结果。
		if info, err = os.Stat(abs); err != nil {
			return SkillPackage{}, &contracts.Error{Code: CodeSkillNotFound, Message: "读取包目录失败: " + err.Error()}
		}
	}
	if !info.IsDir() {
		return SkillPackage{}, &contracts.Error{Code: CodeSkillNotFound, Message: "Skill 包必须是目录: " + abs}
	}
	maxSize := l.MaxFileSize
	if maxSize <= 0 {
		maxSize = 8 << 20
	}

	files, err := l.collectFiles(abs, maxSize)
	if err != nil {
		return SkillPackage{}, err
	}
	skillPath := filepath.Join(abs, "SKILL.md")
	var skillRaw []byte
	var found bool
	for _, file := range files {
		if file.Path == "SKILL.md" {
			found = true
			break
		}
	}
	if !found {
		return SkillPackage{}, &contracts.Error{
			Code:    CodeSkillManifestMissing,
			Message: "Skill 包缺少 SKILL.md: " + abs,
		}
	}
	skillRaw, err = os.ReadFile(skillPath)
	if err != nil {
		return SkillPackage{}, &contracts.Error{Code: CodeSkillManifestMissing, Message: "读取 SKILL.md 失败: " + err.Error()}
	}
	manifest, body, err := parseManifest(skillRaw)
	if err != nil {
		return SkillPackage{}, err
	}
	base := filepath.Base(abs)
	if manifest.Name == "" {
		return SkillPackage{}, &contracts.Error{
			Code:    CodeSkillManifestInvalid,
			Message: "SKILL.md 缺少 name 字段",
		}
	}
	if manifest.Name != base {
		return SkillPackage{}, &contracts.Error{
			Code:    CodeSkillManifestInvalid,
			Message: fmt.Sprintf("SKILL.md name=%q 与目录名 %q 不一致", manifest.Name, base),
			Details: mustRaw(map[string]string{"name": manifest.Name, "dir": base}),
		}
	}

	return SkillPackage{
		Name:     manifest.Name,
		Root:     abs,
		Manifest: manifest,
		Version:  manifest.Version,
		Hash:     packageHash(files),
		Files:    files,
		SKILL:    body,
	}, nil
}

// collectFiles 遍历包内文件，校验真实路径不越界并计算摘要。
func (l *Loader) collectFiles(root string, maxSize int64) ([]File, error) {
	var files []File
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			// 跳过缓存与运行期目录，它们不是包内容。
			switch entry.Name() {
			case "__pycache__", "node_modules", ".git", "runtime":
				return filepath.SkipDir
			}
			return nil
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return &contracts.Error{
				Code:    CodeSkillPathEscape,
				Message: "无法解析文件真实路径: " + path,
			}
		}
		if !withinRoot(root, real) {
			rel, _ := filepath.Rel(root, path)
			return &contracts.Error{
				Code:    CodeSkillPathEscape,
				Message: "文件越出 Skill 包根目录: " + filepath.ToSlash(rel),
				Details: mustRaw(map[string]string{"path": filepath.ToSlash(rel), "real": real}),
			}
		}
		// 统一按真实文件取类型与大小；符号链接指向目录时显式拒绝。
		info, statErr := os.Stat(real)
		if statErr != nil {
			return statErr
		}
		if info.IsDir() {
			return &contracts.Error{
				Code:    CodeSkillPathEscape,
				Message: "符号链接指向目录，拒绝加载: " + path,
			}
		}
		if info.Size() > maxSize {
			return &contracts.Error{
				Code:    CodeSkillManifestInvalid,
				Message: fmt.Sprintf("文件 %s 超过大小上限 %d 字节", path, maxSize),
			}
		}
		body, err := os.ReadFile(real)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, File{
			Path:   filepath.ToSlash(rel),
			SHA256: hex.EncodeToString(sum[:]),
			Size:   info.Size(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// withinRoot 判断真实路径是否位于根目录内（含根目录本身）。
func withinRoot(root, real string) bool {
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		rootReal = root
	}
	rel, err := filepath.Rel(rootReal, real)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// packageHash 对排序后的“路径:摘要”列表取 SHA-256。
func packageHash(files []File) string {
	var b strings.Builder
	for _, file := range files {
		b.WriteString(file.Path)
		b.WriteByte(':')
		b.WriteString(file.SHA256)
		b.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// parseManifest 解析 SKILL.md 的 YAML 前置元数据块，返回元数据与正文。
// 只支持本任务需要的标量与简单引号，避免引入 YAML 依赖。
func parseManifest(raw []byte) (Manifest, string, error) {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return Manifest{}, "", &contracts.Error{
			Code:    CodeSkillManifestInvalid,
			Message: "SKILL.md 缺少 YAML 前置元数据块",
		}
	}
	rest := text[len("---\n"):]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return Manifest{}, "", &contracts.Error{
			Code:    CodeSkillManifestInvalid,
			Message: "SKILL.md 前置元数据块未闭合",
		}
	}
	header := rest[:end]
	body := strings.TrimPrefix(rest[end+len("\n---"):], "\n")

	var manifest Manifest
	for _, line := range strings.Split(header, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = unquote(strings.TrimSpace(value))
		switch key {
		case "name":
			manifest.Name = value
		case "description":
			manifest.Description = value
		case "version":
			manifest.Version = value
		case "license":
			manifest.License = value
		}
	}
	return manifest, body, nil
}

// unquote 去掉首尾成对的单/双引号。
func unquote(value string) string {
	if len(value) >= 2 {
		if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
			return value[1 : len(value)-1]
		}
	}
	return value
}

// mustRaw 序列化附加细节；失败时返回空对象。
func mustRaw(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		return []byte(`{}`)
	}
	return encoded
}
