package docbase

import (
	"context"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"mygo-seo/internal/localvec"
)

// WikiNode 是知识 Wiki 中的一篇文档及其本地关系索引。
type WikiNode struct {
	DocumentID string
	Title      string
	Source     string
	Category   string
	Tags       []string
	Summary    string
	Terms      []string
	Related    []WikiLink
}

// WikiLink 是两篇文档之间的本地共现关系。
type WikiLink struct {
	DocumentID string
	Title      string
	Shared     []string
	Score      float64
}

// WikiGraph 是知识库的关系索引；不调用模型，按标题/标签/正文共现词计算。
type WikiGraph struct {
	Nodes     []WikiNode
	Truncated bool
}

// WikiMaxDocuments 限制参与关系计算的文章数，避免平方级计算拖垮界面。
const WikiMaxDocuments = 300

// Wiki 构建指定知识库的文档关系索引。
func (s *Store) Wiki(ctx context.Context, siteKey, kbID string) (WikiGraph, error) {
	resolvedKBID, err := s.resolveKBIDForRead(ctx, siteKey, kbID)
	if err != nil || resolvedKBID == "" {
		return WikiGraph{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT d.id,d.title,d.source,d.category,d.tags,v.content
		FROM knowledge_documents d JOIN knowledge_versions v ON v.id=d.current_version_id
		WHERE d.site_key=? AND d.kb_id=? AND d.deleted_at=0
		ORDER BY d.category,d.title LIMIT ?`, siteKey, resolvedKBID, WikiMaxDocuments+1)
	if err != nil {
		return WikiGraph{}, err
	}
	defer rows.Close()

	type wikiDocument struct {
		index      int
		terms      map[string]float64
		termWeight float64
	}
	var documents []wikiDocument
	graph := WikiGraph{}
	for rows.Next() {
		var id, title, source, category, tags, content string
		if err := rows.Scan(&id, &title, &source, &category, &tags, &content); err != nil {
			return WikiGraph{}, err
		}
		if len(graph.Nodes) >= WikiMaxDocuments {
			graph.Truncated = true
			break
		}
		node := WikiNode{
			DocumentID: id,
			Title:      title,
			Source:     source,
			Category:   normalizeCategory(category),
			Tags:       decodeTags(tags),
			Summary:    wikiSummary(content, 240),
		}
		weights := map[string]float64{}
		for _, term := range localvec.Terms(title + " " + strings.Join(node.Tags, " ")) {
			weights[term] += 3
		}
		body := content
		if runes := []rune(body); len(runes) > 6000 {
			body = string(runes[:6000])
		}
		for _, term := range localvec.Terms(body) {
			weights[term] += 1
		}
		var total float64
		for _, weight := range weights {
			total += weight
		}
		node.Terms = topWikiTerms(weights, 12)
		graph.Nodes = append(graph.Nodes, node)
		documents = append(documents, wikiDocument{
			index:      len(graph.Nodes) - 1,
			terms:      weights,
			termWeight: total,
		})
	}
	if err := rows.Err(); err != nil {
		return WikiGraph{}, err
	}

	for left := 0; left < len(documents); left++ {
		for right := left + 1; right < len(documents); right++ {
			shared, sharedWeight := sharedTerms(documents[left].terms, documents[right].terms)
			if len(shared) < 2 {
				continue
			}
			score := sharedWeight / math.Sqrt(documents[left].termWeight*documents[right].termWeight)
			if score < 0.08 {
				continue
			}
			leftNode := &graph.Nodes[documents[left].index]
			rightNode := &graph.Nodes[documents[right].index]
			leftNode.Related = append(leftNode.Related, WikiLink{
				DocumentID: rightNode.DocumentID, Title: rightNode.Title, Shared: shared, Score: score,
			})
			rightNode.Related = append(rightNode.Related, WikiLink{
				DocumentID: leftNode.DocumentID, Title: leftNode.Title, Shared: shared, Score: score,
			})
		}
	}
	for index := range graph.Nodes {
		links := graph.Nodes[index].Related
		sort.SliceStable(links, func(i, j int) bool {
			if links[i].Score != links[j].Score {
				return links[i].Score > links[j].Score
			}
			return links[i].Title < links[j].Title
		})
		if len(links) > 6 {
			links = links[:6]
		}
		graph.Nodes[index].Related = links
	}
	return graph, nil
}

// sharedTerms 返回两个文档的共现词及加权值，按权重排序。
func sharedTerms(left, right map[string]float64) ([]string, float64) {
	type weighted struct {
		term   string
		weight float64
	}
	var shared []weighted
	total := 0.0
	for term, weight := range left {
		if other, ok := right[term]; ok {
			value := math.Min(weight, other)
			shared = append(shared, weighted{term: term, weight: value})
			total += value
		}
	}
	sort.SliceStable(shared, func(i, j int) bool {
		if shared[i].weight != shared[j].weight {
			return shared[i].weight > shared[j].weight
		}
		return shared[i].term < shared[j].term
	})
	if len(shared) > 5 {
		shared = shared[:5]
	}
	terms := make([]string, len(shared))
	for index, item := range shared {
		terms[index] = item.term
	}
	return terms, total
}

// topWikiTerms 返回权重最高的词，权重相同按字典序。
func topWikiTerms(weights map[string]float64, limit int) []string {
	type weighted struct {
		term   string
		weight float64
	}
	items := make([]weighted, 0, len(weights))
	for term, weight := range weights {
		items = append(items, weighted{term: term, weight: weight})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].weight != items[j].weight {
			return items[i].weight > items[j].weight
		}
		return items[i].term < items[j].term
	})
	if len(items) > limit {
		items = items[:limit]
	}
	terms := make([]string, len(items))
	for index, item := range items {
		terms[index] = item.term
	}
	return terms
}

// wikiSummary 截取正文前若干字符作为 Wiki 摘要。
func wikiSummary(content string, limit int) string {
	content = strings.Join(strings.Fields(content), " ")
	if utf8.RuneCountInString(content) <= limit {
		return content
	}
	runes := []rune(content)
	return string(runes[:limit]) + "…"
}
