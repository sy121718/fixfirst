package ui

import (
	"context"
	"sync"

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/rank"
)

// RankSource 提供独立关键词排名跟踪。
type RankSource interface {
	AddKeyword(site Site, phrase, country, device string) (bool, error)
	ListKeywords(siteKey string) []rank.Keyword
	RemoveKeyword(id string) bool
	Latest(keywordID string) (rank.Check, bool)
	Previous(keywordID string) (rank.Check, bool)
	CheckSite(ctx context.Context, siteKey string) ([]rank.Check, string, error)
}

// RankPairsSource 可一次读取该站所有关键词最近两次检查，替代逐词 N+1 查询。
type RankPairsSource interface {
	RecentPairs(siteKey string) map[string][2]rank.Check
}

// RankHistorySource 可按完整站点键和关键词 ID 读取全部已存检查；缺少该能力时不以最近两次代替历史。
type RankHistorySource interface {
	History(siteKey, keywordID string) ([]rank.Check, error)
}

// LiveRankings 使用本地 rank-tracking.json 与 DataForSEO SERP。
type LiveRankings struct {
	mu      sync.Mutex
	service *rank.Service
	err     error
	// 读路径用独立只读池，写路径仍走单写连接。
	readService *rank.Service
	readErr     error
}

// NewLiveRankings 创建排名跟踪来源。
func NewLiveRankings() *LiveRankings { return &LiveRankings{} }

func (l *LiveRankings) serviceOrError() (*rank.Service, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.service != nil {
		return l.service, nil
	}
	if l.err != nil {
		return nil, l.err
	}
	storeCfg, err := localcfg.Open()
	if err != nil {
		l.err = err
		return nil, err
	}
	db, err := localdb.OpenDefault()
	if err != nil {
		l.err = err
		return nil, err
	}
	store, err := rank.OpenSQLite(db, storeCfg.Path("rank-tracking.json"))
	if err != nil {
		l.err = err
		return nil, err
	}
	l.service = rank.NewService(store, rank.NewDataForSEORunner())
	return l.service, nil
}

// readServiceOrError 返回只读排名服务；显式注入的 service 优先，不得越过它开默认库。
func (l *LiveRankings) readServiceOrError() (*rank.Service, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.service != nil {
		return l.service, nil
	}
	if l.readService != nil {
		return l.readService, nil
	}
	if l.readErr != nil {
		return nil, l.readErr
	}
	db, err := localdb.OpenReadOnlyDefault()
	if err != nil {
		l.readErr = err
		return nil, err
	}
	// 只读池上跳过旧 JSON 导入：导入是写操作，会被 query_only 拒绝。
	store, err := rank.OpenSQLite(db, "")
	if err != nil {
		l.readErr = err
		return nil, err
	}
	l.readService = rank.NewService(store, nil)
	return l.readService, nil
}

// AddKeyword 添加关键词。
func (l *LiveRankings) AddKeyword(site Site, phrase, country, device string) (bool, error) {
	service, err := l.serviceOrError()
	if err != nil {
		return false, err
	}
	_, created, err := service.AddKeyword(rank.Site{
		Key: site.Key, Domain: site.Domain, Label: site.Label,
	}, phrase, country, device)
	return created, err
}

// ListKeywords 返回站点关键词。
func (l *LiveRankings) ListKeywords(siteKey string) []rank.Keyword {
	service, err := l.readServiceOrError()
	if err != nil {
		return nil
	}
	return service.ListKeywords(siteKey)
}

// RemoveKeyword 删除关键词。
func (l *LiveRankings) RemoveKeyword(id string) bool {
	service, err := l.serviceOrError()
	if err != nil {
		return false
	}
	return service.RemoveKeyword(id)
}

// Latest 返回最新检查。
func (l *LiveRankings) Latest(keywordID string) (rank.Check, bool) {
	service, err := l.readServiceOrError()
	if err != nil {
		return rank.Check{}, false
	}
	return service.Latest(keywordID)
}

// Previous 返回上一次检查。
func (l *LiveRankings) Previous(keywordID string) (rank.Check, bool) {
	service, err := l.readServiceOrError()
	if err != nil {
		return rank.Check{}, false
	}
	return service.Previous(keywordID)
}

// RecentPairs 一次返回该站每个关键词的最近两次检查。
func (l *LiveRankings) RecentPairs(siteKey string) map[string][2]rank.Check {
	service, err := l.readServiceOrError()
	if err != nil {
		return nil
	}
	return service.RecentPairs(siteKey)
}

// History 只返回相应完整站点键下该关键词的所有已存检查，不启动付费检查。
func (l *LiveRankings) History(siteKey, keywordID string) ([]rank.Check, error) {
	service, err := l.readServiceOrError()
	if err != nil {
		return nil, err
	}
	return service.History(siteKey, keywordID)
}

// CheckSite 检查站点全部关键词。
func (l *LiveRankings) CheckSite(ctx context.Context, siteKey string) ([]rank.Check, string, error) {
	service, err := l.serviceOrError()
	if err != nil {
		return nil, "", err
	}
	return service.CheckSite(ctx, siteKey)
}
