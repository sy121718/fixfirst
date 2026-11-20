package dataforseo

import (
	"context"
	"fmt"
	"strings"

	"mygo-seo/internal/research"
)

// Adapter 实现 research.Adapter，把 13 个动作映射到 DataForSEO 端点。
type Adapter struct {
	client *Client
}

// NewAdapter 创建 DataForSEO 研究适配器。
func NewAdapter(client *Client) *Adapter {
	return &Adapter{client: client}
}

// Name 返回提供方标识。
func (a *Adapter) Name() string { return research.ProviderDataForSEO }

// liveOps 是走 live 端点、一次返回结果的动作。
var liveOps = map[string]struct {
	path  string
	build func(req research.Request) map[string]any
	parse func(result map[string]any) ([]map[string]any, error)
}{
	research.ActionKeywordMetrics: {
		path: "v3/dataforseo_labs/google/keyword_overview/live",
		build: func(req research.Request) map[string]any {
			return map[string]any{"keywords": req.Keywords}
		},
		parse: parseKeywordMetrics,
	},
	research.ActionRankedKeywords: {
		path: "v3/dataforseo_labs/google/ranked_keywords/live",
		build: func(req research.Request) map[string]any {
			parts := research.ParseTarget(req.Target, req.ScopeMode)
			task := map[string]any{
				"target":   parts.Host,
				"limit":    req.Limit,
				"order_by": []string{"ranked_serp_element.serp_item.etv,desc"},
			}
			if parts.Scope == research.ScopeExact {
				task["target"] = parts.Page
				task["filters"] = []any{
					[]any{"ranked_serp_element.serp_item.url", "=", parts.Page},
				}
			}
			if parts.Scope == research.ScopePrefix {
				task["filters"] = []any{
					[]any{"ranked_serp_element.serp_item.relative_url", "like", parts.Path + "%"},
				}
			}
			return task
		},
		parse: parseRankedKeywords,
	},
	research.ActionCompetitors: {
		path: "v3/dataforseo_labs/google/competitors_domain/live",
		build: func(req research.Request) map[string]any {
			return map[string]any{
				"target": research.BareDomain(req.Target),
				"limit":  req.Limit,
			}
		},
		parse: func(result map[string]any) ([]map[string]any, error) {
			return mapRows(result, map[string]string{
				"domain":           "domain",
				"shared_keywords":  "intersections",
				"avg_position":     "avg_position",
				"organic_keywords": "full_domain_metrics.organic.count",
				"organic_etv":      "full_domain_metrics.organic.etv",
			}), nil
		},
	},
	research.ActionBacklinks: {
		path: "v3/backlinks/referring_domains/live",
		build: func(req research.Request) map[string]any {
			parts := research.ParseTarget(req.Target, req.ScopeMode)
			target := parts.Host
			task := map[string]any{
				"target":   target,
				"limit":    req.Limit,
				"order_by": []string{"rank,desc"},
			}
			if parts.Scope == research.ScopeExact {
				task["target"] = parts.Page
			}
			if parts.Scope == research.ScopePrefix {
				task["backlinks_filters"] = []any{
					[]any{"url_to", "like", research.LikePrefix(parts.Host, parts.Path)},
				}
			}
			return task
		},
		parse: func(result map[string]any) ([]map[string]any, error) {
			return mapRows(result, map[string]string{
				"domain":          "domain",
				"rank":            "rank",
				"backlinks":       "backlinks",
				"referring_pages": "referring_pages",
				"first_seen":      "first_seen",
			}), nil
		},
	},
	research.ActionTopPages: {
		path: "v3/dataforseo_labs/google/relevant_pages/live",
		build: func(req research.Request) map[string]any {
			parts := research.ParseTarget(req.Target, req.ScopeMode)
			task := map[string]any{
				"target":   parts.Host,
				"limit":    req.Limit,
				"order_by": []string{"metrics.organic.etv,desc"},
			}
			switch parts.Scope {
			case research.ScopePrefix:
				task["filters"] = []any{
					[]any{"page_address", "like", research.LikePrefix(parts.Host, parts.Path)},
				}
			case research.ScopeExact:
				task["filters"] = []any{[]any{"page_address", "=", parts.Page}}
			}
			return task
		},
		parse: func(result map[string]any) ([]map[string]any, error) {
			return mapRows(result, map[string]string{
				"url":      "page_address",
				"etv":      "metrics.organic.etv",
				"keywords": "metrics.organic.count",
				"pos_1":    "metrics.organic.pos_1",
				"pos_2_3":  "metrics.organic.pos_2_3",
				"pos_4_10": "metrics.organic.pos_4_10",
			}), nil
		},
	},
	research.ActionPagesByBacklinks: {
		path: "v3/backlinks/domain_pages/live",
		build: func(req research.Request) map[string]any {
			parts := research.ParseTarget(req.Target, req.ScopeMode)
			task := map[string]any{
				"target":   parts.Host,
				"limit":    req.Limit,
				"order_by": []string{"page_summary.referring_domains,desc"},
			}
			switch parts.Scope {
			case research.ScopePrefix:
				task["filters"] = []any{[]any{"page", "like", research.LikePrefix(parts.Host, parts.Path)}}
			case research.ScopeExact:
				task["filters"] = []any{[]any{"page", "=", parts.Page}}
			}
			return task
		},
		parse: func(result map[string]any) ([]map[string]any, error) {
			return mapRows(result, map[string]string{
				"url":               "page",
				"status":            "status_code",
				"title":             "meta.title",
				"referring_domains": "page_summary.referring_domains",
				"backlinks":         "page_summary.backlinks",
				"rank":              "page_summary.rank",
				"first_seen":        "page_summary.first_seen",
			}), nil
		},
	},
	research.ActionMentions: {
		path: "v3/content_analysis/search/live",
		build: func(req research.Request) map[string]any {
			term := research.BareDomain(req.Target)
			return map[string]any{
				"keyword":     `"` + term + `"`,
				"search_mode": "one_per_domain",
				"limit":       req.Limit,
			}
		},
		parse: parseMentions,
	},
	research.ActionIndexCheck: {
		path: "v3/serp/google/organic/live/advanced",
		build: func(req research.Request) map[string]any {
			query := req.Keywords[0]
			return map[string]any{
				"keyword": query,
				"depth":   10,
				"device":  req.Device,
			}
		},
		parse: parseIndexCheck,
	},
}

// Run 执行一个动作；异步动作（serp_overlap / ai_answers）走任务队列。
func (a *Adapter) Run(ctx context.Context, req research.Request) (research.Outcome, error) {
	switch req.Action {
	case research.ActionSerp:
		return a.runSerp(ctx, req)
	case research.ActionSerpOverlap:
		return a.runSerpOverlap(ctx, req)
	case research.ActionKeywordIdeas:
		return a.runKeywordIdeas(ctx, req)
	case research.ActionAIAnswers:
		return a.runAIAnswers(ctx, req)
	case research.ActionLinkGap:
		return a.runLinkGap(ctx, req)
	}
	op, ok := liveOps[req.Action]
	if !ok {
		return research.Outcome{}, research.ProviderError(research.CodeProviderUnsupported, "dataforseo", req.Action, false)
	}
	market := marketFields(req)
	task := merge(market, op.build(req))
	done, err := a.client.postTask(ctx, op.path, task)
	if err != nil {
		return failureOutcome(done), err
	}
	result := firstResult(done)
	rows, err := op.parse(result)
	if err != nil {
		return research.Outcome{Cost: costString(done.Cost), Currency: "USD", TaskID: done.ID}, err
	}
	outcome := research.Outcome{
		Rows:      rows,
		Cost:      costString(done.Cost),
		Currency:  "USD",
		Partial:   done.StatusCode == statusPartial,
		TaskID:    done.ID,
		Cacheable: true,
	}
	if done.StatusCode == statusNoResults {
		outcome.Warnings = append(outcome.Warnings, "提供方无结果")
	}
	if req.Action == research.ActionKeywordMetrics {
		outcome.NoData = missingVolumes(req.Keywords, rows)
	}
	return outcome, nil
}

// Poll 免费读取一个已提交任务。
func (a *Adapter) Poll(ctx context.Context, ref research.PollRef) (research.Outcome, error) {
	meta := ref.Metadata
	path, _ := meta["pollPath"].(string)
	if path == "" {
		path = defaultPollPath(ref.Action)
	}
	done, err := a.client.getTask(ctx, path)
	if err != nil {
		return research.Outcome{}, err
	}
	if isNotReady(done.StatusCode) {
		return research.Outcome{Pending: true, TaskID: ref.TaskID, Extra: meta}, nil
	}
	if err := taskError(done); err != nil {
		return failureOutcome(done), err
	}
	rows, err := parsePollRows(ref.Action, firstResult(done))
	if err != nil {
		return research.Outcome{Cost: costString(done.Cost), TaskID: ref.TaskID}, err
	}
	return research.Outcome{
		Rows:      rows,
		Cost:      costString(done.Cost),
		Currency:  "USD",
		Partial:   done.StatusCode == statusPartial,
		TaskID:    ref.TaskID,
		Cacheable: true,
		Extra:     meta,
	}, nil
}

func defaultPollPath(action string) string {
	switch action {
	case research.ActionSerpOverlap, research.ActionSerp:
		return "v3/serp/google/organic/task_get/advanced/"
	case research.ActionAIAnswers:
		return "v3/serp/google/organic/task_get/advanced/"
	}
	return "v3/serp/google/organic/task_get/advanced/"
}

func isNotReady(code int) bool {
	return code == statusTaskCreated || code == statusTaskInQueue || code == statusTaskHanded
}

// runSerp 读取每个关键词的 SERP，并合并为按位置的交叉排列。
func (a *Adapter) runSerp(ctx context.Context, req research.Request) (research.Outcome, error) {
	market := marketFields(req)
	var rows []map[string]any
	cost := ""
	var missed []string
	partial := false
	for _, keyword := range req.Keywords {
		task := merge(market, map[string]any{
			"keyword": keyword,
			"depth":   req.Depth,
			"device":  req.Device,
		})
		done, err := a.client.postTask(ctx, "v3/serp/google/organic/live/advanced", task)
		if err != nil {
			missed = append(missed, keyword)
			cost = addCost(cost, failureCost(done))
			continue
		}
		if done.StatusCode == statusPartial {
			partial = true
		}
		if done.StatusCode == statusNoResults {
			missed = append(missed, keyword)
			continue
		}
		rows = append(rows, parseSerpRows(keyword, items(firstResult(done)))...)
		cost = addCost(cost, costString(done.Cost))
	}
	sortSerpRows(rows, req.Keywords)
	return research.Outcome{
		Rows:      rows,
		Cost:      cost,
		Currency:  "USD",
		Partial:   partial,
		Missed:    missed,
		NoData:    missingKeywords(req.Keywords, rows),
		Cacheable: true,
	}, nil
}

// runSerpOverlap 以 depth 10 读取各自 SERP，再计算两两重合。
func (a *Adapter) runSerpOverlap(ctx context.Context, req research.Request) (research.Outcome, error) {
	serpReq := req
	serpReq.Action = research.ActionSerp
	serpReq.Depth = 10
	serpReq.Limit = 10
	base, err := a.runSerp(ctx, serpReq)
	if err != nil {
		return research.Outcome{}, err
	}
	rows := overlapRows(req.Keywords, base.Rows)
	base.Rows = rows
	base.Extra = map[string]any{"compared": len(serpReq.Keywords)}
	return base, nil
}

// runKeywordIdeas 对每个种子关键词读取包含该词的搜索建议。
func (a *Adapter) runKeywordIdeas(ctx context.Context, req research.Request) (research.Outcome, error) {
	market := marketFields(req)
	var rows []map[string]any
	cost := ""
	var missed []string
	for _, seed := range req.Keywords {
		task := merge(market, map[string]any{
			"keyword":              seed,
			"include_seed_keyword": true,
			"limit":                req.Limit,
			"order_by":             []string{"keyword_info.search_volume,desc"},
		})
		done, err := a.client.postTask(ctx, "v3/dataforseo_labs/google/keyword_suggestions/live", task)
		if err != nil {
			missed = append(missed, seed)
			cost = addCost(cost, failureCost(done))
			continue
		}
		cost = addCost(cost, costString(done.Cost))
		if done.StatusCode == statusNoResults {
			continue
		}
		for _, row := range mapRows(firstResult(done), map[string]string{
			"keyword":            "keyword",
			"search_volume":      "keyword_info.search_volume",
			"keyword_difficulty": "keyword_properties.keyword_difficulty",
			"cpc":                "keyword_info.cpc",
			"main_intent":        "search_intent_info.main_intent",
		}) {
			row["seed"] = seed
			rows = append(rows, row)
		}
	}
	return research.Outcome{
		Rows:      rows,
		Cost:      cost,
		Currency:  "USD",
		Missed:    missed,
		Cacheable: true,
	}, nil
}

// runAIAnswers 把每个问题提交到任务队列；每个任务单独保存，便于轮询与归属。
func (a *Adapter) runAIAnswers(ctx context.Context, req research.Request) (research.Outcome, error) {
	market := marketFields(req)
	var rows []map[string]any
	cost := ""
	var taskID, pollPath string
	pending := false
	questions := req.Keywords
	if len(questions) == 0 {
		questions = []string{req.Target}
	}
	tasks := make([]map[string]any, 0, len(questions))
	for _, question := range questions {
		task := merge(market, map[string]any{
			"keyword": question,
			"depth":   10,
		})
		done, err := a.client.postTask(ctx, "v3/serp/google/organic/task_post", task)
		if err != nil {
			cost = addCost(cost, failureCost(done))
			if done != nil && done.ID != "" {
				taskPending := isNotReady(done.StatusCode) || len(done.Result) == 0
				tasks = append(tasks, aiTaskInfo(question, done, taskPending))
				if taskID == "" {
					taskID = done.ID
					pollPath = "v3/serp/google/organic/task_get/advanced/" + done.ID
				}
				pending = pending || taskPending
			}
			return research.Outcome{
				Rows: rows, Cost: cost, Currency: "USD", TaskID: taskID, Pending: pending, Partial: true,
				Extra: map[string]any{"tasks": tasks, "pollPath": pollPath, "questions": questions},
			}, err
		}
		cost = addCost(cost, costString(done.Cost))
		taskPending := isNotReady(done.StatusCode) || (done.ID != "" && len(done.Result) == 0)
		if done.ID != "" {
			tasks = append(tasks, aiTaskInfo(question, done, taskPending))
			if taskID == "" {
				taskID = done.ID
				pollPath = "v3/serp/google/organic/task_get/advanced/" + done.ID
			}
		}
		if taskPending {
			pending = true
			continue
		}
		rows = append(rows, parseAIAnswers(question, items(firstResult(done)))...)
	}
	outcome := research.Outcome{
		Rows:     rows,
		Cost:     cost,
		Currency: "USD",
		TaskID:   taskID,
		Pending:  pending,
		Extra:    map[string]any{"tasks": tasks, "pollPath": pollPath, "questions": questions},
	}
	if !pending {
		outcome.Cacheable = true
	}
	return outcome, nil
}

func aiTaskInfo(question string, task *apiTask, pending bool) map[string]any {
	pollPath := ""
	if task.ID != "" {
		pollPath = "v3/serp/google/organic/task_get/advanced/" + task.ID
	}
	return map[string]any{
		"question": question, "taskID": task.ID, "pollPath": pollPath,
		"cost": costString(task.Cost), "pending": pending,
	}
}

func failureCost(task *apiTask) string {
	if task == nil {
		return ""
	}
	return costString(task.Cost)
}

// runLinkGap 对目标与每个竞品各读取一次外链域名，求共同链接者。
func (a *Adapter) runLinkGap(ctx context.Context, req research.Request) (research.Outcome, error) {
	target := research.BareDomain(req.Target)
	sites := append([]string{target}, req.Competitors...)
	lists := make([][]map[string]any, 0, len(sites))
	cost := ""
	for _, site := range sites {
		sub := req
		sub.Action = research.ActionBacklinks
		sub.Target = site
		sub.ScopeMode = research.ScopeDomain
		sub.Limit = 1000
		outcome, err := a.Run(ctx, sub)
		if err != nil {
			return research.Outcome{}, err
		}
		cost = addCost(cost, outcome.Cost)
		lists = append(lists, outcome.Rows)
	}
	rows := gapRows(target, req.Competitors, lists)
	return research.Outcome{
		Rows:      rows,
		Cost:      cost,
		Currency:  "USD",
		Cacheable: true,
	}, nil
}

func marketFields(req research.Request) map[string]any {
	language := req.Language
	if language == "" {
		language = research.LanguageFor("dataforseo", req.Country)
	}
	return map[string]any{
		"location_name": research.CountryName(req.Country),
		"language_code": language,
	}
}

func merge(base, extra map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(extra))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range extra {
		out[key] = value
	}
	return out
}

func failureOutcome(task *apiTask) research.Outcome {
	if task == nil {
		return research.Outcome{}
	}
	return research.Outcome{Cost: costString(task.Cost), Currency: "USD", TaskID: task.ID}
}

func mapRows(result map[string]any, fields map[string]string) []map[string]any {
	var rows []map[string]any
	for _, item := range items(result) {
		rows = append(rows, pick(item, fields))
	}
	return rows
}

func addCost(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	total, err := research.AddAmount(a, b)
	if err != nil {
		return a
	}
	return total
}

// parseKeywordMetrics 提取关键词指标；搜索量为 null 时保留 null，由服务层显示 unknown。
func parseKeywordMetrics(result map[string]any) ([]map[string]any, error) {
	return mapRows(result, map[string]string{
		"keyword":            "keyword",
		"search_volume":      "keyword_info.search_volume",
		"keyword_difficulty": "keyword_properties.keyword_difficulty",
		"cpc":                "keyword_info.cpc",
		"competition":        "keyword_info.competition",
		"main_intent":        "search_intent_info.main_intent",
	}), nil
}

func parseRankedKeywords(result map[string]any) ([]map[string]any, error) {
	return mapRows(result, map[string]string{
		"keyword":            "keyword_data.keyword",
		"position":           "ranked_serp_element.serp_item.rank_group",
		"rank_absolute":      "ranked_serp_element.serp_item.rank_absolute",
		"type":               "ranked_serp_element.serp_item.type",
		"url":                "ranked_serp_element.serp_item.url",
		"search_volume":      "keyword_data.keyword_info.search_volume",
		"etv":                "ranked_serp_element.serp_item.etv",
		"keyword_difficulty": "keyword_data.keyword_properties.keyword_difficulty",
		"main_intent":        "keyword_data.search_intent_info.main_intent",
	}), nil
}

// parseSerpRows 提取单个关键词的有机结果，position 为有机序位。
func parseSerpRows(keyword string, list []map[string]any) []map[string]any {
	organic := 0
	rows := make([]map[string]any, 0, len(list))
	for _, item := range list {
		itemType, _ := item["type"].(string)
		position := any(nil)
		if itemType == "organic" {
			organic++
			position = organic
		}
		url, _ := item["url"].(string)
		rows = append(rows, map[string]any{
			"keyword":       keyword,
			"position":      position,
			"rank_absolute": item["rank_absolute"],
			"type":          itemType,
			"url":           url,
			"domain":        item["domain"],
			"title":         item["title"],
		})
	}
	return rows
}

func sortSerpRows(rows []map[string]any, keywords []string) {
	order := make(map[string]int, len(keywords))
	for i, keyword := range keywords {
		order[keyword] = i
	}
	positionOf := func(row map[string]any) int {
		if value, ok := row["position"].(int); ok {
			return value
		}
		return 0
	}
	// 按位置交叉排列，同位置按关键词顺序。
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0; j-- {
			left, right := rows[j-1], rows[j]
			if positionOf(left) < positionOf(right) {
				break
			}
			if positionOf(left) == positionOf(right) {
				lk, _ := left["keyword"].(string)
				rk, _ := right["keyword"].(string)
				if order[lk] <= order[rk] {
					break
				}
			}
			rows[j-1], rows[j] = rows[j], rows[j-1]
		}
	}
}

func parseMentions(result map[string]any) ([]map[string]any, error) {
	var rows []map[string]any
	for _, item := range items(result) {
		domain := strings.ToLower(stringValue(item["main_domain"]))
		if domain == "" {
			domain = strings.ToLower(stringValue(item["domain"]))
		}
		if domain == "" {
			continue
		}
		rows = append(rows, map[string]any{
			"site":    strings.TrimPrefix(domain, "www."),
			"url":     item["url"],
			"title":   get(item, "content_info.title"),
			"snippet": get(item, "content_info.snippet"),
			"domain":  domain,
		})
	}
	return rows, nil
}

func parseIndexCheck(result map[string]any) ([]map[string]any, error) {
	var rows []map[string]any
	for _, item := range items(result) {
		rows = append(rows, map[string]any{
			"url":           item["url"],
			"domain":        item["domain"],
			"position":      item["rank_group"],
			"rank_absolute": item["rank_absolute"],
			"type":          item["type"],
		})
	}
	return rows, nil
}

func parsePollRows(action string, result map[string]any) ([]map[string]any, error) {
	switch action {
	case research.ActionAIAnswers:
		return parseAIAnswers("", items(result)), nil
	default:
		return parseSerpRows("", items(result)), nil
	}
}

// parseAIAnswers 从 AI Overview 与答案块中提取引用来源。
func parseAIAnswers(question string, list []map[string]any) []map[string]any {
	var rows []map[string]any
	for _, item := range list {
		itemType, _ := item["type"].(string)
		if itemType != "ai_overview" && itemType != "answer_box" {
			continue
		}
		references, _ := item["references"].([]any)
		for _, ref := range references {
			obj, ok := ref.(map[string]any)
			if !ok {
				continue
			}
			rows = append(rows, map[string]any{
				"question": question,
				"url":      obj["url"],
				"domain":   obj["domain"],
				"title":    obj["title"],
				"markdown": item["markdown"],
			})
		}
	}
	return rows
}

func overlapRows(keywords []string, rows []map[string]any) []map[string]any {
	type topSet struct {
		pages map[string]struct{}
		sites map[string]struct{}
	}
	top := make(map[string]*topSet, len(keywords))
	for _, keyword := range keywords {
		entry := &topSet{pages: map[string]struct{}{}, sites: map[string]struct{}{}}
		for _, row := range rows {
			if row["keyword"] != keyword {
				continue
			}
			if row["type"] == "featured_snippet" {
				continue
			}
			url := stringValue(row["url"])
			if url != "" {
				entry.pages[url] = struct{}{}
			}
			host := research.HostOf(url)
			if host == "" {
				host = stringValue(row["domain"])
			}
			if host != "" {
				entry.sites[host] = struct{}{}
			}
		}
		top[keyword] = entry
	}
	var out []map[string]any
	for i, a := range keywords {
		for _, b := range keywords[i+1:] {
			left, right := top[a], top[b]
			if left == nil || right == nil {
				continue
			}
			sharedPages := 0
			for page := range left.pages {
				if _, ok := right.pages[page]; ok {
					sharedPages++
				}
			}
			sharedSites := 0
			for site := range left.sites {
				if _, ok := right.sites[site]; ok {
					sharedSites++
				}
			}
			out = append(out, map[string]any{
				"keyword_a":        a,
				"keyword_b":        b,
				"shared_pages":     sharedPages,
				"shared_sites":     sharedSites,
				"pages_compared_a": len(left.pages),
				"pages_compared_b": len(right.pages),
			})
		}
	}
	return out
}

func gapRows(target string, competitors []string, lists [][]map[string]any) []map[string]any {
	own := make(map[string]struct{})
	for _, row := range lists[0] {
		domain := strings.TrimPrefix(strings.ToLower(stringValue(row["domain"])), "www.")
		if domain != "" {
			own[domain] = struct{}{}
		}
	}
	type found struct {
		rank  any
		sites []string
	}
	gap := make(map[string]*found)
	for i, site := range competitors {
		for _, row := range lists[i+1] {
			domain := strings.TrimPrefix(strings.ToLower(stringValue(row["domain"])), "www.")
			if domain == "" || domain == target {
				continue
			}
			if _, ok := own[domain]; ok {
				continue
			}
			entry, ok := gap[domain]
			if !ok {
				entry = &found{rank: row["rank"]}
				gap[domain] = entry
			}
			if !contains(entry.sites, site) {
				entry.sites = append(entry.sites, site)
			}
		}
	}
	var out []map[string]any
	for domain, entry := range gap {
		if len(entry.sites) < 2 {
			continue
		}
		out = append(out, map[string]any{
			"domain":              domain,
			"rank":                entry.rank,
			"competitors_linking": len(entry.sites),
			"links_to":            strings.Join(entry.sites, " "),
		})
	}
	return out
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	default:
		return ""
	}
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func missingVolumes(keywords []string, rows []map[string]any) []string {
	answered := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row["search_volume"] != nil {
			keyword, _ := row["keyword"].(string)
			answered[strings.ToLower(keyword)] = struct{}{}
		}
	}
	return missingFrom(keywords, answered)
}

func missingKeywords(keywords []string, rows []map[string]any) []string {
	answered := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		keyword, _ := row["keyword"].(string)
		answered[strings.ToLower(keyword)] = struct{}{}
	}
	return missingFrom(keywords, answered)
}

func missingFrom(keywords []string, answered map[string]struct{}) []string {
	var missing []string
	for _, keyword := range keywords {
		if _, ok := answered[strings.ToLower(keyword)]; !ok {
			missing = append(missing, keyword)
		}
	}
	return missing
}
