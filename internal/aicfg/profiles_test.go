package aicfg

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"mygo-seo/internal/ai"
)

func TestProfilesPreserveLegacyAndRouteOnlyExplicitChat(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	var calls [2]atomic.Int32
	fake := func(i int, path, model, authorization string) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls[i].Add(1)
			var p struct {
				Model    string                           `json:"model"`
				Messages []struct{ Role, Content string } `json:"messages"`
				Tools    json.RawMessage                  `json:"tools"`
			}
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil || r.Method != http.MethodPost || r.URL.Path != path ||
				r.Header.Get("Authorization") != authorization || p.Model != model || len(p.Messages) != 2 ||
				p.Messages[0].Role != "system" || p.Messages[1].Content != "问题" || len(p.Tools) != 0 {
				t.Error("发送目标、凭据或纯文本载荷不符合已选连接")
			}
			if i == 0 {
				_, _ = io.WriteString(w, `{"model":"open-served","choices":[{"message":{"content":"ok"}}]}`)
			} else {
				_, _ = io.WriteString(w, `{"model":"local-served","message":{"content":"ok"}}`)
			}
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	open := fake(0, "/v1/chat/completions", "open-model", "Bearer sample-open-credential")
	local := fake(1, "/api/chat", "local-model", "")
	oldPath := filepath.Join(root, FileName)
	legacy := []byte(`{"backend":"openai","apiKey":"sample-legacy-credential","baseUrl":"` + open.URL + `","embeddingModel":"embed","chatModel":"legacy","rerankUrl":"` + local.URL + `/rank","timeoutSeconds":21,"futureSetting":true}`)
	if err := os.WriteFile(oldPath, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := (ProfileEditor{Name: "云端", Backend: ai.BackendOpenAI, BaseURL: open.URL + "/v1/", Model: "open-model", NewKey: "sample-open-credential"}).Save()
	if err != nil {
		t.Fatal("创建具名 OpenAI 连接失败", err)
	}
	b, err := (ProfileEditor{Name: "本地", Backend: ai.BackendOllama, BaseURL: local.URL, Model: "local-model"}).Save()
	if err != nil {
		t.Fatal("创建具名 Ollama 连接失败", err)
	}
	list, err := ChatProfiles()
	if err != nil || len(list) != 3 || list[0].ID != DefaultProfileID || a.ID == b.ID || b.ID == DefaultProfileID {
		t.Fatal("应列出互不混淆的有效连接及只读默认配置", err)
	}
	data, err := json.Marshal(list)
	if err != nil || bytes.Contains(data, []byte("credential")) || bytes.Contains(data, []byte(open.URL)) || bytes.Contains(data, []byte(local.URL)) {
		t.Fatal("可展示的描述不能包含密钥或私有 URL")
	}
	info, err := os.Stat(filepath.Join(root, profilesFileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("具名配置未使用 0600 权限")
	}
	named, err := os.ReadFile(filepath.Join(root, profilesFileName))
	if err != nil || bytes.Contains(named, []byte("sample-legacy-credential")) {
		t.Fatal("旧密钥被复制到新文件")
	}
	for _, id := range []string{a.ID, b.ID, DefaultProfileID} {
		c, err := ChatClient(id)
		if err != nil || !c.ChatReady() || c.EmbeddingReady() || c.RerankReady() {
			t.Fatal("选定连接必须仅对话就绪")
		}
		if _, err := c.Rerank(context.Background(), "问题", []string{"资料"}); err == nil {
			t.Fatal("团队连接不应具有 rerank 路径")
		}
	}
	if calls[0].Load()+calls[1].Load() != 0 {
		t.Fatal("本地读写、列表和选取不能触发远端调用")
	}
	for i, p := range []ChatProfile{a, b} {
		client, err := ChatClient(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		result, err := client.ChatDetailed(context.Background(), "规则", "问题")
		if err != nil || result.Model != []string{"open-served", "local-served"}[i] {
			t.Fatal("模型未返回所选服务的真实结果", err)
		}
	}
	if calls[0].Load() != 1 || calls[1].Load() != 1 {
		t.Fatal("不能向未选择的地址重试或回退")
	}
	if _, err := EditProfile(DefaultProfileID); err == nil {
		t.Fatal("默认连接必须只读")
	}
	for _, id := range []string{"", "missing"} {
		if _, err := ChatClient(id); err == nil {
			t.Fatal("显式选择失败时不能改用默认配置")
		}
	}
	if got, err := os.ReadFile(oldPath); err != nil || !bytes.Equal(got, legacy) {
		t.Fatal("旧配置内容发生变化")
	}
}

func TestProfileEditsCheckSecretsAndSavedRevision(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	e := ProfileEditor{Name: "Review", Backend: ai.BackendOpenAI, BaseURL: "https://one.test/v1", Model: "analysis", NewKey: "sample-one-credential"}
	p, err := e.Save()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Save(); err == nil {
		t.Fatal("不能新建重名连接")
	}
	edit, err := EditProfile(p.ID)
	if err != nil || edit.NewKey != "" {
		t.Fatal("编辑不能回填已有密钥")
	}
	stale := edit
	edit.Name, edit.Model = "SEO", "new-model"
	updated, err := edit.Save()
	if err != nil || updated.ID != p.ID || updated.Model != "new-model" {
		t.Fatal("修改模型不应改变记录标识")
	}
	if err := stale.Delete(); err == nil {
		t.Fatal("不能删除已由其他入口修改的记录")
	}
	stale.NewKey = "sample-stale-credential"
	if _, err := stale.Save(); err == nil {
		t.Fatal("不能以旧草稿覆盖更新的密钥")
	}
	edit, err = EditProfile(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	edit.BaseURL = "https://two.test/v1"
	if _, err := edit.Save(); err == nil {
		t.Fatal("更换服务域名不应沿用旧密钥")
	}
	edit.NewKey = "sample-two-credential"
	if _, err := edit.Save(); err != nil {
		t.Fatal("显式更换目标与密钥应可保存", err)
	}
	if _, err := updated.Client(); err == nil {
		t.Fatal("即使名称和模型未变，也不能将原授权用于新端点")
	}
	if _, err := edit.SavedClient(); err == nil {
		t.Fatal("旧编辑草稿不能发起新端点的连接测试")
	}
	listed, err := ChatProfiles()
	if err != nil || len(listed) != 1 {
		t.Fatal("新授权应读取当前连接")
	}
	if _, err := listed[0].Client(); err != nil {
		t.Fatal("未变化的授权应可解析")
	}
	for _, url := range []string{"https://name:password@two.test", "https://two.test/v1?apiKey=private", "/relative", "file:///tmp/fake"} {
		edit.BaseURL = url
		if edit.Validate() == nil {
			t.Fatal("非法地址或 URL 附带凭据不应作为具名连接")
		}
	}
	edit, err = EditProfile(p.ID)
	if err != nil || edit.Delete() != nil {
		t.Fatal("不能删除当前记录")
	}
	if _, err := ChatClient(p.ID); err == nil {
		t.Fatal("已删除的连接不能继续解析或回退")
	}
	newProfile, err := e.Save()
	if err != nil || newProfile.ID == p.ID {
		t.Fatal("删除后新建不能复用原授权标识")
	}
}

func TestBrokenProfileFileCannotBeOverwritten(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	e := ProfileEditor{Name: "本机", Backend: ai.BackendOllama, BaseURL: "http://localhost:11434", Model: "local"}
	p, err := e.Save()
	if err != nil {
		t.Fatal(err)
	}
	edit, err := EditProfile(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"{", "null", "{}", `{"version":2,"profiles":[]}`, `{"version":1,"profiles":null}`, `{"version":1,"profiles":[{}]}`, `{"version":1,"profiles":[{"id":"https://private.invalid","name":"本地","backend":"ollama","model":"ok"}]}`, `{"version":1,"profiles":[],"future":true}`} {
		path := filepath.Join(root, profilesFileName)
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ChatProfiles(); err == nil {
			t.Fatal("不可读或未知格式不应伪装为空列表")
		}
		if _, err := e.Save(); err == nil {
			t.Fatal("不应覆盖坏配置新建连接")
		}
		if _, err := edit.Save(); err == nil || edit.Delete() == nil {
			t.Fatal("不能覆盖坏配置修改或删除连接")
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != bad {
			t.Fatal("已有配置文件被覆盖")
		}
	}
}

func TestUnavailableProfileTargetIsNotAnEmptyList(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	path := filepath.Join(root, profilesFileName)
	if err := os.Symlink(filepath.Join(root, "missing"), path); err != nil {
		t.Skip("此环境不能创建符号链接")
	}
	e := ProfileEditor{Name: "原配置不可读", Backend: ai.BackendOllama, Model: "m"}
	if _, err := e.Save(); err == nil {
		t.Fatal("不可达的现有配置不能作为空文件覆盖")
	}
	if _, err := os.Readlink(path); err != nil {
		t.Fatal("原配置链接被替换")
	}
}

func TestProfileEditorModelsReuseSavedKeyOnlyAtSameAddress(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	var savedAuth, otherAuth atomic.Value
	respond := func(auth *atomic.Value) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
				t.Errorf("模型列表请求 = %s %s", r.Method, r.URL.Path)
			}
			auth.Store(r.Header.Get("Authorization"))
			_, _ = io.WriteString(w, `{"data":[{"id":"m1"},{"id":"m2"}]}`)
		}
	}
	saved := httptest.NewServer(respond(&savedAuth))
	defer saved.Close()
	other := httptest.NewServer(respond(&otherAuth))
	defer other.Close()

	profile, err := (ProfileEditor{Name: "云端", Backend: ai.BackendOpenAI, BaseURL: saved.URL, Model: "m1", NewKey: "saved-secret"}).Save()
	if err != nil {
		t.Fatal(err)
	}
	e, err := EditProfile(profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, profilesFileName)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	models, err := e.Models(context.Background())
	if err != nil || len(models) != 2 || models[0] != "m1" || models[1] != "m2" {
		t.Fatalf("Models = %v, %v", models, err)
	}
	if got, _ := savedAuth.Load().(string); got != "Bearer saved-secret" {
		t.Fatalf("编辑未改地址时应复用已保存密钥，Authorization = %q", got)
	}

	e.BaseURL = other.URL
	if _, err := e.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := otherAuth.Load().(string); got != "" {
		t.Fatalf("换地址后不应复用旧密钥，Authorization = %q", got)
	}

	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("读取模型列表不应改写配置")
	}
}

func TestUnusableLegacyIsNotAnAuthorizedProfile(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	for _, cfg := range []Config{{}, {Backend: "unknown", ChatModel: "model", APIKey: "sample-key"}, {Backend: "openai", ChatModel: "model"}, {Backend: "ollama", ChatModel: "model", BaseURL: "bad url"}} {
		if err := Save(cfg); err != nil {
			t.Fatal(err)
		}
		if list, err := ChatProfiles(); err != nil || len(list) != 0 {
			t.Fatal("未配置或未知后端不应进入可用列表")
		}
		if _, err := ChatClient(DefaultProfileID); err == nil {
			t.Fatal("无效的旧配置不能回退")
		}
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("MYGO_SEO_HOME"), profilesFileName)); !os.IsNotExist(err) {
		t.Fatal("枚举不能隐式创建具名配置")
	}
}
