package contracts

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// completeFinding 返回满足七字段契约的一条 finding。
func completeFinding() Finding {
	return Finding{
		Finding:           "Googlebot 被 robots.txt 禁止抓取首页",
		Evidence:          "robots.txt 第 3 行 User-agent: Googlebot / Disallow: /",
		Impact:            "首页可能从 Google 索引中消失",
		Fix:               "移除该 Disallow 规则并重新提交索引",
		Severity:          SeverityCritical,
		Category:          "robots",
		Rule:              "SPM-05",
		URL:               "https://example.com/robots.txt",
		ObservedAt:        time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
		Confidence:        ConfidenceConfirmed,
		Falsifiability:    "若 Google Search Console 的 URL 检查显示允许抓取，则本条被证伪",
		LeadingIndicator:  "未来 14 天首页索引状态与被抓取次数",
		FirstPrincipleObs: "robots.txt 是抓取前的访问控制，拒绝规则直接阻断抓取",
		Dependency:        "需要站点根路径的 robots.txt 原文",
		Scored:            true,
	}
}

func TestFindingContractAcceptsCompleteFinding(t *testing.T) {
	f := completeFinding()
	if err := ValidateFinding(f); err != nil {
		t.Fatalf("完整 finding 被拒绝: %v", err)
	}
}

func TestFindingContractRequiresSevenFields(t *testing.T) {
	base := completeFinding()
	cases := map[string]func(*Finding){
		"Finding":          func(f *Finding) { f.Finding = "" },
		"Evidence":         func(f *Finding) { f.Evidence = "" },
		"Impact":           func(f *Finding) { f.Impact = "" },
		"Fix":              func(f *Finding) { f.Fix = "" },
		"Confidence":       func(f *Finding) { f.Confidence = "" },
		"Falsifiability":   func(f *Finding) { f.Falsifiability = "" },
		"LeadingIndicator": func(f *Finding) { f.LeadingIndicator = "" },
		"Category":         func(f *Finding) { f.Category = "" },
		"Rule":             func(f *Finding) { f.Rule = "" },
		"URL":              func(f *Finding) { f.URL = "" },
		"Severity":         func(f *Finding) { f.Severity = "" },
		"ObservedAt":       func(f *Finding) { f.ObservedAt = time.Time{} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := base
			mutate(&f)
			if err := ValidateFinding(f); err == nil {
				t.Fatalf("缺少 %s 的 finding 应被拒绝", name)
			}
		})
	}
}

func TestFindingContractEnums(t *testing.T) {
	base := completeFinding()
	for _, confidence := range []Confidence{ConfidenceConfirmed, ConfidenceLikely, ConfidenceHypothesis} {
		f := base
		f.Confidence = confidence
		if err := ValidateFinding(f); err != nil {
			t.Fatalf("合法 Confidence %q 被拒绝: %v", confidence, err)
		}
	}
	f := base
	f.Confidence = Confidence("guess")
	if err := ValidateFinding(f); err == nil {
		t.Fatal("未知 Confidence 应被拒绝")
	}
	for _, severity := range []Severity{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityInfo} {
		f = base
		f.Severity = severity
		if err := ValidateFinding(f); err != nil {
			t.Fatalf("合法 Severity %q 被拒绝: %v", severity, err)
		}
	}
	f = base
	f.Severity = Severity("blocker")
	if err := ValidateFinding(f); err == nil {
		t.Fatal("未知 Severity 应被拒绝")
	}
}

func TestFindingContractHighSeverityRequiresExtraFields(t *testing.T) {
	for _, severity := range []Severity{SeverityCritical, SeverityHigh} {
		f := completeFinding()
		f.Severity = severity
		f.FirstPrincipleObs = ""
		if err := ValidateFinding(f); err == nil {
			t.Fatalf("%s 缺 First-Principle Observation 应被拒绝", severity)
		}
		f = completeFinding()
		f.Severity = severity
		f.Dependency = ""
		if err := ValidateFinding(f); err == nil {
			t.Fatalf("%s 缺 Dependency 应被拒绝", severity)
		}
	}
	// 低严重度不需要额外字段；字段为空时也不应报错。
	f := completeFinding()
	f.Severity = SeverityMedium
	f.FirstPrincipleObs = ""
	f.Dependency = ""
	if err := ValidateFinding(f); err != nil {
		t.Fatalf("中严重度不应强制额外字段: %v", err)
	}
}

func TestFindingContractDisplayOnlyIsValid(t *testing.T) {
	f := completeFinding()
	f.Scored = false
	if err := ValidateFinding(f); err != nil {
		t.Fatalf("仅展示的 finding 也应合法: %v", err)
	}
}

func TestFindingJSONKeepsCamelCaseContract(t *testing.T) {
	f := completeFinding()
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"finding", "evidence", "impact", "fix", "severity", "category", "rule", "url", "observedAt", "confidence", "falsifiability", "leadingIndicator", "scored"} {
		if !strings.Contains(string(raw), `"`+key+`"`) {
			t.Fatalf("JSON 缺少字段 %s: %s", key, raw)
		}
	}
	var decoded Finding
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFinding(decoded); err != nil {
		t.Fatalf("往返后 finding 校验失败: %v", err)
	}
	// 不填可选字段的旧 JSON 仍可解析，不破坏已有报告数据。
	var legacy Finding
	if err := json.Unmarshal([]byte(`{"finding":"标题缺失","evidence":"DOM 中无 title","severity":"medium"}`), &legacy); err != nil {
		t.Fatalf("旧格式解析失败: %v", err)
	}
	if legacy.Finding != "标题缺失" || legacy.Scored {
		t.Fatalf("旧格式解析结果不符: %+v", legacy)
	}
}
