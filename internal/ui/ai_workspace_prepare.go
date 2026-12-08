package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/seoteam"
)

// 留空时使用固定的模板问题；自定义问题沿用引擎的纯文本校验，不能改变工具或数据权限。
var aiTemplates = []struct{ id, label, question string }{
	{"traffic", "搜索流量变化", "搜索表现发生了哪些变化，优先复核什么？"},
	{"opportunities", "关键词与页面机会", "哪些页面或搜索机会值得先改，证据和下一步是什么？"},
	{"audit", "技术体检复盘", "已检查的技术问题中，哪些可以优先跟进，还有什么没有检查？"},
}

func aiTemplateLabel(id string) string {
	if id == "followup" {
		return "基于证据的单次追问"
	}
	for _, tmpl := range aiTemplates {
		if tmpl.id == id {
			return tmpl.label
		}
	}
	if id == "" {
		return "未记录模板"
	}
	return id
}

func aiEngineLabel(id string) string {
	switch id {
	case seoteam.EngineSingle:
		return "原生 SEO · 单模型"
	case seoteam.EngineTeam:
		return "原生 SEO · 团队"
	case seoteam.EngineNative:
		return "原生 SEO 引擎"
	case "":
		return "未记录执行引擎"
	default:
		return id
	}
}

type aiRunDraft struct {
	profiles                       []teamProfileOption
	routes                         [3]string
	template, engine, dsh, problem string
	question                       string
	preview                        *aiRunPreview
}

type aiRunPreview struct {
	req             seoteam.Request
	roleFingerprint string
	cancel          context.CancelFunc
	loading         chan aiEvidenceResult
	err             string
	agreed          bool
}

type aiEvidenceResult struct {
	items []seoteam.Evidence
	err   error
}

func (d *aiRunDraft) clearPreview() {
	if d.preview != nil && d.preview.cancel != nil {
		d.preview.cancel()
	}
	d.preview = nil
}

func aiTemplateQuestion(template string, days int) string {
	if template == "followup" {
		return "根据这些已保存的证据，下一步应先核实什么？"
	}
	for _, tmpl := range aiTemplates {
		if tmpl.id == template {
			return fmt.Sprintf("最近 %d 天，%s", days, tmpl.question)
		}
	}
	return ""
}

func (s *Shell) openAIConfig() {
	p := &s.aiWork.aiWorkspacePage
	template := "opportunities"
	switch p.kind {
	case "audit", "followup":
		template = p.kind
	}
	p.draft.clearPreview()
	p.draft = aiRunDraft{template: template, engine: seoteam.EngineSingle, dsh: s.dshTeamStatus()}
	opts, err := s.teamProfileOptions()
	if err != nil {
		p.draft.problem = "读取模型配置失败：" + err.Error()
	} else {
		p.draft.profiles = slices.Clone(opts)
	}
	s.seedRoleRoutes(&p.draft)
	s.openAction(aiConfigAction)
}

// roleConfigKeys 把执行引擎的角色顺序映射到设置中的角色键。
func roleConfigKeys(engine string) []string {
	if engine == seoteam.EngineTeam {
		return []string{aicfg.RoleSearch, aicfg.RoleTechnical, aicfg.RoleReview}
	}
	return []string{aicfg.RoleMain}
}

// seedRoleRoutes 用设置页保存的角色默认值填充当前引擎的路由；运行时仍可覆盖。
func (s *Shell) seedRoleRoutes(d *aiRunDraft) {
	roles, err := aicfg.Roles()
	if err != nil {
		return
	}
	keys := roleConfigKeys(d.engine)
	for i, role := range keys {
		binding := roles[role]
		ref := aicfg.ModelRef{Provider: binding.Provider, Model: binding.Model}.String()
		if ref == "" {
			continue
		}
		d.routes[i] = ref
	}
}

func aiTargetLabel(kind, target string) string {
	names := map[string]string{"site": "本站", "followup": "来源运行", "query": "关键词", "page": "页面", "audit": "体检记录", "rank": "排名记录", "task": "任务记录", "inspection": "索引检查"}
	label := names[kind]
	if label == "" {
		label = kind
	}
	if target == "" {
		return label
	}
	return label + " · " + target
}

func (s *Shell) renderAIPrepare(c *ui.Context) {
	p := &s.aiWork.aiWorkspacePage
	site, ok := s.aiSite(p.scope)
	if !ok {
		return
	}
	sectionHeading(c, c.Theme(), "准备本站分析", "尚未调用模型")
	aiNote(c, aiScopeLabel(p.scope))
	uiCard(c, c.Theme(), func() {
		ui.Text(c, aiTargetLabel(p.kind, p.target)).FillWidth().MinWidth(0).FontWeight(600)
		if p.kind == "followup" {
			aiNote(c, "来自"+p.member+"的已保存证据。新问题会新建一次单模型分析，不带入原会话或成员回复。")
		} else {
			aiNote(c, fmt.Sprintf("最近 %d 天 · 只读取本站已有的本机摘要和档案。不启动新体检、排名或索引检查。", p.days))
		}
		aiNote(c, p.notice)
		ui.Row(c).Wrap().Gap(8).Children(func() {
			if primaryButton(c, "配置并核对分析").Clicked() {
				s.openAIConfig()
			}
			if p.kind == "followup" && ui.Button(c, "回到来源运行").Clicked() {
				s.openAIRun(seoteam.Run{ID: p.target, Scope: p.scope})
				return
			}
			if ui.Button(c, "查看本站运行").Clicked() {
				s.aiHistory(p.scope, false)
			}
			if ui.Button(c, "返回对话").Clicked() {
				p.view = ""
				s.aiWork.mode = 0
			}
		})
	})
	if !s.actionOpen(aiConfigAction) {
		p.draft.clearPreview()
		return
	}
	d := &p.draft
	if v := d.preview; v != nil && v.loading != nil {
		select {
		case result := <-v.loading:
			v.loading = nil
			if result.err != nil {
				v.err = "读取本站本机证据失败：" + result.err.Error()
			} else if len(result.items) == 0 {
				v.err = "没有可用于此目标及时间窗的本机证据，未启动分析。可返回站点记录查看采集范围。"
			} else {
				for _, e := range result.items {
					if e.Scope != v.req.Scope {
						v.err = "证据与已选属性不一致，已阻止外发。"
						break
					}
				}
				if v.err == "" {
					v.req.Evidence = result.items
				}
			}
		default:
		}
	}
	title := "配置本站分析"
	if d.preview != nil {
		title = "确认本次模型调用"
	}
	s.renderAction(c, actionSpec{ID: aiConfigAction, Title: title, Drawer: true, CloseLabel: "关闭，不开始"}, func() {
		if d.preview != nil {
			s.renderAIPreview(c)
			return
		}
		aiNote(c, aiScopeLabel(p.scope)+" · "+aiTargetLabel(p.kind, p.target))
		if p.kind == "followup" {
			aiNote(c, "单模型追问 · 使用来源运行的原证据窗口，不查新数据。")
		} else {
			formField(c, c.Theme(), "分析窗口", func() {
				days := []int{7, 28, 90}
				i := slices.Index(days, p.days)
				if i < 0 {
					i = 1
				}
				if segmented(c, &i, "7 天", "28 天", "90 天").Label("分析窗口").Changed() {
					p.days = days[i]
				}
			})
			formField(c, c.Theme(), "分析模板", func() {
				var labels []string
				for _, tmpl := range aiTemplates {
					labels = append(labels, tmpl.label)
				}
				label := aiTemplateLabel(d.template)
				if ui.Select(c, &label, labels).FillWidth().Label("分析模板").Changed() {
					for _, tmpl := range aiTemplates {
						if tmpl.label == label {
							d.template = tmpl.id
						}
					}
				}
			})
			formField(c, c.Theme(), "实际执行引擎", func() {
				i := 0
				if d.engine == seoteam.EngineTeam {
					i = 1
				}
				if segmented(c, &i, "单模型", "原生团队").Label("原生执行模式").Changed() {
					d.engine = []string{seoteam.EngineSingle, seoteam.EngineTeam}[i]
					d.routes = [3]string{}
					s.seedRoleRoutes(d)
				}
			})
		}
		formField(c, c.Theme(), "分析问题（可选）", func() {
			ui.TextInput(c, &d.question).FillWidth().Label("分析问题").Placeholder(aiTemplateQuestion(d.template, p.days))
		})
		aiNote(c, "留空使用模板问题。只写本站的单行业务问题（最多 512 个 UTF-8 字节），不要填 URL、原始数据行、凭据或个人信息。问题将与摘要一同发送。")
		if err := seoteam.ValidateQuestion(d.question); err != nil {
			aiNote(c, err.Error())
		}
		ui.Button(c, "DSH Team（不可启用）").Disabled(true)
		reason := d.dsh
		if reason == "" {
			reason = "未验证真实根团队、成员精确模型路由及工具隔离。"
		}
		aiNote(c, reason)
		for i, role := range aiRoleChoices(d.engine) {
			renderAIProfile(c, role+"的模型配置", &d.routes[i], d.profiles)
		}
		if len(d.profiles) == 0 {
			aiNote(c, "没有已绑定且可用的模型。请先在设置中配置模型供应商与角色。")
		}
		aiNote(c, d.routeProblem())
		aiNote(c, d.problem)
	}, func() {
		if d.preview == nil {
			if primaryButton(c, "核对发送内容").Disabled(d.routeProblem() != "" || d.problem != "" || seoteam.ValidateQuestion(d.question) != nil).Clicked() {
				s.prepareAIPreview(c, site)
			}
			return
		}
		v := d.preview
		if ui.Button(c, "返回配置").Clicked() {
			d.clearPreview()
			return
		}
		if primaryButton(c, "确认费用并开始分析").Disabled(v.loading != nil || v.err != "" || !v.agreed || len(v.req.Evidence) == 0 || s.sitesStatus != StatusReady).Clicked() {
			s.startAIAnalysis(c)
		}
	})
}

func aiRoleChoices(engine string) []string {
	if engine == seoteam.EngineTeam {
		return []string{"搜索分析员", "技术分析员", "独立复核员"}
	}
	return []string{"分析员"}
}

func aiProfileLabel(id string, opts []teamProfileOption) string {
	for _, opt := range opts {
		if opt.ID == id && id != "" {
			return opt.Label
		}
	}
	if id == "" {
		return ""
	}
	return "模型配置已移除"
}

func renderAIProfile(c *ui.Context, title string, id *string, opts []teamProfileOption) {
	formField(c, c.Theme(), title, func() {
		labels := []string{"请选择模型配置"}
		for _, opt := range opts {
			labels = append(labels, aiProfileLabel(opt.ID, opts))
		}
		label := aiProfileLabel(*id, opts)
		if label == "" {
			label = labels[0]
		}
		if ui.Select(c, &label, labels).FillWidth().Label(title).Changed() {
			*id = ""
			for i, opt := range opts {
				if labels[i+1] == label {
					*id = opt.ID
					break
				}
			}
		}
	})
}

func (d *aiRunDraft) routeProblem() string {
	for i, role := range aiRoleChoices(d.engine) {
		if aiProfileLabel(d.routes[i], d.profiles) == "" {
			return "请明确选择" + role + "的模型配置。"
		}
	}
	if d.engine == seoteam.EngineTeam && d.routes[0] == d.routes[1] && d.routes[1] == d.routes[2] {
		return "三个角色都指向同一模型。请改用单模型，或至少选择两个不同的模型。"
	}
	return ""
}

// rolePromptsFor 读取设置中当前生效的角色提示词，按本次站点、模板和问题渲染变量。
func (s *Shell) roleRunData(req seoteam.Request, site Site, days int) ([]seoteam.CustomRoleRun, map[string]string, error) {
	pairs := []struct{ engine, config string }{{engine: "single", config: aicfg.RoleMain}}
	if req.Engine == seoteam.EngineTeam {
		pairs = []struct{ engine, config string }{
			{engine: "search", config: aicfg.RoleSearch},
			{engine: "technical", config: aicfg.RoleTechnical},
			{engine: "review", config: aicfg.RoleReview},
		}
	}
	vars := map[string]string{
		"site": site.Label, "template": aiTemplateLabel(req.Template),
		"question": req.Question, "days": fmt.Sprintf("%d", days),
	}
	out := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		versions, current, err := aicfg.RolePrompts(pair.config)
		if err != nil {
			return nil, nil, err
		}
		text := ""
		for _, version := range versions {
			if version.ID == current {
				text = version.Text
				break
			}
		}
		if text == "" {
			text = aicfg.DefaultRolePrompt(pair.config)
		}
		vars["role"] = modelRoleLabels[pair.config]
		if rendered := seoteam.RenderRolePrompt(text, vars); rendered != "" {
			out[pair.engine] = rendered
		}
	}
	var custom []seoteam.CustomRoleRun
	if req.Engine == seoteam.EngineTeam {
		roles, err := aicfg.CustomRoles()
		if err != nil {
			return nil, nil, err
		}
		for _, role := range roles {
			ref := aicfg.ModelRef{Provider: role.Provider, Model: role.Model}.String()
			if ref == "" {
				return nil, nil, errors.New("自定义角色「" + role.Name + "」未绑定模型")
			}
			custom = append(custom, seoteam.CustomRoleRun{Name: role.Name, Profile: ref})
			versions, current, err := aicfg.RolePrompts(role.ID)
			if err != nil {
				return nil, nil, err
			}
			text := ""
			for _, version := range versions {
				if version.ID == current {
					text = version.Text
					break
				}
			}
			if text == "" {
				text = aicfg.DefaultRolePrompt(role.ID)
			}
			vars["role"] = role.Name
			if rendered := seoteam.RenderRolePrompt(text, vars); rendered != "" {
				out[role.Name] = rendered
			}
		}
	}
	return custom, out, nil
}

func (s *Shell) prepareAIPreview(c *ui.Context, site Site) {
	p := &s.aiWork.aiWorkspacePage
	d := &p.draft
	if _, ok := s.aiSite(p.scope); !ok || aiScope(site) != p.scope || d.routeProblem() != "" || d.preview != nil {
		return
	}
	req := seoteam.Request{Scope: p.scope, Template: d.template, Engine: d.engine, Analyst: d.routes[0], MaxCalls: 1}
	if d.engine == seoteam.EngineTeam {
		req.Technical, req.Reviewer, req.MaxCalls = d.routes[1], d.routes[2], 3
	}
	req.Question = d.question
	if req.Question == "" {
		req.Question = aiTemplateQuestion(d.template, p.days)
	}
	if seoteam.ValidateQuestion(req.Question) != nil {
		return
	}
	custom, prompts, err := s.roleRunData(req, site, p.days)
	if err != nil {
		d.problem = "读取角色设置失败：" + err.Error()
		return
	}
	customNames := make([]string, 0, len(custom))
	for _, role := range custom {
		customNames = append(customNames, role.Name)
	}
	if err := seoteam.ValidateRolePrompts(prompts, customNames...); err != nil {
		d.problem = "角色提示词无效：" + err.Error()
		return
	}
	req.Custom, req.RolePrompts = custom, prompts
	if req.Engine == seoteam.EngineTeam {
		req.MaxCalls = 3 + len(custom)
	}
	roleFingerprint, fpErr := aicfg.RoleSettingsFingerprint()
	if fpErr != nil {
		d.problem = "读取角色设置失败：" + fpErr.Error()
		return
	}
	if p.kind == "followup" {
		if len(p.followEvidence) == 0 || req.Engine != seoteam.EngineSingle {
			return
		}
		req.Evidence = slices.Clone(p.followEvidence)
		d.preview = &aiRunPreview{req: req, roleFingerprint: roleFingerprint}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	done := make(chan aiEvidenceResult, 1)
	d.preview = &aiRunPreview{req: req, roleFingerprint: roleFingerprint, cancel: cancel, loading: done}
	days, kind, target := p.days, p.kind, p.target
	go func() {
		defer cancel()
		items, err := s.teamEvidence(ctx, site, days, kind, target)
		if err == nil {
			err = ctx.Err()
		}
		done <- aiEvidenceResult{slices.Clone(items), err}
		c.Invalidate()
	}()
}

func (s *Shell) renderAIPreview(c *ui.Context) {
	p := &s.aiWork.aiWorkspacePage
	d, v := &p.draft, p.draft.preview
	r := v.req
	aiNote(c, "范围已锁定："+aiScopeLabel(r.Scope))
	aiNote(c, "仅本机定位："+aiTargetLabel(p.kind, p.target))
	if p.kind == "followup" {
		aiNote(c, "单次追问：只发送下列已保存的成员输入摘要和本次问题，不发送原对话。")
	} else {
		aiNote(c, fmt.Sprintf("分析窗口：最近 %d 天；具体覆盖日期见证据。", p.days))
	}
	ui.Text(c, aiTemplateLabel(r.Template)+" · "+aiEngineLabel(r.Engine)).FillWidth().FontWeight(600)
	aiNote(c, "将发送的问题："+r.Question)
	configs, _ := aicfg.RoleConfigs()
	keys := roleConfigKeys(r.Engine)
	hasTools := false
	for i, role := range aiRoleChoices(r.Engine) {
		line := role + "：" + aiProfileLabel(d.routes[i], d.profiles)
		if i < len(keys) {
			conf := configs[keys[i]]
			if len(conf.Skills) > 0 {
				line += " · 技能 " + strings.Join(conf.Skills, "、")
			}
			if len(conf.Tools) > 0 {
				line += " · 工具 " + strings.Join(conf.Tools, "、")
				hasTools = true
			}
		}
		aiNote(c, line)
	}
	for _, custom := range r.Custom {
		line := "自定义角色 " + custom.Name + "：" + aiProfileLabel(custom.Profile, d.profiles)
		if configs, err := aicfg.CustomRoles(); err == nil {
			for _, role := range configs {
				if role.Name != custom.Name {
					continue
				}
				if len(role.Skills) > 0 {
					line += " · 技能 " + strings.Join(role.Skills, "、")
				}
				if len(role.Tools) > 0 {
					line += " · 工具 " + strings.Join(role.Tools, "、")
					hasTools = true
				}
			}
		}
		aiNote(c, line)
	}
	if hasTools {
		aiNote(c, "只读工具调用会记入运行详情；最终仍按固定 JSON 协议校验。Ollama 不执行工具。")
	}
	aiNote(c, fmt.Sprintf("最多 %d 次模型调用，整次限时 5 分钟；提交、研究与付费工具会暂停等待人工审批（2 分钟有效），批准后按已确认参数执行。", r.MaxCalls))
	if v.loading != nil {
		aiNote(c, "正在读取所选范围的本机证据…")
		return
	}
	if v.err != "" {
		aiNote(c, v.err)
		return
	}
	sectionHeading(c, c.Theme(), "将发送的证据摘要", fmt.Sprintf("%d 条", len(r.Evidence)))
	for _, e := range r.Evidence {
		aiNote(c, e.ID+" · "+e.Kind+" · "+e.Summary)
	}
	if r.Engine == seoteam.EngineTeam {
		aiNote(c, "两名分析员各读本角色的摘要；复核员只收到白名单摘要与经过校验的成员发现。")
	}
	aiNote(c, "不发送原始行、凭据或本站的定位链接。已发送的调用即使取消也可能计费。")
	if s.sitesStatus != StatusReady {
		aiNote(c, "当前只有缓存或不完整的站点授权信息；允许回看，不开始外发。请先刷新站点授权。")
		return
	}
	ui.Checkbox(c, &v.agreed, "我同意发送以上问题和摘要，并接受本次调用可能产生的未知费用")
}

type aiRunJob struct {
	id       string
	started  chan string
	done     chan aiRunEnd
	cancel   context.CancelFunc
	stopping bool
}
type aiRunEnd struct {
	run seoteam.Run
	err error
}

func (s *Shell) startAIAnalysis(c *ui.Context) {
	p := &s.aiWork.aiWorkspacePage
	d := &p.draft
	v := d.preview
	if p.view != "prepare" || !s.actionOpen(aiConfigAction) || v == nil || !v.agreed || v.loading != nil || v.err != "" || len(v.req.Evidence) == 0 {
		return
	}
	if _, ok := s.aiSite(v.req.Scope); !ok || v.req.Scope != p.scope || s.sitesStatus != StatusReady {
		v.err = "授权范围已变化，请重新核对。"
		return
	}
	if job := s.aiWork.jobs[p.scope]; job != nil {
		v.err = "本窗口已有此属性的分析在执行，请到本站运行查看。"
		return
	}
	opts, err := s.teamProfileOptions()
	if err != nil {
		v.err = "无法复核当前模型配置，未调用模型。"
		return
	}
	for i := range aiRoleChoices(v.req.Engine) {
		id := d.routes[i]
		at := slices.IndexFunc(d.profiles, func(opt teamProfileOption) bool { return opt.ID == id })
		if at < 0 || !slices.Contains(opts, d.profiles[at]) {
			v.err = "已选配置被移除或修改。请关闭后重新配置并确认。"
			return
		}
	}
	store, err := s.teamRecords()
	if err != nil || store == nil {
		v.err = "本机运行记录库不可用，未调用模型。"
		if err != nil {
			v.err += " " + err.Error()
		}
		return
	}
	fingerprint, fpErr := aicfg.RoleSettingsFingerprint()
	if fpErr != nil || fingerprint != v.roleFingerprint {
		v.err = "角色设置已变化，请关闭后重新核对本次调用。"
		return
	}
	req := v.req
	req.Confirmed = true
	runner := s.teamRunner(req, c.Invalidate)
	if runner == nil {
		v.err = "未接入已授权的模型执行器，未开始分析。"
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	job := &aiRunJob{started: make(chan string, 1), done: make(chan aiRunEnd, 1), cancel: cancel}
	if s.aiWork.jobs == nil {
		s.aiWork.jobs = map[seoteam.Scope]*aiRunJob{}
	}
	s.aiWork.jobs[p.scope] = job
	s.closeAction()
	d.clearPreview()
	p.view, p.notice = "launch", ""
	go func() {
		defer cancel()
		run, err := store.StartTracked(ctx, req, runner, func(id string) { job.started <- id; c.Invalidate() })
		job.done <- aiRunEnd{run, err}
		c.Invalidate()
	}()
}

func (s *Shell) drainAIJobs() {
	p := &s.aiWork.aiWorkspacePage
	for scope, job := range s.aiWork.jobs {
		if job.id == "" {
			select {
			case job.id = <-job.started:
				if p.view == "launch" && p.scope == scope {
					s.openAIRun(seoteam.Run{ID: job.id, Scope: scope})
				} else if p.view == "" {
					s.resetAIRead()
				}
			default:
			}
		}
		select {
		case end := <-job.done:
			delete(s.aiWork.jobs, scope)
			job.cancel()
			if p.view == "launch" && p.scope == scope {
				if end.run.ID != "" && end.run.Scope == scope {
					s.openAIRun(end.run)
				} else {
					p.view = "prepare"
					p.notice = "未能创建运行。"
					if end.err != nil {
						p.notice += " " + end.err.Error()
					}
				}
			} else if p.view == "" || (p.view == "run" && p.scope == scope && p.runID == end.run.ID) {
				s.resetAIRead()
			}
		default:
		}
	}
}

func (s *Shell) renderAICancel(c *ui.Context, job *aiRunJob) {
	if job == nil {
		return
	}
	if job.stopping {
		aiNote(c, "已请求取消，等待引擎记录结果。已发送的调用可能产生费用。")
		return
	}
	if ui.Button(c, "取消本次分析").Clicked() {
		job.stopping = true
		job.cancel()
	}
	aiNote(c, "离开页面不会取消运行。")
}
