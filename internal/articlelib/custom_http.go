package articlelib

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// CustomHTTPConfig 保存自定义 HTTP 渠道的非敏感配置。
// 正文载荷只允许通过结构化 FieldMap + encoding/json 构造，禁止裸字符串模板拼接 JSON。
type CustomHTTPConfig struct {
	Endpoint           string            `json:"endpoint"`
	ReadbackURL        string            `json:"readback_url,omitempty"`
	Method             string            `json:"method"`
	Headers            map[string]string `json:"headers,omitempty"`
	AuthHeader         string            `json:"auth_header,omitempty"`
	AuthPrefix         string            `json:"auth_prefix,omitempty"`
	FieldMap           map[string]string `json:"field_map"`
	ResponseIDPath     string            `json:"response_id_path,omitempty"`
	ResponseURLPath    string            `json:"response_url_path,omitempty"`
	ResponseStatusPath string            `json:"response_status_path,omitempty"`
	SuccessCodes       []int             `json:"success_codes,omitempty"`
}

// CustomHTTP 实现带严格 SSRF、禁重定向与结构化 JSON 映射的自定义发布渠道。
type CustomHTTP struct {
	Config CustomHTTPConfig
	Secret string
	HTTP   *http.Client

	// allowLoopbackForTest 仅供本包单元测试指向本地 httptest.NewTLSServer。
	allowLoopbackForTest bool
}

var (
	cidrCGNAT = netip.MustParsePrefix("100.64.0.0/10")
	cidrULA   = netip.MustParsePrefix("fc00::/7")
)

func isBlockedIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	return !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		cidrCGNAT.Contains(addr) ||
		cidrULA.Contains(addr)
}

func safeDialContext(dialer *net.Dialer, allowLoopback bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, errors.New("目标地址格式无效")
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("无法解析目标主机地址")
		}
		var chosen netip.Addr
		for _, ip := range ips {
			if isBlockedIP(ip) && !(allowLoopback && ip.Unmap().IsLoopback()) {
				return nil, errors.New("目标地址位于受限私网或元数据网段，已拒绝")
			}
			if !chosen.IsValid() {
				chosen = ip.Unmap()
			}
		}
		// 直接拨号已校验的解析后 IP，防止 DNS Rebinding。
		return dialer.DialContext(ctx, network, net.JoinHostPort(chosen.String(), port))
	}
}

func (c CustomHTTP) validateConfig() (*url.URL, error) {
	u, err := siteURL(c.Config.Endpoint)
	if err != nil {
		return nil, errors.New("自定义渠道仅允许有效 HTTPS 地址")
	}
	method := strings.ToUpper(strings.TrimSpace(c.Config.Method))
	if method == "" {
		method = http.MethodPost
	}
	if method != http.MethodPost && method != http.MethodPut {
		return nil, errors.New("自定义渠道仅支持 POST 或 PUT")
	}
	if len(c.Config.FieldMap) == 0 {
		return nil, errors.New("自定义渠道缺少结构化字段映射")
	}
	if c.Config.ReadbackURL != "" {
		raw := strings.ReplaceAll(c.Config.ReadbackURL, "{id}", "1")
		if _, err := siteURL(raw); err != nil {
			return nil, errors.New("回读地址仅允许有效 HTTPS 地址")
		}
	}
	return u, nil
}

func (c CustomHTTP) httpClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var tr *http.Transport
	if c.HTTP != nil && c.HTTP.Transport != nil {
		if base, ok := c.HTTP.Transport.(*http.Transport); ok {
			tr = base.Clone()
		}
	}
	if tr == nil {
		tr = http.DefaultTransport.(*http.Transport).Clone()
	}
	tr.DialContext = safeDialContext(dialer, c.allowLoopbackForTest)
	timeout := 15 * time.Second
	if c.HTTP != nil && c.HTTP.Timeout > 0 {
		timeout = c.HTTP.Timeout
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (c CustomHTTP) redact(msg string) string {
	if c.Secret != "" {
		msg = strings.ReplaceAll(msg, c.Secret, "[REDACTED]")
	}
	return msg
}

func (c CustomHTTP) attachHeaders(req *http.Request) {
	for k, v := range c.Config.Headers {
		if strings.EqualFold(k, "Host") || strings.EqualFold(k, "Authorization") {
			continue
		}
		req.Header.Set(k, v)
	}
	if c.Secret != "" {
		header := strings.TrimSpace(c.Config.AuthHeader)
		if header == "" {
			header = "Authorization"
		}
		prefix := c.Config.AuthPrefix
		if header == "Authorization" && prefix == "" {
			prefix = "Bearer "
		}
		req.Header.Set(header, prefix+c.Secret)
	}
}

func (c CustomHTTP) buildPayload(claim ApprovalClaim) ([]byte, error) {
	var cfg CustomHTTPConfig
	if digest(string(claim.Snapshot.ChannelConfig)) != claim.Snapshot.ChannelConfigSHA256 ||
		json.Unmarshal(claim.Snapshot.ChannelConfig, &cfg) != nil || cfg.Endpoint != c.Config.Endpoint {
		return nil, errors.New("自定义渠道配置与审批快照不一致")
	}
	var fields publicationFields
	if err := json.Unmarshal(claim.Snapshot.Request, &fields); err != nil {
		return nil, errors.New("自定义渠道快照字段无效")
	}
	source := map[string]any{
		"title":           fields.Title,
		"slug":            fields.Slug,
		"excerpt":         fields.Excerpt,
		"content":         fields.Content,
		"canonical":       fields.Canonical,
		"status":          claim.Snapshot.Action,
		"idempotency_key": claim.IdempotencyKey,
		"remote_id":       claim.Snapshot.RemoteID,
	}
	out := map[string]any{}
	for targetKey, sourceKey := range c.Config.FieldMap {
		targetKey = strings.TrimSpace(targetKey)
		sourceKey = strings.TrimSpace(sourceKey)
		if targetKey == "" {
			continue
		}
		val, ok := source[sourceKey]
		if !ok {
			return nil, fmt.Errorf("不支持的映射源字段: %s", sourceKey)
		}
		out[targetKey] = val
	}
	return json.Marshal(out)
}

func (c CustomHTTP) isSuccess(code int) bool {
	if len(c.Config.SuccessCodes) == 0 {
		return code >= 200 && code < 300
	}
	return slices.Contains(c.Config.SuccessCodes, code)
}

// Probe 执行最小只读连通探测，不发送正文。
func (c CustomHTTP) Probe(ctx context.Context) error {
	u, err := c.validateConfig()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.String(), nil)
	if err != nil {
		return errors.New("构造探测请求失败")
	}
	c.attachHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return errors.New(c.redact(err.Error()))
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return errors.New("自定义渠道禁止重定向")
	}
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("自定义渠道探测返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

// Send 发送结构化 JSON 载荷（禁止裸模板拼接与重定向）。
func (c CustomHTTP) Send(ctx context.Context, claim ApprovalClaim) error {
	u, err := c.validateConfig()
	if err != nil {
		return err
	}
	payload, err := c.buildPayload(claim)
	if err != nil {
		return err
	}
	method := strings.ToUpper(strings.TrimSpace(c.Config.Method))
	if method == "" {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(payload))
	if err != nil {
		return errors.New("构造发布请求失败")
	}
	req.Header.Set("Content-Type", "application/json")
	c.attachHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return errors.New(c.redact(err.Error()))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return errors.New("自定义渠道禁止重定向")
	}
	if !c.isSuccess(resp.StatusCode) {
		return fmt.Errorf("自定义渠道返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

// Readback 通过只读 GET 按 idempotency_key 或 remote_id 确认远端结果。
func (c CustomHTTP) Readback(ctx context.Context, claim ApprovalClaim) (RemoteResult, error) {
	u, err := c.validateConfig()
	if err != nil {
		return RemoteResult{}, err
	}
	target := u.String()
	if c.Config.ReadbackURL != "" {
		target = strings.ReplaceAll(c.Config.ReadbackURL, "{id}", url.PathEscape(claim.Snapshot.RemoteID))
	}
	ru, err := url.Parse(target)
	if err != nil {
		return RemoteResult{}, errors.New("回读地址无效")
	}
	q := ru.Query()
	if claim.IdempotencyKey != "" {
		q.Set("idempotency_key", claim.IdempotencyKey)
	}
	if claim.Snapshot.RemoteID != "" {
		q.Set("id", claim.Snapshot.RemoteID)
	}
	ru.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ru.String(), nil)
	if err != nil {
		return RemoteResult{}, errors.New("构造回读请求失败")
	}
	c.attachHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return RemoteResult{}, errors.New(c.redact(err.Error()))
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return RemoteResult{}, errors.New("自定义渠道回读禁止重定向")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return RemoteResult{}, fmt.Errorf("自定义渠道回读返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return RemoteResult{}, errors.New("读取回读响应失败")
	}
	var doc any
	if err := json.Unmarshal(body, &doc); err != nil {
		return RemoteResult{}, errors.New("回读响应不是有效 JSON")
	}
	idPath := c.Config.ResponseIDPath
	if idPath == "" {
		idPath = "id"
	}
	urlPath := c.Config.ResponseURLPath
	if urlPath == "" {
		urlPath = "url"
	}
	statusPath := c.Config.ResponseStatusPath
	if statusPath == "" {
		statusPath = "status"
	}
	return RemoteResult{
		ID:     extractJSONPath(doc, idPath),
		URL:    extractJSONPath(doc, urlPath),
		Status: extractJSONPath(doc, statusPath),
	}, nil
}

func extractJSONPath(doc any, path string) string {
	cur := doc
	for _, seg := range strings.Split(path, ".") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur, ok = m[seg]
		if !ok {
			return ""
		}
	}
	switch v := cur.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return ""
	}
}
