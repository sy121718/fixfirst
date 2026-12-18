package ui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/aichat"
	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/seoteam"
)

const aiChatRefsAction = "ai-chat-refs"

type aiChatRef struct {
	Kind, Target, Label string
}

type aiChatEvidence struct {
	ID, Kind, Summary, Label string
}

type aiChatState struct {
	profiles       []teamProfileOption
	profilesLoaded bool
	profilesErr    string
	profile        string

	sessions          []aichat.Session
	sessionID         string
	messages          []aichat.Message
	draft             string
	refs              []aiChatRef
	refsSet           bool
	pickerRefs        []aiChatRef
	pickerSite        bool
	pickerPage        string
	pickerQuery       string
	pickerErr         string
	attachPath        string
	attachErr         string
	attachments       []aiChatAttachment
	notice            string
	sending           bool
	sendingAt         time.Time
	token             int
	loadedSessions    string
	loadedMessages    string
	autoScroll        bool
	sessionsCollapsed bool
	permissionMode    string // "turbo" (默认全权) | "auto" | "default" | "review"
	contextTokens     int    // 0 默认 | 64000 | 128000 | 200000 | 500000 | 1000000
	reasoningEffort   string // "" 自动 | "low" | "medium" | "high"
	scroll            ui.ScrollState
}

type aiChatResult struct {
	Scope     aichat.Scope
	SessionID string
	Token     int
	Message   aichat.Message
	Err       string
	Warnings  []string
}

func (s *Shell) pushChatResult(result aiChatResult) {
	s.aiWork.chatMu.Lock()
	defer s.aiWork.chatMu.Unlock()
	if len(s.aiWork.chatResults) >= 32 {
		s.aiWork.chatResults = s.aiWork.chatResults[1:]
	}
	s.aiWork.chatResults = append(s.aiWork.chatResults, result)
}

func (s *Shell) drainChatResults(site Site) {
	s.aiWork.chatMu.Lock()
	results := s.aiWork.chatResults
	s.aiWork.chatResults = nil
	s.aiWork.chatMu.Unlock()
	scope := aiChatScope(site)
	for _, result := range results {
		if result.Scope != scope {
			continue
		}
		if result.SessionID != s.aiWork.chat.sessionID {
			// 原会话已收到新消息；列表刷新即可，不能写入新会话。
			s.aiWork.chat.loadedSessions = ""
			continue
		}
		if result.Token != s.aiWork.chat.token {
			continue
		}
		s.aiWork.chat.sending = false
		notice := ""
		if result.Err != "" {
			notice = result.Err
		} else if len(result.Warnings) > 0 {
			notice = "部分引用没有可用证据：" + strings.Join(result.Warnings, "；")
		}
		s.aiWork.chat.notice = notice
		s.aiWork.chat.loadedSessions = ""
		if result.Message.ID != "" {
			s.aiWork.chat.messages = append(s.aiWork.chat.messages, result.Message)
			s.aiWork.chat.loadedMessages = result.SessionID
			s.aiWork.chat.autoScroll = true
		}
	}
}

func aiChatScope(site Site) aichat.Scope {
	return aichat.Scope{WorkspaceID: site.WorkspaceID, SiteKey: site.Key}
}

func defaultAIChatRefs() []aiChatRef {
	return []aiChatRef{{Kind: "site", Label: "本站汇总"}}
}

func (s *Shell) renderAIChat(c *ui.Context) {
	t := c.Theme()
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择一个站点", "对话按当前 GSC 属性隔离。", func() {
			if ui.Button(c, "去站点组合").Clicked() {
				s.NavTo(PanelSites)
			}
		})
		return
	}
	site := *s.currentSite
	if _, ok := s.aiSite(aiScope(site)); !ok {
		emptyState(c, t, StatusDependencyMissing, "当前站点不可用于对话",
			"请先在站点组合确认该属性的连接与权限。", nil)
		return
	}
	s.drainChatResults(site)
	s.ensureAIChat(c, site)

	if s.aiWork.chat.notice != "" {
		aiNote(c, s.aiWork.chat.notice)
	}
	if compactLayout(c) {
		s.renderAIChatSessions(c, t, site, true)
		s.renderAIChatPanel(c, t, site, true)
	} else {
		ui.Row(c).FillWidth().Grow(1).MinHeight(0).AlignItems(ui.Stretch).Gap(12).Children(func() {
			if !s.aiWork.chat.sessionsCollapsed {
				ui.Column(c).Width(248).Shrink(0).FillHeight().MinHeight(0).Children(func() {
					s.renderAIChatSessions(c, t, site, false)
				})
			}
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().MinHeight(0).Children(func() {
				s.renderAIChatPanel(c, t, site, false)
			})
		})
	}
	s.renderAIChatRefs(c, t, site)
	s.renderAIChatAttachDrawer(c, t)
}

func (s *Shell) ensureAIChat(c *ui.Context, site Site) {
	chat := &s.aiWork.chat
	if !chat.profilesLoaded {
		opts, err := s.teamProfileOptions()
		chat.profilesLoaded = true
		chat.profiles, chat.profilesErr = opts, ""
		if err != nil {
			chat.profilesErr = err.Error()
		}
	}
	if (chat.profile == "" || !chatProfileExists(chat.profiles, chat.profile)) && len(chat.profiles) > 0 {
		chat.profile = defaultChatProfile(chat.profiles)
	}
	store, err := s.chatRecords()
	if err != nil {
		chat.notice = "本机对话库未接入：" + err.Error()
		return
	}
	scope := aiChatScope(site)
	key := fmt.Sprintf("%d|%s", scope.WorkspaceID, scope.SiteKey)
	if chat.loadedSessions != key {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		sessions, err := store.Sessions(ctx, scope, 100)
		cancel()
		if err != nil {
			chat.notice = "读取对话列表失败：" + err.Error()
			return
		}
		chat.sessions = sessions
		chat.loadedSessions = key
		exists := false
		for _, session := range sessions {
			if session.ID == chat.sessionID {
				exists = true
				break
			}
		}
		if !exists {
			chat.sessionID = ""
			chat.messages = nil
			chat.loadedMessages = ""
			if len(sessions) > 0 {
				chat.sessionID = sessions[0].ID
			}
		}
		if chat.sessionID != "" {
			for _, session := range sessions {
				if session.ID == chat.sessionID {
					if chat.profile == "" || !chatProfileExists(chat.profiles, chat.profile) {
						chat.profile = session.ProfileID
					}
					break
				}
			}
		}
		if !chat.refsSet {
			chat.refs = defaultAIChatRefs()
			chat.refsSet = true
		}
		if chat.sessionID != "" && chat.profile != "" && !chatProfileExists(chat.profiles, chat.profile) {
			if canonical, migrated := resolveChatProfile(chat.profiles, chat.profile); canonical != "" {
				chat.profile = canonical
				if migrated {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					_ = store.UpdateProfile(ctx, scope, chat.sessionID, chat.profile)
					cancel()
				}
			} else if len(chat.profiles) > 0 {
				chat.profile = defaultChatProfile(chat.profiles)
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = store.UpdateProfile(ctx, scope, chat.sessionID, chat.profile)
				cancel()
				chat.notice = "原模型配置已移除，已改用：" + chatProfileLabel(chat.profiles, chat.profile)
			} else {
				chat.profile = ""
			}
		}
	}
	if chat.sessionID == "" {
		return
	}
	if chat.loadedMessages != chat.sessionID {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		messages, err := store.Messages(ctx, scope, chat.sessionID)
		cancel()
		if err != nil {
			chat.notice = "读取对话消息失败：" + err.Error()
			return
		}
		chat.messages = messages
		chat.loadedMessages = chat.sessionID
		chat.autoScroll = true
	}
}

// defaultChatProfile 优先使用设置页的“主分析员”绑定，其次是第一个可用模型。
func defaultChatProfile(profiles []teamProfileOption) string {
	if roles, err := aicfg.Roles(); err == nil {
		binding := roles[aicfg.RoleMain]
		ref := aicfg.ModelRef{Provider: binding.Provider, Model: binding.Model}.String()
		if chatProfileExists(profiles, ref) {
			return ref
		}
	}
	if len(profiles) > 0 {
		return profiles[0].ID
	}
	return ""
}

// resolveChatProfile 把旧会话里的纯 profile ID 解析成新编码；migrated 表示应当回写。
func resolveChatProfile(profiles []teamProfileOption, raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	if chatProfileExists(profiles, raw) {
		return raw, false
	}
	ref, err := aicfg.ResolveModel(raw)
	if err != nil {
		return "", false
	}
	canonical := ref.String()
	if chatProfileExists(profiles, canonical) {
		return canonical, true
	}
	return "", false
}

func chatProfileExists(profiles []teamProfileOption, id string) bool {
	for _, profile := range profiles {
		if profile.ID == id {
			return true
		}
	}
	return false
}

func chatProfileLabel(profiles []teamProfileOption, id string) string {
	for _, profile := range profiles {
		if profile.ID == id {
			return profile.Label
		}
	}
	if id == "" {
		return "未选择模型"
	}
	return "模型配置已移除"
}

func (s *Shell) renderAIChatSessions(c *ui.Context, t *ui.Theme, site Site, compact bool) {
	chat := &s.aiWork.chat
	card := ui.Column(c).FillWidth().Gap(8).Padding(12).Radius(12).Background(cardColor(t)).
		Border(1, hairlineColor(t).Alpha(0.55))
	if !compact {
		card.Grow(1).MinHeight(0)
	}
	card.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "对话").FontSize(14).FontWeight(600).Grow(1)
			if primaryButton(c, "新建对话").Disabled(len(chat.profiles) == 0).Clicked() {
				s.newAIChat(site)
			}
		})
		if chat.profilesErr != "" {
			settingsNote(c, "读取模型配置失败："+chat.profilesErr, t.Warning)
		}
		if len(chat.profiles) == 0 {
			settingsNote(c, "尚未配置模型。请先在设置 → 模型供应商添加供应商与模型。", t.Warning)
			if ui.Button(c, "去设置").Clicked() {
				s.settingsTab = "ai"
				s.NavTo(PanelSettings)
			}
		}
		if compact && len(chat.sessions) > 0 {
			labels := make([]string, 0, len(chat.sessions))
			current := ""
			for _, session := range chat.sessions {
				labels = append(labels, session.Title)
				if session.ID == chat.sessionID {
					current = session.Title
				}
			}
			if ui.Select(c, &current, labels).Label("选择对话").Changed() {
				for _, session := range chat.sessions {
					if session.Title == current {
						s.selectAIChatSession(site, session)
						break
					}
				}
			}
			return
		}
		if len(chat.sessions) == 0 {
			aiNote(c, "还没有对话。点「新建」或直接输入第一句话。")
			return
		}
		list := func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for _, session := range chat.sessions {
					session := session
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						var clicked bool
						if session.ID == chat.sessionID {
							clicked = primaryButton(c, session.Title).Label("打开对话 " + session.Title).Clicked()
						} else {
							clicked = ui.Button(c, session.Title).Label("打开对话 " + session.Title).Clicked()
						}
						if clicked {
							s.selectAIChatSession(site, session)
						}
						ui.Text(c, aichatTime(session.UpdatedAt)).FontSize(10).TextColor(t.TextMuted)
					})
				}
			})
		}
		if compact {
			list()
		} else {
			ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(list)
		}
	})
}

func (s *Shell) newAIChat(site Site) {
	chat := &s.aiWork.chat
	if len(chat.profiles) == 0 {
		chat.notice = "请先配置模型"
		return
	}
	store, err := s.chatRecords()
	if err != nil {
		chat.notice = err.Error()
		return
	}
	profile := chat.profile
	if profile == "" {
		profile = defaultChatProfile(chat.profiles)
	}
	if profile == "" {
		chat.notice = "请先在设置中为角色选择模型"
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	session, err := store.CreateSession(ctx, aiChatScope(site), profile)
	cancel()
	if err != nil {
		chat.notice = err.Error()
		return
	}
	chat.sessions = append([]aichat.Session{session}, chat.sessions...)
	chat.sessionID = session.ID
	chat.profile = session.ProfileID
	chat.messages = nil
	chat.loadedMessages = session.ID
	chat.refs = defaultAIChatRefs()
	chat.refsSet = true
	chat.draft = ""
	chat.notice = ""
	chat.sending = false
}

func (s *Shell) selectAIChatSession(site Site, session aichat.Session) {
	chat := &s.aiWork.chat
	chat.sessionID = session.ID
	chat.messages = nil
	chat.loadedMessages = ""
	chat.refs = defaultAIChatRefs()
	chat.refsSet = true
	chat.notice = ""
	chat.sending = false
	chat.pickerPage, chat.pickerQuery, chat.pickerErr = "", "", ""
	if canonical, migrated := resolveChatProfile(chat.profiles, session.ProfileID); canonical != "" {
		chat.profile = canonical
		if migrated {
			if store, err := s.chatRecords(); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = store.UpdateProfile(ctx, aiChatScope(site), session.ID, canonical)
				cancel()
			}
		}
	} else {
		chat.profile = ""
	}
}

func (s *Shell) changeAIChatProfile(site Site, label string) {
	chat := &s.aiWork.chat
	for _, profile := range chat.profiles {
		if profile.Label != label {
			continue
		}
		chat.profile = profile.ID
		if chat.sessionID == "" {
			return
		}
		store, err := s.chatRecords()
		if err != nil {
			chat.notice = err.Error()
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = store.UpdateProfile(ctx, aiChatScope(site), chat.sessionID, profile.ID)
		cancel()
		if err != nil {
			chat.notice = "更新对话模型失败：" + err.Error()
			return
		}
		for i := range chat.sessions {
			if chat.sessions[i].ID == chat.sessionID {
				chat.sessions[i].ProfileID = profile.ID
			}
		}
		return
	}
}

func (s *Shell) renderAIChatPanel(c *ui.Context, t *ui.Theme, site Site, compact bool) {
	chat := &s.aiWork.chat
	title := "新对话"
	for _, session := range chat.sessions {
		if session.ID == chat.sessionID {
			title = session.Title
			break
		}
	}
	card := ui.Column(c).FillWidth().Gap(10).Padding(14).Radius(12).Background(cardColor(t)).
		Border(1, hairlineColor(t).Alpha(0.55))
	if !compact {
		card.Grow(1).MinHeight(0)
	}
	card.Children(func() {
		ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			if !compact {
				toggleLabel := "收起会话"
				if chat.sessionsCollapsed {
					toggleLabel = "展开会话"
				}
				if ui.Button(c, toggleLabel).Padding(4, 10).Radius(8).Clicked() {
					chat.sessionsCollapsed = !chat.sessionsCollapsed
				}
			}
			ui.Text(c, title).FontSize(15).FontWeight(600).Grow(1).MinWidth(0)
			if chat.sessionID != "" && !chat.sending {
				if ui.Button(c, "归档").Padding(4, 10).Radius(8).TextColor(t.TextMuted).Clicked() {
					s.archiveAIChatSession(site, chat.sessionID)
				}
			}
		})
		scroll := ui.Scroll(c).FillWidth().TrackScroll(&chat.scroll)
		if compact {
			scroll.Height(260)
		} else {
			scroll.Grow(1).MinHeight(0)
		}
		scroll.Children(func() {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				if len(chat.messages) == 0 && !chat.sending {
					s.renderAIChatWelcome(c, t)
				} else {
					for _, message := range chat.messages {
						renderAIChatMessage(c, t, message)
					}
					if chat.sending {
						elapsed := int(time.Since(chat.sendingAt).Seconds())
						if elapsed < 1 {
							elapsed = 1
						}
						ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Radius(10).
							Background(t.Surface).Border(1, hairlineColor(t).Alpha(0.45)).Children(func() {
							ui.Text(c, fmt.Sprintf("深度思考与工具调用中，用时 %d 秒…", elapsed)).FontSize(13).TextColor(t.Accent)
						})
					}
				}
			})
		})
		if chat.autoScroll {
			chat.scroll.ScrollTo(0, math.MaxFloat32, ui.Animation{})
			chat.autoScroll = false
		}
		ui.Divider(c)
		if len(chat.refs) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "引用："+chatRefLabels(chat.refs)).FontSize(11).TextColor(t.TextMuted).Grow(1).MinWidth(0).MaxLines(2)
				if ui.Button(c, "清空引用").Clicked() {
					chat.refs = nil
					chat.refsSet = true
				}
			})
		}
		if len(chat.attachments) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
				for i, att := range chat.attachments {
					i := i
					chip := fmt.Sprintf("[%s] %s ×", att.Kind, att.Name)
					if ui.Button(c, chip).Padding(3, 8).Radius(8).Clicked() {
						chat.attachments = append(chat.attachments[:i], chat.attachments[i+1:]...)
					}
				}
			})
		}
		ui.TextArea(c, &chat.draft).FillWidth().Height(72).FontSize(14).
			FocusRing(false).Border(1, hairlineColor(t).Alpha(0.55)).
			Label("给 AI 分析员发消息").Placeholder("问关于这个站的问题（Enter 发送 · Shift+Enter 换行 · Ctrl+V 直接粘贴图片/表格/文件）").
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyV && k.Mods == ui.Cmd {
					items, handled, err := pasteAttachmentsFromClipboard()
					if err != nil {
						chat.notice = "粘贴附件失败：" + err.Error()
						return true
					}
					if handled {
						chat.notice = ""
						chat.attachments = append(chat.attachments, items...)
						return true
					}
					return false
				}
				if k.Key != ui.KeyEnter || k.Mods != 0 {
					return false // Shift+Enter 换行
				}
				text := strings.TrimSpace(k.Text())
				if (text == "" && len(chat.attachments) == 0) || chat.sending || chat.profile == "" {
					return false
				}
				chat.draft = text
				s.sendAIChat(c, site)
				k.SetText("")
				return true
			})
		ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
			blue := ui.Hex("#2563EB")
			if ui.Button(c, "@ 引用").Label("选择引用").Background(blue.Alpha(0.10)).TextColor(blue).Clicked() {
				s.openAIChatRefs(site)
			}
			if ui.Button(c, "+ 附件").Label("添加附件").Background(blue.Alpha(0.10)).TextColor(blue).Clicked() {
				go func() {
					path, err := pickAttachmentFileNative()
					if err != nil {
						s.openAIChatAttach()
						c.Invalidate()
						return
					}
					if path == "" {
						return
					}
					att, loadErr := loadChatAttachment(path)
					s.aiWork.chatMu.Lock()
					if loadErr != nil {
						s.aiWork.chat.notice = loadErr.Error()
					} else {
						s.aiWork.chat.notice = ""
						s.aiWork.chat.attachments = append(s.aiWork.chat.attachments, att)
					}
					s.aiWork.chatMu.Unlock()
					c.Invalidate()
				}()
			}
			if len(chat.profiles) > 0 {
				labels := make([]string, 0, len(chat.profiles))
				for _, profile := range chat.profiles {
					labels = append(labels, profile.Label)
				}
				selected := chatProfileLabel(chat.profiles, chat.profile)
				if ui.Select(c, &selected, labels).Label("对话模型").Changed() {
					s.changeAIChatProfile(site, selected)
				}
			}
			ctxOptions := []string{"上下文:默认", "64K", "128K", "200K", "500K", "1M"}
			ctxSelected := chatContextLabel(chat.contextTokens)
			if ui.Select(c, &ctxSelected, ctxOptions).Label("上下文窗口").Changed() {
				chat.contextTokens = chatContextValue(ctxSelected)
			}
			effortOptions := []string{"思考:自动", "Low", "Medium", "High"}
			effortSelected := chatEffortLabel(chat.reasoningEffort)
			if ui.Select(c, &effortSelected, effortOptions).Label("思考强度").Changed() {
				chat.reasoningEffort = chatEffortValue(effortSelected)
			}
			ui.Spacer(c)
			permOptions := []string{"全权 (Turbo)", "自动 (本地写免审)", "默认 (写操作需审)", "逐项审批"}
			permSelected := chatPermissionLabel(chat.permissionMode)
			permSel := ui.Select(c, &permSelected, permOptions).Label("对话权限")
			if chat.permissionMode == "" || chat.permissionMode == "turbo" {
				permSel.Background(t.Success.Alpha(0.12)).TextColor(t.Success)
			}
			if permSel.Changed() {
				chat.permissionMode = chatPermissionKey(permSelected)
			}
			if primaryButton(c, "发送消息").Disabled(chat.sending || (strings.TrimSpace(chat.draft) == "" && len(chat.attachments) == 0) || chat.profile == "").Clicked() {
				s.sendAIChat(c, site)
			}
		})
	})
}

func renderAIChatMessage(c *ui.Context, t *ui.Theme, message aichat.Message) {
	if message.Role == aichat.RoleUser {
		ui.Column(c).FillWidth().Gap(3).Padding(10, 12).Radius(8).Background(subtleColor(t)).Children(func() {
			ui.Text(c, "你 · "+aichatTime(message.CreatedAt)).FontSize(11).TextColor(t.TextMuted)
			ui.Text(c, message.Content).FontSize(14)
			if len(message.Refs) > 0 {
				ui.Text(c, "引用："+strings.Join(message.Refs, "；")).FontSize(10).TextColor(t.TextMuted).MaxLines(2)
			}
		})
		return
	}
	ui.Column(c).FillWidth().Gap(3).Padding(10, 12).Radius(8).
		Border(1, hairlineColor(t).Alpha(0.6)).Children(func() {
		meta := "模型：" + orUnknown(message.Model)
		if message.Error != "" {
			meta = "模型错误"
		}
		ui.Text(c, meta+" · "+aichatTime(message.CreatedAt)).FontSize(11).TextColor(t.TextMuted)
		if message.Error != "" {
			ui.Text(c, message.Error).FontSize(13).TextColor(t.Danger)
		} else {
			ui.Text(c, chatDisplayText(message.Content)).FontSize(14)
		}
		if message.InputTokens != nil || message.OutputTokens != nil {
			parts := make([]string, 0, 2)
			if message.InputTokens != nil {
				parts = append(parts, fmt.Sprintf("输入 %d", *message.InputTokens))
			}
			if message.OutputTokens != nil {
				parts = append(parts, fmt.Sprintf("输出 %d", *message.OutputTokens))
			}
			ui.Text(c, "用量："+strings.Join(parts, " · ")).FontSize(10).TextColor(t.TextMuted)
		} else {
			ui.Text(c, "用量：未提供").FontSize(10).TextColor(t.TextMuted)
		}
	})
}

func (s *Shell) renderAIChatWelcome(c *ui.Context, t *ui.Theme) {
	ui.Text(c, "开始和 AI 分析员对话").FontSize(16).FontWeight(600)
	aiNote(c, "可以先用 @ 引用本站汇总、页面或关键词；模型只会看到聚合摘要。")
	for _, suggestion := range []string{
		"这个站最近 28 天哪些页面值得先改？",
		"结合最近一次体检，下一步先修什么？",
		"哪些关键词差一点进入前十？",
	} {
		suggestion := suggestion
		if ui.Button(c, suggestion).Label("使用示例问题 " + suggestion).Clicked() {
			s.aiWork.chat.draft = suggestion
		}
	}
}

func (s *Shell) openAIChatRefs(site Site) {
	chat := &s.aiWork.chat
	chat.pickerRefs = nil
	chat.pickerSite = false
	for _, ref := range chat.refs {
		if ref.Kind == "site" {
			chat.pickerSite = true
			continue
		}
		chat.pickerRefs = append(chat.pickerRefs, ref)
	}
	chat.pickerPage, chat.pickerQuery, chat.pickerErr = "", "", ""
	s.openAction(aiChatRefsAction)
}

func (s *Shell) renderAIChatRefs(c *ui.Context, t *ui.Theme, site Site) {
	if !s.actionOpen(aiChatRefsAction) {
		return
	}
	chat := &s.aiWork.chat
	s.renderAction(c, actionSpec{ID: aiChatRefsAction, Title: "选择对话引用", Drawer: true}, func() {
		ui.Checkbox(c, &chat.pickerSite, "本站汇总（GSC / GA4 / 最近体检摘要）")
		if chat.pickerErr != "" {
			ui.Text(c, chat.pickerErr).FontSize(12).TextColor(t.Danger)
		}
		formField(c, t, "页面 URL", func() {
			ui.TextInput(c, &chat.pickerPage).FillWidth().Label("引用页面 URL").Placeholder("https://…")
		})
		if ui.Button(c, "添加页面引用").Clicked() {
			if problem := s.addAIChatPageRef(site); problem != "" {
				chat.pickerErr = problem
			}
		}
		formField(c, t, "关键词", func() {
			ui.TextInput(c, &chat.pickerQuery).FillWidth().Label("引用关键词").Placeholder("例如 technical seo")
		})
		if ui.Button(c, "添加关键词引用").Clicked() {
			if problem := addAIChatQueryRef(chat); problem != "" {
				chat.pickerErr = problem
			}
		}
		if len(chat.pickerRefs) > 0 {
			sectionHeading(c, t, "已选对象", "")
			for i, ref := range chat.pickerRefs {
				i, ref := i, ref
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, ref.Label).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine().Tooltip(ref.Label)
					if ui.Button(c, "移除").Label("移除引用 " + ref.Label).Clicked() {
						chat.pickerRefs = append(chat.pickerRefs[:i], chat.pickerRefs[i+1:]...)
					}
				})
			}
		}
		settingsNote(c, "引用只读取本机已有的缓存和已保存体检摘要；这里不会发起抓取、排名或付费研究。", t.TextMuted)
	}, func() {
		if primaryButton(c, "应用引用").Clicked() {
			refs := make([]aiChatRef, 0, len(chat.pickerRefs)+1)
			if chat.pickerSite {
				refs = append(refs, aiChatRef{Kind: "site", Label: "本站汇总"})
			}
			for _, ref := range chat.pickerRefs {
				if ref.Kind == "page" || ref.Kind == "query" {
					refs = append(refs, ref)
				}
			}
			chat.refs, chat.refsSet = refs, true
			s.closeAction()
		}
	})
}

func (s *Shell) addAIChatPageRef(site Site) string {
	chat := &s.aiWork.chat
	raw := strings.TrimSpace(chat.pickerPage)
	if !validHTTPURL(raw) {
		return "请输入不含凭据的 http(s) 页面 URL"
	}
	clean, ok := auditTarget(site, raw)
	if !ok {
		return "页面 URL 必须属于当前站点属性"
	}
	for _, ref := range chat.pickerRefs {
		if ref.Kind == "page" && ref.Target == clean {
			return "这个页面已经在引用里"
		}
	}
	chat.pickerRefs = append(chat.pickerRefs, aiChatRef{Kind: "page", Target: clean, Label: clean})
	chat.pickerPage, chat.pickerErr = "", ""
	return ""
}

func addAIChatQueryRef(chat *aiChatState) string {
	query := strings.TrimSpace(chat.pickerQuery)
	if query == "" {
		return "请输入要引用的关键词"
	}
	if len([]rune(query)) > 120 {
		return "关键词过长"
	}
	for _, ref := range chat.pickerRefs {
		if ref.Kind == "query" && ref.Target == query {
			return "这个关键词已经在引用里"
		}
	}
	chat.pickerRefs = append(chat.pickerRefs, aiChatRef{Kind: "query", Target: query, Label: query})
	chat.pickerQuery, chat.pickerErr = "", ""
	return ""
}

func chatDisplayText(content string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			trimmed = strings.TrimLeft(trimmed, "#")
			line = strings.TrimSpace(trimmed)
		}
		line = strings.ReplaceAll(line, "**", "")
		line = strings.ReplaceAll(line, "__", "")
		if strings.TrimSpace(line) == "```" {
			line = ""
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}

func chatRefLabels(refs []aiChatRef) string {
	labels := make([]string, 0, len(refs))
	for _, ref := range refs {
		labels = append(labels, ref.Label)
	}
	return strings.Join(labels, "；")
}

func aichatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Local().Format("01-02 15:04")
}

func (s *Shell) sendAIChat(c *ui.Context, site Site) {
	chat := &s.aiWork.chat
	draft := strings.TrimSpace(chat.draft)
	if draft == "" || chat.sending {
		return
	}
	if chat.profile == "" {
		chat.notice = "请先选择模型"
		return
	}
	store, err := s.chatRecords()
	if err != nil {
		chat.notice = err.Error()
		return
	}
	scope := aiChatScope(site)
	if chat.sessionID == "" {
		s.newAIChat(site)
		if chat.sessionID == "" {
			return
		}
	}
	sessionID := chat.sessionID
	runner, err := s.chatRunner(chat.profile)
	if err != nil {
		chat.notice = err.Error()
		return
	}
	refs := append([]aiChatRef(nil), chat.refs...)
	attachments := append([]aiChatAttachment(nil), chat.attachments...)
	prior := append([]aichat.Message(nil), chat.messages...)
	chat.draft = ""
	chat.attachments = nil
	if draft == "" && len(attachments) > 0 {
		draft = "请分析我附加的文件/图片内容。"
	}
	chat.sending = true
	chat.sendingAt = time.Now()
	chat.token++
	token := chat.token
	refLabels := chatRefLabelsSlice(refs)
	for _, att := range attachments {
		refLabels = append(refLabels, fmt.Sprintf("附件:%s", att.Name))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	userMessage, err := store.Append(ctx, scope, sessionID, aichat.Message{
		Role: aichat.RoleUser, Content: draft, Refs: refLabels,
	})
	cancel()
	if err != nil {
		chat.sending = false
		chat.notice = "保存消息失败：" + err.Error()
		return
	}
	chat.messages = append(chat.messages, userMessage)
	chat.loadedMessages = sessionID
	chat.autoScroll = true
	chat.notice = ""
	s.refreshAIChatSessions(site)
	profile := chat.profile
	go func() {
		callCtx, callCancel := context.WithTimeout(context.Background(), 150*time.Second)
		defer callCancel()
		// 定时刷新内联“用时 X 秒…”提示，不阻塞请求也不改动外部布局。
		go func() {
			ticker := time.NewTicker(1 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-callCtx.Done():
					return
				case <-ticker.C:
					c.Invalidate()
				}
			}
		}()
		evidence, warnings := s.chatEvidence(callCtx, site, refs)
		system, prompt := buildAIChatPrompt(site, draft, refs, evidence, prior)
		var images []ai.ChatImage
		for _, att := range attachments {
			if att.Image != nil {
				images = append(images, *att.Image)
			}
			if att.TextBrief != "" {
				prompt += fmt.Sprintf("\n\n【附加%s：%s】\n%s", att.Kind, att.Name, att.TextBrief)
			}
		}
		if extra := mainRolePromptForChat(site, draft, s.overviewDays); extra != "" {
			system += "\n\n角色附加要求（不得改变证据边界与输出格式）：\n" + extra
		}
		if budget := mainRoleContextWindow(); budget > 0 {
			system, prompt = compressChatPrompt(system, prompt, budget)
		}
		if len(warnings) > 0 {
			system += "\n引用说明：" + strings.Join(warnings, "；")
		}
		var reply seoteam.Reply
		var callErr error
		if local, ok := runner.(chatToolRunner); ok {
			reply, callErr = local.chatWithImages(callCtx, system, prompt, images, evidence)
		} else {
			reply, callErr = runner.Chat(callCtx, profile, system, prompt)
		}
		message := aichat.Message{Role: aichat.RoleAssistant, Content: reply.Text, Model: reply.Model,
			InputTokens: reply.InputTokens, OutputTokens: reply.OutputTokens}
		errText := ""
		if callErr != nil {
			message.Content = ""
			message.Error = callErr.Error()
			errText = callErr.Error()
		}
		writeCtx, writeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		saved, saveErr := store.Append(writeCtx, scope, sessionID, message)
		writeCancel()
		if saveErr != nil {
			errText = "保存模型回复失败：" + saveErr.Error()
		}
		s.pushChatResult(aiChatResult{Scope: scope, SessionID: sessionID, Token: token, Message: saved, Err: errText, Warnings: warnings})
		c.Invalidate()
	}()
}

func chatRefLabelsSlice(refs []aiChatRef) []string {
	labels := make([]string, 0, len(refs))
	for _, ref := range refs {
		labels = append(labels, ref.Label)
	}
	return labels
}

func (s *Shell) chatRunner(profileID string) (seoteam.Runner, error) {
	if s.dep.TeamModel != nil {
		if _, production := s.dep.TeamModel.(localTeamModels); !production {
			return s.dep.TeamModel, nil
		}
	}
	key := profileID
	if ref, err := aicfg.ResolveModel(profileID); err == nil {
		key = ref.String()
	}
	for _, option := range s.aiWork.chat.profiles {
		if option.ID != key && option.ID != profileID {
			continue
		}
		var client *ai.Client
		var err error
		if option.model.Ref.Provider != "" {
			cfg := aicfg.RoleConfig{}
			if configs, configErr := aicfg.RoleConfigs(); configErr == nil {
				cfg = configs[aicfg.RoleMain]
			}
			effort := cfg.ReasoningEffort
			if s.aiWork.chat.reasoningEffort != "" {
				effort = s.aiWork.chat.reasoningEffort
			}
			client, err = option.model.ClientWith(effort, cfg.MaxOutputTokens)
		} else {
			client, err = option.client()
		}
		if err != nil {
			return nil, err
		}
		return chatToolRunner{
			client: client,
			shell:  s,
		}, nil
	}
	return nil, errors.New("模型配置不存在或已变化，未发出请求")
}

// chatToolRunner 为 AI 对话接入全部可用工具（浏览器扩展、报告、MCP、知识库、技能、证据；写/付费操作走人工审批）。
type chatToolRunner struct {
	client *ai.Client
	shell  *Shell
}

func (r chatToolRunner) Chat(ctx context.Context, _ string, system, user string) (seoteam.Reply, error) {
	return r.chat(ctx, system, user, nil)
}

func (r chatToolRunner) chat(ctx context.Context, system, user string, evidence []aiChatEvidence) (seoteam.Reply, error) {
	return r.chatWithImages(ctx, system, user, nil, evidence)
}

func (r chatToolRunner) chatWithImages(ctx context.Context, system, user string, images []ai.ChatImage, evidence []aiChatEvidence) (seoteam.Reply, error) {
	cfg := aicfg.RoleConfig{}
	if configs, err := aicfg.RoleConfigs(); err == nil {
		cfg = configs[aicfg.RoleMain]
	}
	// 普通 AI 对话独立于团队分析的角色限制，默认开放全部实用工具权限。
	skillNames := make([]string, 0)
	for _, entry := range loadSkillCatalog() {
		skillNames = append(skillNames, entry.Name)
	}
	allowed := append([]string(nil), roleToolNames...)
	if len(skillNames) == 0 {
		filtered := make([]string, 0, len(allowed))
		for _, name := range allowed {
			if name != toolUseSkill {
				filtered = append(filtered, name)
			}
		}
		allowed = filtered
	}
	data := make(map[string]string, len(evidence))
	for _, item := range evidence {
		data[item.ID] = item.Summary
	}
	if len(data) > 0 && slices.Contains(allowed, toolGetEvidence) {
		system += fmt.Sprintf("\n引用证据按顺序使用 E1 至 E%d。", len(data))
	}
	permMode := "turbo"
	if r.shell != nil && r.shell.aiWork.chat.permissionMode != "" {
		permMode = r.shell.aiWork.chat.permissionMode
	}
	deps := roleToolDeps{
		Evidence:       data,
		AllowReports:   true,
		Role:           "chat",
		PermissionMode: permMode,
	}
	if r.shell != nil {
		deps.Reports = r.shell.dep.Reports
		deps.OpenReadDB = r.shell.dep.OpenWorkspaceReadDB
		deps.OpenWriteDB = r.shell.dep.OpenWorkspaceDB
		deps.Articles = r.shell.dep.Articles
		if r.shell.currentSite != nil {
			site := *r.shell.currentSite
			deps.Scope = site.Scope()
			deps.SiteKey = site.Key
			deps.GA4Property = site.GA4Property
			siteKey := site.Key
			deps.RequestApproval = func(ctx context.Context, tool, params string) (bool, error) {
				return r.shell.toolApprovals.request(ctx, "AI 对话", siteKey, tool, params)
			}
		}
	}
	tools, err := buildRoleTools(skillNames, allowed, deps)
	if err != nil {
		return seoteam.Reply{}, err
	}
	ctxBudget := cfg.ContextWindowTokens
	if r.shell != nil && r.shell.aiWork.chat.contextTokens > 0 {
		ctxBudget = r.shell.aiWork.chat.contextTokens
	}
	result, _, err := chatWithRoleToolsAndImages(ctx, r.client, system, user, images, tools, ctxBudget)
	return seoteam.Reply{Text: result.Text, Model: result.Model, InputTokens: result.InputTokens, OutputTokens: result.OutputTokens}, err
}

func (s *Shell) refreshAIChatSessions(site Site) {
	store, err := s.chatRecords()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	sessions, err := store.Sessions(ctx, aiChatScope(site), 100)
	cancel()
	if err == nil {
		s.aiWork.chat.sessions = sessions
	}
}

func (s *Shell) chatEvidence(ctx context.Context, site Site, refs []aiChatRef) ([]aiChatEvidence, []string) {
	if len(refs) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool)
	out := make([]aiChatEvidence, 0, 8)
	warnings := make([]string, 0)
	for _, ref := range refs {
		items, err := s.teamEvidence(ctx, site, s.overviewDays, ref.Kind, ref.Target)
		if err != nil {
			warnings = append(warnings, ref.Label+"："+err.Error())
			continue
		}
		found := false
		for _, item := range items {
			key := item.Kind + "|" + item.Summary
			if seen[key] {
				found = true
				continue
			}
			seen[key] = true
			out = append(out, aiChatEvidence{ID: fmt.Sprintf("E%d", len(out)+1), Kind: item.Kind, Summary: item.Summary, Label: ref.Label})
			found = true
			if len(out) >= 12 {
				break
			}
		}
		if !found || len(out) >= 12 {
			warnings = append(warnings, ref.Label+"：没有可用摘要")
		}
	}
	return out, warnings
}

// mainRoleContextWindow 返回主分析员的本地上下文预算；0 表示不限制。
func mainRoleContextWindow() int {
	configs, err := aicfg.RoleConfigs()
	if err != nil {
		return 0
	}
	return configs[aicfg.RoleMain].ContextWindowTokens
}

// compressChatPrompt 在本地预算内保留最终问题，压缩较早历史与引用；不调用模型生成摘要。
func compressChatPrompt(system, user string, budget int) (string, string) {
	if budget <= 0 || airuntime.EstimateTokens(system)+airuntime.EstimateTokens(user) <= budget {
		return system, user
	}
	marker := "\n问题："
	prefix, question := user, ""
	if idx := strings.LastIndex(user, marker); idx >= 0 {
		prefix, question = user[:idx], user[idx:]
	}
	allowed := budget - airuntime.EstimateTokens(system) - airuntime.EstimateTokens(question) - 32
	if allowed <= 0 {
		return system + "\n（上下文预算不足，已省略历史与引用）", question
	}
	runes := []rune(prefix)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi) / 2
		if airuntime.EstimateTokens(string(runes[mid:])) <= allowed {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	kept := string(runes[lo:])
	return system + "\n（较早历史已按本地预算压缩）", "（较早历史已按本地预算压缩）\n" + kept + question
}

// mainRolePromptForChat 读取主分析员当前提示词，按对话问题渲染变量；读取失败时不影响对话。
func mainRolePromptForChat(site Site, question string, days int) string {
	versions, current, err := aicfg.RolePrompts(aicfg.RoleMain)
	if err != nil {
		return ""
	}
	text := ""
	for _, version := range versions {
		if version.ID == current {
			text = version.Text
			break
		}
	}
	if text == "" {
		text = aicfg.DefaultRolePrompt(aicfg.RoleMain)
	}
	return seoteam.RenderRolePrompt(text, map[string]string{
		"site": site.Label, "template": "", "question": question,
		"days": fmt.Sprintf("%d", days), "role": "主分析员",
	})
}

func buildAIChatPrompt(site Site, question string, refs []aiChatRef, evidence []aiChatEvidence, prior []aichat.Message) (string, string) {
	system := "你是 FixFirst 的中文分析助手。只使用本轮给出的 SEO 聚合证据、实际调用工具返回的结果和用户消息作答；" +
		"如本轮提供了工具（如浏览器扩展检测、页面 DOM 读取、报告、MCP、知识库与技能），请直接调用核实，不要凭空声称无法访问；不得编造未执行过的工具结果、数字、页面、排名或引用。" +
		"没有证据的内容明确写“未提供/未检查”，区分事实、推测和待核实。不要输出或索取账号、令牌、密钥、原始 GSC/GA4 行或私有推理。" +
		"用中文回答，先给结论，再给依据和可执行下一步；引用证据时使用 [E1] 这样的编号。" +
		"输出纯文本，不要使用 Markdown 的 **、__、# 标题或代码围栏；用简短段落和短横线列表。\n\n站点：" + site.Label
	if len(evidence) == 0 {
		system += "\n本轮没有可用聚合证据；只能说明无法核实的内容，不要给出具体数字。"
	} else {
		system += "\n本轮证据："
		for _, item := range evidence {
			label := ""
			if item.Label != "" {
				label = "（引用：" + item.Label + "）"
			}
			system += "\n[" + item.ID + "] " + item.Kind + label + "：" + item.Summary
		}
	}
	var b strings.Builder
	if len(prior) > 0 {
		b.WriteString("历史对话（仅供连续性，可能未核实）：\n")
		start := 0
		if len(prior) > 8 {
			start = len(prior) - 8
		}
		for _, message := range prior[start:] {
			content := strings.TrimSpace(message.Content)
			if content == "" || message.Error != "" {
				continue
			}
			role := "用户"
			if message.Role == aichat.RoleAssistant {
				role = "助手"
			}
			content = clipText(content, 1500)
			b.WriteString(role + "：" + content + "\n")
		}
	}
	if len(refs) > 0 {
		b.WriteString("本次引用：" + chatRefLabels(refs) + "\n")
	}
	b.WriteString("问题：" + question)
	return system, b.String()
}

func chatPermissionLabel(mode string) string {
	switch mode {
	case "auto":
		return "自动 (本地写免审)"
	case "default":
		return "默认 (写操作需审)"
	case "review":
		return "逐项审批"
	default:
		return "全权 (Turbo)"
	}
}

func chatPermissionKey(label string) string {
	switch label {
	case "自动 (本地写免审)":
		return "auto"
	case "默认 (写操作需审)":
		return "default"
	case "逐项审批":
		return "review"
	default:
		return "turbo"
	}
}

func (s *Shell) archiveAIChatSession(site Site, sessionID string) {
	store, err := s.chatRecords()
	if err != nil {
		s.aiWork.chat.notice = err.Error()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err = store.ArchiveSession(ctx, aiChatScope(site), sessionID)
	cancel()
	if err != nil {
		s.aiWork.chat.notice = "归档对话失败：" + err.Error()
		return
	}
	chat := &s.aiWork.chat
	chat.notice = ""
	chat.sessionID = ""
	chat.messages = nil
	chat.loadedMessages = ""
	chat.loadedSessions = ""
	s.refreshAIChatSessions(site)
	if len(chat.sessions) > 0 {
		chat.sessionID = chat.sessions[0].ID
	}
}

func chatContextLabel(tokens int) string {
	switch tokens {
	case 64000:
		return "64K"
	case 128000:
		return "128K"
	case 200000:
		return "200K"
	case 500000:
		return "500K"
	case 1000000:
		return "1M"
	default:
		return "上下文:默认"
	}
}

func chatContextValue(label string) int {
	switch label {
	case "64K":
		return 64000
	case "128K":
		return 128000
	case "200K":
		return 200000
	case "500K":
		return 500000
	case "1M":
		return 1000000
	default:
		return 0
	}
}

func chatEffortLabel(effort string) string {
	switch strings.ToLower(effort) {
	case "low":
		return "Low"
	case "medium":
		return "Medium"
	case "high":
		return "High"
	default:
		return "思考:自动"
	}
}

func chatEffortValue(label string) string {
	switch label {
	case "Low":
		return "low"
	case "Medium":
		return "medium"
	case "High":
		return "high"
	default:
		return ""
	}
}
