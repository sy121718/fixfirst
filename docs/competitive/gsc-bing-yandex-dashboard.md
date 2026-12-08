# gsc-bing-yandex-dashboard 技术分析

> 调研对象：[chainepic/gsc-bing-yandex-dashboard](https://github.com/chainepic/gsc-bing-yandex-dashboard)
> GitHub 元数据（2026-11-29 核实）：86 stars，TypeScript，最近 push 2026-10-12。产品代号 `search-triad`，`package.json` 版本 **0.3.1**，MIT，© 2026 Chainepic LTD。
> 信息来源与验证边界：原始 tarball 18 MB 下载截断，salvage 出 174 个文件（含完整 `apps/web/src` 与 `docs/`：README 329 行、`schema.ts` 153 行、`sync.ts` 241 行、约 40 个 React 组件、`i18n.ts` 1440 行），并用 raw 补齐 `packages/connectors/src/gsc.ts`（7644 字节）。`packages/connectors/src/bing.ts`、`packages/core` 源码与部分中文文档未拿到；GitHub API 配额已用尽，star 数沿用搜索时结果。下文对未验证部分明确标注。

---

## 1. 产品定位

README:31 一句话定位：**"One SQLite database, three official webmaster APIs, zero third-party SEO SaaS for GSC"**——只接 Google / Bing / Yandex 三家**官方** Webmaster API（任意 1–3 个引擎组合），同步 28/56/90 天指标，产出仪表盘与每日 Markdown/JSON digest（webhook 或 SMTP）。v1 明确 out-of-scope：GA4、Yandex Metrica、sitemap 提交、多租户、多席位。

商业上采用 open-core：OSS 版 MIT 自托管全功能，云端提供托管与计量 AI（`docs/OPEN-CORE.md`、`docs/DUAL-TRACK.md`），并规定「云不得通过删减 MIT 代码来交付」。

与本次调研的其他项目相比，它是**唯一以 SQLite 为核心**且同时覆盖三引擎的（gsc-hub 只做 GSC + 少量 Bing、OpenGSC 只做 GSC、crawlseo 用 Postgres）。对 go_seo 的「Go + SQLite」形态有特殊的架构参考价值。

## 2. 功能矩阵

- **四步 Setup 向导**：可跳过任意引擎。
- **Overview**：7/28 天各引擎点击/展示、迷你走势、跨引擎告警。
- **Sites**：周同比并排。
- **Site detail**：分引擎趋势 + query/page 涨跌榜（movers）。
- **Keywords**：统一表（engine + host + clicks + impressions + position + Δ）。
- **Digest**：历史、预览、手动生成推送；进程内 cron 默认 **09:00**（时区可选）。
- **`docs/API-MATRIX.md`（32 行）能力边界**（很有参考价值）：GSC 支持 URL Inspection、query/page movers；Bing 靠 API key，`GetRankAndTrafficStats`/`GetQueryStats`/`GetPageStats`/`GetUrlInfo`，唯一写操作 `SubmitUrl` 需 Settings 开关 + UI 确认 + 写 `audit_log`；Yandex 用 OAuth + `webmaster:hostinfo`/`webmaster:verify` 两个 scope，有 SQI 与 host summary，但**没有** GSC 式逐 URL 检查、也没有 page movers。**默认全程只读**。
- **AI 很轻**：规则引擎产出建议，可选 Ollama 兼容本地 LLM 润色（默认关闭、最多 8 条、temperature 0.2、60 秒超时、逐条调用），另有 Report AI（BYOK）。

## 3. 技术栈

`apps/web/package.json`：Next.js ^15.1.6 + React 19，**Drizzle ORM ^0.39.3 + better-sqlite3 ^11.8.1**，`googleapis ^144.0.0`，`node-cron ^3.0.3`，zod ^3.24.1，Tailwind ^3.4.17；lint 只有 `tsc --noEmit`。pnpm workspace 拆出 `packages/connectors`（引擎客户端）与 `packages/core`（digest builder）。

## 4. 数据模型（`apps/web/src/server/db/schema.ts`，153 行、11 张表）

`settings`、`sites`、`sync_runs`、`metric_daily`、`keyword_snapshot`、`digests`、`page_snapshots`、`audit_log`、`host_engine_meta`、`watchlist`、`report_ai_reports`。

关键约束：

- `sites`：`(engine, property_id)` 唯一索引——同一引擎不同站点、同一站点不同引擎都清晰区分。
- `metric_daily`：`(engine, site_id, date)` 唯一键，每日指标 upsert。
- `keyword_snapshot`：`(engine, site_id, as_of, query, window, kind)` 唯一键，`window` 默认 `"week"`，`kind` 区分 query/page。
- `sync_runs.detail_json`：存 `{total, completed, errors:[...]}` 逐站进度与失败明细。

DB 客户端（`db/client.ts`）用 better-sqlite3 打开并设 `journal_mode = WAL`；**手写 `CREATE TABLE IF NOT EXISTS` 初始化 + 轻量迁移**（`PRAGMA table_info` 检测后 `ALTER TABLE`，并重建 `keyword_snap_unique` 索引）。取舍：零迁移工具依赖，但迁移逻辑全部自己维护。

## 5. 同步、缓存与配额（`apps/web/src/server/sync.ts`）

`runSync()` 流程：`sync_runs` 插入 running 行 → 查出所有 enabled 站点 → **串行**逐站 `fetchSite()` → `persistSite()` 对每日指标做 `onConflictDoUpdate` → **先 `DELETE` 该 site 全部 `keyword_snapshot`** 再写入 query gains/losses 与 page gains/losses 四类行 → 写 `hostEngineMeta` JSON。单站失败只记入 `detail.errors` 并继续，部分成功是常态；UI 显示诸如 `Syncing 3/12…`、`Synced 10/12 sites; 2 failed` 的进度文案。凭据由 `loadSecrets()` 读取，用 `APP_SECRET` 以 AES-256-GCM 加密后落在 `./data`。

GSC connector（`packages/connectors/src/gsc.ts`）支持 service account JWT 或 OAuth refresh token，scope 仅 `webmasters.readonly`；`queryRows()` 默认 `rowLimit=25000`，但**同步路径实测调用**是：日期序列 `["date"]` 限 1000、query movers 本周/上周各 1000、page movers 本周/上周各 1000——**没有 `startRow` / pageToken 翻页循环**。

`docs/ops/SYNC-AND-HISTORY.md` 对配额缺口的诚实度值得单独表扬：明确写「**没有**自动 429 重试／指数退避，站点间串行是唯一的节流」；自动 backoff、jitter、从失败站点续跑**均未实现**；当前恢复策略是「等几分钟到几小时，再点 Run sync」；并说明 GSC 数据滞后约 2 天、Yandex 约 3 天，窗口升到 90 天必须重跑同步回填，不会魔法导入多年存档。**把已知缺口写进可执行运维文档**本身就是一种成熟的产品实践。

## 6. 部署、UI 与测试

本地：Node 20+ / pnpm 9+，`pnpm dev` 后打开 `http://localhost:3847/setup`。Docker：`APP_SECRET=$(openssl rand -hex 32) PANEL_PASSWORD='...' docker compose up --build`，数据持久化到 `./data`；健康检查 `GET /api/health` 免鉴权；entrypoint 拒绝空或占位 `APP_SECRET`。镜像基于 `node:22-bookworm-slim` + pnpm 9.15.0，暴露 3847。可选 Basic Auth（`PANEL_PASSWORD` 或 `BASIC_AUTH_USER/PASSWORD`），给出 Caddy/nginx 反代片段。

UI 约 40 个组件，`src/lib/i18n.ts` 1440 行支持英中双语；`docs/screenshots/` 约 19 MB，**每个页面都有 EN 与 `*-zh.png` 双份截图**（Overview / Sites / Keywords / Site detail / Digest / Settings / Guide / Setup / First-run / Recommendations / FAQ / Inspect / Prompt）；`ALLOW_DEMO_SEED=1` 用 example.com 造演示数据。

测试是明显短板：`package.json` 只有 `lint: tsc --noEmit`，salvage 中**没有任何 `*.test.*` 文件**；README 提到 `pnpm test:smoke` 且 `apps/web/scripts/smoke-auth.ts` 存在，v0.3.1 release 说明 CI 跑 lint/build/smoke——即**只有端到端冒烟，没有单元测试**。成熟度应评估为「早期 MVP，产品化文档优秀，测试薄弱」。

---

## 7. 补充细节：摘要产物、认证边界与文档纪律

上文未展开但值得单独记录的几个点：

**（1）Digest 产物形态。** 每日 digest 同时产出 Markdown 与 JSON 两种格式，可由 webhook 或 SMTP 推送；进程内 cron 默认 09:00 且时区可选。这与 go_seo 的「SEO 报告」场景高度相关：同一个报告同时提供「人读的 Markdown」和「机器读的 JSON」，比只做 HTML 页面更容易接入 Slack/邮件/自动化。JSON 的结构稳定后还能作为 API 契约，供 MCP/CLI 复用。

**（2）写入操作的双重确认与审计。** 三家引擎中只有 Bing 的 `SubmitUrl` 是写操作，代码路径要求「Settings 开关 + UI 确认 + 写 `audit_log`」三者同时满足；默认全程只读。这张能力矩阵（`docs/API-MATRIX.md` 32 行）把「哪个引擎支持什么」压缩到一页，也把「哪些操作会花钱/会改数据」显式化。go_seo 若未来加入 sitemap 提交、URL 检查提交、索引推送等写操作，应照此设计开关与审计轨迹，而不是直接在报告页放按钮。

**（3）AI 的克制用法。** 规则引擎先产出结构化建议，可选 Ollama 兼容的本地 LLM 只负责润色（默认关闭、最多 8 条、temperature 0.2、60 秒超时、逐条调用）；另有 Report AI 走 BYOK。这与 OpenGSC 的 7 家 LLM + AI 内容套件形成对照。go_seo 已有 AI 报告能力，建议采取 chainepic 的分层：规则先给出确定性结论，LLM 只在表达层增强，且不把 LLM 结果作为唯一数据源。

**（4）凭据加密与启动校验。** `loadSecrets()` 用 `APP_SECRET` 以 AES-256-GCM 加密凭据后写入 `./data`；Docker entrypoint 拒绝空值或占位符 `APP_SECRET`，健康检查 `GET /api/health` 免鉴权。这是很小的防御性设计，但能避免「用默认密钥跑了一年才发现」的事故。

**（5）截图即文档。** `docs/screenshots/` 约 19 MB，每个页面都有 EN 与 `*-zh.png` 双份截图，覆盖 Overview / Sites / Keywords / Site detail / Digest / Settings / Guide / Setup / First-run / Recommendations / FAQ / Inspect / Prompt；配合 `ALLOW_DEMO_SEED=1` 的 example.com 演示数据，用户不需要真实凭据就能评估产品。go_seo 的 `docs/` 已有 01-05 系列文档，补一页「截图 + demo 数据命令」的成本很低。

**（6）诚实的缺口文档。** `docs/ops/SYNC-AND-HISTORY.md` 直接写「没有自动 429 重试、没有指数退避、没有断点续跑、窗口改到 90 天必须重跑同步」，并给出当前恢复动作「等几分钟到几小时再点 Run sync」。这种把未实现项写成可操作运维说明的做法，比含糊的「已知问题」章节对读者有用得多。

## 8. 对 go_seo 的借鉴分析

### 8.1 值得借鉴

1. **`engine` 列统一多引擎数据**：用 `(engine, site_id, date)` 和 `(engine, site_id, as_of, query, window, kind)` 把三家 Webmaster 数据塞进同一套表与统一 JSON 输出。go_seo 若未来接 Bing/Yandex，这个抽象可直接映射到 SQLite schema，避免为每家引擎建独立报表体系。
2. **`sync_runs` 持久化逐站进度**：`detail_json = {total, completed, errors:[...]}` 且部分成功照常展示。比「整体成功/失败」实用得多；go_seo 的多报告刷新也应有逐项状态与失败明细。
3. **28/56/90 窗口只作为配置桶**：movers 恒定 week-over-week，避免把窗口语义污染到所有报告。go_seo 的 30+ 报告若支持自定义周期，值得照此收敛语义。
4. **尊重引擎数据新鲜度**：GSC ≈ today−2、Yandex ≈ today−3，并在 FAQ 中解释；go_seo 的报告日期范围应显式处理滞后，而不是让用户以为「今天的数据应该有」。
5. **`docs/API-MATRIX.md` 能力矩阵**：一张表写清每个引擎能做/不能做什么；「默认只读、唯一写操作需双重确认并审计（`audit_log`）」的策略。go_seo 若开放提交 sitemap 等写操作，这是最小权限范本。
6. **每页双语截图 + 演示数据脚本**：产品化成本低、效果好；go_seo 的中文文档可参考这种「截图 + 一键 demo 数据」的组合。
7. **open-core 边界文档**：`DUAL-TRACK.md` 规定 WIP 上限 2 个并行项、分 backlog 标签，对维护商业分支有参考价值（若 go_seo 未来有类似计划）。

### 8.2 不适合借鉴

1. **体量与韧性不足**：11 张表、无分页、无 429 退避、无断点续跑，无法承载 go_seo 30+ 报告的复杂度；这是「明确承认缺口」的早期项目，不是成熟蓝本。
2. **`persistSite()` 先整表 DELETE `keyword_snapshot` 再写**：历史涨跌数据全部丢失。go_seo 若要做趋势报告必须改成按 `(engine, site, as_of, window)` 累积，绝不能照抄这个清空逻辑。
3. **无退避/无续跑**：Go 侧应直接用 `net/http` + 指数退避 + `context` 超时 + 失败站点续跑补齐；这正是 Go 比 Node 更容易做好的部分。
4. **手写 CREATE TABLE 式迁移**：schema 频繁演进时风险高；go_seo 已有 `migrations/` 目录，应继续用显式有序迁移。
5. **Next.js + pnpm workspace**：与 Go 内置 UI 完全不兼容，只能借鉴数据结构与运维文档。
6. **无单元测试**：不能作为测试实践的参考对象。

### 8.3 一句话结论

chainepic 的核心参考价值是**三引擎统一 schema（`engine` 判别列）+ `sync_runs` 逐站进度持久化 + 明示能力边界与已知缺口的运维文档**；其「先删后写、无退避、无单测」的做法应作为反面案例，go_seo 需要用累积式快照、指数退避和显式迁移来替代。
