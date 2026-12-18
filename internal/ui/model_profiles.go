package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/seoteam"
)

const (
	providerEditAction     = "settings-provider-edit"
	providerDeleteAction   = "settings-provider-delete"
	roleEditAction         = "settings-role-edit"
	customRoleDeleteAction = "settings-custom-role-delete"
)

var roleEffortLabels = []string{"未设置", "低", "中", "高"}
var roleEffortValues = []string{"", "low", "medium", "high"}

var modelRoleLabels = map[string]string{
	aicfg.RoleMain:      "主分析员（对话与单模型）",
	aicfg.RoleSearch:    "搜索表现分析员",
	aicfg.RoleTechnical: "技术证据分析员",
	aicfg.RoleReview:    "独立复核员",
}

// profileForms 保存供应商、角色绑定与当前草稿；不绑定站点、数据库或运行结果。
type profileForms struct {
	providerList                      []aicfg.ChatProvider
	providersLoaded                   bool
	providerReadError, providerNotice string
	providerID                        string
	providerInitial, providerDraft    aicfg.ProviderEditor
	providerManualModel               string
	providerModelFilter               string
	providerCheck                     settingsCheck
	providerModels                    providerModels
	roles                             map[string]aicfg.RoleBinding
	roleConfigs                       map[string]aicfg.RoleConfig
	customRoles                       []aicfg.CustomRole
	customDeleteID, customDeleteName  string
	rolesLoaded                       bool
	roleReadError, roleNotice         string
	roleID                            string
	roleCustom                        bool
	roleName, roleNameInitial         string
	roleInitial, roleDraft            aicfg.RoleConfig
	rolePromptVersions                []aicfg.PromptVersion
	rolePromptCurrent                 string
	rolePromptView                    string
	rolePromptDefault                 string
	rolePromptText                    string
	rolePromptInitialText             string
	roleMaxTokens                     string
	roleMaxTokensInitial              string
	roleContextWindow                 string
	roleContextWindowInitial          string
	rolePromptPreview                 bool
	roleDiffOpen                      bool
	roleEditNotice                    string
	roleSkillOptions                  []skillEntry
	roleSkillSelected                 map[string]bool
	roleToolSelected                  map[string]bool
	roleTab                           int
	toolApprovals                     toolApprovalBroker
}

// providerModels 只保存最近一次“获取可用模型”的候选列表；用户勾选后才进入草稿并写盘。
type providerModels struct {
	pending    chan providerModelsResult
	probe      string
	candidates []string
	err        string
}

type providerModelsResult struct {
	probe string
	list  []string
	err   string
}

func providerProbe(d aicfg.ProviderEditor) string {
	return string(d.Backend) + "\n" + strings.TrimRight(strings.TrimSpace(d.BaseURL), "/")
}

func (m *providerModels) poll(probe string, draft *aicfg.ProviderEditor) bool {
	if m.pending == nil {
		return false
	}
	select {
	case result := <-m.pending:
		m.pending = nil
		if result.probe != probe {
			return false
		}
		if result.err != "" {
			m.err = result.err
		} else {
			m.err = ""
			m.candidates = mergeModels(m.candidates, result.list)
		}
	default:
	}
	return m.pending != nil
}

func (m *providerModels) start(c *ui.Context, probe string, draft aicfg.ProviderEditor) {
	if m.pending != nil {
		return
	}
	done := make(chan providerModelsResult, 1)
	m.pending, m.err = done, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		list, err := draft.FetchModels(ctx)
		result := providerModelsResult{probe: probe, list: list}
		if err != nil {
			result = providerModelsResult{probe: probe, err: "获取可用模型失败，请核对服务地址与凭据。"}
		}
		done <- result
		c.Invalidate()
	}()
}

func mergeModels(existing, fetched []string) []string {
	seen := make(map[string]bool, len(existing)+len(fetched))
	out := make([]string, 0, len(existing)+len(fetched))
	for _, list := range [][]string{existing, fetched} {
		for _, model := range list {
			if model == "" || seen[model] {
				continue
			}
			seen[model] = true
			out = append(out, model)
		}
	}
	return out
}

func (s *Shell) loadProviders() {
	list, err := aicfg.Providers()
	s.providerList, s.providersLoaded, s.providerReadError = list, true, ""
	if err != nil {
		s.providerReadError = err.Error()
	}
	s.loadModelRoles()
}

func (s *Shell) loadModelRoles() {
	roles, err := aicfg.Roles()
	if err != nil {
		s.rolesLoaded, s.roleReadError = false, err.Error()
		return
	}
	configs, err := aicfg.RoleConfigs()
	if err != nil {
		s.rolesLoaded, s.roleReadError = false, err.Error()
		return
	}
	customRoles, err := aicfg.CustomRoles()
	if err != nil {
		s.rolesLoaded, s.roleReadError = false, err.Error()
		return
	}
	s.rolesLoaded, s.roleReadError, s.roles, s.roleConfigs, s.customRoles = true, "", roles, configs, customRoles
}

func (s *Shell) beginProvider(id, action string) {
	draft := aicfg.ProviderEditor{Backend: ai.BackendOpenAI}
	if id != "" {
		var err error
		draft, err = aicfg.EditProvider(id)
		if err != nil {
			s.providerNotice = err.Error()
			s.loadProviders()
			return
		}
	}
	s.providerID, s.providerInitial, s.providerDraft, s.providerNotice = id, draft, draft, ""
	s.providerModels = providerModels{}
	s.openAction(action)
}

func providerByID(list []aicfg.ChatProvider, id string) (aicfg.ChatProvider, bool) {
	for _, provider := range list {
		if provider.ID == id {
			return provider, true
		}
	}
	return aicfg.ChatProvider{}, false
}

func modelRoleLabel(binding aicfg.RoleBinding, providers []aicfg.ChatProvider) string {
	if binding.Provider == "" || binding.Model == "" {
		return "未选择模型"
	}
	if provider, ok := providerByID(providers, binding.Provider); ok {
		return provider.Name + " · " + binding.Model
	}
	return "供应商已移除 · " + binding.Model
}

func (s *Shell) rolesProblem() string {
	for _, role := range aicfg.RoleKeys {
		binding := s.roles[role]
		if binding.Provider == "" || binding.Model == "" {
			return "请为「" + modelRoleLabels[role] + "」选择供应商和模型。"
		}
		if binding.Provider != aicfg.DefaultProfileID {
			if _, ok := providerByID(s.providerList, binding.Provider); !ok {
				return "「" + modelRoleLabels[role] + "」绑定的供应商已移除，请重新选择。"
			}
		}
	}
	return ""
}

// renderProviderSection 是设置页“模型供应商”标签页的核心区块。
func renderProviderSection(c *ui.Context, s *Shell, t *ui.Theme) {
	if !s.providersLoaded {
		s.loadProviders()
	}
	busy := s.providerCheck.busy()
	uiCard(c, t, func() {
		sectionHeading(c, t, "模型供应商", "一个供应商下可配置多个模型，支持 OpenAI 兼容 / Anthropic 兼容 / Ollama")
		if s.providerReadError != "" {
			settingsNote(c, s.providerReadError, t.Warning)
			if ui.Button(c, "重试读取模型供应商").Clicked() {
				s.loadProviders()
			}
			return
		}
		for _, p := range s.providerList {
			row := c.Key(p.ID)
			ui.Row(row).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				label := p.Name + " · " + string(p.Backend)
				if p.ReadOnly {
					label += " · 只读"
				} else {
					label += fmt.Sprintf(" · %d 个模型", len(p.Models))
				}
				ui.Text(row, label).FontSize(13)
				if !p.ReadOnly {
					if ui.Button(row, "编辑 "+p.Name).Clicked() {
						s.beginProvider(p.ID, providerEditAction)
					}
					if ui.Button(row, "删除 "+p.Name).Clicked() {
						s.beginProvider(p.ID, providerDeleteAction)
					}
				}
			})
		}
		ui.Row(c).Wrap().Gap(8).Children(func() {
			if primaryButton(c, "新建模型供应商").Clicked() {
				s.beginProvider("", providerEditAction)
			}
			if ui.Button(c, "刷新模型供应商").Clicked() {
				s.loadProviders()
			}
		})
		if busy {
			settingsNote(c, "正在读取已保存供应商的模型列表…", t.TextMuted)
		} else {
			settingsNote(c, s.providerCheck.result, t.TextMuted)
		}
		settingsNote(c, s.providerNotice, t.TextMuted)
	})
	switch {
	case s.actionOpen(providerEditAction):
		s.renderProviderEdit(c, t, busy)
	case s.actionOpen(providerDeleteAction):
		s.renderAction(c, actionSpec{ID: providerDeleteAction, Title: "删除模型供应商"}, func() {
			settingsNote(c, "只删除本机供应商「"+s.providerInitial.Name+"」及其保存的模型名。绑定它的角色会显示为未绑定，不会改用其他模型。", t.Warning)
			settingsNote(c, s.providerNotice, t.TextMuted)
		}, func() {
			if ui.Button(c, "确认删除供应商").TextColor(t.Danger).Disabled(busy).Clicked() {
				if err := s.providerInitial.DeleteProvider(); err != nil {
					s.providerNotice = err.Error()
					return
				}
				s.providerCheck.result, s.providerNotice = "", "已删除本机供应商。"
				s.aiWork.chat.profilesLoaded = false
				s.closeAction()
				s.loadProviders()
			}
		})
	default:
		// 取消或离开编辑后，不把新输入的密钥留在已关闭的草稿中。
		s.providerInitial, s.providerDraft = aicfg.ProviderEditor{}, aicfg.ProviderEditor{}
		s.providerManualModel, s.providerModelFilter = "", ""
		s.providerModels.candidates = nil
	}
}

// renderSettingsRoles 是设置页独立的“团队角色”标签页（供团队深入分析使用）。
func renderSettingsRoles(c *ui.Context, s *Shell, t *ui.Theme) {
	if !s.providersLoaded {
		s.loadProviders()
	}
	renderModelRoles(c, s, t)
	switch {
	case s.actionOpen(roleEditAction):
		s.renderRoleEdit(c, t)
	case s.actionOpen(customRoleDeleteAction):
		s.renderAction(c, actionSpec{ID: customRoleDeleteAction, Title: "删除自定义角色"}, func() {
			settingsNote(c, "只删除本机自定义角色「"+s.customDeleteName+"」及其提示词版本。已保存的运行记录保留当时的角色名。", t.Warning)
			settingsNote(c, s.roleNotice, t.TextMuted)
		}, func() {
			if ui.Button(c, "确认删除自定义角色").TextColor(t.Danger).Clicked() {
				if err := aicfg.DeleteCustomRole(s.customDeleteID); err != nil {
					s.roleNotice = err.Error()
					return
				}
				s.roleNotice = "已删除自定义角色。"
				s.closeAction()
				s.loadProviders()
			}
		})
	}
}

// renderModelProfiles 保留给旧测试入口，同时绘制供应商与团队角色。
func renderModelProfiles(c *ui.Context, s *Shell, t *ui.Theme) {
	renderProviderSection(c, s, t)
	renderSettingsRoles(c, s, t)
}

func renderModelRoles(c *ui.Context, s *Shell, t *ui.Theme) {
	if !s.rolesLoaded {
		if s.roleReadError != "" {
			uiCard(c, t, func() {
				sectionHeading(c, t, "团队角色", "设置默认模型")
				settingsNote(c, s.roleReadError, t.Warning)
				if ui.Button(c, "重试读取团队角色").Clicked() {
					s.loadModelRoles()
				}
			})
		}
		return
	}
	uiCard(c, t, func() {
		sectionHeading(c, t, "团队角色", "默认模型、提示词预设与请求参数")
		settingsNote(c, "每个角色保存供应商、模型、提示词版本和请求参数；工作台运行时仍可临时覆盖模型。", t.TextMuted)
		for _, role := range aicfg.RoleKeys {
			binding := s.roles[role]
			row := c.Key("model-role-" + role)
			ui.Row(row).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Column(row).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(row, modelRoleLabels[role]).FontSize(13).FontWeight(600)
					summary := modelRoleLabel(binding, s.providerList)
					if conf, ok := s.roleConfigs[role]; ok {
						var parts []string
						if conf.PromptCurrent != "" {
							parts = append(parts, "提示词 "+conf.PromptCurrent)
						}
						if len(conf.Skills) > 0 {
							parts = append(parts, fmt.Sprintf("技能 %d", len(conf.Skills)))
						}
						if len(conf.Tools) > 0 {
							parts = append(parts, fmt.Sprintf("工具 %d", len(conf.Tools)))
						}
						if len(parts) > 0 {
							summary += " · " + strings.Join(parts, " · ")
						}
					}
					ui.Text(row, summary).FontSize(12).TextColor(t.TextMuted)
				})
				if ui.Button(row, "编辑角色 "+modelRoleLabels[role]).Clicked() {
					s.beginRole(role)
				}
			})
		}
		sectionHeading(c, t, "自定义角色", "团队模式下额外参与，使用全部已授权证据")
		if len(s.customRoles) == 0 {
			settingsNote(c, "尚未添加自定义角色。它们会自动参与团队模式，不需要在每次运行时选择。", t.TextMuted)
		}
		for _, role := range s.customRoles {
			row := c.Key("custom-role-" + role.ID)
			ui.Row(row).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				summary := role.Name + " · " + modelRoleLabel(role.RoleBinding, s.providerList)
				var parts []string
				if role.PromptCurrent != "" {
					parts = append(parts, "提示词 "+role.PromptCurrent)
				}
				if len(role.Skills) > 0 {
					parts = append(parts, fmt.Sprintf("技能 %d", len(role.Skills)))
				}
				if len(role.Tools) > 0 {
					parts = append(parts, fmt.Sprintf("工具 %d", len(role.Tools)))
				}
				if len(parts) > 0 {
					summary += " · " + strings.Join(parts, " · ")
				}
				ui.Text(row, summary).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				if ui.Button(row, "编辑角色 "+role.Name).Clicked() {
					s.beginCustomRole(role.ID)
				}
				if ui.Button(row, "删除角色 "+role.Name).Clicked() {
					s.customDeleteID, s.customDeleteName = role.ID, role.Name
					s.openAction(customRoleDeleteAction)
				}
			})
		}
		if ui.Button(c, "新建自定义角色").Clicked() {
			s.beginCustomRole("")
		}
		settingsNote(c, s.rolesProblem(), t.Warning)
		settingsNote(c, s.roleNotice, t.TextMuted)
	})
}

func promptVersionLabel(version aicfg.PromptVersion) string {
	label := version.ID
	if version.Note != "" {
		label += " · " + version.Note
	}
	return label
}

func isBuiltinRoleName(name string) bool {
	for key, label := range modelRoleLabels {
		if strings.EqualFold(name, key) || strings.EqualFold(name, label) {
			return true
		}
	}
	return false
}

func (s *Shell) roleDisplayLabel() string {
	if s.roleCustom {
		return s.roleName
	}
	return modelRoleLabels[s.roleID]
}

func (s *Shell) roleEngineKey() string {
	if s.roleCustom {
		return s.roleName
	}
	return engineRoleFor(s.roleID)
}

func engineRoleFor(role string) string {
	if role == aicfg.RoleMain {
		return "single"
	}
	return role
}

func (s *Shell) beginRole(role string) {
	configs, err := aicfg.RoleConfigs()
	if err != nil {
		s.roleNotice = err.Error()
		return
	}
	cfg, ok := configs[role]
	if !ok {
		s.roleNotice = "团队角色不存在。"
		return
	}
	versions, current, err := aicfg.RolePrompts(role)
	if err != nil {
		s.roleNotice = err.Error()
		return
	}
	s.beginRoleConfig(role, false, "", cfg, versions, current)
}

func (s *Shell) beginCustomRole(id string) {
	cfg := aicfg.RoleConfig{}
	name := ""
	versions := []aicfg.PromptVersion(nil)
	current := ""
	if id != "" {
		found := false
		for _, role := range s.customRoles {
			if role.ID == id {
				cfg, name, found = role.RoleConfig, role.Name, true
				break
			}
		}
		if !found {
			s.roleNotice = "自定义角色不存在或已删除。"
			return
		}
		var err error
		versions, current, err = aicfg.RolePrompts(id)
		if err != nil {
			s.roleNotice = err.Error()
			return
		}
	}
	s.beginRoleConfig(id, true, name, cfg, versions, current)
}

func (s *Shell) beginRoleConfig(role string, custom bool, name string, cfg aicfg.RoleConfig, versions []aicfg.PromptVersion, current string) {
	text, currentFound := "", false
	for _, version := range versions {
		if version.ID == current {
			text, currentFound = version.Text, true
			break
		}
	}
	if !currentFound {
		current = ""
	}
	def := aicfg.DefaultRolePrompt(role)
	if text == "" && !currentFound {
		text = def
	}
	s.roleID, s.roleCustom = role, custom
	s.roleName, s.roleNameInitial = name, name
	if custom && s.roleName == "" {
		s.roleName = "新自定义角色"
	}
	s.roleInitial, s.roleDraft = cfg, cfg
	s.rolePromptVersions, s.rolePromptCurrent = versions, current
	s.rolePromptView = "默认提示词"
	for _, version := range versions {
		if version.ID == current {
			s.rolePromptView = promptVersionLabel(version)
			break
		}
	}
	s.rolePromptDefault = def
	s.rolePromptText, s.rolePromptInitialText = text, text
	s.roleMaxTokens, s.roleMaxTokensInitial = "", ""
	if cfg.MaxOutputTokens > 0 {
		s.roleMaxTokens = strconv.Itoa(cfg.MaxOutputTokens)
		s.roleMaxTokensInitial = s.roleMaxTokens
	}
	s.roleContextWindow, s.roleContextWindowInitial = "", ""
	if cfg.ContextWindowTokens > 0 {
		s.roleContextWindow = strconv.Itoa(cfg.ContextWindowTokens)
		s.roleContextWindowInitial = s.roleContextWindow
	}
	s.rolePromptPreview, s.roleDiffOpen, s.roleEditNotice = false, false, ""
	s.roleSkillOptions = loadSkillCatalog()
	availableSkills := make(map[string]bool, len(s.roleSkillOptions))
	for _, skill := range s.roleSkillOptions {
		availableSkills[skill.Name] = true
	}
	s.roleSkillSelected = make(map[string]bool, len(cfg.Skills))
	var dropped []string
	for _, name := range cfg.Skills {
		if availableSkills[name] {
			s.roleSkillSelected[name] = true
		} else {
			dropped = append(dropped, name)
		}
	}
	s.roleToolSelected = make(map[string]bool, len(cfg.Tools))
	for _, name := range cfg.Tools {
		if knownRoleTool(name) {
			s.roleToolSelected[name] = true
		} else {
			dropped = append(dropped, name)
		}
	}
	s.syncRoleSkills()
	s.syncRoleTools()
	if len(dropped) > 0 {
		s.roleEditNotice = "已忽略不可用技能或工具：" + strings.Join(dropped, "、")
	}
	s.roleTab = 0
	s.openAction(roleEditAction)
}

func (s *Shell) syncRoleSkills() {
	skills := make([]string, 0, len(s.roleSkillOptions))
	for _, entry := range s.roleSkillOptions {
		if s.roleSkillSelected[entry.Name] {
			skills = append(skills, entry.Name)
		}
	}
	s.roleDraft.Skills = skills
}

func (s *Shell) syncRoleTools() {
	tools := make([]string, 0, len(roleToolNames))
	for _, name := range roleToolNames {
		if s.roleToolSelected[name] {
			tools = append(tools, name)
		}
	}
	s.roleDraft.Tools = tools
}

func roleConfigEqual(a, b aicfg.RoleConfig) bool {
	return a.Provider == b.Provider && a.Model == b.Model && a.PromptCurrent == b.PromptCurrent &&
		a.ReasoningEffort == b.ReasoningEffort && a.MaxOutputTokens == b.MaxOutputTokens &&
		a.ContextWindowTokens == b.ContextWindowTokens &&
		slices.Equal(a.Skills, b.Skills) && slices.Equal(a.Tools, b.Tools)
}

func (s *Shell) roleDirty() bool {
	return !roleConfigEqual(s.roleDraft, s.roleInitial) || s.rolePromptText != s.rolePromptInitialText ||
		s.roleMaxTokens != s.roleMaxTokensInitial || s.roleContextWindow != s.roleContextWindowInitial ||
		(s.roleCustom && s.roleName != s.roleNameInitial)
}

func (s *Shell) roleCurrentPromptText() string {
	for _, version := range s.rolePromptVersions {
		if version.ID == s.rolePromptCurrent {
			return version.Text
		}
	}
	return s.rolePromptDefault
}

func (s *Shell) roleMaxTokensValue() (int, error) {
	text := strings.TrimSpace(s.roleMaxTokens)
	if text == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 || n > 200000 {
		return 0, errors.New("最大输出 token 须在 0 到 200000 之间。")
	}
	return n, nil
}

func (s *Shell) roleContextWindowValue() (int, error) {
	text := strings.TrimSpace(s.roleContextWindow)
	if text == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 || n > 2000000 {
		return 0, errors.New("上下文窗口须在 0 到 2000000 之间。")
	}
	return n, nil
}

func (s *Shell) roleSampleVars(role string) map[string]string {
	return map[string]string{
		"site": "示例站点", "template": "关键词与页面机会", "question": "示例问题",
		"days": "28", "role": modelRoleLabels[role],
	}
}

func (s *Shell) roleEditProblem() string {
	if s.roleCustom {
		name := strings.TrimSpace(s.roleName)
		if name == "" || len(name) > 64 || strings.IndexFunc(name, unicode.IsControl) != -1 || isBuiltinRoleName(name) {
			return "自定义角色名称必须是 1 到 64 个单行字符，且不能与内置角色相同。"
		}
	}
	if s.roleDraft.Provider == "" || s.roleDraft.Model == "" {
		return "请选择供应商和模型。"
	}
	if s.roleDraft.Provider != aicfg.DefaultProfileID {
		if _, ok := providerByID(s.providerList, s.roleDraft.Provider); !ok {
			return "供应商已移除，请重新选择。"
		}
	}
	if _, err := s.roleMaxTokensValue(); err != nil {
		return err.Error()
	}
	if _, err := s.roleContextWindowValue(); err != nil {
		return err.Error()
	}
	for name := range s.roleToolSelected {
		if !knownRoleTool(name) {
			return "角色包含未知工具：" + name
		}
	}
	if s.roleToolSelected[toolUseSkill] && len(s.roleDraft.Skills) == 0 {
		return "启用 use_skill 需要至少选择一个技能。"
	}
	rendered := seoteam.RenderRolePrompt(s.rolePromptText, s.roleSampleVars(s.roleID))
	var custom []string
	if s.roleCustom {
		custom = append(custom, s.roleName)
	}
	if err := seoteam.ValidateRolePrompts(map[string]string{s.roleEngineKey(): rendered}, custom...); err != nil {
		return err.Error()
	}
	return ""
}

func (s *Shell) renderRoleEdit(c *ui.Context, t *ui.Theme) {
	if s.roleID == "" {
		s.closeAction()
		return
	}
	role := s.roleID
	label := s.roleDisplayLabel()
	title := "编辑角色：" + label
	if s.roleCustom && role == "" {
		title = "新建自定义角色"
	}
	s.renderAction(c, actionSpec{ID: roleEditAction, Title: title, Drawer: true, Dirty: s.roleDirty()}, func() {
		d := &s.roleDraft
		settingsNote(c, "角色设置只写入本机 team-roles.json（0600）。模型调用前会再次校验供应商版本。", t.TextMuted)
		ui.Tabs(c, &s.roleTab, "模型与提示词", "技能", "工具", "参数").Label("角色设置")
		if problem := s.roleEditProblem(); problem != "" {
			settingsNote(c, problem, t.Warning)
		}
		switch s.roleTab {
		case 1:
			if len(s.roleSkillOptions) == 0 {
				settingsNote(c, "没有可用技能；本机 Skills 目录为空或全部未接入。", t.TextMuted)
			} else {
				for _, skill := range s.roleSkillOptions {
					checked := s.roleSkillSelected[skill.Name]
					if ui.Checkbox(c, &checked, skill.Name+" · "+skill.Description).Changed() {
						s.roleSkillSelected[skill.Name] = checked
						s.syncRoleSkills()
					}
				}
			}
			settingsNote(c, "技能说明通过 use_skill 工具加载；内置原生技能只提供说明，不执行工作流。", t.TextMuted)
		case 2:
			for _, tool := range []struct{ name, label string }{
				{toolUseSkill, "use_skill · 加载已选技能的说明（只读）"},
				{toolListSkills, "list_skills · 列出已选技能及其说明（只读）"},
				{toolGetEvidence, "get_evidence · 读取本角色已有的证据摘要（只读）"},
				{toolListReports, "list_reports · 列出已注册的只读报告（只读）"},
				{toolRunReport, "run_report · 运行当前站点的只读报告（可能读取 GSC/GA4）"},
				{toolListMCP, "list_mcp_tools · 列出只读 MCP 工具与需审批的提交/研究工具"},
				{toolRunMCP, "run_mcp_tool · 调用只读 MCP 工具；写/付费动作会暂停等待审批"},
			} {
				checked := s.roleToolSelected[tool.name]
				if ui.Checkbox(c, &checked, tool.label).Changed() {
					s.roleToolSelected[tool.name] = checked
					s.syncRoleTools()
				}
			}
			settingsNote(c, "use_skill 需要先选技能；复核员不会通过 get_evidence 或报告工具扩大证据白名单。提交、研究与付费提供方会暂停等待人工审批。", t.Warning)
			settingsNote(c, "OpenAI 兼容与 Ollama 均会尝试工具调用；所选模型本身须支持 tools，否则该次调用会按协议失败。默认不启用。", t.Warning)
		case 3:
			formField(c, t, "请求参数", func() {
				idx := slices.Index(roleEffortValues, d.ReasoningEffort)
				if idx < 0 {
					idx = 0
				}
				if segmented(c, &idx, roleEffortLabels...).Label("思考强度").Changed() {
					d.ReasoningEffort = roleEffortValues[idx]
				}
				ui.TextInput(c, &s.roleMaxTokens).FillWidth().Label("最大输出 token").Placeholder("0 表示不设置")
				ui.TextInput(c, &s.roleContextWindow).FillWidth().Label("上下文窗口 token").Placeholder("0 表示不限制；仅作本地预算")
			})
			settingsNote(c, "思考强度仅对 OpenAI 兼容端点透传；Ollama 会忽略。上下文窗口是本地字符预算：超出时会压缩较早历史与工具结果，不调用模型生成摘要。", t.TextMuted)
		default:
			if s.roleCustom {
				settingsInput(c, t, "角色名称", &s.roleName, "例如：转化路径分析员", false)
			}
			formField(c, t, "模型", func() {
				ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					providerLabel := "未选择供应商"
					labels := []string{providerLabel}
					for _, p := range s.providerList {
						labels = append(labels, p.Name)
					}
					if provider, ok := providerByID(s.providerList, d.Provider); ok {
						providerLabel = provider.Name
					}
					if ui.Select(c, &providerLabel, labels).Label(label + "供应商").Changed() {
						d.Provider, d.Model = "", ""
						for _, p := range s.providerList {
							if p.Name == providerLabel {
								d.Provider = p.ID
								break
							}
						}
					}
					models := []string{}
					if provider, ok := providerByID(s.providerList, d.Provider); ok {
						models = append(models, provider.Models...)
					}
					if d.Model != "" && !containsString(models, d.Model) {
						models = append(models, d.Model)
					}
					modelText := d.Model
					if ui.Autocomplete(c, &modelText, models).FillWidth().MinWidth(0).
						Label(label + "模型").Placeholder("选择或手动填写模型名").Changed() {
						d.Model = strings.TrimSpace(modelText)
					}
				})
			})
			formField(c, t, "提示词预设", func() {
				labels := []string{"默认提示词"}
				selected := s.rolePromptView
				for _, version := range s.rolePromptVersions {
					versionLabel := promptVersionLabel(version)
					labels = append(labels, versionLabel)
				}
				if !slices.Contains(labels, selected) {
					selected = "默认提示词"
				}
				if ui.Select(c, &selected, labels).FillWidth().Label("提示词版本").Changed() {
					s.rolePromptView = selected
					matched := false
					for _, version := range s.rolePromptVersions {
						if promptVersionLabel(version) == selected {
							s.rolePromptText = version.Text
							matched = true
							break
						}
					}
					if !matched {
						s.rolePromptText = s.rolePromptDefault
					}
				}
				ui.TextArea(c, &s.rolePromptText).FillWidth().Height(180).FontSize(13).
					Label("角色提示词").Placeholder("写角色专属的分析要求；支持 {{site}} {{template}} {{question}} {{days}} {{role}}")
				ui.Row(c).Wrap().Gap(8).Children(func() {
					if ui.Button(c, "恢复默认提示词").Clicked() {
						s.rolePromptView = "默认提示词"
						s.rolePromptText = s.rolePromptDefault
					}
					if ui.Button(c, "预览组合结果").Clicked() {
						s.rolePromptPreview = !s.rolePromptPreview
					}
				})
				settingsNote(c, "固定 JSON 协议会追加在提示词之后；选择旧版本后保存会生成新版本。", t.TextMuted)
				if current := s.roleCurrentPromptText(); s.rolePromptText != current {
					ui.Collapsible(c, "查看与当前版本的差异", &s.roleDiffOpen, func() {
						for i, line := range promptDiff(current, s.rolePromptText) {
							if i >= 200 {
								ui.Text(c, "… 差异过长，仅显示前 200 行").FontSize(12).TextColor(t.TextMuted)
								break
							}
							color := t.TextMuted
							switch line.Kind {
							case '+':
								color = t.Success
							case '-':
								color = t.Danger
							}
							ui.Text(c, string(line.Kind)+" "+line.Text).FontSize(12).TextColor(color)
						}
					})
				}
			})
			if s.rolePromptPreview {
				rendered := seoteam.RenderRolePrompt(s.rolePromptText, s.roleSampleVars(role))
				uiCard(c, t, func() {
					ui.Text(c, "组合后的系统提示词（示例变量）").FontSize(12).FontWeight(600)
					ui.Text(c, seoteam.RoleSystemPrompt(s.roleEngineKey(), rendered)).FontSize(12).TextColor(t.TextMuted).MaxLines(30)
				})
			}
		}
		settingsNote(c, s.roleEditNotice, t.Warning)
	}, func() {
		if primaryButton(c, "保存角色").Disabled(s.roleEditProblem() != "").Clicked() {
			cfg := s.roleDraft
			maxTokens, err := s.roleMaxTokensValue()
			if err != nil {
				s.roleEditNotice = err.Error()
				return
			}
			contextTokens, err := s.roleContextWindowValue()
			if err != nil {
				s.roleEditNotice = err.Error()
				return
			}
			cfg.MaxOutputTokens = maxTokens
			cfg.ContextWindowTokens = contextTokens
			if s.roleCustom {
				name := strings.TrimSpace(s.roleName)
				if role == "" {
					saved, err := aicfg.SaveCustomRole(aicfg.CustomRole{Name: name, RoleConfig: cfg})
					if err != nil {
						s.roleEditNotice = err.Error()
						return
					}
					role, s.roleID = saved.ID, saved.ID
				}
				if s.rolePromptText != s.roleCurrentPromptText() {
					version, err := aicfg.SaveRolePrompt(role, s.rolePromptText, "")
					if err != nil {
						s.roleEditNotice = err.Error()
						return
					}
					cfg.PromptCurrent = version.ID
				}
				if _, err := aicfg.SaveCustomRole(aicfg.CustomRole{ID: role, Name: name, RoleConfig: cfg}); err != nil {
					s.roleEditNotice = err.Error()
					return
				}
				s.roleNotice = name + "设置已保存。"
			} else {
				if s.rolePromptText != s.roleCurrentPromptText() {
					version, err := aicfg.SaveRolePrompt(role, s.rolePromptText, "")
					if err != nil {
						s.roleEditNotice = err.Error()
						return
					}
					cfg.PromptCurrent = version.ID
				}
				if err := aicfg.SaveRoleConfig(role, cfg); err != nil {
					s.roleEditNotice = err.Error()
					return
				}
				s.roleNotice = label + "设置已保存。"
			}
			s.closeAction()
			s.loadProviders()
		}
	})
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func providerDraftEqual(a, b aicfg.ProviderEditor) bool {
	return a.Name == b.Name && a.BaseURL == b.BaseURL && a.Backend == b.Backend && a.NewKey == b.NewKey && slices.Equal(a.Models, b.Models)
}

func (s *Shell) renderProviderEdit(c *ui.Context, t *ui.Theme, busy bool) {
	dirty := !providerDraftEqual(s.providerDraft, s.providerInitial)
	title := "新建模型供应商"
	if s.providerID != "" {
		title = "编辑模型供应商"
	}
	s.renderAction(c, actionSpec{ID: providerEditAction, Title: title, Drawer: true, Dirty: dirty}, func() {
		d := &s.providerDraft
		probe := providerProbe(*d)
		fetching := s.providerModels.poll(probe, d)
		settingsNote(c, "保存仅写入本机 model-providers.json（0600），不会联网。获取模型列表会向当前填写的地址发送只读请求（可能需要 API Key），只读取模型名。", t.TextMuted)
		settingsInput(c, t, "供应商名称", &d.Name, "例如：DeepSeek", false)
		idx := 0
		switch d.Backend {
		case ai.BackendAnthropic:
			idx = 1
		case ai.BackendOllama:
			idx = 2
		}
		formField(c, t, "连接后端", func() {
			if segmented(c, &idx, "OpenAI 兼容", "Anthropic 兼容", "Ollama").Label("连接后端").Changed() {
				d.Backend = []ai.Backend{ai.BackendOpenAI, ai.BackendAnthropic, ai.BackendOllama}[idx]
			}
		})
		hint := "留空使用 " + ai.DefaultOpenAIBaseURL
		switch d.Backend {
		case ai.BackendAnthropic:
			hint = "例如 https://api.deepseek.com/anthropic（留空用 " + ai.DefaultAnthropicBaseURL + "）"
		case ai.BackendOllama:
			hint = "留空使用 " + ai.DefaultOllamaBaseURL
		}
		settingsInput(c, t, "服务基址", &d.BaseURL, hint, false)
		if d.Backend != ai.BackendOllama || d.NewKey != "" {
			hint := "输入新密钥，仅保存在本机"
			if s.providerID != "" {
				hint = "同一地址留空沿用原密钥；换地址须重新输入"
			}
			settingsInput(c, t, "连接 API Key", &d.NewKey, hint, true)
		}
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "获取可用模型").Disabled(fetching).Clicked() {
				s.providerModels.start(c, probe, *d)
			}
			if fetching {
				ui.Text(c, "正在读取模型列表…").FontSize(12).TextColor(t.TextMuted)
			}
		})
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &s.providerManualModel).FillWidth().Label("手动添加模型").Placeholder("例如 deepseek-flash 或 deepseek-v4-pro")
			if ui.Button(c, "添加模型").Clicked() {
				name := strings.TrimSpace(s.providerManualModel)
				if name != "" {
					if !slices.Contains(d.Models, name) {
						d.Models = append(d.Models, name)
					}
					s.providerModels.candidates = mergeModels(s.providerModels.candidates, []string{name})
					s.providerManualModel = ""
				}
			}
		})
		settingsNote(c, s.providerModels.err, t.Warning)
		candidates := mergeModels(d.Models, s.providerModels.candidates)
		if len(candidates) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("勾选要启用的模型（已选 %d / %d）", len(d.Models), len(candidates))).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				if ui.Button(c, "全选").Padding(3, 8).Radius(6).Clicked() {
					d.Models = append([]string(nil), candidates...)
				}
				if ui.Button(c, "清空").Padding(3, 8).Radius(6).Clicked() {
					d.Models = nil
				}
			})
			if len(candidates) > 8 {
				ui.TextInput(c, &s.providerModelFilter).FillWidth().Label("筛选模型").Placeholder("输入关键词筛选模型…")
			}
			filter := strings.ToLower(strings.TrimSpace(s.providerModelFilter))
			selectedSet := make(map[string]bool, len(d.Models))
			for _, m := range d.Models {
				selectedSet[m] = true
			}
			ui.Scroll(c).FillWidth().Height(220).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, m := range candidates {
						if filter != "" && !strings.Contains(strings.ToLower(m), filter) {
							continue
						}
						checked := selectedSet[m]
						if ui.Checkbox(c, &checked, m).Changed() {
							if checked {
								if !slices.Contains(d.Models, m) {
									d.Models = append(d.Models, m)
								}
							} else {
								d.Models = slices.DeleteFunc(d.Models, func(v string) bool { return v == m })
							}
						}
					}
				})
			})
		} else {
			settingsNote(c, "尚未添加模型。可点击「获取可用模型」后勾选，或上方手动添加。", t.TextMuted)
		}
		if err := d.Validate(); err != nil {
			settingsNote(c, err.Error(), t.Warning)
		}
		settingsNote(c, s.providerNotice, t.Warning)
		if !busy {
			settingsNote(c, s.providerCheck.result, t.TextMuted)
		}
	}, func() {
		if primaryButton(c, "保存模型供应商").Disabled(busy || s.providerDraft.Validate() != nil).Clicked() {
			if _, err := s.providerDraft.SaveProvider(); err != nil {
				s.providerNotice = err.Error()
				return
			}
			s.providerCheck.result, s.providerNotice = "", "模型供应商已保存，未发起网络请求。"
			s.closeAction()
			s.loadProviders()
		}
		if s.providerID != "" && ui.Button(c, "检测已保存供应商").Disabled(busy || !providerDraftEqual(s.providerDraft, s.providerInitial)).Clicked() {
			id := s.providerID
			label := s.providerInitial.Name
			s.providerCheck.start(c, 30*time.Second, func(ctx context.Context) string {
				models, err := aicfg.ProviderModels(ctx, id)
				if err != nil {
					return label + "：读取模型列表失败，请核对地址与凭据。"
				}
				return fmt.Sprintf("%s：读取到 %d 个模型。", label, len(models))
			})
		}
	})
}

func modelPreview(models []string) string {
	const limit = 8
	if len(models) <= limit {
		return strings.Join(models, "、")
	}
	return strings.Join(models[:limit], "、") + fmt.Sprintf(" 等 %d 个", len(models))
}
