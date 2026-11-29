// Package mcp 提供入站 MCP 工具表面；所有调用经统一 Dispatcher。
package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"mygo-seo/internal/contracts"
)

// Tool 是 MCP 对外暴露的工具。
type Tool struct {
	Name          string               `json:"name"`
	Description   string               `json:"description"`
	RequiredScope contracts.ScopeLevel `json:"requiredScope"`
	Permissions   []string             `json:"permissions"`
	InputSchema   json.RawMessage      `json:"inputSchema"`
}

// extendedDescriptions 是阶段 3 新增工具的中文说明；冻结的 15 个工具描述不变。
var extendedDescriptions = map[string]string{
	"seo_portfolio_summary":        "汇总全盘点击/展示变化，按站点或标签过滤。",
	"seo_portfolio_rank_tracking":  "全盘排名追踪：分档、涨跌 Top 与换页告警。",
	"seo_portfolio_notes":          "全盘变更笔记与到期提醒，默认不消耗 GSC 配额。",
	"seo_portfolio_decay_overview": "全盘页面衰退概览，扫描站点上限 50。",
	"seo_site_sparkline":           "单站每日点击/展示与上一周期对应日，默认 91 天。",
	"seo_query_changes":            "查询词按点击分类为 gained/lost/rising/falling/stable。",
	"seo_striking_distance":        "平均排名 3–20 的查询词，按展示排序。",
	"seo_cannibalization":          "多个页面竞争同一查询词的蚕食报告。",
	"seo_core_update_impact":       "Google 更新前后 14 天的页面涨跌。",
	"seo_query_detail":             "按精确查询词过滤的页面与每日数据。",
}

var toolDescriptions = map[string]string{
	"seo_sites":             "列出当前登录可用的 Search Console 属性（workspace 作用域）。",
	"seo_next":              "按站点给出下一步重点任务与解释。",
	"seo_report":            "运行主报告或指定 section，保留证据、限制与来源。",
	"seo_page":              "读取单个 URL 的实时事实、索引状态与查询证据。",
	"seo_compare":           "对比某一日期前后的搜索表现，输出变化片段。",
	"seo_index":             "读取索引与点击损失相关证据。",
	"seo_submit":            "提交 IndexNow 或 Index My Site；发送不等于已收录，写入需审批。",
	"seo_research":          "调用研究提供方读取关键词、SERP、竞品、外链与 AI 回答数据，计费需预算。",
	"seo_data":              "读取 GSC/GA4 原始行与维度数据。",
	"seo_lint":              "对本地内容文件做可复现的规则检查。",
	"seo_crawl":             "在本机抓取站点并返回技术证据。",
	"seo_internal_links":    "分析站内链接缺口并给出放置证据。",
	"seo_list_providers":    "列出已安装或已连接的提供方。",
	"seo_describe_provider": "读取某个提供方的动作 schema 与权限。",
	"seo_run_provider":      "运行已安装提供方的一个动作；付费动作需预算与审批。",
}

// Server 是 MCP 工具表面的只读目录与调用入口。
type Server struct {
	registry   *contracts.ManifestRegistry
	dispatcher contracts.Dispatcher
}

// New 创建 MCP 服务器门面；dispatcher 可为 nil，仅用于列出工具。
// registry 为 nil 时使用含扩展工具的目录。
func New(registry *contracts.ManifestRegistry, dispatcher contracts.Dispatcher) *Server {
	if registry == nil {
		registry = contracts.NewRegistryWithExtensions()
	}
	return &Server{registry: registry, dispatcher: dispatcher}
}

// ListTools 返回 15 个冻结工具与阶段 3 新增工具（只增不删）。
func (s *Server) ListTools() []Tool {
	specs := s.registry.Catalog()
	tools := make([]Tool, 0, len(specs))
	for _, spec := range specs {
		if spec.Surface != contracts.SurfaceMCP {
			continue
		}
		description := toolDescriptions[spec.Operation]
		if description == "" {
			description = extendedDescriptions[spec.Operation]
		}
		if description == "" {
			description = spec.Operation
		}
		tools = append(tools, Tool{
			Name:          spec.Operation,
			Description:   description,
			RequiredScope: spec.RequiredScope,
			Permissions:   spec.Permissions,
			InputSchema:   toolInputSchema(spec.Operation),
		})
	}
	return tools
}

// prepareToolCall 把 tools/call 的工具名与参数映射为统一请求；
// stdio 与非 UI 入口共用这一份映射，避免两条通路产生语义漂移。
func (s *Server) prepareToolCall(name string, arguments json.RawMessage) (contracts.Request, error) {
	level, ok := s.requiredScope(name)
	if !ok {
		return contracts.Request{}, fmt.Errorf("未知工具: %s", name)
	}
	args := map[string]json.RawMessage{}
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &args); err != nil {
			return contracts.Request{}, fmt.Errorf("arguments 必须是 JSON 对象: %w", err)
		}
	}
	scope, err := resolveScope(level, args)
	if err != nil {
		return contracts.Request{}, err
	}
	for _, key := range []string{"workspaceId", "siteId", "workspace_id", "site_id"} {
		// workspace 级工具的作用域里 SiteID 强制为 0；保留 siteId 供
		// 需要派生站点作用域的 handler 读取（如 portfolio 工具），不写死为 1。
		if level == contracts.ScopeWorkspace && (key == "siteId" || key == "site_id") {
			continue
		}
		delete(args, key)
	}
	params, _ := json.Marshal(args)
	return contracts.Request{Scope: scope, Operation: "mcp." + name, Params: params}, nil
}

// CallTool 在非 UI 层提供 tools/call 的能力入口：把工具名与 arguments 映射为
// 统一 contracts.Request 后经同一 Dispatcher 执行，不另开执行通路。
// TODO(阶段4): UI 工具页接线；当前 UI 以 mcp.New(registry, nil) 构造，
// 需注入真实 dispatcher 后调用本方法，不能为 UI 另造执行分支。
func (s *Server) CallTool(ctx context.Context, name string, arguments json.RawMessage) (contracts.Result, error) {
	request, err := s.prepareToolCall(name, arguments)
	if err != nil {
		return contracts.Result{}, err
	}
	return s.Call(ctx, request)
}

// Call 通过统一 Dispatcher 执行 MCP 工具。
func (s *Server) Call(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	if s.dispatcher == nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "MCP Dispatcher 尚未接入",
		}
	}
	return s.dispatcher.Execute(ctx, request)
}
