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
			title: "SEO 数据口径红线：禁止补 0、索引守恒、曝光与 UV 的唯一来源",
			text: `数据口径必须区分“真实 0”“未采集”“失败”：
- 没有证据时写“未采集”，禁止补 0、估算、沿用昨日或倒填历史。
- 只有接口明确返回数值 0 才能写 0。
- 全站收录的唯一汇总来源是 GSC 网页索引编制快照；sitemap 数量、单 URL Inspection、抓取结果只能做辅助证据。
- 索引守恒：indexed + not_indexed = total，且未收录原因合计必须等于 not_indexed；不守恒时只保留原始读数，不写快照。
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
			title: "内容质量与独立审核门禁",
			text: `内容生产门禁（可按项目调整）：
- 每篇 6–10 个疑问式 H2，首段直接回答核心问题。
- 内链按“覆盖”而非固定配额：正文提到的每个有活页面的实体至少链接一次；同一目标不重复堆链；产品/购买/对比页至少一条向上 pillar 与一条转化页链接。
- 新文章发布后要有 2–3 篇同簇旧文回链，否则容易成为孤儿页。
- 写作与审核角色分离；审核使用独立 rubric，默认总分门槛 90/100，并检查硬失败项。
- 审核结果绑定 draft 的 SHA-256 与字节数，避免审核后内容被替换。
- 事实与来源分层：Measured / User-provided / Estimated；不可得标 N/A，不能编造。
- 不设统一最低字数，不以关键词密度作为目标；先满足意图与信息增量。`,
		},
		{
			slug:  "geo-checks",
			title: "GEO / AI 搜索优化检查清单",
			text: `页面级 GEO 检查建议：
1. 首段 100 字内给出直接答案。
2. 关键结论带数字、单位与时间范围。
3. 引用官方或一手来源，并给出来源名称。
4. 保留有意义的原文引语，避免二次改写失真。
5. 段落可被独立理解，避免大量代词。
6. 表格与列表承载对比信息。
7. 标注内容更新时间与适用范围。
8. 不堆砌关键词或同义重复。
9. 提供竞品没有的独占事实、数据或经验。
10. 覆盖用户问题的 fan-out（子问题），每个子问题有对应段落。
证据标签：Measured、User-provided、Calculated、Estimated、Proxy、Simulated；估算值只用于优先级，不承诺排名或 AI 引用。`,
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
