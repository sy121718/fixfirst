package crawl

import (
	"fmt"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
)

// TechnicalInput 是一次确定性技术审计的输入；所有字段来自抓取证据。
type TechnicalInput struct {
	Parsed     *parsedPage
	FinalURL   string
	Status     int
	Canonical  CanonicalEvidence
	RobotsText string
	RobotsSize int
	ObservedAt time.Time
}

// TechnicalAudit 把 DOM 与 robots 证据转换为统一 finding 契约。
// 未提供的证据（Parsed=nil 或 ObservedAt 零值）返回空结果，不猜测。
func TechnicalAudit(in TechnicalInput) []contracts.Finding {
	if in.Parsed == nil || in.ObservedAt.IsZero() {
		return nil
	}
	var out []contracts.Finding
	add := func(rule, category string, severity contracts.Severity, scored bool, finding, evidence, impact, fix string) {
		f := contracts.Finding{
			Finding:          finding,
			Evidence:         evidence,
			Impact:           impact,
			Fix:              fix,
			Severity:         severity,
			Category:         category,
			Rule:             rule,
			URL:              in.FinalURL,
			ObservedAt:       in.ObservedAt,
			Confidence:       contracts.ConfidenceConfirmed,
			Falsifiability:   "重新抓取同一 URL 并复跑本检查，若证据消失则本条被证伪",
			LeadingIndicator: "下次抓取后该检查项是否仍命中",
			Scored:           scored,
		}
		if severity == contracts.SeverityCritical || severity == contracts.SeverityHigh {
			f.FirstPrincipleObs = "搜索引擎与 AI 爬虫依赖可抓取、可核验的原始 HTML 证据"
			f.Dependency = "本次抓取的原始响应与 DOM 解析结果"
		}
		out = append(out, f)
	}

	// SPM-04：相对 sitemap URL 被忽略；SPM-01/02：robots 内容异常。
	if _, sitemaps := parseRobotsWithSitemaps(in.RobotsText); len(sitemaps) > 0 {
		for _, sitemap := range sitemaps {
			if !isValidSitemapURL(sitemap) {
				add("SPM-04", "robots", contracts.SeverityMedium, true,
					"robots.txt 中的 Sitemap 行使用相对 URL",
					"Sitemap: "+sitemap,
					"Google 忽略相对 sitemap URL，可能导致页面发现延迟",
					"改为绝对 http(s) URL")
			}
		}
	}
	if exceedsRobotsWarningLimit(in.RobotsSize) {
		add("SPM-02", "robots", contracts.SeverityMedium, true,
			"robots.txt 超过 500 KiB 截断阈值",
			fmt.Sprintf("响应体 %d 字节", in.RobotsSize),
			"Google 可能截断后面的规则，导致禁止/允许判定失真",
			"压缩 robots.txt，把长规则合并为前缀规则")
	}
	if looksLikeHTMLRobots(in.RobotsText) {
		add("SPM-01", "robots", contracts.SeverityMedium, true,
			"robots.txt 返回 HTML 页面",
			"响应以 HTML 标签开头",
			"所有爬虫会把页面文本当作无效规则，导致抓取策略失效",
			"修正服务端路由，让 /robots.txt 返回纯文本")
	}

	// SPM-22：软 404。
	if IsSoft404(in.Parsed, in.Status) {
		add("SPM-22", "response", contracts.SeverityHigh, true,
			"模板路径返回 200 但页面内容是 404",
			"标题="+in.Parsed.title+"，正文="+in.Parsed.textSample,
			"不存在页面进入索引，稀释站点质量信号",
			"让服务端对不存在路径返回真 404 或 410")
	}

	// canonical 异常：缺失、多重、相对与指向他处。
	canonical := ValidateCanonical(in.Canonical, in.FinalURL)
	if canonical.Missing {
		add("SPM-38", "canonical", contracts.SeverityMedium, true,
			"页面缺少 canonical 声明", "DOM 中无有效 canonical",
			"参数变体可能被当作重复页面", "添加指向自身规范地址的 rel=canonical")
	}
	if canonical.Multiple {
		add("SPM-39", "canonical", contracts.SeverityMedium, true,
			"同一页面声明多个冲突 canonical", "canonical 证据含多个不同目标",
			"搜索引擎无法确定规范地址", "只保留一个 canonical")
	}
	if canonical.Relative {
		add("SPM-40", "canonical", contracts.SeverityMedium, true,
			"canonical 使用相对 URL", "canonical 原始值不是绝对地址",
			"不同解析基准可能得到不同规范地址", "改为绝对 URL")
	}
	if canonical.PointsElsewhere {
		add("SPM-41", "canonical", contracts.SeverityLow, true,
			"canonical 指向其他 URL", "canonical 目标与最终地址不一致",
			"页面权重可能被汇总到其他 URL", "确认是否刻意聚合，否则改为自身地址")
	}

	// hreflang：自指、x-default、语言码合法性与互指。
	if len(in.Parsed.alternateLinks) > 0 {
		check := CheckHreflang(in.Parsed, in.FinalURL, "")
		if !check.HasSelf {
			add("SPM-26", "hreflang", contracts.SeverityMedium, true,
				"hreflang 集合不包含自身", "alternate 标签没有指向当前 URL",
				"搜索引擎可能忽略整组 hreflang", "为当前语言版本添加指向自身的 alternate")
		}
		if !check.HasXDefault {
			add("SPM-27", "hreflang", contracts.SeverityLow, false,
				"hreflang 集合缺少 x-default", "alternate 标签中没有 hreflang=x-default",
				"未知语言访客可能看不到合适的版本", "添加 x-default 兜底版本")
		}
		if len(check.InvalidLangs) > 0 {
			add("SPM-68", "hreflang", contracts.SeverityMedium, true,
				"hreflang 语言码不符合 BCP 47",
				"非法语言码: "+strings.Join(check.InvalidLangs, ", "),
				"非法语言码的 alternate 会被 Google 直接忽略，整组语言定向失效",
				"改用规范 BCP 47 语言码（如 en-UK → en-GB、zh_CN → zh-CN）")
		}
	}

	// JSON-LD：语法与 @context/@type。
	// 合法 @graph、@type 数组与顶层数组均视为有效，不再命中 SPM-62。
	// Rich Results 字段缺失只记录在 JSONLDBlock.Warnings，不产出 finding、不扣分。
	for _, block := range ExtractJSONLD(in.Parsed) {
		if !block.Valid {
			add("SPM-62", "schema", contracts.SeverityMedium, true,
				"JSON-LD 解析失败或缺少 @context/@type",
				"失败原因="+block.Error+"，脚本内容: "+block.Raw,
				"结构化数据不会生效，Rich Results 与 AI 摘要都无法引用",
				"按 invalid_json / missing_context / missing_type 逐项修正 JSON-LD")
		}
	}
	return out
}
