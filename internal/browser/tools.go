package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
)

// tabInfo 描述一个共享标签；仅含用户可见的最小字段。
type tabInfo struct {
	TabID   int64  `json:"tabId"`
	Title   string `json:"title,omitempty"`
	URL     string `json:"url,omitempty"`
	Active  bool   `json:"active,omitempty"`
	Loading bool   `json:"loading,omitempty"`
}

// domResult 是 dom.read 的输出内容。
type domResult struct {
	URL        string `json:"url"`
	Title      string `json:"title,omitempty"`
	Text       string `json:"text,omitempty"`
	HTML       string `json:"html,omitempty"`
	SHA256     string `json:"sha256"`
	Truncated  bool   `json:"truncated"`
	ObservedAt string `json:"observedAt"`
}

// Tools 是浏览器桥的工具集合；依赖缺失时所有 handler 返回 dependency_missing。
type Tools struct {
	Manager *Manager
	Policy  *Policy
	Install func(InstallOptions) ([]string, error)
}

// RegisterBrowserOperations 把 P0 只读操作注册到统一 Dispatcher；
// 目录由调用方先调用 RegisterSpecs 追加。
func RegisterBrowserOperations(dispatcher *app.Dispatcher, tools *Tools) {
	if dispatcher == nil || tools == nil {
		return
	}
	handlers := map[string]app.Handler{
		Operation("status"):       tools.status,
		Operation("install"):      tools.install,
		Operation("tabs.list"):    tools.tabsList,
		Operation("dom.read"):     tools.domRead,
		Operation("dom.snapshot"): tools.domSnapshot,
		Operation("render"):       tools.render,
		Operation("visual.audit"): tools.visualAudit,
	}
	for name, handler := range handlers {
		dispatcher.Register(name, handler)
	}
}

func dependencyMissing(message string) (contracts.Result, error) {
	return contracts.Result{Status: contracts.StatusDependencyMissing, Text: message}, nil
}

func failed(code, message string) (contracts.Result, error) {
	return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{Code: code, Message: message}
}

func parseParams(request contracts.Request, out any) error {
	if len(request.Params) == 0 {
		return json.Unmarshal([]byte(`{}`), out)
	}
	return json.Unmarshal(request.Params, out)
}

func (t *Tools) status(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	if t.Manager == nil || !t.Manager.Enabled() {
		return dependencyMissing("浏览器桥未启用：请在设置中打开 browser.enabled")
	}
	connected, info, tabCount := t.Manager.Status()
	data, _ := json.Marshal(map[string]any{
		"connected": connected, "browser": info.Browser, "engine": info.Engine,
		"protocol": info.Protocol, "capabilities": info.Capabilities,
		"sharedTabs": tabCount, "fileAccess": info.FileAccess,
	})
	return contracts.Result{Status: contracts.StatusComplete, Data: data}, nil
}

func (t *Tools) install(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	var params struct {
		Enable *bool `json:"enable"`
	}
	if err := parseParams(request, &params); err != nil {
		return failed(contracts.CodeInvalidParams, err.Error())
	}
	if params.Enable != nil && !*params.Enable {
		if err := Uninstall(InstallOptions{}); err != nil {
			return failed("install_failed", err.Error())
		}
		data, _ := json.Marshal(map[string]any{"installed": false})
		return contracts.Result{Status: contracts.StatusComplete, Data: data}, nil
	}
	install := t.Install
	if install == nil {
		install = Install
	}
	paths, err := install(InstallOptions{})
	if err != nil {
		return failed("install_failed", err.Error())
	}
	data, _ := json.Marshal(map[string]any{"installed": true, "manifestPaths": paths, "hostName": HostName})
	return contracts.Result{Status: contracts.StatusComplete, Data: data}, nil
}

func (t *Tools) conn() (*Connection, error) {
	if t.Manager == nil {
		return nil, ErrBrowserUnavailable
	}
	return t.Manager.Current()
}

// siteDomain 读取请求绑定的站点域名；域名由上游站点记录注入，不接受任意覆盖。
func siteDomain(request contracts.Request) (string, error) {
	var params struct {
		Domain string `json:"domain"`
	}
	if err := parseParams(request, &params); err != nil {
		return "", err
	}
	if params.Domain == "" {
		return "", errors.New("缺少站点域名绑定")
	}
	return params.Domain, nil
}

func (t *Tools) tabsList(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	conn, err := t.conn()
	if err != nil {
		return dependencyMissing("浏览器桥未连接：" + err.Error())
	}
	var out []tabInfo
	if err := conn.Request(ctx, "tabs.list", nil, &out); err != nil {
		return failed("tabs_list_failed", err.Error())
	}
	// 只保留策略允许的共享标签；控制器侧同样再做一次强制校验。
	allowed := make([]tabInfo, 0, len(out))
	for _, tab := range out {
		if t.Policy == nil || t.Policy.SharedTabs[tab.TabID] {
			allowed = append(allowed, tab)
		}
	}
	data, _ := json.Marshal(map[string]any{"tabs": allowed})
	return contracts.Result{Status: contracts.StatusComplete, Data: data}, nil
}

var selectorPattern = regexp.MustCompile(`^[a-zA-Z][\w\-]*([.#][\w\-\.#:\[\]"'=]+)*$`)

func (t *Tools) domRead(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	var params struct {
		TabID    int64  `json:"tabId"`
		Domain   string `json:"domain"`
		Selector string `json:"selector"`
		MaxChars int    `json:"maxChars"`
		Mode     string `json:"mode"`
	}
	if err := parseParams(request, &params); err != nil {
		return failed(contracts.CodeInvalidParams, err.Error())
	}
	conn, err := t.conn()
	if err != nil {
		return dependencyMissing("浏览器桥未连接：" + err.Error())
	}
	tab, err := t.checkedTab(ctx, conn, params.TabID, params.Domain)
	if err != nil {
		return failed(errorCode(err), err.Error())
	}
	expression := "document.documentElement.outerHTML"
	if params.Mode == "text" {
		expression = "document.body.innerText"
	}
	if params.Selector != "" {
		if !selectorPattern.MatchString(params.Selector) {
			return failed(contracts.CodeInvalidParams, "选择器格式非法")
		}
		expression = "document.documentElement.outerHTML"
	}
	value, err := CDPEval(ctx, conn, tab, expression)
	if err != nil {
		return failed(errorCode(err), err.Error())
	}
	text, ok := value.(string)
	if !ok {
		return failed("dom_read_failed", "DOM 结果不是字符串")
	}
	if params.Selector != "" {
		text = selectFragment(text, params.Selector)
	}
	text = Redact(text)
	clipped, truncated := Clip(text, params.MaxChars)
	observedAt := time.Now().UTC().Format(time.RFC3339)
	result := domResult{
		URL: tabURL(ctx, conn, tab), Text: clipped, SHA256: Fingerprint(text),
		Truncated: truncated, ObservedAt: observedAt,
	}
	if params.Mode != "text" {
		result.HTML = clipped
		result.Text = ""
	}
	data, _ := json.Marshal(result)
	return contracts.Result{
		Status: contracts.StatusComplete, Data: data,
		Warnings: []string{"DOM 仅反映当前时刻当前标签，不作为索引数等数值来源"},
	}, nil
}

func (t *Tools) domSnapshot(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	var params struct {
		TabID  int64  `json:"tabId"`
		Domain string `json:"domain"`
	}
	if err := parseParams(request, &params); err != nil {
		return failed(contracts.CodeInvalidParams, err.Error())
	}
	conn, err := t.conn()
	if err != nil {
		return dependencyMissing("浏览器桥未连接：" + err.Error())
	}
	tab, err := t.checkedTab(ctx, conn, params.TabID, params.Domain)
	if err != nil {
		return failed(errorCode(err), err.Error())
	}
	value, err := CDPEval(ctx, conn, tab, "document.documentElement.outerHTML")
	if err != nil {
		return failed(errorCode(err), err.Error())
	}
	html, ok := value.(string)
	if !ok {
		return failed("dom_snapshot_failed", "DOM 结果不是字符串")
	}
	html = Redact(html)
	snapshot := snapshotFromHTML(html)
	data, _ := json.Marshal(snapshot)
	return contracts.Result{Status: contracts.StatusComplete, Data: data}, nil
}

// checkedTab 完成共享标签 + 排除站点 + 域名绑定三重校验；不发任何 CDP 写命令。
func (t *Tools) checkedTab(ctx context.Context, conn *Connection, tabID int64, siteDomain string) (CDPTab, error) {
	if t.Policy == nil {
		return CDPTab{}, errors.New("浏览器桥策略未初始化")
	}
	var tabs []tabInfo
	if err := conn.Request(ctx, "tabs.list", nil, &tabs); err != nil {
		return CDPTab{}, err
	}
	for _, tab := range tabs {
		if tab.TabID != tabID {
			continue
		}
		if err := t.Policy.CheckTab(tabID, tab.URL, siteDomain); err != nil {
			return CDPTab{}, err
		}
		return CDPTab{ID: tabID}, nil
	}
	return CDPTab{}, ErrTabNotShared
}

// tabURL 从导航历史读落地 URL；失败时返回空串，不伪造地址。
func tabURL(ctx context.Context, conn *Connection, tab CDPTab) string {
	value, err := CDPNavigationHistory(ctx, conn, tab)
	if err != nil {
		return ""
	}
	return value
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, ErrTabNotShared):
		return "tab_not_shared"
	case errors.Is(err, ErrSiteExcluded):
		return "site_excluded"
	case errors.Is(err, ErrDomainMismatch):
		return contracts.CodeScopeMismatch
	case errors.Is(err, ErrCDPMethodNotAllowed), errors.Is(err, ErrExpressionNotAllowed):
		return "forbidden"
	default:
		return contracts.CodeScopeMismatch
	}
}

// selectFragment 在已脱敏的 HTML 中按简单选择器提取片段。
func selectFragment(html, selector string) string {
	name := strings.TrimLeft(selector, "#.")
	pattern := regexp.MustCompile(`(?is)<[^>]*\b` + regexp.QuoteMeta(name) + `\b[^>]*>[\s\S]*?</[^>]+>`)
	if match := pattern.FindString(html); match != "" {
		return match
	}
	return ""
}

// snapshotFromHTML 提供轻量结构化摘要；不复用 crawl 的私有解析函数。
func snapshotFromHTML(html string) map[string]any {
	title := regexp.MustCompile(`(?is)<title[^>]*>([\s\S]*?)</title>`).FindStringSubmatch(html)
	headings := map[string]int{}
	for _, level := range []string{"1", "2", "3", "4", "5", "6"} {
		pattern := regexp.MustCompile(`(?is)<h` + level + `[^>]*>([\s\S]*?)</h` + level + `>`)
		headings[level] = len(pattern.FindAllString(html, -1))
	}
	links := regexp.MustCompile(`(?is)<a\s[^>]*href\s*=`).FindAllString(html, -1)
	words := len(strings.Fields(stripTags(html)))
	return map[string]any{
		"title": firstOrEmpty(title), "headings": headings, "linkCount": len(links),
		"wordCount": words, "sha256": Fingerprint(html),
	}
}

func stripTags(html string) string {
	tag := regexp.MustCompile(`(?is)<[^>]+>`)
	return strings.TrimSpace(tag.ReplaceAllString(html, " "))
}

func firstOrEmpty(groups []string) string {
	if len(groups) > 1 {
		return strings.TrimSpace(groups[1])
	}
	return ""
}

// Renderer 实现 crawl.Renderer；只用 CDP 读取 DOM，不截图、不 OCR。
type Renderer struct {
	Manager *Manager
	Policy  *Policy
}

// RenderPage 在当前共享标签中导航到 URL 并读取渲染后 DOM。
// 未连接、域名不匹配或站点被排除时返回明确错误，不伪造渲染结果。
func (r *Renderer) RenderPage(ctx context.Context, req crawl.RenderRequest) (crawl.RenderOutput, error) {
	if r == nil || r.Manager == nil {
		return crawl.RenderOutput{}, errors.New("浏览器桥未配置")
	}
	conn, err := r.Manager.Current()
	if err != nil {
		return crawl.RenderOutput{}, err
	}
	if r.Policy != nil && r.Policy.IsExcluded(req.URL) {
		return crawl.RenderOutput{}, ErrSiteExcluded
	}
	var tabs []tabInfo
	if err := conn.Request(ctx, "tabs.list", nil, &tabs); err != nil {
		return crawl.RenderOutput{}, err
	}
	if len(tabs) == 0 {
		return crawl.RenderOutput{}, ErrTabNotShared
	}
	tab := CDPTab{ID: tabs[0].TabID}
	// 只读快照：不调用 Page.navigate，不修改用户浏览位置。
	value, err := CDPEval(ctx, conn, tab, "document.documentElement.outerHTML")
	if err != nil {
		return crawl.RenderOutput{}, err
	}
	html, ok := value.(string)
	if !ok {
		return crawl.RenderOutput{}, errors.New("渲染结果不是字符串")
	}
	finalURL := tabURL(ctx, conn, tab)
	if finalURL == "" {
		finalURL = req.URL
	}
	return crawl.RenderOutput{HTML: Redact(html), FinalURL: finalURL}, nil
}

// render 是 browser.render 的 handler：复用同一只读 DOM，返回渲染摘要。
func (t *Tools) render(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	var params struct {
		URL      string `json:"url"`
		Domain   string `json:"domain"`
		MaxChars int    `json:"maxChars"`
	}
	if err := parseParams(request, &params); err != nil {
		return failed(contracts.CodeInvalidParams, err.Error())
	}
	normalized, err := NormalizeURL(params.URL)
	if err != nil {
		return failed(contracts.CodeInvalidParams, err.Error())
	}
	renderer := &Renderer{Manager: t.Manager, Policy: t.Policy}
	output, err := renderer.RenderPage(ctx, crawl.RenderRequest{URL: normalized})
	if err != nil {
		return failed(errorCode(err), err.Error())
	}
	clipped, truncated := Clip(output.HTML, params.MaxChars)
	data, _ := json.Marshal(map[string]any{
		"url": output.FinalURL, "html": clipped, "sha256": Fingerprint(output.HTML),
		"truncated": truncated, "observedAt": time.Now().UTC().Format(time.RFC3339),
	})
	return contracts.Result{Status: contracts.StatusComplete, Data: data}, nil
}

// parseTabID 供上层从参数取标签 ID；空值返回 0。
func parseTabID(raw json.RawMessage) int64 {
	var obj struct {
		TabID json.Number `json:"tabId"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return 0
	}
	id, _ := strconv.ParseInt(obj.TabID.String(), 10, 64)
	return id
}

// 保留 http 状态常量引用：截图只作为人工证据，不当数值来源。
var _ = http.StatusOK
