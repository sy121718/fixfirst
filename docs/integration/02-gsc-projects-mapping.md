# GSC 数据类竞品逐项吸收清单（go_seo 主体）

> 版本：2026-11-29。输入：`docs/competitive/gsc-hub.md`、`crawlseo.md`、`open-gsc.md`、`gsc-bing-yandex-dashboard.md`、`fuck-competitors.md` 全文；`README.md`、`docs/01-product-spec.md`、`docs/02-capability-matrix.md`、`docs/verification.md`、`docs/operations.md`；`internal/` 下 providers、reports、store、mcp、dashboard、research/indexing/localdb/datacache/oauth、crawl、automation、service、notify、sitemap、ui；`migrations/*.sql`。
>
> 用途：把五个 GSC 数据类竞品的功能、机制、数据模型、API、限流、缓存、配额、UI、测试拆成原子项，逐项给出竞品行为 → go_seo 现状（代码证据）→ 建议 → 优先级 → 验收。用户要求“一样不落”，因此本文按原子项编号，不按模块泛泛概括。
>
> 优先级定义：P0 = 存在真实配额/并发/数据正确性风险，应立即做；P1 = 明确提升能力且与已声明路线一致；P2 = 有价值但依赖前置能力；P3 = 明确不做或仅文档化边界。
>
> 建议动词：保留（现状已满足）、增强（在现有结构上补）、新增（新模块/新表/新端点）、明确不做（记录边界与理由）。
>
> 说明：go_seo 的产品文档说 PostgreSQL 是唯一主数据库（`docs/01-product-spec.md:11`），但当前桌面主体另有 `internal/localdb` 的 SQLite 路径（`internal/localdb/db.go:24-37`），本报告两条路径都作为现状证据记录，不替用户重新做架构决策。

---

## 0. 先读结论：go_seo 现状基线

### 0.1 已具备、可直接承接竞品机制的基础

| 编号 | go_seo 现状（代码证据） | 含义 |
| --- | --- | --- |
| B01 | `internal/providers/provider.go:97-99` 定义统一 `Provider.Fetch(ctx, scope, input)`；GSC/GA4/Bing/Clicky/Simple Analytics 都实现它 | 已有统一提供方抽象，限流/缓存/single-flight 有统一插入点 |
| B02 | `internal/providers/provider.go:28-45` 有 10 个错误码（dependency_missing、auth_expired、access_denied、rate_limited、timeout、wrong_property 等）；`ClassifyHTTPError` 在 251-281 行把 401/403/429/5xx 分类，解析 Retry-After 秒与 HTTP 日期 | 错误分类比 crawlseo 更细；但只分类、无退避重试循环 |
| B03 | `internal/providers/provider.go:340-490` 的 `OAuthTokenStore` 以 `sync.Map` + `connToken.mu` + `generation atomic.Uint64` 实现连接级 token single-flight；`tokenRefreshBuffer = 60s`（364 行）；invalid_grant → `CodeAuthExpired`（470-473） | gsc-hub 的“token 刷新 single-flight + 60s 提前刷新 + 401 revoked”已有同构实现，但只用于 PG 侧的 `OAuthTokenStore`，本地 OAuth 走另一条 `oauth.LocalTokenStore` |
| B04 | `internal/providers/google/gsc.go:188-250` `WalkSearchDetail`：startRow 分批、上限 25000、满额探测 1 行、context 每页检查、精确过滤、属性一致性校验 | 已有比多数竞品更严谨的分页与截断判定 |
| B05 | `internal/providers/google/gsc.go:503-538` `PropertyURL`：sc-domain 与 URL 前缀属性校验、禁内嵌凭据、去片段 | 已有 URL→属性防护 |
| B06 | `migrations/0002_providers.sql`：`gsc_rows.search_type TEXT NOT NULL DEFAULT 'web'`、clicks/impressions/ctr/position 可空、`collections`/`raw_artifacts`/`collection_rows` 全量 RLS | 具备 searchType 列雏形和“缺失不是 0”的存储语义；但无唯一键与读路径强制过滤 |
| B07 | `internal/dashboard/dashboard.go:490-507` `totals()` 用 `Σ(position×impressions)/Σimpressions` 加权位置 | OpenGSC 的 posWeighted 语义在首页已正确实现 |
| B08 | `internal/store/jobs.go:71-113` PG `ClaimInScope` 使用 `FOR UPDATE SKIP LOCKED`、30s lease、attempts 递增、version CAS；`ReconcileInScope` 对 unknown 返回 requires_readback；`RetryToolCallInScope` 禁止盲重试 | crawlseo 的队列 fencing/租约/未知结果核对，go_seo PG 侧比它更严格 |
| B09 | `internal/service/scheduler.go:207-247` `periodAt` 用本地日历日/周做 period_key；`Tick` 靠 `scheduled_job_runs(schedule_id, period_key)` 唯一键跨进程去重；`firstWallCrossing` 处理 DST | 比 crawlseo 的 hash 偏移更稳的去重；但没有按站点错峰分散请求 |
| B10 | `internal/service/sync.go:220-354` `Quota`：按 (workspace,site,quota_kind,quota_day) 原子消耗，`exhausted` 返回带 used/limit 的 quota_exceeded | 已有配额账本雏形，但按站点/日，非按 Google 账号/日，也没有 exhaustedAt 熔断时间 |
| B11 | `internal/research/tasks.go:196-238` 先查缓存、再 `reserve()`、再 `finish()` 结算；`Poll` 免费续取已付费任务，transport 失败标 unknown 不重复计费；`migrations/0004_research.sql` 有 `budget_reservations`/`usage_ledger`/`provider_tasks`/`research_cache` | OpenGSC 与 fc 的“reserve-then-reconcile / 不自动重放付费任务”已有更强实现 |
| B12 | `internal/mcp/server.go:47-66` 冻结 15 个工具；`internal/mcp/protocol.go:71-107` stdio JSON-RPC 2024-11-05；`resolveScope` 从 arguments 或 env 取 workspaceId/siteId | 已有 MCP 面，但工具含 submit/research/run_provider 等写操作，非“全只读” |
| B13 | `internal/crawl/robots.go:31-319`：按 origin 缓存、`sync.Once` 单次下载、最长匹配 + Allow 优先、Crawl-delay、429/5xx deferred、404 放行 | RFC 风格 robots 实现，等价于 crawlseo 的 robots 合规层 |
| B14 | `internal/crawl/parse.go:4` 用 `golang.org/x/net/html` 真解析；`internal/sitemap/sitemap.go:430-432` `encoding/xml` 默认不展开外部实体 | 优于 crawlseo 的正则解析，XXE 风险已被 Go stdlib 默认规避 |
| B15 | `internal/indexing/keys.go:13-90`：IndexNow key 存 artifacts，`kind=indexnow_key`、`location=hostname`、`sha256`、禁止跨 host 复用；`internal/indexing/indexing.go:196-274` `openCall/finishCall` 以 tool_calls 记录 started/unknown/readback | 写操作去重与读回比大多数竞品完整 |
| B16 | `internal/notify/notify.go:70-89` webhook HMAC-SHA256 签名头 `X-MyGo-SEO-Signature: sha256=...`；SMTP/Telegram 同发 | 有 HMAC，但缺 timestamp、5 分钟时窗、timingSafeEqual、delivery id、私网阻断 |
| B17 | `internal/reports/opportunities.go:24-27` 内置 CTR 曲线 `{1:0.27,2:0.15,...,10:0.012}`；`oppCTRBaseline` 由站点数据可覆盖（1014-1084 行，p75、floored/capped、leave-target-url-out、单调平滑） | 比 gsc-hub 固定曲线更稳健 |
| B18 | `internal/reports/opportunities.go:1657-1660` striking 用 `10 < position <= 20`（对齐上游），`oppResolveMinImpressions(...,10,100,0)` 动态最低曝光；`decay` 在 3072 行有 CTR 下降 20%/展示下降 10% 信号 | 阈值集中且有解释字段，但和 gsc-hub 的 4–20 口径不同 |
| B19 | `internal/ui/live_cache.go:20-108` `LocalDataCache` 以 SQLite `api_cache` 保存 sites/overview 快照，key 带 grant/siteKey/days，读取时校验 GrantID/Days 匹配 | 已有紧凑快照与缓存隔离，但无 TTL 字段（TTL 由调用方判断）与无 single-flight |
| B20 | `internal/automation/sqlite.go:11-69` 旧 JSON 导入 SQLite；`tasks.go:331-368` nextRun 日/周/月；`heartbeat.go:9-47` 心跳文件 + 90s 新鲜度 | 本地任务持久化存在，但没有 activeKey 唯一约束、fencing、退避与 stale 回收 |

### 0.2 与竞品差距最大的五处

1. **无统一 GSC 出站限流器**：`internal/providers/google/gsc.go` 直接 `g.client().Do(req)`（421、479 行），没有每账号 QPM、每项目 QPM、全局并发槽；`dashboard.Load` 一次并发 5 个 GSC 请求（234-255 行），正是 gsc-hub 注释里“两个页面 + 后台刷新冲破 1200 QPM”的形态。
2. **无 GSC 原始行/日序列的“一次宽取 + 本地切片”**：`gsc_rows` 是 PG 侧表（0002），但报告层 `DataDeps.GSC` 每次按报告窗口现拉（`internal/reports/production.go:110-151`），没有紧凑日序列缓存；`datacache.Store` 只按 key 存 JSON 字节（`internal/datacache/datacache.go:24-95`）。
3. **无 change 事件流与基线静默**：`internal/researchdata/types.go:190-224` 的 `DiffRow/Change` 是两次运行内存对比，不落库；无 `change_log` 表、无首次基线跳过逻辑。
4. **三引擎无统一 engine 列**：Bing 通过 `bingAdapter` 转成 `GSCData` 且 `GSCRow.SearchType` 硬编码 `"web"`（`internal/reports/production.go:170`、286-307），Yandex 完全缺失；`gsc_rows` 只有 search_type 无 engine。
5. **安全边界缺口**：`internal/crawl/fetch.go` 无 SSRF 保留网段校验（transport 只用 `netproxy.Proxy`，266-271 行）；CSV 导出无注入防护（全仓无 `encoding/csv` 使用）；BYOK 密钥无 AES-GCM 加密（凭据用 `env:`/`file:` 引用，`internal/oauth/oauth.go:221-239`）。

---

## 1. gsc-hub（逐项 62 条）

> 竞品事实来源：`docs/competitive/gsc-hub.md`，路径相对其源码根。go_seo 证据均为绝对路径。

### 1.1 产品哲学与数据落盘（G01–G10）

**G01 — Search Analytics 响应永不落盘**
- 竞品：PRODUCT.md 原则 1，Search Analytics 响应不写 SQLite，只进程内存缓存最多 60 min，重启冷启动。
- go_seo：`migrations/0002_providers.sql` 有 `collections`/`raw_artifacts`/`collection_rows`/`gsc_rows` 完整落盘路径；但桌面报告 `reports.DataDeps.GSC` 当前每次现拉（`internal/reports/production.go:110-151`），落盘适配器存在但未接报告热路径（`internal/store/collections.go`）。
- 建议：保留双轨，明确“报告热路径 live，原始证据按需落 collection”，不切换为纯内存。落点：`internal/reports/production.go` 加 `GSCArchive func(...)` 可选依赖；`internal/store/collections.go` 复用。
- 优先级：P1。验收：一个报告运行后，`collections` 要么有明确 collection 行，要么报告数据标明 `source: live`；测试 `TestReportArchiveChoice`。

**G02 — DB 只存不可重建的东西**
- 竞品：PRODUCT.md，DB 只有 OAuth token + 少数操作缓存（Inspection 12h、买过的 query+URL 对）。
- go_seo：`localcfg`（token/accounts/settings/preferences）、`datacache.api_cache`（快照）、`research_*` 表、`automation_tasks` 均落盘；产品文档要求原始响应追加保留（`docs/01-product-spec.md:104`）。
- 建议：明确不做“只存不可重建”，改为分层：凭据/证据/昂贵富化落盘，明细序列按需。落点：在 `docs/operations.md` 补数据分层说明。
- 优先级：P3。验收：文档列清三类数据的保留策略。

**G03 — 60 分钟进程内 TTL 缓存**
- 竞品：`gsc-cache.ts` 默认 TTL 60 min。
- go_seo：`internal/ui/overview.go:318-320` 用 `siteRefreshInterval` 判断快照陈旧；`internal/ui/live_cache.go` 存 `api_cache` 但无 TTL 字段（TTL 外部判断）。
- 建议：增强 `datacache.Store`，在 `Get` 返回 fetchedAt 的基础上提供 `GetFresh(ctx,key,ttl)`；GSC 报告层默认 60 min。落点：`internal/datacache/datacache.go:24-37`。
- 优先级：P1。验收：`TestCacheTTL`，过期返回 ok=false。

**G04 — MAX_ENTRIES = 25000 与“边取边淘汰”教训**
- 竞品：`gsc-cache.ts` 上限 25000，10000 站点组合时 5000 上限导致每次全量重取；把日期序列移出该缓存。
- go_seo：`api_cache` 无条目上限（`localdb/migrate` 建表无清理）；无 LRU。
- 建议：新增 `PRUNE` 与容量上限，按 grant/siteKey 命名空间分区；日期序列走专用表而非通用 KV。落点：`internal/datacache/datacache.go`、`internal/localdb/db.go:193-197`。
- 优先级：P2。验收：写入超过阈值后旧键被淘汰，测试 `TestCacheEviction`。

**G05 — LRU-ish 命中提升**
- 竞品：命中时 delete+set 更新插入序。
- go_seo：`api_cache` 只有 `key,payload,fetched_at`（`internal/localdb/db.go:193-197`），命中不改变顺序。
- 建议：新增 `last_used INTEGER` 列并按它淘汰。落点：`internal/localdb/db.go` 迁移 + `datacache.Get`。
- 优先级：P2。验收：混合读模式测试淘汰顺序。

**G06 — inflight Map single-flight（缓存级）**
- 竞品：`gsc-cache.ts` 用 inflight Map 合并同 key 并发请求。
- go_seo：`OAuthTokenStore` 有连接级 single-flight（`provider.go:406-439`），但数据集缓存无；`dashboard.Load` 并发 5 请求无合并（`dashboard.go:234-255`）。
- 建议：新增 `internal/gsc/singleflight.go`，对 `(property, dimensions, range, type)` 的并发请求合并；Refresh 时先清 inflight 再写回。落点：`internal/gsc/`（新）+ `internal/reports/production.go`。
- 优先级：P0。验收：10 个并发同 key 只触发 1 次上游（httptest 计数）。

**G07 — 前缀失效 `gscCacheInvalidate('sites:acc123')`**
- 竞品：支持按前缀批量失效；刷新前先清 inflight 防旧结果回写。
- go_seo：`datacache.Delete(ctx,key)` 只精确删除（`datacache.go:57-65`）。
- 建议：新增 `DeletePrefix(ctx,prefix)`；刷新流程改为“清 inflight → 清缓存 → 重取”。落点：`internal/datacache/datacache.go`、`internal/ui/live_cache.go`。
- 优先级：P1。验收：`TestCachePrefixInvalidate`，刷新期间不发旧值。

**G08 — 紧凑组合快照（3 个 typed array）**
- 竞品：`portfolio.ts` 一次取 16 个月（约 481 天），clicks/impressions 用 Int32Array、position Float32Array，约 6 KB/站，10000 站 60 MB。
- go_seo：无紧凑序列；`dashboard.DayPoint` 是结构体切片（`dashboard.go:79-86`），`gsc_rows` 是逐行表。
- 建议：新增 `internal/gsc/history.go` + SQLite/PG 表 `gsc_daily_series(grant_id,property,date,clicks,impressions,pos_weighted)`，每日一行紧凑存储；报告层从序列切片。落点：新表在 `internal/localdb/db.go:migrate` 与 `migrations/0006_gsc_history.sql`（新）。
- 优先级：P0。验收：一次 481 天请求后，28/60/90 天报告全部本地切片，不再发新请求。

**G09 — pending 与真 0 区分**
- 竞品：`pending` 状态区分“还没取到”和“真的是 0”；错误只在没有旧数据时显示。
- go_seo：`contracts` 有 StatusEmpty/Partial/Missing（`internal/contracts/types.go`），`GSCData.Status` 传递它（`production.go:155-162`）；`dashboard.mergeDaily` 缺失日补零（`dashboard.go:607-644`）。
- 建议：在 `DayPoint` 增加 `HasGSC/HasGA4` 布尔，趋势缺失日保留 0 值但标 missing；不把 merge 的补零当观测值。落点：`internal/dashboard/dashboard.go:79-86,607-644`。
- 优先级：P1。验收：`TestMissingDayIsNotZero`。

**G10 — 一次性宽请求的配额收益**
- 竞品：原设计 5 页面各按窗口请求，每站每小时 5 次；改一次取全历史后本地切片。
- go_seo：`dashboard.Load` 一次 5 个并发请求（`dashboard.go:216,237,241,245,249`）；28 报告各自 `deps.GSC` 调用（如 `opportunities.go:1860-1867`）。
- 建议：把“首页 5 请求”先收敛为“1 次 date 序列 + 1 次 query Top + 1 次 page Top”，再由 G08 序列覆盖前期。落点：`internal/dashboard/dashboard.go:216-255`。
- 优先级：P0。验收：首页加载 GSC 请求数 ≤ 3 且配额计数可查。

### 1.2 统一限流器（G11–G20）

**G11 — 每账号滑动窗口 1200 QPM**
- 竞品：`gsc-limiter.ts` `perAccountPerMinute = 1200`，env `GSC_QPM`，60s 滑动窗口，请求真正发出时才记账。
- go_seo：无。`gsc.go:421` 直接 Do。
- 建议：新增 `internal/gsc/limiter.go`，`Window` 用 `[]time.Time` 环形/切片，按 accountID 分桶；记账点放在 `postJSON` 实际 Do 之前（发出时）。
- 优先级：P0。验收：单调时钟注入下 1201 次请求第 1201 次阻塞；测试 `TestPerAccountWindow`。

**G12 — 项目级 40000 QPM**
- 竞品：`projectPerMinute = 40000`，env `GSC_PROJECT_QPM`，两层窗口互不阻塞。
- go_seo：无。
- 建议：同一 Limiter 内 `projectWindow`；配置从 settings/env 读取（`MYGO_SEO_GSC_PROJECT_QPM`）。
- 优先级：P1。验收：`TestProjectWindow` 且某账号耗尽不影响其他账号通行。

**G13 — 全局并发 8 + FIFO 队列**
- 竞品：`concurrency = 8`（`DEFAULT_LIMIT`，env `GSC_CONCURRENCY`），FIFO + active 计数传递槽位；等窗口与等槽位分离。
- go_seo：无全局槽；只有 crawl 的 `Concurrency` 默认 4（`crawl/fetch.go:44`）与 dashboard 的 5 goroutine。
- 建议：Limiter 用 `chan struct{}` 容量 8 做槽位，waitForSlot 与 waitForWindow 分阶段。落点：`internal/gsc/limiter.go`。
- 优先级：P0。验收：并发 20 请求时最大 in-flight = 8。

**G14 — 429/503 有界重试 3 次**
- 竞品：有界重试 3 次，指数退避 + full jitter，base 2000ms、max 60000ms。
- go_seo：`ClassifyHTTPError` 把 429 标 retryable=true（`provider.go:274-275`），但没有任何调用方重试；503 归 CodeUnavailable retryable=true。
- 建议：在 `internal/gsc/limiter.go` 提供 `DoWithRetry(ctx, fn)`，仅对 CodeRateLimited/5xx 重试；次数 3；退避 `min(2s<<n,60s)` 乘随机 [0,1]。
- 优先级：P0。验收：httptest 404→429→200 只重试 1 次且退避上界 <60s。

**G15 — 尊重 Retry-After（数字秒与 HTTP 日期）**
- 竞品：解析数字秒或 HTTP 日期。
- go_seo：`ClassifyHTTPError` 已解析两种形式并写 `details.retryAfter`（`provider.go:254-264`），但未用于等待。
- 建议：重试前读取 `details.retryAfter`，若存在则 `wait until resetAt` 优先于 jitter。落点：`internal/gsc/limiter.go`。
- 优先级：P0。验收：Retry-After: 2 的请求等待 ≥2s；HTTP 日期格式同样生效。

**G16 — 重试前排空响应体归还 socket**
- 竞品：重试前 drain body 再关闭。
- go_seo：`postJSON` 用 `ReadLimited` 读完并 defer Close（`gsc.go:425-433`），实际上已排空至 16MB；超大 body 未排空。
- 建议：重试路径显式 `io.Copy(io.Discard, io.LimitReader(body,1<<20))` 再 Close。
- 优先级：P1。验收：连接复用测试无 TIME_WAIT 激增。

**G17 — configure() 可注入 clock/random**
- 竞品：`configure()` 替换 clock/random 便于测试。
- go_seo：`GSCConfig` 可注入 `HTTP`、`Now`（`gsc.go:44-49`），无 random 注入。
- 建议：Limiter 配置 `Now func() time.Time`、`Rand func() float64`；测试注入确定性值。
- 优先级：P1。验收：退避测试不 sleep 真实时间。

**G18 — usedLastMinute / inFlight 状态展示**
- 竞品：状态页展示每账号用量与在途数。
- go_seo：`ui/scheduler_control.go` 有调度状态；无 GSC 配额状态 UI。
- 建议：Limiter 暴露 `Stats(accountID) (used,inFlight,waiting)`，新增桌面“连接中心/配额”小面板。落点：`internal/ui/live_sources.go` 或 `settings.go`。
- 优先级：P2。验收：UI 显示 1200 窗口已用数。

**G19 — 环境变量防笔误 `positiveIntFromEnv()`**
- 竞品：防止笔误让上限变 Infinity/NaN；导出总行数上限 250000、硬上限 2000000。
- go_seo：无 GSC 导出上限常量；`WalkSearchDetail` 有 `SearchDetailLimit = 25000`（`gsc.go:162`）。
- 建议：新增 `internal/gsc/config.go` 的 `positiveIntFromEnv`，`ExportMaxRows` 默认 250000、硬上限 2000000；导出路径检查 `AbortSignal`（Go context）。
- 优先级：P1。验收：环境变量 `GSC_QPM=abc` 回退默认并记录警告。

**G20 — 401 → revoked / 其他错误 → markError(last_error)**
- 竞品：`google.ts` 401 调 `markRevoked()`，UI 提示重连；其他非 2xx `markError()`。
- go_seo：`OAuthTokenStore` 的 invalid_grant → `CodeAuthExpired`（`provider.go:470-473`），但连接状态 `provider_connections.status`（`0001`）没有自动写 revoked；`accounts` 撤销仅用于机器（`service/accounts.go:160,209`）。
- 建议：GSC Fetch 收到 `CodeAuthExpired` 时经回调把 connection status 标 `auth_expired` 并写 last_error（凭据不入库）。落点：`internal/providers/google/gsc.go:410-437` + `internal/store/`。
- 优先级：P0。验收：401 模拟后连接状态变更、UI 提示重连，测试 `TestMarkRevokedOn401`。

### 1.3 token 与 OAuth（G21–G27）

**G21 — scope webmasters 读写（为 sitemap 提交）与 readonly 可切换**
- 竞品：默认 `webmasters`，可切 `webmasters.readonly`。
- go_seo：`oauth.DefaultConfig` 固定 `webmasters.readonly` + `analytics.readonly`（`oauth/oauth.go:36-39`）。
- 建议：保留只读默认；新增可选 `webmasters` profile，仅在用户开启 sitemap 提交时申请，并单独审批。落点：`internal/oauth/oauth.go:30-41`。
- 优先级：P2。验收：切换 scope 后仅新登录生效，旧 token 不被偷偷扩张。

**G22 — access_type=offline + prompt=consent**
- 竞品：两参数固定。
- go_seo：已实现（`oauth/oauth.go:74-75`）。
- 建议：保留。优先级：P3。验收：`AuthCodeURL` 契约测试已有。

**G23 — refresh token 自动轮换并回写共享 row**
- 竞品：轮换后更新 AccountRow。
- go_seo：`OAuthTokenStore.token()` 成功后写 `state.token/expiresAt`（`provider.go:434-438`），generation++；`LocalTokenStore.refresh()` 写回 tokens 文件（`oauth/oauth.go:193-203`）。
- 建议：增强为轮换后的 refresh_token 也持久化到 PG 连接凭据（当前 `requestToken` 只解 access_token/expires_in，`provider.go:478-489`）。落点：`internal/providers/provider.go:478`。
- 优先级：P1。验收：token 端点返回新 refresh_token 后下次刷新使用新值。

**G24 — 提前 60s 刷新**
- 竞品：`REFRESH_SKEW_SEC = 60`。
- go_seo：`tokenRefreshBuffer = 60s`（`provider.go:364`）；`LocalTokenStore.valid()` 提前 1 分钟（`oauth/oauth.go:218`）。
- 建议：保留并统一常量。优先级：P3。验收：过期前 61s 不刷新，59s 刷新。

**G25 — 单账号 token single-flight 防 Google 400 invalid_grant 误判**
- 竞品：一个 AccountRow 被几十站点 fan-out 时不能各刷一次。
- go_seo：`generation` 机制已处理（`provider.go:417-423`）；但 `LocalTokenStore` 没有锁（`oauth/oauth.go:154-166`），并发刷新会打多次 token 端点。
- 建议：给 `LocalTokenStore` 加同样的 `sync.Mutex + generation` 或复用 `OAuthTokenStore`。落点：`internal/oauth/oauth.go:145-219`。
- 优先级：P0。验收：20 并发 AccessToken 只 1 次 HTTP token 请求。

**G26 — revoke 端点**
- 竞品：直接打 `oauth2.googleapis.com/revoke`。
- go_seo：`oauth.Config` 无 revoke URL，登出只清本地 token（`localcfg.ClearTokens`）。
- 建议：新增 `Config.RevokeURL` 与 `Revoke(ctx,token)`，UI 登出可选“同时撤销 Google 授权”。
- 优先级：P2。验收：模拟端点收到 POST 且本地 token 清除。

**G27 — 多账号 OAuth（个人/工作/客户）**
- 竞品：任意多账号；`google_accounts` 表带 owner/status。
- go_seo：`localcfg.Account` 只是 email + credentialRef 列表（`localcfg.go:34-41`），`OAuthTokenStore` 按 connectionID 分状态（可多连接），但 token 文件只有一份（`tokens.json`）。
- 建议：把 token 存储改为按 email/connectionID 分文件或多行表；接口保持 `AccessToken(ctx,connectionID)`。落点：`internal/localcfg/localcfg.go:228-260`、`internal/oauth/oauth.go:145`。
- 优先级：P1。验收：两个账号并发请求各自 token 不串用。

### 1.4 聚合分析与 UI（G28–G45）

**G28 — 跨可见站点按 query×page×country 聚合**
- 竞品：`properties/top/+server.ts`。
- go_seo：`dashboard.Service` 是单站；`compareSites()` 做多站并排对比（`ui/overview.go:135-140`），无跨站聚合 query 表。
- 建议：新增 `internal/portfolio/aggregate.go`，按 (query,page,country) 聚合，站点集合来自可见列表；UI 加 Portfolio 页。落点：新目录 + `internal/ui/` 新页。
- 优先级：P2。验收：同 query 跨 2 站点击相加、position 按曝光加权。

**G29 — position 按展示量加权**
- 竞品：聚合时 position 展示加权。
- go_seo：`dashboard.totals()` 已实现（`dashboard.go:499-506`）；`oppAggregateDecay` 也用 weighted（`opportunities.go:2990-2997`）。
- 建议：保留并抽到公共 `providers.WeightedPosition(rows)` 供 portfolio 复用。
- 优先级：P1。验收：跨模块一致的单测。

**G30 — CTR = clicks/impressions 计算**
- 竞品：Top 表自行算 CTR。
- go_seo：`dashboard.totals()` 算了（`dashboard.go:503-505`）；report 行 CTR 用上游值（`production.go:192-194`）。
- 建议：保留；当上游 CTR 缺失但 clicks/impr 都有时显式补算并标 source。
- 优先级：P2。验收：`TestCTRFallbackCommented`。

**G31 — 点 position 打开对应国家 Google SERP**
- 竞品：Top 表交互。
- go_seo：`research.serp` 动作存在（`internal/research/actions.go`），但 UI 无可点跳转。
- 建议：在 query 行加“查看 SERP”按钮，走研究动作并计费提示。落点：`internal/ui/site_detail_list.go`。
- 优先级：P2。验收：点击后生成 serp 研究 run 且显示预估费用。

**G32 — 点行展开 16 个月位置折线 + 展示柱（手写 SVG）**
- 竞品：`TrendChart.svelte`。
- go_seo：MyGo `chart.Plot` 手写折线（`ui/overview.go:463-477`），但只有 7/28/90 天，且无 query 级历史展开。
- 建议：依赖 G08 历史序列后，在 query 抽屉展示 481 天位置线 + 展示柱。落点：`internal/ui/site_detail_data.go`。
- 优先级：P2。验收：展开图有 481 个数据点。

**G33 — Striking Distance 位置 4–20 + 展示 ≥10 Top100**
- 竞品：`analytics.ts` 常量。
- go_seo：位置 10–20（`opportunities.go:1657-1660`）、minImpressions 动态 10–100（`1668`）、limit 25 上限 100（`1845-1847`）。
- 建议：明确记录差异，不改成 4–20（保持上游契约）；在证据里标“上游 11–20 口径，gsc-hub 用 4–20”。落点：`internal/reports/opportunities.go:1890-1897` 的 evidence 字段。
- 优先级：P2。验收：报告 evidence 明确位置口径。

**G34 — Cannibalization 同 query ≥2 URL，winner=clicks 最多**
- 竞品：`analytics.ts`。
- go_seo：`runCannibalisation`（`opportunities.go:2159+`）用 HHI、splitScore、suggestedOwnerURL，比竞品细。
- 建议：保留，并把 `suggestedOwnerURL` 的规则写入契约文档。
- 优先级：P3。验收：已有契约测试。

**G35 — CTR Benchmark 固定曲线 + 低于 70% 机会**
- 竞品：曲线 `{1:0.28,...,10:0.025}`，机会 = 实际 < 参考×0.7。
- go_seo：曲线 `{1:0.27,...,10:0.012}`（`opportunities.go:24-27`），站点数据覆盖且 leave-target-url-out（`1014-1084`），阈值有 0.6/0.7 变体（`1531`）。
- 建议：保留自身更严谨版本；增加 `benchmark.source` 输出（已有 `oppCtrBenchmark.Source`）并在 UI 展示来源。
- 优先级：P2。验收：报告输出 source 字段。

**G36 — Branded split 短词独立单词正则（Unicode 安全）**
- 竞品：短词用独立单词正则，`\b` 对西里尔字母失效；长词子串；归一化匹配。
- go_seo：`oppIsBrandQuery`/`oppBrandTerms` 在 opportunities.go，`unicode` 已导入；但未见按词长切换策略。
- 建议：增强品牌匹配：短词用 `unicode.IsLetter` 边界扫描，长词子串；中文词无需 `\b`。落点：`internal/reports/opportunities.go` 品牌函数。
- 优先级：P1。验收：`TestBrandMatchCyrillicAndChinese`。

**G37 — Content Decay 前期 clicks≥20 或 impr≥50、跌幅≤−20%、双指标**
- 竞品：`analytics.ts`。
- go_seo：`runDecayingPages` 用 minDropPct/minPreviousClicks/minClickLoss 参数（`opportunities.go:2933-2940`），CTR/展示信号在 3072 行。
- 建议：保留参数化，补“默认阈值”的中文解释与证据字段。
- 优先级：P2。验收：默认阈值输出在 caveats。

**G38 — 阈值集中常量、不对用户开放**
- 竞品：所有阈值是有意常量，避免 UI 膨胀。
- go_seo：`oppCTRBaseline`、`oppSecondPageMinPosition` 等集中（`opportunities.go:24-31`），但 days/limit/minImpressions 对用户开放（契约要求）。
- 建议：保留算法常量集中；开放参数仅限冻结契约字段。
- 优先级：P3。验收：契约参数集合不变。

**G39 — URL 即状态：days/sort/dir/cols/tab**
- 竞品：全部进 query 参数，可书签、可后退；刷新用 `invalidateAll()` 保留 URL。
- go_seo：MyGo 桌面 UI 是即时控件状态（`overviewDays`、`panel`、`reportID` 等字段，`ui/shell.go:155-220`），无 URL 概念；site_detail_list 有 page/query 但只在内存（`site_detail_list.go:23`）。
- 建议：桌面端用持久化偏好键模拟（把 days/tab/sort 写入 `localcfg.Settings` 或 SQLite prefs）；若未来有 Web UI 再启用 query 参数。落点：`internal/ui/preferences.go`、`internal/ui/live_cache.go`。
- 优先级：P1。验收：重启后周期/Tab/排序恢复；测试 `TestViewStatePersisted`。

**G40 — 本地偏好 localStorage vs DB**
- 竞品：隐藏站点、展开 query 等纯浏览器偏好 localStorage。
- go_seo：`workspaceStorage`（`ui/live_ai_workspace.go:19`）与 `localcfg.Settings` 承担本地偏好；无 localStorage。
- 建议：保留 DB 方案，明确隐藏站点/展开状态存哪张表（新增 `ui_prefs` KV）。
- 优先级：P2。验收：偏好不进入 GSC 数据证据。

**G41 — 行业惯例：position 1 在图表上方**
- 竞品：图表 y 轴反转。
- go_seo：`chart.NewLinear(0,maxValue)` 默认数值增大向上（`ui/overview.go:464`），position 图若直接画会与惯例相反。
- 建议：位置专用图用反向轴（max→min）或明确标注“越靠上越好”。
- 优先级：P2。验收：截图人工检查 + 单测轴范围。

**G42 — sc-domain: 展示剥前缀**
- 竞品：内部保留，展示为纯域名。
- go_seo：`dashboard.siteHost()` 剥前缀（`dashboard.go:692-703`）；UI 站点列表直接用 `site.Domain`（可能含 sc-domain:）。
- 建议：统一显示函数，保留原始属性用于 API。落点：`internal/ui/sites.go`。
- 优先级：P2。验收：UI 不出现 sc-domain: 字样（详情原始数据除外）。

**G43 — 数字按界面语言格式化 + tabular-nums**
- 竞品：俄语 `1 908 852`，英语逗号；tabular-nums。
- go_seo：中文界面直接 `fmt.Sprintf("%.0f")`（如 `ui/overview.go` 指标卡）；MyGo 主题是否有 tabular 数字未查到明确设置。
- 建议：新增 `internal/ui/format.go` 统一千分位与 tabular 字体样式。
- 优先级：P2。验收：中英文数字格式测试。

**G44 — 涨绿跌红 + `+`/`−` 双编码**
- 竞品：颜色 + 符号双编码，照顾色弱；原生 title tooltip。
- go_seo：`ui.Text(...).Tooltip(...)` 普遍使用（`ui/research.go:465` 等）；涨跌颜色在 overview 中有，但未见 `+`/`−` 符号约定。
- 建议：所有环比数字统一 `formatDelta()` 输出符号。
- 优先级：P1。验收：截图 + 无障碍检查。

**G45 — 静态 SVG sparkline，无动画；Privacy Blur**
- 竞品：手写 SVG、静态；一键模糊便于共享屏幕。
- go_seo：MyGo chart 手写但无 sparkline 组件、无隐私模糊开关。
- 建议：新增 `renderSparkline(c, values)`（基于 `chart.Plot` 或纯绘制），在设置加“隐私模糊”开关，作用于指标文本。落点：`internal/ui/overview.go`、`internal/ui/settings_forms.go`。
- 优先级：P2。验收：开关后指标被遮挡。

### 1.5 事件、API、MCP、登录（G46–G56）

**G46 — 流量图叠加官方算法更新带**
- 竞品：官方 status feed；go_seo：`reports/updates.go` 有官方更新窗口与 `update-correlation`（`internal/reports/updates.go`）。
- 建议：把更新窗口作为图表叠加层传入 UI。落点：`internal/ui/overview.go:renderSearchCharts`。
- 优先级：P2。验收：图上可见更新带且有来源链接。

**G47 — 用户自定义站点事件（迁移/改版）**
- 竞品：`site_events`（site_host+date+type+note，唯一索引去重）。
- go_seo：无站点事件表；`job_events` 是任务事件（`0001_core.sql`），语义不同。
- 建议：新增 `site_events` 表（`workspace_id,site_id,date,kind,note,source,unique(...)`）与 CRUD。落点：`migrations/0006_gsc_projects.sql`（新）+ `internal/store/`。
- 优先级：P1。验收：重复添加同日同类型事件不产生第二条。

**G48 — 买链接自动变紫色事件标记**
- 竞品：magiclinks 购买写事件。
- go_seo：无买链接模块，且产品文档排除联盟返佣模式（`docs/competitive/gsc-hub.md:9.2`）。
- 建议：明确不做。优先级：P3。验收：文档边界声明。

**G49 — Machine API 7 个 GET + 1 个 POST**
- 竞品：`GET /api/v1/sites|queries|query-pages|properties|countries|site-countries`、`POST /api/v1/site-events`；`/api/v1/doc.md`。
- go_seo：无 HTTP REST API（只有 MCP stdio，`internal/mcp/protocol.go`）；CLI 与桌面共用 Dispatcher（`internal/app/dispatcher.go`）。
- 建议：新增可选 `cmd/service` HTTP 只读端点，复用 MCP 工具语义；写 site-events 单独审批。落点：`cmd/service`（新）+ `internal/app/dispatcher.go`。
- 优先级：P2。验收：契约测试覆盖 7 GET。

**G50 — API key 只显示一次、只存 sha256**
- 竞品：`api_keys` 表 hash 唯一。
- go_seo：`internal/indexing/keys.go:13-90` 对 IndexNow key 存 sha256；无通用 API key 体系。
- 建议：新增 `api_keys(id,name,prefix,sha256,sites JSON,last_used_at,revoked_at)` 与一次性展示流程。落点：`migrations/0006_gsc_projects.sql`。
- 优先级：P2。验收：创建响应含明文一次，之后只能查 prefix。

**G51 — API key 站点范围外返回 404 而非 403**
- 竞品：避免泄露存在性。
- go_seo：RLS 越界返回空/error（`0001` policies），无 API key 层。
- 建议：REST 层统一把越界转 404。
- 优先级：P2。验收：`TestAPIKeyScope404`。

**G52 — 只读 MCP 9 工具 + skill prompt**
- 竞品：9 个只读工具，skill 以 prompt 与文件两种形式。
- go_seo：15 工具（`mcp/server.go:18-34`），其中 `seo_submit`/`seo_research`/`seo_run_provider` 是写或付费；`inputSchema` 是 `{"additionalProperties":true}`（`protocol.go:136`）。
- 建议：新增“只读 profile”：默认只暴露 9–10 个只读工具；写工具需显式 flag。补真实 inputSchema（从 catalog）。落点：`internal/mcp/server.go:47-66`、`protocol.go:129-140`。
- 优先级：P1。验收：`tools/list` 在只读模式不含 submit。

**G53 — MCP key 限定可见站点集合**
- 竞品：api_keys.sites JSON。
- go_seo：MCP scope 来自 arguments/env（`protocol.go:206-240`），无 key 概念。
- 建议：与 G50 联动，REST/MCP 共用 key 范围。
- 优先级：P2。验收：范围外工具调用返回 404。

**G54 — 可选登录：默认关闭、仅 loopback**
- 竞品：设 ADMIN_EMAIL/PASSWORD 开启；argon2；session；ORIGIN https 自动安全 cookie。
- go_seo：无 Web 登录；桌面本体是本机应用，token 文件 0600。
- 建议：若新增 `cmd/service` HTTP（G49），必须默认 loopback + 可选登录。落点：`cmd/service`。
- 优先级：P2。验收：非 loopback 启动需显式开关。

**G55 — 登录节流 login-throttle**
- 竞品：`login-throttle.ts` 有测试。
- go_seo：无登录端点。
- 建议：随 G54 一起做，按 IP 指数退避。
- 优先级：P2。验收：暴力尝试被限。

**G56 — 更新检查 12h + localStorage**
- 竞品：查 GitHub Releases，`UPDATE_CHECK=off` 可关。
- go_seo：无更新检查；发行包手工发布。
- 建议：明确不做（避免上游遥测与隐私边界）；文档说明如何手动检查版本。
- 优先级：P3。验收：无外呼更新端点。

### 1.6 索引检查 / Bing / 部署 / 测试（G57–G62）

**G57 — 索引检查：sitemap 来源 + 付费 provider + 预估值**
- 竞品：`index-check-*`，sitemap 含 sitemapindex 嵌套与 GSC/robots 声明，20 站排队，余额与成本预估后才开始；中断付费任务不自动续跑。
- go_seo：`internal/sitemap/sitemap.go:113-370` 支持 robots/Sitemap 行候选、sitemapindex 递归（maxDepth=5）、20MB 上限；研究付费任务不自动重放（`service/sync.go:366-374`）。但没有“索引检查 provider 队列”和成本预估 UI。
- 建议：把 sitemap 发现 + index_check 研究动作组合成新报告/工作流；复用 `PrepareBatch` 预览费用。落点：`internal/researchdata/batchprep.go:11-110`、`internal/automation/service.go:43-81`。
- 优先级：P2。验收：预览显示 cost estimated 后才允许确认。

**G58 — 后台反链任务全局唯一索引**
- 竞品：`CREATE UNIQUE INDEX ... WHERE status IN ('queued','running')`。
- go_seo：`scheduled_job_runs(schedule_id,period_key)` 唯一键做调度去重（`service/scheduler.go:251+`）；PG `job_nodes` 无按类型唯一。
- 建议：新增 `job_unique_active` 部分唯一索引 `(kind,site_id) WHERE status IN ('queued','running')`，覆盖研究/索引任务。
- 优先级：P1。验收：并发入队只保留一个 active。

**G59 — Bing 表现合并 + sitemap 提交 + IndexNow**
- 竞品：`bing.ts`、`indexnow.ts`，需 BING_API_KEY。
- go_seo：Bing provider 只读（`internal/providers/bing/bing.go`）；IndexNow 已实现（`indexing/indexnow.go`）；Bing sitemap 提交缺失。
- 建议：新增 `bing_submit_sitemap` 动作，走 `submit.*` 审批与 tool_calls 读回。落点：`internal/indexing/` + `contracts/catalog`。
- 优先级：P2。验收：两阶段确认 + 未知结果读回。

**G60 — Docker Compose + loopback:5173 专为 OAuth 回调**
- 竞品：compose 暴露 127.0.0.1:5173:3000，`AUTH_URL=http://localhost:5173`。
- go_seo：CLI loopback 随机端口（`oauth/login.go:88-95`），无 Docker 部署文档要求 OAuth 回调。
- 建议：若提供自托管服务镜像，文档写明 OAuth redirect 固定；桌面路径保持随机端口。
- 优先级：P2。验收：部署文档含 redirect URI 说明。

**G61 — setup wizard 生成 AUTH_SECRET 存 SQLite**
- 竞品：首次运行向导填 Client ID/Secret，自动生成 secret。
- go_seo：`auth setup-client` 命令 + `localcfg` 存 credentialRef（`localcfg.go:29-36`），无 Web 向导。
- 建议：桌面设置页已有 OAuth 配置入口（`ui/settings_forms.go`）；增强为首次运行引导。
- 优先级：P2。验收：首次启动引导可完成授权。

**G62 — 82 个测试文件 + perf/10k 站压测**
- 竞品：analytics/limiter/cache/portfolio/routes 等 82 文件，`tests/perf/portfolio-10k.test.ts`。
- go_seo：`tests/contract`、`tests/integration`、`tests/ui`，`scripts/check-all.sh` 跑 gofmt/vet/build/test；未有限流器/组合聚合单测（因为模块不存在）。
- 建议：随 G08/G11/G12 新增 `tests/integration/gsc_limiter_test.go`、`gsc_history_test.go`、`portfolio_10k_test.go`（规模按本机可调）。
- 优先级：P1。验收：`go test ./tests/integration -run 'TestGSCLimiter|TestGSCHistory'` 通过。

---

## 2. crawlseo（逐项 68 条）

### 2.1 队列去重、去惊群、租约（C01–C14）

**C01 — Job.type 注册在 handlers**
- 竞品：`Job.type` 由 handler 注册表约束。
- go_seo：`automation.Workflow.ID`（`automation/service.go:31-40`）白名单 `lookupWorkflow`（258-265），但 PG `jobs` 无 type 字段。
- 建议：新增 `job_type` 列 + handler 注册校验。落点：`migrations/0006_gsc_projects.sql`、`internal/store/jobs.go`。
- 优先级：P2。验收：未知 type 入队失败。

**C02 — source = manual/mcp/schedule/chain/site-added**
- 竞品：Job.source 区分触发来源。
- go_seo：`automation.Trigger` 只有 manual/scheduled（`automation/tasks.go:37-42`）。
- 建议：扩展枚举 `mcp/chain/site_added`。落点：`internal/automation/tasks.go:34-42`。
- 优先级：P2。验收：各入口写入正确 source。

**C03 — priority 字段**
- 竞品：Job.priority。
- go_seo：`ClaimInScope` 只按 `created_at` 排序（`store/jobs.go:88`）。
- 建议：`job_nodes.priority INT DEFAULT 0`，ORDER BY priority DESC, created_at。
- 优先级：P2。验收：高优先级先领取。

**C04 — activeKey = `<type>:<siteId>` 唯一约束**
- 竞品：数据库唯一索引保证同站同类同时只有一个任务。
- go_seo：无 activeKey；`scheduled_job_runs` 只防同周期重复（`service/scheduler.go:251+`）；同站手动重复运行会并发生成两个 `automation.Task`（`automation/service.go:125-149`）。
- 建议：新增 `active_key TEXT` + `UNIQUE INDEX ... WHERE status IN ('queued','running')`；入队冲突返回“已有运行中任务”。落点：`automation_tasks` 或 PG `jobs`。
- 优先级：P0。验收：并发 Start 两次只有一个 task。

**C05 — SELECT ... FOR UPDATE SKIP LOCKED**
- 竞品：`claimJobs()`。
- go_seo：PG 侧已有（`store/jobs.go:71-113`），SQLite 侧无（单连接串行 `localdb/db.go:31`）。
- 建议：保留 PG；SQLite 路径用 `BEGIN IMMEDIATE` + 条件 UPDATE 表达同语义（若启用多进程）。
- 优先级：P1。验收：`TestConcurrentClaim` 已有 PG 测试，补 SQLite 版。

**C06 — fencing token lockedBy**
- 竞品：`(id, lockedBy, status='RUNNING')` 做状态变更 fencing。
- go_seo：PG 用 version CAS（`store/jobs.go:113-137`）+ worker 字段（99）；等价更强。
- 建议：保留；文档说明 version 即 fencing token。
- 优先级：P3。验收：旧 worker 的 CAS 失败。

**C07 — lockedAt / heartbeatAt / JOB_STALE_SECONDS=180**
- 竞品：心跳超时 180s 回收。
- go_seo：`job_nodes.lease_until = now()+30s`（`store/jobs.go:99`），无 heartbeatAt；`automation/heartbeat.go` 是调度器进程心跳（90s 在 `ui/scheduler_control.go:31`），不是任务心跳。
- 建议：新增 `heartbeat_at`，worker 定期续约；`lease_until` 到期重新领取。若采用 180s，需明确与 30s lease 的关系。
- 优先级：P1。验收：心跳停止后 180s 内任务可回收且不重复执行付费动作。

**C08 — 退避 1/5/25 分钟，上限 1h，±20% jitter**
- 竞品：固定序列 + jitter。
- go_seo：`automation` 任务失败即 failed（不算 attempt），无 retry；`store.RetryToolCallInScope` 只对外部写调用；`research.Poll` 无限免费轮询但无退避。
- 建议：新增 `internal/gsc/backoff.go`（通用），序列 [1m,5m,25m,60m]，jitter ±20%，仅 retryable 错误使用。
- 优先级：P1。验收：确定性随机下退避序列正确。

**C09 — SHORT/LONG 任务分级**
- 竞品：Serverless cron 只跑 SHORT（maxDuration=300 会截断大站）。
- go_seo：无分级；`automation.run` 固定 `context.WithTimeout(2*time.Minute)`（`automation/service.go:158`），大站 crawl 会被截断。
- 建议：新增 `TaskClass` 与按类超时（LONG 30min，对应 crawl 默认总时长）；桌面/常驻 worker 跑全部。
- 优先级：P1。验收：`performance-health` 与 crawl 不被 2 分钟截断。

**C10 — SIGTERM 让 sync 完成（25s 宽限）、crawl 放回队列**
- 竞品：优雅退出策略。
- go_seo：`automation.StopScheduler()` 存在（`ui/scheduler_control.go`），但没有 SIGTERM handler 与在途任务放回。
- 建议：`cmd/desktop`/`cmd/service` 加 signal.NotifyContext，25s drain，未完成任务置 queued。
- 优先级：P1。验收：SIGTERM 后重启无正在运行任务残留。

**C11 — errorCode: REAUTH_REQUIRED / QUOTA_EXCEEDED / INTERRUPTED**
- 竞品：显式错误分类。
- go_seo：`providers` 有 auth_expired/rate_limited；`service.accounts.go:33` 有 quota_exceeded；`seoteam` 有 interrupted（`seoteam/store.go:66`）。但 `automation.Task.Error` 是字符串（`automation/tasks.go:74`），无结构化 code。
- 建议：Task 增加 `ErrorCode string`；错误分类函数统一映射。
- 优先级：P1。验收：401 任务写 auth_expired。

**C12 — scheduler firstRunOffsetMs = sha256(type:siteId)[:6] 取模**
- 竞品：按站点稳定哈希错峰。
- go_seo：`periodAt` 按日历日/周去重（`service/scheduler.go:207-247`），多站点同 hour:minute 会同时触发；无错峰。
- 建议：在 `UpsertSchedule` 时给每站点加确定性偏移（0..slackMs），`slackMs = min(2h, interval/10)`。落点：`internal/service/scheduler.go:207-247`。
- 优先级：P0。验收：100 站点首次触发时间分散在 2h 窗口。

**C13 — slackMs 最多 2h 且不超过间隔 1/10**
- 竞品：防惊群参数。
- go_seo：无。
- 建议：随 C12 实现，常量 `maxSlack=2h`、`slackFactor=0.1`。
- 优先级：P0。验收：边界测试。

**C14 — 多进程抢调度权：SchedulerState 条件 updateMany 每 10 分钟**
- 竞品：一个进程拿到调度权。
- go_seo：靠 `scheduled_job_runs` 唯一键去重（可多进程同时 Tick 但只跑一次）；无单点调度者。
- 建议：保留现有去重，若需降低 DB 压力再加 lease。明确不做单点。
- 优先级：P3。验收：并发 Tick 只产生一条 run（已有测试）。

### 2.2 GSC 同步与日期规范（C15–C24）

**C15 — GSC 逐行落库 Keyword/Page**
- 竞品：`gsc-sync.ts:95-173` 每行 `db.keyword.upsert()`。
- go_seo：PG `gsc_rows` 表存在（`0002`），但报告热路径不写入；本地 SQLite 无 keyword/page 表。
- 建议：新增批量 UPSERT 路径（不要逐行），用 `COPY` 或多值 `INSERT ... ON CONFLICT`。
- 优先级：P1。验收：25000 行一次事务写入 < 秒级。

**C16 — `(siteId, query, date)` 唯一键**
- 竞品：唯一键防重复行。
- go_seo：`gsc_rows` 只有 `collection_id,row_index` 索引，无业务唯一键；`SearchAnalyticsRow` 维度可变。
- 建议：新增 `gsc_daily_unique (workspace_id,site_id,search_type,date,query,page,country,device)` 部分/完整唯一键。落点：新迁移。
- 优先级：P0。验收：重复同步不产生重复行。

**C17 — GSC_LAG_DAYS=3，getDateRange(28) = 今天−30..今天−3**
- 竞品：`lib/date-utils.ts`。
- go_seo：`FinalDataLagDays = 4`（`provider.go:215`），`FinalDateRange` 取 LA 当地日期减 4 天再取 days 窗口（`provider.go:220-238`）。
- 建议：保留 4 天（更保守），但把常量暴露到 UI/文档，避免用户以为漏数据。
- 优先级：P2。验收：日期显示包含“GSC 通常滞后 2–4 天”。

**C18 — 严格 `YYYY-MM-DD → UTC 午夜`，拒绝 2026-02-30**
- 竞品：`gsc-date.ts` + 修复脚本。
- go_seo：`ParseISODate` 用 `time.Parse` + 回格式化校验（`provider.go:164-172`），拒绝非法日期。
- 建议：保留，并把它用于所有 GSC 查询参数入口（当前 `WalkSearchDetail.Validate` 用 `ResolveRange`，已覆盖）。
- 优先级：P3。验收：现有测试已覆盖。

**C19 — fetchSearchAnalytics 维度五元组 + 25000 分页**
- 竞品：默认 `["query","page","date","device","country"]`，startRow 循环。
- go_seo：`fetchSearch` 支持任意 dimensions、默认 `["query","page"]`（`gsc.go:262-270`）、分页 25000（`gsc.go:284-330`）。
- 建议：保留；但补“五元组组合”走 G08 紧凑序列的专用入口。
- 优先级：P1。验收：五维查询返回完整字段。

**C20 — fetchPageAnalytics 单次 25000 不分页**
- 竞品：`["page","date"]` 单次。
- go_seo：`fetchSearch` 统一分页逻辑，不区分 page analytics。
- 建议：不做特例，统一分页更稳。明确不做。
- 优先级：P3。验收：无回归。

**C21 — URL Inspection 实时调用、结果不入库**
- 竞品：`url-inspection-client.ts`。
- go_seo：`fetchInspection` 返回 Raw（`gsc.go:440-501`），`dashboard.InspectURL` 解析（`dashboard/inspect.go:48-77`），无落盘。
- 建议：保留；但按 G02/go_seo 口径，可增加可选证据 artifact（只存 hash+raw，不存 token）。
- 优先级：P2。验收：默认不落盘。

**C22 — 429 抛 UrlInspectionError**
- 竞品：429 → 专用错误。
- go_seo：`ClassifyHTTPError(429)` → CodeRateLimited（`provider.go:274`），统一错误。
- 建议：保留统一码，UI 展示为“URL Inspection 限流”。
- 优先级：P3。验收：错误码测试。

**C23 — Bing 20s 超时 / Date(ms) / 周五聚合**
- 竞品：`bing-client.ts`。
- go_seo：`bing.go` 有独立 HTTP 客户端（`internal/providers/bing/bing.go`），超时/日期处理需核查；Bing 数据通过 `bingAdapter` 转 GSCData（`production.go:268-307`），无周聚合。
- 建议：统一 HTTP 超时 20s，并新增 `bing_weekly` 视图（weekEnding=周五）。
- 优先级：P2。验收：Bing 日期解析测试。

**C24 — 出站域名白名单 + 测试约束**
- 竞品：`outbound-hosts.json`，测试禁止新主机。
- go_seo：无白名单；`netproxy.Proxy` 是代理而非白名单（`crawl/fetch.go:267`）。
- 建议：新增 `internal/netproxy/allowed_hosts.go` + 测试扫描 literal host。
- 优先级：P1。验收：新增未登记主机导致测试失败。

### 2.3 缓存/配额/错误分类（C25–C36）

**C25 — 无 Redis/TTL cache；API `Cache-Control: no-store`**
- 竞品：所有派生计算本地查询；统一 no-store。
- go_seo：有 `datacache` SQLite KV（`datacache.go`），与竞品相反。
- 建议：保留自身缓存能力，但对 REST/MCP 结果显式 no-store（避免外部 CDN 缓存用户数据）。
- 优先级：P2。验收：HTTP 头包含 no-store。

**C26 — GSC/Bing 24h、crawl/vitals 7d 调度频率**
- 竞品：`lib/jobs/config.ts`。
- go_seo：`scheduled_jobs` 无 kind→默认频率映射；`automation.Schedule.Frequency` 有 daily/weekly/monthly（`automation/tasks.go:87`）。
- 建议：在 ` automation.Workflows()` 元数据声明默认频率；UI 新建计划时预填。
- 优先级：P2。验收：新建 GSC 同步默认 daily。

**C27 — SCHEDULER_ENABLED=false / 间隔 0 即关**
- 竞品：总开关。
- go_seo：`Scheduler.Tick` 无站点时返回 `CodeServicePaused`（`scheduler.go:258-268`）；`automation.Schedule.Enabled` 有逐条开关。
- 建议：增加全局开关配置项。
- 优先级：P2。验收：关闭后 Tick 无副作用。

**C28 — 用户按 1/3/7/14/28 天覆盖，服务器关掉的类型不能开**
- 竞品：`UserSettings`。
- go_seo：`overviewDayOptions = [7,28,90]`（`ui/overview.go:19`），报告 days 由契约决定（1..548）；无“类型禁用”检查。
- 建议：在 UI 保存计划时校验全局禁用类型。
- 优先级：P2。验收：禁用类型无法启用。

**C29 — PageSpeed 配额耗尽立即 break 剩余页面**
- 竞品：`vitals-sync.ts:71-78`。
- go_seo：`performance.Performance` 单次调用（`reports/deps.go:117`），无批量循环；`performance/crux.go` 有 field fallback。
- 建议：新增批量健康工作流时加入“配额耗尽即停”回路。
- 优先级：P2。验收：模拟 429 后不再请求后续页面。

**C30 — QUOTA_EXCEEDED 标 permanent 不重试**
- 竞品：`handlers.ts:144-149`。
- go_seo：`CodeRateLimited` 标 retryable=true（`provider.go:274`）——与“配额当天不恢复”语义冲突。
- 建议：区分 `rate_limited`（短时限流，可重试）与 `quota_exceeded`（当日配额，永久）；`ClassifyHTTPError` 对 429 根据 Retry-After 大小判定。落点：`internal/providers/provider.go:251-281`。
- 优先级：P0。验收：Retry-After ≥1h 标 quota_exceeded/retryable=false。

**C31 — 错误二分：网络抖动重试 vs 授权过期/缺 key/配额耗尽立即失败**
- 竞品：错误分类核心。
- go_seo：`ClassifyNetworkError`（`provider.go:283-304`）已把 timeout/unavailable 标 retryable；授权/权限/参数不可重试。
- 建议：保留，并把分类结果写入任务 errorCode（C11）。
- 优先级：P1。验收：错误码矩阵测试。

**C32 — API_RATE_LIMIT_PER_MINUTE=60，/api/v1 与 /mcp 共享计数**
- 竞品：进程内固定窗口，路由器 countRequest:false 避免双计。
- go_seo：无入站 HTTP 限流；MCP stdio 无鉴权。
- 建议：随 REST API（G49）加进程内固定窗口，60/min。
- 优先级：P2。验收：第 61 次调用被拒。

**C33 — 超 10000 key 时 prune**
- 竞品：限流计数器清理。
- go_seo：无。
- 建议：限流器加定期 prune（5 分钟）。
- 优先级：P2。验收：内存不无限增长。

**C34 — AES-256-GCM 加密 token，prefix `enc:v1:`**
- 竞品：`token-store.ts:87-110`，并用 `NEXTAUTH_SECRET` 作密钥，变更需重登。
- go_seo：token 文件 0600 明文（`localcfg.go:228-260`），BYOK 用 `env:`/`file:` 引用（`oauth.go:221-239`）。
- 建议：新增 `internal/crypto/secret.go`：`enc:v1:` + AES-256-GCM + 密钥来自系统密钥环/受控文件；先迁移 token 文件，再迁移 provider secrets。
- 优先级：P0。验收：磁盘无明文 access_token；错误密钥解不开且明确报错。

**C35 — ApiKey 同时兼容 username/password 与单 key**
- 竞品：`ApiKey.encryptedLogin/encryptedPassword`、`@@unique([userId,provider])`。
- go_seo：`providers/*/config.go`、`aicfg.Profile` 用 Key 字段，无统一加密结构。
- 建议：统一 `credential_ref` + 加密 blob 表，按 provider 区分。
- 优先级：P1。验收：两种形态都能被解析。

**C36 — AccessKey 只存 SHA-256 + prefix + lastUsedAt**
- 竞品：`AccessKey` 表。
- go_seo：IndexNow key 存 sha256（`indexing/keys.go:36`），无通用 access key。
- 建议：与 G50 合并实现。
- 优先级：P2。验收：同 G50。

### 2.4 爬虫、SSRF、noindex、CSV（C37–C52）

**C37 — 默认 2000 页上限**
- 竞品：crawler 默认 maxPages=2000。
- go_seo：`crawlDefaultMaxPages = 20`（`crawl/fetch.go:43`）。
- 建议：保留保守默认；提供显式 maxPages 到 2000。
- 优先级：P2。验收：参数上限测试。

**C38 — 批量 15 页、批间隔 100ms、单请求 12s、重定向 5、body 10MB、总时长 30min**
- 竞品：爬虫常量。
- go_seo：并发 4、请求 10s、重定向 10、body 5MB、无总时长（`crawl/fetch.go:42-50`）。
- 建议：把“批间隔 100ms/总时长 30min”作为可选参数；保留自身更严格的 5MB。
- 优先级：P2。验收：超时后返回 partial。

**C39 — 进度每 5 秒落库**
- 竞品：Crawl.lastProgressAt 心跳。
- go_seo：`CrawlResult` 内存返回（`crawl/queue.go:13-25`），无持久进度。
- 建议：长任务场景写 `crawl_runs.progress_json` 每 5s。落点：新表 + `automation` 工作流。
- 优先级：P2。验收：中断后能看进度。

**C40 — 16 类 issue enum + severity 三档 + details JSON**
- 竞品：`CrawlIssue.type` 16 值 enum。
- go_seo：`RuleFinding` 有 ID/Category/Severity(high/medium/low)/Title/Detail（`crawl/fetch.go:126-138`），`evaluateRules` 生成（`fetch.go:485-495`），规则集中在 `crawl/rules.go`。
- 建议：保留自身结构；补一张规则 ID 清单到文档（crawler-rules 报告已有）。
- 优先级：P2。验收：报告列出全部规则 ID。

**C41 — contentScore 0–100 + SHA-256 contentHash**
- 竞品：`AuditPage`。
- go_seo：`parsedPage` 有 wordCount/textSample（`crawl/parse.go:25-27`），无 contentScore/contentHash 字段。
- 建议：新增 `ContentScore` 与 `SHA-256(body)`，作为证据而非评分承诺。落点：`PageEvidence`。
- 优先级：P2。验收：相同 HTML 得到相同 hash。

**C42 — healthScore**
- 竞品：Crawl.healthScore。
- go_seo：`dashboard.Health`（0–100，grade）是首页健康分（`dashboard.go:62-68,289-331`），不是 crawl 健康分。
- 建议：新增站点技术健康分，复用 penalize 模式，明确非官方指标。
- 优先级：P2。验收：输出标注“启发式”。

**C43 — noindex,follow 仍跟随链接但排除评分**
- 竞品：`isAudited()`、`noindex.ts`。
- go_seo：`evaluateMetaRobots` 识别 noindex/nofollow（`crawl/rules.go:20-58`），但 queue 的链接展开只看 `Internal` 且未检查 `Nofollow`（`crawl/queue.go:138-152`）；`isAudited` 不存在。
- 建议：新增 `isAudited(page)`：noindex 页不进评分但链接仍入队；nofollow 链接不入队（或标记）。落点：`internal/crawl/queue.go:135-152`。
- 优先级：P1。验收：`TestNoindexFollowStillCrawlsLinks`。

**C44 — RFC 9309 robots + 重定向目标也检查**
- 竞品：按 host 独立检查、重定向目标也检查。
- go_seo：robots 只对初始 target 检查（`crawl/fetch.go:340-360`），跟随重定向时不再查目标 host。
- 建议：每跳重定向到新 host 时重新 `robots.lookup`。
- 优先级：P1。验收：跨 host 重定向到 Disallow 路径被跳过。

**C45 — 429/5xx 超时跳过 host**
- 竞品：robots 429/5xx 处理。
- go_seo：429/5xx → `Deferred=true` 并跳过该 URL（`robots.go:123-126`、`fetch.go:346-350`），但不会“跳过整个 host 一段时间”。
- 建议：在 hostLimiter 增加 `cooldownUntil`，deferred 时设置（如 5min）。
- 优先级：P2。验收：同 host 后续请求在冷却期内直接 skip。

**C46 — SSRF：BlockList 14 个 IPv4 + 16 个 IPv6 保留网段**
- 竞品：枚举保留网段。
- go_seo：无。`crawlParseURL` 只校验 scheme/host（`fetch.go:282-295`）。
- 建议：新增 `internal/crawl/ssrf.go`：解析 host → LookupIP → 逐 IP 检查 `IsPrivate/IsLoopback/IsLinkLocal/IsMulticast/IsUnspecified` + 6to4/Teredo/NAT64 判定；在 `http.Transport.DialContext` 用 `net.Dialer.Control` 对实际连接 IP 再校验（防 DNS rebinding）。
- 优先级：P0。验收：`http://127.0.0.1`、`[::1]`、`169.254.169.254`、DNS rebinding 测试全部拒绝。

**C47 — pinnedLookup：DNS 解析与连接使用同一结果**
- 竞品：防 rebinding。
- go_seo：无。
- 建议：随 C46 在 DialContext 使用解析出的 IP 直接 dial，`ServerName` 保持原 host。
- 优先级：P0。验收：rebinding fixture 测试。

**C48 — HTML5 三种引号属性解析**
- 竞品：正则处理属性引号。
- go_seo：`golang.org/x/net/html` 真解析（`parse.go:4,45-46`），天然支持。
- 建议：保留。优先级：P3。验收：现有解析测试。

**C49 — CSV 注入防护：`=+-@` 开头加前缀**
- 竞品：`lib/seo-opportunities.ts:251-274`。
- go_seo：全仓无 `encoding/csv` 使用；无导出实现（`rg` 仅命中 catalog_data.json）。
- 建议：新增 `internal/export/csv.go`，对公式前缀 `= + - @ \t \r` 加 `'` 或制表符转义；用 `encoding/csv` 写 RFC 4180。
- 优先级：P0（一旦实现导出就是安全底线）。验收：`=SUM(...)` 导出后不以公式执行。

**C50 — 统一 User-Agent**
- 竞品：所有请求统一 UA。
- go_seo：`crawlUserAgent = "GoSeoBot/0.1 ..."`（`fetch.go:49`），每请求设置（`fetch.go:380`），可覆盖。
- 建议：保留；补联系方式 URL 为真实地址。
- 优先级：P2。验收：请求头断言。

**C51 — 条件 GET（If-None-Match / If-Modified-Since）**
- 竞品：fc 的 fetch 层，crawlseo 文档未强调。
- go_seo：crawl fetch 无条件 GET（`fetch.go:373-381`）。
- 建议：随 sitemap/页面抓取增加 ETag/Last-Modified 列与 304 处理。
- 优先级：P2。验收：304 不重抓正文。

**C52 — 每 host 最小间隔与冷却**
- 竞品：见 fc；crawlseo 用 Crawl-delay。
- go_seo：`hostLimiter.wait()` 串行化同 host（`fetch.go:189-253`），delay 上限 10s。
- 建议：保留，并与 C45 冷却合并。
- 优先级：P2。验收：同 host 两次请求间隔 ≥ delay。

### 2.5 第三方 API、MCP、告警（C53–C68）

**C53 — DataForSEO HTTP Basic + status_code==20000 + limit 50**
- 竞品：`dataforseo/client.ts`。
- go_seo：`internal/providers/dataforseo/client.go` 实现 Basic 与状态检查（`actions.go` 使用），limit 由动作决定。
- 建议：保留；把 20000 常量集中。
- 优先级：P3。验收：状态码非 20000 返回 provider error。

**C54 — Google Autocomplete 免费兜底**
- 竞品：`autocomplete.ts`。
- go_seo：research keyword_ideas 依赖供应商，无免费兜底。
- 建议：新增 `keyword_ideas_autocomplete` 动作（无 key，标注来源）。
- 优先级：P2。验收：无凭据时仍给出建议并标 source。

**C55 — PageSpeed 优先用户 key，回退服务端 key**
- 竞品：GOOGLE_PAGESPEED_KEY。
- go_seo：`performance` 实现需核查；`production.go:61-89` 只接 GSC/GA4/Bing 的 env。
- 建议：增加 `SEO_PAGESPEED_KEY` 与 UI 覆盖。
- 优先级：P2。验收：用户 key 优先。

**C56 — 6 类告警 + 4 channel + config Json + lastFired 每日去重**
- 竞品：`Alert` 表。
- go_seo：`internal/ui/alerts.go` 有告警展示；`notify.Client` 发送渠道 3 类（webhook/telegram/email），无规则引擎表与 lastFired 去重。
- 建议：新增 `alerts` 表（type/channel/config/last_fired），复用 `notify.Client`。落点：`migrations/0006_gsc_projects.sql` + `internal/automation/`。
- 优先级：P1。验收：同日同规则只发一次。

**C57 — webhook HMAC `<timestamp>.<raw body>` + timingSafeEqual + 5 分钟时窗**
- 竞品：完整协议。
- go_seo：`notify/notify.go:80-85` 只对 raw body 做 HMAC，无 timestamp、无常量时间比较、无时窗（这是出站签名，竞品描述偏入站校验；作为“接收侧协议”缺失）。
- 建议：若提供 REST/MCP HTTP 入站，按该协议实现校验；出站也加 timestamp 头便于接收方校验。落点：`internal/notify/notify.go`、`cmd/service`。
- 优先级：P1。验收：`hmac.Equal` 用常量时间，过期签名被拒。

**C58 — delivery id 幂等 + 私网地址阻断**
- 竞品：webhook 交付。
- go_seo：无 delivery id；`notify.sendWebhook` 直接请求配置 URL（可能指向私网）。
- 建议：生成 delivery id（UUID）存 outbox；SSRF 校验 webhook URL。
- 优先级：P1。验收：私网 webhook 被拒。

**C59 — 14 个 MCP 工具全 readOnlyHint，不直连 DB，走 /api/v1**
- 竞品：`packages/mcp`。
- go_seo：MCP 15 工具经 Dispatcher（`mcp/server.go:69-78`），部分直接接报告服务（`report_handlers.go:28-45`），不直连 SQL；但无 readOnlyHint 字段。
- 建议：工具定义补 annotations.readOnlyHint，按工具分类；写工具单独标注。
- 优先级：P1。验收：`tools/list` 含 annotations。

**C60 — 三部署模式：Compose app/worker/db、手动、Vercel cron**
- 竞品：Dockerfile `--network=none npm run build`、非 root、自托管字体。
- go_seo：`.goreleaser.yaml` 产出单二进制；`build/release` 有 tarball/zip；无 worker 分离。
- 建议：保留单二进制；若加常驻 worker，提供独立命令而非容器拆分。
- 优先级：P2。验收：构建不访问网络（`go build` 缓存已就绪）。

**C61 — 文档陷阱以代码为准**
- 竞品：README:114 与 TESTING.md 过时。
- go_seo：`docs/verification.md` 汇总 implemented=220/planned=0/contract_pass=0/live_pass=0（`verification.md:5-13`），与代码实际一致；README 声称 T01–T12 已实现。
- 建议：保持“代码证据优先”，本清单即按此原则。
- 优先级：P3。验收：无。

**C62 — 101 测试文件 / 979 断言 / PGlite 并发领取**
- 竞品：CI 起真实 PG 只测 claim。
- go_seo：`tests/integration` 有 `TestConcurrentClaim`（`verification.md:20`）；数量级更小。
- 建议：补 C04/C12/C46/C49 的测试。
- 优先级：P1。验收：`scripts/check-all.sh` 通过。

**C63 — 迁移 17 个、ON DELETE CASCADE**
- 竞品：Prisma 迁移链。
- go_seo：`migrations/0001-0005` 有序 SQL，组合 FK ON DELETE CASCADE（`0001_core.sql`）。
- 建议：继续显式迁移，不用 try/except 式 ALTER。
- 优先级：P3。验收：迁移测试通过。

**C64 — UserSettings.crawlScheduleDays 可空**
- 竞品：null 表示用服务器默认。
- go_seo：`automation.Schedule` 是显式记录，无默认继承。
- 建议：计划创建时用工作流元数据填默认，用户覆盖。
- 优先级：P2。验收：null/缺省语义明确。

**C65 — mcpEnabled 默认 false**
- 竞品：用户设置。
- go_seo：MCP stdio 由命令启动，无开关。
- 建议：REST/MCP HTTP 暴露时增加显式开关。
- 优先级：P2。验收：默认关闭。

**C66 — 周数据 weekEnding 周五**
- 竞品：BingSearchWeekly。
- go_seo：无周快照表；`weekly.go` 是审计工作流。
- 建议：新增 `keyword_weekly(engine,site_id,week_ending,...)`。落点：新迁移。
- 优先级：P2。验收：周五对齐测试。

**C67 — rank tracking 保存关键词 + RankSnapshot**
- 竞品：`SavedKeyword`、`RankSnapshot`。
- go_seo：`rank_keywords`/`rank_checks` 表（`localdb/db.go:95-115`），`internal/rank/` 服务，等价。
- 建议：保留；补城市/local pack 字段（见 O22）。
- 优先级：P2。验收：现有 rank 测试。

**C68 — SEO 机会四项与 go_seo 报告映射**
- 竞品：striking/low CTR/decay/cannibalization 纯本地计算。
- go_seo：`quick-wins`、`ctr-underperformers`、`decaying-pages`、`cannibalisation` 均有处理器（`opportunities.go:3343-3358`）。
- 建议：保留，并在报告中标注“本地启发式，非 Google 官方判定”。
- 优先级：P3。验收：caveats 已输出。

---

## 3. OpenGSC（逐项 56 条）

### 3.1 searchType 隔离与三层指标表（O01–O12）

**O01 — DailyMetric 按 `(siteId,date,url,query,searchType)` 存**
- 竞品：`schema.prisma:639`。
- go_seo：`gsc_rows` 有 `search_type TEXT DEFAULT 'web'`（`0002_providers.sql`），但无唯一键；`reports.GSCRow.SearchType` 有字段但 `convertGSCDataset` 硬编码 `"web"`（`production.go:170`）。
- 建议：把 `query.SearchType` 实际写入 `GSCRow.SearchType`，并在存储层加复合唯一键。落点：`internal/reports/production.go:170`、`migrations/0006_gsc_projects.sql`。
- 优先级：P0。验收：image/discover 查询入库后 search_type 正确。

**O02 — searchType 五值 `web|discover|news|image|video`**
- 竞品：枚举。
- go_seo：无枚举，`type` 是任意非空字符串（`gsc.go:270-277`）。
- 建议：定义 `internal/gsc/searchtype.go` 枚举并校验；未知值显式报错。
- 优先级：P1。验收：`TestSearchTypeValidation`。

**O03 — 只有日期汇总行按类型分别同步**
- 竞品：读汇总必须按 type 过滤，否则 web 被算五遍。
- go_seo：报告层 `GSCQuery` 有 SearchType 字段（`reports/deps.go:31-41`），但适配器默认 `"web"`（`production.go:128-131`），无跨类型聚合保护。
- 建议：新增 `requireSearchType(ctx)` 约束；所有 `collections`/`gsc_rows` 查询强制带 type 条件。
- 优先级：P0。验收：空类型查询返回 invalid_input。

**O04 — 索引 `(siteId, searchType, date)`**
- 竞品：DailyMetric 索引。
- go_seo：`gsc_rows_collection_idx` 只有 collection_id,row_index。
- 建议：加索引 `(workspace_id,site_id,search_type,date)`。
- 优先级：P0。验收：EXPLAIN 使用索引。

**O05 — QueryPageDaily 28 天窗口、整体替换**
- 竞品：`schema.prisma:670`，服务 Related Intent。
- go_seo：无对应表；`research_runs`/`research_rows` 是研究数据，不是 GSC query×page 日表。
- 建议：新增 `gsc_query_page_daily`（细粒度短期）与替换策略。
- 优先级：P1。验收：28 天外行被清理。

**O06 — QueryDaily 长期、不含 page、impressions 精确**
- 竞品：`schema.prisma:692`。
- go_seo：`gsc_rows` 混存所有维度，无长期粗粒度表。
- 建议：新增 `gsc_query_daily`（长期）。
- 优先级：P1。验收：长于 16 月的历史可保留。

**O07 — posWeighted = Σ(position×impressions)，周期位置 = Σ/Σimpr**
- 竞品：不能对日 position 再平均。
- go_seo：`dashboard.totals()` 已按行加权（`dashboard.go:499-506`），`oppAggregateDecay` 也加权（`opportunities.go:2990-2997`）。
- 建议：抽公共函数，禁止对 `position` 直接求平均；静态检查/测试。
- 优先级：P0。验收：`TestWeightedPositionNotMeanOfMeans`。

**O08 — 三层表分工：细粒度短期 + 粗粒度长期 + 原始 payload**
- 竞品：QueryPageDaily/QueryDaily/KeywordMetricCache payload。
- go_seo：`collection_rows`/`gsc_rows`/`raw_artifacts` 三层已存在于 PG（`0002`），但报告层未使用；SQLite 侧 `research_runs.data_json` 存原始。
- 建议：把 PG 三层正式接入 GSC 同步（C15）；SQLite 侧另建紧凑层。
- 优先级：P1。验收：三层数据分别可查询。

**O09 — Site.queryHistoryFrom 回填游标**
- 竞品：`Site` 模型字段。
- go_seo：无站点级回填游标；`sites` 表只有 domain/site_key（`0001`）。
- 建议：新增 `sites.gsc_query_history_from DATE`、`sites.gsc_tail_days` 等列。
- 优先级：P1。验收：回填重启后从游标继续。

**O10 — lastGscSyncAt 只在 web 汇总成功后更新**
- 竞品：不用最新指标日期推断。
- go_seo：无该字段。
- 建议：新增 `last_sync_attempt_at`、`last_sync_success_at`、`data_through_date` 三字段（竞品文档第 7 节建议）。
- 优先级：P1。验收：指标日期滞后不导致 sync 失败判定。

**O11 — archivedAt 来自 sites.list 消失**
- 竞品：自动打标。
- go_seo：`gsc_sites.go` 有 ListProperties（`internal/providers/google/gsc_sites.go`），但无 archived 状态。
- 建议：同步属性列表时对比本地，消失的标 archived_at（不删除数据）。
- 优先级：P1。验收：消失站点仍可查历史。

**O12 — market 可空且 null 不等于美国**
- 竞品：Site.market。
- go_seo：研究动作 country 有默认值，需核查是否把空当 US。
- 建议：所有 country 字段保持 nullable，UI 显示“未指定”。
- 优先级：P2。验收：`TestCountryNullNotUS`。

### 3.2 同步分片与配额（O13–O24）

**O13 — 五步同步：汇总 → date×page → 90 天 query×page → date×query×page → 历史回填**
- 竞品：`gscSync.ts`。
- go_seo：`reports` 每次按报告维度单独请求（`production.go:110-151`），无分步同步。
- 建议：新增 `internal/gsc/sync.go`，实现五步编排，报告改为读同步结果。
- 优先级：P0。验收：一次同步产生五类数据，报告不再直连 API。

**O14 — HISTORY_DAYS=480**
- 竞品：约 16 个月。
- go_seo：报告 days 上限 548（`opportunities.go:1844`），但无历史回填。
- 建议：常量 `GSC_HISTORY_DAYS=480`；回填任务按游标推进。
- 优先级：P1。验收：480 天数据完整。

**O15 — TAIL_DAYS=7，每次同步重写尾巴**
- 竞品：GSC 会修订最近 3 天。
- go_seo：无。
- 建议：同步总是重写最近 7 天（upsert），避免修订丢失。
- 优先级：P0。验收：旧尾巴数据被更新而非追加重复。

**O16 — CHUNK_DAYS=30、CHUNKS_PER_SYNC=4**
- 竞品：每次最多 4 个 30 天回溯分片。
- go_seo：无。
- 建议：实现 `queryHistoryPlan()` 纯函数，返回本次分片窗口列表（可单测）。
- 优先级：P0。验收：给定 cursor 与 today 得到确定分片序列。

**O17 — 回填撞配额暂停数小时，尾巴照常刷新**
- 竞品：`QUERY_HISTORY_QUOTA_PAUSE_MS`。
- go_seo：无熔断时间字段。
- 建议：`sites.gsc_history_paused_until`，尾巴路径忽略该字段。
- 优先级：P1。验收：熔断期间不发送历史请求但仍刷新尾巴。

**O18 — withQuotaRetry 起步 20 秒**
- 竞品：只对配额错误重试，20s 起。
- go_seo：无重试；`ClassifyHTTPError` 只分类。
- 建议：与 G14 统一为 `DoWithRetry`，配额类起步 20s。
- 优先级：P0。验收：429 后等待 ≥20s。

**O19 — token 吊销等非配额错误直接上抛**
- 竞品：不重试 invalid_grant。
- go_seo：`CodeAuthExpired` retryable=false（`provider.go:269`），一致。
- 建议：保留。
- 优先级：P3。验收：现有分类测试。

**O20 — 引擎并发压到 3**
- 竞品：Bing/Yandex 组合视图并发 3。
- go_seo：`bingAdapter` 单请求；无组合视图。
- 建议：组合视图 worker 数固定 3。
- 优先级：P2。验收：并发计数 ≤3。

**O21 — fetchNonEmpty：HTTP 200 + 空 body 重试**
- 竞品：引擎限流时返回 200 空 body。
- go_seo：`GSC.postJSON` 空 body → json.Unmarshal 失败 → CodeUnavailable（`gsc.go:434-436`）；Bing 需核查。
- 建议：新增 `ReadNonEmpty` 包装，空/空白 body 视为可重试。
- 优先级：P1。验收：200 空 body 触发重试。

**O22 — sticky merge：失败时保留旧 snapshot**
- 竞品：宁可显示旧数据不显示空。
- go_seo：`LocalDataCache` 失败时显示缓存并提示（`ui/overview.go:119-126`），等价于 sticky；但无“新旧 merge”逻辑。
- 建议：组合视图实现 sticky merge（字段级保留旧值并标 stale），趋势图采用、实时指标采用 pending。
- 优先级：P1。验收：一次引擎失败不清空卡片。

**O23 — EnginePortfolioCache (userId,engine,period)**
- 竞品：组合缓存。
- go_seo：`api_cache` key 是字符串（`live_cache.go:111-114`），无 engine 维度。
- 建议：key 加 engine/period。落点：`internal/ui/live_cache.go`。
- 优先级：P2。验收：不同 engine 不混缓存。

**O24 — 缓存 → 转售 API → live 三层路由**
- 竞品：`docs/METRICS.md` 付费指标。
- go_seo：`research.Service.Execute` 是缓存 → 预留 → provider（`tasks.go:196-238`），无“转售 API”层（也不需要）。
- 建议：明确不做转售层；保留缓存→预留→live。
- 优先级：P3。验收：文档说明。

### 3.3 配额账本、备份、架构排除（O25–O40）

**O25 — InspectionQuota 按 property × 洛杉矶日期记 used/auto/errors/exhaustedAt**
- 竞品：`schema.prisma:2463`。
- go_seo：`service.Quota` 按 (workspace,site,kind,day)（`sync.go:220-354`），无 account/property 维度、无 exhaustedAt。
- 建议：扩展 key 到 (connection_id, property, LA date)，增加 `exhausted_at`。
- 优先级：P0。验收：2000/账号/日硬配额被本地账本守住。

**O26 — 配额超额显式失败且不推进计数**
- 竞品：熔断。
- go_seo：`consume()` 的 UPDATE 带 `used+n <= limit`（`sync.go:289-294`），超额不更新。
- 建议：保留，补 exhaustedAt 写入。
- 优先级：P1。验收：超额时 used 不变。

**O27 — DrCache TTL 7 天**
- 竞品：DR 徽章缓存。
- go_seo：`research_cache` 有 expires_at（`0004`），TTL 由动作设置。
- 建议：为 ahrefs DR/外链类动作设 7 天 TTL。
- 优先级：P2。验收：缓存命中不计费。

**O28 — KeywordMetricCache 主键 keyword+country+provider，payload 存原始 JSON**
- 竞品：供应商加字段免迁移。
- go_seo：`research_cache.cache_key` 由 `CacheKey(norm)` 生成（`research/tasks.go:212`），payload JSONB（`0004`）。
- 建议：保留；确保 key 递归排序（见 G19 的 stableKey）。
- 优先级：P1。验收：参数顺序不同命中同一缓存。

**O29 — reserve-then-reconcile 额度记账**
- 竞品：调用前预留、调用后按真实消耗对账。
- go_seo：`reserve()` + `finish()`（`research/tasks.go:232,238`）+ `budget_reservations`（`0004`）。
- 建议：保留，补“失败释放”边界测试。
- 优先级：P1。验收：provider 报错时 reservation 状态 released。

**O30 — heartbeatAt：20 分钟无心跳标 interrupted/error**
- 竞品：进程内 fire-and-forget 任务。
- go_seo：`automation_tasks` 无 heartbeat；`seoteam` 有 interrupted（`seoteam/store.go:66`）；`service.LongTasks.ResumePaidTask` 免费轮询（`sync.go:366-374`）。
- 建议：长任务加 heartbeat_at + 20min 超时标 interrupted，不自动重放付费动作。
- 优先级：P0。验收：超时后状态 interrupted 且无新 provider 调用。

**O31 — 不自动重放付费任务（避免重复计费）**
- 竞品：明确写在 UI 文案。
- go_seo：`store.RetryToolCallInScope` 拒绝 unknown（`store/jobs.go:192-208`），`Poll` 不计费（`research/tasks.go:244-270`）。
- 建议：保留并把文案写到 UI（`ui/ai_run_views.go:69` 已有 interrupted 文案）。
- 优先级：P3。验收：文案存在。

**O32 — VACUUM INTO + integrity_check**
- 竞品：备份一致性顺序。
- go_seo：`docs/operations.md:3-5` 只列“标准备份至少覆盖”三行，无可执行步骤。
- 建议：新增 `scripts/backup-sqlite.sh`：`VACUUM INTO` → `PRAGMA integrity_check` → gzip → 可选 AES-256-CBC/PBKDF2-SHA256 200000 → SFTP（host key pinning）→ 保留 1–90 天。
- 优先级：P1。验收：恢复演练脚本可跑通。

**O33 — PBKDF2-SHA256 200000 次迭代**
- 竞品：备份加密参数。
- go_seo：无。
- 建议：随 O32。
- 优先级：P2。验收：加密备份能被解密且校验 hash。

**O34 — SFTP host key pinning + 1–90 天保留**
- 竞品：运维细节。
- go_seo：无。
- 建议：随 O32；密钥从受控引用读。
- 优先级：P2。验收：错误 host key 时备份失败。

**O35 — 单进程 fire-and-forget / setInterval，重启丢任务**
- 竞品：反面案例。
- go_seo：`automation.Service.start` 用裸 goroutine（`automation/service.go:147`），`RunDue` 触发后也是 goroutine（303）；重启丢在途。
- 建议：改为持久化任务 + 恢复策略（C07/C10/O30）。
- 优先级：P0。验收：重启后 queued 任务继续，running 任务核对状态。

**O36 — AI SEO Content Suite 7 家 LLM + Private Indexer Network cloaking**
- 竞品：高风险模块，明确违反搜索引擎指南。
- go_seo：无，且产品文档排除写操作滥用。
- 建议：明确不做。
- 优先级：P3。验收：无相关代码/依赖。

**O37 — 单工作区 + viewer/editor/admin 角色**
- 竞品：邮箱密码成员。
- go_seo：无多用户；RLS 按 workspace/site 隔离（`0001`）。
- 建议：桌面单机保持单用户；REST 服务若开放再加角色。明确不做（当前范围）。
- 优先级：P3。验收：文档声明。

**O38 — 8 种语言界面**
- 竞品：含 zh。
- go_seo：中文单语（`ui/*.go` 全中文文案）。
- 建议：保留中文一致性，不做多语。
- 优先级：P3。验收：无 i18n 依赖。

**O39 — 170 个测试目标但正文未验证**
- 竞品：只陈述 package.json 事实。
- go_seo：本清单要求所有新增机制配测试（见各条验收）。
- 建议：不把“测试数量”当通过标准，按行为验收。
- 优先级：P3。验收：CI 通过。

**O40 — 3m/6m/12m/16m 快速区间**
- 竞品：仪表盘。
- go_seo：首页 7/28/90（`ui/overview.go:19`），报告 days 1..548。
- 建议：首页增加 180/365/480 档（依赖 G08 序列）。
- 优先级：P2。验收：切换区间不发新 GSC 请求。

### 3.4 分析、Rank、部署（O41–O56）

**O41 — Striking Distance 4–20**
- 竞品：原生分析。
- go_seo：10–20（见 G33）。
- 建议：保持上游口径，文档对照。
- 优先级：P2。验收：同 G33。

**O42 — Cannibalization 两种模式：精确查询 + Related Intent**
- 竞品：OpenGSC 特有。
- go_seo：`cannibalisation` 只有精确 query 分组（`opportunities.go:2159+`）。
- 建议：新增 `related_intent` 模式，依赖 QueryPageDaily（O05）与 query 相似度。
- 优先级：P2。验收：两种模式输出 mode 字段。

**O43 — Content Decay 热力图**
- 竞品：原生分析 UI。
- go_seo：有 decaying-pages 报告（`opportunities.go:3172+`），无热力图。
- 建议：在站点详情增加按周×页的热力表。
- 优先级：P2。验收：热力图数据来自报告行。

**O44 — CTR Benchmark**
- 竞品：四项原生分析之一。
- go_seo：`ctr-underperformers`（`opportunities.go:1436+`）有更稳健曲线。
- 建议：保留。优先级：P3。验收：已有报告测试。

**O45 — GA4 + Microsoft Clarity**
- 竞品：其他数据源。
- go_seo：GA4 已接（`providers/google/ga4.go`），Clarity 无。
- 建议：Clarity 作为可选 provider，按 `Provider` 接口实现。
- 优先级：P3。验收：依赖缺失时标 dependency_missing。

**O46 — Rank Tracker：Serper/DataForSEO/ScrapingRobot，城市坐标 + local pack**
- 竞品：三 provider。
- go_seo：`internal/rank/dataforseo.go` 单 provider；`rank_keywords` 有 country/device 但无 city/local pack。
- 建议：新增 city/coordinates/local_pack 字段与 Serper provider。
- 优先级：P2。验收：local pack 三态（cited/mentioned/absent 类似）可存。

**O47 — AEO Tracker 六路 + 三态判定**
- 竞品：ChatGPT/Perplexity/Claude/Grok/Gemini/AI Overviews。
- go_seo：`ai-referrals`（GA4）与 `ai-queries`（启发式，主报告 section），无六路逐条判定。
- 建议：新增 `aeo_tracker` 研究动作，三态字段明确“非 Google 官方数据”。
- 优先级：P2。验收：结果标 source/provider。

**O48 — 反向链接 + Ahrefs DR 徽章**
- 竞品：`backlinks/summary`。
- go_seo：research `backlinks` 动作 + ahrefs provider（`providers/ahrefs/actions.go`）。
- 建议：保留，DR 缓存 7 天（O27）。
- 优先级：P2。验收：缓存命中不计费。

**O49 — Site Audit 内置 BFS 爬虫**
- 竞品：内置。
- go_seo：`crawl.Crawl` 是 BFS（`crawl/queue.go:41-178`）。
- 建议：保留。优先级：P3。验收：现有测试。

**O50 — MCP `/api/mcp` Streamable HTTP**
- 竞品：HTTP MCP。
- go_seo：仅 stdio（`mcp/protocol.go:69`）。
- 建议：可选 HTTP 传输（G49 联动），保持同一 Dispatcher。
- 优先级：P2。验收：两种传输工具列表一致。

**O51 — 日报告警 + PWA 推送**
- 竞品：通知。
- go_seo：`notify.Client` webhook/telegram/email + outbox（`0001`）。
- 建议：保留；PWA 不做（桌面应用）。
- 优先级：P3。验收：通知测试。

**O52 — Chrome 侧边栏扩展 / 白标客户报告**
- 竞品：长尾模块。
- go_seo：无；产品文档排除浏览器扩展复制。
- 建议：明确不做。
- 优先级：P3。验收：文档边界。

**O53 — 一行安装脚本 + PM2/Nginx/Certbot/UFW**
- 竞品：`install.sh`，内存 <3GB 自动建 swap。
- go_seo：`docs/installation.md` + goreleaser 二进制。
- 建议：保留单二进制安装；若做服务版再补。
- 优先级：P3。验收：安装文档可执行。

**O54 — DATABASE_URL 必须绝对路径**
- 竞品：防相对路径歧义。
- go_seo：`localdb.Open(path)` 接受任意路径（`localdb/db.go:24`）。
- 建议：桌面相对路径允许（基于 MYGO_SEO_HOME），服务端要求绝对路径。
- 优先级：P2。验收：服务端启动校验。

**O55 — 隐私模糊**
- 竞品：仪表盘功能。
- go_seo：无（同 G45）。
- 建议：随 G45 实现。
- 优先级：P2。验收：同 G45。

**O56 — 多站点聚合 + 标签/置顶/隐藏/排序**
- 竞品：仪表盘。
- go_seo：站点列表有筛选/选择（`ui/shell.go:1233-1236`），无标签/置顶/隐藏持久化。
- 建议：新增 `site_prefs` 表（hidden/pinned/tag），批量操作跳过 hidden（gsc-hub 语义）。
- 优先级：P1。验收：隐藏站点不进入批量提交与组合视图。

---

## 4. gsc-bing-yandex-dashboard（逐项 54 条）

### 4.1 三引擎统一 engine 列（Y01–Y16）

**Y01 — `sites` 唯一键 `(engine, property_id)`**
- 竞品：`schema.ts`。
- go_seo：`sites` 唯一 `(workspace_id,site_key)`（`0001`），`provider_connections` 有 provider 字段（`0001`）但站点无 engine。
- 建议：新增 `sites.engine TEXT NOT NULL DEFAULT 'gsc'`，唯一键改 `(workspace_id,engine,property_id)` 或新增 `site_engines` 表。落点：`migrations/0006_gsc_projects.sql`。
- 优先级：P0。验收：同一域名可同时有 gsc/bing/yandex 三条站点记录且数据不混。

**Y02 — `metric_daily` 唯一键 `(engine, site_id, date)`**
- 竞品：每日指标 upsert。
- go_seo：`gsc_rows` 无日期业务唯一键。
- 建议：新增 `engine_metric_daily(engine,workspace_id,site_id,date,clicks,impressions,...)` 唯一键。
- 优先级：P0。验收：重复同步 upsert 不重复。

**Y03 — `keyword_snapshot` 唯一键 `(engine,site_id,as_of,query,window,kind)`**
- 竞品：window 默认 week，kind 区分 query/page。
- go_seo：无对应表；`rank_checks` 是关键词排名快照（`localdb/db.go:106-115`）。
- 建议：新增 `engine_keyword_snapshot`，按 (engine,site,as_of,query,window,kind) upsert，**不先删后写**。
- 优先级：P1。验收：历史 as_of 保留。

**Y04 — 统一 JSON 输出含 engine 字段**
- 竞品：所有表/输出带 engine。
- go_seo：`GSCRow.SearchType` 硬编码 web（`production.go:170`），无 engine。
- 建议：在 `providers.Dataset` 增加 `Engine string`，`GSCRow` 增加 `Engine`；Bing adapter 填 "bing"。
- 优先级：P0。验收：MCP/报告输出 engine 可判别。

**Y05 — Yandex OAuth scope webmaster:hostinfo / webmaster:verify**
- 竞品：两 scope。
- go_seo：无 Yandex provider。
- 建议：新增 `internal/providers/yandex/`（只读），scope 固定两值。
- 优先级：P2。验收：缺凭据 dependency_missing。

**Y06 — Bing API key，GetRankAndTrafficStats/GetQueryStats/GetPageStats/GetUrlInfo**
- 竞品：四只读端点。
- go_seo：`bing.go` 已接 Bing Webmaster，需核查端点覆盖。
- 建议：补齐四端点并统一到 `BingConfig`。
- 优先级：P1。验收：四个 kind 各有测试。

**Y07 — 唯一写操作 Bing SubmitUrl 需 Settings 开关 + UI 确认 + audit_log**
- 竞品：三重确认。
- go_seo：写操作走 `submit.*` + tool_calls + 审批（`indexing/indexing.go:196-274`、`policy/approval.go`），无 audit_log 表但有 job_events/tool_calls。
- 建议：新增 Bing submit 动作并复用审批；文档说明等价的 audit 轨迹是 tool_calls。
- 优先级：P1。验收：未开开关时拒绝。

**Y08 — 默认全程只读**
- 竞品：API-MATRIX 策略。
- go_seo：MCP 含写工具（B12），但需审批。
- 建议：默认只读 profile（G52）。
- 优先级：P1。验收：同 G52。

**Y09 — GSC 支持 URL Inspection 与 query/page movers**
- 竞品：能力矩阵。
- go_seo：`inspection` 已实现（`gsc.go:440-501`），movers 通过 `segment-impact`/`compare` 报告实现（`mcp/report_handlers.go:32`）。
- 建议：保留，输出中标注 engine=gsc。
- 优先级：P2。验收：同 Y04。

**Y10 — Bing 无 URL 逐页检查、Yandex 无 page movers**
- 竞品：明确能力缺口。
- go_seo：若统一输出，必须允许字段缺失而非补 0。
- 建议：写 `docs/02-capability-matrix.md` 增补“引擎能力矩阵”小节。
- 优先级：P1。验收：矩阵表存在。

**Y11 — Yandex SQI 与 host summary**
- 竞品：Yandex 专有指标。
- go_seo：无。
- 建议：Yandex provider 支持 `kind=sqi|host_summary`，指标存 jsonb。
- 优先级：P2。验收：缺字段返回 missing。

**Y12 — 数据新鲜度 GSC≈today−2、Yandex≈today−3**
- 竞品：FAQ 解释。
- go_seo：`FinalDataLagDays=4`（`provider.go:215`）用于 GSC；Yandex 无。
- 建议：每个 engine 独立 lag 常量，UI 展示“数据截至”。
- 优先级：P1。验收：显示随 engine 变化。

**Y13 — 28/56/90 天窗口仅作为配置桶**
- 竞品：movers 恒定 week-over-week。
- go_seo：报告 days 自由 1..548；`compare`/`segment-impact` 比较两个窗口。
- 建议：在统一引擎视图中固定 week-over-week，窗口只筛选展示范围。
- 优先级：P2。验收：切换 28/56/90 不改变 movers 定义。

**Y14 — 四步 Setup 向导，可跳过引擎**
- 竞品：Setup 页。
- go_seo：CLI init/setup + 桌面设置页，无“按引擎跳过”。
- 建议：设置页按 engine 卡片，跳过则标 dependency_missing。
- 优先级：P2。验收：跳过的引擎不显示错误。

**Y15 — Overview 7/28 天各引擎点击/展示 + 迷你走势 + 跨引擎告警**
- 竞品：Overview。
- go_seo：首页只有 GSC/GA4（`dashboard.go:193-286`）。
- 建议：新增 engine 维度切换；告警复用 C56 规则引擎。
- 优先级：P2。验收：三引擎数据同屏不混。

**Y16 — Keywords 统一表 engine+host+clicks+impressions+position+Δ**
- 竞品：Keywords 页。
- go_seo：`internal/ui/rankings.go` 是 rank 词表，非 GSC keywords 统一表。
- 建议：新建统一 keywords 视图，读 Y03 快照。
- 优先级：P2。验收：三引擎各有行。

### 4.2 同步、持久化与运维（Y17–Y32）

**Y17 — runSync 写 sync_runs(running) → enabled 站点 → 串行 fetchSite → persistSite**
- 竞品：`sync.ts`。
- go_seo：`scheduled_job_runs` + executor（`service/scheduler.go`），无逐站进度 JSON。
- 建议：扩展 `scheduled_job_runs.detail_json = {total,completed,errors:[...]}`。
- 优先级：P1。验收：部分失败时 UI 显示 `Synced 10/12; 2 failed`。

**Y18 — persistSite 先 DELETE 全部 keyword_snapshot 再写**
- 竞品：反面案例，历史丢失。
- go_seo：无此实现；`research_rows` 是追加式。
- 建议：明确不做先删后写，采用 Y03 upsert。
- 优先级：P3。验收：历史 as_of 不消失。

**Y19 — 单站失败记入 detail.errors 并继续**
- 竞品：部分成功是常态。
- go_seo：`automation.run` 单任务失败即 failed；批量任务无逐站聚合。
- 建议：新增批量同步任务类型，逐站结果写 detail_json。
- 优先级：P1。验收：2/12 失败时任务状态 partial 而非 failed。

**Y20 — UI 进度文案 Syncing 3/12**
- 竞品：进度显示。
- go_seo：任务 UI 有 steps（`automation/tasks.go:44-50`），无计数进度。
- 建议：steps detail 写 `3/12`。
- 优先级：P2。验收：UI 截图。

**Y21 — loadSecrets 用 APP_SECRET AES-256-GCM 加密凭据到 ./data**
- 竞品：凭据加密。
- go_seo：无（见 C34）。
- 建议：随 C34 实现。
- 优先级：P0。验收：同 C34。

**Y22 — Docker entrypoint 拒绝空/占位 APP_SECRET**
- 竞品：启动校验。
- go_seo：`localcfg` 无主密钥概念。
- 建议：引入主密钥配置（env/file），启动时校验非空非占位。
- 优先级：P1。验收：占位值启动失败。

**Y23 — GET /api/health 免鉴权**
- 竞品：健康检查。
- go_seo：无 HTTP 服务。
- 建议：REST 服务实现 health（不暴露业务数据）。
- 优先级：P2。验收：health 返回 200 无 scope。

**Y24 — Basic Auth / PANEL_PASSWORD / Caddy 片段**
- 竞品：访问控制。
- go_seo：桌面无 Web。
- 建议：REST 服务默认 loopback + 可选 Basic Auth。
- 优先级：P2。验收：未授权返回 401。

**Y25 — ALLOW_DEMO_SEED=1 用 example.com 造演示数据**
- 竞品：演示模式。
- go_seo：无演示数据脚本；`tests/` 有 fixture。
- 建议：新增 `cmd/demo` 或脚本，用合成数据在独立 DB 文件生成。
- 优先级：P2。验收：不影响真实 DB。

**Y26 — 每页 EN + `*-zh.png` 双截图**
- 竞品：19MB 截图库。
- go_seo：`build/previews/` 仅少量研究页截图。
- 建议：补关键页中文截图（非必须，文档辅助）。
- 优先级：P3。验收：截图存在。

**Y27 — 无自动 429 重试 / 指数退避 / 断点续跑（诚实文档）**
- 竞品：明确写缺口。
- go_seo：本清单已列出缺口（B01 区块）；应把“已知缺口”同步到 `docs/verification.md`。
- 建议：新增“已知缺口”小节，列出 G11/C46/C49/O32 等待办。
- 优先级：P1。验收：文档与代码一致。

**Y28 — 窗口改到 90 天必须重跑同步**
- 竞品：不会魔法导入多年存档。
- go_seo：报告按请求窗口现拉，无此问题；若引入 G08 序列需明确“扩大窗口需回填”。
- 建议：在 UI 提示。
- 优先级：P2。验收：文案存在。

**Y29 — 手写 CREATE TABLE IF NOT EXISTS + PRAGMA table_info 迁移**
- 竞品：轻量迁移。
- go_seo：`localdb.migrate` 用 CREATE IF NOT EXISTS + 2 条 try-style ALTER（`localdb/db.go:66-342`）；PG 用有序 SQL。
- 建议：保留 PG 有序迁移；SQLite 的 ALTER try/except 改为显式 user_version 迁移表。
- 优先级：P1。验收：迁移可重复执行且错误不被吞。

**Y30 — journal_mode=WAL**
- 竞品：better-sqlite3。
- go_seo：DSN 含 `_pragma=journal_mode(WAL)`（`localdb/db.go:25`）。
- 建议：保留。
- 优先级：P3。验收：现有测试。

**Y31 — sync_runs.detail_json `{total,completed,errors}`**
- 竞品：逐站进度。
- go_seo：无。
- 建议：随 Y17。
- 优先级：P1。验收：同 Y17。

**Y32 — 轻量 AI：规则引擎先产建议，LLM 只润色，默认关闭、最多 8 条、temp 0.2、60s 超时**
- 竞品：AI 分层。
- go_seo：`internal/reports/ai_search.go` 有规则+AI 组合，`internal/ui/ai_chat.go` 有模型调用；已有 `policy` 审批与预算（`internal/policy/budget.go`）。
- 建议：为“AI 润色报告”增加显式开关、条数上限 8、temp 0.2、超时 60s，输出标“规则结论 + 表达增强”。
- 优先级：P2。验收：关闭时仅规则文本。

### 4.3 Digest、文档纪律与测试（Y33–Y54）

**Y33 — Digest 同时产出 Markdown 与 JSON**
- 竞品：每日 digest 两格式，webhook/SMTP 推送。
- go_seo：`cli.export.refresh-priorities` 写文件（`verification.md:47`），报告输出 JSON（`contracts.Result.Data`）。
- 建议：新增 `digest` 导出：同一结果写 `.md` + `.json`，复用 `notify.Client` 推送。
- 优先级：P1。验收：两文件内容一致且 JSON 可解析。

**Y34 — 进程内 cron 默认 09:00，时区可选**
- 竞品：digest cron。
- go_seo：`automation.nextRun` 默认 hour=9 minute=0（`automation/tasks.go:333-335`），支持 daily/weekly/monthly；时区用 `from.Local()`（339）。
- 建议：计划增加 `timezone` 字段（PG 侧 `ScheduleSpec.Timezone` 已有，`service/scheduler.go:29`），本地 automation 对齐。
- 优先级：P1。验收：指定时区下 09:00 触发。

**Y35 — webhook 或 SMTP 推送 digest**
- 竞品：两渠道。
- go_seo：notify 支持 webhook/telegram/email（`notify/notify.go:38-56`）。
- 建议：保留。
- 优先级：P3。验收：通知测试。

**Y36 — 写操作双重确认 + audit_log**
- 竞品：三条件。
- go_seo：`submit.*` 有 `confirm` 参数（`indexing/indexing.go:131`）、审批（`policy/approval.go`）、tool_calls 审计（`0001`）。
- 建议：保留并文档化对应关系。
- 优先级：P3。验收：无 confirm 时不写。

**Y37 — open-core 边界：云不得删减 MIT 代码**
- 竞品：DUAL-TRACK.md。
- go_seo：无商业分支。
- 建议：明确不做。
- 优先级：P3。验收：无。

**Y38 — WIP 上限 2 个并行项**
- 竞品：流程纪律。
- go_seo：项目内部流程，不在代码范围。
- 建议：明确不做。
- 优先级：P3。验收：无。

**Y39 — 测试只有 tsc --noEmit + smoke**
- 竞品：短板。
- go_seo：`scripts/check-all.sh` 有 gofmt/vet/build/test，明显更强。
- 建议：保留自身门禁。
- 优先级：P3。验收：门禁通过。

**Y40 — 截图即文档**
- 竞品：见 Y26。
- go_seo：同 Y26。
- 优先级：P3。验收：同。

**Y41 — AI Report BYOK**
- 竞品：Report AI。
- go_seo：`aicfg` profile 支持多模型（`internal/aicfg/profiles.go`），密钥引用（`aicfg.go`）。
- 建议：保留；BYOK 加密随 C34。
- 优先级：P2。验收：profile 切换不改变工具授权（产品文档约束）。

**Y42 — REPORT AI 不把 LLM 当唯一数据源**
- 竞品：规则优先。
- go_seo：`docs/01-product-spec.md:130` 明确确定性引擎负责指标。
- 建议：保留。
- 优先级：P3。验收：AI 报告带 rule 来源字段。

**Y43 — Site detail 分引擎趋势 + movers**
- 竞品：站点详情。
- go_seo：`ui/site_detail*.go` 有按 query/page 的详情与历史抽屉（`site_detail_history_test.go`）。
- 建议：加 engine 过滤。
- 优先级：P2。验收：三引擎分别展示。

**Y44 — Watchlist**
- 竞品：`watchlist` 表。
- go_seo：无。
- 建议：新增 `watchlist(workspace,site,engine,keyword)`（可用 rank_keywords 替代，需说明）。
- 优先级：P3。验收：无。

**Y45 — host_engine_meta JSON**
- 竞品：每站每引擎元信息。
- go_seo：无。
- 建议：新增 `site_engine_meta(workspace_id,site_id,engine,data_json)`。
- 优先级：P2。验收：写入并读取。

**Y46 — digests 历史、预览、手动生成推送**
- 竞品：Digest 页。
- go_seo：无 digest 表。
- 建议：新增 `digests(id,site,period,md,json,created_at,delivered_at)`。
- 优先级：P1。验收：同 Y33。

**Y47 — API-MATRIX 一页能力表**
- 竞品：`docs/API-MATRIX.md` 32 行。
- go_seo：能力矩阵很长但无“引擎×能力”压缩表。
- 建议：新增 `docs/reference/engine-matrix.md`。
- 优先级：P1。验收：表存在。

**Y48 — 默认只读 + 唯一写操作需开关**
- 竞品：同 Y08/Y07。
- go_seo：同。
- 建议：同。
- 优先级：P1。验收：同。

**Y49 — 30 分钟总超时对大站截断的反面教训**
- 竞品：Vercel maxDuration=300。
- go_seo：`automation` 2 分钟超时（C09）。
- 建议：同 C09。
- 优先级：P1。验收：同。

**Y50 — open-core 许可 MIT + © Chainepic**
- 竞品：许可边界。
- go_seo：`THIRD_PARTY_NOTICES.md` 记录上游 Apache-2.0/AGPL 边界（`README.md:26`）。
- 建议：不引入竞品代码，只吸收机制。
- 优先级：P3。验收：无新依赖。

**Y51 — pnpm workspace 拆 connectors/core**
- 竞品：架构。
- go_seo：Go 包按 provider/reports 分层，等价。
- 建议：保留。
- 优先级：P3。验收：无。

**Y52 — zod 参数校验**
- 竞品：zod。
- go_seo：`reports/validate.go` + catalog InputSchema（`runner.go:33-55`）。
- 建议：保留。
- 优先级：P3。验收：契约测试。

**Y53 — node-cron 进程内 cron**
- 竞品：见 Y34。
- go_seo：`automation.Service.RunDue`（`tasks.go:293-306`）由桌面进程调用。
- 建议：常驻服务用独立 scheduler。
- 优先级：P2。验收：服务模式可用。

**Y54 — 中文 i18n 1440 行**
- 竞品：英中双语。
- go_seo：中文原生。
- 建议：保留。
- 优先级：P3。验收：无。

---

## 5. fuck-competitors（逐项 52 条）

> 注意：该竞品不接 GSC，价值在“事件流 + 按需富化 + 礼貌抓取 + 分片 UI + 只读 MCP”模式，不把它当数据模型蓝本。

### 5.1 Change 事件流与基线静默（F01–F12）

**F01 — `Change` 表是事件源**
- 竞品：`competitor_id,page_id,type(added/removed/modified/suspected),detail JSON,detected_at,index,is_read`。
- go_seo：无 change_log 表；`researchdata.Change`（`types.go:201-210`）是内存 diff。
- 建议：新增 `change_log(id,workspace_id,site_id,source,ref_id,kind,detail_json,detected_at,is_read,unique(...))`。落点：`migrations/0006_gsc_projects.sql` + `internal/store/events.go`。
- 优先级：P0。验收：异动报告从事件流读取而非重算。

**F02 — get_changes/get_diff/get_page_history MCP 工具直接读事件流**
- 竞品：8 只读工具中 3 个。
- go_seo：MCP 无 change 工具。
- 建议：新增 `seo_changes`、`seo_diff`、`seo_page_history` 三个只读工具（需更新冻结 15 工具契约，标为扩展接口）。
- 优先级：P1。验收：工具列表扩展测试。

**F03 — 基线静默：首次巡检只建基线不写新增**
- 竞品：`is_baseline`。
- go_seo：无；新站点首次报告可能把全量当“新机会”。
- 建议：在 GSC 同步与异动报告引入 baseline：首次只写 `baseline_at`，不产生 change 行。
- 优先级：P0。验收：新接入属性首屏 0 条“新增”。

**F04 — 种子 Feed 用近 30 天 lastmod**
- 竞品：`feed.py:113`。
- go_seo：无 feed；研究项目首次运行无种子。
- 建议：研究项目首次运行可基于最近 30 天 GSC 有展示的页面建种子列表。
- 优先级：P2。验收：种子数有上限且标 source。

**F05 — 时间戳不可信检测：>30 篇且过半 lastmod 都是“最近”**
- 竞品：反常检测，完全不从 lastmod 种子。
- go_seo：无。
- 建议：若实现 F04，加入同样检测。
- 优先级：P2。验收：构造不可信 lastmod 数据时种子为空。

**F06 — 变更类型 added/removed/modified/suspected**
- 竞品：四态。
- go_seo：`researchdata` 用 new/removed/changed/same（`types.go:220-223`），语义不同。
- 建议：统一事件 kind 枚举并保留 suspected（弱证据）。
- 优先级：P1。验收：事件写入枚举校验。

**F07 — is_read 与 Feed 状态 new/saved/declined**
- 竞品：分诊状态。
- go_seo：无。
- 建议：change_log 加 `status TEXT DEFAULT 'new'`；UI 提供保存/忽略。
- 优先级：P1。验收：状态变化不影响历史事实。

**F08 — Page.etag/last_modified 用于条件 GET，304 跳过**
- 竞品：`Page` 表。
- go_seo：无表（同 C51）。
- 建议：随 C51 实现。
- 优先级：P2。验收：同 C51。

**F09 — Snapshot 已不再写入，仅作兜底**
- 竞品：历史内容快照停止写入。
- go_seo：`knowledge_versions`/`chunk_embeddings` 是文档版本，语义不同。
- 建议：明确不做“内容快照主存储”，保留版本化知识库。
- 优先级：P3。验收：无重复机制。

**F10 — 事件流可复用至 traffic-anomaly / 新页 / 掉出 Top10**
- 竞品：模式建议。
- go_seo：`reports/diagnosis.go` 有 `traffic-anomaly`、`segment-impact`（`mcp/report_handlers.go:31-33`）。
- 建议：这些报告同时写 change_log，形成跨周期事件。
- 优先级：P1。验收：报告运行后事件表新增对应行。

**F11 — get_page_history 基于事件**
- 竞品：工具。
- go_seo：`ui/site_detail_history.go` 有历史抽屉（`site_detail_history_test.go`），但数据来自 `research_runs`/`sitefile` 快照。
- 建议：接入 change_log。
- 优先级：P2。验收：历史抽屉显示事件时间线。

**F12 — 变更检测每月一次（720h）**
- 竞品：低频。
- go_seo：GSC 场景需日级（Y27 教训）。
- 建议：明确不做每月节奏，保持 daily。
- 优先级：P3。验收：调度默认 daily。

### 5.2 抓取礼貌层与 BYOK 配置（F13–F28）

**F13 — 模块级 robots 缓存 + 线程锁**
- 竞品：`app/monitor/fetch.py`。
- go_seo：`crawl/robots.go:31-47` 有 mutex + entries。
- 建议：保留。
- 优先级：P3。验收：现有测试。

**F14 — 每 host 下次可请求时间**
- 竞品：模块级字典。
- go_seo：`hostLimiter.wait()`（`crawl/fetch.go:228-253`）。
- 建议：保留。
- 优先级：P3。验收：同 C52。

**F15 — crawl_delay_seconds=1.0，robots Crawl-delay 可覆盖**
- 竞品：默认 1s。
- go_seo：默认 delay=0（`hostState.delay` 零值），仅 robots 声明时设置。
- 建议：默认 1s（更礼貌），允许 robots 覆盖。落点：`newHostLimiter()` 初始化 delay。
- 优先级：P1。验收：无 robots 声明时同 host 间隔 ≥1s。

**F16 — 429/403 冷却 900s，有 Retry-After 用其值**
- 竞品：`block_cooldown_seconds=900`。
- go_seo：无冷却（同 C45）。
- 建议：实现 host cooldown，429/403 触发，Retry-After 优先，默认 900s。
- 优先级：P1。验收：403 后同 host 立即 skip。

**F17 — 统一 User-Agent**
- 竞品：所有请求。
- go_seo：`crawlUserAgent`（同 C50）。
- 建议：保留。
- 优先级：P3。验收：同。

**F18 — max_sitemap_urls=50000**
- 竞品：单 sitemap URL 上限。
- go_seo：`maxURLLimit=20000`（`sitemap/sitemap.go:24`）。
- 建议：保留更保守默认；允许配置到 50000。
- 优先级：P2。验收：上限测试。

**F19 — defusedxml 防 XXE / 实体炸弹**
- 竞品：`tests/test_security.py`。
- go_seo：`encoding/xml` 默认不展开外部实体（`sitemap.go:430-432` 注释），且限制响应体 20MB。
- 建议：保留，补一个实体炸弹 fixture 测试。
- 优先级：P1。验收：XXE 测试通过。

**F20 — UI key 存 SQLite 且覆盖 .env**
- 竞品：`AppSetting` + `cfg()`。
- go_seo：`localcfg.Settings` 存 credentialRef，`env:`/`file:` 解析（`oauth.go:221-239`），UI 设置页写 localcfg（`ui/settings_forms.go`）。
- 建议：保留“UI 优先于 env”语义，但补文档说明优先级。
- 优先级：P2。验收：测试覆盖。

**F21 — 每个服务“测试连接”按钮**
- 竞品：`test_service()`，显示余额/维度。
- go_seo：`ui/settings_forms.go` 有连接测试入口（DataForSEO 等）。
- 建议：扩展到 LLM/embedding/webhook。
- 优先级：P2。验收：测试按钮返回成功/失败且不打印密钥。

**F22 — DataForSEO 连接测试打 /v3/appendix/user_data**
- 竞品：返回余额。
- go_seo：`providers/dataforseo/discover.go` 或 actions 中需核查；`docs/verification.md:48` 已实测 HTTP 200 cost 0。
- 建议：保留并把余额写入 UI 状态。
- 优先级：P2。验收：余额显示。

**F23 — Embeddings 每批 32 条、超时 90s**
- 竞品：OpenAI 兼容 `/embeddings`。
- go_seo：`knowledge/embeddings.go` 有 embedder 接口与空间管理，批处理参数需核查。
- 建议：统一批量 32、超时 90s。
- 优先级：P2。验收：批处理测试。

**F24 — Chat temperature 0.3 / Claude max_tokens 16000 / 超时 120s**
- 竞品：默认参数。
- go_seo：`aicfg.Profile` 保存模型参数（`aicfg/profiles.go`）。
- 建议：保留可配置；默认值与竞品对齐仅作参考。
- 优先级：P3。验收：profile 测试。

**F25 — `NotConfigured` → UI 显示“去设置里填”**
- 竞品：缺 key 的友好提示。
- go_seo：`MissingDependency` + `emptyState` 已实现（`reports/deps.go:132-138`、`ui/overview.go:16-25`）。
- 建议：保留。
- 优先级：P3。验收：缺 key UI 文案测试。

**F26 — WAL + busy_timeout=30000 + synchronous=NORMAL**
- 竞品：SQLite 并发写。
- go_seo：DSN 有 `busy_timeout(5000)`、`journal_mode(WAL)`、`foreign_keys(1)`（`localdb/db.go:25`），无 synchronous=NORMAL。
- 建议：把 busy_timeout 提到 30000，加 synchronous=NORMAL（需评估持久性）。
- 优先级：P2。验收：并发写测试。

**F27 — write_batch=200 批量提交**
- 竞品：首基线入库。
- go_seo：`automation/sqlite.go:45-68` 事务导入旧数据，无批次 200。
- 建议：G08/O13 的批量同步按 200 行提交。
- 优先级：P1。验收：同步过程不长时间持锁。

**F28 — 目录 bind mount，down -v 不删数据**
- 竞品：部署细节。
- go_seo：MYGO_SEO_HOME 指向用户配置目录（`localcfg.go:58-68`），非容器。
- 建议：保留。
- 优先级：P3。验收：无。

### 5.3 按需富化、缓存指纹、UI/MCP（F29–F52）

**F29 — 付费关键词只在用户点按钮时拉取**
- 竞品：`fetch_keywords`。
- go_seo：研究动作显式触发，批量需用户确认（`researchdata/batchprep.go:11-110`）。
- 建议：保留，并把“行级富化”接入报告行（见 F30）。
- 优先级：P1。验收：不点按钮不产生 usage_ledger 行。

**F30 — 结果整体 JSON 存行内字段（FeedItem.keywords）**
- 竞品：宽表 JSON。
- go_seo：`research_runs.params_json/data_json`（`localdb/db.go:214-224`），`research_rows.data_json`（250）。
- 建议：报告行富化走独立表 `report_enrichments(ref_id,kind,payload_json,fetched_at)`，避免宽表膨胀。
- 优先级：P1。验收：富化不影响列表查询。

**F31 — embed_model 指纹 `{model}@{EXCERPT_CHARS}`，变化自动重算**
- 竞品：`FeedItem.embed_model`。
- go_seo：`knowledge_embeddings(space,dim,vector)` + `embedding_spaces(provider,model,revision,dimensions,distance,normalization)`（`localdb/db.go:168-176`、`knowledge/embeddings.go:104-113`）。
- 建议：报告 AI 缓存 key 也带 prompt 版本 + model + 参数。落点：`research.CacheKey`（`research/actions.go:457`）。
- 优先级：P1。验收：模型变化后缓存不命中。

**F32 — 正文补全每次 30 条 / 思路 60 条 / 策略最多 150 行 2500 tokens**
- 竞品：AI 批处理上限。
- go_seo：`ui/ai_workspace_prepare.go:377` 有“最多 N 次调用、2 分钟”。
- 建议：为报告 AI 富化设类似上限并写进 UI 文案。
- 优先级：P2。验收：超限时明确截断提示。

**F33 — 余弦相似度取 Top3，≥0.8 已写过、<0.6 触发思路**
- 竞品：`_match()`。
- go_seo：`knowledge/embeddings.go:37` 有 Cosine；无 Feed 匹配。
- 建议：若实现内容缺口报告，复用 Cosine 与阈值。
- 优先级：P2。验收：阈值测试。

**F34 — 只与同站点自己的博客文章比**
- 竞品：站点隔离。
- go_seo：`knowledge` 按 site_key 隔离（`localdb/db.go:117-133`）。
- 建议：保留。
- 优先级：P3。验收：跨站召回测试已有。

**F35 — 推荐竞品过滤自身域名 + 18 个巨头域名**
- 竞品：`GIANTS`。
- go_seo：`researchdata/competitors.go` 有竞品逻辑，需核查过滤。
- 建议：新增“巨头/自身”过滤常量与测试。
- 优先级：P2。验收：结果不含 youtube/reddit/amazon 等。

**F36 — 竞品推荐结果缓存到 AppSetting**
- 竞品：`suggestions_cache:{site_id}`。
- go_seo：`research_cache`（`0004`）。
- 建议：用 research_cache 而非 AppSetting。
- 优先级：P2。验收：缓存命中不计费。

**F37 — 策略解读 30 天最多 150 篇，STALE_DAYS=7**
- 竞品：缓存陈旧判定。
- go_seo：`research_batches` 无 stale 字段；`views` diff 有 as_of。
- 建议：新增 `stale_after_days` 到富化缓存，7 天。
- 优先级：P2。验收：7 天后重算。

**F38 — Jinja2 分片 + 原生 JS 局部刷新，无 SPA 构建**
- 竞品：UI 架构。
- go_seo：MyGo 声明式 UI 控件（`ui/*.go`），无前端构建，形态相似。
- 建议：保留。
- 优先级：P3。验收：无 npm 依赖。

**F39 — `?site=N` 决定当前站点，所有 JS fetch 带上**
- 竞品：URL 状态。
- go_seo：无 URL；`s.currentSite` 内存状态（`ui/shell.go:135`）。
- 建议：同 G39，持久化偏好。
- 优先级：P1。验收：同 G39。

**F40 — 卡片墙 → 竞品列表 → 条目分诊 三级导航**
- 竞品：信息架构。
- go_seo：`ui/research_hub.go` 是项目/批次/视图三级（`research_hub.go:20-60`），形态类似。
- 建议：保留；补“条目分诊”状态（F07）。
- 优先级：P2。验收：三状态可切换。

**F41 — 8 个只读 MCP 工具，中文描述，参数少**
- 竞品：`app/mcp_server.py`。
- go_seo：15 工具中文描述（`mcp/server.go:18-34`），偏多。
- 建议：只读 profile（G52）+ change 工具（F02）。
- 优先级：P1。验收：同。

**F42 — MCP Bearer token `FC_MCP_TOKEN`，设置页可生成**
- 竞品：HTTP MCP 鉴权。
- go_seo：stdio 无鉴权；HTTP 未实现。
- 建议：HTTP MCP 用 API key（G50）+ Bearer。
- 优先级：P2。验收：无 token 被拒。

**F43 — Web UI 无登录，公网需反代认证**
- 竞品：明确边界。
- go_seo：桌面单机；REST 服务默认 loopback。
- 建议：明确不做公网 Web UI。
- 优先级：P3。验收：文档声明。

**F44 — FC_DEMO_MODE 每天 00:05 重置数据库，非 GET 403**
- 竞品：演示模式有清空真实数据风险。
- go_seo：不做；演示用独立 DB。
- 建议：明确不做。
- 优先级：P3。验收：无该环境变量。

**F45 — defusedxml 安全测试**
- 竞品：`test_security.py`。
- go_seo：同 F19。
- 优先级：P1。验收：同。

**F46 — WAL 并发测试 / 批量写测试 / fetch 礼貌测试**
- 竞品：9 个脚本化测试针对具体故障模式。
- go_seo：应补同类。
- 建议：新增 `tests/integration/sqlite_concurrency_test.go`、`polite_fetch_test.go`。
- 优先级：P1。验收：CI 通过。

**F47 — e2e_local：起 HTTP → 抓取 → diff → 入库**
- 竞品：全链路。
- go_seo：`tests/integration` 有生产适配器测试（`verification.md:37`）。
- 建议：补“sitemap → change_log → MCP 工具”全链路测试。
- 优先级：P1。验收：全链路测试通过。

**F48 — Page.status active/removed、first_seen_at/last_seen_at**
- 竞品：页面生命周期。
- go_seo：无。
- 建议：在事件流模型中加 `entity_status`。
- 优先级：P2。验收：removed 页面仍可查历史。

**F49 — BacklinkPulse / 买链接监控**
- 竞品：gsc-hub 也有同类。
- go_seo：`research.backlinks` 有数据，无周检查任务。
- 建议：新增 `backlink_checks` 计划任务（低频），与 change_log 联动。
- 优先级：P2。验收：每周一次且可跳过。

**F50 — 相似文章 embedding 用纯 Python cosine，不适合大规模**
- 竞品：反面。
- go_seo：`knowledge.Cosine` 是 Go 实现（`embeddings.go:37`），但仍逐条。
- 建议：大规模走向量索引/批量矩阵；明确当前规模上限。
- 优先级：P3。验收：文档说明上限。

**F51 — 单 worker APScheduler 多实例重复巡检**
- 竞品：反面。
- go_seo：PG 租约 + 调度唯一键（B08/B09）。
- 建议：保留。
- 优先级：P3。验收：多实例不重复。

**F52 — 许可 MIT / 4 个月项目 / 无 release 版本**
- 竞品：成熟度边界。
- go_seo：不引入其代码；仅吸收模式。
- 建议：明确不做。
- 优先级：P3。验收：无新依赖。

---

## 6. 跨竞品横向合并与实施顺序

### 6.1 同一机制出现在多个竞品时的落点合并

| 机制 | 出现项 | go_seo 统一落点 |
| --- | --- | --- |
| 统一限流 + 退避 + Retry-After | G11–G17、O18、C30、Y27 | `internal/gsc/limiter.go`（新建）+ `internal/providers/provider.go` 错误细分 |
| 一次宽取 + 本地切片 | G08/G10、O13–O16、Y28 | `internal/gsc/history.go` + `gsc_daily_series` 表 + `queryHistoryPlan` 纯函数 |
| single-flight | G06、G25、B03 | 缓存级 `internal/gsc/singleflight.go`；token 级复用/补全 `OAuthTokenStore` |
| token 加密与 revoked | C34/G20/O25/Y21 | `internal/crypto/secret.go` + connection status + 401 标记 |
| 配额账本与熔断 | G11/G12、C26/C30、O25/O26、Y27 | `service.Quota` 扩展 account/property 维度 + exhaustedAt |
| searchType 隔离与加权位置 | O01–O07、G29、B06/B07 | `gsc_rows` 唯一键 + `providers.WeightedPosition` + adapter 不硬编码 web |
| 三引擎 engine 列 | Y01–Y12、O20–O23 | `sites.engine`/`engine_metric_daily`/`Dataset.Engine` + 能力矩阵 |
| 队列去重/租约/错峰 | C01–C14、B08/B09、F51 | `automation` activeKey + 调度偏移 + PG 租约保留 |
| change 事件流 + 基线静默 | F01–F12、G47、Y17 | `change_log` 表 + 报告写事件 + MCP 三工具 |
| 只读 MCP + 站点范围 key | G49–G53、C59、F41/F42、Y08 | MCP 只读 profile + API key sha256 + scope 404 |
| BYOK 加密 + 出站白名单 | C34–C36、C24、F20–F22 | `credential_ref` 加密 + `allowed_hosts` 测试 |
| CSV 注入防护 | C49、B17 | `internal/export/csv.go`（新建） |
| SSRF/条件 GET/robots 冷却 | C44–C48、F13–F18 | `internal/crawl/ssrf.go` + `hostLimiter` 冷却 + 条件 GET |
| 备份一致性 | O32–O34 | `scripts/backup-sqlite.sh` + 运维文档 |
| 报告纯函数与解释字段 | G33–G38、Y32 | `internal/reports/*` 现有纯函数模式保留 + caveats |

### 6.2 建议实施顺序（按依赖而非优先级数字）

1. **第一批（无前置）**：C34（凭据加密）、C46/C47（SSRF）、C49（CSV 防护）、G20（401 revoked）、O07（加权位置公共函数）、F19（XXE 测试）。
2. **第二批（依赖第一批）**：G11–G17（限流器，依赖错误分类）、G25（本地 token single-flight）、C04/C12（队列去重与错峰）、O01–O04（searchType 唯一键）。
3. **第三批（依赖限流与 schema）**：G08/G10/O13–O17（一次宽取 + 480 天回填 + 紧凑序列）、O25/O26（配额账本）、C15/C16（批量同步）。
4. **第四批（依赖数据底座）**：F01–F12（change_log + 基线静默）、Y01–Y12（engine 列与三引擎视图）、G28–G32（组合分析）、O42/O43。
5. **第五批（产品化）**：G49/G52/C59/F41（REST/只读 MCP/API key）、Y33/Y46（digest 双格式）、O32–O34（备份）、G39/F39（状态持久化）、C56–C58（告警与 webhook 协议）。

### 6.3 明确不吸收清单（避免“一样不落”被误解为全抄）

| 项 | 来源 | 不做理由 |
| --- | --- | --- |
| GSC 明细完全不落盘 | gsc-hub | go_seo 有 28 报告与历史追溯需求，保留证据层但控制粒度 |
| 买链接/联盟返佣/magiclinks | gsc-hub | 与可信工具定位冲突 |
| SvelteKit/Tailwind/pnpm/Next.js/Prisma/PM2/Vercel | 各竞品 | go_seo 是 Go 单二进制 + MyGo UI |
| 俄语优先双语 | gsc-hub | 中文一致性优先 |
| 逐行 upsert | crawlseo | 用批量事务替代 |
| 正则解析 HTML | crawlseo | 已用 x/net/html |
| 进程内 setInterval / fire-and-forget | OpenGSC / fc | 用持久化任务 + 租约 |
| 付费指标转售层 / cloaking / PBN | OpenGSC | 违反搜索引擎指南 |
| 先删后写 keyword_snapshot | chainepic | 历史丢失，改 upsert |
| 无 429 退避 / 无断点续跑 | chainepic | 反面案例，见 Y27 |
| UI 无登录 + 演示模式清空数据库 | fc | 安全风险，演示用独立 DB |
| 每月一次巡检节奏 | fc | GSC 场景需日级 |
| open-core 商业分支纪律 | chainepic | 当前无商业分支 |

### 6.4 验收总表（建议加入 `scripts/check-all.sh` 或 CI）

| 编号 | 测试名 | 覆盖条目 |
| --- | --- | --- |
| T01 | `TestGSCLimiterPerAccountWindow` | G11、G12 |
| T02 | `TestGSCLimiterConcurrencyAndRetry` | G13–G17、O18 |
| T03 | `TestSingleFlightDatasetFetch` | G06 |
| T04 | `TestLocalTokenStoreSingleFlight` | G25 |
| T05 | `TestMarkRevokedOn401` | G20 |
| T06 | `TestGSCHistoryPlan480Days` | G08、O14–O16 |
| T07 | `TestWeightedPositionNotMeanOfMeans` | O07、G29 |
| T08 | `TestSearchTypeIsolation` | O01–O04 |
| T09 | `TestActiveKeyDedup` | C04 |
| T10 | `TestSchedulerStagger` | C12、C13 |
| T11 | `TestSSRFBlocked` | C46、C47 |
| T12 | `TestCSVFormulaEscaped` | C49 |
| T13 | `TestChangeBaselineSilent` | F01–F05 |
| T14 | `TestWebhookHMACWithTimestamp` | C57 |
| T15 | `TestBackupVacuumIntegrity` | O32–O34 |
| T16 | `TestEngineColumnIsolation` | Y01–Y04 |
| T17 | `TestReadOnlyMCPProfile` | G52、C59、F41 |
| T18 | `TestCredentialEncryptionAtRest` | C34、Y21 |
| T19 | `TestCachePrefixInvalidate` | G07 |
| T20 | `TestXXESitemapRejected` | F19、C43 |

### 6.5 逻辑检查

- 业务流程：限流 → single-flight → 宽取 → 本地切片 → 纯函数报告 → 事件流 → 通知，闭环；每条原子项都给出落点与验收。
- 并发：token/缓存 single-flight、队列 SKIP LOCKED + fencing、调度唯一键、错峰偏移均已覆盖；新增项均要求注入 clock/random 的确定性测试。
- 终止条件：退避有上界（60s/1h）、重试有次数（3）、回填有 480 天边界、分页有探测行。
- 一致性：配额原子扣减、预算预留/对账、外部写 unknown 不盲重试、RLS + 组合外键防跨站。
- 外部调用：统一超时、Retry-After、429/配额分流、失败不伪造 0。
- 剩余风险：① PG 与 SQLite 双存储路径尚未统一，本清单按双路径分别给落点；② gsc-hub/crawlseo/OpenGSC 的部分细节来自二手分析文档，源码未逐行复核（尤其 UI 组件与测试正文），建议在实施前用 raw 源码核对对应阈值；③ 新增 REST 服务会引入鉴权面，必须先完成 C34/F42 再开放非 loopback。

逻辑检查完成，未发现明显漏洞；上述三项为实施前需继续确认的风险点。
