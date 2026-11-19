package crawl

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"mygo-seo/internal/contracts"
)

// CrawlResult 是一次抓取的汇总结果。
type CrawlResult struct {
	// Status 取值 complete 或 partial；有页面级错误、跳过或未抓完时为 partial。
	Status string `json:"status"`
	// Pages 是已尝试的页面证据，按抓取完成顺序排列。
	Pages []PageEvidence `json:"pages"`
	// Skipped 是未发起请求的 URL 及原因。
	Skipped []SkipRecord `json:"skipped,omitempty"`
	// Warnings 是面向调用方的说明，不替代页面证据。
	Warnings []string `json:"warnings,omitempty"`
	// PagesRead 是实际完成的页面请求数（含错误页）。
	PagesRead int `json:"pagesRead"`
}

// queueItem 是抓取队列中的一项。
type queueItem struct {
	url   string
	depth int
}

// fetchOutcome 是 worker 返回给调度器的结果。
type fetchOutcome struct {
	item     queueItem
	evidence PageEvidence
	skip     *SkipRecord
	err      error
}

// Crawl 从 opts.Seeds 出发做受限的广度优先抓取：遵守 robots 与 Crawl-delay，
// 同主机并发受限，重定向逐跳记录；页面级失败写入证据并继续，整次取消立即返回。
func Crawl(ctx context.Context, scope contracts.Scope, opts CrawlOptions) (CrawlResult, error) {
	result := CrawlResult{Status: contracts.StatusComplete}
	if err := scope.Validate(); err != nil {
		return result, err
	}
	normalized := opts.normalized()
	if len(normalized.Seeds) == 0 {
		return result, &Error{Code: contracts.CodeInvalidParams, Message: "CrawlOptions.Seeds 不能为空"}
	}

	queue := make([]queueItem, 0, len(normalized.Seeds))
	hosts := make(map[string]bool)
	visited := make(map[string]bool)
	for _, seed := range normalized.Seeds {
		parsed, parseErr := crawlParseURL(seed)
		if parseErr != nil {
			result.Skipped = append(result.Skipped, SkipRecord{URL: seed, Reason: "invalid_url", Detail: parseErr.Error()})
			continue
		}
		key := parsed.String()
		if visited[key] {
			continue
		}
		visited[key] = true
		queue = append(queue, queueItem{url: key, depth: 0})
		hosts[parsed.Host] = true
	}
	if len(queue) == 0 {
		result.Status = contracts.StatusFailed
		return result, &Error{Code: contracts.CodeInvalidParams, Message: "没有可用的种子 URL"}
	}

	engine := newEngine(normalized)
	jobs := make(chan queueItem)
	outcomes := make(chan fetchOutcome)
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	for i := 0; i < normalized.Concurrency; i++ {
		go func() {
			for item := range jobs {
				evidence, skip, err := engine.fetch(workerCtx, item.url, true)
				outcome := fetchOutcome{item: item, evidence: evidence, skip: skip, err: err}
				select {
				case outcomes <- outcome:
				case <-workerCtx.Done():
					return
				}
			}
		}()
	}

	pending := 0
	for len(queue) > 0 || pending > 0 {
		// MaxPages 以“已读取 + 在途”计数；达到上限且无在途请求时结束调度，
		// 否则 dispatch 为 nil 且 outcomes 无新结果会导致永久阻塞。
		canDispatch := len(queue) > 0 && pending < normalized.Concurrency && result.PagesRead+pending < normalized.MaxPages
		if !canDispatch && pending == 0 {
			break
		}
		var dispatch chan queueItem
		var next queueItem
		if canDispatch {
			dispatch = jobs
			next = queue[0]
		}

		select {
		case <-ctx.Done():
			close(jobs)
			return result, ctx.Err()
		case dispatch <- next:
			queue = queue[1:]
			pending++
		case outcome := <-outcomes:
			pending--
			if outcome.err != nil {
				result.Status = contracts.StatusPartial
				result.Warnings = append(result.Warnings, "页面抓取在取消后中断: "+outcome.item.url)
				continue
			}
			if outcome.skip != nil {
				result.Skipped = append(result.Skipped, *outcome.skip)
				continue
			}
			evidence := outcome.evidence
			engine.analyze(&evidence)
			result.Pages = append(result.Pages, evidence)
			result.PagesRead++
			if evidence.ErrorCode != "" {
				result.Status = contracts.StatusPartial
			}
			if outcome.item.depth >= normalized.MaxDepth || evidence.parsed == nil || evidence.ErrorCode != "" {
				continue
			}
			for _, link := range evidence.parsed.links {
				if !link.Internal || link.Resolved == "" || !hosts[linkHost(link.Resolved)] {
					continue
				}
				parsed, parseErr := crawlParseURL(link.Resolved)
				if parseErr != nil {
					continue
				}
				key := parsed.String()
				if visited[key] {
					continue
				}
				visited[key] = true
				queue = append(queue, queueItem{url: key, depth: outcome.item.depth + 1})
			}
		}
	}
	close(jobs)
	// 排空可能仍在途的结果，保证 worker 可退出。
	for pending > 0 {
		outcome := <-outcomes
		pending--
		if outcome.err == nil && outcome.skip == nil {
			evidence := outcome.evidence
			engine.analyze(&evidence)
			result.Pages = append(result.Pages, evidence)
			result.PagesRead++
		}
	}

	if len(queue) > 0 {
		result.Warnings = append(result.Warnings,
			fmt.Sprintf("达到 MaxPages=%d，仍有 %d 个 URL 未抓取", normalized.MaxPages, len(queue)))
		result.Status = contracts.StatusPartial
	}
	if len(result.Skipped) > 0 && result.Status == contracts.StatusComplete {
		result.Status = contracts.StatusPartial
	}
	sort.SliceStable(result.Skipped, func(i, j int) bool { return result.Skipped[i].URL < result.Skipped[j].URL })
	return result, nil
}

// linkHost 提取绝对 URL 的主机。
func linkHost(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return parsed.Host
}

// samePageURL 判断两个 URL 是否指向同一页面：忽略片段与路径末尾斜杠。
func samePageURL(left, right string) bool {
	return normalizePageURL(left) == normalizePageURL(right)
}

// normalizePageURL 规范化页面 URL 用于比较；解析失败时退化为去斜杠字符串。
func normalizePageURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return strings.TrimSuffix(strings.TrimSpace(raw), "/")
	}
	parsed.Fragment = ""
	parsed.Path = strings.TrimSuffix(parsed.Path, "/")
	return parsed.String()
}
