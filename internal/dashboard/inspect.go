package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/google"
)

// ListProperties 返回可手动绑定的 GA4 属性列表。
// 属性列表沿用 loadProperties 的进程内缓存；GA4 未接入或上游失败时返回明确错误，
// 不伪造空列表。
func (s *Service) ListProperties(ctx context.Context) ([]PropertyOption, error) {
	if s.ga4 == nil {
		return nil, fmt.Errorf("GA4 数据源未接入")
	}
	if err := s.loadProperties(ctx); err != nil {
		return nil, fmt.Errorf("读取 GA4 属性列表失败: %w", err)
	}
	s.mu.Lock()
	properties := append([]google.PropertySummary(nil), s.properties...)
	s.mu.Unlock()
	return propertyOptions(properties), nil
}

// URLInspection 是 URL Inspection 的只读解析结果。
// 上游未返回的字段保持空字符串，不做推断或补默认值。
type URLInspection struct {
	Verdict         string
	CoverageState   string
	RobotsTxtState  string
	IndexingState   string
	PageFetchState  string
	LastCrawlTime   string
	GoogleCanonical string
	UserCanonical   string
	Warnings        []string
	Raw             json.RawMessage
}

// InspectURL 对 site 属性下的 target 执行只读 URL Inspection。
// 属性取 site.Domain，为空时退回 site.Key。
// 上游 HTTP 错误、依赖缺失与 URL 不属于属性等错误原样返回（带中文前缀）。
func (s *Service) InspectURL(ctx context.Context, site Site, target string) (URLInspection, error) {
	if s.gsc == nil {
		return URLInspection{}, fmt.Errorf("Search Console 数据源未接入")
	}
	property := strings.TrimSpace(site.Domain)
	if property == "" {
		property = site.Key
	}
	input := map[string]any{"kind": "inspection", "property": property, "url": target}
	raw, err := json.Marshal(input)
	if err != nil {
		return URLInspection{}, fmt.Errorf("URL Inspection 参数序列化失败: %w", err)
	}
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
	dataset, err := s.gsc.Fetch(ctx, scope, raw)
	if err != nil {
		return URLInspection{}, fmt.Errorf("URL Inspection 读取失败: %w", err)
	}
	// 提供方用数据集状态表达依赖缺失（不返回 error），这里转成明确错误。
	if dataset.Status == contracts.StatusDependencyMissing {
		message := "URL Inspection 依赖缺失"
		if len(dataset.Warnings) > 0 {
			message += "：" + strings.Join(dataset.Warnings, "；")
		}
		return URLInspection{
			Warnings: append([]string(nil), dataset.Warnings...),
			Raw:      append(json.RawMessage(nil), dataset.Raw...),
		}, fmt.Errorf("%s", message)
	}
	return parseURLInspection(dataset)
}

// parseURLInspection 把 URL Inspection 数据集解析为结构。
// 只有 complete 状态才解析 indexStatusResult；其他状态保留警告与原始响应。
func parseURLInspection(dataset providers.Dataset) (URLInspection, error) {
	out := URLInspection{Raw: append(json.RawMessage(nil), dataset.Raw...)}
	if dataset.Status != contracts.StatusComplete {
		out.Warnings = append([]string(nil), dataset.Warnings...)
		return out, nil
	}
	if len(dataset.Raw) == 0 {
		return out, fmt.Errorf("URL Inspection 响应为空")
	}
	var payload struct {
		InspectionResult struct {
			IndexStatusResult struct {
				Verdict         string `json:"verdict"`
				CoverageState   string `json:"coverageState"`
				RobotsTxtState  string `json:"robotsTxtState"`
				IndexingState   string `json:"indexingState"`
				PageFetchState  string `json:"pageFetchState"`
				LastCrawlTime   string `json:"lastCrawlTime"`
				GoogleCanonical string `json:"googleCanonical"`
				UserCanonical   string `json:"userCanonical"`
			} `json:"indexStatusResult"`
		} `json:"inspectionResult"`
	}
	if err := json.Unmarshal(dataset.Raw, &payload); err != nil {
		return out, fmt.Errorf("解析 URL Inspection 响应失败: %w", err)
	}
	result := payload.InspectionResult.IndexStatusResult
	out.Verdict = result.Verdict
	out.CoverageState = result.CoverageState
	out.RobotsTxtState = result.RobotsTxtState
	out.IndexingState = result.IndexingState
	out.PageFetchState = result.PageFetchState
	out.LastCrawlTime = result.LastCrawlTime
	out.GoogleCanonical = result.GoogleCanonical
	out.UserCanonical = result.UserCanonical
	return out, nil
}
