# 竞品横向对比与 go_seo 规划输入

> 日期：2026-11-29。本文汇总 `docs/competitive/` 下的逐项目深度解析，服务于 `go_seo` 下一轮产品规划。所有结论均可追溯到各项目文档；**不把竞品的营销数字当作事实**。

## 1. 调研对象与一句话定位

| 项目 | 类型 | 一句话定位 | 详细文档 |
|---|---|---|---|
| **fuckseo.io** | 闭源 SaaS | GSC 数据增强面板：波动归因 + 28 个 MCP 工具 + 多引擎只读接入 + 浏览器插件体检 | [fuckseo-io.md](fuckseo-io.md) |
| **every-app/open-seo** | 开源（MIT，29k★） | Semrush/Ahrefs 的开源替代，自带 DataForSEO API key，Cloudflare/Docker 自部署，**87 个 MCP 工具** + Agent Skills | [open-seo.md](open-seo.md) |
| **tod-zhang/fuck-competitors** | 开源 | FastAPI + SQLite 自托管，监控竞品 sitemap 每一次页面变更并沉淀变更事件流 | [fuck-competitors.md](fuck-competitors.md) |
| **izzipizzy/gsc-hub** | 开源（25★） | **与 go_seo 定位最接近**：自托管 GSC 多账号中心 + SQLite + 内置 UI，一次取全历史 + 本地切片 | [gsc-hub.md](gsc-hub.md) |
| **crawlseo/crawlseo** | 开源（728★，MIT） | GSC 数据落库 + 自建爬虫 + CWV + Bing + 只读 MCP，数据库任务队列与 BYOK 加密的工程范例 | [crawlseo.md](crawlseo.md) |
| **fenjo26/OpenGSC** | 开源（63★，MIT） | 近期最活跃 GSC 项目：100 模型、480 天分片回填、配额熔断、加权排名语义 | [open-gsc.md](open-gsc.md) |
| **chainepic/gsc-bing-yandex-dashboard** | 开源（86★） | 唯一"SQLite + 三引擎统一 engine 列"设计，逐站同步进度；反面教材：无退避/无单测 | [gsc-bing-yandex-dashboard.md](gsc-bing-yandex-dashboard.md) |
| **leopard627/fire-your-seo-agency** | 纯提示词 skill | 把代理 workflow 编成 6 Phase 提示词，SEO/AEO/GEO/LLMO/NEO 五 lane，核心是"诊断→实施→14 天复测"闭环 | [fire-your-seo-agency.md](fire-your-seo-agency.md) |
| **umutxyp/Seo-Promt-Master** | 零依赖 CLI + skill | 80 KB Node 单文件 CLI 做 60+ 项确定性检查，RFC 9309 robots 矩阵 + 可解释评分 + CI gate | [seo-prompt-master.md](seo-prompt-master.md) |
| **mykpono/ultimate-seo-geo** | 重度脚本集 | 77 个 Python 脚本、22 项权重、GitHub Action 门禁，强证据契约 + Wilson 区间引用采样 | [ultimate-seo-geo.md](ultimate-seo-geo.md) |

## 2. 关键判断（先看结论）

1. **竞品不在同一个赛道**。fuckseo.io 和 open-seo 是"数据面板/分析平台"；三个 skill 仓库是"审计规则与方法论"。go_seo 当前更像前者（GSC/GA4 取数 + 28 报告 + 15 MCP 工具），但产品任务书的目标覆盖后者（抓取、审计、GEO、内容工作流）。规划时要明确：**go_seo 的主战场是"本地/自托管的 SEO 数据工作台"，不是再做一个网络爬虫审计器**。

2. **go_seo 的基础能力不弱**：已完成 T01–T12、59 顶层命令/128 帮助入口契约冻结、15 MCP 工具、28 报告、15 个原生 SEO Skills、真实 GSC/GA4 登录验证。与竞品相比，差距不在"有没有功能"，而在**交互层的数据叙事**与**AI 开放接口的丰富度**：
   - fuckseo.io 有 28 个 MCP 工具（go_seo 15 个）+ 7 个提示词模板 + 波动贡献拆解 + 时间轴笔记 + 多引擎 + 浏览器插件；
   - open-seo 把工具数堆到 87 个并配 Agent Skills 安装器 + Cloudflare/Docker 双部署；但文档自己也承认工具爆炸带来 schema token 压力——**数量不是目标，结构才是**；
   - 三个 skill 仓库在"finding 证据契约、评分可解释、模式隔离、复测闭环"上有大量可复制的规则设计。

3. **最大的可借鉴杠杆是 MCP**：把 go_seo 已有的 28 报告包装为工具 + 提示词模板，并坚持"工具只汇报数字、日期与口径，不给建议、不猜原因"的纪律。fuckseo.io 的 28 工具清单几乎是 go_seo 现有报告的镜像，是现成的产品对照表。open-seo 的工具对象结构（`{name, config{Zod in/out, annotations, _meta}, handler}` + `readOnlyHint`/`destructiveHint`/`openWorldHint`）可直接映射到 go_seo 已有的 UI/CLI/MCP 共用 Dispatcher 与 `internal/policy` 审批分级。

4. **要警惕伪精确**：三个 skill 仓库的 GEO 数字（134–167 词块、44.2% 引用、2× 引用率、154 万曝光等）都是二手数据或作者自述，且与它们自己引用的 Google 官方指南矛盾。go_seo 应把这些作为"内容建议"，绝不做评分项或宣传指标。

5. **数据诚实性是低成本高回报的差异化**：fuckseo.io 用整整一个帮助页解释 CTR 口径、排名加权、匿名查询、行数上限、缓存时效、Discover 差异。这种"把限制显式化"的设计比多加一个图表更能建立信任，也天然契合 go_seo 的 contract/evidence 文化。open-seo 的"缺失指标写 unknown、不编造"Skill 硬规则、ultimate-seo-geo 的"展示但不加权"纪律，是同一原则的另外两种落地方式。

6. **最值得逐模块对标的是 gsc-hub**：同为自托管 GSC + SQLite + 内置 UI，其"六件套"可直接映射到 Go 三层——一次取全历史 + 本地切片、纯函数分析层 + 集中阈值、统一限流（账号/项目/全局 + 429 退避）、single-flight 缓存与 token 刷新、URL 即状态、只读 MCP 挑 8–10 个高频报告。要主动取舍的是它"完全不落盘 GSC 明细"的极简哲学：go_seo 有 30+ 报告，应保留持久化，但**只存紧凑聚合序列，不存每份报告的原始大响应**。

7. **两个高价值的数据结构模式**（来自新到文档）：
   - **变更事件流一等公民**（fuck-competitors 的 `Change` 表）：go_seo 现有 30+ 报告多为即时横切面，缺跨周期事件流；引入 `change_log(report_type, ref_id, kind, detected_at, detail)` 可同时支撑异动报告、新页面/掉出 Top10、排名波动，也是 `get_changes/get_diff/get_page_history` 类 MCP 工具的数据基础。配"基线静默"策略：首次接入数据源只建基线、不产生伪异动。
   - **共享站点记忆**（open-seo spec 0010）：`site_context_sections` + `site_competitors` + `site_key_pages` + `research_log`，所有写入带 `updated_by: user|agent|mcp` 来源，研究日志 30 天时效用于"避免重复付费"。go_seo 的 `internal/knowledge` 与站点上下文正需要这种"人可查看纠正、Agent 可复用"的共享层。

## 3. 功能矩阵对标

| 能力维度 | go_seo 现状 | fuckseo.io | 开源审计类 skill | 差距与方向 |
|---|---|---|---|---|
| GSC 数据报告 | 28 报告 + 主报告 sections，契约冻结 | 14 类页面，含衰减热图/新页/蚕食/striking distance | GSC 导出后处理为主 | go_seo 领先；补齐"波动贡献拆解"交互与匿名查询可视化 |
| 多站点总览 | sites / portfolio 类命令 | portfolio 5 工具（汇总/追踪/笔记/衰减/新鲜站点） | gsc-hub 多账号跨账号聚合 + sparkline 卡片 | 可按 5 个 portfolio 工具补 MCP 组合查询；抄站点卡片 UX |
| GSC 取数与限流 | provider 适配器已有 | 服务端按日缓存到当天结束 | gsc-hub 统一限流 + single-flight + 一次取全历史；crawlseo 队列去重 + 去惊群 | **高优先级**：补 `internal/gsc/limiter.go` 与 single-flight，避免报告 fan-out 打爆配额 |
| MCP 工具数 | 15 | 28 + 7 prompts + OAuth 30 天滚动令牌 | prompt 型无服务 | **补到 25–30 个**，加 prompts 与授权管理；工具 schema 复用 report-*.json |
| 笔记/时间轴 | notes/update-correlation 已有 | 变更笔记 + 图上快捷创建 + 前后 14 天 + 到期提醒 | 14 天复测闭环 | 强化"点图建笔记、点笔记看对比"交互与 `measurement_scheduled_at` 字段 |
| 正则预设/分组 | segment-impact / query-cluster | 账号级 6 内置预设 + 站点级页面分组 + RE2 筛选 | 无 | 补 UI 预设管理与跨站/站级两层作用域 |
| 索引检查 | index-coverage / url-inspect | 工具页逐条 URL Inspection，结果只存浏览器当日，2,000/天 | 软 404 探测 | 做"检查器"工具页，本地缓存 + 配额提示 |
| 多引擎 | Bing/GA4/Clicky/Simple/DataForSEO/Ahrefs provider 协议 | Bing + Yandex 只读接入，三引擎汇总 | 无 | go_seo 覆盖更广但 Yandex 缺；按 provider 协议补一个即可 |
| 变更事件流 | 报告即时计算为主，跨周期事件流弱 | 变更笔记 + 图上时间轴 | fuck-competitors `Change` 表为一等公民 | 引入 `change_log` 表 + 基线静默，支撑异动/新页/排名波动报告 |
| 技术审计/抓取 | crawl/JS 渲染/规则/内链/perf | 无（纯 GSC） | **核心能力**：60+ 检查、RFC 9309 爬虫矩阵、软 404、hreflang 互指 | go_seo 引擎已在，需补检查项清单与评分 rubric |
| 评分体系 | 报告型输出，无统一 health score | 无评分 | P1/P2/P3 + 12/5/1 权重 + P1 封顶 60；22 项 CHECK_WEIGHTS | 建统一 Finding 契约与可解释权重表，区分"计分/仅展示" |
| GEO / AI 可见性 | ai-referrals / content-optimization | 插件内 AI 爬虫 robots 放行 + HTML/DOM 词数比 | 五 lane / GEO score / Wilson 引用采样 | 做**本地轻量体检 + 服务端深度报告**分层，拒绝伪精确数字 |
| 证据与复测 | contract/evidence/provenance | 口径页 + 缓存策略 | finding 七字段 + 复测预约 + 15% 随机复核 | 把 provenance 扩展为 Confidence/Falsifiability/LeadingIndicator + 复测字段 |
| 浏览器插件 | 明确非目标 | GSC Analytics：这一页/整站/体检 | 无 | 暂不做；但其"本地检查不上报"理念可落到 CLI/桌面 |
| 自部署/多租户 | PostgreSQL 唯一主库、workspace/site 隔离 | SaaS，用户自带 Google OAuth，不存 GSC 数据 | 无服务端 | go_seo 定位独特，保留 SQLite/PG 本地存储路线，不照搬 SaaS |
| Agent Skills | 15 个原生工作流 | MCP 提示词模板代替 skill | skill 即产品 | 补"提示词模板 + 工具"组合，确保 AI 只拿数字不造结论 |

## 4. 从竞品映射出的 go_seo 行动清单（按优先级）

> 具体代码级映射见各项目文档第 7 节；此处只排优先级与验收方式。

### P0：一个迭代内可完成，效果最直接

1. **MCP 扩展到 25–30 工具 + 7 提示词模板**
   - 以 `docs/reference/report-*.json` 为 schema 基础，把 28 报告逐一套成 tool。
   - 加 portfolio 类组合工具（summary/rank tracking/notes/decay overview），参考 fuckseo.io 的 5 个全盘工具。
   - 提示词模板坚持"只报数字 + 日期 + 口径，不给建议、不猜原因"。
   - 验收：每个工具有契约测试；模板输出 fixture 断言无建议句。

2. **统一 Finding 契约 + 计分/展示分离**
   - 字段至少：`Severity / Category / Rule / Evidence / URL / ObservedAt / Confidence / Falsifiability / LeadingIndicator / scored`。
   - 权重集中常量表，Go 单测校验文档/UI 展示与代码一致；P1 封顶等启发式明确标注。
   - 验收：所有报告 findings 通过统一 validator；无证据的 LLM 文本不得写数值。

3. **数据口径元信息**
   - 每个报告输出附：数据截止日、行数上限提示、CTR/排名算法说明、匿名查询占比（若适用）。
   - 验收：报告 JSON 含 `metadata.methodology`；UI 能看到口径说明。

3b. **共享站点记忆 + 变更事件流两张表**（来自 open-seo / fuck-competitors）
   - `site_context_sections` / `site_competitors` / `site_key_pages` / `research_log`（带 `updated_by` 与 30 天时效）+ `change_log`（带 `detected_at` 与基线静默）。
   - 验收：Agent 写值可追溯到来源；新数据源首屏无伪异动；重复付费前查 research log。

3c. **GSC 取数层三件套**（来自 gsc-hub / crawlseo）
   - `internal/gsc/limiter.go`：账号/项目/全局三级滑动窗口 + 429/503 退避 + Retry-After；same-site token 刷新 single-flight，401 标记 revoked。
   - `internal/gsc/cache.go`：singleflight 合并同周期并发请求 + 紧凑日序列（一次取 16 个月，报告层本地切片）。
   - 报告层纯函数化：`internal/report/analytics/*.go` 无 I/O，输入统一行结构、输出带解释字段，每个报告一个单测。
   - 验收：并发 10 个报告同周期只发 1 次 GSC 请求；配额耗尽时停止整批而非逐报告重试。
   - 补充（OpenGSC）：**加权排名必须是 Σ(pos×impr)/Σ(impr)**，不能对日排名再平均；多 searchType 用复合唯一键隔离，防止 web 数据被算五遍；480 天历史用"尾 7 天重写 + 4×30 天分片 + 配额暂停"增量回填，而非一次性拉 16 个月。`lastGscSyncAt`（同步健康）与数据新鲜度（GSC 滞后 2–3 天）分开呈现。

### P1：一个季度内，形成差异化

4. **波动贡献拆解**：在已载入的对比数据上本地算 Top5 涨跌归因，按 页面/查询词/国家/设备 × 点击/展示 切换。零额外 API 调用。验收：与已有 `segment-impact` 报告数值一致。
5. **复测闭环**：finding 带 `measurement_scheduled_at`，到期自动生成对比（曝光/点击/引用），`ObservedAt` 陈旧拦截。验收：模拟到期任务生成 delta digest。
6. **技术审计检查项移植**：从 seo-prompt-master 的 60+ 检查中挑高价值项（RFC 9309 爬虫矩阵、软 404、hreflang 互指、canonical 目标验证、流式 metadata、lastmod 可信度），用 Go DOM 解析实现——**不照搬正则解析**。验收：坏 fixture 站回归测试。
7. **检查器工具页**：URL Inspection 结果本地/浏览器缓存 + 当日配额提示 + CSV 导出。复用现有 `url-inspect`、`index-coverage`。

### P2：选择性投入

8. **预设/正则分组 UI**：两层作用域（账号级预设 / 站点级分组），内置 6 个模板，RE2 语义。
9. **AI 可见性报告分层**：本地轻量检查（ robots 对 GPTBot/OAI-SearchBot/ClaudeBot/PerplexityBot/Google-Extended 放行、原始 HTML vs 渲染 DOM 词数比）+ 服务端 Wilson 区间引用采样；不进主评分。
10. **drift 快照**：规范化哈希 + 5–6 类高价值变更（title/meta/canonical/robots/sitemap/H1），写入 SQLite/PG 历史。
11. **多引擎 Yandex 接入**：按现有 provider 扩展协议补一个只读 provider。
12. **成本前置预留**（open-seo spec 0002）：工具调用先写 `reserved_cost`、调用后 settle，估计与结算共用同一公式；无 estimator 的工具不允许注册。桌面单机不一定有计费，但"调用前知道成本、超预算拒绝"对 DataForSEO 等付费 provider 同样适用。
13. **缓存键带模型/算法指纹**（fuck-competitors）：AI 报告缓存把 prompt 版本、模型名、参数一起算进 key，避免模型升级后仍展示旧结论。
14. **任务队列与调度纪律**（crawlseo）：数据库唯一键去重入队 + fencing token + 心跳回收 + 按站点 ID 哈希错开首次同步（避免整点惊群）+ 错误分类（可重试/永久失败分开）；比进程内 ticker 可靠。
15. **BYOK 加密 + 出站域名白名单 + CSV 注入防护**（crawlseo）：`enc:v1:` + AES-256-GCM、`outbound-hosts.json` 测试约束、导出字段 `=+-@` 前缀；若 go_seo 承载真实凭据，这是安全底线。
16. **URL 即状态**（gsc-hub）：周期/排序/列密度/Tab 全进 query 参数，刷新保留、可分享可后退；适合 Go 内置 UI 低成本实现。
17. **多引擎统一 `engine` 列**（gsc-bing-yandex-dashboard）：`(engine, site_id, date)` 一套表承载 GSC/Bing/Yandex，配 `sync_runs.detail_json` 逐站进度 + 部分成功照常展示；避免为每家引擎建独立报表体系。
18. **备份一致性与配额账本**（OpenGSC）：SQLite `VACUUM INTO` + `integrity_check` 顺序、PBKDF2 200k 加密备份、URL Inspection 按 property×日期记 `exhaustedAt` 熔断。

### 明确不做

- 不把 GEO 伪精确数字做成评分/宣传；不追求脚本数量对齐；不做 Wikipedia 主题图谱等低价值可视化。
- 不照搬 SaaS 计费/连接器限制；不复制他人 AGPL 代码（ARTEX 参考边界维持现状）。
- 不做浏览器扩展复制（但吸收其"本地检查不上报"的隐私设计）。

## 5. 规划时需要回答的开放问题

1. go_seo 的主交付形态是桌面工作台、CLI 还是常驻服务？MCP 工具的授权模型要跟着形态定（fuckseo.io 的 OAuth 30 天滚动令牌适合 SaaS，本地工具可用更轻的授权）。
2. PG 存储 vs "不存第三方数据"策略：go_seo 任务书已定 PG 唯一主库；但 GSC 原始行的保留期限、是否提供"隐私模式"不落库，需要明确。
3. 评分体系是否上线？若上线，必须解决"不同站点类型系数失真"问题（允许配置 + 标注启发式），否则维持无分数的 findings 列表更诚实。
4. 28 报告 → MCP 工具的命名与参数是否沿用上游 CLI 契约？建议沿用，减少契约漂移。

## 6. 文档索引

- [fuckseo.io 产品与技术解析](fuckseo-io.md) — 功能、API、28 MCP 工具、数据口径、借鉴清单
- [fire-your-seo-agency](fire-your-seo-agency.md) — 五 lane 工作流、证据纪律、复测闭环、噱头甄别
- [seo-prompt-master](seo-prompt-master.md) — 60+ 确定性检查、RFC 9309、评分 rubric、CI gate
- [ultimate-seo-geo](ultimate-seo-geo.md) — finding 七字段、22 权重、模式隔离、Wilson 采样
- [open-seo](open-seo.md) — 开源 Semrush/Ahrefs 替代：87 MCP 工具、Agent Skills、成本 hold/settle、共享项目记忆
- [fuck-competitors](fuck-competitors.md) — 竞品 sitemap 监控、变更事件流、基线静默策略、礼貌抓取
- [gsc-hub](gsc-hub.md) — **最贴近 go_seo**：统一限流 + single-flight + 紧凑日序列 + 纯函数报告 + URL 状态 + 只读 MCP
- [crawlseo](crawlseo.md) — GSC 落库 + 数据库任务队列 + BYOK 加密 + 调度去惊群 + SSRF 防护
- [open-gsc](open-gsc.md) — 加权排名语义 + searchType 隔离 + 480 天分片回填 + 配额熔断 + 加密备份
- [gsc-bing-yandex-dashboard](gsc-bing-yandex-dashboard.md) — 三引擎统一 engine 列 + 逐站同步进度（反面：无退避/无单测）
- 视觉主题：[fuckseo 主题规范](../design/fuckseo-theme-spec.md) · [主题素材](../design/fuckseo-theme-assets.md)
