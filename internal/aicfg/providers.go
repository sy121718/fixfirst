package aicfg

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"unicode"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/localcfg"
)

const (
	providersFileName   = "model-providers.json"
	rolesFileName       = "team-roles.json"
	providerFileVer     = 1
	rolesFileVer        = 1
	roleMainKey         = "main"
	roleSearchKey       = "search"
	roleTechnicalKey    = "technical"
	roleReviewKey       = "review"
	providerIDSeparator = "|"
)

var (
	providerWrites     sync.Mutex
	errProviderFile    = errors.New("无法读取本机模型供应商配置，请检查文件后重试；不会覆盖原配置。")
	errProviderChanged = errors.New("本机模型供应商已变化，请重新打开后核对。")
)

// 角色稳定标识；main 同时用于对话与单模型分析。
const (
	RoleMain      = roleMainKey
	RoleSearch    = roleSearchKey
	RoleTechnical = roleTechnicalKey
	RoleReview    = roleReviewKey
)

// RoleKeys 是团队角色的稳定顺序。
var RoleKeys = []string{RoleMain, RoleSearch, RoleTechnical, RoleReview}

// ChatProvider 是可展示的供应商摘要；只提供稳定标识、名称、后端和已知模型名，不含地址或凭据。
type ChatProvider struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Backend  ai.Backend `json:"backend"`
	Models   []string   `json:"models,omitempty"`
	ReadOnly bool       `json:"-"`
	stamp    [32]byte   // 仅在本进程内校验供应商版本，不进入 JSON 或运行历史。
}

type providerEntry struct {
	ChatProvider
	BaseURL string `json:"baseUrl,omitempty"`
	APIKey  string `json:"apiKey,omitempty"`
}

type legacyProfile struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Name     string `json:"name"`
}

type providerFile struct {
	Version        int             `json:"version"`
	Providers      []providerEntry `json:"providers"`
	LegacyProfiles []legacyProfile `json:"legacyProfiles,omitempty"`
}

// RoleBinding 是角色使用的供应商与模型；模型可手填，不要求已出现在供应商模型列表。
type RoleBinding struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

type roleSettings struct {
	RoleBinding
	Skills              []string `json:"skills,omitempty"`
	Tools               []string `json:"tools,omitempty"`
	PromptCurrent       string   `json:"promptCurrent,omitempty"`
	ReasoningEffort     string   `json:"reasoningEffort,omitempty"`
	MaxOutputTokens     int      `json:"maxOutputTokens,omitempty"`
	ContextWindowTokens int      `json:"contextWindowTokens,omitempty"`
}

type customRoleSettings struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	roleSettings
}

type rolesFile struct {
	Version     int                     `json:"version"`
	Roles       map[string]roleSettings `json:"roles"`
	CustomRoles []customRoleSettings    `json:"customRoles,omitempty"`
	Prompts     map[string]promptSet    `json:"prompts,omitempty"`
}

type promptSet struct {
	Versions []promptVersion `json:"versions"`
}

type promptVersion struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

func (p providerEntry) revision() [32]byte {
	data, _ := json.Marshal(p) // 仅由字符串与模型名组成，可确定性编码；摘要不离开内存。
	return sha256.Sum256(data)
}

func (p providerEntry) summary() ChatProvider {
	v := p.ChatProvider
	v.Models = append([]string(nil), p.Models...)
	v.stamp = p.revision()
	return v
}

func (p providerEntry) chatClient(model string) (*ai.Client, error) {
	return p.chatClientWith(model, "", 0)
}

func (p providerEntry) chatClientWith(model, effort string, maxTokens int) (*ai.Client, error) {
	return ai.New(ai.Config{
		Backend: p.Backend, BaseURL: p.BaseURL, APIKey: p.APIKey, ChatModel: model,
		ReasoningEffort: effort, MaxOutputTokens: maxTokens,
	})
}

func validProviderID(id string) bool {
	rest, ok := strings.CutPrefix(id, "p_")
	return ok && len(rest) >= 26 && strings.Trim(rest, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func migrateLegacyProfiles(profiles []profileEntry) ([]providerEntry, []legacyProfile) {
	entries := make([]providerEntry, 0, len(profiles))
	legacy := make([]legacyProfile, 0, len(profiles))
	for _, p := range profiles {
		entries = append(entries, providerEntry{
			ChatProvider: ChatProvider{ID: p.ID, Name: p.Name, Backend: p.Backend, Models: []string{p.Model}},
			BaseURL:      p.BaseURL,
			APIKey:       p.APIKey,
		})
		legacy = append(legacy, legacyProfile{ID: p.ID, Provider: p.ID, Model: p.Model, Name: p.Name})
	}
	return entries, legacy
}

// readProviderFile 区分文件缺失与损坏；缺失时从旧 chat-profiles.json 迁移到内存。
// 返回值 migrated 为 true 表示新文件尚不存在，任何保存都必须先落盘迁移结果。
func readProviderFile() (*localcfg.Store, []providerEntry, []legacyProfile, bool, error) {
	store, err := localcfg.Open()
	if err != nil {
		return nil, nil, nil, false, errProviderFile
	}
	path := store.Path(providersFileName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		_, profiles, err := readProfiles()
		if err != nil {
			return nil, nil, nil, false, err
		}
		entries, legacy := migrateLegacyProfiles(profiles)
		return store, entries, legacy, true, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, nil, false, errProviderFile
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, nil, false, errProviderFile
	}
	defer f.Close()
	var file providerFile
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if dec.Decode(&file) != nil || dec.Decode(new(any)) != io.EOF || file.Version != providerFileVer || file.Providers == nil {
		return nil, nil, nil, false, errProviderFile
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, p := range file.Providers {
		if err := p.validate(); err != nil {
			return nil, nil, nil, false, errProviderFile
		}
		if ids[p.ID] || names[strings.ToLower(p.Name)] {
			return nil, nil, nil, false, errProviderFile
		}
		ids[p.ID], names[strings.ToLower(p.Name)] = true, true
	}
	legacyIDs := map[string]bool{}
	for _, l := range file.LegacyProfiles {
		if l.ID == "" || legacyIDs[l.ID] || !validProviderID(l.Provider) || strings.TrimSpace(l.Model) == "" {
			return nil, nil, nil, false, errProviderFile
		}
		legacyIDs[l.ID] = true
	}
	return store, file.Providers, file.LegacyProfiles, false, nil
}

func (p providerEntry) validate() error {
	if !validProviderID(p.ID) || p.Name == "" || p.Name == defaultProfileName || strings.IndexFunc(p.Name, unicode.IsControl) != -1 {
		return errors.New("供应商缺少有效标识或名称。")
	}
	if p.Backend != ai.BackendOpenAI && p.Backend != ai.BackendAnthropic && p.Backend != ai.BackendOllama {
		return errors.New("请明确选择 OpenAI 兼容、Anthropic 兼容或 Ollama 后端。")
	}
	if err := baseURLProblem(p.BaseURL); err != nil {
		return err
	}
	switch p.Backend {
	case ai.BackendOpenAI, ai.BackendAnthropic:
		if p.APIKey == "" {
			return errors.New("云端兼容供应商需要 API Key。")
		}
	case ai.BackendOllama:
		if p.APIKey != "" {
			return errors.New("Ollama 供应商不使用 API Key。")
		}
	}
	if p.APIKey != "" && (strings.Contains(p.Name, p.APIKey) || strings.Contains(p.BaseURL, p.APIKey)) {
		return errors.New("请勿把 API Key 填入供应商名称或服务地址。")
	}
	seen := make(map[string]bool, len(p.Models))
	for _, model := range p.Models {
		if model == "" || strings.IndexFunc(model, unicode.IsControl) != -1 || strings.Contains(model, providerIDSeparator) {
			return errors.New("模型名必须是单行文本，且不能包含 “|”。")
		}
		if seen[model] {
			return errors.New("模型名不能重复。")
		}
		seen[model] = true
		if p.APIKey != "" && strings.Contains(model, p.APIKey) {
			return errors.New("请勿把 API Key 填入模型名。")
		}
	}
	return nil
}

// defaultProviderEntry 把旧 ai-config.json 的对话配置作为只读供应商展示，不复制进新文件。
func defaultProviderEntry() (providerEntry, bool) {
	p, _, err := defaultProfile()
	if err != nil {
		return providerEntry{}, false
	}
	return providerEntry{
		ChatProvider: ChatProvider{
			ID: DefaultProfileID, Name: defaultProfileName, Backend: p.Backend,
			Models: []string{p.Model}, ReadOnly: true,
		},
		BaseURL: p.BaseURL,
		APIKey:  p.APIKey,
	}, true
}

func currentProvider(id string) (providerEntry, error) {
	if id == DefaultProfileID {
		p, ok := defaultProviderEntry()
		if !ok {
			return providerEntry{}, ai.ErrNotConfigured
		}
		return p, nil
	}
	_, entries, _, _, err := readProviderFile()
	if err != nil {
		return providerEntry{}, err
	}
	for _, p := range entries {
		if p.ID == id {
			return p, nil
		}
	}
	return providerEntry{}, errProviderChanged
}

// Providers 列出可展示的供应商；旧 ai-config.json 的默认连接作为只读项排在最前。
func Providers() ([]ChatProvider, error) {
	_, entries, _, _, err := readProviderFile()
	if err != nil {
		return nil, err
	}
	list := make([]ChatProvider, 0, len(entries)+1)
	if p, ok := defaultProviderEntry(); ok {
		list = append(list, p.summary())
	}
	for _, p := range entries {
		list = append(list, p.summary())
	}
	return list, nil
}

// ProviderEditor 是供应商设置页的本地草稿；Models 为草稿中已获取或手填的模型列表。
type ProviderEditor struct {
	Name, BaseURL string
	Backend       ai.Backend
	NewKey        string `json:"-"`
	Models        []string
	id, keyAt     string
	revision      [32]byte
}

func (e ProviderEditor) normalized() ProviderEditor {
	e.Name, e.Backend = strings.TrimSpace(e.Name), ai.Backend(strings.TrimSpace(string(e.Backend)))
	e.BaseURL, e.NewKey = strings.TrimRight(strings.TrimSpace(e.BaseURL), "/"), strings.TrimSpace(e.NewKey)
	seen := make(map[string]bool, len(e.Models))
	models := make([]string, 0, len(e.Models))
	for _, model := range e.Models {
		model = strings.TrimSpace(model)
		if model == "" || seen[model] {
			continue
		}
		seen[model] = true
		models = append(models, model)
	}
	e.Models = models
	return e
}

// Validate 校验供应商草稿；模型列表可以为空，角色仍可手填模型名。
func (e ProviderEditor) Validate() error {
	e = e.normalized()
	if e.Name == "" || strings.IndexFunc(e.Name, unicode.IsControl) != -1 {
		return errors.New("请填写单行的供应商名称。")
	}
	if e.Name == defaultProfileName {
		return errors.New("该名称保留给默认连接。")
	}
	if err := baseURLProblem(e.BaseURL); err != nil {
		return err
	}
	switch e.Backend {
	case ai.BackendOpenAI, ai.BackendAnthropic:
		if e.NewKey == "" && e.keyAt != openAIBase(e.BaseURL) {
			return errors.New("此服务地址需要输入 API Key。")
		}
	case ai.BackendOllama:
		if e.NewKey != "" {
			return errors.New("Ollama 供应商不使用 API Key。")
		}
	default:
		return errors.New("请明确选择 OpenAI 兼容、Anthropic 兼容或 Ollama 后端。")
	}
	if e.NewKey != "" && (strings.Contains(e.Name, e.NewKey) || strings.Contains(e.BaseURL, e.NewKey)) {
		return errors.New("请勿把 API Key 填入供应商名称或服务地址。")
	}
	for _, model := range e.Models {
		if strings.IndexFunc(model, unicode.IsControl) != -1 || strings.Contains(model, providerIDSeparator) {
			return errors.New("模型名必须是单行文本，且不能包含 “|”。")
		}
		if e.NewKey != "" && strings.Contains(model, e.NewKey) {
			return errors.New("请勿把 API Key 填入模型名。")
		}
	}
	return nil
}

// EditProvider 打开供应商草稿；地址未变时可复用已保存密钥。
func EditProvider(id string) (ProviderEditor, error) {
	if id == "" || id == DefaultProfileID {
		return ProviderEditor{}, errors.New("请选择可编辑的供应商。")
	}
	p, err := currentProvider(id)
	if err != nil {
		return ProviderEditor{}, err
	}
	e := ProviderEditor{Name: p.Name, BaseURL: p.BaseURL, Backend: p.Backend, Models: append([]string(nil), p.Models...), id: p.ID, revision: p.revision()}
	if p.APIKey != "" {
		e.keyAt = openAIBase(p.BaseURL)
	}
	return e, nil
}

// SaveProvider 以 0600 原子保存供应商；新建时生成稳定随机 ID。
func (e ProviderEditor) SaveProvider() (ChatProvider, error) {
	return e.writeProvider(false)
}

// DeleteProvider 删除编辑时选中的供应商版本；角色会显示为未绑定，不改用其他模型。
func (e ProviderEditor) DeleteProvider() error {
	_, err := e.writeProvider(true)
	return err
}

func (e ProviderEditor) writeProvider(remove bool) (ChatProvider, error) {
	providerWrites.Lock()
	defer providerWrites.Unlock()
	store, providers, legacy, migrated, err := readProviderFile()
	if err != nil {
		return ChatProvider{}, err
	}
	e = e.normalized()
	at := -1
	for i, p := range providers {
		if p.ID == e.id {
			at = i
		} else if !remove && strings.EqualFold(p.Name, e.Name) {
			return ChatProvider{}, errors.New("供应商名称已存在，请使用不同名称。")
		}
	}
	if (e.id != "" || remove) && (at < 0 || providers[at].revision() != e.revision) {
		return ChatProvider{}, errProviderChanged
	}
	var saved ChatProvider
	if remove {
		providers = append(providers[:at], providers[at+1:]...)
	} else {
		if err := e.Validate(); err != nil {
			return ChatProvider{}, err
		}
		key := e.NewKey
		id := e.id
		if at < 0 {
			id = "p_" + rand.Text()
		} else if (e.Backend == ai.BackendOpenAI || e.Backend == ai.BackendAnthropic) && key == "" {
			key = providers[at].APIKey
		}
		if (e.Backend == ai.BackendOpenAI || e.Backend == ai.BackendAnthropic) && key == "" {
			return ChatProvider{}, errors.New("此服务地址需要输入 API Key。")
		}
		p := providerEntry{
			ChatProvider: ChatProvider{ID: id, Name: e.Name, Backend: e.Backend, Models: append([]string(nil), e.Models...)},
			BaseURL:      e.BaseURL,
			APIKey:       key,
		}
		if err := p.validate(); err != nil {
			return ChatProvider{}, err
		}
		saved = p.summary()
		if at < 0 {
			providers = append(providers, p)
		} else {
			providers[at] = p
		}
	}
	if err := store.Save(providersFileName, providerFile{Version: providerFileVer, Providers: providers, LegacyProfiles: legacy}); err != nil {
		return ChatProvider{}, errors.New("保存本机模型供应商失败，请检查目录权限；未替换原配置。")
	}
	_ = migrated // 迁移结果与本次修改一起写入新文件。
	return saved, nil
}

// modelsForDraft 只读取模型名；OpenAI 兼容不带密钥时也照常发送，由服务端决定是否拒绝。
func modelsForDraft(ctx context.Context, backend ai.Backend, baseURL, key string) ([]string, error) {
	client, err := ai.New(ai.Config{Backend: backend, BaseURL: baseURL, APIKey: key})
	if err != nil {
		return nil, err
	}
	return client.Models(ctx)
}

// FetchModels 读取草稿当前地址的模型名；编辑时地址未变且未填新密钥可复用已保存密钥。
func (e ProviderEditor) FetchModels(ctx context.Context) ([]string, error) {
	e = e.normalized()
	if err := baseURLProblem(e.BaseURL); err != nil {
		return nil, err
	}
	if e.Backend != ai.BackendOpenAI && e.Backend != ai.BackendAnthropic && e.Backend != ai.BackendOllama {
		return nil, errors.New("请明确选择 OpenAI 兼容、Anthropic 兼容或 Ollama 后端。")
	}
	key := e.NewKey
	if (e.Backend == ai.BackendOpenAI || e.Backend == ai.BackendAnthropic) && key == "" && e.id != "" && e.keyAt != "" && e.keyAt == openAIBase(e.BaseURL) {
		p, err := currentProvider(e.id)
		if err != nil {
			return nil, err
		}
		if p.revision() != e.revision {
			return nil, errProviderChanged
		}
		key = p.APIKey
	}
	return modelsForDraft(ctx, e.Backend, e.BaseURL, key)
}

// ProviderModels 对已保存的供应商读取模型列表，不修改配置。
func ProviderModels(ctx context.Context, id string) ([]string, error) {
	e, err := EditProvider(id)
	if err != nil {
		return nil, err
	}
	return e.FetchModels(ctx)
}

func readRolesFile(store *localcfg.Store) (rolesFile, bool, error) {
	path := store.Path(rolesFileName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return rolesFile{}, false, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return rolesFile{}, false, errors.New("无法读取本机团队角色配置，请检查文件后重试。")
	}
	f, err := os.Open(path)
	if err != nil {
		return rolesFile{}, false, errors.New("无法读取本机团队角色配置，请检查文件后重试。")
	}
	defer f.Close()
	var file rolesFile
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if dec.Decode(&file) != nil || dec.Decode(new(any)) != io.EOF || file.Version != rolesFileVer || file.Roles == nil {
		return rolesFile{}, false, errors.New("本机团队角色配置格式无效，未覆盖原文件。")
	}
	for role, conf := range file.Roles {
		if !isRoleKey(role) || strings.IndexFunc(conf.Provider+conf.Model, unicode.IsControl) != -1 || strings.Contains(conf.Model, providerIDSeparator) {
			return rolesFile{}, false, errors.New("本机团队角色配置包含未知角色或非法值，未覆盖原文件。")
		}
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, role := range file.CustomRoles {
		if !validCustomRoleID(role.ID) || role.Name == "" || strings.IndexFunc(role.Name, unicode.IsControl) != -1 ||
			ids[role.ID] || names[strings.ToLower(role.Name)] || isRoleKey(role.Name) ||
			strings.IndexFunc(role.Provider+role.Model, unicode.IsControl) != -1 || strings.Contains(role.Model, providerIDSeparator) {
			return rolesFile{}, false, errors.New("本机自定义角色配置无效，未覆盖原文件。")
		}
		ids[role.ID], names[strings.ToLower(role.Name)] = true, true
		if role.PromptCurrent != "" && !hasPromptVersion(file.Prompts[role.ID], role.PromptCurrent) {
			return rolesFile{}, false, errors.New("本机自定义角色提示词版本无效，未覆盖原文件。")
		}
	}
	return file, true, nil
}

func isRoleKey(role string) bool {
	for _, key := range RoleKeys {
		if role == key {
			return true
		}
	}
	return false
}

func defaultRoles(providers []providerEntry) map[string]RoleBinding {
	bindings := make([]RoleBinding, 0, len(providers)+1)
	for _, p := range providers {
		if len(p.Models) > 0 {
			bindings = append(bindings, RoleBinding{Provider: p.ID, Model: p.Models[0]})
		}
	}
	if len(bindings) == 0 {
		if p, ok := defaultProviderEntry(); ok {
			bindings = append(bindings, RoleBinding{Provider: p.ID, Model: p.Models[0]})
		}
	}
	out := make(map[string]RoleBinding, len(RoleKeys))
	if len(bindings) == 0 {
		return out
	}
	out[RoleMain] = bindings[0]
	for i, role := range []string{RoleSearch, RoleTechnical, RoleReview} {
		out[role] = bindings[min(i, len(bindings)-1)]
	}
	return out
}

// Roles 返回四个角色的模型绑定；缺失文件时按旧连接顺序给出默认值，不写盘。
func Roles() (map[string]RoleBinding, error) {
	store, providers, _, _, err := readProviderFile()
	if err != nil {
		return nil, err
	}
	settings, ok, err := readRolesFile(store)
	if err != nil {
		return nil, err
	}
	out := defaultRoles(providers)
	if ok {
		for role, conf := range settings.Roles {
			out[role] = conf.RoleBinding
		}
	}
	return out, nil
}

// SaveRoleModels 只更新角色的供应商与模型，保留技能、预设与提示词版本等字段。
func SaveRoleModels(bindings map[string]RoleBinding) error {
	providerWrites.Lock()
	defer providerWrites.Unlock()
	store, providers, legacy, migrated, err := readProviderFile()
	if err != nil {
		return err
	}
	existing, ok, err := readRolesFile(store)
	if err != nil {
		return err
	}
	settings := make(map[string]roleSettings, len(RoleKeys))
	prompts := map[string]promptSet(nil)
	customRoles := existing.CustomRoles
	if ok {
		for role, conf := range existing.Roles {
			settings[role] = conf
		}
		prompts = existing.Prompts
	} else {
		for role, binding := range defaultRoles(providers) {
			settings[role] = roleSettings{RoleBinding: binding}
		}
	}
	for role, binding := range bindings {
		if !isRoleKey(role) {
			return errors.New("未知的团队角色。")
		}
		binding.Provider, binding.Model = strings.TrimSpace(binding.Provider), strings.TrimSpace(binding.Model)
		if strings.IndexFunc(binding.Provider+binding.Model, unicode.IsControl) != -1 || strings.Contains(binding.Model, providerIDSeparator) {
			return errors.New("角色绑定包含非法字符。")
		}
		if binding.Provider != "" && binding.Provider != DefaultProfileID {
			found := false
			for _, p := range providers {
				if p.ID == binding.Provider {
					found = true
					break
				}
			}
			if !found {
				return errors.New("角色绑定的供应商不存在，请重新选择。")
			}
		}
		if (binding.Provider == "") != (binding.Model == "") {
			return errors.New("角色需要同时选择供应商和模型。")
		}
		conf := settings[role]
		conf.Provider, conf.Model = binding.Provider, binding.Model
		settings[role] = conf
	}
	if migrated {
		if err := store.Save(providersFileName, providerFile{Version: providerFileVer, Providers: providers, LegacyProfiles: legacy}); err != nil {
			return errors.New("保存本机模型供应商失败，请检查目录权限；未替换原配置。")
		}
	}
	if err := store.Save(rolesFileName, rolesFile{Version: rolesFileVer, Roles: settings, CustomRoles: customRoles, Prompts: prompts}); err != nil {
		return errors.New("保存本机团队角色失败，请检查目录权限；未替换原配置。")
	}
	return nil
}

// ModelRef 指向一个供应商下的具体模型，用于会话、运行记录与角色绑定。
type ModelRef struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// String 编码为 provider|model；旧记录中的纯 profile ID 通过 ResolveModel 解析。
func (r ModelRef) String() string {
	if r.Provider == "" || r.Model == "" {
		return ""
	}
	return r.Provider + providerIDSeparator + r.Model
}

// ParseModelRef 解析新编码；旧纯 ID 返回 false。
func ParseModelRef(text string) (ModelRef, bool) {
	provider, model, ok := strings.Cut(strings.TrimSpace(text), providerIDSeparator)
	if !ok || provider == "" || model == "" || strings.Contains(model, providerIDSeparator) {
		return ModelRef{}, false
	}
	return ModelRef{Provider: provider, Model: model}, true
}

// ResolveModel 把新编码或旧 profile ID 统一成 ModelRef，用于读取历史会话与运行记录。
func ResolveModel(ref string) (ModelRef, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ModelRef{}, errors.New("未选择模型。")
	}
	if parsed, ok := ParseModelRef(ref); ok {
		return parsed, nil
	}
	_, providers, legacy, _, err := readProviderFile()
	if err != nil {
		return ModelRef{}, err
	}
	if ref == DefaultProfileID {
		if p, ok := defaultProviderEntry(); ok {
			return ModelRef{Provider: DefaultProfileID, Model: p.Models[0]}, nil
		}
	}
	for _, l := range legacy {
		if l.ID == ref {
			return ModelRef{Provider: l.Provider, Model: l.Model}, nil
		}
	}
	for _, p := range providers {
		if p.ID == ref && len(p.Models) > 0 {
			return ModelRef{Provider: p.ID, Model: p.Models[0]}, nil
		}
	}
	return ModelRef{}, errors.New("模型配置不存在或已移除。")
}

// Client 只解析当前本机配置；供应商被删除后拒绝调用，不回退。
func (r ModelRef) Client() (*ai.Client, error) {
	if r.Provider == "" || r.Model == "" {
		return nil, errors.New("模型配置不完整。")
	}
	p, err := currentProvider(r.Provider)
	if err != nil {
		return nil, err
	}
	return p.chatClient(r.Model)
}

// ModelOption 是给对话与工作台展示的一个“供应商 · 模型”选项。
// stampp 在用户确认运行时校验供应商版本，端点或凭据变化后拒绝沿用旧授权。
type ModelOption struct {
	Ref          ModelRef
	Label        string
	ProviderName string
	ReadOnly     bool
	stamp        [32]byte
}

// Client 重新读取当前供应商并校验版本，防止确认后端点被替换。
func (o ModelOption) Client() (*ai.Client, error) {
	return o.ClientWith("", 0)
}

// ClientWith 在版本校验通过后附加角色请求参数。
func (o ModelOption) ClientWith(effort string, maxTokens int) (*ai.Client, error) {
	p, err := currentProvider(o.Ref.Provider)
	if err != nil {
		return nil, err
	}
	if p.revision() != o.stamp {
		return nil, errProviderChanged
	}
	return p.chatClientWith(o.Ref.Model, effort, maxTokens)
}

// ModelOptions 列出全部可用的“供应商 · 模型”，并补上角色手填但不在模型列表中的绑定。
func ModelOptions() ([]ModelOption, error) {
	store, providers, _, _, err := readProviderFile()
	if err != nil {
		return nil, err
	}
	options := make([]ModelOption, 0, len(providers))
	seen := make(map[string]bool)
	add := func(p providerEntry, model string) {
		ref := ModelRef{Provider: p.ID, Model: model}
		key := ref.String()
		if seen[key] {
			return
		}
		seen[key] = true
		options = append(options, ModelOption{
			Ref: ref, Label: p.Name + " · " + model, ProviderName: p.Name,
			ReadOnly: p.ReadOnly, stamp: p.revision(),
		})
	}
	if p, ok := defaultProviderEntry(); ok {
		for _, model := range p.Models {
			add(p, model)
		}
	}
	for _, p := range providers {
		for _, model := range p.Models {
			add(p, model)
		}
	}
	settings, ok, err := readRolesFile(store)
	if err != nil {
		return nil, err
	}
	if ok {
		for _, conf := range settings.Roles {
			if conf.Model == "" {
				continue
			}
			p, err := currentProvider(conf.Provider)
			if err != nil {
				continue
			}
			add(p, conf.Model)
		}
		for _, conf := range settings.CustomRoles {
			if conf.Model == "" {
				continue
			}
			p, err := currentProvider(conf.Provider)
			if err != nil {
				continue
			}
			add(p, conf.Model)
		}
	}
	sort.SliceStable(options, func(i, j int) bool {
		left, right := strings.ToLower(options[i].Label), strings.ToLower(options[j].Label)
		if left == right {
			return options[i].Ref.String() < options[j].Ref.String()
		}
		return left < right
	})
	return options, nil
}
