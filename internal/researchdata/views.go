package researchdata

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"mygo-seo/internal/research"
)

// Column 是结果表格的一列；Key 对应提供方行的字段名。
type Column struct {
	Key   string
	Label string
	Width float32
}

// Metric 是可做数值对比的字段。
type Metric struct {
	Key   string
	Label string
}

// ActionView 描述一个研究动作的展示与对比口径。
type ActionView struct {
	Action      string
	Label       string
	Description string
	Group       string
	Columns     []Column
	Metrics     []Metric
}

// 分组顺序固定，界面按此渲染。
var researchGroups = []string{"关键词与 SERP", "竞品与外链", "AI 与索引"}

var actionViews = map[string]ActionView{
	research.ActionKeywordMetrics: {
		Action: research.ActionKeywordMetrics, Label: "关键词指标", Group: "关键词与 SERP",
		Description: "搜索量、难度、CPC 与搜索意图；搜索量未知显示未知，不当作 0。",
		Columns:     []Column{{"keyword", "关键词", 2.4}, {"search_volume", "搜索量", 1}, {"keyword_difficulty", "难度", 1}, {"cpc", "CPC", 1}, {"main_intent", "意图", 1}},
		Metrics:     []Metric{{"search_volume", "搜索量"}, {"keyword_difficulty", "难度"}, {"cpc", "CPC"}},
	},
	research.ActionRankedKeywords: {
		Action: research.ActionRankedKeywords, Label: "网址已有的关键词", Group: "关键词与 SERP",
		Description: "读取目标域或页面当前已有的自然搜索关键词、位置与流量估值。",
		Columns:     []Column{{"keyword", "关键词", 2.2}, {"position", "位置", 0.8}, {"url", "URL", 2.4}, {"search_volume", "搜索量", 1}, {"etv", "流量估值", 1}},
		Metrics:     []Metric{{"position", "位置"}, {"search_volume", "搜索量"}, {"etv", "流量估值"}},
	},
	research.ActionSerp: {
		Action: research.ActionSerp, Label: "SERP 结果", Group: "关键词与 SERP",
		Description: "读取关键词的实际自然搜索排名；与 GSC 平均位置是两套口径。",
		Columns:     []Column{{"keyword", "关键词", 1.8}, {"position", "位置", 0.8}, {"domain", "域名", 1.4}, {"url", "URL", 2.6}, {"title", "标题", 2.2}},
		Metrics:     []Metric{{"position", "位置"}},
	},
	research.ActionKeywordIdeas: {
		Action: research.ActionKeywordIdeas, Label: "关键词建议", Group: "关键词与 SERP",
		Description: "基于种子词扩展关键词，保留搜索量、难度与来源种子。",
		Columns:     []Column{{"keyword", "关键词", 2.4}, {"search_volume", "搜索量", 1}, {"keyword_difficulty", "难度", 1}, {"cpc", "CPC", 1}, {"main_intent", "意图", 1}, {"seed", "种子", 1.2}},
		Metrics:     []Metric{{"search_volume", "搜索量"}, {"keyword_difficulty", "难度"}, {"cpc", "CPC"}},
	},
	research.ActionSerpOverlap: {
		Action: research.ActionSerpOverlap, Label: "内容缺口", Group: "关键词与 SERP",
		Description: "比较多个关键词的 SERP 重合，找出共同占位页面与站点。",
		Columns:     []Column{{"keyword_a", "关键词 A", 1.8}, {"keyword_b", "关键词 B", 1.8}, {"shared_pages", "共同页面", 1}, {"shared_sites", "共同站点", 1}, {"pages_compared_a", "A 页面数", 1}, {"pages_compared_b", "B 页面数", 1}},
		Metrics:     []Metric{{"shared_pages", "共同页面"}, {"shared_sites", "共同站点"}},
	},
	research.ActionCompetitors: {
		Action: research.ActionCompetitors, Label: "竞品", Group: "竞品与外链",
		Description: "读取与本站共享关键词的自然搜索竞品，比较共同词、位置与流量。",
		Columns:     []Column{{"domain", "域名", 2.2}, {"shared_keywords", "共同关键词", 1.2}, {"avg_position", "平均位置", 1}, {"organic_keywords", "自然关键词", 1.2}, {"organic_etv", "自然流量估值", 1.2}},
		Metrics:     []Metric{{"shared_keywords", "共同关键词"}, {"avg_position", "平均位置"}, {"organic_etv", "自然流量估值"}},
	},
	research.ActionBacklinks: {
		Action: research.ActionBacklinks, Label: "外链域名", Group: "竞品与外链",
		Description: "列出引用本站的域名与其外链规模；这不是 Google 官方链接报告。",
		Columns:     []Column{{"domain", "引用域名", 2.2}, {"rank", "域名评分", 1}, {"backlinks", "外链数", 1}, {"referring_pages", "引用页面", 1}, {"first_seen", "首次发现", 1.4}},
		Metrics:     []Metric{{"rank", "域名评分"}, {"backlinks", "外链数"}, {"referring_pages", "引用页面"}},
	},
	research.ActionLinkGap: {
		Action: research.ActionLinkGap, Label: "链接缺口", Group: "竞品与外链",
		Description: "比较本站与竞品的外链来源，找出多个竞品都有而本站缺少的域名。",
		Columns:     []Column{{"domain", "域名", 2.4}, {"competitors_linking", "竞品链接数", 1.2}, {"links_to", "本站链接数", 1.2}},
		Metrics:     []Metric{{"competitors_linking", "竞品链接数"}, {"links_to", "本站链接数"}},
	},
	research.ActionTopPages: {
		Action: research.ActionTopPages, Label: "热门页面", Group: "竞品与外链",
		Description: "按自然搜索流量读取站点热门页面与关键词分布。",
		Columns:     []Column{{"url", "URL", 3.2}, {"etv", "流量估值", 1}, {"keywords", "关键词数", 1}, {"pos_1", "第 1 名", 0.8}, {"pos_2_3", "2-3 名", 0.8}, {"pos_4_10", "4-10 名", 0.8}},
		Metrics:     []Metric{{"etv", "流量估值"}, {"keywords", "关键词数"}},
	},
	research.ActionPagesByBacklinks: {
		Action: research.ActionPagesByBacklinks, Label: "反链页面", Group: "竞品与外链",
		Description: "读取获得外链的页面及其引用域名规模。",
		Columns:     []Column{{"url", "URL", 3}, {"status", "状态", 0.8}, {"referring_domains", "引用域名", 1}, {"backlinks", "外链数", 1}, {"rank", "评分", 0.8}},
		Metrics:     []Metric{{"referring_domains", "引用域名"}, {"backlinks", "外链数"}, {"rank", "评分"}},
	},
	research.ActionMentions: {
		Action: research.ActionMentions, Label: "品牌提及", Group: "竞品与外链",
		Description: "检索站外页面对目标域名的提及；结果取决于提供方索引。",
		Columns:     []Column{{"site", "站点", 1.8}, {"domain", "域名", 1.4}, {"url", "URL", 3}, {"title", "标题", 2.2}},
	},
	research.ActionAIAnswers: {
		Action: research.ActionAIAnswers, Label: "AI 回答", Group: "AI 与索引",
		Description: "读取 Google AI 概览/回答引用的页面；每个问题单独成任务，轮询不计费。",
		Columns:     []Column{{"question", "问题", 2}, {"domain", "域名", 1.4}, {"url", "URL", 3}, {"title", "标题", 2.2}},
	},
	research.ActionIndexCheck: {
		Action: research.ActionIndexCheck, Label: "索引检查", Group: "AI 与索引",
		Description: "按页面短语检查该 URL 是否出现在 Google SERP；不等同于官方索引状态。",
		Columns:     []Column{{"keyword", "短语", 2}, {"url", "URL", 3}, {"position", "位置", 0.8}, {"type", "类型", 1.2}},
		Metrics:     []Metric{{"position", "位置"}},
	},
}

// Views 按冻结顺序返回 13 个动作视图。
func Views() []ActionView {
	out := make([]ActionView, 0, len(actionViews))
	for _, action := range research.AllActions() {
		if view, ok := actionViews[action]; ok {
			out = append(out, view)
		}
	}
	return out
}

// View 返回动作视图。
func View(action string) (ActionView, bool) {
	view, ok := actionViews[action]
	return view, ok
}

// Groups 返回固定的分组顺序。
func Groups() []string { return append([]string(nil), researchGroups...) }

// Cell 把结果字段格式化为表格文字；未知与缺失明确区分。
func Cell(data map[string]any, key string) string {
	value, ok := data[key]
	if !ok || value == nil {
		return "—"
	}
	switch typed := value.(type) {
	case string:
		if typed == "" {
			return "—"
		}
		if typed == "unknown" {
			return "未知"
		}
		return clip(typed, 140)
	case bool:
		if typed {
			return "是"
		}
		return "否"
	case json.Number:
		return clip(typed.String(), 40)
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return "—"
		}
		if typed == math.Trunc(typed) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			return "—"
		}
		return clip(string(raw), 140)
	}
}

// RowLabel 返回一条结果在对比界面中的主标签。
func RowLabel(view ActionView, data map[string]any) string {
	switch view.Action {
	case research.ActionKeywordMetrics, research.ActionKeywordIdeas:
		return Cell(data, "keyword")
	case research.ActionRankedKeywords:
		return joinNonEmpty(Cell(data, "keyword"), Cell(data, "url"))
	case research.ActionSerp:
		return joinNonEmpty(Cell(data, "keyword"), Cell(data, "domain"))
	case research.ActionAIAnswers:
		return joinNonEmpty(Cell(data, "question"), Cell(data, "domain"))
	case research.ActionSerpOverlap:
		return joinNonEmpty(Cell(data, "keyword_a"), Cell(data, "keyword_b"))
	case research.ActionIndexCheck:
		return joinNonEmpty(Cell(data, "keyword"), Cell(data, "url"))
	case research.ActionMentions:
		return joinNonEmpty(Cell(data, "site"), Cell(data, "url"))
	default:
		return joinNonEmpty(Cell(data, "domain"), Cell(data, "url"))
	}
}

// RowItem 把一条提供方行规范化为存储行；重复实体在存储时去重。
func RowItem(action string, row map[string]any) (Row, bool) {
	if len(row) == 0 {
		return Row{}, false
	}
	clean := make(map[string]any, len(row))
	for key, value := range row {
		text, ok := value.(string)
		if !ok {
			clean[key] = value
			continue
		}
		switch key {
		case "url", "final_url", "page":
			clean[key] = sanitizeURL(text)
		case "markdown", "snippet":
			clean[key] = clip(text, 8000)
		default:
			clean[key] = text
		}
	}
	view, _ := View(action)
	entity := entityKey(action, clean)
	if entity == "" {
		entity = RowLabel(view, clean)
	}
	if entity == "" {
		return Row{}, false
	}
	item := Row{
		Action:    action,
		EntityKey: entity,
		Keyword:   keywordOf(clean),
		URL:       textOf(clean, "url"),
		Domain:    domainOf(clean),
		Data:      clean,
	}
	item.Position = intPtr(clean["position"])
	item.Volume = intPtr(firstValue(clean, "search_volume", "volume"))
	return item, true
}

// NormalizeRows 规范化并提供按实体去重的结果行。
func NormalizeRows(action string, rows []map[string]any) []Row {
	out := make([]Row, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		item, ok := RowItem(action, row)
		if !ok || seen[item.EntityKey] {
			continue
		}
		seen[item.EntityKey] = true
		item.RowNo = len(out) + 1
		out = append(out, item)
	}
	return out
}

// DiffRuns 对比两次运行；缺失的可选行由调用方提供（不能伪造空结果）。
func DiffRuns(before, after Run, beforeRows, afterRows []Row) Diff {
	view, _ := View(after.Action)
	diff := Diff{
		Action: after.Action, BeforeID: before.ID, AfterID: after.ID,
		BeforeTime: before.StartedAt, AfterTime: after.StartedAt,
		SameParams: before.RequestHash != "" && before.RequestHash == after.RequestHash,
	}
	if before.Action != after.Action {
		diff.Notes = append(diff.Notes, "两次运行的动作不同，仅列出同名实体")
	}
	if !diff.SameParams {
		diff.Notes = append(diff.Notes, "两次运行参数不同，变化仅供参照")
	}
	if before.Partial || after.Partial || before.Status == StatusUnknown || after.Status == StatusUnknown {
		diff.Notes = append(diff.Notes, "至少一次运行存在缺失、截断或结果未知")
	}
	beforeMap := rowsByEntity(beforeRows)
	afterMap := rowsByEntity(afterRows)
	keys := make(map[string]bool, len(beforeMap)+len(afterMap))
	for key := range beforeMap {
		keys[key] = true
	}
	for key := range afterMap {
		keys[key] = true
	}
	for key := range keys {
		beforeData, beforeOK := beforeMap[key]
		afterData, afterOK := afterMap[key]
		row := DiffRow{Entity: key}
		switch {
		case !beforeOK:
			row.Status, row.After = DiffNew, afterData
			row.Label = RowLabel(view, afterData)
			diff.New++
		case !afterOK:
			row.Status, row.Before = DiffRemoved, beforeData
			row.Label = RowLabel(view, beforeData)
			diff.Removed++
		default:
			row.Before, row.After = beforeData, afterData
			row.Label = RowLabel(view, afterData)
			row.Changes = metricChanges(view, beforeData, afterData)
			if len(row.Changes) > 0 {
				row.Status = DiffChanged
				diff.Changed++
			} else {
				row.Status = DiffSame
				diff.Same++
			}
		}
		diff.Rows = append(diff.Rows, row)
	}
	order := map[string]int{DiffChanged: 0, DiffNew: 1, DiffRemoved: 2, DiffSame: 3}
	sort.SliceStable(diff.Rows, func(i, j int) bool {
		if order[diff.Rows[i].Status] != order[diff.Rows[j].Status] {
			return order[diff.Rows[i].Status] < order[diff.Rows[j].Status]
		}
		return diff.Rows[i].Label < diff.Rows[j].Label
	})
	if after.Action == research.ActionSerp {
		diff.TargetMoves = serpTargetMoves(before, after, beforeRows, afterRows)
	}
	return diff
}

// SerpTargetPositions 返回目标域名在每个关键词下的最佳位置；没有出现则不返回。
func SerpTargetPositions(rows []Row, targetDomain string) map[string]int64 {
	out := make(map[string]int64)
	if targetDomain == "" {
		return out
	}
	for _, row := range rows {
		if row.Position == nil || *row.Position <= 0 {
			continue
		}
		keyword := textOf(row.Data, "keyword")
		if keyword == "" {
			continue
		}
		if !domainMatches(targetDomain, row.Domain, row.URL) {
			continue
		}
		current, ok := out[keyword]
		if !ok || *row.Position < current {
			out[keyword] = *row.Position
		}
	}
	return out
}

// Markdown 生成归档到知识库的摘要；只含前若干行，完整数据留在研究表。
func Markdown(run Run, rows []Row) string {
	view, ok := View(run.Action)
	if !ok {
		view = ActionView{Action: run.Action, Label: run.Action}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s · %s\n\n", view.Label, run.Target)
	b.WriteString("自动生成的本机研究快照；完整结果保存在研究数据表。\n\n")
	b.WriteString("| 项 | 值 |\n|---|---|\n")
	meta := [][2]string{
		{"运行 ID", run.ID},
		{"动作", run.Action},
		{"目标", run.Target},
		{"范围", run.ScopeMode},
		{"国家 / 语言 / 设备", joinNonEmpty(run.Country, run.Language, run.Device)},
		{"深度 / 上限", fmt.Sprintf("%d / %d", run.Depth, run.Limit)},
		{"开始时间", run.StartedAt.Format("2006-01-02 15:04:05")},
		{"状态", run.Status},
		{"费用", costText(run)},
		{"结果行数", strconv.Itoa(run.RowsCount)},
	}
	for _, item := range meta {
		fmt.Fprintf(&b, "| %s | %s |\n", item[0], mdCell(item[1]))
	}
	if run.View != "" {
		fmt.Fprintf(&b, "| 视图 | %s |\n", mdCell(run.View))
	}
	if run.View == "keyword_competitors" {
		b.WriteString(KeywordCompetitorsMarkdown(rows, run.TargetDomain))
	}
	if len(run.Missing) > 0 {
		fmt.Fprintf(&b, "| 缺失 | %s |\n", mdCell(strings.Join(run.Missing, "；")))
	}
	if len(run.Warnings) > 0 {
		fmt.Fprintf(&b, "| 提醒 | %s |\n", mdCell(strings.Join(run.Warnings, "；")))
	}
	if run.Note != "" {
		fmt.Fprintf(&b, "| 备注 | %s |\n", mdCell(run.Note))
	}
	b.WriteString("\n")
	if len(rows) == 0 {
		b.WriteString("本次运行没有可展示的结果行。\n")
		return b.String()
	}
	limit := len(rows)
	if limit > MaxMarkdownRows {
		limit = MaxMarkdownRows
	}
	headers := make([]string, 0, len(view.Columns))
	for _, column := range view.Columns {
		headers = append(headers, column.Label)
	}
	b.WriteString("| " + strings.Join(headers, " | ") + " |\n")
	b.WriteString("|" + strings.Repeat("---|", len(headers)) + "\n")
	for _, row := range rows[:limit] {
		cells := make([]string, 0, len(view.Columns))
		for _, column := range view.Columns {
			cells = append(cells, mdCell(Cell(row.Data, column.Key)))
		}
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	if len(rows) > limit {
		fmt.Fprintf(&b, "\n仅展示前 %d 行；其余结果请回研究数据查看。\n", limit)
	}
	if view.Action == research.ActionAIAnswers {
		b.WriteString("\n## 回答摘录\n\n")
		seen := make(map[string]bool)
		shown := 0
		for _, row := range rows {
			question := textOf(row.Data, "question")
			text := textOf(row.Data, "markdown")
			if question == "" || text == "" || seen[question] || shown >= 10 {
				continue
			}
			seen[question] = true
			shown++
			fmt.Fprintf(&b, "### %s\n\n%s\n\n", mdCell(question), clip(text, 1500))
		}
	}
	if view.Action == research.ActionMentions {
		b.WriteString("\n## 提及摘录\n\n")
		shown := 0
		for _, row := range rows {
			snippet := textOf(row.Data, "snippet")
			if snippet == "" || shown >= 10 {
				continue
			}
			shown++
			fmt.Fprintf(&b, "- %s：%s\n", mdCell(textOf(row.Data, "url")), clip(snippet, 500))
		}
	}
	return b.String()
}

func rowsByEntity(rows []Row) map[string]map[string]any {
	out := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		if row.EntityKey != "" {
			out[row.EntityKey] = row.Data
		}
	}
	return out
}

func metricChanges(view ActionView, before, after map[string]any) []Change {
	var changes []Change
	for _, metric := range view.Metrics {
		left, leftOK := number(before[metric.Key])
		right, rightOK := number(after[metric.Key])
		if !leftOK && !rightOK {
			continue
		}
		if leftOK && rightOK && left == right {
			continue
		}
		change := Change{Key: metric.Key, Label: metric.Label, Before: left, After: right, BeforeKnown: leftOK, AfterKnown: rightOK}
		if leftOK && rightOK {
			change.Delta = right - left
		}
		changes = append(changes, change)
	}
	return changes
}

func serpTargetMoves(before, after Run, beforeRows, afterRows []Row) []TargetMove {
	target := before.TargetDomain
	if target == "" {
		target = after.TargetDomain
	}
	if target == "" {
		target = before.Target
	}
	if target == "" {
		target = after.Target
	}
	left := SerpTargetPositions(beforeRows, target)
	right := SerpTargetPositions(afterRows, target)
	keys := make(map[string]bool, len(left)+len(right))
	for key := range left {
		keys[key] = true
	}
	for key := range right {
		keys[key] = true
	}
	moves := make([]TargetMove, 0, len(keys))
	for keyword := range keys {
		move := TargetMove{Keyword: keyword}
		if value, ok := left[keyword]; ok {
			position := value
			move.Before = &position
		}
		if value, ok := right[keyword]; ok {
			position := value
			move.After = &position
		}
		if move.Before == nil && move.After == nil {
			continue
		}
		if move.Before != nil && move.After != nil && *move.Before == *move.After {
			continue
		}
		moves = append(moves, move)
	}
	sort.Slice(moves, func(i, j int) bool { return moves[i].Keyword < moves[j].Keyword })
	return moves
}

func entityKey(action string, data map[string]any) string {
	switch action {
	case research.ActionKeywordMetrics, research.ActionKeywordIdeas:
		return lower(textOf(data, "keyword"))
	case research.ActionRankedKeywords:
		return joinKey(textOf(data, "keyword"), textOf(data, "url"))
	case research.ActionSerp:
		return joinKey(textOf(data, "keyword"), textOf(data, "url"))
	case research.ActionAIAnswers:
		return joinKey(textOf(data, "question"), textOf(data, "url"))
	case research.ActionSerpOverlap:
		return joinKey(textOf(data, "keyword_a"), textOf(data, "keyword_b"))
	case research.ActionTopPages, research.ActionPagesByBacklinks, research.ActionIndexCheck:
		return lower(textOf(data, "url"))
	case research.ActionMentions:
		return joinKey(firstText(data, "site", "domain"), textOf(data, "url"))
	default:
		return lower(domainOf(data))
	}
}

func keywordOf(data map[string]any) string {
	switch {
	case textOf(data, "keyword") != "":
		return textOf(data, "keyword")
	case textOf(data, "question") != "":
		return textOf(data, "question")
	case textOf(data, "keyword_a") != "":
		return textOf(data, "keyword_a")
	default:
		return ""
	}
}

func domainOf(data map[string]any) string {
	if domain := textOf(data, "domain"); domain != "" {
		return lower(domain)
	}
	if site := textOf(data, "site"); site != "" {
		return lower(site)
	}
	if parsed, err := url.Parse(textOf(data, "url")); err == nil && parsed.Hostname() != "" {
		return strings.ToLower(parsed.Hostname())
	}
	return ""
}

func sanitizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return clip(raw, 2048)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return clip(raw, 2048)
	}
	parsed.User = nil
	parsed.Fragment = ""
	query := parsed.Query()
	for key := range query {
		if sensitiveParam(key) {
			query.Del(key)
		}
	}
	parsed.RawQuery = query.Encode()
	return clip(parsed.String(), 2048)
}

func sensitiveParam(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "access_token", "refresh_token", "id_token", "token", "api_key", "apikey",
		"key", "signature", "sig", "auth", "authorization", "password", "secret",
		"client_secret", "x-goog-signature", "awsaccesskeyid", "credential", "code":
		return true
	}
	return false
}

func domainMatches(target, domain, rawURL string) bool {
	target = normalizeHost(target)
	if target == "" {
		return false
	}
	if domain = normalizeHost(domain); domain == "" && rawURL != "" {
		if parsed, err := url.Parse(rawURL); err == nil {
			domain = normalizeHost(parsed.Hostname())
		}
	}
	if domain == "" {
		return false
	}
	return strings.TrimPrefix(domain, "www.") == strings.TrimPrefix(target, "www.")
}

func normalizeHost(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimPrefix(value, "sc-domain:")
	if strings.Contains(value, "://") {
		if parsed, err := url.Parse(value); err == nil {
			value = parsed.Hostname()
		}
	}
	return strings.TrimSuffix(value, "/")
}

func number(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return 0, false
		}
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case string:
		if typed == "" || typed == "unknown" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(typed, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func intPtr(value any) *int64 {
	parsed, ok := number(value)
	if !ok || parsed <= 0 {
		return nil
	}
	result := int64(parsed)
	return &result
}

func firstValue(data map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := data[key]; ok {
			return value
		}
	}
	return nil
}

func firstText(data map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := textOf(data, key); value != "" {
			return value
		}
	}
	return ""
}

func textOf(data map[string]any, key string) string {
	value, ok := data[key]
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprint(typed)
	}
}

func joinKey(parts ...string) string {
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		part = lower(strings.TrimSpace(part))
		if part != "" {
			clean = append(clean, part)
		}
	}
	return strings.Join(clean, "\n")
}

func joinNonEmpty(parts ...string) string {
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" && part != "—" {
			clean = append(clean, part)
		}
	}
	return strings.Join(clean, " · ")
}

func lower(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func clip(value string, max int) string {
	if utf8.RuneCountInString(value) <= max {
		return value
	}
	runes := []rune(value)
	return string(runes[:max]) + "…"
}

func mdCell(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\n", " ")
	return clip(value, 160)
}

func costText(run Run) string {
	currency := run.CostCurrency
	if currency == "" {
		currency = "USD"
	}
	switch {
	case run.CostActual != "":
		return run.CostActual + " " + currency + "（实际）"
	case run.CostEstimated != "":
		return run.CostEstimated + " " + currency + "（估）"
	default:
		return "未提供"
	}
}

// TimeLabel 统一时间显示；零值返回空串。
func TimeLabel(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Local().Format("2006-01-02 15:04")
}

// KnowledgeCategory 返回研究摘要归档到知识库的分类。
func KnowledgeCategory(action string) string {
	switch action {
	case research.ActionKeywordMetrics, research.ActionRankedKeywords, research.ActionKeywordIdeas:
		return "content"
	case research.ActionTopPages, research.ActionPagesByBacklinks, research.ActionIndexCheck:
		return "technical"
	default:
		return "market"
	}
}

// DefaultTarget 返回站点属性的默认研究目标；URL 前缀属性返回完整前缀。
func DefaultTarget(siteKey string) string { return defaultTarget(siteKey) }
