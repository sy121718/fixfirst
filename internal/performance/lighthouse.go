// Package performance 实现 Lighthouse lab 审计与 CrUX field 数据的分离式性能接口。
// 字段严格分列：lab 来自 Lighthouse（可注入 Runner），field 来自 CrUX；
// 浏览器或 Node 缺失时仍可做 HTTP 回退分析，但绝不生成 Lighthouse 分数。
package performance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
)

// Error 使用契约层统一错误结构。
type Error = contracts.Error

// ErrDependencyMissing 表示缺少 Lighthouse 或浏览器运行时。
var ErrDependencyMissing = &Error{
	Code:    contracts.StatusDependencyMissing,
	Message: "未找到 Lighthouse/浏览器运行时，仅可进行 HTTP 回退分析",
}

// LabMetric 是 Lighthouse 单项指标。
type LabMetric struct {
	// Value 是数值；缺失时为 nil，绝不写成 0。
	Value *float64 `json:"value,omitempty"`
	// Unit 是指标单位。
	Unit string `json:"unit,omitempty"`
	// DisplayValue 是 Lighthouse 给出的展示值。
	DisplayValue string `json:"displayValue,omitempty"`
	// Rating 取值 good、needs-work、poor 或 unknown。
	Rating string `json:"rating"`
	// Source 固定为 lighthouse-lab。
	Source string `json:"source"`
}

// LighthouseRequest 是一次 lab 审计的请求参数。
type LighthouseRequest struct {
	// URL 是待审计页面。
	URL string
	// Strategy 取值 mobile 或 desktop。
	Strategy string
	// Timeout 是单次 lab 运行的时限。
	Timeout time.Duration
}

// LabResult 是 Lighthouse 的成功结果。
type LabResult struct {
	// Version 是 Lighthouse 版本。
	Version string `json:"version,omitempty"`
	// FinalURL 是审计的最终地址。
	FinalURL string `json:"finalUrl,omitempty"`
	// Score 是 performance 分类分数 0-100；未知时为 nil。
	Score *int `json:"score,omitempty"`
	// Metrics 是指标集合。
	Metrics map[string]LabMetric `json:"metrics,omitempty"`
	// RunWarnings 是 Lighthouse 的运行告警。
	RunWarnings []string `json:"runWarnings,omitempty"`
}

// Runner 是 Lighthouse 执行器。产品默认 Runner 通过参数数组启动外部进程；
// 测试使用替身，二者接口一致，均受 context 取消控制。
type Runner interface {
	// Run 执行一次 lab 审计。
	Run(ctx context.Context, req LighthouseRequest) (LabResult, error)
}

var (
	runnerMu         sync.RWMutex
	lighthouseRunner Runner
)

// SetLighthouseRunner 注入或清除 Lighthouse Runner；nil 表示恢复默认执行器。
func SetLighthouseRunner(runner Runner) {
	runnerMu.Lock()
	defer runnerMu.Unlock()
	lighthouseRunner = runner
}

func currentRunner() Runner {
	runnerMu.RLock()
	runner := lighthouseRunner
	runnerMu.RUnlock()
	if runner != nil {
		return runner
	}
	return defaultRunner{}
}

// defaultRunner 通过 SEO_LIGHTHOUSE_BIN 环境变量定位外部 Lighthouse。
// 使用 exec.CommandContext 与参数数组，绝不拼接 shell 命令，也不走 shell 插值。
type defaultRunner struct{}

// Run 启动 Lighthouse 外部进程；未配置 SEO_LIGHTHOUSE_BIN 时返回依赖缺失。
func (defaultRunner) Run(ctx context.Context, req LighthouseRequest) (LabResult, error) {
	bin := os.Getenv("SEO_LIGHTHOUSE_BIN")
	if bin == "" {
		return LabResult{}, ErrDependencyMissing
	}
	args := []string{
		req.URL,
		"--quiet",
		"--output=json",
		"--output-path=stdout",
		"--only-categories=performance",
		"--chrome-flags=--headless=new",
	}
	if req.Strategy == "desktop" {
		args = append(args, "--preset=desktop")
	} else {
		args = append(args, "--preset=perf")
	}

	runCtx := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(runCtx, bin, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return LabResult{}, ctx.Err()
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return LabResult{}, context.DeadlineExceeded
		}
		if errors.Is(err, exec.ErrNotFound) {
			return LabResult{}, ErrDependencyMissing
		}
		message := strings.ToLower(err.Error() + " " + stderr.String())
		if strings.Contains(message, "chrome") && strings.Contains(message, "not found") {
			return LabResult{}, &Error{Code: contracts.StatusDependencyMissing, Message: "未找到兼容的 Chrome 浏览器"}
		}
		return LabResult{}, &Error{Code: "lighthouse_run_failed", Message: err.Error()}
	}
	return parseLighthouseOutput(output)
}

// lighthouseJSON 是 Lighthouse JSON 报告的最小结构。
type lighthouseJSON struct {
	LighthouseVersion string `json:"lighthouseVersion"`
	FinalURL          string `json:"finalUrl"`
	RunWarnings       []any  `json:"runWarnings"`
	Categories        struct {
		Performance struct {
			Score *float64 `json:"score"`
		} `json:"performance"`
	} `json:"categories"`
	Audits map[string]struct {
		NumericValue *float64 `json:"numericValue"`
		DisplayValue string   `json:"displayValue"`
		Score        *float64 `json:"score"`
	} `json:"audits"`
}

// parseLighthouseOutput 解析 Lighthouse stdout 中的 JSON 报告。
func parseLighthouseOutput(output []byte) (LabResult, error) {
	start := len(output)
	for index, b := range output {
		if b == '{' {
			start = index
			break
		}
	}
	if start >= len(output) {
		return LabResult{}, &Error{Code: "lighthouse_invalid_result", Message: "Lighthouse 输出中没有 JSON"}
	}
	var parsed lighthouseJSON
	if err := json.Unmarshal(output[start:], &parsed); err != nil {
		return LabResult{}, &Error{Code: "lighthouse_invalid_result", Message: err.Error()}
	}
	result := LabResult{
		Version:  parsed.LighthouseVersion,
		FinalURL: parsed.FinalURL,
		Metrics:  make(map[string]LabMetric),
	}
	for _, warning := range parsed.RunWarnings {
		result.RunWarnings = append(result.RunWarnings, fmt.Sprint(warning))
	}
	if parsed.Categories.Performance.Score != nil {
		score := int(*parsed.Categories.Performance.Score*100 + 0.5)
		result.Score = &score
	}
	metricAudits := []struct {
		key   string
		audit string
		unit  string
		good  float64
		poor  float64
	}{
		{"firstContentfulPaint", "first-contentful-paint", "milliseconds", 1800, 3000},
		{"largestContentfulPaint", "largest-contentful-paint", "milliseconds", 2500, 4000},
		{"totalBlockingTime", "total-blocking-time", "milliseconds", 200, 600},
		{"cumulativeLayoutShift", "cumulative-layout-shift", "score", 0.1, 0.25},
		{"interactionToNextPaint", "interaction-to-next-paint", "milliseconds", 200, 500},
		{"speedIndex", "speed-index", "milliseconds", 0, 0},
	}
	hasMetric := false
	for _, item := range metricAudits {
		audit, ok := parsed.Audits[item.audit]
		if !ok || audit.NumericValue == nil {
			continue
		}
		hasMetric = true
		value := *audit.NumericValue
		metric := LabMetric{
			Value:        &value,
			Unit:         item.unit,
			DisplayValue: audit.DisplayValue,
			Source:       "lighthouse-lab",
			Rating:       ratingAt(value, item.good, item.poor),
		}
		if audit.Score != nil {
			metric.Rating = scoreRating(*audit.Score)
		}
		result.Metrics[item.key] = metric
	}
	if !hasMetric {
		return LabResult{}, &Error{Code: "lighthouse_invalid_result", Message: "Lighthouse 未返回可用的导航指标"}
	}
	return result, nil
}

// ratingAt 按 CWV 阈值评级；good=0 且 poor=0 时无阈值，返回 unknown。
func ratingAt(value, good, poor float64) string {
	if good == 0 && poor == 0 {
		return "unknown"
	}
	switch {
	case value <= good:
		return "good"
	case value <= poor:
		return "needs-work"
	default:
		return "poor"
	}
}

// scoreRating 把 Lighthouse 0-1 分数映射为评级。
func scoreRating(score float64) string {
	switch {
	case score >= 0.9:
		return "good"
	case score >= 0.5:
		return "needs-work"
	default:
		return "poor"
	}
}

// LabStatus 描述 lab 数据可用性。
type LabStatus struct {
	// Provider 固定为 lighthouse。
	Provider string `json:"provider"`
	// Status 取值 available 或 dependency_missing。
	Status string `json:"status"`
	// Reason 是状态说明。
	Reason string `json:"reason,omitempty"`
	// FailureCode 在失败时给出 binary_missing、chrome_missing、timeout 或 run_failed。
	FailureCode string `json:"failureCode,omitempty"`
}

// classifyRunnerFailure 把 Runner 错误映射为依赖诊断码。
func classifyRunnerFailure(err error) LabStatus {
	var apiErr *Error
	if errors.As(err, &apiErr) {
		if apiErr.Code == contracts.StatusDependencyMissing {
			failureCode := "binary_missing"
			if strings.Contains(apiErr.Message, "Chrome") {
				failureCode = "chrome_missing"
			}
			return LabStatus{
				Provider:    "lighthouse",
				Status:      contracts.StatusDependencyMissing,
				Reason:      apiErr.Message,
				FailureCode: failureCode,
			}
		}
		return LabStatus{
			Provider:    "lighthouse",
			Status:      contracts.StatusDependencyMissing,
			Reason:      apiErr.Message,
			FailureCode: "run_failed",
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return LabStatus{
			Provider:    "lighthouse",
			Status:      contracts.StatusDependencyMissing,
			Reason:      "Lighthouse 超过运行时限",
			FailureCode: "timeout",
		}
	}
	return LabStatus{
		Provider:    "lighthouse",
		Status:      contracts.StatusDependencyMissing,
		Reason:      err.Error(),
		FailureCode: "run_failed",
	}
}

// LabData 是 lab 部分的完整结果：状态、分数与指标同处一组字段，
// 与 field 数据严格分离，避免把 HTTP 回退耗时误当成 Lighthouse 分数。
type LabData struct {
	// LabStatus 嵌入 lab 可用性状态。
	LabStatus
	// Version 是 Lighthouse 版本。
	Version string `json:"version,omitempty"`
	// FinalURL 是 lab 审计的最终地址。
	FinalURL string `json:"finalUrl,omitempty"`
	// Score 是 performance 分数 0-100；运行时缺失或未返回时为 nil。
	Score *int `json:"score,omitempty"`
	// Metrics 是 lab 指标。
	Metrics map[string]LabMetric `json:"metrics,omitempty"`
	// RunWarnings 是 Lighthouse 运行告警。
	RunWarnings []string `json:"runWarnings,omitempty"`
}

// FieldReport 是 field 部分的完整结果。
type FieldReport struct {
	// FieldStatus 嵌入 field 可用性状态。
	FieldStatus
	// Metrics 是 field 指标；未配置或无覆盖时为空。
	Metrics map[string]FieldMetric `json:"metrics,omitempty"`
	// Data 是完整 CrUX 记录。
	Data *FieldData `json:"data,omitempty"`
}

// FallbackEvidence 是 Lighthouse 不可用时的 HTTP 回退证据。
// 回退只描述传输层耗时，绝不折算为 Lighthouse 或 Core Web Vitals 分数。
type FallbackEvidence struct {
	// RequestedURL 是请求的地址。
	RequestedURL string `json:"requestedUrl"`
	// FinalURL 是重定向后的最终地址。
	FinalURL string `json:"finalUrl"`
	// HTTPStatus 是最终响应状态码。
	HTTPStatus int `json:"httpStatus"`
	// DurationMS 是完整抓取流程耗时，不是 TTFB。
	DurationMS int64 `json:"durationMs"`
	// RedirectCount 是重定向跳数。
	RedirectCount int `json:"redirectCount"`
}

// PerformanceResult 是一次性能审计的结构化结果。
type PerformanceResult struct {
	// Status 取值 complete 或 partial；依赖缺失或 field 失败时为 partial。
	Status string `json:"status"`
	// URL 是审计地址。
	URL string `json:"url"`
	// Strategy 取值 mobile 或 desktop。
	Strategy string `json:"strategy"`
	// Lab 是 Lighthouse lab 数据或依赖缺失状态。
	Lab LabData `json:"lab"`
	// Field 是 CrUX field 数据状态，始终独立存在。
	Field FieldReport `json:"field"`
	// Fallback 仅在 lab 不可用时出现，保存 HTTP 回退证据。
	Fallback *FallbackEvidence `json:"fallback,omitempty"`
	// Caveats 是本次结果的解释性说明。
	Caveats []string `json:"caveats,omitempty"`
}

// Performance 运行一次性能审计：lab 与 field 分别获取，lab 失败时退化为 HTTP 证据。
// 浏览器或 Node 缺失时仍返回 HTTP 分析结果，但 Score 保持 nil。
func Performance(ctx context.Context, rawURL string) (PerformanceResult, error) {
	result := PerformanceResult{
		Status:   contracts.StatusComplete,
		URL:      rawURL,
		Strategy: "mobile",
	}
	if strings.TrimSpace(rawURL) == "" {
		return result, &Error{Code: contracts.CodeInvalidParams, Message: "性能审计需要 URL"}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	labResult, labErr := currentRunner().Run(ctx, LighthouseRequest{
		URL:      rawURL,
		Strategy: result.Strategy,
		Timeout:  120 * time.Second,
	})
	if labErr != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		result.Lab.LabStatus = classifyRunnerFailure(labErr)
		result.Status = contracts.StatusPartial
		result.Caveats = append(result.Caveats, "Lighthouse lab 数据不可用；回退证据仅为未评分的 HTTP 传输数据。")

		fallback, fetchErr := crawl.FetchPage(ctx, rawURL, crawl.CrawlOptions{})
		if fetchErr != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			result.Caveats = append(result.Caveats, "HTTP 回退抓取失败: "+fetchErr.Error())
		} else {
			result.Fallback = &FallbackEvidence{
				RequestedURL:  fallback.RequestedURL,
				FinalURL:      fallback.FinalURL,
				HTTPStatus:    fallback.HTTPStatus,
				DurationMS:    fallback.DurationMS,
				RedirectCount: len(fallback.RedirectChain),
			}
		}
	} else {
		result.Lab.LabStatus = LabStatus{
			Provider: "lighthouse",
			Status:   "available",
			Reason:   "Lighthouse lab 运行完成",
		}
		result.Lab.Version = labResult.Version
		result.Lab.FinalURL = labResult.FinalURL
		result.Lab.Score = labResult.Score
		result.Lab.Metrics = labResult.Metrics
		result.Lab.RunWarnings = labResult.RunWarnings
		result.Caveats = append(result.Caveats, "Lighthouse 实验室指标（LCP/TBT/CLS）与 CrUX 28 天真实用户 CWV（LCP/INP/CLS）口径独立；TBT 仅作主线程响应（INP）代理，TTI 为旧版诊断项而非 Core Web Vital。")
		if labResult.Score == nil {
			result.Status = contracts.StatusPartial
			result.Caveats = append(result.Caveats, "Lighthouse 未返回 performance 分类分数。")
		}
	}

	field, fieldStatus, caveat := fetchField(ctx, rawURL, "PHONE")
	result.Field = FieldReport{
		FieldStatus: fieldStatus,
		Metrics:     field.Metrics,
	}
	if field.Status == "available" {
		result.Field.Data = &field
	}
	result.Caveats = append(result.Caveats, caveat)
	if fieldStatus.Status == "request_failed" || field.Assessment.Status == "incomplete" {
		result.Status = contracts.StatusPartial
	}
	return result, nil
}
