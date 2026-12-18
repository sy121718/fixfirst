package articlelib

import (
	"context"
	"encoding/json"
	"errors"

	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/docbase"
)

// KnowledgeTools 只开放当前文章目标可引用的已核验事实。
func KnowledgeTools(store *docbase.Store, siteKey, market string) ([]airuntime.Tool, error) {
	siteKey, err := NormalizeSiteKey(siteKey)
	if err != nil {
		return nil, err
	}
	scope := docbase.ReferenceScope{SiteKey: siteKey, Market: market}
	return []airuntime.Tool{
		{Name: "search_knowledge", Description: "检索当前站点与共享库中的新鲜参考事实。", Protected: true,
			Parameters: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"fact_class":{"type":"string"}},"required":["query"],"additionalProperties":false}`),
			Run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var input struct {
					Query     string
					FactClass string `json:"fact_class"`
				}
				if json.Unmarshal(args, &input) != nil || input.Query == "" {
					return "", errors.New("查询参数无效")
				}
				filter := scope
				filter.FactClass = input.FactClass
				hits, err := store.SearchReferences(ctx, filter, input.Query, 8)
				if err != nil {
					return "", err
				}
				return toolJSON(hits)
			}},
		{Name: "get_knowledge", Description: "读取同一权限范围内的已核验知识条目。", Protected: true,
			Parameters: json.RawMessage(`{"type":"object","properties":{"kb_id":{"type":"string"}},"required":["kb_id"],"additionalProperties":false}`),
			Run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var input struct {
					ID string `json:"kb_id"`
				}
				if json.Unmarshal(args, &input) != nil || input.ID == "" {
					return "", errors.New("资料标识无效")
				}
				doc, err := store.GetReference(ctx, scope, input.ID)
				if err != nil {
					return "", err
				}
				if len(doc.Body) > 24<<10 {
					return "", errors.New("条目过长，请使用 search_knowledge 检索相关片段")
				}
				return toolJSON(doc)
			}},
	}, nil
}

func toolJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	return string(raw), err
}
