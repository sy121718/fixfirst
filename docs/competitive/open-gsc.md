# OpenGSC 技术分析

> 调研对象：[fenjo26/OpenGSC](https://github.com/fenjo26/OpenGSC)
> GitHub 元数据（2026-11-29 核实）：63 stars，TypeScript，最近 push 2026-11-27，**本次调研中近期活跃度最高的 GSC 项目**。源码 `package.json` 版本 **1.14.0**（2026-11-10），MIT。
> 信息来源与验证边界：codeload tarball 下载多次被网络截断（`gzip -t` 报 `unexpected end of file`），从中断归档 salvage 出 144 个文件（`docs/`、`extension/`、`.github/`），再用 raw 通道补齐 `README.md`（117 KB）、`package.json`、`prisma/schema.prisma`（3071 行）、`src/lib/gscSync.ts`（761 行）、`src/lib/gsc/queryHistoryPlan.ts`、`src/app/api/gsc/sync/route.ts`。**产品定位、数据模型、同步配额、部署有一手源码支撑；UI 组件实现与测试正文未能验证**，下文对测试只陈述 `package.json` 中列出约 170 个测试目标这一事实，不推断覆盖率。

---

## 1. 产品定位

README 直接把对手锁定为 seogets.com 一类「$19–$79/月」的 GSC 聚合 SaaS，主张「一个 5 美元 VPS 替代订阅」。定位是**单工作区、自托管、数据不出 VPS** 的一人运营工具：一个 owner 连接多个 Google 账号，成员通过邮箱密码加入并分 viewer/editor/admin 角色（README:86-93）；README 明确承认**无多租户**、团队/白标层是弱项。

一个重要的边界提醒：项目捆绑了高风险模块——`AI SEO Content Suite`（7 家 LLM 供应商：Anthropic / Z.AI / OpenAI / Gemini / OpenRouter / Kimi / kie.ai）与 `Private Indexer Network`（doorway 页 + UA/DNS 双向验证的 cloaking，README:991 自己声明违反搜索引擎 webmaster 指南、可能导致去索引；架构见 `docs/ARCHITECTURE.md:491-520`：反向 DNS 后必须正向解析回同一 IP，验证通过的爬虫拿到词干拼接的门页并支持 ETag 304）。这两块与合规 SEO 工具定位冲突，go_seo 只应参考其 GSC 数据层。

## 2. 功能矩阵

- **核心 GSC 仪表盘**：多站点聚合、7d/28d/3m/6m/12m/16m 快速区间、环比与同比、标签/置顶/隐藏/排序、CSV 导出、站点健康点、隐私模糊。
- **站点详情四项原生分析**：Striking Distance（position 4–20）、Cannibalization（**精确查询 + Related Intent 两种模式**）、Content Decay 热力图、CTR Benchmark。
- **其他数据源**：GA4 + Microsoft Clarity 集成；Rank Tracker（Serper / DataForSEO / ScrapingRobot，含城市坐标与 local pack 独立字段）；AEO Tracker（ChatGPT / Perplexity / Claude / Grok / Gemini + Google AI Overviews 共六路，三态判定 cited / mentioned / absent）；反向链接与 Ahrefs DR 徽章；Site Audit 内置 BFS 爬虫。
- **AI 与自动化**：MCP Server（`/api/mcp`，Streamable HTTP）、日报告警、PWA 推送、Chrome 侧边栏扩展、白标客户报告、Drops / SERP Monitor / PBN 等长尾模块。
- 界面 8 种语言（README:41-52，含 `zh`）。

## 3. 技术栈与运行形态

`package.json`：Next.js **16.4.6** + React 19.2.4 + TypeScript strict，**Prisma 7.9.1 + `@prisma/adapter-better-sqlite3`**，`better-sqlite3@12.11.1`，`googleapis@^171.4.0`，NextAuth v4，Recharts 3.8.1，Node ≥ 22.12.0。运维栈 PM2 + Nginx + Let's Encrypt + UFW。

架构是**单 Node 进程**：后端全部是 `src/app/api/**` 的 Route Handler，页面全是 client component（`docs/ARCHITECTURE.md:9-13`）。后台任务不用队列：一条路是 fire-and-forget（`POST /api/seo/jobs` 不 await，客户端轮询），一条是进程内 `setInterval`（`aeo-cron`、`rank-cron` 等）；代价是重启丢失在途任务。`heartbeatAt` 字段用来区分「慢调用」与「丢失任务」：付费生成 20 分钟无心跳即标记 `interrupted/error`，**不自动重放**（避免重复计费）。

## 4. 数据模型（`prisma/schema.prisma`，3071 行、约 100 个模型）

与 GSC 直接相关的三张表设计最值得 go_seo 细看：

1. **`DailyMetric`（:639）**：按 `(siteId, date, url, query, searchType)` 存储，`searchType ∈ web|discover|news|image|video`。注释明确警告：只有日期汇总行（`url='' query=''`）按类型分别同步；读汇总行**必须按 type 过滤**，否则 web 聚合会被算五遍。索引含 `(siteId, searchType, date)`。
2. **`QueryPageDaily`（:670）**：按 site × day × query × page 存，**每次同步整体替换**，只保留 `QUERY_PAGE_DAILY_DAYS` 窗口（约 28 天），专门服务 Related Intent 的「某天哪个页面赢了某查询」。
3. **`QueryDaily`（:692）**：按 site × day × query 长期累积（不含 page，保持小体积且 impressions 精确），注释称可长于 GSC 自身约 16 个月；`posWeighted` 存 Σ(position × impressions)，跨天相加后再除以 Σimpressions 才是 GSC 自己展示的周期位置——**不能把日均值再平均**。

`Site` 模型（:175）有一批语义严谨的字段：`queryHistoryFrom`（回填游标）、`lastGscSyncAt`（**只在 web 汇总调用成功后更新**，绝不用最新指标日期推断，因为 GSC 滞后 2–3 天）、`market` 可空且「null 不等于美国」、`archivedAt`（来自 `sites.list` 消失）。

配额相关表：`InspectionQuota`（:2463，按 property × 洛杉矶日期记 `used/auto/errors/exhaustedAt`）、`DrCache`（7 天）、`KeywordMetricCache`（:1565，主键 `keyword+country+provider`，`payload` 存原始行，避免供应商加字段就要迁移）、`EnginePortfolioCache`（:13，`userId+engine+period`）。`docs/METRICS.md` 描述付费指标走「缓存 → 转售 API → live」三层路由，并有 reserve-then-reconcile 的额度记账。

## 5. GSC API 接入、缓存与配额（`src/lib/gscSync.ts`）

**授权**：service account JWT 或 OAuth refresh token，scope 均为 `webmasters.readonly`；refresh token 失效会更新 Account 表并要求重新登录。

**同步分步**：① 五种 searchType 的日期汇总（`rowLimit: 25000`）；② date × page（`GSC_ROW_LIMIT=25000`，页数受常量上限约束）；③ 90 天 query × page 汇总；④ date × query × page；⑤ 查询历史回填。

**历史回填节拍**（`src/lib/gsc/queryHistoryPlan.ts`，设计最精巧的部分）：`HISTORY_DAYS=480`、`TAIL_DAYS=7`、`CHUNK_DAYS=30`、`CHUNKS_PER_SYNC=4`——每次同步**重写最近 7 天尾巴**（GSC 会修订最新 3 天），外加最多 4 个 30 天回溯分片；一个大站点分几次同步填满 480 天，避免单次 burst 撞配额。回填撞配额后暂停数小时（`QUERY_HISTORY_QUOTA_PAUSE_MS`），但尾巴照常刷新。

**重试**：`withQuotaRetry` **只对配额错误重试**，起步等待 20 秒（短期配额按 10 分钟窗口计，1 秒重试必然再失败）；token 吊销等非配额错误直接上抛。

**引擎缓存**：Bing/Yandex 组合视图存 `EnginePortfolioCache`，`?refresh=1` 才走 live；引擎限流时可能返回 HTTP 200 + 空 body，`fetchNonEmpty()` 专门重试这种情况，并发压到 3，并用上一次 snapshot 做 sticky merge，避免偶发失败把卡片清空（`docs/ARCHITECTURE.md:458-490`）。

## 6. 部署与测试

一行命令安装：`curl -fsSL https://raw.githubusercontent.com/fenjo26/opengsc/main/install.sh | sudo bash`，克隆到 `/root/opengsc`，自动装 Node 24 LTS、PM2、Nginx、Certbot、UFW。最低 1 vCPU / 1 GB + swap / 10 GB SSD，要求域名（Google OAuth 不接受裸 IP）；Turbopack 构建峰值约 2.4 GB，脚本在 RAM+swap < 3 GB 时自动建 4 GB swapfile（README:608）。`DATABASE_URL` 必须绝对路径 `file:/root/opengsc/data/prod.db`。

备份流程值得单独记一笔：`VACUUM INTO` + `integrity_check`，可选 gzip + AES-256-CBC / PBKDF2-SHA256 **200,000 次迭代**加密后 SFTP 上传并 pin host key，保留 1–90 天。

测试：`package.json` 的 `test:unit` 列出约 170 个测试目标（含 `periodCompare.test.ts`、`queryHistoryPlan.test.ts`、`gscFailure.test.ts`、`backup/crypto.test.ts`，部分为通配符目录），另有 `check:i18n`、`check:release`；salvage 未包含测试正文，**实际覆盖率与通过情况无法验证**。

---

## 7. 补充细节：同步健康、付费额度与运维纪律

为了让读者能直接对照实现，这里把代理从源码中提取但上文未展开的几个机制单列：

**（1）同步健康与 archivedAt 的语义。** `Site.lastGscSyncAt` 只在 web 汇总调用成功后写；`archivedAt` 不是用户手动归档，而是该 property 从 `sites.list` 响应中消失时自动打标。这意味着「GSC 最近一次给我数据是哪天」和「这个站点是否有最新数据」是两个独立信号。go_seo 若做「同步状态」报告，应分列 `last_sync_attempt_at`、`last_sync_success_at`、`data_through_date` 三个字段，而不是用一个 `updated_at` 混表示。

**（2）付费指标的 reserve-then-reconcile 记账。** `docs/METRICS.md` 描述的路由顺序是「本地缓存 → 转售 API → live」，调用前先预留额度、调用后按真实消耗对账；`KeywordMetricCache` 的 payload 直接存供应商原始 JSON，`DrCache` TTL 7 天，`EnginePortfolioCache` 按 `(userId, engine, period)` 缓存组合结果。这套做法适用于任何按次计费的第三方数据（DataForSEO、Serper、LLM），go_seo 若开放 BYOK 富化报告，建议照此建立「预留 → 对账 → 失败释放」的账本，而不是简单 `if cache miss then call`。

**（3）sticky merge 防偶发失败清空卡片。** Bing/Yandex 在限流时可能返回 HTTP 200 但空 body，`fetchNonEmpty()` 专门重试；仍失败时用上一次 snapshot 与本次结果做 sticky merge，并把并发压到 3。这是一种「宁可显示旧数据也不要显示空数据」的取舍，与 gsc-hub 的 `pending`/`error` 状态展示形成对照：gsc-hub 选择诚实显示「待刷新」，OpenGSC 选择保留旧快照。go_seo 可根据报告类型分别采用——趋势图适合 sticky，实时指标适合 pending。

**（4）进程内任务的 heartbeatAt。** fire-and-forget 任务每 20 分钟无心跳即标记 interrupted/error 且不自动重放。付费生成类任务尤其需要这条规则：重放意味着重复计费。go_seo 若把 AI 报告生成做成异步任务，应有同样的「不自动重放付费操作」策略，并把它显式写在 UI 文案里。

**（5）备份流程的可执行性。** `VACUUM INTO` 生成一致性副本 → `PRAGMA integrity_check` → gzip → AES-256-CBC（PBKDF2-SHA256 200,000 次迭代）→ SFTP 上传并 pin host key → 按 1–90 天保留。这是本次调研中最完整的 SQLite 备份方案，go_seo 的运维文档可直接抄这个顺序（密钥管理部分需按自身部署环境调整）。

## 8. 对 go_seo 的借鉴分析

### 8.1 值得借鉴

1. **`DailyMetric` 的 searchType 隔离**：五类搜索结果分别同步、读汇总必须带 type 过滤，否则 web 数据被算五遍。go_seo 若存多 searchType 指标，应在 schema 层强制这一约束（复合唯一键 + 查询层封装），并写单测防回归。
2. **`posWeighted` 加权位置语义**：周期 position = Σ(position×impressions)/Σimpressions，绝不能对日 position 再平均。go_seo 的「平均排名」报告应核对是否用了正确聚合，这是很容易出错且影响所有排名类报告的细节。
3. **三层指标表分工**：`QueryPageDaily`（28 天窗口、整体替换，服务细粒度弹窗）+ `QueryDaily`（长期累积、不含 page，服务历史趋势）。go_seo 有 30+ 报告，正需要这种「细粒度短期 + 粗粒度长期」的物理分层，避免一张大表既撑历史又撑交互。
4. **480 天回填节拍**：尾巴 7 天重写 + 每次 4×30 天分片 + 配额暂停数小时。这是把 GSC 长历史纳入日调度而不撞配额的可复制方案，比「一次性拉 16 个月」稳健得多；go_seo 可把它实现为带 `query_history_cursor` 字段的增量任务。
5. **`withQuotaRetry` 起步 20 秒、只重试配额错误**：尊重 GSC 短期配额的 10 分钟窗口；非配额错误（token 吊销）快速失败。
6. **`lastGscSyncAt` 独立于数据日期**：只在 web 汇总成功后更新，避免把 GSC 2–3 天的数据滞后误判成同步故障。go_seo 的同步状态展示应照此设计（同步健康 vs 数据新鲜度是两件事）。
7. **`exhaustedAt` 按日熔断**：InspectionQuota 按 property × 日期记录用量与耗尽时间；go_seo 的 URL Inspection 类功能应有同样的本地配额账本。
8. **`payload` 存第三方原始行**：KeywordMetricCache 不预先映射字段，供应商加字段不需要迁移；适合 go_seo 对接易变的第三方 API。
9. **备份一致性**：更新前 `VACUUM INTO` + `integrity_check`，加密备份参数明确（PBKDF2 200k 迭代、SFTP host key pinning）。go_seo 的 SQLite 备份脚本可直接借鉴这个顺序。

### 8.2 不适合借鉴

1. **规模与复杂度不匹配**：OpenGSC 是单一 GSC-first 应用却有 100 个 Prisma 模型；go_seo 已有 30+ 报告，照搬「单进程 + Route Handler + 进程内 setInterval」只会重演复杂度爆炸。
2. **付费指标三层转售路由 + cloaking 索引网络 + PBN**：与合规 SEO 工具定位冲突，务必隔离或剔除。
3. **浏览器 localStorage 作主工作存储**（SEO 工具结果最多 40 条、防抖镜像到服务端）：对 go_seo 的内置 UI 没有意义，报告数据应统一走 SQLite。
4. **fire-and-forget + 进程内定时器**：Go 里应改为带 `context` 超时 + 持久化任务表 + 心跳，否则 goroutine 泄漏与重启丢任务更难排查。
5. **Next.js/Prisma/PM2 运维栈**：与 Go + SQLite + 单二进制的形态不兼容，只借鉴数据模型与配额算法。

### 8.3 一句话结论

OpenGSC 的价值集中在**指标分层建模**（searchType 隔离、加权 position、短期/长期分表）与**480 天分片回填 + 配额熔断**：这两块是 go_seo 规划「历史数据底座 + 日级同步」时最值得逐条对照的设计；其庞大的商业化模块与单进程架构则应明确排除。
