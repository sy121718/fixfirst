package contracts

import (
	"fmt"
	"strings"
	"time"
)

// Severity 表示 finding 的严重度，critical/high/medium/low/info 五档。
type Severity string

const (
	// SeverityCritical 表示阻断索引或抓取的最高级问题。
	SeverityCritical Severity = "critical"
	// SeverityHigh 表示需要尽快处理的高影响问题。
	SeverityHigh Severity = "high"
	// SeverityMedium 表示中等影响问题。
	SeverityMedium Severity = "medium"
	// SeverityLow 表示低影响或提示性问题。
	SeverityLow Severity = "low"
	// SeverityInfo 表示仅提供信息，不影响判断。
	SeverityInfo Severity = "info"
)

// Confidence 表示 finding 的确定性等级。
type Confidence string

const (
	// ConfidenceConfirmed 表示有直接脚本证据支持。
	ConfidenceConfirmed Confidence = "confirmed"
	// ConfidenceLikely 表示证据间接但仍可核验。
	ConfidenceLikely Confidence = "likely"
	// ConfidenceHypothesis 表示推测，必须写明证伪条件。
	ConfidenceHypothesis Confidence = "hypothesis"
)

// Finding 是审计报告、CLI 与 UI 共用的证据化发现契约。
// 七字段（Finding/Evidence/Impact/Fix/Confidence/Falsifiability/LeadingIndicator）
// 加严重度、分类、规则、URL 与观测时间是必填项；Scored=false 表示只展示不进评分。
// 注意：外部凭据类数字与 GEO 伪精确数字不得写入 Impact，证据门禁由调用方保证。
type Finding struct {
	Finding           string     `json:"finding"`
	Evidence          string     `json:"evidence"`
	Impact            string     `json:"impact"`
	Fix               string     `json:"fix"`
	Severity          Severity   `json:"severity"`
	Category          string     `json:"category"`
	Rule              string     `json:"rule"`
	URL               string     `json:"url"`
	ObservedAt        time.Time  `json:"observedAt"`
	Confidence        Confidence `json:"confidence"`
	Falsifiability    string     `json:"falsifiability"`
	LeadingIndicator  string     `json:"leadingIndicator"`
	FirstPrincipleObs string     `json:"firstPrincipleObservation,omitempty"`
	Dependency        string     `json:"dependency,omitempty"`
	Scored            bool       `json:"scored"`
}

// ValidateFinding 校验 finding 的必填字段、枚举与高严重度的条件必填项。
func ValidateFinding(f Finding) error {
	required := map[string]string{
		"finding":          f.Finding,
		"evidence":         f.Evidence,
		"impact":           f.Impact,
		"fix":              f.Fix,
		"category":         f.Category,
		"rule":             f.Rule,
		"url":              f.URL,
		"falsifiability":   f.Falsifiability,
		"leadingIndicator": f.LeadingIndicator,
	}
	for name, value := range required {
		if strings.TrimSpace(value) == "" {
			return &Error{Code: CodeInvalidParams, Message: "finding 缺少必填字段: " + name}
		}
	}
	switch f.Severity {
	case SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityInfo:
	default:
		return &Error{Code: CodeInvalidParams, Message: fmt.Sprintf("未知严重度: %q", f.Severity)}
	}
	switch f.Confidence {
	case ConfidenceConfirmed, ConfidenceLikely, ConfidenceHypothesis:
	default:
		return &Error{Code: CodeInvalidParams, Message: fmt.Sprintf("未知 Confidence: %q", f.Confidence)}
	}
	if f.ObservedAt.IsZero() {
		return &Error{Code: CodeInvalidParams, Message: "finding 缺少观测时间 observedAt"}
	}
	if f.Severity == SeverityCritical || f.Severity == SeverityHigh {
		if strings.TrimSpace(f.FirstPrincipleObs) == "" || strings.TrimSpace(f.Dependency) == "" {
			return &Error{Code: CodeInvalidParams, Message: "critical/high finding 必须写明第一性原理观察与依赖"}
		}
	}
	return nil
}
