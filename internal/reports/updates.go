package reports

import (
	"sort"
	"strings"
)

// RankingUpdate 是一条官方 Google Ranking 更新事件；只作时序上下文，不代表因果。
type RankingUpdate struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Start   string `json:"start"`
	End     string `json:"end,omitempty"`
	Type    string `json:"type"`
	Product string `json:"product"`
}

// RankingUpdates 返回官方 Ranking 事件，按开始日期倒序；limit 默认 10。
func RankingUpdates(product string, limit int) []RankingUpdate {
	if product == "" {
		product = "Ranking"
	}
	if limit <= 0 {
		limit = 10
	}
	out := make([]RankingUpdate, 0, limit)
	for _, update := range diagRankingHistory {
		if !strings.EqualFold(update.Type, product) {
			continue
		}
		out = append(out, RankingUpdate{
			ID: update.ID, Name: update.Name, Start: update.Start, End: update.End,
			Type: update.Type, Product: "Ranking",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start > out[j].Start })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
