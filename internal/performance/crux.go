package performance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// FieldMetric 是 CrUX field 数据中的一项指标。
type FieldMetric struct {
	// P75 是第 75 百分位数值；缺失时为 nil，绝不写成 0。
	P75 *float64 `json:"p75,omitempty"`
	// Unit 是指标单位。
	Unit string `json:"unit"`
	// Rating 取值 good、needs-work、poor。
	Rating string `json:"rating"`
}

// FieldData 是 CrUX field 数据。
type FieldData struct {
	// Source 固定为 crux。
	Source string `json:"source"`
	// Status 取值为 available 时表示拿到数据。
	Status string `json:"status"`
	// Scope 取值为 url 或 origin。
	Scope string `json:"scope"`
	// FormFactor 取值为 PHONE 或 DESKTOP。
	FormFactor string `json:"formFactor"`
	// URL 是命中的 URL 级记录。
	URL string `json:"url,omitempty"`
	// Origin 是命中的源站记录。
	Origin string `json:"origin,omitempty"`
	// CollectionPeriod 是采集周期。
	CollectionPeriod CollectionPeriod `json:"collectionPeriod"`
	// Metrics 是 CLS、INP、LCP 三项指标。
	Metrics map[string]FieldMetric `json:"metrics,omitempty"`
	// Assessment 是综合评估。
	Assessment FieldAssessment `json:"assessment"`
}

// CollectionPeriod 是 CrUX 的滚动采集周期。
type CollectionPeriod struct {
	// FirstDate 是起始日期 YYYY-MM-DD。
	FirstDate string `json:"firstDate,omitempty"`
	// LastDate 是结束日期 YYYY-MM-DD。
	LastDate string `json:"lastDate,omitempty"`
}

// FieldAssessment 是 CrUX 综合评估。
type FieldAssessment struct {
	// Status 取值 good、needs-work、poor 或 incomplete。
	Status string `json:"status"`
	// AvailableMetrics 是可用指标数。
	AvailableMetrics int `json:"availableMetrics"`
	// MissingMetrics 是缺失指标名。
	MissingMetrics []string `json:"missingMetrics,omitempty"`
}

// FieldStatus 描述 field 数据可用性，与 lab 状态完全分离。
type FieldStatus struct {
	// Provider 固定为 crux。
	Provider string `json:"provider"`
	// Status 取值 not_configured、available、unavailable_no_coverage 或 request_failed。
	Status string `json:"status"`
	// Reason 是状态说明。
	Reason string `json:"reason,omitempty"`
	// CheckedURL 是被查询的 URL。
	CheckedURL string `json:"checkedUrl,omitempty"`
	// CheckedOrigin 是被查询的源站。
	CheckedOrigin string `json:"checkedOrigin,omitempty"`
	// FormFactor 是查询的设备形态。
	FormFactor string `json:"formFactor,omitempty"`
	// HTTPStatus 是最后一次 API 响应状态码。
	HTTPStatus int `json:"httpStatus,omitempty"`
}

// cruxEndpoint 是 CrUX API 端点；测试可替换。
var cruxEndpoint = "https://chromeuxreport.googleapis.com/v1/records:queryRecord"

// cruxClient 是 HTTP 客户端；测试可替换为 httptest 客户端。
var cruxClient = &http.Client{Timeout: 10 * time.Second}

// crUX 指标阈值。
const (
	cruxCLSGood = 0.1
	cruxCLSPoor = 0.25
	cruxINPGood = 200
	cruxINPPoor = 500
	cruxLCPGood = 2500
	cruxLCPPoor = 4000
)

// cruxRecord 是 CrUX 响应中的记录结构。
type cruxRecord struct {
	Key struct {
		URL        string `json:"url"`
		Origin     string `json:"origin"`
		FormFactor string `json:"formFactor"`
	} `json:"key"`
	CollectionPeriod struct {
		FirstDate cruxDate `json:"firstDate"`
		LastDate  cruxDate `json:"lastDate"`
	} `json:"collectionPeriod"`
	Metrics map[string]struct {
		Percentiles struct {
			P75 *json.Number `json:"p75"`
		} `json:"percentiles"`
	} `json:"metrics"`
}

// cruxDate 是 CrUX 的日期结构。
type cruxDate struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

// fetchField 查询 CrUX field 数据。未配置 API Key 时返回 not_configured，
// 绝不伪造 field 值；查询失败与无覆盖分别返回独立状态。
func fetchField(ctx context.Context, rawURL, formFactor string) (FieldData, FieldStatus, string) {
	status := FieldStatus{
		Provider:   "crux",
		FormFactor: formFactor,
		CheckedURL: rawURL,
	}
	if origin := fieldOrigin(rawURL); origin != "" {
		status.CheckedOrigin = origin
	}

	apiKey := os.Getenv("SEO_CRUX_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("CRUX_API_KEY")
	}
	if apiKey == "" {
		status.Status = "not_configured"
		status.Reason = "未配置 CrUX API Key，本次未检查 field Core Web Vitals"
		return FieldData{}, status, "Field Core Web Vitals 本次未检查。"
	}

	attempts := []map[string]string{
		{"url": rawURL},
		{"origin": status.CheckedOrigin},
	}
	var lastStatus int
	for _, attempt := range attempts {
		body := map[string]any{
			"formFactor": formFactor,
			"metrics": []string{
				"cumulative_layout_shift",
				"interaction_to_next_paint",
				"largest_contentful_paint",
			},
		}
		for key, value := range attempt {
			if value == "" {
				continue
			}
			body[key] = value
		}
		payload, err := json.Marshal(body)
		if err != nil {
			continue
		}

		requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		req, reqErr := http.NewRequestWithContext(requestCtx, http.MethodPost, cruxEndpoint+"?key="+apiKey, bytes.NewReader(payload))
		if reqErr != nil {
			cancel()
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, doErr := cruxClient.Do(req)
		if doErr != nil {
			cancel()
			if ctx.Err() != nil {
				status.Status = "request_failed"
				status.Reason = "CrUX 查询被取消"
				return FieldData{}, status, "CrUX field 数据查询被取消。"
			}
			status.Status = "request_failed"
			status.Reason = "CrUX 查询失败: " + doErr.Error()
			return FieldData{}, status, "CrUX field 数据当前不可用。"
		}
		var decoded struct {
			Record *cruxRecord `json:"record"`
		}
		decodedErr := json.NewDecoder(resp.Body).Decode(&decoded)
		_ = resp.Body.Close()
		cancel()
		lastStatus = resp.StatusCode
		status.HTTPStatus = resp.StatusCode

		if resp.StatusCode == http.StatusNotFound {
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			status.Status = "request_failed"
			status.Reason = fmt.Sprintf("CrUX 返回 HTTP %d", resp.StatusCode)
			return FieldData{}, status, "CrUX field 数据当前不可用。"
		}
		if resp.StatusCode != http.StatusOK || decodedErr != nil || decoded.Record == nil {
			status.Status = "request_failed"
			status.Reason = fmt.Sprintf("CrUX 返回不可用响应（HTTP %d）", resp.StatusCode)
			return FieldData{}, status, "CrUX field 数据当前不可用。"
		}

		field := parseFieldRecord(decoded.Record, formFactor)
		status.Status = "available"
		status.Reason = fmt.Sprintf("Chrome UX Report %s 级 field 数据可用", field.Scope)
		caveat := fmt.Sprintf("CrUX %s 级 %s field 数据覆盖滚动采集周期，与 Lighthouse lab 运行无关。",
			field.Scope, strings.ToLower(formFactor))
		return field, status, caveat
	}

	status.Status = "unavailable_no_coverage"
	status.HTTPStatus = lastStatus
	status.Reason = "Chrome UX Report 没有该 URL 或源站足够的 field 数据"
	return FieldData{}, status, "Chrome UX Report 没有足够的设备级 field 数据。"
}

// parseFieldRecord 把 CrUX 记录转换为 FieldData。
func parseFieldRecord(record *cruxRecord, formFactor string) FieldData {
	field := FieldData{
		Source:     "crux",
		Status:     "available",
		FormFactor: formFactor,
		URL:        record.Key.URL,
		Origin:     record.Key.Origin,
		Metrics:    make(map[string]FieldMetric),
	}
	if record.Key.URL != "" {
		field.Scope = "url"
	} else {
		field.Scope = "origin"
	}
	field.CollectionPeriod = CollectionPeriod{
		FirstDate: formatCruxDate(record.CollectionPeriod.FirstDate),
		LastDate:  formatCruxDate(record.CollectionPeriod.LastDate),
	}

	metricValues := map[string]struct {
		key  string
		unit string
		good float64
		poor float64
	}{
		"cumulative_layout_shift":   {"cumulativeLayoutShift", "score", cruxCLSGood, cruxCLSPoor},
		"interaction_to_next_paint": {"interactionToNextPaint", "milliseconds", cruxINPGood, cruxINPPoor},
		"largest_contentful_paint":  {"largestContentfulPaint", "milliseconds", cruxLCPGood, cruxLCPPoor},
	}
	var missing []string
	var available int
	var hasPoor, hasNeedsWork bool
	for rawName, spec := range metricValues {
		metric, ok := record.Metrics[rawName]
		value, hasValue := cruxP75(metric.Percentiles.P75)
		if !ok || !hasValue {
			missing = append(missing, spec.key)
			continue
		}
		available++
		rating := ratingAt(value, spec.good, spec.poor)
		field.Metrics[spec.key] = FieldMetric{P75: &value, Unit: spec.unit, Rating: rating}
		switch rating {
		case "poor":
			hasPoor = true
		case "needs-work":
			hasNeedsWork = true
		}
	}
	field.Assessment = FieldAssessment{
		Status:           "good",
		AvailableMetrics: available,
		MissingMetrics:   missing,
	}
	switch {
	case len(missing) > 0:
		field.Assessment.Status = "incomplete"
	case hasPoor:
		field.Assessment.Status = "poor"
	case hasNeedsWork:
		field.Assessment.Status = "needs-work"
	}
	return field
}

// cruxP75 解析 CrUX 的 p75 数值。
func cruxP75(raw *json.Number) (float64, bool) {
	if raw == nil {
		return 0, false
	}
	value, err := raw.Float64()
	if err != nil || value < 0 {
		return 0, false
	}
	return value, true
}

// formatCruxDate 输出 YYYY-MM-DD；缺字段时返回空串。
func formatCruxDate(date cruxDate) string {
	if date.Year == 0 || date.Month == 0 || date.Day == 0 {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", date.Year, date.Month, date.Day)
}

// fieldOrigin 提取 URL 源站；解析失败时返回空串。
func fieldOrigin(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}
