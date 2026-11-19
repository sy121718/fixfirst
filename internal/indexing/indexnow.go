package indexing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
)

// IndexNow 与 key 文件校验的常量。
const (
	defaultIndexNowEndpoint = "https://api.indexnow.org/IndexNow"
	// indexNowMaxURLs 是单次 IndexNow 请求允许的最大 URL 数。
	indexNowMaxURLs = 10_000
	indexNowTimeout = 30 * time.Second
	userAgent       = "mygo-seo/desktop (+local index submit)"
)

// indexNowKeyPattern 限定 key 为 8–128 位字母、数字或连字符。
var indexNowKeyPattern = regexp.MustCompile(`^[A-Za-z0-9-]{8,128}$`)

// ValidIndexNowKey 校验 key 格式。
func ValidIndexNowKey(key string) bool {
	return indexNowKeyPattern.MatchString(key)
}

// NewIndexNowKey 生成 32 位十六进制随机 key。
func NewIndexNowKey() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand 失败属于不可恢复的环境错误，直接 panic，不降级为弱随机。
		panic("生成 IndexNow key 失败: " + err.Error())
	}
	return hex.EncodeToString(buf)
}

// IndexNowHost 从站点标识解析出小写 hostname：支持裸域、完整 URL 与 sc-domain: 前缀。
// www.example.com 与 example.com 是不同 host，各自独立。
func IndexNowHost(site string) (string, bool) {
	value := strings.TrimSpace(site)
	if value == "" {
		return "", false
	}
	value = regexp.MustCompile(`(?i)^sc-domain:`).ReplaceAllString(value, "")
	if !regexp.MustCompile(`(?i)^https?://`).MatchString(value) {
		value = "https://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" {
		return "", false
	}
	return strings.ToLower(parsed.Hostname()), true
}

// KeyFileURL 返回 key 文件地址。
func KeyFileURL(host, key string) string {
	return "https://" + host + "/" + key + ".txt"
}

// keyFileCheck 是 key 文件线上检查结果。
type keyFileCheck struct {
	URL     string `json:"url"`
	Live    bool   `json:"live"`
	Status  int    `json:"status"`
	Problem string `json:"problem,omitempty"`
}

// checkKeyFile 检查 https://<host>/<key>.txt 是否以 200 返回且正文恰为 key。
// 不跟随重定向：搜索引擎在原 URL 读取 key。
func (s *Submitter) checkKeyFile(ctx context.Context, host, key string) keyFileCheck {
	target := KeyFileURL(host, key)
	check := keyFileCheck{URL: target}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		check.Problem = "无法构造请求: " + err.Error()
		return check
	}
	req.Header.Set("user-agent", userAgent)
	req.Header.Set("accept", "text/plain")
	resp, err := s.Fetcher.Do(req)
	if err != nil {
		check.Problem = "无法获取（" + err.Error() + "）"
		return check
	}
	defer resp.Body.Close()
	check.Status = resp.StatusCode
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		check.Problem = "返回重定向（" + resp.Status + "），key 必须在该 URL 直接提供"
		return check
	}
	if resp.StatusCode != http.StatusOK {
		check.Problem = "返回 " + resp.Status
		return check
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1000))
	if strings.TrimSpace(string(body)) != key {
		check.Problem = "返回 200，但正文不是该 key（可能是页面或其它 key）"
		return check
	}
	check.Live = true
	return check
}

// indexNowKey 生成或复用 hostname 的 key，并检查 key 文件。
func (s *Submitter) indexNowKey(ctx context.Context, scope contracts.Scope, p params) (Result, error) {
	host, ok := IndexNowHost(p.Site)
	if !ok {
		return Result{Status: contracts.StatusFailed}, invalidParams("请以 host 或 URL 提供站点，例如 example.com", map[string]string{"site": p.Site})
	}
	given := strings.TrimSpace(p.Key)
	if given != "" && !ValidIndexNowKey(given) {
		return Result{Status: contracts.StatusFailed}, invalidParams("IndexNow key 为 8–128 位字母、数字或连字符", map[string]string{"key": given})
	}

	// 读旧值：该 hostname 已保存的 key。
	saved, err := s.loadIndexNowKey(ctx, scope, host)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	if given != "" && saved != "" && given != saved {
		// 已绑定其它 key：不允许静默替换，避免 key 文件与绑定脱节。
		return Result{Status: contracts.StatusFailed}, invalidParams(
			"该 host 已绑定其它 IndexNow key，不能替换",
			map[string]string{"host": host},
		)
	}
	if given != "" && given != saved {
		// 跨 host 复用：同一 key 不得绑定到另一个 host（含 www 与裸域之分）。
		bound, err := s.keyBoundElsewhere(ctx, scope, host, given)
		if err != nil {
			return Result{Status: contracts.StatusFailed}, err
		}
		if bound {
			return Result{Status: contracts.StatusFailed}, invalidParams(
				"该 IndexNow key 已绑定其它 host，不能跨 host 复用",
				map[string]string{"host": host},
			)
		}
	}
	key := given
	if key == "" {
		key = saved
	}
	if key == "" {
		key = NewIndexNowKey()
	}
	if key != saved {
		if err := s.saveIndexNowKey(ctx, scope, host, key); err != nil {
			return Result{Status: contracts.StatusFailed}, err
		}
	}

	check := s.checkKeyFile(ctx, host, key)
	evidence, warn := s.recordKeyEvidence(ctx, scope, host, key, check)
	data := map[string]any{
		"action":        ActionIndexNowKey,
		"host":          host,
		"key":           key,
		"key_file":      check.URL,
		"key_file_text": key,
		"live":          check.Live,
		"status":        check.Status,
		"problem":       check.Problem,
		"saved":         key == saved,
	}
	var text string
	if check.Live {
		text = "IndexNow key for " + host + " is live: " + check.URL + " returns the key."
	} else {
		text = "IndexNow key for " + host + ": " + key + ". Not live yet: " + check.URL + " " + check.Problem +
			". Serve a plain text file at that URL whose only text is the key."
	}
	status := contracts.StatusComplete
	if !check.Live {
		// key 已生成但文件尚未上线，属于缺失而非全通过。
		status = contracts.StatusPartial
	}
	result, err := resultFrom(status, data, text)
	if err != nil {
		return result, err
	}
	if evidence != nil {
		result.Evidence = []contracts.EvidenceRef{*evidence}
	}
	if warn != "" {
		result.Warnings = []string{warn}
	}
	return result, nil
}

// indexNow 上报一个 hostname 下的 URL。
func (s *Submitter) indexNow(ctx context.Context, scope contracts.Scope, p params, rawParams json.RawMessage) (Result, error) {
	urls, err := cleanURLs(p.URLs, indexNowMaxURLs)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	host := ""
	for _, raw := range urls {
		parsed, err := url.Parse(raw)
		if err != nil {
			return Result{Status: contracts.StatusFailed}, invalidParams("URL 非法: "+raw, nil)
		}
		if host == "" {
			host = strings.ToLower(parsed.Hostname())
			continue
		}
		if strings.ToLower(parsed.Hostname()) != host {
			return Result{Status: contracts.StatusFailed}, invalidParams(
				"IndexNow 单次提交只接受一个 host",
				map[string]string{"host": host, "other": parsed.Hostname()},
			)
		}
	}

	given := strings.TrimSpace(p.Key)
	if given != "" && !ValidIndexNowKey(given) {
		return Result{Status: contracts.StatusFailed}, invalidParams("IndexNow key 为 8–128 位字母、数字或连字符", map[string]string{"key": given})
	}
	saved, err := s.loadIndexNowKey(ctx, scope, host)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	key := given
	if key == "" {
		key = saved
	}
	if key == "" {
		return Result{Status: contracts.StatusFailed}, invalidParams(
			"该 host 尚未保存 IndexNow key，请先执行 indexnow_key",
			map[string]string{"host": host},
		)
	}
	if saved != "" && key != saved {
		return Result{Status: contracts.StatusFailed}, invalidParams(
			"该 host 的 IndexNow key 与提交所用 key 不一致，跨 host key 被拒绝",
			map[string]string{"host": host},
		)
	}
	if given != "" && saved == "" {
		// 显式 key 但 host 无绑定：只有 key 未绑定其它 host 才允许使用。
		bound, err := s.keyBoundElsewhere(ctx, scope, host, given)
		if err != nil {
			return Result{Status: contracts.StatusFailed}, err
		}
		if bound {
			return Result{Status: contracts.StatusFailed}, invalidParams(
				"该 IndexNow key 已绑定其它 host，不能跨 host 复用",
				map[string]string{"host": host},
			)
		}
	}

	check := s.checkKeyFile(ctx, host, key)
	if !check.Live {
		return Result{Status: contracts.StatusFailed}, invalidParams(
			"未发送：key 文件 "+check.URL+" 未上线（"+check.Problem+"）",
			map[string]string{"url": check.URL, "problem": check.Problem},
		)
	}

	// unknown / started 调用只核对不盲重试。
	target := host + ":" + sha256Hex([]byte(strings.Join(urls, "\n")))[:16]
	if err := s.guardOpenCall(ctx, scope, ActionIndexNow, target); err != nil {
		return Result{Status: contracts.StatusPartial}, err
	}
	callID, err := s.startCall(ctx, scope, ActionIndexNow, target, rawParams)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}

	writeResult, writeErr := s.postIndexNow(ctx, host, key, urls)
	if writeErr != nil {
		// 网络层错误：远端可能已接收，记录 unknown，等待核对。
		_ = s.finishCall(ctx, scope, callID, "unknown", "", map[string]any{
			"host": host, "urls": urls, "error": writeErr.Error(),
		})
		result, err := resultFrom(contracts.StatusPartial, map[string]any{
			"action":        ActionIndexNow,
			"host":          host,
			"submitted":     len(urls),
			"indexed":       0,
			"indexed_state": "not_verified",
			"outcome":       "unknown",
			"call_id":       callID,
			"error":         writeErr.Error(),
		}, "IndexNow 请求结果未知，已记录待核对；请先核对远端状态，不要立即重试。")
		if err != nil {
			return result, err
		}
		result.Warnings = []string{"外部写入结果未知：只允许核对，不允许盲重试"}
		return result, nil
	}

	if !writeResult.OK {
		_ = s.finishCall(ctx, scope, callID, "failed", "", map[string]any{
			"status": writeResult.Status, "meaning": writeResult.Meaning,
		})
		code := CodeProviderError
		if writeResult.Status == http.StatusTooManyRequests {
			code = CodeRateLimited
		}
		return Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    code,
			Message: "IndexNow 未接收 " + host + " 的 URL：HTTP " + itoa(writeResult.Status) + "，" + writeResult.Meaning,
		}
	}

	readback := map[string]any{
		"status":    writeResult.Status,
		"meaning":   writeResult.Meaning,
		"submitted": len(urls),
		"indexed":   0,
		"host":      host,
	}
	_ = s.finishCall(ctx, scope, callID, "succeeded", "", readback)
	result, err := resultFrom(contracts.StatusComplete, map[string]any{
		"action":        ActionIndexNow,
		"host":          host,
		"submitted":     len(urls),
		"indexed":       0,
		"indexed_state": "not_verified",
		"outcome":       "submitted",
		"status":        writeResult.Status,
		"meaning":       writeResult.Meaning,
		"call_id":       callID,
	}, "IndexNow 已接收 "+itoa(len(urls))+" 个 "+host+" 的 URL（HTTP "+itoa(writeResult.Status)+"，"+writeResult.Meaning+"）。"+
		" IndexNow 共享给 Bing、Yandex 等，不代表已收录，也不代表提交到 Google。")
	if err != nil {
		return result, err
	}
	result.Warnings = []string{"已上报（submitted）不等于已收录（indexed）"}
	return result, nil
}

// indexNowResponse 是 IndexNow 写入结果。
type indexNowResponse struct {
	Status  int
	OK      bool
	Meaning string
}

// postIndexNow 发送一次 IndexNow 请求；网络错误返回 error 以便记为 unknown。
func (s *Submitter) postIndexNow(ctx context.Context, host, key string, urls []string) (indexNowResponse, error) {
	body, err := json.Marshal(map[string]any{
		"host":        host,
		"key":         key,
		"keyLocation": KeyFileURL(host, key),
		"urlList":     urls,
	})
	if err != nil {
		return indexNowResponse{}, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, indexNowTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, s.IndexNowEndpoint, strings.NewReader(string(body)))
	if err != nil {
		return indexNowResponse{}, err
	}
	req.Header.Set("content-type", "application/json; charset=utf-8")
	req.Header.Set("user-agent", userAgent)
	resp, err := s.Fetcher.Do(req)
	if err != nil {
		return indexNowResponse{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	meaning := indexNowMeaning(resp.StatusCode, strings.TrimSpace(string(raw)))
	return indexNowResponse{
		Status:  resp.StatusCode,
		OK:      resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusAccepted,
		Meaning: meaning,
	}, nil
}

// indexNowMeaning 按 IndexNow 文档解释状态码。
func indexNowMeaning(status int, body string) string {
	switch status {
	case 200:
		return "URLs received."
	case 202:
		return "URLs received; the key is still being validated."
	case 400:
		if body != "" {
			return "Bad request: " + body
		}
		return "Bad request."
	case 403:
		return "Key not valid: the key file was not found or does not match."
	case 422:
		return "The URLs do not belong to the host, or the key does not match the key file."
	case 429:
		return "Too many requests. Wait before sending again."
	default:
		if body != "" {
			return "Unexpected status: " + body
		}
		return "Unexpected status."
	}
}

// cleanURLs 去重、去 fragment，并要求全部为绝对 http(s) URL。
func cleanURLs(raw []string, max int) ([]string, error) {
	if len(raw) == 0 {
		return nil, invalidParams("请至少提供一个 URL", nil)
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	var bad []string
	for _, item := range raw {
		parsed, err := url.Parse(strings.TrimSpace(item))
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			bad = append(bad, item)
			continue
		}
		parsed.Fragment = ""
		href := parsed.String()
		if seen[href] {
			continue
		}
		seen[href] = true
		out = append(out, href)
	}
	if len(bad) > 0 {
		limit := bad
		if len(limit) > 3 {
			limit = limit[:3]
		}
		return nil, invalidParams("不是完整的 http(s) URL: "+strings.Join(limit, ", "), map[string]any{"bad": bad})
	}
	if len(out) > max {
		return nil, invalidParams("URL 数超过单次上限", map[string]int{"count": len(out), "max": max})
	}
	return out, nil
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
