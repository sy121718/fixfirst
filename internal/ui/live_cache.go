package ui

import (
	"context"
	"fmt"
	"sync"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/datacache"
	"mygo-seo/internal/localdb"
)

// LocalDataCache 用本机 SQLite 保存站点与首页概览快照。
// 切换站点时优先读缓存，官方数据在后台按周期刷新。
type LocalDataCache struct {
	mu    sync.Mutex
	store *datacache.Store
	err   error

	// 读路径用独立只读池，避免与写连接争抢唯一写口；写路径仍走单写连接。
	readStore *datacache.Store
	readErr   error
}

// NewLocalDataCache 创建本地数据缓存。
func NewLocalDataCache() *LocalDataCache { return &LocalDataCache{} }

func (l *LocalDataCache) storeOrError() (*datacache.Store, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store != nil {
		return l.store, nil
	}
	if l.err != nil {
		return nil, l.err
	}
	db, err := localdb.OpenDefault()
	if err != nil {
		l.err = err
		return nil, err
	}
	l.store = datacache.New(db)
	return l.store, nil
}

// readStoreOrError 返回只读缓存句柄；只读池失效时不影响写路径的 store。
func (l *LocalDataCache) readStoreOrError() (*datacache.Store, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// 显式注入的 store 优先：读路径不得越过注入源去打开默认库，
	// 否则测试 fixture / preview / 自定义路径会读到另一个库。
	if l.store != nil {
		return l.store, nil
	}
	if l.readStore != nil {
		return l.readStore, nil
	}
	if l.readErr != nil {
		return nil, l.readErr
	}
	db, err := localdb.OpenReadOnlyDefault()
	if err != nil {
		l.readErr = err
		return nil, err
	}
	l.readStore = datacache.New(db)
	return l.readStore, nil
}

// LoadSites 读取最近一次成功获取的站点列表。
func (l *LocalDataCache) LoadSites() ([]Site, time.Time, bool, error) {
	store, err := l.readStoreOrError()
	if err != nil {
		return nil, time.Time{}, false, err
	}
	grant := currentOverviewGrant()
	if grant == "" {
		return nil, time.Time{}, false, nil
	}
	var sites []Site
	at, ok, err := store.GetInto(context.Background(), "sites-v2|"+grant, &sites)
	if err != nil || !ok || len(sites) == 0 || grant != currentOverviewGrant() {
		return nil, at, false, err
	}
	return sites, at, true, nil
}

// SaveSites 保存站点列表快照。
func (l *LocalDataCache) SaveSites(sites []Site) error {
	store, err := l.storeOrError()
	if err != nil {
		return err
	}
	grant := currentOverviewGrant()
	if grant == "" {
		return fmt.Errorf("没有可关联的本机授权，未写站点缓存")
	}
	for _, site := range sites {
		if site.GrantID != grant {
			return fmt.Errorf("站点清单不属于当前授权，未写入缓存")
		}
	}
	return store.PutJSON(context.Background(), "sites-v2|"+grant, sites, time.Now())
}

// LoadOverview 读取一个站点在指定周期内的首页快照。
func (l *LocalDataCache) LoadOverview(siteKey string, days int) (dashboard.Overview, time.Time, bool, error) {
	store, err := l.readStoreOrError()
	if err != nil {
		return dashboard.Overview{}, time.Time{}, false, err
	}
	grant := currentOverviewGrant()
	if grant == "" {
		return dashboard.Overview{}, time.Time{}, false, nil
	}
	var overview dashboard.Overview
	at, ok, err := store.GetInto(context.Background(), overviewCacheKey(grant, siteKey, days), &overview)
	if err != nil || !ok || overview.GrantID != grant || overview.Site.Key != siteKey || overview.Days != days || grant != currentOverviewGrant() {
		return dashboard.Overview{}, at, false, err
	}
	return overview, at, true, nil
}

// SaveOverview 保存首页快照。
func (l *LocalDataCache) SaveOverview(siteKey string, days int, overview dashboard.Overview) error {
	store, err := l.storeOrError()
	if err != nil {
		return err
	}
	grant := currentOverviewGrant()
	if grant == "" || overview.GrantID != grant || overview.Site.Key != siteKey || overview.Days != days {
		return fmt.Errorf("概览与当前授权、属性或周期不匹配，未写入缓存")
	}
	return store.PutJSON(context.Background(), overviewCacheKey(grant, siteKey, days), overview, time.Now())
}

// LoadContent 读取按授权、工作区与站点隔离的内容快照。
func (l *LocalDataCache) LoadContent(scope contracts.Scope) ([]ContentItem, time.Time, bool) {
	store, err := l.readStoreOrError()
	if err != nil {
		return nil, time.Time{}, false
	}
	grant := currentOverviewGrant()
	if grant == "" {
		return nil, time.Time{}, false
	}
	var items []ContentItem
	at, ok, err := store.GetInto(context.Background(), contentCacheKey(scope), &items)
	if err != nil || !ok || grant != currentOverviewGrant() {
		return nil, at, false
	}
	return items, at, true
}

// SaveContent 写入内容快照；授权缺失时拒绝写入不能证明归属的缓存。
func (l *LocalDataCache) SaveContent(scope contracts.Scope, items []ContentItem) {
	if currentOverviewGrant() == "" {
		return
	}
	store, err := l.storeOrError()
	if err != nil {
		return
	}
	_ = store.PutJSON(context.Background(), contentCacheKey(scope), items, time.Now())
}

// overviewCacheKey 不复用不能证明所属账号的旧缓存。
func overviewCacheKey(grant, siteKey string, days int) string {
	return fmt.Sprintf("overview-v2|%s|%s|%d", grant, siteKey, days)
}

// cacheAgeText 返回缓存年龄的可读说明。
func cacheAgeText(at time.Time) string {
	if at.IsZero() {
		return "尚未缓存"
	}
	age := time.Since(at)
	switch {
	case age < time.Minute:
		return "刚刚更新"
	case age < time.Hour:
		return fmt.Sprintf("%d 分钟前更新", int(age.Minutes()))
	default:
		return at.Local().Format("01-02 15:04") + " 更新"
	}
}
