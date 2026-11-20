package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/docbase"
	"mygo-seo/internal/research"
	"mygo-seo/internal/researchdata"
)

// loadResearchPlanner 是 AI 方案的测试接缝；默认使用本机 AI 配置。
var loadResearchPlanner = func() (docbase.AIProvider, error) { return loadAIProvider() }

type researchPlanResult struct {
	Plan aiResearchPlan
	Raw  string
	Err  string
}

type aiResearchPlan struct {
	Actions   []string `json:"actions"`
	Keywords  []string `json:"keywords"`
	Country   string   `json:"country"`
	Device    string   `json:"device"`
	Rationale string   `json:"rationale"`
}

func (s *Shell) renderResearchPlanDrawer(c *ui.Context, t *ui.Theme, site Site) {
	if !s.actionOpen(researchPlanAction) {
		return
	}
	s.drainResearchPlan(c, site)
	s.renderAction(c, actionSpec{ID: researchPlanAction, Title: "AI 研究方案", Drawer: true, CloseLabel: "取消"}, func() {
		ui.Text(c, "告诉 AI 你想研究什么。AI 只生成方案，不执行 DataForSEO；你确认费用后才会运行。").FontSize(13).TextColor(t.TextMuted)
		formField(c, t, "研究目标", func() {
			ui.TextArea(c, &s.research.planGoal).FillWidth().Height(90).FontSize(14).
				Label("研究目标").Placeholder("例如：找 CRM 相关关键词和竞品，顺便看竞品外链")
		})
		if s.research.planRunning {
			ui.Text(c, "AI 正在生成方案，不会调用 DataForSEO。").FontSize(12).TextColor(t.Accent)
		}
		if s.research.planErr != "" {
			settingsNote(c, s.research.planErr, t.Danger)
		}
		settingsNote(c, "AI 只接收当前对象域名和这段目标，不接收原始 GSC/GA4 行。", t.TextMuted)
	}, func() {
		disabled := s.research.planRunning || strings.TrimSpace(s.research.planGoal) == ""
		if ui.PrimaryButton(c, "生成研究方案").Disabled(disabled).Clicked() {
			s.startResearchPlan(c, site)
		}
	})
}

func (s *Shell) startResearchPlan(c *ui.Context, site Site) {
	if s.research.planRunning {
		return
	}
	goal := strings.TrimSpace(s.research.planGoal)
	if goal == "" {
		return
	}
	s.research.planRunning = true
	s.research.planErr = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		plan, raw, err := generateResearchPlan(ctx, site, goal)
		result := researchPlanResult{Plan: plan, Raw: raw}
		if err != nil {
			result.Err = err.Error()
		}
		s.research.planResults <- result
		c.Invalidate()
	}()
}

// drainResearchPlan 只在界面线程应用后台模型结果，避免跨 goroutine 写界面状态。
func (s *Shell) drainResearchPlan(c *ui.Context, site Site) {
	select {
	case result := <-s.research.planResults:
		s.research.planRunning = false
		if result.Err != "" {
			s.research.planErr = result.Err
			return
		}
		plan := result.Plan
		s.research.batchTarget = researchdata.DefaultTarget(site.Key)
		s.research.batchKeywords = strings.Join(plan.Keywords, "\n")
		s.research.batchCountry = plan.Country
		s.research.batchDevice = plan.Device
		s.research.batchPlanJSON = result.Raw
		s.research.batchPlanNote = plan.Rationale
		s.research.batchExtra = nil
		s.research.batchConfirm = false
		s.research.batchSemantic = false
		s.research.batchErr = ""
		s.research.batchResult = researchdata.Batch{}
		s.research.hubPreset = "ai"
		s.research.batchChecks = make(map[string]*ui.CheckState, len(researchBatchOptions))
		for _, option := range researchBatchOptions {
			state := ui.CheckOff
			if slices.Contains(plan.Actions, option.ID) {
				state = ui.CheckOn
			}
			s.research.batchChecks[option.ID] = &state
		}
		s.closeAction()
		s.openAction(researchBatchAction)
	default:
	}
}

func generateResearchPlan(ctx context.Context, site Site, goal string) (aiResearchPlan, string, error) {
	provider, err := loadResearchPlanner()
	if err != nil {
		return aiResearchPlan{}, "", fmt.Errorf("读取 AI 配置失败：%w", err)
	}
	if provider == nil || !provider.ChatReady() {
		return aiResearchPlan{}, "", fmt.Errorf("未配置对话模型，无法生成方案；可以改用手动选择")
	}
	system := strings.Join([]string{
		"你是 SEO 研究方案助手。只输出一个 JSON 对象，不要 Markdown、不要解释。",
		"可选动作 ID 只能是：keyword_ideas, keyword_metrics, serp, keyword_competitors, ranked_keywords, competitors, backlinks, top_pages, pages_by_backlinks, mentions, ai_answers, serp_overlap。",
		"JSON 格式：{\"actions\":[\"动作 ID\"],\"keywords\":[\"方向或种子词\"],\"country\":\"us\",\"device\":\"desktop\",\"rationale\":\"一句中文理由\"}。",
		"最多选择 5 个动作；keywords 最多 5 个；不要编造搜索量、KD、排名或费用；不要声称已经执行任何工具。",
		"用户目标：" + goal + "。研究对象域名：" + researchdata.DefaultTarget(site.Key) + "。",
		"如果要看竞品外链或竞品关键词，先选择 keyword_competitors，再从结果里选择竞品；不要编造竞品域名。",
	}, "\n")
	reply, err := provider.Chat(ctx, system, "请生成研究方案 JSON。")
	if err != nil {
		return aiResearchPlan{}, "", fmt.Errorf("AI 生成方案失败：%w", err)
	}
	plan, err := parseResearchPlan(reply)
	if err != nil {
		return aiResearchPlan{}, "", err
	}
	raw, _ := json.Marshal(plan)
	return plan, string(raw), nil
}

func parseResearchPlan(reply string) (aiResearchPlan, error) {
	text := strings.TrimSpace(reply)
	if start, end := strings.Index(text, "{"), strings.LastIndex(text, "}"); start >= 0 && end > start {
		text = text[start : end+1]
	}
	var plan aiResearchPlan
	if err := json.Unmarshal([]byte(text), &plan); err != nil {
		return aiResearchPlan{}, fmt.Errorf("AI 返回的方案不是可解析的 JSON；可以改用手动选择")
	}
	allowed := make(map[string]bool, len(researchBatchOptions))
	for _, option := range researchBatchOptions {
		allowed[option.ID] = true
	}
	actions := make([]string, 0, len(plan.Actions))
	seen := make(map[string]bool)
	for _, action := range plan.Actions {
		action = strings.TrimSpace(action)
		if allowed[action] && !seen[action] {
			seen[action] = true
			actions = append(actions, action)
		}
	}
	if len(actions) == 0 {
		return aiResearchPlan{}, fmt.Errorf("AI 没有返回可运行的动作；可以改用手动选择")
	}
	if len(actions) > 5 {
		actions = actions[:5]
	}
	keywords := make([]string, 0, len(plan.Keywords))
	keywordSeen := make(map[string]bool)
	for _, keyword := range plan.Keywords {
		keyword = strings.TrimSpace(keyword)
		if keyword == "" || keywordSeen[strings.ToLower(keyword)] {
			continue
		}
		keywordSeen[strings.ToLower(keyword)] = true
		keywords = append(keywords, keyword)
		if len(keywords) >= 5 {
			break
		}
	}
	country := strings.ToLower(strings.TrimSpace(plan.Country))
	if !researchCountryExists(country) {
		country = "us"
	}
	device := strings.ToLower(strings.TrimSpace(plan.Device))
	if device != research.DeviceMobile {
		device = research.DeviceDesktop
	}
	if len(keywords) == 0 && planNeedsKeywords(actions) {
		return aiResearchPlan{}, fmt.Errorf("AI 方案还缺少关键词或方向，请补充后重试")
	}
	plan.Actions, plan.Keywords, plan.Country, plan.Device = actions, keywords, country, device
	plan.Rationale = clipText(plan.Rationale, 300)
	return plan, nil
}

func planNeedsKeywords(actions []string) bool {
	for _, id := range actions {
		if option, ok := researchBatchOptionByID(id); ok && option.NeedsKeywords {
			return true
		}
	}
	return false
}

func researchCountryExists(code string) bool {
	for _, option := range researchCountryOptions {
		if option.Code == code {
			return true
		}
	}
	return false
}
