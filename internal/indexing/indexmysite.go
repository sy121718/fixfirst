package indexing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
)

// Index My Site REST 常量。付费动作：报价先读余额，确认后写任务，写后读回。
const (
	defaultIMSBaseURL = "https://indexmysite.app"
	// imsMaxURLs 是 Index My Site 单任务 URL 上限。
	imsMaxURLs   = 2_000
	imsTimeout   = 20 * time.Second
	imsScopes    = "indexing.read indexing.write"
	imsAttribute = "mygo-seo"
)

// imsCredits 是余额读取结果。
type imsCredits struct {
	Balance      float64 `json:"balance"`
	HasPurchased bool    `json:"hasPurchased"`
	AutoReload   bool    `json:"autoReloadEnabled"`
}

// imsJob 是任务快照。
type imsJob struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Total          int            `json:"total"`
	Counts         map[string]int `json:"counts"`
	CreditsPerURL  int            `json:"creditsPerUrl"`
	BackgroundWait int            `json:"backgroundPending"`
	URLs           []imsJobURL    `json:"urls"`
}

// imsJobURL 是任务中的单个 URL 状态。
type imsJobURL struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	Status     string `json:"status"`
	SkipReason string `json:"skipReason,omitempty"`
	WordCount  *int   `json:"mainWordCount,omitempty"`
}

// imsError 将远端错误映射为结构化错误码。
func imsError(status int, body []byte) error {
	var parsed struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &parsed)
	said := parsed.Message
	if said == "" {
		said = parsed.Error
	}
	detail := ""
	if said != "" {
		detail = "：" + said
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &contracts.Error{Code: CodeNotConnected, Message: "Index My Site 拒绝了本次登录（HTTP " + itoa(status) + detail + "）"}
	case http.StatusTooManyRequests:
		return &contracts.Error{Code: CodeRateLimited, Message: "Index My Site 限流，请稍后再试", Retryable: true}
	case http.StatusBadRequest:
		return &contracts.Error{Code: contracts.CodeInvalidParams, Message: "Index My Site 拒绝了请求" + detail}
	case http.StatusNotFound:
		return &contracts.Error{Code: contracts.CodeInvalidParams, Message: "Index My Site 账号下没有该任务"}
	default:
		return &contracts.Error{Code: CodeProviderError, Message: "Index My Site 返回 HTTP " + itoa(status) + detail}
	}
}

// imsCall 发起一次带 bearer token 的 Index My Site 调用。
func (s *Submitter) imsCall(ctx context.Context, method, path string, body any) ([]byte, error) {
	base := s.IMSBaseURL
	if base == "" {
		base = defaultIMSBaseURL
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = strings.NewReader(string(raw))
	}
	reqCtx, cancel := context.WithTimeout(ctx, imsTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, base+path, reader)
	if err != nil {
		return nil, &contracts.Error{Code: CodeProviderError, Message: "构造 Index My Site 请求失败: " + err.Error()}
	}
	req.Header.Set("authorization", "Bearer "+s.IMSToken)
	req.Header.Set("accept", "application/json")
	req.Header.Set("user-agent", userAgent)
	if body != nil {
		req.Header.Set("content-type", "application/json")
	}
	resp, err := s.Fetcher.Do(req)
	if err != nil {
		return nil, &contracts.Error{Code: CodeProviderError, Message: "无法连接 Index My Site: " + err.Error(), Retryable: true}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, imsError(resp.StatusCode, raw)
	}
	return raw, nil
}

func (s *Submitter) requireConnected() error {
	if strings.TrimSpace(s.IMSToken) == "" {
		return &contracts.Error{
			Code:    CodeNotConnected,
			Message: "Index My Site 尚未连接，请先执行 indexmysite_connect",
		}
	}
	return nil
}

// readCredits 读余额（写前读取旧值）。
func (s *Submitter) readCredits(ctx context.Context) (imsCredits, error) {
	raw, err := s.imsCall(ctx, http.MethodGet, "/api/credits", nil)
	if err != nil {
		return imsCredits{}, err
	}
	var credits imsCredits
	if err := json.Unmarshal(raw, &credits); err != nil {
		return imsCredits{}, &contracts.Error{Code: CodeProviderError, Message: "Index My Site 余额响应无法解析: " + err.Error()}
	}
	return credits, nil
}

// indexMySite 报价或确认创建任务。
func (s *Submitter) indexMySite(ctx context.Context, scope contracts.Scope, p params) (Result, error) {
	urls, err := cleanURLs(p.URLs, imsMaxURLs)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	if err := s.requireConnected(); err != nil {
		return Result{Status: contracts.StatusDependencyMissing}, err
	}
	perURL := 1
	if p.Fast {
		perURL++
	}
	if p.Bing {
		perURL++
	}
	most := len(urls) * perURL

	if !p.Confirm {
		// 报价：只读余额，不发送、不扣费。
		credits, err := s.readCredits(ctx)
		if err != nil {
			return Result{Status: contracts.StatusFailed}, err
		}
		data := map[string]any{
			"action":          ActionIndexMySite,
			"sent":            false,
			"urls":            len(urls),
			"credits_per_url": perURL,
			"most_credits":    most,
			"balance":         credits.Balance,
			"options":         map[string]bool{"fast": p.Fast, "bing": p.Bing},
		}
		return mustResult(contracts.StatusComplete, data,
			"Index My Site 报价：尚未发送。"+itoa(len(urls))+" 个 URL × "+itoa(perURL)+" 信用点，最多 "+itoa(most)+" 点；余额 "+formatCredits(credits.Balance)+"。"+
				"确认无误后带 confirm 再次调用才会发送。")
	}

	// 确认：读旧余额、写任务、写后读回。
	credits, err := s.readCredits(ctx)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	name := strings.TrimSpace(p.Name)
	body := map[string]any{
		"urls":   urls,
		"source": imsAttribute,
	}
	if name != "" {
		body["name"] = name
	}
	if p.Fast {
		body["fast"] = true
	}
	if p.Bing {
		body["bing"] = true
	}
	raw, err := s.imsCall(ctx, http.MethodPost, "/api/indexing/jobs", body)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	var created struct {
		Job imsJob `json:"job"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		return Result{Status: contracts.StatusFailed}, &contracts.Error{Code: CodeProviderError, Message: "Index My Site 任务响应无法解析: " + err.Error()}
	}
	// 写后读回：按 job id 再读一次，确认远端已落库。
	readback, err := s.readJob(ctx, created.Job.ID)
	if err != nil {
		return Result{Status: contracts.StatusPartial}, err
	}
	data := map[string]any{
		"action":         ActionIndexMySite,
		"sent":           true,
		"job":            readback,
		"balance_before": credits.Balance,
	}
	return mustResult(contracts.StatusComplete, data,
		"已提交 Index My Site 任务 "+readback.ID+"（"+itoa(len(urls))+" 个 URL）。已提交不代表已收录：任务会逐个检查并在之后报告状态。")
}

// indexMySiteStatus 读取余额与任务状态。
func (s *Submitter) indexMySiteStatus(ctx context.Context, scope contracts.Scope, p params) (Result, error) {
	if err := s.requireConnected(); err != nil {
		return Result{Status: contracts.StatusDependencyMissing}, err
	}
	if jobID := strings.TrimSpace(p.JobID); jobID != "" {
		job, err := s.readJob(ctx, jobID)
		if err != nil {
			return Result{Status: contracts.StatusFailed}, err
		}
		return mustResult(contracts.StatusComplete, map[string]any{
			"action": ActionIndexMySiteStatus,
			"job":    job,
		}, "Index My Site 任务 "+job.ID+": "+itoa(job.Total)+" 个 URL。")
	}
	credits, err := s.readCredits(ctx)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	raw, err := s.imsCall(ctx, http.MethodGet, "/api/indexing/jobs", nil)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	var listed struct {
		Jobs []imsJob `json:"jobs"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		return Result{Status: contracts.StatusFailed}, &contracts.Error{Code: CodeProviderError, Message: "Index My Site 任务列表无法解析: " + err.Error()}
	}
	recent := listed.Jobs
	if len(recent) > 10 {
		recent = recent[:10]
	}
	return mustResult(contracts.StatusComplete, map[string]any{
		"action":  ActionIndexMySiteStatus,
		"credits": credits,
		"jobs":    recent,
	}, "Index My Site 余额 "+formatCredits(credits.Balance)+"；最近 "+itoa(len(recent))+" 个任务。")
}

// readJob 按 id 读取任务（写后读回）。
func (s *Submitter) readJob(ctx context.Context, id string) (imsJob, error) {
	raw, err := s.imsCall(ctx, http.MethodGet, "/api/indexing/jobs/"+url.PathEscape(id), nil)
	if err != nil {
		return imsJob{}, err
	}
	var wrapped struct {
		Job imsJob `json:"job"`
	}
	if err := json.Unmarshal(raw, &wrapped); err != nil {
		return imsJob{}, &contracts.Error{Code: CodeProviderError, Message: "Index My Site 任务无法解析: " + err.Error()}
	}
	return wrapped.Job, nil
}

// indexMySiteApprove 报价或确认批准待审 URL。
func (s *Submitter) indexMySiteApprove(ctx context.Context, scope contracts.Scope, p params) (Result, error) {
	jobID := strings.TrimSpace(p.JobID)
	if jobID == "" {
		return Result{Status: contracts.StatusFailed}, invalidParams("请提供 job_id", nil)
	}
	if !p.All && len(p.URLIDs) == 0 {
		return Result{Status: contracts.StatusFailed}, invalidParams("请提供 url_ids，或在批准全部待审时设置 all", nil)
	}
	if err := s.requireConnected(); err != nil {
		return Result{Status: contracts.StatusDependencyMissing}, err
	}
	job, err := s.readJob(ctx, jobID)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	chosen := make(map[string]bool, len(p.URLIDs))
	for _, id := range p.URLIDs {
		chosen[id] = true
	}
	var waiting []imsJobURL
	for _, item := range job.URLs {
		if item.Status == "needs_review" && (p.All || chosen[item.ID]) {
			waiting = append(waiting, item)
		}
	}

	if !p.Confirm {
		credits, err := s.readCredits(ctx)
		if err != nil {
			return Result{Status: contracts.StatusFailed}, err
		}
		return mustResult(contracts.StatusComplete, map[string]any{
			"action":   ActionIndexMySiteApprove,
			"approved": 0,
			"waiting":  len(waiting),
			"balance":  credits.Balance,
		}, "批准报价：尚未批准。"+itoa(len(waiting))+" 个 URL 待批准，按发送时的信用点计费；余额 "+formatCredits(credits.Balance)+"。")
	}

	if len(waiting) == 0 {
		return mustResult(contracts.StatusEmpty, map[string]any{
			"action":   ActionIndexMySiteApprove,
			"approved": 0,
		}, "所选 URL 中没有待批准的项。")
	}
	body := map[string]any{"all": true}
	if !p.All {
		ids := make([]string, 0, len(waiting))
		for _, item := range waiting {
			ids = append(ids, item.ID)
		}
		body = map[string]any{"urlIds": ids}
	}
	raw, err := s.imsCall(ctx, http.MethodPost, "/api/indexing/jobs/"+url.PathEscape(job.ID)+"/approve", body)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	var approved struct {
		Approved          int `json:"approved"`
		SkippedDuplicates int `json:"skippedDuplicates"`
	}
	if err := json.Unmarshal(raw, &approved); err != nil {
		return Result{Status: contracts.StatusFailed}, &contracts.Error{Code: CodeProviderError, Message: "Index My Site 批准响应无法解析: " + err.Error()}
	}
	// 写后读回任务状态。
	readback, rbErr := s.readJob(ctx, job.ID)
	data := map[string]any{
		"action":             ActionIndexMySiteApprove,
		"approved":           approved.Approved,
		"skipped_duplicates": approved.SkippedDuplicates,
	}
	if rbErr == nil {
		data["job"] = readback
	}
	result, err := mustResult(contracts.StatusComplete, data,
		"已在任务 "+job.ID+" 批准 "+itoa(approved.Approved)+" 个 URL。")
	if rbErr != nil && err == nil {
		result.Status = contracts.StatusPartial
		result.Warnings = append(result.Warnings, "批准成功但任务读回失败: "+rbErr.Error())
	}
	return result, err
}

// indexMySiteConnect 生成浏览器授权地址，不发起网络调用、不接触凭据。
func (s *Submitter) indexMySiteConnect(p params) (Result, error) {
	clientID := strings.TrimSpace(p.ClientID)
	redirect := strings.TrimSpace(p.RedirectURI)
	if clientID == "" || redirect == "" {
		return Result{Status: contracts.StatusFailed}, invalidParams("indexmysite_connect 需要 client_id 与 redirect_uri", nil)
	}
	base := s.IMSBaseURL
	if base == "" {
		base = defaultIMSBaseURL
	}
	u, err := url.Parse(base + "/authorize")
	if err != nil {
		return Result{Status: contracts.StatusFailed}, &contracts.Error{Code: CodeProviderError, Message: "无法构造授权地址: " + err.Error()}
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirect)
	q.Set("scope", imsScopes)
	if p.State != "" {
		q.Set("state", p.State)
	}
	if p.Challenge != "" {
		q.Set("code_challenge", p.Challenge)
		q.Set("code_challenge_method", "S256")
	}
	u.RawQuery = q.Encode()
	return mustResult(contracts.StatusComplete, map[string]any{
		"action":        ActionIndexMySiteConnect,
		"authorize_url": u.String(),
		"scopes":        strings.Split(imsScopes, " "),
	}, "在浏览器打开授权地址以连接 Index My Site。授权在浏览器中完成，凭据不进入工作台。")
}

func mustResult(status string, data any, text string) (Result, error) {
	return resultFrom(status, data, text)
}

// formatCredits 保留至多两位小数，避免把浮点噪声当真实余额。
func formatCredits(value float64) string {
	return strings.TrimRight(strings.TrimRight(formatFloat(value), "0"), ".")
}

func formatFloat(value float64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
