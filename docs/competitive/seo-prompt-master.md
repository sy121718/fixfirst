# 竞品技术分析：umutxyp/Seo-Promt-Master

> 调研时间：2026-11-29 · 仓库状态：main 分支，版本 2.2.1，604 stars / 322 forks，MIT，最近推送 2026-11-21。
> 调研方式：GitHub API 文件树（93 个 blob）+ `curl` 下载 tarball 到 `/tmp/spm-full`，全部结论基于源文件原文。
> 目标读者：go_seo（Go + SQLite + 内置 UI，GSC 分析/SEO 报告）的架构规划者。本文只做分析，不修改项目代码。

## 1. 产品定位与一句话结论

这是三者中**工程完成度最高、最适合作为 go_seo 技术参照**的项目：一个零依赖的 Node 18+ 单文件 CLI（`tools/seo-audit.mjs`，80 KB）+ 5 阶段 agent 工作流 + 18 篇带引用的知识库 + 47 条 prompt + 24 个行业 overlay + 跨 5 类 agent 的安装器。它把"读代码知道意图"与"跑 HTTP 请求知道服务器实际返回"明确分离，输出**确定性的 SEO Score / GEO Score**，并可用 P1 阻断 CI 部署。

对 go_seo 的价值：**检查项清单、评分 rubric、RFC 9309 robots 解析、软 404 检测、跨爬虫矩阵是可以直接搬成 Go 模块的东西**；其知识库的"每条规则可溯源"纪律也值得复刻。

## 2. 功能清单

### 2.1 四种交付物

1. **知识库** `docs/01`–`docs/18`（实际 19 个 md，含 README）：摘自 Google Search Central、web.dev 及 Bing、Yandex、Apple、Brave、DuckDuckGo、AI 爬虫运营方的官方文档，每条规则有引用链接。
2. **agent skill**：`install.sh` 把知识库、prompt 库和工具复制进目标项目的 `.seo-prompt-master/`，并写入各 agent 的入口文件（Claude Code `.claude/skills/seo-audit/SKILL.md`、Codex/Windsurf/Amp `AGENTS.md`、Cursor `.cursor/rules/seo-prompt-master.mdc`、Gemini `GEMINI.md`、Copilot `.github/copilot-instructions.md`）；已有 `AGENTS.md` / `GEMINI.md` 采用追加而非覆盖，可重复安装。
3. **prompt 库**：`prompt-library/prompts.csv` 恰好 **47 行**，8 类分布为：Technical SEO 10、On-page & content 7、GEO: AI answer engines 6、Start here 5、Beyond Google 5、Monitoring & diagnosis 5、Framework recipes 5、Structured data 4；附 `build-prompts-csv.mjs`  regenerates CSV。
4. **两个可执行工具**：`tools/seo-audit.mjs`（全量审计）与 `tools/seo-smoke.sh`（10 秒部署熔断器，仅需 curl + awk）。两者失败均非零退出，可 gate CI。

### 2.2 CLI 参数（`tools/README.md`）

| 参数 | 默认 | 说明 |
|---|---|---|
| `--url <origin>` | 必填 | 支持 `http://localhost:3000`（未上线站点也能审） |
| `--max <n>` | 40 | 抓取页数，sitemap **采样而非只取前 N 条** |
| `--concurrency <n>` | 4 | 并发请求 |
| `--timeout <ms>` | 20000 | 单请求超时 |
| `--json <file>` / `--md <file>` | — | 机器/人类可读报告 |
| `--404-paths "<a b>"` | — | 额外探测的模板根路径（软 404） |
| `--fail-on <level>` | P1 | P1 / P2 / never 时退出 1 |
| `--user-agent <ua>` | 自定义 seo-audit UA | — |
| `--insecure` | — | 跳过 TLS 校验（仅自签 staging；报告会注明）；推荐 `NODE_EXTRA_CA_CERTS` |
| `--quiet` / `--version` | — | — |

### 2.3 审计检查项（`seo-audit.mjs` 中所有 `add()` 调用，按类别）

**站点级**：
- robots.txt：HTML 页面误当 robots（P2）、>500 KiB 被 Google 截断（P2）、缺 `Sitemap:` 行（P3）、相对 sitemap URL 被忽略（P2）、RFC 9309 分组解析后 Googlebot / Bingbot 首页被禁（P1）、其他爬虫被禁（P3）、Bing `Crawl-delay` 导致每日上限估算（P3）、未明确表态 AI 爬虫策略（P3，GEO 分类）。429 按 Google 的"服务器错误"处理（整站暂停抓取），4xx 按"无 robots"处理。
- sitemap：引用但不可达（P2）、单文件 >50,000 URL（P2）、`priority`/`changefreq` 被忽略（P3）、`lastmod` 非 W3C datetime（P3）、所有条目同一天 `lastmod` → 部署时间冒充修改时间被降权（P3）、支持 sitemap index 与 `.xml.gz`、URL 重定向（P2）。
- 主机归一：`http://` 返回 200 而非 301（P2）、301 而非 308（P3）、www/非 www 双 200（P2）。
- 软 404：对每个模板根探测不存在路径，返回 200 且无 `noindex` → 判定软 404（P1）。作者称实测抓到过 `Disallow: /_next/` 破坏渲染、以及模板对所有子路径返回 200 的线上 P1。
- 跨页检查：重复 title（P2）、重复 description（P3）、canonical 目标指向重定向/非 200/noindex（P2）、hreflang 集合不含自身（P2）、缺 `x-default`（P3）、**单向 hreflang 整组丢弃**（P1）。
- 识别 Cloudflare / Akamai / Imperva 挑战页并单独说明，不把读不出的站点误判为坏站。

**页面级**：
- 响应：非 200（P1）、sitemap 中的 URL 却重定向（P2）；meta robots / `X-Robots-Tag` / 分爬虫 scoped directive（如 `googlebot: noindex`）解析；Google noindex（P1）、仅 Bing noindex（P2）；robots.txt 禁止但 sitemap 又列出（P1，信号冲突）。
- canonical：缺失（P2）、同页多个冲突 canonical（P2）、相对 URL（P2）、指向他处（P3）。
- metadata：无 title（P2）、title 超过约 60 字符被截断（P3）、无 description（P3）、过长（P3）、OG 不完整（P3）、无 `html lang`（P3，Bing 使用它）、无 viewport（P3）。
- 流式 metadata：`<title>` 出现在 `</head>` 之后 → 浏览器/Googlebot 会提升，但许多 AI 爬虫读到 `</head>` 即停，看到无标题页（P2）；建议 Next.js 扩大 `htmlLimitedBots`。
- 渲染与内容：原始 HTML 不含页面自身主题词（P2，说明内容靠 JS）、SSR 正文不足（P3）、robots.txt 屏蔽该页所需 JS/CSS（P1）。
- GEO 指令：`nosnippet` / `max-snippet:0` 会同时作用于 AI Overviews / AI Mode（P3）；`noarchive`/`nocache` 影响 Bing Copilot（P3）。
- 结构：无 h1 / 多 h1 / 标题层级跳跃（P3）；无 crawlable `<a href>`（P2，onClick 不构成链接图）。
- 图片：缺 alt（P3）、缺 width/height 且无 CSS 预留盒（P3）、首页首图 `loading="lazy"` 可能是 LCP 拖累（P3）。
- 结构化数据：JSON-LD 解析失败（P2）、完全没有（P3）、节点无 `@type`（P3）、`aggregateRating` 无 ratingCount/ratingValue（P2）、`Product` 无 offers/review/aggregateRating（P2）、空 `BreadcrumbList`（P2）。
- GEO 六行评分（`geoScore()`）：AI 爬虫显式配置（20）、可抽取渲染（20）、可抽取内容结构（15，含首段直答/表格启发式）、实体权威（20，Organization/Person + `sameAs`）、经典 SEO 前置（15 = `round(SEO Score × 0.15)`）、无反效果 GEO 努力（10）；GEO blocker（未显式配置爬虫策略或正文非 SSR）封顶 60。

### 2.4 评分算法（`docs/11-scoring-rubric.md` + `score()` / `geoScore()`）

- SEO Score 八类权重合计 100：索引与抓取基础 25、渲染与移动一致性 20、结构化数据 15、metadata 10、i18n 10（非多语站点把这 10 分转入 metadata → 20）、标题语义与链接 10、图片 5、Core Web Vitals 5（无 CrUX 时标注 `(heuristic, not measured)`）。
- 扣点权重：P1 = 12、P2 = 5、P3 = 1；站点级 finding 从总分扣，页面级按抓取页数归一；任一 P1 将该页封顶 **60/100**。
- 三条硬规则：① 覆盖不全只能报 `(provisional — N/M pages)`；②  finalize 前对已标记通过的页面**随机抽查 15%（至少 3 页）**重新读取真实输出，防止"乐观复制勾选"；③ 必须同时输出分类明细和"站外因素不在范围内"免责声明。
- GEO Score 与 SEO Score 分离计算，GEO 封顶 60 的规则同上。

### 2.5 知识库与工作流

- `docs/01`–`18`：meta/head、i18n、UGC、页面结构、渲染与 CWV、sitemap、图片、结构化数据、2024–2026 更新（含 2026-11 core update 时间线）、AI 爬虫与 GEO、评分、抓取与 robots、索引与重复、质量/E-E-A-T/垃圾内容、测量与验证、迁移与事故、站外权威、**其他搜索引擎**。明确记录过时信息：INP 2024-03 取代 FID、FAQ 富结果 2026-05 取消、HowTo 富结果取消、`rel=next/prev` 自 2019 被忽略、Google 不支持 IndexNow 而 Bing/Yandex 支持、Bing 仍遵守 `Crawl-delay`、`llms.txt` 不是排名或引用杠杆。
- 5 阶段工作流：`START.md` → Phase 0 Bootstrap（识别框架/i18n/渲染，先跑一次 CLI 得 baseline）→ Phase 1 Discover（路由清单，分类 `public-index` / `public-noindex` / `private`）→ Phase 2 Audit（每页 9 点检查，写入 `SEO-AUDIT-PROGRESS.md`）→ Phase 3 Prioritize（基础设施优先 P1→P2→P3）→ Phase 4 Fix & verify（每改一次跑 typecheck/lint/build，再重新抓取验证）→ Phase 5 Live signals（可选 CrUX / MCP 实抓）。进度写入 Markdown 文件，使长任务在 context reset 后可恢复。
- 24 个 vertical overlay（电商、SaaS、本地服务、房地产、医疗、法律、金融、教育、旅游、餐饮、汽车、新闻、博客、招聘、市场平台、目录站、移动 App 落地页、视频、播客、NGO、Discord bot 等）以"附加强调、不替换核心审计"的方式工作。

## 3. 技术栈与实现方式

- **运行时**：单个 ES module `.mjs`，零 npm 依赖；仅用 Node 内置 `fetch` / `fs` / `URL` 等。HTML 解析用**正则**（源码注释坦承"真正的 parser 会更好，但那会成为依赖"），只解析 `<head>` 元数据和粗粒度 body 结构；实体解码表覆盖 `amp/lt/gt/quot/apos/nbsp`。
- **并发**：自实现 `pool(items, worker, size)`，默认 4 并发；带缓存 `Map` 与 `redirect: manual` 以保留重定向链证据。
- **robots.txt**：按 **RFC 9309** 解析分组，一个爬虫只遵守最-specific 的一组；`rulesFor(groups, tokens, fallbacks)` 支持 Applebot 继承 Googlebot 规则；`robotsPatternMatches` 支持 `*` / `$` 通配。30 个爬虫写死在 `CRAWLERS` 数组：8 个搜索引擎（Googlebot、Bingbot、YandexBot、Applebot、DuckDuckBot、Baiduspider、Yeti/Naver、SeznamBot）+ 22 个 AI 爬虫，按 training / ai-search / ai-user 三类标注（OpenAI、Anthropic、Perplexity、Google-Extended、Applebot-Extended、Meta 三家、Amazon 三家、CCBot、Bytespider、DuckAssistBot、Mistral 三家）。
- **测试**：`tests/fixtures.mjs` 内建一个健康站与一个**故意做坏**的 fixture 站；`tests/tools.test.mjs` / `repo.test.mjs` 用 `node --test` 验证工具行为与仓库结构；CI `.github/workflows/test.yml` 每次 push 运行。README 展示的示例报告就是跑在坏 fixture 上的真实输出（SEO 43/100，GEO 36/100）。
- **分发**：`package.json` 声明 `bin` 为 `seo-audit` / `seo-prompt-master`，支持 `npx github:umutxyp/Seo-Promt-Master --url ...` 免克隆使用；`files` 字段控制 npm 包内容；`engines.node >= 18`。

## 4. LLM / Agent 集成机制

- skill 的 `description` 覆盖"audit SEO / fix indexing / canonicals / hreflang / traffic dropped / migration / AI answer engines"等触发语；加载后第一个动作是读 `docs/README.md`，并声明 `docs/` 是**唯一事实来源**：任何关于 Google 行为的断言若不在 `docs/01`–`18`，必须回答"知识库未覆盖"而不是凭训练记忆回答。
- agent 与 CLI 是**互补关系**：SKILL.md 明确"读代码知道意图，跑工具知道服务器实际返回，差异处才是 bug"；修复后必须重新抓取验证，"应该对了"不算结果。
- 进度持久化到 `ROUTES-INVENTORY.md` / `SEO-AUDIT-PROGRESS.md`，长跑可跨 context 恢复；Phase 间不停下来汇报，"除非无法访问仓库/构建，或需要用户做产品决策"。
- 报告纪律：分数必须带分类明细 + coverage 状态 + 站外因素免责；final 前做 15% 随机复核。这是三者中对 LLM 幻觉约束最系统的设计。

## 5. 数据来源与证据等级

| 类别 | 证据 | 评价 |
|---|---|---|
| 规则来源 | 每条 finding 带 `Rule: docs/XX` 字段，知识库逐条链接官方文档；版本 2.2.0 宣称"每篇文档对照 Google/Bing/AI 运营方页面复查" | 高；可追溯到官方规则 |
| 检测证据 | 真实 HTTP 响应、header、raw HTML、跨页比对；fixture 站对照测试 | 高；确定性可复现 |
| 评分 | P1/P2/P3 + 权重 12/5/1 + P1 封顶 60 | 中高；规则明确但阈值是作者设定，非官方 |
| GEO 评分 | 六行 rubric，其中"经典 SEO 前置"和"无反效果 GEO"带主观性 | 中；仍是启发式 |
| 营销案例 | README 提到"生产站点实测抓到 P1 blocker"但无具体站点/数据 | 低，但作为例证不影响主体可信度 |
| 自述限制 | 明确三条"看不到"：内容质量（docs/14）、站外权威（docs/17）、真实字段 CWV（需 CrUX）；100 分不等于会排名 | 诚实，加分 |

## 6. 成本与依赖

- 零 npm 依赖、零账号、零 API key；唯一运行时要求 Node ≥18。smoke 脚本只需 `curl` + `awk`。知识库/prompt 纯文本，可离线使用。
- 维护成本集中在知识库时效：README 列出 2026-11 core update、Discover 独立 core update（2026-02 起）、EEA 站点声誉滥用人工处置豁免（2026-08 起）；用 semver 明确"major 意味着旧分数不可比"。
- 成熟度：v2.2.1，有 CI、npm bin 分发、5 类 agent 入口、fixture 测试、CSV 生成脚本；是三者中"能直接进 CI gate"的唯一一个。

## 7. 值得 go_seo 借鉴的模式（具体映射）

| 上游能力 | go_seo 映射建议 |
|---|---|
| `seo-audit.mjs` 的 60+ 项确定性检查 | `internal/crawl` + `internal/reports` 新增 `technical-live` 报告族：robots 矩阵、sitemap 健康、canonical 目标验证、hreflang 互指、软 404、重复 title、流式 metadata、JSON-LD 策略检查。go_seo 已有 `internal/crawl/robots.go`、`parse.go`、`internal/reports/technical.go`，可直接在现有结构上扩展 |
| RFC 9309 分组解析 + 30 UA 分类表 | 把 `CRAWLERS` 常量表翻译为 `internal/crawl/crawlers.go`（name/tokens/kind/engine/fallback），输出"每个爬虫 allowed/blocked/未知"矩阵到 UI；这比 fire-your-seo 的纯文本 robots 示例强得多 |
| P1/P2/P3 + 12/5/1 权重 + P1 封顶 60 + 分类明细 | `internal/reports/scoring.go`：定义统一 `Finding{Severity, Category, Evidence, Rule, URL}`，score 计算可单测；go_seo 的 `evidence/provenance` 设计可直接承载 `Rule` 与 `ObservedAt` |
| `geoScore` 的六行结构（含 `round(SEO×0.15)`） | `internal/reports/ai_search.go` 已有 ai-referrals / content-optimization / page-opportunities；可新增 `geo-readiness` 报告采用分离计分，并显式标记 heuristic 行 |
| 软 404 按模板探测 | 新增 `internal/cli` 命令 `soft-404`（复用 `cmd` 现有 59 命令的 flag 契约风格），`--paths` 参数、UI 技术审计页展示 |
| sitemap `lastmod` 可信度检查（全同日期 = 部署时间冒充修改） | 扩展 `internal/sitemap` 与 index coverage 报告：采集 lastmod 分布 + 抽样页面真实修改时间对比，给"lastmod 不可信"finding |
| 15% 随机复核 | `internal/reports/validate.go` 增加 `--recheck 0.15` 复验模式：对已通过项重新抓取；与 go_seo 的契约验收状态（contract_pass/live_pass）结合，作为"live_pass"的一部分 |
| 进度文件跨 context 恢复 | go_seo 已有 `internal/agent`、`internal/memory`、`internal/automation`；把"审计进度"建模为 SQLite 中的任务检查点表（而非 Markdown），UI 任务中心可视化 |
| `--fail-on` / 非零退出作为 CI gate | go_seo CLI 已强调 stdout 为结果/stderr 为诊断；为 `report` 命令加 `--fail-on P1|P2` 与稳定退出码，供桌面与 CI 共用 `internal/reports/runner.go` |
| 知识库"唯一事实来源 + 未覆盖则声明" | `internal/knowledge` / `internal/skills` 中的 RAG 检索命中阈值策略：未命中时 agent 必须输出"知识库未覆盖"，禁止用训练记忆补全规则 |
| Docs/09 更新追踪 + 规则时效 | go_seo 已有 `updates` 命令与 `internal/reports/updates.go`；把"规则来源核对日期"作为知识条目的必填元数据 |

## 8. 营销噱头与不可靠之处

1. **"47 prompts" 是数量叙事**：47 条 prompt 是营销素材而非检测能力，复制粘贴后质量完全取决于使用者与 LLM；go_seo 不应把 prompt 数量当功能指标。
2. **评分阈值属作者设定**：P1=12 / P2=5 / P3=1、P1 封顶 60、SEO×0.15 等没有官方或统计依据；不同站点类型（如单页应用）套用会失真。go_seo 应把这些系数做成可解释配置，并在报告中标注"启发式"。
3. **正则解析 HTML 的边界**：80 KB 单文件用正则而非 DOM 解析，作者已承认局限；go_seo 用 Go 时应直接用 `golang.org/x/net/html` 或已有 `internal/crawl/parse.go` 的 DOM 路线，不要照搬正则方案。
4. **GEO Score 的"可抽取内容结构"是启发式**：靠首段直答/表格等代理指标推断引用概率，不是真实引用测量；README 自己也说 GEO 分是 provisional。
5. **"soft 404 实测"与"生产站点抓到 P1"** 均无可核验站点名与数据，属案例宣传；但工具行为有 fixture 测试支撑，整体可信度仍高。
6. **"24 个 vertical overlay"** 多为 2–4 KB 的提示词文本，深度有限；go_seo 如做行业模板，应绑定真实规则（如电商 Product schema 校验）而非纯文字建议。
7. **llms.txt 处理正确**：本项目明确"Google 忽略，非排名/引用杠杆"，比 fire-your-seo-agency 更可信；go_seo 应采纳此立场。

## 9. 总体评价

三者中最值得逐行研究并移植的是本项目：它的检查清单、评分 rubric、RFC 9309 爬虫矩阵、fixture 测试策略、CI gate 设计都能 1:1 映射到 go_seo 的 Go 模块和报告类型，且"证据优先、知识库唯一事实来源"的产品哲学与 go_seo 已有的 evidence/provenance 契约高度一致。重点是**搬算法与数据契约，不搬 Node 运行时与正则解析**。
