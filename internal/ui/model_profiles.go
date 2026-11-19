package ui

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
)

const (
	profileEditAction   = "settings-profile-edit"
	profileDeleteAction = "settings-profile-delete"
)

// profileForms 仅保存本机连接的展示信息及当前草稿，不绑定站点、数据库或角色选择。
type profileForms struct {
	profileList                     []aicfg.ChatProfile
	profilesLoaded                  bool
	profileReadError, profileNotice string
	profileID                       string
	profileInitial, profileDraft    aicfg.ProfileEditor
	profileCheck                    settingsCheck
}

func (s *Shell) loadProfiles() {
	list, err := aicfg.ChatProfiles()
	s.profileList, s.profilesLoaded, s.profileReadError = list, true, ""
	if err != nil {
		s.profileReadError = err.Error()
	}
}

func (s *Shell) beginProfile(id, action string) {
	draft := aicfg.ProfileEditor{Backend: ai.BackendOpenAI}
	if id != "" {
		var err error
		draft, err = aicfg.EditProfile(id)
		if err != nil {
			s.profileNotice = err.Error()
			s.loadProfiles()
			return
		}
	}
	s.profileID, s.profileInitial, s.profileDraft, s.profileNotice = id, draft, draft, ""
	s.openAction(action)
}

// renderModelProfiles 是 AI 设置的本机管理入口。列举、展开、保存均不探测服务。
func renderModelProfiles(c *ui.Context, s *Shell, t *ui.Theme) {
	if !s.profilesLoaded {
		s.loadProfiles()
	}
	busy := s.profileCheck.busy()
	uiCard(c, t, func() {
		sectionHeading(c, t, "团队模型连接", "仅供对话")
		if s.profileReadError != "" {
			settingsNote(c, s.profileReadError, t.Warning)
			if ui.Button(c, "重试读取模型连接").Clicked() {
				s.loadProfiles()
			}
			return
		}
		settingsNote(c, "工作台可为 SEO 分析员、技术分析员和独立复核员分别选择连接。上方的 AI 配置只作为可选的只读默认连接，不会复制密钥。", t.TextMuted)
		for _, p := range s.profileList {
			if p.ID == aicfg.DefaultProfileID {
				continue
			}
			row := c.Key(p.ID)
			ui.Row(row).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(row, p.Name+" · "+string(p.Backend)+" / "+p.Model).FontSize(13)
				if ui.Button(row, "编辑 "+p.Name).Clicked() {
					s.beginProfile(p.ID, profileEditAction)
				}
				if ui.Button(row, "删除 "+p.Name).Clicked() {
					s.beginProfile(p.ID, profileDeleteAction)
				}
			})
		}
		ui.Row(c).Wrap().Gap(8).Children(func() {
			if ui.Button(c, "新建模型连接").Clicked() {
				s.beginProfile("", profileEditAction)
			}
			if ui.Button(c, "刷新模型连接").Clicked() {
				s.loadProfiles()
			}
		})
		if busy {
			settingsNote(c, "正在发送固定连接测试文本…", t.TextMuted)
		} else {
			settingsNote(c, s.profileCheck.result, t.TextMuted)
		}
		settingsNote(c, s.profileNotice, t.TextMuted)
	})
	switch {
	case s.actionOpen(profileEditAction):
		s.renderProfileEdit(c, t, busy)
	case s.actionOpen(profileDeleteAction):
		s.renderAction(c, actionSpec{ID: profileDeleteAction, Title: "删除模型连接"}, func() {
			settingsNote(c, "只删除本机连接「"+s.profileInitial.Name+"」。已选该连接的角色将不能再使用它，不会改用其他模型。", t.Warning)
			settingsNote(c, s.profileNotice, t.TextMuted)
		}, func() {
			if ui.Button(c, "确认删除连接").TextColor(t.Danger).Disabled(busy).Clicked() {
				if err := s.profileInitial.Delete(); err != nil {
					s.profileNotice = err.Error()
					return
				}
				s.profileCheck.result, s.profileNotice = "", "已删除本机连接。"
				s.closeAction()
				s.loadProfiles()
			}
		})
	default:
		// 取消或离开编辑后，不把新输入的密钥留在已关闭的草稿中。
		s.profileInitial, s.profileDraft = aicfg.ProfileEditor{}, aicfg.ProfileEditor{}
	}
}

func (s *Shell) renderProfileEdit(c *ui.Context, t *ui.Theme, busy bool) {
	dirty := s.profileDraft != s.profileInitial
	title := "新建模型连接"
	if s.profileID != "" {
		title = "编辑模型连接"
	}
	s.renderAction(c, actionSpec{ID: profileEditAction, Title: title, Drawer: true, Dirty: dirty}, func() {
		d := &s.profileDraft
		settingsNote(c, "保存仅写入本机 chat-profiles.json（0600），不会联网。测试只向已保存的服务发送固定测试文本，可能收费，不发送站点或文档。工作台分析需另行确认。", t.TextMuted)
		settingsInput(c, t, "连接名称", &d.Name, "例如：本地复核", false)
		idx := 0
		if d.Backend == ai.BackendOllama {
			idx = 1
		}
		formField(c, t, "连接后端", func() {
			if ui.Segmented(c, &idx, "OpenAI 兼容", "Ollama").Label("连接后端").Changed() {
				d.Backend = []ai.Backend{ai.BackendOpenAI, ai.BackendOllama}[idx]
			}
		})
		hint := "留空使用 " + ai.DefaultOpenAIBaseURL
		if d.Backend == ai.BackendOllama {
			hint = "留空使用 " + ai.DefaultOllamaBaseURL
		}
		settingsInput(c, t, "服务基址", &d.BaseURL, hint, false)
		settingsInput(c, t, "连接模型", &d.Model, "填写该端点提供的对话模型名", false)
		if d.Backend == ai.BackendOpenAI || d.NewKey != "" {
			hint := "输入新密钥，仅保存在本机"
			if s.profileID != "" {
				hint = "同一地址留空沿用原密钥；换地址须重新输入"
			}
			settingsInput(c, t, "连接 API Key", &d.NewKey, hint, true)
		}
		if err := d.Validate(); err != nil {
			settingsNote(c, err.Error(), t.Warning)
		}
		settingsNote(c, s.profileNotice, t.Warning)
		if !busy {
			settingsNote(c, s.profileCheck.result, t.TextMuted)
		}
	}, func() {
		if ui.PrimaryButton(c, "保存模型连接").Disabled(busy || s.profileDraft.Validate() != nil).Clicked() {
			if _, err := s.profileDraft.Save(); err != nil {
				s.profileNotice = err.Error()
				return
			}
			s.profileCheck.result, s.profileNotice = "", "模型连接已保存，未发起网络请求。"
			s.closeAction()
			s.loadProfiles()
		}
		if s.profileID != "" && ui.Button(c, "测试已保存连接").Disabled(busy || s.profileDraft != s.profileInitial).Clicked() {
			client, err := s.profileInitial.SavedClient()
			if err != nil {
				s.profileNotice = err.Error()
				return
			}
			label := s.profileInitial.Name + " / " + s.profileInitial.Model
			s.profileCheck.start(c, 30*time.Second, func(ctx context.Context) string {
				if _, err := client.ChatDetailed(ctx, "仅回复 OK。", "连接测试"); err != nil {
					return label + "：连接测试失败，请核对地址、模型和凭据。"
				}
				return label + "：连接测试成功。"
			})
		}
	})
}
