# 竞品能力可见性对照分析

分析范围：`docs/competitive/` 下 9 份竞品文档、`docs/integration/00`–`04` 映射文档与 `README.md`/`ACCEPTANCE.md`、`docs/research/` 下 3 份画像与 `user-needs-web.md`。本文只做分析，不含代码改动。

出处格式：`文件名:行号`。`competitive/` 指 `docs/competitive/`，`integration/` 指 `docs/integration/`，`research/` 指 `docs/research/`。所引行号是**分析文档中的论断/证据**，不是上游仓库源码行号；凡文档未直接记载的，本文标为「推断」并给出推理依据，不冒充原文。

## 0. 先校正两处过强的任务预设

任务书里的两个说法，资料只支持弱化版本，必须先说明，否则后面的推理会建立在假前提上。

| 预设 | 资料实际支持 | 出处 |
|---|---|---|
| 「fuckseo.io 28 个 MCP 工具同时做成网页功能」 | 工具表 28 项与页面表高度同构，多处原文明确「同一能力、两个通道」，但**并非 28 个工具逐一对等拥有网页页面**：`get_portfolio_rank_tracking`、`get_portfolio_notes`、`get_portfolio_decay_overview` 三个全盘工具未见对应网页页。准确表述是「多数工具是既有网页能力的 MCP 封装，少数全盘工具为 MCP 独占」 | `competitive/fuckseo-io.md:761-794`、`competitive/fuckseo-io.md:70-91`、`competitive/fuckseo-io.md:667`、`competitive/fuckseo-io.md:782`、`competitive/fuckseo-io.md:928`、`competitive/fuckseo-io.md:952` |
| 「SaaS 靠网页获客 / SEO 流量 / 免费工具引流」 | 文档**没有**任何流量数字、渠道归因、转化率证据，也没有这句原话。能证明的只是「具备网页获客基础设施」：营销落地页 + GA4/Cloudflare RUM 埋点、28 篇中英双语帮助中心（可被搜索引擎收录）、免费版与 Team/Enterprise 分流、免登录分享链接。把「网页获客」称为已验证的主要获客渠道属于推断 | `competitive/fuckseo-io.md:325`、`competitive/fuckseo-io.md:1001`、`competitive/fuckseo-io.md:321`、`competitive/fuckseo-io.md:940`、`competitive/fuckseo-io.md:31`、`competitive/fuckseo-io.md:747`、`competitive/fuckseo-io.md:673-677`；「探索式营销」的原文定性见 `competitive/fuckseo-io.md:1029` |

另一处需要澄清：open-seo 并非「不铺 UI」。它有 77 个 UI 路由和完整仪表盘，其原文定位是「工具层是唯一能力入口，Web UI 只是同一套能力的第二个前端」——**不是没有 UI，而是 UI 不作为能力来源**。真正的差异是「UI 是不是获客与交付的主面」。`competitive/open-seo.md:9`、`competitive/open-seo.md:11`、`competitive/open-seo.md:39`、`competitive/open-seo.md:251-272`、`integration/03-audit-geo-mapping.md:67`

---

## 1. 能力暴露面逐项清单

### 1.1 fuckseo.io（闭源 SaaS，GSC 数据增强面板）

**做成网页界面的能力**

- 站点总览首页：GSC 资源卡片、13 周点击/展示双轴曲线与前 13 周虚线对比、域名/标签搜索（`⌘K`）、每站标签（≤10 个）、图钉置顶、顶部「对比 Google 更新」、空态引导 `competitive/fuckseo-io.md:59-68`
- 站内侧栏 18 个页面：仪表盘、内容衰退、新晋页面、排名追踪、排名机会、蚕食检测、主题图谱、对比词图谱、语言分析、分组趋势、主题分组、Bing 三页、Yandex 两页、索引检查、导出数据、变更笔记、网站迁移、系统设置/更新日志/帮助中心 `competitive/fuckseo-io.md:70-91`
- 页内交互型功能：波动贡献拆解 Top5 涨跌归因、查询统计与匿名查询视图、明细表五态筛选、详情面板「加入排名追踪/检查收录/记笔记/打开页面」 `competitive/fuckseo-io.md:136-146`
- 筛选系统：维度 + 5 种条件类型 + RE2 正则 + 品牌分类 + 6 内置预设 + 账号级预设/站点级分组 `competitive/fuckseo-io.md:687-701`
- 变更笔记：图上点日快捷建、7/14/28 天提醒、共享给本站成员、批量操作、CSV 导入 `competitive/fuckseo-io.md:649-656`
- 分享与导出：互动只读链接、加密快照链接、PDF 下载、报告板块拖拽排序（9 个页面有分享按钮） `competitive/fuckseo-io.md:669-679`
- 索引检查器：sitemap/粘贴 URL、20 并发、当日缓存、18 种 coverage state 中文解释、CSV 导出 `competitive/fuckseo-io.md:601-636`
- 浏览器插件 GSC Analytics：本页/整站/体检三视图、On-Page 审计、AI Readiness（HTML vs DOM 词数比 + 5 个 AI 爬虫 robots 放行） `competitive/fuckseo-io.md:885-904`
- 站外网页资产：28 篇帮助中心文章、营销落地页 `competitive/fuckseo-io.md:121`、`competitive/fuckseo-io.md:325`

**只在 MCP / API 暴露（28 工具表原文）**

- 全盘类：`list_sites`、`get_portfolio_summary`、`get_portfolio_rank_tracking`、`get_portfolio_notes`、`get_portfolio_decay_overview` `competitive/fuckseo-io.md:761-765`
- 单站数据：`get_dashboard`、`get_site_sparkline`、`get_query_changes`、`get_query_detail`、`get_page_detail`、`get_decay_map`、`get_new_pages`、`get_rank_tracking`、`get_striking_distance`、`get_cannibalization`、`get_international_seo`、`get_segment_trends`、`get_query_counting`、`get_core_update_impact`、`get_notes` `competitive/fuckseo-io.md:770-784`
- 多引擎与写入：`inspect_urls`、`get_bing_search`、`get_bing_crawl`、`get_yandex_links`、`get_yandex_indexing`、`create_note`、`add_rank_tracking_keywords` `competitive/fuckseo-io.md:788-794`
- 帮助页 28 表之外：`get_topic_clusters`、`save_topic_clusters`、`organize_topic_clusters`、`get_migration_compare` `competitive/fuckseo-io.md:590`、`competitive/fuckseo-io.md:667`、`competitive/fuckseo-io.md:808`
- 7 个提示词模板（只汇报数字、日期、口径，不给建议、不猜原因） `competitive/fuckseo-io.md:800-808`
- 文档未描述独立 CLI 产品；`claude mcp add` 是客户端侧添加连接器命令，不是该产品的 CLI `competitive/fuckseo-io.md:746`

**明确不暴露 / 刻意收窄**

- 严格只读 GSC/Bing/Yandex；两个写工具只能追加自己的新内容，不能改删已有内容或他人内容 `competitive/fuckseo-io.md:753`
- 分享只读接收者看不到索引检查/导出/笔记/设置，不能写入；Bing/Yandex 页与主题图谱/对比词图谱不进分享链接 `competitive/fuckseo-io.md:673`、`competitive/fuckseo-io.md:238-270`、`competitive/fuckseo-io.md:222`
- Discover 下基于查询词的工具报错；网页隐藏查询词/排名/设备 `competitive/fuckseo-io.md:751`、`competitive/fuckseo-io.md:872-873`
- 数据库不存 GSC 数据，索引检查结果只存浏览器当天，插件不上传页面元信息/原始 HTML/robots.txt `competitive/fuckseo-io.md:29`、`competitive/fuckseo-io.md:605`、`competitive/fuckseo-io.md:904`
- 仅支持 Claude Desktop/Claude Code/Codex 三类 MCP 客户端；免费版只能加 1 个自定义连接器 `competitive/fuckseo-io.md:745`、`competitive/fuckseo-io.md:747`

**双通道的证据链**：工具表与页面表逐项同构；`get_query_counting` 网页对应 `counting_type=page`、`get_migration_compare` 与迁移页是同样对比、`get_striking_distance` 默认 3–20 与网页对齐、`get_segment_trends` 与网页一致、changelog 写有「MCP 与网页对齐」 `competitive/fuckseo-io.md:782`、`competitive/fuckseo-io.md:667`、`competitive/fuckseo-io.md:778`、`competitive/fuckseo-io.md:781`、`competitive/fuckseo-io.md:928`。差异是口径而非通道缺失：UI 衰退固定 12 月、MCP 默认 6 月；UI 索引检查 20 并发、MCP `inspect_urls` 只 1–10 URL 且不缓存耗配额 `competitive/fuckseo-io.md:775`、`competitive/fuckseo-io.md:347`、`competitive/fuckseo-io.md:603`、`competitive/fuckseo-io.md:788`。网页独有：波动贡献拆解（本地计算，无对应工具名）、主题/对比词图谱、导出页、分享、插件 `competitive/fuckseo-io.md:140`、`competitive/fuckseo-io.md:205-222`、`competitive/fuckseo-io.md:638-645`、`competitive/fuckseo-io.md:669-679`。

### 1.2 open-seo（开源 SaaS，Agent-first 数据服务）

**做成网页界面的能力**：仪表盘、项目切换与归档、关键词研究、域名/竞对概览、反链、排名追踪配置与详情、站点审计启动与结果、AI 可见性 tracker、提示词探索器、本地商家与地图热力、GSC 第一方数据、SAM 内置聊天、报告列表/详情/模板/分享、项目记忆编辑、Agent setup 安装指引、计费与认证 `competitive/open-seo.md:253-270`。UI 是薄层，业务逻辑在 `src/client/features/*/page/`，路由文件仅 40 行 `competitive/open-seo.md:272`。另有 MCP Apps widget 两个：`show_serp_results`、`show_search_console_performance` `competitive/open-seo.md:132`、`competitive/open-seo.md:136`。

**只在 MCP / API / Agent Skills 暴露**

- 87 个 MCP 工具按域分组：身份与项目 7、关键词 8、竞对/反链 4、SERP 3、AI Visibility 16、排名追踪 9、Local SEO 10、GSC 5、GA4 12、站点审计 7、报告 8、`submit_indexnow_urls` `competitive/open-seo.md:123-140`
- 工具带 `readOnlyHint`/`destructiveHint`/`openWorldHint` 注解与可校验输出 schema，供 dispatcher 做审批分类 `competitive/open-seo.md:142`、`competitive/open-seo.md:233`、`competitive/open-seo.md:278`
- HTTP 机器入口：`/.well-known/*`、Autumn webhook、CSP report、OAuth callback、地图瓦片代理、`/api/standalone/*`、SAM WebSocket `competitive/open-seo.md:119-121`
- 28 个 `SKILL.md`，公开 SEO skill 12 个；Skill 是「纯 Markdown，由 Agent 本地加载，服务端不分发」 `competitive/open-seo.md:54`、`competitive/open-seo.md:151`、`competitive/open-seo.md:168`
- 按次计费的 DataForSEO 能力：没有 price estimator 的 client entry 编译不过；`estimate_*_cost` 在执行前给上界 `competitive/open-seo.md:191-193`、`competitive/open-seo.md:211-212`

**明确不暴露**：内部维护 skill（papercuts、evaluate-skill、observability-triage、review-*）不进插件，`pnpm sync-plugin-skills` + CI 防误发 `competitive/open-seo.md:151-152`；`AUTH_MODE=everyapp` 下应用自己不提供 MCP `competitive/open-seo.md:174`、`competitive/open-seo.md:222`；`web` 只监听 127.0.0.1、crawl-gateway 不支持抓内网 `competitive/open-seo.md:224`；明确不能购买 credits 或扣卡 `competitive/open-seo.md:144`。

### 1.3 seo-prompt-master（零依赖 CLI + Skill，**零 UI**）

- **界面能力：无**。四种交付物全部是文件形态：19 篇知识库 md、写入目标项目 agent 入口文件的 skill、47 行 prompt CSV、两个可执行 CLI `competitive/seo-prompt-master.md:15-20`
- CLI：`tools/seo-audit.mjs`（80 KB 全量审计）、`tools/seo-smoke.sh`（10 秒熔断）；参数 `--json <file>`/`--md <file>`、`--fail-on`、`--max`、`--concurrency`、`--timeout` 等；失败非零退出可 gate CI `competitive/seo-prompt-master.md:9`、`competitive/seo-prompt-master.md:20`、`competitive/seo-prompt-master.md:22-35`
- 进度写入 Markdown 文件：`ROUTES-INVENTORY.md`、`SEO-AUDIT-PROGRESS.md`，context reset 后可恢复 `competitive/seo-prompt-master.md:69`、`competitive/seo-prompt-master.md:84`
- 分发：`npm bin` + `npx github:...`，`install.sh` 写入 `.claude/skills/`、`AGENTS.md`、`.cursor/rules/`、`GEMINI.md`、`.github/copilot-instructions.md` `competitive/seo-prompt-master.md:78`、`competitive/seo-prompt-master.md:18`
- 不暴露：内容质量、站外权威、真实字段 CWV 明确「看不到」，100 分不等于会排名，站外免责声明强制写进报告 `competitive/seo-prompt-master.md:96`、`competitive/seo-prompt-master.md:63`

### 1.4 ultimate-seo-geo（脚本集 + Agent 配置 + GitHub Action，**零 UI**）

- **界面能力：无**。打包的是章节、参考文档、70+ Python 脚本、报告模板、Action、eval `competitive/ultimate-seo-geo.md:9`
- CLI/脚本：`generate_report.py` 输出 HTML/XLSX/PDF，带 `--quick`/`--json`/`--digest`/`--previous`/`--fail-under`/`--fail-on`；`render_report.py`、`report_lint.py`、`brief.py` `competitive/ultimate-seo-geo.md:31`
- 三层渐进披露：`AGENTS.md`（32 KB，卡在 Codex `project_doc_max_bytes` 内）→ `SKILL.md` 路由壳 → `references/procedures/01`–`26` + scripts；平台全是 agent 入口 `competitive/ultimate-seo-geo.md:60`、`competitive/ultimate-seo-geo.md:61`
- GitHub Action composite 输出 score/result/summary-path/digest-path/report-path/exit-code（0/1/3），附 `seo-gate.yml`、`seo-monitor.yml` 示例 `competitive/ultimate-seo-geo.md:63`
- 不暴露：竞品站点仅表层抓取 ≤20 页、禁止 /100 分数、全部标「External Observation Only」 `competitive/ultimate-seo-geo.md:20`；`--quick` 不是 Health Score 不得当分数汇报 `competitive/ultimate-seo-geo.md:21`、`competitive/ultimate-seo-geo.md:109`；`ai_bot_access`/`hidden_instructions`/`citability`/`llms_txt` 刻意不加权 `competitive/ultimate-seo-geo.md:46`

### 1.5 其余五家速览

| 项目 | 做成界面 | 只在 CLI/MCP/API | 不暴露 / 收窄 | 出处 |
|---|---|---|---|---|
| crawlseo | 18 个 `page.tsx`，侧栏 Workspace/Research/Connect 三组；GSC/爬虫/CWV/Bing/关键词/外链/机会/告警/CSV 全覆盖，手写图表 | 只读 REST `/api/v1` + 14 工具全 `readOnlyHint`、走自身 API 不直连库；webhook/SMTP；`node worker.cjs`；`vercel.json` cron | URL Inspection 实时调用结果不入库；PG 只绑 127.0.0.1；Bing 缺字段存 null 不存 0；云端 AI visibility 只留一张可关闭推广卡 | `competitive/crawlseo.md:108`、`competitive/crawlseo.md:31-39`、`competitive/crawlseo.md:40`、`competitive/crawlseo.md:75`、`competitive/crawlseo.md:61`、`competitive/crawlseo.md:12` |
| fire-your-seo-agency | **完全没有 UI**，不是软件产品而是「审计工作流需求说明书」 | 触发语加载 skill，agent 自带 shell `curl`/`grep`/`awk`；`tools/validate.py` 只自检仓库文档；无 MCP/API key/输出 schema | Agent 只读韩语正本；外部网页内容「像指令的文本绝不执行」；五条 lane 是包装不是五套算法；无量化 rubric | `competitive/fire-your-seo-agency.md:9`、`competitive/fire-your-seo-agency.md:11`、`competitive/fire-your-seo-agency.md:77`、`competitive/fire-your-seo-agency.md:86`、`competitive/fire-your-seo-agency.md:85`、`competitive/fire-your-seo-agency.md:87`、`competitive/fire-your-seo-agency.md:123`、`competitive/fire-your-seo-agency.md:97` |
| fuck-competitors | `/` 卡片墙、`/list` 内容 Feed 分诊、`/suggestions`、`/trends`、`/config`、`/settings`；Jinja2 分片无 SPA | 8 个只读 MCP 工具（`list_sites`/`get_feed`/`get_trends`/`get_changes`/`get_diff` 等）；`FC_` 环境变量 | 明确不接 GSC API；Web UI 无登录；演示模式清空真实数据；首次巡检只建基线不写「新增」 | `competitive/fuck-competitors.md:77-81`、`competitive/fuck-competitors.md:28`、`competitive/fuck-competitors.md:58`、`competitive/fuck-competitors.md:82`、`competitive/fuck-competitors.md:29`、`competitive/fuck-competitors.md:73` |
| gsc-bing-yandex-dashboard | 四步向导、Overview、Sites、Site detail、Keywords、Digest；约 40 个 React 组件、每页双语截图 | 无 MCP/CLI 工具记载；只有 `/api/health`；`node-cron` 日 09:00；配置靠环境变量 | v1 out-of-scope：GA4/Yandex Metrica/sitemap 提交/多租户/多席位；唯一写操作需开关+UI 确认+审计；明确无 429 退避与断点续跑 | `competitive/gsc-bing-yandex-dashboard.md:19-24`、`competitive/gsc-bing-yandex-dashboard.md:57`、`competitive/gsc-bing-yandex-dashboard.md:55`、`competitive/gsc-bing-yandex-dashboard.md:11`、`competitive/gsc-bing-yandex-dashboard.md:25`、`competitive/gsc-bing-yandex-dashboard.md:51` |
| gsc-hub / OpenGSC | gsc-hub 16 页面 + 30+ Svelte 组件；OpenGSC GSC 仪表盘、四项原生分析、GA4/Clarity/排名/AEO/反链/审计全进 UI | gsc-hub 7 GET + 1 POST Machine API、9 只读 MCP 工具、5 个 agent skill；OpenGSC `/api/mcp`、Route Handler、进程内 cron | gsc-hub「所有阈值是有意常量、不对用户开放配置，避免 UI 膨胀」，GSC 响应永不落盘；OpenGSC 无多租户，高风险 PBN/cloaking 模块应隔离 | `competitive/gsc-hub.md:117`、`competitive/gsc-hub.md:39-40`、`competitive/gsc-hub.md:113`、`competitive/gsc-hub.md:16`、`competitive/open-gsc.md:17-20`、`competitive/open-gsc.md:27`、`competitive/open-gsc.md:11`、`competitive/open-gsc.md:94` |

---

## 2. 三种「为什么」的重点对照

### 2.1 fuckseo.io：为什么多数工具同时做成网页功能

**直接答案：它不是「工具多了所以顺便做网页」，而是 SaaS 形态下网页就是交付主面，MCP 是把同一批能力再包一层给 AI 客户端。**

- 形态决定：托管闭源 SaaS，Google OAuth 浏览器登录，用户自带授权、服务端不存 GSC 数据 `competitive/synthesis.md:9`、`competitive/fuckseo-io.md:126`、`competitive/fuckseo-io.md:29`
- 网页侧完整具备「陌生人可进入、可自助评估、可持续回访」的表面：营销落地页 + 埋点、28 篇结构化帮助中心（每页标题为 `How every page in Fuck SEO works`，带 Last updated）、免费版、免登录分享链接、更新日志 `competitive/fuckseo-io.md:325`、`competitive/fuckseo-io.md:1001`、`competitive/fuckseo-io.md:321`、`competitive/fuckseo-io.md:940`、`competitive/fuckseo-io.md:31`、`competitive/fuckseo-io.md:673`、`competitive/fuckseo-io.md:91`
- 免费且低价值密度的图谱页被文档定性为「偏探索式营销，数据价值密度低」——这是**推断其网页有获客意图**的最强原文线索，但文档没有给出流量数据 `competitive/fuckseo-io.md:555`、`competitive/fuckseo-io.md:1029`、`competitive/fuckseo-io.md:1030`
- 判断权留给人：7 个提示词模板要求 AI「只汇报数字、日期和口径，不给建议、不猜原因」；口径不确定性（匿名查询行数上限、Discover 无查询词、Bing 抓取数字口径不明、衰退 0 的可能含义）显式写在界面上 `competitive/fuckseo-io.md:808`、`competitive/fuckseo-io.md:862-865`、`competitive/fuckseo-io.md:869`、`competitive/fuckseo-io.md:263`、`competitive/fuckseo-io.md:161`；synthesis 把这条列为 P0 纪律 `competitive/synthesis.md:29`、`competitive/synthesis.md:60`、`competitive/synthesis.md:71`

结论边界：资料能证明「具备网页获客基础设施」，**不能证明**网页获客是已验证的主要渠道；能证明「多数工具与网页同构」，**不能证明** 28 个工具全部有网页页。

### 2.2 open-seo：为什么 87 个工具靠 Agent Skills，不把工具铺成 UI

**直接答案：因为它的「用户」首先是 Agent，UI 是第二个前端；工作流的编排层是 Markdown Skill 而不是页面。**

- 原文定位：「以 AI Agent 为第一用户、以 MCP 为数据平面、以 Skills 为工作流编排层」；「工具层是唯一能力入口」 `competitive/open-seo.md:9`、`competitive/open-seo.md:11`
- 一份注册清单服务多前端：`registerOpenSeoTools` 同时供 MCP server 与 Every App gateway 使用，新增工具必须同时进两处——UI 不是能力来源，只是消费者 `competitive/open-seo.md:125`、`competitive/open-seo.md:278`
- 激活指标围绕 MCP 而非页面：`organizationActivationState` 记 `firstMcpAuthorizedAt`、`firstMcpToolCallAt`，永不回退；onboarding 第一张卡是 MCP 连接卡；注册来源含 `mcp` 与 `agent`；Guest 流程处理「用户在 AI 客户端点连接但浏览器无会话」 `competitive/open-seo.md:65`、`competitive/open-seo.md:253`、`competitive/open-seo.md:64`、`competitive/open-seo.md:178`
- Skill 是本地 Markdown、服务端不分发；正文固定 Goal → Required inputs → Project context → OpenSEO MCP tools → Workflow → Output format → Guardrails，把省钱策略和边界写进 prompt 而不是 UI `competitive/open-seo.md:168`、`competitive/open-seo.md:156-162`。作者明知三处手维护清单是「主要维护成本」仍选择此架构 `competitive/open-seo.md:168`
- 调用频率与成本决定形态：六条主工作流多为按次计费；1000 credits = $1、托管加价 28%；没有 price estimator 的 client entry 编译不过；>2000 credits 批量操作要先问用户；cron `*/5 * * * *` 跑排名与 AI 检查 `competitive/open-seo.md:21-26`、`competitive/open-seo.md:49`、`competitive/open-seo.md:191-193`、`competitive/open-seo.md:144`、`competitive/open-seo.md:44`
- 结果由程序消费：每个工具有 Zod 输入/输出 schema + 契约测试，为不支持 MCP Apps 的客户端提供第二套去掉 `resultId` 的 schema；`seo-report` skill 36 KB 规定报告骨架并要求写明「数据来自哪个 MCP 工具、哪些未确立」，报告不发问句、提问留在聊天 `competitive/open-seo.md:125`、`competitive/open-seo.md:142`、`competitive/open-seo.md:242`、`competitive/open-seo.md:177`、`competitive/open-seo.md:164`
- 工具数量不是卖点：分析文档自己承认 87 工具带来 schema token 压力，建议 go_seo「借鉴工具结构，不借鉴工具数量」 `competitive/open-seo.md:294`、`competitive/open-seo.md:11`、`user-needs-web.md:756`

### 2.3 seo-prompt-master / ultimate-seo-geo：零 UI 为什么仍有用户

**直接答案：因为它们卖的不是「看数据」，而是「可 gate 的确定性检查 + 可提交的文件产物」；用户是开发者，消费方式是 CI 和仓库，不是界面。**

- CLI gate 是核心价值：前者两个工具失败非零退出、`--fail-on` 默认 P1、可直接 gate CI `competitive/seo-prompt-master.md:20`、`competitive/seo-prompt-master.md:32`、`competitive/seo-prompt-master.md:102`；后者 Action 输出 exit-code 0/1/3，附 PR 卡口与每周审计示例 `competitive/ultimate-seo-geo.md:63`
- 报告文件就是产品：前者 `--json`/`--md` 输出，README 直接展示坏 fixture 上的真实输出 SEO 43/100、GEO 36/100，每条 finding 带 `Rule: docs/XX` 链接到官方依据 `competitive/seo-prompt-master.md:30`、`competitive/seo-prompt-master.md:77`、`competitive/seo-prompt-master.md:91`；后者输出 HTML/XLSX/PDF 与 `--digest`，并有 `report_lint.py` 做契约校验 `competitive/ultimate-seo-geo.md:31`、`competitive/ultimate-seo-geo.md:72`
- 用户是开发者的硬证据：零 npm 依赖、零账号、零 API key，Node ≥18 即可；`install.sh` 写的是 `.claude/skills/`、`AGENTS.md`、`.cursor/rules/` 等仓库文件；工作流 Phase 4 要求每改一次跑 typecheck/lint/build 再重新抓取验证；阶段间「不停下来汇报，除非无法访问仓库/构建或需要产品决策」 `competitive/seo-prompt-master.md:100`、`competitive/seo-prompt-master.md:78`、`competitive/seo-prompt-master.md:18`、`competitive/seo-prompt-master.md:69`、`competitive/seo-prompt-master.md:83`、`competitive/seo-prompt-master.md:84`；后者的 `AGENTS.md` 32 KB 卡在 Codex 上下文上限且有测试守住，17 场景/74 断言 eval `competitive/ultimate-seo-geo.md:60`、`competitive/ultimate-seo-geo.md:64`
- 「可见」的表面是文件而非界面：示例报告文本、知识库 md、prompt CSV、HTML 报告模板、GitHub Action 示例配置 `competitive/seo-prompt-master.md:77`、`competitive/seo-prompt-master.md:17`、`competitive/seo-prompt-master.md:19`、`competitive/ultimate-seo-geo.md:72`、`competitive/ultimate-seo-geo.md:63`
- 人眼判断被收缩到少数关口：产品决策、High-Risk 改动确认（robots.txt/canonical/重定向/noindex/hreflang）、需用户事实的 Decision 模式；证据不足时写 `not measured`/`too few runs`，把判断权交回人 `competitive/seo-prompt-master.md:84`、`competitive/ultimate-seo-geo.md:19`、`competitive/ultimate-seo-geo.md:56`、`competitive/ultimate-seo-geo.md:54`

---

## 3. 「什么时候该可见」判据

四条判据按优先级排列；前两条决定是否该做，后两条决定做多深。

| 判据 | 该暴露为界面 | 不该暴露为界面（留在 CLI/MCP/文件） | 依据 |
|---|---|---|---|
| **产品形态** | SaaS/托管网页：网页是获客与交付主面，能力必须可在网页被陌生人看到并试用（fuckseo.io、open-seo）；自托管 Web：用统一侧栏分组消化多报告（crawlseo 18 页、gsc-hub 16 页） | 单用户桌面：无 URL、无服务、无账号，界面状态在内存，不能承担分发；CLI/脚本产品：交付物是退出码与文件 | `competitive/fuckseo-io.md:325`、`competitive/open-seo.md:9`、`competitive/crawlseo.md:108`、`competitive/gsc-hub.md:117`、`integration/01-fuckseo-mapping.md:61`、`research/persona-developer.md:69-71` |
| **用户角色** | 站长/内容运营：不懂命令行、不看 MCP，「我是人，不是模型」，需要一句话结论和最多三件今天该做的事；SEO 顾问：需要跨站批量一屏式 UI 与客户可看的导出 | 开发者：要 JSON、退出码、证据链、可脚本化 URL；桌面对他「只适合排查，不适合自动化」。Agent 是消费者时用 MCP 工具 + skill，不用页面 | `research/persona-small-site-owner.md:3`、`research/persona-small-site-owner.md:122`、`research/persona-small-site-owner.md:139-144`、`research/persona-seo-consultant.md:159-175`、`research/persona-developer.md:27-30`、`research/persona-developer.md:67-71`、`competitive/open-seo.md:9` |
| **调用频率** | 每日/每周高频且步骤稳定：Dashboard、待办队列、异常巡检、站点切换；一键/批量比“更多页”值钱 | 每月一次或事件触发：Feed 分诊、日志分析、本地网格、迁移追踪——单独入口，不进日常流；参数类阈值是有意常量，不开放配置 | `user-needs-web.md:708-713`、`user-needs-web.md:725-728`、`competitive/fuck-competitors.md:14`、`competitive/gsc-hub.md:113`、`user-needs-web.md:260`、`user-needs-web.md:582-585` |
| **结果是否需人眼判断** | 需要人看趋势、对比、归因、口径、证据并在多个候选中取舍时，可视化是刚需：热图、Top5 涨跌归因、点 position 打开 SERP、Feed 保存/忽略、写操作确认 | 结果由程序消费、判定完全确定（阈值过/不过、schema 是否有效）时，文件 + 退出码更好；AI 只报数字与口径，解释与决策留给人 | `competitive/fuckseo-io.md:140-146`、`competitive/fuckseo-io.md:808`、`competitive/gsc-hub.md:33`、`competitive/fuck-competitors.md:22`、`competitive/gsc-bing-yandex-dashboard.md:25`、`competitive/seo-prompt-master.md:20`、`competitive/ultimate-seo-geo.md:19` |

**组合结论**：高可见 = 高频 + 站长/顾问 + 结果需人判断 + SaaS/桌面主形态；低可见 = 低频或机器消费 + 开发者/Agent + 判定确定 + CLI/服务端形态。中间地带（如索引检查、报告目录）采用「第三层按需展开」：`user-needs-web.md:727`、`user-needs-web.md:728`。

需要注意一个反直觉点：小站站长和 SEO 顾问都要求工具**替他们做判断**，而 fuckseo.io 的提示词纪律要求 AI「不给建议、不猜原因」 `research/persona-small-site-owner.md:139-144`、`research/persona-seo-consultant.md:44-46`、`competitive/fuckseo-io.md:808`。这不是矛盾：前者指**产品界面要给出带证据的结论**，后者指**通用 LLM 不得凭空造结论**。go_seo 应做「证据优先、结论可追溯」，而不是「只念数字」或「伪精确评分」。

---

## 4. go_seo 形态对照：哪些竞品做法不该抄

go_seo 是 Go 单二进制 + MyGo 原生桌面控件，无 HTTP 服务、无前端资源、无 URL 状态；5 个侧栏分组 / **14 个侧栏导航项** + 2 个二级页；单用户站长、workspace/site 隔离，不做多用户 `integration/00-go-seo-baseline.md:41`、`integration/00-go-seo-baseline.md:34`、`integration/00-go-seo-baseline.md:67`、`integration/00-go-seo-baseline.md:513-516`、`integration/00-go-seo-baseline.md:524-539`、`integration/00-go-seo-baseline.md:541`、`integration/01-fuckseo-mapping.md:61`、`integration/02-gsc-projects-mapping.md:1085-1086`、`integration/README.md:25`。

**证据边界**：这批文档里**没有**用户对 go_seo「卡顿」或「界面复杂」的直接抱怨原话；关键词检索只命中竞品做法「避免 UI 膨胀」`integration/02-gsc-projects-mapping.md:285`、数据库「避免宽表膨胀」`integration/02-gsc-projects-mapping.md:1725`、加载态设计规范 `integration/04-theme-mapping.md:138`、`integration/04-theme-mapping.md:853`，以及工程缺口「无统一 GSC 出站限流器，dashboard.Load 一次并发 5 个 GSC 请求」`integration/02-gsc-projects-mapping.md:44-45`。「14 项太多」的强证据来自画像文档而非集成文档：14 项中 6 项（知识库、Skills、工具、审批、能力与命令、设置/审计）与「今天流量怎么了」无关，占四成多，「这不是导航，这是把开发团队的组织架构图做成了菜单」 `research/persona-small-site-owner.md:8-10`；28 张报告卡光读标题要两分钟，三组假重复译名「每多一个名字，我就要多想十秒」 `research/persona-small-site-owner.md:52`、`research/persona-small-site-owner.md:104`。所以「用户抱怨卡顿」应改写为可验证的「导航过载 + 数据链路并发缺口」。

不该抄清单：

1. **不抄 SaaS 网页获客基础设施**：分享链接/只读应用、URL query 状态、Google 账号切换、隐私模糊的多账号分发、计费与连接器限制。桌面单机无服务端授权链路，且用户明确不需要协作形态 `integration/01-fuckseo-mapping.md:127`、`integration/01-fuckseo-mapping.md:342-344`、`integration/01-fuckseo-mapping.md:563`、`integration/01-fuckseo-mapping.md:592`、`research/persona-seo-consultant.md:153`、`competitive/synthesis.md:118`
2. **不抄「一能力一页面」的平铺 IA**：fuckseo 17 页、crawlseo 18 页、gsc-hub 16 页都建立在 Web 路由可承载的前提下。go_seo 的原则是保留自身 IA，把竞品页面映射到现有面板/报告，不新增侧栏项，不出现未实现的入口 `integration/01-fuckseo-mapping.md:113`、`integration/01-fuckseo-mapping.md:811`、`integration/04-theme-mapping.md:1185`、`integration/04-theme-mapping.md:1200`
3. **不抄 87 工具 / 77 脚本的军备竞赛**：工具爆炸稀释每个描述的 token 预算；需求文档明确「接 9 个桩优先于扩到 25–30 工具」，只借结构不借数量 `competitive/open-seo.md:294`、`integration/03-audit-geo-mapping.md:368`、`integration/03-audit-geo-mapping.md:984`、`integration/ACCEPTANCE.md:47`、`user-needs-web.md:756`、`user-needs-web.md:903`
4. **不抄低价值密度可视化**：Wikipedia 主题图谱、对比词图谱被定性为探索式营销；GEO 伪精确评分、`llms.txt` 当排名因子、五条 lane 当五套独立引擎，都是「让 UI 显得丰富」的包装 `integration/01-fuckseo-mapping.md:415-416`、`competitive/fuckseo-io.md:1029`、`competitive/fire-your-seo-agency.md:123`、`integration/ACCEPTANCE.md:45-46`、`competitive/ultimate-seo-geo.md:105-106`
5. **不抄浏览器插件、移动端适配、MCP Apps widget、单进程 Route Handler + setInterval 架构**：形态不匹配，且 OpenGSC 单进程 + 100 个 Prisma 模型只会重演复杂度爆炸 `integration/01-fuckseo-mapping.md:116`、`integration/01-fuckseo-mapping.md:239`、`integration/03-audit-geo-mapping.md:113`、`integration/03-audit-geo-mapping.md:181`、`competitive/open-gsc.md:93`
6. **不照搬「AI 只报数字不猜原因」到产品界面**：这是给通用 LLM 的防幻觉纪律，但小站站长与顾问要的是带证据的结论 `persona-seo-consultant.md:44-46`、`persona-seo-consultant.md:203`、`persona-small-site-owner.md:139-144`
7. **最后一条最容易被忽视：不要为「可见」新增空壳入口**。内容/GEO 面板生产永远 `dependency_missing`、工具页 15 张卡只读无调用按钮、研究数据页是死代码、任务暂停按钮隐藏——这些正是「铺了入口但不可用」的反面教材 `integration/00-go-seo-baseline.md:531`、`integration/00-go-seo-baseline.md:534`、`integration/00-go-seo-baseline.md:299`、`integration/00-go-seo-baseline.md:566`、`integration/00-go-seo-baseline.md:565`、`integration/00-go-seo-baseline.md:644-647`

---

## 5. 可执行界面暴露建议

按优先级排列。每条给出形态定位与理由；均落到现有原生面板，不新增侧栏项、不引入 Web 前端。

### 建议 1：把「今天/本周结论」做成第一屏，保留 14 项侧栏但默认收起低频分组

**形态与理由**：面向小站站长的桌面高频入口。目前 14 项中 6 项与当天问题无关，用户要的是「今天有没有事、要不要动手」；把结论、三个下跌页面、最多三件今天该做的事送到第一屏，是把可见性预算花在最高频动作上 `research/persona-small-site-owner.md:8-10`、`research/persona-small-site-owner.md:139-144`、`research/persona-small-site-owner.md:152-156`。需求文档的四层信息架构同向：首屏只放趋势/异常/数据截止日/站点切换，第二层待办队列，第三层才是 28 报告目录「保留全部能力，但不要求用户逐项浏览」 `user-needs-web.md:725-728`、`user-needs-web.md:708-713`。**不新增侧栏项**，符合保留自身 IA 的纪律 `integration/01-fuckseo-mapping.md:113`。

### 建议 2：把已有数据接成「改动记录与效果回看」一页，而不是再做一个报告

**形态与理由**：面向站长与顾问的桌面中频页面。数据已在数据库（`change_log` + drift），但「门口没挂牌子」；登记改动后 7/14/28 天自动对比并标注「时间相关不等于因果」，正好落在用户最想要的第二新页面 `research/persona-small-site-owner.md:82`、`research/persona-small-site-owner.md:121`、`research/persona-small-site-owner.md:125`、`research/persona-small-site-owner.md:148-150`、`research/persona-small-site-owner.md:155`。需求侧 N26 的 annotations + `measurement_scheduled_at` 与 drift 结合是同一条链路 `user-needs-web.md:751`、`user-needs-web.md:696`。这同时修复「已有架构、补展示」的核心矛盾 `user-needs-web.md:413`。**不抄**外部产品的 drift 时间轴拖拽编辑器——开发者画像明确不要这类编辑表单 `research/persona-developer.md:122-135`。

### 建议 3：把波动贡献拆解、Google 更新对比、数据新鲜度与口径做成主图内交互，不做独立页

**形态与理由**：面向站长/顾问的桌面主面，结果是必须人眼判断的归因与口径。竞品已验证「从独立报告页走向主图内交互」，波动拆解基于已加载明细本地计算、零额外 GSC 请求 `integration/01-fuckseo-mapping.md:176`、`integration/01-fuckseo-mapping.md:185`、`integration/01-fuckseo-mapping.md:806`、`competitive/fuckseo-io.md:140`。go_seo 已有纯函数 API 但 UI 尚未逐页接入，这是最低成本的可见性收益 `integration/ACCEPTANCE.md:49`、`integration/ACCEPTANCE.md:55`。同时把 GSC 2–3 天延迟、1,000 行上限、匿名查询省略、Discover 无查询词等硬限制显式呈现——站长对「拿今天的心情对上三天前的数字」敏感，数据诚实性比多加图表更能建立信任 `user-needs-web.md:405-408`、`user-needs-web.md:738`、`competitive/synthesis.md:33`、`research/persona-small-site-owner.md:25`。

### 建议 4：工具/Skills/能力与命令三个入口改为「只读目录 + 指到 CLI 命令」，并清理空壳入口

**形态与理由**：面向开发者的桌面排查面，**降低可见性本身就是改进**。开发者要的是退出码、结构化 JSON、证据链，明确不要「MCP 工具卡运行按钮」「Finding 七字段编辑表单」「22 权重调参器」 `research/persona-developer.md:27-30`、`research/persona-developer.md:122-135`；站长则根本不敢用「打开命令台」抽屉 `research/persona-small-site-owner.md:93`、`research/persona-small-site-owner.md:122`。当前工具页 15 张卡只读展示、桌面不启动 MCP 服务端，方向已经对了，应彻底转为「目录 + 命令文本 + 一键复制」 `integration/00-go-seo-baseline.md:299`、`integration/00-go-seo-baseline.md:534`、`integration/00-go-seo-baseline.md:643`。同时删除或接通死代码入口（内容/GEO 空态、研究数据页、隐藏的任务按钮），不为「可见」造空壳 `integration/00-go-seo-baseline.md:531`、`integration/00-go-seo-baseline.md:566`、`integration/00-go-seo-baseline.md:565`、`integration/00-go-seo-baseline.md:644-647`。

### 建议 5：保留 CLI/MCP/报告文件为「机器通道」，只接 9 个高频只读工具，把它与桌面高可见面解耦

**形态与理由**：面向开发者与 Agent 的后台通道，不应反向决定桌面信息架构。open-seo 87 工具靠 Skills 而非 UI 的本质是「工具层是唯一能力入口，UI 是第二前端」；go_seo 的场景是相反的单用户桌面，桌面是主入口，因此 MCP 只需覆盖高频只读报告 `competitive/open-seo.md:9`、`competitive/open-seo.md:11`、`integration/03-audit-geo-mapping.md:67`。需求文档明确先接 9 个桩，不追求对齐 87 个 `user-needs-web.md:756`、`user-needs-web.md:903`；gsc-hub 也建议 30+ 报告只挑 8–10 个做只读 MCP `competitive/gsc-hub.md:142`、`competitive/synthesis.md:35`。写工具沿用审批门禁，默认只读 profile，沿用 CLI 契约命名以减少漂移 `integration/02-gsc-projects-mapping.md:1251-1255`、`integration/02-gsc-projects-mapping.md:1423-1427`、`competitive/synthesis.md:126`。这样「导航降噪」与「能力不缩水」可以同时成立。

---

## 6. 证据缺口（避免后续误用）

- 集成文档与 `user-needs-web.md` 均**没有**「界面卡顿/加载慢」的直接用户抱怨；只有数据 2–3 天延迟与 Core Web Vitals（指被审计页面的性能，非工具性能） `user-needs-web.md:405-410`、`user-needs-web.md:210-223`。若要主张性能优化，需另找证据。
- `user-needs-web.md` 没有「少而精界面」的原话；分层信息架构是最接近的表述 `user-needs-web.md:725-728`。「菜单太多」的强证据只在 `research/persona-small-site-owner.md:8-10`、`research/persona-small-site-owner.md:52`、`research/persona-small-site-owner.md:104`。
- 没有资料证明 fuckseo.io 的主要获客渠道是 SEO 流量或免费工具；有关「网页获客」的表述在本文中一律标为基于基础设施的推断。
- 画像文档与 synthesis 在「AI 该不该给结论」上取向不同：synthesis 的「只报数字不给建议」是工具输出纪律 `competitive/synthesis.md:60`、`competitive/synthesis.md:71`，而顾问画像把它判为反需求 `research/persona-seo-consultant.md:44-46`。落地时应区分「Agent 的事实陈述」与「产品的证据化结论」两层。
