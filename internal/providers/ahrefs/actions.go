package ahrefs

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"mygo-seo/internal/research"
)

// Adapter 实现 research.Adapter，用 Ahrefs API v3 完成支持的动作。
type Adapter struct {
	client *Client
}

// NewAdapter 创建 Ahrefs 研究适配器。
func NewAdapter(client *Client) *Adapter {
	return &Adapter{client: client}
}

// Name 返回提供方标识。
func (a *Adapter) Name() string { return research.ProviderAhrefs }

// supportedActions 是 Ahrefs 支持的动作集合。
var supportedActions = map[string]bool{
	research.ActionKeywordMetrics:   true,
	research.ActionRankedKeywords:   true,
	research.ActionSerp:             true,
	research.ActionCompetitors:      true,
	research.ActionBacklinks:        true,
	research.ActionLinkGap:          true,
	research.ActionTopPages:         true,
	research.ActionPagesByBacklinks: true,
	research.ActionKeywordIdeas:     true,
	research.ActionSerpOverlap:      true,
}

// Run 执行一个 Ahrefs 动作；未支持的动作显式返回 provider_unsupported。
func (a *Adapter) Run(ctx context.Context, req research.Request) (research.Outcome, error) {
	if !supportedActions[req.Action] {
		return research.Outcome{}, research.ProviderError(research.CodeProviderUnsupported, "ahrefs", req.Action, false)
	}
	switch req.Action {
	case research.ActionKeywordMetrics:
		return a.keywordMetrics(ctx, req)
	case research.ActionRankedKeywords:
		return a.rankedKeywords(ctx, req)
	case research.ActionSerp:
		return a.serp(ctx, req)
	case research.ActionCompetitors:
		return a.competitors(ctx, req)
	case research.ActionBacklinks:
		return a.backlinks(ctx, req)
	case research.ActionTopPages:
		return a.topPages(ctx, req)
	case research.ActionPagesByBacklinks:
		return a.pagesByBacklinks(ctx, req)
	case research.ActionKeywordIdeas:
		return a.keywordIdeas(ctx, req)
	case research.ActionLinkGap:
		return a.linkGap(ctx, req)
	case research.ActionSerpOverlap:
		return a.serpOverlap(ctx, req)
	}
	return research.Outcome{}, research.ProviderError(research.CodeProviderUnsupported, "ahrefs", req.Action, false)
}

// Poll Ahrefs 没有异步任务，直接返回不支持。
func (a *Adapter) Poll(ctx context.Context, ref research.PollRef) (research.Outcome, error) {
	return research.Outcome{}, research.ProviderError(research.CodeProviderUnsupported, "ahrefs", "poll", false)
}

// 没有 Ahrefs 付费响应中的费用字段，费用保持 unknown。

func (a *Adapter) keywordMetrics(ctx context.Context, req research.Request) (research.Outcome, error) {
	data, err := a.client.get(ctx, "keywords-explorer/overview", url.Values{
		"select":   {"keyword,volume,difficulty,cpc,traffic_potential,intents"},
		"country":  {req.Country},
		"keywords": {strings.Join(req.Keywords, ",")},
	})
	if err != nil {
		return research.Outcome{}, err
	}
	var out []map[string]any
	for _, item := range rows(data, "keywords") {
		row := flattenIntents(pick(item, "keyword", "volume", "difficulty", "cpc", "traffic_potential"))
		// Ahrefs 的 volume 是搜索量；统一映射为 search_volume，null 由服务层显示 unknown。
		row["search_volume"] = row["volume"]
		out = append(out, row)
	}
	return research.Outcome{
		Rows:      out,
		Currency:  "USD",
		Missed:    nil,
		NoData:    missing(req.Keywords, out, "keyword", "volume"),
		Cacheable: true,
	}, nil
}

func (a *Adapter) keywordIdeas(ctx context.Context, req research.Request) (research.Outcome, error) {
	var rowsOut []map[string]any
	for _, seed := range req.Keywords {
		data, err := a.client.get(ctx, "keywords-explorer/matching-terms", url.Values{
			"select":   {"keyword,volume,difficulty,cpc,traffic_potential,intents"},
			"country":  {req.Country},
			"keywords": {seed},
			"limit":    {strconv.Itoa(req.Limit)},
			"order_by": {"volume:desc"},
		})
		if err != nil {
			return research.Outcome{}, err
		}
		for _, item := range rows(data, "keywords") {
			row := flattenIntents(pick(item, "keyword", "volume", "difficulty", "cpc", "traffic_potential"))
			row["search_volume"] = row["volume"]
			row["seed"] = seed
			rowsOut = append(rowsOut, row)
		}
	}
	return research.Outcome{Rows: rowsOut, Currency: "USD", Cacheable: true}, nil
}

func (a *Adapter) rankedKeywords(ctx context.Context, req research.Request) (research.Outcome, error) {
	target, mode := modeParams(req)
	data, err := a.client.get(ctx, "site-explorer/organic-keywords", url.Values{
		"select":   {"keyword,best_position,best_position_url,volume,sum_traffic,keyword_difficulty,cpc"},
		"target":   {target},
		"mode":     {mode},
		"country":  {req.Country},
		"date":     {today()},
		"limit":    {strconv.Itoa(req.Limit)},
		"order_by": {"sum_traffic:desc"},
	})
	if err != nil {
		return research.Outcome{}, err
	}
	var out []map[string]any
	for _, item := range rows(data, "keywords") {
		row := pick(item, "keyword", "best_position", "best_position_url", "volume", "sum_traffic", "keyword_difficulty", "cpc")
		row["position"] = row["best_position"]
		row["url"] = row["best_position_url"]
		row["search_volume"] = row["volume"]
		out = append(out, row)
	}
	return research.Outcome{Rows: out, Currency: "USD", Cacheable: true}, nil
}

func (a *Adapter) serp(ctx context.Context, req research.Request) (research.Outcome, error) {
	var out []map[string]any
	var missed []string
	for _, keyword := range req.Keywords {
		data, err := a.client.get(ctx, "serp-overview/serp-overview", url.Values{
			"select":        {"position,type,url,title,domain_rating,traffic,keywords"},
			"keyword":       {keyword},
			"country":       {req.Country},
			"top_positions": {strconv.Itoa(req.Depth)},
		})
		if err != nil {
			missed = append(missed, keyword)
			continue
		}
		organic := 0
		for _, item := range rows(data, "positions") {
			kinds := kindList(item["type"])
			position := any(nil)
			if contains(kinds, "organic") {
				organic++
				position = organic
			}
			out = append(out, map[string]any{
				"keyword":         keyword,
				"position":        position,
				"ahrefs_position": item["position"],
				"type":            strings.Join(kinds, ","),
				"url":             item["url"],
				"domain":          research.HostOf(stringValue(item["url"])),
				"title":           item["title"],
			})
		}
	}
	return research.Outcome{
		Rows:      out,
		Currency:  "USD",
		Missed:    missed,
		NoData:    missing(req.Keywords, out, "keyword", ""),
		Cacheable: true,
	}, nil
}

func (a *Adapter) competitors(ctx context.Context, req research.Request) (research.Outcome, error) {
	data, err := a.client.get(ctx, "site-explorer/organic-competitors", url.Values{
		"select":   {"competitor_domain,keywords_common,keywords_competitor,keywords_target,share,traffic,domain_rating"},
		"target":   {research.BareDomain(req.Target)},
		"country":  {req.Country},
		"date":     {today()},
		"mode":     {"subdomains"},
		"limit":    {strconv.Itoa(req.Limit)},
		"order_by": {"keywords_common:desc"},
	})
	if err != nil {
		return research.Outcome{}, err
	}
	out := make([]map[string]any, 0)
	for _, item := range rows(data, "competitors") {
		out = append(out, pick(item, "competitor_domain", "keywords_common", "keywords_competitor", "keywords_target", "share", "traffic", "domain_rating"))
	}
	return research.Outcome{Rows: out, Currency: "USD", Cacheable: true}, nil
}

func (a *Adapter) backlinks(ctx context.Context, req research.Request) (research.Outcome, error) {
	target, mode := modeParams(req)
	data, err := a.client.get(ctx, "site-explorer/refdomains", url.Values{
		"select":   {"domain,domain_rating,links_to_target,dofollow_links,first_seen,last_seen"},
		"target":   {target},
		"mode":     {mode},
		"history":  {"live"},
		"limit":    {strconv.Itoa(req.Limit)},
		"order_by": {"domain_rating:desc"},
	})
	if err != nil {
		return research.Outcome{}, err
	}
	out := make([]map[string]any, 0)
	for _, item := range rows(data, "refdomains") {
		out = append(out, pick(item, "domain", "domain_rating", "links_to_target", "dofollow_links", "first_seen", "last_seen"))
	}
	return research.Outcome{Rows: out, Currency: "USD", Cacheable: true}, nil
}

func (a *Adapter) topPages(ctx context.Context, req research.Request) (research.Outcome, error) {
	target, mode := modeParams(req)
	data, err := a.client.get(ctx, "site-explorer/top-pages", url.Values{
		"select":   {"url,sum_traffic,keywords,top_keyword,top_keyword_volume,top_keyword_best_position,referring_domains"},
		"target":   {target},
		"mode":     {mode},
		"country":  {req.Country},
		"date":     {today()},
		"limit":    {strconv.Itoa(req.Limit)},
		"order_by": {"sum_traffic:desc"},
	})
	if err != nil {
		return research.Outcome{}, err
	}
	out := make([]map[string]any, 0)
	for _, item := range rows(data, "pages") {
		out = append(out, pick(item, "url", "sum_traffic", "keywords", "top_keyword", "top_keyword_volume", "top_keyword_best_position", "referring_domains"))
	}
	return research.Outcome{Rows: out, Currency: "USD", Cacheable: true}, nil
}

func (a *Adapter) pagesByBacklinks(ctx context.Context, req research.Request) (research.Outcome, error) {
	target, mode := modeParams(req)
	data, err := a.client.get(ctx, "site-explorer/pages-by-backlinks", url.Values{
		"select":   {"url_to,title_target,http_code_target,refdomains_target,links_to_target,dofollow_to_target,first_seen_link"},
		"target":   {target},
		"mode":     {mode},
		"history":  {"live"},
		"limit":    {strconv.Itoa(req.Limit)},
		"order_by": {"refdomains_target:desc"},
	})
	if err != nil {
		return research.Outcome{}, err
	}
	out := make([]map[string]any, 0)
	for _, item := range rows(data, "pages") {
		out = append(out, pick(item, "url_to", "title_target", "http_code_target", "refdomains_target", "links_to_target", "dofollow_to_target", "first_seen_link"))
	}
	return research.Outcome{Rows: out, Currency: "USD", Cacheable: true}, nil
}

func (a *Adapter) linkGap(ctx context.Context, req research.Request) (research.Outcome, error) {
	target := research.BareDomain(req.Target)
	sites := append([]string{target}, req.Competitors...)
	lists := make([][]map[string]any, 0, len(sites))
	for _, site := range sites {
		sub := req
		sub.Action = research.ActionBacklinks
		sub.Target = site
		sub.ScopeMode = research.ScopeDomain
		sub.Limit = 1000
		outcome, err := a.backlinks(ctx, sub)
		if err != nil {
			return research.Outcome{}, err
		}
		lists = append(lists, outcome.Rows)
	}
	return research.Outcome{Rows: gapRows(target, req.Competitors, lists), Currency: "USD", Cacheable: true}, nil
}

func (a *Adapter) serpOverlap(ctx context.Context, req research.Request) (research.Outcome, error) {
	sub := req
	sub.Action = research.ActionSerp
	sub.Depth = 10
	base, err := a.serp(ctx, sub)
	if err != nil {
		return research.Outcome{}, err
	}
	base.Rows = overlapRows(req.Keywords, base.Rows)
	return base, nil
}

func kindList(value any) []string {
	switch typed := value.(type) {
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			out = append(out, stringValue(item))
		}
		return out
	case string:
		if typed == "" {
			return nil
		}
		return []string{typed}
	default:
		return nil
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

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func missing(keywords []string, rows []map[string]any, keywordField, volumeField string) []string {
	answered := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		keyword, _ := row[keywordField].(string)
		if volumeField != "" && row[volumeField] == nil {
			continue
		}
		if keyword != "" {
			answered[strings.ToLower(keyword)] = struct{}{}
		}
	}
	var out []string
	for _, keyword := range keywords {
		if _, ok := answered[strings.ToLower(keyword)]; !ok {
			out = append(out, keyword)
		}
	}
	return out
}

func overlapRows(keywords []string, rows []map[string]any) []map[string]any {
	type set struct {
		pages map[string]struct{}
		sites map[string]struct{}
	}
	top := make(map[string]*set, len(keywords))
	for _, keyword := range keywords {
		entry := &set{pages: map[string]struct{}{}, sites: map[string]struct{}{}}
		for _, row := range rows {
			if row["keyword"] != keyword {
				continue
			}
			url := stringValue(row["url"])
			if url != "" {
				entry.pages[url] = struct{}{}
			}
			host := research.HostOf(url)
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
			sharedPages, sharedSites := 0, 0
			for page := range left.pages {
				if _, ok := right.pages[page]; ok {
					sharedPages++
				}
			}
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
		rating any
		sites  []string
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
				entry = &found{rating: row["domain_rating"]}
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
			"domain_rating":       entry.rating,
			"competitors_linking": len(entry.sites),
			"links_to":            strings.Join(entry.sites, " "),
		})
	}
	return out
}
