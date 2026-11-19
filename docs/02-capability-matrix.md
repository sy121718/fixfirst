# 能力映射与验收矩阵

本表是计划范围，不是实现通过声明。基线 v0.24.0 / dc76da230f2b21c1272db22097ce07bbc95bcf2d；机器证据见 reference/baseline.json、upstream-help.json、report-*.json。

## 1. 状态与统一验收

planned → implemented → contract_pass → live_pass。dependency_missing、live_pending、failed 独立记录，不折算为通过。每项补充实现路径、测试名、证据文件和依赖状态。

命令统一验收：参数、默认值、别名、分页、错误、取消、JSON 与固定基线一致；stdout 为结果、stderr 为诊断，非交互模式不弹输入。旧报告 JSON 与新核心文本返回分别适配。schema 外参数报错。桌面相同参数调用同一 Dispatcher，不复制算法。

## 2. 59 个顶层命令

| 编号 | 上游入口 | 功能组 | 桌面位置 | 任务 | 状态 |
| --- | --- | --- | --- | --- | --- |
| C01 | init | 连接与设置 | 连接中心 | T03/T07 | planned |
| C02 | analytics | 连接与设置 | 连接中心 | T03/T07 | planned |
| C03 | auth | 连接与设置 | 连接中心 | T03/T07 | planned |
| C04 | mcp | 内容、建站、提交与出口 | 内容/建站/提交/MCP | T07/T08/T10 | planned |
| C05 | doctor | 连接与设置 | 连接中心 | T03/T07 | planned |
| C06 | status | 连接与设置 | 连接中心 | T03/T07 | planned |
| C07 | privacy | 本地管理 | 设置/审计/Skills | T01/T08/T12 | planned |
| C08 | telemetry | 本地管理 | 设置/审计/Skills | T01/T08/T12 | planned |
| C09 | reset | 本地管理 | 设置/审计/Skills | T01/T08/T12 | planned |
| C10 | cache | 本地管理 | 设置/审计/Skills | T01/T08/T12 | planned |
| C11 | logs | 本地管理 | 设置/审计/Skills | T01/T08/T12 | planned |
| C12 | crawl | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C13 | crawl-queue | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C14 | content | 内容、建站、提交与出口 | 内容/建站/提交/MCP | T07/T08/T10 | planned |
| C15 | providers | 连接与设置 | 连接中心 | T03/T07 | planned |
| C16 | export | 内容、建站、提交与出口 | 内容/建站/提交/MCP | T07/T08/T10 | planned |
| C17 | index-coverage | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C18 | link-recover | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C19 | rules | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C20 | explain | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C21 | refresh-priorities | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C22 | redirect-trace | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C23 | skill | 本地管理 | 设置/审计/Skills | T01/T08/T12 | planned |
| C24 | start | 连接与设置 | 连接中心 | T03/T07 | planned |
| C25 | setup | 连接与设置 | 连接中心 | T03/T07 | planned |
| C26 | site | 内容、建站、提交与出口 | 内容/建站/提交/MCP | T07/T08/T10 | planned |
| C27 | login | 连接与设置 | 连接中心 | T03/T07 | planned |
| C28 | logout | 连接与设置 | 连接中心 | T03/T07 | planned |
| C29 | next | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C30 | report | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C31 | page | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C32 | compare | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C33 | index | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C34 | data | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C35 | research | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C36 | lint | 内容、建站、提交与出口 | 内容/建站/提交/MCP | T07/T08/T10 | planned |
| C37 | submit | 内容、建站、提交与出口 | 内容/建站/提交/MCP | T07/T08/T10 | planned |
| C38 | feedback | 本地管理 | 设置/审计/Skills | T01/T08/T12 | planned |
| C39 | reports | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C40 | segment-impact | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C41 | striking-distance | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C42 | update-postmortem | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C43 | sites | 连接与设置 | 连接中心 | T03/T07 | planned |
| C44 | gsc-query | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C45 | url-inspect | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C46 | updates | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C47 | traffic-anomaly | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C48 | update-correlate | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C49 | ai-referrals | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C50 | audit-page | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C51 | second-page | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C52 | cannibal | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C53 | decaying | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C54 | quick-wins | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C55 | page-opportunities | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C56 | perf | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C57 | internal-links | 抓取与技术 | 技术审计 | T04/T05 | planned |
| C58 | ctr-underperformers | 分析与报告 | 分析中心 | T03/T05/T06 | planned |
| C59 | query-cluster | 分析与报告 | 分析中心 | T03/T05/T06 | planned |

递归帮助共 **128 个入口**，其中另外 69 个分组/子命令如下，参数帮助已冻结：

- analytics clicky
- analytics google
- analytics simple-analytics
- auth login
- auth logout
- auth whoami
- auth status
- auth storage
- auth refresh
- auth accounts
- auth use
- auth setup-client
- mcp serve
- mcp install
- telemetry status
- telemetry enable
- telemetry disable
- cache stats
- cache clear
- logs prune
- content optimize
- providers list
- providers describe
- providers install
- providers remove
- providers connect
- providers status
- providers disconnect
- providers run
- providers doctor
- providers ahrefs
- providers bing
- providers dataforseo
- providers indexmysite
- export update-postmortem
- export refresh-priorities
- skill list
- skill path
- skill install
- skill eval
- site new
- site guide
- site check
- reports list
- reports describe
- reports run
- perf audit
- analytics clicky connect
- analytics clicky status
- analytics clicky report
- analytics clicky disconnect
- analytics google properties
- analytics google report
- analytics simple-analytics connect
- analytics simple-analytics status
- analytics simple-analytics report
- analytics simple-analytics disconnect
- providers ahrefs connect
- providers ahrefs status
- providers ahrefs disconnect
- providers bing connect
- providers bing status
- providers bing disconnect
- providers dataforseo connect
- providers dataforseo status
- providers dataforseo disconnect
- providers indexmysite connect
- providers indexmysite status
- providers indexmysite disconnect

帮助捕获不是实现完成证明。T01 需再校对源码中的隐藏参数、正式移除项和运行默认值，形成可执行契约测试。本版本 export 只有 update-postmortem/refresh-priorities 两个专用子命令；桌面通用导出属于新增能力。

## 3. 28 个报告

参数及 guidance/readOrder/doNotClaim/verify/related 以 reference/report-<id>.json 为准。每项验证默认值、边界阈值、空行、partial、缺依赖与证据回指，不能仅以 ID 数量证明算法等价。

| 编号 | ID | 分类 | 上游用途 | 任务 | 状态 |
| --- | --- | --- | --- | --- | --- |
| R01 | ai-referrals | ai-search | Find visits from known AI products in Google Analytics and see a ranked, bounded set of landing pages that received them. | T05 | planned |
| R02 | audit-page | reporting | Check one URL for response, indexability, metadata, headings, links, and page content evidence. | T05 | planned |
| R03 | audit-urls | crawl | Audit a specific list of pages without crawling the rest of the site. | T05 | planned |
| R04 | cannibalisation | opportunities | Find search queries that appear across several URLs and decide whether the overlap needs attention. | T05 | planned |
| R05 | content-optimization | ai-search | Turn a page and its Search Console queries into a practical brief for improving relevance and coverage. | T05 | planned |
| R06 | crawler-rules | crawl | Find the available technical check IDs and the evidence each crawler rule looks for. | T05 | planned |
| R07 | ctr-underperformers | opportunities | Find high-impression queries whose click-through rate trails comparable queries at similar positions. | T05 | planned |
| R08 | decaying-pages | opportunities | Find pages and queries with meaningful click declines across comparable Search Console periods. | T05 | planned |
| R09 | explain-crawl-issue | crawl | Explain what one crawler rule means, why it may matter, and how to verify a fix. | T05 | planned |
| R10 | index-coverage | monitoring | Compare the pages your site exposes with pages that had Google Search visibility, then choose representative URLs for URL Inspection. | T05 | planned |
| R11 | internal-links | opportunities | Crawl a site and find the internal links it is missing, across the whole site or to one target URL, each placed in a real sentence with a real phrase as anchor text. | T05 | planned |
| R12 | link-recovery | monitoring | Find URLs that previously earned search clicks but now fail, redirect poorly, or block indexing. | T05 | planned |
| R13 | page-opportunities | ai-search | Find Search Console queries and page evidence that point to useful improvements for one URL. | T05 | planned |
| R14 | performance-audit | ai-search | Run Lighthouse lab checks and add CrUX field Core Web Vitals when that data is available. | T05 | planned |
| R15 | query-clusters | opportunities | Group related Search Console queries so repeated demand themes are easier to review. | T05 | planned |
| R16 | quick-wins | opportunities | Find page-one query and URL pairs whose CTR deserves a closer look. | T05 | planned |
| R17 | redirect-trace | monitoring | Follow every redirect hop and check the final page, indexability, and canonical signals. | T05 | planned |
| R18 | refresh-priorities | workflows | Combine search declines and near-term opportunities into a ranked content review queue. | T05 | planned |
| R19 | search-performance-overview | workflows | Find where Google Search performance changed and choose the next focused report to inspect it. | T05 | planned |
| R20 | second-page | reporting | Find URLs averaging positions 11 to 20 and see the queries behind each opportunity. | T05 | planned |
| R21 | segment-impact | diagnosis | Compare page or query groups across equal periods to find which parts of a site moved. | T05 | planned |
| R22 | setup-check | setup | Check Google login, scopes, local configuration, and saved defaults before running reports. | T05 | planned |
| R23 | site-crawl | crawl | Start with a lightweight sitemap health pass, then run a full technical crawl only when page bodies and content-level evidence are needed. | T05 | planned |
| R24 | striking-distance | diagnosis | Find Search Console query and page pairs averaging positions 11 to 20. | T05 | planned |
| R25 | top-fixes | crawl | Turn crawl findings into a short, ranked queue of technical issues to investigate first. | T05 | planned |
| R26 | traffic-anomaly | diagnosis | Find recent clicks or impressions that moved beyond the site's normal Search Console pattern. | T05 | planned |
| R27 | update-correlation | diagnosis | Compare search movement dates with official Google ranking update windows. | T05 | planned |
| R28 | update-postmortem | workflows | Find the pages and queries that gained or lost around a confirmed Google ranking update. | T05 | planned |

## 4. 新核心、主报告与动作

核心 next/report/page/compare/index/research/data/crawl/internal-links/lint/submit/feedback 与旧报告目录分别验收。

主报告 15 sections：overview、quick-wins、low-ctr、striking-distance、second-page、content-decay、cannibalization、traffic-drop、ai-queries、image-search、bing、issues、updates、progress、teardown；托管另有 weekly-audit。ai-queries 是启发式，不是 Google 确认的 AI Mode 数据。

research 13 动作：keyword_metrics、ranked_keywords、serp、competitors、backlinks、link_gap、ai_answers、top_pages、pages_by_backlinks、keyword_ideas、serp_overlap、index_check、mentions。每项记录 provider、国家、语言、设备、时间、缺失与实际 cost；广告竞争度不是自然排名难度，供应商外链/索引推断不是全网完整事实。

submit 六动作：indexnow_key、indexnow、indexmysite、indexmysite_status、indexmysite_approve、indexmysite_connect。测试 hostname、live key、quote/balance、confirm、异步任务恢复；发送响应不代表已收录。

## 5. MCP 实际表面

标准 15 工具：seo_sites、seo_next、seo_report、seo_page、seo_compare、seo_index、seo_submit、seo_research、seo_data、seo_lint、seo_crawl、seo_internal_links、seo_list_providers、seo_describe_provider、seo_run_provider。

旧 Skill 所写 seo_list_reports/seo_describe_report/seo_run_report 当前未注册；新项目若补充则标记为扩展接口，独立于上游兼容验收。按具体动作分类权限：sites add、状态标记和付费操作不因粗粒度 readOnlyHint 而免确认。

## 6. 数据源、运行时与服务

| 能力 | 外部依赖 | 验收重点 | 任务 |
| --- | --- | --- | --- |
| GSC/GA4 | 自有 Google OAuth/service account | 多账号、刷新互斥、scope、属性隔离、维度、日期、配额 | T03 |
| Bing/Clicky/Simple Analytics | 对应账号/连接 | 分页、日期、缺失与落地页字段 | T03 |
| DataForSEO/Ahrefs | 用户额度 | 13 research 动作、provider 差异、任务续取、缓存和实际费用 | T06 |
| IndexNow/Index My Site | live key/额度 | 两阶段确认、去重、断线核对、状态读回 | T07 |
| npm provider-sdk v1 | 独立 JS worker | integrity、路径边界、schema、禁用降级 | T07 |
| JS 渲染 | Chromium/受控 CDP | robots、并发、取消、动态内容、版本诊断 | T04 |
| Lighthouse/CrUX | Node/browser/API | lab/field/fetch-fallback 分列；核对原版 playwright 1.65.0 与提示 1.61.1 失配 | T04 |
| Astro/Cloudflare 建站 | Node/模板/部署账号 | new/guide/check、覆盖保护、构建、预览、部署批准 | T07 |
| 账号/机器同步 | 自有常驻服务 | 绑定/撤销、冲突、删除、凭据轮换 | T10 |
| 周审计/长期任务 | 持久调度与额度 | 去重、URL Inspection 配额、断线恢复、预算 | T10 |
| 告警/通知 | 邮件/Webhook | outbox、签名、重试、去重、秘密轮换 | T10 |
| 公开工具站/营销/计费门户 | 单独产品 | 不计入 CLI 等价率，不自动纳入桌面范围 | 单独规格 |

## 7. 本地 19 个 Skill 包

规范源 /home/sky/project/seo/.agents/skills/ 及 scripts/，仅作只读参考。19 包的执行说明重新绑定原生工具；纳入范围的全部脚本业务逻辑用 Go 重写。每包建立 manifest、旧脚本/函数 → Go 模块/操作 ID → 验证用例的映射，覆盖采集、校验、快照、审计、发布、归档和报告导出。禁止任一阶段通过旧 Python/Node/shell 脚本或上游 SEO CLI 包装交付；原生实现缺失即未完成，禁止回退。外部浏览器、Lighthouse 等专项引擎依赖单独登记，不得借此保留旧业务脚本。

| 包 | 必须保留的能力与验收 | 任务 |
| --- | --- | --- |
| seo | 真实工具发现、CLI 版本漂移适配、证据口径 | T08 |
| seo-daily-monitoring | Page Indexing、Sitemap、四份数据 Markdown、日报与门禁 | T08 |
| seo-site-onboarding | 单站配置、连接和基线 | T08 |
| wp-gsc-seo | 审计、获批写入、读回、缓存处理 | T08 |
| content-writer | 规范快照、研究、写作、修订、发布流水线 | T08 |
| content-auditor | 独立上下文、真实门禁/verdict，writer 无权改 verdict | T08 |
| keyword-research | 数据来源、聚类与优先级 | T08 |
| serp-analysis | 搜索意图、SERP 与排名页证据 | T08 |
| competitor-analysis | 目标站范围内竞品证据 | T08 |
| content-gap-analysis | 独立站点内容缺口与映射 | T08 |
| on-page-seo-checker | 页面证据、元信息与内链核对 | T08 |
| geo | 提及/本站/兄弟站引用分列 | T08 |
| geo-content-optimizer | 单页 AI 缺口及来源 | T08 |
| semrush | 浏览桥/导入依赖可见，不宣称 CLI 自动覆盖 | T08 |
| pagespeed-audit | PSI lab/CrUX field 分离 | T08 |
| avoid-ai-writing | 可复现文本审核与修订 | T08 |
| relay-image-generation | 图片 API、用量、目标产物 | T08 |
| namecheap-dns | 可选 DNS 连接，写入单独批准 | T08 |
| alidns-dns | 可选 DNS 连接，写入单独批准 | T08 |

## 8. ARTEX 通用后端全面参考

知识库为已读源码；其余表项为分析索引/路径定位，实施前读真实代码、依赖和测试。MyGo 重建桌面 UI，不搬 Next.js Web 壳。每模块形成可迁移/需解耦/SEO 替换/舍弃四类映射；参考不等于无修改直接拼装。

| 通用模块 | ARTEX 项目根下参考路径 | SEO 落点 | 任务 |
| --- | --- | --- | --- |
| 模型池/健康 | llmpool/、server/task_llm.go | profile、路由、重试、用量 | T08 |
| Agent 编排 | agent/{goals,planner,worker,mainagent}.go、server/engine.go | SEO 目标/DAG/Worker/独立审核 | T08 |
| 调度/预算 | server/scheduler.go、engine_budget.go、engine_timeout.go | 租约、预算、取消、恢复 | T02/T08/T10 |
| MCP/工具 | mcphttp/、agent/toolcatalog.go、server/customtool.go | 统一注册与外部 MCP | T07/T08 |
| Skills | server/skill_zip.go、server/server_mgmt.go | 文件包、版本、依赖、快照 | T08 |
| 审批/规则 | intercept/、guard/、server/intercept.go | 站点/动作/对象审批与读回 | T02 |
| 长期记忆 | db/memory.go、db/knowledge.go、agent/knowledge.go、server/knowledge.go | 分站经验记忆、召回、沉淀 | T09 |
| 记录/归档/通知 | db/、server/task_archives.go、notify/ | 证据、事件、归档、通知 | T02/T10 |
| 渗透资产/提示词 | 原领域代码 | 不迁入；替换成 SEO 工具、内容和验收指标 | T08/T11 |

## 9. 横向必测

跨站越界为零；凭据不入日志/向量；null 与 0 独立；缺 Page Indexing 不回填；取消后不启动新写入；崩溃后不盲重放远程动作；预算预留后结算；旧知识失效；同维不同模型不混搜；无 embedding 仍保存结论；重启事件游标恢复；外部命令使用参数数组而非 shell 插值。
