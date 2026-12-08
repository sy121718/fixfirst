# SEO 用户真实操作与数据需求分析（网络证据版）

> 调研日期：2026-11-29。用途：为 `go_seo` 的下一轮产品规划提供「用户实际会做什么、看什么、为什么付费」的证据基线。
> 本文是需求调研，**不是实施提案**；文中对 `go_seo` 的映射是现状核对，不代表已承诺改动。
> 所有 URL、标题、引文、数字均来自本次实际访问到的来源；凡未取到正文的，明确标注为「搜索摘要」或「search-snippet-only」。凡未在来源中显示的投票数/评论数，写「未显示」，不猜测。

---

## 0. 结论先行：五个最重要的发现

1. **每日/每周真正高频的不是「28 种报告」，而是四个动作**：看点击/展现是否异常、找高展现低 CTR 页面、看排名波动、看索引是否掉。Reddit 上「Do you open GSC daily?」的最佳答案是「Yep. I open it daily, multiple times. I think I have a problem......」（[R-04](https://www.reddit.com/r/SEO/comments/14lz8ty/do_you_open_gsc_daily/)）；Semrush 官方明确写「You should check keyword rankings at least once per week to spot trends and avoid overreacting to daily fluctuations.」（S8）；Moz 官方写「Moz Pro automatically crawls weekly and alerts you to any new and critical issues」（M3）；Google 自己在入门文档写「无需每天都登录本工具……建议您大致每个月或每当更改网站内容时检查一次您的账号」（[G-zh](https://developers.google.com/search/docs/monitor-debug/search-console-start?hl=zh-cn)）。**从业者实际频率远高于 Google 官方建议频率**，这是工具的生存空间。

2. **「Google 没有 AI 数据」这个假设在 2026 年已经失效**。Google 官方帮助明确：「As of August 31, 2026, we've rolled out these insights to all websites worldwide.」并列出「The generative AI performance report includes impressions for the following generative AI capabilities on Google Search: AI Overviews, AI Mode.」（[G-12](https://support.google.com/webmasters/answer/16984139?hl=en)）。而 `go_seo` 现在的 `ai-queries` section 仍声明「GSC 不标记 AI Mode 或 AI Overviews，这是基于查询文本的启发式」（`internal/reports/main_sections.go`）。**这是最明确的一处「来源已变、产品口径未跟」的缺口**。注意 Google 新报告只有 impressions，没有 clicks，且沿用 1,000 行限制。

3. **付费意愿最集中的是「排名追踪 + 技术审计 + 外链监控 + 客户报告」四件套，而不是花哨分析**。Ahrefs 说 Site Explorer「absolutely indispensable」并教用户「one of the first things you might want to check is our Opportunities report」；Semrush 用户证言「I like the 'position tracking' section the most」；Screaming Frog 证言「I can't think of any I use more often than Screaming Frog. To me, it's the Swiss Army Knife of SEO Tools」。三家厂商都把 crawl 设为 recurring/weekly。这些是「用户愿意持续付钱」的信号，强于一次性审计。

4. **数据的四条硬限制必须产品化，而不是藏在文档里**：表格 1,000 行上限、数据通常 2–3 天可用、匿名查询被省略导致过滤后 totals 不一致、图表按 property 而表格按 page 聚合导致 CTR/position 口径不同（[G-10](https://support.google.com/webmasters/answer/17010575?hl=en)、[G-31](https://developers.google.com/webmaster-tools/v1/how-tos/all-your-data?hl=en)）。`go_seo` 已有 `doNotClaim`/`dataStatus` 等诚实口径设计，这是低成本高回报的差异化，应扩展到这些新维度。

5. **中文市场是「双引擎分治」，不能直接用 Google 心智套百度**：StatCounter 2026-10 中国份额百度 49%、Google 6.83%（B-21）；中文社区高频词是「收录量 vs 索引量」「抓取诊断」「死链提交」「部分提交配额」，而百度官方写「索引量是流量的基础，索引量数据的每一个变动都拨动着站长敏感的神经」（A-3）。`go_seo` 目前有 Bing/Clicky/Simple/DataForSEO/Ahrefs provider，**没有百度搜索资源平台 provider**，这是中文场景的结构性缺失。

---

## 1. 调研方法与证据分级

### 1.1 覆盖来源（本次实际访问）

| 来源类别 | 条目数 | 主要通道 | 证据等级 |
|---|---|---|---|
| Reddit r/SEO、r/bigseo、r/TechSEO | 70 | Google 搜索结果摘要（Reddit 本体被网络安全拦截） | 中：标题/摘要/评论徽标真实，upvote 多数不可见 |
| Google Search Central 官方帮助与博客 | 35 | 用户浏览器直接读取页面正文 | 高：逐字原文，含 2026 新文档 |
| Ahrefs / Semrush / Moz / Screaming Frog / Looker Studio 连接器官方 | 61 | curl 正文 + 浏览器正文 | 高：逐字原文 |
| 中文社区（百度搜索资源平台、月光博客、爱站、站长之家、知乎、知识星球公开足迹） | 19 | 正文 + 搜索摘要 | 中高：封闭社区仅有公开足迹 |
| 2025–2026 趋势与第三方研究（Pew、Ahrefs、Seer、Authoritas、Semrush、Sparktoro、Gartner、Adobe、Similarweb、arXiv） | 21 | 正文 + 标注摘要 | 中高：已标注第三方转述 |

**合计 206 条来源条目**（本文按需求聚合呈现，附录保留索引）。

### 1.2 工具限制（影响证据强度，必须披露）

- `WebFetch` 对所有域名返回 "Unable to verify if domain is safe to fetch"；`curl` 对 Google、Reddit 直连超时；Reddit 本体（含 old.reddit、JSON API、Jina、Libreddit）返回 "You've been blocked by network security"。
- 可用通道：用户浏览器（`mcp__baocode__browser_open` + `browser_evaluate`）读取 Google 官方与 Screaming Frog 正文；`curl` 读取 Ahrefs/Semrush/Moz 正文；Google 搜索结果页读取 Reddit 摘要。
- 因此 **Reddit 条目的 upvote 数几乎全部「未显示」**，评论数来自 Google 的「N 条评论 / N 个回答」徽标，只能作为相对热度参考，不能当精确统计。
- 中文封闭社区（生财有术、知识星球内部帖、公众号原文）不可公开访问；仅采信知识星球公开足迹。样本偏差存在。
- 凡标注「搜索摘要」的引文，逐字来自搜索结果片段，未抓取正文；凡「标题即帖文」的，没有正文引文，不补写。

### 1.3 需求分级定义

- **高频刚需**：有多类独立来源（社区 + 官方 + 厂商）同时指向，且社区证据显示按日/周执行。
- **中频有用**：有明确厂商产品化或官方报告支撑，社区证据显示按月/按季度或按项目执行。
- **小众/场景化**：只在特定问题（迁移、处罚、日志、本地网格）出现，或只有单一来源簇。

### 1.4 使用频率估计方法

频率不是问卷统计，而是基于三类信号的交叉判断：
1. **社区自述**：帖子正文/高赞回答中出现 "daily / multiple times / weekly / every couple weeks / monthly" 等词。
2. **厂商 cadence**：官方产品页明确写 "daily ranking updates" / "automatically crawls weekly" / "weekly or monthly is fine"。
3. **数据源物理约束**：GSC 数据 2–3 天延迟、URL Inspection 每日配额，决定了某些动作不可能真正实时。

估计值用「日 / 周 / 月 / 季/一次性」四档表示，并给出对应证据编号，供后续自行复核。

---

## 2. 需求清单（按使用频率分组）

> 每条格式：需求编号 + 一句话需求 + 频率/等级 + 证据（URL / 原文 / 来源类型）+ go_seo 现状映射。
> `go_seo` 现状口径：`已有`＝有真实实现且有对应报告/工具；`部分有`＝有相邻能力但缺关键维度或数据源；`缺失`＝代码中无对应实现。

### 2.1 高频刚需：每天/每周真正会看的数据

---

#### N01. 看「点击/展现是否异常」——每日健康快照

**等级：高频刚需｜频率：日（从业者） / 月（Google 官方建议）**

证据：

- [R-04](https://www.reddit.com/r/SEO/comments/14lz8ty/do_you_open_gsc_daily/)「Do you open GSC daily?」— 评论 50+，Google 显示 51 个回答，upvote 未显示。引文（搜索摘要）："I was having a chat with friends who are into SEO and I was surprised to hear they don't open GSC daily to see the numbers from the latest available day." / "Yep. I open it daily, multiple times. I think I have a problem......"
- [R-02](https://www.reddit.com/r/SEO/comments/1xi4auu/hi_guys_what_are_you_doing_for_daily_things_to_do/)「Hi guys, what are you doing for daily things to do for SEO」— 约 2026-10，评论 30+ / 39 个回答。引文："Daily, I would spend more time on Search Console than on publishing. Look for pages with impressions ..."
- [R-05](https://www.reddit.com/r/SEO/comments/1q0fvdq/does_anyone_actually_enjoy_using_google_search/)「Does anyone actually enjoy using Google Search Console?」— 约 2025-12，评论 90+ / 96 个回答。引文："Genuine question. I use GSC daily but not very happy with the current UX. The data is there. The UX is not."
- [G-zh](https://developers.google.com/search/docs/monitor-debug/search-console-start?hl=zh-cn) 官方中文原文（页面正文）："无需每天都登录本工具。如果 Google 在您的网站中发现了新问题，Search Console 会通过发送电子邮件提醒您。不过，建议您大致每个月或每当更改网站内容时检查一次您的账号，确保数据稳定可靠。"
- [G-I3](https://developers.google.com/search/blog/2025/06/search-console-insights?hl=en) 官方博客："Quickly see your total clicks and impressions from Google Search and how they're trending compared to the previous period. This helps you monitor your site's health on Google and identify significant shifts."
- I1 同页："The new Insights report provides an accessible way for content creators, bloggers, and site owners to understand their website's performance without needing to be data experts."

**判断**：社区自述日频率远高于 Google 官方建议，说明"降低查看成本"本身是价值。`go_seo` 的 dashboard `Overview` 已聚合 GSC/GA4 的 SearchTotals、DayPoint、QueryRow、PageRow（`internal/dashboard/dashboard.go`），UI 有概览面板与警报面板（`internal/ui/overview.go`、`internal/ui/alerts.go`）。**映射：已有**，但需补「数据已到哪天 / 是否 preliminary」的显式提示（N20）。

---

#### N02. 流量下跌/异动归因——每周或事件触发

**等级：高频刚需｜频率：周 + 事件触发（更新日、发布日）**

证据：

- [R-19](https://www.reddit.com/r/SEO/comments/1qtm52u/big_traffic_drop_after_dec_11_2025_google_core/)「Big traffic drop after Dec 11, 2025 Google core update」— 约 2026-01，评论 60+。引文："Big traffic drop after Dec 11, 2025 Google core update – need help diagnosing what went wrong ; GSC: No manual actions, no security issues."
- [R-20](https://www.reddit.com/r/SEO/comments/1wgedxu/traffic_dropped_by_90_after_dec_2025_update_all/)「Traffic dropped by 90% after Dec 2025 update – All actions without improvement」— 约 2026-09，评论 60+。
- [R-21](https://www.reddit.com/r/SEO/comments/1u9adk1/google_updates_completely_crushed_my_independent/)「Google updates completely crushed my independent web app」— 约 2026-06，评论 30+。引文："Google updates crushed my independent web app, dropping weekly US clicks from 3,297 to 249. For years, my tool consistently held Position 2 ..."
- [R-18](https://www.reddit.com/r/SEO/comments/1lx9sdm/ive_had_two_agencies_claim_organic_search_traffic/)「I've had two agencies claim organic search traffic is down across the board for all their clients due to PAA/AI Overview & other AI tools.」— 约 2025，评论 60+。
- [G-09](https://support.google.com/webmasters/answer/17010961?hl=en) 官方 "Common tasks and use cases"："Debugging traffic drops or spikes — A drop in organic Search traffic can happen for several reasons, and most of them can be reversed." 以及 "Sort by the Difference column to see queries or pages with significant change from a previous period."
- [G-08](https://support.google.com/webmasters/answer/17011364?hl=en) 官方："It can be difficult to determine if a specific change you made to a page directly caused an improvement in Search performance."
- S9 官方："Position Tracking works differently: It stores daily rankings for 60 days and weekly rankings for up to 140 weeks, starting from the day you create a campaign."

**判断**：`go_seo` 有 `traffic-anomaly`（统计异动）、`segment-impact`（分组对比）、`update-correlation`（与官方更新窗口对比）、`update-postmortem`（更新前后赢家输家），以及新落地的 `Contribution`（波动贡献拆解，按维度/指标切换，`internal/reports/contribution_report.go` + `internal/ui/contribution.go`）。**映射：已有，且在贡献拆解上领先**。但官方更新事件源需在 `updates` 命令中保持可追溯；`docs/01-product-spec.md` §8 已规定「算法更新优先官方事件源，保存来源和时间」。

---

#### N03. 关键词/排名追踪（每日或每周，必须看趋势而非单点）

**等级：高频刚需｜频率：周（Semrush 官方建议），日（厂商产品默认）**

证据：

- S8「How to Track Keywords: Tips, Examples & Checklist」（2024-04-29，更新 2025-09-22）："You should check keyword rankings at least once per week to spot trends and avoid overreacting to daily fluctuations. Daily swings are normal, so focus on consistent movement over time."
- S2 Semrush Position Tracking 产品页："See exactly where you rank, which SERP features you own, and where competitors are gaining ground. Daily ranking updates show whether your content strategy is holding up — and when it's time to adjust." 用户证言："I like the 'position tracking' section the most. Seeing visibility in the graph and reviewing what keywords are improving or dropped is really helpful."
- M2 Moz Rank Tracking："Track your site's keyword ranking performance and overall visibility on the SERP over time to know what's working and what's not." / "Moz's industry leading SEO metrics give you the highest-quality comprehensive snapshot of your keyword rankings over the week, month, or specific range of time."
- A4 Ahrefs："if you have a list of your most important keywords that you want to keep a close eye on, you can add them to Ahrefs' Rank Tracker."
- [R-23](https://www.reddit.com/r/SEO/comments/1m94q6z/whats_the_best_keyword_traffic_monitoring_tool/)「What's the best keyword / traffic / monitoring tool?」— 约 2025，评论 50+ / 57 个回答。引文："I've tried ahrefs, it was okay but seemed quite inaccurate. Any other recommendations?" / "With AI Mode, even SimilarWeb is hit and miss."
- [R-24](https://www.reddit.com/r/SEO/comments/1ea2xvv/keywords_tracking_tool/) — 引文："Are there any accurate keyword tracking tools after Google modified search result parameters?"
- [R-28](https://www.reddit.com/r/SEO/comments/1rlnqpn/seo_tools_give_different_rankings_than_actual/) — 约 2026-03，评论 20+ / 27 个回答，标题即帖文（无正文引文）。

**判断**：`go_seo` 有独立 `internal/rank/` 模块（AddKeyword / ListKeywords / Latest / Previous / History / CheckSite，DataForSEO runner），UI 有「排名」面板（`internal/ui/rankings.go`），并有 `research.ranked_keywords`。**映射：已有**，但 Reddit 反复抱怨的「工具排名 ≠ 实际本地 SERP」需要在 UI 显式标注口径与设备/地区参数；代码中 `rank.Keyword` 已带 country/device，具备基础。

---

#### N04. 索引覆盖 / 收录状态检查——每周或每次发布后

**等级：高频刚需｜频率：周（厂商 recurring crawl），事件触发（发布后）**

证据：

- [G-16](https://support.google.com/webmasters/answer/7440203?hl=en) Page indexing report 官方："See which pages Google can find and index on your site, and learn about any indexing problems encountered." / "The Page indexing report shows the Google indexing status of all URLs that Google knows about in your property." 并注明 "the list of example URLs in the report is limited to 1,000 items"。
- [G-17](https://support.google.com/webmasters/answer/9012289?hl=en) URL Inspection："There is a daily limit of inspection requests for each property that you own." / "This is not a live test. The results shown are from most recently indexed version of a page, not the live version on the web."
- M3："Moz Pro automatically crawls weekly and alerts you to any new and critical issues so you can fix them before they cause major problems."
- S7："Diagnose indexing issues by checking GSC's page indexing report first, then running Site Audit to find the URLs and causes behind them."
- [R-01](https://www.reddit.com/r/SEO/comments/1f2aiec/what_does_your_dailyweekly_seo_tasks_look_like/) 主题相关：daily/weekly 工作流帖（30+ 评论，35 个回答）。
- A-3 百度搜索资源平台：「索引量是流量的基础，索引量数据的每一个变动都拨动着站长敏感的神经，"索引量下降之后该如何着手分析"一直是各位讨论的热门话题。」

**判断**：`go_seo` 有 `index-coverage`、`setup-check`、`audit-page`（`url-inspect` 别名）、`link-recovery`、`redirect-trace`，并有 `internal/sitemap/Discover`；产品规范 §8 明确「全站收录仅接受 GSC Page Indexing 快照」。`docs/02-capability-matrix.md` 记载 15 个 MCP 工具中 `seo_index` 已接真实报告、`seo_page` 仍是桩。**映射：已有（Google 侧） / 缺失（百度侧收录量口径）**。

---

#### N05. 高展现低 CTR / quick wins——每周挑优化对象

**等级：高频刚需｜频率：周**

证据：

- [G-09](https://support.google.com/webmasters/answer/17010961?hl=en) 官方逐字操作步骤："To see your lowest CTR pages: Select CTR as your metric by clicking the scorecard on top of the chart. Open the Pages tab. Sort the table by CTR (ascending)." 并给出改进建议："consider updating the page's title and description to better represent the content"。
- [G-07](https://support.google.com/webmasters/answer/17011259?hl=en)："you can use the query dimension to look for expected and unexpected queries, or to find queries with high impressions and low CTR for opportunities to improve your page title and description."
- [R-59](https://www.reddit.com/r/SEO/comments/1ooopx7/high_impressions_low_ctr_what_increased_your/)「High impressions, low CTR - What increased your Google ...」— 约 2025，评论 10+ / 12 个回答。引文："I own a site that gets 300k+ impressions per day, but my CTR is very bad (0.3% with an average rank of 4.5-6)."
- [R-60](https://www.reddit.com/r/SEO/comments/1xymhwu/impressions_up_15x_in_4_months_but_ctr_dropped/) — 约 2026-11，评论 10+ / 17 个回答，标题即帖文。
- [R-36](https://www.reddit.com/r/SEO/comments/1updgsx/how_would_you_structure_a_modern_firstpass_seo/) — 引文："On top of everything I would put quick-wins and red flags section."
- A11 Ahrefs："one of the first things you might want to check is our Opportunities report in Site Explorer. The report covers the highest priority items that we believe will have the most impact for most websites."

**判断**：`go_seo` 有 `quick-wins`、`ctr-underperformers`、`second-page`、`striking-distance`、`page-opportunities`、`content-optimization`、`refresh-priorities`，主报告 15 sections 含 `quick-wins`/`low-ctr`/`striking-distance`/`second-page`。**映射：已有（覆盖度甚至超过需求）**。

---

#### N06. 技术审计/抓取错误按优先级排队——每周或发布前后

**等级：高频刚需｜频率：周（自动抓取），月（人工深审）**

证据：

- F1 Screaming Frog 产品页："The Screaming Frog SEO Spider is a website crawler that audits your site for over 300 SEO issues to help improve both SEO, and UX." 证言："I can't think of any I use more often than Screaming Frog. To me, it's the Swiss Army Knife of SEO Tools."
- F2："Errors – Client errors such as broken links & server errors (No responses, 4XX client & 5XX server errors). Redirects – Permanent, temporary, JavaScript redirects, meta & HTTP refreshes, redirect chains and loops."
- F3："Review Robots & Directives — View URLs blocked by robots.txt, meta robots or X-Robots-Tag directives such as 'noindex' or 'nofollow', as well as canonicals..."
- F6："Schedule crawls to run at chosen intervals and auto export crawl data to any location, including Google Sheets." / "Compare Crawls & Staging — Track progress of SEO issues and opportunities and see what's changed between crawls."
- F10："That's why we always begin with a technical audit; it reveals the subtle yet high-impact opportunities that drive scalable growth..."
- S1 Semrush Site Audit："Lists of issues are ranked by severity. Fix the highest severity issues first for the biggest wins." 页面标注 "Daily, weekly, and monthly data refreshes"。
- A2 Ahrefs："Hundreds of technical issues can hurt your site, and they can pop up at any moment. That's why it's super important to check for them periodically and fix any major issues that come up." / "Just choose the option to run scheduled crawls when setting up your project (weekly or monthly is fine for most sites)."
- [R-55](https://www.reddit.com/r/SEO/comments/1q4sj44/what_platform_for_seo_audit/) — 约 2026-01，评论 30+ / 34 个回答。引文："What platform is everyone using these days for SEO Audits for clients? I was going to continue using Screaming Frog..." / "We use a custom one made on Python, but we'd use Screaming Frog otherwise, no doubt at all."
- [R-54](https://www.reddit.com/r/TechSEO/comments/1uobed2/what_features_are_musthaves_in_a_modern_technical/) — 约 2026-07，评论 20+ / 29 个回答，Google 显示「6 票」。引文："I'm building a web analysis platform focused on technical SEO, and I'd love to hear what other SEO professionals actually use in their daily workflow." 这条几乎直接命中本研究问题。

**判断**：`go_seo` 有 `site-crawl`、`audit-urls`、`audit-page`、`top-fixes`、`crawler-rules`、`explain-crawl-issue`、`internal-links`、`redirect-trace`、`performance-audit`；阶段 5 落地统一 Finding 契约、22 项权重计分、确定性技术审计、drift 快照（`internal/crawl/technical*.go`、`internal/reports/scoring.go`）。**映射：已有**。缺的是 Screaming Frog 明确强调的 **crawl 对比与变更追踪**（F6）——go_seo 有 drift 快照但主要面向 title/meta/canonical 等六类，需确认是否覆盖全 crawl diff。

---

#### N07. 外链监控：新增/丢失/断链告警——每周或月度

**等级：高频刚需（代理/付费用户）｜频率：周（Semrush 日更数据），月（Ahrefs 客户报告）**

证据：

- A9 Ahrefs Link Reclamation："Site Explorer > enter your domain > Backlinks > Lost. Here you will see all the backlinks you've lost during the past 30 days." / "Link reclamation isn't a one-time process. You will lose links all the time for many different reasons. It pays to regularly check for lost links and reclaim any that you can."
- S4："See every link pointing to your site, with backlink data updated daily, including authority scores, anchor text, and link status." 用户证言："I use it daily for keyword research, competitor analysis, backlink audits, and content optimization."
- [G-28](https://support.google.com/webmasters/answer/9049606?hl=en) Links report 官方："See who links to you the most, your top-linked pages, and more." / "Tables are limited to 1,000 rows, so tables may be truncated in larger or more linked-to sites." / "The report includes links that Google has found over time. These links may have since been removed, or a page may no longer exist. The report doesn't specify if a link is marked as nofollow."
- [R-48](https://www.reddit.com/r/SEO/comments/1hsuh3f/backlink_monitor_tool/) — 约 2025，评论 5。引文："Which is the best and most affordable tool to track all the backlinks you built? To monitor 401/404 and dropped etc - with somehow automated emails to ..." / "Ahref backlink analysis"
- A-8 爱站工具包："实时监控每天排名波动 整站关键词排名实时自动监控..." + "掌握网站收录情况 计算网站页面收录率、整站页面状态码查询、检测死链并提供死链入口..."
- A-9 站长之家："对于站长和SEO人员，每天必做的事情之一就是查询网站综合数据，包括快照，收录，外链，PR值，关键词排名等等。"

**判断**：`go_seo` 的 28 报告里**没有独立的 backlink 报告**；只有 `research.backlinks`、`research.pages_by_backlinks`、`research.link_gap`、`research.mentions` 这些付费 provider 动作，且 15 MCP 工具里 `seo_research` 是固定 `dependency_missing` 桩（见 `docs/integration/00-go-seo-baseline.md` §3.1）。GSC Links report 也没有对应报告/工具。**映射：部分有（付费 research 动作存在但未接 MCP，且无 GSC 原生外链报告）**。中文侧「友情链接监控」也无对应实现。

---

#### N08. 结构化数据 / 富媒体结果状态——月度或发布后

**等级：中频有用（部分垂直站高频）｜频率：月 / 事件触发**

证据：

- [G-22](https://support.google.com/webmasters/answer/7552505?hl=en)："Rich result reports in Google Search Console show structured data (and its validity) found on your site. Valid structured data is eligible to appear as rich results in Google Search." / "The reports aren't a comprehensive list of all detected items. They show a sample of detected items..."
- [G-25](https://support.google.com/webmasters/answer/17011259?hl=en) Search appearance 现行类型含 Merchant listings、Product snippets、Review snippet、Videos、Job listings 等；**Breadcrumbs 未在现行 appearance 清单中单列**。
- [G-23](https://developers.google.com/search/blog/2023/08/howto-faq-changes?hl=en)："As of September 13, Google Search no longer shows How-to rich results on desktop, which means this result type is now deprecated." / "Going forward, FAQ (from FAQPage structured data) rich results will only be shown for well-known, authoritative government and health websites."
- [G-24](https://developers.google.com/search/blog/2025/06/simplifying-search-results?hl=en)："Starting on September 9, these types will be removed from Search Console rich result reporting, the Rich Result Test, and the list of Search appearance filters (if applicable for the type). The Search Console API will continue to support these types through December 2025." 且 "deprecated search appearance fields will be reported as NULL by October 1, 2025."

**判断**：`go_seo` 的 `crawl` 规则中有 JSON-LD 检查，`internal/crawl/technical.go` 覆盖 DOM 级元数据；但**没有富媒体结果状态专属报告**，也没有 Search appearance 维度分析（主报告只有 image-search、bing 等）。**映射：缺失（Google 增强报告层）**。注意：官方已下线多项类型，实现时应以现行 appearance 清单为准，避免做已废弃报告。

---

#### N09. 页面速度 / Core Web Vitals——月度，或改版前后

**等级：中频有用｜频率：月（CWV 报告），按需（单页 PSI）**

证据：

- [G-19](https://support.google.com/webmasters/answer/9205520?hl=en)："The Core Web Vitals report shows how your pages perform, based on real world usage data (sometimes called field data)." / "The Core Web Vitals report shows URL performance grouped by status (Poor, Need improvement, Good), metric type (CLS, INP, and LCP), and URL group (groups of similar web pages)." / "Only indexed URLs can appear in this report."
- [G-21](https://developers.google.com/search/blog/2016/05/a-new-mobile-friendly-testing-tool?hl=en)："Update on December 1, 2023: The Mobile Friendly Test and the Mobile Usability report have been retired." — 重要纠偏。
- [R-51](https://www.reddit.com/r/SEO/comments/1mv6a5e/struggling_with_core_web_vitals_psi_says_failed/) — 约 2025，评论 20+。引文："On PageSpeed Insights, my Core Web Vitals Assessment is showing as Failed (screenshot attached). LCP is around 2s, CLS is 0.11, and TTFB is 0.9s ..."
- [R-50](https://www.reddit.com/r/SEO/comments/1p76pz7/does_core_web_vitals_matter_in_2025/) — 约 2025，评论 20+ / 28 个回答。引文："I have a client who is adamant we look into the CWV of their website since it does not pass for desktop but mobile is fine."
- [R-52](https://www.reddit.com/r/SEO/comments/1x0u3uf/we_are_lost_on_what_the_cause_was_and_lost_on/) — 约 2026-10，评论 20+。引文："Only the real-user Core Web Vitals above it count; none shown? Wix's Site Speed dashboard has its own real-visitor vitals."
- F5 Screaming Frog："Connect to the Google Analytics, Search Console and PageSpeed Insights APIs and fetch user and performance data for all URLs in a crawl for greater insight."

**判断**：`go_seo` 有 `performance-audit`（Lighthouse lab + CrUX field 分列），`internal/performance/crux.go` + `lighthouse.go`，主报告 `issues` 含性能项，自动化预设 `performance-health`。**映射：已有**，且 lab/field 分离符合官方口径。缺的是 GSC CWV 报告的 URL group × 状态 × 指标结构的直接复现（当前是单页/站点级）。

---

#### N10. 关键词蚕食（cannibalization）检测——月度或内容规划时

**等级：中频有用｜频率：月 / 内容规划触发**

证据：

- [R-37](https://www.reddit.com/r/SEO/comments/1r2hgif/what_is_the_best_way_to_diagnose_cannibalized/) — 约 2026-02，评论 10+。引文："Simplest starting point: go to Google Search Console, click Performance, then filter by a keyword you suspect is cannibalized. Switch to the ..."
- [R-38](https://www.reddit.com/r/SEO/comments/1skbj17/heres_what_i_have_learnt_about_keyword/) — 约 2026-04，评论 30+。引文："Open Google Search Console, pull your search analytics data filtered by query and page. If you see the same keyword showing multiple different ..."
- [R-39](https://www.reddit.com/r/SEO/comments/1pip29y/how_do_you_find_cannibalized_topics/) — 约 2025-12，评论 30+。引文："Google Search Console is handy for this. Just click on any query and see how many pages are showing for that keyword, if its a non branded ..."
- [R-40](https://www.reddit.com/r/SEO/comments/1rn48ay/detecting_keyword_cannibalisation_with_vector/) — 约 2026-03，评论 8。引文："I'm building an automated cannibalisation detection pipeline and I'd love some feedback on the approach. Most tools just flag URLs competing for ..." / "imo, vector similarity alone might miss distinct user intent at different journey stages."
- [R-41](https://www.reddit.com/r/SEO/comments/1ays6g4/looking_for_free_tool_to_find_cannibalization/) — 引文："Create a simple looker studio dashboard to identify content cannibalization."
- [G-09](https://support.google.com/webmasters/answer/17010961?hl=en) 官方："To view the specific pages from your site that Google has shown for a given query: Click the Queries tab. Click a query in the table to filter all report data to the selected query. View the Pages tab to see which URLs were shown."

**判断**：`go_seo` 有 `cannibalisation` 报告（query × URL 重叠与搜索曝光份额），主报告 section `cannibalization`。**映射：已有**。注意报告 `avoidWhen` 已写「不要把每个多 URL 查询都当问题」，符合 R-40 的批评。

---

#### N11. 报告自动化 / 多客户月报——周/月，代理刚需

**等级：高频刚需（代理场景）｜频率：周（commentary）+ 月（正式报告）**

证据：

- A7 Ahrefs "SEO Reporting for Agencies"："Weekly commentary update with SEO performance highlights using Ahrefs, Pi Datametrics, GSC, and other tools" / "Daily performance reports on core KPIs from Adobe Analytics/GA 360 with a call if necessary." 同页："Agencies can automate their SEO reporting easily by using a free and easy-to-use solution like Google Looker Studio (GLS)".
- A6 Ahrefs report template："organic traffic is the starting point for most SEO analysis, visualizing your organic traffic performance in a slide gives clients a quick idea of whether their SEO campaign is on track."
- S13 Semrush："The first slide is the most straightforward to create. An executive summary page highlights the most important information in the report."
- G1 Looker Studio 官方连接器："The Data Studio Search Console connector helps you measure and analyze your site's performance on Google Search. You can extend those reports to include data from other sources, such as Google Analytics and Google Ads, to give you a more comprehensive view of your online presence."
- G3 官方模板："Templates let you visualize your data in a finished report. Use these reports 'as is' or customize them to fit your unique requirements."
- G4 官方数据控件："Data controls give report viewers a way to select the account that provides the data that they want to see in a report. Data controls can eliminate the need to create separate reports and data sources for your various accounts."
- [R-34](https://www.reddit.com/r/SEO/comments/1mjmqe4/advanced_seo_reporting_tools_getting_away_from/) — 约 2025，评论 4。引文："Every month I generate a comprehensive report that combines keyword positions, backlink monitoring, and GA4 performance data for all active ..."
- [R-33](https://www.reddit.com/r/SEO/comments/1e9wmca/seo_reporting/) — 引文："Looker Studio is great and it's free. Just create a dashboard ... I've built a custom report that combines relevant KPI's from GSC and GA4."
- [R-31](https://www.reddit.com/r/SEO/comments/1sephya/how_are_you_guys_handling_seo_content_work/) — 约 2026-04，评论 60+ / 69 个回答。引文："Wanted to understand how you're managing everything when you have multiple clients..." / "Been a freelancer, now running my own agency. The one thing that never changed is the reporting ..."

**判断**：`go_seo` 有 `export` CLI + 专用 `export refresh-priorities`/`update-postmortem`，自动化预设（daily-opportunities、index-health、content-decay、technical-queue、performance-health）+ SQLite 调度器（`cmd/scheduler`、`internal/automation`）+ 通知（webhook/Telegram/email，`internal/notify`）。**映射：部分有**：有调度和导出，但缺「多客户模板 + 账户切换 + 一键月报」的交付形态，也没有 GSC annotations（Google 官方专文支持在图上做变更标注）。

---

#### N12. AI 可见性 / AI Overviews 影响量化——2026 年升为周级

**等级：高频刚需（2026 新增）｜频率：日/周（提示词追踪），月（汇总）**

证据：

- [G-12](https://support.google.com/webmasters/answer/16984139?hl=en)："Note: As of August 31, 2026, we've rolled out these insights to all websites worldwide." / "The generative AI performance report includes impressions for the following generative AI capabilities on Google Search: AI Overviews, AI Mode." / "Note that the usual data limitations (1,000 row limitation, time period, etc) for the Search performance report also apply to this report."
- [G-13](https://developers.google.com/search/blog/2026/06/gen-ai-performance-reports?hl=en)："Today, we're excited to announce the launch of new Search Generative AI performance reports in Search Console, including dedicated reports for Search and Discover..." / "This data is included in the overall performance report, where it will continue to be tracked..."
- B-1 Pew Research（2025-07-22）："Users who encountered an AI summary clicked on a traditional search result link in 8% of all visits. Those who did not encounter an AI summary clicked on a search result nearly twice as often (15% of visits)." 样本 "68,879 unique Google searches. Some 12,593 of these searches produced an AI summary"。
- B-2 Ahrefs（2025-04-17）："We analyzed 300,000 keywords and found that the presence of an AI Overview in the search results correlated with a 34.5% lower average clickthrough rate (CTR) for the top-ranking page" / "there is still no way to disambiguate AI Overview clicks and impressions from the rest of your Search Console data."
- B-3 Ahrefs 更新（2026-02-04）："We found that the presence of an AI Overview now correlates with a 58% lower average clickthrough rate for the top-ranking page."
- B-4 Seer Interactive（2025-11-04）："When you are cited in an AIO, you get 35% more organic clicks and 91% more paid clicks compared to when you are not cited at all." 样本 "3,119 search terms across 42 client organizations and 25.1M organic impressions"。
- A12 Ahrefs："Run your most important prompts daily for at least a week. You can track them weekly instead, but it will take longer to collect enough data to see what's normal." / "Keep important or frequently changing prompts on daily tracking. Move more stable prompts to weekly tracking."
- S5 Semrush AI Visibility Toolkit："Know how often a brand appears in AI-generated answers across platforms, regions, and topics. Monitor your share of voice in AI answers over time."
- [R-68](https://www.reddit.com/r/SEO/comments/1ltwzlt/whats_the_best_aiogeo_analytics_and_research/) — 约 2025，评论 70+ / 73 个回答。引文："I'm in a research phase trying to figure out what the best platform is in order to improve AI search visibility but also monitor performance."
- [R-14](https://www.reddit.com/r/SEO/comments/1oeedq4/how_much_damage_does_ai_overview_do_to_a_websites/) — 约 2025，评论 20+。引文："Traffic drop is around −89% • Desktop: Click-through rate fell from 25% → 2.8% • Mobile: Click-through rate fell from 24% → 3% ..." / "I'm finding it a net gain... but it's damn hard to track and quantify for clients..."

**判断**：`go_seo` 有 `research.ai_answers`、`research.mentions`（付费 provider），`citation_sampling.go`（Wilson 95% 区间，`Estimated` 恒为 false），`skills/native/geo.go`（提及率/引用率/竞品占位/跨周趋势），`ai-referrals`（GA4 引荐会话），`content-optimization`，主报告 `ai-queries`（启发式）。**映射：部分有，且存在口径冲突**：GA4 引荐、付费 AI answers、本地 GEO 记录三种来源都是真实能力，但**没有 Google 官方 Generative AI performance report 的 impressions 数据**，且 `ai-queries` 的 caveat 文案（"GSC 不标记 AI Mode 或 AI Overviews"）在 2026-08-31 后已不成立，需改为「本报告仍为启发式；Google 已提供独立 AI 报告，本产品尚未接入」。参考 `docs/integration/ACCEPTANCE.md` 已明确「GEO 伪精确数字不进评分」，这条纪律应保留。

### 2.2 中频有用：每月/按项目看的数据

---

#### N13. 内容衰减 / 更新优先级——月度内容盘点

**等级：中频有用｜频率：月**

证据：

- [R-70](https://www.reddit.com/r/bigseo/comments/1vo544h/my_blog_posts_rank_for_a_few_days_then_completely/)「My blog posts rank for a few days, then completely ...」— 约 2026-08，评论 7，标题即帖文（无正文引文）。
- [R-22](https://www.reddit.com/r/SEO/comments/1y3c471/im_a_publisher_and_my_clicks_have_been_declining/) — 约 2026-11，评论 20+，标题即帖文。
- [R-36](https://www.reddit.com/r/SEO/comments/1updgsx/how_would_you_structure_a_modern_firstpass_seo/) 引文："On top of everything I would put quick-wins and red flags section. Then I would separate into two layers: first, confirm the site can be ..."
- A12 Ahrefs："AI visibility is not something you check once and fix once. Brands change. Products change. Competitors launch new features." — 同为「持续重测」逻辑。
- [G-I2](https://developers.google.com/search/blog/2025/06/search-console-insights?hl=en)："You can also identify 'trending up' pages that have seen the largest increase in clicks, and 'trending down' pages that might need a refresh or further investigation."

**判断**：`go_seo` 有 `decaying-pages`、`refresh-priorities`、`update-correlation`、`update-postmortem`、`query-clusters`、主报告 `content-decay`/`progress`。**映射：已有**。`docs/integration/ACCEPTANCE.md` 的复测闭环（`measurement_scheduled_at`）在此有直接落点。

---

#### N14. 竞品关键词 / 内容差距 / Share of Voice——月度或立项时

**等级：中频有用｜频率：月 / 项目触发**

证据：

- A1 Ahrefs："There is a report inside Site Explorer called 'Content Gap.' It looks for keywords that all your competitors are ranking for, but you don't."
- A8："For a high-level overview of the competitor landscape that is visually appealing, check out the Organic Competitors report in Ahrefs' Site Explorer. This shows you three different metrics at a glance including Organic Traffic Value, Organic Traffic, and the number of pages on the site."
- A15 Ahrefs Traffic Explorer（2026-11-05）："Enter any domain (a competitor's, a prospect, your own) and get an estimate of its total traffic across 10+ channels." / "AI traffic has its own line in the Channels report."
- S2："where competitors are gaining ground" / S5："Monitor your share of voice in AI answers over time."
- [R-66](https://www.reddit.com/r/SEO/comments/1qzd8yv/best_free_tools_for_reverse_engineering/) — 约 2026-02，评论 3。引文："Im looking for some advice on how to see what keywords competitors are ranking for without paying for a subscription if possible."
- M1 Moz："Track your SEO progress and prove your success with Campaigns — Manage your websites, monitor competitors, and generate custom reports."

**判断**：`go_seo` 有 `research.competitors`、`research.link_gap`、`research.serp_overlap`、`research.top_pages`、`research.keyword_ideas`（DataForSEO/Ahrefs 付费 provider），以及 `seo_research` MCP 工具名。**映射：部分有**——能力面广，但该 MCP 工具是固定 `dependency_missing` 桩，且没有本地/免费竞品分解（Reddit 的免费诉求未被满足）。

---

#### N15. 站点入驻 / 首次审计结构——每季度或新项目

**等级：中频有用｜频率：季 / 新站点**

证据：

- A3 Ahrefs audit template："Keep an eye on your organic traffic in Google Search Console or Ahrefs' Site Explorer." / "I also recommend scheduling regular crawls in Ahrefs' Site Audit."
- F10："we always begin with a technical audit; it reveals the subtle yet high-impact opportunities that drive scalable growth..."
- S7："I don't start an audit without read-only Search Console access. Semrush shows me where a site stands against competitors, but only GSC shows what Google actually did with each page."
- [R-57](https://www.reddit.com/r/SEO/comments/1imdxdr/seo_audit_tracking_stack_recommendation_please/) — 引文："Screaming Frog and Semrush sound like all you really need. You can create dashboards to report on what you need from GA and GSC in Looker Studio ..."
- [G-E02](https://support.google.com/webmasters/answer/9128669?hl=en)："How you use Search Console depends on your role, your site, and your personal needs. Read the appropriate section to get started."
- [G-zh](https://developers.google.com/search/docs/monitor-debug/search-console-start?hl=zh-cn) 官方四步：验证所有权 → 确保 Google 找到并读取网页 → 提交站点地图 → 监控表现。

**判断**：`go_seo` 有 `setup-check`、主报告 `teardown`、自动化预设 `site-onboarding-skill`（`seo-site-onboarding`），`docs/01-product-spec.md` §3.1 F 项明确纳入「站点入驻检查」。**映射：已有**。

---

#### N16. Sitemap 健康与提交状态——周/月

**等级：中频有用｜频率：周（发布多时） / 月（一般）**

证据：

- [G-18](https://support.google.com/webmasters/answer/7451001?hl=en)："Use the Sitemaps report to tell Google about any new sitemaps for your property, to see your sitemap submission history, and to see any errors that Google encountered when parsing your submitted sitemaps." / "The report can show a maximum of 1,000 submitted requests." / "If you have a small site (by small, we mean about 500 pages or fewer ...), you probably don't need a sitemap or this report."
- [G-zh](https://developers.google.com/search/docs/monitor-debug/search-console-start?hl=zh-cn)："即使您未执行这个步骤，Google 也能够发现您网站中的网页。不过，通过 Search Console 提交站点地图可能会使 Google 更快地发现您网站中的网页。"
- F7 Screaming Frog："To discover orphan pages additional URL sources are required, these come from XML Sitemaps and the integration of the Google Analytics and Search Console APIs."
- A-12 百度："普通收录工具可以向百度搜索主动推送资源，缩短爬虫发现网站链接的时间。……API提交 共享配额10w/天"
- A-6 知识星球公开足迹："提交发布文章的小部分 5% 提交入口只作为引蜘蛛 …… 思路 发2000篇 就提交100篇 剩下1900篇让蜘蛛自己去抓取"

**判断**：`go_seo` 有 `internal/sitemap/Discover`（robots 发现、索引递归、错误收集、limit/truncated），`site-crawl` 先做 sitemap health pass，UI 有 sitemap 面板（`internal/ui/live_sitemap.go`）。**映射：已有（发现侧） / 缺失（GSC 提交历史与解析错误侧、百度推送配额侧）**。

---

#### N17. 人工处罚 / 安全问题告警——事件触发，但必须能随时查

**等级：中频有用（低频高严重度）｜频率：事件触发**

证据：

- [G-26](https://support.google.com/webmasters/answer/9044175?hl=en)："See if your site has any manual actions issued against it and view the site's manual action history. If a site has a manual action, some or all of that site will not be shown in Google search results."
- [G-27](https://support.google.com/webmasters/answer/9044101?hl=en)："If a Google evaluation determines that your site was hacked, or that it exhibits behavior that could potentially harm a visitor or their computer, the Security issues report will show Google's findings."
- [G-zh](https://developers.google.com/search/docs/monitor-debug/search-console-start?hl=zh-cn) 面向 SEO 的实用报告第一项就是人工处置措施报告。
- [R-19](https://www.reddit.com/r/SEO/comments/1qtm52u/big_traffic_drop_after_dec_11_2025_google_core/) 引文："GSC: No manual actions, no security issues." — 说明排查流量下跌时这两项是标准第一步。
- S12："Always start by checking Google Search Console for manual actions."

**判断**：`go_seo` 的 28 报告与主报告 `issues` 中**没有独立的 manual action / security issues 报告**；`traffic-anomaly` 的排查流程也未强制包含这两项。**映射：缺失**。这是「低频但高严重度、且被官方和厂商一致列为第一步」的典型——实现成本很低（只读 GSC 两个端点）。

---

#### N18. URL Inspection 单页检查器——按需，高频于发布日

**等级：中频有用｜频率：按需（发布/迁移日密集）**

证据：

- [G-17](https://support.google.com/webmasters/answer/9012289?hl=en)："The URL Inspection tool provides information about Google's indexed version of a specific page, and also allows you to test whether a URL might be indexable." / "You can request that an inspected URL be indexed by Google. Indexing can take up to a week or two" / "Submitting a request does not guarantee that the page will appear in the Google Index. There is a daily limit to how many index requests you can submit."
- [G-zh](https://developers.google.com/search/docs/monitor-debug/search-console-start?hl=zh-cn) Web 开发者实用报告包含「调试网页级搜索索引编制问题」。
- A-19 知乎《谷歌收录教程》(2025-10-26，search-snippet-only)："GSC 顶部输入页面URL → 点击「测试实际网址」→ 再点击「请求编入索引」。 每日提交额度约10条，适用于新内容或重点页面。"
- `docs/competitive/synthesis.md` §4 P1 第 7 项建议做「检查器工具页：URL Inspection 结果本地/浏览器缓存 + 当日配额提示 + CSV 导出」。

**判断**：`go_seo` 有 `audit-page`（`url-inspect` 别名）和 `GSC.fetchInspection` 只读实现（`internal/providers/google/gsc.go:440`），产品规范 §8 明确「URL Inspection 是只读状态；IndexNow 不代表提交到 Google」。**映射：已有（只读） / 缺失（配额提示与检查器式交互）**。

---

#### N19. 品牌词 vs 非品牌词拆分——月度战略分析

**等级：中频有用｜频率：月**

证据：

- [G-09](https://support.google.com/webmasters/answer/17010961?hl=en)："The branded and non-branded queries filter in the Performance report helps you analyze your site's traffic by separating it into two distinct groups. This feature helps you measure brand awareness and identify opportunities for growth." / "This filter provides data starting from when it was first introduced on March 11, 2025."
- [G-07](https://support.google.com/webmasters/answer/17011259?hl=en)："Data history: The filter provides a 16-month history of data, starting from when it was first introduced in March 2025." 且 "Filter availability: This filter isn't available for sites with a low number of impressions." / "Some queries might be incorrectly identified as branded or non-branded."
- [G-14](https://support.google.com/webmasters/answer/16308503?hl=en) Insights 卡片明确包含 "Branded and non-branded traffic"，并写 "Query classification is powered by AI and may mislabel branded and non-branded queries."
- [G-32](https://developers.google.com/search/blog/2026/11/search-analytics-api-update?hl=en)："Branded queries: Group or filter your data by brandedClassification to compare branded and non-branded performance."

**判断**：`go_seo` 有 `query-clusters`（共享词分组，非语义/意图分类，报告 `avoidWhen` 明确写「不要期待超出共享词的语义或意图分类」），**没有 brandedClassification 维度**。**映射：缺失**。2026-11 API 已开放该字段，是低风险补充点。

---

#### N20. 数据口径与限制本身——每次看数都要

**等级：高频刚需（横向能力）｜频率：日（随每次查看）**

证据（四条硬限制，全部为官方逐字）：

- [G-10](https://support.google.com/webmasters/answer/17010575?hl=en)："Table row limits: The table can display a maximum of 1,000 rows, so some rare or long-tail rows might be omitted from the table, but included in the chart total." / "Time lag: There can be a lag between when the numbers are calculated and when they are visible. Collected data is usually available in 2–3 days." / "Time zones: In all views (except the 24-hour view), the Performance report tracks and labels daily data in Pacific Time (PT)."
- [G-07](https://support.google.com/webmasters/answer/17011259?hl=en)："Anonymized queries: Some queries are omitted from the report to protect user privacy. These are called anonymized queries. They're included in chart totals, unless a query filter is applied." / "Data truncation: Due to internal limitations, Search Console stores and shows only the most important data rows."
- [G-08](https://support.google.com/webmasters/answer/17011364?hl=en)："Data in this report is aggregated in one of two ways: by property or by page." / "Because of these different counting methods, the click-through rate (CTR) and average position are generally higher when aggregating by property..." / "The newest data in the Performance report is sometimes preliminary, meaning it's still being collected and may change in the next few hours."
- [G-31](https://developers.google.com/webmaster-tools/v1/how-tos/all-your-data?hl=en)："Data is typically available after 2-3 days..." / "the Search Analytics method exposes a maximum of 50K rows of data per day per search type (web, image, and so on--sorted by clicks)." / "Page through results by re-running the same query, increasing the startRow value by 25,000..." / "When you group by page and/or query, our system may drop some data..."
- [R-09](https://www.reddit.com/r/SEO/comments/1xfhjua/is_it_normal_for_the_google_search_console_to_be/)「Is it normal for the Google Search Console to be a week behind?」— 约 2026-10，评论 30+ / 33 个回答。引文："It happens from time to time. It's usually just the reporting that's behind, not the indexing."
- [R-10](https://www.reddit.com/r/SEO/comments/1oeab12/no_updated_data_on_gsc_for_6_days/)「No updated data on GSC for 6 days」— 约 2025，评论 30+。引文："Mine updates weekly for the index, but traffic results are daily."
- `docs/competitive/synthesis.md` §2.5：「数据诚实性是低成本高回报的差异化……fuckseo.io 用整整一个帮助页解释 CTR 口径、排名加权、匿名查询、行数上限、缓存时效、Discover 差异。」

**判断**：`go_seo` 已有 `dataStatus`、`partialReasons`、`doNotClaim`、`methodology`、`provenance` 等契约字段（`internal/reports/catalog_data.json` 每项都有 `readOrder`/`doNotClaim`/`verify`），`docs/01-product-spec.md` §8 要求区分 evidence/findings/caveats/provenance。**映射：已有（框架）/ 部分有（具体四条限制未在 UI 层统一呈现）**。这是「已有架构、补展示」的典型。

---

#### N21. 日志文件分析 / 抓取预算——双周/月，小站更值

**等级：小众（但高价值）｜频率：双周 / 月**

证据：

- [R-44](https://www.reddit.com/r/TechSEO/comments/1wtkrk8/when_is_log_file_analysis_actually_worth_it_for/) — 约 2026-09，评论 20+ / 26 个回答。引文："I used to dig through logs every couple weeks for a client site that gets maybe 45k visits. Found some weird crawl patterns that GSC never flagged." / "The smaller the site, the better log analysis can be as you get limited data elsewhere."
- [R-43](https://www.reddit.com/r/TechSEO/comments/1raseru/need_a_recommendation_for_real_time_log_file/) — 约 2026-02，评论 20+ / 21 个回答。引文："Looking for recommendations on real-time log file analysis tools. What tools have you used that you're happy with — especially ones ..." / "Grafana or DataDog"
- [R-46](https://www.reddit.com/r/TechSEO/comments/1r849eo/how_to_use_server_logs_to_see_if_ai_systems_are/) — 约 2026-02，评论 10+。引文："If you don't have a tracking tool, look at your server logs. Filter out generic crawler bots, look for evaluation behavior."
- [R-47](https://www.reddit.com/r/TechSEO/comments/1t0hf8s/crawl_log_analysis_revealed_google_was_wasting/) — 标题即帖文："Crawl log analysis revealed Google was wasting budget on low-value pages while ignoring revenue pages entirely."
- F8 Screaming Frog："The Screaming Frog SEO Log File Analyser allows you to upload your log files, verify search engine and AI bots, identify crawled URLs and analyse bot behaviour for invaluable SEO insight."
- F9（2026-04-29）："AI bots now support bot verification, so you can confirm it is a genuine AI bot crawling your website, and not being spoofed."
- M8 Moz（2026-10-29）："Start with Screaming Frog's Log File Analyser: A separate tool from its SEO Spider that lets you import logs and detects AI bot user agents."
- A-8 爱站："最完美的日志分析系统 完美支持IIS、Apache、Nginx，批量分析用户与蜘蛛状态码,蜘蛛抓取页面/目录"

**判断**：`go_seo` 有 `internal/crawl/crawlers.go`（30 UA 矩阵，含 GPTBot / Google-Extended / ClaudeBot / PerplexityBot，且明确「AI 爬虫策略仅作展示与 finding，不进 GEO 伪精确评分」），但**没有日志解析模块、没有 crawl budget 分析、没有 AI bot 验证**。**映射：部分有（UA 知识）/ 缺失（日志数据通道）**。这是中文和英文社区同时出现的少见交集需求。

---

#### N22. 本地 SEO 排名网格——周，特定行业

**等级：小众（本地商业刚需）｜频率：周**

证据：

- [R-63](https://www.reddit.com/r/SEO/comments/1v4kx9e/accurate_local_ranking_trackers/) — 约 2026-07，评论 8。引文："I'm using Scale SERP and SerpApi to report weekly on rankings in 200+ cities. We track variations of our target keywords with and without the city in the ..."
- [R-64](https://www.reddit.com/r/SEO/comments/1xn7fsv/brightlocal_is_terrible_any_alternatives_for/) — 约 2026-11，评论 50+ / 54 个回答，标题即帖文（对 BrightLocal 价格不满）。
- [R-65](https://www.reddit.com/r/SEO/comments/1t8s9wq/rank_tracking_for_localised_results/) — 约 2026-05，评论 20+，标题即帖文。
- [R-28](https://www.reddit.com/r/SEO/comments/1rlnqpn/seo_tools_give_different_rankings_than_actual/) 标题即帖文，指向本地 SERP 与工具数据不一致。
- 竞品参考：`docs/competitive/open-gsc.md` 记载 OpenGSC 的 Rank Tracker 有「城市坐标与 local pack 独立字段」。

**判断**：`go_seo` 的 `rank.Keyword` 有 country/device 字段，但无城市坐标/local pack 维度。**映射：部分有 / 缺失（本地网格）**。属于「只在本地商业场景看」的典型，不应挤占主界面。

---

### 2.3 小众/场景化：只在特定事件看的数据

---

#### N23. 重定向链追踪 / 迁移后恢复——迁移期密集

**等级：小众｜频率：迁移期 daily，平时不用**

证据：

- F2："Redirects – Permanent, temporary, JavaScript redirects, meta & HTTP refreshes, redirect chains and loops."
- M3："Let Moz Pro monitor a wide range of site issues like broken redirects, missing title tags, and many more."
- S10："Use Semrush's Site Audit tool to find redirect-related issues on your site."
- A11 提到 "general maintenance / website health issues you may want to look at like broken links and redirect chains."
- [R-49](https://www.reddit.com/r/SEO/comments/1mdv442/how_do_you_track_the_efficacy_of_backlinks/) 相关迁移语境有限；主要证据来自厂商。
- [G-zh](https://developers.google.com/search/docs/monitor-debug/search-console-start?hl=zh-cn) 面向 SEO 的实用报告含「地址更改工具」："当您将网站从一个网域/子网域迁移到另一个网域/子网域时，地址更改工具会将您的更改告知 Google..."

**判断**：`go_seo` 有 `redirect-trace`、`link-recovery`。**映射：已有**。

---

#### N24. 重复内容/规范化冲突——审计期

**等级：小众｜频率：季 / 迁移期**

证据：

- F3："Canonicals – Analyse canonical link elements & canonical HTTP headers."
- [G-16](https://support.google.com/webmasters/answer/7440203?hl=en)："Your goal is to get the canonical version of every important page indexed. Duplicate or alternate pages shouldn't be indexed."
- [G-08](https://support.google.com/webmasters/answer/17011364?hl=en)："When a user clicks a duplicate URL in Search results, the click counts toward the canonical URL, not the URL the user visits."（同 G-07）
- S10："canonicals/indexing checks"；`docs/competitive/synthesis.md` P1 第 6 项把 canonical 目标验证列为高价值移植项。

**判断**：`go_seo` 有 `crawl` 规则含 canonical 检查、`redirect-trace` 检查 canonical 信号、`index-coverage` 对比。阶段 5 技术审计含「canonical 目标验证」。**映射：已有**。

---

#### N25. 孤儿页 / 弱内链——审计与内容规划期

**等级：小众｜频率：季 / 改版期**

证据：

- F7："An orphan page is a page that cannot be found by crawling the internal links of a website from the start page... To discover orphan pages additional URL sources are required, these come from XML Sitemaps and the integration of the Google Analytics and Search Console APIs."
- S10："You can check if your site has any orphan pages using Semrush's Site Audit tool. Go to the 'Issues' tab and search for 'orphan'."
- F10："Orphaned pages (configure GA4 / GSC API integrations in Screaming Frog)"
- `go_seo` `internal-links` 报告描述："Crawl a site and find the internal links it is missing, across the whole site or to one target URL..." 明确包含 "orphan and weakly linked pages"。

**判断**：**映射：已有**（含真实句子与锚文本建议，比多数厂商更细）。

---

#### N26. 算法更新时间线 / 复测预约——事件驱动

**等级：小众（但高价值）｜频率：事件驱动，季度复测**

证据：

- [R-19](https://www.reddit.com/r/SEO/comments/1qtm52u/big_traffic_drop_after_dec_11_2025_google_core/)、[R-20](https://www.reddit.com/r/SEO/comments/1wgedxu/traffic_dropped_by_90_after_dec_2025_update_all/)、[R-21](https://www.reddit.com/r/SEO/comments/1u9adk1/google_updates_completely_crushed_my_independent/) 三帖合计评论 150+，说明更新期集中爆发。
- [G-09](https://support.google.com/webmasters/answer/17010961?hl=en)："Learn more about Search Console annotations and how they can help you track and understand changes in your data by providing context on your charts."
- A-18 百度惊雷算法：「如网站在此期间有流量大幅异常，可在反馈中心—流量异常投诉。」
- `docs/competitive/synthesis.md` §4 P1 第 5 项：finding 带 `measurement_scheduled_at`，到期自动生成对比。

**判断**：`go_seo` 有 `updates`、`update-correlation`、`update-postmortem`，且产品规范 §8 规定官方事件源优先。**映射：已有（时间线）/ 部分有（复测预约与 annotations 未产品化）**。

---

#### N27. 百度特色：收录量 / 索引量 / 抓取诊断 / 死链提交——中国场景日频

**等级：高频刚需（中文市场）｜频率：日/周**

证据：

- A-1 月光博客："很多人把site网站结果数据当作百度对网站真实的收录数，其实site显示的结果只是网站真实收录数量的一部分，网站真正收录数应以百度站长平台的索引数为准。"
- A-2："在站长群里，大家每天聊的无外乎就是网站的收录量，获得关键词排名地位等等……有的网站约收录30%，有的网站则约收录70%，有的网站收录率可以达到100%."
- A-3 百度搜索资源平台：「索引量是流量的基础，索引量数据的每一个变动都拨动着站长敏感的神经。」
- A-12：「死链提交工具是网站向百度提交死链的数据推送工具，被推送死链将被百度搜索屏蔽。网站存在大量死链，将影响网站的站点评级」「死链抓取后生效时间为1周」「索引量上下浮动10%，甚至更多都可能属于正常。」
- A-13：「抓取频次：搜索引擎在单位时间内（天级）对网站服务器抓取的总次数。……抓取诊断工具，可以让站长从百度蜘蛛的视角查看抓取内容」「每周可使用70次抓取诊断工具；抓取结果只展现百度蜘蛛可见的前200KB内容。」
- A-6 知识星球公开足迹：「我上周新测的域名，3天入库27000数据，456没有入库新数据，第6天放出来720个移动端收录，出了2词库。」
- A-8 爱站："掌握网站收录情况 计算网站页面收录率、整站页面状态码查询、检测死链并提供死链入口、支持nofollow过滤..."
- A-9 站长之家："监控网站变动的关键词超过100个，同时比例超过30%，也可可以在涨跌页面查看。"
- B-21 StatCounter 2026-10 中国份额：百度 49% / bing 21.69% / YANDEX 11.77% / Haosou 8.67% / Google 6.83% / Sogou 1.72%。
- A-16 知乎：「百度的收录是真的慢，特别对于一个新站点来说。……谷歌的页面收录比谷歌会更快一些，一个新站点一个星期之内就能够收录。」
- A-17 人人都是产品经理：「在谷歌，用户找到他们想要的信息通常只需要百度用户一半的时间(谷哥是30秒，而度娘是55秒)...」「为何百度和谷歌搜索结果上的内容80%以上都不相同?」

**判断**：`docs/02-capability-matrix.md` 的 provider 清单为 GSC、GA4、Bing、Clicky、Simple Analytics、DataForSEO、Ahrefs、IndexMySite；`docs/integration/00-go-seo-baseline.md` §4.2 明确「Yandex、Semrush、Moz 等 provider 在代码中完全不存在」，百度同样不存在。**映射：缺失（结构性）**。这不是加一个报告能解决的，需要新 provider + 新指标口径（收录量≠索引量≠site 结果）。

---

#### N28. AI 引文追踪 / AI Share of Voice——2026 新刚需，周级

**等级：高频刚需（2026 新）｜频率：周（Ahrefs 官方建议）**

证据：

- A12："Run your most important prompts daily for at least a week. You can track them weekly instead, but it will take longer to collect enough data to see what's normal." / "Keep important or frequently changing prompts on daily tracking. Move more stable prompts to weekly tracking."
- A14 Ahrefs Brand Radar："check the Cited pages report to see which URLs get cited in LLMs when surfacing your brand. This matters because most brand mentions come from other websites, not yours, making third-party coverage critical to your AI visibility." / "track the range of your brand's AI SOV across a specific niche on a daily basis."
- A14 产品页（B-14）："Brand Radar measures AI visibility by running 595 million+ search-backed prompts through AI platforms (AI Overviews, AI Mode, ChatGPT, Gemini, Perplexity)" / "AI Share of Voice – the percentage of AI responses within your topic set that mention or cite your brand versus competitors"
- B-15 Semrush AVI（2025-09-08）："using a carefully weighted set of ~2,500 real-world prompts designed for meaningful cross-vertical comparisons" / "In most industries, fewer than 1 in 5 brands manage to be both frequently mentioned and consistently cited as a source."
- B-16 Semrush 2026 AVI："scaled from an initial 2,500 prompts to 126 million U.S. AI search prompts" / "ChatGPT cites an average of 15 sources per response"
- B-13 Ahrefs（2026-11-03）："In total, we studied 10,000 brands and 260M (non-branded) AI prompts." / "Reddit is the strongest signal with a ~0.75 correlation on the Spearman scale." / "Brands with 10x more webpage mentions get 3.7x more AI mentions."
- B-9："61.7% of the 3,981 recorded domain appearances were citations without a brand mention. I call them ghost citations."
- B-17 Similarweb（2026-07-29）："ChatGPT's share of worldwide generative AI web traffic sliding from roughly 76% a year ago to around 53% today" / "Citation presence in US ChatGPT prompts rose from about 1.6% in June 2025 to roughly 6.8% by May 2026"
- M7 Moz prompt tracking："avoid prompts tied to fast-changing, real-time topics if your tool only updates weekly."

**判断**：`go_seo` 有 `research.ai_answers`/`research.mentions`、`citation_sampling.go`、`skills/native/geo.go`（周汇总、竞品占位、跨周趋势），且明确拒绝伪精确数字。**映射：部分有（框架诚实且正确）/ 缺失（多平台覆盖、站外提及、AI SOV 指标定义）**。`docs/integration/ACCEPTANCE.md` 明确「GEO 伪精确数字（134–167 词、44.2% 引用、2× 引用率、154 万曝光）不进评分」，这条纪律必须保留——B-13 的 ~0.75 相关系数也是相关性，不能当因果。

---

#### N29. AI 流量转化质量归因——月度战略

**等级：小众｜频率：月/季**

证据：

- B-18 Adobe（2025-03-17）："In February 2025, traffic from generative AI sources increased by 1,200 percent compared to July 2024." / "traffic from generative AI sources is 9 percent less likely to convert compared to other sources"
- B-19（2026-08-19，媒体转述 Adobe）："Adobe found that shoppers using AI referrals generate 53% more revenue per visit than other shoppers." / "AI-based retail site visits convert at a rate 60% higher than non-AI traffic."
- B-8 Sparktoro（2026-06-08）："In the first four months of 2026, a whopping 68.01% of Google searches ended without a click."
- B-7 Semrush（2025-12-15）反例："we found the zero-click rate decreased from 33.75% to 31.53%. That suggests AI Overviews don't automatically increase zero-click behavior."
- B-6 因果实验（2026-06-30 转述）："removing it increased outbound organic clicks from 0.37 to 0.62 per search" / "Zero-click searches rose 34.5% among 1,065 test users tracked by a Chrome extension, with no gain in satisfaction"

**判断**：`go_seo` 有 `ai-referrals`（GA4 引荐会话与落地页），但报告 `avoidWhen` 已明确「Referral sessions did not necessarily cause conversions and are not all AI traffic」。**映射：部分有（会话数）/ 缺失（转化与收入维度）**。注意 B-18 与 B-19 结论方向相反，产品应并列展示时间阶段，不做单向叙事。

---

#### N30. 多账号/多站点总览——代理与多站站长日频

**等级：高频刚需（多站用户）｜频率：日**

证据：

- A-9："市面上很多第三方SEO工具功能并不齐全，比如有的站长同时运营多个网站，想要同时了解这些站点SEO数据，只能逐个搜索查询，而这样做的效率是非常低下的。"
- [R-31](https://www.reddit.com/r/SEO/comments/1sephya/how_are_you_guys_handling_seo_content_work/) — 引文："Wanted to understand how you're managing everything when you have multiple clients..."
- G4 Looker Studio："Data controls give report viewers a way to select the account that provides the data that they want to see in a report. Data controls can eliminate the need to create separate reports and data sources for your various accounts."
- `docs/competitive/synthesis.md` §2.6：「fuckseo.io 有 portfolio 5 工具（汇总/追踪/笔记/衰减/新鲜站点）」；§4 P0 建议补 portfolio 类组合工具。
- `docs/reference/live-evidence.json` 记录 cli.sites 实测返回 14 个 GSC 属性、GA4 17 个属性。

**判断**：`go_seo` 有 `seo_sites` MCP 工具（但为固定 `dependency_missing` 桩）、`sites` CLI（已接 GSC ListSites，live 验证 14 属性）、UI「站点组合」面板。**映射：部分有（CLI/UI 有，MCP 桩未接，缺跨站汇总指标）**。

---

## 3. 需求 → go_seo 现状映射总表

### 3.1 按需求编号汇总

| 编号 | 需求 | 等级 | 频率 | go_seo 现状 | 对应实现/报告 |
|---|---|---|---|---|---|
| N01 | 点击/展现每日快照 | 高频刚需 | 日 | 已有 | dashboard Overview、UI overview、alerts |
| N02 | 流量下跌异动归因 | 高频刚需 | 周+事件 | 已有 | traffic-anomaly、segment-impact、update-correlation、update-postmortem、Contribution |
| N03 | 关键词/排名追踪 | 高频刚需 | 周（日更产品） | 已有 | internal/rank、rankings UI、research.ranked_keywords |
| N04 | 索引覆盖/收录状态 | 高频刚需 | 周+发布后 | 已有（Google）/ 缺失（百度） | index-coverage、audit-page、sitemap Discover |
| N05 | 高展现低 CTR / quick wins | 高频刚需 | 周 | 已有 | quick-wins、ctr-underperformers、striking-distance、second-page |
| N06 | 技术审计优先级队列 | 高频刚需 | 周/月 | 已有 | site-crawl、top-fixes、crawler-rules、Finding 契约、22 权重、drift |
| N07 | 外链监控/掉链告警 | 高频刚需（代理） | 周/月 | 部分有 | research.backlinks/link_gap（付费桩），无 GSC Links 报告 |
| N08 | 富媒体结果状态 | 中频有用 | 月 | 缺失 | 仅有 JSON-LD crawl 检查 |
| N09 | CWV / 页面速度 | 中频有用 | 月 | 已有 | performance-audit（Lighthouse lab + CrUX field 分列） |
| N10 | 关键词蚕食 | 中频有用 | 月 | 已有 | cannibalisation report + section |
| N11 | 报告自动化/多客户月报 | 高频刚需（代理） | 周+月 | 部分有 | export、automation 预设、scheduler、notify；缺模板/账户切换 |
| N12 | AI Overviews 影响量化 | 高频刚需（2026） | 日/周 | 部分有（口径冲突） | ai-referrals、ai_answers、citation_sampling、geo skill；缺官方 AI report |
| N13 | 内容衰减/更新优先级 | 中频有用 | 月 | 已有 | decaying-pages、refresh-priorities、query-clusters |
| N14 | 竞品/内容差距/SOV | 中频有用 | 月 | 部分有 | research.competitors/link_gap/serp_overlap；seo_research 为桩 |
| N15 | 站点入驻/首次审计 | 中频有用 | 季/新站 | 已有 | setup-check、teardown、site-onboarding-skill |
| N16 | Sitemap 健康 | 中频有用 | 周/月 | 部分有 | sitemap Discover、site-crawl；缺 GSC 提交历史 |
| N17 | 人工处罚/安全问题 | 中频（高严重度） | 事件 | 缺失 | 无独立报告 |
| N18 | URL Inspection 检查器 | 中频有用 | 按需 | 部分有 | audit-page（只读）；缺配额提示/检查器交互 |
| N19 | 品牌词/非品牌词 | 中频有用 | 月 | 缺失 | 有 query-clusters 但非 brandedClassification |
| N20 | 数据口径与限制展示 | 高频（横向） | 日 | 框架有/展示部分有 | dataStatus/doNotClaim/methodology 契约 |
| N21 | 日志文件分析 | 小众高价值 | 双周/月 | 部分有/缺失 | 30 UA 矩阵有，日志通道无 |
| N22 | 本地排名网格 | 小众 | 周 | 部分有/缺失 | rank 有 country/device，无城市/local pack |
| N23 | 重定向链追踪 | 小众 | 迁移期 | 已有 | redirect-trace、link-recovery |
| N24 | 规范化/重复内容 | 小众 | 季/迁移 | 已有 | crawl canonical 规则、技术审计 |
| N25 | 孤儿页/弱内链 | 小众 | 季/改版 | 已有 | internal-links report（含真实句子与锚） |
| N26 | 算法时间线/复测 | 小众高价值 | 事件驱动 | 部分有 | updates/update-correlation/update-postmortem；缺 annotations/复测预约 |
| N27 | 百度收录/索引/抓取/死链 | 高频（中文） | 日/周 | 缺失 | 无百度 provider |
| N28 | AI 引文追踪 / AI SOV | 高频刚需（2026） | 周 | 部分有 | ai_answers/mentions、citation_sampling、geo skill |
| N29 | AI 流量转化质量 | 小众 | 月/季 | 部分有 | ai-referrals（会话数，无转化/收入） |
| N30 | 多账号/多站点总览 | 高频（多站用户） | 日 | 部分有 | sites CLI、站点组合 UI；seo_sites 为桩 |

**统计**：30 条需求中，已有 13 条、部分有 11 条、缺失 6 条。按等级：高频刚需 12 条（其中 N07/N11/N12/N20/N30 存在缺口或口径问题）、中频有用 7 条、小众/场景化 11 条。

### 3.2 go_seo 现有 28 报告的需求覆盖检查

| 报告 ID | 被哪些需求用到 | 覆盖评价 |
|---|---|---|
| ai-referrals | N12、N29 | 有，但只覆盖 GA4 引荐会话 |
| audit-page | N04、N18 | 有 |
| audit-urls | N06 | 有 |
| cannibalisation | N10 | 有 |
| content-optimization | N05、N13 | 有 |
| crawler-rules | N06 | 有 |
| ctr-underperformers | N05 | 有，直接命中官方 low-CTR 操作 |
| decaying-pages | N13 | 有 |
| explain-crawl-issue | N06 | 有，降低规则理解成本 |
| index-coverage | N04 | 有，但口径是 Google Page Indexing，非百度索引量 |
| internal-links | N25 | 有，且强于多数厂商 |
| link-recovery | N23、N07 | 部分：覆盖自身 URL 恢复，不覆盖外部 backlink 丢失 |
| page-opportunities | N05、N13 | 有 |
| performance-audit | N09 | 有 |
| query-clusters | N10、N13、N19 | 部分：无意图/品牌分类 |
| quick-wins | N01、N05 | 有，是自动化预设之一 |
| redirect-trace | N23 | 有 |
| refresh-priorities | N05、N13 | 有 |
| search-performance-overview | N01、N02 | 有（seo_next 主入口） |
| second-page | N05 | 有 |
| segment-impact | N02 | 有 |
| setup-check | N15 | 有 |
| site-crawl | N06、N16 | 有 |
| striking-distance | N05 | 有 |
| top-fixes | N06 | 有 |
| traffic-anomaly | N02 | 有 |
| update-correlation | N02、N26 | 有 |
| update-postmortem | N02、N13、N26 | 有 |

**未被任何需求命中的报告：0**。28 报告整体与用户需求的对齐度很高，问题不在「报告太多没用」，而在**数据源覆盖（百度、GSC Links、GSC AI report、GSC Manual/Security）和交付形态（多客户月报、MCP 桩）**。

### 3.3 15 个 MCP 工具的现状核对

`docs/integration/00-go-seo-baseline.md` §3.1 实测：15 个工具全部注册，但只有 6 个接到真实报告服务，9 个是固定 `dependency_missing` 桩。映射到本调研需求：

| 工具 | 需求 | 现状 | 备注 |
|---|---|---|---|
| seo_sites | N30 | 桩 | GSC ListSites 在 CLI 已 live 验证 14 属性，可复用 |
| seo_next | N01、N02 | 真实 | → search-performance-overview |
| seo_report | 全部 | 真实 | 唯一端到端验证过的工具 |
| seo_page | N05、N13 | 桩 | → page-opportunities 可直接接 |
| seo_compare | N02 | 真实 | → segment-impact |
| seo_index | N04 | 真实 | → index-coverage |
| seo_submit | N27（百度推送类比） | 桩 | 需凭据与两阶段确认 |
| seo_research | N07、N14、N28 | 桩 | 覆盖 3 条需求，优先级最高 |
| seo_data | N01、N20 | 桩 | → GSC 原始行读取已实现，可接 |
| seo_lint | N06 | 桩 | 本地文案 lint |
| seo_crawl | N06 | 真实 | → site-crawl |
| seo_internal_links | N25 | 真实 | → internal-links |
| seo_list_providers | N30 | 桩 | 配置面 |
| seo_describe_provider | N30 | 桩 | 配置面 |
| seo_run_provider | N14、N27 | 桩 | 付费/外部调用 |

**结论**：`docs/competitive/synthesis.md` 建议「MCP 补到 25–30 工具」的方向，从用户需求侧看**优先级低于「把现有 9 个桩接到已有实现」**。Reddit 与厂商证据都指向「数据真实可查」而非「工具数量」。open-seo 87 工具的文档自己也承认工具爆炸带来 schema token 压力。

### 3.4 已落地能力中可直接复用的资产

来自 `docs/integration/ACCEPTANCE.md`、近期提交与源码核对：

- **统一 Finding 契约 + 22 项权重计分 + 计分/展示分离**（`internal/contracts/finding.go`、`internal/reports/scoring.go`）：可承接 N06、N17、N24 的严重度排序，且「GEO 伪精确数字不进权重」已有测试防护。
- **RFC 9309 最特定 UA 组 + 30 UA 矩阵**（`internal/crawl/crawlers.go`、`robots.go`）：可承接 N12/N28 的 AI 爬虫放行检查，但**只能展示，不进评分**。
- **六类 drift 快照 + 首轮基线静默**（`internal/reports/drift.go`）：可承接 N06 的 crawl diff、N02 的异动基线。
- **Wilson 95% 区间引用采样，`Estimated` 恒为 false**（`internal/reports/citation_sampling.go`）：N28 的正确实现范式，不要改成点估计。
- **波动贡献拆解**（`internal/reports/contribution_report.go`、`internal/ui/contribution.go`，提交 37f951d / 67a822f）：N02 的强能力，已支持维度与指标切换。
- **自动化预设 + SQLite 调度 + 通知（webhook/Telegram/email）**：N11 的骨架已在，缺的是模板与账户切换。
- **生产 provider**：GSC（Search Analytics + URL Inspection + ListSites）、GA4（runReport + Admin）、Bing、Clicky、Simple Analytics、DataForSEO（13 动作）、Ahrefs（10/13 动作）、IndexMySite。live 验证见 `docs/reference/live-evidence.json`（7 项 complete，未含 MCP）。

---

## 4. 「每天/每周真看的」vs「只在特定场景看的」

### 4.1 分层结论

| 层级 | 需求编号 | 典型触发 | 界面含义 | 证据强度 |
|---|---|---|---|---|
| **每日打开（Dashboard）** | N01、N02、N20、N30 | 习惯性，无固定问题 | 首屏 KPI + 数据新鲜度 + 异常卡片 + 站点切换 | 高：R-02/R-04/R-05 自述 daily；G-I3 官方 trend 卡 |
| **每周执行（Worklist）** | N03、N04、N05、N06、N07、N11、N12、N28 | 固定节奏或客户周期 | 待办队列：rank drop、low CTR、index issue、lost link、prompt 追踪 | 高：S8 明说 weekly；M3 自动 weekly crawl；A12 明说 prompt daily/weekly；A7 周报 |
| **每月盘点（Review）** | N08、N09、N10、N13、N14、N16、N19、N29 | 月度报告/内容规划 | 报告目录按需展开，不占首屏 | 中高：A2 weekly or monthly；A6 客户月报；G-22 增强报告 |
| **事件/场景触发（Diagnostic）** | N17、N18、N21、N22、N23、N24、N25、N26、N27 | 迁移、更新、发布、处罚怀疑、本地客户 | 工具页/向导，非时间线常驻 | 中高：G-26/G-27 高严重度；R-44 日志双周；Gartner/B-xx AI 趋势 |

### 4.2 使用频率的证据边界

必须诚实说明三点：

1. **没有找到「X% 的 SEO 每天看 Y 报告」的可信量化调查**。本次 Reddit 评论数徽标只能反映相对热度，upvote 多数不可见；厂商文档描述的是「建议频率」和「产品默认频率」，不等于用户实际频率。文中「日/周/月」是交叉判断，不是统计结果。
2. **Google 官方与从业者自述冲突**：官方建议「大致每个月」检查一次（G-zh），而社区自述 daily/multiple times（R-04）。这不矛盾——官方定位是「工具不会天天变」，从业者定位是「流量天天变」。产品应同时支持「低频健康巡检」与「高频异动监控」两种心智。
3. **频率分层不等于重要性分层**：N17（人工处罚）频率极低，但一旦发生影响全站；N21（日志）双周一次，却能发现「GSC never flagged」的抓取模式（R-44）。**界面优先级按频率，严重度按风险，两者不要混在一个分数里**——这与 go_seo 已落地的「计分/展示分离」一致。

### 4.3 对信息架构的具体含义（基于证据，非新功能承诺）

- **首屏只放四类信息**：流量与健康趋势（N01）、异常信号（N02）、数据截止日与限制（N20）、多站点切换（N30）。证据：G-I2/G-I3 官方 Insights 卡片结构；R-04/R-05 自述。
- **第二层是「本周待办」**：把 quick-wins、low-CTR、index issues、rank drops、lost links 汇成一队列。证据：A11 Opportunities report "one of the first things you might want to check"；S1 "Fix the highest severity issues first"；M3 自动周抓取告警。
- **第三层才是 28 报告目录**：保留全部能力，但不要求用户逐项浏览。`go_seo` 已有 `reports list/describe/run` 与能力目录 UI，符合这一分层。
- **场景工具单独入口**：URL 检查器、日志分析、本地网格、迁移追踪不应挤进日常分析流。证据：F8 日志分析是独立产品；R-63 本地网格是独立工具选型问题。

---

## 5. 缺口优先级建议（严格按证据，不扩大范围）

### P0：口径冲突与结构性缺失

1. **N12 官方 AI 报告口径**：`ai-queries` 的 caveat 文案需更新为「本报告仍为查询文本启发式；Google 自 2026-08-31 提供独立 Generative AI performance report，本产品尚未接入」。证据 G-12/G-13。低改动、高可信度。
2. **N17 人工处罚/安全问题**：GSC 两个只读端点，官方与 Semrush 都列为排查第一步。工作量大体等于一个报告 + 首屏告警卡。
3. **N20 四条硬限制的产品化**：1,000 行、2–3 天、匿名查询、property vs page 聚合。利用已有 `dataStatus`/`doNotClaim` 契约，主要是 UI 呈现。
4. **N27 百度 provider**：市场结构决定（49% vs 6.83%）。但这是新数据源，需单独规格，不应塞进本轮报告层。

### P1：把已有实现接到 MCP 桩

5. **N07/N14/N28 → `seo_research`**：三个高频需求共用一个桩工具；DataForSEO/Ahrefs adapter 已实现 13/10 动作。**这是最高杠杆的一个改动**。
6. **N30 → `seo_sites`**：CLI 已 live 验证可列 14 属性，接上即可。
7. **N01/N20 → `seo_data`**：GSC 原始行读取已实现。
8. **N05/N13 → `seo_page`**：page-opportunities 已实现。

### P2：交付形态（代理场景）

9. **N11 多客户模板与账户切换**：参考 Looker Studio 官方 data controls（G4）与 Ahrefs 周报/月报节奏（A7）。`go_seo` 已有 export + scheduler + notify，缺模板层。
10. **N26 annotations/复测预约**：Google 官方专文支持 annotations；竞品有 `measurement_scheduled_at`。可与已有 drift 快照结合。

### 明确不建议

- 不把 B-13 的 ~0.75 相关、AIO 的 34.5%/58% CTR 降幅、GEO 的 40% visibility 提升做成评分项或宣传数字。这些是研究结论，不是本产品实测；`docs/integration/ACCEPTANCE.md` 已有同类纪律。
- 不追求 MCP 工具数量对齐 open-seo 的 87 个；先接 9 个桩。
- 不把「Mobile Usability 报告」「How-to/FAQ 富媒体」当作现行能力实现（G-21/G-23/G-24 已证实下线或受限）。
- 不做百度 provider 的「写入/推送」而不经两阶段确认；`docs/01-product-spec.md` §8 的远程写入门禁同样适用。

---

## 6. 附录：来源索引与引用纪律

### 6.1 Reddit 条目（70 条，全部 Google 搜索摘要，upvote 多数未显示）

完整证据文件由本次调研中间产物保留于 `/tmp/seo-research-reddit.md`（41,489 字节），含每条的 URL、标题、相对日期、评论徽标、逐字摘要、需求标签。以下为按主题的请求入口（实际检索用）：

- 日/周工作流：`https://www.google.com/search?q=site%3Areddit.com%2Fr%2FSEO+%22Search+Console%22+%22daily%22+OR+%22weekly%22+check`
- AI Overviews 流量下滑：`...site%3Areddit.com%2Fr%2FSEO+AI+Overviews+traffic+decline+2025+GSC`
- 蚕食检测：`...site%3Areddit.com%2Fr%2FSEO+cannibalization+Search+Console+detect`
- 日志分析：`...site%3Areddit.com%2Fr%2FTechSEO+log+file+analysis+tool`
- Looker Studio 客户报告：`...site%3Areddit.com%2Fr%2FSEO+Looker+Studio+GSC+dashboard+client+report`
- 外链监控：`...site%3Areddit.com%2Fr%2FSEO+backlink+monitoring+tool+2025`
- 技术审计：`...site%3Areddit.com%2Fr%2FTechSEO+technical+SEO+audit+tools+crawl+2025`
- CWV：`...site%3Areddit.com%2Fr%2FSEO+Core+Web+Vitals+page+speed+monitor+2025`
- 本地排名：`...site%3Areddit.com%2Fr%2FSEO+local+SEO+rank+tracking+tool+2025`
- CTR：`...site%3Areddit.com%2Fr%2FSEO+CTR+optimization+title+meta+description+impressions`
- AIO/GEO 平台：`...site%3Areddit.com%2Fr%2FSEO+%22AIO%22+%22GEO%22+analytics+platform`

**引用纪律**：Reddit 条目只引用 Google 摘要中实际出现的文字；标题被截断的条目在原文中标注「标题被 Google 截断」；「标题即帖文」的条目不补写正文。

### 6.2 Google 官方文档条目（35 条，页面正文）

| 编号 | 标题 / 主题 | URL |
|---|---|---|
| G-01 | About Search Console | https://support.google.com/webmasters/answer/9128668?hl=en |
| G-02 | Get started with Search Console | https://support.google.com/webmasters/answer/9128669?hl=en |
| G-03 | Reports at a glance | https://support.google.com/webmasters/answer/9133276?hl=en |
| G-04 | Search Console's overview page | https://support.google.com/webmasters/answer/7451491?hl=en |
| G-05 | How are you performing on Google? | https://support.google.com/webmasters/answer/10268906?hl=en |
| G-06 | Performance report: Overview and basic setup | https://support.google.com/webmasters/answer/7576553?hl=en |
| G-07 | Performance report: Dimensions and data groupings | https://support.google.com/webmasters/answer/17011259?hl=en |
| G-08 | Performance report: About the data | https://support.google.com/webmasters/answer/17011364?hl=en |
| G-09 | Performance report: Common tasks and use cases | https://support.google.com/webmasters/answer/17010961?hl=en |
| G-10 | Performance report: Troubleshooting data discrepancies | https://support.google.com/webmasters/answer/17010575?hl=en |
| G-11 | Performance report: Advanced filtering and comparison | https://support.google.com/webmasters/answer/17011165?hl=en |
| G-12 | Generative AI performance report (Search) | https://support.google.com/webmasters/answer/16984139?hl=en |
| G-13 | Blog: Introducing Search Generative AI performance reports | https://developers.google.com/search/blog/2026/06/gen-ai-performance-reports?hl=en |
| G-14 | Insights report | https://support.google.com/webmasters/answer/16308503?hl=en |
| G-15 | Reports at a glance — Insights 行 | 同 G-03 |
| G-16 | Page indexing report | https://support.google.com/webmasters/answer/7440203?hl=en |
| G-17 | URL Inspection tool | https://support.google.com/webmasters/answer/9012289?hl=en |
| G-18 | Sitemaps report | https://support.google.com/webmasters/answer/7451001?hl=en |
| G-19 | Core Web Vitals report | https://support.google.com/webmasters/answer/9205520?hl=en |
| G-20 | HTTPS report | https://support.google.com/webmasters/answer/11396518?hl=en |
| G-21 | Mobile Usability / Mobile Friendly Test 退役声明 | https://developers.google.com/search/blog/2016/05/a-new-mobile-friendly-testing-tool?hl=en |
| G-22 | Rich result report overview | https://support.google.com/webmasters/answer/7552505?hl=en |
| G-23 | Changes to HowTo and FAQ rich results | https://developers.google.com/search/blog/2023/08/howto-faq-changes?hl=en |
| G-24 | Simplifying the search results page（2025） | https://developers.google.com/search/blog/2025/06/simplifying-search-results?hl=en |
| G-25 | Breadcrumbs/Merchant/Job/Video appearance | 同 G-07 |
| G-26 | Manual actions report | https://support.google.com/webmasters/answer/9044175?hl=en |
| G-27 | Security issues report | https://support.google.com/webmasters/answer/9044101?hl=en |
| G-28 | Links report | https://support.google.com/webmasters/answer/9049606?hl=en |
| G-29 | Removals and SafeSearch reports tool | https://support.google.com/webmasters/answer/9689846?hl=en |
| G-30 | Search Analytics API — query | https://developers.google.com/webmaster-tools/v1/searchanalytics?hl=en |
| G-31 | Getting your performance data（API 限制） | https://developers.google.com/webmaster-tools/v1/how-tos/all-your-data?hl=en |
| G-32 | Search Analytics API 新能力（2026-11-16） | https://developers.google.com/search/blog/2026/11/search-analytics-api-update?hl=en |
| G-33 | Bulk data export to BigQuery | https://support.google.com/webmasters/answer/12918484?hl=en |
| G-34 | Start a new bulk data export | https://support.google.com/webmasters/answer/12917675?hl=en |
| G-35 | Looker Studio GSC connector | https://docs.cloud.google.com/data-studio/connect-to-search-console?hl=en |
| G-zh | 如何使用 Search Console（中文官方） | https://developers.google.com/search/docs/monitor-debug/search-console-start?hl=zh-cn |

**重要纠偏**：本次未在官方正文中找到「Performance report 仅保留最近 16 个月」的逐字原句。官方正文中出现的 16 个月表述是品牌查询过滤器（"The filter provides a 16-month history of data, starting from when it was first introduced in March 2025."）。搜索摘要里的 "last 16 months" 来自 Google Help 社区论坛，不是官方文档，因此本文不把 16 个月当作官方引用。Breadcrumbs 亦未在现行 Search appearance 官方清单中单列。

### 6.3 厂商与工具条目（61 条）

**Ahrefs（17 条）**：A1 How to Use Ahrefs `https://ahrefs.com/blog/how-to-use-ahrefs/`（更新 2026-08-26）；A2 SEO Checklist `https://ahrefs.com/blog/seo-checklist/`；A3 Audit Template `https://ahrefs.com/blog/seo-audit-template/`；A4 Site Audit & Rank Tracker（同 A1）；A5 Content Explorer & Best by Links（同 A1）；A6 SEO Report Template `https://ahrefs.com/blog/seo-report-template/`；A7 SEO Reporting for Agencies `https://ahrefs.com/blog/seo-reporting-for-agencies/`；A8 Enterprise SEO Storytelling `https://ahrefs.com/blog/enterprise-seo-metrics-reporting/`；A9 Link Reclamation `https://ahrefs.com/blog/link-reclamation/`；A10 Enterprise SEO Audit `https://ahrefs.com/blog/enterprise-seo-audit/`；A11 Off-Page SEO Checklist `https://ahrefs.com/blog/off-page-seo-checklist/`；A12 AI Visibility Data Paralysis `https://ahrefs.com/blog/ai-visibility-workflow/`（2026-09-30）；A13 同页 monitoring routine；A14 Brand Radar 博客 `https://ahrefs.com/blog/brand-radar/`；A15 Traffic Explorer `https://ahrefs.com/blog/traffic-explorer/`（2026-11-05）；A16 AI Overviews CTR France `https://ahrefs.com/blog/ai-overviews-ctr-france/`（2026-11-26）；A17 SEO Metrics Glossary `https://ahrefs.com/blog/seo-metrics/`（仅标题/URL，未取正文引文）。

**Semrush（15 条）**：S1 Site Audit `https://www.semrush.com/features/site-audit/`；S2 Position Tracking `https://www.semrush.com/features/rank-tracking/`；S3 Keyword Magic Tool `https://www.semrush.com/features/keyword-research/`；S4 Backlink Analytics `https://www.semrush.com/features/backlink-analysis/`；S5 AI Visibility `https://www.semrush.com/features/ai-visibility/`；S6/S7 How to use Semrush with GSC `https://www.semrush.com/blog/semrush-google-search-console/`（2026-11-11）；S8 How to Track Keywords `https://www.semrush.com/blog/how-to-track-keywords/`；S9 Historical Data `https://www.semrush.com/blog/semrush-historical-data/`；S10 Technical SEO Checklist `https://www.semrush.com/blog/technical-seo-checklist/`；S11 Broken Links `https://www.semrush.com/blog/broken-link/`；S12 Disavow Backlinks `https://www.semrush.com/blog/how-to-disavow/`；S13 SEO Report 2025 `https://www.semrush.com/blog/seo-report/`；S14 Track AI Overviews `https://www.semrush.com/blog/semrush-ai-overview-research/`（仅标题/URL）；S15 Track AI Citations `https://www.semrush.com/blog/track-ai-citation-sources-semrush/`（仅标题/URL）。

**Moz（10 条）**：M1 Moz Pro `https://moz.com/products/pro`；M2 Rank Tracking `https://moz.com/products/pro/rank-tracking`；M3 Site Crawl `https://moz.com/products/pro/site-crawl`；M4 Keyword Explorer（同 M1）；M5 Link Explorer（同 M1）；M6 AI Visibility Workflow `https://moz.com/blog/practical-ai-visibility-workflow`；M7 Prompt Tracking `https://moz.com/blog/what-is-prompt-tracking`；M8 Analyze Server Logs for AI Search `https://moz.com/blog/analyze-log-files-ai-search`；M9 Report SEO Performance with Incomplete Data `https://moz.com/blog/measure-seo-performance-incomplete-data`；M10 Prompt Tracking Mistakes `https://moz.com/blog/prompt-tracking-mistakes-whiteboard-friday`（仅标题/URL）。

**Screaming Frog（11 条）**：F1–F6 产品页 `https://www.screamingfrog.co.uk/seo-spider/`；F7 Orphan Pages `https://www.screamingfrog.co.uk/seo-spider/tutorials/find-orphan-pages/`；F8 Log File Analyser `https://www.screamingfrog.co.uk/log-file-analyser/`；F9 LFA 7.0 `https://www.screamingfrog.co.uk/blog/log-file-analyser-7-0/`（2026-04-29）；F10 Enterprise SEO Audit `https://www.screamingfrog.co.uk/blog/how-to-do-an-enterprise-seo-audit-the-right-way/`（2025-06-30）；F11 SEO Spider 25.0 `https://www.screamingfrog.co.uk/blog/seo-spider-25/`（2026-11-03）。

**Looker Studio 连接器（4 条）**：G1–G4 均为 `https://docs.cloud.google.com/data-studio/connect-to-search-console?hl=en`。

**Search Console Insights 官方博客（3 条）**：I1–I3 均为 `https://developers.google.com/search/blog/2025/06/search-console-insights?hl=en`（2025-06-30）。

### 6.4 中文社区条目（19 条）

| 编号 | 标题 | URL | 状态 |
|---|---|---|---|
| A-1 | 新手对搜索引擎优化seo误区解读（月光博客） | https://www.williamlong.info/info/archives/717.html | 已验证 |
| A-2 | 新站增加百度收录的诀窍 | https://www.williamlong.info/info/archives/697.html | 已验证 |
| A-3 | 索引量下降常见原因及解决方案（百度搜索资源平台） | https://ziyuan.baidu.com/college/articleinfo?id=1171 | 已验证 |
| A-4 | 一张图看懂收录与索引的区别 | https://ziyuan.baidu.com/wiki/806 | search-snippet-only |
| A-5 | 为什么站长平台的索引量和site展现不一致 | https://ziyuan.baidu.com/wiki/967 | search-snippet-only |
| A-6 | van persie 公开笔记（知识星球公开足迹） | https://wx.zsxq.com/footprint/185454818258112 | 已验证（公开足迹） |
| A-7 | VIP大讲堂：移动站点收录量为如此少 | https://ziyuan.baidu.com/college/articleinfo?id=343 | search-snippet-only |
| A-8 | 爱站SEO工具包 | https://gongju.aizhan.com/ | 已验证（更新 2025-08-26） |
| A-9 | 手握SEO监控神器 轻松批量分析网站数据（站长之家） | https://www.chinaz.com/news/1232818.shtml | 已验证 |
| A-10 | 站长工具客户端 | https://tool.chinaz.com/soft | search-snippet-only |
| A-11 | 分析网站关键词在搜索引擎的排名表现（爱站） | https://gongju.aizhan.com/course/65.html | search-snippet-only |
| A-12 | 搜索资源平台工具解读 | https://ziyuan.baidu.com/college/articleinfo?id=3170 | 已验证 |
| A-13 | 同页「抓取诊断/抓取频次」段 | 同 A-12 | 已验证 |
| A-14 | 平台工具使用手册 | https://ziyuan.baidu.com/wiki/3551 | search-snippet-only |
| A-15 | 百度移动搜索建站优化白皮书 | https://ziyuan.baidu.com/wiki/1692 | search-snippet-only |
| A-16 | 百度SEO和谷歌SEO的区别（知乎） | https://zhuanlan.zhihu.com/p/644258957 | 已验证 |
| A-17 | 百度SEO与谷歌SEO的10大区别（人人都是产品经理） | https://www.woshipm.com/operate/32498.html | 已验证 |
| A-18 | 百度新推算法（惊雷） | https://zhuanlan.zhihu.com/p/31305132 | 已验证 |
| A-19 | 谷歌收录教程（知乎） | https://zhuanlan.zhihu.com/p/1965738084789388348 | search-snippet-only |

### 6.5 2025–2026 趋势条目（21 条）

| 编号 | 标题 | URL | 关键数据（逐字） |
|---|---|---|---|
| B-1 | Do people click on links in Google AI summaries?（Pew） | https://www.pewresearch.org/short-reads/2025/07/22/google-users-are-less-likely-to-click-on-links-when-an-ai-summary-appears-in-the-results/ | 8% vs 15%；68,879 searches，12,593 有 AI summary |
| B-2 | AI Overviews Reduce Clicks by 34.5%（Ahrefs） | https://ahrefs.com/blog/ai-overviews-reduce-clicks/ | 300,000 keywords；34.5% lower CTR |
| B-3 | Update: AI Overviews Reduce Clicks by 58% | https://ahrefs.com/blog/ai-overviews-reduce-clicks-update/ | 0.073 → 0.016（2023-12 → 2025-12） |
| B-4 | AIO Impact on Google CTR: Sept 2025（Seer） | https://www.seerinteractive.com/insights/aio-impact-on-google-ctr-september-2025-update/ | 1.41%→0.64%；被引用 +35% 自然 / +91% 付费点击；42 clients |
| B-5 | AI Overview User Intent（Authoritas） | https://www.authoritas.com/blog/ai-overview-user-intent-research | 10,000 keywords；29.9% keywords / 11.5% volume |
| B-6 | AI Overviews cut publisher clicks 39.8%（ppc.land 转述） | https://ppc.land/researchers-find-google-ai-overviews-cut-publisher-clicks-39-8/ | 1,065 users；0.37→0.62 outbound clicks；RCT |
| B-7 | Semrush AIO Study 2025 | https://www.semrush.com/blog/semrush-ai-overviews-study/ | zero-click 33.75%→31.53%（反例） |
| B-8 | Less than One Third of Google Searches Send a Click（Sparktoro） | https://sparktoro.com/blog/in-2026-less-than-one-third-of-google-searches-still-send-a-click/ | 68.01% zero-click（2026 前四月） |
| B-9 | AI Search Meta Analysis Q4 2026 | https://www.growth-memo.com/p/ai-search-meta-analysis-q4-2026 | AIO 覆盖 45.75%→88%；61.7% ghost citations |
| B-10 | Gartner 预测搜索量下降 25% | https://www.gartner.com/en/newsroom/press-releases/2024-02-19-gartner-predicts-search-engine-volume-will-drop-25-percent-by-2026-due-to-ai-chatbots-and-other-virtual-agents | 25% by 2026 |
| B-11 | GEO: Generative Engine Optimization（arXiv/KDD 2024） | https://arxiv.org/abs/2311.09735 | up to 40% visibility |
| B-12 | How ChatGPT cites social media（Profound） | https://www.tryprofound.com/blog/chatgpt-reddit-youtube-citations | ~700K citations；Reddit 2–3% |
| B-13 | Which Types of Mentions Correlate...（Ahrefs） | https://ahrefs.com/blog/mention-types-ai-visibility/ | 10,000 brands；260M prompts；~0.75 Spearman |
| B-14 | Ahrefs Brand Radar 产品页 | https://ahrefs.com/brand-radar | 595M+ prompts；AI SOV 定义 |
| B-15 | Semrush AI Visibility Index | https://www.semrush.com/news/422790-semrush-launches-ai-visibility-index-the-definitive-industry-benchmark-for-brand-performance-in-ai-search/ | ~2,500 prompts；<1 in 5 brands |
| B-16 | Semrush 2026 AVI | https://www.semrush.com/news/463141-semrush-releases-expanded-2026-ai-visibility-index-analyzing-126-million-ai-search-prompts/ | 126M prompts；15 sources/response |
| B-17 | AI Search Stats 2026（Similarweb） | https://aisearch.similarweb.com/blog/gen-ai-stats/ | ChatGPT 76%→53%；引用 1.6%→6.8% |
| B-18 | Adobe: AI traffic +1,200%（2025-03） | https://blog.adobe.com/en/publish/2025/03/17/adobe-analytics-traffic-to-us-retail-websites-from-generative-ai-sources-jumps-1200-percent | 39% 用过 AI 购物；转化低 9% |
| B-19 | Adobe AI referral 转化反超（2026-08，媒体转述） | https://www.digitalcommerce360.com/2026/08/19/adobe-ai-referral-traffic-data-july-2026/ | +53% revenue/visit；+60% conversion |
| B-20 | Google AI Mode 美国全量（2025-05-20） | https://blog.google/products-and-platforms/products/search/google-search-ai-mode-update/ | "no Labs sign-up required" |
| B-21 | 中国搜索引擎份额 2026-10（StatCounter） | https://gs.statcounter.com/search-engine-market-share/all/china | 百度 49% / Google 6.83% |

### 6.6 引用纪律清单

1. **不把厂商营销数字当事实**：Ahrefs 的 34.5%/58%、Semrush 的零点击率、Gartner 的 25% 均为来源方的表述；B-6 是第三方转述 RCT；B-18/B-19 是官方数据经媒体转述。产品若引用，必须标注来源与日期，不做评分项。
2. **不把相关性当因果**：B-13 的 ~0.75 Spearman 相关、AIO 与 CTR 的相关性都不是因果；只有 B-6 是随机现场实验。
3. **不把「已下线」能力当现行需求**：Mobile Usability 报告、How-to 富媒体、FAQ 普通站展示、2025 年批量移除的 7 类结构化数据（G-21/G-23/G-24）。
4. **不虚构用户数字**：Reddit upvote 多数「未显示」；评论数来自 Google 徽标，只作相对热度。
5. **不虚构官方表述**：16 个月通用保留期未在官方正文找到；Breadcrumbs 未单列 appearance；S14/S15/A17/M10 仅标题/URL，无正文引文。
6. **中文封闭社区样本偏差**：生财有术、知识星球内部帖、公众号原文不可公开访问，仅采信公开足迹（A-6）。

---

## 7. 与项目内已有文档的衔接

- 本报告的需求编号（N01–N30）可与 `docs/02-capability-matrix.md` 的 R01–R28、C01–C59、15 MCP 工具交叉引用。
- `docs/competitive/synthesis.md` 的行动清单 P0/P1/P2 与本文 §5 的建议方向一致，但本文基于用户证据把「接 9 个 MCP 桩」排在「扩到 25–30 工具」之前。
- `docs/integration/00-go-seo-baseline.md` 是判断「已有/部分有/缺失」的事实来源，特别是 §3.1（MCP 6 真 9 桩）、§4.2（provider 覆盖）、§5（SQLite/PG 双栈）。
- `docs/integration/ACCEPTANCE.md` 的 Finding 契约、计分/展示分离、GEO 伪精确数字防护，是承接本文 N06/N12/N28 的现有制度基础，不需要另起炉灶。
- `docs/01-product-spec.md` §8 的 SEO 数据硬口径（Page Indexing 快照唯一、URL Inspection 只读、lab/field 分离、0 与未采集分离）与本文 N20 完全同向，应在 UI 层继续贯彻。

---

**文档结束。统计**：来源条目 206（Reddit 70 / Google 35 / 厂商 61 / 中文 19 / 趋势 21）；需求条目 30；已有 13、部分有 11、缺失 6。所有 URL 均为调研中实际访问或搜索结果中实际出现，未编造。
