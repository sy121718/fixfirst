# 竞品技术分析：every-app/open-seo

> 调研时间：2026-11-29 · 仓库状态：`main` 分支，`package.json` 版本 `0.1.32`（`server.json` 中 MCP 目录版本 `0.1.27`，MCP server 自报 `0.0.12`，三处版本故意不同步）· MIT · 约 29k stars · 上游为 `tod-zhang/open-seo`，托管服务 openseo.so。
> 调研方式：本环境 `git clone` 与 codeload tarball 因网络超时失败，改用 GitHub Git Trees API 拉取完整文件树（2504 个 blob，`truncated: false`），再用 `raw.githubusercontent.com` / Contents API 下载约 260 个关键文件到 `/tmp/oseo/repo/`。全部结论基于该快照原文。
> 目标读者：go_seo（Go + SQLite + 内置 UI，GSC 数据分析/SEO 报告）的架构与产品规划者。本文只做分析，不修改项目代码。

## 1. 一句话结论

OpenSEO 不是一个"数据库里存 GSC 指标然后出报表"的工具，而是一个**以 AI Agent 为第一用户、以 MCP 为数据平面、以 Skills 为工作流编排层**的 SEO 数据服务；Web UI 只是同一套能力的"第二个前端"。它把付费数据（DataForSEO）包装成按次计费的 MCP 工具，把免费数据（GSC/GA4）包装成免费 MCP 工具，并用"项目记忆"把 Agent、UI、SAM 内置机器人的知识统一到一张表族里。

对 go_seo 的核心启示不是"抄功能"，而是三条架构原则：**(1) 工具层是唯一能力入口；(2) 共享上下文比报告本身更重要；(3) 成本必须前置到工具调用边界而不是事后统计**。不适合照搬的是它的无状态 Serverless 运行时、多租户 SaaS 计费与 87 个工具的爆炸式 API 面。

## 2. 产品定位与功能矩阵

README 的定位语："Open source alternative to Semrush and Ahrefs"、"All-in-one SEO tool for you and your AI agent"。商业模型是 BYOK（自带 DataForSEO key，自托管零加价）+ 托管版 $10/月并对每次 DataForSEO 请求加价 28%。

六条主工作流（README "Main SEO Workflows"）：

| 工作流 | 数据主要来源 | 关键 MCP 工具（节选） | 是否计费 |
|---|---|---|---|
| Keyword research | DataForSEO Labs / Google Ads endpoints（按国家路由）、GSC | `research_keywords`、`get_keyword_metrics`、`get_suggested_keywords`、`get_ranked_keywords` | Labs 计费；GSC 免费 |
| Rank tracking | DataForSEO SERP API | `create_rank_tracker`、`run_rank_tracker`、`get_rank_history`、`estimate_rank_tracker_cost` | 计费 |
| Competitor Insights | DataForSEO Labs / SERP | `get_domain_overview`、`get_domain_keyword_suggestions`、`get_backlinks_profile`、`find_serp_competitors` | 计费 |
| Backlinks | DataForSEO Backlinks | `get_backlinks_overview`、`get_backlinks_profile` | 计费 |
| Site Audits | 自研爬虫 + Cloudflare Browser Run / Context.dev + Lighthouse | `run_site_audit`、`get_audit_issues`、`get_audit_pages`、`get_audit_lighthouse` | 爬取免费；JS 渲染另计 |
| AI Visibility | DataForSEO（发提示词给 ChatGPT/Gemini/Claude/Perplexity/Google AI）| `generate_ai_visibility_prompts`、`run_ai_visibility_check`、`get_ai_visibility_answer`、`get_ai_visibility_sources`、`get_ai_visibility_trend` | 提示词调用计费，答案采集免费 |

额外工作流：Local SEO（`localRank*`，7 张表，网格化本地排名）、GA4 分析（10 个工具）、IndexNow 提交、报告与模板、项目记忆、SAM 内置聊天机器人、AI/agent 连接引导页。

一个关键的定位细节：`docs/maintainers/specs/0001-project-scoping-for-server-functions.md` 确立了"项目作用域"为一等公民——所有服务端函数必须显式接收并校验 `projectId`，UI、MCP、SAM 共用同一授权路径。这与 go_seo 的"站点隔离"是同构问题。

## 3. 完整技术栈

依据 `package.json`、`wrangler.jsonc`、`wrangler.audit.jsonc`、`compose.yaml`：

| 层 | 选型 | 备注 |
|---|---|---|
| 运行环境 | Cloudflare Workers（`compatibility_date=2025-09-02`，flags `nodejs_compat`、`global_fetch_strictly_public`）| 本地/Docker 用 celld（Workers 兼容运行时）+ RustFS + Nginx |
| Web 框架 | TanStack React Start / Router v1.170 + React 19 + Vite 8 | 文件路由在 `src/routes/`，服务端函数在 `src/serverFunctions/`（约 40 个文件） |
| UI | Tailwind CSS 4、shadcn/base-ui、lucide-react、Recharts 3、Leaflet + react-leaflet（Local SEO 地图）、react-markdown | 组件目录 `src/client/features/` |
| 数据库 | 双方言：Cloudflare D1/SQLite 为默认，PostgreSQL（经 Hyperdrive，无直连回退）为可选扩展路径；Drizzle ORM 0.45 + drizzle-kit 0.31 | `src/db/*.schema.ts` 与 `src/db/pg/*.schema.ts` 镜像，有 schema-parity 测试；迁移目录 `drizzle/sqlite`（53 个 SQL）与 `drizzle/pg`（53 个 SQL，编号至 0052） |
| 对象存储 | Cloudflare R2（bucket `open-seo`） | 报告 HTML、导出、审计快照 |
| KV | `KV` 与 `OAUTH_KV` 两个 namespace | OAuth 注册/授权/令牌、邀请发送限流、数据刷新锁 |
| 后台任务 | Cloudflare Workflows 4 个：`site-audit-workflow`（在辅助 worker）、`rank-check-workflow`、`ai-visibility-workflow`、`local-rank-workflow` | cron：`*/5 * * * *`（排名+AI 检查+陈旧审计对账）、`17 3 * * *`（OAuth KV GC、账户删除、Google 数据清理） |
| Durable Objects | `SamChatAgent`（Agents SDK `AIChatAgent`，每会话一个实例，消息存 DO 自带 SQLite）、`AuditScratchpad`（审计爬行 frontier/链接边/页面镜像，finalize 时销毁，7 天 alarm 自清理） | 后者在辅助 worker `open-seo-audit`，经 cross-script service binding `AUDIT_ENGINE` 调用 |
| 认证 | Better Auth 1.6.22 + `@better-auth/api-key` + `@cloudflare/workers-oauth-provider`；`AUTH_MODE` 有 hosted / password / cloudflare_access / local_noauth / everyapp 五种 | Turnstile 人机校验、一次性邀请、邮箱密码 + API key + OAuth |
| MCP | `@modelcontextprotocol/server` 2.3.1 / SDK 1.32.1 / client 2.3.1；Streamable HTTP + CIMD/DCR + MCP Apps（`ext-apps` 2.0.3） | 无状态：`maxSubscriptions: 0`、`listChanged: false` |
| AI | Vercel AI SDK 6 + `@openrouter/ai-sdk-provider`（SAM 内置 agent，`agents` 0.28.1） | 用户自带 `OPENROUTER_API_KEY`，可换 vLLM/LiteLLM/Ollama 兼容端点 |
| 计费 | Autumn 1.3.26（托管）+ Stripe | 1000 credits = $1，`base-plan` 月度额度 + `credit-top-up` |
| 可观测 | Cloudflare Observability traces（免费额度 200k events/天）+ PostHog（JS/node） + 自建 telemetry heartbeat | CSP 双重 Header（enforced + report-only） |
| 分析统计 | GA4、GSC、Bing、Clicky、Simple Analytics 等由用户 OAuth 接入 | GSC/GA4 各有独立 OAuth callback 路由 |
| 质量工具 | Vitest（313 个 `.test.ts`）、Playwright（5 个 spec）、oxlint、knip、prettier、tsc、schema-parity 测试 | `pnpm ci:check` 一条命令跑完整门禁 |

数字速查：仓库 2504 blob；`src/` 1477 文件；`web/` 425（官网文档）；`drizzle/` 261；`docs/` 113；`tests/` 54；MCP 工具 87 个；SEO Skills 28 个（其中插件分发 12 个）；UI 路由文件 77 个；迁移 SQL 各 53 个。

## 4. 数据模型（表 / 字段 / 关系）

所有表由 `src/db/*.schema.ts` 定义（SQLite 方言），`src/db/pg/*.schema.ts` 镜像。下面按域列出核心表与关键字段（省略 `createdAt`/`updatedAt` 等公共字段）。

### 4.1 身份与组织（Better Auth 生成 + 扩展）

- `user`：`id`、`name`、`email`、`emailVerified`、`image`、`analyticsOptedOut`、`termsAcceptedVersion`、`termsAcceptedAt`、`lastActiveOrganizationId`（load-bearing，故意不放进 `userAdditionalFields`，防止用户经 `/update-user` 改写）、`distanceUnit`。
- `session`、`account`、`verification`、`organization`、`member`、`invitation`、`apikey` 均为 Better Auth 标准表。`account` 复用存储 GSC OAuth grant，provider id `google-search-console`，token 加密。
- 扩展表：`userOnboardingAnswers`（`interestedFeatures`、`workFor`、`foundVia`、`mcpSetupIntent`、`gscNudgeDismissedAt`）、`userSignupCampaigns`（`entry: mcp|app`、`wasGuest`、`agent`、`utm_*`）、`guestAccounts`（`ipHash` 为带密钥哈希、`slot`、`claimToken` 唯一、`claimedByUserId`）、`accountDeletionRequests`（`deleteAfter`，14 天宽限）。
- `organizationActivationState`：组织级 `firstMcpAuthorizedAt`、`firstMcpToolCallAt`（一次性里程碑，永不回退）。
- `billingCustomerStatus`、`dataRefreshClaims`（`key`、`organizationId`、`token`、`nextAttemptAt`，刷新互斥）。
- `apikey` 绑定到创建时活跃的组织，组织成员资格丢失即失效。

### 4.2 项目与关键词

- `projects`：`id`、`organizationId` FK cascade、`name`、`brandName`、`domain`、`locationCode` 默认 `2840`、`languageCode` 默认 `en`、`archivedAt`（软删）、`aiResearchKeywords`、`indexnowKey`。部分唯一索引 `projects_one_default_per_organization_idx` 只约束 `(name='Default' AND domain IS NULL AND archived_at IS NULL)` 那一行，防止并发 get-or-create 竞态。
- `savedKeywords`：`projectId`、`keyword`、`locationCode`、`languageCode`，唯一索引 `(projectId, keyword, locationCode, languageCode)`。
- `savedKeywordTags` / `savedKeywordTagAssignments`：标签多对多，`normalizedName` 唯一、`color` 可为 null（按 tag id 稳定派生颜色）。
- `keywordMetrics`：`projectId`、`keyword`、`locationCode`、`languageCode`、`searchVolume`、`cpc`、`competition`、`keywordDifficulty`、`intent`、`monthlySearches`、`fetchedAt`；缓存"最新一次"指标，与 savedKeywords join 渲染。

### 4.3 排名追踪

- `rankTrackingConfigs`：`projectId`、`domain`、`locationCode`、`languageCode`、`devices: both|desktop|mobile`、`serpDepth`、`scheduleInterval: daily|weekly|monthly|manual`、`locationName`、`isActive`、`lastCheckedAt`、`nextCheckAt`、`lastSkipReason`。国家级与本地级分别有部分唯一索引（按 `location_name IS NULL / IS NOT NULL` 分流）。
- `rankTrackingKeywords`：`configId`、`keyword`、`matchCase`（默认 false，大小写敏感词如 "Nodex" 需开启）、`searchVolume`、`keywordDifficulty`、`cpc`、`metricsFetchedAt`、`pinnedAt`。
- `rankCheckRuns`：`status: pending|running|completed|failed`、`keywordsTotal`、`keywordsChecked`、`isSubsetRun`、`errorMessage`。**部分唯一索引 `rank_check_runs_one_active_per_config_idx` 在 `(config_id) WHERE status IN ('pending','running')` 上——用数据库约束实现"同一配置同时最多一个在跑"，第二次 INSERT 失败即"已在运行"信号**，这是 go_seo 可以直接搬的模式。
- `rankSnapshots`：`runId`、`trackingKeywordId`（故意无 FK，删除关键词后历史仍在）、`keyword`、`device`、`position`（null = Top20 未找到）、`url`、`serpFeatures`、`checkedAt`。

### 4.4 站点审计（4 张表）

- `audits`：`projectId`、`startedByUserId`、`startUrl`、`status`、`workflowInstanceId`、`config` JSON、`pagesCrawled`/`pagesTotal`、`lighthouseTotal`/`Completed`/`Failed`、`currentPhase`（默认 discovery）、`errorCode`、`errorDetail`、`failedPhase`。
- `auditPages`：`url`、`statusCode`、`redirectUrl`、`title`、`metaDescription`、`canonicalUrl`、`robotsMeta`、`og*`、`wordCount`、`imagesTotal`/`imagesMissingAlt`、`internalLinkCount`/`externalLinkCount`、`hasStructuredData`、`isIndexable`、`xRobotsTag`、`crawlDepth`、`inSitemap`、`contentHash`、`fetchClass`、`responseTimeMs`。
- `auditIssues`：`pageId` 可空 FK（站点级问题）、`pageUrl`、`issueType`、`severity: critical|warning|info`、`detailsJson`。
- `auditLighthouseResults`：`strategy: mobile|desktop`、四个分数（performance/accessibility/bestPractices/seo）、`lcpMs`、`cls`、`inpMs`、`ttfbMs`、`payloadSizeBytes`、`errorMessage`。

### 4.5 AI Visibility（6 张表，`ai-visibility.schema.ts`）

- `aiTrackers`：每项目一条，`enabled`、`chatgpt`/`gemini`/`claude`/`perplexity`/`googleAiOverview`/`googleAiMode` 六个布尔开关、`locationCode`、`languageCode`、`scheduleInterval`、`nextCheckAt`、`lastSkipReason`。
- `aiPrompts`：`topic`、`text`、`paused`、`archived`——**提示词文本永不修改，编辑=归档旧行+新增行**，保证答案永远对应采集时的确切文本。
- `aiRuns`：`trigger: baseline|scheduled|manual`、`status: queued|running|completed|partial|failed`，同样用部分唯一索引限制每 tracker 一个活跃 run。
- `aiObservations`：`runId`、`promptId`、`engine`（六值枚举）、`branded`、`status`、`answerMarkdown`、`error`。run 开始时即按 prompt×engine 建满 pending 行，行数即 run 规模。
- `aiSources`：`observationId`、`url`、`domain`、`title`、`position`（按引擎引用顺序）。
- `aiMatches`：`observationId`、`name`、`domain`、`own`、`mentioned`、`cited`、`firstMention`（正文字符偏移）。品牌名与域名在匹配时复制快照，后续改项目不会重写历史。

### 4.6 Local SEO（7 张表，`local-seo.schema.ts`）

`localRankTrackers`（`title`、`address`、`cid`、`placeId`、`latitude`、`longitude`、`gridSize`、`spacingKm`）、`localRankKeywords`、`localRankChecks`、`localRankScans`、`localRankPoints`（`row`、`col`、`latitude`、`longitude`、`status`、`rank`、`resultsCount`）、`localRankBusinesses`（`identity`、`rating`、`reviews`）、`localRankResults`（`pointId`、`businessId`、`rank`）。这是"网格坐标 × 关键词 × 竞品商家"的三维模型，go_seo 若要做本地排名可直接参考。

### 4.7 GSC / GA4 / 项目记忆 / 报告

- `gscConnections`：`projectId`、`organizationId`、`siteUrl`、`connectedByUserId`、`gscAccountId`、`connectedAccountEmail`；每项目一个 property，重选即替换，无缓存每次实时查 Google。
- `ga4Connections`：同上但多 `propertyId`、`propertyDisplayName`、`propertyTimeZone`、`propertyCurrencyCode`。
- 项目记忆（`project-context.schema.ts`，由 spec 0010 定义）：`projectContextSections`（PK `(projectId, key)`，`updatedBy: user|sam|mcp`）、`projectCompetitors`（`domain` 每项目唯一）、`projectKeyPages`（`role: hub|spoke|money|other`）、`projectResearchLog`（`entryDate`、`summary`、`createdBy`）。typed key 有 `business_overview`、`current_goal`、`positioning`、`writing_preferences`，其余用 `custom:<slug>`；上限：正文 4000 字符、custom 20 个、竞品/关键页各 100 行、日志保留 90 天。
- `reports`：`projectId`、`title`、`summary`、`html`、`skill`（产出该报告的 skill slug）、`templateId`、`createdBy`/`createdByUserId`、`sizeBytes`、`shareToken`、`sharedAt`。
- `reportTemplates`：`name`、`description`、`instructions`、`createdBy*`。
- `samSessions`：`projectId`、`userId`、`title`、`archivedAt`（聊天记录本身在 DO SQLite，不在 D1）。
- 辅助：`embeds`（`projectEmbeds`）、`stripeProjectsGrants`/`stripeProjectsResources`、`everyAppTransfers*`、`telemetryState`（`installId`、`lastHeartbeatAt`、`mcpToolCallCount`）、`crawlerCredentials`（Shopify RFC 9421 签名加密存储）。

**迁移纪律**：`drizzle/sqlite` 与 `drizzle/pg` 各 53 个 SQL 迁移，双 schema parity 由 `src/db/schema-parity.test.ts` 保证；`pnpm db:generate` 同时生成双方。wrangler 注释明确警告：D1/KV/R2 的 `id`/`database_id` 决定 miniflare 本地存储文件名，改动会让本地与自托管数据库全部变成孤儿——这类"基础设施常量不可随意改"的注释在配置里反复出现。

## 5. API 与 MCP 工具清单

### 5.1 HTTP 路由（`src/routes/`，77 个文件）

入口 `src/server.ts` 的 `fetch()` 用 `withPgClient()` + `withDataforseoSlots()` 包裹全部请求（每请求一个 PG client / DataForSEO 并发槽）。分流顺序：operator endpoint（`/api/standalone/*`）→ `/api/ai-visibility/download` → `/agents/*`（SAM WebSocket）→ Autumn webhook / Stripe projects → OAuth provider（hosted）→ 自托管 `/mcp` → TanStack 路由。

API 路由：`/api/auth/$`（Better Auth）、`/api/autumn/$`、`/api/csp-report`、`/api/ga4/oauth/callback`、`/api/gsc/oauth/callback`、`/api/health`、`/api/privacy-region`、`/api/sign-up-status`、`/api/local-seo/maps/$projectId/$z/$x/$y`（地图瓦片代理）、`/.well-known/http-message-signatures-directory`、`/.well-known/openai-apps-challenge`。分享/嵌入：`/e/$token/$widget`、`/e/$token/data.ts`、`/e/$token/index.tsx`、`/s/$token/*`（含 OG 图与 raw）、`/r/$reportId.ts`、`/report-map/$grant/*`。

### 5.2 MCP 工具（87 个，按域分组）

注册中心是 `src/server/mcp/server.ts` 的 `registerOpenSeoTools(register)`：一个数组式清单，同一函数同时供 MCP server 与 Every App gateway 的工具目录使用（新增工具必须同时进两处）。每工具是一个对象 `{ name, config: {title, description, inputSchema, outputSchema, annotations, _meta}, handler }`，Zod 输入/输出 schema 经 `memoizeJsonSchema` 按 isolate 缓存，`objectSchema` 让输出允许附加字段以兼容缓存客户端。输入元素上限 `maxToolInputElements: 20_000`（注释说明最大真实输入是 2000 个关键词）。

| 域 | 工具（`name` 字段原文） |
|---|---|
| 身份与项目（7） | `whoami`、`list_projects`、`create_project`、`research_project_website`、`save_project_website_setup`、`get_project_context`、`update_project_context` |
| 关键词（8） | `list_saved_keywords`、`remove_saved_keywords`、`get_suggested_keywords`、`research_keywords`、`save_keywords`、`get_keyword_metrics`、`get_ranked_keywords`、`get_domain_keyword_suggestions` |
| 竞对/域名/反链（4） | `get_domain_overview`、`get_backlinks_overview`、`get_backlinks_profile`、`find_serp_competitors` |
| SERP（3） | `get_serp_results`、`search_serp_locations`、`show_serp_results`（MCP Apps widget） |
| AI Visibility（15） | `get_ai_visibility_tracker`、`explore_prompt`、`generate_ai_visibility_prompts`、`research_ai_visibility_prompts`、`complete_ai_research_setup`、`update_ai_research_keywords`、`save_ai_visibility_tracker`、`estimate_ai_visibility_cost`、`set_ai_visibility_schedule`、`run_ai_visibility_check`、`get_ai_visibility_run`、`get_ai_visibility_results`、`get_ai_visibility_answer`、`get_ai_visibility_sources`、`get_ai_visibility_trend`、`export_ai_visibility_data`（实为 16 个） |
| 排名追踪（9） | `create_rank_tracker`、`get_rank_tracker`、`get_rank_history`、`add_rank_tracking_keywords`、`remove_rank_tracking_keywords`、`pin_rank_tracking_keywords`、`estimate_rank_tracker_cost`、`run_rank_tracker`、`search_serp_locations`（共用） |
| Local SEO（10） | `search_local_businesses`、`get_local_serp_results`、`get_google_business_questions`、`get_business_profile`、`get_business_reviews`、`get_business_updates`、`list_business_categories`、`get_local_rank_grid` 等 |
| GSC（4） | `list_search_console_sites`、`set_search_console_site`、`get_search_console_performance`、`inspect_urls`、`show_search_console_performance`（widget） |
| GA4（12） | `list_google_analytics_properties`、`set_google_analytics_property`、`get_google_analytics_organic_landing_pages`、`get_google_analytics_page_performance`、`get_google_analytics_key_events`、`get_search_opportunities`、`get_google_analytics_organic_overview`、`get_google_analytics_traffic_acquisition`、`get_google_analytics_measurement_health`、`get_google_analytics_ecommerce_performance`、`get_google_analytics_site_search`、`get_google_analytics_audience_breakdown` |
| 站点审计（6） | `run_site_audit`、`list_site_audits`、`delete_site_audit`、`get_audit_status`、`get_audit_issues`、`get_audit_pages`、`get_audit_lighthouse`（7 个） |
| 报告（8） | `save_report`、`list_reports`、`get_report`、`set_report_sharing`、`delete_report`、`list_report_templates`、`save_report_template`、`delete_report_template` |
| 其它 | `submit_indexnow_urls` |

工具注解统计：`readOnlyHint: true` 30 个、`readOnlyHint: false` 38 个、`destructiveHint: true` 11 个、`openWorldHint: true` 38 个（即访问外部付费/网络数据）。`src/server/mcp/output-schemas.ts` 与 `output-schema-contract.test.ts` 保证每个工具有可校验的输出 schema；`instrumentation.ts` 包裹输入拒绝与 handler，把工具名写进 telemetry。

工具描述本身是产品文案：`whoami` 的描述明确"Uses no credits"；`estimate_rank_tracker_cost` 的描述解释"估计值是单次检查的上界，多数只花一半""把用户批准的估计值作为 `maxCostCredits` 传给 `run_rank_tracker`"。`server.json` 的 `instructions` 写进 MCP 协议："研究工具消耗 credits，超过 2000 credits 的批量操作要先问用户；OpenSEO 不能购买 credits 或扣卡。

## 6. Agent Skills 机制

### 6.1 分发：插件 + 文件复制双通道

- 官方插件在 `plugins/openseo/`，同时提供 `.claude-plugin/plugin.json`、`.codex-plugin/plugin.json`、`.cursor-plugin/plugin.json`、`.mcp.json`，捆绑 12 个 skill 与 MCP 配置，经 marketplace 分发（`npx skills add every-app/open-seo`）。
- 仓库 `.agents/skills/` 有 28 个 `SKILL.md`，其中部分为内部维护用（`papercuts`、`evaluate-skill`、`observability-triage`、`review-*` 等），公开 SEO skill 12 个：`seo-coach`、`seo-project-setup`、`seo-audit`、`ai-visibility-audit`、`ai-prompt-research`、`keyword-research`、`keyword-clustering`、`competitive-landscape`、`competitor-analysis`、`link-prospecting`、`local-seo`、`seo-report`。
- `pnpm sync-plugin-skills` 把 `.agents/skills` 同步到插件目录，`ci:check` 必须确认同步后 git 无 diff——**防止内部 skill 误发布**。

### 6.2 Skill 的内容结构（以 `keyword-research/SKILL.md` 为例）

YAML frontmatter 仅 `name` + `description`；正文固定小节：Goal → Required inputs → Project context → OpenSEO MCP tools → Workflow（1–10 步）→ Output format（含报告标题、章节顺序、表格列）→ Guardrails。

三个值得抄的机制：

1. **统一 preamble**：每个 SEO skill 先调免费的 `get_project_context`，缺必需 section 就做"最小化内联补全"（问用户或从站点推断后确认），写回后再继续； Paid research 前查 `projectResearchLog` 的 30 天时效规则；结束时回写 durable 发现并 `appendResearchLog`。不同 skill 的必需 section 不同：keyword-research 要 `business_overview`+`current_goal`，competitive-landscape 要 `competitors`，keyword-clustering 要 `key pages`，seo-coach 读全部但不要求。
2. **明确的省钱指令**：skill 里写死"用 `minPosition: 5, maxPosition: 20, minImpressions: 50` 拉 GSC striking-distance 再 hydrate"、`research_keywords` 每次 1–5 个 seed、默认 150 结果、`get_keyword_metrics` 一次最多 700 个词——这些是产品策略写进 prompt，而不是靠模型自由发挥。
3. **Guardrails**：不许编造指标（缺失写 `unknown`）、未经用户确认不调 `save_keywords`、报告写作交给 `seo-report` skill（"若该 skill 不可用，停在写 HTML 之前"）。

`seo-report/SKILL.md` 36 KB，是最大的一个：定义统一报告骨架（Verdict → What to do → The moves → 数据 → How this report was made），要求写明"skill link line"与"数据来自哪个 MCP 工具、哪些未确立"，并要求报告不发问句、提问放在聊天里。

### 6.3 Skill 与服务端能力的关系

Skills 是**纯 Markdown 文件，由 Agent 本地加载，服务端不分发**。服务端只知道两件事：报告表里的 `skill` 列记录产出者 slug；UI `src/routes/_app/ai.tsx` 有一份手维护的 `SKILLS` 常量数组（12 项，含一句话描述），`get_project_context` 输出中若发现必填 section 为空，会在文本里提示 Agent 建议用户跑 `seo-project-setup`。文档明确列出"手维护清单"三处：`src/routes/_app/ai.tsx`、`src/server/mcp/server.ts`、`web/content/docs/skills/*`，改动 skill 必须同步——这是这套架构的主要维护成本。

## 7. 认证与多租户

依据 `docs/maintainers/specs/0011-multi-user-organizations.md`、`docs/maintainers/specs/0019-mcp-guest-accounts.md`、`src/server/mcp/transport.ts`、`src/server.ts`：

- 五种 `AUTH_MODE`：`hosted`（Better Auth + Autumn + OAuth provider）、`password`（自托管账号）、`cloudflare_access`（边缘 JWT 校验）、`local_noauth`（单管理员，仅内网）、`everyapp`（网关签名身份，OpenSEO 不自己暴露 MCP）。自托管 Cloudflare 与 Docker 都用 email+password：第一个访问者创建管理员，注册随即关闭；邀请链接加队友，无邮件发送，密码重置走 operator 命令。
- 角色只有 owner/admin/member 三种，且**所有受邀者都是 admin**（v1 有意决定），member 在代码中存在但不可邀请；`billing:manage` 仅 owner，`project:create/delete`、`integration:manage` 为 owner+admin。用户不能自建/删除组织。
- 每次请求重新查 member 行，**角色从不烘焙进 session 或 OAuth token**；MCP 凭证（OAuth grant / API key）绑定到创建时活跃的组织，成员资格消失即凭证死亡，绝不回落到用户的其他组织。SAM 每轮重新校验成员，因为 WebSocket 只在连接时鉴权。
- MCP transport：hosted 用 `@cloudflare/workers-oauth-provider` + `MCP_SCOPE` 校验、精确 Origin 白名单（含一个 SurfMind Chrome 扩展 origin 例外）；每请求检查 `scopes` 与 live membership，返回 401 + `WWW-Authenticate: Bearer error="invalid_token"` 让合规客户端重走 OAuth。自托管 `local_noauth`/`cloudflare_access` 走简化 transport。MCP Apps 支持时追加两个 widget 工具，并为不支持 Apps 的客户端提供去掉 `resultId` 的第二套 output schema。
- Guest 账号：用户在 AI 客户端点连接但浏览器无会话时，自动创建带保留域占位邮箱的 guest（含自己的组织与同等免费额度），通过 Turnstile、已知回调目标、非云厂商 IP、每 IP 最多 2 个（只存带密钥哈希）等条件约束；claim cookie 让随后在同一浏览器注册/登录时把 guest 的组织（含项目和余额）转给真实账号，guest 用户删除，agent 连接令牌无需重连即"变成"该账号。
- GSC OAuth 之所以移出 Better Auth：Better Auth 把每个 linked account 当登录身份，不允许一个 Google 账号挂到两个 OpenSEO 用户—— agency 场景被挡住。现在是独立 OAuth flow，state 一次性 nonce、PKCE、grant 存 `account` 表且 token 加密。

对 go_seo 的提醒：这些复杂度来自 SaaS 多租户与托管计费。桌面单机场景若没有"多用户共享工作区 + 按组织计费"，只需要保留"项目/站点作用域 + 凭证绑定站点 + 每次调用校验"这三条内核。

## 8. 缓存与成本策略

这是本项目最值得逐行学习的一节。

### 8.1 预付额度（hold/settle）而不是后统计

`docs/maintainers/specs/0002-hosted-dataforseo-metering-with-autumn.md`：早期版本"调用前查余额 > 0，调用后记实际花费"不是原子的——并发请求同时读到正余额，组织可以透支远超额度。现行方案：

1. 每次普通 DataForSEO 调用经 `createDataforseoClient`，**没有 price estimator 的 client entry 编译不过**；
2. 用 Autumn 的 balance lock 原子地预留估计上限（先 `usage_credits`，不够则 `topup_credits`），二者都不足则直接 `INSUFFICIENT_CREDITS`，DataForSEO 根本不被调用；
3. 调用后按 DataForSEO 实际返回金额确认扣费或释放；结算与请求绑定，客户端中途断开也跑（响应先返回，结算串行排队）；
4. 估计与结算共用 `creditsForProviderUsd`，不会漂移；未结算的 hold 自动过期归还；
5. 批量排名检查共享 hold（每 balance 最多一个），避免几十个并发 Autumn 请求，每个调用仍单独换算；
6. 1000 credits = $1；自托管不经过 Autumn，直连 DataForSEO 零加价；托管加价 28%。

被否方案（spec 里有理由）：余额检查+限流（仍 check-then-act）、Durable Object 串行化（引入有状态瓶颈）、自建预约账本（多表+清理器+重复余额）、固定额度 hold（没法兼顾贵调用与小额余额）。

### 8.2 数据源路由与"免费数据优先"

spec 0004：Labs 覆盖 94 国，Google Ads endpoints 覆盖 217 国。每国只有一个 provider，无用户选择：`getKeywordDataProvider(locationCode)` 决定。Labs 默认；`googleAdsOnly` 国家（如冰岛 2352）走 Google Ads endpoints，但**没有 KD/intent**（显式返回 null/unknown）；SERP 工具所有国家可用；域名类工具在 Google-Ads-only 国家直接返回校验错误。clickstream 数据开关默认关闭（成本翻倍且只细化 volume），作为 cache key 一部分。默认一次 150 行研究现在是 2 个 Labs 任务，`$0.042` 原始成本 → 54 credits（spec 记录了 2026-09 涨价后的修正）。

skills 层规定 GSC striking-distance 查询优先于广撒网付费研究；GSC/GA4 读取完全免费、不计量（spec 0003："Google 不收费，所以不应该像 DataForSEO 那样扣 credits"）。

### 8.3 防重复花钱

- `projectResearchLog` 30 天时效：同一研究近期做过就复用结果，明确告知用户，不重新购买；
- `keywordMetrics`、`backlinkSnapshots`、AI visibility 答案都是显式缓存表；审计 scratchpad finalize 时销毁（可丢弃数据不留成本）；
- GSC 每次实时查询、不缓存（数据免费且需新鲜）；
- `estimate_*_cost` 工具让 Agent 在执行前给出上界并要求用户确认；`run_rank_tracker` 接受 `maxCostCredits`；
- MCP server instructions 里写"超过 2000 credits 的批量先确认"，guest 连接还有额外说明。

### 8.4 并发与配额

`withDataforseoSlots()` 每请求限制 DataForSEO 并发；`dataRefreshClaims` 表做刷新互斥；`rank_check_runs` / `ai_runs` 的部分唯一索引做"同时只跑一个"；Cloudflare Free plan 每个 Workflow run 只有 50 次出站请求，所以免费档审计约 40 页就停，Paid 档提到 1,000,000；Docker 无浏览器，JS 渲染只能走 Context.dev 按页计费。

## 9. 部署拓扑

三条自托管路径 + 托管：

1. **EveryApp（推荐）**：`npm install -g everyapp && everyapp setup --domain apps.yourcompany.com && everyapp install https://github.com/every-app/open-seo`，跑在用户 Cloudflare $5/月套餐上（`AUTH_MODE=everyapp`，网关签名身份，应用自己不提供 MCP）。
2. **Cloudflare 独立部署**：`corepack enable && pnpm install && pnpm alchemy login ... && pnpm alchemy cloudflare bootstrap && cp deploy/.env.selfhost.example .env.selfhost && pnpm deploy:selfhost --yes`。Alchemy 按 stage 供给 D1/KV/R2/Workers，`wrangler.jsonc` 里的 id 只服务本地 miniflare。支持 `CUSTOM_DOMAIN`、`AUTH_MODE=cloudflare_access` + `ACCESS_ALLOWED_EMAILS` + Managed OAuth。销毁：`pnpm alchemy destroy ... --stage selfhost`。
3. **Docker（新镜像 `ghcr.io/every-app/open-seo-standalone`）**：`COMPOSE_FILE=deploy/standalone/compose.yaml`，至少 4 GiB 内存；四个服务：`web`（Nginx 仅监听 127.0.0.1:3001）、`runtime`（celld，限 2 GiB）、`storage`（RustFS）、`crawl-gateway`（只允许公网 80/443，明确不支持抓内网）、`init`（每次启动跑一次，生成密钥+迁移，完成即退出）。备份/恢复 `node scripts/celld/backup.mjs backup|restore`，恢复校验 checksum 且拒绝非空卷。旧单容器镜像经 `compose.migrate.yaml` 一次性迁移，明确**不迁移** Google 连接、会话、API key、MCP 连接与进行中的任务。
4. **本地开发**：`pnpm dev`（vite + wrangler miniflare），可选 `DATABASE_PROVIDER=postgres` + 一次性 Docker PG（`docs/LOCAL_POSTGRES.md`），Hyperdrive 是 PG 唯一连接方式。

安全共性：CSP（ENFORCED_CSP + hosted 的 report-only nonce 版）、`X-Content-Type-Options: nosniff`、`Referrer-Policy: strict-origin-when-cross-origin`、`Permissions-Policy: camera=(), microphone=(), geolocation=()`、https 才发 HSTS；MCP host/origin 双重校验防 DNS rebinding；凭证加密（`BETTER_AUTH_SECRET` 加密 Google token，`CRAWLER_ACCESS_SECRET` 加密 Shopify 签名）。

## 10. 可观测性

- Cloudflare Observability：`observability.enabled=true`、`traces.enabled=true`；注释提醒 span 按 observability event 计费（免费 200k/天），量大要调 `head_sampling_rate`。主 worker 与审计 worker 都开。
- PostHog（JS + node）用于产品事件；自建 heartbeat：`telemetry_state` 表存 `installId`、`installedAt`、`lastHeartbeatAt`、`mcpToolCallCount`；安装后前 2 小时每 5 分钟一次，之后最多每天一次；不采集 URL/关键词/prompt/邮箱/IP 位置；空闲不发；`OPENSEO_TELEMETRY_DISABLED=1` 或 `DO_NOT_TRACK=1` 可关；`/api/health` 不触发 telemetry。
- MCP 侧 `instrumentation.ts` 包裹输入拒绝与 handler 执行，输出 schema 校验测试 `output-schema-contract.test.ts` 保证客户端兼容性。
- 运维看 `wrangler tail`（审计 worker 要单独 tail `open-seo-selfhost-audit`）、`/api/health`（只在认证已配置且 DB 可答时成功）、`docker compose logs init runtime storage crawl-gateway web`。
- 审计 worker 被拆出来的原因写得很直白：多 MB Lighthouse payload 与在途 HTML 让主 worker 内存 OOM，因此用 cross-script binding 隔离。

## 11. 测试策略

- 单元测试：Vitest，仓库共 313 个 `.test.ts`（含 `src/server/mcp/tools/*.test.ts`、`src/db/schema-parity.test.ts`、`src/db/sqliteMigrations.test.ts`、`auth-mode`、`oauth-provider`、`output-schema-validation`、`mcp-tenant` 等）。命名与被测文件同目录同前缀。
- E2E：Playwright 5 个 spec——`app-navigation`、`domain-overview-filters`、`domain-overview-filters.perf`、`keyword-research-navigation`、`mcp-tenant-isolation`；三套 config（`playwright.config.ts`、`playwright.free-tools.config.ts`、`playwright.mcp-isolation.config.ts`）。
- MCP 隔离测试是一套独立框架：`tests/mcp-isolation/{auth,checks,matrix,mcp,schemas,tenants}.ts`，对多租户矩阵做验证。
- 契约测试：MCP `tools/list` 输出 schema 契约、输入拒绝、JSON-schema memo、meta-only response 等都有专门测试；`schema-parity.test.ts` 保证 SQLite/PG 双方言一致。
- 端到端夹具站：`tests/badseo/` 是一个独立 TanStack 应用，内置 head-tags/indexability/performance/redirects/structure 等 fixture 路由，专门给爬虫审计做真实站点靶场；`tests/badseo/scripts/run-audit.ts` 跑审计。
- 门禁：`pnpm ci:check` = prettier + knip + tsc(noEmit) + badseo tsc + report-widgets tsc + oxlint type-aware + skill 同步检查 + 工作区干净检查。`pnpm test:standalone:runtime` 跑 celld conformance shell。
- 针对 go_seo 的观察：它的测试重心在"双方言 schema 一致、MCP 工具输出契约、租户隔离矩阵、真实靶站"，而不是单纯业务单元测试数量——这对"多入口共用同一能力层"的架构很关键。

## 12. UI 路由与各页面展示内容

`src/routes/` 使用 TanStack 文件路由，`_app` 布局下按项目分组 `/p/$projectId/...`：

| 路由（文件） | 页面内容 |
|---|---|
| `_app/index.tsx` | 仪表盘：项目列表、上手 checklist（`organizationActivationState`/`projectActivationState` 驱动，MCP 连接卡片、GA4 引导卡）、激活状态 |
| `_app/projects.tsx`、`_app/route.tsx` | 项目切换/管理（含归档） |
| `p/$projectId/keywords.tsx` | 关键词研究：URL 参数 `q`、`loc`、`locName`、`kLimit=150`、`mode=auto|...`、`sort`、`order`、`cs`（clickstream）、`grp`（分组）；旧参数经 `normalizeLegacyKeywordSearch` 重定向 |
| `p/$projectId/domain.tsx` | 域名概览/竞对洞察；筛选器有独立 E2E 与 perf 测试 |
| `p/$projectId/backlinks.tsx`、`brand-lookup.tsx` | 反链概览与品牌查询 |
| `p/$projectId/rank-tracking/{index,$configId}.tsx` | 排名追踪配置与详情（位置历史、设备、SERP features） |
| `p/$projectId/audit/{index,issues/$resultId}.tsx` | 站点审计启动（含 Render JavaScript 开关）、进度、页面清单、问题详情、Lighthouse 分数 |
| `p/$projectId/ai-visibility/{index,prompts/$promptId,research}.tsx` | AI 可见性 tracker、提示词管理、单次回答/引用来源/趋势、导出 |
| `p/$projectId/prompt-explorer.tsx` | 提示词探索 |
| `p/$projectId/local-seo/{index,$trackerId}.tsx` | 本地商家资料、地图网格热力（Leaflet） |
| `p/$projectId/search-performance.tsx` | GSC 第一方数据（点击/展示/CTR/位置） |
| `p/$projectId/sam.tsx` | 内置 SEO Agent 聊天（Durable Object + WebSocket） |
| `p/$projectId/reports/{index,$reportId,templates}.tsx` | 报告列表/详情/模板，含分享 |
| `p/$projectId/saved.tsx`、`context.tsx` | 已保存关键词（含标签）、项目上下文（记忆编辑 UI） |
| `p/$projectId/settings/{index,context,integrations}.tsx` | 项目设置：通用、Context（记忆，带"Updated by SAM · 2d ago"来源标记）、GSC/GA4 集成 |
| `_app/ai.tsx` | Agent setup：安装插件/Skills 指引、12 个 skill 列表与说明、`npx skills add every-app/open-seo`、`whoami`/`list_projects` 验证步骤 |
| `_app/billing.tsx`、`subscribe.tsx`、`support.tsx`、`help/*` | 托管计费、API key 帮助页 |
| 认证/分享路由 | `_auth.sign-in/up`、`accept-invitation.$id`、`verify-email`、`connect.tsx`、`oauth-consent`、`e/$token/*`、`s/$token/*`、`r/$reportId` |

UI 的共同模式：路由文件本身很薄（只做 `validateSearch`、重定向规范化、URL 参数到组件的映射），真正页面在 `src/client/features/*/page/`。例如 `keywords.tsx` 仅 40 行，把搜索参数传给 `KeywordResearchPage`。

## 13. 对 go_seo 的借鉴清单（可复用模式）

按"投入产出比"排序，每条给出 go_seo 的落点：

1. **统一能力入口 / 一份注册清单服务多前端**（`src/server/mcp/server.ts:registerOpenSeoTools`）。go_seo 已有"UI/CLI/MCP 共用 Dispatcher"的决策，可直接照抄其中的工具对象结构 `{name, config{Zod in/out, annotations, _meta}, handler}` 和"一次注册、多网关复用"的函数形态；给每个工具写 `readOnlyHint`/`destructiveHint`/`openWorldHint`，并在 dispatcher 层据此做审批分类——正好对应 go_seo 的 `internal/policy` 动作分级。
2. **数据库约束实现"同时只能跑一个任务"**（`rank_check_runs` / `ai_runs` 的 `partial unique index ... WHERE status IN (...)`）。比应用层加锁简单可靠，SQLite 与 PostgreSQL 都支持；可直接落到 go_seo 的 `jobs`/`scheduled_jobs` 表。
3. **共享项目记忆取代各处私有上下文**（spec 0010）。go_seo 的 `internal/knowledge` 与"站点上下文"应建一张 `site_context_sections` + `site_competitors` + `site_key_pages` + `research_log`，所有写入带 `updated_by: user|agent|mcp` 来源，UI 可查看与纠正，且 research log 的 30 天时效直接用于"避免重复付费"。这是 OpenSEO 最有产品价值的设计。
4. **成本前置hold + 估计/结算同公式**（spec 0002）。go_seo 是桌面单机，不一定有 Autumn，但可以复用模式本身：`tool_calls` 表先写一条 `reserved_cost`，调用后 update 为 actual；余额不足在调用前拒绝；批量调用共享一条 reservation；任何工具没有 cost estimator 就不允许注册。这比"月底统计账单"强得多。
5. **免费数据优先的研究顺序**（skill 里写死 GSC striking-distance → 再 hydrate KD/intent → 再考虑付费广搜）。go_seo 已接真实 GSC/GA4，这正是差异化优势：把"先查第一方数据"写进每个研究类 Skill 的 Workflow 与 Guardrails，而不是靠用户自觉。
6. **Skill 的标准 preamble + 必需 section + 写回**（`keyword-research/SKILL.md`）。go_seo README 说 15 个 Skills 已绑定原生工具，应补上"先读站点上下文 → 缺什么最小化补 → 付费前查研究日志 → 结束写回"的统一骨架，以及"缺失指标写 unknown、不编造"的硬规则。
7. **报告产出与工具调用绑定**（`reports.skill` 列 + `seo-report` skill 的 "How this report was made"）。go_seo 有 28 报告，可在 `report_runs` 记录 skill slug、工具调用 ID 列表和"未确立项"，让报告可追溯到证据。
8. **双方言 schema parity 测试**（`schema-parity.test.ts` + `pnpm db:generate` 双跑）。如果 go_seo 最终坚持 PostgreSQL 唯一主库，不必照搬双方言；但若保留 SQLite 桌面模式，必须有等价的 parity 门禁。
9. **UI 路由薄层化**（`keywords.tsx` 40 行）：路由只管参数归一化与重定向，业务逻辑在 feature 组件；老参数有 `normalizeLegacy*` 兼容重定向。适合 go_seo 从 CLI 参数迁移到 UI 时保持契约稳定。
10. **运维即文档**（`docs/SELF_HOSTING_*`、`runbooks/`、wrangler 里解释"为什么这个 id 不能改"的注释）。go_seo 的 `docs/operations.md` 可以沿用"命令 + 失败含义 + 明确不迁移项"的写法。
11. **审计与高内存任务隔离 worker**（`open-seo-audit` aux worker）。对应 go_seo 可把 Lighthouse/长爬取放进独立进程或 `cmd/service`，避免拖垮 UI。
12. **API key 绑定组织、角色不进 token、每请求重查成员**（0011 + transport.ts）。即使单机版不需要多组织，"凭证绑定站点 + 每次调用校验站点归属"也应保留。

## 14. 不适合 go_seo 的部分（附理由）

1. **Cloudflare Workers / D1 / DO / Workflows 整套运行时**。go_seo 已定桌面基座 + PostgreSQL 唯一主库 + 禁止静默降级 SQLite；Workers 的 CPU/内存/subrequest 限制（Free 档审计 40 页封顶）正是 go_seo 要避开的。celld + RustFS 的 Docker 栈也只是为了在自托管上模拟 Workers，对桌面应用是多余层。
2. **87 个工具的 API 面**。OpenSEO 的工具爆炸是 SaaS 产品宽度驱动；go_seo 当前 15 个 MCP 工具与 59 CLI 命令已覆盖既定基线。把 87 个工具全搬进来会稀释每个工具描述的 token 预算（OpenSEO 自己都在做 schema memo、meta 裁剪来缓解）。应借鉴"工具结构"，不借鉴"工具数量"。
3. **代客计费与 guest 账号**。$10/月 + 28% 加价、Autumn hold/settle、guest→claim 的精细账号魔术，只有在"多租户 SaaS + 代付第三方 API"下才成立。go_seo 是本地/自带凭据形态，照搬会引入一整套计费状态机与滥用防控（Turnstile、每 IP 配额、邀请限流）却无收益；只保留第 8 节第 5 条的成本可见性即可。
4. **多组织角色体系**。go_seo 的场景是一人一机多站点；owner/admin/member、邀请、7 天过期、20 个 pending 上限等复杂度应整体舍弃，只留"站点隔离"。
5. **npm/pnpm 前端工具链与双 schema 镜像**。Vite 8 + React 19 + Tailwind 4 与 MyGo WebView 的技术栈不同；`src/db` ↔ `src/db/pg` 双份 schema 需要 parity 测试与双迁移维护，而 go_seo 已明确 PG 唯一，无需这份成本。
6. **GSC 实时查询不缓存**。每查询直接打 Google（16 个月、约 3 天延迟钳制、≤1000 行分页）在 SaaS 里合理；桌面版应缓存原始行到 `gsc_rows` 并标注抓取时间，支持离线分析——这也是 go_seo 任务书里已有 evidence 表族的方向。
7. **把 Skills 完全当文件复制、服务端只存 slug**。这对 OpenSEO 是可控取舍（插件市场 + 手维护三处清单），但 go_seo 已有 `skill_packages`/`skill_versions`/`skill_bindings`/`run_skill_snapshots` 的设计，比文件复制更强的版本快照与可追溯性应保留；不要退回"只记一个 slug"。
8. **把报告当 HTML blob**。OpenSEO 的 `reports.html` 是整段存储（带 `sizeBytes`、`shareToken`）；go_seo 有 28 报告与主报告 sections 契约，应保持结构化 section + 证据引用，不要退化为不可解析的 HTML。
9. **把 Agent 聊天记录放 Durable Object SQLite 而主库只存 session 索引**。这是 Workers 架构的妥协；go_seo 应把会话与工具调用事件都放 PG，便于统一审计与恢复。

## 15. 关键数字与文件索引（便于复核）

| 项 | 数字/路径 |
|---|---|
| 版本 | `package.json` 0.1.32；`server.json` 0.1.27；MCP server 0.0.12 |
| 文件规模 | 2504 blob；`src/` 1477、`web/` 425、`drizzle/` 261、`docs/` 113、`tests/` 54 |
| 工具/Skill | 87 MCP 工具（`src/server/mcp/server.ts`）；12 公开 SEO skills（`plugins/openseo/skills/`）；28 个 `SKILL.md`（`.agents/skills/`） |
| 迁移 | `drizzle/sqlite` 与 `drizzle/pg` 各 53 个 SQL（至 0052） |
| 测试 | 313 `.test.ts`；5 Playwright spec；3 Playwright config；313 中含 11 个 MCP 工具契约类测试文件 |
| cron | `*/5 * * * *`、`17 3 * * *` |
| 配额 | 免费 Cloudflare Workflow 50 次出站/ run（审计约 40 页）；Paid 1,000,000；Docker 审计上限 10,000 页（JS 渲染 1,000） |
| 成本 | 1000 credits = $1；托管加价 28%；默认 150 行关键词研究 = 2 任务 = $0.042 → 54 credits；`maxToolInputElements: 20_000` |
| 核心文件 | `src/server.ts`、`src/server/mcp/{server,transport,context,schemas,output-schemas,instrumentation}.ts`、`src/server/mcp/tools/*.ts`、`src/db/*.schema.ts`、`docs/maintainers/specs/{0001,0002,0003,0004,0010,0011}.md`、`docs/SELF_HOSTING_{DOCKER,CLOUDFLARE,CLOUDFLARE_OPERATIONS}.md`、`wrangler.jsonc`、`wrangler.audit.jsonc`、`compose.yaml`、`package.json` |

**结论**：OpenSEO 是"Agent-first 的 SEO 数据服务"，go_seo 是"证据优先的桌面 SEO 工作台"。前者值得Copy的是能力注册、共享上下文、成本前置与任务并发约束；不应该Copy的是 Serverless 运行时、多租户计费与工具数量。若只挑三件事落地，建议顺序为：站点记忆表族 → Dispatcher 工具元数据（含成本注解）→ hold/settle 式成本记录。
