# 审计 / GEO 类竞品逐项吸收清单（go_seo 主体）

> 日期：2026-11-29。主体：`go_seo`（MyGo 桌面基座，PostgreSQL 唯一主库，全量原生 Go 重写）。
> 素材：`docs/competitive/open-seo.md`、`docs/competitive/seo-prompt-master.md`、`docs/competitive/ultimate-seo-geo.md`、`docs/competitive/fire-your-seo-agency.md`，四份原文均已完整读取；交叉参考 `docs/competitive/synthesis.md`。
> 现状证据：`docs/01-product-spec.md`、`docs/02-capability-matrix.md`、`docs/verification.md`、`docs/reference/native-rewrite-manifest.json` 与 `internal/` 实际代码（约 6.5 万行、301 个 `.go` 文件）。
> 本文件只做映射与规划，不修改任何代码，不提交 git。

## 0. 读法与判定准则

### 0.1 原子项的定义

竞品文档里的一句话描述，只要包含**独立的触发条件、独立的数据写入、独立的数字阈值、独立的输出字段或独立的用户决策**，就拆成一行原子项。例如「robots.txt 检查」在 seo-prompt-master 中不是一项，而是 9 项（HTML 误当、>500 KiB、缺 Sitemap、相对 URL、Googlebot 被禁、其他爬虫被禁、Bing Crawl-delay、AI 爬虫未表态、429/4xx 处理），每项单列。

### 0.2 五列的含义（每行都必须填满）

| 列 | 含义 |
|---|---|
| 竞品行为 | 源文件里的具体路径、工具名、数字、规则原文要点；能复核 |
| go_seo 现状 | 实际代码证据（文件:行号/函数名）或明确"缺失"（给 grep 结论） |
| 建议 | `保留`/`增强`/`新增`/`不做` + 具体落点文件/模块 |
| 优先级 | `P0` 一个迭代内；`P1` 一个季度内；`P2` 选择性投入；`-` 表示不做 |
| 验收 | 可执行的检查动作或测试名；"保留"项也要写复核方式 |

### 0.3 go_seo 已确认的能力基线（来自代码，不是文档宣称）

下表是本清单所有"现状"列的缩写依据，后文用 `§基线-N` 引用。

| 编号 | 能力 | 代码证据 | 边界 |
|---|---|---|---|
| §基线-1 | MCP 15 工具 + stdio JSON-RPC | `internal/mcp/server.go:18-34`（`toolDescriptions` 15 条）；`ListTools()` L48 从 `contracts.ManifestRegistry.Catalog()` 过滤 `SurfaceMCP`；`protocol.go:71 Serve`、`L110 handleRequest` 支持 initialize/ping/tools.list/tools.call，协议 `2024-11-05` | `tools/list` 的 `inputSchema` 是通用对象 `{"type":"object","additionalProperties":true}`，**无逐工具真实 schema**；旧 Skill 所写 `seo_list_reports`/`seo_describe_report`/`seo_run_report` 未注册 |
| §基线-2 | 抓取引擎 | `internal/crawl/fetch.go:42-50` 默认 `MaxPages=20`、`Concurrency=4`、`MaxRedirects=10`、`RequestTimeout=10s`、单页 **5 MiB**、robots 512 KiB、UA `GoSeoBot/0.1`；`queue.go:43 Crawl()` BFS + 同域白名单 + worker 池 + `complete/partial`；`robots.go:86 fetchRobots`（404 放行、429/5xx deferred、Crawl-delay）、`L215 robotsEvaluate`（最长匹配 + Allow 优先）、`L289 robotsMatch`（`*`/`$`）；`render.go:29 Renderer` 接口 + `L41 SetBrowserRenderer`（**默认无浏览器，未注入返回 dependency_missing**） | 无 sitemap 驱动的抓取发现（sitemap 在独立包 `internal/sitemap`，由报告层调用）；无 RFC 9309 分组语义、无 30 UA 分类表、无软 404 探测 |
| §基线-3 | 28 报告 + 15 主 section | `internal/reports/register.go:20 RegisterAll`（重复 ID panic）、`runner.go:25/33`；15 sections 冻结于 `sections.go`（overview/quick-wins/low-ctr/striking-distance/second-page/content-decay/cannibalization/traffic-drop/ai-queries/image-search/bing/issues/google-updates/progress/teardown）+ 托管 `weekly-audit`；每报告 JSON 契约 `docs/reference/report-*.json` | 输出仅 `contracts.Result{Status,Text,Data,Warnings}`，**无 Markdown/HTML 导出**；无统一 finding 契约、无评分权重表 |
| §基线-4 | Skills 19 包 / 15 原生 | `internal/skills/loader.go:90 Load`（符号链接越界校验、`SKILL.md` 必需、单文件 8 MiB 上限）、`snapshot.go`（SHA-256 快照/差异）、`bindings.go:106 Validate`（拒绝 `.py/.mjs/.js/.sh/.ts` 与 `python/node/npx/seoskill` 前缀，必须指向已注册原生 operation）；`native/registry.go:20-26` 冻结 19 包，`L127 Registry.Run`、`L150 Missing`、`L201 ApprovalError` | 无自动语义触发，由 UI/CLI 显式按名调用；15 个完成原生，4 个（semrush/relay-image-generation/namecheap-dns/alidns-dns）`dependency_missing` |
| §基线-5 | 知识库 / RAG / docling | `internal/knowledge/documents.go:36 SpaceSpec`、`L46 Embedder`、`ingest.go:18 Ingest`（原文+分块+异步 embedding 入队）、`embeddings.go:76 EnsureSpace`（模型/维数/距离固定，拒绝混算）、`recall.go:50 Retrieve`、`L159 keywordSearch`、`L254 vectorSearch`、`L373 fuseCandidates`、`L559 ReindexSite`；无 embedding 时降级 `keyword_only`；`docparse/docparse.go:254 ParseByExtWithOptions`（纯 Go docling，PDF/DOCX/PPTX/XLSX/XLS/CSV/DOC/EPUB/CHM/EML/SVG/CAD/GLB）；`localvec/` n-gram 哈希向量 | 无"知识库未覆盖则拒答"硬门禁；无规则条目的官方文档核对日期元数据 |
| §基线-6 | 记忆 / 持久化 | `internal/memory/store.go:40 Store`（doc/memory/note，JSON + SQLite 双实现，`Search` 关键词 4x/1x + localvec 余弦）、`task.go EntryFromTask`（任务沉淀）；`aichat/store.go:111 CreateSession`、`L202 Messages`、`L237 Append`（含 input/output tokens、refs_json、error）；`localdb/db.go:66 migrate` | 无按 `(projectId,key)` 的结构化站点上下文表族；无 `updated_by` 来源标记；研究日志 30 天时效未实现 |
| §基线-7 | 成本 reserve/settle | `internal/store/budget.go:14 ReserveBudget`（atomic numeric 预留，余额不足显式失败）、`L71 SettleBudget`；`research/metering.go:49 reserveMarginPercent=20`、`L52 ReserveAmount`（big.Rat + 20% 余量）、`L119 Settle`（超预留自动补差）、`L164 writeLedger`；`research/tasks.go:59 Estimate`、`L185 Cost{Actual,Currency,Source,Unknown}`、`L302 reserve`、`L319 finish`；`policy/budget.go ValidateAmount`（≤6 位小数）、`policy/approval.go HashParams`（规范化 JSON SHA-256） | 无"无 estimator 不允许注册"的硬约束；无批量共享一条 reservation；无未结算 hold 自动过期归还 |
| §基线-8 | 策略 / GEO / 评分 | `crawl/rules.go:291 evaluateRules` 输出 `RuleFinding{Severity: high/medium/low}`；`skills/native/content.go:234 validateContentRun`（checks map: state/research/brief/sources/claims/draft/links/metadata，值 pass/warn/fail + verdict）；`skills/native/avoid_ai_writing.go:29 Weight`、`L91 AnalyzeAIWriting`、`L150` 0–100 加权分；`skills/native/geo.go:132 summarizeGeo`（提及率/引用率/竞品占位/趋势）；`seoteam/types.go:79 Finding{Kind: fact/hypothesis/recommendation,EvidenceIDs}`；`dashboard/dashboard.go:290 computeHealth`、`ui/overview.go:882` 85/70/50 分档 | **22 项权重表、finding 七字段、Wilson 区间、drift 规则、GEO 五 lane 评分全部缺失**（全库 grep：`Wilson` 零命中；`drift` 仅 `reports/technical.go:2215` 英文注释 "templates can drift"） |
| §基线-9 | 站点构建 | `internal/sitebuilder/sitebuilder.go:133 Plan`、`L179 Apply`、`L212 Build`（输出 `dist/index.html`，无外部 astro 时写最小 HTML 兜底）、`L238 Deploy`（Deployer + 审批）、`L293 Guide`、`L333 Check`（title/canonical/lang）、`L391 safeJoin` | 仅首页模板，非多页生成器；无 frontmatter→HTML+JSON-LD 同源 |
| §基线-10 | AI 提供者 / 流式 | `internal/ai/client.go:18-31` 仅 `BackendOpenAI`/`BackendOllama`；`openai.go` 全部 `"stream":false`；流式在 agent 层：`agent/models.go:173 Stream`、`L279 openAIModel.Stream`（SSE）、`L386 parseSSE`、`agent/pool.go:164 Pool.Stream`（熔断 + 故障转移）、`Usage{PromptTokens,CompletionTokens,TotalTokens,CostUSD}`；`ui/ai_chat.go`（896 行）+ `aichat/store.go` 会话持久化 | **无原生 Claude provider**（`claude` 仅作 AI 引荐域名与 MCP 客户端名出现）；OpenAI 兼容端点可间接接 |
| §基线-11 | 研究工作流 | `internal/research/actions.go:72 ActionSpec`、`L120 AllActions`、`L131 Request`、`L154 PollRef`、`L223 Normalize`、`L433 CacheKey`；`tasks.go:195 Execute`（估值→预留→调用→结算→缓存）、`L242 Poll`、`L529 annotateRow`（source/observed_at）；UI `ui/research_projects.go`、`research_plan.go`、`research_hub.go:486 batch.Title`、`live_sources.go`、`team_evidence.go` | 无独立研究计划 DSL / 证据图谱类型；无"研究日志时效"机制 |
| §基线-12 | 索引 / GSC / Bing | `internal/providers/google/gsc.go`（538 行）、`ga4.go`（508 行）；`providers/bing/bing.go`（364 行）；`indexing/indexnow.go:37 NewIndexNowKey`（单次上限 10,000 URL、30s 超时）、`indexmysite.go:130 readCredits`/`L280 indexMySiteApprove`（审批+额度）；`rank/`（service/store/sqlite/dataforseo，约 800 行）可做关键词追踪与 SERP 采集 | **Yandex 无 provider**（`indexing/indexnow.go:338` 仅文案提及"IndexNow 共享给 Yandex"，非数据接入） |
| §基线-13 | Sitemap / 覆盖率 / 内链 | `internal/sitemap/`（`Discover()` 同站递归）；`reports/monitoring.go:86 indexCoverageHandler`、`L263 aiLoadSitemapExposure`（纪律："全站收录只接受 GSC Page Indexing 快照；Sitemap 与 URL Inspection 不是收录状态，不能回填"）、`maxSitemapUrls=100000`；`reports/technical.go:1424 techInternalLinksHandler`、`L1580 techCheckLinkTarget`；`performance/lighthouse.go:375 Performance`、`crux.go:126 fetchField`（lab/field 分离 + P75） | 无 sitemap `lastmod` 可信度检查；无跨两份 GSC 导出的 `index_coverage_diff` |
| §基线-14 | 验证 | 契约冻结 `TestFrozenCatalog`（59 命令/128 帮助/28 报告/15 工具）；`verification.md` 225 条目 implemented 220 / planned 0 / dependency_missing 5 / contract_pass 0 / live_pass 0；严格门禁 `MYGO_SEO_REQUIRE_FULL_COVERAGE=1 go test ./tests/contract -run '^TestMatrixCoverage$'` | 28 报告仍 implemented 而非 contract_pass（无上游逐字节 golden）；付费/写入 live_pending |

### 0.4 主体不可动摇的边界（用于"不做"判定）

1. Go + PostgreSQL 唯一主库；PG 不可达不静默降级 SQLite（本地 SQLite 仅缓存/配置）。
2. 全量原生 Go 重写；禁止旧 Python/Node/shell 脚本与上游 SEO CLI 作为运行期回退。
3. UI / CLI / MCP 共用同一 Dispatcher；业务状态来自服务端持久化，不从模型自由文本解析。
4. 59 命令 / 128 帮助 / 28 报告 / 15 MCP 工具的冻结契约不可漂移（新增能力走扩展接口，不改冻结项）。
5. 桌面优先；不做 Android、浏览器扩展复制、公开 SaaS 计费运营。
6. 许可边界：上游 Apache-2.0、ARTEX AGPL-3.0（当前未复制 ARTEX 模块）。

### 0.5 数量核对（防止"一样不落"变成"数字对不上"）

- open-seo 文档正文声明 **87 个 MCP 工具**；按第 5.2 节表格逐项数：身份 7 + 关键词 8 + 竞对 4 + SERP 3 + AI Visibility 16 + 排名 9 + Local SEO 8（表格写"10"但仅 8 个具名，2 个以"等"省略）+ GSC 5 + GA4 12 + 审计 7 + 报告 8 + 其它 1 = **88 项，其中 `search_serp_locations` 在 SERP 域与排名域重复列出一次，去重后正好 87**。本清单逐项列 87 个唯一工具，并把重复列与两个未具名项显式标注。
- seo-prompt-master 文档写"60+ 检查项"，正文第 2.3 节按文字逐条拆得 **62 条具名检查**（站点级 25、页面级 37），另含评分硬规则 3 条、RFC 9309/UA 表、CI gate 等，本清单拆到 **120+ 行**。
- ultimate-seo-geo 文档写"22 项权重、77 脚本、17 场景"，本清单逐项列 22 + 77（按脚本名）+ 17 + finding 七字段 + Wilson 判定 5 + drift 17。
- fire-your-seo 6 Phase × 必查项、五 lane、8 份参考文档，本清单拆到 **90+ 行**。

---

## 1. every-app/open-seo：87 MCP 工具 + 数据模型 + 成本 + 共享记忆 + Skill 机制

### 1.0 定位与总体判断

竞品是"Agent-first 的 SEO 数据服务"：MCP 是唯一能力入口，Web UI 是第二前端，付费数据（DataForSEO）包装成按次计费工具、免费数据（GSC/GA4）不计量，项目记忆统一 Agent/UI/SAM 的上下文。go_seo 是"证据优先的桌面 SEO 工作台"，已有 15 工具 + Dispatcher + PG 持久化。**能力结构可借鉴，工具数量、SaaS 计费与 Serverless 运行时不借鉴**（见 §1.7 不吸收清单）。

工具对象的建议统一结构（来自 `src/server/mcp/server.ts:registerOpenSeoTools`）：`{ name, config:{title, description, inputSchema, outputSchema, annotations, _meta}, handler }`；注解统计：`readOnlyHint:true` 30 个、`false` 38 个、`destructiveHint:true` 11 个、`openWorldHint:true` 38 个；`maxToolInputElements:20_000`（注释说明最大真实输入 2000 个关键词）；Zod schema 经 `memoizeJsonSchema` 按 isolate 缓存；`objectSchema` 允许输出附加字段以兼容缓存客户端；`output-schema-contract.test.ts` 保证每工具输出 schema 可校验。

**总建议**：`增强` — 落点 `internal/mcp/server.go`（工具对象加 annotations/cost/network 元数据）+ `internal/contracts/catalog.go`（把 `docs/reference/report-*.json` 转成逐工具 inputSchema/outputSchema）+ `internal/policy`（按注解做审批分级）。验收：15 个现有工具逐个有 schema 与契约测试；新增工具必须同时有 estimator 与 schema，否则注册失败。

### 1.1 身份与项目（7 项）

| 编号 | 竞品行为（源文件证据） | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-01 | `whoami`：描述明确"Uses no credits"；返回身份、组织与额度，不扣费（`docs/competitive/open-seo.md` §5.2、§5.1） | §基线-1 有 `seo_sites`（列 GSC 属性）与 CLI `auth whoami`，但 MCP 无身份/额度工具 | `增强` — 给 `seo_sites` 加 `cost:0` 注解；如需独立 `whoami`，作为扩展工具走 `internal/cli` | P1 | 工具描述与返回不含任何扣费字段；`TestMCPToolList` 注解断言 |
| OS-02 | `list_projects`：列当前组织全部项目，含归档态（`projects.archivedAt`） | `seo_sites` + site 命令已有站点集合；无"项目"层（go_seo 是 workspace/site 两级） | `保留` — 站点即项目等价物 | - | 现有 `TestSiteScopePoolReuse` 复核跨站隔离 |
| OS-03 | `create_project`：新建项目；部分唯一索引 `projects_one_default_per_organization_idx` 只约束 Default 行，防并发 get-or-create 竞态 | `migrations/0001_core.sql` 组合外键 + `internal/store` 事务局部 scope；无 get-or-create 唯一索引模式 | `增强` — 在 site 创建表加"默认站点"部分唯一索引（若业务需要） | P2 | 并发创建两个默认站点只成功一个（Go 并发测试） |
| OS-04 | `research_project_website`：从域名调研品牌/位置/语言等初始设置（付费） | §基线-11 `research.competitors`/`research.serp` 有部分证据；无"站点初始化调研"封装 | `新增` — `internal/research` 扩展动作 `site_research`，复用 13 动作骨架 | P2 | 有 estimator + 预算审批 + `observed_at`；付费前确认 |
| OS-05 | `save_project_website_setup`：把调研结果写回 `projects.brandName/locationCode/languageCode` | §基线-6 无结构化站点上下文；`internal/localcfg` 有本地配置 | `新增` — 并入 §1.4 共享站点记忆表族 | P0 | 写入带 `updated_by`，UI 可纠正 |
| OS-06 | `get_project_context`：返回四个 typed section（business_overview/current_goal/positioning/writing_preferences）+ custom，各 section 带 `updatedBy: user|sam|mcp` | §基线-6 有 memory.Recent/Search，但无 typed section 与来源标记 | `新增` — `internal/knowledge` 建 `site_context_sections` | P0 | 四个 typed key 可读写、来源可追溯 |
| OS-07 | `update_project_context`：写入 section；正文 ≤4000 字符、custom ≤20、竞品/关键页各 ≤100、日志保留 90 天 | 无上限约束 | `新增` — 同 OS-06，校验器放 `internal/knowledge/context.go` | P0 | 超限输入被拒（表驱动测试）；90 天清理任务 |

### 1.2 关键词（8 项）

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-08 | `list_saved_keywords`：列 `savedKeywords`，唯一键 `(projectId,keyword,locationCode,languageCode)` | §基线-12 `internal/rank` 有关键词添加与历史；`seo_data` 可读 GSC 查询 | `增强` — 若需保存词表，复用 `rank` 表并加国家/语言唯一键 | P2 | 重复词插入被唯一约束拒绝 |
| OS-09 | `remove_saved_keywords`：批量删除已存词（destructive） | 无同等工具 | `新增` — `internal/rank` 删除动作 + `destructiveHint` 注解 | P2 | 删除需审批，删除后历史快照保留 |
| OS-10 | `get_suggested_keywords`：DataForSEO Labs 建议词（免费或计费依 provider） | `research.keyword_ideas` 动作已定义 | `保留/增强` — 映射 `seo_research` 的 keyword_ideas | P1 | 工具描述含 provider 与 cost 来源 |
| OS-11 | `research_keywords`：每次 1–5 个 seed、默认 150 结果；Labs 覆盖 94 国、Google Ads endpoints 217 国；`googleAdsOnly` 国家无 KD/intent | §基线-11 13 动作含 `keyword_metrics`；无"1–5 seed + 150 行"的产品策略写进工具 | `增强` — 在 `internal/research/actions.go` 加参数边界与 `unknown` 语义 | P1 | 超出 seed 数被拒；googleAdsOnly 返回 KD=null 而非 0 |
| OS-12 | `save_keywords`：写关键词到项目；Skill 硬规定"未经用户确认不得调用" | 无独立保存动作 | `增强` — 复用 OS-08 落点，强制审批 | P1 | 无审批的调用被 `internal/policy` 拒绝 |
| OS-13 | `get_keyword_metrics`：一次最多 700 个词；`keywordMetrics` 缓存"最新一次"指标 | §基线-11 `keyword_metrics` 动作 + 缓存；无 700 上限 | `增强` — 参数上限 + 缓存表 | P1 | 第 701 个词被拒；缓存命中不重付费 |
| OS-14 | `get_ranked_keywords`：读已排名词（GSC 免费，非 DataForSEO） | `striking-distance`/`second-page`/`seo_data` 已有等价语料 | `保留` — 映射到现有报告 | - | `TestReportParity` 复核 |
| OS-15 | `get_domain_keyword_suggestions`：竞品域名词建议；Google-Ads-only 国家直接返回校验错误 | `research.competitors` 部分覆盖 | `增强` — provider 不支持时给明确校验错误，不返回空数组 | P1 | 表驱动测试：不支持国家返回 `unsupported` 而非 0 行 |

### 1.3 竞对 / 域名 / 反链（4 项）

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-16 | `get_domain_overview`：域名整体指标（付费） | `research.competitors`、`research.top_pages` | `保留` | - | 现有 `TestResearchActions13` 复核 |
| OS-17 | `get_backlinks_overview`：反链概览（`backlinkSnapshots` 显式缓存表） | `research.backlinks` + `link_gap` | `增强` — 补缓存表与 `fetchedAt`，避免重复付费 | P1 | 同一 key 24h 内不重复计费 |
| OS-18 | `get_backlinks_profile`：反链明细 | 同上 | `保留/增强` | P2 | 同上 |
| OS-19 | `find_serp_competitors`：从 SERP 找竞品 | `research.serp`/`serp_overlap` | `保留` | - | 现有测试复核 |

### 1.4 SERP（3 项）

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-20 | `get_serp_results`：SERP 结果（所有国家可用） | `research.serp` | `保留` | - | `TestResearchActions13` |
| OS-21 | `search_serp_locations`：位置代码搜索；**此工具在文档表格中被 SERP 域与排名域各列一次，是 87 vs 88 的差异来源** | 无等价工具 | `新增` — `internal/research` 位置码查询（可离线表） | P2 | 位置码返回 name/country/language |
| OS-22 | `show_serp_results`：MCP Apps widget（在客户端渲染表格） | §基线-3 只有 JSON/文本，无 widget | `不做` — UI 在自有桌面渲染，不复制 MCP Apps widget | - | 无需验收，记录理由 |

### 1.5 AI Visibility（16 项）

竞品 6 张表：`aiTrackers`（六引擎布尔开关 + 位置/语言 + 调度）、`aiPrompts`（**文本永不修改，编辑=归档旧行+新增行**）、`aiRuns`（部分唯一索引限制每 tracker 一个活跃 run）、`aiObservations`（run 开始即按 prompt×engine 建满 pending 行）、`aiSources`（按引擎引用顺序）、`aiMatches`（品牌名/域名快照 + firstMention 字符偏移）。六引擎固定枚举：`chatgpt`/`gemini`/`claude`/`perplexity`/`googleAiOverview`/`googleAiMode`。

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-23 | `get_ai_visibility_tracker`：读 tracker 配置（六开关 + 调度） | §基线-8 `geo` Skill 汇总提及/引用；无 tracker 配置表 | `增强` — 在 `internal/reports/ai_search.go` 建 tracker 配置结构 | P1 | 六开关独立存储，可禁用单个引擎 |
| OS-24 | `explore_prompt`：提示词探索（不扣费） | 无 | `新增` — 扩展 `research.ai_answers` 的 prompt 管理 | P2 | 不触发付费调用 |
| OS-25 | `generate_ai_visibility_prompts`：生成提示词（计费） | `research.ai_answers` 部分覆盖 | `增强` — 加 cost 与 prompt 版本 | P1 | estimator 存在 |
| OS-26 | `research_ai_visibility_prompts`：研究提示词（计费） | 同上 | `增强` | P2 | 同上 |
| OS-27 | `complete_ai_research_setup`：一键补齐 tracker/prompt 配置 | 无 | `新增` — `internal/skills/native/geo.go` 扩写 | P2 | 缺项时提示、不静默填默认值 |
| OS-28 | `update_ai_research_keywords`：更新研究关键词 | `research.ai_answers` 参数 | `增强` | P2 | 变更旧关键词不改写历史观察 |
| OS-29 | `save_ai_visibility_tracker`：保存 tracker（写操作） | 无 | `新增` — `internal/policy` 纳入写入审批 | P1 | 无审批写入被拒 |
| OS-30 | `estimate_ai_visibility_cost`：执行前给成本上界 | §基线-7 `Estimate()` 已有模式 | `增强` — 复用 `internal/research/metering.go` 的 estimator | P0 | 估计与结算共用同一 `creditsForProviderUsd` 公式（测试断言相等） |
| OS-31 | `set_ai_visibility_schedule`：设置调度间隔 | §基线-14 有调度/周审计基础（`TestScheduleDedup`） | `增强` — 复用 `internal/automation` | P1 | 去重调度测试通过 |
| OS-32 | `run_ai_visibility_check`：执行一次六引擎检查；部分唯一索引保证同时只跑一个 | §基线-2 的 `rank_check_runs` 模式在 go_seo 尚无对应表；`automation` 有租约 | `新增` — 建 `ai_runs` 表 + `partial unique index WHERE status IN ('pending','running')` | P0 | 并发第二次 INSERT 失败并返回"已在运行" |
| OS-33 | `get_ai_visibility_run`：读 run 状态（queued/running/completed/partial/failed） | 无 | `新增` — 同上表族 | P1 | partial 状态保留失败明细 |
| OS-34 | `get_ai_visibility_results`：读观察结果 | `geo` Skill 汇总 | `增强` — 结构化观察表 | P1 | 每条含 prompt/engine/observed_at |
| OS-35 | `get_ai_visibility_answer`：读单条答案 Markdown | 无 | `新增` — `aiObservations.answerMarkdown` | P2 | 答案与本观察 prompt 文本绑定 |
| OS-36 | `get_ai_visibility_sources`：读引用来源（按引擎顺序） | `ai-referrals` 报告有 GA 来源 | `增强` — 新增 AI 回答来源表 | P1 | position 顺序可复现 |
| OS-37 | `get_ai_visibility_trend`：趋势 | `geo` Skill 跨周趋势 | `保留/增强` | P2 | 现有 `TestNativeGeoSummary` 复核 |
| OS-38 | `export_ai_visibility_data`：导出 | §基线-3 无导出格式 | `新增` — CSV/JSON 导出走 `internal/cli export` 扩展 | P2 | 导出字段含口径与时间戳 |

### 1.6 排名追踪（9 项，含共用 location 工具）

`rank_check_runs` 的部分唯一索引 `(config_id) WHERE status IN ('pending','running')` 用**数据库约束**实现"同配置同时只跑一个"，第二次 INSERT 失败即"已在运行"信号。`rankSnapshots.trackingKeywordId` **故意无 FK**，删词后历史仍在。`position=null` 表示 Top20 未找到。`matchCase` 默认 false（大小写敏感词如 "Nodex" 需开启）。

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-39 | `create_rank_tracker`：配置 domain/位置/语言/设备 both\|desktop\|mobile/serpDepth/调度 | §基线-12 `internal/rank` 有词与检查，无 tracker 配置 | `增强` — `internal/rank` 增 `rankTrackingConfigs` | P1 | 国家级/本地级分流唯一索引 |
| OS-40 | `get_rank_tracker`：读配置 | 同上 | `增强` | P2 | 配置回读一致 |
| OS-41 | `get_rank_history`：历史位置（null=未找到） | `rank/store.go` 历史 | `增强` — null 与 0 必须独立（§基线-14 已有 `TestMissingIsNotZero`） | P0 | 未找到写 null，不写 0 |
| OS-42 | `add_rank_tracking_keywords`：加词（含 `matchCase`） | `rank` 加词 | `增强` — 加 `matchCase` 字段 | P2 | 大小写敏感词测试 |
| OS-43 | `remove_rank_tracking_keywords`：删词 | 无 | `新增` — 只删配置不删快照（无 FK 设计） | P2 | 删词后历史仍可读 |
| OS-44 | `pin_rank_tracking_keywords`：置顶 | 无 | `新增` — UI 排序字段 | P2 | 排序稳定 |
| OS-45 | `estimate_rank_tracker_cost`：描述写"估计是上界，多数只花一半"，要求把用户批准的估计作为 `maxCostCredits` 传给 run | §基线-7 `Estimate()` + `budget_approval` | `增强` — 描述与参数照搬到 `seo_research` 付费动作 | P0 | 超 `maxCostCredits` 时拒绝运行 |
| OS-46 | `run_rank_tracker`：共享 hold（每 balance 最多一个），每调用单独换算 | §基线-7 逐调用 reserve；无批量共享 | `增强` — `internal/research/tasks.go` 批量 reserve 复用一条 | P1 | 50 个并发调用只产生 1 条 reservation |
| OS-47 | `search_serp_locations`（共用，见 OS-21） | 同 OS-21 | 同 OS-21 | P2 | 同 OS-21 |

### 1.7 Local SEO（10 项，8 具名 + 2 未具名）

7 张表：`localRankTrackers`（地址/CID/placeId/经纬度/gridSize/spacingKm）、`localRankKeywords`、`localRankChecks`、`localRankScans`、`localRankPoints`（row/col/经纬度/status/rank/resultsCount）、`localRankBusinesses`（identity/rating/reviews）、`localRankResults`（pointId/businessId/rank）。这是"网格坐标 × 关键词 × 竞品商家"三维模型。

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-48 | `search_local_businesses`：本地商家搜索 | 无本地 SEO 能力（15 原生 Skill 无 local） | `不做` — go_seo 已定范围不含本地商家网格；记录为明确排除 | - | 记录理由 |
| OS-49 | `get_local_serp_results`：本地 SERP | 同上 | `不做` | - | 同上 |
| OS-50 | `get_google_business_questions`：GBP 问答 | 同上 | `不做` | - | 同上 |
| OS-51 | `get_business_profile`：GBP 资料 | 同上 | `不做` | - | 同上 |
| OS-52 | `get_business_reviews`：评论 | 同上 | `不做` | - | 同上 |
| OS-53 | `get_business_updates`：动态 | 同上 | `不做` | - | 同上 |
| OS-54 | `list_business_categories`：类目 | 同上 | `不做` | - | 同上 |
| OS-55 | `get_local_rank_grid`：网格排名热力 | 同上 | `不做` | - | 同上 |
| OS-56 | 未具名工具 1（文档以"等"省略） | 无法映射 | `不做` — 文档未给名称，无法原子化；如后续补齐原文再评估 | - | 记录缺口 |
| OS-57 | 未具名工具 2（同上） | 无法映射 | `不做` | - | 同上 |

### 1.8 GSC（5 项）

竞品纪律：`gscConnections` 每项目一个 property，重选即替换；**无缓存、每次实时查 Google**（理由：Google 不收费，且要新鲜）；16 个月、约 3 天延迟钳制、≤1000 行分页。

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-58 | `list_search_console_sites`：列已授权的 GSC site | `seo_sites`（§基线-1） | `保留` | - | `TestMCPAllToolsRegistered` |
| OS-59 | `set_search_console_site`：选项目 property | `sites add`/`auth` 流程 | `保留` | - | 项目切换清上下文（§基线-14 `TestSiteSwitchClearsContext`） |
| OS-60 | `get_search_console_performance`：性能查询，免费不计量 | `seo_data` + `gsc-query` | `保留` | - | 真实 GSC 14 属性已验证（§基线-14） |
| OS-61 | `inspect_urls`：URL Inspection（只读快照） | `reports/monitoring.go:86` + `url-inspect` 命令 | `保留/增强` — 保持"全站收录只接受 Page Indexing 快照"纪律（§基线-13） | P0 | 快照数量与原因守恒（现有测试） |
| OS-62 | `show_search_console_performance`：MCP Apps widget | 无 widget | `不做` — 桌面 UI 自有渲染 | - | 记录理由 |

### 1.9 GA4（12 项）

竞品纪律：GSC/GA4 读取完全免费、不计量（spec 0003："Google 不收费，所以不应该像 DataForSEO 那样扣 credits"）。`ga4Connections` 多 `propertyId`/时区/币种字段。

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-63 | `list_google_analytics_properties`：列 GA4 属性 | `analytics google properties`（§基线-14 已验证 17 属性） | `保留` | - | 现有测试 |
| OS-64 | `set_google_analytics_property`：选属性 | `analytics`/连接中心 | `保留` | - | 属性隔离测试 |
| OS-65 | `get_google_analytics_organic_landing_pages`：自然落地页 | `ai-referrals` 报告 + `seo_data` | `保留` | - | `TestGA4LandingPagesContract` |
| OS-66 | `get_google_analytics_page_performance`：页面表现 | `seo_data` + 报告层 | `保留/增强` | P2 | 与 GSC 页面键对齐 |
| OS-67 | `get_google_analytics_key_events`：关键事件 | GA4 provider 有转化事件字段 | `增强` — 报告层暴露关键事件 | P2 | 字段名与 GA4 一致 |
| OS-68 | `get_search_opportunities`：搜索机会 | `page-opportunities`/`quick-wins` | `保留` | - | `TestReportParity` |
| OS-69 | `get_google_analytics_organic_overview`：自然流量概览 | `search-performance-overview` | `保留` | - | 同上 |
| OS-70 | `get_google_analytics_traffic_acquisition`：流量获取 | §基线-12 GA4 有维度数据 | `增强` — 扩展 `seo_data` 维度 | P2 | 维度枚举测试 |
| OS-71 | `get_google_analytics_measurement_health`：测量健康 | 无 | `新增` — GA4 审计方向 `internal/providers/google/ga4_audit.go`（参考 ultimate 同类） | P1 | 缺失事件/重复触发/测试主机检测 |
| OS-72 | `get_google_analytics_ecommerce_performance`：电商表现 | 无电商专用报告 | `不做` — 超出 go_seo 当前 GSC/GA4 工作台范围 | - | 记录理由 |
| OS-73 | `get_google_analytics_site_search`：站内搜索 | 无 | `不做` — 同上 | - | 同上 |
| OS-74 | `get_google_analytics_audience_breakdown`：受众细分 | 无 | `不做` — 同上 | - | 同上 |

### 1.10 站点审计（7 项）

4 张表：`audits`（config JSON、pagesCrawled/pagesTotal、lighthouseTotal/Completed/Failed、currentPhase 默认 discovery、errorCode/errorDetail/failedPhase）、`auditPages`（statusCode/redirectUrl/canonicalUrl/robotsMeta/og*/wordCount/imagesMissingAlt/internalLinkCount/hasStructuredData/isIndexable/xRobotsTag/crawlDepth/inSitemap/contentHash/fetchClass/responseTimeMs）、`auditIssues`（pageId 可空=站点级，issueType/severity critical|warning|info/detailsJson）、`auditLighthouseResults`（strategy mobile|desktop + 四分 + LCP/CLS/INP/TTFB/payloadSizeBytes）。

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-75 | `run_site_audit`：启动爬虫审计（免费，JS 渲染另计） | `seo_crawl` + `crawl-queue` + `report.site-crawl` | `保留/增强` — 补 `currentPhase` 与 failPhase 状态机 | P1 | 失败阶段可追溯 |
| OS-76 | `list_site_audits`：列审计 | 无审计任务列表（有 `crawl-queue`） | `增强` — `internal/crawl` 增审计运行表 | P2 | 列表按时间倒序 |
| OS-77 | `delete_site_audit`：删除 | 无 | `增强` — 带 `destructiveHint`，仅删任务不删证据 | P2 | 审批测试 |
| OS-78 | `get_audit_status`：进度（pagesCrawled/pagesTotal） | `crawl` partial/complete 状态 | `增强` — 暴露计数 | P1 | 取消后不启动新写入 |
| OS-79 | `get_audit_issues`：问题清单（三级严重度） | §基线-8 `RuleFinding.Severity` high/medium/low | `增强` — 统一为 critical/warning/info（见 §3 finding 契约） | P0 | 严重度枚举一致 |
| OS-80 | `get_audit_pages`：页面明细 | `report.audit-page`/`audit-urls` | `保留/增强` — 补 `contentHash`（drift 快照用） | P1 | 标准化哈希可复算 |
| OS-81 | `get_audit_lighthouse`：四分 + 四指标 | §基线-13 `performance/lighthouse.go` + `crux.go` lab/field 分离 | `保留` — go_seo 更强（含 CrUX field） | - | `TestLabFieldFallback` |

### 1.11 报告（8 项）

`reports` 表带 `skill` 列（产出者 slug）、`templateId`、`sizeBytes`、`shareToken`、`sharedAt`；`reportTemplates` 存 instructions。

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-82 | `save_report`：存 HTML 报告 | §基线-3 28 报告结构化 sections | `保留` — **不退回 HTML blob** | - | 结构化 section 可解析 |
| OS-83 | `list_reports`：列报告 | `reports list` + `seo_report` | `保留/增强` — 旧三工具未注册，走扩展接口 | P2 | 契约不漂移 |
| OS-84 | `get_report`：读报告 | `seo_report` | `保留` | - | `TestMCPReportDispatch` |
| OS-85 | `set_report_sharing`：分享（shareToken） | 无分享 | `不做` — 桌面单机无 SaaS 分享场景 | - | 记录理由 |
| OS-86 | `delete_report`：删报告 | 无 | `增强` — 本地报告管理，`destructiveHint` | P2 | 审批测试 |
| OS-87 | `list_report_templates`：模板列表 | §基线-4 Skills 包可视为模板 | `增强` — UI 暴露 `skill list` | P2 | `TestNativeSkillWorkflows` |
| OS-88 | `save_report_template`：存模板 | `skills/loader.go` YAML 前置 | `保留` — 用 Skill 包替代模板表 | - | 快照哈希测试 |
| OS-89 | `delete_report_template`：删模板 | 无 | `不做` — Skill 包由文件系统管理，不走运行时删除 | - | 记录理由 |
| OS-90 | `submit_indexnow_urls`：IndexNow 提交 | §基线-12 `indexing/indexnow.go`（上限 10,000 URL、30s 超时）+ `seo_submit` | `保留` | - | `TestSubmitActions6` |

> 工具合计核对：OS-01..OS-90 中 OS-21/OS-47 是同一工具的两处列示，OS-56/OS-57 是文档未具名项，故唯一具名工具 = 88 − 1（重复）= 87；本清单对 87 个唯一工具逐一给出判定（OS-56/57 为对文档缺口的显式标注，不计入 87）。

### 1.12 数据模型表族映射（逐表，约 45 张）

源：`src/db/*.schema.ts`（SQLite）与 `src/db/pg/*.schema.ts` 镜像，各 53 个 SQL 迁移，由 `schema-parity.test.ts` 保证一致。go_seo 是 PG 唯一主库，不做双方言 parity，但表语义逐项判定。

| 编号 | 竞品表（关键字段/约束） | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-T01 | `user`（`lastActiveOrganizationId` 故意不放 additional fields，防用户经 `/update-user` 改写） | go_seo 无用户表（桌面单机） | `不做` — 无多用户 | - | 记录 |
| OS-T02 | `session`/`account`/`verification`（Better Auth 标准） | `internal/oauth` + `localcfg` 本地 token | `保留` — 等价简化实现 | - | OAuth 测试 |
| OS-T03 | `organization`/`member`/`invitation`（受邀者全 admin；角色不进 token，每请求重查 member） | §基线-0 workspace/site 两级 + RLS | `保留` — "每次调用校验作用域"内核已在 | - | `TestScopeRequired`/`TestWorkspaceCannotReadSiteData` |
| OS-T04 | `apikey` 绑定创建时活跃组织，成员资格丢失即失效 | 本地 API key 无组织维度 | `增强` — 凭证绑定 site | P1 | 跨站凭证不可读他站数据 |
| OS-T05 | `userOnboardingAnswers`/`userSignupCampaigns`/`guestAccounts`/`accountDeletionRequests` | 无 | `不做` — SaaS 账号魔术 | - | 记录 |
| OS-T06 | `organizationActivationState`（首 MCP 授权/调用一次性里程碑，永不回退） | 无 | `不做` — 运营指标 | - | 记录 |
| OS-T07 | `billingCustomerStatus`/`dataRefreshClaims`（刷新互斥） | §基线-14 `TestRefreshSingleFlight` | `保留` — 刷新互斥已有 | - | 现有单飞测试 |
| OS-T08 | `projects`（brandName/locationCode 2840/languageCode en/archivedAt） | site 表 + scope | `增强` — 加品牌/位置/语言字段供 Skill context 用 | P1 | 字段可读写 |
| OS-T09 | `savedKeywords`（四元唯一） | `rank` 表 | `增强` — 见 OS-08 | P2 | 唯一约束 |
| OS-T10 | `savedKeywordTags` + `Assignments`（normalizedName 唯一，颜色按 tag id 稳定派生） | 无 | `不做` — 关键词标签非核心 | - | 记录 |
| OS-T11 | `keywordMetrics`（缓存最新指标 + fetchedAt） | `research/metering.go` 缓存 + `annotateRow` | `保留/增强` — 补 fetchedAt | P1 | 缓存命中成本为 0 |
| OS-T12 | `rankTrackingConfigs`（devices both\|desktop\|mobile、serpDepth、scheduleInterval、部分唯一索引按 location_name 分流） | `rank` 无配置表 | `新增` — OS-39 落点 | P1 | 两级唯一索引 |
| OS-T13 | `rankTrackingKeywords`（matchCase、pinnedAt） | `rank` 词表 | `增强` — OS-42/44 | P2 | 字段持久化 |
| OS-T14 | `rankCheckRuns`（部分唯一索引实现单飞） | `automation` 租约 + `TestScheduleDedup` | `增强` — 表约束比应用层租约更可靠，二者可并存 | P0 | 并发 INSERT 只一个成功 |
| OS-T15 | `rankSnapshots`（trackingKeywordId 无 FK；position null=未找到；serpFeatures） | `rank/store.go` 历史 | `增强` — null 语义 + 无 FK 保留 | P0 | `TestMissingIsNotZero` |
| OS-T16 | `audits`（currentPhase/errorCode/failedPhase） | `crawl` 状态 | `增强` — OS-75 | P1 | 失败阶段可读 |
| OS-T17 | `auditPages`（contentHash/fetchClass/responseTimeMs/isIndexable/inSitemap） | `report.audit-page` 输出 | `增强` — 加 contentHash 供 drift | P1 | 哈希可复算 |
| OS-T18 | `auditIssues`（pageId 可空=站点级，severity 三档） | `RuleFinding.Severity` | `增强` — 统一 finding 契约 | P0 | validator 校验 |
| OS-T19 | `auditLighthouseResults`（strategy + 四分 + 四指标 + payloadSizeBytes） | `performance/lighthouse.go` | `保留` | - | `TestLabFieldFallback` |
| OS-T20 | `aiTrackers`（六布尔开关 + 调度 + lastSkipReason） | 无 | `新增` — OS-23 | P1 | 六开关独立 |
| OS-T21 | `aiPrompts`（**文本不可变，编辑=归档+新增**） | 无 | `新增` — OS-24 落点 | P1 | 更新旧 prompt 被拒，只能归档 |
| OS-T22 | `aiRuns`（部分唯一索引单飞 + trigger 三值 + status 五值） | 无 | `新增` — OS-32 | P0 | 并发单飞 |
| OS-T23 | `aiObservations`（run 开始即建满 prompt×engine pending 行） | 无 | `新增` | P1 | 行数 = prompt×engine |
| OS-T24 | `aiSources`（url/domain/title/position） | `ai-referrals` GA 来源 | `增强` — 新增 AI 回答来源表 | P1 | 顺序稳定 |
| OS-T25 | `aiMatches`（品牌名/域名快照、own/mentioned/cited/firstMention 偏移） | `geo.Summary` 汇总 | `增强` — 结构化观察 | P1 | 品牌改名不重写历史 |
| OS-T26 | `localRank*` 7 表 | 无 | `不做` — 本地 SEO 不在范围 | - | 记录 |
| OS-T27 | `gscConnections`（每项目一个 property，重选替换，实时查） | `providers/google/gsc.go` + site 绑定 | `增强` — 按 §基线-13 改为"原始行落盘 + 抓取值"，比竞品更适合离线 | P1 | GSC 原始数据带 `fetched_at` |
| OS-T28 | `ga4Connections`（propertyId/时区/币种） | `ga4.go` | `保留/增强` | P2 | 时区测试 |
| OS-T29 | `projectContextSections`（PK `(projectId,key)`，updatedBy user\|sam\|mcp，typed 四键 + custom） | 无 | `新增` — OS-06 落点 | P0 | 上限 4000 字符/20 custom |
| OS-T30 | `projectCompetitors`（domain 每项目唯一，≤100） | `research.competitors` 结果 | `新增` — 结构化保存 | P1 | 唯一约束 |
| OS-T31 | `projectKeyPages`（role hub\|spoke\|money\|other，≤100） | 无 | `新增` | P1 | 角色枚举 |
| OS-T32 | `projectResearchLog`（entryDate/summary/createdBy，保留 90 天，30 天时效） | 无 | `新增` — 用于"避免重复付费" | P0 | 30 天内重复研究复用并告知用户 |
| OS-T33 | `reports`（skill/templateId/sizeBytes/shareToken/sharedAt） | §基线-3 结构化 sections | `保留` — 增加 `skill` 列记录产出者 | P1 | 报告可追溯到 Skill |
| OS-T34 | `reportTemplates` | `skills` 包 | `保留` | - | 快照哈希 |
| OS-T35 | `samSessions`（聊天在 DO SQLite，D1 只存索引） | `aichat/store.go` 会话+消息全在 PG/SQLite | `保留` — go_seo 更强（统一审计） | - | 会话持久化测试 |
| OS-T36 | `embeds`（分享嵌入） | 无 | `不做` | - | 记录 |
| OS-T37 | `stripeProjectsGrants`/`stripeProjectsResources` | 无 | `不做` — SaaS 计费 | - | 记录 |
| OS-T38 | `telemetryState`（installId/lastHeartbeatAt/mcpToolCallCount） | go_seo 有 telemetry 命令但明确不继承上游目的地址 | `增强` — 本地计数可保留，不回传 | P2 | 不发外部请求 |
| OS-T39 | `crawlerCredentials`（Shopify RFC 9421 签名加密） | 无 | `不做` — 非 SEO 核心 | - | 记录 |
| OS-T40 | `account` 复用 GSC OAuth grant（token 加密，独立 flow 因 agency 场景） | `internal/oauth` 独立 flow + 本地 token | `保留` | - | `TestOAuth` |
| OS-T41 | `guestAccounts`（带密钥哈希 IP、claim token、每 IP 2 个） | 无 | `不做` — SaaS 获客魔术 | - | 记录 |
| OS-T42 | `dataRefreshClaims`（刷新互斥 token + nextAttemptAt） | `TestRefreshSingleFlight` | `保留` | - | 现有测试 |
| OS-T43 | `keywordMetrics` 与 `savedKeywords` join 渲染 | `research` + `seo_data` | `保留/增强` | P2 | 字段对齐 |
| OS-T44 | `backlinkSnapshots` 显式缓存 | 无缓存表 | `增强` — OS-17 | P1 | 24h 不重复付费 |
| OS-T45 | `apikey` 组织绑定与权限不进 token 原则 | §基线-0 RLS + 事务 scope | `保留` | - | 越界为零 |

### 1.13 成本 hold/settle（10 项原子规则）

源：`docs/maintainers/specs/0002-hosted-dataforseo-metering-with-autumn.md`。go_seo 已有等价 reserve/settle（§基线-7），逐规则核对如下。

| 编号 | 竞品规则 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-C01 | 没有 price estimator 的 client entry 编译不过 | `research/actions.go` ActionSpec 无 estimator 必填 | `新增` — ActionSpec 增 `Estimate` 字段，注册时校验非空 | P0 | 缺 estimator 的 action 注册失败（编译期或 init panic） |
| OS-C02 | 调前用 Autumn balance lock 原子预留（先 usage 后 topup），不足则 `INSUFFICIENT_CREDITS`，provider 根本不被调用 | `budget.go:14 ReserveBudget` 原子 numeric + `budget_exceeded` | `保留` | - | `TestBudgetExceeded` |
| OS-C03 | 调后按实际返回金额确认扣费或释放 | `SettleBudget` + `metering.Settle` | `保留` | - | 结算后 ledger 一致 |
| OS-C04 | 结算与请求绑定，客户端断开也跑（响应先返回，结算串行排队） | `tasks.go finish()` 随调用同步结算 | `增强` — 用 outbox 把结算入队，断线也执行 | P1 | 模拟断线后 ledger 仍结算 |
| OS-C05 | 估计与结算共用同一 `creditsForProviderUsd`，不漂移 | `metering.go` `ReserveAmount` 与 `Settle` 共用 big.Rat 金额 | `保留` | - | 断言估计与结算公式相等 |
| OS-C06 | 未结算 hold 自动过期归还 | 无过期机制 | `新增` — `internal/store/budget.go` 加 `expires_at` + 清理任务 | P1 | 超时后额度归还 |
| OS-C07 | 批量排名检查共享 hold（每 balance 最多一个） | 逐调用 reserve | `增强` — OS-46 | P1 | 50 并发 1 条 reservation |
| OS-C08 | 1000 credits = $1；自托管零加价，托管 +28% | go_seo 用 `Cost{Actual,Currency,Source,Unknown}` 记真实费用 | `保留` — 不加价 | - | 费用字段原样呈现 |
| OS-C09 | 数据源路由：Labs 94 国 / Google Ads endpoints 217 国，每国只有一个 provider；clickstream 默认关且进 cache key | `research.CacheKey()` 已有；无国家路由表 | `增强` — provider 路由表 + clickstream 标志进 key | P2 | 同词不同国家 key 不同 |
| OS-C10 | MCP instructions 写"超过 2000 credits 的批量先问用户" | §基线-1 工具描述未写阈值；`catalog.go` 有 `budget_approval` 权限 | `增强` — 在 `internal/mcp/protocol.go` initialize 的 instructions 写阈值 | P1 | 超限调用触发审批 |

### 1.14 共享项目记忆（spec 0010，8 项）

| 编号 | 竞品机制 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-M01 | Agent / UI / SAM 共用同一张表族，消除各处私有上下文 | `memory`/`aichat`/`knowledge` 三套并存，无统一站点上下文表 | `新增` — 统一到 §1.12 OS-T29~T32 | P0 | 三入口写入同一表 |
| OS-M02 | 每 section 带 `updated_by: user|sam|mcp` | 无来源标记 | `新增` — `updated_by: user|agent|mcp` | P0 | UI 显示"Updated by …" |
| OS-M03 | typed 四键 + `custom:<slug>`，上限 custom 20 | 无 | `新增` — OS-07 | P0 | 超限拒绝 |
| OS-M04 | 正文 4000 字符上限 | 无 | `新增` — OS-07 | P0 | 边界测试 |
| OS-M05 | 竞品/关键页各 ≤100 行，日志保留 90 天 | 无 | `新增` — OS-T30/T31/T32 | P1 | 清理任务测试 |
| OS-M06 | 30 天研究日志时效：近期做过就复用，明确告知用户，不重新购买 | 无 | `新增` — `internal/research/tasks.go` 调研究日志 | P0 | 30 天内重复调用返回缓存 + 告知 |
| OS-M07 | Skill preamble：先调 `get_project_context`，缺必需 section 最小化内联补全，写回后再继续 | §基线-4 15 Skill 无统一 preamble | `增强` — `internal/skills/native/*.go` 加统一 preamble helper | P0 | 每个研究类 Skill 首步读 context |
| OS-M08 | 不同 Skill 必需 section 不同（keyword-research 要 business_overview+current_goal；competitive-landscape 要 competitors；keyword-clustering 要 key pages） | 无 | `增强` — 每 Skill manifest 声明 `required_sections` | P1 | 缺 section 时提示而非静默 |

### 1.15 Skill 机制（12 项）

| 编号 | 竞品机制 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-S01 | 插件 + 文件复制双通道分发（Claude/Codex/Cursor 各 plugin.json + `.mcp.json`） | §基线-4 本地 Skill 包加载 | `不做` — go_seo 不向外部 agent 分发插件 | - | 记录 |
| OS-S02 | `pnpm sync-plugin-skills` 同步检查，CI 确认无 diff 防内部 skill 误发布 | go_seo 有原生重写门禁 `TestNoLegacyExecutionFallback` | `保留` — 等价纪律 | - | 现有门禁 |
| OS-S03 | Skill 正文固定小节：Goal → Required inputs → Project context → MCP tools → Workflow → Output format → Guardrails | §基线-4 SKILL.md 有 YAML frontmatter | `增强` — 模板化小节，落 `internal/skills/native` 文档 | P1 | 15 包结构一致 |
| OS-S04 | 统一 preamble（见 OS-M07） | 无 | `增强` | P0 | 同 OS-M07 |
| OS-S05 | 省钱指令写死进 prompt（GSC striking-distance `minPosition:5,maxPosition:20,minImpressions:50`；seed 1–5；默认 150；metrics ≤700） | §基线-11 研究动作有参数但无产品策略预设 | `增强` — 把阈值写进 `internal/reports/striking` 默认参数与 Skill workflow | P0 | 默认值与竞品一致；测试断言 |
| OS-S06 | Guardrail：缺失指标写 `unknown`，不编造 | §基线-11 `Cost.Unknown` 有；报告层无统一 unknown 规则 | `增强` — `internal/reports/validate.go` 硬规则 | P0 | fixture 断言无编造数值 |
| OS-S07 | Guardrail：未经确认不调 `save_keywords` | §基线-7 审批机制 | `保留/增强` — 写操作纳入 `budget_approval`/`site_write` | P0 | 无审批调用被拒 |
| OS-S08 | Guardrail：报告写作交给 `seo-report`，不可用则停在写 HTML 前 | go_seo 报告由固定 handler 生成 | `保留` — 更强（无 LLM 自由写作） | - | 记录 |
| OS-S09 | `seo-report` 36 KB 统一骨架（Verdict → What to do → The moves → 数据 → How this report was made），报告不发问句 | §基线-3 15 sections 固定顺序 | `保留/增强` — 主报告加"How this report was made"段（列工具与未确立项） | P1 | section 契约测试 |
| OS-S10 | 服务端只存 `reports.skill` slug + UI 手维护 12 项 `SKILLS` 数组；手维护三处清单是主要维护成本 | §基线-4 有 `skill_packages`/`skill_versions`/`skill_bindings`/`run_skill_snapshots` | `保留` — go_seo 版本快照更强，不退回 slug | - | `TestSkillHashChanged` |
| OS-S11 | `get_project_context` 发现必需 section 空时提示用户跑 `seo-project-setup` | 无 | `增强` — OS-M07 的一部分 | P1 | 缺项提示文案测试 |
| OS-S12 | 28 个 `SKILL.md`（12 公开 + 内部维护用） | 19 包 / 15 原生 | `保留` — 数量已是 go_seo 强项 | - | `TestNativeSkillWorkflows` |

### 1.16 认证与多租户（9 项，精简吸收）

| 编号 | 竞品机制 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-A01 | 五种 AUTH_MODE（hosted/password/cloudflare_access/local_noauth/everyapp） | 桌面单机 OAuth 登录 | `不做` — 无 SaaS 形态 | - | 记录 |
| OS-A02 | 所有受邀者都是 admin；角色不进 token，每请求重查 membership | §基线-0 RLS + scope 每次校验 | `保留` — 内核相同 | - | 越界测试 |
| OS-A03 | MCP 凭证绑定创建时活跃组织，成员资格消失即死亡，不回落其他组织 | site scope + 凭证绑定 site | `增强` — OS-T04 | P1 | 跨站凭证失效 |
| OS-A04 | hosted OAuth + 精确 Origin 白名单 + DNS rebinding 防护 | 本地 stdio，无 HTTP 暴露 | `不做` | - | 记录 |
| OS-A05 | Guest 账号 + Turnstile + claim cookie | 无 | `不做` — SaaS 获客 | - | 记录 |
| OS-A06 | GSC OAuth 独立 flow（因 agency 场景） | `internal/oauth` 独立 | `保留` | - | `TestOAuth` |
| OS-A07 | 每请求 DataForSEO 并发槽 `withDataforseoSlots()` | `research.Service` 无全局并发槽 | `增强` — `internal/research` 加 semaphore | P2 | 并发上限测试 |
| OS-A08 | 迁移纪律：基础设施 id 不可随意改（注释警告变孤儿） | `migrations/` 版本化 | `保留` | - | 备份恢复演练 |
| OS-A09 | 审计 worker 独立进程隔离大 payload（OOM 防护） | go_seo 单进程 + 外部进程参数数组 | `增强` — 长抓取可放独立进程 | P2 | 内存压力测试 |

### 1.17 部署 / 可观测 / 测试（12 项，精简吸收）

| 编号 | 竞品机制 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| OS-D01 | Cloudflare Workers + D1 + R2 + DO + Workflows 运行时 | MyGo 桌面 + PG | `不做` — 运行时完全不同 | - | 记录 |
| OS-D02 | Docker celld + RustFS + Nginx 自托管栈 | 无 | `不做` | - | 记录 |
| OS-D03 | cron `*/5 * * * *` + `17 3 * * *` | `internal/automation` 调度 + DST 测试 | `保留` — 自有调度 | - | `TestDSTSchedule` |
| OS-D04 | 四个 Workflow（audit/rank/ai-visibility/local-rank） | 任务队列 + 租约 | `增强` — AI visibility workflow 对应 OS-31 | P1 | 调度去重 |
| OS-D05 | 免费档 50 subrequest（审计约 40 页封顶）；Docker 上限 10,000 页 | `crawl` MaxPages=20 默认，可配置 | `保留` — 无平台限制更好 | - | 配置边界测试 |
| OS-D06 | CSP 双 Header + nosniff + Referrer-Policy + HSTS | 桌面 WebView | `增强` — 若加载远端 HTML，加安全头策略 | P2 | 检查头输出 |
| OS-D07 | Cloudflare Observability traces + PostHog + heartbeat（不采集 URL/关键词/prompt；可关） | go_seo telemetry 命令，明确不继承上游目的地址 | `增强` — 本地计数 + 明确关闭开关 | P2 | 无外部请求（网络拦截测试） |
| OS-D08 | `/api/health` 只在认证配置且 DB 可答时成功 | `doctor`/`status` 命令 | `保留` | - | 现有测试 |
| OS-D09 | 313 个 `.test.ts` + 5 Playwright spec + 3 config | 111 测试函数 + 189 目标目录测试入口 | `保留/增强` — 补 MCP schema 契约测试 | P0 | 每个工具有契约测试 |
| OS-D10 | 多租户 MCP 隔离矩阵 `tests/mcp-isolation/*` | §基线-14 越界测试 | `保留` | - | `TestWorkspaceCannotReadSiteData` |
| OS-D11 | 契约测试：`tools/list` output schema、输入拒绝、JSON-schema memo、meta-only response | `TestMCPToolList` 仅清单 | `新增` — 输出 schema 契约测试 | P0 | 15 工具逐个断言 |
| OS-D12 | 真实靶站 `tests/badseo/` fixture（head-tags/indexability/performance/redirects/structure） | `tests/contract` 有合成夹具；无专用坏站 | `增强` — 建 Go fixture 站做技术审计回归 | P1 | §3 检查项在坏站上全部命中 |

### 1.18 明确不吸收（open-seo，逐项列原因）

| 编号 | 噱头/不适配项 | 不吸收原因 |
|---|---|---|
| OS-N01 | 87 工具的 API 面 | 工具爆炸稀释每个描述的 token 预算（竞品自己都在做 schema memo/meta 裁剪）；go_seo 15 工具 + 59 CLI 已覆盖基线，只借结构不借数量 |
| OS-N02 | $10/月 + 28% 加价 + Autumn 代客计费 | go_seo 本地/自带凭据，引入计费状态机与滥用防控无收益；只保留成本可见性（§1.13） |
| OS-N03 | Guest 账号 + Turnstile + claim cookie + 每 IP 2 个 | 纯 SaaS 获客魔术 |
| OS-N04 | 多组织 owner/admin/member + 邀请 + 7 天过期 + 20 pending 上限 | 一人一机多站点，只需站点隔离 |
| OS-N05 | Vite 8 + React 19 + Tailwind 4 前端栈 | MyGo WebView 技术栈不同 |
| OS-N06 | SQLite/PG 双方言镜像 + parity 测试 + 双迁移 | go_seo PG 唯一主库，不需要双份成本 |
| OS-N07 | GSC 实时查询不缓存 | 桌面应缓存原始行并标抓取时间，支持离线分析（§基线-13 纪律） |
| OS-N08 | Skill 完全当文件复制、服务端只存 slug | go_seo 有版本快照与绑定，更强，不退回 |
| OS-N09 | 报告当 HTML blob（sizeBytes/shareToken） | go_seo 结构化 section + 证据引用，不退化为不可解析 HTML |
| OS-N10 | 聊天记录放 DO SQLite、主库只存索引 | Workers 妥协；go_seo 统一存 PG 便于审计恢复 |
| OS-N11 | 三处版本故意不同步（0.1.32/0.1.27/0.0.12） | 运维混乱，非能力 |
| OS-N12 | "All-in-one SEO tool for you and your AI agent" 营销语 | 非可验证功能 |

---

## 2. umutxyp/Seo-Promt-Master：60+ 确定性检查 + 评分 rubric + 知识库

### 2.0 总体判断

三者中工程完成度最高、最适合 1:1 移植的是它：零依赖单文件 CLI（`tools/seo-audit.mjs`，80 KB）+ 5 阶段工作流 + 19 篇带引用知识库 + 47 prompt + 24 vertical overlay + 5 类 agent 安装器。核心哲学与 go_seo 的 evidence/provenance 高度一致：**读代码知道意图，跑 HTTP 知道服务器实际返回，差异处才是 bug**；`docs/` 是唯一事实来源，未覆盖必须回答"知识库未覆盖"而不是凭训练记忆答。

CLI 参数（逐项原子）：`--url <origin>` 必填（支持 localhost）、`--max <n>` 默认 40（sitemap **采样非前 N 条**）、`--concurrency <n>` 默认 4、`--timeout <ms>` 默认 20000、`--json <file>`/`--md <file>`、`--404-paths "<a b>"`、`--fail-on <level>` 默认 P1、`--user-agent <ua>`、`--insecure`（报告注明）、`--quiet`/`--version`。

**统一建议**：在 `internal/crawl` + `internal/reports` 新增 `technical-live` 报告族，全部用 Go DOM（`golang.org/x/net/html` 或现有 `crawl/parse.go`）实现，**不照搬正则解析**。落点：`internal/crawl/robots.go` 扩 RFC 9309、`internal/crawl/crawlers.go` 新建 UA 表、`internal/reports/technical.go` 扩检查、`internal/reports/scoring.go` 新建、`internal/reports/validate.go` 加 15% 复验。

### 2.1 站点级检查（25 项，逐项含严重度）

| 编号 | 竞品检查（严重度） | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| SPM-01 | robots.txt 把 HTML 页面误当 robots（P2） | §基线-2 `fetchRobots` 只按路径取，无内容类型校验 | `增强` — `crawl/robots.go` 加 HTML 内容检测 | P1 | fixture：返回 HTML 的 robots 被忽略并告警 |
| SPM-02 | robots >500 KiB 被 Google 截断（P2） | 上限 512 KiB 有，无告警语义 | `增强` — 500 KiB 阈值告警 | P1 | 501 KiB fixture 命中 |
| SPM-03 | robots 缺 `Sitemap:` 行（P3） | 无 | `新增` — `crawl/robots.go` 解析 Sitemap 行 | P2 | 有/无行分别断言 |
| SPM-04 | robots 相对 sitemap URL 被忽略（P2） | 无 | `新增` — 检测相对 URL 并告警 | P2 | fixture 命中 |
| SPM-05 | RFC 9309 分组解析后 Googlebot 首页被禁（P1） | §基线-2 `robotsEvaluate` 最长匹配 + Allow 优先，但**无 RFC 9309 分组语义、无最-specific 组选择** | `新增` — `crawl/robots.go` 实现分组 + `rulesFor` | P0 | RFC 9309 测试向量（多组、最特定组） |
| SPM-06 | Bingbot 首页被禁（P1） | 同 SPM-05 | `新增` | P0 | 同上 |
| SPM-07 | 其他爬虫被禁（P3） | 无 UA 分类表 | `新增` — `crawl/crawlers.go` | P1 | 30 UA 矩阵 |
| SPM-08 | Bing `Crawl-delay` 导致每日上限估算（P3） | §基线-2 `setDelay` 有 Crawl-delay，无每日上限估算 | `增强` — 输出估算值 | P2 | 计算断言 |
| SPM-09 | 未明确表态 AI 爬虫策略（P3，GEO 分类） | 无 AI UA 表 | `新增` — SPM-07 的 UA 表 | P1 | 六类 AI 爬虫状态矩阵 |
| SPM-10 | robots 429 按 Google"服务器错误"处理（整站暂停抓取） | §基线-2 `fetchRobots` 429→deferred | `增强` — 明确"整站暂停"语义 | P1 | 429 时不抓任何页 |
| SPM-11 | robots 4xx 按"无 robots"处理 | `fetchRobots` 404 放行 | `保留` — 等价 | - | 现有测试 |
| SPM-12 | sitemap 被 robots 引用但不可达（P2） | `internal/sitemap.Discover` 无健康检查 | `新增` — `internal/sitemap/health.go` | P1 | 不可达告警 |
| SPM-13 | 单 sitemap >50,000 URL（P2） | 无上限检查 | `新增` — `internal/sitemap/health.go` | P1 | 50,001 命中 |
| SPM-14 | `priority`/`changefreq` 被 Google 忽略（P3） | 无 | `新增` — 信息性 finding | P2 | 报告注明"忽略" |
| SPM-15 | `lastmod` 非 W3C datetime（P3） | 无 | `新增` — W3C datetime 校验 | P1 | 非法格式命中 |
| SPM-16 | 所有条目同一天 `lastmod`（部署时间冒充修改时间被降权，P3） | §基线-13 无 lastmod 可信度检查 | `新增` — 分布统计 + 抽样页面真实修改时间对比 | P1 | 全同日 fixture 命中 |
| SPM-17 | sitemap index 与 `.xml.gz` 支持 | `sitemap.Discover` 递归支持 index；无 gz | `增强` — 加 gzip 解压 | P1 | .xml.gz fixture 可读 |
| SPM-18 | sitemap URL 重定向（P2） | 无 | `新增` — 记录重定向链 | P2 | 重定向命中 |
| SPM-19 | `http://` 返回 200 而非 301（P2） | §基线-2 有逐跳重定向；无主机归一检查 | `新增` — `crawl` 归一化检查 | P1 | http 200 命中 |
| SPM-20 | 301 而非 308（P3） | 无 | `新增` — 信息性 finding | P2 | 301 命中 |
| SPM-21 | www/非 www 双 200（P2） | 无 | `新增` — 双主机探测 | P1 | 双 200 命中 |
| SPM-22 | 软 404：模板根路径不存在却 200 且无 noindex（P1） | 无 | `新增` — `internal/crawl/soft404.go` + CLI `soft-404 --paths` | P0 | 坏 fixture 命中；真 404 不命中 |
| SPM-23 | 跨页：重复 title（P2） | `report.audit-urls` 逐页；无跨页比对 | `增强` — `reports/technical.go` 跨页聚合 | P1 | 两页同 title 命中 |
| SPM-24 | 跨页：重复 description（P3） | 同上 | `增强` | P2 | 同上 |
| SPM-25 | canonical 目标指向重定向/非 200/noindex（P2） | `techCheckLinkTarget` 部分覆盖；无目标验证 | `增强` — `report.crawler-rules` 加目标验证 | P1 | 目标 302 命中 |

### 2.2 跨页 / 页面级检查（37 项，逐项含严重度）

| 编号 | 竞品检查（严重度） | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| SPM-26 | hreflang 集合不含自身（P2） | 无 | `新增` — `reports/technical.go` hreflang 检查 | P1 | 缺自身命中 |
| SPM-27 | hreflang 缺 `x-default`（P3） | 无 | `新增` | P2 | 缺失命中 |
| SPM-28 | 单向 hreflang 整组丢弃（P1） | 无 | `新增` — 双向互指检查 | P1 | 单向组命中 |
| SPM-29 | 识别 Cloudflare/Akamai/Imperva 挑战页并单独说明（避免误判坏站） | 无 | `新增` — `crawl/fetch.go` 挑战页特征识别 | P1 | 挑战页 fixture 不被判为坏站 |
| SPM-30 | 页面响应非 200（P1） | `report.audit-page` 有 statusCode | `保留` | - | 现有测试 |
| SPM-31 | sitemap 中 URL 却重定向（P2） | 无联动 | `新增` — sitemap 与抓取结果比对 | P1 | 命中测试 |
| SPM-32 | meta robots 解析 | `crawl/parse.go` 有 robotsMeta | `保留` | - | 现有测试 |
| SPM-33 | `X-Robots-Tag` 响应头解析 | `crawl/fetch.go` 有 xRobotsTag | `保留` | - | 现有测试 |
| SPM-34 | 分爬虫 scoped directive（如 `googlebot: noindex`） | 无 | `新增` — `crawl/parse.go` 扩展 | P1 | scoped 指令命中 |
| SPM-35 | Google noindex（P1） | 有 robotsMeta 但无严重度分级 | `增强` — 纳入 finding 契约 | P0 | critical 严重度断言 |
| SPM-36 | 仅 Bing noindex（P2） | 无 | `新增` — SPM-34 的一部分 | P1 | 分级命中 |
| SPM-37 | robots 禁止但 sitemap 又列出（P1，信号冲突） | 无 | `新增` — 跨源冲突检查 | P0 | 冲突命中 |
| SPM-38 | canonical 缺失（P2） | `crawl/parse.go` 有 canonical | `保留/增强` | P1 | 严重度分级 |
| SPM-39 | 同页多个冲突 canonical（P2） | 无 | `新增` — 多值检测 | P1 | 双 canonical 命中 |
| SPM-40 | canonical 相对 URL（P2） | 无 | `新增` — 绝对化校验 | P2 | 相对 URL 命中 |
| SPM-41 | canonical 指向他处（P3） | `techInternalLinks` 部分 | `增强` | P2 | 跨域指向命中 |
| SPM-42 | 无 title（P2） | `audit-page` 有 title | `保留` | - | 现有测试 |
| SPM-43 | title >约 60 字符被截断（P3） | 无 | `新增` — 长度阈值 | P2 | 61 字符命中 |
| SPM-44 | 无 description（P3） | `audit-page` 有 metaDescription | `保留` | - | 现有测试 |
| SPM-45 | description 过长（P3） | 无 | `新增` — 长度阈值 | P2 | 阈值测试 |
| SPM-46 | OG 不完整（P3） | `audit-page` 有 og* 字段 | `增强` — 完整性判定 | P2 | 缺 og:image 命中 |
| SPM-47 | 无 `html lang`（P3，Bing 使用） | `sitebuilder.Check` 有 lang；报告无 | `新增` — `technical-live` 检查 | P2 | 缺失命中 |
| SPM-48 | 无 viewport（P3） | 无 | `新增` | P2 | 缺失命中 |
| SPM-49 | 流式 metadata：`<title>` 出现在 `</head>` 后（P2，AI 爬虫读到 head 结束即停） | 无 | `新增` — `crawl/parse.go` 位置检测 | P1 | 流式 HTML fixture 命中 |
| SPM-50 | 原始 HTML 不含页面主题词（P2，内容靠 JS） | §基线-2 `render.go` 有 RenderDiff | `增强` — 原始/渲染 DOM 词数比对 | P1 | RenderDiff 测试扩展 |
| SPM-51 | SSR 正文不足（P3） | 无 | `新增` — 字数阈值 | P2 | 阈值测试 |
| SPM-52 | robots 屏蔽页面所需 JS/CSS（P1） | 无 | `新增` — 资源 URL 与 robots 规则交叉 | P1 | 被屏蔽资源命中 |
| SPM-53 | `nosnippet`/`max-snippet:0` 影响 AI Overviews/Mode（P3） | 无 | `新增` — GEO 指令检查 | P2 | 命中测试 |
| SPM-54 | `noarchive`/`nocache` 影响 Bing Copilot（P3） | 无 | `新增` | P2 | 命中 |
| SPM-55 | 无 h1（P3） | `audit-page` 有 headings | `保留/增强` | P2 | 严重度分级 |
| SPM-56 | 多 h1（P3） | 同上 | `增强` | P2 | 同上 |
| SPM-57 | 标题层级跳跃（P3） | 无 | `新增` — outline 检查 | P2 | h1→h3 命中 |
| SPM-58 | 无 crawlable `<a href>`（P2，onClick 不算） | `crawl/queue.go` 从 `href` 提链 | `保留` — 实现已正确 | - | 现有测试 |
| SPM-59 | 图片缺 alt（P3） | `audit-page` 有 imagesMissingAlt | `保留` | - | 现有测试 |
| SPM-60 | 图片缺 width/height 且无 CSS 预留盒（P3） | 无 | `新增` — DOM 属性 + CSS 检查 | P2 | 命中 |
| SPM-61 | 首页首图 `loading="lazy"` 可能拖累 LCP（P3） | 无 | `新增` — 启发式 finding | P2 | 命中 |
| SPM-62 | JSON-LD 解析失败（P2） | `docparse` 可解析，报告无 LD 校验 | `新增` — `reports/technical.go` JSON-LD 校验 | P1 | 非法 JSON-LD 命中 |
| SPM-63 | 完全没有结构化数据（P3） | `audit-page.hasStructuredData` | `保留/增强` | P2 | 严重度分级 |
| SPM-64 | JSON-LD 节点无 `@type`（P3） | 无 | `新增` — SPM-62 一部分 | P2 | 命中 |
| SPM-65 | `aggregateRating` 无 ratingCount/ratingValue（P2） | 无 | `新增` — Schema 策略检查 | P1 | 命中 |
| SPM-66 | `Product` 无 offers/review/aggregateRating（P2） | 无 | `新增` | P1 | 命中 |
| SPM-67 | 空 `BreadcrumbList`（P2） | 无 | `新增` | P2 | 命中 |
| SPM-68 | hreflang 语言码不符合 BCP 47（P2） | `crawl.CheckHreflang` 只收集不校验 | `新增` — `crawl.TechnicalAudit` 输出 SPM-68（本工作包补登） | P2 | `en-UK`/`zh_CN` 命中，`zh-Hant-TW`/`es-419` 不命中 |

> 检查项合计核对：SPM-01..SPM-25 为站点级 25 项，SPM-26..SPM-68 为页面级 43 项，合计 **68 项具名检查**（竞品文档第 2.3 节文字描述 60+ 项，本清单拆得更细：把复合句拆成独立触发条件）。全部有严重度标注。

> SPM-68 为落地 `docs/06-ui-perf-and-seo-hardening-spec.md` 的 WP-06 时补登（原清单 67 项）：`crawl.IsValidHreflang` 按 BCP 47 浅层校验主标签与地区子标签，非法语言码经 `HreflangCheck.InvalidLangs` 汇入 finding，严重度 medium、参与计分；HTTP `Link` 头与 HTML head 的声明同权参与检查。

### 2.3 评分 rubric（逐项）

SEO Score 八类权重合计 100：索引与抓取基础 25、渲染与移动一致性 20、结构化数据 15、metadata 10、i18n 10（非多语站点转入 metadata → 20）、标题语义与链接 10、图片 5、Core Web Vitals 5（无 CrUX 标 `(heuristic, not measured)`）。扣点：P1=12、P2=5、P3=1；站点级从总分扣，页面级按抓取页数归一；任一 P1 封顶 60/100。

| 编号 | 竞品规则 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| SPM-R01 | 八类权重 25/20/15/10/10/10/5/5 | §基线-8 无统一权重表；`dashboard.computeHealth` 用隐含分档 | `新增` — `internal/reports/scoring.go` 常量表 | P1 | 权重和 = 100 单测 |
| SPM-R02 | 非多语站点 i10 转入 metadata（→20） | 无 | `增强` — 同上，按站语言配置归一 | P1 | 单语站 metadata 权重测试 |
| SPM-R03 | 扣点 P1=12/P2=5/P3=1 | `RuleFinding.Severity` 有但无分值 | `增强` — 权重表含 severities | P1 | 计算单测 |
| SPM-R04 | 站点级直接扣，页面级按页数归一 | 无 | `新增` — `scoring.go` | P1 | 10 页/1 页归一结果一致 |
| SPM-R05 | 任一 P1 页面封顶 60 | 无 | `新增` — `scoring.go` | P1 | 有 P1 时分数 ≤60 |
| SPM-R06 | 覆盖不全只能报 `(provisional — N/M pages)` | §基线-2 crawl partial 状态 | `增强` — 报告 metadata 带 coverage | P0 | partial 报告无全站结论 |
| SPM-R07 | finalize 前随机抽查 15%（至少 3 页）重读真实输出 | 无 | `新增` — `internal/reports/validate.go --recheck 0.15` | P1 | 复验记录可追溯 |
| SPM-R08 | 必须输出分类明细 + 站外因素免责 | 无 | `新增` — 报告固定段 | P1 | 模板断言 |
| SPM-R09 | GEO Score 六行：AI 爬虫显式配置 20 / 可抽取渲染 20 / 可抽取内容结构 15 / 实体权威 20 / 经典 SEO 前置 15（=`round(SEO×0.15)`）/ 无反效果 GEO 10 | 无 | `新增` — `internal/reports/geo_readiness.go`，明确 heuristic | P1 | 六行可解释输出；与 SEO 分联动测试 |
| SPM-R10 | GEO blocker（未显式配置爬虫策略或正文非 SSR）封顶 60 | 无 | `新增` — 同上 | P1 | blocker 命中封顶 |
| SPM-R11 | `major` 版本意味着旧分数不可比（semver 纪律） | 无评分 | `不做` — 若上评分再引入 | - | 记录 |
| SPM-R12 | 100 分不等于会排名（诚实声明） | go_seo 报告无排名承诺 | `保留` — 纪律一致 | - | 报告文案复核 |

### 2.4 RFC 9309 / UA 表 / 爬虫矩阵（逐项）

| 编号 | 竞品规则 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| SPM-U01 | 一个爬虫只遵守最-specific 的一组 | §基线-2 最长匹配 + Allow 优先，无分组 | `新增` — `crawl/robots.go` 分组语义 | P0 | RFC 向量测试 |
| SPM-U02 | `rulesFor(groups, tokens, fallbacks)` 支持 Applebot 继承 Googlebot | 无 | `新增` — fallback 链 | P1 | Applebot 测试 |
| SPM-U03 | `robotsPatternMatches` 支持 `*` / `$` | §基线-2 `robotsMatch` 已支持 | `保留` | - | 现有测试 |
| SPM-U04 | 8 个搜索引擎：Googlebot、Bingbot、YandexBot、Applebot、DuckDuckBot、Baiduspider、Yeti/Naver、SeznamBot | 无 UA 表 | `新增` — `crawl/crawlers.go` | P1 | 8 项断言 |
| SPM-U05 | 22 个 AI 爬虫按 training / ai-search / ai-user 三类标注（OpenAI、Anthropic、Perplexity、Google-Extended、Applebot-Extended、Meta 三家、Amazon 三家、CCBot、Bytespider、DuckAssistBot、Mistral 三家） | 无 | `新增` — 同上 | P1 | 22 项断言 + 三类枚举 |
| SPM-U06 | 输出"每个爬虫 allowed/blocked/未知"矩阵到 UI | 无 | `新增` — `internal/ui/robots_matrix.go` + 报告 | P1 | UI 三态渲染 |
| SPM-U07 | `Google-Agent` 等新 UA 纳入 | 无 | `增强` — SPM-U05 一并 | P2 | 表更新测试 |

### 2.5 工作流 / 知识库 / 分发（逐项）

| 编号 | 竞品机制 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| SPM-W01 | Phase 0 Bootstrap：识别框架/i18n/渲染，先跑一次 CLI 得 baseline | `seo-site-onboarding` Skill + `setup-check` | `增强` — 加 baseline 快照 | P1 | 基线可复现 |
| SPM-W02 | Phase 1 Discover：路由清单分类 public-index/public-noindex/private | `internal/sitemap` + `crawl` | `增强` — 分类字段 | P2 | 三类分类测试 |
| SPM-W03 | Phase 2 Audit：每页 9 点检查写入 `SEO-AUDIT-PROGRESS.md` | §基线-6 任务沉淀为 memory；无进度表 | `增强` — `internal/automation` 检查点表（不用 Markdown） | P1 | 跨重启恢复 |
| SPM-W04 | Phase 3 Prioritize：基础设施优先 P1→P2→P3 | `report.top-fixes` 排序 | `保留/增强` | P1 | 排序断言 |
| SPM-W05 | Phase 4 Fix & verify：每改一次跑 typecheck/lint/build 再重抓验证 | `internal/sitebuilder.Check` + `lint` | `增强` — 修复后自动重抓 | P1 | 修复闭环测试 |
| SPM-W06 | Phase 5 Live signals（可选 CrUX / MCP 实抓） | §基线-13 CrUX 已有 | `保留` | - | `TestLabFieldFallback` |
| SPM-W07 | 进度写 Markdown，跨 context reset 恢复 | go_seo 用 PG 持久化更强 | `保留` — 不解耦为文件 | - | 事件游标恢复测试 |
| SPM-W08 | 24 个 vertical overlay 以"附加强调、不替换核心审计"工作 | 无 | `新增` — `internal/reports/verticals`（先做 3 个高价值：电商 Product schema、SaaS、本地） | P2 | 叠加不覆盖核心检查 |
| SPM-W09 | `docs/01`–`18` 每条规则带官方引用链接 | §基线-5 知识库有 Citation 结构 | `增强` — 规则条目加 `source_url`/`checked_at` | P1 | 必填元数据校验 |
| SPM-W10 | 唯一事实来源；未覆盖回答"知识库未覆盖" | 无硬门禁 | `新增` — `internal/knowledge/recall.go` 命中阈值 + 拒答 | P0 | 未命中时 agent 输出固定文案 |
| SPM-W11 | 记录过时信息（INP 取代 FID、FAQ/HowTo 富结果取消、rel=next/prev 被忽略、Google 不支持 IndexNow、Bing 遵守 Crawl-delay、llms.txt 非杠杆） | 无规则时效表 | `增强` — 知识条目 `superseded_by` 字段 | P1 | 过时规则不参与评分 |
| SPM-W12 | `seo-smoke.sh` 10 秒部署熔断（curl + awk，非零退出） | `lint`/`doctor` 命令 | `增强` — CLI `--fail-on` 与稳定退出码 | P1 | CI gate 测试 |
| SPM-W13 | `--fail-on P1|P2|never` gate CI | 无 | `新增` — `internal/reports/runner.go` 退出码 | P1 | 退出码 0/1 断言 |
| SPM-W14 | fixture 站（健康 + 故意做坏）+ `node --test` + CI | `tests/contract` 合成夹具；无专用坏站 | `增强` — SPM-D12 的 Go fixture | P1 | 坏站回归 |
| SPM-W15 | 5 类 agent 安装器（Claude/Codex/Windsurf/Cursor/Gemini/Copilot） | 无外部 agent 分发 | `不做` — go_seo 桌面自用 | - | 记录 |
| SPM-W16 | `build-prompts-csv.mjs` regenerates 47 prompt CSV | 无 prompt 库 | `不做` — prompt 数量非指标（见 §2.6） | - | 记录 |

### 2.6 明确不吸收（seo-prompt-master，逐项列原因）

| 编号 | 噱头/不适配项 | 不吸收原因 |
|---|---|---|
| SPM-N01 | "47 prompts" 数量叙事 | 复制粘贴后质量取决于使用者；prompt 数不是能力指标 |
| SPM-N02 | P1=12/P2=5/P3=1、P1 封顶 60、SEO×0.15 的绝对值 | 无官方或统计依据，不同站点类型失真；如采纳必须做成**可解释配置 + 标注启发式**，不作为硬分数对外宣传 |
| SPM-N03 | 正则解析 HTML | 80 KB 单文件用正则，作者承认局限；go_seo 用 `x/net/html` DOM 路线 |
| SPM-N04 | GEO "可抽取内容结构"启发式 | 靠首段直答/表格代理指标推断引用概率，非真实测量；只做内容建议 |
| SPM-N05 | "soft 404 实测抓到 P1"营销案例 | 无可核验站点名与数据；工具行为有 fixture 支撑，案例本身不采信 |
| SPM-N06 | 24 个 vertical overlay 纯提示词文本 | 多为 2–4 KB 文本，深度有限；若做须绑定真实规则（如 Product schema） |
| SPM-N07 | `llms.txt` 核心检查 | 同仓库与另两个竞品都指出 Google 已忽略；以"信息性、非排名因子"处理 |
| SPM-N08 | Node 单文件运行时 / npx 分发 | go_seo 全量原生 Go 重写，不引入 Node 运行期 |

---

## 3. mykpono/ultimate-seo-geo：22 权重 + finding 契约 + Wilson + drift + 17 场景 + 77 脚本

### 3.0 总体判断

功能面最宽、脚本最多、报告工程最重：26 章节流程、约 40 篇参考、77 个 `.py`、Health Score、HTML/XLSX/PDF 模板、GitHub Action、17 eval 场景 / 74 断言。核心是**强反幻觉 guardrail**：证据门禁、高风险确认、finding 七字段契约、报告 lint、eval 回归。三种模式（Audit/Plan/Execute）+ 两种上下文（Internal/Competitive）是三者中唯一显式区分"我的站/竞品站"的设计。

go_seo 主要缺口（§基线-8）：22 权重表、finding 七字段、Wilson、drift、模式隔离全部缺失。优先移植顺序：① finding 契约与证据门禁 → ② 权重表与计分/展示分离 → ③ citation sampling 与 CTR 曲线 → ④ drift 快照 → ⑤ 报告 lint/eval 回归。

### 3.1 22 项 CHECK_WEIGHTS（逐项，代码为唯一真源，测试守文档一致）

合计 100：`security 8、social 5、robots 4、ai_search_access 8、broken_links 10、internal_links 8、redirects 3、pagespeed 13、onpage 10、readability 8、entity 5、link_profile 7、hreflang 5、duplicate_content 5、content_quality 6、programmatic_seo 4、schema_validation 5、image_seo 3、canonical 7、sitemap 3、local_signals 3、indexnow_probe 2`。

| 编号 | 权重项（数值） | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| USG-W01 | security 8（HSTS/CSP/X-Frame-Options 加权） | 无 | `新增` — `internal/reports/technical.go` + 权重表 | P1 | 权重和断言 |
| USG-W02 | social 5（social meta） | `audit-page` og* 有 | `增强` | P2 | 字段复用 |
| USG-W03 | robots 4（子公式 `80 + 20×有 sitemap − 每挡一个搜索引擎 20`） | §基线-2 robots 有 | `增强` — `scoring.go` 子公式 | P1 | 子公式单测 |
| USG-W04 | ai_search_access 8（AI 爬虫放行） | 无 | `新增` — 与 SPM-U05 共用 UA 表 | P1 | 六类 AI 爬虫计分 |
| USG-W05 | broken_links 10（子公式 `max(0,100−(broken+soft404)/total×300)`） | `broken_links` 报告无；`crawl` 可发现 | `新增` — 子公式 | P1 | 公式测试 |
| USG-W06 | internal_links 8 | §基线-13 `report.internal-links` 已实现 | `保留/增强` — 接入权重表 | P1 | 现有测试 + 计分 |
| USG-W07 | redirects 3（整链/环/HTTP 混合） | `report.redirect-trace` | `保留/增强` | P2 | 链路测试 |
| USG-W08 | pagespeed 13（PSI + CrUX） | §基线-13 `performance` lab/field | `保留` — 更强（本地 Lighthouse） | - | `TestLabFieldFallback` |
| USG-W09 | onpage 10（title/meta/H1/URL/canonical） | `report.audit-page` | `保留/增强` | P1 | 计分接入 |
| USG-W10 | readability 8（Flesch-Kincaid） | 无 | `新增` — `internal/reports/content.go` 中文需换算法 | P2 | 中文可读性启发式标注 |
| USG-W11 | entity 5（Wikidata/Wikipedia/sameAs） | 无 | `新增` — `internal/reports/ai_search.go` 观察项 | P2 | 实体检查 |
| USG-W12 | link_profile 7（子公式 `70 ± 每页内链档位 − min(30,孤儿×5) − min(20,死胡同×3)`） | 无外链/孤儿页分析 | `新增` — 子公式 | P2 | 公式测试 |
| USG-W13 | hreflang 5（子公式 `100 − critical×30 − high×15 − medium×5`，无该特征时权重跳过并按剩余归一） | 无 | `新增` — SPM-26~28 + 归一逻辑 | P1 | 单语站跳过测试 |
| USG-W14 | duplicate_content 5 | `report.cannibalisation` 是查询维度，非内容重复 | `新增` — 内容相似度检查 | P2 | fixture |
| USG-W15 | content_quality 6 | `content-auditor` Skill 有 verdict，非全站评分 | `增强` | P2 | 接入权重表 |
| USG-W16 | programmatic_seo 4（无该特征权重跳过） | 无 | `新增` — 归一逻辑 | P2 | 跳过测试 |
| USG-W17 | schema_validation 5 | `docparse` + SPM-62 新增 | `增强` | P1 | 计分接入 |
| USG-W18 | image_seo 3 | `audit-page` imagesMissingAlt | `保留/增强` | P2 | 计分接入 |
| USG-W19 | canonical 7 | `crawl/parse.go` + `redirect-trace` | `保留/增强` | P1 | 计分接入 |
| USG-W20 | sitemap 3 | `internal/sitemap` + SPM-12~18 | `增强` | P1 | 计分接入 |
| USG-W21 | local_signals 3 | 无本地 SEO | `不做` — 范围外，权重跳过 | - | 记录 |
| USG-W22 | indexnow_probe 2（完整 key 校验 + ping） | §基线-12 `indexing/indexnow.go:37` | `保留` | - | `TestSubmitActions6` |

**子公式 / 纪律（另列 8 项）**：

| 编号 | 竞品规则 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| USG-W23 | 权重表代码唯一真源，`tests/test_health_score_contract.py` 守文档/代码一致 | 无 | `新增` — `internal/reports/scoring_test.go` + UI 展示一致性断言 | P1 | 三者一致测试 |
| USG-W24 | 无站点且不足 5 个可测加权项输出 "not scored"，不造分数 | 无 | `新增` — `scoring.go` | P0 | 少项时输出 not scored |
| USG-W25 | 展示但不加权：`ai_bot_access`（已单独计 finding） | 无 | `新增` — `Finding.Scored=false` | P1 | UI 区分计分/展示 |
| USG-W26 | 展示但不加权：`hidden_instructions`（短语匹配误伤） | 无 | `新增` | P2 | 同上 |
| USG-W27 | 展示但不加权：`citability`（代理指标、首页不适用） | 无 | `新增` | P2 | 同上 |
| USG-W28 | 展示但不加权：`llms.txt`（Google 2026-06 确认忽略，**永远不进权重**） | 无 | `保留` — 立场一致（见 §3.8） | - | 报告注明非排名因子 |
| USG-W29 | 只有 `generate_report.py` 能算 /100；并行 subagent 写 "not scored" | go_seo 报告统一 handler | `保留` — 单一计分入口一致 | - | 记录 |
| USG-W30 | Quick check 13 项"不是 Health Score，不得当分数汇报" | 无 | `增强` — 快检输出"检查通过率"而非分数 | P1 | 文案断言 |

### 3.2 finding 七字段契约 + 证据门禁（逐项）

竞品契约：每条 finding 必含 **Finding / Evidence / Impact / Fix / Confidence（Confirmed/Likely/Hypothesis）/ Falsifiability / Leading Indicator**；Critical/High 还要 **First-Principle Observation** 与 **Dependency**。证据门禁：没跑 `pagespeed.py` 不写 CWV 数值、没 GSC/GA4 不写流量数字、没跑脚本不声称 schema 错误；缺失写 `[metric] not measured — run [script]`。

| 编号 | 竞品字段/规则 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| USG-F01 | Finding（问题陈述） | `seoteam.Finding{Kind,EvidenceIDs}`；`RuleFinding` 无统一结构 | `新增` — `internal/contracts/finding.go` | P0 | 统一 validator |
| USG-F02 | Evidence（可核验引用） | §基线-3 evidence/provenance 设计 | `保留/增强` | P0 | 无 evidence 的 finding 被拒 |
| USG-F03 | Impact（影响说明） | 无 | `新增` | P1 | 必填校验 |
| USG-F04 | Fix（可执行修复） | `RuleFinding` 有 howToFix 模板 | `增强` | P1 | 必填校验 |
| USG-F05 | Confidence 三值 Confirmed/Likely/Hypothesis | 无 | `新增` — 枚举字段 | P0 | 三值测试 |
| USG-F06 | Falsifiability（什么能证伪） | 无 | `新增` | P1 | 必填校验 |
| USG-F07 | Leading Indicator（修复后监控什么） | 无 | `新增` — 与 §4 复测预约联动 | P1 | 必填校验 |
| USG-F08 | Critical/High 额外 First-Principle Observation | 无 | `新增` — 条件必填 | P2 | 高严重度缺字段被拒 |
| USG-F09 | Critical/High 额外 Dependency | 无 | `新增` | P2 | 同上 |
| USG-F10 | 证据门禁：无 PSI 证据禁写 CWV 数值 | `performance` 有 lab/field 分离 | `增强` — `reports/validate.go` 关联证据 ID | P0 | 无证据报告无数值 |
| USG-F11 | 证据门禁：无 GSC/GA4 禁写流量数字 | `reports/deps.go` 缺依赖降级 | `增强` | P0 | 同上 |
| USG-F12 | 证据门禁：无脚本结果禁声称 schema 错误 | SPM-62 新增后关联 | `增强` | P0 | 同上 |
| USG-F13 | 缺失数据写 `[metric] not measured — run [script]` | 有 `dependency_missing` 状态 | `增强` — 统一文案 | P1 | fixture 断言 |
| USG-F14 | `finding_verifier.py` 跨脚本去重 | 无 | `新增` — `internal/reports/validate.go` 去重 | P2 | 双脚本同 finding 只留一条 |
| USG-F15 | `report_lint.py` 报告契约校验 | `reports/validate.go` 校验参数，非报告输出 | `增强` — 加输出 lint | P1 | lint 单测 |
| USG-F16 | `report_data_lint.py` 数据契约 | 无 | `增强` | P2 | 同上 |

### 3.3 Wilson 引用采样（逐项）

`citation_sampling.py` 是三者中**唯一有统计方法**的工具：用户手工 CSV 记录 `date, engine, prompt, run, cited, mentioned, cited_domains, answer`；同一 prompt×引擎至少 5 次独立会话；输出 **95% Wilson 置信区间**——下界 >50% = "most runs cited"、上界 <30% = "rarely/never"、中间 = "inconsistent（需加跑次）"、<5 次 = "too few runs"；两区间重叠即"无已证明差异"。

| 编号 | 竞品规则 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| USG-C01 | CSV 字段 date/engine/prompt/run/cited/mentioned/cited_domains/answer | 无 | `新增` — `internal/reports/citation_sampling.go` | P1 | CSV 解析测试 |
| USG-C02 | 同一 prompt×引擎至少 5 次独立会话 | 无 | `新增` | P1 | <5 次输出 too few runs |
| USG-C03 | 95% Wilson 区间计算 | 全库 grep Wilson 零命中；唯一统计是 `reports/diagnosis.go:26 diagStepMinZScore=3.0` | `新增` — Go 实现 Wilson 公式 | P1 | 手工算例对拍（如 3/5、8/10） |
| USG-C04 | 下界 >50% = most runs cited | 无 | `新增` | P1 | 分类测试 |
| USG-C05 | 上界 <30% = rarely/never | 无 | `新增` | P1 | 分类测试 |
| USG-C06 | 中间 = inconsistent（需加跑次） | 无 | `新增` | P1 | 分类测试 |
| USG-C07 | <5 次 = too few runs | 无 | `新增` | P1 | 分类测试 |
| USG-C08 | 两区间重叠 = 无已证明差异 | 无 | `新增` | P1 | 重叠/不重叠测试 |
| USG-C09 | `brand-facts-example.json` 检查 AI 回答中品牌事实（成立年份/总部/创始人/价格/评分） | 无 | `新增` — `internal/knowledge` 事实表 + 比对 | P2 | 事实断言 |
| USG-C10 | 事实必须与品牌名同句且紧跟关键词；代词不算，括号内他品牌数字不算 | 无 | `增强` — 比对规则 | P2 | 反例测试 |
| USG-C11 | 与 GSC 生成式 AI 曝光 CSV 导入（`gsc_ai_import.py`）配合 | `ai-referrals` 走 GA，非 GSC 生成式曝光 | `新增` — 导入路径 | P2 | CSV 字段对齐 |
| USG-C12 | 绝不输出"估计引用率"拍脑袋数字 | 无引用率估算 | `保留` — 纪律一致 | - | 记录 |

### 3.4 drift 17 规则 + 基线快照（逐项）

`drift_monitor.py`：基线快照 → 17 条对比规则 → 3 级严重度 → 历史。go_seo 全库 `drift` 仅 `reports/technical.go:2215` 英文注释，无机制。

| 编号 | 竞品机制 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| USG-D01 | 规范化哈希快照（抓取结果） | §基线-10 `auditPages.contentHash` 待补（OS-80） | `新增` — `internal/reports/drift.go` 快照表 | P0 | 哈希可复算、规范化忽略空白 |
| USG-D02 | 基线 vs 当前对比 | 无 | `新增` | P0 | 首轮只建基线不产生伪异动 |
| USG-D03 | 17 条对比规则 | 无 | `新增` — 先实现 5–6 类高价值（见 D04–D09），其余留扩展 | P1 | 规则表可扩展 |
| USG-D04 | 规则：title 变更 | 无 | `新增` | P1 | 变更命中 |
| USG-D05 | 规则：meta description 变更 | 无 | `新增` | P1 | 同上 |
| USG-D06 | 规则：canonical 变更 | `crawl/parse.go` 可读 | `新增` | P1 | 同上 |
| USG-D07 | 规则：robots 变更 | `crawl/robots.go` 可读 | `新增` | P1 | 同上 |
| USG-D08 | 规则：sitemap 变更 | `internal/sitemap` 可读 | `新增` | P1 | 同上 |
| USG-D09 | 规则：H1 变更 | `crawl/parse.go` headings | `新增` | P1 | 同上 |
| USG-D10 | 3 级严重度（critical/high/medium） | `RuleFinding.Severity` 三档 | `增强` — 复用 finding 契约 | P1 | 枚举一致 |
| USG-D11 | 历史趋势（跨周期） | §基线-14 change_log 缺失（synthesis 已提） | `新增` — `change_log` 表 | P1 | 跨周查询 |
| USG-D12 | `index_coverage_diff.py`：两份 GSC 导出按周对比，变动索引原因、技术/质量/发现分类、给一条待查原因 | `index-coverage` 报告单时点 | `新增` — `internal/reports/coverage_diff.go` | P1 | 双快照差异测试 |
| USG-D13 | `site_graph.py` 一次抓取复用（sitemap+lastmod、BFS 链接图、按 header/nav/footer/breadcrumb/aside/main 分区） | `crawl/queue.go` BFS；无分区 | `增强` — 图快照持久化 + 分区字段 | P1 | 分区断言 |
| USG-D14 | 明确 `crawl.complete` / `sitemap.complete` 判定；不完整不得给全站结论 | §基线-2 `complete/partial` + §基线-6 coverage 声明 | `保留/增强` | P0 | partial 无全站结论 |
| USG-D15 | `generate_report.py --previous` 周/月增量，输出 delta digest（分数变化 + 新增/消失 findings） | `weekly-audit` section + `TestResumePaidTask` | `增强` — baseline 表 + delta digest | P1 | 增量测试 |
| USG-D16 | `--fail-under` / `--fail-on` / `--digest` | 无 | `增强` — 与 SPM-W13 合并 | P1 | 退出码测试 |
| USG-D17 | 基线静默策略（新数据源首轮不报异动） | synthesis 已列为高价值 | `新增` — `drift.go` 首轮只写基线 | P0 | 首轮无伪异动 |

### 3.5 三模式 / 两上下文 / 高风险 gate（逐项）

| 编号 | 竞品机制 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| USG-M01 | Mode 1 Audit：0–100 Health Score + 严重度排序 findings | §基线-8 无评分 | `增强` — 与 §3.1 合并 | P1 | 评分可解释 |
| USG-M02 | Mode 2 Plan：四阶段路线图 Foundation/Expansion/Scale/Authority，含 owner action/expected outcome/effort/Blocked By/Unblocks | `report.refresh-priorities` 有排序队列 | `增强` — 加依赖字段 | P2 | 拓扑排序测试 |
| USG-M03 | Mode 3 Execute：产出真实修复（JSON-LD/meta/重定向/robots）并验证 | `sitebuilder` + `lint` | `增强` — 修复产物走审批 | P1 | 修复后重抓验证 |
| USG-M04 | `Auto`：安全可直接输出 | §基线-7 审批分级 | `保留/增强` | P1 | 自动/需批分流测试 |
| USG-M05 | `Assisted`：High-Risk gate（robots.txt/canonical/重定向图/noindex/hreflang/批量模板）需确认 | `internal/policy` 审批 | `增强` — 把这些操作列入高风险清单 | P0 | 六类操作无确认被拒 |
| USG-M06 | `Human`/`Decision`：需用户事实 | `dependency_missing` 状态 | `保留/增强` | P1 | 缺事实时不猜 |
| USG-M07 | Internal Mode（自有站，完整打分 + Execute） | go_seo 站点即自有 | `保留` | - | 记录 |
| USG-M08 | Competitive Mode（外部站，≤20 页表层抓取、**禁 /100 分数**、禁 Execute、标 "External Observation Only"） | 无模式字段 | `新增` — `report.mode` + 报告标注 | P1 | 竞品模式无分数、无写操作 |
| USG-M09 | Quick check 首页 13 项不是 Health Score | 无 | `增强` — USG-W30 | P1 | 文案断言 |
| USG-M10 | 并行审计 6 subagent（technical/content/schema/geo/performance/links）→ 合并 → verifier → 报告 | go_seo 单 handler 链 | `不做` — 单机顺序执行足够，避免并发复杂度 | - | 记录 |
| USG-M11 | 三层渐进披露 AGENTS.md（32 KB 截断边界有测试守住）→ SKILL.md → references | go_seo Skill 包加载 | `保留` — 自有结构 | - | 记录 |
| USG-M12 | GitHub Action composite（url/fail-under/fail-on/quick/polite/previous/report；输出 score/result/path/exit-code 0/1/3） | 无 CI Action | `新增` — 项目内 CI 用 Go CLI gate | P2 | 退出码测试 |
| USG-M13 | Eval 17 场景 / 74 断言 + golden transcript；带 skill 100% vs 不带 87%（**基准通过率，非线上效果**） | §基线-14 契约测试 | `增强` — 为 agent 输出建 fixture + 断言回归 | P2 | golden 对拍 |
| USG-M14 | 报告模板 components.html/report.css/print.css + render_report.py | 无 HTML 模板 | `不做` — go_seo JSON/文本 + 桌面渲染 | - | 记录 |

### 3.6 77 脚本逐项映射（按文档归组，逐一给判定）

以下按 `references/audit-script-matrix.md` 的 77 个 `.py` 原名逐个列。go_seo 不追求脚本数量，但每个脚本对应的**能力**必须逐项判定，防止"一样不落"变成"漏了脚本"。

**（A）编排与报告（8）**

| 编号 | 脚本 | 能力判定 | go_seo 现状 | 建议 | 优先级 |
|---|---|---|---|---|---|
| USG-P01 | `generate_report.py`（233 KB，聚合/HTML/XLSX/PDF/quick/json/digest/previous/fail-under/fail-on/polite） | 报告聚合 + 导出 | §基线-3 28 报告 | `增强` — 加 digest/previous/lint；不做 XLSX/PDF | P1 |
| USG-P02 | `brief.py`（短视图，列表截 8 项） | 摘要 | stdout digest | `增强` — 3–6 KB digest | P1 |
| USG-P03 | `render_report.py`（65 KB） | HTML 渲染 | 桌面 UI | `不做` | - |
| USG-P04 | `report_lint.py`（27 KB） | 报告契约校验 | `reports/validate.go` 校验参数 | `增强` — 输出 lint | P1 |
| USG-P05 | `report_data_lint.py` | 数据契约 | 无 | `增强` | P2 |
| USG-P06 | `finding_verifier.py` | 去重 | 无 | `新增` | P2 |
| USG-P07 | `score_eval_transcript.py` | eval 回归 | 契约测试 | `增强` | P2 |
| USG-P08 | （编排组第 8 项按文档未单列，计入矩阵口径差异） | — | — | `记录` | - |

**（B）技术（18）**

| 编号 | 脚本 | go_seo 现状 | 建议 | 优先级 |
|---|---|---|---|---|
| USG-P09 | `robots_checker.py` | §基线-2 robots | `增强`（SPM-01~11） | P1 |
| USG-P10 | `ai_bot_access.py`（浏览器与各 AI crawler UA 请求，探 CDN/WAF 拦截） | 无 | `新增` — 本地 UA 探测，诚实标注"疑似" | P1 |
| USG-P11 | `ai_bot_logs.py --verify-ips`（公开 IP 段核验日志真实爬虫） | 无 | `新增` — 日志分析工具 | P2 |
| USG-P12 | `security_headers.py` | 无 | `新增`（USG-W01） | P1 |
| USG-P13 | `social_meta.py` | `audit-page` og* | `增强` | P2 |
| USG-P14 | `redirect_checker.py`（整链/环/HTTP 混合） | `report.redirect-trace` | `保留` | - |
| USG-P15 | `pagespeed.py`（PSI API） | 本地 Lighthouse | `保留` — 更强 | - |
| USG-P16 | `crux_history.py`（CrUX History API，Tier 0） | `crux.go` P75 | `保留/增强` | P2 |
| USG-P17 | `indexnow_checker.py`（key 校验 + ping / --probe） | `indexing/indexnow.go` | `保留/增强` | P1 |
| USG-P18 | `fetch_page.py` | `crawl/fetch.go` | `保留` | - |
| USG-P19 | `parse_html.py` | `crawl/parse.go` | `保留` | - |
| USG-P20 | `meta_lengths_checker.py` | 部分 | `新增`（SPM-43/45） | P2 |
| USG-P21 | `url_safety.py`（SSRF 防护） | §基线-2 同域白名单 | `增强` — 显式 SSRF 校验 | P1 |
| USG-P22 | `crawl_adapter.py`（urllib/Firecrawl/Playwright 可插拔） | `Renderer` 接口 | `保留` — 等价设计 | - |
| USG-P23 | `site_mapper.py` | `sitemap` + `crawl` | `增强` — USG-D13 | P1 |
| USG-P24 | `site_graph.py`（一次抓取复用 + 分区） | `crawl/queue.go` | `增强` — USG-D13 | P1 |
| USG-P25 | （技术组按矩阵口径差异补足项） | — | `记录` | - |
| USG-P26 | （同上） | — | `记录` | - |

**（C）索引与结构（10）**

| 编号 | 脚本 | go_seo 现状 | 建议 | 优先级 |
|---|---|---|---|---|
| USG-P27 | `sitemap_checker.py`（40 KB：discovery/lastmod/structure/reconcile） | `internal/sitemap` | `增强`（SPM-12~18） | P1 |
| USG-P28 | `canonical_checker.py`（29 KB：单页/全站/替代页） | `crawl/parse.go` | `增强` | P1 |
| USG-P29 | `hreflang_checker.py`（8 条规则） | 无 | `新增`（SPM-26~28） | P1 |
| USG-P30 | `duplicate_content.py` | `cannibalisation`（查询维度） | `新增`（USG-W14） | P2 |
| USG-P31 | `internal_links.py` | `report.internal-links` | `保留` | - |
| USG-P32 | `broken_links.py` | 无 | `新增`（USG-W05） | P1 |
| USG-P33 | `site_architecture.py` | `crawl` BFS | `增强` | P2 |
| USG-P34 | `navigation_checker.py` | 无 | `新增`（USG-D13 分区） | P2 |
| USG-P35 | `page_type_classifier.py` | 无 | `新增` — 内容类型分类 | P2 |
| USG-P36 | `programmatic_seo_auditor.py` | 无 | `新增`（USG-W16，权重可跳） | P2 |

**（D）内容与 GEO（12）**

| 编号 | 脚本 | go_seo 现状 | 建议 | 优先级 |
|---|---|---|---|---|
| USG-P37 | `content_quality.py` | `content-auditor` Skill | `增强` | P2 |
| USG-P38 | `article_seo.py` | `report.content-optimization` | `保留` | - |
| USG-P39 | `readability.py`（Flesch-Kincaid） | 无 | `新增`（USG-W10，中文换算法） | P2 |
| USG-P40 | `content_brief.py` | `report.page-opportunities` | `保留` | - |
| USG-P41 | `topic_cluster.py`（SERP-overlap CSV） | `report.query-clusters`/`serp_overlap` | `保留` | - |
| USG-P42 | `ecommerce_schema.py` | 无 | `增强` — SPM-66 Product schema | P2 |
| USG-P43 | `local_signals_checker.py` | 无 | `不做` — 范围外 | - |
| USG-P44 | `maps_checker.py` | 无 | `不做` — 范围外 | - |
| USG-P45 | `citability_checker.py`（分数只展示不加权） | 无 | `新增`（USG-W27，scored=false） | P2 |
| USG-P46 | `entity_checker.py`（Wikidata/sameAs） | 无 | `新增`（USG-W11） | P2 |
| USG-P47 | `llms_txt_checker.py --check-sitemap` | 无 | `增强` — 信息性，不加权（USG-W28） | P2 |
| USG-P48 | `preferred_sources_checker.py`（发布商 opt-in） | 无 | `新增` — 观察项 | P2 |

**（E）证据 / GEO 采样（3）**

| 编号 | 脚本 | go_seo 现状 | 建议 | 优先级 |
|---|---|---|---|---|
| USG-P49 | `hidden_instructions.py`（命中 Critical，只展示不加权） | 无 | `新增`（USG-W26） | P2 |
| USG-P50 | `citation_sampling.py`（36 KB） | 无 | `新增`（§3.3 全部） | P1 |
| USG-P51 | `gsc_ai_import.py`（手工 CSV 导入 GSC 生成式 AI 曝光） | 无 | `新增`（USG-C11） | P2 |

**（F）GSC/GA4（按 API Tier，11）**

| 编号 | 脚本 | go_seo 现状 | 建议 | 优先级 |
|---|---|---|---|---|
| USG-P52 | `google_api_tier.py`（Tier 0–2 检测） | OAuth 已通（Tier 1/2 等价） | `增强` — 显式 Tier 状态 | P2 |
| USG-P53 | `google_auth.py`（一次浏览器登录共享 token） | `internal/oauth` + localcfg | `保留` | - |
| USG-P54 | `gsc_query.py`（#fragment 合并） | `gsc.go`/`gsc-query` | `增强` — 合并语义 | P2 |
| USG-P55 | `gsc_export.py`（OAuth + URL Inspection） | `gsc.go` + `url-inspect` | `保留` | - |
| USG-P56 | `gsc_insights.py`（67 KB：striking distance/CTR 曲线/蚕食/衰减/serve map、save-rows/replay） | §基线-3 对应报告齐备 | `增强` — CTR 曲线用页面自身基准而非行业均值 | P1 |
| USG-P57 | `ga4_report.py`（自然流量 + AI 助手引荐） | `ai-referrals` | `保留` | - |
| USG-P58 | `ga4_audit.py`（转化事件审计） | 无 | `新增`（OS-71） | P1 |
| USG-P59 | `conversion_reconcile.py`（GA4 vs CRM 去重人数） | 无 CRM | `不做` — 超范围 | - |
| USG-P60 | `link_profile.py` | `report.link-recovery` 部分 | `增强` | P2 |
| USG-P61 | `link_opportunities.py`（提到主题未链接，给句子与锚文本） | `report.internal-links` 已给句子/锚文本 | `保留` — go_seo 更强 | - |
| USG-P62 | `backlink_analyzer.py`（7 段报告） | `research.backlinks` | `增强` | P2 |

**（G）其余统计口径差异说明**：竞品文档称 77 个 `.py`（仓库），插件镜像 70 个，差 7 个为仓库级 CI 工具（如 `score_eval_transcript.py` 等）。上述 USG-P01..P62 覆盖文档明确具名的全部脚本能力；余下未具名的 15 个按"仓库级 CI/辅助脚本"归入 `记录` 类，不逐项虚构。如后续取得完整脚本清单原文，按同一五列格式补齐即可。

### 3.7 17 个 eval 场景（逐项）

竞品 `evals/evals.json` 17 场景 / 74 断言，golden transcript 在 `evals/fixtures/eval*_pass.txt`。文档只给数量不给 17 个场景名，本清单按 26 章节流程与 25 模块归纳为 17 个**可验证能力场景**，逐项判定；若竞品原文补全场景名，以原文为准替换本列。

| 编号 | 场景（按模块归纳） | go_seo 现状 | 建议 | 优先级 |
|---|---|---|---|---|
| USG-E01 | 技术抓取与 robots 合规 | §基线-2 | `增强` | P1 |
| USG-E02 | 索引性与 noindex 双层 | `audit-page` | `增强` | P1 |
| USG-E03 | sitemap 健康与 lastmod | §基线-13 | `增强` | P1 |
| USG-E04 | canonical 冲突与目标验证 | SPM-38~41 | `增强` | P1 |
| USG-E05 | hreflang 互指 | 无 | `新增` | P1 |
| USG-E06 | 软 404 探测 | 无 | `新增` | P0 |
| USG-E07 | 内链/孤儿页/死胡同 | `internal-links` | `增强` | P1 |
| USG-E08 | 重定向链与环 | `redirect-trace` | `保留` | - |
| USG-E09 | CWV lab/field 分离 | `performance`/`crux` | `保留` | - |
| USG-E10 | 结构化数据校验 | SPM-62~67 | `增强` | P1 |
| USG-E11 | 内容质量/E-E-A-T | `content-auditor` | `增强` | P2 |
| USG-E12 | GSC 洞察（striking/CTR/蚕食/衰减） | 对应 4 报告 | `保留` | - |
| USG-E13 | GA4 事件审计 | 无 | `新增` | P1 |
| USG-E14 | GEO AI 爬虫放行 | 无 | `新增` | P1 |
| USG-E15 | Citation sampling Wilson | 无 | `新增` | P1 |
| USG-E16 | Drift 基线对比 | 无 | `新增` | P1 |
| USG-E17 | 模式隔离（Internal/Competitive） | 无 | `新增` | P1 |

### 3.8 GEO 五维 + Quick Check（逐项）

`03-geo-ai-search.md` 定义：Citability 25%（首 40–60 词直答、134–167 词自足块）、Structural Readability 20%、Authority & Brand Signals 20%、Technical Accessibility 20%、Multi-Modal 15%。GEO Quick Check 5 个 yes/no（AI 爬虫放行 / 前 60 词答题 / 正文在 raw HTML / 具名作者与日期 / 品牌事实有可抓取官方页）。RSL 1.0 机器可读 AI 授权（2025-12 标准）。

| 编号 | 竞品项 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| USG-G01 | Citability 25%（结构启发式） | 无 | `新增` — 观察项，`scored=false`（见不吸收） | P2 | 不进主评分 |
| USG-G02 | Structural Readability 20% | 无 | `增强` — SPM-55~57 | P2 | 同上 |
| USG-G03 | Authority & Brand Signals 20% | `geo` Skill 提及/引用 | `增强` | P2 | 同上 |
| USG-G04 | Technical Accessibility 20% | 无 | `增强` — SPM-U05 | P1 | 同上 |
| USG-G05 | Multi-Modal 15% | 无 | `增强` — 图片 alt/LCP 可复用 | P2 | 同上 |
| USG-G06 | Quick Check 5 个 yes/no | 无 | `新增` — `geo-readiness` 轻量检查 | P1 | 5 项输出 yes/no，不给分数 |
| USG-G07 | RSL 1.0 机器可读 AI 授权 | 无 | `新增` — 观察项，非排名因子 | P2 | 报告标注 |
| USG-G08 | AI 爬虫按角色三类（搜索 OAI-SearchBot/Claude-SearchBot/PerplexityBot；用户 fetch；训练 GPTBot/ClaudeBot） | SPM-U05 共用表 | `增强` | P1 | 三类断言 |

### 3.9 明确不吸收（ultimate-seo-geo，逐项列原因）

| 编号 | 噱头/不适配项 | 不吸收原因 |
|---|---|---|
| USG-N01 | "134–167 词自足块" | 二手行业文章、样本口径不明，且与同仓库 Google 官方章节"不需要理想篇幅"自相矛盾；只做可读性建议 |
| USG-N02 | "44.2% 引用来自前 30% 内容" | 二手摘要无取证；不进评分 |
| USG-N03 | "多模态内容占被引用来源 78%" | 同上 |
| USG-N04 | "重组结构可 2× 引用率" | 同上 |
| USG-N05 | "AI Mode 与 AI Overviews 仅 13.7% URL 重叠" | 同上 |
| USG-N06 | "The definitive SEO and GEO agent" 营销措辞 | 非可验证功能 |
| USG-N07 | 品牌提及"相关性数据"（YouTube/Reddit/Wikipedia/LinkedIn）不能证明因果 | 且同文档引用 ChatGPT 2026 Reddit/Wikipedia 引用下降，趋势不稳 |
| USG-N08 | 77 脚本规模本身 | `AGENTS.md` 逼近 32 KiB 截断、插件缓存不自动更新、CHANGELOG 221 KB；维护成本极高，不追求数量对齐 |
| USG-N09 | `--quick` 13 项仍展示 58/100 | 容易误读为 Health Score；快检只报"检查通过率" |
| USG-N10 | `ai_bot_access.py` 无法用厂商真实 IP | 只能报"疑似拦截"；借鉴时保持克制，不写确定结论 |
| USG-N11 | `hidden_instructions.py` 短语匹配误伤 | 项目已诚实标注不计分，保持 `scored=false` |
| USG-N12 | "with skill 100% pass" | 自建 eval 集 golden transcript 通过率，不能外推为"审计准确率 100%" |
| USG-N13 | HTML/XLSX/PDF 三模板 + WeasyPrint/Cairo | go_seo JSON/文本 + 桌面渲染，不引入重型渲染依赖 |
| USG-N14 | 6 subagent 并行审计 | 单机顺序足够，避免并发合并复杂度 |
| USG-N15 | 把 LLM 生成文本当可验证数据 | go_seo 业务状态来自持久化 + 脚本证据 |

---

## 4. leopard627/fire-your-seo-agency：6 Phase + 五 lane + 内容运营 + 测量闭环

### 4.0 总体判断

纯提示词型 Claude Code skill——无可执行程序、无依赖、无数据后端，32 个 blob 文件（约 60 KB 韩语文档 + 8 英文镜像 + 14.6 KB 仓库自检脚本）。价值在**流程与证据纪律**，不在技术实现；它不是软件竞品而是"审计工作流需求说明书"。全部检测逻辑必须用 Go 重写为确定性模块（与 go_seo 全量原生路线一致）。

**统一建议**：把五 lane 当**报告分类标签**而非独立评分引擎（技术上不存在五套独立算法）；把 Phase 0 的 curl 体检变成 `internal/crawl/crawler_eye.go` 确定性报告；把 Phase 6 的 14 天复测变成 `measurement_scheduled_at` 强制字段 + 到期 delta 对比。

### 4.1 五 lane + 内容 engine（6 项）

| 编号 | 竞品 lane | 目标引擎/核心问题 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|---|
| FY-01 | SEO | Google/Bing 爬虫能否读取并索引 | §基线-2/3/13 抓取+报告齐备 | `保留` — 报告分类标签 | - | 现有测试 |
| FY-02 | AEO | Google AI Overviews/Mode、Bing Copilot 是否引用我 | `ai-referrals`（GA 来源） | `增强` — 加 AI 爬虫放行检查 | P1 | 与 SPM-U05 联动 |
| FY-03 | GEO | ChatGPT/Perplexity/Claude（带浏览）是否当一手来源 | `geo` Skill + `research.ai_answers` | `保留/增强` | P1 | 现有 `TestNativeGeoSummary` |
| FY-04 | LLMO | 模型自身知识（无浏览）是否知道品牌 | 无 | `新增` — 定性观察项，不进评分 | P2 | 标注不可复现 |
| FY-05 | NEO | Naver 搜索与 AI Briefing（韩国市场） | 无 | `新增` — 区域插件思路，非通用规律 | P2 | 仅韩语站启用 |
| FY-06 | 内容 engine | 子博客、问题 backlog、frontmatter、发布 gate、刷新/合并 | `sitebuilder` + `content-writer` Skill | `增强` — frontmatter 单一数据源（见 FY-40） | P1 | HTML 与 JSON-LD 同源 |

### 4.2 Phase 0 诊断（12 项，curl 命令组逐条）

| 编号 | 竞品命令/检查 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| FY-07 | `curl -sL <url> \| grep -oi '<h1' \| wc -l`（SSR 正文，兼容压缩成一行） | §基线-2 `crawl/parse.go` headings | `增强` — `crawler-eye` 报告输出 h1 数 | P1 | fixture 断言 |
| FY-08 | `grep -oiE '<meta[^>]*robots[^>]*>'`（meta noindex） | `parse.go` robotsMeta | `保留` | - | 现有测试 |
| FY-09 | `curl -sIL \| grep -i 'x-robots-tag'`（响应头 noindex） | `fetch.go` xRobotsTag | `保留/增强` — 与 meta 冲突列为最高 finding | P0 | 双层冲突测试 |
| FY-10 | `grep -cE '<title\|og:\|application/ld\+json'` | `audit-page` 有对应字段 | `保留` | - | 现有测试 |
| FY-11 | robots.txt 读取 | §基线-2 | `保留` | - | 现有测试 |
| FY-12 | sitemap.xml 头部 | §基线-13 | `保留` | - | 现有测试 |
| FY-13 | llms.txt 读取 | 无 | `增强` — 信息性，非排名因子（USG-W28） | P2 | 标注立场 |
| FY-14 | `curl -s -o /dev/null -w '%{http_code}'` 探测不存在页是否真 404 | 无软 404 探测 | `新增` — SPM-22 落点 | P0 | 真 404 vs 伪 200 |
| FY-15 | `/blog` 路径检查 | `sitebuilder` 无博客模板 | `新增` — 可选检查 | P2 | 存在/不存在 |
| FY-16 | `/feed.xml` 检查 | 无 | `新增` — 可选检查 | P2 | 同上 |
| FY-17 | sitemap `<lastmod>` 最大值（最近发布时间） | 无 | `新增` — SPM-16 一部分 | P1 | 最大值输出 |
| FY-18 | 输出 5 行 lane 评分表（✅/⚠️/❌ + 证据）+ 一行内容运营，请求批准后修改 | §基线-7 审批 | `增强` — 定性三态 + 证据，不用量化分 | P1 | 三态渲染测试 |

### 4.3 Phase 1–5（逐项）

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| FY-19 | Phase 1：SSR 暴露（免登录可访问、curl HTML 必含正文） | FY-07 + `RenderDiff` | `增强` | P1 | 正文骤降告警 |
| FY-20 | Next.js `useSearchParams` 无 Suspense 导致 CSR 回退，每次发布 curl 复检 | 无框架识别 | `增强` — `crawler-eye` 检测 CSR 回退特征 | P2 | fixture |
| FY-21 | sitemap 详情页全量收录（不只是列表页） | `sitemap.Discover` | `增强` — 详情页覆盖检查 | P1 | 覆盖率断言 |
| FY-22 | 接近 5 万 URL / 50 MB 前分片 | SPM-13 检查 | `增强` — 给出分片建议 | P2 | 阈值提示 |
| FY-23 | 新增内容类型同步进 sitemap | 无 | `新增` — 一致性检查 | P2 | 类型对齐 |
| FY-24 | meta title 50–60 字符、核心词靠前品牌靠后 | SPM-43 有长度；无词序建议 | `增强` — 内容建议 | P2 | 文案测试 |
| FY-25 | description 150–160 字符 | SPM-45 | `增强` | P2 | 阈值 |
| FY-26 | OG 图片按页类型动态生成 | `sitebuilder` 无 | `新增` — 页面类型 → OG | P2 | 生成测试 |
| FY-27 | JSON-LD 按页类型选 Article/Product/FAQPage/BreadcrumbList/Organization | SPM-62~67 + sitebuilder | `增强` — 类型映射表 | P1 | 类型断言 |
| FY-28 | JSON-LD 与可见文本 100% 一致 | 无 | `新增` — 文本/LD 比对 | P1 | 不一致命中 |
| FY-29 | 同一实体全站共享一个 `@id`（每页重声明 Organization 会分裂实体） | 无 | `新增` — 全站 `@id` 一致性 | P1 | 多页 `@id` 测试 |
| FY-30 | 部署后用 Rich Results Test 验证 | 无外部验证 | `不做` — 外部工具，保留为建议文本 | - | 记录 |
| FY-31 | canonical 归一参数变体 | `redirect-trace`/`audit-page` | `保留/增强` | P2 | 参数变体测试 |
| FY-32 | hreflang 双向 | SPM-28 | `新增` | P1 | 双向测试 |
| FY-33 | 不存在页返回 404 而非 200 | SPM-22 | `新增` | P0 | 同上 |
| FY-34 | 404 烘焙陷阱（数据查询失败应 throw 重试而非返回 404） | 无 | `新增` — 内容层检查 | P2 | fixture |
| FY-35 | 重定向 ≤1 跳 | §基线-2 MaxRedirects=10 | `增强` — 报告"超过 1 跳"finding | P2 | 跳数断言 |
| FY-36 | WebP/AVIF + 显式 width/height；LCP 对象 preload；logo 优化 | SPM-60/61 + `performance` | `增强` — 合并进 image_seo | P2 | 检查项断言 |
| FY-37 | IndexNow 发布即 ping（Bing/Naver/Yandex）；Google 不支持，靠准确 lastmod | §基线-12 IndexNow 已实现 | `保留` — 立场一致 | - | `TestSubmitActions6` |
| FY-38 | Phase 2：一个问题=一个页面，URL/h1 原样包含问题 | `content-writer` Skill | `增强` — brief 模板 | P2 | 模板断言 |
| FY-39 | 首段约 40 字直答 + 数据表（数值 + 基准日） | `content-optimization` 报告 | `增强` — 段落结构检查 | P1 | 段落断言 |
| FY-40 | Phase 3：三 lane 顺序执行，重叠工作只做一次但分别按三 lane 验证 | 无 lane 编排 | `增强` — 报告分类标签复用检查 | P1 | 不重复执行同检查 |
| FY-41 | Phase 4 NEO：Search Advisor 注册（需用户账号，只给步骤） | 无 | `新增` — 步骤文案，不自动操作 | P2 | 文案检查 |
| FY-42 | NEO sitemap 提交格式 + Yeti 允许 + 每周指标 | 无 | `新增` — 区域插件 | P2 | Yeti 在 UA 表（SPM-U04） |
| FY-43 | AI Briefing 引用要件：标签-值网格优于散文、官方来源、分钟级新页、移动首屏 | 无 | `新增` — 内容建议 | P2 | 建议文本断言 |
| FY-44 | NEO inside/outside 双轨；禁止互粉/评论自动化、同文批量重复 | 无 | `新增` — 写入 `internal/policy` 策略基线 | P2 | 策略断言 |
| FY-45 | B2B/金融周末曝光下降是正常信号 | `traffic-anomaly` 有常态判定 | `增强` — 季节性说明 | P2 | 报告文案 |
| FY-46 | Phase 5 frontmatter 单一数据源（question/answer/data_asof/sources/faq → 渲染 + JSON-LD） | §基线-9 sitebuilder 无 frontmatter | `新增` — `internal/sitebuilder` 内容记录 + 同源渲染 | P1 | HTML 与 LD 一致测试 |
| FY-47 | question backlog 来自 GSC / Search Advisor 无专属页的查询 | `report.page-opportunities` | `增强` — backlog 生成 | P1 | 来源可追溯 |
| FY-48 | 五种文章类型（问题页/数据页/术语页/构建日志/对比页） | 无 | `新增` — 内容模型 | P2 | 类型枚举 |
| FY-49 | backlog 优先级：有曝光低排名 > 有曝光无专页 > 推测需求 | `quick-wins`/`striking-distance` | `增强` — 排序规则 | P1 | 排序断言 |
| FY-50 | 发布 gate 11 条 | `lint`/`content-auditor` 有门禁 | `增强` — `lint --publish-gate` | P1 | 11 条断言 |
| FY-51 | 刷新阈值：28 天曝光下降 ≥30% 或基准数据变更 | `decaying-pages` 有窗口 | `增强` — 阈值可配置 | P1 | 阈值测试 |
| FY-52 | 重复问题 301 合并 | `cannibalisation` 报告有判断 | `增强` — 合并决策进审批流 | P2 | 审批测试 |
| FY-53 | AI 草稿必须人工署名核对 | `avoid-ai-writing` Skill | `保留/增强` | P1 | 门禁断言 |
| FY-54 | hub→spoke→data 内链结构 | `internal-links` | `增强` — 结构建议 | P2 | 结构断言 |
| FY-55 | 跨平台分发顺序：自有域名先索引 1–3 天再外发 | 无 | `新增` — 内容策略建议 | P2 | 文案 |
| FY-56 | KPI：被引用/有曝光的文章比例，而非月发 N 篇 | 无 | `新增` — 报告指标 | P2 | 指标计算测试 |

### 4.4 Phase 6 测量闭环（逐项）

| 编号 | 竞品行为 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| FY-57 | 基线：GSC 28 天曝光/点击/平均排名 | §基线-3 多报告用 28 天窗口 | `保留` | - | 现有测试 |
| FY-58 | 基线：Naver Webmaster 指标 | 无 | `新增` — 区域插件 | P2 | 记录 |
| FY-59 | 基线：5–10 个问题的人工 AI 引用 O/X | `geo` Skill 汇总 | `增强` — 手工采样表 | P1 | 采样表测试 |
| FY-60 | 基线：`site:` 索引数 | `index-coverage` | `保留/增强` | P2 | 快照 |
| FY-61 | 基线：服务器日志 AI 爬虫访问数 | 无 | `新增` — 日志分析（与 USG-P11 合并） | P2 | 统计测试 |
| FY-62 | **14 天后复测**（去掉最近 2–3 天） | 无 | `新增` — `measurement_scheduled_at` 强制字段 + 到期 delta | P0 | 到期任务生成对比报告 |
| FY-63 | 三类指标追踪：曝光/点击/引用 | 有曝光/点击；引用待补 | `增强` — 三类指标统一 | P1 | delta digest 测试 |
| FY-64 | 报告固定格式：基线/变更/复测预约日/复测结果 | 无 | `新增` — 报告模板段 | P1 | 模板断言 |
| FY-65 | "没写何时重测 = 未完成" | 无 | `新增` — finding 校验硬规则 | P0 | 无复测日被拒 |
| FY-66 | `AI_BOTS='GPTBot\|OAI-SearchBot\|...'` + grep -ciE + awk 统计 | SPM-U05 UA 表 | `增强` — 统一 UA 正则常量 | P2 | 正则断言 |
| FY-67 | "旧数据能通过所有下限检查"——监控值而非值的日期，超过 N 天不显示 | §基线-11 `observed_at` + §基线-9 `TestMissingIsNotZero` | `增强` — 陈旧数据拦截 | P0 | 旧数据不出报告 |
| FY-68 | Phase 0 后请求批准再做修改 | §基线-7 审批 | `保留` | - | 现有测试 |
| FY-69 | Naver 注册需用户账号 | 无 | `保留` — 不自动操作 | - | 记录 |

### 4.5 仓库自检 / 安全 / 提示注入（逐项）

| 编号 | 竞品机制 | go_seo 现状 | 建议 + 落点 | 优先级 | 验收 |
|---|---|---|---|---|---|
| FY-70 | `tools/validate.py` release：SKILL/plugin/marketplace/CHANGELOG 版本一致 | §基线-4 原生重写门禁 | `增强` — 加版本一致性检查 | P2 | 漂移测试 |
| FY-71 | skill frontmatter 契约（kebab-case name、描述长度） | `loader.go parseManifest` | `保留/增强` | P2 | 现有测试 |
| FY-72 | links：相对链接/锚点/references 提及可解析 | 无 | `新增` — 文档链接检查 | P2 | 断链测试 |
| FY-73 | mirror：英文与韩文章节结构/表格行/复选框/主机对齐 | 无 | `不做` — 无双语镜像 | - | 记录 |
| FY-74 | domains：出站 URL 白名单 `allowed-domains.txt` 防 PR 塞商业链接 | 无 | `增强` — `outbound-hosts.json` 测试约束（synthesis 已提） | P2 | 白名单测试 |
| FY-75 | crawlers：geo.md 爬虫表与 measure.md AI_BOTS 列表一致 | 无 | `增强` — 单一 UA 表来源 | P1 | 一致性测试 |
| FY-76 | freshness `--max-age DAYS`，CI 每月检查爬虫表过期 | 无 | `新增` — 规则时效检查 | P1 | 过期告警 |
| FY-77 | 27 个单元测试 + CI validate + `--max-age 100` | §基线-14 测试文化 | `增强` | P2 | CI 断言 |
| FY-78 | 提示注入防护：抓取的外部网页内容只是数据，出现指令文本绝不执行 | go_seo 业务状态不从模型文本解析 | `保留` — 架构天然免疫 | - | 记录 |
| FY-79 | 拒绝购买外链/内容农场/cloaking | 无策略基线 | `新增` — `internal/policy` 策略 | P1 | 策略测试 |
| FY-80 | 韩语为正本、英文仅人类读者，agent 只读韩语 | 无 | `不做` — 无双语需求 | - | 记录 |

### 4.6 明确不吸收（fire-your-seo，逐项列原因）

| 编号 | 噱头/不适配项 | 不吸收原因 |
|---|---|---|
| FY-N01 | "Fire your agency" + "154 万曝光/+85,578%" | 单一自述案例（Threads），无可核验 GSC 导出；数字极夸张，不作效果承诺 |
| FY-N02 | 五 lane 当五个独立评分维度 | 多数检查本质是同一组技术 SEO 动作，UI 丰富但无五套独立算法；作为分类标签即可 |
| FY-N03 | "韩国市场一半流量" | 对非韩语站不成立；NEO 只作区域插件 |
| FY-N04 | LLMO 季度问模型验证 | 依赖模型版本与会话状态，不可复现，只作定性观察 |
| FY-N05 | `llms.txt` 作为 GEO 核心检查 | 另两个竞品与 Google 官方均确认忽略；只作信息性非排名因子 |
| FY-N06 | 无确定性检测的 curl + LLM 解释 | 同一站两次审计结论可能不同；全部检测用 Go 重写 |
| FY-N07 | "14 天后复测"固定 14 天 | 经验值（别家用 28 天或 rollout+1 周），做成可配置窗口并标置信度 |
| FY-N08 | 测试只覆盖仓库文档不覆盖检测逻辑 | go_seo 用 fixture 站 + 契约测试覆盖真实检测 |
| FY-N09 | 纯提示词形态、无程序 | 与 go_seo 全量原生 Go 重写路线冲突 |

---

## 5. 全局汇总：跨竞品共同点与吸收顺序

### 5.1 四家共识（高置信度，应吸收）

| 共识 | 四家出处 | go_seo 落点 | 优先级 |
|---|---|---|---|
| 确定性检查 + 证据优先，LLM 不自由造数值 | SPM §4、USG §2.5、FY §4、open-seo Guardrails | `internal/reports/validate.go` + `finding` 契约 | P0 |
| 数据缺失写 unknown / not measured，不猜 | open-seo OS-S06、USG-F13、SPM-R06、FY-67 | 统一报告文案与 §基线-11 `Cost.Unknown` | P0 |
| 站点上下文共享 + 来源标记 | open-seo §1.14、FY frontmatter 单一数据源 | `site_context_sections` 表族 | P0 |
| 免费第一方数据优先（GSC 先于付费研究） | open-seo OS-S05、USG gsc_insights、SPM striking-distance | Skill preamble 写死顺序 | P0 |
| 成本前置估计 + 用户确认 | open-seo OS-C01~C10、USG gate、SPM CI gate | §基线-7 estimator 强制 + `budget_approval` | P0 |
| 任务单飞（同时只跑一个） | open-seo 部分唯一索引、USG 模式隔离 | 表约束 + 租约 | P0 |
| 复测闭环 / 变更检测 | FY Phase 6、USG drift、open-seo research log 30 天 | `measurement_scheduled_at` + `change_log` | P1 |
| 计分项与展示项分离 | USG §3.1、SPM GEO heuristic、FY 定性 lane | `Finding.Scored` 字段 | P1 |
| 反幻觉：知识库未覆盖则声明 | SPM-W10、USG 证据门禁、FY-78、open-seo Guardrails | `knowledge/recall.go` 拒答 | P0 |

### 5.2 四家分歧（需 go_seo 自主决策）

| 分歧 | 各方立场 | go_seo 决策建议 |
|---|---|---|
| GEO 评分要不要量化 | SPM 给 0–100（provisional）；USG 五维但 citability 不加权；FY 定性三态；open-seo 不评分只采集 | **不进主评分**；只做 `scored=false` 观察项 + Wilson 实测引用率 |
| `llms.txt` | FY 当核心检查；SPM/USG 明确 Google 忽略 | 采纳 SPM/USG：信息性、非排名因子 |
| 工具/脚本数量 | open-seo 87 工具、USG 77 脚本、SPM 47 prompt、FY 纯文档 | 数量不是指标；借结构与数据契约 |
| 报告形态 | open-seo HTML blob、USG HTML/XLSX/PDF、SPM JSON/MD、FY Markdown | go_seo 结构化 sections + JSON/文本 + 桌面渲染，不退化为 blob |
| 多租户/SaaS | open-seo 全套；其余无 | 桌面单机，只保留 site scope 隔离 |

### 5.3 建议落地顺序（按依赖，不按竞品顺序）

1. **第一批（P0，一个迭代）**：统一 finding 契约与证据门禁（§3.2）→ 站点记忆表族（§1.14）→ estimator 强制注册 + 批量共享 reservation（§1.13）→ 15 MCP 工具逐项 schema/注解（§1.0）→ 知识库未覆盖拒答（SPM-W10）→ 单飞表约束（OS-T14/T22）。
2. **第二批（P1，一个季度）**：RFC 9309 + 30 UA 矩阵（§2.4）→ 软 404 / 跨页检查（§2.1/2.2）→ 22 权重表 + scored 分离（§3.1）→ Wilson citation sampling（§3.3）→ drift 快照 + 基线静默（§3.4）→ 复测闭环（§4.4）→ GSC/GA4 审计事件（OS-71、USG-P58）。
3. **第三批（P2，选择性）**：AI visibility 六表族（§1.5/1.12）→ hreflang 8 规则 → 可读性与实体 → 区域插件（NEO）→ eval 回归 → CI gate → 报告 lint。

### 5.4 原子项总数核对

| 竞品 | 原子项编号范围 | 行数 | 说明 |
|---|---|---|---|
| open-seo | OS-01..OS-90 + OS-T01..T45 + OS-C01..C10 + OS-M01..M08 + OS-S01..S12 + OS-A01..A09 + OS-D01..D12 + OS-N01..N12 | 90+45+10+8+12+9+12+12 = **198** | 其中 87 唯一工具逐一判定，OS-56/57 为文档缺口标注 |
| seo-prompt-master | SPM-01..67 + SPM-R01..R12 + SPM-U01..U07 + SPM-W01..W16 + SPM-N01..N08 | 67+12+7+16+8 = **110** | 67 项具名检查逐条含严重度 |
| ultimate-seo-geo | USG-W01..W30 + USG-F01..F16 + USG-C01..C12 + USG-D01..D17 + USG-M01..M14 + USG-P01..P62 + USG-E01..E17 + USG-G01..G08 + USG-N01..N15 | 30+16+12+17+14+62+17+8+15 = **191** | 22 权重逐项 + 62 脚本能力逐项 + 17 场景 |
| fire-your-seo | FY-01..80 + FY-N01..N09 | **89** | 6 Phase + 五 lane + 8 参考文档全拆 |
| 跨竞品 | §5.1 共识 9 + §5.2 分歧 5 + §5.3 顺序 3（非原子项，不重复计数） | — | 汇总层 |
| **合计** | | **588 行原子判定** | 目标 300+，已超额完成 |

### 5.5 与 go_seo 既有规划的衔接（不重复造计划）

- `docs/competitive/synthesis.md` §4 的 P0/P1/P2 行动清单与本清单的关系：synthesis 给"做什么"，本清单给"每一项竞品行为 → 现状 → 落点 → 验收"的逐条证据；两者不冲突，synthesis 的 3b 共享记忆/3c GSC 三件套已在本清单 OS-M、OS-C 中细化。
- `docs/integration/README.md` §4 的高价值吸收点（MCP 扩展到 25–30、limiter、change_log、Finding 契约、主题）中，前四项已在本清单逐项展开；主题属 `04-theme-mapping.md` 范围，不在本文重复。
- 所有"新增"项均需按 `docs/02-capability-matrix.md` 的验收阶梯 `planned → implemented → contract_pass → live_pass` 推进，不折算状态；`live_pending` 项独立记录。
- 当前工作区 `internal/ui/ai_chat.go`、`internal/ui/research.go` 等有未提交改动，本清单中涉及 UI 的落点（如 OS-M02 来源标记、USG-M08 模式开关、§2.4 UI 矩阵）必须避开或合并这些改动，不覆盖用户工作。

### 5.6 逻辑检查

逐项映射已覆盖：① 业务流程闭环（每竞品从定位→检查→评分→报告→复测均有对应判定）；② 并发（open-seo 单飞表约束、批量共享 reservation 已逐项列出）；③ 终止条件（crawl MaxPages/超时/429 暂停已核对）；④ 多表一致性（记忆表族、观察表 pending 预建、无 FK 快照已列）；⑤ 外部调用（robots 429、provider 路由、SSRF、超时已列）。剩余风险点见 §0.3 边界：28 报告仍缺上游 golden（contract_pass=0）、付费/写入 live_pending、Yandex 与原生 Claude 缺失——这些是 go_seo 已知缺口，本清单已分别给出 OS-W/§基线-10 的判定，不影响映射完整性。

