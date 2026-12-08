# crawlseo 技术分析

> 调研对象：[crawlseo/crawlseo](https://github.com/crawlseo/crawlseo)
> GitHub 元数据（2026-11-29 核实）：**728 stars**，TypeScript，最近 push 2026-11-22，MIT，作者 Brandson Digital。源码 `CHANGELOG.md` 显示当前版本 **0.3.6**（2026-11-02）。
> 调研方式：`curl -L https://codeload.github.com/crawlseo/crawlseo/tar.gz/refs/heads/main` 下载到 `/tmp/gsc-research/crawlseo`（396 文件，1.5 MB），逐文件阅读。本文路径均相对源码根目录。
> 定位：GSC 官方数据 + 自建爬虫 + Core Web Vitals + Bing Webmaster + 只读 MCP 的一体化自托管 SEO 监控，是本次调研中**规模最大、工程复杂度最高**的项目（101 个测试文件、19 张表、17 个迁移）。

---

## 1. 产品定位

README 原文：**"Open-source SEO monitoring for founders, not SEO specialists"**——面向创始人而非 SEO 专家的开源 SEO 监控；核心承诺 **"Your data stays yours"**：自托管、数据全部在自己的 PostgreSQL、无遥测、无官方 SaaS 中转。商业边界清晰：核心功能全免费，团队的 crawlseo.cloud（AI visibility 产品）只在侧边栏出现一张可关闭的推广卡（`CRAWLSEO_HIDE_CLOUD_PROMO`）。

与 gsc-hub 的哲学差异非常鲜明：

| 维度 | gsc-hub | crawlseo |
| --- | --- | --- |
| GSC 数据 | live 拉取、内存缓存、**不落盘** | 定时同步、**逐行落库** Postgres |
| 爬虫 | 无（只从 GSC/sitemap 取 URL） | 自建完整爬虫（16 类 issue、健康分） |
| 调度 | 内存缓存 + provider 队列 | 数据库任务队列 + 跨进程调度器 |
| 数据库 | SQLite | PostgreSQL（docker-compose 用 `postgres:16-alpine`） |
| 用户 | 单用户优先 | 多用户 + Auth.js + 注册开关 |
| 扩展 | MCP 只读 | MCP 只读 + `/api/v1` 只读 + webhook + SMTP 告警 |

go_seo 若在「SQLite 单文件 vs 落库历史」之间摇摆，这两个项目代表两种极端，值得对照取舍。

## 2. 功能矩阵

| 功能 | 数据源 | 关键路径 |
| --- | --- | --- |
| GSC 分析（query/page/clicks/impressions/position/CTR，28 天对比） | GSC Search Analytics API | `lib/google/gsc-client.ts`、`lib/workers/gsc-sync.ts` |
| 站点爬虫（默认 2000 页上限、16 类问题、健康分、修复建议） | 自建 HTTP 爬虫 | `lib/crawler/engine.ts`（1636 行） |
| Core Web Vitals（LCP/CLS/INP/TTFB，移动/桌面） | PageSpeed Insights | `lib/google/pagespeed-client.ts`、`lib/workers/vitals-sync.ts` |
| Bing Webmaster（日流量 + 周粒度 query/page + 抓取统计） | Bing API | `lib/bing/bing-client.ts` |
| 关键词研究 / 外链 / 域名概览（BYOK） | DataForSEO，Google Autocomplete 免费兜底 | `lib/dataforseo/client.ts`、`lib/google/autocomplete.ts` |
| 排名追踪（保存关键词 + RankSnapshot 快照） | 本地表 | `app/api/sites/[siteId]/rank-history/route.ts` |
| SEO 机会（striking distance / low CTR / content decay / cannibalization） | 纯本地计算 | `lib/seo-opportunities.ts` |
| 告警 6 类 + Webhook（HMAC 签名）+ SMTP 邮件 | 本地规则引擎 | `lib/alerts/evaluate.ts`、`lib/webhooks/deliver.ts`、`lib/email/` |
| CSV 导出（含 CSV 注入防护） | 本地 | `lib/seo-opportunities.ts:251-274` |
| 只读 REST API + MCP（14 工具） | 自身 `/api/v1`、`/mcp` | `lib/api-v1/`、`packages/mcp/` |

爬虫实现细节（`lib/crawler/engine.ts`）：RFC 9309 robots.txt 合规（按 host 独立检查、重定向目标也检查、遵守 `Crawl-delay`、429/5xx 超时跳过 host）；`noindex, follow` 语义正确——仍然跟随链接但把该页排除在评分与 issue 统计之外（`isAudited()`、`lib/crawler/noindex.ts`）；SSRF 防护用 Node `BlockList` 枚举约 14 个 IPv4 + 16 个 IPv6 保留网段，并用 `pinnedLookup` 做到 DNS 解析与连接使用同一结果，防 DNS rebinding；HTML 属性解析支持 HTML5 三种引号写法（311–350 行）。默认常量：批量 15 页、批间隔 100 ms、单请求超时 12 s、最大重定向 5 次、响应体上限 10 MB、总时长 30 分钟、进度每 5 秒落库。

注意文档陷阱：`README.md:114` 仍写 "There is no built-in schedule yet"，但后文和 `lib/jobs/scheduler.ts` 已实现完整调度；`TESTING.md:92` 仍写 Recharts，实际图表是手写 React + Tailwind。以代码为准。

## 3. 技术栈

- Next.js **16.2.2** App Router + React **19.2.4** + TypeScript 5。
- **Prisma 6.19.3 + PostgreSQL**（非 SQLite）。
- Auth.js/NextAuth **5.0.0-beta.30** + `@auth/prisma-adapter`，database session。
- shadcn/ui 4 + Tailwind 4 + `@base-ui/react` + CVA + lucide-react 1.7；**不用图表库**，全部手写。
- `@modelcontextprotocol/sdk` 1.29.0、zod 4.4.3、`undici` 7.30.1（爬虫 dispatcher）、nodemailer 10.0.16、robots-parser 3.0.1。
- 测试：Vitest 4.1.11 + **PGlite 0.5.8（内存 Postgres）** + Playwright 1.55.1。

## 4. 数据模型（`prisma/schema.prisma`，526 行，19 model + 6 enum）

**认证/密钥**：`User`（含 `googleTokens Json?` 加密 token）、`Account`、`Session`、`VerificationToken`；`ApiKey`（provider 为 dataforseo/google_pagespeed/bing，`encryptedLogin`/`encryptedPassword` 同时兼容「用户名+密码」和「单 key」两种 provider，`@@unique([userId, provider])`）；`AccessKey`（只存 SHA-256 `keyHash` + prefix + lastUsedAt，供 `/api/v1` 与 MCP 使用）。

**设置**：`UserSettings`（userId 为 PK；crawlScheduleDays / vitalsScheduleDays 可空表示用服务器默认值；webhookUrl/Secret 加密；mcpEnabled 默认 false）。

**站点与指标**：`Site`（domain、`gscProperty` 形如 `sc-domain:xxx`、bingSite）；`Keyword`（`@@unique([siteId, query, date])`，含 clicks/impressions/ctr/position/page/device/country）；`Page`（`@@unique([siteId, url, date])`）；`BingDaily`（`@@unique([siteId, date])`，所有计数 nullable——**Bing 没返回的字段是 null 而非 0**）；`BingSearchWeekly`（kind=query|page，weekEnding 为周五）；`SavedKeyword`、`RankSnapshot`。

**爬虫**：`Crawl`（status enum、healthScore、maxPages、lastProgressAt 心跳、error）；`AuditPage`（title/description/canonical/robotsMeta、h1s JSON、wordCount、contentScore 0–100、contentHash SHA-256、responseTimeMs、byteSize、indexable、noindexSource、xRobotsTag）；`AuditLink`（anchorText/isInternal/isNofollow/statusCode）；`CrawlIssue`（type 由 16 值 enum 约束、severity 三档、details JSON）。

**性能与告警**：`VitalsReport`（lcp/fid/cls/inp/perfScore/speedIndex/ttfb、device）；`Alert`（6 种 type：TRAFFIC_DROP/POSITION_CHANGE/NEW_404/VITALS_DEGRADED/CRAWL_ISSUES/NOINDEX_SITEWIDE；4 种 channel；`config Json` 存阈值；`lastFired` 每日去重）。

**任务队列**（最值得研究的部分）：`Job` 的 type 注册在 handlers；status enum；source = manual/mcp/schedule/chain/site-added；priority；payload/result Json；attempts/maxAttempts；runAt；**`activeKey = <type>:<siteId>` 且 @unique，用数据库唯一约束实现「同站点同类任务同时只有一个」**；`lockedBy`/`lockedAt`/`heartbeatAt` 实现租约；`errorCode` 如 REAUTH_REQUIRED / QUOTA_EXCEEDED / INTERRUPTED。另有 `WorkerHeartbeat`、`SchedulerState`。

迁移共 **17 个**（`20260406171002_init` → `20261026000000_alert_emails_and_noindex_alert`，2026-04 到 2026-10）：基础 → NextAuth → 审计表 → API key → Bing → 任务队列 → 调度器 → 用户设置 → access key/MCP → 告警增强。子表 FK 基本都 `ON DELETE CASCADE`。

## 5. GSC / 第三方 API 接入

**OAuth（用户级，非服务账号）**：`lib/auth.ts` 配置 Google provider，scope `openid email profile https://www.googleapis.com/auth/webmasters.readonly`，`access_type=offline` + `prompt=consent`，database session。`events.signIn` 调 `storeSignInTokens()` 把 token 用 **AES-256-GCM** 加密写入 `User.googleTokens`（前缀 `enc:v1:`），并**清空 Account 表里的明文 token**（`lib/google/token-store.ts:87-110`）。`getAccessToken()` 在剩余有效期 < 5 分钟时刷新（注意与 gsc-hub 的 60 秒不同）；响应含 `invalid_grant` 抛 `ReauthRequiredError`（不可重试）。`NEXTAUTH_SECRET` 一旦变更，旧密文解不开，README 明确警告需重新登录。

**GSC API**：`lib/google/gsc-client.ts` 用原生 fetch，base `https://www.googleapis.com/webmasters/v3`。`fetchSearchAnalytics` 默认维度 `["query","page","date","device","country"]`，**每页 rowLimit=25000 循环分页**（`startRow += 25000`，少于 25000 行结束），支持 `dimensionFilterGroups`；`fetchPageAnalytics` 用 `["page","date"]`，单次 25000 不分页。URL Inspection 走 `searchconsole.googleapis.com/v1/urlInspection/index:inspect`（`lib/google/url-inspection-client.ts`），实时调用、**结果不入库**，429 抛 `UrlInspectionError`。

**GSC 数据滞后与日期规范**：`lib/date-utils.ts` 定义 `GSC_LAG_DAYS = 3`，`getDateRange(28)` 取 `今天-30` 到 `今天-3`；`lib/google/gsc-date.ts` 把 `YYYY-MM-DD` 严格转 UTC 午夜并拒绝 `2026-02-30` 这类被 `Date` 静默滚动的非法日期——因为唯一键 `(siteId, query, date)`，两端时间不一致会产生重复行，还专门留了修复脚本 `scripts/fix-gsc-dates.ts`。

**第三方（全 BYOK、加密入库、用时解密）**：
- Bing：`https://ssl.bing.com/webmaster/api.svc/json/{GetUserSites|GetRankAndTrafficStats|GetQueryStats|GetPageStats|GetCrawlStats}`，key 走 query 参数，**20 秒超时**（API 不支持日期范围，每次返回全量历史），`parseBingDate` 转换 `/Date(ms)/`，周数据按周五聚合。
- DataForSEO：HTTP Basic，检查 `status_code === 20000`，端点 `related_keywords/live`、`domain_rank_overview/live`、`backlinks/summary/live`、`backlinks/backlinks/live`，limit 50。
- PageSpeed：`www.googleapis.com/pagespeedonline/v5/runPagespeed`，优先用户 key，回退服务端 `GOOGLE_PAGESPEED_KEY`；`isQuotaError()` 识别 429 / RESOURCE_EXHAUSTED → `QUOTA_EXCEEDED`。
- Google Autocomplete：`suggestqueries.google.com`，无 key 兜底。
- `outbound-hosts.json` 维护出站域名白名单，并有测试约束新增代码只能访问列出的主机。

**配额处理是该项目最成熟的点之一**：PageSpeed 一旦配额耗尽，`vitals-sync.ts:71-78` 立即 `break`，不再对剩下 4 个页面徒劳请求；handler 把 `QUOTA_EXCEEDED` 标为 permanent，**不重试**（「配额当天不会恢复」，`handlers.ts:144-149`）。错误被分成「等一会能好」（超时/网络错误→重试）和「等也没用」（授权过期/缺 key/配额耗尽→立即失败）两类。

## 6. 缓存、调度与任务队列

**没有传统缓存层**：无 Redis、无 TTL cache；原始数据落库，所有派生计算在本地查询/内存聚合（`lib/seo-metrics.ts`、`lib/seo-opportunities.ts`），API 统一 `Cache-Control: no-store`（`lib/api-v1/router.ts:60-62`）。

三层「限速/配额」机制：
1. **调度频率**（`lib/jobs/config.ts`）：GSC/Bing 同步默认每 24 h，爬虫/vitals 每 7 天；`SCHEDULER_ENABLED=false` 或间隔设 0 即关；用户可在设置里按 1/3/7/14/28 天覆盖（服务器关掉的类型用户不能打开）。
2. **调度防惊群**（`lib/jobs/scheduler.ts:57-60`）：用 `sha256(type:siteId)` 前 6 字节取模给每个站点固定首次偏移 `firstRunOffsetMs`，把任务均匀铺开到一个周期；`slackMs()` 最多 2 h 且不超过间隔 1/10；多进程通过 `SchedulerState` 的带条件 `updateMany` 抢「每 10 分钟一次」的调度权（217–224 行）。
3. **客户端限流**（`lib/rate-limit.ts`）：进程内固定窗口计数器，`API_RATE_LIMIT_PER_MINUTE` 默认 60，`/api/v1` 与 `/mcp` 共享（MCP 调用算一次，路由器 `countRequest: false` 避免双计）；超 10000 key 时 prune。注意是**每进程**计数。

**任务队列幂等与恢复**（`lib/jobs/queue.ts`，325 行）：`claimJobs()` 用 `SELECT ... FOR UPDATE SKIP LOCKED` 防重复领取；所有状态变更用 `(id, lockedBy, status='RUNNING')` 做 fencing；退避 1/5/25 分钟、上限 1 h、±20% jitter；`JOB_STALE_SECONDS=180` 后回收心跳超时任务；SIGTERM 让 sync 完成（25 s 宽限）、crawl 放回队列；SHORT/LONG 任务分级，Serverless cron 只处理 SHORT。

## 7. 部署与 UI

**三种部署模式**（`README.md:212-354`）：
1. **Docker Compose（推荐）**：`app` / `worker` / `db` 三服务，同一镜像 `ghcr.io/crawlseo/crawlseo:latest`（amd64/arm64；tag latest、0.3.6、0.3、edge、sha-`<commit>`）；app 设 `WORKER_MODE=off` 只入队，worker 跑 `node worker.cjs`；db 是 `postgres:16-alpine` 且**只绑 127.0.0.1:5432**。容器启动先 `prisma migrate deploy` 再 `node server.js`。
2. **手动**：`npm install` → `npx prisma migrate deploy` → `npm run build` → `npm start`（`WORKER_MODE=inline`，任务在 app 进程内跑）；Node 20+。
3. **Vercel**：`vercel.json` 每天 `0 5 * * *` 调 `/api/cron/tick`，`CRON_SECRET` 用 `timingSafeEqual` 校验；cron 只跑 SHORT 任务，LONG 需外部 worker；路由 `maxDuration=300`，大站爬虫会被截断（README 自己建议用 Docker）。

Dockerfile 亮点：builder 内 `RUN --network=none npm run build` 保证构建期零网络；自托管字体（16 个 woff2）；`scripts/stage-prisma-cli.mjs` 计算 Prisma CLI 完整依赖闭包（issue #27 教训）；runner 以非 root `nextjs` 用户运行。运维建议：端口绑 loopback + Caddy、`DISABLE_REGISTRATION=true`、`NEXTAUTH_SECRET` 必须稳定（同时是加密密钥）。

**UI**：18 个 `page.tsx`——公开 `/login`、`/`；`/sites`、`/settings`、`/account`；站点级 `/sites/[siteId]`（Overview）、`keywords`、`saved-keywords`、`pages`、`crawl`、`vitals`、`opportunities`、`alerts`、`keyword-research`、`domain-overview`、`backlinks`、`mcp`、`settings`。侧边栏分三组：**Workspace**（Overview/Keywords/Saved keywords/Pages/Crawl/Vitals/Opportunities/Alerts）、**Research**（Keyword research/Domain overview/Backlinks）、**Connect**（AI & MCP/Site settings）。约 20 个复用 UI 组件（data-table、csv-export-button、page-header、empty-state 等）、7 张空状态插画。14 个 MCP 工具全部 `readOnlyHint: true`，不直连数据库而是走自身 `/api/v1`（用 access key 做用户隔离），`inspect_url` 是唯一实时外呼。

## 8. 测试与成熟度

**101 个测试文件、约 979 处 `it/test/describe`**，81 个非测试 lib 文件，密度极高，几乎每个核心模块有同名 `.test.ts`。CI（`.github/workflows/test.yml`）：`npm ci` → `prisma generate` → `tsc --noEmit` → 只 lint 变更文件（「你碰了就归你」）→ `prisma migrate deploy` → `npm test`；额外起真实 Postgres 仅供 `lib/jobs/claim.pg.test.ts` 验证并发领取（PGlite 覆盖不了）。测试基建：`lib/testing/pglite.ts`、`api-fixtures.ts`、`smtp.ts`。

成熟度：**生产级偏高**。证据：CHANGELOG（0.3.3 起）、CONTRIBUTING/DEVELOPMENT/TESTING 三份文档、28 KB 的 PRD、issue 编号注释（#27/#57/#105/#106/#109/#110）、系统化处理 CSV 注入 / DNS rebinding / 时区重复行 / noindex 语义 / SMTP 凭据不入日志。风险：文档部分过时（README:114、TESTING.md）；Playwright 只有 1 个 e2e 文件；测试偏纯函数与 HTTP mock。

---

## 9. 对 go_seo 的借鉴分析

### 9.1 值得借鉴（具体模块 / 模式）

1. **数据库任务队列照搬到 Go/SQLite**：`activeKey = <type>:<siteId>` 的唯一约束去重入队、`SELECT ... FOR UPDATE SKIP LOCKED`（SQLite 里退化为 `BEGIN IMMEDIATE` + 条件 UPDATE）、fencing token（`lockedBy`）、心跳 + `JOB_STALE_SECONDS` 回收、退避 + jitter、SHORT/LONG 分级。go_seo 用 SQLite 时可用「单写事务 + `claimed_by`/`locked_at` 字段」实现同样语义，替代进程内 ticker。
2. **调度去惊群**（`firstRunOffsetMs`）：用站点 ID 的稳定哈希把首次同步时间散开，避免所有站点整点同时打 GSC。Go 里 `sha256(siteID)[:6]` 取模即可，代码量极小、收益明显。
3. **错误分类驱动重试**：把「网络抖动（重试）」与「授权过期 / 缺 key / 配额耗尽（永久失败、提示用户）」分开，用 `errorCode` 显式记录；PageSpeed 配额耗尽立即停止整批。go_seo 的 GSC 同步/报告刷新应建立同样的错误分类，避免无效重试烧配额。
4. **GSC 日期规范化单一函数**：`YYYY-MM-DD → UTC 午夜` + 校验非法日期，配合 `(site_id, query, date)` 唯一键做幂等 upsert。go_seo 若存历史指标，这是防重复行的关键，且很适合写一个 `internal/gsc/date.go` 单测。
5. **BYOK 密钥加密抽象**：`enc:v1:` 前缀 + AES-256-GCM，兼容「用户名+密码」和「单 key」两种 provider；AccessKey 只存 SHA-256 + prefix。go_seo 若支持多用户/多 provider，可直接映射为同样 schema + `cipher.NewGCM`。
6. **出站域名白名单**：`outbound-hosts.json` + 测试约束，防止报告代码偷偷引入新的外部依赖；对 go_seo 这类数据处理工具是很好的供应链/隐私边界。
7. **Webhook HMAC 交付**：`<timestamp>.<raw body>` 的 HMAC-SHA256、`timingSafeEqual`、5 分钟时窗、delivery id 幂等、私网地址阻断。go_seo 若要「报告完成通知」，这是完整可参考协议（README 356–419 行给了验证代码）。
8. **只读 MCP 的边界**：14 工具全只读、MCP 不直连 DB 而走自身只读 API、access key 隔离用户。go_seo 暴露 8-10 个高频报告时照此设计。
9. **爬虫 SSRF 防护清单**：`BlockList` 的 IPv4/IPv6 保留网段覆盖（含 6to4/Teredo/NAT64），Go 里可通过 `net.Dialer.Control` 校验对端 IP 实现；若 go_seo 未来抓URL 做技术审计，这是安全底线。
10. **noindex 语义对齐**：`noindex, follow` 仍跟随链接但排除评分，坏页照报；一个把搜索引擎语义正确映射到产品 UI 的范例。
11. **UI 组织模式**：站点级嵌套路由 + Workspace/Research/Connect 三组侧边栏 + 统一 data-table + CSV 导出 + 空状态插画。go_seo 30+ 报告正需要这类分组导航，避免平铺菜单。
12. **CSV 注入防护**：导出时对 `=+-@` 开头字段加前缀；go_seo 的报表下载功能应同样处理。

### 9.2 不适合借鉴（及原因）

1. **PostgreSQL + Prisma + Next.js 全栈单体**：go_seo 的技术栈是 Go + SQLite，不应引入 Postgres/Node；借鉴数据模型与队列算法即可，不要照搬框架。
2. **GSC 逐行 upsert**：`gsc-sync.ts:95-173` 每个 keyword/page 一次 `db.keyword.upsert()`，25000 行一批往返开销巨大。Go + SQLite 应改用事务 + 预编译语句批量 `INSERT ... ON CONFLICT DO UPDATE`（甚至 UPSERT 多值）。
3. **进程内固定窗口限流**：每进程计数，多副本下限制放大 N 倍且无持久化；go_seo 若单进程部署可简化，但要有「未来多实例」的升级路径。
4. **正则 HTML 爬虫**：`parseHtml` 用正则解析属性，尽管处理了 HTML5 三种引号，仍无法正确嵌套；Go 应直接用 `golang.org/x/net/html`。
5. **裸 fetch 无统一客户端**：GSC/Bing/DataForSEO/PageSpeed/URL Inspection 各自实现超时与错误解析（Bing 有 20 s，GSC 没有）。go_seo 应统一 `http.Client` + 超时 + 重试中间件 + 指标。
6. **BYOK 无成本上限**：用户自填 DataForSEO 凭据直接打请求，共享实例上易被滥用；借鉴时加 per-user 配额与成本账本。
7. **Serverless 长爬虫**：`maxDuration=300` 导致大站截断，本质不适合；Go 常驻 worker 才是正解。
8. **文档过时**：README:114「无内置调度」、TESTING.md 的 Recharts/Phase 1 清单与现状矛盾；参考时以代码和 CHANGELOG 为准。
9. **测试偏单元**：979 断言集中在纯函数/HTTP mock，只有 1 个 e2e；go_seo 应补真实 API 契约测试或至少用录制 fixture。

### 9.3 一句话结论

crawlseo 是「**把 GSC 数据落库 + 数据库任务队列 + 全栈监控**」路线的代表：它的队列去重/调度去惊群/错误分类/加密 BYOK 四套机制对 go_seo 的定时同步与多报告刷新极有参考价值，但其 Next.js + Postgres 架构、逐行 upsert 和爬虫实现不应照搬；go_seo 可取其算法与数据模型，在 Go + SQLite 上以批量事务和轻量调度重写。
