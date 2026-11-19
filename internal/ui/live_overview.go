package ui

import (
	"context"
	"fmt"
	"sync"

	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/oauth"
)

// LiveOverviewRunner 用本机 Google 授权读取首页的 GSC 与 GA4 数据。
// 服务只在首次使用时创建，以便缓存 GA4 属性与站点绑定。
type LiveOverviewRunner struct {
	mu      sync.Mutex
	service *dashboard.Service
}

// serviceOrError 延迟初始化数据服务。
func (r *LiveOverviewRunner) serviceOrError() (*dashboard.Service, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.service != nil {
		return r.service, nil
	}
	storeCfg, err := localcfg.Open()
	if err != nil {
		return nil, err
	}
	tokenStore, err := oauth.StoreFromLocal(storeCfg)
	if err != nil {
		return nil, fmt.Errorf("未完成 Google 授权：%w", err)
	}
	bindings := map[string]string{}
	_ = storeCfg.Load("ga4-bindings.json", &bindings)
	r.service = dashboard.NewService(dashboard.Options{TokenStore: tokenStore, Bindings: bindings})
	return r.service, nil
}

// Load 实现 dashboard.Runner。
func (r *LiveOverviewRunner) Load(ctx context.Context, site dashboard.Site, days int) (dashboard.Overview, error) {
	service, err := r.serviceOrError()
	if err != nil {
		return dashboard.Overview{}, err
	}
	return service.Load(ctx, site, days)
}

// BindGA4 把站点的 GA4 属性绑定到当前进程的数据服务。
func (r *LiveOverviewRunner) BindGA4(siteKey, property string) {
	service, err := r.serviceOrError()
	if err != nil {
		return
	}
	service.BindGA4(siteKey, property)
	if storeCfg, err := localcfg.Open(); err == nil {
		bindings := map[string]string{}
		_ = storeCfg.Load("ga4-bindings.json", &bindings)
		bindings[siteKey] = property
		_ = storeCfg.Save("ga4-bindings.json", bindings)
	}
}
