package crawl

import (
	"net/url"
	"testing"
)

func TestCrawlerMatrixHas8SearchAnd22AI(t *testing.T) {
	search, ai := 0, 0
	seen := map[string]bool{}
	for _, c := range KnownCrawlers {
		if seen[c.Name] {
			t.Fatalf("重复爬虫: %s", c.Name)
		}
		seen[c.Name] = true
		switch c.Kind {
		case CrawlerKindSearch:
			search++
		case CrawlerKindAITraining, CrawlerKindAISearch, CrawlerKindAIUser:
			ai++
		default:
			t.Fatalf("未知爬虫类别: %s", c.Kind)
		}
	}
	if search != 8 || ai != 23 {
		t.Fatalf("爬虫数 = %d 搜索引擎 / %d AI，期望 8/23", search, ai)
	}
}

func TestCrawlerMatrixFallBackChain(t *testing.T) {
	apple := FindCrawler("Applebot")
	if apple == nil || apple.Fallback != "Googlebot" {
		t.Fatalf("Applebot 应继承 Googlebot 规则: %+v", apple)
	}
	if FindCrawler("GPTBot") == nil || FindCrawler("Google-Extended") == nil || FindCrawler("GoogleOther") == nil ||
		FindCrawler("Claude-SearchBot") == nil || FindCrawler("PerplexityBot") == nil {
		t.Fatal("缺少关键 AI 爬虫")
	}
	if FindCrawler("不存在的爬虫") != nil {
		t.Fatal("未知爬虫不应出现在矩阵中")
	}
}

func TestCrawlerMatrixVerdicts(t *testing.T) {
	groups, _ := parseRobots(`
User-agent: *
Allow: /

User-agent: GPTBot
Disallow: /
`)
	target := mustURL(t, "https://example.com/page")
	verdicts := CrawlerRobotsMatrix(groups, target)
	if len(verdicts) != len(KnownCrawlers) {
		t.Fatalf("矩阵条数 = %d，期望 %d", len(verdicts), len(KnownCrawlers))
	}
	states := map[string]string{}
	for _, v := range verdicts {
		states[v.Name] = v.State
	}
	if states["GPTBot"] != "blocked" {
		t.Fatalf("GPTBot 状态 = %q", states["GPTBot"])
	}
	if states["Googlebot"] != "allowed" {
		t.Fatalf("Googlebot 状态 = %q", states["Googlebot"])
	}
	if states["未知爬虫"] != "" {
		t.Fatal("未知爬虫不应出现在已知矩阵中")
	}
}

func TestCrawlerMatrixUnknownAgentState(t *testing.T) {
	// 一个没有对应 robots 声明的已知爬虫，其状态来自 * 组（allowed）。
	groups, _ := parseRobots("User-agent: *\nAllow: /\n")
	for _, v := range CrawlerRobotsMatrix(groups, &url.URL{Scheme: "https", Host: "example.com", Path: "/"}) {
		if v.State != "allowed" {
			t.Fatalf("%s 状态 = %q", v.Name, v.State)
		}
	}
}
