package ui

import (
	"encoding/base64"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xuri/excelize/v2"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/docparse"
)

const (
	aiChatAttachAction  = "ai-chat-attach"
	maxChatImageBytes   = 8 << 20
	maxChatFileBytes    = 16 << 20
	maxParsedFileChars  = 24 << 10
	maxSpreadsheetRows  = 200
	maxSpreadsheetCells = 24
)

type aiChatAttachment struct {
	Path      string
	Name      string
	Kind      string // "image" | "table" | "file"
	Image     *ai.ChatImage
	TextBrief string
}

func loadChatAttachment(rawPath string) (aiChatAttachment, error) {
	path := strings.TrimSpace(rawPath)
	path = strings.Trim(path, `"'`)
	if path == "" {
		return aiChatAttachment{}, errors.New("请输入本地文件路径")
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return aiChatAttachment{}, fmt.Errorf("无法读取文件: %w", err)
	}
	if info.IsDir() {
		return aiChatAttachment{}, errors.New("暂不支持直接附加文件夹，请选择具体文件")
	}
	name := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(name))

	// 1. 图片：转 base64 走视觉模型多模态输入
	if mime, ok := imageMIME(ext); ok {
		if info.Size() > maxChatImageBytes {
			return aiChatAttachment{}, errors.New("单张图片不能超过 8MB")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return aiChatAttachment{}, err
		}
		return aiChatAttachment{
			Path: path,
			Name: name,
			Kind: "image",
			Image: &ai.ChatImage{
				MIMEType:   mime,
				Base64Data: base64.StdEncoding.EncodeToString(data),
			},
		}, nil
	}

	if info.Size() > maxChatFileBytes {
		return aiChatAttachment{}, errors.New("单个文件不能超过 16MB")
	}

	// 2. 表格：.xlsx / .csv / .tsv
	switch ext {
	case ".xlsx":
		text, err := parseXLSXForChat(path)
		if err != nil {
			return aiChatAttachment{}, err
		}
		return aiChatAttachment{Path: path, Name: name, Kind: "table", TextBrief: airuntime.ClipText(text, maxParsedFileChars)}, nil
	case ".csv", ".tsv":
		text, err := parseCSVForChat(path, ext == ".tsv")
		if err != nil {
			return aiChatAttachment{}, err
		}
		return aiChatAttachment{Path: path, Name: name, Kind: "table", TextBrief: airuntime.ClipText(text, maxParsedFileChars)}, nil
	}

	// 3. 文档（PDF / DOCX / PPTX / HTML / MD）复用 docparse，其余纯文本直接读取
	switch ext {
	case ".pdf", ".docx", ".pptx", ".html", ".htm", ".md":
		parsed, err := docparse.ParseWithOptions(path, docparse.Options{})
		if err != nil {
			return aiChatAttachment{}, fmt.Errorf("解析文档失败: %w", err)
		}
		text := strings.TrimSpace(parsed.Text)
		if text == "" {
			return aiChatAttachment{}, errors.New("未能从文档中提取到可读文本")
		}
		return aiChatAttachment{Path: path, Name: name, Kind: "file", TextBrief: airuntime.ClipText(text, maxParsedFileChars)}, nil
	case ".txt", ".json", ".yaml", ".yml", ".xml", ".log":
		raw, err := os.ReadFile(path)
		if err != nil {
			return aiChatAttachment{}, err
		}
		text := strings.TrimSpace(string(raw))
		if text == "" {
			return aiChatAttachment{}, errors.New("文件内容为空")
		}
		return aiChatAttachment{Path: path, Name: name, Kind: "file", TextBrief: airuntime.ClipText(text, maxParsedFileChars)}, nil
	default:
		return aiChatAttachment{}, fmt.Errorf("暂不支持的文件类型 %s（支持图片 png/jpg/webp/gif、表格 xlsx/csv/tsv、文档 pdf/docx/pptx/md/html/txt/json/yaml）", ext)
	}
}

func imageMIME(ext string) (string, bool) {
	switch ext {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".webp":
		return "image/webp", true
	case ".gif":
		return "image/gif", true
	default:
		return "", false
	}
}

func parseXLSXForChat(path string) (string, error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return "", fmt.Errorf("读取 Excel 失败: %w", err)
	}
	defer f.Close()
	var b strings.Builder
	for _, sheet := range f.GetSheetList() {
		rows, err := f.GetRows(sheet)
		if err != nil || len(rows) == 0 {
			continue
		}
		b.WriteString("工作表：" + sheet + "\n")
		limit := len(rows)
		if limit > maxSpreadsheetRows {
			limit = maxSpreadsheetRows
		}
		for i := 0; i < limit; i++ {
			row := rows[i]
			if len(row) > maxSpreadsheetCells {
				row = row[:maxSpreadsheetCells]
			}
			b.WriteString(strings.Join(row, " | ") + "\n")
		}
		if len(rows) > limit {
			b.WriteString(fmt.Sprintf("…（共 %d 行，已截取前 %d 行）\n", len(rows), limit))
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "", errors.New("Excel 工作表为空")
	}
	return out, nil
}

func parseCSVForChat(path string, tsv bool) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	if tsv {
		r.Comma = '\t'
	}
	var b strings.Builder
	count := 0
	for count < maxSpreadsheetRows {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("解析表格失败: %w", err)
		}
		if len(row) > maxSpreadsheetCells {
			row = row[:maxSpreadsheetCells]
		}
		b.WriteString(strings.Join(row, " | ") + "\n")
		count++
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "", errors.New("表格内容为空")
	}
	return out, nil
}

func (s *Shell) openAIChatAttach() {
	s.aiWork.chat.attachErr = ""
	s.openAction(aiChatAttachAction)
}

func (s *Shell) renderAIChatAttachDrawer(c *ui.Context, t *ui.Theme) {
	chat := &s.aiWork.chat
	s.renderAction(c, actionSpec{ID: aiChatAttachAction, Title: "添加图片 / 表格 / 文档", Drawer: true, CloseLabel: "完成"}, func() {
		ui.Text(c, "支持图片（png/jpg/webp/gif，直传视觉模型）、表格（xlsx/csv/tsv）与文档（pdf/docx/pptx/md/html/txt/json/yaml）。").FontSize(12).TextColor(t.TextMuted)
		if chat.attachErr != "" {
			ui.Text(c, chat.attachErr).FontSize(12).TextColor(t.Danger)
		}
		ui.TextInput(c, &chat.attachPath).FillWidth().Label("本地文件路径").Placeholder("/home/.../report.xlsx 或截图 .png 路径")
		if primaryButton(c, "添加附件").Clicked() {
			item, err := loadChatAttachment(chat.attachPath)
			if err != nil {
				chat.attachErr = err.Error()
			} else {
				chat.attachErr = ""
				chat.attachPath = ""
				chat.attachments = append(chat.attachments, item)
			}
		}
		if len(chat.attachments) > 0 {
			ui.Divider(c)
			for i, att := range chat.attachments {
				i := i
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, fmt.Sprintf("[%s] %s", att.Kind, att.Name)).FontSize(13).Grow(1).MinWidth(0)
					if ui.Button(c, "移除").Clicked() {
						chat.attachments = append(chat.attachments[:i], chat.attachments[i+1:]...)
					}
				})
			}
		}
	}, nil)
}

// pasteAttachmentsFromClipboard 检测系统剪贴板中的图片、复制的文件或电子表格选区。
// 若是普通纯文本则返回 handled=false，交还给输入框正常粘贴文本。
func pasteAttachmentsFromClipboard() ([]aiChatAttachment, bool, error) {
	targets := clipboardTargets()
	stamp := time.Now().Format("150405")

	// 1. 剪贴板图片（截图 / 复制图片）
	for _, mime := range []string{"image/png", "image/jpeg", "image/webp"} {
		if !containsTarget(targets, mime) {
			continue
		}
		raw, err := readClipboardMime(mime)
		if err != nil || len(raw) == 0 {
			continue
		}
		if len(raw) > maxChatImageBytes {
			return nil, true, errors.New("剪贴板图片超过 8MB 上限")
		}
		ext := ".png"
		if mime == "image/jpeg" {
			ext = ".jpg"
		} else if mime == "image/webp" {
			ext = ".webp"
		}
		return []aiChatAttachment{{
			Name: "剪贴板图片-" + stamp + ext,
			Kind: "image",
			Image: &ai.ChatImage{
				MIMEType:   mime,
				Base64Data: base64.StdEncoding.EncodeToString(raw),
			},
		}}, true, nil
	}

	// 2. 文件管理器复制的文件（text/uri-list）
	if containsTarget(targets, "text/uri-list") {
		if raw, err := readClipboardMime("text/uri-list"); err == nil && len(raw) > 0 {
			var items []aiChatAttachment
			for _, line := range strings.Split(string(raw), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				if strings.HasPrefix(line, "file://") {
					if u, err := url.Parse(line); err == nil && u.Path != "" {
						att, loadErr := loadChatAttachment(u.Path)
						if loadErr != nil {
							return nil, true, loadErr
						}
						items = append(items, att)
					}
				}
			}
			if len(items) > 0 {
				return items, true, nil
			}
		}
	}

	// 3. 从 Excel / WPS / 表格复制的多行多列制表符数据（至少 2 行且每行含 \t）
	if raw, err := readClipboardText(); err == nil && len(raw) > 0 {
		if tableText, ok := parseClipboardSpreadsheet(raw); ok {
			return []aiChatAttachment{{
				Name:      "剪贴板表格-" + stamp + ".tsv",
				Kind:      "table",
				TextBrief: airuntime.ClipText(tableText, maxParsedFileChars),
			}}, true, nil
		}
	}

	return nil, false, nil
}

func parseClipboardSpreadsheet(text string) (string, bool) {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), "\n")
	if len(lines) < 2 {
		return "", false
	}
	tabRows := 0
	var b strings.Builder
	limit := len(lines)
	if limit > maxSpreadsheetRows {
		limit = maxSpreadsheetRows
	}
	for i := 0; i < limit; i++ {
		if !strings.Contains(lines[i], "\t") {
			continue
		}
		cols := strings.Split(lines[i], "\t")
		if len(cols) >= 2 {
			tabRows++
			if len(cols) > maxSpreadsheetCells {
				cols = cols[:maxSpreadsheetCells]
			}
			b.WriteString(strings.Join(cols, " | ") + "\n")
		}
	}
	if tabRows < 2 {
		return "", false
	}
	return strings.TrimSpace(b.String()), true
}

func clipboardTargets() []string {
	if _, err := exec.LookPath("xclip"); err == nil {
		if out, err := exec.Command("xclip", "-selection", "clipboard", "-t", "TARGETS", "-o").Output(); err == nil {
			return strings.Fields(string(out))
		}
	}
	if _, err := exec.LookPath("wl-paste"); err == nil {
		if out, err := exec.Command("wl-paste", "--list-types").Output(); err == nil {
			return strings.Fields(string(out))
		}
	}
	return nil
}

func containsTarget(targets []string, want string) bool {
	for _, t := range targets {
		if strings.EqualFold(strings.TrimSpace(t), want) {
			return true
		}
	}
	return false
}

func readClipboardMime(mime string) ([]byte, error) {
	if _, err := exec.LookPath("xclip"); err == nil {
		if out, err := exec.Command("xclip", "-selection", "clipboard", "-t", mime, "-o").Output(); err == nil {
			return out, nil
		}
	}
	if _, err := exec.LookPath("wl-paste"); err == nil {
		return exec.Command("wl-paste", "--type", mime).Output()
	}
	return nil, errors.New("未找到剪贴板工具")
}

func readClipboardText() (string, error) {
	if _, err := exec.LookPath("xclip"); err == nil {
		if out, err := exec.Command("xclip", "-selection", "clipboard", "-o").Output(); err == nil {
			return string(out), nil
		}
	}
	if _, err := exec.LookPath("wl-paste"); err == nil {
		if out, err := exec.Command("wl-paste", "--no-newline").Output(); err == nil {
			return string(out), nil
		}
	}
	return "", errors.New("无法读取剪贴板文本")
}

// pickAttachmentFileNative 优先调用系统文件选择框（kdialog / zenity）选文件，不强制手输路径。
func pickAttachmentFileNative() (string, error) {
	if _, err := exec.LookPath("kdialog"); err == nil {
		out, err := exec.Command("kdialog", "--getopenfilename", os.Getenv("HOME"),
			"*.png *.jpg *.jpeg *.webp *.gif *.xlsx *.csv *.tsv *.pdf *.docx *.pptx *.md *.txt *.html *.json *.yaml|支持的图片/表格/文档").Output()
		if err != nil {
			return "", nil // 用户取消
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		out, err := exec.Command("zenity", "--file-selection", "--title=选择图片、表格或文档").Output()
		if err != nil {
			return "", nil
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", errors.New("no_native_dialog")
}
