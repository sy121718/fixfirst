package crawl

import (
	"net/url"
	"testing"
	"time"
)

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// RFC 9309 示例：一个 UA 只能遵守最特定（最长 agent 名匹配）的组。
func TestRFC9309MostSpecificGroupWins(t *testing.T) {
	groups, _ := parseRobots(`
User-agent: *
Disallow: /

User-agent: Googlebot
Allow: /
`)
	decision, line := robotsEvaluateRFC(groups, "Googlebot/2.1", mustURL(t, "https://example.com/"))
	if !decision.Allowed || line == "" {
		t.Fatalf("Googlebot 应命中特定组并允许首页: %+v, %q", decision, line)
	}
	decision, line = robotsEvaluateRFC(groups, "Bingbot/2.0", mustURL(t, "https://example.com/"))
	if decision.Allowed || line == "" {
		t.Fatalf("Bingbot 应回退 * 组并被禁止: %+v, %q", decision, line)
	}
}

func TestRFC9309AgentNameIsSubstringMatch(t *testing.T) {
	groups, _ := parseRobots(`
User-agent: Googlebot-Image
Disallow: /images/

User-agent: Googlebot
Disallow: /private/

User-agent: *
Allow: /
`)
	// Googlebot-Image 同时匹配前两组，选更具体的 Googlebot-Image。
	decision, _ := robotsEvaluateRFC(groups, "Googlebot-Image/1.0", mustURL(t, "https://example.com/images/a.png"))
	if decision.Allowed {
		t.Fatal("Googlebot-Image 应命中自己的组并被禁止 /images/")
	}
	decision, _ = robotsEvaluateRFC(groups, "Googlebot/2.1", mustURL(t, "https://example.com/images/a.png"))
	if !decision.Allowed {
		t.Fatal("Googlebot 不应继承 Googlebot-Image 的规则")
	}
}

func TestRFC9309AllowBeatsDisallowOnTieAndLongestPatternWins(t *testing.T) {
	groups, _ := parseRobots(`
User-agent: *
Disallow: /private
Allow: /private/page
`)
	decision, _ := robotsEvaluateRFC(groups, "AnyBot", mustURL(t, "https://example.com/private/page"))
	if !decision.Allowed {
		t.Fatal("更长的 Allow 应优先")
	}
	decision, _ = robotsEvaluateRFC(groups, "AnyBot", mustURL(t, "https://example.com/private/secret"))
	if decision.Allowed {
		t.Fatal("Disallow /private 应命中")
	}
}

func TestRFC9309EmptyDisallowAllowsAll(t *testing.T) {
	groups, _ := parseRobots("User-agent: *\nDisallow:\n")
	decision, _ := robotsEvaluateRFC(groups, "AnyBot", mustURL(t, "https://example.com/anything"))
	if !decision.Allowed {
		t.Fatal("空 Disallow 表示允许全部")
	}
}

func TestRobotsSitemapDirectiveParsing(t *testing.T) {
	groups, sitemaps := parseRobotsWithSitemaps(`User-agent: *
Disallow: /private
Sitemap: https://example.com/sitemap.xml
Sitemap: /relative.xml
`)
	if len(groups) != 1 {
		t.Fatalf("组数 = %d", len(groups))
	}
	if len(sitemaps) != 2 {
		t.Fatalf("Sitemap 行数 = %d", len(sitemaps))
	}
	if !isValidSitemapURL(sitemaps[0]) {
		t.Fatal("绝对 sitemap URL 应有效")
	}
	if isValidSitemapURL(sitemaps[1]) {
		t.Fatal("相对 sitemap URL 应被 Google 忽略")
	}
}

func TestRobotsHTMLPageDetection(t *testing.T) {
	if !looksLikeHTMLRobots("<!doctype html><html><head><title>Not Found</title></head></html>") {
		t.Fatal("HTML 内容应被识别为误当 robots")
	}
	if looksLikeHTMLRobots("User-agent: *\nDisallow: /private\n") {
		t.Fatal("正常 robots 文本不应被识别为 HTML")
	}
}

func TestRobotsSizeLimitWarning(t *testing.T) {
	if !exceedsRobotsWarningLimit(500*1024 + 1) {
		t.Fatal("超过 500 KiB 应告警（Google 截断阈值）")
	}
	if exceedsRobotsWarningLimit(500 * 1024) {
		t.Fatal("恰好 500 KiB 不应告警")
	}
}

func TestRobotsCrawlDelayEstimate(t *testing.T) {
	_, delay := parseRobots("User-agent: Bingbot\nCrawl-delay: 2\n")
	if delay != 2*time.Second {
		t.Fatalf("Crawl-delay = %v", delay)
	}
}
