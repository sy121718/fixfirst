# 独立审核：一个管 20+ 站点的 SEO 顾问怎么看 go_seo

审核人设定：SEO 顾问／代运营，手上 23 个客户站，主力数据源是 GSC + GA4 + 必应网页master 工具，每周一上午要交 20 份周报。本报告只做分析和体验推演，不改代码、不改产品文档。

审核基准：当前工作树（`67a822f`）。仓库自带的基线文档 `docs/integration/00-go-seo-baseline.md` 冻结在更老的提交，里面「15 工具 6 真 9 桩」的结论**已经过时**；我以下按当前代码逐条核对，不照抄旧文档。

---

## 1. 我读了什么，以及我先说清楚我的判断标准

按要求读了 `README.md`、`docs/01-product-spec.md`、`docs/integration/00-go-seo-baseline.md` 的 §3 与 §8、`docs/integration/01-fuckseo-mapping.md` 的 MCP/分享相关段落；代码读了 `internal/mcp/`（server、protocol、prompts、report_handlers、extended_handlers、production、schemas）、`internal/ui/` 的侧栏与报告/警报/概览/站点档案/工具页、`docs/reference/report-*.json` 的 28 份报告描述，另外为了验证「是不是玩具」追到了 `internal/reports/`、`internal/crawl/`、`internal/providers/` 和最近几个提交。

我不关心「注册了多少工具」「测试是不是全绿」。我只关心四件事：

1. 周一早上八点半，我能不能在半小时内知道 23 个站里哪几个出事了；
2. 出事的站，能不能在同一次操作里看到「跌在哪、为什么、先修什么」；
3. 结论能不能变成一个客户看得懂、我不需要再手工排版的东西；
4. 上面三步能不能批量做，而不是重复 20 遍。

按这四条，当前版本的答案是：**单点能力做得诚实，工作流完全是断的**。

---

## 2. 产品现状（我实际看到的东西）

### 2.1 MCP：25 个工具，但「25」这个数字要打折看

`internal/mcp/server.go:68-92` 用 `ListTools()` 从注册表过滤出 25 个工具（15 个冻结工具 + 10 个扩展）；stdio 服务端实现了 `initialize`/`ping`/`tools/list`/`tools/call`/`prompts/list`/`prompts/get`（`internal/mcp/protocol.go:116-209`），协议版本 2024-11-05。`seoapp mcp serve` 是唯一启动点（`internal/cli/manage.go:684-705`），桌面 UI 不启动 MCP 服务端。

但拆开看，25 个工具里真正的「新能力」不多：

- **6 个冻结工具是报告的薄别名**：`seo_next`→`search-performance-overview`、`seo_compare`→`segment-impact`、`seo_index`→`index-coverage`、`seo_crawl`→`site-crawl`、`seo_internal_links`→`internal-links`、`seo_page`→`audit-page`（`internal/mcp/report_handlers.go:42-51`）。
- **5 个扩展工具也是薄别名**：`seo_site_sparkline`→`search-performance-overview`、`seo_query_changes`→`quick-wins`、`seo_striking_distance`、`seo_cannibalization`、`seo_core_update_impact`→`update-correlation`（`internal/mcp/extended_handlers.go:37-44`）。
- 真正有独立 handler 的是 `seo_report`、`seo_sites`、`seo_data`、`seo_lint`、`seo_submit`、`seo_research`、三个提供方工具、`seo_query_detail`，以及四个 portfolio 工具。九个原桩工具（`e7ecb1b`）确实接了生产依赖，不再是固定 `dependency_missing`，这点比旧基线进步明显。

真正让我这个用户皱眉的是**参数语义漂移**：`seo_compare` 底层是 `segment-impact`，该报告只认 `compareDays`/`startDate`/`endDate`（`docs/reference/report-segment-impact.json`），而七个提示词模板里的 `compare_two_date_ranges` 让 AI 传 `compare_start_date`/`compare_end_date`（`internal/mcp/prompts.go:80`）。模板跑起来参数会被忽略，得出的不是用户要的两段对比。`before_and_after_a_note` 让 AI 调 `section=notes`，但 `internal/reports/sections.go` 根本没有 `notes` 这个 section。`multi_engine_summary` 让 AI 给 `seo_data` 传 `source=google`，而 `seo_data` 只认 `kind=gsc|ga4`（`internal/mcp/report_handlers.go:113`）。这些不是「文档没写清」，是模板和工具对不上。

还有一处口径不一致：桌面工具页用 `mcp.New(contracts.NewRegistry(), nil)`（`internal/ui/tools.go:22`），拿到的是 **15** 个工具卡，不是 25；页面还写着「全部通过统一 Dispatcher 执行」。我在 UI 里看到的和我用 stdio 客户端看到的是两个产品。

### 2.2 七个提示词模板：方向对，纪律反了

七个模板存在且能被 `prompts/list`/`prompts/get` 返回，参数校验和纪律文案有单测（`internal/mcp/prompts_test.go`）。但每条模板都被强制注入这一句（`internal/mcp/prompts.go:10,197`）：

> 只报数字、日期、口径，不给建议、不猜原因

这句话是竞品为了合规写的产品纪律，照搬过来之后恰好把我的核心需求砍掉了。我雇工具不是让它念数字给我听，是要它告诉我「这家站这周掉了 18% 点击，主要因为三个页面被新品页蚕食，先修 canonical 再补内链」。现在工具明确禁止它这么做，我拿到一份纯数字清单，回去还得自己写归因和优先级——那我为什么不直接看 GSC。

### 2.3 波动贡献拆解：本轮最像样的能力，但只是单站视角

`internal/reports/contribution.go` 是真算法：两期 GSC 明细按维度聚合，`change = current - previous`，按涨跌各取 Top5，`Share` 用同向总变化做分母，分母为 0 取 0 不出 NaN。`internal/reports/contribution_report.go:16-83` 读两期真实 GSC 数据；UI 在站点档案第 7 个标签「波动拆解」（`internal/ui/site_detail.go:13-22,250-251`），可切维度（query/page/country/device）和指标（clicks/impressions）。生产桌面接了真依赖，只有 `cmd/uipreview/` 里是演示数据。

这条我能用。但它是**逐个站点档案页里的一个标签**，不是跨站总览。要看 23 个站的拉低项，我得开 23 次档案、切 23 次标签、读 23 次 Top5。

### 2.4 28 份报告：catalog 完整，但我没有「一键出报告」的入口

28 份报告的冻结 JSON 和 handler 注册都对得上，8 个分类（opportunities 6、crawl 5、ai-search 4、diagnosis 4、monitoring 3、workflows 3、reporting 2、setup 1），另有 8 个主报告 section。26 份需要 DataDeps 才出真实数据，2 份是本地规则查询。报告 JSON 写得很好——`useWhen`/`avoidWhen`/`doNotClaim`/`verify` 这套字段说明作者真的在想「AI 别乱说话」。

问题在交付：`internal/cli/manage.go:803-841` 的 `export` 只支持 `update-postmortem` 和 `refresh-priorities` 两份报告，输出是 `json.MarshalIndent` 写文件。全仓没有 PDF/HTML 导出、没有分享链接、没有客户可读模板（`migrations/` 里也没有分享相关表）。`docs/integration/01-fuckseo-mapping.md:587-598` 把分享列成「P1 或不做」，最终形态是「本机导出快照 + 只读视图」，但代码里连本机快照导出都没有。

### 2.5 阶段 5 那五项：我逐个查了调用方

提交 `f977251` 一次加了 18 个文件、2269 行。我 grep 了每个导出函数在生产代码里的调用方：

| 能力 | 实现位置 | 我的判断 |
|---|---|---|
| 统一 Finding 契约 | `internal/contracts/finding.go:41-96` | 定义与校验器真实；但 `seoteam.Finding` 是另一套同名字段（`internal/seoteam/types.go:79-82`），「统一」不成立 |
| 22 项权重计分 | `internal/reports/scoring.go:14-37,66-129` | 常量表 + 加权扣分启发式；22 项逐项相加是 **132 不是 100**（`scoring_test.go:66-72` 自己记录了）；生产零调用 |
| 确定性技术审计 | `internal/crawl/technical_audit.go:23-133` | 真规则（robots/软 404/canonical/hreflang/JSON-LD），生产零调用；UI「体检」走另一套代码 |
| drift 快照 | `internal/reports/drift.go` | 哈希 + 六类变更 diff + SQLite 持久化，实现完整；生产零调用 |
| Wilson 采样 | `internal/reports/citation_sampling.go:24-41` | 标准 Wilson 公式，有手算对拍；GEO 引用场景，生产零调用 |

这五项**不是桩，是没插电的电器**。测试证明函数能跑，但跑不到我的数据上。它们出现在我周报流程里的概率是零。

### 2.6 多引擎：GSC/GA4 真实，必应要 key，Yandex 不存在

GSC/GA4/必应/Clicky/Simple Analytics/Ahrefs/DataForSEO 的 provider 都是真实 HTTP 代码；Bing 需要 `SEO_BING_API_KEY`，没有就 `dependency_missing`（`internal/mcp/production.go:66-68`）。Yandex 全仓没有 provider，只在爬虫 UA 表里出现过名字。三引擎汇总模板因此注定有一段写「未连接」。另外 `docs/verification.md:58` 记着所有真实账号连接仍是 `live_pending`——代码真发请求，但没做过真账号验收。

### 2.7 侧栏 14 项和自动化

侧栏实际是 14 项（`internal/ui/shell.go:910-937`，`site-detail`/`tasks` 是二级页，旧基线 A14 已指出）。自动化 `Schedule` 是**单站 + 单 workflow + daily/weekly/monthly + 固定时分**（`internal/automation/tasks.go:78-93`），要覆盖 20 站 × 3 份报告，我得手工建 60 个计划。调度器还是独立二进制 `mygo-seo-scheduler`，没装就报「未找到」（`internal/ui/scheduler_control.go:40-44`）。

警报页有硬编码 20% 阈值的环比检测（`internal/ui/alerts.go:154-180`），但只看 `s.currentSite` 一个站的 overview；「发送警报摘要」是我手动点的按钮，不是主动推送。

---

## 3. 周一早上八点半：我实际要操作的步骤

我按真实节奏推演了一遍「给 20 个客户出周报」，把 go_seo 能走的路都走了一遍。

### 路线 A：纯桌面 UI

1. 打开桌面，进「站点组合」，等 GSC 属性列表加载——列表来自 `LiveSiteSource.ListSites`（`internal/ui/live_sources.go:26-72`），要本机已有 Google 令牌；没令牌就只看到 `dependency_missing`。
2. 站点列表里没有标签、置顶、隐藏、排序持久化（`docs/integration/02-gsc-projects-mapping.md:1197-1200` 也确认了）。23 个站按 Google 返回顺序平铺，我上周按客户优先级排的顺序不存在。
3. 进「概览」，勾选要对比的站点。对比表有 8 列、五指标切换、趋势折线（`internal/ui/overview.go:160-265`）——这步是我唯一觉得顺的：我终于能看到 23 个站的点击/展示/会话并排。但表里**没有告警标记、没有按跌幅排序、没有「只看异常站」过滤**。我得自己一列列扫。
4. 发现某站点击掉了 18%。要回答「跌在哪」——进该站「站点档案」→ 切「波动拆解」标签 → 默认 query/clicks，看 Top5 拉低项 → 切 page 维度再看一遍。单站 3～4 次操作。
5. 要回答「为什么」——切「体检」标签看历史运行，回「分析中心」逐份跑 `decaying-pages`、`traffic-anomaly`、`cannibalisation`、`update-correlation`，每份都要：选报告 → 填 site → 选日期 → 点运行 → 读 JSON 表格（表格最多 8 列 50 行，`internal/ui/reports.go:48-49`）。单站再加 10～15 次操作。
6. 要回答「先修什么」——跑 `top-fixes`（这个报告确实存在且接线了），读带 severity/effort 的优先队列。注意 22 项权重计分没接进来，所以我拿不到站点健康分的解释。
7. 交付——UI 没有任何导出客户报告的能力。我只能截图、或者把 JSON 表里的数字手工抄进我自己的周报模板，再写归因和建议。

**单站约 20 次操作，20 站约 400 次，且第 7 步完全靠人肉。一个上午做不完。**

### 路线 B：MCP + AI 客户端

1. 启动 `seoapp mcp serve`，配 `MYGO_SEO_WORKSPACE_ID`/`MYGO_SEO_SITE_ID`。
2. `seo_sites` 拿属性列表。想用 `seo_portfolio_summary` 一次汇总 20 站，得先把站点写进 `MYGO_SEO_SITES_FILE` 指向的纯文本清单（`internal/mcp/extended_handlers.go:369-389`）——这是个环境变量，不是 UI 功能，也不能按客户分组。
3. `seo_portfolio_summary` 给的是每站 clicks/impressions 合计和两期值。**没有变化率、没有异常排序、没有 tag 过滤**（`extTags` 在 `:100-104` 只是把参数原样回显，`seo_sites` 返回里根本没有 tag 字段）。我要自己算哪几个跌得最狠。
4. 用 `portfolio_briefing` 提示词让 AI 巡检，模板让 AI 对每个站跑 `seo_report section=overview` 和 `seo_compare`——`overview` section 存在，`seo_compare` 的参数语义对不上（见 §2.1），而且模板纪律禁止 AI 给建议。
5. 拿到一堆数字，自己写客户周报。

**这条路能少点一些鼠标，但它把「判断」这一最耗时的环节原封不动还给我。**

### 路线 C：自动化 + 警报

建 20～60 个单站计划任务，第二天早上看任务中心。警报页只看当前站、20% 硬阈值、手动点发送。批量建计划本身就比手工跑一遍还慢，且没有汇总视图。

### 我缺的东西（按流程顺序）

| 环节 | 现状 | 缺什么 |
|---|---|---|
| 知道哪些站跌了 | 逐站扫概览对比表 | 跨站异常榜，按点击损失绝对值排序 |
| 跌在哪 | 单站档案波动拆解 Top5 | 跨站下钻，一次列出 23 站的 Top 拉低页面/词 |
| 为什么 | 工具明令禁止猜原因 | 归因线索（事件重叠、蚕食、衰退、索引变化）汇总，且标明是线索不是定论 |
| 先修什么 | top-fixes 报告单站跑 | 全站统一优先队列，加权后的客户可读排序 |
| 交给客户 | 只有原始 JSON | 客户周报导出（PDF/HTML/快照链接） |

---

## 4. 本轮落地能力逐项裁决：哪些是真需求，哪些是玩具

我用「下周还用不用得上」做二分。

### 真需求，且当前能用（少数）

- **GSC/GA4 真实读取与 28 份报告**：这是地基，没有它别的都谈不上。虽然真账号验收还是 `live_pending`，但代码是真 HTTP，我认。
- **波动贡献拆解**：唯一一个直接回答「跌在哪」的能力，算法和口径诚实（同向分母、缺数不补零），是真需求。扣分：单站入口、Top5 固定。
- **多站概览对比表**：五指标并排、折线、缺数不补零，是我扫异常的唯一入口。
- **硬编码 20% 环比告警**：笨，但确实能提醒我某站掉了。仅覆盖当前站是硬伤。
- **`top-fixes` 报告**：severity + 数量×weight + effort 的优先队列，是真需求；但没接到 Finding 契约和 22 项权重上。

### 真需求，但当前是玩具（实现存在，到不了我手上）

- **22 项权重计分**：我确实需要「这家站为什么只有 62 分」的可解释明细。但权重合计 132、生产零调用，现在只是一段正确的死代码。
- **统一 Finding 契约**：我需要跨报告统一的 finding 格式来做客户周报。但两套同名结构并存，唯一生产者在未接线的审计函数里。
- **drift 快照**：我需要知道客户改了 title/canonical 之后发生了什么。六类 diff 和哈希都对，但没人调用。
- **确定性技术审计**：我需要可复现、非 LLM 的体检结论。函数是真的，UI 走另一条路。
- **Wilson 采样**：GEO 引用稳定性对我优先级不高（我只管 3 个有 AI 流量诉求的客户），算法正确但零调用，列为 P2 玩具。
- **七个提示词模板**：形式是真需求，纪律是反需求；四个模板参数对不上工具；桌面 UI 根本看不到它们。
- **portfolio 四个工具**：方向是我最需要的，但 `portfolio_summary` 没变化率/异常排序、`portfolio_notes` 在没有 `MYGO_SEO_NOTES_DB` 时直接返回空、`portfolio_rank_tracking` 没配 `MYGO_SEO_RANK_DB` 也返回空、`portfolio_decay_overview` 要我自己列站点且把 `siteId` 写死成 1（`internal/mcp/extended_handlers.go:345-349`）。这是「接口做出来了，产品没做出来」。
- **三引擎汇总**：必应 provider 是真的，但我要为客户单独配 key；Yandex 不存在；模板第三步注定写「未连接」。

### 明确不做也没关系

分享链接、多用户协作、互动链接——这些是 SaaS 形态，我一个人管 20 站不需要。**但「导出一份客户能看的报告」不是 SaaS 功能，是刚需**，这一块被连同分享一起划到「不做」里，是误伤。

---

## 5. 我最希望工具提供什么（按优先级）

### P0：跨站异常总览（一屏回答「哪些站跌了」）

一张表：23 个站，按点击损失绝对值降序，列点击/展示/会话的当期、上期、变化率、损失量、数据日期、数据完整度。默认只看异常站，可按客户分组过滤，点一行直接进该站的诊断。

**为什么 14 个侧栏项解决不了**：「概览」的多站对比表只给并排数值，不排序、不过滤、不标异常；「站点组合」是管理属性列表的地方，不是绩效视图；「警报」只看当前站，且 20% 硬阈值固定。三者各有一块拼图，但没有一个页面负责「跨站异常排序」这件事。用户要自己把三页拼起来。

### P0：批量诊断（一次回答「跌在哪、为什么」）

选中上周跌幅 Top N 的站，一键对每站跑同一组报告：波动拆解（页面/词维度）+ 蚕食 + 衰退 + 算法更新关联 + 索引覆盖，输出一份按站分组、按贡献量排序的差异清单。归因必须标注证据类型和置信度（是事件重合还是规则命中），不要给「大概是算法更新」这种空话。

**为什么 14 个侧栏项解决不了**：「分析中心」是单站、单报告、单参数表单；「站点档案」的波动拆解也是单站标签。28 份报告再全，也没有「对 N 个站跑同一份报告并汇总」的批量执行器。自动化 `Schedule` 是单站单 workflow，建 60 个计划不是批量诊断。

### P0：客户周报导出

一份可交付物：站名、周期、三引擎核心指标变化、Top 涨跌页面/词、发现的问题、已排优先级的修复建议、证据来源与口径声明。格式要 PDF 或可打印 HTML，带我的品牌头，能直接发给客户。参数快照要能复跑。

**为什么 14 个侧栏项解决不了**：没有任何一个页面有导出按钮；CLI `export` 只吐两份报告的原始 JSON；分享功能被整体划到「不做」。「工具」页只是 15 张只读卡片，连 `tools/call` 按钮都没有（`internal/ui/tools.go:18-50`），更谈不上导出。

### P1：全站统一优先队列与协同

把 Finding 契约、22 项权重、`top-fixes` 串起来，输出一个可跨站排序、可指派、可标记「已修/待验证」的修复队列；drift 快照作为「修完之后发生了什么」的验证证据。

**为什么 14 个侧栏项解决不了**：这五项现在全是零调用的叶子库；「审批」「任务」页管的是自动化执行状态，不是修复事项的状态机。侧栏里没有一个「修复队列」。

### P1：站点分组与主动告警

客户分组（标签/置顶/隐藏）要能持久化并驱动全盘工具；告警要按组阈值、连续下跌天数、绝对损失触发，主动推送而不是我点按钮。

**为什么 14 个侧栏项解决不了**：站点列表没有标签持久化；`portfolio_summary` 的 `tags` 只是回显参数；警报页是单站即时快照，不是跨站规则引擎。

### P2：必应一键接入与 AI 流量视图

必应是我 6 个客户的主要流量来源，现在要我手填 `SEO_BING_API_KEY` 才能在提示词里看到一行数字。GSC/GA4 的 OAuth 已经有完整流程，必应应该同等待遇。AI referrals 报告已有，但没进我的周报模板。

---

## 6. 结论

如果给本轮落地打分：**作为「可信的单站数据读取与报告引擎」，我给 7/10；作为「20 站代运营的周报工作台」，我给 3/10。**

诚实性方面做得好：缺依赖说缺依赖、缺数据不补零、口径写在报告 JSON 里，`dependency_missing` 不是假数据。这部分我认可。但本轮投入最大的五件事（Finding 契约、22 权重、drift、Wilson、确定性审计）全是零生产调用的死代码；扩到 25 个工具里有一半是薄别名；七个提示词模板的参数和工具对不上，还被强行禁掉了「给建议」；真正解决我痛点的跨站总览、批量诊断、客户报告导出，三样都没有。

我最想看到下一轮做的不是第 26 个工具，而是**一个页面 + 一条链路**：跨站异常总览 → 选中异常站批量诊断 → 生成客户周报导出。把已有的波动拆解、top-fixes、Finding 契约、22 权重接进这条链路，比再写十个叶子库有用得多。

规则之外补一句：别再把竞品的「不给建议、不猜原因」当产品纪律照搬。我的客户付钱买的是判断，不是数字朗读者。
