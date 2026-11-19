package ui

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
)

// clickProfile 失败时不打印页面文本，避免将输入框内容写入测试日志。
func clickProfile(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("未能点击预期控件 %s", label)
	}
}

func TestModelProfilesLocalCRUDAndExplicitCheck(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	const key = "fake-credential-for-forms"
	const base = "https://private.example.invalid/team"
	var calls atomic.Int32
	original := http.DefaultTransport
	http.DefaultTransport = settingsRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if r.URL.String() != base+"/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+key || !bytes.Contains(body, []byte("连接测试")) {
			t.Error("测试未使用保存的端点、密钥和固定文本")
		}
		return &http.Response{StatusCode: 403, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(key + base))}, nil
	})
	defer func() { http.DefaultTransport = original }()
	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsAI)
	tt.SetSize(1060, 1160)
	clickProfile(t, tt, "新建模型连接")
	field, ok := tt.AccessByRole(ui.RoleTextField, "连接 API Key")
	if !ok || !field.Password {
		t.Fatal("凭据输入框必须使用掩码")
	}
	replaceSettingsField(t, tt, "连接名称", "写作")
	replaceSettingsField(t, tt, "连接模型", "requested")
	replaceSettingsField(t, tt, "服务基址", base)
	replaceSettingsField(t, tt, "连接 API Key", key)
	clickProfile(t, tt, "取消")
	clickProfile(t, tt, "继续编辑")
	clickProfile(t, tt, "保存模型连接")
	list, err := aicfg.ChatProfiles()
	if err != nil || len(list) != 1 || list[0].Name != "写作" || list[0].Model != "requested" {
		t.Fatal("继续编辑应保留草稿并只在保存时写入")
	}
	if texts := strings.Join(tt.Texts(), "\n"); strings.Contains(texts, key) || strings.Contains(texts, base) {
		t.Fatal("设置摘要泄露凭据或端点")
	}
	clickProfile(t, tt, "编辑 写作")
	replaceSettingsField(t, tt, "连接名称", "不保存")
	requireSettingsButton(t, tt, "测试已保存连接", true)
	clickProfile(t, tt, "取消")
	clickProfile(t, tt, "放弃修改")
	clickProfile(t, tt, "编辑 写作")
	if calls.Load() != 0 {
		t.Fatal("列表、打开、保存或取消触发了网络请求")
	}
	clickProfile(t, tt, "测试已保存连接")
	waitSettingsText(t, tt, "连接测试失败")
	clickProfile(t, tt, "取消")
	if texts := strings.Join(tt.Texts(), "\n"); strings.Contains(texts, key) || strings.Contains(texts, base) || calls.Load() != 1 {
		t.Fatal("测试结果不应展示服务回显或重复请求")
	}
	clickProfile(t, tt, "删除 写作")
	clickProfile(t, tt, "取消")
	if list, err := aicfg.ChatProfiles(); err != nil || len(list) != 1 {
		t.Fatal("取消不应删除")
	}
	clickProfile(t, tt, "删除 写作")
	clickProfile(t, tt, "确认删除连接")
	if list, err := aicfg.ChatProfiles(); err != nil || len(list) != 0 || calls.Load() != 1 {
		t.Fatal("删除应仅影响本机连接")
	}
}

func TestModelProfileReadFailurePreservesDraftAndFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	if _, err := (aicfg.ProfileEditor{Name: "本地", Backend: ai.BackendOllama, Model: "local"}).Save(); err != nil {
		t.Fatal(err)
	}
	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsAI)
	tt.SetSize(1060, 1160)
	clickProfile(t, tt, "编辑 本地")
	replaceSettingsField(t, tt, "连接名称", "草稿")
	file := filepath.Join(root, "chat-profiles.json")
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	clickProfile(t, tt, "保存模型连接")
	if !tt.HasText("保存模型连接") || s.profileDraft.Name != "草稿" {
		t.Fatal("读取失败应留下草稿")
	}
	clickProfile(t, tt, "取消")
	clickProfile(t, tt, "放弃修改")
	clickProfile(t, tt, "刷新模型连接")
	if tt.HasText("新建模型连接") || !tt.HasText("重试读取模型连接") {
		t.Fatal("读取失败不应展示空表单写入入口")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "{" {
		t.Fatal("现有坏文件被覆盖")
	}
}
