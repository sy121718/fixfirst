package aicfg

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"mygo-seo/internal/ai"
)

func TestProvidersMigrateLegacyProfilesAndSeedRoles(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	a, err := (ProfileEditor{Name: "云端", Backend: ai.BackendOpenAI, BaseURL: "https://open.example.invalid", Model: "chat-a", NewKey: "key-a"}).Save()
	if err != nil {
		t.Fatal(err)
	}
	b, err := (ProfileEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Model: "chat-b"}).Save()
	if err != nil {
		t.Fatal(err)
	}

	providers, err := Providers()
	if err != nil || len(providers) != 2 {
		t.Fatalf("Providers = %v, %v", providers, err)
	}
	if providers[0].ID != a.ID || !slices.Equal(providers[0].Models, []string{"chat-a"}) || providers[0].ReadOnly {
		t.Fatalf("第一个供应商 = %+v", providers[0])
	}
	if providers[1].ID != b.ID || !slices.Equal(providers[1].Models, []string{"chat-b"}) {
		t.Fatalf("第二个供应商 = %+v", providers[1])
	}

	roles, err := Roles()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]ModelRef{
		RoleMain:      {Provider: a.ID, Model: "chat-a"},
		RoleSearch:    {Provider: a.ID, Model: "chat-a"},
		RoleTechnical: {Provider: b.ID, Model: "chat-b"},
		RoleReview:    {Provider: b.ID, Model: "chat-b"},
	}
	for role, ref := range want {
		if got := roles[role]; got != (RoleBinding{Provider: ref.Provider, Model: ref.Model}) {
			t.Fatalf("角色 %s = %+v，期望 %+v", role, got, ref)
		}
	}

	if ref, err := ResolveModel(a.ID); err != nil || ref != (ModelRef{Provider: a.ID, Model: "chat-a"}) {
		t.Fatalf("旧 profile ID 解析 = %+v, %v", ref, err)
	}
	options, err := ModelOptions()
	if err != nil || len(options) != 2 {
		t.Fatalf("ModelOptions = %v, %v", options, err)
	}

	edit, err := EditProvider(providers[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	edit.Name = "云端二号"
	if _, err := edit.SaveProvider(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, providersFileName))
	if err != nil || !strings.Contains(string(raw), `"legacyProfiles"`) || !strings.Contains(string(raw), `"chat-a"`) {
		t.Fatal("保存供应商时应同时落盘旧 ID 映射")
	}
	old, err := os.ReadFile(filepath.Join(root, profilesFileName))
	if err != nil || !strings.Contains(string(old), "chat-a") {
		t.Fatal("旧 chat-profiles.json 不能被覆盖")
	}
}

func TestProviderEditorReusesKeyAndRejectsAddressMove(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	saved, err := (ProviderEditor{Name: "云端", Backend: ai.BackendOpenAI, BaseURL: "https://one.example.invalid", NewKey: "provider-secret", Models: []string{"m1", "m2"}}).SaveProvider()
	if err != nil {
		t.Fatal(err)
	}
	edit, err := EditProvider(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if edit.NewKey != "" || !slices.Equal(edit.Models, []string{"m1", "m2"}) {
		t.Fatalf("编辑草稿不应回填密钥，且应带模型列表: %+v", edit)
	}
	if _, err := edit.SaveProvider(); err != nil {
		t.Fatal("同一地址留空应沿用原密钥", err)
	}
	raw, _ := os.ReadFile(filepath.Join(root, providersFileName))
	if !strings.Contains(string(raw), "provider-secret") {
		t.Fatal("沿用密钥时不应丢失")
	}

	edit, err = EditProvider(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	edit.BaseURL = "https://two.example.invalid"
	if _, err := edit.SaveProvider(); err == nil {
		t.Fatal("换地址后必须重新输入密钥")
	}
}

func TestProviderEditorFetchModelsUsesSavedKeyOnlyAtSameAddress(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	var savedAuth, movedAuth string
	respond := func(auth *string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
				t.Errorf("模型列表请求 = %s %s", r.Method, r.URL.Path)
			}
			*auth = r.Header.Get("Authorization")
			_, _ = io.WriteString(w, `{"data":[{"id":"m1"},{"id":"m2"}]}`)
		}
	}
	saved := httptest.NewServer(respond(&savedAuth))
	defer saved.Close()
	moved := httptest.NewServer(respond(&movedAuth))
	defer moved.Close()

	p, err := (ProviderEditor{Name: "云端", Backend: ai.BackendOpenAI, BaseURL: saved.URL, NewKey: "saved-key", Models: []string{"m1"}}).SaveProvider()
	if err != nil {
		t.Fatal(err)
	}
	edit, err := EditProvider(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	models, err := edit.FetchModels(context.Background())
	if err != nil || !slices.Equal(models, []string{"m1", "m2"}) {
		t.Fatalf("FetchModels = %v, %v", models, err)
	}
	if savedAuth != "Bearer saved-key" {
		t.Fatalf("同一地址应复用已保存密钥，Authorization = %q", savedAuth)
	}

	edit.BaseURL = moved.URL
	if _, err := edit.FetchModels(context.Background()); err != nil {
		t.Fatal(err)
	}
	if movedAuth != "" {
		t.Fatalf("换地址后不应携带旧密钥，Authorization = %q", movedAuth)
	}
}

func TestModelOptionClientRejectsChangedProvider(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	p, err := (ProviderEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Models: []string{"m1"}}).SaveProvider()
	if err != nil {
		t.Fatal(err)
	}
	options, err := ModelOptions()
	if err != nil || len(options) == 0 {
		t.Fatalf("ModelOptions = %v, %v", options, err)
	}
	option := options[0]
	if _, err := option.Client(); err != nil {
		t.Fatal(err)
	}
	edit, err := EditProvider(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	edit.Models = []string{"m2"}
	if _, err := edit.SaveProvider(); err != nil {
		t.Fatal(err)
	}
	if _, err := option.Client(); err == nil {
		t.Fatal("供应商变化后旧选项必须失效")
	}
}

func TestRoleConfigAndPromptVersions(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	p, err := (ProviderEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Models: []string{"m1"}}).SaveProvider()
	if err != nil {
		t.Fatal(err)
	}
	cfg := RoleConfig{Provider: p.ID, Model: "m1", Skills: []string{"geo"}, ReasoningEffort: "high", MaxOutputTokens: 4096, ContextWindowTokens: 128000}
	if err := SaveRoleConfig(RoleMain, cfg); err != nil {
		t.Fatal(err)
	}
	configs, err := RoleConfigs()
	if err != nil || configs[RoleMain].ReasoningEffort != "high" || configs[RoleMain].MaxOutputTokens != 4096 ||
		configs[RoleMain].ContextWindowTokens != 128000 || !slices.Equal(configs[RoleMain].Skills, []string{"geo"}) {
		t.Fatalf("RoleConfigs = %+v, %v", configs, err)
	}

	v1, err := SaveRolePrompt(RoleMain, "第一版 {{site}}", "初稿")
	if err != nil || v1.ID != "v1" {
		t.Fatalf("v1 = %+v, %v", v1, err)
	}
	v2, err := SaveRolePrompt(RoleMain, "第二版", "")
	if err != nil || v2.ID != "v2" {
		t.Fatalf("v2 = %+v, %v", v2, err)
	}
	versions, current, err := RolePrompts(RoleMain)
	if err != nil || len(versions) != 2 || current != "v2" {
		t.Fatalf("versions = %+v current=%s err=%v", versions, current, err)
	}
	if err := RestoreRolePrompt(RoleMain, "v1"); err != nil {
		t.Fatal(err)
	}
	if _, current, _ := RolePrompts(RoleMain); current != "v1" {
		t.Fatalf("回滚后 current = %s", current)
	}

	// 不带 PromptCurrent 的保存应保留现有版本指针。
	cfg.PromptCurrent = ""
	if err := SaveRoleConfig(RoleMain, cfg); err != nil {
		t.Fatal(err)
	}
	if _, current, _ := RolePrompts(RoleMain); current != "v1" {
		t.Fatalf("保存配置不应丢失当前提示词版本: %s", current)
	}
	if err := SaveRoleConfig(RoleMain, RoleConfig{Provider: p.ID, Model: "m1", ReasoningEffort: "max"}); err == nil {
		t.Fatal("非法思考强度应被拒绝")
	}
	if err := RestoreRolePrompt(RoleMain, "missing"); err == nil {
		t.Fatal("未知版本应被拒绝")
	}
}

func TestCustomRoleCRUDAndPromptVersions(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	p, err := (ProviderEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Models: []string{"m1", "m2"}}).SaveProvider()
	if err != nil {
		t.Fatal(err)
	}
	role, err := SaveCustomRole(CustomRole{Name: "转化路径分析员", RoleConfig: RoleConfig{Provider: p.ID, Model: "m1", MaxOutputTokens: 2048}})
	if err != nil || !validCustomRoleID(role.ID) {
		t.Fatalf("保存自定义角色 = %+v, %v", role, err)
	}
	roles, err := CustomRoles()
	if err != nil || len(roles) != 1 || roles[0].Name != "转化路径分析员" || roles[0].MaxOutputTokens != 2048 {
		t.Fatalf("CustomRoles = %+v, %v", roles, err)
	}
	version, err := SaveRolePrompt(role.ID, "只补充转化路径，不重复其他角色。", "")
	if err != nil || version.ID != "v1" {
		t.Fatalf("自定义提示词版本 = %+v, %v", version, err)
	}
	versions, current, err := RolePrompts(role.ID)
	if err != nil || len(versions) != 1 || current != "v1" {
		t.Fatalf("自定义版本读取 = %+v %s, %v", versions, current, err)
	}
	if _, err := SaveCustomRole(CustomRole{Name: "转化路径分析员", RoleConfig: RoleConfig{Provider: p.ID, Model: "m2"}}); err == nil {
		t.Fatal("重名自定义角色应被拒绝")
	}
	if _, err := SaveCustomRole(CustomRole{Name: "search", RoleConfig: RoleConfig{Provider: p.ID, Model: "m1"}}); err == nil {
		t.Fatal("内置角色名应被拒绝")
	}
	if _, err := SaveCustomRole(CustomRole{RoleConfig: RoleConfig{Provider: p.ID, Model: "m1"}}); err == nil {
		t.Fatal("空名称应被拒绝")
	}
	if err := DeleteCustomRole(role.ID); err != nil {
		t.Fatal(err)
	}
	if roles, err := CustomRoles(); err != nil || len(roles) != 0 {
		t.Fatalf("删除后 = %+v, %v", roles, err)
	}
}

func TestRoleSettingsFingerprintChanges(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	p, err := (ProviderEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Models: []string{"m1", "m2"}}).SaveProvider()
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveRoleConfig(RoleMain, RoleConfig{Provider: p.ID, Model: "m1", MaxOutputTokens: 100}); err != nil {
		t.Fatal(err)
	}
	first, err := RoleSettingsFingerprint()
	if err != nil || first == "" {
		t.Fatalf("fingerprint = %q, %v", first, err)
	}
	if err := SaveRoleConfig(RoleMain, RoleConfig{Provider: p.ID, Model: "m1", MaxOutputTokens: 200}); err != nil {
		t.Fatal(err)
	}
	second, err := RoleSettingsFingerprint()
	if err != nil || second == first {
		t.Fatalf("角色参数变化后指纹未变化: %q %q, %v", first, second, err)
	}
}

func TestSaveRoleModelsPreservesSkillsAndPromptVersions(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	p, err := (ProviderEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: "http://127.0.0.1:11434", Models: []string{"m1", "m2"}}).SaveProvider()
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"version":1,"roles":{"main":{"provider":"` + p.ID + `","model":"m1","skills":["geo"],"promptCurrent":"v1"}},"prompts":{"main":{"versions":[{"id":"v1","text":"附加要求"}]}}}`
	if err := os.WriteFile(filepath.Join(root, rolesFileName), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveRoleModels(map[string]RoleBinding{RoleMain: {Provider: p.ID, Model: "m2"}}); err != nil {
		t.Fatal(err)
	}
	var file rolesFile
	data, err := os.ReadFile(filepath.Join(root, rolesFileName))
	if err != nil || json.Unmarshal(data, &file) != nil {
		t.Fatal(err)
	}
	main := file.Roles[RoleMain]
	if main.Model != "m2" || !slices.Equal(main.Skills, []string{"geo"}) || main.PromptCurrent != "v1" {
		t.Fatalf("角色保存丢失其他字段: %+v", main)
	}
	if len(file.Prompts[RoleMain].Versions) != 1 || file.Prompts[RoleMain].Versions[0].Text != "附加要求" {
		t.Fatal("角色保存不应丢失提示词版本")
	}
	if err := SaveRoleModels(map[string]RoleBinding{RoleMain: {Provider: "p_missing", Model: "m1"}}); err == nil {
		t.Fatal("未知供应商应被拒绝")
	}
}
