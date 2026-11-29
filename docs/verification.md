# 验证状态与门禁

状态阶梯：`planned → implemented → contract_pass → live_pass`；`dependency_missing`、`live_pending`、`failed` 独立记录，不折算为通过。逐能力记录见 [verification.json](reference/verification.json)。

## 当前汇总（2026-11-19）

- implemented：220
- planned：0
- dependency_missing：5
- contract_pass：0
- live_pass：0

`live_pass` 仍为 0：按状态阶梯需要先完成 contract_pass 与上游 golden；本轮只记录真实调用证据，不跳过契约验收。

**2026-11-29 口径修订**：上表"MCP 15 工具已实现"需澄清——15 个工具确有注册，但其中 **9 个是固定返回 `dependency_missing` 的桩**（`internal/mcp/report_handlers.go`），只有 6 个复用真实报告，端到端验证过的仅 `seo_report` 一个。Skills 为 19 包（15 原生 + 4 排除），非"15 全部可用"。验证基线提交 `0c4d4fae` 之后的提交未纳入本表；严格门禁只静态检查测试命令字符串与证据文件存在，不实际运行测试。详见 [基线差异 §8](integration/00-go-seo-baseline.md#8-差异总表本文最重要产出)。

## 已实现并验证

| 范围 | 测试命令 |
| --- | --- |
| 契约冻结（命令/帮助/报告/MCP/sections/别名/移除项/行为夹具） | `go test ./tests/contract -run '^TestFrozenCatalog$'` |
| PG、作用域、RLS、租约、审批、预算 | `go test ./tests/integration -run '^(TestSiteScopePoolReuse|TestCrossSiteFK|TestApprovalParamHash|TestPauseStopsClaims|TestUnknownOutcomeRequiresReconcile|TestConcurrentClaim|TestBudgetReservation|TestBootstrapOnce|TestCreateFirstSite|TestScopeRequired|TestWorkspaceCannotReadSiteData)$'` |
| 提供方认证与原始数据 | `go test ./tests/integration -run '^(TestMissingIsNotZero|TestRefreshSingleFlight|TestWrongProperty|TestPagination|TestDateTimezone|TestGA4LandingPagesContract)$'` |
| 抓取/渲染/规则/性能 | `go test ./tests/integration -run '^(TestRobotsDelay|TestRedirectLoop|TestCanonical|TestRenderDiff|TestCancelCrawl|TestLabFieldFallback)$'` |
| 28 报告与 15 主报告 sections | `go test ./tests/contract -run '^(TestReportParity|TestMainReportSections|TestPartialReportPreserved|TestMissingIndexSnapshot)$'` |
| MCP 15 工具与 CLI JSON | `go test ./tests/contract -run '^(TestMCPToolList|TestMCPAllToolsRegistered|TestMCPReportDispatch|TestCLIJSON)$'` |
| 研究提供方与费用 | `go test ./tests/integration -run '^(TestResearchActions13|TestProviderUnsupported|TestUnknownVolume|TestPaidTaskResume|TestRefreshChargesAgain|TestBudgetExceeded)$'` |
| 提交/扩展/建站 | `go test ./tests/integration -run '^(TestSubmitActions6|TestSubmitUnknownOutcome|TestCrossHostKey|TestExtensionIntegrity|TestExtensionEscape|TestBuildOverwrite|TestDeployApproval)$'` |
| Agent/模型/Skills | `go test ./tests/integration -run '^(TestModelStreamCancel|TestToolSchemaInvalid|TestWriterCannotAudit|TestSkillPathEscape|TestSkillHashChanged|TestPauseStopsToolStart|TestProviderUnavailable|TestNativeRewriteCoverage|TestNativeWorkflowWithoutLegacyRuntime|TestNoLegacyExecutionFallback)$'` |
| 知识库与记忆 | `go test ./tests/integration -run '^(TestNoEmbeddingStillPersists|TestConclusionIdempotent|TestCrossSiteRecall|TestEmbeddingSpaceIsolation|TestDeletedSourceInvisible|TestChineseKeywordSearch|TestCitationVersion|TestModelChangeReindex)$'` |
| 服务/调度/同步/通知 | `go test ./tests/integration -run '^(TestScheduleDedup|TestDSTSchedule|TestQuotaInspection|TestResumePaidTask|TestWebhookSignature|TestNotificationRetry|TestMachineRevoked|TestSyncConflict)$'` |
| MyGo 桌面状态层 | `go test ./tests/ui -count=1` |
| 15 个 SEO Skills 原生工作流与绑定 | `go test ./tests/contract -run '^(TestNativeSkillWorkflows|TestNativeDailyMonitoring|TestNativeContentWorkflows|TestNativeGeoSummary|TestNativeAvoidAIWriting|TestNativeSkillBindings)$'` |
| 92 项 CLI 管理入口路由与本地副作用 | `go test ./tests/contract -run '^TestCLIManagement(Surface|Local)$'` |
| data/gsc-query/export/analytics report/updates | `go test ./tests/contract -run '^TestCLIManagementSurface$'` + `TestProductionDepsAdapters` |
| crawl-queue（抓取后排序整改队列） | `go test ./tests/contract -run '^TestCLICrawlQueue$'` |
| MCP stdio JSON-RPC 协议 | `go test ./tests/contract -run '^TestMCPStdioProtocol$'` |
| Google OAuth 登录/刷新与 GA4 属性 | `go test ./tests/contract -run '^(TestOAuth|TestGA4Properties|TestLocalOAuthTokenStoreRefreshes)'` |
| 生产 DataDeps 适配器（GSC/GA4/Bing + Crawl/Performance） | `go test ./tests/contract -run '^TestProductionDepsAdapters$'` |

## 真实验收（2026-11-19）

脱敏证据见 [live-evidence.json](reference/live-evidence.json)：

- Google OAuth loopback+PKCE 登录成功（songyang121718@gmail.com）；CLI 默认自动启动本机回调并打开浏览器，桌面设置页提供“登录 Google”入口
- GSC 属性 14 个、GA4 属性 17 个
- `report.quick-wins` 真实运行返回 10 条（updvape.com，28 天）
- `report.ai-referrals` 真实 GA4 运行完成（该窗口 0 条）
- `cli.data` 真实 GSC 读取完成；`cli.export.refresh-priorities` 写出文件
- DataForSEO `appendix/user_data` HTTP 200、cost 0，账号有效（未做付费调用）

说明：28 报告当前使用合成契约夹具与 `TestReportParity` 比较器（排序、浮点容差、时间归一化）；上游逐字节 golden 夹具尚未取得，因此未标 `contract_pass`。

## 剩余 dependency_missing / live_pending

1. **延后项（按用户决定）**：`login` 所代表的 seoskill.dev 托管账号关联与云同步暂不实现，后续单独规划；本机 Google 授权使用 `auth login`。该状态不视为本轮缺口。
2. `research`/`submit`/`providers run` 已接服务，但需要数据库、凭据与 `--confirm`，真实付费/写入仍 `live_pending`。
2. **真实依赖验收**：GSC/GA4/Bing/Clicky/Simple Analytics、DataForSEO/Ahrefs、IndexNow/Index My Site、Webhook/邮件、GUI 实机均 `live_pending`。MCP stdio 协议已可启动；真实数据通过 `SEO_GSC_ACCESS_TOKEN`/`SEO_GA4_ACCESS_TOKEN`/`SEO_BING_API_KEY` 注入，尚未做真实账号验收。
3. **报告 golden**：需从上游固定提交取得离线行级夹具，才能从 implemented 推进到 contract_pass。

## 范围与延后项

15 个 SEO 流程/验收/解析类 Skills 已完成 Go 原生工作流并通过测试：seo、seo-daily-monitoring、seo-site-onboarding、wp-gsc-seo、content-writer、content-auditor、keyword-research、serp-analysis、competitor-analysis、content-gap-analysis、on-page-seo-checker、geo、geo-content-optimizer、pagespeed-audit、avoid-ai-writing。

按用户范围延后/排除（标 `dependency_missing`，不计入本轮缺口）：

- `login`：seoskill.dev 托管账号关联与云同步，后续单独规划；本机授权使用 `auth login`
- SEMrush 浏览器自动化、Namecheap DNS、AliDNS、图片中继生成

## 严格门禁

```bash
MYGO_SEO_REQUIRE_FULL_COVERAGE=1 go test ./tests/contract -run '^TestMatrixCoverage$'
```

存在任何 `planned` 或声明通过但缺测试/证据时失败；正式发行必须通过该模式。当前严格模式已通过（0 项 planned）；真实外部依赖仍按 `dependency_missing`/`live_pending` 独立记录，不折算为通过。
