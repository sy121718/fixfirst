package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"unicode/utf8"
)

// TextRead 保存本次实际注入的文本及其在原文件中的字节范围。
type TextRead struct {
	Path, SHA256, Content string
	Start, End            int
	Truncated             bool
}

// ReadText 读取已固定版本中的文本文件或 Markdown 节，拒绝路径越界和文件漂移。
func (p SkillPackage) ReadText(file, section string, maxBytes int) (TextRead, error) {
	if file == "" {
		file = "SKILL.md"
	}
	if !fs.ValidPath(file) || strings.ContainsAny(file, "\\:") || (file != "SKILL.md" && !strings.HasPrefix(file, "references/") && !strings.HasPrefix(file, "assets/")) {
		return TextRead{}, errors.New("技能路径不在授权目录")
	}
	switch strings.ToLower(path.Ext(file)) {
	case ".md", ".txt", ".json", ".yaml", ".yml", ".csv", ".html", ".xml", ".css":
	default:
		return TextRead{}, errors.New("技能只允许读取文本参考资料")
	}
	var expected File
	for _, item := range p.Files {
		if item.Path == file {
			expected = item
			break
		}
	}
	if expected.Path == "" {
		return TextRead{}, errors.New("文件不在固定的技能版本中")
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return TextRead{}, errors.New("技能目录不可读")
	}
	defer root.Close()
	info, err := root.Stat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() != expected.Size {
		return TextRead{}, errors.New("技能文件不可读或版本已变更")
	}
	f, err := root.Open(file)
	if err != nil {
		return TextRead{}, errors.New("技能文件不可读")
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, expected.Size+1))
	sum := sha256.Sum256(content)
	if err != nil || hex.EncodeToString(sum[:]) != expected.SHA256 {
		return TextRead{}, errors.New("技能文件版本已变更")
	}
	if !utf8.Valid(content) || strings.ContainsRune(string(content), 0) {
		return TextRead{}, errors.New("技能文件不是 UTF-8 文本")
	}
	body := string(content)
	start, end := 0, len(body)
	if file == "SKILL.md" {
		if _, _, err := parseManifest(content); err != nil {
			return TextRead{}, err
		}
		firstLine := strings.IndexByte(body, '\n')
		start = firstLine + 1
		for offset := start; offset < len(body); {
			line, remaining, _ := strings.Cut(body[offset:], "\n")
			if strings.HasPrefix(line, "---") {
				start = len(body) - len(remaining)
				break
			}
			offset += len(line) + 1
		}
	}
	if section != "" {
		from, to, ok := sectionRange(body[start:end], strings.TrimSpace(section))
		if !ok {
			return TextRead{}, errors.New("未找到技能章节")
		}
		end, start = start+to, start+from
	}
	if maxBytes <= 0 || maxBytes > 24<<10 {
		maxBytes = 24 << 10
	}
	truncated := end-start > maxBytes
	if truncated {
		end = start + maxBytes
		for end > start && !utf8.RuneStart(body[end]) {
			end--
		}
	}
	return TextRead{Path: file, SHA256: expected.SHA256, Content: body[start:end], Start: start, End: end, Truncated: truncated}, nil
}

// sectionRange 支持标题全文和标题后接说明文字的唯一前缀。
func sectionRange(body, heading string) (int, int, bool) {
	start, end, level := -1, len(body), 0
	offset := 0
	for line := range strings.SplitSeq(body, "\n") {
		lineText := strings.TrimSpace(line)
		rest := strings.TrimLeft(lineText, "#")
		n := len(lineText) - len(rest)
		if n >= 1 && n <= 6 && strings.HasPrefix(rest, " ") {
			title := strings.TrimSpace(rest)
			if start >= 0 && n <= level && end == len(body) {
				end = offset
			}
			if strings.EqualFold(title, heading) || strings.HasPrefix(strings.ToLower(title), strings.ToLower(heading)+" ") {
				if start >= 0 {
					return 0, 0, false
				}
				start, level = offset, n
			}
		}
		offset += len(line) + 1
	}
	return start, end, start >= 0
}
