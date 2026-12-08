package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/seoteam"
)

const (
	providerEditAction   = "settings-provider-edit"
	providerDeleteAction = "settings-provider-delete"
	roleEditAction       = "settings-role-edit"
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
	providerCheck                     settingsCheck
	providerModels                    providerModels
	roles                             map[string]aicfg.RoleBinding
	roleConfigs                       map[string]aicfg.RoleConfig
	rolesLoaded                       bool
	roleReadError, roleNotice         string
	roleID                            string
	roleInitial, roleDraft            aicfg.RoleConfig
	rolePromptVersions                []aicfg.PromptVersion
	rolePromptCurrent                 string
	rolePromptView                    string
	rolePromptDefault                 string
	rolePromptText                    string
	rolePromptInitialText             string
	roleMaxTokens                     string
	roleMaxTokensInitial              string
	rolePromptPreview                 bool
	roleEditNotice                    string
	roleSkillOptions                  []skillEntry
	roleSkillSelected                 map[string]bool
	roleToolSelected                  map[string]bool
	roleTab                           int
}

// providerModels 只保存最近一次“获取可用模型”的结果；成功时合并进草稿，保存时才写盘。
type providerModels struct {
	pending chan providerModelsResult
	probe   string
	err     string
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
			draft.Models = mergeModels(draft.Models, result.list)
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
	s.rolesLoaded, s.roleReadError, s.roles, s.roleConfigs = true, "", roles, configs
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

// renderModelProfiles 是 AI 设置的本机管理入口。列举、展开、保存均不探测服务。
func renderModelProfiles(c *ui.Context, s *Shell, t *ui.Theme) {
	if !s.providersLoaded {
		s.loadProviders()
	}
	busy := s.providerCheck.busy()
	uiCard(c, t, func() {
		sectionHeading(c, t, "模型供应商", "一个供应商可保存多个模型")
		if s.providerReadError != "" {
			settingsNote(c, s.providerReadError, t.Warning)
			if ui.Button(c, "重试读取模型供应商").Clicked() {
				s.loadProviders()
			}
			return
		}
		settingsNote(c, "供应商保存地址与密钥；角色只选择供应商和模型。旧连接会在首次保存时自动转为单模型供应商，原文件不删除。", t.TextMuted)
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
			if ui.Button(c, "新建模型供应商").Clicked() {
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
	renderModelRoles(c, s, t)
	switch {
	case s.actionOpen(providerEditAction):
		s.renderProviderEdit(c, t, busy)
	case s.actionOpen(roleEditAction):
		s.renderRoleEdit(c, t)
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
				s.closeAction()
				s.loadProviders()
			}
		})
	default:
		// 取消或离开编辑后，不把新输入的密钥留在已关闭的草稿中。
		s.providerInitial, s.providerDraft = aicfg.ProviderEditor{}, aicfg.ProviderEditor{}
	}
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
	s.roleID = role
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
	s.rolePromptPreview, s.roleEditNotice = false, ""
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
		slices.Equal(a.Skills, b.Skills) && slices.Equal(a.Tools, b.Tools)
}

func (s *Shell) roleDirty() bool {
	return !roleConfigEqual(s.roleDraft, s.roleInitial) || s.rolePromptText != s.rolePromptInitialText || s.roleMaxTokens != s.roleMaxTokensInitial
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

func (s *Shell) roleSampleVars(role string) map[string]string {
	return map[string]string{
		"site": "示例站点", "template": "关键词与页面机会", "question": "示例问题",
		"days": "28", "role": modelRoleLabels[role],
	}
}

func (s *Shell) roleEditProblem() string {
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
	for name := range s.roleToolSelected {
		switch name {
		case toolUseSkill, toolListSkills, toolGetEvidence:
		default:
			return "角色包含未知工具：" + name
		}
	}
	if s.roleToolSelected[toolUseSkill] && len(s.roleDraft.Skills) == 0 {
		return "启用 use_skill 需要至少选择一个技能。"
	}
	rendered := seoteam.RenderRolePrompt(s.rolePromptText, s.roleSampleVars(s.roleID))
	if err := seoteam.ValidateRolePrompts(map[string]string{engineRoleFor(s.roleID): rendered}); err != nil {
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
	label := modelRoleLabels[role]
	s.renderAction(c, actionSpec{ID: roleEditAction, Title: "编辑角色：" + label, Drawer: true, Dirty: s.roleDirty()}, func() {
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
			} {
				checked := s.roleToolSelected[tool.name]
				if ui.Checkbox(c, &checked, tool.label).Changed() {
					s.roleToolSelected[tool.name] = checked
					s.syncRoleTools()
				}
			}
			settingsNote(c, "use_skill 需要先选技能；复核员不会通过 get_evidence 扩大证据白名单。工具只读，仅用于工作台分析；对话暂不执行工具。", t.Warning)
			settingsNote(c, "仅 OpenAI 兼容端点执行工具；Ollama 会退回纯文本。默认不启用。", t.Warning)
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
			})
			settingsNote(c, "思考强度仅对 OpenAI 兼容端点透传；Ollama 会忽略。上下文窗口目前只作说明，不做自动压缩。", t.TextMuted)
		default:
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
			})
			if s.rolePromptPreview {
				rendered := seoteam.RenderRolePrompt(s.rolePromptText, s.roleSampleVars(role))
				uiCard(c, t, func() {
					ui.Text(c, "组合后的系统提示词（示例变量）").FontSize(12).FontWeight(600)
					ui.Text(c, seoteam.RoleSystemPrompt(engineRoleFor(role), rendered)).FontSize(12).TextColor(t.TextMuted).MaxLines(30)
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
			cfg.MaxOutputTokens = maxTokens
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
		if d.Backend == ai.BackendOllama {
			idx = 1
		}
		formField(c, t, "连接后端", func() {
			if segmented(c, &idx, "OpenAI 兼容", "Ollama").Label("连接后端").Changed() {
				d.Backend = []ai.Backend{ai.BackendOpenAI, ai.BackendOllama}[idx]
			}
		})
		hint := "留空使用 " + ai.DefaultOpenAIBaseURL
		if d.Backend == ai.BackendOllama {
			hint = "留空使用 " + ai.DefaultOllamaBaseURL
		}
		settingsInput(c, t, "服务基址", &d.BaseURL, hint, false)
		if d.Backend == ai.BackendOpenAI || d.NewKey != "" {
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
		settingsNote(c, s.providerModels.err, t.Warning)
		if len(d.Models) > 0 {
			settingsNote(c, fmt.Sprintf("草稿中共 %d 个模型：%s", len(d.Models), modelPreview(d.Models)), t.TextMuted)
		} else {
			settingsNote(c, "尚未保存模型。可先获取列表，角色也可以手动填写模型名。", t.TextMuted)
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
