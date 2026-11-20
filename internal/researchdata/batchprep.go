package researchdata

import (
	"fmt"
	"strings"

	"mygo-seo/internal/research"
)

// BatchDraft 是用户在确认费用前提交的研究方案草稿。
type BatchDraft struct {
	Title       string
	Target      string
	Keywords    []string
	Competitors []string
	Country     string
	Language    string
	Device      string
	Depth       int
	Limit       int
	Actions     []BatchAction
	PlanJSON    string
	Confirmed   bool
	Semantic    bool
}

// PreparedAction 是一个已通过参数校验的动作；Problem 非空时不能运行。
type PreparedAction struct {
	Action   BatchAction
	Request  research.Request
	Spec     research.ActionSpec
	Label    string
	Estimate string
	Problem  string
	Notes    []string
}

// BatchPreview 是一次确认界面的完整预览；不发起网络请求。
type BatchPreview struct {
	Items    []PreparedAction
	Estimate string
	Unknown  bool
	Notes    []string
}

// PrepareBatch 逐项复用单动作规范化与费用估算；不会因单项错误而静默丢弃。
func PrepareBatch(scope Scope, draft BatchDraft) (BatchPreview, error) {
	if !scope.Valid() {
		return BatchPreview{}, fmt.Errorf("研究方案缺少工作区或站点")
	}
	if len(draft.Actions) == 0 {
		return BatchPreview{}, fmt.Errorf("请选择至少一个研究动作")
	}
	preview := BatchPreview{Items: make([]PreparedAction, 0, len(draft.Actions))}
	estimate := ""
	unknown := false
	for _, action := range draft.Actions {
		item := PreparedAction{Action: action}
		view, ok := View(action.Action)
		if !ok {
			item.Problem = "未知研究动作：" + action.Action
			preview.Items = append(preview.Items, item)
			continue
		}
		item.Label = view.Label
		if action.View == "keyword_competitors" {
			item.Label = "关键词竞品"
		}
		target := strings.TrimSpace(action.Target)
		if target == "" {
			target = strings.TrimSpace(draft.Target)
		}
		keywords := action.Keywords
		if len(keywords) == 0 {
			keywords = draft.Keywords
		}
		competitors := action.Competitors
		if len(competitors) == 0 {
			competitors = draft.Competitors
		}
		allowExternal := action.AllowExternal || action.External
		if action.External {
			item.Label = externalLabel(view.Label, target)
		}
		req, spec, cost, err := Prepare(scope, Input{
			Action: action.Action, View: action.View, Keywords: keywords, Target: target,
			Country: draft.Country, Language: draft.Language, Device: draft.Device,
			Depth: draft.Depth, Limit: draft.Limit, Competitors: competitors,
			AllowExternal: allowExternal,
		})
		if err != nil {
			item.Problem = err.Error()
			preview.Items = append(preview.Items, item)
			continue
		}
		item.Request, item.Spec, item.Estimate = req, spec, cost
		preview.Items = append(preview.Items, item)
		if cost == "" {
			unknown = true
			continue
		}
		if estimate == "" {
			estimate = cost
			continue
		}
		sum, addErr := research.AddAmount(estimate, cost)
		if addErr != nil {
			unknown = true
			continue
		}
		estimate = sum
	}
	preview.Estimate, preview.Unknown = estimate, unknown
	if unknown {
		preview.Notes = append(preview.Notes, "部分动作费用无法预估，以提供方返回为准")
	}
	return preview, nil
}

// Problems 返回不能运行的动作数；界面据此禁用确认按钮。
func (p BatchPreview) Problems() int {
	count := 0
	for _, item := range p.Items {
		if item.Problem != "" {
			count++
		}
	}
	return count
}

// ValidActions 返回已通过校验的动作，顺序与用户勾选一致。
func (p BatchPreview) ValidActions() []PreparedAction {
	out := make([]PreparedAction, 0, len(p.Items))
	for _, item := range p.Items {
		if item.Problem == "" {
			out = append(out, item)
		}
	}
	return out
}

func externalLabel(label, target string) string {
	target = strings.TrimSpace(target)
	if target == "" {
		return label + " · 竞品"
	}
	return label + " · " + target
}
