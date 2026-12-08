# fuckseo.io 产品与技术解析（穷尽版）

> 调研日期：2026-11-29。资料来源：已登录的 Chrome 标签页（账号 songyang121718@gmail.com，站点 uaevape.store）逐个模块实测 + 官方帮助中心 28 篇中英双语文章逐字提取 + 前端 bundle `index-DrfJh3__.js`（381,050 B）与 CSS `index-CjiEx0ee.css`（77,600 B）静态分析 + bundle 内嵌 234 条 changelog 数据 + GitHub API。目标是"读者能据此复刻产品行为"：每一条都给出页面原文、参数名、数字、端点或错误文案。

## 目录

- [1. 结论先行](#1-结论先行)
- [2. 抓取方法与证据分级](#2-抓取方法与证据分级)
- [3. 产品信息架构与导航](#3-产品信息架构与导航)
- [4. 帮助中心 28 篇逐篇要点](#4-帮助中心-28-篇逐篇要点)
- [5. 前端 bundle 提取：API 端点全表](#5-前端-bundle-提取api-端点全表)
- [6. 前端 bundle 提取：参数、默认值、缓存、错误](#6-前端-bundle-提取参数默认值缓存错误)
- [7. 各功能页穷尽细节](#7-各功能页穷尽细节)
- [8. 筛选系统完全语义](#8-筛选系统完全语义)
- [9. MCP 服务与 28 工具逐项参数](#9-mcp-服务与-28-工具逐项参数)
- [10. 数据口径、边界与限制总表](#10-数据口径边界与限制总表)
- [11. 浏览器插件 GSC Analytics](#11-浏览器插件-gsc-analytics)
- [12. 更新日志：234 条功能演进全表](#12-更新日志234-条功能演进全表)
- [13. CSS 与 UI 行为](#13-css-与-ui-行为)
- [14. 技术栈与架构推断](#14-技术栈与架构推断)
- [15. 对 go_seo 的借鉴清单](#15-对-go_seo-的借鉴清单)
- [16. 未解问题与后续验证](#16-未解问题与后续验证)

---

## 1. 结论先行

1. **没有开源代码**。仓库搜索 `fuckseo.io` 为 0 结果；作者 GitHub 账号 `tod-zhang` 的公开仓库中无本站源码，只有存放 changelog 截图的 `tod-zhang/fuckseo-assets`（bundle 里出现 66 个 `raw.githubusercontent.com/tod-zhang/fuckseo-assets/main/changelog/*.png` 引用，33 个条目 × 中英两版）。同名的 `k1995/fuckseo` 是 Google 搜索结果过滤 userscript，与本站无关。
2. 产品本质是 **Google Search Console（GSC）数据增强面板**：自身**不存 GSC 数据**，用用户自己的 Google OAuth 实时读 API；服务端按"用户 + 站点 + 设置"缓存到当天结束（北京时间），浏览器用 IndexedDB `gsc_cache` + 内存 Map 缓存约 1 小时。
3. 三大差异化：① **波动贡献拆解**（本地计算 Top5 涨跌归因，零额外 API 调用）；② **MCP 服务 28 个工具 + 7 个提示词模板**，把产品开放给 Claude/Codex；③ **多引擎只读接入**（Bing Webmaster、Yandex Webmaster）+ 索引情况检查器（Google URL Inspection API，结果只存浏览器当日）。
4. 商业模式：免费版 + Team/Enterprise（帮助页明确"免费版只能加 1 个自定义连接器，Team/Enterprise 由管理员添加"）。帮助页页脚联系方式：微信 18858072182 / zmd88259886@gmail.com；系统设置"反馈与交流"卡片：微信 xiaxiaseo / hello@fuckseo.io；站外联系站 t2seo.com。
5. 技术栈：React + Vite SPA（主 bundle 单包 381 KB，另有 `ChangelogTab-bBqz3-a7.js` 等懒加载 chunk）、Framer Motion 动画、Recharts 风格 SVG 图表、Cloudflare 托管（`POST /cdn-cgi/rum`、Cloudflare Email Protection、GA4 id `G-3LE3KLX4Z6`）、Astro 静态帮助中心（`/_astro/ToolLayout.CeqlFiqd.css`）。后端所有接口同源 `/api/*`，具体语言/DB 无法确证。
6. **静态资源版本锁定**：主 JS `/assets/index-DrfJh3__.js`、主 CSS `/assets/index-CjiEx0ee.css`；帮助中心布局 CSS `/_astro/ToolLayout.CeqlFiqd.css`，字体 `/_astro/inter-latin-wght-normal.Dx4kXJAl.woff2`。

## 2. 抓取方法与证据分级

| 证据级别 | 来源 | 方法 | 用途 |
|---|---|---|---|
| A（原文） | 帮助中心 28 页 | `curl https://fuckseo.io/help/<slug>/`，Astro SSR 的 `<article>` 中提取中英双语文案（共约 18 万字符） | 功能语义、边界、口径 |
| A（原文） | bundle 内嵌 i18n 字典 969 条 | 正则解析 `"app.xxx":{en:"…",zh:"…"}` | 按钮、错误、空状态、提示的完整枚举 |
| A（原文） | bundle 内嵌 changelog 234 条 | 解析 `./entries/<date>-<slug>.ts` import map + 条目对象 | 功能演进时间线 |
| A（代码事实） | bundle API wrapper 区 | 逐个展开 `/api/` 的 76 处出现 | 端点、参数名、默认值、序列化方式 |
| B（实测） | 已登录 Chrome | 逐页点击、读 DOM；索引页实测 129 URL、61 索引 / 68 未索引 | 真实数据与 UI 状态 |
| C（推断） | CSS / 响应结构 | 类名、颜色变量、错误格式 | 视觉与架构判断 |

抓取命令清单（便于复现）：

```bash
curl -sS https://fuckseo.io/sitemap-0.xml                       # 28 个 loc
curl -sS https://fuckseo.io/assets/index-DrfJh3__.js -o bundle.js
curl -sS https://fuckseo.io/assets/index-CjiEx0ee.css -o bundle.css
# 每篇帮助页 curl 后取 <article>…</article>，剥离标签与 HTML 实体即为中英双语全文
```

## 3. 产品信息架构与导航

### 3.1 站点首页（未进入具体资源时）

登录后首页列出 Google 账号可访问的所有 Search Console 资源，顺序与 Google 返回一致。每张卡片覆盖**最近 13 周**：

- 总点击、总展示，各带与再往前 13 周相比的变化（上期 0 显示 `—`）；changelog 2026-10-08 起卡片同时展示展示量。
- 蓝线 = 每日点击，紫线 = 每日展示，各用独立纵轴；浅色虚线 = 前 13 周，往前平移 **91 天**，使星期几对齐；悬停显示两个周期同日的点击与展示。
- 卡片滚动进入视口时才加载（bundle 使用 IntersectionObserver）；i18n 显示 `已汇总 {loaded} / {total} 个站点 · 近 13 周（滚动加载更多）`。
- 搜索框支持域名或标签名片段，Mac `⌘K` / 其他 `Ctrl K` 聚焦；只剩一个匹配时按回车直接打开（bundle 逻辑：`(m.metaKey||m.ctrlKey)&&m.key.toLowerCase()==="k"`）。
- 站点卡片右上角标签图标：每站最多 **10** 个标签，标签名经 `Xe()` 规范化——`replace(/\s+/g," ").trim().slice(0,32)`（常量 `$t=10`、`qt=32`）；支持弹层内新建、勾选、重命名、删除（跨全站删除需二次确认 `Delete?`），保存账号云端。首页按任意标签或 `未分组` 筛选；全盘汇总条、排序（默认 / 涨幅 / 跌幅 / 提醒）、Google 更新对比都按当前标签重算。
- 卡片悬停出现图钉：置顶站点排在最前，取消置顶恢复原顺序；置顶保存账号，跨设备同步。
- 首页顶部"对比 Google 更新"：近 16 个月内任意一次**已完成**的 Google 排名更新，全盘与各站一次性对比更新前后最多 **14 天**（跳过 rollout 推送期），卡片曲线标出推送区间；可按涨幅 / 跌幅排序，点卡片直接以"更新前后对比"视图进入该站。i18n 原文：`Portfolio before vs. after "{name}" ({days}d each)` / `After {after} vs. before {before} (rollout skipped)`。
- 空状态：`No Search Console sites yet` / `还没有 Search Console 站点`，提示先在 GSC 添加并验证网站再刷新。

### 3.2 站内侧边栏（实测 DOM 顺序）

| 分组 | 页面 | `tab=` 值 / 主 API |
|---|---|---|
| — | 仪表盘 | 默认，`/api/dashboard`、`/api/daily-chart`、`/api/query-counting` |
| 页面 | 内容衰退 | `content_decay`，`/api/decay-map` |
| 页面 | 新晋页面 | `new_pages`，`/api/new-pages` |
| 关键词 | 排名追踪 | `rank_tracking`，`/api/rank-tracking`、`/api/rank-tracking/search`、`/api/rank-tracking/keywords` |
| 关键词 | 排名机会 | `striking`，`/api/striking-distance` |
| 关键词 | 蚕食检测 | `cannibal`，`/api/cannibalization` |
| 关键词 | 主题图谱 | `topic_graph`，直接请求 Wikipedia |
| 关键词 | 对比词图谱 | `versus_graph`，经服务端转发 Google 联想 |
| 分组 | 语言分析 | `url_grouping`，`/api/url-grouping`、`/api/url-grouping/diagnostics` |
| 分组 | 分组趋势 | `preset_trends`，`/api/user/regex-presets`、`/api/page-groups/config`、`/api/directory-tree`、`/api/daily-chart` |
| 分组 | 主题分组 | `topic_clusters`，`/api/topic-clusters`、`/api/topic-clusters/config` |
| 必应 | 搜索表现 / 关键词搜索量 / 抓取统计 | `bing_*`，`/api/bing/search`、`/api/bing/keyword`、`/api/bing/keyword-suggestions`、`/api/bing/crawl`、`/api/bing/sitemaps`、`/api/bing/detail` |
| Yandex | 索引与诊断 / 外链 | `/api/yandex/indexing`、`/api/yandex/diagnostics`、`/api/yandex/links`（经 `Ce()` wrapper） |
| 工具 | 索引情况 | 无 `tab` 或 `indexing`，`/api/indexing/*` |
| 工具 | 导出数据 | `export`，`/api/export` |
| 工具 | 变更笔记 | `notes`，`/api/notes*` |
| 工具 | 网站迁移 | `migration`，`/api/migration` |
| 账号菜单 | 系统设置 / 更新日志 / 帮助中心 / 联系我们 / 隐私模式 / 添加账号 / 退出登录 | `tab=settings_general` / `tab=changelog`；`/api/usage-stats`（实测 404） |

侧边栏当前项目高亮；切换站点时停留当前页面但清空筛选；浏览器返回键先关闭菜单 / 详情面板而非离开站点；触屏设备编辑类按钮常显；键盘 Tab 聚焦显示黑框，表格行可 Tab 选中后回车 / 空格打开详情，可排序表头回车排序。

### 3.3 顶栏通用控件

站点切换（`⌘K`/`Ctrl K` 模糊搜索，显示标签，跨站保持当前页）、分享、筛选、日期。日期范围与搜索类型在站内各页之间保持；预设日期存浏览器 `gsc_period_days`，自定义日期不持久化；URL query 带 `site=`、`tab=`、`days=`、`update=` 等参数，分享链接打开时按分享人选择的界面语言而不是打开者浏览器语言。

### 3.4 账号菜单细节（帮助页原文）

- 上半：系统设置、更新日志、帮助中心（新标签页打开）、联系我们；首页菜单没有系统设置；有未看过的新功能时用户名旁显示条数。
- 隐私模式：截图 / 演示开关，模糊站点域名与图标、页面 URL、查询词、姓名邮箱、站点标签与笔记；点击、展示、排名、CTR 与图表照常显示，操作照常可用；开关存浏览器（刷新 / 登出后仍开），复制文本仍是原文；开启时用户名旁显示划掉的眼睛。
- 下半：添加账号（同一浏览器最多 5 个 Google 账号，账号间站点 / 笔记 / 预设 / 追踪词各自独立）、账号列表切换、退出全部账号。

### 3.5 系统设置（帮助页 + i18n 原文）

| 卡片 | 内容 |
|---|---|
| 语言 | English / 简体中文；存账号，跨浏览器生效（`POST /api/user/language`，`GET` 回读） |
| 外观 | 浅色 / 深色 / 跟随系统；只存当前浏览器（`localStorage` key 见 §6.3） |
| MCP 服务 | 三种客户端接入步骤（命令可复制）、已连接应用列表 + 授权日期 + 断开 |
| 已分享的链接 | 所有站点未过期链接：互动链接（可复制、撤销）、快照链接（只能撤销；密钥只在 URL `#` 后，服务器未保存所以无法再次复制） |
| 浏览器插件 | 去 Chrome Web Store 安装 GSC Analytics；手机上不显示 |
| Bing Webmaster Tools / Yandex Webmaster | 只读连接 / 断开；连接后显示日期与该账号站点数 |
| 反馈与交流 | 微信 xiaxiaseo、邮箱 hello@fuckseo.io，均可一键复制 |

---

## 4. 帮助中心 28 篇逐篇要点

以下按帮助中心导航顺序逐篇给出**完整正文要点**（中文版为准，涉及英文差异处注明）。所有文章是中英双语同一篇，按钮 `Switch language / 切换语言` 切换，语言选择写 `localStorage.gsc_app_lang`；每篇都标注 Last updated 日期。首页导航分组：Getting started / Dashboard / Pages / Keywords / Segments / Bing / Yandex / Tools / Sharing, AI and data。

### 4.1 Getting started 快速上手（更新于 2026-10-17）

- 产品定位原文：实时读 GSC 数据，"按具体问题整理成一个个页面"；无需安装，只需 Google 账号，也可在系统设置连接 Bing / Yandex。
- 登录：点 Login 选 Google 账号 → Google 请求"查看 Search Console 数据 + 姓名邮箱"权限；**Search Console 权限必须勾选**，否则登录停在"请重新登录"页。权限只读，不能改 GSC 任何东西。登录状态 30 天，每次使用续期；登录期间打开域名直达应用。
- 站点卡片、标签、置顶、Google 更新对比等见 §3.1。
- 打开站点后侧边栏列表见 §3.2；**只有打开某页才向对应引擎读数据**；Bing/Yandex 页需先在设置连接。
- 账号菜单、隐私模式、多账号、系统设置见 §3.4 / §3.5。
- "你的数据"原文：数据库不存 GSC 数据；存的是 Google 授权、可选的 Bing/Yandex 授权（加密）、排名追踪关键词、笔记、分享链接、设置；详见隐私政策。

### 4.2 Dashboard 仪表盘（更新于 2026-10-09）

**（1）顶栏**：站点切换（切站后停留同页、清筛选）、分享、预设、筛选、日期菜单；日期范围与搜索类型跨页保持。

**（2）日期 / 对比 / 搜索类型**：天 1/7/28；月 3/6/12/16 = 90/180/365/480 天；自定义起止（最早 480 天前）。预设截止到 Google 最终数据最新日。默认 28 天；预设日期记浏览器，自定义不记。对比周期四种：上一周期（紧邻同天数）、同比（52 周前，≤116 天）、自定义（任意两段，可长可短）、关闭。对比段起点早于结束日往前 480 天则不对比（例如 12 个月的上一周期）。搜索类型 Web/Image/Video/News/Discover；Discover 隐藏查询词、排名、设备，查询词与设备筛选不生效。

**（3）主图表**：汇总点击 / 展示 / CTR / 排名，CTR = 总点击÷总展示，排名按展示加权；变化：点击 / 展示 / CTR 百分比，排名名次差；绿 ▲ 变好；悬停看上期值，上期 0 显示 `—`。右侧按钮开关四条曲线；实线本期、浅色虚线对比期按天对齐，图例写两段日期。`N` + 虚竖线 = 变更笔记（点开笔记或对比前后最多 14 天；电脑点任意一天弹快捷卡片：对比前后最多 14 天，跳过基准日、临近最新数据时对称缩窗；或为那天记笔记）；浅蓝带 `G` = Google 排名更新（悬停看名称与起止日期，点击打开官方页）。

**（4）波动贡献拆解**：开启对比后出现；直接基于已加载对比表在浏览器本地计算，**无额外 API 请求**；维度 页面 / 查询词 / 国家 / 设备（Discover 下仅页面、国家），指标 点击 / 展示；左右并排 Top5 跌幅 / Top5 涨幅，各显示前后值、净变化、占已载入同向总变化比例；点页面 / 查询词行开详情，点国家 / 设备行筛选整页，`在下方看全部下降 / 上升` 联动下方表格的维度、筛选、排序；可收起；进入 Google 更新或笔记对比时自动展开。实测文案：`前 5 个下跌项合计 -7（占已载入同向总跌幅 88%）· 前 3 个上涨项合计 +3`。

**（5）查询统计**：按天统计"有展示的查询词数"，按当天平均排名分 1-3 / 4-10 / 11-20 / 21+ 堆叠；平均 3.4 计入 4-10；默认只显前三段，点 `21+` 加入；点区间隐藏 / 显示；纵轴按显示段缩放，顶线为合计。**不对比、不受顶栏筛选影响**。`匿名查询` 视图：下层为 Google 列出的查询词点击，上层 = 当天总点击 − 各列出查询词点击之和；右上角显示所选范围内匿名点击 / 展示及占比。原因：Google 隐私过滤极低频查询；行数上限（每 30 天 50,000 行）导致未拉取长尾也算匿名；此时**只显示点击**，因为缺失行多为无点击词，展示会明显虚高。

**（6）明细表**：查询词 / 页面 / 国家 / 设备；列点击、展示、CTR、排名（CTR 无变化，其余带对比变化）；查询词与页面取每期点击 Top500，滚动加载；国家 Top20。有对比时第二组按钮：上升 / 下降 / 新增 / 丢失 / 保留（不在某期 Top500 的行该期按 0 点击）；国家、设备只有 全部 / 上升 / 下降。排序：点列头按点击降序（默认）→ 变好最多 → 变差最多（CTR 只正反切换）；点国家 / 设备行筛选整页。导出 CSV（手机不显示）：每张表最多 25,000 行，带当前日期 / 对比 / 筛选；查询词或页面下导出的文件同时含查询词和页面两张表。

**（7）详情面板**：点查询词 / 页面右侧滑出。查询词有 `加入排名追踪`；页面有 `检查收录`、`记一条笔记`、`打开页面`。四卡片（展示、点击、排名、CTR）显示本期合计与对比绝对变化（CTR 为百分点），点卡片切换按天趋势。页面面板列出适用笔记；连了 Bing/Yandex 时异步加载"其他搜索引擎"：Bing 点击 / 展示 / 平均排名 / 抓取状态码与日期 / 热门查询词；Yandex 样本内入站外链数与近期收录事件。底部最多 100 条关联查询词 / 页面（按展示）。面板沿用日期 / 搜索类型 / 对比，但**不受筛选影响**。页面汇总含匿名查询，可能大于列出的查询词之和；面板中明确写出匿名点击 / 展示及占比；页面查询词 > 25,000 时只显示点击。查询词面板没有匿名行：一次搜索给每个出现的页面各算一次，不能相减。

### 4.3 Filters and presets 筛选和预设（更新于 2026-11-27）

完整内容见 §8。

### 4.4 Decay Map 内容衰退（更新于 2026-10-09）

- 12 个自然月热图，表头按年份分组；最后一列 = 最后完整月（最终数据覆盖到月底的那个月）；月初仍停在再往前一个月。顶栏日期范围**不影响**这 12 个月，只决定详情面板周期；筛选、预设、搜索类型生效。
- 点击 / 展示切换：单元格、总计列、CSV 都跟随；点击蓝色、展示紫色。
- 数字 ≥1,000 缩写为 1.5k / 69k / 1.2M，悬停看准确值。
- 着色：每格与**该页面自己的月均值**相比（从首次有展示的月份起，取有数据月份平均）；六档：<0.4×、0.4–0.7×、0.7–1×、1–1.3×、1.3–2×、≥2×；每行自比，深浅不代表绝对量。
- 空格 = 真实 0（此前月份有展示，本月无点击 / 无展示）；`—` = 当时还没有展示（首次展示月之前每格都是 `—`，悬停 `这个月还没有展示`）；首月按展示判定，即使点击视图也如此。
- 行按 12 月总计降序，**顺序不可改**；每次滚动加载 50 行；总计列不着色，全期无展示显示 `—`。
- sitemap 匹配规则：有提交 sitemap 时，列表以其 URL 为准——有数据但不在 sitemap 中的页面不显示；sitemap 中 12 月无展示的 URL 追加在最后整行 `—`；站点同时有主 sitemap 时，/fr/、/de/ 等语言目录 sitemap 不采用；无 sitemap 或读取失败时列出所有有数据的页面。网域资源显示主机名 + 路径，网址前缀资源只显示路径。
- 某月页面 >100,000：只取点击 Top100,000，该月表头加 `*`，表格上方提示"显示为 0 的页面可能只是没进前 10 万"。
- 点行开详情面板（用顶栏日期范围而非 12 个月）：四指标 + 对比 + 按天趋势（默认显示热图所选指标）+ 笔记 + 排名查询词 + 检查收录 / 记笔记 / 打开页面。
- 导出 CSV：全部页面（含未滚动到的行）、完整 URL + 每月一列（YYYY-MM）+ 总计；首次展示前的月份导出为 0；手机不显示按钮。

### 4.5 New Pages 新晋页面（更新于 2026-10-10）

- 定义：周期内有展示、且其前 **365 天**基准期内完全没有展示的页面。周期取顶栏日期，最长 **180 天**（选更长则取最后 180 天）；GSC 仅约 16 个月数据，180 天周期时基准期实际约 10 个月。
- 排除：URL 含 `#` 的锚点链接；语言版本页面（/fr/、/pt-br/，网域资源下 fr.example.com；识别同语言分析；`/en/` 也算语言）；资源本身是语言目录时不排除。
- 最多列 **500** 个新页面，取展示最多者。筛选 / 预设与搜索类型对周期和基准期同样生效。bundle 中的边界提示：`基准期页面超过 10 万个上限，部分老页面可能被误判为新晋页面`；`每日数据超过 15 万行上限，低流量页面的早期数据可能缺失，首次展示日期可能偏晚`。
- 列：页面（网域资源带主机名）、首次展示、展示、点击（从首次展示到周期末合计）、排名（展示加权，无则 `—`，Discover 隐藏）、展示趋势（近 7 天比前 7 天 ≥+10% 绿、≤−10% 红；变化 <10%、数据 <14 天、前 7 天无展示、近 14 天展示 <20 时灰色；悬停看百分比）。
- 手机：每页两行（页面 / 展示点击排名），不显示首次展示日期与趋势图。
- 排序：点首次展示 / 展示 / 点击 / 排名排序，再点反向；默认展示降序；无排名始终在底部；每次加载 50 行。
- 详情面板与内容衰退共用；导出 CSV 按当前排序下载全部行（Discover 无排名列）。

### 4.6 Rank Tracking 排名追踪（更新于 2026-10-09）

- 只保存关键词清单，指标每次打开实时读 GSC。
- 添加：搜索框（最多返回 50 条本站在所选周期内包含输入文字的查询词，按展示排序，显示排名与展示）→ 点 `添加`；已追踪显示 `已追踪`；无完全匹配时列表末尾 `添加「…」`（回车同效），即使 GSC 暂无数据——bundle 文案：`GSC 里暂时没有这个词的数据，有展示后就会显示。` 也可在查询词详情面板点 `加入排名追踪`。
- 关键词规范化：转小写、去多余空格，需与 GSC 查询词完全一致（忽略大小写）；每站最多 **1,000** 词，每词最多 **200** 字符；超长词详情面板显示 `This query is too long to track.`
- 导入 CSV/TXT：文件 ≤5 MB（超限文案 `The file is larger than 5 MB.`），或每行粘贴一个词；CSV 自动识别逗号 / 分号 / Tab 分隔符，前 **10** 行内找列名 `Keyword`、`Keywords`、`Query`、`Queries`、`Top queries`、`Search term`、`Search query` 或中文等价词（关键词、关键字、查询、查询词、热门查询、搜索词、搜索字词），找不到则读第一列；兼容 Ahrefs / Semrush / SE Ranking / Keyword Planner / GSC 导出；Excel 需另存 CSV。导入前预览：不重复词数、新增数、已追踪数、最多 100 条预览；重复与 >200 字符丢弃；>1,000 从末尾起不导入；按钮显示 `导入 {n} 个`。手机无导入。
- 列：排名（展示加权平均，非实时排名；无展示 `—`）、变化（本期−上期，绿 ▲ 数字变小，悬停看上期，任一期无展示 `—`）、排名走势（≤90 天逐日一点，>90 天每 7 天一点，跳过无展示点）、点击、展示、CTR、排名页面（展示最多的页面，上期不同则标 `换页` 悬停看旧页；`掉出` 状态旧页以淡字显示）、状态（在榜 / 新进 / 掉出 / 未上榜）。
- 范围 >240 天：无对比，变化 `—`，全部/上升/下降切换隐藏，状态只分在榜 / 未上榜。
- 筛选：全部 / 排名上升（数字变小）/ 排名下降（数字变大），按变化幅度降序；文本筛选包含匹配。点排名 / 变化 / 点击 / 展示 / CTR / 状态排序，再点反向，默认排名升序，无值行始终底部。
- ranking 分档（旧版 UI，bundle i18n 仍保留）：1–3、4–10、11–20、21–50、51–100、100+；现行 changelog 2026-10-04 已去掉顶部统计面板。
- 停止追踪：勾选（表头全选含未滚动行）→ 停止追踪 → 提示有 `撤销`；bundle 文案 `已停止追踪 {n} 个关键词`。
- 导出 CSV 列：Keyword、Position、Previous Position、Position Change、Clicks、Impressions、CTR、Ranking Page、Previous Ranking Page、Status。互动链接接收者可见追踪词但不能增删改。

### 4.7 Striking Distance 排名机会（更新于 2026-10-09）

- 读取所选周期所有「查询词 × 页面」组合，再按查询词汇总：点击 / 展示为合计，排名为各页面排名按展示加权平均，CTR = 点击÷展示。筛选 / 预设 / 搜索类型生效（Discover 不适用，Web/Image/Video/News 才行）。>100,000 组合时只取点击 Top100,000，提示排名可能略偏。
- 排名区间：默认 3–20，输入最小 / 最大后回车或失焦生效；含两端；最小允许 1；第一个大于第二个自动交换；离页后恢复默认（不保存）。
- 表：按展示降序，**不可改排序**；滚动每次 50 行；列为查询词、点击、展示、排名、CTR、展示趋势。展示趋势 = 截止结束日的近 30 天每日展示，与所选范围长度无关；**只有所选周期内展示 Top50 的查询词有趋势线**（按应用区间前的全部排名统计），其余空。
- 详情面板：四指标；近 30 天展示日图（悬停看展示与点击；非 Top50 显示说明）；排名页面列表（所有为该词获得展示的页面，按展示降序，各自排名 / 点击 / 展示 / CTR；多页面时显示 `展示份额`）。
- 导出 CSV：当前区间内每个「查询词 × 排名页面」一行：查询词、点击、展示、排名、CTR + URL、URL 点击、URL 展示、URL 排名、URL CTR。

### 4.8 Cannibalization 蚕食检测（更新于 2026-10-09）

- 竞争页面判定（两条同时满足）：该页面在该查询词上的展示 ≥ `最小展示数`（默认 10）；且 ≥ 该查询词展示最多页面展示量的 **10%**。查询词被列出需竞争页面数 ≥ `最小页数`（默认 2，且不能 <2）；输入后回车或失焦生效。
- URL 含 `#` 的锚点变体并入页面本身；`?` 参数保留，参数不同算不同页面。筛选 / 搜索类型生效。>100,000 组合只取 Top100,000 并提示。
- 产品页 / 文章页标记（按路径中**完整目录名**）：产品 `/product/`、`/products/`、`/shop/`、`/item/`、`/items/`、`/goods/`；文章 `/blog/`、`/blogs/`、`/news/`、`/article/`、`/articles/`、`/post/`、`/posts/`、`/guide/`、`/guides/`、`/knowledge/`、`/insights/`、`/tutorial/`、`/tutorials/`，或日期目录如 `/2025/03/`。两类都匹配或都不匹配则不标记；竞争页面**恰好一个产品页 + 一个文章页**的查询词不列出，表格上方显示因此排除的数量（bundle：`另有 {n} 个查询词的竞争页面是一个产品页加一个文章页（按网址里的 /product/、/blog/、/news/ 等目录判断），不算蚕食`）。
- 表列：查询词、点击、展示、CTR、排名（均为该查询词整体数据，含未达门槛的页面）、竞争数（如 `3 个页面`）。任意列可排序，再点反向；查询词 A→Z，数字降序；默认展示降序；滚动每次 50 行。
- 详情面板：四指标；竞争页面逐行显示 URL（带产品页 / 文章页标签）、`点击最多` 标记（唯一且 ≥1 次点击时）、该词排名 / 点击 / 展示 / CTR、`展示份额`、`点击份额`；未达门槛但有展示的页面列在 `未计入的页面` 下可展开。网域资源 URL 带主机名。
- 导出 CSV：每个竞争页面一行（查询词总点击 / 总展示 / CTR / 平均排名 + URL、点击、展示、排名、CTR）；未计入页面不导出。

### 4.9 Topic Graph 主题图谱（更新于 2026-11-16）

- 输入 Wikipedia 条目 → 暂停后最多 8 个匹配标题联想 → 点击或回车；重定向跟随；条目不存在时提示不画图。首次搜索前显示示例条目（Search engine optimization / Coffee / Electric vehicle）。
- 语言：**17 种**（中、英、日、韩、德、法、西、葡、意、俄、荷、波、土、阿、越、印尼、泰）；默认英语，选择记浏览器，只影响下次搜索；不翻译标题。
- 构建：先取 20 个最相似条目（Wikipedia `morelike:` 正文相似度，不是链接、与搜索量无关），再对每个取 20 个，共 **21 次搜索**；理论上限 421 节点，去重后通常远少；中心最大，一级 / 二级渐小渐浅；A 出现在 B 的搜索结果中即连线；失败的那次跳过其余照画；`正在读取维基百科` 显示进度，布局稳定后自动适配视图，左下角显示相似 / 二级条目数。
- 交互：拖动平移、滚轮 / 双指缩放、右下角缩小 / 放大 / 适配全图；悬停高亮相邻节点。
- 详情面板：简短说明、`以它为中心展开`（中心条目无此按钮）、`在维基百科打开`、导言纯文本、图上相连条目。
- 导出 CSV 列：Article、Level（0/1/2）、Description、Linked articles、Linked article titles（` | ` 分隔）、URL；手机无按钮。
- 浏览器**直接**请求 `<lang>.wikipedia.org`，不经过 fuckseo 服务器、不存储；连不上显示错误 + 重试。

### 4.10 Versus Graph 对比词图谱（更新于 2026-11-16）

- 输入词（英文字母转小写）→ 查 Google 对「term vs 」的联想，只保留以该词开头的联想，`vs` 后部分成为节点；无联想时提示不画图。
- 语言 / 地区：**23 种**，默认 English · United States；选择记浏览器，只影响下次搜索。
- 构建：中心 → 一级（约 10 个联想）→ 二级，**只两层**，约 **11 次查询**，逐个发送、间隔约 0.3 秒；`正在查谷歌联想` 显示进度；失败的节点不再展开，左下角显示未查到的数量。去重、连线规则同主题图谱。
- 详情面板：`以它为中心展开`、`在谷歌搜索`（用图的语言地区新标签打开）、相连词。
- 导出 CSV 列：Term、Level（0/1/2）、Linked terms、Linked term list（` | ` 分隔）。
- 浏览器禁止直查 Google 联想，故**经服务端转发**：词条发给 Google；服务端把结果缓存 **24 小时**（同语言地区不重复请求，只存联想文本不含站点数据）；每账号 **250 次/小时**（约 20 张图），用完提示；Google 拒绝时提示 + 重试。分享链接中无此页。

### 4.11 International SEO 语言分析（更新于 2026-10-09）

完整内容见 §7.8。

### 4.12 Segment Trends 分组趋势（更新于 2026-11-27）

完整内容见 §7.9。

### 4.13 Topic Clusters 主题分组（更新于 2026-11-26）

完整内容见 §7.10。

### 4.14 Bing Search Performance 必应搜索表现（更新于 2026-10-17）

- 数据来自 Bing Webmaster Tools API（非 GSC）：打开页读三样——站点每日点击展示、Bing 查询词报告、Bing 页面报告；打开详情面板再读该查询词 / 页面报告，页面还读 Bingbot 抓取记录。**只读**。Bing 数据不入库，服务器缓存到当天结束（北京时间）。无分享按钮，互动链接不含 Bing 页。API 出错显示 Bing 原话 + 重试。
- 连接：未连接显示 `连接必应 Webmaster Tools`；一次连接覆盖所有站点所有 Bing 页；设置卡片可连 / 断，断开删除授权。
- 站点匹配：URL 前缀资源 = 地址相同（忽略大小写与结尾斜杠）；网域资源 = 域名及子域全部 Bing 站点，域名本身优先其次 www，同主机 https 优先 http；不匹配显示 `你的必应账号里没有这个站`。多个匹配时图表上方显示站点选择行，默认第一个，选择记浏览器且三页共用。
- 顶栏**只有日期菜单**：无预设 / 筛选 / 搜索类型；日期范围与对比选项同仪表盘，但截止到 Bing 有数据的最新日，范围早于 Bing 首日则从首日开始，自定义只能在首末日间（最早 480 天前）；对比起点早于首日或早于结束日前 480 天则不对比。
- 图表：同仪表盘主图（汇总 + 开关四指标 + 实线本期 / 虚线对比 + N 笔记标记，点某天可加笔记；**不显示 Google 更新**）。Bing 数据：点击 / 展示为每日总数按范围求和，CTR = 总点击÷总展示；排名用 Bing 平均排名（每日各查询词排名按展示加权，汇总再按日展示加权）；只有每个有展示的日子都有排名时才出现排名按钮。无数据显示 `所选日期内必应没有这个站的搜索数据`。
- 查询词 / 页面表：列出 Bing 返回的全部行（无 Top 限制但滚动 50 行加载）；列点击、展示、CTR、排名（对比变化除 CTR 外都有，悬停看上期值）；有对比时按点击筛选上升 / 下降 / 新增 / 丢失 / 保留（只在对比期出现的行也列出、本期点击按 0）；排序同仪表盘，无可排序值的行沉底；**无导出 CSV**。手机每项两行。
- 详情面板：Tab 选中行回车可开，Esc / 点外 / × / 手机返回键关闭；四卡片（展示、点击、排名、CTR，默认画点击趋势）；查询词面板列 `这个查询词排名的页面`，页面面板列 `这个页面排名的查询词`（仅所选期有数据的行，点击多的在前，加总可能小于顶部数字）；页面面板另有 `必应爬虫（Bingbot）对这个网址`：HTTP 状态码、文件大小、首次发现、最近抓取（缺失 `—`）；列表内点行进入「查询词 + 页面」组合视图，无下列表，`返回` 回上层。

### 4.15 Bing Keyword Volume 必应关键词搜索量（更新于 2026-10-17）

- 数据来自 Bing 关键词研究：输入的词会发给 Bing，只读；Bing 一次只查一个国家，故每查一个词**同时读 11 个国家**；每周数字缓存到当天结束，相关关键词按日期范围分别缓存；无分享按钮。
- 查词不依赖当前站点（站点不在 Bing 账号也能查），只有推荐关键词需要站点匹配。
- 输入 ≤200 字符，回车或点查询；点推荐 / 相关词也查；清空回推荐列表。
- 11 国及语言：美国/英国/印度/加拿大/澳大利亚（英语）、德国（德语）、法国（法语）、西班牙（西班牙语）、意大利（意大利语）、日本（日语）、巴西（葡语）；默认美国，选择记浏览器。
- Bing 按周给数：每周一个日期 + 精确匹配展示 + 广泛匹配展示；周日期落入所选范围才计入。查词后预设截止到 11 国中最晚一周，自定义只能在最早 / 最晚周之间（≤480 天）；对比只作用两个汇总数，对比段起点早于最早周 6 天以上或超出 480 天则不对比；查词前日期按站点 Bing 数据走且不对比。
- 面板标题如 `「espresso machine」在美国的必应展示（每周）`：精确 / 广泛匹配展示合计 + 对比百分比（上期 0 显示 `—`）；周趋势图深色 = 精确、浅色 = 广泛，无对比线；所选国家无周数据时图位显示说明；11 国都没词时只显示 `必应没有……的数据`。
- 国家分布：各国精确展示降序，选中高亮，宽屏在图右侧框内滚动、窄屏在图下；点击切换汇总 / 图 / 相关词。
- 相关关键词：按精确展示降序，点击即查；空时 `必应没有给出相关关键词`。
- 推荐关键词（查词前）：站点在所选日期 Bing 展示最多的 10 个查询词，旁边的数字是**该词在所选国家的精确匹配展示**（不是站点数据）；`趋势（每周）` 不足两周显示 `—`；按展示降序；站点不在 Bing 账号显示 `你的必应账号里没有这个站`；无查询词显示对应空态。

### 4.16 Bing Crawl Stats 必应抓取统计（更新于 2026-10-17）

- 打开页先读 Bing 每日抓取统计 + 有抓取问题的 URL 列表，显示后再读提交给 Bing 的 sitemap 列表；只读、服务器缓存当日、无分享按钮。
- **没有日期菜单 / 筛选 / 预设**，始终显示 Bing 返回的全部日子（约最近 6 个月）。
- 站点匹配 / 连接规则同搜索表现，三页共用选择。
- 五个统计格：`抓取的页面`、`已收录页面`、`抓取错误`、`被 robots.txt 拦截`、`含恶意软件`；显示 Bing 每日数据**最后一天**的数字，**不累加**；帮助页明确指出 Bing 文档未说明该数字是当日量还是累计值；无每日数据 `—`。
- 图一每天一个数字，按钮选：抓取的页面（默认）/ 已收录页面 / 抓取错误 / robots.txt 拦截；前三者浅线 = 当日值、粗线 = 7 天平均（含当天与前 6 天，开头不足 7 天用已有天数）；已收录页面单线且纵轴按范围而非从 0 起；悬停看日期 / 数字 / 7 天均值。图二 `非 2xx 状态码` 按天堆叠 301、302、4xx、5xx、其他；悬停另看 2xx 数。
- 提交给 Bing 的 sitemap（是 Bing 侧记录不是 GSC 侧）：六列 Sitemap（去协议与尾斜杠）、类型（含 index 显示 Sitemap 索引）、状态（Success 显示"成功"，其他保留 Bing 英文）、网址数、最近抓取、提交日期；索引可展开 / 收起读取子 sitemap，失败显示错误；为空 / 读取失败各有空态 + 重试。
- 抓取问题：四列 URL、HTTP 状态码、问题标签（可多个）、外链数；问题类型固定顺序：4xx、5xx、301 跳转、302 跳转、robots.txt 拦截、重要页面被 robots.txt 拦截、DNS 错误、超时、含恶意软件；按外链数降序**不可改**；滚动 50 行；按钮筛选全部 + 实际出现的问题（多问题 URL 出现在每个分类下）；导出 CSV 列 URL、HTTP、Issues（英文分号分隔）、Inbound links。

### 4.17 Yandex Indexing & Diagnostics 索引与诊断（更新于 2026-11-24）

- 打开页并发调用六个只读 Yandex Webmaster 端点：站点概览 `summary`、全站诊断 `diagnostics`、在搜页数历史 `search-urls/in-search/history`、收录增减事件历史 `search-urls/events/history`、样本 `search-urls/events/samples`、抓取 HTTP 状态历史 `indexing/history`；历史最长 480 天。只读、数据不入库、服务器按账号+资源+Yandex 站点缓存到当天结束。未加载 / 未收录（`HOST_NOT_LOADED` / `HOST_NOT_INDEXED`）时只显示空状态不整页失败。无分享按钮。
- 连接：未连接显示 `连接 Yandex Webmaster`；已有连接含只读权限 `webmaster:hostinfo`；只匹配已验证站点；多匹配时顶部站点选择条，两个 Yandex 页共用。
- 顶栏只有日期按钮（预设、可用历史内自定义、对比周期；无预设 / 筛选 / 搜索类型）。
- 四张概览卡：`在搜页面数`（区间内最后一个历史点，无则回退实时概览值，有上期时百分比变化）、`当前被排除页面`（概览当前值）、`所选区间新增 / 移除`（区间内每日 APPEARED_IN_SEARCH (+) 与 REMOVED_FROM_SEARCH (−) 累计，悬停看上期）、`诊断异常项`（当前 PRESENT 检查总数，按严重级分布）。
- 图三视图：`在搜总页数` 每日在搜页面数；`新增 / 移除` 绿色新增红色移除；`抓取状态码` 每日 2xx / 3xx / 4xx / 5xx / 其他。
- 全站诊断：按 PRESENT 优先 + 严重级（Fatal / Critical / Possible issue / Recommendation）排序，附原始代码与最近状态更新日期；默认只列 PRESENT；无异常时一行状态条；可按严重级筛选或 `展开全部 N 项检查` 看 ABSENT / UNDEFINED。
- 页面变动明细表：最多 1,000 条样本，按事件日期倒序；列 URL、标题、重定向 / 规范目标、事件类型（新收录 / 被移除）、排除原因（HTTP_ERROR 显示状态码）、发生日期、最近抓取日期；筛选全部 / 新收录 / 被移除；本地搜索框按 URL / 标题 / 原因即时过滤；导出 CSV 当前筛选行（窄屏手机隐藏）。

### 4.18 Yandex External Links 外链（更新于 2026-10-17）

- 打开页读两样：最近 480 天外链总数历史 + 当前外链明细；只读、服务器缓存当日；失败显示 `加载失败` + 重试；连不上服务器显示专属长文案（Yandex 可能长时间不可用），其他错误显示详情。
- 站点匹配 / 连接 / 切换同索引诊断；未匹配显示 `你的 Yandex 账号里没有这个站`。
- 顶栏只有日期按钮，无预设 / 筛选 / 搜索类型；Yandex 不一定每天更新数字，预设截止到历史最新日；自定义在历史首末日间且 ≤480 天；对比四种，起点早于历史首日或超出 480 天不对比（上一周期即 >240 天不比）。日期只影响总数卡与图，`来源站点` 和明细是当前数据不随日期变。
- 两格：`外链总数`（区间内 Yandex 最后一次给出的总数，不累加；上期最后一次总数对比百分比，悬停看日期和值；无对比 / 上期为 0 不显示变化；区间无数显示 `—`）；`来源站点`（明细中不同主机名数，忽略开头 www.；>1,000 条时标签变成 `来源站点（前 1,000 条外链）`）。
- 图：区间内 Yandex 给出总数的每天一个点，无数字的日子不在横轴；空态 `所选日期内 Yandex 没有这个站的外链数据`。
- 明细：按链接 / 按来源站点切换；按钮旁显示 Yandex 给的总条数（如 `共 640 条`）；最多取前 1,000 条，超出时 `共 2,874 条，只显示了前 1,000 条`。按链接列：来源网址、指向的页面（URL 前缀资源路径 / 网域资源带主机名）、发现日期、最后抓取（缺失 `—`），按发现日期倒序、无日期沉底；按来源站点列：站点（去 www.）、链接数、最近发现，按链接数降序、同数按最近发现降序；两者排序不可改，滚动 50 行。导出 CSV 按当前视图下载全部（≤1,000）：按链接 Linking page / Target page / Found / Last crawled；按站点 Linking site / Links / Latest found；无链接时不显示按钮。手机按链接每条两行、无导出。

### 4.19 Indexing 索引情况（更新于 2026-10-09）

完整内容见 §7.11。

### 4.20 Export Data 导出数据（更新于 2026-10-09）

完整内容见 §7.12。

### 4.21 Change Notes 变更笔记（更新于 2026-10-09）

完整内容见 §7.13。

### 4.22 Site Migration 网站迁移（更新于 2026-11-26）

完整内容见 §7.14。

### 4.23 Sharing 分享（更新于 2026-10-09）

完整内容见 §7.15。

### 4.24 MCP server for Claude and Codex MCP 服务（更新于 2026-10-09）

完整内容见 §9。

### 4.25 Data and limits 数据说明（更新于 2026-10-09）

完整内容见 §10。

### 4.26 Browser extension 浏览器插件（更新于 2026-11-28）

完整内容见 §11。

### 4.27 help/ 帮助中心首页

标题：`How every page in Fuck SEO works` / `Fuck SEO 每个页面怎么用`；副标题：`What each page shows, how its numbers are calculated, and how to use its controls. All screenshots use example data.` 九个分组共 28 篇文章卡片（Getting started 1、Dashboard 2、Pages 2、Keywords 5、Segments 3、Bing 3、Yandex 2、Tools 4、Sharing/AI/data 4）。页脚含 WeChat 18858072182、Cloudflare 邮箱混淆链接、服务条款 / 隐私政策 / t2seo.com。

### 4.28 站点根首页（/）

营销落地页（109,958 B HTML），与主应用共用品牌：黑描边 brutalist 风格、黄色主按钮、logo.webp、Google 登录按钮；GA4 与 Cloudflare RUM 埋点同帮助中心。

---

## 5. 前端 bundle 提取：API 端点全表

`z()` 是统一 GET wrapper：`fetch(e, Kt(t))`，其中 `Kt()` 在分享链接页（路径 `/s/<token>`）给请求加 `X-Share-Token: <token>` 头；响应先 `text()` 再 `JSON.parse()`；`401` → 非分享页跳 `/login?next=<path+query>` 并抛 `app.error.expired`，分享页抛 `app.live.ownerAuth`；HTTP 429 → `app.error.rateLimit`，403 且 error 为空或 `Access denied` → `app.error.denied`，504/522/524 → `app.error.timeout`，其他 → 服务端文案。下载 wrapper `rh()` 从 `Content-Disposition: filename="?"` 解析文件名。

### 5.1 GSC 数据类（GET）

| 端点 | 完整参数（bundle 原样） | 默认值 / 条件 |
|---|---|---|
| `/api/auth/status` | — | 返回 `{authenticated, name, email, picture}` |
| `/api/accounts` | — | 多账号列表 |
| `/api/accounts/switch` | POST JSON `{email}` | 失败提示 `app.account.switchFailed` |
| `/api/sites` | — | `.sites` |
| `/api/daily-chart` | `site_url`, `search_type`(≠web), `filters`(JSON 数组) | 主图按天序列 |
| `/api/branded-available` | `site_url` | 返回 `.available`；结果在前端 Map `kt` 缓存，失败自动删缓存 |
| `/api/site-sparkline` | `site_url`；或 `site_url,update_start,update_end`（URLSearchParams） | 首页 13 周卡 / Google 更新对比 |
| `/api/dashboard` | `site_url`, `days=90`（调用处常传 28）, `filters`, `start_date`, `end_date`, `search_type`, `compare*` | `Pe(p)`：`undefined` 无参数；`null` → `&compare=none`；`"yoy"` → `&compare=yoy`；对象 → `&compare=custom&compare_start=<s>&compare_end=<e>` |
| `/api/query-counting` | `site_url`, `days=90`, `search_type`, `counting_type=page`（仅页面视图加）, `end_date` | 默认按查询词分档 |
| `/api/dashboard/export` | `site_url`, `days`, `type=<query|page|country|device>`, `filters`, `search_type`, `end_date`, `compare*` | 同仪表盘条件，CSV |
| `/api/decay-map` | `site_url`, `months=6`, `metric=clicks\|impressions`, `filters`, `search_type` | 帮助页 UI 固定 12 月；MCP 默认 6 月 |
| `/api/striking-distance` | `site_url`, `days=90`, `filters`, `search_type`, `end_date` | 排名区间前端过滤 |
| `/api/cannibalization` | `site_url`, `days=90`, `filters`, `search_type`, `end_date` | 门槛前端过滤 |
| `/api/export` | `site_url`, `days=90`, `row_limit=25000`, `search_type`, `end_date` | 单次请求 GSC 上限 |
| `/api/detail` | `site_url`, `dimension=<query|page>`, `value`, `days=90`, `search_type`, `end_date`, `compare*` | 详情面板 |
| `/api/detail/engines` | `site_url`, `page`, `days=28`, `end_date` | 异步加载 Bing / Yandex 汇总 |
| `/api/url-grouping` | `site_url`, `days`, `search_type`, `end_date` | 语言分析总览 |
| `/api/url-grouping/diagnostics` | `site_url`, `days`, `primary_lang=en`, `search_type`, `end_date` | 地区定向 / 语言蚕食 |
| `/api/directory-tree` | `site_url`, `days`, `start_date`, `end_date`, `search_type`, `filters`, `signal` | 网站目录卡片 |
| `/api/topic-clusters` | `site_url`, `days`, `start_date`, `end_date`, `search_type`, `filters`, `signal` | 主题分组汇总 |
| `/api/new-pages` | `site_url`, `days=90`, `filters`, `search_type`, `end_date` | UI 最长 180 天 |
| `/api/rank-tracking` | `site_url`, `days=90`, `filters`, `search_type`, `end_date` | 追踪词排名 |
| `/api/rank-tracking/search` | `site_url`, `q`, `days`, `search_type`, `end_date` | `.results`，最多 50 |
| `/api/google-updates` | — | Google 搜索状态更新列表（16 个月） |

统一后缀构造（原文）：`de = e => e ? "&end_date=" + e : ""`；`Pe(e)` 见上表。筛选序列化为 `filters=${encodeURIComponent(JSON.stringify(o))}`，即 JSON 数组直接编码进 query string。

### 5.2 索引检查类

| 端点 | 方法 / 参数 | 说明 |
|---|---|---|
| `/api/indexing/sitemaps?site_url=` | GET，`.sitemaps ?? []` | GSC 已提交 sitemap |
| `/api/indexing/sitemap-urls?site_url=&sitemap=` | GET | 展开 sitemap（含 index 子表，服务端处理） |
| `/api/indexing/inspect` | POST JSON `{site_url, urls: string[]}` | 每次 20 个并发；结果只存浏览器 |

### 5.3 用户配置 / 写入类

| 端点 | 方法 | 请求体 / 返回 |
|---|---|---|
| `/api/user/language` | POST / GET | `{language}`；GET 回读账号语言 |
| `/api/user/regex-presets` | GET / PUT | `.presets` / `{presets:[…]}` |
| `/api/user/pinned-sites` | GET / PUT | `.sites` / `{sites:[…]}` |
| `/api/user/site-tags` | GET / PUT | `.tags` / `{tags:[…]}` |
| `/api/user/tips` | POST / GET | `{done:[tipId]}`；新用户引导已读 |
| `/api/page-groups/config?site_url=` | GET / PUT | `.groups` / `{site_url, groups}` |
| `/api/topic-clusters/config` | PUT | `{site_url, clusters}` |
| `/api/rank-tracking/keywords` | POST | `{site_url, add:[], remove:[]}` → `.keywords` |
| `/api/migration?site_url=&days=` | GET | 迁移对比数据 |
| `/api/migration/settings` | PUT | `{site_url, …settings}` 或 `{site_url, clear:true}` → `.settings` |
| `/api/notes?site_url=` | GET / POST | `.notes` / 新建笔记对象 |
| `/api/notes/<id>` | PUT / DELETE | 编辑 / 删除 |
| `/api/notes/bulk` | POST | `{site_url, ids:[], action}` → `.updated`（action 含 share/unshare/delete） |
| `/api/notes/import` | POST | `{site_url, notes:[]}` |
| `/api/notes/reminders` | GET | `.reminders` |
| `/api/notes/reminders/seen` | POST | `{ids:[…]}` |
| `/api/notes/metrics?site_url=&note_ids=a,b` | GET | `.metrics`，空 id 直接返回 `{}` |
| `/api/share?site_url=` | GET / POST | `.links` / `{site_url, days, data, label}` |
| `/api/share/<id>` | DELETE | 撤销互动链接 |
| `/api/share/live?site_url=` | GET / POST | `.links` / `{site_url, days, label, replace}`；常量 `Vh=10`（互动链接上限） |
| `/api/share/live/<id>` | DELETE | 撤销 |
| `/api/share/live/view` | GET（带 `X-Share-Token`） | 404 → null（链接失效），其余错误统一处理 |
| `/api/mcp/connections` | GET / DELETE `/<id>` | `.connections` |
| `/api/usage-stats` | GET | 实测 404（功能未上线） |
| `/api/bing/status` | GET | 连接状态（用 fetch 而非 `z()`） |
| `/api/bing/disconnect` | POST | — |
| `/api/bing/search?site_url=&days=&end=&bing_site=&compare*` | GET | 搜索表现 |
| `/api/bing/detail?site_url=&days=&end=&bing_site=&query=&page=&compare*` | GET | 查询词 / 页面 / 组合详情 |
| `/api/bing/crawl?site_url=&bing_site=` | GET | 抓取统计 |
| `/api/bing/sitemaps?site_url=&bing_site=&feed=` | GET | Bing sitemap 列表；`feed` 展开索引 |
| `/api/bing/keyword?q=&market=&days=&end=&compare*` | GET | 关键词周数据 |
| `/api/bing/keyword-suggestions?site_url=&market=&days=&end=&bing_site=` | GET | 推荐关键词 |
| `/api/yandex/status` | GET | 连接状态（用 `Ce()` wrapper） |
| `/api/yandex/disconnect` | POST | — |
| `/api/yandex/links?site_url=&days=&end=&yandex_site=&compare*` | GET | 外链 |
| `/api/yandex/indexing?site_url=&days=&end=&yandex_site=&compare*` | GET | 索引 / 事件 / 抓取状态 |
| `/api/yandex/diagnostics?site_url=` | GET(经 `Ce`) | 全站诊断（帮助页明确列出） |

`Ce()` wrapper 与 `z()` 类似，但多一条特判：`status===502 && url 以 /api/yandex/ 开头 && body.reason==="unreachable"` → 抛 `app.error.yandexDown`；其他错误用 `[error, detail].filter(Boolean).join(" · ")`。

### 5.4 分享快照上传

`POST /api/share` 的 `data` 字段是**浏览器端已加密**的报告内容；解密 key 是返回链接 `#` 后的片段，只存在于 URL fragment（浏览器不会把 fragment 发给服务器）。GA4 埋点显式去掉 fragment：`gtag('config', id, { page_location: location.origin + location.pathname + location.search })`，注释原文 `Never report the #fragment: shared report links (/r/<id>#key) carry the decryption key there`。快照上限 1 MB（超出提示少勾板块）；每账号最多 50 个有效快照链接。

---

## 6. 前端 bundle 提取：参数、默认值、缓存、错误

### 6.1 日期参数真值表

`Fn=[1,7,28,90,180,365,480]`，`Ba="gsc_period_days"`。解析逻辑：优先 URL `?days=`（必须在 `Fn` 中），否则读 `localStorage.gsc_period_days`（必须合法），否则 **28**。全部页面共享 `days` 值写入 URL；自定义日期不持久化。首页卡片固定 91 天偏移（13 周）。

### 6.2 浏览器缓存实现（原文级）

```js
const Qt="gsc_v10_", Es="gsc_cache", Ge="entries";
const Ls=60*60*1000;                    // 1 小时
const Xt=()=>new Date().toISOString().slice(0,10);  // UTC 日期键
// 缓存键：Qt + Jt(accountEmail sanitized) + endpointKey
// 值：{date: Xt(), ts: Date.now(), data}
// Be(key, allDay=false)：date 不匹配今天 → 丢弃；!allDay && now-ts>=1h → 丢弃
// 站点列表用 Be("sites", true) → 当天有效
// 登出/切换账号：localStorage 中所有 /^gsc_v\d+_/ 键删除 + IndexedDB entries 清空
```

- `Jt = e ? e.replace(/[^a-zA-Z0-9@.]/g,"_")+"/" : ""`：按账号邮箱分隔缓存。
- IndexedDB 数据库 `gsc_cache`，版本 1，object store `entries`；`onupgradeneeded` 时创建。
- `Be()` 的 `t` 参数语义：`t=true` 表示忽略 1 小时 TTL、只要当天有效（如站点列表）；否则 1 小时过期。
- `Zt(e,...t) = [e,...t.filter(v=>v!==undefined)].join("_")` 用于拼缓存键（undefined 参数不参与）。
- 索引检查结果在 IndexedDB 中按"站点 + URL"共享，整天有效；插件侧另有浏览器内存 1 小时缓存。

### 6.3 本地存储 / 会话存储键全表

| Key | 存储 | 内容 |
|---|---|---|
| `gsc_app_lang` | localStorage | `en` / `zh`，帮助中心与应用的界面语言；无值时按 `navigator.languages` 中首个 `zh*` 判定 |
| `gsc_period_days` | localStorage | 上次选的预设天数（1/7/28/90/180/365/480） |
| `gsc-app-lang-change` | 自定义事件名 | 语言切换时 `dispatchEvent` |
| `tips_done` | localStorage | 已关闭的新用户引导便签 ID 数组（含 `help`）；通过 `/api/user/tips` 同步账号 |
| `changelog_seen:<email>` | localStorage | 该账号已读更新 ID 数组；"新功能"未读数只算 type=new 且 ≤14 天 |
| `contact_nudge:<email>` | localStorage | 联系便签：`Date.now()` 首次展示，`dismissed` 关闭；7 天后可再提醒 |
| `gsc_v10_<email>/<key>` | IndexedDB `gsc_cache.entries` | 接口响应缓存（见上） |
| `chunk_reload_at` | sessionStorage | Vite 预加载失败时 10 秒内只 reload 一次 |
| 主题键（`localStorage.setItem(Ka, e)`） | localStorage | 浅色/深色/跟随系统，仅当前浏览器 |
| 分享方案 `X-Share-Token` | HTTP 头 | `/s/<token>` 页面所有 `/api/*` 请求携带 |

### 6.4 错误 / 空状态文案全表（i18n 原文，节选全部 9 条错误）

```
app.error.crash        Something went wrong on this page. Reloading usually fixes it. / 这个页面出错了，刷新一下通常就能恢复。
app.error.denied       You don't have access to this site. / 你没有这个站点的访问权限。
app.error.expired      Session expired. Redirecting to sign in… / 登录已过期，正在跳转到登录页…
app.error.network      Network error. Check your connection and try again. / 网络连接失败，请检查网络后重试。
app.error.rateLimit    Too many requests. Please wait a few minutes and try again. / 请求太频繁，请稍等几分钟再试。
app.error.server       The server ran into a problem. Please try again later. / 服务器出了点问题，请稍后重试。
app.error.timeout      The server didn't respond in time. Please try again. / 服务器响应超时，请重试。
app.error.title        Couldn't load / 加载失败
app.error.yandexDown   Yandex's servers can't be reached right now and may stay down for a long time. … / Yandex 的服务器目前连不上，可能要很长时间才能恢复…
```

其他关键空状态：`No data`、`No matching rows`、`No data for this period with the current filters`（并列出 `Filters: …` 与清除按钮）、`Search Console has no {type} data for this site in {range}`、`No URLs match this filter`、`No matching presets`、`No presets yet…`、`No tracked keywords yet`、`No cannibalized queries found`、`No queries in this position range`、`Nothing checked today`、`No AI clients connected yet.`、`No active share links.`、`This link has expired or been revoked.`、`The sharer's Google authorization is no longer valid…`。

### 6.5 快捷键 / 键盘行为

- `⌘K` / `Ctrl K`：聚焦站点搜索框（首页与顶栏站点切换均实现）。
- `Esc`：关闭下拉菜单、详情面板、笔记弹窗；筛选搜索框 `Esc` 清空。
- 站点搜索框：只剩 1 个匹配时 `Enter` 直接打开。
- 详情面板：`↑` / `↓` 切换上一条 / 下一条（changelog 2026-10-06 后桌面端曾移除顶部按钮但保留键盘）；`Esc` / 点外 / × / 手机返回键关闭。
- 表格行：Tab 聚焦后 Enter 或空格打开详情；可排序表头 Enter 排序。
- 首页卡片：`⌘`/`Ctrl` + 点击在新标签页打开（普通点击走 SPA 路由）。
- 主图点某天：电脑端出现快捷浮层（对比前后 / 记笔记），手机端只显示当日数值。

### 6.6 bundle 中的其他常量与实现细节

- 标签：每站 `$t=10`，标签名 `qt=32` 字符（`Xe()` 压缩空白）。
- 互动链接：`Vh=10`（所有站点合计上限）；快照链接 50（帮助页）。
- 分享有效期：1 / 7 / 30 天（i18n `days1/days7/days30`）。
- 报告每板块最多 50 行（changelog 2026-10-03），查询词 / 页面 / 国家 / 设备各为独立可拖拽块。
- 图表首次加载从左到右绘制、切换日期按日期缩放过渡；`prefers-reduced-motion` 下禁用动画。
- 报告 PDF 直接下载 A4（曾为打印窗口 / HTML 文件，后取消）。
- 顶部"联系"便签 7 天后可再次提醒。
- 新用户引导 $r=["help"]：只提示帮助中心（早期版本多张便签已收敛）。
- 更新日志 14 天内条目展开详情：`hd=14`；`Pa(e) = e >= now-14d`；新功能未读徽标只数 `type==="new"` 且 ≤14 天。
- Vite chunk 预加载失败 10 秒内自动刷新一次。

---

## 7. 各功能页穷尽细节

### 7.1 仪表盘（补充 §4.2 未覆盖的 bundle 事实）

- 指标卡顺序与图表开关：点击 / 展示 / CTR / 排名；排名变化显示名次差；CTR 变化为百分点（详情面板）或百分比（汇总卡）。
- 查询统计四段：平均 3.4 计 4-10；默认只显 1-3 / 4-10 / 11-20，21+ 点击加入；顶线为显示段之和。
- 匿名查询图：上层匿名 = 当天总点击 − 所有列出查询词点击；右上角同时给点击 / 展示及占比；超过行数上限时只画点击层。
- 对比表状态：上升 / 下降 / 新增 / 丢失 / 保留；不在本期或上期 Top500 的行按 0。
- 排序三态：点击降序 → 变好最多 → 变差最多；CTR 仅升降切换。
- 导出：`/api/dashboard/export` 带 `type` + `filters` + `compare*`，最多 25,000 行；从查询词 / 页面 Tab 导出时文件含两张表。
- 详情面板不应用筛选；页面面板显示匿名查询差额；有 Bing/Yandex 连接时异步显示两套引擎数据。
- Google 更新标记来自 `/api/google-updates`；某次更新状态页抓取失败时不再显示 2024 年旧更新（2026-10-08 修复）。
- 点任意日期对比前后时：跳过基准日，临近最新数据对称缩窗；到 16 个月边界禁用并提示 `该日期之前已无可用数据范围，暂无法对比` / `该日期之后尚无完整数据，暂无法对比`。
- 笔记对比快捷浮层：笔记后不足 14 天时提示 `笔记日期后还差 {n} 天满 14 天完整数据`；超过 16 月前界提示 `笔记前 14 天已超出 GSC 16 个月数据范围`。
- Google 更新进行中时提示 `更新尚在进行中，结束后满 14 天可对比`，结束后不足 14 天提示还差几天。

### 7.2 内容衰退（补充）

- 热图着色六档行内自比；`*` 标记超限月份。
- 旧版曾依赖 sitemap 做"内容分析"，2026-10-08 移除后台分析，避免"内容分析暂时不可用"黄条；导出去掉 `Age Days` 列。
- 桌面端滚动时表头 sticky。
- 详情面板三页共用（仪表盘 / 内容衰退 / 新晋页面）。

### 7.3 新晋页面（补充）

- 旧版有汇总卡（新晋页面数、已有点击数、贡献点击与占比）与"上线天数 / 首次点击用时"两列，2026-10-04 / 10-07 先后移除；帮助页按现行版本描述。
- 日期最长从 90 天扩到 180 天（2026-10-04）。
- 语言目录排除（2026-10-10）、导出 CSV（2026-10-04）、每次 50 行滚动加载均为后续迭代。

### 7.4 排名追踪（补充）

- 搜索结果最多 50 条、按展示排序、输入即查（`app.rank.searching`）。
- 关键词规范化后去重，大小写不敏感。
- 状态四分类基于两期是否各有展示。
- 追踪超限时前端提示 `每个站点最多追踪 {max} 个关键词`。
- 数据 >100,000 行时提示 `追踪词的数据超过 10 万行，只加载了前 10 万行，部分数字可能不完整`。
- MCP 写入工具 `add_rank_tracking_keywords` 单次 ≤100、每站 ≤1,000。

### 7.5 排名机会（补充）

- 趋势只给展示 Top50（按应用排名区间之前的全部词统计），其余行趋势格为空；`app.striking.noTrend` 文案说明。
- 排名区间前端过滤，不入 API、不持久化。
- 导出逐「查询词 × 排名页面」一行。

### 7.6 蚕食检测（补充）

- 最小页数硬下限 2；最小展示默认 10；双门槛（绝对值 + 相对 Top 页 10%）。
- 未达门槛但有展示的页面在 `未计入的页面` 内展示其展示数与排名。
- 产品/文章对排除在 2026-10-04 引入；锚点合并同日修复。

### 7.7 主题图谱 / 对比词图谱（补充）

- 二者均不读 GSC；主题图谱浏览器直连 Wikipedia，对比词图谱经服务端（24h 缓存、250 次/小时/账号）。
- 图谱语言选择记浏览器、只影响下次搜索，已画图与导出保持原语言。
- 两者都需"图画好后"导出按钮才可用，手机无按钮。
- 分享链接不含这两页。

### 7.8 语言分析（完整）

**（1）语言识别顺序**：① 子域名第一段是语言代码（仅网域资源 `sc-domain:` 可含多子域）；② 路径第一层目录是语言代码；③ 其余为主语言（标注"其余 URL"）。代码表：**47 个两字母代码** af, ar, bg, bn, ca, cs, da, de, el, en, es, et, fa, fi, fr, he, hi, hr, hu, id, it, ja, ko, lt, lv, ms, nb, nl, nn, no, pl, pt, ro, ru, sk, sl, sq, sr, sv, sw, th, tl, tr, uk, ur, vi, zh；后可接两字母地区（en-us）、四字母文字（zh-hans）、三位数字地区（es-419）；大小写与 `_`/`-` 不敏感；`/jp/` 不在名单不算语言；`/en/` 单独成组不并入主语言。语言名按界面语言显示（French / 法语）+ 识别到的目录 / 子域。无任何语言版本时顶部提示且所有页面算主语言；资源本身是语言子域（sc-domain:fr.example.com）时提示无法拆分、不显示数据。

**（2）每日趋势**：每种语言一条线，主语言固定灰色；点击 / 展示切换；悬停看当日各语言数值。

**（3）语言详情表**：每语言一行，默认点击降序，列头可排序反向；`页数`（该语言期间有点击或展示的不同页面数）、`点击`、`展示`（带与上期**差值**不是百分比，悬停看上期值与日期）、`CTR`（总点击÷总展示，无展示 `—`）、`排名`（展示加权，绿 ▲ 数字变小）。CSV 中点击 / 展示变化是百分比，排名变化是差值，`URL Pattern` 列为子目录 / 子域名；手机无导出。

**（4）国家详情表**：全资源所有语言合并；列国家、点击、点击占比、展示、CTR、排名（同变化标记）；默认点击降序，可点击/展示/CTR/排名排序；先只显前 20，点 `显示全部 N 个国家` 展开；Google 无法识别的国家为 `Unknown region`。实测本站 90 个国家，阿联酋点击占比 62.5%。

**（5）地区定向 / 语言蚕食**：顶部三视图切换（概览 / 地区定向 / 语言蚕食），只检测到一个语言版本时后两者不可用。两视图按「页面 × 国家」读取，上限 **50,000 行**，超出只取点击 Top50,000；按页面查询时 Google 隐藏匿名查询，故点击低于概览，页面显示覆盖全站点击的比例。右侧 `主语言` 默认为英语。四个顶部数字：检测到的语言版本、平均目标流量占比（不算无点击版本）、语言蚕食组合数、错位流量占比。目标地区规则：每种语言版本对应说该语言的国家；带地区版本（/pt-br/）只对应那个国家且优先于不带地区版本；多官方语言国家（瑞士、加拿大）任意一种都算；没有对应版本的国家由主语言承接，其点击算目标流量；Google 无法识别的国家不参与。地区定向表列：语言版本、目标地区、页数、点击、展示、目标流量占比；展开列该版本点击前 10 国家，其余合并 `其他国家`。语言蚕食表：某国家有对应语言版本但点击落到别的版本时列一行，列国家、应排名版本、实际排名版本、正确点击、错位点击、错位占比，按错位点击降序；点行筛选下方 `错位页面`（再点取消）；错位页面可按国家 / 实际版本 / URL 筛选，最多错位点击 Top500。

**（6）日期 / 对比 / 筛选**：跟随日期菜单 ≤480 天；变化一律与紧邻同天数上期比，`对比周期` 选项**不影响本页**；>240 天不显示变化；搜索类型生效，Discover 隐藏排名列；工具栏筛选 / 预设**不生效**；分享会自动勾选本页报告板块。

### 7.9 分组趋势（完整）

- 预设跨站共享（账号级），页面分组只属当前站。内置 6 个预设完整匹配规则见 §8.4。
- 无预设时空态：`还没有预设，点上方「新建预设」添加。` + 恢复内置预设。
- 卡片内容：名称 + 条件（`维度 · 条件 · 表达式`，多条件 `+` 连接，需全部满足）；所选期点击 / 展示 / CTR / 排名；点击与展示下是与上期百分比变化（取整到个位）；排名下是名次差（绿 ▲ 变小）；CTR 无变化；上期无可比显示 `—`；趋势实线（带渐变）本期按天，虚线对比期按第几天对齐，悬停看两段日期与数值。右上角点击 / 展示切换只改小图不改数字。卡片滚动到视口才加载，失败显示 `重试`。
- 点卡片：把条件作为筛选应用到仪表盘，同维度替换、其他维度保留。
- 日期：来自日期菜单含自定义 ≤16 个月；上期永远紧邻同天数，`对比周期` 不影响；>240 天变化 `—` 且无虚线；工具栏筛选叠加到每张卡片；Discover 下带查询词 / 设备 / 品牌条件的卡片显示 `Discover 没有查询词、设备和品牌分类数据` 且不可点开；品牌条件数据从 2026-02-21 起，上期更早时不画虚线；资源无品牌分类时卡片说明；预设品牌 + 工具栏查询词冲突时卡片显示 `不能和查询词筛选同时用`。
- **页面分组**：0–50 个/站，每组 ≤100 条规则；新建填名称 + 每行一条规则，匹配方式 包含 / 完全匹配 / 开头是 / 结尾是 / 正则（RE2），任一命中即入组，不区分大小写；完全匹配 / 开头是填域名后部分（如 /pricing，对该资源所有子域生效），填完整 https:// URL 则只算该域；完全匹配 / 结尾是忽略尾部 `/`；一次粘贴多行每行一条；`不想要的页面` 排除优先；合并正则受 Search Console **4,000 字节**限制，超出保存时提示；编辑 / 删除需二次确认 `再点一次删除`；同名分组报错；点卡片把组应用为页面筛选并打开仪表盘；一个页面可属多组所以各组合计可超过全站；互动链接中接收者可见但不可改。
- **网站目录**：按第一层目录自动分组，有下级路径或 ≥2 页才算目录，首页单独 `/（首页）`，单页 URL 不显示；排除语言目录 / 子域名（资源本身是语言版本时不排除）；按所选期点击降序，先显 6 张，`显示全部 N 个目录` 展开；已在"我的预设"里的目录不重复；点卡片作为页面筛选打开仪表盘。网站 URL 无目录结构时建议改用页面分组。

### 7.10 主题分组（完整）

- 按站点保存，最多 **50 主题/站**、**100 规则/主题**；只存规则，指标每次实时读。
- 规则类型：包含（子串，不区分大小写）、完全匹配（整词相等）、开头是、结尾是、正则（RE2，不区分大小写；前瞻 / 后顾 / 反向引用保存时被拒）；任一规则命中即入主题。
- 排除规则（`不想要的查询词`）同五种写法，命中任一即排除，即使匹配主规则；展开主题后悬停查询词点 `排除` 会以"完全匹配"加入排除，只影响当前主题。主题行里排除词显示删除线标签。
- 规则与排除各自合并成一条正则，各自 ≤4,000 字节；错误文案：请填写主题名称 / 至少一条规则 / 每主题最多 100 条 / 正则无效或 RE2 不支持 `{pattern}` / 合并正则超 4,000 字节 / 同名主题已存在 / 已达 50 主题上限。
- 三种建主题方式：新建（名称 + 每行一词或正则）、高频词根（从**未归类**查询词自动提取 1-gram / 2-gram 与 CJK 词根，勾选一键建主题或 `+` 自定义）、MCP（`get_topic_clusters`、`save_topic_clusters`、`organize_topic_clusters`；后者是提示词；`save_topic_clusters` 按名称 upsert，未提及的主题不动，只有显式传 `delete_names` 才删除）。
- 汇总条：主题数、覆盖查询词数、已归类点击与展示（及占查询词总计比例）、未归类查询词数。
- 主题行：查询词数、点击、展示、CTR（总点击÷总展示）、排名（展示加权）及与上期变化；列头可排序。
- 展开主题：就地显示按点击 Top100 命中查询词，与主题指标列对齐；点词开详情；行尾外链按钮把该主题合并正则（含排除正则）应用到仪表盘。
- 口径：一词可命中多主题（与仪表盘正则筛选一致），主题合计可能超全站；按查询词维度数据不含匿名查询；单期 >100,000 查询词时基于 Top100,000。
- 趋势对比：最多 **8** 主题同图，默认勾选点击前 5；指标点击 / 展示 / CTR / 排名；粒度按日 / 按月；切片当前周期 / 90d / 6m / 12m（用已缓存 480 天序列）；下方 `按月明细` 并排列出各所选主题每月数值。
- 日期：汇总窗口跟随日期菜单 ≤480 天，上期紧邻同天数，>240 天无上期；工具栏筛选对汇总与趋势均生效，但**品牌分类与查询词正则不能同时用**——汇总表支持品牌筛选，趋势对比需先清空品牌筛选；Discover 不适用（仅 Web/Image/Video/News）。
- 2026-11-26 后续迭代：去掉 CSV 导入 / 导出；规则改为一行一条各自选类型；排除规则改名"不想要的查询词"。

### 7.11 索引情况（完整）

**（1）选 URL**：`Sitemap` 模式输入 sitemap URL 点加载；输入框下 `Search Console 中已提交：` 列出已提交 sitemap 可点选。规则：sitemap 必须在资源下（网址前缀资源同主机 + 端口；网域资源域名或其子域），否则 `Sitemap 必须在 {host} 下。` 且加载按钮禁用；自动去掉 `Sitemap:` 前缀；sitemap index 展开到最多 **50** 个子 sitemap，URL 去重；最多加载 **2,000** 个 URL，超出提示 `仅加载前 {n} 个 URL——还有更多`；读不了（网站防火墙等）时输入框下方显示具体原因（2026-10-08 修复为具体原因，支持 `.xml.gz` 与 BOM）。`粘贴 URL` 模式：每行一个（空格 / 逗号也可分隔），最多 2,000；不在资源下的忽略并计数（`忽略 {n} 条（格式不对或不在 {host} 下）`），去重，超出只取前 2,000。页面详情面板的 `检查收录` 把该页 URL 追加到粘贴列表并打开本页，点开始检查前不消耗配额。

**（2）跑检查**：`开始检查` 检查列表中今天未检查过的 URL，**每次 20 个**并发，显示进度条；`停止` 等已发送批次完成后停；离开页面也停。Google 每站每日 **2,000** 次 URL Inspection 配额，用完停止并提示 `该站点今日的 Google URL 检查配额已用完，检查已停止。配额每天重置。`

**（3）保存**：结果实时来自 Google，**只存本浏览器当天**，服务器不存（页面明确文案）；按站点 + URL 汇总，当天重加载同一 sitemap / 列表时已查过的 URL 跳过不耗配额；失败的下次重查。`清空结果` 二次确认后删除该站**今天全部**结果（不只当前列表），文案写明再查会重新耗配额。

**（4）结果表**：按钮筛选 全部 / 已索引 / 未索引 / 错误（请求失败时才有）；第二行按未索引原因各一个按钮，用 Google coverage state（如 `Crawled - currently not indexed`），按数量排序，选中后显示 Google 定义。四列 URL、STATUS、LAST CRAWL、INSPECT（打开 GSC 官方检查结果）。Google 选了不同 canonical 时状态下方显示规范网址，用户声明的规范不同时也显示。最近抓取显示"1 天前 / N 天前 / N 个月前 / N 年前"，悬停看日期。每次 50 行滚动加载。

**（5）18 种 coverage state 及官方定义（bundle 原文，逐条）**：

| 内部状态 | 中文 | Google 定义（中） |
|---|---|---|
| submittedIndexed | 已提交并已索引 | 此网址已提交，并已被 Google 编入索引。 |
| crawledNotIndexed | 已抓取 - 当前未索引 | Google 已抓取此网页，但目前没有编入索引。 |
| discoveredNotIndexed | 已发现 - 当前未索引 | Google 已经知道此网址，但还没有抓取。 |
| urlUnknown | Google 未知此 URL | Google 还没有发现过此网址。 |
| pageWithRedirect | 带重定向的页面 | 此网址重定向到其他网址，本身不编入索引。 |
| alternateCanonical | 具有正确规范标签的备用页面 | 此网页的规范标签指向另一个网址，Google 也把那个网址认作规范网址。 |
| duplicateNoCanonical | 重复且用户未指定规范网址 | 此网页没有声明规范网址，Google 认为它与另一个网页重复，选了那个网址作为规范网址。 |
| duplicateNotCanonical | 重复，提交的 URL 未被选为规范网址 | 此网址已提交，但 Google 选了另一个网址作为规范网址。 |
| duplicateUserCanonical | 重复，Google 选择了与用户不同的规范网址 | 此网页声明了规范网址，但 Google 选了另一个网址作为规范网址；此网址本身不编入索引。 |
| excludedNoindex | 被 noindex 标签排除 | Google 抓取时在网页的 robots meta 标签或 X-Robots-Tag 响应头里发现了 noindex。 |
| blockedRobots | 被 robots.txt 屏蔽 | 网站的 robots.txt 禁止 Googlebot 抓取此网址。 |
| forbidden | 因禁止访问（403）被屏蔽 | Google 抓取时服务器返回了 403。 |
| unauthorized | 因未授权请求（401）被屏蔽 | Google 抓取时服务器返回了 401（需要登录或授权）。 |
| notFound | 未找到 (404) | Google 抓取时服务器返回了 404。 |
| other4xx | 因其他 4xx 问题被屏蔽 | Google 抓取时服务器返回了 401、403、404 以外的 4xx 状态码。 |
| serverError | 服务器错误 (5xx) | Google 抓取时服务器返回了 5xx 错误。 |
| softNotFound | 软 404 | （bundle 有名称，未列定义） |
| redirectError | 重定向错误 | Google 跟随此网址的重定向时出错，例如重定向链过长、循环或指向无效网址。 |
| removalTool | 被网页移除工具屏蔽 | 此网址在 Search Console 的「移除」工具里有生效中的移除请求。 |
| unknown | 未知 | 检查结果里没有索引状态。 |

**（6）导出 CSV**：当前筛选的全部行，列含 URL、状态、索引状态、检查结论、最近抓取、抓取状态、编入索引状态、Google 与用户规范网址、富媒体结果、检查链接；手机不显示。分享报告可带上今天已检查结果，生成报告本身不检查任何 URL。

实测（账号 uaevape.store）：sitemap `/sitemap_index.xml`、`/sitemap.xml` 共 129 URL，全部检查后已索引 61 / 未索引 68；未索引细分：已抓取-当前未索引 37、已发现-当前未索引 15、Google 未知此 URL 11、带重定向 4、Excluded by noindex 1。

### 7.12 导出数据（完整）

- 一次请求维度 `query,page,device,country`，每行是一个四元组 + 点击 / 展示 / CTR / 排名；一次最多 **25,000** 行（大站只读前 25,000，无翻页）。
- 日期来自日期菜单 ≤16 个月，不含对比；搜索类型生效，Discover 隐藏查询词 / 设备 / 排名列且不写入 CSV；工具栏筛选 / 预设不影响本表。
- Page 列：网址前缀资源显示路径，网域资源显示主机名 + 路径。
- 列下筛选框（多列同时用时行需全部满足，停止输入后更新）：查询词 / 页面 = 不区分大小写正则，非法正则时红框并**退化为普通文本匹配**；页面匹配完整 URL（含 https:// 与主机）；点击 / 展示 / CTR / 排名 = Min / Max 两端都含，CTR 按百分数填（2.5 表示 2.5%）；设备 / 国家 = 匹配表中显示名或 Google 代码（mobile / usa）。
- 点列名排序再点反向；每次 100 行滚动加载。
- 导出 `gsc_export.csv`：列 `query,page,clicks,impressions,ctr,position,device,country`；page 完整 URL；ctr 百分数（1.2 = 1.2%）；device/country 用 Google 代码；按当前排序导出所有筛选后行（含未滚动到）；手机保留导出按钮且表格横向滚动首列固定。

### 7.13 变更笔记（完整）

- 按日期新→旧；每条卡片对比笔记日前后**天数相同**的两段 GSC 数据（全站或指定页面）。
- 表单字段：改动日期（默认今天）、标题（必填）、描述（选填）、适用于（所有页面 / 指定页面，完整 URL 每行一个，精确匹配）、谁能看到（只有我 / 这个网站的成员）、提醒我回看（不提醒 / 7 / 14 / 28 天后 / 选日期，最晚今天后 180 天，已过日期不能选；新建默认 28 天后）。
- 另两种入口：仪表盘电脑端点主图某天（新笔记日期为该日；图上范围内笔记显示 N 标记）；页面详情面板 `记一条笔记`（指定页面 + 该 URL 预填）。
- 卡片：左侧标题 / 日期 / 标签（所有页面 / 指定页面 / 共享标签）/ 提醒日 / 描述，悬停出编辑 / 删除（触屏常显），删除后可撤销；中间每日点击曲线，笔记前灰、笔记日起绿，笔记日红色虚线，下方写覆盖日期，悬停看当日点击；右侧四指标 `之前 → 之后` + 百分比（排名绿 ▲ = 数字变小；前值为 0 显示 `—`；无展示期 CTR / 排名 `—`）。
- 前后口径：`之后` = 笔记日次日到提醒日（未设提醒则 30 天），不超过最终数据最新日；`之前` = 同天数、到笔记前一天；笔记当天不属于任一段；笔记后无数据不显示对比；用网页搜索数据，CTR 总点击÷总展示、排名展示加权。
- 提醒：到期日侧边栏变更笔记出现红数字、首页该站卡片显示 `笔记提醒 {n}`；打开笔记页清零，到期的置顶并标 `到期`（停留页内有效）；改提醒日重设；提醒只给作者。
- 共享：设 `这个网站的成员` 后，对同一 GSC 资源有权限的 fuckseo 用户能看到笔记与作者名（无名字用邮箱）；他们看到 `From {name} 共享`，`查看` 只读，只有作者能改删；他们看不到提醒日且之后一律按 30 天算；作者侧标 `已共享`。批量：勾选自己的笔记 → 共享 / 取消共享 / 删除（他人共享笔记不可选）；批量删除需确认且**不可撤销**。
- 导入：CSV / TSV 或表格粘贴行（Excel 先另存 CSV）；列次 日期、标题、说明、页面网址（后两者可空），有表头按 `date/title/description/pages`（或中文）识别；日期 `2026-10-03` 或 `2026/10/3`；多个 URL 用空格或 `|` 分开；预览统计新增 / 重复（同日同标题）/ 早于 480 天 / 格式错误行；只新增、每次最多 **500**；导入笔记无提醒、仅自己可见；早于 480 天的笔记自动删除。
- API：`/api/notes` CRUD、`/api/notes/bulk`、`/api/notes/import`、`/api/notes/reminders`、`/api/notes/reminders/seen`、`/api/notes/metrics`；MCP `get_notes`（最近 50 条带前后数字，含他人共享）、`create_note`（只增）、`get_portfolio_notes`（全盘，零 GSC 配额）。

### 7.14 网站迁移（完整）

- 在迁移后站点打开，工具组 → 网站迁移 → 设置迁移（已有则修改）。字段：旧网址（账号任意资源，含当前站）、旧/新路径前缀（可选，路径如 /blog/ 匹配任意主机；URL 开头如 `https://blog.example.com/` 匹配完整 URL 开头；用于同一资源内 http→https 或子域→目录）、迁移日期（新 URL 上线首日）、改写规则（每行 `正则 => 替换`，作用于旧 URL 去前缀后的路径，`\1` 为第一分组，第一条改变路径的规则生效）、对照表（CSV/TSV ≤5,000 行，识别 from/to、old/new、source/target、Address/Redirect URL 列名，否则前两列）。设置存账号，每站一份，删除设置即清除；数字实时读不存。
- 对比天数 7 / 28 / 90；迁移前 = 迁移日前一天往前 N 天；最近 = 最终数据最新日往前 N 天且不早于迁移日；图上灰底标两段；数字按日均所以长度可不同；迁移早于 16 个月时无迁移前窗口。
- 四个数字：`迁移后`（最新数据是迁移后第几天）、`迁移前日均点击`、`最近日均点击`（旧 + 新合计）、`最近 ÷ 迁移前`、`旧网址最近日均展示`（下方为迁移前值）。
- 图：新站 / 旧站 / 合计每日点击，从迁移日前 **120 天**到最新日，标迁移日；新旧为同资源同页面时只有一条线。
- 页面配对顺序：对照表 → 改写规则 → 同路径（忽略 http/https、域名、www、两侧前缀、结尾斜杠）；只差 http/https 或 www 的旧 URL 合并。列：旧网址、迁移前点击/天、新网址、最近点击/天、变化、旧网址最近展示/天；规则 / 对照表配对的会标记。筛选：`新网址没有数据`、`只在新站`。
- 查询词表：迁移前旧站或最近新站有点击 / 展示的查询词，各段日均点击与平均排名、`排名变化`（最近−迁移前，负数变好）；筛选 `新站没有点击`、`只在新站`；匿名查询不在列表所以点击和小于上方总数。
- 网页搜索数据；顶部日期 / 筛选 / 预设在此页不生效；搜索框按 URL 或词筛选；导出当前显示行；每表最多 5,000 行（按点击或展示），GSC 读取达 100,000 行提示；手机两行且不显示导出。MCP `get_migration_compare` 提供同样对比（帮助页明确，未列入 28 工具表）。

### 7.15 分享（完整）

**（1）按钮分布**：仪表盘、内容衰退、新晋页面、排名追踪、排名机会、蚕食检测、语言分析、分组趋势、索引情况共 9 页；仪表盘需数据加载完才可点。

**（2）互动链接**：接收者看到只有这一站的只读 Fuck SEO，可在仪表盘 / 内容衰退 / 新晋页面 / 排名追踪（含分享人追踪词）/ 排名机会 / 蚕食检测 / 语言分析 / 分组趋势间切换；可改日期、对比、搜索类型、筛选，套用分享人预设，开详情面板，用仪表盘导出 CSV；看不到索引情况 / 导出数据 / 变更笔记 / 系统设置，图上不显示笔记，不能加追踪词 / 改预设 / 记笔记。页面用分享人 Google 授权实时读取；数据停在生成日最新一天，之后日期选不了；侧边栏显示 `只读的分享页面`、数据截止日、到期日；授权失效时显示提示。生成：备注 ≤50 字（仅自己可见）、有效期 1/7/30 天、生成链接 + 复制；按分享人界面语言打开。所有站点合计最多 **10** 条有效互动链接；满时点生成先请求确认撤销最早一条（`Revoke it and create`）。

**（3）报告**：按仪表盘当前日期 / 对比 / 搜索类型 / 筛选生成，顶部写明。`包含内容` 勾选项：指标总览、每日趋势图、查询词前 10、页面前 10、国家前 10、设备、周期内的笔记——默认除国家和设备外都勾。`其他页面` 板块：内容衰退、新晋页面、排名追踪、排名机会、蚕食检测、语言分析、分组趋势、索引情况；勾选后才加载；从对应页打开分享时自动勾上并置顶该板块；索引板块只用今天在索引页查过的 URL，不自行检查；Discover 下不提供查询词前 10、排名追踪、排名机会、蚕食检测。`说明（可选，显示在报告顶部）` 写给读者。宽屏预览可拖动板块排序、点 × 移除；每个板块最多 50 行并写明总数。

**（4）发送**：快照链接（备注 + 1/7/30 天 + 生成）：报告在浏览器内加密后上传，密钥在 `#` 后（浏览器不发 fragment），服务器只有密文；任何人凭完整链接免登录打开到到期；**生成后立刻复制，服务器不存密钥无法再次复制**；改动勾选板块会清空已显示链接。PDF：同报告下载 A4 PDF，发出无法收回。报告不更新。每人最多 **50** 条有效快照链接，每份加密报告 ≤1 MB，超出提示少勾板块。

**（5）管理**：分享弹窗列当前站各类有效链接（创建 / 到期时间）；系统设置 `已分享的链接` 列所有站点：互动链接可复制 / 撤销，快照只能撤销。撤销需二次确认 `再点一次撤销`，立即失效并显示 `链接已过期或已被撤销`。

---

## 8. 筛选系统完全语义

### 8.1 添加与组合（帮助页 2026-11-27 原文）

- 点顶栏 `筛选`（默认打开 `添加筛选` 标签），选 查询词 / 页面 / 国家 / 设备 / 品牌分类。
- 条件类型：`包含`、`等于`、`正则`、`不包含`、`非正则`。**页面默认正则**，其他默认包含。
- 输入值后点 `应用` 或回车。国家用 Google 三字母小写代码（usa、gbr）；设备 `DESKTOP` / `MOBILE` / `TABLET`。
- 点仪表盘国家 / 设备表某行 = 加一条 `等于` 该值筛选，并替换同维度原有筛选。
- 正则 / 非正则用 **Google RE2** 语法，**不支持 lookahead / lookbehind**；非法时菜单提示 `正则写法有误`，应用按钮禁用（bundle 另有 `This regular expression isn't valid` 文案）。
- 可加多条、同维度也可多条，行需**全部满足**。生效时筛选按钮变黄，菜单 `已生效` 列出各条，`×` 删除，下方继续 `添加筛选` / `预设与分组`。
- 筛选**不持久化**：切站或刷新即清空。筛选后某期无数据时仪表盘写明、列出当前筛选、提供 `清除筛选`。Discover 下查询词 / 设备 / 品牌筛选划掉不生效。

### 8.2 品牌分类（2026-11-18 引入）

- 用 Google 自己的分类：选 `品牌词` / `非品牌词`，不需填值或正则。
- 数据从 **2026-02-21** 起；更早无数据，图从该日起，上期早于该日时变化 `—`。
- Google 只对查询量与展示量足够的资源分类；未分类资源菜单写明且 `应用` 禁用；从预设套用的品牌筛选划掉不生效。
- **不能与查询词筛选同时用**（Google 限制）：有其中一种时另一种在添加筛选里灰掉；套用预设时一种替换另一种；品牌筛选只有一条，再加会替换。
- 排名追踪与新晋页面上品牌筛选划掉不生效（前者本身按词查、后者要对比前一年当时无分类）；Discover 下同样不生效。

### 8.3 生效范围矩阵

| 页面 | 筛选是否生效 |
|---|---|
| 仪表盘汇总 / 主图 / 表格 / 导出 CSV | 是 |
| 内容衰退 / 新晋页面 / 排名追踪 / 排名机会 / 蚕食检测 | 是（品牌在新晋、排名追踪除外） |
| 分组趋势 | 是，叠加在每个预设自身条件之上 |
| 主题分组汇总表 | 是；趋势对比视图需先清空品牌筛选（与查询词正则冲突） |
| 仪表盘查询统计图 / 详情面板 | 否 |
| 语言分析 | 否 |
| 导出数据 | 否（用表头下的独立筛选框） |
| 索引情况 / 变更笔记 / 系统设置 / 更新日志 / 主题图谱 / 对比词图谱 / 网站迁移 | 不显示筛选按钮 |

### 8.4 六个内置预设（完整匹配规则）

| 预设 | 条件 | 匹配内容 |
|---|---|---|
| Content Ideas 内容选题 | 查询词 · 正则 | 以 how / what / why / is / can 等疑问词开头（2026-10-04 改为整词匹配，canada / laptop / prefix 不再误命中） |
| Long-Tail Queries (5+ words) 长尾词（5 个词及以上） | 查询词 · 正则 | 5 个及以上单词（旧名"高意图长尾词（4+ 个词）"） |
| Comparison & Alternative Queries 对比与替代品搜索 | 查询词 · 正则 | 含 vs / versus / comparison / alternative / best / top / review / difference |
| Troubleshooting & Pain Points 故障排查与痛点 | 查询词 · 正则 | 含 error / issue / problem / fix / not working / failed / solve / unable to |
| Informational Broad Filter 资讯类宽泛过滤 | 查询词 · 正则 | 含 guide / tutorial / example / template / case study / ideas / strategy |
| Exclude Subdirectory Locales 排除子目录语言版本 | 页面 · 非正则 | 排除网址两条斜杠间任意两个小写字母（/de/、/fr/） |

旧版曾有"AI 类长句搜索"预设，2026-10-03 因与长尾词重复移除。

### 8.5 预设 / 分组管理

- 新建入口：分组趋势 → 我的预设 → `新建预设`，或 筛选 → 预设与分组 → `管理预设`。表单：名称、说明（选填）、条件（维度 / 运算符 / 值；品牌只能选品牌词 / 非品牌词）。`添加条件` 可加到 **5** 个，全部满足；不能同时含品牌与查询词条件。账户级最多 **50** 个，新预设排在末尾。
- 有 1–5 条筛选生效时菜单出现 `把这个筛选存为预设` / `把这 N 个筛选存为预设`，打开已填好的同一表单。
- 分组趋势预设卡片铅笔可编辑 / 删除（删除需二次确认 `再点一次删除`）；内置预设在编辑前跟随界面语言；删掉后 `恢复内置预设` 可加回。
- 预设账号级跨站共享；页面分组只属当前站。筛选 → 预设与分组可按名称或规则搜索，点条目替换同维度筛选、保留其他维度；条件全生效的条目高亮。
- 互动链接接收者可套用预设 / 页面分组但不能修改。
- 按钮文案约束：`Preset limit (50) reached. Delete one in Segment Trends first.` / `Couldn't load your presets, showing the built-in ones for now.`

---

## 9. MCP 服务与 28 工具逐项参数

### 9.1 连接与授权（帮助页原文）

- 地址：`https://fuckseo.io/api/mcp`（HTTP MCP，OAuth 保护）。
- 支持客户端：**Claude Desktop**（在其中加的连接器在 claude.ai 与手机 App 也可用）、**Claude Code**、**Codex**（CLI / IDE 插件 / 桌面版共用一份设置）。Cursor / ChatGPT 等其他 MCP 客户端不支持，无法完成登录授权。
- Claude Code：`claude mcp add --transport http --scope user fuckseo https://fuckseo.io/api/mcp`；Codex：`codex mcp add fuckseo --url https://fuckseo.io/api/mcp`，未开网页时 `codex mcp login fuckseo`，`/mcp` 检查连接。
- Claude Desktop：Customize → Connectors → + Add → Add custom connector，名称 `fuckseo`，网址上述，Continue → Add；出现 OAuth client 选项选 `Register automatically`；Connect → Google 登录 → Approve；聊天中 `+` → Connectors 打开。免费版只能加 1 个自定义连接器，Team/Enterprise 由管理员添加。
- 授权页：`Authorize access to your account`，显示客户端名、Deny / Approve；底部 `Signed in as` 指明将读取哪个 Google 账号的 GSC 资源，多账号须先切换再 Approve。
- 访问令牌 30 天有效，每次使用重新计 30 天，客户端可自行换新令牌无需再次同意。
- 已连接应用列出每个批准过的客户端与首次授权日；断开需确认，立即失效，再用需在客户端重连并授权；空态 `No AI clients connected yet.`
- 口径：多数工具支持 `resource`（property）、`days`、`type`（web 默认 / image / video / news / discover）；"上一周期"= 紧邻同天数；Discover 下基于查询词的工具报错。
- 缓存：结果保留到当天结束（北京时间）；`inspect_urls` 从不缓存且每个 URL 占 Google 每站每日检查配额。
- 读写边界：严格只读 GSC / Bing / Yandex；内部 `create_note` 与 `add_rank_tracking_keywords` 只能**追加**自己的新笔记 / 追踪词，不能修改删除已有笔记、他人共享笔记、追踪词或预设。只回答 Google 账号有权限的资源；`list_sites` 会带进最近新增资源。
- 用量：记录每天调用了哪些工具、各几次，不含 GSC 数据；用客户端也算使用，账号不会因不活跃被删。
- 可选参数传空值时按默认值处理（2026-10-08 修复前会查 1 天 / 返回 1 条 / 报错）。

### 9.2 28 个工具逐项（帮助页表格原文 + bundle / changelog 补充参数线索）

#### 组合 / 全盘类

1. **`list_sites`** — 返回 Search Console 资源列表、准确名称、用户设置的站点标签；支持可选 `tag` 过滤（2026-11-24 引入）。bundle changelog 原文：`MCP 的 list_sites 与 get_portfolio_summary 也已支持可选 tag 参数按分组查询`。
2. **`get_portfolio_summary`** — 一次汇总所有可访问资源（或按 `tag` / 显式 sites 筛选）的点击 / 展示变化；支持常规周期对比或按 Google 排名更新前后 14 天。2026-11-24 引入；返回全盘与各站两套数字，卡片曲线标推送区间。
3. **`get_portfolio_rank_tracking`** — 全盘（或按 `tag` / `site_urls`）所有配置了追踪词的站点：自动跳过无词站点，返回全盘排名分档、各站汇总、涨跌 Top 关键词、换页告警。2026-11-24 引入。
4. **`get_portfolio_notes`** — 全盘（或按 `tag` / `site_urls`）变更笔记与到期提醒；默认纯数据库读取**零 GSC 配额**；`only_due=true` 只看未读到期的提醒，`include_metrics=true` 附带前后 14 天数字。2026-11-24 引入。
5. **`get_portfolio_decay_overview`** — 多站扫描首 / 尾完整月的页面衰退；默认最多 **20** 站，上限 **50**，支持 `tag` / `site_urls`；返回各站衰退页面数、损失点击、跨站掉量 Top 页面。2026-11-24 引入。
6. **`get_migration_compare`**（帮助页站点迁移文末提及，28 工具表未列） — 与网站迁移页同样的旧站 / 新站对比。

#### 单站数据类

7. **`get_dashboard`** — 与上一周期对比的汇总、热门查询词 / 页面、Top20 国家与设备；默认 **28 天**，上限 **90 天**。
8. **`get_site_sparkline`** — 每日点击 / 展示 + 上一周期对应日；默认 **91 天**，上限 **480 天**。支持 Google 更新前后参数（bundle 对应 `update_start` / `update_end`）。
9. **`get_query_changes`** — 查询词按点击分类为 gained / lost / rising / falling / stable。
10. **`get_query_detail`** — 某查询词下排名页面及其每日排名。
11. **`get_page_detail`** — 某页面获得展示的查询词及其每日点击 / 展示。
12. **`get_decay_map`** — 月度热图，最近完整月点击 < 时间窗首月点击的页面；默认 **6 个月**；默认只看 sitemap 页面（2026-10-08 后页面列表默认不再去掉语言页，内容衰退仍只看 sitemap）。
13. **`get_new_pages`** — 最近 N 天首次展示的页面；默认 **90 天**。
14. **`get_rank_tracking`** — 追踪词排名与排名页面。
15. **`get_striking_distance`** — 平均排名 **3–20**（默认，2026-10-08 与网页对齐），按展示排序；返回真实总数（同日修复）。
16. **`get_cannibalization`** — ≥2 页获展示的查询词；返回真实总数（2026-10-08 修复）。
17. **`get_international_seo`** — 按语言版本的点击 / 展示与 Top 国家。
18. **`get_segment_trends`** — 每个保存预设的汇总；与网页一致，可选每日数据，跟随搜索类型，**每次最多 10 组**（2026-10-03 引入时说明）。
19. **`get_query_counting`** — 1-3 / 4-10 / 11-20 / 21+ 的不同查询词（或页面）数；网页端对应 `counting_type=page`。
20. **`get_core_update_impact`** — 某日期段后 14 天 vs 前 14 天的页面涨跌；2026-10-08 修复"所有页面都掉了时赢家列表仍列出掉了的页面"。
21. **`get_notes`** — 自己的 + 本站他人共享的笔记，最近 **50** 条带前后数字；2026-10-03 引入时说明最多 500 条。

#### 多引擎与写入类

22. **`inspect_urls`** — 实时 URL Inspection **1–10** 个 URL：索引状态、上次抓取、canonical；不缓存、每个 URL 占当日配额。
23. **`get_bing_search`** — Bing 搜索表现：与上一周期对比的汇总、热门 / 流失查询词与页面（需设置里已连接 Bing）。
24. **`get_bing_crawl`** — Bing 抓取统计、抓取问题 URL（含解码后的问题类型）、已提交 sitemap（需连接 Bing）。
25. **`get_yandex_links`** — Yandex 外链总数、历史趋势、最多 **1,000** 条样本外链（需连接 Yandex）。
26. **`get_yandex_indexing`** — Yandex 全站在搜页面数历史、每日新增 / 移除、抓取 HTTP 状态码分布、样本页面事件（需连接 Yandex；2026-11-24 随页面引入）。
27. **`create_note`** — 给站点追加变更笔记，可带提醒日期；只增不改不删。
28. **`add_rank_tracking_keywords`** — 追加追踪词；单次 ≤**100**、每站 ≤**1,000**。

**历史工具**：`get_yandex_broken` 已于 2026-11-24 移除（对应 Yandex"站内坏链"页面下线）。

### 9.3 七个提示词模板（原文名称）

1. Site performance summary 站点表现总结
2. Compare two date ranges 两个时间段对比
3. Before and after a note 笔记前后对比
4. Segment trends 分组趋势
5. Page data snapshot 单页数据快照
6. Multi-engine summary 三引擎数据汇总
7. Portfolio briefing 多站矩阵巡检简报（2026-11-24 随三个全盘工具加入）

每个模板告诉 AI 调哪些工具，并要求**只汇报数字、日期和口径，不给建议、不猜原因**；支持 prompts 的客户端列为斜杠命令（Claude Code）或 `+` 菜单（Claude Desktop）。bundle 中主题分组页另有 `organize_topic_clusters` 提示词，UI 文案：`Connected via MCP? Ask Claude or Codex to run the organize_topic_clusters prompt (or get_topic_clusters + save_topic_clusters) to organize this site automatically.`；帮助页 28 工具表未列这三个工具，属帮助文档滞后。

---

## 10. 数据口径、边界与限制总表

### 10.1 日期

- 预设范围截止到 SSC 有**最终数据**的最新日；按站点 + 搜索类型分别查，约每小时重查一次。Google 先发"fresh"初步数据后定稿，GSC 里最近一两天可能不在本站。
- GSC 保留约 16 个月 → 最长 480 天；自定义日期在最近 480 天到最终数据日之间原样使用。
- 按自然月的页面（内容衰退）截止到最后所有天都有最终数据的完整月。
- 互动分享链接只显示到生成日。
- 上一周期 >240 天不对比；同比仅 ≤116 天（更长显示 `最长 3 个月` 并灰掉）；固定比上期的页面（排名追踪、语言分析、分组趋势）同样 >240 天跳对比；对比段起点须在结束日前 480 天内。
- Bing 页：预设截止到 Bing 有数据最新日；自定义在 Bing 首末日间；对比起点早于 Bing 首日或超出 480 天不对比。Bing 关键词搜索量：对比起点早于该词最早周 6 天以上不对比。Yandex 历史同样受 480 天与首日约束。

### 10.2 汇总与变化

- 点击 / 展示 = 范围内逐日求和；CTR = 总点击 ÷ 总展示（非每日 CTR 平均）；排名 = 按展示加权，无展示日不计，数字小 = 靠前。
- 变化 =（本期−上期）÷上期×100；上期 0 → `—`；其他照实显示再大也显示。排名变化按名次，不是百分比；无展示期没有排名可比。绿 ▲ 变好、红 ▼ 变差（排名数字变小好）。
- 平均排名由保留一位小数的每日排名算出，末位小数可能与 GSC 略差。
- 按页面分组 / 筛选时 Google 每页分别计数：一次搜索出现两个页面，全站算 1 次、每页各算 1 次。

### 10.3 行数上限全表

| 页面 / 功能 | 上限 | 超限表现 |
|---|---|---|
| GSC 单次请求 | 25,000 行（按点击降序） | 需要更多时自动翻页到固定上限 |
| 仪表盘每期查询词 / 页面 | 各 500 | 滚动加载；不在 Top500 该期按 0 |
| 仪表盘国家 | Top20 | — |
| 仪表盘 CSV 每张表 | 25,000 行 | — |
| 查询统计拉取 | 每 30 天 50,000 行 | 长尾算匿名，只显点击 |
| 内容衰退 | 每月 100,000 页面 | 月份表头 `*` + 说明；0 可能只是没进前 10 万 |
| 排名机会 / 蚕食检测 | 100,000 「查询词 × 页面」 | 只取点击 Top10 万，提示可能漏词 / 排名略偏 |
| 排名追踪 | 100,000 行 | 部分数字不完整 |
| 新晋页面 | 列表最多 500；基准期 100,000 页；每日 150,000 行 | 老页可能误判为新页、首次展示日偏晚 |
| 索引情况 | 2,000 URL / 站 / 天（Google 配额） | 只取前 2,000；配额用完停止 |
| 导出数据 | 25,000 行单次 | 大站只读前 25,000 |
| 语言分析地区 / 蚕食 | 50,000 「页面 × 国家」 | 只统计 Top5 万；错位页面最多 500 |
| 主题分组 | 100,000 查询词；50 主题/站；100 规则/主题；每条正则 4,000 字节 | 基于 Top10 万 |
| 页面分组 | 50 组/站；100 规则/组；4,000 字节 | 保存时报错 |
| 预设 | 50 个/账号；每个 ≤5 条件 | 保存时提示 |
| 站点标签 | 10 个/站；标签名 32 字符 | `Up to 10 tags per site` |
| 追踪关键词 | 1,000/站；200 字符/词；MCP 单次 100 | 从末尾截断 |
| 互动链接 | 10 条/账号（全站合计） | 新建需撤销最早一条 |
| 快照链接 | 50 条/账号；1 MB/报告 | 提示少勾板块 |
| 报告板块 | 每板块 50 行 | 写明总数 |
| 笔记导入 / 保留 | 一次 500；只保留 480 天 | 更早自动删除 |
| 笔记提醒 | 7 / 14 / 28 天或最晚今天后 180 天 | 已过日期不可选 |
| 网站迁移对照表 / 页面 / 查询词 | 5,000 行/表；100,000 行读取 | 提示缺小数据 |
| 对比词图谱 | 250 次/小时/账号（约 20 图）；结果缓存 24h | 用完提示 / 重试 |
| Yandex 外链 / 事件样本 | 1,000 条 | 只显示前 1,000 |

### 10.4 匿名查询

- Google 为隐私不在查询词级数据列出极低频查询；它们只进按日期汇总，不进按查询词的行 → 行和小于总数；按查询词筛选时也不进总数。
- 仪表盘 `查询统计 → 匿名查询` 显示这部分点击 / 展示与占比；页面详情面板显示页面级匿名差额。
- 只按页面分组 / 筛选时**包含**匿名；页面 + 其他维度（如国家）一起分组时**不包含**。
- 行数上限未拉取的长尾也算匿名；此时只画点击（展示会明显虚高）。

### 10.5 Discover 差异

- GSC 的 Discover 数据无查询词、无排名、不能按设备拆分。
- 仪表盘隐藏排名与查询词 / 设备数据，查询统计仍可按页面？帮助页明确：查询统计不对比、不受筛选；Discover 下对应部分隐藏。
- 排名追踪 / 排名机会 / 蚕食检测显示 `Discover 没有查询词数据，这个页面只适用于网页、图片、视频和新闻。`
- 排名机会 / 蚕食 / 主题分组 / 图谱类不适用；新晋页面隐藏排名列；导出数据隐藏查询词 / 设备 / 排名列。
- 筛选菜单标明查询词 / 设备 / 品牌筛选划掉不生效；报告不提供查询词前 10 与三查询词页板块。

### 10.6 缓存与存储

- 服务端：同用户 + 站点 + 设置的 GSC / Bing / Yandex 响应缓存到当天结束（北京时间）；结束日期也是缓存键的一部分，出现新一天数据即重新请求。Bing 关键词每周数字与相关词分别按日期范围缓存。
- 浏览器：接口结果约 1 小时（IndexedDB `gsc_cache`，键前缀 `gsc_v10_<email>/`）；站点列表当天有效；登出清空。
- 索引检查结果：IndexedDB 按站点 + URL 存一整天；插件另在内存缓存 1 小时。
- 对比词联想：服务端 24 小时缓存，只存联想文本。
- 存账号的数据：Google / Bing / Yandex 授权（加密）、追踪词、笔记、分享链接、设置、标签、置顶、预设、页面分组、主题分组、迁移设置、用量记录、已读引导。GSC / Bing / Yandex 的**指标数据不入库**。

---

## 11. 浏览器插件 GSC Analytics

帮助页更新于 2026-11-28，原文要点：

1. **安装**：Chrome Web Store；新插件收在拼图图标下，固定图标即可常显；系统设置里的 `浏览器插件` 卡片也有链接。
2. **登录**：复用 fuckseo.io 登录状态（同浏览器先登录）；显示当前登录 Google 账号的数据，换账号需在网站里切。
3. **对应页面 / 站点**：读当前标签 URL 与页面声明的 `<link rel="canonical">`；流量查询用 canonical（若属于某个 GSC 资源），否则用标签 URL（GSC 按 canonical 记数据）；体检与"查 Google 收录"始终查**标签实际 URL**。站点取"包含该 URL 的最长网址前缀资源"，否则取覆盖域名的网域资源。未登录 / 无匹配资源时小窗直接进入体检，切回这一页 / 整站显示提示；标签不是网页（新标签页、浏览器设置页）时显示一行提示。
4. **三视图与日期**：这一页 / 整站 / 体检；前两者日期 7 / 28 / 90 天（默认 28，记住选择），截止最终数据日、网页搜索；体检下日期切换变成 `重新检测`。
5. **数字与图**：点击 / 展示 / CTR / 排名为本段合计，旁边是与上一同长周期的变化（绿 ▲ 好、红 ▼ 差，排名小好）；点数字切换下方按天曲线；体检发现问题时体检按钮出现红点并在曲线上方显示入口；一屏放下不滚动。页面在本段无数据时提示：GSC 按 Google 选的 canonical 记数据，本页 canonical 不同则这里显示 0。
6. **查询词**：这一页展示最多的 **100** 个（按点击排序），整站点击最多的 **500** 个；列点击 / 展示 / 排名 + 对比变化；显示小窗放得下的前几行，表下写总数，`打开完整面板` 看全部；有对比时可按点击筛选上升 / 下降 / 新增。
7. **查询统计**：点开时才加载；1-3 / 4-10 / 11-20 / 21+ 显示期内至少有一天排在该区间的不同查询词数与对比变化（上期 0 → `—`）；图按天堆叠，21+ 底部、1-3 顶部；这一页视图只统计本页查询词。
8. **体检（本地）**：
   - Google 裁决 vs 页面代码：显示本页声明的 canonical；自己资源可点 `查 Google 收录` 按需调用 1 次 URL Inspection（占当日 2,000 配额 1 次，浏览器内存缓存 1 小时），并排对比 Google 选定 canonical、收录状态、最近抓取日期、`GSC 详情 ↗`。
   - On-Page 审计：Title 长度、Title / H1 一致性、Description 长度、Robots（meta robots + X-Robots-Tag）、Hreflang（自引用 + 多语言路径提示）、Schema（JSON-LD 类型与语法）；`全部` / `仅问题` 筛选。
   - AI Readiness：同源匿名拉取原始 HTML 与渲染后 DOM 对比正文词数占比（无 JS 可见度）；解析同域 `/robots.txt` 对 **GPTBot、OAI-SearchBot、ClaudeBot、PerplexityBot、Google-Extended** 的放行状态。
   - `复制报告`：精简 Markdown 体检报告（含已查的 Google 裁决）写入剪贴板。
9. **记一条笔记**：表单日期（默认今天、不能未来）、标题、描述、适用于（这一页 / 所有页面）；保存到网站变更笔记；失败显示原因并给去网站记的链接。
10. **打开完整面板**：新标签打开 fuckseo.io；这一页 / 体检 → 该站 + 本页详情面板，整站 → 站点仪表盘。
11. **语言外观**：跟随系统设置界面语言或浏览器语言；深浅色跟随系统。
12. **数据边界**：只在点图标时运行；只把当前 URL + canonical 发给 fuckseo.io；页面元信息 / 原始 HTML 词数 / robots.txt 全本地处理不上传；保存日期选择，从网站读到的站点列表 / 语言 / 数字 / 收录结果在浏览器内存存 1 小时，按账号隔离，关浏览器或登出清除。

---

## 12. 更新日志：234 条功能演进全表

bundle 内嵌 `./entries/<YYYY-MM-DD-[HHMM]-slug>.ts` import map 共 **234** 条；排序规则 `date 降序 → id 中 HHMM → type（Tn: new/improved/fixed）→ id`；14 天内条目默认展开详情与截图，更早折叠。账号菜单徽标只数 `type=new` 且 ≤14 天。以下按日期给全部条目标题（中文原文，重复的同类小修以主题归纳，括号为数量）。

### 2026-09-30（2）
- 语言分析新增"国家详情"表；全新界面风格。

### 2026-10-01（8）
- 图表悬停浮框跟随鼠标、动画更快；仪表盘默认近 28 天 + 表格差值 + 新增/丢失/保留筛选；内容衰退最后一个月改为最近完整月；设置页列出已连接 MCP 客户端可单独断开；**新增新晋页面**；**新增排名追踪**；排名机会 / 蚕食点击行开详情侧栏；仪表盘 CTR 与平均排名改展示加权。

### 2026-10-02（23）
- 16:14 正则速查表可编辑 / 删除 / 自建、账号保存；16:47 GSC 新数据 1–2 小时内跟上；17:05 更新日志按时间排序、两周前折叠；17:45 曲线首次加载左到右绘出；17:47/18:20/18:21 站点卡去掉箭头、拖动排序与隐藏、依次绘出；18:54 日期切换按日期缩放过渡；19:23 打开更快；19:51 索引未索引原因中文化 + Google 规范网址显示；20:05 导出失败不再下载错误文件、错误可懂 + 重试、手机可用、记住日期范围 + URL 带上、⌘K / Ctrl K 与 Esc、标签页标题、Toast 撤销、翻译补齐、UI 细节统一；"更新日志"侧栏上线；反馈与交流卡片；排名追踪 CSV/TXT 导入（1,000/站）；侧栏新增"监控"分组；骨架屏。

### 2026-10-03（46）
- 06:18 监控分组顺序；06:21 日期菜单搜索类型 Web/Image/Video/News；06:37 热图按指标着色、导出按词换行、菜单更快、iPhone 输入不放大、手机点图不弹笔记、手机顶栏、站点下拉不透明；06:48 **Discover**；07:01 下拉淡入、手机页面标签、工具栏单行、触屏目标放大；07:35 手机停止追踪 ×、统计紧凑面板、表格随页滚动 + 首列固定、两行列表；08:03 Discover 下加载失败修复；08:20 返回键先关面板、页面标题、小字 ≥12px、统计面板；08:37 笔记前后图在笔记日接上；08:57 **笔记提醒**（7/14/28/自选，默认 28）、**分组趋势**页面；10:15 首页站点搜索、工具栏图标；11:06 移除"AI 类长句搜索"预设；11:21 **多 Google 账号切换**（最多 5）；11:55 曲线平滑；12:36 查询统计线加粗；12:55 侧栏四分组；13:22 添加到主屏；13:28 笔记图接上；13:30 MCP 搜索类型；13:32 笔记 tooltip；13:36 页面详情显示笔记、**仪表盘生成报告**；13:43 **笔记批量导入**；14:00 MCP 两工具（分组趋势 / 笔记）；14:03 MCP 四提示词；14:23 报告可加新晋 / 排名追踪 / 语言 / 分组板块；14:42 报告可加内容衰退 / 排名机会 / 蚕食 / 索引；15:28 **快照链接**（1/7/30 天，浏览器加密、密钥在 `#`）；15:58 加载像素猫；18:10 **互动链接**；18:14 设置页已分享链接；19:26 取消读取中文案 / 更新空白页修复；19:45 内容衰退行详情、PDF 直接下载；20:00 分享双标签；20:21 笔记独立页；20:22 设置页名字；20:35 报告补齐所有表格列；20:50 报告预览拖拽排序；21:00 8 个页面加分享按钮。

### 2026-10-04（38）
- 06:29 蚕食锚点合并；06:38 手机工具栏；06:39 导出筛选宽度；07:00 产品 / 文章页标记 + 一对排除；07:34 对比表同路径不合并；07:39/07:44 图表标题与页面标签；08:00 热图悬停；08:47 纯 URL 文案；09:38 图表头；12:14 预设整词匹配；12:30 反馈邮箱；12:56 app frame；12:57 热图 sticky 头；13:31 滚动条；13:35/13:37/13:38 新晋 / 排名追踪 / 导出去统计；14:49 新晋少两列；14:54 新用户更新日志；15:02 新晋最长 6 个月；15:04 引导便签；15:07 报告去首击用时；15:09 语言 + MCP 引导；15:16 去 tooltip；15:22 新晋导出 CSV；18:37 自定义日期生效；18:43 对比视图同日期；18:50 笔记 / 索引 / 语言修复；19:44 切页反馈；19:58 防双提交；20:00 内容衰退总计列；20:05 面板滑出动画 + 减少动态效果；20:15 中文文案统一；20:25 触屏图标；20:39 键盘可达；21:16 涨跌 ▲▼、日期格式统一。

### 2026-10-05（20）
- 07:10 站点图标背景；07:24 查询统计区间开关；07:37 对比 VS；07:38/07:39 导出对齐与面板卡片；08:21 加载变暗；08:25 图表日期缩放；08:30 语言分析 16 个月；10:28 笔记图标在曲线上；14:27 MCP 与网页对齐；14:30/14:50 登录取消 / 未验证应用文案；15:01 引导按账号；15:28/15:29 图标圆角 / 工具栏；17:25 **笔记共享给本站成员** + 批量操作；18:26 手机隐藏导入；18:36 排名追踪批量勾选停止追踪。

### 2026-10-06（14）
- 08:06 预设菜单不显整段正则；08:10 MCP 接入步骤可复制；08:13 更新日志小改进折叠；08:23 **仪表盘国家 / 设备表**；08:34 表格统一；08:51 无数据空态区分筛选；08:56 详情面板上下条 + 面板内跳转；09:05 详情面板加排名追踪 / 筛选；09:12 详情面板检查收录 / 记笔记；09:50 手机工具栏；10:17 图表边距；19:08 预设多条件 + 存为预设。

### 2026-10-07（10）
- 11:24 反馈行；12:21 详情面板打开页面；12:25 侧栏面板不切换；13:18 查询面板返回按钮；14:15 分组趋势去顶部对比图；14:21 索引 sitemap 点选；16:04 **对比周期虚线直接画在主图**；19:25 手机表格阴影 / 排名追踪去行内 ×。

### 2026-10-08（19）
- 06:15 关闭对比时表格联动；06:40 面板卡片按整体总数；06:55/07:05 1 天 / <7 天不再按 7 天算；07:15 导出表头排序；07:30 导出带筛选；07:45 曲线末尾不截断；08:00 sitemap 错误具体原因 + .xml.gz / BOM；08:10 内容衰退去后台分析 + 去 Age Days；08:30 报告 noCompare 文案；08:45 笔记无展示时 CTR / 排名 `—`；09:00 MCP 空参数按默认；09:15 **Google 更新彩色 G 标记**；11:46 站点卡展示；15:53 白底；16:46 **深色模式**。

### 2026-10-09（5）
- 08:15 **帮助中心上线**（28 篇中英双语）；09:27 帮助中心引导；16:25 查询统计默认只显 1–20。

### 2026-10-10 至 10-16（9）
- 12:13 内容衰退更快；13:15 新晋排除语言页；10-12 登录直达应用；10-15 18:40 **浏览器插件 GSC Analytics**、19:31 插件新界面、19:36 插件 1 小时缓存；10-16 侧栏无阴影、账号菜单进侧栏底部。

### 2026-10-17（6）
- 06:50 **Bing / Yandex 页面上线**；07:48 Bing 详情面板；07:57 Bing sitemap 列表；09:40 sitemap 索引展开不崩；11:20 Yandex 错误文案；13:01 Yandex 外链 CSV。

### 2026-11-02 / 11-16 / 11-18（5）
- 11-02 Bing 站点后加也能读；11-16 11:11 **主题图谱**、11:50 **对比词图谱**、12:30 图谱默认语言记忆；11-18 16:11 **品牌分类筛选**、17:14 登录取消文案。

### 2026-11-24（6）
- 06:28 **Yandex 索引与诊断 + MCP 工具**；07:45 移除 Yandex 站内坏链与 `get_yandex_broken`；09:33 **首页 Google 更新全盘对比 + `get_portfolio_summary` + 波动贡献拆解**；10:15 **站点标签 / 分组 + MCP tag**；10:50 仪表盘点日前后对比 + 详情面板 Bing/Yandex + 3 个全盘 MCP 工具 + `portfolio_briefing`。

### 2026-11-26（10）
- 15:05 **主题分组 + MCP 读写工具 + 高频词根**；18:00 **隐私模式**；19:06 **匿名查询视图**；19:12 页面详情匿名查询；19:25 点日"记笔记"按钮化；19:45 网站目录改趋势卡 + 排语言版本；19:54 **网站迁移**；20:05 主题排除词 + 三种新匹配方式；20:10 去 CSV 按按钮；20:25 规则一行一条 + "不想要的查询词"改名。

### 2026-11-27（2）
- 06:57 **分组趋势页面分组**；20:50 **预设并入筛选菜单 + 可搜索**。

### 截图资源
33 个条目 × 中英两版 = 66 张 PNG，全部位于 `https://raw.githubusercontent.com/tod-zhang/fuckseo-assets/main/changelog/<id>-<en|zh>.png`，如 `2026-10-01-mcp-clients-en.png`、`2026-11-26-1505-topic-clusters-zh.png`。早期（10-01 前）条目无截图。

---

## 13. CSS 与 UI 行为

视觉主题另有专门文档，此处只记录与**功能行为**相关的 CSS 证据（来自 `index-CjiEx0ee.css`，77,600 B）。

### 13.1 主题变量与 brutalist 边框

- CSS 中定义 `--nb-ink`、`--nb-paper`、`--nb-yellow`（黄 `#ffd60a` 在 JS Tailwind 类名里硬编码）、`--background`、`--foreground`、`--muted-foreground`、`--destructive` 等变量；按钮 `nb-btn`、卡片 `nb-card`、弹层 `nb-pop`、标签 `nb-tag`、浮签 `nb-tap-x`。
- 主按钮默认：`bg-[#ffd60a] text-[#111] font-semibold border-2 border-ink shadow-[3px_3px_0_0_var(--nb-ink)]`，hover 位移 -1px 且阴影变 4px，active 位移 +3px 且阴影消失；深色模式改为浅色线条、黄色选中块不变。
- 黑框圆角窗口（2026-10-04 引入）：侧栏与内容区包进同一 `app-frame`，侧滑详情 / 弹窗 / 手机菜单都在框内。
- `prefers-reduced-motion` 下 `@media` 禁用动画；CSSTransition 类 `animate-in fade-in slide-in-from-bottom-2` / `animate-out fade-out` 用于 Toast，200 ms 退出。
- 输入框 `nb-ctl` 黑描边；表格数字等宽对齐（`font-variant-numeric: tabular-nums` 类）；图表网格线暖灰；日期格式：图轴 `09/02`，表格 / 菜单 `2026年9月3日`，区间 `2026年9月2日 – 9月29日`，手机自定义日期短格式 `9/3–10/2`。

### 13.2 断点和响应式行为

- Tailwind 断点 `sm:`（≥640px）、`lg:`（≥1024px）；帮助中心导航 `grid-cols-1 sm:grid-cols-2 lg:grid-cols-3`。
- 手机（<sm）：侧栏收进左上菜单按钮；工具栏自动换行 / 合并一行（站点只显域名，预设 / 筛选只显图标）；页面标签条横向滚动，当前黄色；表格两行化（名称在上数字在下）或横向滚动首列固定；导出 CSV 按钮隐藏（**导出数据页保留**）；主题图谱 / 对比词图谱导出隐藏；手机窄屏隐藏 Yandex 事件表导出。
- 触屏设备：笔记编辑 / 删除、排名追踪删除按钮常显；主图点某天不弹笔记浮层（只显数值）。
- 顶部 `landing-nav` 滚动 >20px 时加 `nb-nav-scrolled` 类；帮助中心语言按钮 `min-w-16` 用 `font-mono`。
- 图表 hover tooltip `follow cursor`（2026-10-01）；图表高度变体 `h-full` / `min-h-[…]`。

### 13.3 DOM 可访问性行为

- Toast 容器 `aria-live="polite"`，错误条 `role="alert"`，普通 `role="status"`；最多同时 3 条，普通 3 秒消失，带 action / 错误 6 秒。
- 开关 `switch "隐私模式"` 为原生 `input[type=checkbox]`；详情面板可 `Tab` 聚焦、`Esc` 关闭；下拉菜单点外 / Esc 关闭。
- 表格行 `tabIndex=0`，`Enter` / `Space` 打开详情；排序表头 `Enter` 排序；站点卡 `⌘/Ctrl+点击` 新标签打开。
- 语言切换：帮助中心 `data-lang="zh"` 时 `div[data-l=zh]` 显示、`[data-l=en]` 隐藏；应用内 `document.documentElement.lang = zh-CN|en`。

## 14. 技术栈与架构推断

| 层 | 证据 | 判断 |
|---|---|---|
| 前端框架 | bundle 中 `c.useState/useEffect/useSyncExternalStore`、`a.jsx`、`forwardRef`、`React.lazy` + `__vite__mapDeps` | React 18 + Vite，代码分包（主包 + `ChangelogTab-bBqz3-a7.js` 等懒加载 chunk） |
| 动画 / 图表 | `animate-in/out`、`Ua()` morphData、`Xn` 渐变 `<linearGradient>`、SVG path 数据 | Framer Motion / motion-one 风格动画；自绘或 Recharts 风格 SVG 图表 |
| CSS | `Ks(...)` cva variants、Tailwind 类名与 CSS 变量 | Tailwind CSS + class-variance-authority + 自定义 brutalist 主题 |
| 状态 | 全局 `useSyncExternalStore` + Map 缓存 + IndexedDB | 轻量自建 store，无 Redux |
| 托管 | `POST /cdn-cgi/rum`、Cloudflare email-protection、`/cdn-cgi/scripts/.../email-decode.min.js` | Cloudflare Pages / Workers 边缘托管 |
| 统计 | `gtag/js?id=G-3LE3KLX4Z6`；主动去掉 URL fragment 保护分享密钥 | GA4 |
| 帮助中心 | `/_astro/ToolLayout.CeqlFiqd.css`、`data-l` 双语节点 | Astro 静态站，与 SPA 同域 |
| API | 76 处 `/api/*` 同源 REST；`X-Share-Token` 头；401 跳 `/login?next=` | 同源 Worker API，OAuth 2.1 + MCP 授权 |
| 数据 | 官方"数据库不存 GSC 数据"；服务端按日缓存 | GSC / Bing / Yandex API 为唯一事实源，缓存是性能层 |
| 认证 | Google OAuth（30 天滚动）、多账号（≤5）、Bing/Yandex 只读授权（加密存）、MCP OAuth 30 天令牌 | 标准 OAuth 2.x |
| 后端语言 / DB | 无法从前端确证；错误体为 `{error, detail, reason}` 风格 | 未知（可能是 Workers + KV/D1 或外部 DB） |

## 15. 对 go_seo 的借鉴清单（按优先级）

### P0 — 值得直接借鉴

1. **MCP 工具化**：把 go_seo 现有 30+ 报告类型包装成 MCP tools + 提示词模板，是最大杠杆。已有 `docs/reference/*.json` 结构化报告契约可作为工具返回 schema 基础。核心纪律："工具只给数字、日期和口径，不给建议、不猜原因"——这是避免 LLM 幻觉污染数据陈述的关键设计。
2. **波动贡献拆解**：对已加载的对比明细在浏览器本地做 Top-N 涨跌归因，零额外 API 调用，投入产出比极高。go_seo 的 update-correlation / segment-impact 报告可扩展此视图；注意显示"占已载入同向总变化的比例"而非全站比例，口径诚实。
3. **数据口径显式化**：CTR = 总点击÷总展示、排名展示加权、涨跌分母 0 显示 `—`、匿名查询可视化、行数上限标注、末位小数差异说明——这些诚实性设计比多一个图表更能建立信任。建议落成 go_seo 统一报告元数据（口径说明 + 数据截止日 + 行数上限提示）。
4. **按需实时检查 + 浏览器本地缓存**：URL Inspection 结果只存浏览器当天、按站点 + URL 去重、失败重试；规避服务端存储配额与合规问题。go_seo 可做同样的"检查器"工具页。
5. **预设 / 正则分组两层结构**：账号级跨站预设（≤50，每个 ≤5 条件）+ 站点级页面分组（≤50 组，每组 ≤100 规则），配 6 个内置模板；注意 GSC RE2 不支持前后查找、筛选 4,000 字节上限要在保存时校验。
6. **插件式 GEO / On-Page 体检**：把轻量高频检查（Title / H1 / Description / robots / hreflang / JSON-LD + AI 爬虫 robots 放行 + 原始 HTML vs 渲染 DOM 正文词数比）放浏览器本地，零服务端成本且隐私友好；"原始 HTML vs 渲染 DOM 词数比"是很有价值的 GEO 信号。go_seo 可采用"本地检查器 + 服务端深度审计"分层。

### P1 — 可借鉴但需改造

7. **多引擎只读接入**：Bing Webmaster / Yandex Webmaster 三引擎汇总，适合作为 provider 扩展；需处理各引擎站点匹配规则、日期口径差异、502 unreachable 特殊错误。
8. **主题分组由 Agent 整理**：`organize_topic_clusters` 提示词让 AI 读未归类词并按语义写回——"AI 写回用户数据"的安全范例（按名 upsert、只增不删、显式 `delete_names` 才删）。
9. **变更笔记 + 前后 14 天对比**：把时间轴事件与效果度量耦合；go_seo 已有 notes / update-correlation，可强化图表交互（点日建笔记、点笔记看对比、跳过基准日、对称缩窗）。
10. **分享链接**：互动只读链接（可撤销、数据冻结到生成日、服务端只见密文）+ 加密快照（密钥在 `#`、不存服务端不可二次复制）；`#` 不进 GA4 埋点这一细节尤其值得抄。
11. **账户级多 Google 账号 + 标签 / 置顶**：账号间数据隔离、标签驱动全盘汇总与排序，是 SaaS 多租户体验的成熟范式。

### P2 — 不建议照搬

12. Wikipedia 主题图谱 / "term vs" 图谱偏探索式营销，数据价值密度低；除非有明确场景优先级应低。
13. 全托管 SaaS + 用户自带 OAuth 不适合所有自部署场景；go_seo 应保留本地 SQLite 存储路径，把"实时 API + 当日缓存"作为可选 provider 策略。
14. 免费版限制自定义 MCP 连接器数量、Team/Enterprise 管理员配置等商业化策略与工程无关。
15. 像素猫加载动画、brutalist 黄黑主题等视觉偏好属另一文档范畴，不应直接套用到 go_seo。

## 16. 未解问题与后续验证

- 帮助页 28 工具表未列 `get_topic_clusters` / `save_topic_clusters` / `organize_topic_clusters` / `get_migration_compare`；前端 UI 与 changelog 明确存在，属帮助文档滞后。MCP 的完整 JSON Schema（参数类型、required、枚举）需在已授权客户端里执行 `tools/list` 才能拿到——前端 bundle 不含这部分（只出现工具名于 changelog 文案与主题分组提示）。
- 未验证 Team / Enterprise 定价；未连接 Bing / Yandex，故两引擎真实数据展示只能依据帮助页与 UI 代码推断。
- 后端语言 / DB / 缓存实现无法从前端确证；可用 `/api/*` 响应头（如 `cf-ray`、`server`）、错误体字段与 OAuth 元数据端点进一步验证。
- bundle 未做 sourcemap 反编译；若需要函数级逻辑（如筛选对象字段的实际命名）需找 `.map` 文件。已确认筛选以 JSON 数组序列化进 `filters=` query 参数，但对象内部键名在压缩代码中未定位到。
- 已确认前端 bundle 包含 969 条 i18n 原文、234 条 changelog 条目、76 处 API 引用、约 60 个端点路径；任何后续版本升级应重新抓取并 diff，尤其帮助页 Last updated（多数为 2026-10-09，最新为 2026-11-28 插件）。
- 视觉主题另有专门文档；本文档只覆盖功能行为与数据口径。

---

**相关文档**：[open-seo.md](open-seo.md) · [fire-your-seo-agency.md](fire-your-seo-agency.md) · [seo-prompt-master.md](seo-prompt-master.md) · [ultimate-seo-geo.md](ultimate-seo-geo.md) · [横向对比与规划建议](synthesis.md)
