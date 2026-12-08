# gsc-hub 技术分析

> 调研对象：[izzipizzy/gsc-hub](https://github.com/izzipizzy/gsc-hub)
> GitHub 元数据（2026-11-29 核实）：25 stars / push 2026-11-25 / TypeScript / 自托管 Google Search Console 多账号中心。README 自述当前版本 v0.12.0（package.json），从 0.6.0 起内置完整 SEO 分析套件，0.8.0 起有 MCP 与事件标注，0.9.0 起有排除规则/反向链接监控。
> 调研方式：`curl -L https://codeload.github.com/izzipizzy/gsc-hub/tar.gz/refs/heads/main` 下载到 `/tmp/gsc-research/gschub`（327 文件，10 MB），逐文件阅读。本文路径均相对源码根目录。
> **这是本次调研中与 go_seo 定位最接近的项目**：同为自托管 GSC 数据分析 + SQLite + 内置 UI，且明确对标 seogets 类 SaaS，值得作为首要架构参考。

---

## 1. 产品定位与核心设计哲学

README 原文定位：「本地自托管的 Google Search Console 多账号中心」——把个人号、工作号、客户号全部用 OAuth 接入，在一张表里看到所有 GSC 站点，跨账号聚合 query 和 page，每个站点有 sparkline 卡片和环比 delta，点开 query 可看 16 个月历史。明确「单用户、跑在 macOS 上」是初始设定；后续版本才补上可选多用户登录。

`PRODUCT.md`（俄语）给出了非常清晰的产品原则，对 go_seo 有直接参考价值：

1. **Live 而非缓存**：Search Analytics 响应**永不落盘**，只在进程内存里缓存最多 60 分钟；重启即冷启动，用户点 Refresh 拿到的是真·最新数据。数据库里只有「无法重建的东西」（OAuth token）和少数操作性缓存（URL Inspection 12 小时、买过的 query+URL 对）。
2. **密度优先于留白**：全宽表格、紧凑字号、tabular-nums 对齐，明确反对 `max-w-7xl` 居中栏、大数字 hero 卡、花哨渐变。
3. **URL 即状态**：`?days=1|3|7|28|60&sort=...&dir=...&cols=2|4|6&tab=...` 全部可书签、可分享、浏览器后退可还原。刷新用 SvelteKit `invalidateAll()` 保留 URL 状态。
4. **本地状态本地存**：隐藏站点、展开的 query 等纯浏览器偏好放 localStorage；DB 只存不可重建的数据。
5. **遵循 SEO 行业惯例**：position 1 在图表上方（数值越小越好）；`sc-domain:` 前缀只在内部使用、展示时剥掉；数字按界面语言格式化（俄语 `1 908 852` / 英语 `1,908,852`）；日期 ISO、时间 24 小时。
6. **可访问性务实**：不做 WCAG 认证，但涨/跌同时用颜色和 `+`/`−` 符号双编码（照顾色弱）；原生 `title=""` tooltip；静态 SVG sparkline 避免动画。

品牌人格写成「安静、密集、不扯淡」，反例点名 Salesforce/HubSpot 式小部件堆叠、Notion 式圆角插画、AI dashboard 紫粉渐变、Chart.js/ECharts 默认主题。这种「产品规格文档里写设计原则」的做法本身就值得 go_seo 借鉴（go_seo 的 `docs/01-product-spec.md` 可对照）。

## 2. 功能矩阵

| 功能 | 位置 | 说明 |
| --- | --- | --- |
| 多账号 OAuth | `src/auth.ts`、`src/lib/server/accounts.ts`、`src/routes/accounts/` | 任意多个 Google 账号；scope `webmasters`（读写，为提交 sitemap；只读场景可切 `webmasters.readonly`）；`access_type=offline` + `prompt=consent`；refresh token 自动轮换、access token 提前 60 s 刷新；首次 401 标记 `revoked` 并在 UI 提示重连 |
| 统一站点表 `/properties` | `src/routes/properties/+page.svelte` | 所有账号的站点一张表；每站点当前周期的 Clicks/Impressions/CTR/Avg Pos + CSV 下载；顶部 totals bar；URL 驱动的排序/筛选/隐藏；`sc-domain:` 展示为纯域名；「G」徽标打开 `site:` 搜索 |
| URL Inspection 展开 | `src/routes/properties/inspect/+server.ts`、`src/lib/server/inspection_cache.ts` | 点站点行展开 Top 10 URL 的索引裁决/robots/上次抓取/canonical 不匹配；**每 Google 账号每天 2000 次配额**，结果 SQLite 缓存 12 h（key = account + site + URL 集合哈希，URL 先排序再 SHA-256）；低展示量站点回退到 sitemap 前 10 个 URL；Force refresh 绕过缓存 |
| Sitemap 提交 | `sitemap-submit/+server.ts`、`submit-all/+server.ts` | 重新提交 GSC 已知的全部 sitemap，没有则猜 `/sitemap.xml`；批量并行提交所有可见站点，带进度与汇总 |
| 聚合 Top queries / Top pages | `properties/top/+server.ts`、`query-history/+server.ts` | 跨可见站点按 query×page×country 聚合；CTR 计算、position 按展示量加权；点 position 打开对应国家 Google SERP；点行展开 16 个月位置折线 + 展示量柱（SVG 手绘） |
| 单站分析 6 个 Tab | `properties/[site]/+page.svelte`、`analytics/+server.ts` 等 | Striking Distance（位置 4–20 且有展示）、Cannibalization（同 query 多 URL 竞争，标明 winner/loser）、CTR Benchmark（按位置的行业参考曲线 + 低于 70% 的机会行）、Content Decay（点击或展示较上期下滑）、Branded vs non-branded（品牌词可编辑）、Site Health（SSL/Safe Browsing/PageSpeed，需 Google API key） |
| 组合分析 `/properties/striking` | `src/lib/server/portfolio.ts`、`analytics.ts` | 同一套 5 个镜头跨所有站点计算；`?tab=` 可寻址；国家筛选、复制 query；衰减页直连对应账号的 URL Inspection；**异步流式渲染**（外壳先出）+ 短内存缓存 |
| 流量图与站点事件 | `algo-updates.ts`、`site-events.ts`、`events/+page.svelte` | 流量图标出 Google 算法更新带（官方 status feed）；用户可加自定义事件（域名迁移、改版）；`/magiclinks` 买链接会自动变成紫色事件标记；`?days=` 范围内可见 |
| 索引检查 `/index-check` | `index-check-*.ts` 系列 | 从 sitemap（含 sitemapindex 嵌套、GSC + robots.txt 声明）取 URL，通过 XML River / DataForSEO 查 Google 索引；最多 20 站点排队、进度、逐站结果、余额与成本预估后才开始；结果存 SQLite 历史；中断的付费任务**不自动续跑** |
| Bing / IndexNow | `bing.ts`、`indexnow.ts` | Bing 表现数据与 GSC 关键词合并；提交 sitemap 到 Bing；推送 URL 到 IndexNow；需 `BING_API_KEY` |
| Machine API | `src/routes/api/v1/`、`api-keys.ts` | `GET /api/v1/sites|queries|query-pages|properties|countries|site-countries`、`POST /api/v1/site-events`；key 只显示一次、只存 sha256；可限定可见站点集合（范围外返回 404 而非 403，避免泄露存在性）；`/api/v1/doc.md` 给 agent 看 |
| MCP + skills | `src/lib/server/mcp.ts`、`.agents/skills/` | `/api/v1/mcp` Streamable HTTP；9 个只读工具（list_sites、site_queries、query_pages、striking_keywords、cannibalization、ctr_benchmark、decay、site_countries、site_events）；5 个 agent skill 由同一实例以 MCP prompt 和 `/api/v1/skills` 文件两种形式提供；CLI 支持一键安装到 Codex/Claude Code |
| 可选登录 | `auth-session.ts`、`login-throttle.ts`、`admin/users/` | 默认关闭、仅 loopback；设 `ADMIN_EMAIL/PASSWORD` 开启表单登录、服务端 session、argon2 密码哈希；角色 admin/manager 且按 owner 隔离账号；`ORIGIN` 为 https 时自动切安全 cookie |
| 反向链接监控 | `backlink-*.ts` 系列 | 买链接后按周检查投放页是否还在；`backlink_jobs` 用 `CREATE UNIQUE INDEX ... WHERE status IN ('queued','running')` 保证全局只有一个任务在跑；快照与历史分表 |
| 买链接（可选、联盟分成） | `magiclinks*.ts` | FieldLink / 369Team 两家；从 striking 表勾选 → 报价 → 下单；余额与订单实时读、不缓存；README 明确披露推荐返佣 |
| Dashboard `/dashboard` | `dashboard/+page.server.ts` | 独立「Today」块（GSC 时区当天、仍在累积、故意不比较）+ 站点卡片网格（sparkline + 4 指标 + 与上一段等长周期环比，绿/红且带 `+`/`−`）；列密度 2/4/6 可配 |

## 3. 技术栈与部署

- **SvelteKit 2 + Svelte 5 + TypeScript 6 + Vite 8 + Tailwind 4**（`@sveltejs/adapter-node`），Node ≥ 22.18，pnpm 12.18+（`package.json` pinned `pnpm@12.23.0`）。
- **better-sqlite3 13.2**：同步 API、WAL、`foreign_keys = ON`；DB 默认 `./data/gsc-hub.db`；`openDb()` 里内嵌 `SCHEMA`（20+ 张表）并用 `PRAGMA table_info` 做增量列迁移。
- 依赖极少（无 ORM、无 chart 库）：`@auth/core` + `@auth/sveltekit`、`@node-rs/argon2`、`htmlparser2`、`ipaddr.js`、`socks-proxy-agent`、`tldts`。图表是手写 SVG。
- 部署：`docker compose up -d --build`（多阶段 Dockerfile + Node runtime），OrbStack 通过 `dev.orbstack.domains: gsc.local` 提供自动 TLS；compose 额外把 `127.0.0.1:5173:3000` 暴露出来，**专门用于 OAuth 同意流程**——Google 拒绝 `.local` 域名的 redirect URI；`AUTH_URL` 固定为 `http://localhost:5173` 保证 callback 一致。`./data` bind mount 保存 token。
- 首次运行有 setup wizard（填 Google Client ID/Secret、选 loopback / 暴露+登录模式，自动生成 `AUTH_SECRET` 存 SQLite），无需手改 `.env`。暴露模式但无登录/无 Google 凭据时整体返回 503。
- 浏览器每 12 h 查一次 GitHub Releases，发现新版本显示横幅（`UPDATE_CHECK=off` 可关）；检查结果存 localStorage。

## 4. 数据模型（`src/lib/server/db.ts` 的 `SCHEMA`）

关键表与字段：

- `google_accounts`：id、email、label、access_token、refresh_token、expires_at、scope、status(active/revoked)、last_error、owner_id。OAuth 核心。
- `users` / `sessions` / `user_prefs` / `app_config`：可选登录与向导配置；`user_prefs` 存 locale/theme。
- `url_inspection_cache`：`PRIMARY KEY(account_id, site_url, urls_hash)` + fetched_at + payload，12 h TTL。
- `query_filters`、`site_url_exclusions`（site_host + pattern + kind ∈ exact/mask/not_contains）、`site_view_settings`（site_host + JSON）：用户可调的过滤层。
- `site_branded_keywords`（site_url + terms JSON）：品牌词按站点配置，驱动 Branded 分析。
- `site_health`（site_url + data JSON + checked_at）、`site_dates`（host + created_at + source）：健康缓存与站点建站日期。
- `hidden_sites`（account_id + site_url）：隐藏站点，批量操作自动跳过。
- `site_events`（site_host + date + type + note，唯一索引去重）：流量图上的自定义标记。
- 反链接组：`backlink_placements`（含 `next_check_at`、`missing_count`、索引 `idx_backlink_due`）、`backlink_history`、`backlink_jobs`、`backlink_snapshots`。
- 索引检查组：`index_check_runs`（provider ∈ xmlriver/dataforseo、state、total/checked/found/error/skipped 计数、batch_id）、`index_check_results`（run_id + position + status + attempts + next_attempt_at，支持重试）。
- `api_keys`（id、name、prefix、hash 唯一、`sites` JSON 范围、last_used_at、revoked_at）、`magiclinks_purchases`、`magiclinks_read_cache`、`indexing_requests`、`indexnow_keys`。

**关键取舍**：GSC 的 query/page 级指标一张表都没有。所有分析都从 GSC live 拉取后在内存里算；只有「不可重建」或「昂贵且可复用」的结果落盘。这与 go_seo「把 30+ 报告结果存 SQLite」的思路相反，是架构规划时最值得对比的一点。

## 5. GSC API 接入、限流与缓存（核心工程价值）

### 5.1 OAuth 与 token 并发（`src/lib/server/google.ts`）

- 直接打 REST：`https://searchconsole.googleapis.com/webmasters/v3/sites` 和 `.../sites/{siteUrl}/searchAnalytics/query`，`oauth2.googleapis.com/token` 刷新，`oauth2.googleapis.com/revoke` 撤销。
- `refreshIfNeeded()` 用 `Map<accountId, Promise<string>>` 做**single-flight**：一次跨站 fan-out 把同一个 AccountRow 交给几十个站点调用，若 token 过期，不能每个站点都打一次 token 端点（Google 会以 400 回应并误判 invalid_grant、把账号标记 revoked）。刷新后同步修改共享 row 的 `access_token/expires_at`。`REFRESH_SKEW_SEC = 60`。
- 401 → `markRevoked()`；其他非 2xx → `markError()`（保留 last_error 供 UI 展示）。

### 5.2 统一的限流器（`src/lib/server/gsc-limiter.ts`）

注释里写明了踩坑过程：早期每个 fan-out 各自开 8 并发，两个页面 + 一个后台刷新就是 24 个 socket，冲破 Google 的**每用户每分钟 1200 次**配额，429 被误报为站点错误。现在所有调用共享一个 `GscLimiter`：

- 滑动窗口（`Window`，60 s）两层：每账号 `perAccountPerMinute = 1200`（env `GSC_QPM`）、每 Cloud 项目 `projectPerMinute = 40000`（env `GSC_PROJECT_QPM`）；请求**真正发出时**才记账。
- 全局并发上限 `concurrency = 8`（`DEFAULT_LIMIT`，env `GSC_CONCURRENCY`），用 FIFO 队列 + `active` 计数传递槽位；等窗口与等槽位分离，某个账号耗尽预算不会拖住其他账号。
- 429/503 有界重试 3 次，指数退避 + full jitter：`baseDelayMs=2000`、`maxDelayMs=60000`，尊重 `Retry-After`（数字秒或 HTTP 日期）；重试前排空响应体归还 socket。
- `configure()` 可替换 clock/random 便于测试；`usedLastMinute(account)`、`inFlight` 供状态页展示。

### 5.3 两级缓存

1. **进程内 TTL 缓存**（`gsc-cache.ts`）：默认 TTL 60 min，`MAX_ENTRIES = 25000`（注释记录了 10000 站点组合时 5000 上限导致「边取边淘汰、每次全量重取」的教训，后把日期序列移出该缓存）；LRU-ish（命中时 delete+set 更新插入序）；`inflight` Map 实现 single-flight；前缀失效 `gscCacheInvalidate('sites:acc123')`，Refresh 清缓存时先清 inflight，防止刷新前的旧结果回写覆盖。
2. **紧凑组合快照**（`portfolio.ts` / `portfolio-store.ts`）：原设计 5 个页面各自按不同窗口请求「按日期的 clicks/impressions」，每站点每小时 5 次请求；现在**一次请求取回 GSC 全部 16 个月历史**（`GSC_HISTORY_DAYS`，约 481 天），存成 3 个 typed array（Int32Array clicks/impressions、Float32Array position），约 6 KB/站，10000 站约 60 MB；所有日期窗口从这份序列里切片计算（`rowsBetween`、`totalsBetween`）。`pending` 状态区分「还没取到」与「真的是 0」，错误只在没有旧数据时才显示。这个「一次宽窗口请求 + 本地切片」是**降低 GSC 配额消耗的关键优化**，对 go_seo 极有借鉴价值。
3. **URL Inspection 磁盘缓存**：12 h TTL，因为硬配额 2000 次/账号/天；key 是排序后 URL 集合的 SHA-256。
4. **provider 缓存**：余额 1 min、列表/状态 5 min、文章 1 h、最终订单 6 h；失败保留上一次好结果并在 1 min 后重试。

### 5.4 分页导出（`google.ts` 后半）

Search Analytics 单次最多返回 **25000 行且不告知截断**，所以导出用 `startRow` 分页，`SEARCH_ANALYTICS_PAGE_SIZE = 25000`；`positiveIntFromEnv()` 防止环境变量笔误变成 `Infinity/NaN` 而悄悄解除上限；总行数上限 `GSC_EXPORT_MAX_ROWS` 默认 250000、硬上限 2000000；`AbortSignal` 在每次请求前检查，用户关闭下载即停止消耗配额。缓存 key 用 `stableKey()` 递归排序对象键再序列化（注释记录了 `String()` 把 filter 变成 `[object Object]`、导致 A query 命中 B query 历史的 bug）。

## 6. 分析算法（`src/lib/server/analytics.ts`，纯函数 + 单测）

这是 go_seo 最容易直接移植的部分——输入是 `QueryPageRow[]`（query/page/clicks/impressions/ctr/position），输出报告行，无网络无 SQL：

| 报告 | 阈值常量 | 算法 |
| --- | --- | --- |
| Striking Distance | `position 4–20`、`impressions ≥ 10` | 过滤后按展示量降序取 100 |
| Cannibalization | `impressions ≥ 10` | 按 query 分组，≥2 个页面即成组；页面按 clicks 排序，winner = clicks 最多；按总展示排序取 100 |
| CTR Benchmark | `position 1–10`、`impr ≥ 10` | 内置行业参考曲线 `{1:0.28, 2:0.15, 3:0.11, 4:0.08, 5:0.07, 6:0.05, 7:0.04, 8:0.032, 9:0.028, 10:0.025}`；按四舍五入位置分桶算实际 CTR；机会行 = 实际 CTR < 参考 × 0.7 |
| Branded split | 品牌词可编辑 | 短词（≤ `SHORT_TERM_MAX`）用 Unicode 感知的「独立单词」正则（不能用 `\b`，西里尔字母会被当边界），长词用子串匹配；归一化后匹配，算品牌点击占比 |
| Content Decay | 前期 clicks ≥ 20 或 impressions ≥ 50，跌幅 ≤ −20% | 比较紧邻的前一周期；同时看点击与展示（低点击页靠展示发现可见度流失）；按损失展示量降序取 100 |

所有阈值都是「有意的常量、不对用户开放配置」，避免 UI 膨胀。go_seo 30+ 报告若已有类似逻辑，可对照这套「阈值集中声明 + 纯函数 + 单测 + 结果可解释（输出 prior/recent/delta 而不只是布尔）」的组织方式。

## 7. UI 页面与工程细节

- 页面清单：`/`（home）、`/properties`（Sites 表）、`/properties/striking`（Portfolio）、`/properties/[site]`（单站六 Tab）、`/dashboard`、`/events`、`/index-check`、`/api`、`/magiclinks`、`/settings/{accounts,integrations,indexers,index-check,portfolio}`、`/setup`、`/login`、`/admin/users`、`/profile`。
- 组件（`src/lib/components/`）30+ 个 Svelte 文件：`TrendChart.svelte`（手写 SVG 位置线 + 展示柱）、`PeriodPicker.svelte`、`Pager.svelte`、`SortCaret.svelte`、`LiveStamp.svelte`、`SnapshotStatus.svelte`、`BacklinkPulse.svelte`、`IndexingModal.svelte`、`PrivacyBlur.svelte` 效果等；`src/lib/chart-theme.ts` 统一图表配色；`src/lib/i18n/` 支持英俄双语（含复数规则）。
- 交互：组合页/站点页用流式渲染先出外壳；表格全宽、行 hover、列头 ↑↓、数字 tabular-nums；涨绿跌红 + 符号双编码；一键 Privacy Blur 便于截图/共享屏幕。
- 后端路由采用 SvelteKit `+server.ts` 细粒度拆分（约 60 个端点），前端通过 `fetch` 局部更新，URL 参数承载所有视图状态。

## 8. 测试与成熟度

- `tests/` 下 **82 个文件**（含 helpers），覆盖 analytics、gsc-limiter、gsc-cache、google、portfolio、portfolio-schedule、inspection_cache、mcp、api-keys、auth/session/login-throttle、dashboard/properties routes、index-check 全套（batch/history/jobs/providers/reliability/sitemap）、backlink 全套、magiclinks 全套、i18n、design-tokens、CSV/export-stream、CLI/publish 流程，以及 `tests/perf/portfolio-10k.test.ts`（万站规模性能）。
- `pnpm check`（svelte-check）+ `pnpm test`（vitest）；README 有详细配置、隐私说明、故障排查和版本更新流程；带 90 秒演示视频（全合成数据）和多张截图。
- 成熟度：v0.12.0、功能密集、几乎每个新特性都配测试，属于**单人维护但工程质量很高**的生产级个人工具。风险：单用户出身、token 明文存 SQLite（README 自己承认）、联盟返佣功能混入主产品、俄语优先界面。

---

## 9. 对 go_seo 的借鉴分析

### 9.1 值得借鉴（具体到模块 / 报告 / UI 模式）

1. **「一次取全历史 + 本地切片」替代多次窗口查询**（`portfolio.ts`）：go_seo 若有 30+ 报告各自查 GSC，应评估把常用的按日期序列一次性取 16 个月缓存在内存/紧凑结构，报告层只做切片聚合。这能同时降低配额消耗与页面延迟，是本项目最有价值的架构点。
2. **纯函数分析层 + 集中阈值**（`analytics.ts`）：把 striking distance、cannibalization、CTR benchmark、decay、branded split 做成无 I/O 的纯函数，输入统一的行结构、输出带解释字段的报告行；每个报告一个单测。go_seo 的报告层可以照此拆成 `internal/report/analytics/*.go`，与取数层彻底解耦。
3. **统一限流器**：每账号滑动窗口 + 项目级窗口 + 全局并发 + 429/503 退避重试 + Retry-After。go_seo 是多站点单账号/多账号都可能，直接照此实现一个 `internal/gsc/limiter.go`（Go 里用 `time.Now()` 滑动窗口 + channel 信号量即可，逻辑可逐行翻译），避免 report fan-out 打爆配额。
4. **single-flight 缓存**：`gsc-cache.ts` 的 inflight Map + 前缀失效 + 命中提升顺序，Go 里可用 `singleflight.Group`（x/sync）或自写 `map[string]*call`；对「同周期多报告并发请求同一份 GSC 数据」非常关键。
5. **token 刷新 single-flight**：一个账号的过期 token 只刷新一次，且刷新后回写共享对象；401 标记 revoked 而非静默重试。go_seo 若支持多 Google 账号，这是必须提前设计的并发点。
6. **URL 即状态**：周期、排序、方向、列密度、Tab 全部进 query 参数；刷新保留状态、可分享可后退。go_seo 内置 UI 若用 Go template + 少量 JS，也能低成本实现（所有链接由服务端生成带完整 query）。
7. **站点卡片 UX**：sparkline + 4 指标 + 与上一段等长周期的环比（绿/红 + `−`/`+` 双编码）；独立「Today」块不做环比。这套卡片模式可直接作为 go_seo 首页改版参考。
8. **紧凑快照 vs 明确 pending**：未取到数据显示「加载中/待刷新」而不是 0，避免把「没数据」误读成「表现为零」。go_seo 的空状态/错误状态应明确区分。
9. **MCP 只读工具 + 站点范围 key**：30+ 报告不必全暴露，挑 8-10 个高频的做只读 MCP 工具；key 只存 sha256、按站点限定、范围外 404。与 go_seo 的 AI 化方向天然契合。
10. **可复用的「分析报告」语义**：striking distance 的 4–20/10 展示、CTR 参考曲线、decay 的 −20%+双阈值，这些是经得起推敲的启发式；go_seo 若已有同类报告，可对照校准阈值和排序依据。
11. **增量迁移方式**：`openDb()` 里用 `PRAGMA table_info` 检查后 `ALTER TABLE ADD COLUMN`，配合显式索引创建；比 fc 的 try/except 安全，适合 go_seo 这种需要平滑升级的单文件部署。
12. **Operator-grade 细节**：tabular-nums、原生 title tooltip、Privacy Blur、静态 SVG sparkline、手写图表主题——不依赖大型前端库也能做出专业密度。

### 9.2 不适合借鉴（及原因）

1. **完全不落盘 GSC 明细**：这是「个人工具 + 低频查看」的取舍。go_seo 已有 30+ 报告，若用户需要**历史追溯、跨月对比、离线出报告、AI 长期学习**，纯内存缓存+重启即冷就不够；go_seo 应保留「原始指标入库 + 报告快照」的能力，但要像 gsc-hub 那样控制写入粒度（只存聚合行/紧凑序列，不存每份报告的原始 GSC 大响应）。
2. **SvelteKit / Tailwind / pnpm 工具链**：go_seo 是 Go + 内置 UI，不应引入 Node 构建链；应借鉴的是它的信息架构与交互模式，而非技术栈。
3. **单用户 + loopback 默认**：DB 里 OAuth token 明文，README 自认「expose 后请自行加密」。go_seo 若面向多用户或公网，必须一开始就做 token 加密/密钥管理、登录与审计，不能照搬。
4. **大量与核心无关的商业化模块**：买链接、代理检查、索引付费提交、CLI 发布流程（约一半代码与 82 个测试服务于这些）。go_seo 的计划应聚焦 GSC 分析核心，不要被功能数量带偏。
5. **TypedArray 快照的复杂度**：`portfolio.ts` + `portfolio-store.ts` 的紧凑存储、刷新状态机、万站性能压测，对几十个站点的 go_seo 属于过度工程；可只借鉴「一次宽请求 + 本地切片」的思想，用简单的 SQL 序列存储即可。
6. **俄语优先的双语文案**：界面语言混用（导航英文、按钮俄语）对中文产品是负担；go_seo 应维持中文一致性，只借鉴其 i18n 的结构化方式。
7. **联盟链接与返佣**：出现在 README 和技术文档中，对于要长期维护的可信工具是噪音，不应引入同类模式。

### 9.3 一句话结论

gsc-hub 是本次调研中**最值得 go_seo 逐模块对标的作品**：它的「统一限流 + single-flight + 紧凑日序列 + 纯函数报告 + URL 状态 + 只读 MCP」六件套，可以直接映射到 Go 的 `internal/gsc`、`internal/report`、`internal/ui` 三层；需要主动取舍的是它「不落盘 GSC 数据」的极简哲学——go_seo 有 30+ 报告，应保留持久化历史，但用紧凑聚合而不是原始响应。
