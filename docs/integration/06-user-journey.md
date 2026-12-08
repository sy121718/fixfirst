# 用户旅程与信息架构分析

> 日期：2026-11-30。分析基准：`67a822f`（含本轮底层能力与 UI 接入）。本文为只读分析，不含代码改动。
> 证据来源：`docs/research/persona-*.md`、`docs/research/user-needs-web.md`、`docs/research/trends-2026.md` 与 `internal/ui/`、`internal/reports/`、`cmd/uipreview/` 代码逐行核对。本文中的"卡顿"线索来自 persona 的间接抱怨与代码事实，需求文档 `user-needs-web.md` 全文**没有**关于菜单卡顿或"功能没变化"的原始用户证据，这一边界必须诚实标注。

## 1. 当前信息架构（代码事实）

### 1.1 侧栏 14 项

定义于 `internal/ui/shell.go:910-937` 的 `PanelGroups()`，5 分组共 14 项；`Panels()`（`:894-901`）扁平化供窄屏导航与 `NavTo()` 校验共用。另有 2 个二级页面 `site-detail`、`tasks`（常量在 `shell.go:289,291`），有路由但**不占侧栏**。

| 分组 | 侧栏项（标签 / ID） | 面板入口 | 职责 |
|---|---|---|---|
| 工作台 | 概览 `overview` | `overview.go:33 renderOverview` | GSC 风格首页，合并 GA4、健康分、趋势、表格 |
| 工作台 | 站点组合 `sites` | `sites.go:41 renderSiteWorkspace` | 属性列表、连接状态、打开单站档案 |
| 工作台 | AI 工作台 `ai-workbench` | `ai_workspace.go:174` | 按站点隔离的证据、模型分工、运行与发现 |
| 运营 | 排名 `rankings` | `rankings.go:21` | 关键词 SERP 排名与历史 |
| 运营 | 分析中心 `reports` | `reports.go:356` | 28 报告目录 + 研究历史/研究项目 |
| 运营 | 警报 `alerts` | `alerts.go:30` | 由任务结果和首页数据派生的错误/警告收件箱 |
| 自动化 | 自动化 `automation` | `automation.go:14` | 工作流计划、任务、步骤与证据 |
| 自动化 | 内容 / GEO `content` | `content.go:27` | 写作、审核、发布审批与读回 |
| 知识与能力 | 知识库 `knowledge` | `knowledge.go:23` | 文档、问答、Wiki、记忆笔记 |
| 知识与能力 | Skills `skills` | `skills.go:43` | 本机 Skill 包版本、范围、索引状态 |
| 知识与能力 | 工具 `tools` | `tools.go:19` | MCP 工具目录 |
| 系统 | 审批 `approvals` | `settings.go:116` | 写操作差异确认 |
| 系统 | 能力与命令 `capabilities` | `capabilities.go:34` | 冻结能力目录 + CLI 命令台 |
| 系统 | 设置 / 审计 `settings` | `settings.go:213` | 账号、数据源、AI、存储、通知、审计 |

`renderPanel()`（`shell.go:1071-1121`）每次只绘制当前选中面板，离开面板时调用对应清理钩子（`leaveKnowledgePage/resetAuditForms/leaveAIWorkspace/leaveSiteDetail`）。

### 1.2 站点详情："7+1" 标签

`internal/ui/site_detail.go:13-16` 的 `detailTabs` 当前共 **8 个**：

| # | 标签 | 渲染 | 数据来源 |
|---|---|---|---|
| 1 | 总览 | `renderDetailOverview`（`site_detail_evidence.go:183`） | `Cache.LoadOverview` + 权限/GA4 + 运行计数 |
| 2 | 关键词 | `renderDetailPane`（`site_detail.go:342`） | `DetailSearch`（query）+ 本地记录 |
| 3 | 排名 | 同上 | `Rankings.ListKeywords`，本地 SERP 跟踪 |
| 4 | 页面 | 同上（page） | `DetailSearch` + `sitefile.Page` |
| 5 | 体检 | 同上 | `sitefile.Store.Runs` |
| 6 | 研究 | `renderResearchHub`（`research_hub.go:86`） | 研究方案、批次、项目 |
| 7 | 波动拆解 | `renderContribution`（`contribution.go:80`） | `reports.Service.Contribution` 两期 GSC 明细本地计算，可切维度/指标 |
| 8 | 操作记录 | `renderDetailPane` | `Automation.List()` |

"7+1"指原有的 7 个只读档案标签 + 提交 `37f951d` 新插入的第 7 位「波动拆解」。需纠偏：`persona-small-site-owner.md:41,121` 称其为"第八个标签"，与代码不符；`persona-seo-consultant.md:50` 的"第 7 个标签"正确。

### 1.3 报告目录 28 条

`internal/reports/catalog.go:11-14` 内嵌 `catalog_data.json`，启动期一次反序列化为 `frozenCatalog`；`:48` 硬编码 `len != 28 → panic`。8 个分类：opportunities 6、crawl 5、ai-search 4、diagnosis 4、monitoring 3、workflows 3、reporting 2、setup 1。28 个 ID：

```
ai-referrals, audit-page, audit-urls, cannibalisation, content-optimization,
crawler-rules, ctr-underperformers, decaying-pages, explain-crawl-issue,
index-coverage, internal-links, link-recovery, page-opportunities,
performance-audit, query-clusters, quick-wins, redirect-trace,
refresh-priorities, search-performance-overview, second-page, segment-impact,
setup-check, site-crawl, striking-distance, top-fixes, traffic-anomaly,
update-correlation, update-postmortem
```

目录页 `renderReportCenter`（`reports.go:356-472`）三段 segmented（报告目录/研究历史/研究项目），无站点时空态；`Catalog()` 每次调用浅拷贝 28 项（`:66-70`），`Categories()` 每次建 map + 排序（`:92-103`）。

### 1.4 真实操作路径（来自 `cmd/uipreview/scenes.go` 的 9 个场景）

预览场景用 `p.nav` 按 treeitem 定位真实侧栏项、`p.click` 按无障碍标签点击，可视为真实用户路径的镜像：

| 场景 | 路径 |
|---|---|
| 站点选择 `:97` | 概览 → 选择站点 → 勾选属性 → 完成 → 看 GA4 未绑定提示 |
| 单站工作区 `:289` | 站点组合 → 查看档案 → 标签「页面」→ 点 URL 进抽屉 → 返回列表 → 返回站点组合 |
| 波动拆解 `:279` | 站点组合 → 查看档案 → 标签「波动拆解」→ 读"主要拉低项" → 返回 |
| 研究数据 `:211` | 站点组合 → 档案 → 研究 → 生成方案 → 高级单项研究 → SERP 结果 → 分析中心 → 研究历史 → 对比所选 → 研究项目 |
| 工作台 `:159` | 排名 → 警报 → 自动化 → 分析中心 → 运行报告 → 站点组合 → 运行快速收益 → 工具/Skills/能力与命令 → 命令台 |
| AI 工作台 `:308` | AI 工作台 → 分析运行 → 筛选站点 → 查看运行 → 任务板/依赖链/报告 → 定位证据跳回单站体检抽屉 |
| 知识库 `:34` | 知识库 → 新建 → 添加文档 → 导入目录 → 知识问答 → 知识 Wiki |
| 设置 `:337` | 设置/审计 → 账号/数据源/AI/存储/通知/审计 → 本地任务详情 |
| 主题 `:116` | 设置/审计 → 遍历主题 → 切知识库验证 → 回设置恢复 |

**路径共识**：几乎每条价值路径都从「概览」或「站点组合」起步，再进单站档案的多层下钻；侧栏 14 项里 6 项（知识库、Skills、工具、审批、能力与命令、设置/审计）与"今天流量怎么了"无关。`persona-small-site-owner.md §0` 原话："14 个里有 6 个……跟'我今天的流量怎么了'完全没有关系，占了四成多。这不是导航，这是把开发团队的组织架构图做成了菜单。"

## 2. "站长每天早上"的 5 个高频任务与断点

下面每一步均以当前代码可达性为准，步骤数按最短路计。

### 任务 A：判断"今天有没有事"
- 目标证据：O §1.1 / §3.1（"过去 7 天点击比上一周期少 12%，主要来自 3 个页面"放最顶上）、C §1（周一早上半小时知道 23 站哪几个出事）、`user-needs-web.md §0-1`（daily 打开 GSC 看点击/展现异常）。
- 当前路径：概览 → 看 4 个指标卡 + 趋势图（`overview.go:164-165`）。
- **断点**：无一句话结论。O §1.1："我站一天从 80 掉到 68（-15%），它一声不响"；代码里 `alerts.go:176-180` 的异常阈值是 **±20%**，15% 跌幅静默；`deriveDataAlerts` 只绑定当前站点，多站需切站。要拿到结论得去「警报」页（第二次导航）再看任务失败汇总，且该页只有任务失败与阈值告警，不是业务摘要。

### 任务 B：确认数据新鲜度与口径
- 目标证据：O §1.1"没有任何地方用人话写'你看到的是 X 天前的数据'"；`user-needs-web.md §2.1 N20`（1,000 行上限、2–3 天延迟、匿名查询缺失）。
- 当前路径：概览顶部 `overview.Range.StartDate–EndDate` + `cacheAgeText(cacheAt)`（`overview.go:73-74`，小字）；警告以"警告："前缀显示（`:145-150`）。
- **断点**：日期是日历区间不是"数据截至 X 日、晚 2 天"的人话；限制藏在文档与 technical details 里。O §3.1 明确要"GSC 数据截至 X 日，晚 2 天"这一个数。

### 任务 C：找到"跌得最狠的页面/查询"并直达
- 目标证据：C §3 路线 A（发现点击掉 18% → 看 Top5 拉低项）、O §1.2 路线 A（列表标题叫"已知页面"而不是"掉得最狠的页面"）、`user-needs-web.md §4.1` 每日 Dashboard 首屏要求。
- 当前路径：概览 →（新站）站点组合 → 选站 → 进档案 → 标签「波动拆解」→ 读 Top5，共 **5 步**；若要看页面明细再切「页面」→ 点 URL → 抽屉，共 **7 步**。
- **断点**：O §2.4："藏在单站档案第 7 个标签……不可点、不能直达要改的页面"，§1.2："标签名字'波动拆解'听着像技术分析，我根本不会主动点"；C §2.3："要看 23 个站的拉低项，我得开 23 次档案、切 23 次标签、读 23 次 Top5"。Top5 行只有文本，没有"打开该页面"按钮（`contribution.go:147-165` 的 `renderContributionColumn`）。

### 任务 D：按优先级修一个问题并验证是否生效
- 目标证据：O §3.3 要求合并 `top-fixes`/`quick-wins`/`decaying-pages` 成一张按"预计拿回点击"排序的清单；O §3.2 / D §2 要求"11/20 改标题，7/14/28 天后自动告诉我变化"。
- 当前路径：分析中心 → 找报告（28 张卡片）→ 填参数运行 → 回档案总览看数据；drift 快照与 Finding 契约已在 `internal/crawl/`、`internal/reports/drift.go` 落地，但**没有 UI 入口**。
- **断点**：O §1.2"28 张卡片本身就是负担——光读完标题就要两分钟"；§1.4"数据躺在数据库里，门口没挂牌子"；ACCEPTANCE.md §4 自承"波动拆解提供纯函数 API，UI 页面尚未逐页接入"（该条已被 `37f951d`/`67a822f` 部分解决），drift 与 Wilson 采样仍无消费页。

### 任务 E：跨站对比 / 产出可转发结论
- 目标证据：C §1 / §5 P0（23 站、20 份周报、缺失 PDF/HTML 导出）、`user-needs-web.md §2.3 N30`（多站日频）、O §3.2（"发送警报摘要"发的是任务失败警告，不是业务结论）。
- 当前路径：概览可通过 `compareSites()` 勾选多站对比（`overview.go:63-65,181`）；警报页「发送警报摘要」（`alerts.go:61`）发送 `deriveDataAlerts` + 任务失败的列表。
- **断点**：C §2.3 各站档案彼此孤立；C §2.4"全仓没有 PDF/HTML 导出、没有分享链接、没有客户可读模板"；O §3.2 摘要不是业务结论。`user-needs-web.md §3.2` 的反证也成立：28 报告"未被任何需求命中：0"，问题**不在报告数量**，而在交付形态。

## 3. 本轮底层能力应嵌入哪些高频任务路径

结论：**不新增侧栏项**（只会把 14 变 15，加剧 O §0 的"选择题"抱怨与切换开销），把已落地能力嵌入 A/B/C 三条日频路径的现有控件：

| 能力（已落地） | 嵌入点（现有文件/控件） | 对应任务 |
|---|---|---|
| 波动贡献拆解（`internal/reports/contribution.go`，已接入 `contribution.go:80`） | 把档案「波动拆解」的 Top5 提升为概览"今天一句话"下的可展开明细；每行加"打开页面"跳 `openDetailRow` | A、C |
| unified Finding 契约 + 22 权重（`internal/contracts/finding.go`、`reports/scoring.go`） | 概览健康分卡片（`overview.go:845`）展开"哪几项扣分、证据是什么"，不新增菜单 | A、D |
| drift 六类快照（`reports/drift.go`） | 档案总览加"上次运行后 title/meta/canonical/robots/sitemap/H1 变更"一行，复用已有「操作记录」标签而不新增标签 | D |
| Wilson 95% 区间 + `Estimated=false`（`reports/citation_sampling.go`） | AI 工作台「查看报告」中的 AI referrals 展示位，按 trends §3.5 口径显示区间与采样日 | D、E |
| CTR 脱钩诊断（trends §1.7，确定性正则 + 时间窗对比，无需 AI API） | 概览趋势区（`overview.go:252`）加"排名稳、CTR 掉"提示卡 | A、C |
| 自动化预设 + 调度 + 通知 | 警报页「发送警报摘要」（`alerts.go:61`）改为业务结论摘要（跌了什么、Top 页、建议先修什么） | A、E |

`user-needs-web.md §4.3` 支持这一顺序："首屏只放四类信息……第二层是本周待办……第三层才是 28 报告目录……保留全部能力，但不要求用户逐项浏览"。O §3.1："别把 14 个入口摆在我面前让我做选择题。"

## 4. "菜单切换卡顿"的根因（代码证据与最小改动）

**总体判断**：不存在导航时的同步网络请求；`NavTo`（`shell.go:339-353`）只写 `s.panel`。卡顿是即时模式 UI 的"每帧全树重建"叠加渲染路径上的同步本地 I/O 与主题色解析。

| # | 重活路径 | 触发与证据 | 最小改动 | 验证方法 |
|---|---|---|---|---|
| 1 | 整树重建：`Render`（`shell.go:941-974`）每帧重建 Sidebar/主列/滚动区；`renderSidebar`（`:1032-1068`）每帧 `PanelGroups()` + 14 个 `SidebarItem`；窄屏 `renderCompactNav`（`:1012-1027`）每帧 `Panels()` | 每次点击侧栏后的下一帧 | `PanelGroups/Panels/Categories`（`catalog.go:92-103`）提升为包级只读变量（零行为变化） | `workspace_wiring_test.go:26-51` 验证顺序；用 `browser_performance` 或 pprof 对比切换前后 INP/长任务 |
| 2 | 报告目录每帧创建 28 张卡片（`reports.go:438-467`），每张多次 `Text/Button/Children` + 颜色查表 | 进入/停留分析中心每帧 | 目录数据已冻结，只需缓存分类列表；卡片子树需框架级子树缓存才能省，暂不引入 | `report_params_test.go` + 截图一致性 |
| 3 | 站点详情 `readDetailLocal`（`site_detail_data.go:29-79`）一次同步读 4 份数据：`store.Runs` 全表（`:41`）、`Cache.LoadOverview` + JSON 反序列化（`:54`）、`ListKeywords` 全表（`:64`）、`Automation.List()` 全表 + 逐条 JSON（`:72`）；8s 超时只罩住 Runs | 首次进档案或 `reloadDetailLocal`；切 tab **不**重读（`:254-256`、`:128-133`），这点已正确 | 抽屉 SQL 按 `scope+runID` 缓存；`syncSiteDetail`（`site_detail.go:85-98`）只在权限身份变化时失效，不要每次列表刷新都清 | `site_detail_test.go:104-145,167-217`（已有读取计数夹具）、`site_detail_history_test.go` |
| 4 | 主题 token：`BrutalTokensFor`（`palette_brutal.go:46-67`）每次调用 `ui.Hex` 解析 20+ 个色值；`brutalTokensOf`（`theme_brutal.go:16`）被 42 处 helper 反复调用 | nb-brutal 主题下每个组件每次绘制 | 亮/暗两套 token 提升为包级 `var`，`brutalTokensOf` 退化为按 `t.Dark` 查表；字体已有 `sync.Once` 无需动 | `theme_brutal_test.go`、`theme_integration_test.go` |
| 5 | GSC 网络：`fetchOverview`（`shell.go:1480-1505`）后台 goroutine + 45s 超时；`fetchCompareOverview`（`overview.go:337-368`）并发上限 3 + 退避；`ensureOverview`（`:1409-1477`）TTL + key 判断 | 每帧只做时间/map 判断，**非卡顿源**；切换站点时热路径已在缓存内 | 无需改；保留 token 防迟到 | `shell_compare_test.go`、overview journey 测试 |
| 6 | 其他每帧同步 I/O：`automation.List()`（`automation.go:22`）、排名 `ListKeywords` + 每词 `Latest/Previous`（`rankings.go:37-52` N+1）、Skills `os.ReadDir + ReadFile + sha256`（`live_sources.go:87-104`）、设置页多次 DB 打开（`live_sources.go:177-230`） | 进入对应面板每帧 | 按 TTL（秒级）缓存只读列表；Skills 按目录 mtime 缓存 | 对应面板 journey 测试；加 `BenchmarkRenderPanel` 对比 |
| 7 | `sitefile.Store.Runs`（`sitefile/history.go:200-207`）`LIMIT -1` 取尽全部运行；缓存页未做分页 | 档案首次加载 | 加 `LIMIT`/按时间窗读取，配合旧缓存数据日期筛选 | `site_detail_history_test.go` |

**没有发现**的问题：无同步网络请求挡住导航；ticker/搜索有 `stop()` 与 `once`；GSC 单飞与 token 防迟到完整；未发现 goroutine 泄漏。**剩余风险**：全仓约 37 处 `c.Invalidate()`，MyGo 框架是否做帧合并未核实；若不合并，高频刷新会放大整树重建成本。

**"功能没变化"的感知解释**：O §2.4 表格逐条指出"MCP 15→25 工具：零感"、"22 项权重 + 计分/展示分离：零感"、"主题画廊不会回答'今天流量跌了吗'"。本轮能力是**后端/契约层**的，未改变首屏可读信息，这才是"功能没变化"的真实来源，与渲染性能无关。

## 5. 最该改的 3 个地方（按投入产出比排序）

1. **概览首屏给一句话结论 + 把 Top5 拉低项挂上去**（任务 A/C，`overview.go:164-165` + `contribution.go:80`）。投入：一个渲染块 + 复用现有 `Contribution` 服务与 `openDetailRow`（给 Top5 行加可点跳转）；产出：直接消除 O §1.1"一声不响"、O §2.4"藏在第七个标签"、C §2.3"开 23 次档案"三类最高频抱怨。验证：persona 三条原话逐条对照；预览新增"概览看结论 → 点 Top 页直达抽屉"场景。

2. **主题 token 与静态列表缓存**（第 4 节 #1/#4）。投入：`BrutalTokensFor` 结果 + `PanelGroups/Panels/Categories` 提升为包级变量，约 20 行；产出：每帧减少数十次 `ui.Hex` 字符串解析与切片分配，是最便宜的卡顿缓解，且不改变任何行为。验证：现有主题/顺序测试 + 切换导航的 performance trace 对比。

3. **站点档案首次读盘瘦身与抽屉缓存**（第 4 节 #3/#7，`site_detail_data.go:29-79`、`sitefile/history.go:200-207`）。投入：Runs 加时间窗 + `scope+runID` 抽屉缓存；产出：进档案的同步等待从"全表 ×4"降到"按范围 ×1 + 本地概览缓存"，解决"点进档案顿一下"的体感。验证：`detailCacheFixture` 读取计数不增、`site_detail_history_test.go` 与重绘计数测试通过。

不做：新增侧栏项（加剧 14 项选择题与切换开销）、删报告目录（`user-needs-web.md §3.2` 反证 28 报告零未命中需求）、把 drift/Wilson 直接搬到首页（O §2.2 已抱怨标签名难懂、会耗尽"十秒配额"）。

逻辑检查完成，未发现明显漏洞。本轮为只读分析，未修改代码，未提交 git；唯一新增文件为本报告。
