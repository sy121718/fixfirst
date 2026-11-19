# 验证状态与门禁

状态阶梯：`planned → implemented → contract_pass → live_pass`；`dependency_missing`、`live_pending`、`failed` 独立记录，不折算为通过。逐能力记录见 [verification.json](reference/verification.json)。

## 当前汇总（2026-11-19）

- implemented：114
- planned：111
- contract_pass：0
- live_pass：0

没有 `live_pass`：真实账号、付费接口、Webhook/邮件与 GUI 实机均未验收，统一标 `live_pending`；不把替身或构建成功写成实机通过。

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

说明：28 报告当前使用合成契约夹具与 `TestReportParity` 比较器（排序、浮点容差、时间归一化）；上游逐字节 golden 夹具尚未取得，因此未标 `contract_pass`。

## 剩余 planned

1. **CLI 管理面**：auth/analytics/providers/sites/init/start/setup/doctor/status/privacy/telemetry/cache/logs/reset/feedback/mcp serve|install/skill/data/gsc-query/export/lint/research/submit/crawl-queue/updates 等入口尚未接通真实服务；报告型命令已路由，但部分 flag 兼容仍需补齐。
2. **19 Skills 原生重写**：`native-rewrite-manifest.json` 已登记 19 包/22 脚本，全部为 `planned`；旧脚本业务逻辑尚未全部替换为 Go 原生实现与旅程验收。
3. **真实依赖验收**：GSC/GA4/Bing/Clicky/Simple Analytics、DataForSEO/Ahrefs、IndexNow/Index My Site、Webhook/邮件、GUI 实机均 `live_pending`。
4. **报告 golden**：需从上游固定提交取得离线行级夹具，才能从 implemented 推进到 contract_pass。

## 严格门禁

```bash
MYGO_SEO_REQUIRE_FULL_COVERAGE=1 go test ./tests/contract -run '^TestMatrixCoverage$'
```

存在任何 `planned` 或声明通过但缺测试/证据时失败；正式发行必须通过该模式。当前严格模式会列出 111 项 planned，故尚不满足完整交付。
