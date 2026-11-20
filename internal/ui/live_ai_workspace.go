package ui

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/aichat"
	"mygo-seo/internal/dshteam"
	"mygo-seo/internal/seoteam"
	"mygo-seo/internal/sitefile"
)

// 两套档案复用同一本机数据库；只在访问相应功能时打开，不托管数据库生命周期。
type workspaceStorage struct {
	historyOnce, teamOnce, chatOnce sync.Once
	history                         *sitefile.Store
	team                            *seoteam.Store
	chat                            *aichat.Store
	historyErr, teamErr, chatErr    error
}

func (s *Shell) siteRecords() (*sitefile.Store, error) {
	s.historyOnce.Do(func() {
		if s.dep.OpenWorkspaceDB == nil {
			return // 未注入档案的只读预览和旧报告来源仍可独立使用。
		}
		var db *sql.DB
		db, s.historyErr = s.dep.OpenWorkspaceDB()
		if s.historyErr == nil {
			s.history, s.historyErr = sitefile.Open(db)
		}
	})
	return s.history, s.historyErr
}

func (s *Shell) teamRecords() (*seoteam.Store, error) {
	s.teamOnce.Do(func() {
		if s.dep.OpenWorkspaceDB == nil {
			s.teamErr = errors.New("本站分析记录库未接入")
			return
		}
		var db *sql.DB
		db, s.teamErr = s.dep.OpenWorkspaceDB()
		if s.teamErr == nil {
			s.team, s.teamErr = seoteam.Open(db)
		}
	})
	return s.team, s.teamErr
}

func (s *Shell) chatRecords() (*aichat.Store, error) {
	s.chatOnce.Do(func() {
		if s.dep.OpenWorkspaceDB == nil {
			s.chatErr = errors.New("本机对话库未接入")
			return
		}
		var db *sql.DB
		db, s.chatErr = s.dep.OpenWorkspaceDB()
		if s.chatErr == nil {
			s.chat, s.chatErr = aichat.Open(db)
		}
	})
	return s.chat, s.chatErr
}

type teamProfileOption struct {
	ID, Label string
	profile   aicfg.ChatProfile // 打开确认窗时所见的连接版本，无密钥，不写入 SQLite。
}

func localTeamProfiles() ([]teamProfileOption, error) {
	profiles, err := aicfg.ChatProfiles()
	if err != nil {
		return nil, err
	}
	opts := make([]teamProfileOption, 0, len(profiles))
	for _, p := range profiles {
		opts = append(opts, teamProfileOption{ID: p.ID, Label: fmt.Sprintf("%s · %s", p.Name, p.Model), profile: p})
	}
	return opts, nil
}

func (s *Shell) teamProfileOptions() ([]teamProfileOption, error) {
	if s.dep.TeamProfiles == nil {
		return nil, errors.New("未接入模型配置来源")
	}
	return s.dep.TeamProfiles()
}

type localTeamModels map[string]*ai.Client

func (m localTeamModels) Chat(ctx context.Context, profile, system, user string) (seoteam.Reply, error) {
	c := m[profile]
	if c == nil {
		return seoteam.Reply{}, errors.New("模型不在本次授权范围，未发出请求")
	}
	r, err := c.ChatDetailed(ctx, system, user)
	return seoteam.Reply{Text: r.Text, Model: r.Model, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens}, err
}

// teamRunner 在用户确认时绑定整次运行的端点、凭据和模型；执行中不重读全局设置。
func (s *Shell) teamRunner() seoteam.Runner {
	if _, production := s.dep.TeamModel.(localTeamModels); !production {
		return s.dep.TeamModel
	}
	var frozen = localTeamModels{}
	d := &s.aiWork.draft
	for i := range aiRoleChoices(d.engine) {
		id := d.routes[i]
		if frozen[id] != nil {
			continue
		}
		for _, option := range d.profiles {
			if option.ID != id {
				continue
			}
			client, err := option.profile.Client()
			if err != nil {
				return nil
			}
			frozen[id] = client
			break
		}
		if frozen[id] == nil {
			return nil
		}
	}
	return frozen
}

func (s *Shell) dshTeamStatus() string { return dshteam.LocalStatus().Description }
