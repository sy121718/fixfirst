// Package providers 定义 SEO 数据提供方的统一读取接口、数据集形态、
// 错误分类与连接级 OAuth 令牌刷新。
//
// 所有提供方均为原生 HTTP 客户端，只读上游数据；缺凭据时返回
// dependency_missing 数据集，绝不把缺失值写成 0。
package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mygo-seo/internal/contracts"
)

// 提供方错误码。与任务生命周期、数据完整性状态分开记录。
const (
	// CodeDependencyMissing 表示缺少凭据、连接或必要配置。
	CodeDependencyMissing = contracts.StatusDependencyMissing
	// CodeAuthExpired 表示上游拒绝了访问令牌，需要重新授权。
	CodeAuthExpired = "auth_expired"
	// CodeAccessDenied 表示账号无该属性或站点的访问权限。
	CodeAccessDenied = "access_denied"
	// CodeRateLimited 表示上游限流或配额已耗尽。
	CodeRateLimited = "rate_limited"
	// CodeTimeout 表示上游在超时时间内未响应。
	CodeTimeout = "timeout"
	// CodeInvalidInput 表示请求参数不合法。
	CodeInvalidInput = "invalid_input"
	// CodeWrongProperty 表示请求的属性或 URL 与连接配置不一致。
	CodeWrongProperty = "wrong_property"
	// CodeUnavailable 表示上游不可用或返回了无法解释的错误。
	CodeUnavailable = "provider_unavailable"
	// CodeNotFound 表示上游找不到对应资源。
	CodeNotFound = "not_found"
)

// 常用提供方标识。
const (
	// GSCSource 是 Google Search Console 的提供方标识。
	GSCSource = "google.gsc"
	// GA4Source 是 Google Analytics 4 的提供方标识。
	GA4Source = "google.ga4"
	// BingSource 是 Bing Webmaster 的提供方标识。
	BingSource = "bing"
	// ClickySource 是 Clicky 的提供方标识。
	ClickySource = "clicky"
	// SimpleAnalyticsSource 是 Simple Analytics 的提供方标识，与冻结契约名一致。
	SimpleAnalyticsSource = "simple-analytics"
)

// DateRange 是报告日期窗口，日期格式为 YYYY-MM-DD。
type DateRange struct {
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

// Quota 是上游返回的配额状态；未知字段保持 nil，不臆造数值。
type Quota struct {
	Limit     *int64     `json:"limit,omitempty"`
	Remaining *int64     `json:"remaining,omitempty"`
	ResetAt   *time.Time `json:"resetAt,omitempty"`
	Reason    string     `json:"reason,omitempty"`
}

// Row 是数据集中的一行。Keys 依次对应 Dimensions；Metrics 中不存在的键
// 表示上游未返回该指标，不能解释为 0。
type Row struct {
	Keys    []string           `json:"keys"`
	Metrics map[string]float64 `json:"metrics,omitempty"`
}

// Dataset 是提供方一次读取的结果。Status 只描述数据完整性。
type Dataset struct {
	Rows       []Row     `json:"rows"`
	Source     string    `json:"source"`
	Range      DateRange `json:"range"`
	Dimensions []string  `json:"dimensions"`
	Status     string    `json:"status"`
	Quota      *Quota    `json:"quota,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
	Warnings   []string  `json:"warnings,omitempty"`
	// Raw 保存不适合表格化的原始响应（例如 URL Inspection 结果）。
	Raw json.RawMessage `json:"raw,omitempty"`
}

// Provider 是数据提供方的统一读取接口。scope 只能是 site 作用域。
type Provider interface {
	Fetch(ctx context.Context, scope contracts.Scope, input json.RawMessage) (Dataset, error)
}

// TokenStore 管理连接级访问令牌。Refresh 对同一连接单飞，并发调用只触发
// 一次上游刷新；AccessToken 在令牌过期时按需刷新。
type TokenStore interface {
	AccessToken(ctx context.Context, connectionID int64) (string, error)
	Refresh(ctx context.Context, connectionID int64) error
}

// Error 构造统一的结构化错误。
func Error(code, message string, retryable bool, details map[string]any) *contracts.Error {
	var raw json.RawMessage
	if len(details) > 0 {
		if encoded, err := json.Marshal(details); err == nil {
			raw = encoded
		}
	}
	return &contracts.Error{
		Code:      code,
		Message:   message,
		Retryable: retryable,
		Details:   raw,
	}
}

// HasCode 判断错误是否为指定错误码的 contracts.Error。
func HasCode(err error, code string) bool {
	var apiErr *contracts.Error
	return errors.As(err, &apiErr) && apiErr.Code == code
}

// DependencyMissing 返回缺凭据数据集；缺失不是 0，也不是 failed。
func DependencyMissing(source, message string) Dataset {
	return Dataset{
		Source:     source,
		Status:     contracts.StatusDependencyMissing,
		ObservedAt: time.Now().UTC(),
		Warnings:   []string{message},
	}
}

// ValidateSiteScope 只接受 site 作用域；零值不代表全部站点。
func ValidateSiteScope(scope contracts.Scope) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if scope.Level != contracts.ScopeSite {
		return Error(contracts.CodeScopeMismatch, "提供方读取需要 site 作用域", false,
			map[string]any{"level": scope.Level})
	}
	return nil
}

// DecodeInput 解析提供方输入；空输入视为 {}。
func DecodeInput(input json.RawMessage) (map[string]json.RawMessage, error) {
	if len(input) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(input, &obj); err != nil || obj == nil {
		return nil, Error(CodeInvalidInput, "输入必须是 JSON 对象", false, nil)
	}
	return obj, nil
}

// ParseISODate 校验 YYYY-MM-DD 且是真实日期。
func ParseISODate(value string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil || parsed.Format("2006-01-02") != value {
		return time.Time{}, Error(CodeInvalidInput, "日期必须是真实存在的 YYYY-MM-DD", false,
			map[string]any{"value": value})
	}
	return parsed, nil
}

// ResolveRange 计算日期窗口：缺省按最终数据滞后取最近 days 天；
// 单侧缺省按另一侧补全；start 晚于 end 显式失败。
func ResolveRange(startDate, endDate string, days int, now time.Time, loc *time.Location) (DateRange, error) {
	if days <= 0 {
		days = 28
	}
	if endDate == "" {
		final, err := FinalDateRange(days, now, loc)
		if err != nil {
			return DateRange{}, err
		}
		endDate = final.EndDate
		if startDate == "" {
			startDate = final.StartDate
		}
	}
	if startDate == "" {
		start, err := ParseISODate(endDate)
		if err != nil {
			return DateRange{}, err
		}
		startDate = start.AddDate(0, 0, 1-days).Format("2006-01-02")
	}
	start, err := ParseISODate(startDate)
	if err != nil {
		return DateRange{}, err
	}
	end, err := ParseISODate(endDate)
	if err != nil {
		return DateRange{}, err
	}
	if start.After(end) {
		return DateRange{}, Error(CodeInvalidInput, "startDate 不能晚于 endDate", false,
			map[string]any{"startDate": startDate, "endDate": endDate})
	}
	return DateRange{StartDate: startDate, EndDate: endDate}, nil
}

// 最终数据滞后天数与 Search Console 默认时区。
const (
	// FinalDataLagDays 是 Search Console 最终数据相对当地日期的滞后天数。
	FinalDataLagDays = 4
	// GSCTimeZone 是 Search Console 报表使用的时区。
	GSCTimeZone = "America/Los_Angeles"
)

// FinalDateRange 以 GSC 时区的当地日期为准，向前回退滞后天数后取 days 天窗口。
// 观测时间与报告日期分离：本函数只计算报告日期。
func FinalDateRange(days int, now time.Time, loc *time.Location) (DateRange, error) {
	if days <= 0 {
		return DateRange{}, Error(CodeInvalidInput, "days 必须大于 0", false,
			map[string]any{"days": days})
	}
	if loc == nil {
		loc = time.UTC
	}
	local := now.In(loc)
	end := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC).
		AddDate(0, 0, -FinalDataLagDays)
	start := end.AddDate(0, 0, 1-days)
	return DateRange{
		StartDate: start.Format("2006-01-02"),
		EndDate:   end.Format("2006-01-02"),
	}, nil
}

// GoogleLocation 返回 Search Console 默认时区；加载失败时回退 UTC。
func GoogleLocation() *time.Location {
	loc, err := time.LoadLocation(GSCTimeZone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// ClassifyHTTPError 把上游 HTTP 状态映射为统一错误码。
// Retry-After 以秒或 HTTP 日期给出，解析为配额重置时间。
func ClassifyHTTPError(status int, retryAfter string, label string, now time.Time) *contracts.Error {
	details := map[string]any{"status": status}
	var reset *time.Time
	if retryAfter != "" {
		if seconds, err := time.ParseDuration(strings.TrimSpace(retryAfter) + "s"); err == nil && seconds >= 0 {
			value := now.Add(seconds)
			reset = &value
		} else if value, err := http.ParseTime(retryAfter); err == nil {
			reset = &value
		}
	}
	if reset != nil {
		details["retryAfter"] = reset.UTC().Format(time.RFC3339)
	}
	switch status {
	case http.StatusBadRequest:
		return Error(CodeInvalidInput, label+" 拒绝了请求参数", false, details)
	case http.StatusUnauthorized:
		return Error(CodeAuthExpired, label+" 拒绝了访问令牌，需要重新授权", false, details)
	case http.StatusForbidden:
		return Error(CodeAccessDenied, label+" 拒绝访问该属性或站点，请检查账号权限", false, details)
	case http.StatusNotFound:
		return Error(CodeNotFound, label+" 未找到对应资源，请检查属性或站点配置", false, details)
	case http.StatusTooManyRequests:
		return Error(CodeRateLimited, label+" 限流或配额已耗尽，请稍后重试", true, details)
	}
	if status >= 500 {
		return Error(CodeUnavailable, fmt.Sprintf("%s 暂时不可用（%d）", label, status), true, details)
	}
	return Error(CodeUnavailable, fmt.Sprintf("%s 返回了意外状态（%d）", label, status), false, details)
}

// ClassifyNetworkError 把网络错误分类为超时或不可用。
func ClassifyNetworkError(err error, label string) error {
	if err == nil {
		return nil
	}
	var apiErr *contracts.Error
	if errors.As(err, &apiErr) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return Error(CodeTimeout, label+" 请求超时或被取消", true, nil)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return Error(CodeTimeout, label+" 请求超时", true, nil)
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Timeout() {
		return Error(CodeTimeout, label+" 请求超时", true, nil)
	}
	return Error(CodeUnavailable, label+" 网络请求失败: "+err.Error(), true, nil)
}

// ReadLimited 读取有上限的响应体，避免异常上游耗尽内存。
func ReadLimited(reader io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	limited := io.LimitReader(reader, maxBytes)
	payload, err := io.ReadAll(limited)
	if err != nil {
		return nil, Error(CodeUnavailable, "读取上游响应失败: "+err.Error(), true, nil)
	}
	return payload, nil
}

// OAuthCredentials 是刷新访问令牌所需的自有 OAuth 客户端配置。
type OAuthCredentials struct {
	ClientID     string
	ClientSecret string
	RefreshToken string
	Scope        string
}

// OAuthTokenConfig 配置连接级令牌刷新。Credentials 按连接 ID 查找凭据，
// 找不到时返回 false，刷新请求不会发出。
//
// 生产环境可改用 Refresh + Seed 直接接入已有的 OAuth 客户端与本地令牌文件：
// Refresh 负责实际刷新与持久化，Seed 提供初始令牌与过期时间。
type OAuthTokenConfig struct {
	// Endpoint 是 OAuth 令牌端点，默认 Google token endpoint。
	Endpoint string
	// HTTP 是可注入的 HTTP 客户端，测试使用替身。
	HTTP *http.Client
	// Now 是可注入的时钟。
	Now func() time.Time
	// Credentials 按连接 ID 解析凭据。
	Credentials func(connectionID int64) (OAuthCredentials, bool)
	// Refresh 刷新指定连接并持久化结果；设置后优先于 Credentials + Endpoint 请求。
	Refresh func(ctx context.Context, connectionID int64) (string, time.Time, error)
	// Seed 返回连接的初始令牌与过期时间；只在 Refresh 模式下使用。
	Seed func(connectionID int64) (string, time.Time, bool)
}

// tokenRefreshBuffer 是提前刷新缓冲：令牌剩余寿命不足该值时主动刷新。
const tokenRefreshBuffer = 60 * time.Second

// connToken 保存单个连接的令牌状态。
type connToken struct {
	mu         sync.Mutex
	token      string
	expiresAt  time.Time
	seeded     bool
	lastErr    error
	generation atomic.Uint64
}

// valid 判断令牌是否仍有足够寿命，剩余不足提前刷新缓冲时视为需要刷新。
func (c *connToken) valid(now time.Time) bool {
	return c.token != "" && now.Add(tokenRefreshBuffer).Before(c.expiresAt)
}

// OAuthTokenStore 是进程内连接级令牌缓存；同一连接的并发刷新合并为一次请求。
type OAuthTokenStore struct {
	endpoint string
	client   *http.Client
	now      func() time.Time
	creds    func(int64) (OAuthCredentials, bool)
	refresh  func(context.Context, int64) (string, time.Time, error)
	seed     func(int64) (string, time.Time, bool)

	states sync.Map // map[int64]*connToken
}

// NewOAuthTokenStore 创建令牌缓存。未配置凭据解析函数时所有连接均视为缺失。
func NewOAuthTokenStore(cfg OAuthTokenConfig) *OAuthTokenStore {
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = "https://oauth2.googleapis.com/token"
	}
	client := cfg.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	creds := cfg.Credentials
	if creds == nil {
		creds = func(int64) (OAuthCredentials, bool) { return OAuthCredentials{}, false }
	}
	store := &OAuthTokenStore{
		endpoint: endpoint, client: client, now: now, creds: creds,
		refresh: cfg.Refresh, seed: cfg.Seed,
	}
	return store
}

func (s *OAuthTokenStore) stateFor(connectionID int64) *connToken {
	if value, ok := s.states.Load(connectionID); ok {
		return value.(*connToken)
	}
	state := &connToken{}
	if s.seed != nil {
		if token, expiresAt, ok := s.seed(connectionID); ok {
			state.token, state.expiresAt, state.seeded = token, expiresAt, true
		}
	}
	actual, _ := s.states.LoadOrStore(connectionID, state)
	return actual.(*connToken)
}

// Refresh 强制刷新连接令牌；并发调用只发出一次上游请求，并共享结果。
func (s *OAuthTokenStore) Refresh(ctx context.Context, connectionID int64) error {
	_, err := s.token(ctx, connectionID, true)
	return err
}

// AccessToken 返回可用令牌；过期时刷新一次。
func (s *OAuthTokenStore) AccessToken(ctx context.Context, connectionID int64) (string, error) {
	return s.token(ctx, connectionID, false)
}

func (s *OAuthTokenStore) token(ctx context.Context, connectionID int64, force bool) (string, error) {
	// Refresh 模式直接接管刷新与持久化；无种子且未注册刷新器时按缺凭据降级。
	if s.refresh != nil {
		return s.refreshToken(ctx, connectionID, force)
	}
	creds, ok := s.creds(connectionID)
	if !ok || creds.ClientID == "" || creds.RefreshToken == "" {
		return "", Error(CodeDependencyMissing, "连接缺少 OAuth 凭据", false,
			map[string]any{"connectionId": connectionID})
	}
	state := s.stateFor(connectionID)
	observed := state.generation.Load()
	state.mu.Lock()
	defer state.mu.Unlock()

	// 已经有另一个调用完成了本次刷新：共享其结果，避免重复请求与重复失败。
	if state.generation.Load() != observed {
		if state.lastErr != nil {
			return state.token, state.lastErr
		}
		return state.token, nil
	}
	if !force && state.valid(s.now()) {
		return state.token, nil
	}

	token, expiresAt, err := s.requestToken(ctx, creds)
	if err != nil {
		state.lastErr = err
		state.generation.Add(1)
		return "", err
	}
	state.token = token
	state.expiresAt = expiresAt
	state.lastErr = nil
	state.generation.Add(1)
	return token, nil
}

// refreshToken 在 Refresh 模式下取值：连接级单飞，命中种子或缓存时不发刷新请求。
// 初始种子仅对已注册刷新的连接生效；未注册的连接直接 dependency_missing。
func (s *OAuthTokenStore) refreshToken(ctx context.Context, connectionID int64, force bool) (string, error) {
	state := s.stateFor(connectionID)
	observed := state.generation.Load()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.generation.Load() != observed {
		if state.lastErr != nil {
			return state.token, state.lastErr
		}
		return state.token, nil
	}
	if !force && state.token != "" && state.valid(s.now()) {
		return state.token, nil
	}
	if !state.seeded && state.token == "" {
		return "", Error(CodeDependencyMissing, "连接缺少 OAuth 凭据", false,
			map[string]any{"connectionId": connectionID})
	}
	token, expiresAt, err := s.refresh(ctx, connectionID)
	if err != nil {
		state.lastErr = err
		state.generation.Add(1)
		return "", err
	}
	state.token, state.expiresAt = token, expiresAt
	state.lastErr = nil
	state.generation.Add(1)
	return token, nil
}

func (s *OAuthTokenStore) requestToken(ctx context.Context, creds OAuthCredentials) (string, time.Time, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("client_id", creds.ClientID)
	form.Set("client_secret", creds.ClientSecret)
	form.Set("refresh_token", creds.RefreshToken)
	if creds.Scope != "" {
		form.Set("scope", creds.Scope)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", time.Time{}, Error(CodeInvalidInput, "构造令牌请求失败: "+err.Error(), false, nil)
	}
	req.Header.Set("content-type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", time.Time{}, ClassifyNetworkError(err, "Google 令牌端点")
	}
	defer resp.Body.Close()

	payload, err := ReadLimited(resp.Body, 1<<20)
	if err != nil {
		return "", time.Time{}, err
	}
	if resp.StatusCode != http.StatusOK {
		var body struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(payload, &body)
		if resp.StatusCode == http.StatusUnauthorized || body.Error == "invalid_grant" ||
			(body.Error != "" && strings.Contains(body.Error, "invalid_grant")) {
			return "", time.Time{}, Error(CodeAuthExpired, "刷新令牌已失效，需要重新授权", false,
				map[string]any{"oauthError": body.Error})
		}
		return "", time.Time{}, ClassifyHTTPError(resp.StatusCode, resp.Header.Get("retry-after"),
			"Google 令牌端点", s.now())
	}
	var decoded struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return "", time.Time{}, Error(CodeUnavailable, "令牌端点返回了非法 JSON", false, nil)
	}
	if decoded.AccessToken == "" || decoded.ExpiresIn <= 0 {
		return "", time.Time{}, Error(CodeUnavailable, "令牌端点返回了不完整响应", false, nil)
	}
	expiresAt := s.now().Add(time.Duration(decoded.ExpiresIn)*time.Second - tokenRefreshBuffer)
	return decoded.AccessToken, expiresAt, nil
}
