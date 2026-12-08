package aicfg

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const (
	maxRolePromptBytes = 16 << 10
	maxPromptVersions  = 50
	maxRoleSkills      = 32
	maxRoleTools       = 32
	maxOutputTokensCap = 200000
)

// RoleConfig 是一个角色的完整设置：模型、技能、提示词版本指针与请求参数。
type RoleConfig struct {
	RoleBinding
	Skills              []string
	Tools               []string
	PromptCurrent       string
	ReasoningEffort     string
	MaxOutputTokens     int
	ContextWindowTokens int
}

// PromptVersion 是一个可回滚的角色提示词版本。
type PromptVersion struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// DefaultRolePrompt 是角色提示词的初始文本；保存后才会成为可回滚版本。
func DefaultRolePrompt(role string) string {
	switch role {
	case RoleSearch:
		return "优先核对搜索表现的变化、覆盖范围和可能的采集缺口，不把相关性当因果。"
	case RoleTechnical:
		return "优先区分已检查与未检查的技术面，指出证据不足的部分。"
	case RoleReview:
		return "保持独立复核，只依据给定摘要，不为迎合分析员而放宽标准。"
	case RoleMain:
		return "优先给出可执行的下一步，并明确区分事实、推测和未检查项。"
	default:
		return "作为自定义补充分析员，只依据给定证据，优先补充其他角色可能遗漏的角度，并明确证据不足。"
	}
}

func validCustomRoleID(id string) bool {
	rest, ok := strings.CutPrefix(id, "c_")
	return ok && len(rest) >= 26 && strings.Trim(rest, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

// CustomRole 是用户定义的补充分析员；Name 同时作为运行记录中的角色名。
type CustomRole struct {
	ID   string
	Name string
	RoleConfig
}

func customRoleFromSettings(role customRoleSettings) CustomRole {
	return CustomRole{ID: role.ID, Name: role.Name, RoleConfig: roleConfigFromSettings(role.roleSettings)}
}

func customRoleSettingsFromConfig(role CustomRole) customRoleSettings {
	return customRoleSettings{ID: role.ID, Name: strings.TrimSpace(role.Name), roleSettings: roleSettingsFromConfig(role.RoleConfig)}
}

// CustomRoles 返回全部自定义角色及其模型、技能、工具、提示词指针与参数。
func CustomRoles() ([]CustomRole, error) {
	store, _, _, _, err := readProviderFile()
	if err != nil {
		return nil, err
	}
	file, ok, err := readRolesFile(store)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	out := make([]CustomRole, 0, len(file.CustomRoles))
	for _, role := range file.CustomRoles {
		out = append(out, customRoleFromSettings(role))
	}
	return out, nil
}

func customRoleIndex(roles []customRoleSettings, id string) int {
	for i, role := range roles {
		if role.ID == id {
			return i
		}
	}
	return -1
}

// SaveCustomRole 新建或更新自定义角色；名称同时作为运行记录中的角色标签。
func SaveCustomRole(role CustomRole) (CustomRole, error) {
	name := strings.TrimSpace(role.Name)
	if name == "" || len(name) > 64 || strings.IndexFunc(name, unicode.IsControl) != -1 {
		return CustomRole{}, errors.New("自定义角色名称必须是 1 到 64 个单行字符。")
	}
	if isRoleKey(name) {
		return CustomRole{}, errors.New("自定义角色名称不能与内置角色相同。")
	}
	cfg, err := normalizeRoleConfig(role.RoleConfig)
	if err != nil {
		return CustomRole{}, err
	}
	if cfg.Provider == "" || cfg.Model == "" {
		return CustomRole{}, errors.New("自定义角色需要选择供应商和模型。")
	}
	providerWrites.Lock()
	defer providerWrites.Unlock()
	store, providers, legacy, migrated, err := readProviderFile()
	if err != nil {
		return CustomRole{}, err
	}
	file, ok, err := readRolesFile(store)
	if err != nil {
		return CustomRole{}, err
	}
	if !ok {
		file = rolesFile{Version: rolesFileVer, Roles: map[string]roleSettings{}}
	}
	if !providerExists(providers, cfg.Provider) {
		return CustomRole{}, errors.New("角色绑定的供应商不存在，请重新选择。")
	}
	id := strings.TrimSpace(role.ID)
	if id == "" {
		id = "c_" + rand.Text()
	} else if !validCustomRoleID(id) {
		return CustomRole{}, errors.New("自定义角色标识无效。")
	}
	at := customRoleIndex(file.CustomRoles, id)
	for i, existing := range file.CustomRoles {
		if i != at && strings.EqualFold(existing.Name, name) {
			return CustomRole{}, errors.New("自定义角色名称已存在。")
		}
	}
	if cfg.PromptCurrent != "" {
		if !hasPromptVersion(file.Prompts[id], cfg.PromptCurrent) {
			return CustomRole{}, errors.New("自定义角色提示词版本不存在，请重新打开后核对。")
		}
	}
	saved := customRoleSettingsFromConfig(CustomRole{ID: id, Name: name, RoleConfig: cfg})
	if at >= 0 {
		file.CustomRoles[at] = saved
	} else {
		file.CustomRoles = append(file.CustomRoles, saved)
	}
	if migrated {
		if err := store.Save(providersFileName, providerFile{Version: providerFileVer, Providers: providers, LegacyProfiles: legacy}); err != nil {
			return CustomRole{}, errors.New("保存本机模型供应商失败，请检查目录权限；未替换原配置。")
		}
	}
	if err := store.Save(rolesFileName, file); err != nil {
		return CustomRole{}, errors.New("保存本机自定义角色失败，请检查目录权限；未替换原配置。")
	}
	return customRoleFromSettings(saved), nil
}

// DeleteCustomRole 删除一个自定义角色及其提示词版本；不会影响内置角色。
func DeleteCustomRole(id string) error {
	providerWrites.Lock()
	defer providerWrites.Unlock()
	store, _, _, _, err := readProviderFile()
	if err != nil {
		return err
	}
	file, ok, err := readRolesFile(store)
	if err != nil {
		return err
	}
	at := customRoleIndex(file.CustomRoles, id)
	if !ok || at < 0 {
		return errors.New("自定义角色不存在或已删除。")
	}
	file.CustomRoles = append(file.CustomRoles[:at], file.CustomRoles[at+1:]...)
	delete(file.Prompts, id)
	if err := store.Save(rolesFileName, file); err != nil {
		return errors.New("删除本机自定义角色失败，请检查目录权限；未替换原配置。")
	}
	return nil
}

func roleConfigFromSettings(conf roleSettings) RoleConfig {
	return RoleConfig{
		RoleBinding:         conf.RoleBinding,
		Skills:              append([]string(nil), conf.Skills...),
		Tools:               append([]string(nil), conf.Tools...),
		PromptCurrent:       conf.PromptCurrent,
		ReasoningEffort:     conf.ReasoningEffort,
		MaxOutputTokens:     conf.MaxOutputTokens,
		ContextWindowTokens: conf.ContextWindowTokens,
	}
}

func roleSettingsFromConfig(cfg RoleConfig) roleSettings {
	return roleSettings{
		RoleBinding:         cfg.RoleBinding,
		Skills:              append([]string(nil), cfg.Skills...),
		Tools:               append([]string(nil), cfg.Tools...),
		PromptCurrent:       cfg.PromptCurrent,
		ReasoningEffort:     cfg.ReasoningEffort,
		MaxOutputTokens:     cfg.MaxOutputTokens,
		ContextWindowTokens: cfg.ContextWindowTokens,
	}
}

func validateRoleLists(skills, tools []string) error {
	for _, list := range [][]string{skills, tools} {
		if len(list) > maxRoleSkills {
			return errors.New("角色技能或工具数量过多。")
		}
		seen := make(map[string]bool, len(list))
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item == "" || len(item) > 128 || strings.IndexFunc(item, unicode.IsControl) != -1 {
				return errors.New("角色技能或工具名称必须是单行短文本。")
			}
			if seen[item] {
				return errors.New("角色技能或工具不能重复。")
			}
			seen[item] = true
		}
	}
	return nil
}

func normalizeRoleConfig(cfg RoleConfig) (RoleConfig, error) {
	cfg.Provider, cfg.Model = strings.TrimSpace(cfg.Provider), strings.TrimSpace(cfg.Model)
	cfg.ReasoningEffort = strings.ToLower(strings.TrimSpace(cfg.ReasoningEffort))
	switch cfg.ReasoningEffort {
	case "", "low", "medium", "high":
	default:
		return cfg, errors.New("思考强度只能是低、中、高或未设置。")
	}
	if cfg.MaxOutputTokens < 0 || cfg.MaxOutputTokens > maxOutputTokensCap {
		return cfg, fmt.Errorf("最大输出 token 须在 0 到 %d 之间。", maxOutputTokensCap)
	}
	if cfg.ContextWindowTokens < 0 || cfg.ContextWindowTokens > 2000000 {
		return cfg, errors.New("上下文窗口须在 0 到 2000000 之间。")
	}
	if strings.IndexFunc(cfg.Provider+cfg.Model, unicode.IsControl) != -1 || strings.Contains(cfg.Model, providerIDSeparator) {
		return cfg, errors.New("角色绑定包含非法字符。")
	}
	if (cfg.Provider == "") != (cfg.Model == "") {
		return cfg, errors.New("角色需要同时选择供应商和模型。")
	}
	if err := validateRoleLists(cfg.Skills, cfg.Tools); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// RoleConfigs 返回四个角色的完整设置；缺失文件时给出模型默认值。
func RoleConfigs() (map[string]RoleConfig, error) {
	store, providers, _, _, err := readProviderFile()
	if err != nil {
		return nil, err
	}
	settings, ok, err := readRolesFile(store)
	if err != nil {
		return nil, err
	}
	out := make(map[string]RoleConfig, len(RoleKeys))
	for role, binding := range defaultRoles(providers) {
		out[role] = RoleConfig{RoleBinding: binding}
	}
	if ok {
		for role, conf := range settings.Roles {
			out[role] = roleConfigFromSettings(conf)
		}
	}
	return out, nil
}

func providerExists(providers []providerEntry, id string) bool {
	if id == DefaultProfileID {
		return true
	}
	for _, p := range providers {
		if p.ID == id {
			return true
		}
	}
	return false
}

// SaveRoleConfig 保存一个角色的模型、技能、提示词指针与参数，保留提示词正文。
func SaveRoleConfig(role string, cfg RoleConfig) error {
	if !isRoleKey(role) {
		return errors.New("未知的团队角色。")
	}
	cfg, err := normalizeRoleConfig(cfg)
	if err != nil {
		return err
	}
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
		for key, conf := range existing.Roles {
			settings[key] = conf
		}
		prompts = existing.Prompts
	} else {
		for key, binding := range defaultRoles(providers) {
			settings[key] = roleSettings{RoleBinding: binding}
		}
	}
	if cfg.Provider != "" && !providerExists(providers, cfg.Provider) {
		return errors.New("角色绑定的供应商不存在，请重新选择。")
	}
	if cfg.PromptCurrent == "" {
		cfg.PromptCurrent = settings[role].PromptCurrent
	}
	if cfg.PromptCurrent != "" {
		set, ok := prompts[role]
		if !ok || !hasPromptVersion(set, cfg.PromptCurrent) {
			return errors.New("角色提示词版本不存在，请重新打开后核对。")
		}
	}
	settings[role] = roleSettingsFromConfig(cfg)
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

func hasPromptVersion(set promptSet, id string) bool {
	for _, version := range set.Versions {
		if version.ID == id {
			return true
		}
	}
	return false
}

// RoleSettingsFingerprint 标识当前角色设置（模型指针、技能、工具、参数、提示词版本）。
// 运行确认后若发生变化，调用方应拒绝沿用旧授权；供应商端点的版本由 ModelOption 单独校验。
func RoleSettingsFingerprint() (string, error) {
	store, _, _, _, err := readProviderFile()
	if err != nil {
		return "", err
	}
	file, ok, err := readRolesFile(store)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	data, err := json.Marshal(file)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum[:16]), nil
}

// RolePrompts 返回一个角色的提示词版本与当前版本 ID。
func RolePrompts(role string) ([]PromptVersion, string, error) {
	if !isRoleKey(role) && !validCustomRoleID(role) {
		return nil, "", errors.New("未知的团队角色。")
	}
	store, _, _, _, err := readProviderFile()
	if err != nil {
		return nil, "", err
	}
	file, ok, err := readRolesFile(store)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", nil
	}
	set := file.Prompts[role]
	versions := make([]PromptVersion, 0, len(set.Versions))
	for _, version := range set.Versions {
		versions = append(versions, PromptVersion{ID: version.ID, Text: version.Text, Note: version.Note, CreatedAt: version.CreatedAt})
	}
	current := file.Roles[role].PromptCurrent
	if at := customRoleIndex(file.CustomRoles, role); at >= 0 {
		current = file.CustomRoles[at].PromptCurrent
	}
	return versions, current, nil
}

func validatePromptText(text string) error {
	if len(text) > maxRolePromptBytes {
		return fmt.Errorf("角色提示词不能超过 %d 字节。", maxRolePromptBytes)
	}
	for _, r := range text {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return errors.New("角色提示词不能包含控制字符。")
		}
	}
	return nil
}

// SaveRolePrompt 追加一个新版本并设为当前；同一正文重复保存也会留下可审计的版本。
func SaveRolePrompt(role, text, note string) (PromptVersion, error) {
	if !isRoleKey(role) && !validCustomRoleID(role) {
		return PromptVersion{}, errors.New("未知的团队角色。")
	}
	if err := validatePromptText(text); err != nil {
		return PromptVersion{}, err
	}
	providerWrites.Lock()
	defer providerWrites.Unlock()
	store, providers, legacy, migrated, err := readProviderFile()
	if err != nil {
		return PromptVersion{}, err
	}
	file, ok, err := readRolesFile(store)
	if err != nil {
		return PromptVersion{}, err
	}
	if validCustomRoleID(role) && customRoleIndex(file.CustomRoles, role) < 0 {
		return PromptVersion{}, errors.New("自定义角色不存在或已删除。")
	}
	settings := make(map[string]roleSettings, len(RoleKeys))
	if ok {
		for key, conf := range file.Roles {
			settings[key] = conf
		}
	} else {
		file = rolesFile{Version: rolesFileVer}
		for key, binding := range defaultRoles(providers) {
			settings[key] = roleSettings{RoleBinding: binding}
		}
	}
	prompts := file.Prompts
	if prompts == nil {
		prompts = make(map[string]promptSet)
	}
	set := prompts[role]
	next := 1
	for _, existing := range set.Versions {
		var n int
		if _, err := fmt.Sscanf(existing.ID, "v%d", &n); err == nil && n >= next {
			next = n + 1
		}
	}
	id := fmt.Sprintf("v%d", next)
	version := PromptVersion{ID: id, Text: text, Note: strings.TrimSpace(note), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	set.Versions = append(set.Versions, promptVersion{ID: version.ID, Text: version.Text, Note: version.Note, CreatedAt: version.CreatedAt})
	if len(set.Versions) > maxPromptVersions {
		set.Versions = set.Versions[len(set.Versions)-maxPromptVersions:]
	}
	prompts[role] = set
	if at := customRoleIndex(file.CustomRoles, role); at >= 0 {
		file.CustomRoles[at].PromptCurrent = id
	} else {
		conf := settings[role]
		conf.PromptCurrent = id
		settings[role] = conf
	}
	if migrated {
		if err := store.Save(providersFileName, providerFile{Version: providerFileVer, Providers: providers, LegacyProfiles: legacy}); err != nil {
			return PromptVersion{}, errors.New("保存本机模型供应商失败，请检查目录权限；未替换原配置。")
		}
	}
	file.Roles, file.Prompts = settings, prompts
	if err := store.Save(rolesFileName, file); err != nil {
		return PromptVersion{}, errors.New("保存本机角色提示词失败，请检查目录权限；未替换原配置。")
	}
	return version, nil
}

// RestoreRolePrompt 把当前版本指针切回已有版本；正文本身不复制、不改写。
func RestoreRolePrompt(role, versionID string) error {
	if !isRoleKey(role) && !validCustomRoleID(role) {
		return errors.New("未知的团队角色。")
	}
	providerWrites.Lock()
	defer providerWrites.Unlock()
	store, _, _, _, err := readProviderFile()
	if err != nil {
		return err
	}
	file, ok, err := readRolesFile(store)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("角色提示词版本不存在。")
	}
	if validCustomRoleID(role) && customRoleIndex(file.CustomRoles, role) < 0 {
		return errors.New("自定义角色不存在或已删除。")
	}
	if !hasPromptVersion(file.Prompts[role], versionID) {
		return errors.New("角色提示词版本不存在。")
	}
	if at := customRoleIndex(file.CustomRoles, role); at >= 0 {
		file.CustomRoles[at].PromptCurrent = versionID
	} else {
		conf := file.Roles[role]
		conf.PromptCurrent = versionID
		file.Roles[role] = conf
	}
	if err := store.Save(rolesFileName, file); err != nil {
		return errors.New("保存本机角色提示词失败，请检查目录权限；未替换原配置。")
	}
	return nil
}
