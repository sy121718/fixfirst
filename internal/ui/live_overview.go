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
	grant   string
}

// serviceOrError 延迟初始化数据服务。
func (r *LiveOverviewRunner) serviceOrError() (*dashboard.Service, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	grant := currentOverviewGrant()
	if grant == "" {
		return nil, fmt.Errorf("未完成 Google 授权")
	}
	if r.service != nil && r.grant == grant {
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
	r.grant = grant
	r.service = dashboard.NewService(dashboard.Options{TokenStore: tokenStore, Bindings: bindings})
	return r.service, nil
}

// Load 实现 dashboard.Runner。
func (r *LiveOverviewRunner) Load(ctx context.Context, site dashboard.Site, days int) (dashboard.Overview, error) {
	grant := currentOverviewGrant()
	service, err := r.serviceOrError()
	if err != nil {
		return dashboard.Overview{}, err
	}
	overview, err := service.Load(ctx, site, days)
	if err == nil {
		if grant != currentOverviewGrant() {
			return dashboard.Overview{}, fmt.Errorf("采集期间 Google 授权已更换，请重新读取")
		}
		overview.GrantID = grant
	}
	if err == nil && overview.GA4.PropertyID != "" {
		r.mu.Lock()
		saveErr := saveGA4Binding(site.Key, overview.GA4.PropertyID, false)
		r.mu.Unlock()
		if saveErr != nil {
			overview.Warnings = append(overview.Warnings, "当前 GA4 关联未能写入本机配置。")
		}
	}
	return overview, err
}

// BindGA4 先保存用户选择，再通知已启动的数据服务；解绑不需要联网列出属性。
func (r *LiveOverviewRunner) BindGA4(siteKey, property string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if property == "" {
		property = dashboard.BindingNone
	}
	if err := saveGA4Binding(siteKey, property, true); err != nil {
		return err
	}
	if r.service != nil {
		r.service.BindGA4(siteKey, property)
	}
	return nil
}

// saveGA4Binding 由调用方串行化。迟到的自动匹配不能覆盖已经保存的人工决定。
func saveGA4Binding(siteKey, property string, manual bool) error {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return err
	}
	bindings := map[string]string{}
	if err := storeCfg.Load("ga4-bindings.json", &bindings); err != nil {
		return err
	}
	if bindings == nil {
		return fmt.Errorf("GA4 绑定配置不是对象")
	}
	if current := bindings[siteKey]; current == property || (!manual && current != "") {
		return nil
	}
	bindings[siteKey] = property
	return storeCfg.Save("ga4-bindings.json", bindings)
}

// ListGA4Properties 返回当前 Google 账号可绑定的 GA4 属性。
func (r *LiveOverviewRunner) ListGA4Properties(ctx context.Context) ([]dashboard.PropertyOption, error) {
	service, err := r.serviceOrError()
	if err != nil {
		return nil, err
	}
	return service.ListProperties(ctx)
}

// InspectURL 读取 GSC URL Inspection 的只读索引状态。
func (r *LiveOverviewRunner) InspectURL(ctx context.Context, site dashboard.Site, target string) (dashboard.URLInspection, error) {
	service, err := r.serviceOrError()
	if err != nil {
		return dashboard.URLInspection{}, err
	}
	return service.InspectURL(ctx, site, target)
}
