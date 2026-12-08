package crawl

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// robotsDecision 是一次 robots.txt 判定的结果。
type robotsDecision struct {
	// Allowed 表示是否允许抓取该 URL。
	Allowed bool `json:"allowed"`
	// Deferred 表示 robots.txt 暂时不可判定（5xx、429 或网络错误）。
	Deferred bool `json:"deferred"`
	// Reason 是延迟判定的原因。
	Reason string `json:"reason,omitempty"`
	// MatchedLine 是命中的 Disallow/Allow 原文，用作证据。
	MatchedLine string `json:"matchedLine,omitempty"`
	// Delay 是 Crawl-delay 转换后的请求间隔。
	Delay time.Duration `json:"-"`
	// Status 是 robots.txt 响应状态码；网络错误时为 0。
	Status int `json:"status"`
}

// robotsCache 按源站缓存 robots.txt 判定，避免每个 URL 重复下载。
type robotsCache struct {
	mu      sync.Mutex
	entries map[string]*robotsEntry
}

type robotsEntry struct {
	once     sync.Once
	decision *robotsDecision
	groups   []robotsGroup
	text     string
	err      error
}

func newRobotsCache() *robotsCache {
	return &robotsCache{entries: make(map[string]*robotsEntry)}
}

// lookup 返回目标 URL 的 robots 判定。robots.txt 采用 okhttp/Google 风格的
// 最长匹配与 Allow 优先：404 视为无限制，5xx/429/网络错误视为延迟（deferred）。
func (c *robotsCache) lookup(ctx context.Context, e *engine, target *url.URL) (*robotsDecision, error) {
	origin := target.Scheme + "://" + target.Host
	c.mu.Lock()
	entry, ok := c.entries[origin]
	if !ok {
		entry = &robotsEntry{}
		c.entries[origin] = entry
	}
	c.mu.Unlock()

	entry.once.Do(func() {
		entry.decision, entry.groups, entry.text, entry.err = c.fetchRobots(ctx, e, origin, target)
	})
	if entry.err != nil {
		return nil, entry.err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if entry.decision == nil {
		return &robotsDecision{Allowed: true}, nil
	}
	// robots.txt 本身暂时不可判定（5xx/429/网络不可达）时，整站判定必须继承
	// 延迟语义：此处先于路径规则短路，否则 robotsEvaluateRFC 会返回
	// Allowed:true 并丢掉 Deferred/Reason，令 fetch.go 的 robots_deferred
	// 保护形同虚设（RFC 9309 §2.3.1.4：暂不可用时不得视为无限制）。
	if entry.decision.Deferred {
		decision := *entry.decision
		decision.Allowed = false
		if decision.Reason == "" {
			decision.Reason = "robots.txt 暂不可用，暂缓抓取"
		}
		return &decision, nil
	}
	// 同样的 robots 文本对不同路径给出不同判定，逐次计算。
	// 按 RFC 9309 只遵守最特定的一个 UA 组（最长 UA 名匹配）。
	decision, matched := robotsEvaluateRFC(entry.groups, e.opts.UserAgent, target)
	decision.Status = entry.decision.Status
	if !decision.Allowed {
		decision.MatchedLine = matched
	}
	decision.Delay = entry.decision.Delay
	return &decision, nil
}

// allowAllRobots 返回一个全允许的缓存，用于不检查 robots 的单页抓取。
func allowAllRobots() *robotsCache {
	return &robotsCache{entries: make(map[string]*robotsEntry)}
}

// fetchRobots 下载并解析一个源站的 robots.txt。
func (c *robotsCache) fetchRobots(ctx context.Context, e *engine, origin string, target *url.URL) (*robotsDecision, []robotsGroup, string, error) {
	decision := &robotsDecision{Allowed: true}
	robotsURL := origin + "/robots.txt"

	requestCtx, cancel := context.WithTimeout(ctx, e.opts.RequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, robotsURL, nil)
	if err != nil {
		return decision, nil, "", nil
	}
	req.Header.Set("User-Agent", e.opts.UserAgent)

	if err := e.limiter.wait(ctx, target.Host); err != nil {
		return nil, nil, "", err
	}

	resp, err := e.plain.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, "", ctx.Err()
		}
		// RFC 9309 §2.3.1.4：robots.txt 暂时不可达（连接被拒、超时、TLS 失败等）
		// 不得视为“无限制”，而是暂缓抓取，等待 robots.txt 恢复后再判定。
		decision.Allowed = false
		decision.Deferred = true
		decision.Reason = fmt.Sprintf("robots.txt 不可达，暂缓抓取: %v", err)
		return decision, nil, "", nil
	}
	defer resp.Body.Close()
	decision.Status = resp.StatusCode

	body, _, readErr := crawlReadBody(io.LimitReader(resp.Body, crawlMaxRobotsBytes), crawlMaxRobotsBytes)
	if readErr != nil {
		// 拿到状态行但响应体残缺，等同于无法判定规则，同样暂缓抓取。
		decision.Allowed = false
		decision.Deferred = true
		decision.Reason = fmt.Sprintf("robots.txt 响应体读取失败，暂缓抓取: %v", readErr)
		return decision, nil, "", nil
	}

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		// 正常 robots.txt。
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		// 429/5xx 代表限流或服务端故障，规则未知，暂缓抓取（RFC 9309 §2.3.1.4）。
		decision.Allowed = false
		decision.Deferred = true
		decision.Reason = fmt.Sprintf("robots.txt 返回 HTTP %d，暂缓抓取", resp.StatusCode)
		return decision, nil, body, nil
	default:
		// 4xx（除 429）视为没有 robots.txt，按无限制处理（RFC 9309 §2.3.1）。
		return decision, nil, body, nil
	}

	groups, delay := parseRobots(body)
	decision.Delay = delay
	return decision, groups, body, nil
}

// robotsGroup 是一组针对同一批 user-agent 的规则。
type robotsGroup struct {
	agents []string
	rules  []robotsRule
}

// robotsRule 是一条 Allow/Disallow 规则。
type robotsRule struct {
	allow   bool
	pattern string
}

// parseRobots 解析 robots.txt，返回规则组与对任意 UA 生效的最大 Crawl-delay。
func parseRobots(text string) ([]robotsGroup, time.Duration) {
	var groups []robotsGroup
	var current *robotsGroup
	var maxDelay time.Duration
	seenRule := false

	for _, rawLine := range strings.Split(text, "\n") {
		line := rawLine
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)

		switch key {
		case "user-agent":
			if current == nil || seenRule {
				groups = append(groups, robotsGroup{})
				current = &groups[len(groups)-1]
				seenRule = false
			}
			current.agents = append(current.agents, strings.ToLower(value))
		case "allow", "disallow":
			if current == nil {
				continue
			}
			seenRule = true
			pattern := normalizeRobotsPattern(value)
			if pattern == "" {
				continue
			}
			current.rules = append(current.rules, robotsRule{allow: key == "allow", pattern: pattern})
		case "crawl-delay":
			if seconds, err := strconv.ParseFloat(value, 64); err == nil && seconds > 0 {
				delay := time.Duration(seconds * float64(time.Second))
				if delay > maxDelay {
					maxDelay = delay
				}
			}
		}
	}
	return groups, maxDelay
}

// normalizeRobotsPattern 规范化路径模式；空 Disallow 表示允许全部。
func normalizeRobotsPattern(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	return value
}

// robotsEvaluate 计算目标 URL 对指定 UA 的判定，返回是否允许与命中规则原文。
func robotsEvaluate(groups []robotsGroup, userAgent string, target *url.URL) (robotsDecision, string) {
	ua := strings.ToLower(userAgent)
	// 取最匹配的 UA 组：优先具体 UA 名，其次 *；同 UA 的规则合并。
	var matchedAgents []string
	for _, group := range groups {
		for _, agent := range group.agents {
			if agent == "*" {
				continue
			}
			if strings.Contains(ua, agent) {
				matchedAgents = append(matchedAgents, agent)
			}
		}
	}

	path := target.EscapedPath()
	if path == "" {
		path = "/"
	}
	if target.RawQuery != "" {
		path += "?" + target.RawQuery
	}

	bestLen := -1
	bestAllow := true
	bestLine := ""
	consider := func(rule robotsRule) {
		if !robotsMatch(rule.pattern, path) {
			return
		}
		length := len(rule.pattern)
		// 更长模式优先；同长度时 Allow 优先。
		if length > bestLen || (length == bestLen && rule.allow && !bestAllow) {
			bestLen = length
			bestAllow = rule.allow
			verdict := "Disallow: "
			if rule.allow {
				verdict = "Allow: "
			}
			bestLine = verdict + rule.pattern
		}
	}

	if len(matchedAgents) > 0 {
		for _, group := range groups {
			for _, agent := range group.agents {
				for _, matched := range matchedAgents {
					if agent == matched {
						for _, rule := range group.rules {
							consider(rule)
						}
					}
				}
			}
		}
	}
	if bestLen < 0 {
		// 回退到 * 组。
		for _, group := range groups {
			for _, agent := range group.agents {
				if agent == "*" {
					for _, rule := range group.rules {
						consider(rule)
					}
				}
			}
		}
	}

	decision := robotsDecision{Allowed: bestLen < 0 || bestAllow}
	return decision, bestLine
}

// parseRobotsWithSitemaps 在分组解析之外额外收集 Sitemap 行，供健康审计使用。
func parseRobotsWithSitemaps(text string) ([]robotsGroup, []string) {
	groups, _ := parseRobots(text)
	var sitemaps []string
	for _, rawLine := range strings.Split(text, "\n") {
		line := rawLine
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && strings.EqualFold(strings.TrimSpace(key), "Sitemap") {
			sitemaps = append(sitemaps, strings.TrimSpace(value))
		}
	}
	return groups, sitemaps
}

// isValidSitemapURL 判定 Sitemap 行是否为 Google 接受的绝对 http(s) 地址。
func isValidSitemapURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// looksLikeHTMLRobots 检测 robots.txt 响应是否误返回 HTML 页面。
func looksLikeHTMLRobots(body string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(body))
	return strings.HasPrefix(trimmed, "<!doctype html") || strings.HasPrefix(trimmed, "<html")
}

// exceedsRobotsWarningLimit 判断是否超过 Google 的 500 KiB 截断阈值。
func exceedsRobotsWarningLimit(size int) bool {
	return size > 500*1024
}

// robotsEvaluateRFC 按 RFC 9309 选择一个最特定 UA 组后只应用该组规则。
// 与 robotsEvaluate 的“合并所有匹配组”不同，此处严格按最长 UA 名匹配，
// 命中多个组时合并同长度组；未命中任何具体组时回退到 *。
func robotsEvaluateRFC(groups []robotsGroup, userAgent string, target *url.URL) (robotsDecision, string) {
	ua := strings.ToLower(userAgent)
	bestLen := 0
	matched := map[string]bool{}
	for _, group := range groups {
		for _, agent := range group.agents {
			if agent == "*" {
				continue
			}
			if !strings.Contains(ua, agent) {
				continue
			}
			if len(agent) > bestLen {
				bestLen = len(agent)
				matched = map[string]bool{agent: true}
			} else if len(agent) == bestLen {
				matched[agent] = true
			}
		}
	}

	path := target.EscapedPath()
	if path == "" {
		path = "/"
	}
	if target.RawQuery != "" {
		path += "?" + target.RawQuery
	}
	bestPattern := -1
	allow := true
	line := ""
	consider := func(rule robotsRule) {
		if !robotsMatch(rule.pattern, path) {
			return
		}
		length := len(rule.pattern)
		if length > bestPattern || (length == bestPattern && rule.allow && !allow) {
			bestPattern = length
			allow = rule.allow
			verdict := "Disallow: "
			if rule.allow {
				verdict = "Allow: "
			}
			line = verdict + rule.pattern
		}
	}

	considerGroup := func(want map[string]bool, wildcard bool) {
		for _, group := range groups {
			use := false
			for _, agent := range group.agents {
				if wildcard && agent == "*" {
					use = true
				}
				if want[agent] {
					use = true
				}
			}
			if use {
				for _, rule := range group.rules {
					consider(rule)
				}
			}
		}
	}
	if bestLen > 0 {
		considerGroup(matched, false)
	} else {
		considerGroup(nil, true)
	}
	return robotsDecision{Allowed: bestPattern < 0 || allow}, line
}

// robotsMatch 按 robots.txt 规范做前缀匹配，支持 * 与 $。
func robotsMatch(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	if anchored {
		pattern = strings.TrimSuffix(pattern, "$")
	}
	if !strings.Contains(pattern, "*") {
		if anchored {
			return path == pattern
		}
		return strings.HasPrefix(path, pattern)
	}
	parts := strings.Split(pattern, "*")
	position := 0
	for index, part := range parts {
		if part == "" {
			continue
		}
		found := strings.Index(path[position:], part)
		if found < 0 {
			return false
		}
		if index == 0 && found != 0 {
			return false
		}
		position += found + len(part)
	}
	if anchored {
		return position == len(path)
	}
	return true
}
