package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/seoteam"
)

func aiStatusLabel(status string) string {
	labels := map[string]string{"running": "执行中", "completed": "已完成", "partial": "部分完成", "failed": "失败", "canceled": "已取消", "timeout": "超时", "interrupted": "上次执行中断", "skipped": "未调用", "waiting": "等待"}
	if label := labels[status]; label != "" {
		return label
	}
	return "状态未识别：" + status
}

func aiRole(role string) string {
	labels := map[string]string{"workflow": "主会话", "search": "搜索分析员", "technical": "技术分析员", "review": "独立复核员", "single": "单模型分析员"}
	if label := labels[role]; label != "" {
		return label
	}
	return role
}

func aiToken(n *int) string {
	if n == nil {
		return "未提供"
	}
	return strconv.Itoa(*n)
}
func aiTime(t time.Time) string {
	if t.IsZero() {
		return "未记录"
	}
	return t.Local().Format(time.DateTime)
}
func aiEnd(t *time.Time) string {
	if t == nil {
		return "未记录"
	}
	return aiTime(*t)
}

func (s *Shell) renderAIRun(c *ui.Context, d *seoteam.Detail) {
	p := &s.aiWork.aiWorkspacePage
	r := d.Run
	sectionHeading(c, c.Theme(), aiTemplateLabel(r.Template), aiStatusLabel(r.Status))
	aiNote(c, aiScopeLabel(r.Scope)+" · "+r.ID)
	var models []string
	valid := 0
	for _, e := range d.Events {
		if e.Kind == "call" && e.Status == "completed" {
			valid++
		}
		if e.Model != "" && !slices.Contains(models, e.Model) {
			models = append(models, e.Model)
		}
	}
	aiNote(c, fmt.Sprintf("%s · 调用尝试 %d / 已准许 %d 次 · 已校验回复 %d 次 · 实付金额未提供", aiEngineLabel(r.Engine), r.CallCount, r.MaxCalls, valid))
	if len(models) > 0 {
		aiNote(c, "已返回的实际模型："+strings.Join(models, "、"))
	}
	if r.Status == "interrupted" {
		aiNote(c, "这次运行没有正常收尾；结束时间和缺失结果未知。重启只读取记录，不会补跑或扣费。")
	}
	if r.Status == "running" {
		if job := s.aiWork.jobs[r.Scope]; job != nil && job.id == r.ID {
			s.renderAICancel(c, job)
		} else {
			aiNote(c, "只有运行记录，本窗口没有该调用的取消句柄；不会重复启动。")
		}
	}
	aiNote(c, p.notice)
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		for _, tab := range []string{"会话", "任务板", "依赖链", "SEO 发现", "报告"} {
			b := ui.Button(c, tab).Label("查看" + tab)
			if p.tab == tab {
				b.Background(c.Theme().Accent.Alpha(.10)).TextColor(c.Theme().Accent)
			}
			if b.Clicked() {
				p.tab, p.page, p.showPayload = tab, 0, false
			}
		}
	})
	switch p.tab {
	case "任务板":
		s.renderAITasks(c, d)
	case "依赖链":
		s.renderAIGraph(c, d)
	case "SEO 发现":
		s.renderAIFindings(c, p.data.results, false)
	case "报告":
		s.renderAIReport(c, d)
	default:
		s.renderAIConversation(c, d)
	}
}

// 只解析引擎落账的封闭结构。未写入的模型响应、推理和成员任务均不补造。
type aiItem struct {
	ID, Kind, Point, Decision, Priority string
	EvidenceIDs                         []string `json:"evidence_ids"`
}
type aiMemberInput struct {
	Question   string
	Evidence   []struct{ ID, Kind, Summary string }
	Candidates []aiItem
}

func aiOutput(e seoteam.Event) []aiItem {
	var out []aiItem
	if json.Unmarshal([]byte(e.Output), &out) != nil {
		return nil
	}
	return out
}

func aiInput(e seoteam.Event) aiMemberInput {
	var in aiMemberInput
	_ = json.Unmarshal([]byte(e.User), &in)
	return in
}

// 追问只允许复用同一成员实际收到的证据；有缺项、重复或归属/摘要不一致则不提供此入口。
func aiMemberEvidence(d *seoteam.Detail, e seoteam.Event) []seoteam.Evidence {
	var refs []seoteam.Evidence
	for _, in := range aiInput(e).Evidence {
		i := slices.IndexFunc(d.Evidence, func(ref seoteam.Evidence) bool {
			return ref.ID == in.ID && ref.Kind == in.Kind && ref.Summary == in.Summary && ref.Scope == d.Run.Scope
		})
		if i < 0 || slices.Contains(refs, d.Evidence[i]) {
			return nil
		}
		refs = append(refs, d.Evidence[i])
	}
	return refs
}

func aiEvent(d *seoteam.Detail, id string) (seoteam.Event, bool) {
	for _, e := range d.Events {
		if e.ID == id {
			return e, true
		}
	}
	return seoteam.Event{}, false
}

func (s *Shell) renderAIConversation(c *ui.Context, d *seoteam.Detail) {
	p := &s.aiWork.aiWorkspacePage
	if len(d.Events) == 0 {
		aiNote(c, "没有已记录的会话或成员事件。")
		return
	}
	choose := func(id string) { p.member, p.showPayload = id, false }
	display := func() {
		if e, ok := aiEvent(d, p.member); ok && e.Kind == "call" {
			refs := aiMemberEvidence(d, e)
			if ui.Button(c, "基于本次证据追问").Disabled(len(refs) == 0 || d.Run.Status == "running").Clicked() {
				if _, allowed := s.aiSite(d.Run.Scope); allowed && p.scope == d.Run.Scope && p.runID == d.Run.ID {
					s.leaveAIWorkspace()
					*p = aiWorkspacePage{view: "prepare", scope: d.Run.Scope, filter: d.Run.Scope, kind: "followup", target: d.Run.ID, member: aiRole(e.Role), followEvidence: refs}
					s.openAIConfig()
				}
				return
			}
			switch {
			case d.Run.Status == "running":
				aiNote(c, "本次运行尚未结束，暂不创建追问。")
			case len(refs) == 0:
				aiNote(c, "没有能与本次运行快照核对的成员输入证据，不能据此追问。")
			default:
				aiNote(c, "追问会新建单次分析，重新选择模型并确认费用；不会续跑这段历史会话。")
			}
			s.renderAIEvent(c, d, e)
			return
		}
		uiCard(c, c.Theme(), func() {
			sectionHeading(c, c.Theme(), "主会话", "公开执行记录")
			aiNote(c, "分析问题："+d.Run.Question)
			aiNote(c, "建立时间："+aiTime(d.Run.StartedAt)+" · 结束时间："+aiEnd(d.Run.EndedAt))
			for _, e := range d.Events {
				aiNote(c, aiRole(e.Role)+" · "+aiStatusLabel(e.Status)+" · "+e.Summary)
			}
			if len(d.Evidence) == 0 {
				aiNote(c, "此运行没有已保存的输入证据。")
			}
		})
	}
	if compactLayout(c) {
		labels := []string{"主会话"}
		ids := []string{""}
		selected := labels[0]
		for _, e := range d.Events {
			if e.Kind == "call" {
				label := aiRole(e.Role) + " · " + e.ID
				labels = append(labels, label)
				ids = append(ids, e.ID)
				if p.member == e.ID {
					selected = label
				}
			}
		}
		formField(c, c.Theme(), "选择成员会话", func() {
			if ui.Select(c, &selected, labels).FillWidth().Label("选择成员会话").Changed() {
				if i := slices.Index(labels, selected); i >= 0 {
					choose(ids[i])
				}
			}
		})
		display()
		return
	}
	ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Width(174).Gap(6).Children(func() {
			if ui.Button(c, "主会话").Clicked() {
				choose("")
			}
			for _, e := range d.Events {
				if e.Kind == "call" {
					if ui.Button(c, aiRole(e.Role)).Label("打开成员会话 " + e.ID).Clicked() {
						choose(e.ID)
					}
				}
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Children(display)
	})
}

func aiDecision(decision string) string {
	return map[string]string{"accept": "认可", "reject": "不采纳", "conflict": "有冲突", "insufficient": "证据不足"}[decision]
}

func (s *Shell) renderAIEvent(c *ui.Context, d *seoteam.Detail, e seoteam.Event) {
	uiCard(c, c.Theme(), func() {
		sectionHeading(c, c.Theme(), aiRole(e.Role), aiStatusLabel(e.Status))
		aiNote(c, "任务编号："+e.ID+" · 开始："+aiTime(e.StartedAt)+" · 结束："+aiEnd(e.EndedAt))
		aiNote(c, e.Summary)
		if e.Kind != "call" {
			return
		}
		model := e.Model
		if model == "" {
			model = "未提供"
		}
		aiNote(c, "获准配置："+e.Profile+" · 实际模型："+model)
		aiNote(c, "输入 tokens："+aiToken(e.InputTokens)+" · 输出 tokens："+aiToken(e.OutputTokens))
		in := aiInput(e)
		aiNote(c, "成员任务："+in.Question)
		if len(in.Candidates) > 0 {
			var ids []string
			for _, candidate := range in.Candidates {
				ids = append(ids, candidate.ID)
			}
			aiNote(c, "收到候选交接："+strings.Join(ids, "、"))
		}
		for _, ref := range in.Evidence {
			s.renderAIRef(c, d, ref.ID, "输入 "+e.ID)
		}
		sectionHeading(c, c.Theme(), "成员公开回复", "")
		if e.Output == "" {
			aiNote(c, "没有已校验的回复，不补写模型思考或结论。")
		} else {
			out := aiOutput(e)
			if len(out) == 0 {
				aiNote(c, "已返回，没有结构化项目。")
			}
			for _, item := range out {
				if item.Decision != "" {
					aiNote(c, item.ID+" · 复核："+aiDecision(item.Decision))
				} else {
					aiNote(c, item.ID+" · "+aiKind(item.Kind)+" · "+aiPoint(item.Point))
				}
				for _, id := range item.EvidenceIDs {
					s.renderAIRef(c, d, id, "成员结果 "+e.ID+" "+item.ID)
				}
			}
		}
		var tools []seoteam.Event
		for _, tool := range d.Events {
			if tool.Kind == "tool" && tool.ParentID == e.ID {
				tools = append(tools, tool)
			}
		}
		if len(tools) > 0 {
			sectionHeading(c, c.Theme(), "只读工具调用", fmt.Sprintf("%d 次", len(tools)))
			for _, tool := range tools {
				aiNote(c, tool.Summary+" · "+aiStatusLabel(tool.Status))
				if tool.Output != "" {
					aiNote(c, tool.Output)
				}
			}
		}
		ui.Collapsible(c, "查看实际提示与已校验的结构化回复", &s.aiWork.showPayload, func() {
			aiNote(c, "实际系统提示："+e.System)
			aiNote(c, "实际成员输入："+e.User)
			aiNote(c, "已校验输出："+e.Output)
		})
	})
}

func (s *Shell) renderAITasks(c *ui.Context, d *seoteam.Detail) {
	if len(d.Events) == 0 {
		aiNote(c, "没有已记录的任务。")
		return
	}
	links := aiEdges(d.Events)
	uiCard(c, c.Theme(), func() {
		sectionHeading(c, c.Theme(), "已记录的任务", "不预填未执行步骤")
		for _, e := range d.Events {
			ui.Text(c, aiRole(e.Role)+" · "+aiStatusLabel(e.Status)).FontWeight(600)
			aiNote(c, "负责人："+aiRole(e.Role)+" · 任务："+e.ID)
			for _, link := range links {
				if link.to == e.ID {
					aiNote(c, link.kind+"："+link.from)
				}
			}
			aiNote(c, e.Summary)
			if ui.Button(c, "查看任务记录").Label("查看任务记录 " + e.ID).Clicked() {
				s.aiWork.tab, s.aiWork.member, s.aiWork.showPayload = "会话", e.ID, false
			}
			ui.Divider(c)
		}
	})
}

func (s *Shell) renderAIReport(c *ui.Context, d *seoteam.Detail) {
	uiCard(c, c.Theme(), func() {
		sectionHeading(c, c.Theme(), "分析报告", aiEngineLabel(d.Run.Engine))
		aiNote(c, d.Run.Question)
		if d.Run.Report == "" {
			aiNote(c, "此运行尚无已保存报告。")
			return
		}
		ui.Text(c, d.Run.Report).FillWidth().MinWidth(0).FontSize(14)
		if !slices.ContainsFunc(d.Evidence, func(e seoteam.Evidence) bool { return e.Kind == "audit" }) {
			aiNote(c, "技术体检：本次没有引用体检证据，标为未检查；不表示该站没有问题。")
		}
		if len(d.Evidence) == 0 {
			aiNote(c, "没有可回看的输入证据。")
			return
		}
		sectionHeading(c, c.Theme(), "成员结果与证据", "")
		for _, f := range d.Findings {
			aiNote(c, aiRole(f.Role)+" · "+f.ID+" · "+f.Title)
			if ui.Button(c, "查看这条发现").Label("查看发现 " + f.ID).Clicked() {
				s.aiWork.tab, s.aiWork.find, s.aiWork.page = "SEO 发现", aiFindingFilter{query: f.ID}, 0
			}
			for _, id := range f.EvidenceIDs {
				s.renderAIRef(c, d, id, "报告 "+f.ID)
			}
		}
		// 保留没有获复核认可的具体候选，不把成员分歧改写成事实。
		for _, event := range d.Events {
			if event.Role != "review" {
				continue
			}
			candidates := aiInput(event).Candidates
			for _, v := range aiOutput(event) {
				if v.Decision == "" || v.Decision == "accept" {
					continue
				}
				for _, candidate := range candidates {
					if candidate.ID != v.ID {
						continue
					}
					aiNote(c, "复核分歧："+candidate.ID+" · "+aiPoint(candidate.Point)+" · "+aiDecision(v.Decision))
					for _, id := range candidate.EvidenceIDs {
						s.renderAIRef(c, d, id, "复核 "+candidate.ID)
					}
				}
			}
		}
		if len(d.Findings) == 0 {
			aiNote(c, "没有入选报告的发现。以下仅为输入摘要，不等于已复核结论。")
		}
		for _, e := range d.Evidence {
			s.renderAIRef(c, d, e.ID, "运行输入")
		}
	})
}

// 跳转只在受权的本站工作区内解析；没有来源的历史引用不能伪装成可定位链接。
func (s *Shell) renderAIRef(c *ui.Context, d *seoteam.Detail, id, where string) {
	for _, e := range d.Evidence {
		if e.ID != id || e.Scope != d.Run.Scope {
			continue
		}
		aiNote(c, "证据 "+e.ID+" · "+e.Kind+" · "+e.Summary)
		if e.Target == "" {
			aiNote(c, "只保存了汇总值，没有可定位的原记录。")
			return
		}
		if site, ok := s.aiSite(e.Scope); ok {
			if ui.Button(c, "定位原记录").Label("定位证据 " + where + " " + e.ID).Clicked() {
				s.openAIEvidence(site, e)
			}
		}
		return
	}
	aiNote(c, "引用 "+id+" 缺少同范围证据，无法定位。")
}
