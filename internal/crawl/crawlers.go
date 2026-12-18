package crawl

import "net/url"

// CrawlerKind 是爬虫的用途分类：搜索引擎或三类 AI 爬虫。
type CrawlerKind string

const (
	// CrawlerKindSearch 表示传统搜索引擎爬虫。
	CrawlerKindSearch CrawlerKind = "search"
	// CrawlerKindAITraining 表示用于模型训练的爬虫。
	CrawlerKindAITraining CrawlerKind = "ai-training"
	// CrawlerKindAISearch 表示用于 AI 搜索引用的爬虫。
	CrawlerKindAISearch CrawlerKind = "ai-search"
	// CrawlerKindAIUser 表示用户主动触发的 AI 抓取。
	CrawlerKindAIUser CrawlerKind = "ai-user"
)

// KnownCrawler 是爬虫矩阵中的一项；Fallback 表示可继承另一爬虫的 robots 规则。
type KnownCrawler struct {
	Name     string
	Token    string
	Kind     CrawlerKind
	Fallback string
}

// KnownCrawlers 是 8 个搜索引擎 + 23 个 AI/研发爬虫的分类表。
// 这是数据契约而非排名因子：AI 爬虫策略仅作展示与 finding，不进 GEO 伪精确评分。
var KnownCrawlers = []KnownCrawler{
	// 8 个搜索引擎。
	{"Googlebot", "googlebot", CrawlerKindSearch, ""},
	{"Bingbot", "bingbot", CrawlerKindSearch, ""},
	{"YandexBot", "yandexbot", CrawlerKindSearch, ""},
	{"Applebot", "applebot", CrawlerKindSearch, "Googlebot"},
	{"DuckDuckBot", "duckduckbot", CrawlerKindSearch, ""},
	{"Baiduspider", "baiduspider", CrawlerKindSearch, ""},
	{"Yeti (Naver)", "yeti", CrawlerKindSearch, ""},
	{"SeznamBot", "seznambot", CrawlerKindSearch, ""},
	// 23 个 AI/研发爬虫：训练/研发 14 / AI 搜索 5 / 用户抓取 4。
	{"GPTBot", "gptbot", CrawlerKindAITraining, ""},
	{"ClaudeBot", "claudebot", CrawlerKindAITraining, ""},
	{"Google-Extended", "google-extended", CrawlerKindAITraining, ""},
	{"GoogleOther", "googleother", CrawlerKindAITraining, ""},
	{"Applebot-Extended", "applebot-extended", CrawlerKindAITraining, "Applebot"},
	{"Meta-ExternalAgent", "meta-externalagent", CrawlerKindAITraining, ""},
	{"Meta-ExternalFetcher", "meta-externalfetcher", CrawlerKindAITraining, ""},
	{"FacebookBot", "facebookbot", CrawlerKindAITraining, ""},
	{"Amazonbot", "amazonbot", CrawlerKindAITraining, ""},
	{"CCBot", "ccbot", CrawlerKindAITraining, ""},
	{"Bytespider", "bytespider", CrawlerKindAITraining, ""},
	{"MistralAI-User", "mistralai-user", CrawlerKindAITraining, ""},
	{"MistralAI-Crawler", "mistralai-crawler", CrawlerKindAITraining, ""},
	{"Google-CloudVertexBot", "google-cloudvertexbot", CrawlerKindAITraining, ""},
	{"Claude-SearchBot", "claude-searchbot", CrawlerKindAISearch, ""},
	{"PerplexityBot", "perplexitybot", CrawlerKindAISearch, ""},
	{"OAI-SearchBot", "oai-searchbot", CrawlerKindAISearch, ""},
	{"YouBot", "youbot", CrawlerKindAISearch, ""},
	{"MistralAI-Search", "mistralai-search", CrawlerKindAISearch, ""},
	{"ChatGPT-User", "chatgpt-user", CrawlerKindAIUser, ""},
	{"Perplexity-User", "perplexity-user", CrawlerKindAIUser, ""},
	{"DuckAssistBot", "duckassistbot", CrawlerKindAIUser, ""},
	{"Claude-User", "claude-user", CrawlerKindAIUser, ""},
}

// FindCrawler 按名称查找已知爬虫；未收录返回 nil。
func FindCrawler(name string) *KnownCrawler {
	for i := range KnownCrawlers {
		if KnownCrawlers[i].Name == name {
			return &KnownCrawlers[i]
		}
	}
	return nil
}

// CrawlerVerdict 是单个爬虫在 robots 矩阵中的三态判定。
type CrawlerVerdict struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

// CrawlerRobotsMatrix 输出每个已知爬虫 allowed/blocked 的判定矩阵。
// 严格按最特定组选规则；有 Fallback 的爬虫在本组未声明时复用回退爬虫的规则。
func CrawlerRobotsMatrix(groups []robotsGroup, target *url.URL) []CrawlerVerdict {
	out := make([]CrawlerVerdict, 0, len(KnownCrawlers))
	for _, crawler := range KnownCrawlers {
		decision, line := robotsEvaluateRFC(groups, crawler.Token, target)
		state := "allowed"
		if !decision.Allowed {
			state = "blocked"
		} else if line == "" {
			// 未声明任何规则时尝试 Fallback（如 Applebot → Googlebot）。
			if crawler.Fallback != "" {
				if fallback := FindCrawler(crawler.Fallback); fallback != nil {
					fd, fline := robotsEvaluateRFC(groups, fallback.Token, target)
					if !fd.Allowed {
						state = "blocked"
						line = fline + " (via " + crawler.Fallback + ")"
					}
				}
			}
		}
		out = append(out, CrawlerVerdict{Name: crawler.Name, Kind: string(crawler.Kind), State: state, Reason: line})
	}
	return out
}
