// Package knowledgepack 内置从既有 SEO 工作区提炼的规范与检查清单。
// 这些条目写入本机记忆库，参与关键词召回；不包含任何站点凭据或原始数据。
package knowledgepack

import "mygo-seo/internal/memory"

// SourcePrefix 是内置知识条目的来源前缀。
const SourcePrefix = "seed:seo-playbook/"

// Entries 返回可重复写入的记忆条目；ID 固定，更新版本时覆盖正文。
func Entries() []memory.Entry {
	items := []struct {
		slug  string
		title string
		text  string
	}{
		{
			slug:  "site-audit-pipeline",
			title: "全站 SEO 体检流程（sitemap → URL 清单 → 页面事实 → 规则 → 索引映射）",
			text: `全站体检分五层，任何一层缺失都不能宣称“全站通过”：
1. Sitemap 发现：读取 sitemap_index.xml 或 robots.txt 中的 Sitemap，列出子图与 HTTP 状态。
2. URL 清单：递归解析 sitemapindex 与 urlset，只保留同站页面 URL；URL 清单只从 sitemap 读取，不请求页面。
3. 页面事实：逐 URL 抓取 status、final_url、TTFB、字节数、title、meta description、robots、canonical、H1/H2、JSON-LD 类型、lang、词数。
4. 规则判定：按阈值生成带严重度的问题与 top fixes。
5. 索引映射（可选）：用 GSC URL Inspection 对代表性或全量 URL 取 coverageState，和 sitemap 清单做差异。
限制：抓取证据不等于 Google 索引状态；有页数上限的体检不能得出全站零问题结论；sitemap 被 WAF 403 时保留错误证据，不用页面抓取冒充“清单完整”。`,
		},
		{
			slug:  "page-audit-thresholds",
			title: "页面体检硬阈值：title、description、H1、noindex、canonical、薄内容",
			text: `单页体检推荐阈值（只作为审阅规则，不是 Google 官方限制）：
- title 缺失：中；title 超过 60 字符或少于 30 字符：提示。
- meta description 缺失：中；不在 110–165 字符：提示。
- H1 数量不等于 1：问题（0 为中，多个为低）。
- robots meta 含 noindex：中，需确认是否有意。
- canonical 缺失或与最终 URL 不一致：中。
- 页面非 200：5xx/超时高，4xx 中；非 HTML 但出现在 sitemap：中。
- 词数少于 200：薄内容报告项，不直接判失败。
- 图片缺 alt、html 缺 lang、TTFB 超过 2000ms：低。
- 归一化后多个 URL 共用同一 title：中。
- 单页结论不支持全站推断；JS 注入的 JSON-LD 不能凭原始 HTML 判为“无结构化数据”。`,
		},
		{
			slug:  "data-contract",
			title: "SEO 数据口径红线：禁止补 0、周频收录与守恒容差、曝光与 UV 的唯一来源",
			text: `数据口径必须区分“真实 0”“未采集”“失败”：
- 没有证据时写“未采集”，禁止补 0、估算、沿用昨日或倒填历史。
- 只有接口明确返回数值 0 才能写 0。
- 全站收录的唯一汇总来源是 GSC 网页索引编制快照；sitemap 数量、单 URL Inspection、抓取结果只能做辅助证据。
- 收录快照采用周频采集 + 7 天保鲜期（freshness 标注 as_of_date / age_days / reused）；非采集日复用 7 天内最新快照并在报告中注明“数据截至 <report_updated_date>”。GA4/GSC 单日暴跌超 40% 或 Sitemap 异常时打破周频立即重采。
- 索引守恒：indexed + not_indexed = total；由于 GSC 未收录原因明细行在大站上偶有轻微差额，原因合计允许容差 max(5, 1% of not_indexed)，超限时保留原始读数且不写入正式快照。
- 曝光绩效使用 GSC daily 维度的全站总曝光，不用 query 行合计代替。
- UV 使用 GA4 daily.users（去重用户），不等于点击，也不等于会话。
- report_updated_date（报告更新时间）与 observed_at（采集时间）必须分开记录。
- GSC 通常延迟 2–3 天；不足两天的数据标为 provisional，不据此做日环比结论。
- GSC 点击与 GA4 会话本就不对齐，不能把差异当成错误。`,
		},
		{
			slug:  "url-inspection-boundaries",
			title: "URL Inspection / 收录的边界与配额纪律",
			text: `URL Inspection 是只读状态查询，不是“请求 Google 收录”：
- 普通文章不能使用 Google Indexing API，禁止用浏览器自动化提交收录。
- 结果字段包括 verdict、coverageState、robotsTxtState、indexingState、pageFetchState、lastCrawlTime、googleCanonical、userCanonical。
- URL 必须属于当前 Search Console 属性，否则是属性不匹配错误。
- 配额有限：先用索引覆盖/页面清单筛出代表性 URL，再花配额做 Inspection。
- 一个 URL 的 Inspection 不能代表全站收录率；全站覆盖必须另取汇总快照。
- 抓取成功、Google 已抓取、Google 已索引是三件不同的事。`,
		},
		{
			slug:  "sitemap-and-waf",
			title: "Sitemap 发现、排除规则与 WAF 403 处理",
			text: `Sitemap 清单建议：
- 优先显式 sitemap URL；为空时尝试 robots.txt 的 Sitemap 行，再试 /sitemap_index.xml 与 /sitemap.xml。
- 递归 sitemapindex，跳过图片/视频/新闻非页面条目；仅保留同站 http(s) 页面 URL，忽略 www 前缀差异。
- 常见需要排除的 URL 模式：add-to-cart、orderby、filter_、min_price、max_price、per_page、shop_view、stock_status、utm_、gclid、fbclid、?s=、/feed/。
- 去重后记录来源 sitemap 与 lastmod，便于后续对比。
- 根 sitemap 或子图返回 403 时，保留错误与 HTTP 状态；不要声称 URL 清单完整，也不要自动把“取清单”改成全站页面抓取。
- 被 WAF 拦截时先确认站点策略和 crawler 身份；User-Agent 可以伪造，不能仅凭 UA 要求放宽防火墙。
- 发现上限要显式记录；达到上限时标记 truncated，不把截断结果当全量。`,
		},
		{
			slug:  "crawl-diagnostics",
			title: "抓取诊断：失败不等于 404，慢并不等于不可用",
			text: `抓取结果判读：
- fetch_failed / 超时 / 连接被重置：先复测一次；复测仍失败才保留为不可达证据。
- 4xx 与 5xx 分开；5xx 可能瞬时，不能直接写“永久失效”。
- 301/302 记录跳转链与最终 URL；canonical 与最终 URL 不一致要单独标注。
- 响应慢阈值可用 TTFB 或总耗时 2000ms 作为提示线；不能用一次慢请求推断全站性能。
- 并发建议 2–8，慢站降低并发；遵守 robots 与 Crawl-delay。
- 静态抓取拿不到 JS 渲染后的内容；需要渲染证据时明确标记“未启用 JS 渲染”，不能把空 HTML 判成页面无内容。
- 成功的样本不能证明同一模板的其他 URL 也正常。`,
		},
		{
			slug:  "content-quality-gate",
			title: "内容质量与独立审核门禁（Schema v3 + 2026-12 Core Update）",
			text: `内容生产与审核门禁（Schema v3，用 9 项确定性 pass/fail 取代旧 90/100 整数打分）：
- 选题与意图：必须面向有真实检索需求（词库搜索量或 GSC 展现）的查询，且博客文体不蚕食已有产品/分类页；拒绝零需求目录凑数文与门页。
- 复杂问句与精准埋词：每篇 brief 明确 1 个主词、3–6 个副词/长尾/本地口语词、1 个复杂买家主问题 + 3–5 个 Query Fan-out 子问题；主词自然落在 SEO Title/H1/slug/首 100 词/Meta/至少 1 个核心 H2/主图 alt，副词自然分布在 H2/H3/表格/FAQ/锚文本，严禁机械堆词。
- 结构与可读性：按文体设计 5–8 个自然 H2（不强塞 10 个机械疑问式 H2），核心 H2 首 1–2 句采用 Answer-First 可直接抽取；首屏配备 .seo-summary-card 速览结论；单段不超过 120 词，禁止单节 4+ 连续 <p> 或跨标题 7+ 连续 <p> 文本墙；正文不含 <h1>。
- 事实与分层 TTL：所有实质断言可回溯到 brief 的 Claim Ledger；kb_tier1 动态法规 30 天、标准/品牌规格 365 天，kb_site 14 天，实时价格/库存 24 小时；正文禁止残留 (C1)/(S1) 内部标记；非 hands_on_tested 模式禁止伪造“we tested / our lab tests”亲测措辞。
- 内链与隔离：严格单站隔离，禁止引用 quarantine_do_not_cite URL；在售商品指南/对比文通过 .seo-product-card 连接到规范商品页并配品牌/分类 Hub 内链；新文上线后从同簇旧文回链 2–3 条。
- 角色分离与绑定：写作与审核必须为不同角色，审核结果绑定正文与渲染结果的 SHA-256 及策略摘要。`,
		},
		{
			slug:  "geo-checks",
			title: "GEO / Google 生成式 AI 搜索官方基准与控制矩阵",
			text: `基于 Google Search Central 官方文档（AI Features & Gen-AI Controls）：
1. 核心机制：AI Overviews 与 AI Mode 构建在 Google 核心搜索排名系统之上，依赖查询时 RAG（建立事实依据，区别于模型预训练）与 Query Fan-out（并发扇出子问题）。
2. 官方最佳实践：提供非同质化、一手数据与独特信息增量；一页完整回答复杂多步问题及其 3–5 个 Fan-out 子问题（严禁为每个扇出词铺薄门页，会被判 Scaled Content Abuse）；配高质量图文、清晰语义 HTML 与干净的电商/商家 Feed。
3. 官方辟谣 5 类无效 GEO 技巧：Google 搜索不使用 llms.txt 作为排名/引用信号；无需为 AI 刻意切碎段落（按人类可读性排版即可）；无需扭曲语感专门“为 AI 改写”；买/刷全网虚假品牌提及会被反垃圾过滤；无需特殊 AI 专用 schema.org（保持标准 Article/Product/BreadcrumbList/Organization/可见 FAQPage 即可）。
4. 6 场景技术控制矩阵：Search Console 生成式 AI 控制管 AI Overviews/AI Mode/Discover AI；robots.txt 的 Google-Extended 管模型训练与非搜索 AI 产品（如 Gemini 应用）；GoogleOther 管非搜索研发抓取；data-nosnippet / nosnippet / max-snippet 管页面或段落级摘录与 AI 直接输入；noindex 同时移出核心搜索与 AI 答案。
5. Agentic Web 就绪：浏览器 AI 智能体依赖视觉渲染、DOM 结构与无障碍树，WCAG 对比度、清晰标题层级与语义标签直接提升智能体可用性。`,
		},
		{
			slug:  "google-search-essentials",
			title: "Google Search Essentials、6 条反垃圾红线与 9 大官方辟谣",
			text: `Google Search Essentials 三大支柱与红线：
1. 技术底线：目标 URL 返回 HTTP 200，不被 robots.txt 或误配 noindex 阻挡，不阻挡渲染必需的 CSS/JS；优先用 301 与自引用 canonical 去重；使用可读短路径与按更新频率分组的目录结构。
2. 6 条 Spam Policies 硬红线：Scaled Content Abuse（批量薄文/为每个 Fan-out 词铺门页）、Doorway Abuse（仅替换地名/词序的近重复页）、Keyword Stuffing（堆砌关键词）、Hidden Text / Cloaking（隐形文字或对 Googlebot 与用户展示不同主内容）、Link Spam（操纵外链或漏标 sponsored/ugc/nofollow）、Site Reputation Abuse（偏离主业借域名权重发推广文）。
3. 官方明确无需纠结的 9 大 SEO 误区：meta keywords 完全无效；堆词有害；域名/路径精确匹配词对排名直接影响微弱；不存在理想字数上下限；子域名与子目录按业务便利选；不必迷信 PageRank；自有站重复内容不触发人工惩罚（仅浪费抓取预算）；顺序标题层级利于无障碍而非排名硬惩罚；E-E-A-T 是概念框架而非单一直接排名因子。
4. December 2026 Core Update 对齐：聚焦更长更复杂的查询与个性化，核心应对是用单篇深度页完整解决多维问题 + 精准自然埋词，并在 GSC 中跟踪 >= 5 词的复杂长问句表现。`,
		},
		{
			slug:  "m3-visual-hygiene",
			title: "Material Design 3 排版与色彩无障碍规范 + PageSpeed 口径",
			text: `WordPress 适配版 M3 视觉卫生与 PageSpeed 验证口径：
1. 字体零额外请求与零 CLS：正文与组件一律 font-family: inherit 继承宿主主题字体，严禁在文章 HTML 中注入 Google Fonts <link> 或 @import，避免破坏 LCP/CLS。
2. 语义字阶与标题层级：正文仅使用 <h2> -> <h3> 严格递减（不跳级、不含 <h1>）；正文 <p>/<li> 基准 >= 16px、行高 1.55–1.65，单段 <= 85 词（硬上限 120 词）。
3. WCAG AA/AAA 中性色角色：表面白 #ffffff、浅卡片容器 #f8fafc（.seo-summary-card/.seo-product-card/.seo-split-grid）、表头/徽章 #f1f5f9/#e2e8f0、边框 #cbd5e1/#e2e8f0、主文字 #0f172a（AAA）、次文字 #334155（AAA，小字禁用 #64748b/#94a3b8）、安全链接蓝 #005fcc/#1d4ed8（>= 6:1）、提示块 #fffbeb + #b45309。
4. PageSpeed 量化验收：严格区分 CrUX 28 天实测 CWV（LCP <= 2500ms、INP <= 200ms、CLS <= 0.1，辅助 FCP/TTFB）与 Lighthouse 实验室数据（TBT 作为 INP 主线程代理，TTI 已属 legacy 诊断项而非 CWV）；移动端与桌面端分开汇报，并用 color-contrast、heading-order、image-alt、link-name、tap-targets、font-display 验收视觉与无障碍质量。`,
		},
		{
			slug:  "internal-links",
			title: "内链审计：孤儿页、入链矩阵与锚文本",
			text: `内链诊断顺序：
1. 从 sitemap 页面清单中识别文章/产品/分类页。
2. 只解析正文内容区的链接（article/main），排除导航、页脚、侧栏，避免虚高入链。
3. 统计每个目标页的正文入链数；0 入链为孤儿页，少于 10 条入链需重点检查。
4. 检查锚文本是否描述目标，避免全站统一“点击这里”。
5. 检查正文提到的品牌、型号、分类是否有活页面却未链接。
6. 检查失效链接、重定向链与 nofollow 误用。
建议评分可综合语义相似度、内容缺口、商业价值与惩罚项，但只能作为优先级建议，不是排名承诺。
新内容上线后从同簇旧文补 2–3 条正文内链，并记录修改的源 URL。`,
		},
		{
			slug:  "site-onboarding",
			title: "新站接入与基线体检清单",
			text: `新站接入至少完成：
- 确认唯一目标域名、市场、语言、品牌词与非品牌词边界。
- 验证 GSC 属性权限与 GA4 属性；记录绑定关系，不把凭据写进仓库。
- 读取 robots.txt、sitemap、llms.txt、favicon，检查 http→https 与 www→apex 跳转。
- 用随机不存在路径确认 404 行为，避免软 404。
- 从 sitemap 取 URL 清单，做一次页面事实基线：状态、title、description、canonical、H1、noindex、词数、结构化数据类型。
- 抽样检查首页、分类页、产品页、文章页、法务页；结论按模板页分组，不把单页问题扩大成全站。
- 保存基线 JSON 与 Markdown；后续体检使用同一 URL 清单与同一阈值，才能比较。
- 未授权的数据源标记为未采集，不显示为 0。`,
		},
		{
			slug:  "change-audit",
			title: "远程写入与变更审计：旧值、新值、读回、回滚",
			text: `任何远程 SEO 写入（标题、描述、canonical、内链、发布、sitemap 提交）都应具备：
- 明确范围：站点、对象 ID、完整 URL、字段/动作、参数。
- 写前读取旧值并保存。
- 只修改获批字段，不做顺手重构。
- 写入后重新读取，比对实际结果，不能只相信写入接口的成功响应。
- 记录验证状态与回滚值；失败或部分成功要保留现场。
- 状态流转：建议中 → 已批准 → 已执行 → 已验证；异常时标记已回滚。
- 报告只展示结构化差异与证据，不把模型生成文本当作批准依据。`,
		},
		{
			slug:  "reporting-cadence",
			title: "SEO 周报/月报与内容衰退口径",
			text: `趋势报告建议：
- 默认 28 天对比前 28 天；周报可使用“周一至周五对齐窗口”加“全周原始窗口”双口径。
- GSC 数据有 2–3 天延迟；期间数据标 provisional，不参与确定性结论。
- 内容衰退：展现下滑 ≥15%，或展现稳定时 CTR 下滑 ≥15%，且旧窗口展现 ≥50，才进入复审队列。
- 单日占整个窗口 ≥40% 时标记尖峰，并同时检查前后窗口，避免把一次性事件当趋势。
- 站点健康分只能基于当前可用信号做相对评分，不是 Google 官方指标。
- 缺少 GA4、索引快照或页面清单时，报告完整性必须降级，不能显示全通过。
- 报告里的每个结论至少对应一条可追溯证据（查询/页面/时间范围/来源）。`,
		},
		{
			slug:  "pitfalls",
			title: "SEO 体检常见假阳性与假阴性",
			text: `常见误判：
- 把接口失败、限流、超时或权限不足写成 0。
- 把 sitemap 被 WAF 403 当成“没有 URL”。
- 把单 URL Inspection 的 FAIL 当成全站未收录，或把 PASS 当成已获得排名。
- 用 query 行合计代替全站曝光；用 GSC 点击解释 GA4 会话。
- 只看原始 HTML 就断定缺少 JS 注入的 schema。
- 把 301 后的最终页面问题记在原 URL 上，导致修复对象错误。
- 把多个模板的抽样问题扩大为全站问题，或把成功样本当成全站通过。
- 只凭一次慢请求判断性能，只凭 User-Agent 判断爬虫身份。
- 缓存/CDN 未刷新时读回旧值，误以为写入失败；写入验证要带 cache-bust 或明确缓存状态。
- 破坏性变更没有保存旧值和回滚值。`,
		},
	}
	out := make([]memory.Entry, 0, len(items))
	for _, item := range items {
		out = append(out, memory.Entry{
			ID:     "seed-seo-playbook-" + item.slug,
			Kind:   "reference",
			Title:  item.title,
			Text:   item.text,
			Source: SourcePrefix + item.slug,
		})
	}
	return out
}
