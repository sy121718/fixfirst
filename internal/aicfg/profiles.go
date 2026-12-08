package aicfg

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/localcfg"
)

// DefaultProfileID 是旧 ai-config.json 的只读引用，不把密钥迁移到具名配置。
const DefaultProfileID = "default"

const (
	profilesFileName   = "chat-profiles.json"
	defaultProfileName = "默认连接（只读）"
)

var (
	profileWrites     sync.Mutex
	errProfileFile    = errors.New("无法读取本机 chat-profiles.json，请检查文件后重试；不会覆盖原配置。")
	errProfileChanged = errors.New("本机连接已变化或不存在，未写入；请重新打开后核对。")
)

// ChatProfile 是可展示的对话连接摘要；只提供稳定标识、名称和所请求的模型，不含地址或凭据。
type ChatProfile struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Model   string     `json:"model"`
	Backend ai.Backend `json:"backend"`
	stamp   [32]byte   // 仅在本进程内校验用户看到的连接版本，不进入 JSON 或运行历史。
}

type profileEntry struct {
	ChatProfile
	BaseURL string `json:"baseUrl,omitempty"`
	APIKey  string `json:"apiKey,omitempty"`
}

type profileFile struct {
	Version  int            `json:"version"`
	Profiles []profileEntry `json:"profiles"`
}

// ProfileEditor 是设置页的本地草稿。NewKey 只接受用户新输入的密钥，不回填原密钥。
type ProfileEditor struct {
	Name, Model, BaseURL string
	Backend              ai.Backend
	NewKey               string `json:"-"`
	id, keyAt            string
	revision             [32]byte
}

func (e ProfileEditor) normalized() ProfileEditor {
	e.Name, e.Model = strings.TrimSpace(e.Name), strings.TrimSpace(e.Model)
	e.BaseURL, e.NewKey = strings.TrimRight(strings.TrimSpace(e.BaseURL), "/"), strings.TrimSpace(e.NewKey)
	return e
}

func openAIBase(base string) string {
	if base == "" {
		return ai.DefaultOpenAIBaseURL
	}
	return base
}

// Validate 在本机校验草稿；改换 OpenAI 端点后必须重新输入密钥，不会把原凭据搬到新地址。
func (e ProfileEditor) Validate() error {
	e = e.normalized()
	if e.Name == "" || e.Model == "" || strings.IndexFunc(e.Name+e.Model, unicode.IsControl) != -1 {
		return errors.New("请填写单行的连接名称和对话模型。")
	}
	if err := baseURLProblem(e.BaseURL); err != nil {
		return err
	}
	switch e.Backend {
	case ai.BackendOpenAI:
		if e.NewKey == "" && e.keyAt != openAIBase(e.BaseURL) {
			return errors.New("此服务地址需要输入 API Key。")
		}
	case ai.BackendOllama:
		if e.NewKey != "" {
			return errors.New("Ollama 连接不使用 API Key。")
		}
	default:
		return errors.New("请明确选择 OpenAI 兼容或 Ollama 后端。")
	}
	if e.NewKey != "" && (strings.Contains(e.Name, e.NewKey) || strings.Contains(e.Model, e.NewKey) || strings.Contains(e.BaseURL, e.NewKey)) {
		return errors.New("请勿把 API Key 填入名称、模型或服务地址。")
	}
	return nil
}

// baseURLProblem 校验可保存或可探测的服务地址；空地址表示使用默认值。
func baseURLProblem(base string) error {
	if base == "" {
		return nil
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(base, "#") {
		return errors.New("服务地址须是完整 HTTP(S) 地址，不含账号、查询参数或片段。")
	}
	return nil
}

func (p profileEntry) draft() ProfileEditor {
	return ProfileEditor{Name: p.Name, Model: p.Model, BaseURL: p.BaseURL, Backend: p.Backend, NewKey: p.APIKey}
}

func (p profileEntry) revision() [32]byte {
	data, _ := json.Marshal(p) // 记录仅由字符串组成，可确定性编码；摘要不离开内存。
	return sha256.Sum256(data)
}

func (p profileEntry) summary() ChatProfile {
	v := p.ChatProfile
	v.stamp = p.revision()
	return v
}

// readProfiles 区分文件缺失与损坏；不能把不认识的版本、字段或无效条目当成空列表覆盖。
func readProfiles() (*localcfg.Store, []profileEntry, error) {
	store, err := localcfg.Open()
	if err != nil {
		return nil, nil, errProfileFile
	}
	path := store.Path(profilesFileName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, []profileEntry{}, nil
	}
	// 缺失可新建，符号链接或非常规文件不作为新配置覆盖，也不从它们读取凭据。
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, errProfileFile
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, errProfileFile
	}
	defer f.Close()
	var file profileFile
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if dec.Decode(&file) != nil || dec.Decode(new(any)) != io.EOF || file.Version != 1 || file.Profiles == nil {
		return nil, nil, errProfileFile
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, p := range file.Profiles {
		name := strings.ToLower(p.Name)
		d := p.draft()
		// ID 会写入运行记录，只接受本程序生成的随机标识，不接受误填的 URL 或凭据。
		id, ok := strings.CutPrefix(p.ID, "p_")
		if !ok || len(id) < 26 || strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" ||
			p.Name == defaultProfileName || ids[p.ID] || names[name] || d != d.normalized() || d.Validate() != nil {
			return nil, nil, errProfileFile
		}
		ids[p.ID], names[name] = true, true
	}
	return store, file.Profiles, nil
}

// defaultProfile 只引用旧配置的对话字段；知识库的 embedding、rerank 及其地址不进入团队客户端。
func defaultProfile() (profileEntry, time.Duration, error) {
	cfg, err := Load()
	if err != nil {
		return profileEntry{}, 0, errors.New("无法读取本机 ai-config.json，请先检查原配置。")
	}
	p := profileEntry{ChatProfile: ChatProfile{ID: DefaultProfileID, Name: defaultProfileName, Model: cfg.ChatModel, Backend: ai.Backend(cfg.Backend)}, BaseURL: cfg.BaseURL}
	if p.Backend == ai.BackendOpenAI {
		p.APIKey = cfg.APIKey
	}
	if p.draft().Validate() != nil {
		return profileEntry{}, 0, ai.ErrNotConfigured
	}
	return p, time.Duration(cfg.TimeoutSeconds) * time.Second, nil
}

// ChatProfiles 仅在本机列出能构造纯文本请求的连接，不探测服务、生成密钥副本或隐式选取默认项。
func ChatProfiles() ([]ChatProfile, error) {
	_, profiles, err := readProfiles()
	if err != nil {
		return nil, err
	}
	list := make([]ChatProfile, 0, len(profiles)+1)
	if p, _, err := defaultProfile(); err == nil {
		list = append(list, p.summary())
	} else if !errors.Is(err, ai.ErrNotConfigured) {
		return nil, err
	}
	for _, p := range profiles {
		list = append(list, p.summary())
	}
	return list, nil
}

func namedProfile(id string) (profileEntry, error) {
	if id == "" || id == DefaultProfileID {
		return profileEntry{}, errors.New("请选择可编辑的具名连接。")
	}
	_, profiles, err := readProfiles()
	if err != nil {
		return profileEntry{}, err
	}
	for _, p := range profiles {
		if p.ID == id {
			return p, nil
		}
	}
	return profileEntry{}, errProfileChanged
}

func resolveProfile(id string) (profileEntry, time.Duration, error) {
	if id == DefaultProfileID {
		return defaultProfile()
	}
	p, err := namedProfile(id)
	return p, 0, err
}

// ChatClient 为明确指定的 ID 解析当前本地快照，不发起请求、不回退，也不配置 embedding 或 rerank。
func ChatClient(id string) (*ai.Client, error) {
	p, timeout, err := resolveProfile(id)
	if err != nil {
		return nil, err
	}
	return p.chatClient(timeout)
}

// Client 在用户确认后绑定之前展示的连接版本；若端点或凭据等已换则拒绝，不沿用授权。
func (p ChatProfile) Client() (*ai.Client, error) {
	entry, timeout, err := resolveProfile(p.ID)
	if err != nil {
		return nil, err
	}
	if entry.summary() != p {
		return nil, errProfileChanged
	}
	return entry.chatClient(timeout)
}

func (p profileEntry) chatClient(timeout time.Duration) (*ai.Client, error) {
	return ai.New(ai.Config{Backend: p.Backend, BaseURL: p.BaseURL, APIKey: p.APIKey, ChatModel: p.Model, Timeout: timeout})
}

// SavedClient 只解析编辑时的已保存版本；端点在用户确认前若有变化则拒绝测试。
func (e ProfileEditor) SavedClient() (*ai.Client, error) {
	p, err := namedProfile(e.id)
	if err != nil {
		return nil, err
	}
	if p.revision() != e.revision {
		return nil, errProfileChanged
	}
	return p.chatClient(0)
}

// Models 只向草稿当前填写的后端与地址读取模型名，不写文件。
// 编辑既有 OpenAI 连接且地址未变时可复用已保存密钥；换了地址则不会把旧密钥带过去。
func (e ProfileEditor) Models(ctx context.Context) ([]string, error) {
	e = e.normalized()
	if err := baseURLProblem(e.BaseURL); err != nil {
		return nil, err
	}
	key := ""
	switch e.Backend {
	case ai.BackendOpenAI:
		key = e.NewKey
		if key == "" && e.id != "" && e.keyAt != "" && e.keyAt == openAIBase(e.BaseURL) {
			p, err := namedProfile(e.id)
			if err != nil {
				return nil, err
			}
			if p.revision() != e.revision {
				return nil, errProfileChanged
			}
			key = p.APIKey
		}
	case ai.BackendOllama:
	default:
		return nil, errors.New("请明确选择 OpenAI 兼容或 Ollama 后端。")
	}
	client, err := ai.New(ai.Config{Backend: e.Backend, BaseURL: e.BaseURL, APIKey: key})
	if err != nil {
		return nil, err
	}
	return client.Models(ctx)
}

// EditProfile 打开具名连接的草稿；保留字段版本用于拒绝过时的保存或删除。
func EditProfile(id string) (ProfileEditor, error) {
	p, err := namedProfile(id)
	if err != nil {
		return ProfileEditor{}, err
	}
	e := p.draft()
	e.NewKey, e.id, e.revision = "", p.ID, p.revision()
	if p.APIKey != "" {
		e.keyAt = openAIBase(p.BaseURL)
	}
	return e, nil
}

// Save 以 0600 原子保存校验通过的具名草稿；新建时生成不随名称变化且不复用的 ID。
func (e ProfileEditor) Save() (ChatProfile, error) { return e.write(false) }

// Delete 删除编辑时选中的版本，不接受默认连接或过期草稿。
func (e ProfileEditor) Delete() error { _, err := e.write(true); return err }

func (e ProfileEditor) write(remove bool) (ChatProfile, error) {
	profileWrites.Lock()
	defer profileWrites.Unlock()
	store, profiles, err := readProfiles()
	if err != nil {
		return ChatProfile{}, err
	}
	e = e.normalized()
	at := -1
	for i, p := range profiles {
		if p.ID == e.id {
			at = i
		} else if !remove && strings.EqualFold(p.Name, e.Name) {
			return ChatProfile{}, errors.New("连接名称已存在，请使用不同名称。")
		}
	}
	if (e.id != "" || remove) && (at < 0 || profiles[at].revision() != e.revision) {
		return ChatProfile{}, errProfileChanged
	}
	var saved ChatProfile
	if remove {
		profiles = append(profiles[:at], profiles[at+1:]...)
	} else {
		if err := e.Validate(); err != nil {
			return ChatProfile{}, err
		}
		if e.Name == defaultProfileName {
			return ChatProfile{}, errors.New("该名称保留给默认连接。")
		}
		id := e.id
		if at < 0 {
			id = "p_" + rand.Text()
		} else if e.Backend == ai.BackendOpenAI && e.NewKey == "" {
			e.NewKey = profiles[at].APIKey
		}
		// 留用旧密钥时也要检查它没有被误填到新的可展示字段内。
		if err := e.Validate(); err != nil {
			return ChatProfile{}, err
		}
		saved = ChatProfile{ID: id, Name: e.Name, Model: e.Model, Backend: e.Backend}
		p := profileEntry{ChatProfile: saved, BaseURL: e.BaseURL, APIKey: e.NewKey}
		saved = p.summary()
		if at < 0 {
			profiles = append(profiles, p)
		} else {
			profiles[at] = p
		}
	}
	if err := store.Save(profilesFileName, profileFile{Version: 1, Profiles: profiles}); err != nil {
		return ChatProfile{}, errors.New("保存本机对话连接失败，请检查目录权限；未替换原配置。")
	}
	return saved, nil
}
