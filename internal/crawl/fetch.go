// Package crawl 实现受限爬取、JS 渲染接口与页面规则证据。
// 抓取只使用本地 HTTP 与可注入渲染器，不调用旧 CLI、Playwright 包装或 shell 脚本。
package crawl

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/netproxy"
)

// Error 与契约层统一错误同形，便于上层用同一套错误码与 Retryable 语义处理。
type Error = contracts.Error

// 抓取与渲染使用的错误码。
const (
	// CodeDependencyMissing 表示缺少 Node、Lighthouse 或浏览器等外部运行时。
	CodeDependencyMissing = contracts.StatusDependencyMissing
	// CodeRedirectLoop 表示重定向回到已经请求过的 URL。
	CodeRedirectLoop = "redirect_loop"
	// CodeTooManyRedirects 表示超过允许的最大重定向跳数。
	CodeTooManyRedirects = "too_many_redirects"
	// CodeRedirectInvalid 表示 Location 头不是可用的 http(s) 地址。
	CodeRedirectInvalid = "redirect_invalid"
	// CodeTimeout 表示单次页面请求超时（页面级错误，不终止整次抓取）。
	CodeTimeout = "timeout"
	// CodeConnectionError 表示 DNS、TLS 或连接失败等传输层错误。
	CodeConnectionError = "connection_error"
	// CodeRenderFailed 表示注入的渲染器执行失败。
	CodeRenderFailed = "render_failed"
)

// 默认抓取参数。
const (
	crawlDefaultMaxPages       = 20
	crawlDefaultConcurrency    = 4
	crawlDefaultRedirects      = 10
	crawlDefaultRequestTimeout = 10 * time.Second
	crawlMaxBodyBytes          = 5 * 1024 * 1024
	crawlMaxRobotsBytes        = 512 * 1024
	crawlUserAgent             = "GoSeoBot/0.1 (+https://seogo.local/bot)"
)

// CrawlOptions 控制一次抓取的规模、限速与超时。
type CrawlOptions struct {
	// Seeds 是起始 URL 列表；必须为绝对 http(s) 地址。
	Seeds []string
	// MaxPages 是本次抓取最多读取的页面数；<=0 时使用默认 20。
	MaxPages int
	// MaxDepth 是链接跟踪深度，0 表示只抓种子页。
	MaxDepth int
	// Concurrency 是整次抓取的 worker 数上限；同主机请求仍按 robots 间隔串行。
	Concurrency int
	// RequestTimeout 是单次请求超时；<=0 时使用默认 10s。不限制整次抓取。
	RequestTimeout time.Duration
	// MaxRedirects 是单条链允许的最大重定向跳数；<=0 时使用默认 10。
	MaxRedirects int
	// UserAgent 覆盖默认爬虫标识。
	UserAgent string
}

func (o CrawlOptions) normalized() CrawlOptions {
	if o.MaxPages <= 0 {
		o.MaxPages = crawlDefaultMaxPages
	}
	if o.MaxDepth < 0 {
		o.MaxDepth = 0
	}
	if o.Concurrency <= 0 {
		o.Concurrency = crawlDefaultConcurrency
	}
	if o.RequestTimeout <= 0 {
		o.RequestTimeout = crawlDefaultRequestTimeout
	}
	if o.MaxRedirects <= 0 {
		o.MaxRedirects = crawlDefaultRedirects
	}
	if o.UserAgent == "" {
		o.UserAgent = crawlUserAgent
	}
	return o
}

// RedirectHop 记录一次重定向跳转。
type RedirectHop struct {
	// From 是发起重定向的 URL。
	From string `json:"from"`
	// Status 是 3xx 状态码。
	Status int `json:"status"`
	// Location 是解析后的目标地址。
	Location string `json:"location"`
}

// CanonicalEvidence 是 canonical 声明的解析结果。
type CanonicalEvidence struct {
	// Status 取值 missing、single、duplicate、conflicting、outside-head-only 或 invalid。
	Status string `json:"status"`
	// URL 是选中的 canonical 绝对地址；缺失时为空。
	URL string `json:"url,omitempty"`
	// Mismatch 表示 canonical 与最终 URL 不是同一页面。
	Mismatch bool `json:"mismatch"`
	// Candidates 是全部候选声明，保留原始值与忽略原因作为证据。
	Candidates []CanonicalCandidate `json:"candidates,omitempty"`
}

// CanonicalCandidate 是一条 canonical 候选声明。
type CanonicalCandidate struct {
	// Source 取值 html-head、html-body 或 http-header。
	Source string `json:"source"`
	// Raw 是声明中的原始地址。
	Raw string `json:"raw"`
	// Resolved 是解析后的绝对地址；无法解析时为空。
	Resolved string `json:"resolved,omitempty"`
	// IgnoredReason 说明该候选为何不参与选择。
	IgnoredReason string `json:"ignoredReason,omitempty"`
}

// RuleFinding 是一条页面规则命中及证据。
type RuleFinding struct {
	// ID 是规则标识，与上游规则命名保持一致。
	ID string `json:"id"`
	// Category 是规则分组，例如 metadata、canonical、response。
	Category string `json:"category"`
	// Severity 取值 high、medium、low。
	Severity string `json:"severity"`
	// Title 是面向人的规则标题。
	Title string `json:"title"`
	// Detail 是本次命中的具体证据。
	Detail string `json:"detail"`
}

// PageEvidence 是单个 URL 的抓取与规则证据。
type PageEvidence struct {
	// RequestedURL 是发起请求时的 URL。
	RequestedURL string `json:"requestedUrl"`
	// FinalURL 是重定向结束后的最终 URL。
	FinalURL string `json:"finalUrl"`
	// HTTPStatus 是最终响应状态码；请求失败时为 0。
	HTTPStatus int `json:"httpStatus"`
	// ContentType 是最终响应声明的内容类型。
	ContentType string `json:"contentType,omitempty"`
	// Title 是页面标题。
	Title string `json:"title,omitempty"`
	// MetaDescription 是页面描述。
	MetaDescription string `json:"metaDescription,omitempty"`
	// Canonical 是 canonical 声明证据。
	Canonical CanonicalEvidence `json:"canonical"`
	// Rules 是命中的规则列表。
	Rules []RuleFinding `json:"rules,omitempty"`
	// RedirectChain 是重定向证据。
	RedirectChain []RedirectHop `json:"redirectChain,omitempty"`
	// DurationMS 是最终页面的抓取耗时，用于慢响应证据。
	DurationMS int64 `json:"durationMs"`
	// ErrorCode 是页面级错误码；为空表示请求成功完成。
	ErrorCode string `json:"errorCode,omitempty"`
	// ErrorMessage 是页面级错误的说明。
	ErrorMessage string `json:"errorMessage,omitempty"`
	// Render 仅由 Render 填充，保存原始与渲染后文档的差异。
	Render *RenderDiff `json:"render,omitempty"`

	// html 保留原始 HTML，供解析与渲染对比使用，不参与 JSON 输出。
	html string
	// headers 是最终响应头（键统一小写）。
	headers map[string]string
	// rawHeader 保留最终响应的原始头，供 Link 头 hreflang 等多值声明使用，
	// 不参与 JSON 输出（headers 每个键只保留首个值，会丢失多值 Link）。
	rawHeader http.Header
	// parsed 是解析后的文档结构。
	parsed *parsedPage
	// skip 记录抓取被跳过时的原因；为 nil 表示已尝试请求。
	skip *SkipRecord
}

// SkipRecord 记录被跳过的 URL 与原因。
type SkipRecord struct {
	// URL 是被跳过的地址。
	URL string `json:"url"`
	// Reason 取值 robots_disallowed、robots_deferred、max_pages、invalid_url 等。
	Reason string `json:"reason"`
	// Detail 是补充说明。
	Detail string `json:"detail,omitempty"`
}

// hostLimiter 串行化同主机请求的起始时间，实现 robots Crawl-delay 与基础限速。
// 跨主机请求不互相阻塞。
type hostLimiter struct {
	mu     sync.Mutex
	states map[string]*hostState
}

type hostState struct {
	last  time.Time
	delay time.Duration
}

func newHostLimiter() *hostLimiter {
	return &hostLimiter{states: make(map[string]*hostState)}
}

// setDelay 设置主机请求间隔，超过 10 秒的声明按 10 秒处理。
func (l *hostLimiter) setDelay(host string, delay time.Duration) {
	if delay < 0 {
		delay = 0
	}
	if delay > 10*time.Second {
		delay = 10 * time.Second
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.state(host).delay = delay
}

func (l *hostLimiter) state(host string) *hostState {
	st, ok := l.states[host]
	if !ok {
		st = &hostState{}
		l.states[host] = st
	}
	return st
}

// wait 阻塞到该主机允许下一次请求，并占用这个时间窗。
func (l *hostLimiter) wait(ctx context.Context, host string) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		st := l.state(host)
		now := time.Now()
		next := st.last.Add(st.delay)
		if !now.Before(next) {
			st.last = now
			l.mu.Unlock()
			return nil
		}
		wait := next.Sub(now)
		l.mu.Unlock()

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// engine 持有一次抓取周期内的 HTTP 客户端、限速器与 robots 缓存。
type engine struct {
	opts    CrawlOptions
	client  *http.Client
	plain   *http.Client
	limiter *hostLimiter
	robots  *robotsCache
}

func newEngine(opts CrawlOptions) *engine {
	opts = opts.normalized()
	transport := &http.Transport{
		Proxy:               netproxy.Proxy,
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: opts.Concurrency + 2,
		IdleConnTimeout:     30 * time.Second,
	}
	return &engine{
		opts:    opts,
		client:  &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		plain:   &http.Client{Transport: transport},
		limiter: newHostLimiter(),
		robots:  newRobotsCache(),
	}
}

// crawlURL 解析并规范化一个绝对 URL。
func crawlParseURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("解析 URL 失败: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("仅支持 http(s) URL: %s", raw)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("URL 缺少主机: %s", raw)
	}
	parsed.Fragment = ""
	return parsed, nil
}

// crawlReadBody 读取响应体，超过上限时截断并返回是否发生截断。
func crawlReadBody(r io.Reader, limit int64) (string, bool, error) {
	limited := io.LimitReader(r, limit+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return "", false, err
	}
	truncated := int64(len(data)) > limit
	if truncated {
		data = data[:limit]
	}
	return string(data), truncated, nil
}

// crawlHeaderMap 把响应头转换为小写键的字符串映射。
func crawlHeaderMap(header http.Header) map[string]string {
	result := make(map[string]string, len(header))
	for key, values := range header {
		if len(values) == 0 {
			continue
		}
		result[strings.ToLower(key)] = values[0]
	}
	return result
}

// crawlIsHTML 判断内容类型是否为可分析的 HTML。
func crawlIsHTML(contentType string) bool {
	lower := strings.ToLower(contentType)
	return strings.Contains(lower, "text/html") || strings.Contains(lower, "application/xhtml+xml")
}

// fetch 抓取单个页面：先经 robots 判定与限速，再逐跳手动跟随重定向。
// 返回的 error 只表示整次抓取被取消；页面级失败写入 PageEvidence。
func (e *engine) fetch(ctx context.Context, requested string, respectRobots bool) (PageEvidence, *SkipRecord, error) {
	evidence := PageEvidence{RequestedURL: requested}

	target, err := crawlParseURL(requested)
	if err != nil {
		return evidence, &SkipRecord{URL: requested, Reason: "invalid_url", Detail: err.Error()}, nil
	}
	evidence.RequestedURL = target.String()

	if respectRobots {
		decision, robotsErr := e.robots.lookup(ctx, e, target)
		if robotsErr != nil {
			return evidence, nil, robotsErr
		}
		if decision != nil {
			if decision.Deferred {
				skip := &SkipRecord{URL: target.String(), Reason: "robots_deferred", Detail: decision.Reason}
				evidence.skip = skip
				return evidence, skip, nil
			}
			if !decision.Allowed {
				skip := &SkipRecord{URL: target.String(), Reason: "robots_disallowed", Detail: decision.MatchedLine}
				evidence.skip = skip
				return evidence, skip, nil
			}
			if decision.Delay > 0 {
				e.limiter.setDelay(target.Host, decision.Delay)
			}
		}
	}

	current := target
	visited := map[string]bool{current.String(): true}
	var chain []RedirectHop
	started := time.Now()

	for {
		if err := e.limiter.wait(ctx, current.Host); err != nil {
			return evidence, nil, err
		}

		hopCtx, cancel := context.WithTimeout(ctx, e.opts.RequestTimeout)
		req, reqErr := http.NewRequestWithContext(hopCtx, http.MethodGet, current.String(), nil)
		if reqErr != nil {
			cancel()
			evidence.ErrorCode = CodeRedirectInvalid
			evidence.ErrorMessage = reqErr.Error()
			return evidence, nil, nil
		}
		req.Header.Set("User-Agent", e.opts.UserAgent)
		req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")

		resp, doErr := e.client.Do(req)
		if doErr != nil {
			cancel()
			if ctx.Err() != nil {
				return evidence, nil, ctx.Err()
			}
			if errors.Is(doErr, context.DeadlineExceeded) || hopCtx.Err() == context.DeadlineExceeded {
				evidence.ErrorCode = CodeTimeout
				evidence.ErrorMessage = fmt.Sprintf("请求 %s 超时（%s）", current.String(), e.opts.RequestTimeout)
				evidence.DurationMS = time.Since(started).Milliseconds()
				return evidence, nil, nil
			}
			evidence.ErrorCode = CodeConnectionError
			evidence.ErrorMessage = doErr.Error()
			evidence.DurationMS = time.Since(started).Milliseconds()
			return evidence, nil, nil
		}

		body, truncated, readErr := crawlReadBody(resp.Body, crawlMaxBodyBytes)
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			if ctx.Err() != nil {
				return evidence, nil, ctx.Err()
			}
			evidence.ErrorCode = CodeConnectionError
			evidence.ErrorMessage = readErr.Error()
			evidence.DurationMS = time.Since(started).Milliseconds()
			return evidence, nil, nil
		}
		_ = truncated

		headers := crawlHeaderMap(resp.Header)

		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			location := headers["location"]
			if location == "" {
				evidence.HTTPStatus = resp.StatusCode
				evidence.ErrorCode = CodeRedirectInvalid
				evidence.ErrorMessage = "重定向响应缺少 Location"
				evidence.DurationMS = time.Since(started).Milliseconds()
				return evidence, nil, nil
			}
			next, resolveErr := current.Parse(location)
			if resolveErr != nil || (next.Scheme != "http" && next.Scheme != "https") || next.Host == "" {
				evidence.HTTPStatus = resp.StatusCode
				evidence.ErrorCode = CodeRedirectInvalid
				evidence.ErrorMessage = "Location 不是可用的 http(s) 地址: " + location
				evidence.DurationMS = time.Since(started).Milliseconds()
				return evidence, nil, nil
			}
			next.Fragment = ""
			chain = append(chain, RedirectHop{From: current.String(), Status: resp.StatusCode, Location: next.String()})
			evidence.RedirectChain = chain
			if visited[next.String()] {
				evidence.ErrorCode = CodeRedirectLoop
				evidence.ErrorMessage = fmt.Sprintf("重定向回到已请求的地址 %s", next.String())
				evidence.FinalURL = next.String()
				evidence.DurationMS = time.Since(started).Milliseconds()
				return evidence, nil, nil
			}
			if len(chain) > e.opts.MaxRedirects {
				evidence.ErrorCode = CodeTooManyRedirects
				evidence.ErrorMessage = fmt.Sprintf("重定向超过 %d 跳仍未结束", e.opts.MaxRedirects)
				evidence.FinalURL = next.String()
				evidence.DurationMS = time.Since(started).Milliseconds()
				return evidence, nil, nil
			}
			visited[next.String()] = true
			current = next
			continue
		}

		evidence.HTTPStatus = resp.StatusCode
		evidence.FinalURL = current.String()
		evidence.ContentType = headers["content-type"]
		evidence.DurationMS = time.Since(started).Milliseconds()
		evidence.headers = headers
		evidence.rawHeader = resp.Header
		evidence.html = body
		return evidence, nil, nil
	}
}

// crawlAnalyze 对成功取得的 HTML 做解析、canonical 与规则评估。
func (e *engine) analyze(evidence *PageEvidence) {
	if evidence.ErrorCode != "" || evidence.HTTPStatus == 0 {
		return
	}
	if !crawlIsHTML(evidence.ContentType) {
		return
	}
	parsed := parseHTML(evidence.html, evidence.FinalURL)
	// HTTP Link 头的 hreflang 与 HTML head 声明同权参与检查，来源标记为 http-header。
	MergeHreflangFromHeader(parsed, evidence.rawHeader)
	evidence.parsed = parsed
	evidence.Title = parsed.title
	evidence.MetaDescription = parsed.description

	canonical := parseCanonical(parsed, evidence.headers, evidence.FinalURL)
	if canonical.Status == "single" || canonical.Status == "duplicate" {
		canonical.Mismatch = canonical.URL != "" && !samePageURL(canonical.URL, evidence.FinalURL)
	}
	evidence.Canonical = canonical

	evidence.Rules = evaluateRules(ruleInput{
		status:    evidence.HTTPStatus,
		headers:   evidence.headers,
		parsed:    parsed,
		canonical: canonical,
		signals:   evaluateMetaRobots(evidence.headers, parsed),
		chain:     evidence.RedirectChain,
		duration:  time.Duration(evidence.DurationMS) * time.Millisecond,
		requested: evidence.RequestedURL,
		finalURL:  evidence.FinalURL,
	})
}

// FetchPage 抓取单个 URL 并返回页面证据，不检查 robots。
// 供性能回退等只读场景复用同一套重定向、限速与解析逻辑。
func FetchPage(ctx context.Context, rawURL string, opts CrawlOptions) (PageEvidence, error) {
	e := newEngine(opts)
	evidence, _, err := e.fetch(ctx, rawURL, false)
	if err != nil {
		return evidence, err
	}
	if evidence.skip != nil {
		return evidence, &Error{Code: evidence.skip.Reason, Message: evidence.skip.Detail}
	}
	e.analyze(&evidence)
	return evidence, nil
}
