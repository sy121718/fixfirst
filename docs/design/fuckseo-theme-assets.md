# fuckseo.io 视觉主题素材：字体 / 排版 / 组件文案

素材来源（2026-11-29 抓取）：`/tmp/fuckseo_landing.html`（109,958 B，落地页 SSR）、`/tmp/landing.css`（44,806 B，落地页 CSS）、`/tmp/fuckseo.css`（77,600 B，应用 CSS）、`/tmp/fuckseo_app.js`（381,050 B，应用 JS）。

主题变量、点阵网格、字体家族已在 `fuckseo-theme-spec.md` 记录，此处不重复。本文只补三块：逐字文案、排版规则、组件视觉规则。

语言切换机制：所有文案在 HTML 中成对出现 `<span data-l="en">…</span><span data-l="zh" lang="zh-CN">…</span>`；`html[data-lang=zh]` 时隐藏 en 显示 zh，反之亦然。共 186 对。下表按此配对逐字抄录。

---

## 一、落地页文案逐字稿（中英对照）

### 1. 页面 meta

| 位置 | EN | ZH |
|---|---|---|
| title | Fuck SEO \| Next-Gen Google Search Console Alternative | 同 EN（未做 i18n） |
| description / og:description | Live Google Search Console, Bing & Yandex Webmaster analysis: striking-distance queries, 12-month decay heatmaps, cannibalization, topic & versus graphs, indexing checks, plus a 25-tool MCP server for Claude & Codex. Free, no data stored. | 同 EN（未做 i18n） |

### 2. 导航栏（`<nav id="landing-nav">`，固定顶部，高 64px）

| 元素 | EN | ZH |
|---|---|---|
| Logo 文字 | Fuck SEO | 同 EN |
| 链接 | Help | 帮助 |
| 链接 | Contact | 联系我们 |
| 语言切换按钮（`font-mono`，aria-label="Switch language / 切换语言"） | 中文（data-l=en） | EN（data-l=zh） |
| 登录按钮 | Login | 登录 |

### 3. Hero

| 层级 | EN | ZH |
|---|---|---|
| 角标圆形徽章（右上角，pink 底、旋转 12°） | `100%` / `free` | `100%` / `免费` |
| nb-tag 标签（绿底、前置小圆点） | PUBLIC BETA · LIVE GSC DATA | 公测中 · 实时 GSC 数据 |
| H1 第一行 | A Search Console | 让 Search Console |
| H1 第二行（nb-highlight 黄底描边） | that reads itself. | 自己读懂自己。 |
| 副标题 | GSC ships you raw rows. Fuck SEO turns them into striking-distance queries, decay heatmaps, and cannibalization alerts — surfaced and prioritized. Plug it into Claude, and the agent ships the fix. | GSC 只给你一堆原始数据行。Fuck SEO 把它们变成排名机会、内容衰退和蚕食预警——自动筛出来、排好优先级。再接上 Claude，让 AI 直接动手修。 |
| 主按钮 | Sign in with Google → | 用 Google 账号登录 → |
| 按钮旁说明（mono） | // permanently free · no credit card | // 永久免费 · 无需信用卡 |

### 4. Live preview（模拟应用窗口；标题在预览图正下方）

预览内部所有文案按出现顺序：

| 区块 | EN | ZH |
|---|---|---|
| 侧栏 · Dashboard | Dashboard | 仪表盘 |
| 侧栏分组 | Pages | 页面 |
| 侧栏 · Decay Map | Decay Map | 内容衰退 |
| 侧栏 · New Pages | New Pages | 新晋页面 |
| 侧栏分组 | Keywords | 关键词 |
| 侧栏 · Rank Tracking | Rank Tracking | 排名追踪 |
| 侧栏 · Striking Distance | Striking Distance | 排名机会 |
| 侧栏 · Cannibalization | Cannibalization | 蚕食检测 |
| 侧栏 · Topic Graph | Topic Graph | 主题图谱 |
| 侧栏 · Versus Graph | Versus Graph | 对比词图谱 |
| 侧栏分组 | Segments | 分组 |
| 侧栏 · International SEO | International SEO | 语言分析 |
| 侧栏 · Segment Trends | Segment Trends | 分组趋势 |
| 侧栏 · Topic Clusters | Topic Clusters | 主题分组 |
| 侧栏分组 | Bing | 必应 |
| 侧栏 · Search Performance | Search Performance | 搜索表现 |
| 侧栏 · Keyword Volume | Keyword Volume | 关键词搜索量 |
| 侧栏 · Crawl Stats | Crawl Stats | 抓取统计 |
| 侧栏分组 | Yandex | Yandex |
| 侧栏 · Indexing & Diagnostics | Indexing & Diagnostics | 索引与诊断 |
| 侧栏 · External Links | External Links | 外链 |
| 侧栏分组 | Tools | 工具 |
| 侧栏 · Indexing | Indexing | 索引情况 |
| 侧栏 · Export Data | Export Data | 导出数据 |
| 侧栏 · Change Notes | Change Notes | 变更笔记 |
| 用户卡 | Alex / Google account | Alex / Google 账号 |
| 顶栏站点选择 | sc-domain:fuckseo.io | 同 EN |
| 顶栏按钮 | Filter | 筛选 |
| 顶栏按钮 | 3 months | 3 个月 |
| 指标区（无 i18n） | `3.6k` + ▼61%（红）/ `255.1k` + ▼45%（红） | 同 EN |
| 图例 | Feb 5 – Apr 30, 2026 | 2026年2月5日 – 4月30日 |
| 图例（虚线） | Nov 12, 2025 – Feb 4, 2026 | 2025年11月12日 – 2026年2月4日 |
| 面板标题 | Query Counting | 查询统计 |
| 查询统计堆叠图图例 | 1-3 / 4-10 / 11-20 / 21+ | 同 EN |
| 表头分段控件 | Queries / Pages | 查询词 / 页面 |
| 表头分段控件 | All / Growing / Decaying | 全部 / 上升 / 下降 |
| 搜索框占位 | Search queries… | 搜索查询词… |
| 按钮 | Export CSV | 导出 CSV |
| 表头 | Query / Clicks / Change / Impressions / Change | 查询词 / 点击 / 变化 / 展示 / 变化 |
| 表行 1 | best seo tools 2026 · 35 · ▼26% · 1.5k · ▼26% | 同 EN |
| 表行 2 | keyword tracking software · 27 · ▼53% · 60 · ▼69% | 同 EN |
| 表行 3 | search console automation · 19 · ▲12% · 183 · ▲91% | 同 EN |
| 表行 4 | content decay analysis · 10 · ▲233% · 1k · ▲126% | 同 EN |
| 表行 5 | rank monitoring api · 9 · ▼78% · 68 · ▼64% | 同 EN |
| 预览图注（mono 居中） | Live preview — Dashboard tab, last 90 days | 实时预览——仪表盘，最近 90 天 |

滚动字幕带（黑底黄字，`nb-marquee-track`，36s 线性循环，7 项重复两遍）：

| 序 | EN | ZH | 圆点色 |
|---|---|---|---|
| 1 | Live GSC data | 实时 GSC 数据 | --nb-yellow |
| 2 | Bing & Yandex | 必应 & Yandex | --nb-pink |
| 3 | Nothing stored | 数据不落库 | --nb-green |
| 4 | Decay heatmaps | 内容衰退 | --nb-blue |
| 5 | Striking distance | 排名机会 | --nb-yellow |
| 6 | Cannibalization | 关键词蚕食 | --nb-pink |
| 7 | 28-tool MCP | 28 个 MCP 工具 | --nb-green |

### 5. PRINCIPLES（三张卡）

| 层级 | EN | ZH |
|---|---|---|
| 标签（粉底） | PRINCIPLES | 原则 |
| H2 | Three choices we made early. And kept making. | 三个一开始就定下、一直没变的选择。 |
| 引言 | GSC gives you data. Most tools give you charts. We wanted the part in between — the part that says "fix this page first", and means it. | GSC 给你数据，大多数工具给你图表。我们想要的是中间那一环——明确告诉你"先修这一页"，而且说到做到。 |
| 卡 01 序号 | 01 | 同 EN |
| 卡 01 标题 | Decay before the drop. | 在暴跌之前发现衰退。 |
| 卡 01 正文 | Every page scored month-over-month across 12 months — so you fix dying pages before traffic falls off the cliff, not after. | 每个页面按月打分，覆盖 12 个月——在流量掉下悬崖之前修好正在衰退的页面，而不是事后补救。 |
| 卡 02 序号 | 02 | 同 EN |
| 卡 02 标题 | Live, not stored. | 实时读取，不存数据。 |
| 卡 02 正文 | Every number comes straight from the Search Console API when you open it. No nightly sync, no database copy of your data — a same-day cache at most. | 每个数字都在你打开时直接从 Search Console API 读取。没有夜间同步，数据库里没有你的数据副本——最多只有当天的缓存。 |
| 卡 03 序号 | 03 | 同 EN |
| 卡 03 标题 | MCP-native, day one. | 从第一天起原生支持 MCP。 |
| 卡 03 正文 | Claude Desktop, Claude Code and Codex connect over an OAuth-secured MCP endpoint with 28 tools across Google, Bing and Yandex — read live metrics, summarize your whole portfolio, scan cross-site decay & rank tracking, log notes, and add tracked keywords. | Claude Desktop、Claude Code 和 Codex 通过 OAuth 保护的 MCP 接口接入 28 个工具，统一汇总多站全盘流量/排名/衰退/笔记与 Google、必应、Yandex 实时数据，还能直接记笔记与添加追踪词。 |

### 6. EVERY TAB（20 张功能卡，逐字）

| 层级 | EN | ZH |
|---|---|---|
| 标签（蓝底白字） | EVERY TAB | 全部功能 |
| H2 | Everything you'd build yourself, already built. | 你想自己搭的，这里都已经做好了。 |
| 引言 | Tabs that turn raw Search Console rows into something you can act on. Free — the only limits are Google's own API quotas. | 把 Search Console 的原始数据变成能直接行动的结论。免费——唯一的限制是 Google 自己的 API 配额。 |

每张卡结构：`slug 徽章` + `NN/20 计数` + `H3 标题` + `正文` + `How it works →`。slug 徽章背景按 黄→蓝→粉→绿 循环；链接下划线色为 --nb-blue。

| # | slug 徽章 EN / ZH | H3 EN | H3 ZH | 正文 EN | 正文 ZH |
|---|---|---|---|---|---|
| 01 | dashboard / 仪表盘 | Multi-site dashboard | 多站点仪表盘 | All your GSC properties in one list, with tags, pinning, gainers/decliners sorting and before/after Google updates. Open a site for live charts, period comparison and the pages and queries behind each change. | 所有 GSC 站点集中在一个列表里，可以加标签、置顶、按涨跌幅排序，按 Google 更新对比前后。点开站点看实时曲线、和上一周期对比，以及哪些页面和查询词带来了变化。 |
| 02 | rank-tracking / 排名追踪 | Rank tracking | 排名追踪 | Search your Search Console queries and add the keywords you care about, or import a CSV / TXT list. Each row tracks position, period change, trend and ranking page — flagged when the URL changes, with instant search and CSV export. | 从本站 GSC 查询词里搜索添加关心的关键词，也可以导入 CSV / TXT 清单。每个词显示排名、较上期变化、走势及排名页面——换页自动标出，支持表内搜索和导出 CSV。 |
| 03 | striking-distance / 排名机会 | Striking-distance queries | 排名机会关键词 | Queries sitting at positions 3–20, each with the URLs that rank for it, a 30-day trend for the top ones, and instant table search. | 排名在 3–20 位的查询词，每个都附带参与排名的 URL、头部关键词 30 天趋势，并支持表内即时搜索。 |
| 04 | cannibalization / 蚕食检测 | Cannibalization detection | 关键词蚕食检测 | Find queries where several of your pages rank at once, with each page's clicks, impressions and position side by side. | 找出同一个查询词下有多个页面一起排名的情况，并排列出每个页面的点击、展示和排名。 |
| 05 | decay-map / 内容衰退 | 12-month decay heatmap | 12 个月衰退热图 | Per-page heatmap across 12 months. Spot decaying pages before traffic drops off the cliff. | 逐页展示 12 个月的热图，在流量断崖之前发现正在衰退的页面。 |
| 06 | new-pages / 新晋页面 | New page tracker | 新晋页面追踪 | Pages that got their first impression in the last 6 months, with when each first showed up and a daily impressions trend. | 列出近 6 个月内首次获得展示的页面：什么时候开始出现，以及每日展示走势。 |
| 07 | topic-graph / 主题图谱 | Topic Graph | 主题图谱 | Start from any Wikipedia article and map its 20 most similar articles two levels deep across 17 language editions. Click any node to read its summary, or export the graph as CSV. | 输入任意维基百科词条，支持 17 种语言版本，向外展开两层各 20 个相似词条并画出关联图谱。点击节点可读摘要，支持导出 CSV。 |
| 08 | versus-graph / 对比词图谱 | Versus Graph | 对比词图谱 | Map what Google suggests after "term vs" two levels deep across 23 language and region pairs. Explore how alternatives cluster together, jump to Google search, and export as CSV. | 画出谷歌搜索框在「词 vs」之后联想出的对比词，向外展开两层，支持 23 组语言与地区。直观查看替代词聚类，支持跳转搜索与导出 CSV。 |
| 09 | international-seo / 语言分析 | International SEO by language | 按语言版本拆分流量 | Auto-detects language subdirectories (/fr/) and subdomains (fr.example.com) and compares each language version over time. Country targeting shows where each version gets its clicks; locale cannibalization lists countries where another language version gets them. | 自动识别语言子目录（/fr/）和子域名（fr.example.com），按时间对比每个语言版本的表现；地区定向看每个版本的点击来自哪些国家，语言蚕食列出点击落在其他语言版本上的国家。 |
| 10 | segment-trends / 分组趋势 | Segment trends, page groups & folders | 分组趋势、页面分组和目录 | Every saved filter preset, including Google's brand classification, becomes a trend card side by side. Group this site's pages with URL rules, and every top-level folder gets its own card automatically. | 每个保存的筛选预设（支持 Google 品牌分类）变成一张趋势卡片并排对比；还能按网址规则给这个网站的页面分组，每个一级目录也自动生成一张卡片。 |
| 11 | topic-clusters / 主题分组 | Topic clusters for queries | 查询词按主题分组 | Sort this site's queries into your own topics with rules — contains, exact match, starts with, ends with or regex — and leave out the queries you don't want. Compare topics on one chart. | 用规则把这个网站的查询词归进你自己定的主题：包含、完全匹配、开头是、结尾是或正则，还可以去掉不想要的词。多个主题放在一张图里对比走势。 |
| 12 | bing / 必应 | Bing Webmaster Tools data | 必应站长数据 | Connect Bing Webmaster Tools (read-only) for Bing clicks, impressions, queries and pages, weekly keyword impressions across 11 countries, crawl stats and sitemaps — with search and CSV export. | 连接必应 Webmaster Tools（只读），查看必应点击、展示、查询词和页面、任意关键词在 11 个国家每周的必应展示量，以及抓取统计与 sitemap——支持搜索和导出 CSV。 |
| 13 | yandex / Yandex | Yandex Webmaster data | Yandex 站长数据 | Connect Yandex Webmaster (read-only) for site-wide indexing trends, daily appeared/removed pages, technical diagnostics and external backlinks — with instant search and CSV export. | 连接 Yandex Webmaster（只读），查看全站收录趋势、每日新增/移除页面、全站技术诊断与外链明细，支持表内搜索和导出 CSV。 |
| 14 | indexing / 索引情况 | On-demand indexing checks | 按需索引检查 | Run live URL Inspection on a sitemap or a pasted list of URLs — see what is indexed, and why the rest isn't. | 输入一个 sitemap 或粘贴一批 URL，实时做 URL 检查——哪些已收录、其余为什么没收录，一目了然。 |
| 15 | site-migration / 网站迁移 | Site migration, old vs. new | 网站迁移，新旧对比 | Put the old URLs and the migrated site side by side: daily clicks for both, average daily clicks before and after the move, and each old URL next to its new one. | 把旧网址和迁移后的站点放在一起：两边的每日点击、迁移前后的日均点击，以及每个旧网址和对应的新网址。 |
| 16 | notes / 笔记 | Change notes, before vs. after | 变更笔记，前后对比 | Log a title rewrite or redesign and set a review reminder. Red N markers sit right on the trend chart for 1-click 14-day before/after comparisons, with search and CSV export. | 记下改标题、改版等操作并设回看提醒。趋势图上直接显示红 N 笔记标，点击浮层预览并一键跳仪表盘对比前后 14 天，支持搜索和导出 CSV。 |
| 17 | export / 导出 | Raw data export | 原始数据导出 | Up to 25,000 GSC rows by query, page, device and country — filter with regex or ranges, then download as CSV. | 最多 25,000 行 GSC 数据，按查询词、页面、设备和国家拆分——支持正则和数值区间筛选，再导出为 CSV。 |
| 18 | sharing / 分享 | Live links & PDF reports | 互动分享链接与报告 | Share a site without requiring sign-in: create a revocable read-only interactive link (1, 7 or 30 days) with live data, or export a custom snapshot report and PDF. | 无需对方登录即可分享站点数据：生成可随时撤销的只读互动链接（1 / 7 / 30 天，实时读取数据），或导出自定义快照报告与 PDF。 |
| 19 | extension / 浏览器扩展 | Chrome browser extension | Chrome 浏览器扩展 | View Search Console clicks, impressions, CTR, position and top queries for the page you're browsing (7d / 28d / 90d), or log a change note right from the Chrome toolbar. | 浏览网站任意页面时，点一下工具栏即可查看当前页或全站近 7 / 28 / 90 天的点击、展示、CTR、排名与查询词，并直接添加变更笔记。 |
| 20 | mcp-server / MCP | MCP server for AI agents | 面向 AI Agent 的 MCP 服务 | OAuth-secured MCP endpoint with 28 tools and 7 prompt templates for Claude Desktop, Claude Code and Codex — read multi-site GSC portfolios (traffic, rank tracking, notes & decay), Bing and Yandex data, and append change notes or tracked keywords. | 经 OAuth 保护的 MCP 接口，内置 28 个工具和 7 套汇总模板，适配 Claude Desktop、Claude Code 和 Codex——统一读取 GSC 多站全盘（流量、排名追踪、笔记与衰退）、必应和 Yandex 数据，还能记笔记和加追踪词。 |

全部 20 张卡链接文案相同：`How it works →` / `使用说明 →`。

### 7. VS THE ALTERNATIVES（对比矩阵）

| 层级 | EN | ZH |
|---|---|---|
| 标签（绿底） | VS THE ALTERNATIVES | 横向对比 |
| H2 | Built to do the things other GSC tools can't, or won't. | 专做其他 GSC 工具做不到、或不愿做的事。 |
| 引言 | Honest matrix. ● means the feature works end-to-end. ◐ means partial or DIY. ○ means not in the product. | 诚实的对比表。● 表示功能完整可用，◐ 表示部分支持或需要自己动手，○ 表示产品里没有。 |
| 移动端提示 | Swipe sideways to see the other products → | 左右滑动查看其他产品 → |
| 表头 | Capability / Fuck SEO / Raw GSC / Looker Studio / SE Ranking / Ahrefs | 功能 / Fuck SEO / Raw GSC / Looker Studio / SE Ranking / Ahrefs（后四列未 i18n） |

矩阵行（列顺序：Fuck SEO / Raw GSC / Looker Studio / SE Ranking / Ahrefs）：

| 功能 EN | 功能 ZH | 五行符号 |
|---|---|---|
| Multi-site dashboard | 多站点仪表盘 | ● ◐ ● ● ● |
| Google + Bing + Yandex in one place | Google + 必应 + Yandex 多引擎合一 | ● ○ ◐ ○ ○ |
| 12-month page decay heatmap | 12 个月页面衰退热图 | ● ○ ◐ ○ ○ |
| Striking-distance queries (positions 3–20) | 排名机会关键词（第 3–20 名） | ● ◐ ◐ ● ● |
| Page-level cannibalization detection | 页面级关键词蚕食检测 | ● ○ ○ ◐ ● |
| MCP server for AI agents | 面向 AI Agent 的 MCP 服务 | ● ○ ○ ○ ○ |
| Bulk URL Inspection | 批量 URL 检查 | ● ◐ ○ ◐ ◐ |
| Free tier, no credit card | 免费使用，无需信用卡 | ● ● ● ○ ○ |
| 图例 | Built-in / Partial / DIY / Not available | 内置 / 部分支持 / 需自己搭 / 不支持 |

（`Free tier, no credit card` 行 HTML 中多出一个 ●，疑为 Raw GSC 与 Looker Studio 各一，共 6 个单元格：● ● ● ○ ○ ●；若复刻按 5 列取前 5 个。）

### 8. CTA 与页脚

| 层级 | EN | ZH |
|---|---|---|
| 引用语 | "Stop reading raw GSC reports. Start fixing what they show you." | "别再盯着 GSC 原始报表了。动手修它指出的问题。" |
| 署名（mono uppercase） | Fuck SEO · DESIGN NOTES | Fuck SEO · 设计手记 |
| 按钮 | Sign in with Google → | 用 Google 账号登录 → |
| 说明 | // permanently free · no credit card | // 永久免费 · 无需信用卡 |
| 版权 | © 2026 Fuck SEO | 同 EN |
| 页脚链接 | Help Center / Terms of Service / Privacy Policy / Contact | 帮助中心 / 服务条款 / 隐私政策 / 联系我们 |
| 联系方式（不 i18n） | WeChat: 18858072182 / Email: [email protected]（Cloudflare 混淆） | 同 EN |

落地页**没有 FAQ section**；全文无 `FAQ` / `question` 字样。CTA 直接接页脚。

### 9. 应用 changelog 中的设计规范文案（JS 内置，用于组件文案口径）

| 项 | EN（节选） | ZH（节选） |
|---|---|---|
| 涨跌统一 | Changes are shown the same way everywhere: green ▲ and red ▼ (— when the previous period is 0), with rank and CTR to one decimal. | 涨跌统一写成绿色 ▲、红色 ▼（上期为 0 时显示 —），排名和点击率保留一位小数 |
| 日期格式 | 09/02 on chart axes, Sep 3, 2026 in tables and menus, Sep 2 – Sep 29, 2026 for ranges | 图表横轴 09/02，表格和菜单 2026年9月3日，区间 2026年9月2日 – 9月29日 |
| 图表配色 | the comparison chart colors lines by metric (clicks blue, impressions purple) with this period solid and the previous period dashed | 对比图表按指标着色（点击蓝色、展示紫色），本期实线、上期虚线 |
| 面板一致性 | The detail panels in Striking Distance and Cannibalization use the same cards and colors as the Dashboard's | 排名机会、蚕食检测的详情面板和仪表盘的用同样的卡片和颜色 |
| 加载态 | quick loads stay as they are, slower ones fade gently while the frames stay put | 很快加载完的不变暗，等得久时内容慢慢变淡，外框保持不动 |

---

## 二、排版规则表

### 2.1 字体族与全局基线

| 项 | 值 | 来源 |
|---|---|---|
| Sans | `"Inter Variable", Inter, system-ui, -apple-system, sans-serif` | 两 CSS 均同；Inter Variable 100–900 wght 可变字体 |
| Mono | `"JetBrains Mono Variable", "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace` | 落地页 100–800 wght；应用 JS 内联 base64 woff2 |
| 全局 line-height | 1.5 | `html, :host` |
| 中文切换 | `html[data-lang=zh] [data-l=zh] { letter-spacing:0; display:inline }` | 落地页 CSS；中文不加字距 |
| 等宽数字 | `tabular-nums` 应用于所有 th/td（`:is(td,th):is(.text-right,.text-center)`）及数据 span | 应用 CSS |

### 2.2 具名字号 token（落地页 CSS `:root`）

| 类 | font-size | line-height |
|---|---|---|
| text-xs | .75rem = 12px | calc(1 / .75) |
| text-sm | .875rem = 14px | calc(1.25 / .875) |
| text-base | 1rem = 16px | 1.5 |
| text-lg | 1.125rem = 18px | calc(1.75 / 1.125) |
| text-xl | 1.25rem = 20px | calc(1.75 / 1.25) |
| text-3xl | 1.875rem = 30px | 1.2 |
| text-4xl（sm 断点） | 2.25rem = 36px | calc(2.5 / 2.25) |

应用 CSS 同名类：`text-2xl` 24px/2rem、`text-base` 16px/1.5rem、`text-lg` 18px/1.75rem、`text-sm` 14px/1.25rem、`text-xs` 12px/1rem。

### 2.3 任意值字号类（两 CSS 均定义）

| 类 | 落地页 CSS | 应用 CSS | 典型用途 |
|---|---|---|---|
| `text-[9px]` | 9px | — | 图表坐标刻度、迷你图例色块标签（1-3 / 4-10 / 11-20 / 21+） |
| `text-[9.5px]` | 9.5px | — | 模拟 UI 的次级账号名、▼61% 涨跌、分段控件、表格（sm 以下） |
| `text-[10px]` | 10px | 10px | 侧栏分组标题、表格基准字号、徽章 |
| `text-[10.5px]` | 10.5px | — | 落地页极密标签 |
| `text-[11px]` | 11px | 11px | 浏览器地址栏、用户头像、面板标题、表格（sm 以上）、按钮徽章 |
| `text-[12px]` | 12px | 12px | 侧栏菜单项、slug 徽章、导航计数、一般紧凑文本（最高频，61 次） |
| `text-[13px]` | 13px | 13px | 应用侧栏品牌字、`// permanently free` 说明、对比表列头 |
| `text-[15px]` | 15px | — | 落地页小标题 |
| `text-[120px]` | 120px | — | 落地页大数字装饰 |
| sm 变体 | `sm:text-[11px]` | — | 响应式表格 |

### 2.4 字重 / 字距 / 行高 / 变换

| 工具 / 样式 | 值 | 落地页实际用途 |
|---|---|---|
| `font-extrabold` | 800 | H1、H2、H3、品牌字、CTA 引用语 |
| `font-bold` | 700 | 按钮、slug 徽章、表格指标、导航项 |
| `font-semibold` | 600 | 分组标题、链接、侧栏菜单、表头 |
| `font-medium` | 500 | 副标题、面板标题、图例 |
| `font-mono` | JetBrains Mono | 标签、代码式说明、徽章、图例、导航计数、表头 |
| `tracking-tight` | -.025em | 品牌字 `text-base font-extrabold tracking-tight`、h3 内联 letter-spacing:-.02em |
| `tracking-wider` | .05em | 侧栏分组标题 `text-[10px] uppercase tracking-wider font-semibold text-muted-foreground` |
| `uppercase` | uppercase | 所有 mono 标签、滚动字幕、对比表头、CTA 署名 |

应用 CSS：`tracking-tight` -.025em、`tracking-wide` .025em、`tracking-wider` .05em、`tracking-widest` .1em。

### 2.5 落地页内联排版刻度（SSR 直接写入 style，复刻时优先用这些值）

| 元素 | 规则 |
|---|---|
| H1 | `font-size:clamp(44px, 8vw, 104px); line-height:1.02; letter-spacing:-0.045em; margin:28px 0 32px; text-wrap:balance` + `font-extrabold text-nb-ink` |
| Hero 副标题 | `max-width:60ch; font-size:clamp(17px, 1.6vw, 20px); line-height:1.55; text-wrap:pretty; margin:0 0 36px` |
| Hero 角标数字 | `font-size:30px; letter-spacing:-0.04em`；角标小字 `font-size:14px; letter-spacing:0.12em; margin-top:4px` |
| H2（PRINCIPLES / EVERY TAB / VS） | `font-size:clamp(32px, 4.6vw, 56px); letter-spacing:-0.035em; line-height:1.05; text-wrap:balance; margin:20px 0 16px` |
| H2 引言 | `text-lg`，`line-height:1.55; text-wrap:pretty`；容器 `max-width:58ch; margin-bottom:48px`（VS 节为 44px） |
| 原则卡 H3 | `font-size:24px; letter-spacing:-0.025em; line-height:1.15; margin-top:24px; margin-bottom:12px` |
| 原则卡正文 | `font-size:15.5px; line-height:1.6; text-wrap:pretty` |
| 功能卡 H3 | `font-size:19px; letter-spacing:-0.02em; line-height:1.25; margin-bottom:8px` |
| 功能卡正文 | `font-size:14.5px; line-height:1.6; text-wrap:pretty` |
| 功能卡 slug 徽章 | `font-mono font-bold text-[12px]; padding:2.5px 10px; border:2px solid var(--nb-ink); border-radius:6px` |
| 对数计数 `NN/20` | `font-mono text-[12px] text-nb-ink-3` |
| CTA 引用语 | `font-size:clamp(30px, 4.8vw, 62px); line-height:1.05; letter-spacing:-0.035em; max-width:18ch; text-wrap:balance; margin:0` |
| CTA 署名 | `font-mono mt-6 text-white/90 text-xs uppercase; letter-spacing:0.1em` |
| 滚动字幕 | `font-mono font-bold uppercase text-nb-yellow; font-size:clamp(15px, 1.8vw, 20px); letter-spacing:0.06em` |
| 预览图注 | `font-mono text-center text-nb-ink-3 text-xs; letter-spacing:0.03em` |
| 移动端滑动提示 | `sm:hidden font-mono text-nb-ink-2; font-size:12.5px` |
| 对比表头首列 | `font-mono uppercase; padding:16px 20px; font-size:11.5px; font-weight:600; color:var(--nb-cream); letter-spacing:0.08em` |
| 对比表头其他列 | `font-mono; padding:16px 12px; font-size:13px; font-weight:800`（Fuck SEO 列）/ 600（其他）；居中 |
| 对比表数据行 | `padding:14px 12px; text-align:center; border-bottom:1.5px solid rgba(17,17,17,.12)`；首列 `padding:14px 20px; font-weight:600` |
| 对比表符号 | `font-size:18px`；● 色 #00995e，◐ 色 var(--nb-ink-2)，○ 色 var(--nb-ink-3);opacity:.55 |

### 2.6 常见组合对应用途（用户点名项）

| 组合 | 实际用途 |
|---|---|
| `font-mono text-[12px] uppercase` | 功能卡的 slug 徽章（配 `font-bold px-2.5 py-1 rounded-md` + 主题色背景）；导航语言按钮 `nb-btn nb-btn-sm font-mono` |
| `font-mono text-[10px] uppercase tracking-wider font-semibold text-muted-foreground` | 模拟应用侧栏的分组标题：Pages / Keywords / Segments / Bing / Yandex / Tools |
| `font-extrabold tracking-tight` | 品牌字：导航栏 `text-base`（16px）、应用侧栏 `text-[13px]`；h1/h2 用内联负字距而非该类 |
| `font-bold text-[12px]` | 功能卡 slug 徽章、模拟应用指标数值（配 `tabular-nums`）、用户头像 `text-[11px] font-bold` |
| `text-[9.5px] font-medium tabular-nums` | 涨跌百分比（内联红/绿色）、模拟表格 sm 以下字号、分段控件 |
| `text-[10px] uppercase tracking-wider` | 侧栏分组、表格基准字号、图例色块标签 |

---

## 三、组件视觉规则表

### 3.1 落地页组件（`/tmp/landing.css`）

| 类 | 规则 |
|---|---|
| `body.theme-brutal` | `background:var(--nb-cream); color:var(--nb-ink); background-image:radial-gradient(#11111121 1px,#0000 1.3px); background-size:22px 22px` |
| `.nb-btn` | `border:2px solid var(--nb-ink); background:var(--nb-yellow); height:50px; color:var(--nb-ink); box-shadow:4px 4px 0 var(--nb-ink); border-radius:12px; gap:10px; padding:0 22px; font-size:15px; font-weight:700; display:inline-flex; transition:transform .12s, box-shadow .12s` |
| `.nb-btn:hover` | `box-shadow:6px 6px 0; transform:translate(-2px,-2px)`；`:active` 为 `box-shadow:0; transform:translate(4px,4px)` |
| `.nb-btn-sm` | `height:38px; box-shadow:3px 3px 0; border-radius:999px; gap:8px; padding:0 14px; font-size:14px`；hover 阴影 5px |
| `.nb-tag` | `border:2px solid var(--nb-ink); background:var(--nb-yellow); font-family:var(--font-mono); letter-spacing:.08em; text-transform:uppercase; box-shadow:2px 2px 0; border-radius:999px; gap:8px; padding:5px 12px; font-size:12px; font-weight:700; display:inline-flex` |
| `.nb-highlight` | `background:var(--nb-yellow); border:3px solid var(--nb-ink); box-shadow:5px 5px 0; box-decoration-break:clone; border-radius:14px; padding:0 .14em`；≥768px 追加 `display:inline-block; transform:rotate(-1.5deg)` |
| `.nb-card` | `background:var(--nb-paper); border:2px solid var(--nb-ink); box-shadow:5px 5px 0; border-radius:16px` |
| `.nb-lift` | `transform:rotate(var(--r,0deg)); transition:transform .14s, box-shadow .14s`；hover 时 `box-shadow:8px 8px 0; transform:rotate(0) translate(-3px,-3px)` |
| `.nb-panel` | `border:2px solid var(--nb-ink); background:transparent` |
| `.nb-ctl` | `border:1.5px solid var(--nb-ink); background:transparent` |
| `.nb-seg` / `.nb-seg-active` | 外框 `box-shadow:inset 0 0 0 1.5px var(--nb-ink)`；选中项 `background:var(--nb-yellow); color:var(--nb-ink)` |
| `.nb-nav-scrolled` | `background:var(--nb-cream); border-bottom:2px solid var(--nb-ink)`（scrollY>20 时 JS 添加） |
| `.nb-marquee-track` | `width:max-content; animation:36s linear infinite nb-marquee; display:flex`；`@keyframes nb-marquee { to { transform:translate(-50%) } }`；reduced-motion 时停 |
| 焦点环 | `a:focus-visible, button:focus-visible { outline:3px solid var(--nb-blue); outline-offset:3px }` |
| 滚动条 | 宽高 6px，thumb `background:#00000026; border-radius:10px`，hover `#0000004d` |

卡片配色节奏：
- 原则卡：`nb-card nb-lift p-7 sm:p-8`，背景依次 `--nb-yellow (--r:-1deg)` / `--nb-pink (--r:0.8deg)` / `--nb-green (--r:-0.6deg)`，序号用 `font-mono font-bold text-nb-ink`。
- 20 张功能卡：`nb-card nb-lift p-6`，slug 徽章背景严格按 `yellow → blue（白字） → pink → green` 四色循环。

### 3.2 应用组件（`/tmp/fuckseo.css` + `/tmp/fuckseo_app.js`）

应用 CSS 只保留 4 个主题变量：`--nb-ink:#111111`（dark:#ececec）、`--nb-ink-rgb:17 17 17`（dark:236 236 236）、`--nb-paper:#fff`（dark:#121212）、`--nb-yellow:#ffd60a`；另有 `--chart-axis:0 0% 60%`（dark 50%）、`--chart-impressions:#9333ea`（dark:#b37cf7）。蓝/粉/绿在落地页侧定义，应用 JS 里直接使用落地页色值字面量（如 `#ffd60a`）。

| 组件 | 类 / 规则 |
|---|---|
| 画布与容器 | `.nb-canvas { background:var(--nb-paper) }`；`.nb-shell { background:var(--nb-paper); border-right:2px solid var(--nb-ink) }`；`.nb-panel { background:transparent; border:2px solid var(--nb-ink) }`；`.nb-ctl { background:transparent; border:1.5px solid var(--nb-ink) }` |
| 主按钮（JS `Button` default） | `bg-[#ffd60a] text-[#111] font-semibold border-2 border-ink shadow-[3px_3px_0_0_var(--nb-ink)] hover:-translate-x-px hover:-translate-y-px hover:shadow-[4px_4px_0_0_var(--nb-ink)] active:translate-x-[3px] active:translate-y-[3px] active:shadow-none` |
| 按钮变体 | outline：`border-[1.5px] border-ink bg-transparent hover:bg-ink/5`；secondary：黄底 1.5px 边框、hover `bg-[#ffd60a]/90`；ghost：`hover:bg-ink/5 hover:text-accent-foreground`；destructive：`bg-destructive` |
| CSS 主按钮 | `.nb-btn-primary { background:var(--nb-yellow); color:#111; border:1.5px solid var(--nb-ink); box-shadow:2px 2px 0; font-weight:600 }`；hover 3px+位移，active 0 阴影+2px 位移 |
| Popover | `.nb-pop { background:var(--nb-paper); border:2px solid var(--nb-ink); box-shadow:4px 4px 0 var(--nb-ink) }`；JS 中配 `rounded-lg px-3 py-2 text-xs`（图表 tooltip）或 `absolute right-2 top-11 w-64 rounded-xl p-2.5 z-30 text-xs`（菜单） |
| 分段控件 | `.nb-seg { background:transparent; box-shadow:inset 0 0 0 1.5px var(--nb-ink) }`；`.nb-seg-active { background:var(--nb-yellow); color:#111; box-shadow:inset 0 0 0 1.5px var(--nb-ink) }`；dark 下 active 内框固定 `#111`；触屏 `min-height/min-width:40px` |
| 导航选中 | `.nb-nav-active { background:var(--nb-yellow); color:#111; box-shadow:inset 0 0 0 2px var(--nb-ink) }` |
| 复选框 | `.nb-check` 18×18、2px 边框、圆角 5px；选中黄底 + SVG 勾（stroke #111, 2.4px）；半选黄底 + 横线；hover `bg rgb(var(--nb-ink-rgb)/.05)` |
| 表格行 hover | 落地页预览：`tr { border-bottom:1px solid hsl(var(--border)/.5); transition:background-color .15s ease }`，hover `background:hsl(var(--muted)/.3)`；应用 CSS `tr { transition:background-color .15s ease }`，hover 变体含 `hover:bg-muted/30`、`hover:bg-ink/5`、`hover:bg-ink/10`、`hover:bg-muted/40|50`、`hover:bg-black/5`；表头 `border-b border-border` |
| 徽章 | 更新提醒/未读数：`absolute -top-2.5 right-3 px-1.5 rounded-full bg-[#ef4444] border-[1.5px] border-ink text-xs font-bold text-white`；changelog 未读圆标 `min-w-[20px] h-5 px-1.5 rounded-full bg-[#ffd60a] border-[1.5px] border-ink nb-yellow-edge text-xs font-bold text-[#111] tabular-nums` |
| 提示气泡（nudge） | `bg-[#ffd60a] text-[#111] border-2 border-ink rounded-lg shadow-[3px_3px_0_0_var(--nb-ink)] animate-nudge pl-3 pr-7 py-2 text-[12px] font-semibold leading-snug text-left`，带 CSS 三角箭头（`border-x-[8px] border-x-transparent` + `border-t-[8px] border-t-ink`） |
| 标签 chip | `max-w-[140px] truncate px-2 py-0.5 rounded-md border border-border bg-muted/60 text-[11px] font-medium text-foreground/85 hover:border-ink hover:bg-[#ffd60a] hover:text-[#111]` |
| 卡片选中 | `ring-2 ring-blue-500`；未选中 hover `-translate-x-px -translate-y-px shadow-[4px_4px_0_0_var(--nb-ink)]`；卡片本体 `border-2 border-ink rounded-xl` |
| 加载态 | `.nb-dim.is-loading>:not(.nb-panel), .nb-dim.is-loading>.nb-panel>* { opacity:.6; transition:opacity .4s ease-in-out .25s }`；骨架屏 `h-full rounded bg-ink/5 animate-pulse` |
| 焦点 | `:focus-visible { outline:2px solid var(--nb-ink); outline-offset:2px }`；`tr/th:focus-visible` 用 -2px offset |
| 触屏适配 | `@media (pointer:coarse) { .nb-tap,.nb-seg>button { min-height:40px; min-width:40px } }`；隐藏操作按钮在触屏强制 opacity:.6 |
| 图表文本 | `.topic-graph text { fill:var(--nb-ink); font-family:inherit }`；节点 rect `fill:var(--nb-paper); stroke:var(--nb-ink)`；选中节点黄底 `#111` 描边；depth-2 描边 30% 透明度 |
| 数字缩写 | `ze()`：`>=1e6 → (x/1e6).toFixed(1)+"M"`（去 .0）；`>=1e3 → k`；否则原值 |

### 3.3 涨跌颜色与 ▲▼ 用法（全站统一口径）

| 语义 | 类 / 色值 | 符号与格式 |
|---|---|---|
| 上涨（有意向性的增长） | `text-emerald-600` = rgb(5 150 105) = #059669；dark `text-emerald-400` = #34d399 | `▲` + 绝对值 + `%`（如 `▲233%`），`text-xs font-medium` |
| 下跌 | `text-red-500` = rgb(239 68 68) = #ef4444；dark `text-red-400` = #f87171 | `▼` + 绝对值 + `%`（如 `▼61%`） |
| 零变化 | `text-muted-foreground` | 仅数字 + 单位，不加箭头 |
| 空值 / 上期为 0 | `text-muted-foreground/50`（`fu` 组件）或 `text-muted-foreground/60`（`ht` 组件） | `—` |
| 差值徽标（对比视图） | 正：`bg-emerald-50 text-emerald-700`，dark `bg-emerald-500/15 text-emerald-400`；负：`bg-red-50 text-red-600`，dark `bg-red-500/15 text-red-400` | `+` / `-` + 缩写数字，`text-[11px] font-semibold px-1 rounded tabular-nums` |
| 落地页模拟表格 | `text-emerald-600` = #059669（16 进制写法也有 `#00995e` 用于对比表 ●）；`text-red-500` = #ef4444 | ▲/▼，字号 10–11px |

注：changelog 明确「绿 ▲、红 ▼；上期为 0 显示 —；排名与 CTR 保留一位小数」。

### 3.4 图表配色表

| 系列 | 颜色 | 线型 / 样式 |
|---|---|---|
| 点击 Clicks | `#4285f4`（Google 蓝） | 本期实线 `strokeWidth:1.5`，填充线性渐变 `#4285f4` 18%→0%；activeDot `r:3, fill:#4285f4, stroke:var(--nb-paper)` |
| 点击（上期） | `#93c5fd` | 虚线 `strokeWidth:1, strokeDasharray:"3 3"`，无填充、无点 |
| 展示 Impressions | `var(--chart-impressions)` = `#9333ea`（dark `#b37cf7`） | 本期实线 `strokeWidth:1.5`，无填充；activeDot `r:3, fill:#9333ea, stroke:var(--nb-paper)` |
| 展示（上期） | `#c4b5fd` | 虚线 `strokeWidth:1, dasharray:"3 3"` |
| CTR | `#f59e0b`（amber-500） | 图例 `bu.ctr.color` |
| 排名 Position | `#22c55e`（green-500） | 图例 `bu.position.color` |
| 坐标轴 / 网格 | `hsl(var(--chart-axis))` = 灰 60%（dark 50%）；落地页 SVG 网格 `#e5e5e5` 0.5px，刻度文字 `#a3a3a3` font-size 6–7 | 落地页 x 轴日期 `MM/DD`（如 02/05），JS `uu()` 同格式 |
| Tooltip 准线 | `#a1a1aa`，`strokeWidth:1` | 两日期对比 tooltip 中上期日期用 `border-bottom:2px dashed #a1a1aa` |
| 查询统计堆叠区 | 1-3 `#fbbf24`、4-10 `#2563eb`、11-20 `#60a5fa`、21+ `#bfdbfe` | 每层填充 `linearGradient` 顶 0.8 底 0.3 透明度，描边同色 0.5px |
| Google 更新蓝色区域（落地页预览） | 矩形 `fill:#4285f4, opacity:.07`，位置 x=215 宽 117 | 竖线 `stroke:#6b7280; stroke-width:.8; stroke-dasharray:2.5 2.5`；起点 Google G 图标（#EA4335/#4285F4/#FBBC05/#34A853） |
| Google 更新区域（应用） | `<ReferenceArea x1=update_start x2=update_end fill="var(--nb-yellow)" fillOpacity:.18 stroke="none">`；起点竖线 `stroke:var(--nb-ink), strokeOpacity:.28, dasharray:"3 3"`，终点 `.25` | 起点标注圆 `r:6.5, fill:var(--nb-paper), stroke:var(--nb-ink), strokeWidth:1.3`，内含缩放到 0.2083 的 Google 四色 G 图标 |
| 笔记 N 标记 | 圆 `cx:0, cy:10, r:8, fill:var(--nb-paper), stroke:var(--nb-ink), strokeWidth:1.5`；文字 `N`：`font-size:11, font-weight:700, fill:#ef4444, text-anchor:middle` | `data-note-marker`，`transform:translate(x,0)`，`cursor:pointer`；点击打开浮层预览并跳 14 天前后对比 |
| 更新标记 | 同尺寸圆 + 缩放 0.2083 的四色 Google 图标 | `data-google-update-marker`；有 url 时点击新开窗口 |
| 图表入场动画 | `Ae=700` ms，`animationEasing:"ease-in-out"`；落地页 path 为 `stroke-dashoffset 1.5s ease-out`（点击）、延迟 .2s（展示）、opacity 1.5s（上期） | prefers-reduced-motion 时跳过 |

### 3.5 其他应用布局数值（便于复刻密度）

| 项 | 值 |
|---|---|
| 侧栏宽度 | JS `w-60`（240px）；落地页模拟 `w-56`（224px） |
| 导航项 | `flex items-center w-full px-3 py-2 rounded-lg text-[13px] font-semibold transition-colors`，图标 `w-[18px] h-[18px] strokeWidth:1.75`；未选中 `text-muted-foreground hover:bg-ink/5 hover:text-foreground`，图标 `text-muted-foreground/60`；选中 `nb-nav-active` + 图标 `text-[#111]` |
| 站点卡 | `flex flex-col h-full rounded-xl border-2 border-ink`，内部 `px-4 pt-4`、`px-4 pb-4 h-28` 图表区 |
| 常用字号分布 | 应用：`text-xs` 12px / `text-sm` 14px / `text-[11px]` / `text-[12px]` / `text-[13px]`；落地页模拟 UI 更密：9 / 9.5 / 10 / 10.5 / 11 / 12 / 13px |
| 常用圆角 | 6px（slug 徽章）、8px（面板/tooltip）、10px（CTA 大容器 28px）、12px（落地页按钮）、14px（nb-highlight）、16px（nb-card）、999px（pill/tag/sm 按钮） |
| 阴影位移 | 2px（nb-tag / nb-btn-primary）、3px（按钮 / nudge）、4px（落地页 nb-btn、nb-pop）、5px（nb-card / nb-highlight）、8px（nb-lift hover / 表格卡 hover）、10px（CTA 容器） |

---

## 四、复刻时的最少裁剪清单

若只做一个可交付的主题层，优先实现：

1. 主题变量 + 点阵背景 + Inter/JetBrains Mono 双字体栈。
2. 排版刻度：H1 clamp(44,8vw,104)/1.02/-.045em；H2 clamp(32,4.6vw,56)/1.05/-.035em；卡片标题 24 与 19；正文 15.5 与 14.5；mono 标签 12px/.08em/uppercase。
3. 六个核心类：`.nb-btn`（含 sm）、`.nb-tag`、`.nb-highlight`、`.nb-card`（含 `.nb-lift`）、`.nb-panel`、`.nb-seg/.nb-seg-active`；应用侧再加 `.nb-pop`、`.nb-btn-primary`、`.nb-ctl`、`.nb-nav-active`、`.nb-check`。
4. 涨跌与图表色：#059669 ▲ / #ef4444 ▼；点击 #4285f4、展示 #9333ea、CTR #f59e0b、排名 #22c55e；上期线 #93c5fd / #c4b5fd 虚线；Google 更新黄区 18% + 虚线边界；笔记 N 红字圆标。
5. 文案直接使用上表逐字稿，注意 20 张功能卡与 7 项滚动字幕的循环配色、以及「28-tool MCP / 28 个 MCP 工具」在对比矩阵与 changelog 中偶有 25-tool 旧文案残留（以 28 为准）。
