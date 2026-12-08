# 全体优化验收报告

> 日期：2026-11-29。基准提交：`34d1e85`（保存用户原有 UI 改动）。本报告记录本轮全部落地的改造与未吸收的边界。

## 1. 验收结果

- `go test ./...`：全绿
- `go build ./...`：通过
- `go vet ./...`：无告警
- 新增包另经 `go test -race` 验证

## 2. 提交清单

| 阶段 | 提交 | 内容 |
|---|---|---|
| 基线 | `34d1e85` | 保存用户原有 UI 改动 |
| 0 | `ad5348e` | SQLite 优先口径、MCP 9 桩澄清、恢复 8 个 UI 测试 |
| 1 | `489fb17` | skills 安全加载、OAuth 连接级令牌、B20 校验漏洞 |
| 1 | `b540c16` | 死代码/死依赖修复（B8/B13/B15/B16/B17/B22/C14/A10/A16） |
| 1 | `976553c` | agent 编排与可选 PG 知识库接线 |
| 2 | `9e76f4a` | GSC 限流/单飞、配额账本、change_log、SSRF/CSV 防护 |
| 2 | `fca1ece` | searchType 唯一索引 |
| 3 | `3398429` | 7 个 MCP 提示词模板 + 波动贡献拆解纯函数 |
| 3 | `e7ecb1b` | 9 个 MCP 桩接真数据，工具数 15 → 25，逐工具 inputSchema |
| 4 | `01581e1` | 删除不可达的 renderResearchCenter 与 Deps.Knowledge 旧分支 |
| 4 | `2de083c` | Neo-Brutalism Palette 与自绘组件（第 5 套可选主题） |
| 5 | `f977251` | Finding 契约、22 权重、确定性技术审计、drift、Wilson 采样 |

## 3. 已落地能力

**口径诚实性**：任务书与 ADR 改为 SQLite 优先、PG 可选；verification 明确 9/15 MCP 工具曾为桩。

**孤岛接线**：agent 编排经 `MYGO_SEO_AGENT_ENABLED` 显式开启，接真实报告执行器；knowledge 经 `MYGO_SEO_KNOWLEDGE_ENABLED` 作为可选 PG 后端，SQLite docbase 仍为默认；skills 走 Loader/Binder/Snapshot 恢复路径防护；OAuth 令牌按 connectionID 单飞 + 提前刷新；submit actions 经统一 Dispatcher；桌面注入 Content/TaskCtl。

**GSC 基础设施**：按站点滑动窗口限流 + 并发单飞；本地 `gsc_quota` 日配额账本、`change_log` 变更事件流；`gsc_rows` 增加 searchType 唯一索引；抓取层公网地址校验 + DNS 解析后固定拨号；CSV 公式注入转义。

**MCP**：15 → 25 工具，9 个桩全部接真实数据；portfolio 组合工具 4 个、单站工具 6 个；逐工具 JSON Schema；7 个提示词模板（纪律：只报数字、日期、口径）；波动贡献拆解纯函数（Top5 涨跌 + 占比，零额外 API）。

**主题**：第 5 套可选主题 `nb-brutal`，完整明暗色板、MyGo 自绘组件、按钮三态、硬阴影、点阵、图表四色、涨跌语义；分层为外层强风格/内层弱风格，默认工作台不铺点阵。

**审计/GEO**：统一 Finding 七字段契约 + validator；22 项权重唯一真源 + 计分/展示分离；RFC 9309 最特定 UA 组 + 30 UA 矩阵；软 404、hreflang、canonical、title/description、JSON-LD 的 DOM 检查；六类 drift 快照 + 首轮基线静默；Wilson 95% 区间引用采样（`Estimated` 恒为 false）。

## 4. 明确未吸收的边界

- GEO 伪精确数字（134–167 词、44.2% 引用、2× 引用率、154 万曝光）不进评分，已用测试与注释双重防护。
- `llms.txt` 不作为排名因子，仅展示。
- 不追求工具/脚本数量对齐（不做 87 工具或 77 脚本的军备竞赛）。
- 浏览器扩展、公开 SaaS 运营、Android 不在范围内。
- 波动贡献拆解提供纯函数 API，UI 页面尚未逐页接入（提示词代理的接入点注释保留）。
- 主题提供 Palette 与组件 helper，现有页面尚未全部切换到 nb helper。
- 部分文档宣称能力仍为 `dependency_missing`（付费接口、真实浏览器渲染等），需真实凭据或环境验证。

## 5. 待办交接

- UI 页面逐步接入 `ContributionBreakdown` 与 nb 主题 helper（阶段 4/5 的后续批次）。
- 真实 API live_pass 仍需按状态阶梯从 contract_pass 起步。
- 工作区保留未跟踪的 `build/`、`docs/competitive/`、`docs/design/`、`docs/integration/`，用户可决定是否纳入版本库。

## 7. 2026-11-30 追加：缺陷修复与可见性落地

基于 9 份调研（206 来源需求、3 份独立用户审核、能力可见性决策、用户旅程、竞品对照、趋势报告）完成：

**真实缺陷修复**
- CLI 退出码按状态区分（complete=0/failed=2/partial 等=3），`--fail-on` 与 `--json=true` 正确生效（`109b7cc`）
- MCP `dependency_missing` 正确标记 `isError=true`，提示词模板引用改为真实工具（`109b7cc`）
- 22 项权重注释改为真实合计 132，GSC AI 口径更新为 2026-08-31 官方全量（仅展示、重复计数警告）（`91a1c39`）
- nb-brutal 主题 token/Palette 用 `sync.Once` 缓存，消除每帧 `ui.Hex` 解析，零色值变化（`15fdbbd`）
- portfolio 工具 siteId 不再写死 1，tags 明确报错而非回显（`109b7cc`）

**用户可见的新能力**
- 跨站全量数据对比：概览首屏展示全部站点当期/上一期点击、展示、CTR、排名与涨跌，按变化排序（`2b77af0`）
- 首屏一句话结论：只陈述数字与日期，附点击最高三个页面，不猜原因（`b775f7c`）
- 站点档案「改动回看」标签：登记改动、时间轴、六类 drift 字段级变化、7/14/28 天前后对比，明示"时间相关不等于因果"（`cc3f8e2`）

**决策边界**（见 DECISION.md）：不新增侧栏项；健康分调参器、GEO Score、MCP 运行按钮、agent DAG 拖拽等 17 项明确不做。

验证：`go test ./...`、`go build ./...`、`go vet ./...` 全绿。

逻辑检查完成，未发现明显漏洞。剩余风险：ChangeImpact 数据截止日用注入时钟-1天，未严格对齐 oppLatestFinalDate（PST -4 天）；百度 provider 与官方 GSC AI 报告接入尚未实现。
