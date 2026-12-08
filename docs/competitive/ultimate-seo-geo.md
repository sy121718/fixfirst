# 竞品技术分析：mykpono/ultimate-seo-geo

> 调研时间：2026-11-29 · 仓库状态：main 分支，版本 1.23.0（SKILL.md 标注 2026-11-25），107 stars / 21 forks，MIT，最近推送 2026-11-29（当天仍有更新）。
> 调研方式：GitHub API 文件树（423 个 blob）+ `curl` 下载 tarball 到 `/tmp/usg-full`，全部结论基于源文件原文。README 宣称 66 个脚本，实际 `/tmp/usg-full/scripts/` 有 **77 个 .py**（plugin 镜像中 70 个，差 7 个为仓库级 CI 工具）。
> 目标读者：go_seo（Go + SQLite + 内置 UI，GSC 分析/SEO 报告）的架构规划者。本文只做分析，不修改项目代码。

## 1. 产品定位与一句话结论

这是三者中**功能面最宽、脚本最多、报告工程最重**的项目：一个 LLM 无关（AGENTS.md 标准）的 SEO + GEO agent，打包 26 个流程章节、约 40 篇主题参考、70+ 个 Python 诊断脚本、打分式 Health Score、HTML/XLSX/PDF 报告模板、GitHub Action、17 个 eval 场景 / 74 条断言。它的核心卖点是"给一个 URL 就返回带证据的评分发现 + 可执行修复"，且刻意做了大量**反幻觉 guardrail**（证据门禁、高风险改动确认、finding 格式契约、报告 lint、eval 回归）。

对 go_seo 的价值：**评分权重表、finding 证据契约、GSC/GA4 分层接入、drift 监控、citation sampling 统计方法值得借鉴**；但 77 个脚本中有大量启发式评分与"营销化 GEO 数字"，且体积/复杂度极高，不适合整体照搬。

## 2. 功能清单

### 2.1 三种模式与两条上下文

- **Mode 1 Audit**：抓取站点、跑检查、产出 0–100 SEO Health Score + 按严重度排序的 findings。
- **Mode 2 Plan**：把 findings 转成四阶段路线图（Foundation / Expansion / Scale / Authority），按依赖拓扑排序，每项含 owner action / expected outcome / effort / Blocked By / Unblocks。
- **Mode 3 Execute**：产出真实修复（JSON-LD、meta 重写、重定向映射、robots.txt 等）并验证；`Auto`（安全可直接输出）→ `Assisted`（High-Risk gate 需用户确认：robots.txt、canonical、重定向图、noindex、hreflang、批量模板）→ `Human`/`Decision`（需用户事实）。
- **上下文模式**：Internal Mode（自有站点，允许完整打分与 Execute）vs **Competitive Mode**（外部站点，仅表层抓取 ≤20 页、**禁止 /100 分数**、禁 Execute、全部标注 "External Observation Only"）。这是三者中唯一显式区分"我的站/竞品站"的设计。
- **Quick check**：`generate_report.py URL --quick` 只跑首页 13 项，README 特意强调"这不是 Health Score，不得当分数汇报"。

### 2.2 覆盖模块（README 列 25 个 SEO 模块 + GEO/AEO）

技术 SEO（CWV LCP/INP/CLS、抓取性、索引性、JS 渲染、安全头、移动优先）；on-page（title/meta/H1/URL/canonical）；内容与 E-E-A-T（质量评分、作者资质、可读性、薄内容、裁剪刷新）；Schema（所有活跃 Schema.org 类型，弃用感知：HowTo / SpecialAnnouncement 已移除）；关键词与内容策略（topic cluster、TOFU/MOFU/BOFU、brief）；链接（内链、孤儿页、锚文本、外链质量层级）；本地 SEO（GBP、NAP、评论、LocalBusiness schema）；Maps Intelligence（geo-grid 排名、GBP 完整度、评论情报、竞品半径）；国际 SEO（8 条 hreflang 规则 + 双向返回标签）；程序化 SEO（规模化质量门）；电商（Product/Offer/MerchantReturnPolicy/OfferShippingDetails、faceted nav、EU 合规）；站点迁移（前/中/后清单、重定向图、Change of Address）；SEO Drift 监控（基线快照、17 条对比规则、3 级严重度、历史）；语义主题聚类（SERP 重叠、hub-and-spoke、内链矩阵）；分析与报告（GA4/GSC、流量下降诊断、CTR 基准、Google API Tier 0–2）。

GEO/AEO：Google AI Overviews / AI Mode、ChatGPT Search、Perplexity、Bing Copilot；citability 评分（**134–167 词回答块、首 60 词给答案**）；品牌提及策略（YouTube/Reddit/Wikipedia/LinkedIn 相关性数据、Wikidata 实体）；AI 爬虫按角色分类（搜索：OAI-SearchBot / Claude-SearchBot / PerplexityBot；用户 fetch；训练：GPTBot / ClaudeBot）；llms.txt 模板；**RSL 1.0 机器可读 AI 授权（2025-12 标准）**。

### 2.3 脚本清单（`references/audit-script-matrix.md`，按用途归组）

**编排与报告**：`generate_report.py`（233 KB，聚合所有检查，输出 HTML/XLSX/PDF、`--quick`、`--json`、`--digest`、`--previous` 增量、`--fail-under`、`--fail-on`、`--polite`）、`brief.py`（任何脚本输出的短视图，列表截到 8 项）、`render_report.py`（65 KB，报告渲染）、`report_lint.py`（27 KB，报告契约校验）、`report_data_lint.py`、`finding_verifier.py`（跨脚本去重）、`score_eval_transcript.py`（eval 回归）。

**技术**：`robots_checker.py`、`ai_bot_access.py`（以浏览器与各 AI crawler UA 分别请求，探测 CDN/WAF 拦截）、`ai_bot_logs.py --verify-ips`（用公开 IP 段核验日志中的真实爬虫）、`security_headers.py`（HSTS/CSP/X-Frame-Options 加权）、`social_meta.py`、`redirect_checker.py`（整链/环/HTTP 混合）、`pagespeed.py`（PSI API）、`crux_history.py`（CrUX History API，Tier 0）、`indexnow_checker.py`（完整 key 校验 + ping / `--probe` 无 key）、`fetch_page.py`、`parse_html.py`、`meta_lengths_checker.py`、`url_safety.py`（SSRF 防护）、`crawl_adapter.py`（urllib / Firecrawl / Playwright 可插拔）、`site_mapper.py`、`site_graph.py`（一次抓取复用：sitemap+lastmod、BFS 链接图、链接按 header/nav/footer/breadcrumb/aside/main 分区、明确 `crawl.complete` / `sitemap.complete` 判定）。

**索引与结构**：`sitemap_checker.py`（40 KB，discovery / `--lastmod` 可信度 / `--structure` / `--reconcile site_graph.json`）、`canonical_checker.py`（29 KB，单页 / `--crawl` 全站 + 替代页检测）、`hreflang_checker.py`（8 条规则）、`duplicate_content.py`、`internal_links.py`、`broken_links.py`、`site_architecture.py`、`navigation_checker.py`、`page_type_classifier.py`、`programmatic_seo_auditor.py`、`index_coverage_diff.py`（两份 GSC 导出按周对比：变动的索引原因、技术/质量/发现分类、给出一条待查原因）。

**内容与 GEO**：`content_quality.py`、`article_seo.py`、`readability.py`（Flesch-Kincaid）、`content_brief.py`、`topic_cluster.py`（SERP-overlap CSV）、`ecommerce_schema.py`、`local_signals_checker.py`、`maps_checker.py`、`citability_checker.py`（散文墙 >350 词、段落 >120 词、标题大纲、前 60 词是否有 lead；分数**只展示不加权**）、`entity_checker.py`（Wikidata/Wikipedia/sameAs）、`llms_txt_checker.py`（`--check-sitemap`）、`preferred_sources_checker.py`（发布商 preferred sources opt-in）、`hidden_instructions.py`（CSS 隐藏文本、注释、属性、不可见 Unicode 中的 AI 指令；命中为 Critical，**只展示不加权**）、`citation_sampling.py`（36 KB）、`gsc_ai_import.py`（手工 CSV 导入 GSC 生成式 AI 曝光）。

**GSC/GA4（按 API Tier 分级）**：`google_api_tier.py`（检测可用凭据 Tier 0–2）、`google_auth.py`（一次浏览器登录、只读 token，各副本共享）、`gsc_query.py`（Search Analytics，`--dimension page` 合并 `#fragment`）、`gsc_export.py`（OAuth + URL Inspection）、`gsc_insights.py`（67 KB：striking distance、低于自身 CTR 曲线、内容蚕食、衰减、serve map，`--save-rows`/`--replay` 可离线复盘）、`ga4_report.py`（自然流量与 AI 助手引荐）、`ga4_audit.py`（转化事件审计：测试主机、突发、重复触发、tracking steps、`(not set)` 落地页）、`conversion_reconcile.py`（GA4 事件 vs CRM 去重人数双标尺）、`link_profile.py`、`link_opportunities.py`（提到目标主题却未链接的页面，给出句子与建议锚文本）、`backlink_analyzer.py`（7 段报告，CSV/API 数据）。

### 2.4 评分与健康分（`generate_report.py` 的 `CHECK_WEIGHTS`）

22 个加权项（代码内为唯一真源，文档由测试 `tests/test_health_score_contract.py` 守住一致）：
security 8、social 5、robots 4、**ai_search_access 8**、broken_links 10、internal_links 8、redirects 3、**pagespeed 13**、onpage 10、readability 8、entity 5、link_profile 7、hreflang 5、duplicate_content 5、content_quality 6、programmatic_seo 4、schema_validation 5、image_seo 3、canonical 7、sitemap 3、local_signals 3、indexnow_probe 2（合计 100）。

刻意**不加权**的展示项（代码注释给出理由）：`ai_bot_access`（爬虫被拦已单独计为 finding）、`hidden_instructions`（短语匹配会误伤）、`citability`（代理指标，首页/hub 不适用）、`llms_txt`（**Google 2026-06 确认忽略 llms.txt，故永远不进权重**）。`hreflang` / `programmatic_seo` 在无该特征时权重跳过（按剩余项归一）；无站点且不足 5 个可测加权项时明确输出 "not scored" 而非造一个分数。

子分数多为可解释的线性公式，例如：robots = 80 + 20×有 sitemap − 每挡一个搜索引擎 20；broken_links = `max(0, 100 - (broken+soft404)/total × 300)`；hreflang = `100 - critical×30 - high×15 - medium×5`；link_profile = 70 ± 每页内链数档位 − min(30, 孤儿页×5) − min(20, 死胡同×3)。

### 2.5 GEO 评分与证据纪律

`references/procedures/03-geo-ai-search.md` 定义 GEO 五维：Citability 25%（首 40–60 词直答、134–167 词自足块）、Structural Readability 20%、Authority & Brand Signals 20%、Technical Accessibility 20%、Multi-Modal 15%。GEO Quick Check 为 5 个 yes/no（AI 爬虫是否放行 / 前 60 词是否答题 / 正文是否在 raw HTML / 是否有具名作者与日期 / 品牌事实是否有可抓取官方页）。

**citation_sampling.py 是三者中唯一有统计方法的工具**：用户手工在 CSV 中记录 `date, engine, prompt, run, cited, mentioned, cited_domains, answer`；同一 prompt × 引擎至少 5 次独立会话；输出 **95% Wilson 置信区间**——下界 >50% = "most runs cited"，上界 <30% = "rarely/never"，中间 = "inconsistent（需加跑次）"，<5 次 = "too few runs"；两个区间重叠即"无已证明差异"。并可配合 `brand-facts-example.json` 检查 AI 回答中品牌事实是否被说错（成立年份、总部、创始人、分场景价格、评分），要求"答案必须与品牌名同句且紧跟关键词"，代词指代不算，括号中的他品牌数字不算。

**finding 格式契约**（全局 guardrail）：每条 finding 必含 Finding / Evidence / Impact / Fix / Confidence（Confirmed / Likely / Hypothesis）/ Falsifiability（什么能证伪）/ Leading Indicator（修复后监控什么）；Critical/High 还要 First-Principle Observation 与 Dependency。证据门禁表规定：没有跑 `pagespeed.py` 就不能写 CWV 数值、没有 GSC/GA4 数据就不能写流量数字、没有跑脚本就不能声称 schema 错误；数据缺失时写 `[metric] not measured — run [script]`。

### 2.6 架构与跨平台

- 三层渐进披露：Layer 1 `AGENTS.md`（32 KB，卡在 Codex 默认 `project_doc_max_bytes` 以内，有测试守住；README 明确警告超限会**静默截断** §§22–25）；Layer 2 `SKILL.md`（路由壳）+ `references/procedures/01`–`26` + 主题 references + scripts。
- 平台：Codex / Gemini CLI / Copilot / Windsurf / Cline / Aider / Devin 读 `AGENTS.md`；Claude Code 走 plugin marketplace（根目录 `.claude-plugin/marketplace.json` 目录 + `plugins/ultimate-seo-geo/.claude-plugin/plugin.json` 清单，README 专门解释两个目录不能合并）；ChatGPT Custom GPT 走 `chatgpt/instructions.txt`（<8K 字符）+ 知识文件上传，无脚本执行能力。
- 并行审计：`agents/PARALLEL-AUDIT.md` 定义 6 个 subagent 分片（seo-technical / seo-content / seo-schema / seo-geo / seo-performance / seo-links），工作流为 `site_mapper.py` → 并行 workers → 合并 JSON → `finding_verifier.py` → 报告；**只有 `generate_report.py` 能算 /100**，纯并行审计写 "not scored"。
- GitHub Action：`action.yml` composite，输入 url / fail-under / fail-on / inconclusive(warn|fail) / quick / polite / delay / previous / report / annotations / output-dir；输出 score / result / summary-path / digest-path / report-path / exit-code（0 pass、1 fail、3 inconclusive）。示例 `examples/github-actions/seo-gate.yml`（PR 卡口）与 `seo-monitor.yml`（每周审计 + 与上周对比 + 失败开 issue）。
- Eval：`evals/evals.json` **17 场景 / 74 条断言**，`evals/fixtures/eval*_pass.txt` 为 golden transcript；`score_eval_transcript.py --all-fixtures` 回归。README 给出基准对比：带 skill 100% 通过率 vs 不带 87%，平均耗时 103s vs 54s，token 83K vs 64K——诚实标明代价（+49s、+19K token）。

## 3. 技术栈与依赖

- Python 3.8+；核心依赖仅 `requests>=2.28,<3` 与 `beautifulsoup4>=4.12,<5`（`requirements.txt`）；可选 `openpyxl`（xlsx）、`weasyprint`（PDF，需系统 Cairo/Pango）。
- GSC/GA4 另需 `requirements-gsc.txt`：`google-auth`、`google-auth-oauthlib`、`google-api-python-client`、`google-analytics-data`；通过 `google_auth.py login` 一次浏览器登录，token 全副本共享。Tier 0 = 无凭据（仅 CrUX 等公开 API），Tier 1 = GSC，Tier 2 = GA4。
- 可选扩展 MCP：Firecrawl（JS 渲染/大规模）、DataForSEO（SERP/竞品数据），各有 `extensions/*/extension.json` 与 Claude/Cursor/generic 安装脚本。
- `url_safety.py` 做出站 URL 校验防 SSRF；`render_page.py` 用 Playwright 渲染 JS 站点。
- 报告模板 `references/report-template/` 含 `components.html`（33 KB）、`report.css`、`print.css` 与契约文档；`render_report.py` 65 KB 负责拼装。

## 4. 数据来源与证据等级

| 类别 | 证据 | 评价 |
|---|---|---|
| 官方规则 | GEO 章节明确引用 Google 2026-11-25 的 ai-optimization-guide，并写"若第三方说法冲突，以官方页面为准"；记录 FAQ 富结果 2026-05-07 撤回、HowTo 弃用、llms.txt 被忽略、RSL 1.0 | 高，且比 fire-your-seo-agency 更准确 |
| 第三方行业数据 | 2.5B+ AI Overviews 用户、ChatGPT 900M WAU、Perplexity 500M+ 查询/月、AI 引荐会话 +527%、"44.2% 引用来自前 30% 内容"、"134–167 词最优块"、"引用前 10 页占比 76%→38%"、Ahrefs 1500 万 fan-out 查询分析 | 中低：多来自 Ahrefs/SparkToro 等二手摘要，无统一取证；具体百分比不应写入 go_seo 的硬性评分 |
| 一手检测 | 77 个脚本、fixture 与 eval、CI 门禁、ip 核验的日志分析 | 高（可运行、可核验） |
| 评分 | 22 权重 + 线性子公式，文档/测试对齐 | 中：公式可解释但阈值仍是作者设定 |
| 效果宣称 | "100% vs 87% 通过率" 是 eval 集上的通过率，不是线上流量效果 | 措辞容易误读，需注明是基准测试通过率 |

## 5. 值得 go_seo 借鉴的模式（具体映射）

| 上游模式 | go_seo 映射建议 |
|---|---|
| 22 项 `CHECK_WEIGHTS` + 可解释子公式 + 文档/代码一致性测试 | `internal/reports/scoring.go`：把权重集中为唯一常量表，配 Go 单测校验文档/UI 展示与代码一致（go_seo 已有契约验收文化，契合） |
| "展示但不加权"的类别纪律（llms.txt、citability、hidden instructions） | go_seo 报告的 `evidence/findings/caveats/provenance` 中增加 `scored: bool`，让 UI 明确区分"计分项/仅展示项"，避免把启发式当分数 |
| finding 七字段契约 + 证据门禁 | 扩展 `internal/contracts` 的 finding 结构，增加 `Confidence` / `Falsifiability` / `LeadingIndicator`；`internal/reports/validate.go` 做必填校验；LLM 生成内容无脚本证据时禁止写数值 |
| Internal / Competitive Mode 区分 | go_seo 做竞品分析时强制 "external observation only"、不给 Health Score、禁 Execute——可直接作为 UI 的权限/模式开关与报告的 `mode` 字段 |
| High-Risk execute gate（robots/canonical/redirect/noindex/hreflang 需确认） | 复用 go_seo 已有的审批/策略模块（`internal/policy`、`internal/agent`），把改动分级为 Auto/Assisted/Human，桌面端弹确认 |
| `generate_report.py --previous` 的周/月增量对比 | `internal/reports/weekly.go` / `monitoring.go` 已有基础；加 baseline 快照表（SQLite），输出 delta digest（分数变化 + 新增/消失 findings） |
| `drift_monitor.py`（17 规则基线/对比/历史） | 新增 `internal/reports/drift.go`：抓取结果做规范化哈希快照，17 类变更规则（可先实现 5–6 类高价值：title/meta/canonical/robots/sitemap/H1），3 级严重度，写入 SQLite 历史 |
| `citation_sampling.py` 的 Wilson 区间方法 | 新增 `internal/reports/citation-sampling.go`：CSV（prompt/engine/run/cited）→ 引用率 + 95% 区间 + "证据不足/不稳定/多数引用"判定；与 go_seo 已有 GSC 数据结合形成 AI 可见性报告，替代任何"估计引用率"的拍脑袋数字 |
| `gsc_insights.py` 的 striking distance / CTR 曲线 / 蚕食 / 衰减 | `internal/reports/opportunities.go`、`striking-distance` 命令已有同类方向；可对照其算法（页面自身 CTR 曲线作为基准而非行业均值）改进 |
| `index_coverage_diff.py` 两份 GSC 导出按周对比 | go_seo 有 `index-coverage` 命令；加"变更原因分类 + 一条待查原因"的输出结构，便于 UI 呈现 |
| `site_graph.py` 一次抓取多报告复用 + `crawl.complete` 判定 | `internal/crawl` 增加图快照持久化到 SQLite；所有报告共享同一份图，明确标注覆盖是否完整；不完整时不得给全站结论 |
| `brief.py` 截断输出 + 读 digest 不读 JSON | go_seo CLI/UI 的"摘要优先"交互：stdout 给 3–6 KB digest，详情按 finding ID 查；避免 30–50 KB JSON 直接塞进 LLM 上下文 |
| eval 回归（17 场景/74 断言）+ golden transcript | go_seo 已有契约测试；可为 agent 输出建立 fixture 文本 + 断言式回归，防止改 prompt 后报告格式退化 |
| RSL 1.0 / preferred sources / hidden instructions | 作为"新兴信号"放进 `internal/reports/ai_search.go` 的观察项（明确非排名因子），不进主评分 |

## 6. 营销噱头与不可靠之处

1. **GEO 的精确数字最可疑**：`134–167 词自足块`、`44.2% 引用来自前 30%`、`多模态内容占被引用来源 78%`、`"重组结构可 2× 引用率"`、`AI Mode 与 AOverviews 仅 13.7% URL 重叠`——都来自二手行业文章，样本与口径不明；且同一仓库的 Google 官方章节说"Google 明确表示不需要分块、不需要理想篇幅"，两者自相矛盾。go_seo 只能把它们当**内容可读性建议**，绝不能做成评分项或宣传指标。
2. **"The definitive SEO and GEO agent"** 是营销措辞；实际 GEO 评分完全靠结构启发式，`citability_checker.py` 的分数甚至被代码刻意排除在总分外——作者自己也不信它能当硬指标。
3. **品牌提及策略的"相关性数据"**（YouTube/Reddit/Wikipedia/LinkedIn 与引用相关）不能证明因果，且 ChatGPT 2026 年 Reddit/Wikipedia 引用下降的数据又被同文档引用，说明趋势不稳定。
4. **77 个脚本的规模本身就是负担**：README 承认 `AGENTS.md` 逼近 Codex 32 KiB 截断边界、插件缓存不自动更新、marketplace 有两个 `.claude-plugin/` 目录易踩坑；维护成本极高（CHANGELOG 221 KB、单个 `generate_report.py` 233 KB）。go_seo 不应追求脚本数量对齐，而应聚焦与 GSC/SQLite/UI 强相关的子集。
5. **`generate_report.py --quick` 的 13 项分数**被反复警告"不是 Health Score"，但 README 示例又展示了 58/100 这样的数字——用户仍容易误读。go_seo 若做"快速体检"，应直接标"检查通过率"而非"分数"。
6. **AI 日志/UA 检测的固有限制**：`ai_bot_access.py` 无法用厂商真实 IP，只能报"疑似拦截"；`hidden_instructions.py` 是短语匹配，会误伤——项目已诚实标注（不计分），借鉴时保持同样的克制。
7. **"with skill 100% pass"** 只是在自建 eval 集上、用 golden transcript 定义的通过率，不能外推为"审计准确率 100%"。

## 7. 总体评价

这是"重度工程化 + 强证据纪律"的参照物：最适合借鉴的是**评分可解释性、finding 证据契约、模式隔离、GSC/GA4 分层、drift/citation sampling 的统计方法**。不适合借鉴的是**GEO 伪精确数字、脚本军备竞赛、以及把 LLM 生成文本当成可验证数据**。对 go_seo 而言，优先移植顺序建议：① finding 契约与证据门禁 → ② 权重表与展示/计分分离 → ③ citation sampling 与 CTR 曲线 → ④ drift 快照 → ⑤ 报告 lint/eval 回归。GEO 的结构性建议（首段直答、自足段落、原创数据）作为内容建议保留，但不进自动评分。
