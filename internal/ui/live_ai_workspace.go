package ui

import (
	"context"
	"database/sql"
	"errors"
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
	profile   aicfg.ChatProfile // 兼容旧测试注入；生产路径使用 model。
	model     aicfg.ModelOption // 打开确认窗时所见的供应商版本，无密钥，不写入 SQLite。
}

// client 优先使用供应商快照；旧测试只给了 profile 时仍按其原逻辑解析。
func (o teamProfileOption) client() (*ai.Client, error) {
	if o.model.Ref.Provider != "" {
		return o.model.Client()
	}
	return o.profile.Client()
}

func localTeamProfiles() ([]teamProfileOption, error) {
	options, err := aicfg.ModelOptions()
	if err != nil {
		return nil, err
	}
	opts := make([]teamProfileOption, 0, len(options))
	for _, option := range options {
		opts = append(opts, teamProfileOption{ID: option.Ref.String(), Label: option.Label, model: option})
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

func teamChat(ctx context.Context, c *ai.Client, system, user string) (seoteam.Reply, error) {
	if c == nil {
		return seoteam.Reply{}, errors.New("模型不在本次授权范围，未发出请求")
	}
	r, err := c.ChatDetailed(ctx, system, user)
	return seoteam.Reply{Text: r.Text, Model: r.Model, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens}, err
}

func (m localTeamModels) Chat(ctx context.Context, profile, system, user string) (seoteam.Reply, error) {
	key := profile
	if ref, err := aicfg.ResolveModel(profile); err == nil {
		key = ref.String()
	}
	return teamChat(ctx, m[key], system, user)
}

// localTeamRuns 按引擎角色冻结模型与请求参数；同一模型被不同角色使用也不会串参数。
type localTeamRuns struct {
	clients map[string]*ai.Client
	roles   map[string]*ai.Client
	tools   map[string][]roleTool
	context map[string]int
}

func (r localTeamRuns) Chat(ctx context.Context, profile, system, user string) (seoteam.Reply, error) {
	key := profile
	if ref, err := aicfg.ResolveModel(profile); err == nil {
		key = ref.String()
	}
	return teamChat(ctx, r.clients[key], system, user)
}

func (r localTeamRuns) ChatWithOptions(ctx context.Context, profile, system, user string, opts seoteam.CallOptions) (seoteam.Reply, error) {
	if c := r.roles[opts.Role]; c != nil {
		if len(r.tools[opts.Role]) > 0 {
			result, logs, err := chatWithRoleTools(ctx, c, system, user, r.tools[opts.Role], r.context[opts.Role])
			return seoteam.Reply{Text: result.Text, Model: result.Model, InputTokens: result.InputTokens,
				OutputTokens: result.OutputTokens, Tools: logs}, err
		}
		return teamChat(ctx, c, system, user)
	}
	return r.Chat(ctx, profile, system, user)
}

// teamRunner 在用户确认时绑定整次运行的端点、凭据、模型与角色参数；执行中不重读全局设置。
func (s *Shell) teamRunner(req seoteam.Request, notify func()) seoteam.Runner {
	if _, production := s.dep.TeamModel.(localTeamModels); !production {
		return s.dep.TeamModel
	}
	s.toolApprovals.setNotify(notify)
	configs, err := aicfg.RoleConfigs()
	if err != nil {
		return nil
	}
	d := &s.aiWork.draft
	type roleSpec struct {
		engineRole string
		cfg        aicfg.RoleConfig
		route      string
	}
	var specs []roleSpec
	if d.engine == seoteam.EngineTeam {
		for i, role := range []string{aicfg.RoleSearch, aicfg.RoleTechnical, aicfg.RoleReview} {
			specs = append(specs, roleSpec{engineRole: []string{"search", "technical", "review"}[i], cfg: configs[role], route: d.routes[i]})
		}
		customRoles, customErr := aicfg.CustomRoles()
		if customErr != nil {
			return nil
		}
		for _, role := range customRoles {
			ref := aicfg.ModelRef{Provider: role.Provider, Model: role.Model}.String()
			if ref == "" {
				return nil
			}
			specs = append(specs, roleSpec{engineRole: role.Name, cfg: role.RoleConfig, route: ref})
		}
	} else {
		specs = append(specs, roleSpec{engineRole: "single", cfg: configs[aicfg.RoleMain], route: d.routes[0]})
	}
	runs := localTeamRuns{clients: map[string]*ai.Client{}, roles: map[string]*ai.Client{}, tools: map[string][]roleTool{}, context: map[string]int{}}
	for _, spec := range specs {
		deps := roleToolDeps{Evidence: roleToolEvidence(spec.engineRole, req.Evidence), AllowReports: spec.engineRole != "review", Role: spec.engineRole}
		if deps.AllowReports {
			deps.Reports = s.dep.Reports
			if site, ok := s.aiSite(req.Scope); ok {
				deps.Scope, deps.SiteKey, deps.GA4Property = site.Scope(), site.Key, site.GA4Property
			}
			role, siteKey := spec.engineRole, deps.SiteKey
			deps.RequestApproval = func(ctx context.Context, tool, params string) (bool, error) {
				return s.toolApprovals.request(ctx, role, siteKey, tool, params)
			}
		}
		roleTools, toolErr := buildRoleTools(spec.cfg.Skills, spec.cfg.Tools, deps)
		if toolErr != nil {
			return nil
		}
		key := spec.route
		if ref, err := aicfg.ResolveModel(spec.route); err == nil {
			key = ref.String()
		}
		var client *ai.Client
		for _, option := range d.profiles {
			if option.ID != key && option.ID != spec.route {
				continue
			}
			if option.model.Ref.Provider != "" {
				client, err = option.model.ClientWith(spec.cfg.ReasoningEffort, spec.cfg.MaxOutputTokens)
			} else {
				client, err = option.client()
			}
			if err != nil {
				return nil
			}
			break
		}
		if client == nil {
			return nil
		}
		runs.roles[spec.engineRole] = client
		runs.tools[spec.engineRole] = roleTools
		runs.context[spec.engineRole] = spec.cfg.ContextWindowTokens
		if runs.clients[key] == nil {
			runs.clients[key] = client
		}
	}
	return runs
}

func (s *Shell) dshTeamStatus() string { return dshteam.LocalStatus().Description }
