package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/indexing"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/research"
	"mygo-seo/internal/skills/native"
	"mygo-seo/internal/store"
)

// RegisterReportHandlers 把 15 个标准 MCP 工具接入统一 Dispatcher。
// deps/tools 可从报告服务推断；生产入口用 WithDeps 变体注入显式依赖。
func RegisterReportHandlers(dispatcher *app.Dispatcher, service *reports.Service) {
	RegisterReportHandlersWithDeps(dispatcher, service, reports.DataDeps{}, ToolDeps{})
}

// RegisterReportHandlersWithDeps 接入 15 个工具并注入生产依赖。
// 报告型工具复用同一报告服务；需要凭据的工具复用现有生产依赖，
// 依赖缺失时仍显式 dependency_missing，不伪造数据。
func RegisterReportHandlersWithDeps(dispatcher *app.Dispatcher, service *reports.Service, deps reports.DataDeps, tools ToolDeps) {
	if dispatcher == nil || service == nil {
		return
	}
	report := func(id string) app.Handler {
		return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
			return service.RunReport(ctx, request.Scope, id, request.Params)
		}
	}

	dispatcher.Register("mcp.seo_report", func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		return service.RunMain(ctx, request.Scope, request.Params)
	})
	dispatcher.Register("mcp.seo_next", report("search-performance-overview"))
	dispatcher.Register("mcp.seo_compare", report("segment-impact"))
	dispatcher.Register("mcp.seo_index", report("index-coverage"))
	dispatcher.Register("mcp.seo_crawl", report("site-crawl"))
	dispatcher.Register("mcp.seo_internal_links", report("internal-links"))

	// seo_sites 接已实现的 GSC ListSites；无凭据时显式降级。
	dispatcher.Register("mcp.seo_sites", sitesHandler(tools.Sites))
	// seo_page 复用单页事实报告（FetchPage 证据，含索引状态与请求证据）。
	dispatcher.Register("mcp.seo_page", report("audit-page"))
	// seo_data 复用报告层的 GSC/GA4 生产依赖，遵循 CLI data 的同一口径。
	dispatcher.Register("mcp.seo_data", dataHandler(deps))
	// seo_lint 复用 CLI lint 的同一本地规则算法。
	dispatcher.Register("mcp.seo_lint", lintHandler())
	// seo_submit 复用 indexing.Submitter 的六个提交动作，需 confirm 才写入。
	dispatcher.Register("mcp.seo_submit", submitHandler())
	// seo_research 复用 research.Service 的 13 个付费动作，需 confirm 才预留预算。
	dispatcher.Register("mcp.seo_research", researchHandler())
	// 三个提供方工具复用 localcfg 连接引用与现有 dataset provider 注册表。
	dispatcher.Register("mcp.seo_list_providers", listProvidersHandler(tools.Connections))
	dispatcher.Register("mcp.seo_describe_provider", describeProviderHandler())
	dispatcher.Register("mcp.seo_run_provider", runProviderHandler(tools))
}

// RegisterAllReportOperations 把 28 个报告注册为 report.<id>，供桌面/内部调用。
func RegisterAllReportOperations(dispatcher *app.Dispatcher, service *reports.Service) {
	if dispatcher == nil || service == nil {
		return
	}
	for _, spec := range reports.Catalog() {
		id := spec.ID
		dispatcher.Register("report."+id, func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
			return service.RunReport(ctx, request.Scope, id, request.Params)
		})
	}
}

// sitesHandler 把 seo_sites 接到 GSC ListSites，保持上游属性顺序。
func sitesHandler(list SiteLister) app.Handler {
	return func(ctx context.Context, _ contracts.Request) (contracts.Result, error) {
		if list == nil {
			return reports.MissingDependency("GSC 属性列表的生产适配器")
		}
		entries, err := list(ctx)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		if len(entries) == 0 {
			return reports.JSONResult(contracts.StatusEmpty, map[string]any{"sites": []GSCSite{}},
				[]string{"尚未登录 Google；sites 列表为空"})
		}
		return reports.JSONResult(contracts.StatusComplete, map[string]any{"sites": entries}, nil)
	}
}

// dataHandler 复用报告层 DataDeps 的 GSC/GA4 读取函数，与 CLI data/gsc-query 同口径。
func dataHandler(deps reports.DataDeps) app.Handler {
	return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		site, _ := params.String("site")
		property, _ := params.String("property")
		kind, _ := params.String("kind")
		if site == "" {
			site, _ = params.String("siteUrl")
		}
		if kind == "" {
			kind = "gsc"
		}
		if kind != "gsc" && kind != "ga4" {
			return invalidParams("kind 必须是 gsc 或 ga4")
		}
		dimensions, err := stringList(params, "dimensions")
		if err != nil {
			return invalidParams(err.Error())
		}
		days, err := params.Int("days", 28)
		if err != nil || days <= 0 {
			return invalidParams("days 必须是正整数")
		}
		limit, err := params.Int("limit", 0)
		if err != nil || limit < 0 {
			return invalidParams("limit 必须是非负整数")
		}
		startDate, _ := params.String("startDate")
		endDate, _ := params.String("endDate")
		searchType, _ := params.String("type")
		if searchType == "" {
			searchType = "web"
		}
		refresh, err := params.Bool("refresh", false)
		if err != nil {
			return invalidParams(err.Error())
		}

		if kind == "gsc" {
			if deps.GSC == nil {
				return reports.MissingDependency("GSC 原始数据的生产适配器")
			}
			if site == "" {
				return invalidParams("缺少 site 参数")
			}
			if len(dimensions) == 0 {
				dimensions = []string{"query", "page"}
			}
			data, err := deps.GSC(ctx, request.Scope, reports.GSCQuery{
				Site: site, Dimensions: dimensions, Days: days, SearchType: searchType,
				StartDate: startDate, EndDate: endDate, RowLimit: limit, Refresh: refresh,
			})
			if err != nil {
				return contracts.Result{Status: contracts.StatusFailed}, err
			}
			return reports.JSONResult(data.Status, data, data.Warnings)
		}
		if deps.GA4 == nil {
			return reports.MissingDependency("GA4 原始数据的生产适配器")
		}
		if property == "" {
			property = site
		}
		if property == "" {
			return invalidParams("缺少 property 参数")
		}
		if len(dimensions) == 0 {
			dimensions = []string{"landingPage"}
		}
		data, err := deps.GA4(ctx, request.Scope, reports.GA4Query{
			Property: property, Dimensions: dimensions, StartDate: startDate, EndDate: endDate,
			Limit: limit, Refresh: refresh,
		})
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		return reports.JSONResult(data.Status, data, data.Warnings)
	}
}

// lintHandler 复用 CLI lint 的 native.AnalyzeAIWriting 规则，支持 text 或 file。
func lintHandler() app.Handler {
	return func(_ context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		text, _ := params.String("text")
		if text == "" {
			path, _ := params.String("file")
			if path == "" {
				return invalidParams("需要 text 或 file 参数")
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return invalidParams("读取文件失败: " + err.Error())
			}
			text = string(data)
		}
		if strings.TrimSpace(text) == "" {
			return invalidParams("text 或 file 内容不能为空")
		}
		report := native.AnalyzeAIWriting(text)
		status := contracts.StatusComplete
		if len(report.Hits) > 0 {
			status = contracts.StatusPartial
		}
		return reports.JSONResult(status, report, report.Caveats)
	}
}

// submitHandler 把 seo_submit 接到 indexing.Submitter 的六个动作；
// confirm=false 时只返回审批要求，不写入。
func submitHandler() app.Handler {
	return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		action, _ := params.String("action")
		if action == "" {
			action = indexing.ActionIndexNow
		}
		valid := false
		for _, name := range indexing.Actions {
			if action == name {
				valid = true
				break
			}
		}
		if !valid {
			return invalidParams("未知的提交动作: " + action)
		}
		confirmed, err := params.Bool("confirm", false)
		if err != nil {
			return invalidParams(err.Error())
		}
		if !confirmed {
			return reports.JSONResult(contracts.StatusPartial, map[string]any{
				"action": action, "approvalRequired": true,
				"notice": "提交动作需要 confirm=true；发送不等于已收录",
			}, []string{"需要显式确认后才会写入"})
		}
		submitter := indexing.NewSubmitter(nil)
		if dsn := os.Getenv("MYGO_SEO_DSN"); dsn != "" {
			st, err := store.Open(ctx, dsn)
			if err != nil {
				return contracts.Result{Status: contracts.StatusFailed}, err
			}
			defer st.Close()
			submitter.Store = st
		}
		result, err := submitter.Submit(ctx, indexing.Request{
			Scope: request.Scope, Action: action, Params: request.Params,
		})
		if err != nil {
			return contracts.Result{Status: result.Status, Text: result.Text}, err
		}
		return contracts.Result{
			Data: result.Data, Text: result.Text, Status: result.Status,
			Evidence: result.Evidence, Warnings: result.Warnings,
		}, nil
	}
}

// researchHandler 把 seo_research 接到 research.Service；confirm=false 时不预留预算。
func researchHandler() app.Handler {
	return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		action, _ := params.String("action")
		if action == "" {
			action = research.ActionKeywordMetrics
		}
		if _, ok := research.Spec(action); !ok {
			return invalidParams("未知研究动作: " + action)
		}
		confirmed, err := params.Bool("confirm", false)
		if err != nil {
			return invalidParams(err.Error())
		}
		if !confirmed {
			return reports.JSONResult(contracts.StatusPartial, map[string]any{
				"action": action, "approvalRequired": true,
				"notice": "研究动作可能产生费用，需要 confirm=true",
			}, []string{"需要显式确认后才会预留预算"})
		}
		service, err := openResearchService()
		if err != nil {
			return reports.MissingDependency("研究服务: " + err.Error())
		}
		defer service.close()
		req := researchRequest(request.Scope, params, action)
		result, runErr := service.svc.Execute(ctx, req)
		if runErr != nil {
			return contracts.Result{Status: contracts.StatusFailed}, runErr
		}
		status := contracts.StatusComplete
		if result.Partial || result.Pending {
			status = contracts.StatusPartial
		}
		warnings := append([]string{}, result.Notes...)
		if result.Pending {
			warnings = append(warnings, "提供方任务已付费但未就绪；taskId="+result.TaskID+" 可免费续取")
		}
		return reports.JSONResult(status, result, warnings)
	}
}

// stringList 读取字符串数组参数，允许逗号分隔的便捷写法。
func stringList(params reports.Params, key string) ([]string, error) {
	return params.Strings(key)
}

func invalidParams(message string) (contracts.Result, error) {
	return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
		Code: contracts.CodeInvalidParams, Message: message,
	}
}

// listProvidersHandler 列出本机已安装/已连接的提供方与动作清单。
func listProvidersHandler(connector Connector) app.Handler {
	return func(_ context.Context, _ contracts.Request) (contracts.Result, error) {
		if connector == nil {
			return reports.MissingDependency("本机提供方连接状态")
		}
		connections, err := connector()
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		items := make([]map[string]any, 0, len(catalogProviders()))
		for _, info := range catalogProviders() {
			conn := connections["provider:"+info.Name]
			items = append(items, map[string]any{
				"name": info.Name, "description": info.Description,
				"actions": info.Actions, "installed": conn.Installed, "connected": conn.Connected,
				"credentialRef": conn.CredentialRef != "",
			})
		}
		return reports.JSONResult(contracts.StatusComplete, map[string]any{"providers": items}, nil)
	}
}

// describeProviderHandler 读取某一提供方的动作与连接状态口径。
func describeProviderHandler() app.Handler {
	return func(_ context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		name, _ := params.String("provider")
		if name == "" {
			name, _ = params.String("name")
		}
		info, ok := catalogProvider(name)
		if !ok {
			return invalidParams("未知提供方: " + name)
		}
		return reports.JSONResult(contracts.StatusComplete, info, nil)
	}
}

// runProviderHandler 调用已连接提供方的只读数据集动作，复用现有 DatasetFetch。
func runProviderHandler(tools ToolDeps) app.Handler {
	return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		name, _ := params.String("provider")
		if name == "" {
			name, _ = params.String("name")
		}
		if _, ok := catalogProvider(name); !ok {
			return invalidParams("未知提供方: " + name)
		}
		fetch, ok := tools.Datasets[name]
		if !ok || fetch == nil {
			return reports.MissingDependency(name + " 的生产数据集适配器")
		}
		if tools.Connections != nil {
			connections, err := tools.Connections()
			if err != nil {
				return contracts.Result{Status: contracts.StatusFailed}, err
			}
			if !connections["provider:"+name].Connected {
				return reports.MissingDependency(name + " 尚未连接")
			}
		}
		var obj map[string]json.RawMessage
		_ = json.Unmarshal(request.Params, &obj)
		if obj == nil {
			obj = map[string]json.RawMessage{}
		}
		// 把 MCP 通用字段映射到提供方输入：action → kind，site → property。
		if action, ok := params.String("action"); ok {
			encoded, _ := json.Marshal(action)
			obj["kind"] = encoded
		}
		if site, ok := params.String("site"); ok && site != "" {
			if _, exists := obj["property"]; !exists {
				encoded, _ := json.Marshal(site)
				obj["property"] = encoded
			}
		}
		input, _ := json.Marshal(obj)
		dataset, err := fetch(ctx, request.Scope, input)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		return reports.JSONResult(dataset.Status, dataset, dataset.Warnings)
	}
}

// localConnector 使用本机 localcfg 的连接文件；无法打开时显式返回错误。
func localConnector() Connector {
	return func() (map[string]localcfg.Connection, error) {
		store, err := localcfg.Open()
		if err != nil {
			return nil, fmt.Errorf("打开本机配置失败: %w", err)
		}
		return store.Connections()
	}
}
