package rank

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// SerpResult 是一个关键词的 SERP 检查结果。
type SerpResult struct {
	Phrase   string
	Position int
	URL      string
	Found    bool
}

// SerpRunner 读取一组关键词的排名。
type SerpRunner interface {
	Check(ctx context.Context, domain string, phrases []string, country, device string) ([]SerpResult, string, error)
}

// Service 管理关键词并执行排名检查。
type Service struct {
	store  *Store
	runner SerpRunner
}

// NewService 创建排名跟踪服务。
func NewService(store *Store, runner SerpRunner) *Service {
	return &Service{store: store, runner: runner}
}

// AddKeyword 添加关键词。
func (s *Service) AddKeyword(site Site, phrase, country, device string) (Keyword, bool, error) {
	return s.store.AddKeyword(Keyword{
		SiteKey: site.Key, SiteLabel: site.Label, Domain: site.Domain,
		Phrase: phrase, Country: country, Device: device,
	})
}

// ListKeywords 返回站点关键词。
func (s *Service) ListKeywords(siteKey string) []Keyword { return s.store.ListKeywords(siteKey) }

// RemoveKeyword 删除关键词。
func (s *Service) RemoveKeyword(id string) bool { return s.store.RemoveKeyword(id) }

// Latest 返回最新检查。
func (s *Service) Latest(keywordID string) (Check, bool) { return s.store.Latest(keywordID) }

// Previous 返回上一次检查。
func (s *Service) Previous(keywordID string) (Check, bool) { return s.store.Previous(keywordID) }

// CheckSite 检查站点全部关键词；返回新增检查与费用。
func (s *Service) CheckSite(ctx context.Context, siteKey string) ([]Check, string, error) {
	if s.runner == nil {
		return nil, "", fmt.Errorf("SERP 提供方未接入")
	}
	keywords := s.store.ListKeywords(siteKey)
	if len(keywords) == 0 {
		return nil, "", fmt.Errorf("没有跟踪中的关键词")
	}
	now := time.Now().UTC()
	var checks []Check
	var cost string
	costTotal := 0.0
	// 按国家与设备分组，每组最多 5 个关键词，避免不同市场混用 SERP 参数。
	groups := map[string][]Keyword{}
	order := make([]string, 0)
	for _, kw := range keywords {
		key := kw.Country + "|" + kw.Device + "|" + kw.Domain
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}
		groups[key] = append(groups[key], kw)
	}
	for _, key := range order {
		all := groups[key]
		for start := 0; start < len(all); start += 5 {
			end := start + 5
			if end > len(all) {
				end = len(all)
			}
			group := all[start:end]
			phrases := make([]string, 0, len(group))
			for _, kw := range group {
				phrases = append(phrases, kw.Phrase)
			}
			results, groupCost, err := s.runner.Check(ctx, group[0].Domain, phrases, group[0].Country, group[0].Device)
			if err != nil {
				return checks, cost, err
			}
			cost = groupCost
			if parsed, parseErr := strconv.ParseFloat(groupCost, 64); parseErr == nil {
				costTotal += parsed
			}
			byPhrase := map[string]SerpResult{}
			for _, result := range results {
				byPhrase[result.Phrase] = result
			}
			for _, kw := range group {
				result := byPhrase[kw.Phrase]
				checks = append(checks, Check{
					KeywordID: kw.ID, At: now, Position: result.Position,
					URL: result.URL, Found: result.Found, Cost: groupCost,
				})
			}
		}
	}
	if costTotal > 0 {
		cost = strconv.FormatFloat(costTotal, 'f', 4, 64)
	}
	if err := s.store.AddChecks(checks); err != nil {
		return nil, cost, err
	}
	return checks, cost, nil
}
