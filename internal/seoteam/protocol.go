package seoteam

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
)

// 只让模型选择公开观点和本次引用；私有推理、任意文字、执行指令和供应商状态均不属于协议。
const analysisRules = `你是原生 SEO 分析员，不是执行代理。仅分析用户消息内已授权的聚合证据。不要调用工具、访问链接、发出命令、写 SQL、猜测指标或写出思维过程。只返回 JSON：{"findings":[{"kind":"fact","point":"observed","evidence_ids":["输入中的编号"]}]}。最多 8 项。fact 仅能用 observed，引用一条输入证据；假设用 hypothesis，建议用 recommendation，这两类 point 可为 check_trend、check_coverage、check_engagement、check_followup 或 insufficient。没有证据不能写事实。可选 priority 只表示模型建议的跟进优先级，只能为 high、medium 或 low；没有依据则省略，不作事实或执行状态。编号必须来自当前上下文，不得返回其他字段。`

const reviewRules = `你是独立 SEO 复核员，未参与分析。只根据所给最少聚合摘要与结构化候选逐项核对，不使用工具，不输出思维过程。只返回 JSON：{"reviews":[{"id":"候选编号","decision":"accept"}]}。每个候选恰好出现一次。decision 只可为 accept、reject、conflict、insufficient。不一致的事实选 conflict，无充分证据选 insufficient；不要增造发现、引用、执行状态或用量。`

// RoleSystemPrompt 组合角色附加提示与代码固定的 JSON 协议；协议始终排在最后。
func RoleSystemPrompt(role, extra string) string {
	label := roleLabel[role]
	if label == "" {
		label = role
	}
	rules := analysisRules
	if role == "review" {
		rules = reviewRules
	}
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return "角色：" + label + "。" + rules
	}
	return "角色：" + label + "。\n" + extra + "\n" + rules
}

// RenderRolePrompt 替换用户提示词中的简单变量；未知占位符原样保留。
func RenderRolePrompt(text string, vars map[string]string) string {
	for _, key := range []string{"site", "template", "question", "days", "role"} {
		if value, ok := vars[key]; ok {
			text = strings.ReplaceAll(text, "{{"+key+"}}", value)
		}
	}
	return strings.TrimSpace(text)
}

type brief struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
}

type proposal struct {
	Kind     string         `json:"kind"`
	Point    string         `json:"point"`
	Refs     []string       `json:"evidence_ids"`
	Priority followPriority `json:"priority,omitempty"`
}

// 未出现的优先级保留零值；显式传来的 null、空串和其他任意标签都不接受。
type followPriority string

func (p *followPriority) UnmarshalJSON(data []byte) error {
	var v string
	if json.Unmarshal(data, &v) != nil || (v != "high" && v != "medium" && v != "low") {
		return errors.New("无效的建议优先级")
	}
	*p = followPriority(v)
	return nil
}

type candidate struct {
	ID string `json:"id"`
	proposal
}

type verdict struct {
	ID       string `json:"id"`
	Decision string `json:"decision"`
}

var pointTitle = map[string]string{
	"observed":         "已记录的聚合指标",
	"check_trend":      "核对搜索表现趋势",
	"check_coverage":   "复核技术检查覆盖范围",
	"check_engagement": "复核访问与互动指标",
	"check_followup":   "跟进已有检查与待办",
	"insufficient":     "补充同范围的聚合证据",
}

func roleEvidence(role string, all []Evidence) []brief {
	out := []brief{}
	for _, e := range all {
		search := e.Kind == "gsc" || e.Kind == "ga4" || e.Kind == "rank"
		if role == "search" && !search || role == "technical" && search {
			continue
		}
		out = append(out, brief{ID: e.ID, Kind: e.Kind, Summary: e.Summary})
	}
	return out
}

func message(req Request, evidence []brief, candidates []candidate) string {
	// 外发投影无工作区 ID、属性地址、Target、私有轨迹或前一模型的公开对话全文。
	b, _ := json.Marshal(struct {
		Template   string      `json:"template,omitempty"`
		Question   string      `json:"question,omitempty"`
		Evidence   []brief     `json:"evidence"`
		Candidates []candidate `json:"candidates,omitempty"`
	}{req.Template, req.Question, evidence, candidates})
	return string(b)
}

func decodeOnly(text string, value any) error {
	// v2 严格区分大小写并拒绝重复键，不能以后一个合法引用覆盖前一个越界引用。
	if len(text) > 24*1024 || json.Unmarshal([]byte(text), value, json.RejectUnknownMembers(true)) != nil {
		return errors.New("未返回约定的结构化 JSON")
	}
	return nil
}

func analyze(text, role, prefix string, input []brief) ([]candidate, error) {
	var reply struct {
		Findings []proposal `json:"findings"`
	}
	if err := decodeOnly(text, &reply); err != nil || reply.Findings == nil || len(reply.Findings) > 8 {
		return nil, errors.New("分析结果格式无效；未保存原始回复")
	}
	allowed := make(map[string]bool)
	for _, b := range input {
		allowed[b.ID] = true
	}
	out := make([]candidate, 0, len(reply.Findings))
	if prefix == "" {
		prefix = "S"
		if role == "technical" {
			prefix = "T"
		}
	}
	for i, p := range reply.Findings {
		if _, ok := pointTitle[p.Point]; !ok || p.Refs == nil || len(p.Refs) > len(input) {
			return nil, errors.New("观点或引用字段无效；未接纳该分析输出")
		}
		seen := make(map[string]bool)
		for _, id := range p.Refs {
			if !allowed[id] || seen[id] {
				return nil, errors.New("引用冲突：证据编号未知、越出角色输入或重复")
			}
			seen[id] = true
		}
		switch p.Kind {
		case "fact":
			if p.Point != "observed" || len(p.Refs) != 1 {
				return nil, errors.New("事实必须对应一条本次输入的聚合证据")
			}
		case "hypothesis", "recommendation":
			if p.Point == "observed" {
				return nil, errors.New("假设或建议不能包装为已观察事实")
			}
		default:
			return nil, errors.New("未知发现分类")
		}
		out = append(out, candidate{ID: fmt.Sprintf("%s%d", prefix, i+1), proposal: p})
	}
	return out, nil
}

func review(text string, candidates []candidate) ([]verdict, error) {
	var reply struct {
		Reviews []verdict `json:"reviews"`
	}
	if err := decodeOnly(text, &reply); err != nil || reply.Reviews == nil || len(reply.Reviews) != len(candidates) {
		return nil, errors.New("复核输出未按协议逐项覆盖候选；未采信")
	}
	pending := make(map[string]bool)
	for _, c := range candidates {
		pending[c.ID] = true
	}
	for _, v := range reply.Reviews {
		if !pending[v.ID] {
			return nil, errors.New("复核引用未知或重复的候选；未采信")
		}
		delete(pending, v.ID)
		switch v.Decision {
		case "accept", "reject", "conflict", "insufficient":
		default:
			return nil, errors.New("复核决策无效；未采信")
		}
	}
	return reply.Reviews, nil
}

// materialize 仅从公开短语和已批准摘要组装可回放文字，杜绝持久化模型任意文本。
func materialize(c candidate, role string, facts map[string]Evidence, accepted bool) Finding {
	f := Finding{ID: c.ID, Role: role, Kind: c.Kind, Title: pointTitle[c.Point], EvidenceIDs: c.Refs, State: "open"}
	if !accepted {
		f.Kind, f.Title, f.Summary = "hypothesis", "待核对的候选", "复核未完成、证据冲突或证据不足；不作为事实。"
	} else if f.Kind == "fact" {
		e := facts[c.Refs[0]]
		f.Summary = e.Kind + "：" + e.Summary
	} else if len(c.Refs) == 0 {
		f.Summary = "未附证据，仅作为下一步核查方向。"
	} else {
		f.Summary = "根据所引聚合证据提出核查方向，不作为已证实事实。"
	}
	return f
}
