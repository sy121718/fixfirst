package researchdata

import (
	"fmt"
	"sort"
	"strings"
)

// CompetitorRow 是从 SERP 结果聚合出的竞品域名。
type CompetitorRow struct {
	Domain       string
	KeywordCount int
	BestPosition int64
	AvgPosition  float64
	Appearances  int
	URL          string
	Keywords     string
}

// KeywordCompetitors 按域名聚合 SERP 结果，排除目标站及其子域。
// 只统计有 organic 位置的行；同一域名同一关键词只计一次命中。
func KeywordCompetitors(rows []Row, excludeDomain string) []CompetitorRow {
	exclude := normalizeHost(excludeDomain)
	type bucket struct {
		domain      string
		best        int64
		sum         int64
		appearances int
		url         string
		keywords    map[string]int64
	}
	buckets := make(map[string]*bucket)
	for _, row := range rows {
		if row.Position == nil || *row.Position <= 0 {
			continue
		}
		domain := normalizeHost(row.Domain)
		if domain == "" {
			domain = normalizeHost(domainOf(row.Data))
		}
		if domain == "" || sameOrSubdomain(domain, exclude) {
			continue
		}
		keyword := strings.TrimSpace(row.Keyword)
		if keyword == "" {
			keyword = strings.TrimSpace(textOf(row.Data, "keyword"))
		}
		if keyword == "" {
			continue
		}
		item := buckets[domain]
		if item == nil {
			item = &bucket{domain: domain, best: *row.Position, url: row.URL, keywords: make(map[string]int64)}
			buckets[domain] = item
		}
		item.appearances++
		item.sum += *row.Position
		if *row.Position < item.best {
			item.best = *row.Position
			if row.URL != "" {
				item.url = row.URL
			}
		}
		if previous, ok := item.keywords[keyword]; !ok || *row.Position < previous {
			item.keywords[keyword] = *row.Position
		}
	}
	out := make([]CompetitorRow, 0, len(buckets))
	for _, item := range buckets {
		out = append(out, CompetitorRow{
			Domain: item.domain, KeywordCount: len(item.keywords), BestPosition: item.best,
			AvgPosition: float64(item.sum) / float64(item.appearances), Appearances: item.appearances,
			URL: item.url, Keywords: competitorKeywordSample(item.keywords),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].KeywordCount != out[j].KeywordCount {
			return out[i].KeywordCount > out[j].KeywordCount
		}
		if out[i].BestPosition != out[j].BestPosition {
			return out[i].BestPosition < out[j].BestPosition
		}
		return out[i].Domain < out[j].Domain
	})
	return out
}

// KeywordCompetitorsMarkdown 生成归档用竞品摘要；只含前 20 个域名。
func KeywordCompetitorsMarkdown(rows []Row, excludeDomain string) string {
	competitors := KeywordCompetitors(rows, excludeDomain)
	if len(competitors) == 0 {
		return ""
	}
	limit := len(competitors)
	if limit > 20 {
		limit = 20
	}
	var b strings.Builder
	b.WriteString("\n## 竞品站点\n\n")
	b.WriteString("| 域名 | 命中关键词 | 最佳位置 | 平均位置 | URL |\n|---|---|---|---|---|\n")
	for _, item := range competitors[:limit] {
		fmt.Fprintf(&b, "| %s | %d | %d | %.1f | %s |\n",
			mdCell(item.Domain), item.KeywordCount, item.BestPosition, item.AvgPosition, mdCell(item.URL))
	}
	if len(competitors) > limit {
		fmt.Fprintf(&b, "\n仅展示前 %d 个竞品域名。\n", limit)
	}
	return b.String()
}

func sameOrSubdomain(domain, target string) bool {
	domain = normalizeHost(domain)
	target = normalizeHost(target)
	if domain == "" || target == "" {
		return false
	}
	domain = strings.TrimPrefix(domain, "www.")
	target = strings.TrimPrefix(target, "www.")
	return domain == target || strings.HasSuffix(domain, "."+target)
}

func competitorKeywordSample(keywords map[string]int64) string {
	type pair struct {
		keyword  string
		position int64
	}
	items := make([]pair, 0, len(keywords))
	for keyword, position := range keywords {
		items = append(items, pair{keyword: keyword, position: position})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].position != items[j].position {
			return items[i].position < items[j].position
		}
		return items[i].keyword < items[j].keyword
	})
	limit := len(items)
	if limit > 3 {
		limit = 3
	}
	shown := make([]string, 0, limit)
	for _, item := range items[:limit] {
		shown = append(shown, item.keyword)
	}
	return strings.Join(shown, "、")
}
