package mcp

import (
	"context"
	"encoding/json"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/providers"
)

// GSC 属性列表项与 google.SiteEntry 同形；mcp 只依赖读取函数，不绑定具体提供方。
type GSCSite struct {
	SiteURL         string `json:"siteUrl"`
	PermissionLevel string `json:"permissionLevel"`
}

// DatasetFetch 是一次提供方数据集读取；复用 providers 的 Dataset/Provider 契约。
type DatasetFetch func(context.Context, contracts.Scope, json.RawMessage) (providers.Dataset, error)

// SiteLister 读取当前登录可用的 Search Console 属性，保持上游返回顺序。
type SiteLister func(context.Context) ([]GSCSite, error)

// Connector 返回本机保存的提供方连接引用。
type Connector func() (map[string]localcfg.Connection, error)

// ToolDeps 是 MCP 扩展工具的生产依赖；nil 项保持 dependency_missing，不伪造数据。
type ToolDeps struct {
	// Sites 供 seo_sites 读取 GSC 属性；无凭据时为 nil。
	Sites SiteLister
	// Connections 供三个提供方工具读取本机连接状态；无本地配置为 nil。
	Connections Connector
	// Datasets 供 seo_run_provider 调用已连接提供方的读取动作。
	Datasets map[string]DatasetFetch
}

// 提供方清单与动作；与 CLI providers list/describe 的口径一致。
type providerInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Actions     []string `json:"actions"`
}

// catalogProviders 返回可供 MCP 列出的提供方目录，按名称排序以便稳定输出。
func catalogProviders() []providerInfo {
	return []providerInfo{
		{Name: "ahrefs", Description: "外链、关键词与竞品数据", Actions: []string{"backlinks", "ranked_keywords", "competitors"}},
		{Name: "bing", Description: "Bing Webmaster 数据", Actions: []string{"traffic", "queries", "pages"}},
		{Name: "clicky", Description: "Clicky 统计", Actions: []string{"stats"}},
		{Name: "dataforseo", Description: "关键词、SERP、竞品、外链与 AI 回答数据", Actions: []string{"keyword_metrics", "serp", "competitors", "backlinks", "ai_answers"}},
		{Name: "google", Description: "Google Search Console / GA4", Actions: []string{"properties", "report"}},
		{Name: "indexmysite", Description: "Index My Site 付费提交", Actions: []string{"quote", "submit", "status", "approve"}},
		{Name: "simple-analytics", Description: "Simple Analytics 统计", Actions: []string{"stats"}},
	}
}

func catalogProvider(name string) (providerInfo, bool) {
	for _, info := range catalogProviders() {
		if info.Name == name {
			return info, true
		}
	}
	return providerInfo{}, false
}
