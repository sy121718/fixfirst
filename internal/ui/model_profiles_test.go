package ui

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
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

func TestModelProviderFetchSaveEditDelete(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	const key = "fake-provider-credential"
	const base = "https://private.example.invalid/team"
	var calls atomic.Int32
	original := http.DefaultTransport
	http.DefaultTransport = settingsRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.String() != base+"/v1/models" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("获取模型列表未使用草稿地址、凭据或 GET")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"chat-b"},{"id":"chat-a"}]}`))}, nil
	})
	defer func() { http.DefaultTransport = original }()

	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsAI)
	tt.SetSize(1060, 1500)
	clickProfile(t, tt, "新建模型供应商")
	replaceSettingsField(t, tt, "供应商名称", "云端")
	replaceSettingsField(t, tt, "服务基址", base)
	replaceSettingsField(t, tt, "连接 API Key", key)
	if calls.Load() != 0 {
		t.Fatal("填写表单不应联网")
	}
	clickProfile(t, tt, "获取可用模型")
	waitSettingsText(t, tt, "勾选要启用的模型（已选 0 / 2）")
	clickProfile(t, tt, "全选")
	waitSettingsText(t, tt, "勾选要启用的模型（已选 2 / 2）")
	if list, err := aicfg.Providers(); err != nil || len(list) != 0 {
		t.Fatal("获取模型列表不应保存供应商")
	}
	clickProfile(t, tt, "保存模型供应商")
	providers, err := aicfg.Providers()
	if err != nil || len(providers) != 1 || providers[0].Name != "云端" ||
		len(providers[0].Models) != 2 || providers[0].Models[0] != "chat-a" || providers[0].Models[1] != "chat-b" {
		t.Fatalf("保存后的供应商 = %+v, %v", providers, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("只有显式获取模型列表可以联网，实际 %d 次", calls.Load())
	}
	if texts := strings.Join(tt.Texts(), "\n"); strings.Contains(texts, key) || strings.Contains(texts, base) {
		t.Fatal("设置摘要泄露凭据或端点")
	}

	clickProfile(t, tt, "编辑 云端")
	replaceSettingsField(t, tt, "供应商名称", "云端二号")
	clickProfile(t, tt, "保存模型供应商")
	providers, err = aicfg.Providers()
	if err != nil || len(providers) != 1 || providers[0].Name != "云端二号" || len(providers[0].Models) != 2 {
		t.Fatalf("编辑后的供应商 = %+v, %v", providers, err)
	}
	if calls.Load() != 1 {
		t.Fatal("保存或打开供应商不应联网")
	}

	clickProfile(t, tt, "删除 云端二号")
	clickProfile(t, tt, "确认删除供应商")
	if providers, err := aicfg.Providers(); err != nil || len(providers) != 0 {
		t.Fatalf("删除后的供应商 = %+v, %v", providers, err)
	}
}

func TestModelRoleEditorSavesModelPromptAndParams(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	setupSkillRoot(t)
	p, err := (aicfg.ProviderEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Models: []string{"m1", "m2"}}).SaveProvider()
	if err != nil {
		t.Fatal(err)
	}
	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsRoles)
	tt.SetSize(1100, 1600)
	tt.Frame()
	for _, role := range aicfg.RoleKeys {
		binding := s.roles[role]
		if binding.Provider != p.ID || binding.Model != "m1" {
			t.Fatalf("角色 %s 默认值 = %+v", role, binding)
		}
	}
	clickProfile(t, tt, "编辑角色 "+modelRoleLabels[aicfg.RoleMain])
	field, ok := tt.AccessByRole(ui.RoleComboBox, modelRoleLabels[aicfg.RoleMain]+"模型")
	if !ok || field.Bounds.H <= 0 {
		t.Fatal("未找到主分析员模型输入框")
	}
	r := field.Bounds
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("m-manual")
	tt.Frame()
	replaceSettingsField(t, tt, "角色提示词", "附加要求：优先核对 {{site}} 的采集覆盖。")
	clickProfile(t, tt, "技能")
	clickProfile(t, tt, "geo · 示例技能")
	clickProfile(t, tt, "工具")
	clickProfile(t, tt, "use_skill · 加载已选技能的说明（只读）")
	clickProfile(t, tt, "参数")
	replaceSettingsField(t, tt, "最大输出 token", "2048")
	clickProfile(t, tt, "保存角色")
	waitSettingsText(t, tt, "设置已保存")

	roles, err := aicfg.Roles()
	if err != nil || roles[aicfg.RoleMain].Model != "m-manual" {
		t.Fatalf("手填模型未保存: %+v, %v", roles, err)
	}
	if roles[aicfg.RoleSearch].Model != "m1" {
		t.Fatal("修改一个角色不应影响其他角色")
	}
	configs, err := aicfg.RoleConfigs()
	if err != nil || configs[aicfg.RoleMain].MaxOutputTokens != 2048 ||
		!slices.Equal(configs[aicfg.RoleMain].Skills, []string{"geo"}) ||
		!slices.Equal(configs[aicfg.RoleMain].Tools, []string{"use_skill"}) {
		t.Fatalf("请求参数或技能未保存: %+v, %v", configs, err)
	}
	versions, current, err := aicfg.RolePrompts(aicfg.RoleMain)
	if err != nil || len(versions) != 1 || current != versions[0].ID ||
		!strings.Contains(versions[0].Text, "{{site}}") {
		t.Fatalf("提示词版本未保存: %+v, %s, %v", versions, current, err)
	}
}

func TestModelCustomRoleAppearsAndSaves(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	p, err := (aicfg.ProviderEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Models: []string{"m1", "m2"}}).SaveProvider()
	if err != nil {
		t.Fatal(err)
	}
	role, err := aicfg.SaveCustomRole(aicfg.CustomRole{Name: "转化路径分析员", RoleConfig: aicfg.RoleConfig{Provider: p.ID, Model: "m1"}})
	if err != nil {
		t.Fatal(err)
	}
	version, err := aicfg.SaveRolePrompt(role.ID, "只补充转化路径。", "")
	if err != nil {
		t.Fatal(err)
	}
	role.PromptCurrent = version.ID
	if _, err := aicfg.SaveCustomRole(role); err != nil {
		t.Fatal(err)
	}
	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsRoles)
	tt.SetSize(1100, 1800)
	tt.Frame()
	if !tt.HasText("自定义角色") || !tt.HasText("转化路径分析员") || !tt.HasText("提示词 "+version.ID) {
		t.Fatalf("设置页未列出自定义角色: %q", tt.Texts())
	}
	clickProfile(t, tt, "编辑角色 转化路径分析员")
	replaceSettingsField(t, tt, "角色名称", "转化分析员")
	clickProfile(t, tt, "保存角色")
	waitSettingsText(t, tt, "设置已保存")
	roles, err := aicfg.CustomRoles()
	if err != nil || len(roles) != 1 || roles[0].Name != "转化分析员" || roles[0].PromptCurrent != version.ID {
		t.Fatalf("自定义角色保存 = %+v, %v", roles, err)
	}
}

func TestResolveChatProfileMigratesLegacyID(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	p, err := (aicfg.ProfileEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Model: "legacy"}).Save()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := localTeamProfiles()
	if err != nil || len(opts) != 1 {
		t.Fatalf("opts = %+v, %v", opts, err)
	}
	canonical, migrated := resolveChatProfile(opts, p.ID)
	want := aicfg.ModelRef{Provider: p.ID, Model: "legacy"}.String()
	if canonical != want || !migrated || !chatProfileExists(opts, canonical) {
		t.Fatalf("旧会话解析 = %q, %t，期望 %q", canonical, migrated, want)
	}
}

func TestModelProviderReadFailurePreservesDraftAndFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	if _, err := (aicfg.ProviderEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Models: []string{"local"}}).SaveProvider(); err != nil {
		t.Fatal(err)
	}
	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsAI)
	tt.SetSize(1100, 1600)
	clickProfile(t, tt, "编辑 本地")
	replaceSettingsField(t, tt, "供应商名称", "草稿")
	file := filepath.Join(root, providersFileNameForTest())
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	clickProfile(t, tt, "保存模型供应商")
	if !tt.HasText("保存模型供应商") || s.providerDraft.Name != "草稿" {
		t.Fatal("读取失败应留下草稿")
	}
	clickProfile(t, tt, "取消")
	clickProfile(t, tt, "放弃修改")
	clickProfile(t, tt, "刷新模型供应商")
	if tt.HasText("新建模型供应商") || !tt.HasText("重试读取模型供应商") {
		t.Fatal("读取失败不应展示空列表写入入口")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "{" {
		t.Fatal("现有坏文件被覆盖")
	}
}

// providersFileNameForTest 避免在测试里复制实现里的文件名常量。
func providersFileNameForTest() string { return "model-providers.json" }
