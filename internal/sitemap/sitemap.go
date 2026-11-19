// Package sitemap 提供全站 SEO 体检所需的 sitemap URL 发现与递归解析。
// 只读取 http(s) 资源，不执行脚本，也不展开 XML 外部实体。
package sitemap

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
)

const (
	// defaultURLLimit 是 limit<=0 时使用的 URL 数量默认值。
	defaultURLLimit = 5000
	// maxURLLimit 是 URL 数量硬上限。
	maxURLLimit = 20000
	// maxResponseBytes 是单个 sitemap 响应体的读取上限。
	maxResponseBytes = 20 << 20
	// maxRobotsBytes 是 robots.txt 的读取上限。
	maxRobotsBytes = 512 << 10
	// maxRobotsSitemaps 是 robots.txt 中最多采纳的 Sitemap 行数。
	maxRobotsSitemaps = 20
	// maxSitemapDepth 是 sitemap index 的最大嵌套层数。
	maxSitemapDepth = 5
	// maxSitemaps 是本次发现最多处理的 sitemap 数量。
	maxSitemaps = 2000
	// maxQueuedSitemaps 是待处理队列长度上限。
	maxQueuedSitemaps = 2000
	// maxErrors 是 Errors 记录上限，避免异常站点撑爆结果。
	maxErrors = 100
	// requestTimeout 是单次 HTTP 请求超时。
	requestTimeout = 15 * time.Second
	// browserUserAgent 是浏览器 UA，部分站点会拦截非浏览器请求。
	browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
)

// staticExtensions 是明确不作为页面 URL 的静态资源扩展名。
var staticExtensions = map[string]struct{}{
	".css":  {},
	".js":   {},
	".png":  {},
	".jpg":  {},
	".jpeg": {},
	".webp": {},
	".svg":  {},
	".gif":  {},
	".ico":  {},
	".pdf":  {},
	".zip":  {},
	".xml":  {},
}

// Result 是一次 sitemap 发现的结果。
type Result struct {
	// SitemapURL 是实际使用的入口 sitemap 地址；显式传入时保留原值，自动发现失败时为空。
	SitemapURL string
	// URLs 是去重并稳定排序后的同站页面 URL。
	URLs []string
	// Sitemaps 是成功读取并处理的 sitemap（含索引）地址，稳定排序。
	Sitemaps []string
	// Errors 是逐项记录的失败与跳过原因，不中断整体发现。
	Errors []string
	// Truncated 表示因页面 URL 数量达到 limit 而提前结束。
	Truncated bool
	// DiscoveredAt 是完成发现的时间。
	DiscoveredAt time.Time
}

// sitemapEntry 是 uriset/sitemapindex 中的一条 loc 记录。
type sitemapEntry struct {
	Loc string `xml:"loc"`
}

// sitemapDocument 同时覆盖 urlset 与 sitemapindex 两种根元素。
// 命名空间不参与匹配，因此兼容带命名空间的标准 sitemap。
type sitemapDocument struct {
	XMLName  xml.Name
	URLs     []sitemapEntry `xml:"url"`
	Sitemaps []sitemapEntry `xml:"sitemap"`
}

// discoverer 持有一次发现过程的客户端、站点标识与累积结果。
type discoverer struct {
	client       *http.Client
	site         string
	limit        int
	queue        []sitemapTask
	head         int
	seenURLs     map[string]bool
	seenSitemaps map[string]bool
	truncated    bool
	res          Result
}

// sitemapTask 是队列中的一个待处理 sitemap。
type sitemapTask struct {
	url   string
	depth int
	doc   *sitemapDocument
}

// Discover 从 startURL 出发发现同站页面 URL。
//
// startURL 是站点根或站内任意页面，用于确定同站范围与默认候选路径。
// sitemapURL 为空时依次尝试 robots.txt 中的 Sitemap、/sitemap_index.xml、
// /sitemap.xml；显式传入时只使用该地址。limit<=0 时使用默认 5000，
// 超过 20000 时按 20000 处理。
//
// 单个 sitemap 请求或解析失败只记入 Result.Errors，不会导致整体失败；
// 只有 startURL/sitemapURL 非法或 ctx 取消时返回 error。
func Discover(ctx context.Context, client *http.Client, startURL, sitemapURL string, limit int) (Result, error) {
	start, err := parseSiteURL(startURL)
	if err != nil {
		return Result{}, fmt.Errorf("startURL 无效: %w", err)
	}
	if client == nil {
		client = &http.Client{}
	}

	urlLimit := limit
	if urlLimit <= 0 {
		urlLimit = defaultURLLimit
	}
	if urlLimit > maxURLLimit {
		urlLimit = maxURLLimit
	}

	d := &discoverer{
		client:       client,
		site:         siteKey(start),
		limit:        urlLimit,
		seenURLs:     make(map[string]bool),
		seenSitemaps: make(map[string]bool),
	}

	var candidates []string
	explicit := strings.TrimSpace(sitemapURL)
	if explicit != "" {
		parsed, parseErr := parseSiteURL(explicit)
		if parseErr != nil {
			return Result{}, fmt.Errorf("sitemapURL 无效: %w", parseErr)
		}
		d.res.SitemapURL = parsed.String()
		candidates = []string{parsed.String()}
	} else {
		candidates = d.candidates(ctx, start)
	}

	var entry *sitemapDocument
	for _, candidate := range candidates {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return d.finish(), ctxErr
		}
		data, fetchErr := d.fetch(ctx, candidate, maxResponseBytes)
		if fetchErr != nil {
			// 父 context 被取消时直接返回；其余错误逐项记录后继续尝试候选。
			if ctxErr := ctx.Err(); ctxErr != nil {
				return d.finish(), ctxErr
			}
			d.addError(fmt.Sprintf("读取 sitemap %s 失败: %v", candidate, fetchErr))
			continue
		}
		doc, parseErr := parseSitemapDocument(data)
		if parseErr != nil {
			d.addError(fmt.Sprintf("解析 sitemap %s 失败: %v", candidate, parseErr))
			continue
		}
		entry = doc
		d.res.SitemapURL = candidate
		d.seenSitemaps[candidate] = true
		d.queue = append(d.queue, sitemapTask{url: candidate, depth: 0, doc: doc})
		break
	}

	if entry != nil {
		if runErr := d.run(ctx); runErr != nil {
			return d.finish(), runErr
		}
	}
	return d.finish(), nil
}

// candidates 生成自动发现时的候选入口：robots.txt 中的 Sitemap 优先，
// 其后是 /sitemap_index.xml 与 /sitemap.xml。
func (d *discoverer) candidates(ctx context.Context, start *url.URL) []string {
	origin := start.Scheme + "://" + start.Host
	var items []string
	for _, raw := range d.robotsSitemaps(ctx, start) {
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			continue
		}
		parsed.Fragment = ""
		if siteKey(parsed) != d.site {
			d.addError("robots.txt 中的跨站 sitemap 已跳过: " + parsed.String())
			continue
		}
		items = append(items, parsed.String())
	}
	items = append(items, origin+"/sitemap_index.xml", origin+"/sitemap.xml")
	return dedupeStrings(items)
}

// robotsSitemaps 读取 robots.txt 中的 Sitemap 行；读取失败视为没有声明。
func (d *discoverer) robotsSitemaps(ctx context.Context, start *url.URL) []string {
	origin := start.Scheme + "://" + start.Host
	data, err := d.fetch(ctx, origin+"/robots.txt", maxRobotsBytes)
	if err != nil {
		return nil
	}

	base := &url.URL{Scheme: start.Scheme, Host: start.Host}
	seen := make(map[string]bool)
	var found []string
	for _, line := range strings.Split(string(data), "\n") {
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(key), "sitemap") {
			continue
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		ref, parseErr := url.Parse(value)
		if parseErr != nil {
			continue
		}
		abs := base.ResolveReference(ref)
		if abs.Scheme != "http" && abs.Scheme != "https" {
			continue
		}
		abs.Fragment = ""
		text := abs.String()
		if seen[text] {
			continue
		}
		seen[text] = true
		found = append(found, text)
		if len(found) >= maxRobotsSitemaps {
			break
		}
	}
	return found
}

// run 按广度优先处理队列中的 sitemap，任一失败只记录不中断。
func (d *discoverer) run(ctx context.Context) error {
	for d.head < len(d.queue) && !d.truncated {
		if err := ctx.Err(); err != nil {
			return err
		}
		task := d.queue[d.head]
		d.head++

		if task.doc == nil {
			data, fetchErr := d.fetch(ctx, task.url, maxResponseBytes)
			if fetchErr != nil {
				if err := ctx.Err(); err != nil {
					return err
				}
				d.addError(fmt.Sprintf("读取 sitemap %s 失败: %v", task.url, fetchErr))
				continue
			}
			doc, parseErr := parseSitemapDocument(data)
			if parseErr != nil {
				d.addError(fmt.Sprintf("解析 sitemap %s 失败: %v", task.url, parseErr))
				continue
			}
			task.doc = doc
		}

		d.res.Sitemaps = append(d.res.Sitemaps, task.url)
		if task.doc.XMLName.Local == "sitemapindex" {
			d.expandIndex(task)
			continue
		}
		d.collectPageURLs(task.doc)
	}
	return nil
}

// expandIndex 把 sitemap index 中的同站子 sitemap 加入队列。
func (d *discoverer) expandIndex(task sitemapTask) {
	for _, entry := range task.doc.Sitemaps {
		loc := strings.TrimSpace(entry.Loc)
		if loc == "" {
			continue
		}
		child, parseErr := url.Parse(loc)
		if parseErr != nil || (child.Scheme != "http" && child.Scheme != "https") || child.Host == "" {
			d.addError("无效的 sitemap 子项: " + loc)
			continue
		}
		child.Fragment = ""
		if siteKey(child) != d.site {
			d.addError("跨站 sitemap 已跳过: " + child.String())
			continue
		}
		key := child.String()
		if d.seenSitemaps[key] {
			continue
		}
		if task.depth+1 > maxSitemapDepth {
			d.addError(fmt.Sprintf("sitemap 嵌套超过 %d 层，已跳过: %s", maxSitemapDepth, key))
			continue
		}
		if len(d.seenSitemaps) >= maxSitemaps {
			d.addError(fmt.Sprintf("sitemap 数量超过 %d 个上限，已停止展开", maxSitemaps))
			return
		}
		if len(d.queue)-d.head >= maxQueuedSitemaps {
			d.addError(fmt.Sprintf("sitemap 待处理队列超过 %d 个上限，已停止展开", maxQueuedSitemaps))
			return
		}
		d.seenSitemaps[key] = true
		d.queue = append(d.queue, sitemapTask{url: key, depth: task.depth + 1})
	}
}

// collectPageURLs 提取 urlset 中的页面 URL，过滤跨站、静态资源与重复项。
func (d *discoverer) collectPageURLs(doc *sitemapDocument) {
	for _, entry := range doc.URLs {
		loc := strings.TrimSpace(entry.Loc)
		if loc == "" {
			continue
		}
		parsed, parseErr := url.Parse(loc)
		if parseErr != nil {
			continue
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			continue
		}
		if parsed.Host == "" {
			continue
		}
		if siteKey(parsed) != d.site {
			// 跨站页面 URL 直接忽略，避免被动发现外部链接或放大错误列表。
			continue
		}
		parsed.Fragment = ""
		if isStaticResource(parsed.Path) {
			continue
		}
		key := parsed.String()
		if d.seenURLs[key] {
			continue
		}
		if len(d.res.URLs) >= d.limit {
			d.truncated = true
			return
		}
		d.seenURLs[key] = true
		d.res.URLs = append(d.res.URLs, key)
	}
}

// fetch 下载一个 URL，限制响应体大小，并区分取消与单项失败。
func (d *discoverer) fetch(ctx context.Context, rawURL string, sizeLimit int64) ([]byte, error) {
	requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUserAgent)
	req.Header.Set("Accept", "application/xml,text/xml,application/xhtml+xml;q=0.9,*/*;q=0.8")

	resp, err := d.client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("请求超时（%s）", requestTimeout)
		}
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, sizeLimit+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}
	if int64(len(data)) > sizeLimit {
		return nil, fmt.Errorf("响应体超过 %d MB 上限", sizeLimit/(1<<20))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("返回 HTTP %d", resp.StatusCode)
	}
	return data, nil
}

// addError 追加一条错误记录，超过上限后静默丢弃。
func (d *discoverer) addError(message string) {
	if len(d.res.Errors) >= maxErrors {
		return
	}
	d.res.Errors = append(d.res.Errors, message)
}

// finish 完成排序并填充时间字段。
func (d *discoverer) finish() Result {
	sort.Strings(d.res.URLs)
	sort.Strings(d.res.Sitemaps)
	d.res.Truncated = d.truncated
	d.res.DiscoveredAt = time.Now()
	return d.res
}

// parseSitemapDocument 解析 sitemap XML，只接受 urlset 与 sitemapindex。
// encoding/xml 默认不展开外部实体，可避免实体膨胀攻击。
func parseSitemapDocument(data []byte) (*sitemapDocument, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var doc sitemapDocument
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("XML 解析失败: %w", err)
	}
	switch doc.XMLName.Local {
	case "urlset", "sitemapindex":
		return &doc, nil
	default:
		return nil, fmt.Errorf("不是 sitemap 文档（根元素 %q）", doc.XMLName.Local)
	}
}

// parseSiteURL 校验并规范化 http(s) 绝对 URL。
func parseSiteURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("URL 为空")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, err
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

// siteKey 返回用于同站判断的站点标识，忽略端口、大小写与 www 前缀。
func siteKey(parsed *url.URL) string {
	host := strings.ToLower(parsed.Hostname())
	host = strings.TrimSuffix(host, ".")
	return strings.TrimPrefix(host, "www.")
}

// isStaticResource 判断路径扩展名是否属于非页面静态资源。
func isStaticResource(p string) bool {
	ext := strings.ToLower(path.Ext(p))
	_, ok := staticExtensions[ext]
	return ok
}

// dedupeStrings 按首次出现顺序去重。
func dedupeStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}
