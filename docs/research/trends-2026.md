# 2025—2026 SEO / GEO 趋势研判：哪些值得做，哪些是泡沫

> 研究日期：2026-11-30（首轮 2026-11-29，本轮重新执行并补齐落盘）。性质：**趋势研究，不含代码改动，不提交 git**。
> 对照基线：`/home/sky/project/go/go_seo/docs/integration/ACCEPTANCE.md`（基准提交 `34d1e85`）。
> 上游资料：`/home/sky/project/go/go_seo/docs/research/user-needs-web.md`（21 条趋势来源 B-1～B-21、35 条官方文档、61 条厂商条目）；竞品甄别：`/home/sky/project/go/go_seo/docs/competitive/ultimate-seo-geo.md`、`/home/sky/project/go/go_seo/docs/competitive/fire-your-seo-agency.md`。
> 目标：把"行业正在说什么"翻译成"go_seo 应不应该做"，每条趋势给出 URL、原文数据、可信度、产品含义。

---

## 0. 取证方法与本轮复核说明

### 0.1 可信度四级制

| 级别 | 定义 | 本报告处理方式 |
|---|---|---|
| **官方** | Google / Bing / Yandex 自家博客、帮助文档、开发者文档、官方术语 | 判据基准；与厂商说法冲突时以官方为准 |
| **有数据** | 写明样本量、时间窗、计算方法的第三方研究（Ahrefs / Semrush / Pew / RCT 论文等） | 可引用数字，但必须带样本口径；相关不等于因果 |
| **观点** | 专家经验、单案例、无方法的断言、口头表态 | 只作假设，不进评分，不写进产品承诺 |
| **营销** | 厂商卖产品时的外推数字、预测、self-reported 成功案例 | 默认不采信；只在"伪需求甄别"中作反面样本 |

### 0.2 本轮工具与取证状态（如实披露）

- `WebFetch` 在本环境对 `developers.google.com`、`pewresearch.org` 等域名统一返回 "Unable to verify if domain is safe to fetch"，**全部失败**。
- `WebSearch` 可用，但返回结果噪声较大；对关键数字不作为一手证据，仅用于定位与交叉验证。
- 降级方案：用 `curl -4` 直读原文。Google 官方站点 `developers.google.com` 超时，改用同一官方内容的中国镜像 `developers.google.cn`（路径一致，正文逐字核对），报告中链接仍给规范域名。
- **直读成功**（本轮逐字核对）：Google AI 优化指南、AI 功能文档、Core Web Vitals、归因与真实性、共享 AI 训练控制、GSC 生成式 AI 效果报告、Search Analytics API 更新、多模态报告、AEO/GEO 新资源博客、AI 搜索成功博客、智能体友好网站指南、GSC 小时数据/查询群组/品牌词过滤/周月视图；Ahrefs 34.5% / 58% / 触发因素 / 内容长度 / 时效性 / 引用变动 / 提及类型 / CTR 追踪 / AI 流量；Semrush AIO 研究（2025-12 刷新版）/ AI Visibility / 流量研究；Bing AI Performance / Topics Portfolio / sitemap / data-nosnippet；Yandex Alice；PPC Land 的 RCT 转述；Growth Memo 元分析；Profound 社交引用；Similarweb AI 统计；Adobe 官方博客；arXiv GEO 论文摘要。
- **直读失败或正文未取到**（明确标注，不虚构细节）：Pew Research（直连超时，沿用 `user-needs-web.md` 已记录摘录）、Sparktoro（403）、Seer Interactive（403）、Gartner（403）、`support.google.com` 帮助中心（超时）、Google AI Mode 全量公告（超时，仅标题级证据）、Surfer SEO fan-out 页面（重定向到 `surfer.ai` 且正文 JS 渲染，关键数字未取到）。以上条目的可信度均相应下调或标注"未复现"。
- 数字冲突处理：同一来源内部口径不一（如 Ahrefs 触发因素研究中新闻类 AIO 比例同时出现 6% 与 15.1%）照实并列，不替来源"修数字"。

### 0.3 取证纪律

1. 数字必须带**样本、时间窗、口径**。例如"CTR 降 58%"必须说明是 30 万关键词、聚合 GSC 桌面 CTR、2023-12 对 2025-12 的反事实推算，且是相关而非因果。
2. **区分可见性与流量**。2026 年 AI 搜索领域可测的多是曝光/引用/提及，不是点击、更不是收入。混用是本轮最大叙事陷阱。
3. **相关性不得写成因果**。唯一接近因果的是随机现场实验（T08）与准实验（T07），其余面板数据均为观察性。
4. 官方指南明确否定的做法，即使厂商数据"支持"，也降级为内容可读性建议，不进自动评分。
5. **口径过期即缺陷**。行业文章写于 2026-01 的"GSC 无法拆出 AI 数据"在 2026-08-31 后对展示次数已不成立；报告必须按时间标注。

### 0.4 一句话结论

**值得做**：接 GSC 生成式 AI 效果报告（官方、免费、按站授权的曝光数据）、Bing AI Performance、Yandex Alice；保留并强化确定性技术审计、Finding 七字段契约、可证伪的 Wilson 引用采样；把"排名稳定但 CTR 掉"做成一等公民诊断。
**是泡沫**：llms.txt 评分、134–167 词等伪精确篇幅规则、"AI 访客价值 4.4 倍"式外推、"五条 lane 五套算法"包装、一次 vibe-coded tracker 的 SoV、任何把代理指标伪装成因果分数的 "GEO Score /100"。

---

## 1. 趋势清单（30 条）

### 1.1 AI Overviews / AI Mode 对 CTR 与用户行为的影响

#### T01. Ahrefs 2025：30 万关键词，首位 CTR 相对下降 34.5%

- **来源 URL**：https://ahrefs.com/blog/ai-overviews-reduce-clicks/ （Ryan Law，2025-04-17，本轮直读）
- **原文数据**：
  - "We analyzed 300,000 keywords and found that the presence of an AI Overview in the search results correlated with a 34.5% lower average clickthrough rate (CTR) for the top-ranking page, compared to similar informational keywords without an AI Overview."
  - 15 万 AIO 词 + 15 万信息类无 AIO 词；聚合 GSC 桌面 CTR（sum of clicks / sum of impressions）。
  - 信息类词首位 CTR：2024-03 为 0.056 → 2025-03 为 0.031；AIO 词：0.073 → 0.026。反事实 `0.073 × (0.031/0.056) ≈ 0.040`，实际 0.026 → 约 -34.5%。
- **可信度**：**有数据**（方法写明、可复算；作者自己用 "correlated"）
- **方法学边界**：不是同一批词开关 AIO 的 A/B 实验；两年间还有 SERP 其他功能、季节性、AI Mode 试点等混杂因素。
- **对 go_seo 的含义**：需要"排名没掉但 CTR 掉"的可观测信号，而不是声称能归因到 AIO。产品措辞应为"与 AIO 出现相关"，不是"AIO 导致"。

#### T02. Ahrefs 2026 更新：同方法重跑，降幅扩大到 58%

- **来源 URL**：https://ahrefs.com/blog/ai-overviews-reduce-clicks-update/ （Ryan Law，2026-02-04，本轮直读）
- **原文数据**：
  - 同口径 30 万关键词，2023-12（AIO 前）对 2025-12。信息类首位 CTR 0.075730 → 0.038943；AIO 词 0.072627 → 0.015677。
  - 原文算式：`(0.015677-0.03734)/0.03734 ≈ -58%`。
  - 分位次影响：1 位 -58.0%、2 -50.8%、3 -46.4%、4 -38.8%、5 -32.6%、6 -30.5%、7 -29.7%、8 -28.8%、9 -29.7%、10 -19.4%。
  - 作者列举佐证：Seer Interactive（-49.4%～-65.2%）、Kevin Indig（>50%）、Authoritas（47.5%）、Daily Mail（80–90%）。
- **可信度**：**有数据**（主研究）；佐证中的 Seer / Authoritas 本轮仍被 403 拦截，属二手引用；Daily Mail 属**观点**。
- **方法学边界**：与 T01 是同一方法的不同时间窗，不是独立验证；幅度对时间窗敏感。
- **对 go_seo 的含义**：报告展示区间与时间窗，不写死"58%"；位次分层可用于"受影响面估计"，但不能给单站下因果结论。

#### T03. Pew Research：遇到 AI 摘要时点击传统结果 8% vs 15%

- **来源 URL**：https://www.pewresearch.org/short-reads/2025/07/22/google-users-are-less-likely-to-click-on-links-when-an-ai-summary-appears-in-the-results/
- **原文数据**（据 `user-needs-web.md` 已记录摘录，本轮直读失败）："Users who encountered an AI summary clicked on a traditional search result link in 8% of all visits. Those who did not encounter an AI summary clicked on a search result nearly twice as often (15% of visits)." 样本 68,879 次搜索，其中 12,593 次出现 AI 摘要。
- **可信度**：**有数据（二手摘录，原文抓取失败）**。不虚构样本构成与采集方法细节。
- **对 go_seo 的含义**：用户行为面板研究，与 T01/T02 的 GSC 面板数据独立且方向一致；但在未直读原文前，不把 8%/15% 写进产品文案。

#### T04. Google 官方立场：Pichai 称"AI Overview 内链接 CTR 更高"

- **来源 URL**：https://www.theverge.com/24158374/google-ceo-sundar-pichai-ai-search-gemini-future-of-the-internet-web-openai-decoder-interview （2024-05-20，未本轮直读）
- **原文表述**："if you put content and links within AI Overviews, they get higher clickthrough rates than if you put it outside of AI Overviews." 同文 framing："It's not a zero-sum game."
- **可信度**：**官方（口头表态，无发布数据）**
- **冲突判读**：Pichai 说的是**条件 CTR**（同一 AIO 内被引用链接 vs 未引用的传统列表位），Ahrefs 说的是**总量 CTR**（同类词有/无 AIO 的变化），两者不严格矛盾。行业文章常把这句话断章取义成"AIO 不伤流量"。
- **对 go_seo 的含义**：引用官方这句话必须同时给出反方数据，否则是选择性引用。判据以可复现面板数据为准。

#### T05. Google 官方博客 2025-05：点击"质量更高"，但无拆分数据

- **来源 URL**：https://developers.google.com/search/blog/2025/05/succeeding-in-ai-search （John Mueller，2025-05-21，本轮直读镜像）
- **原文表述**：
  - "The underpinnings of what Google has long advised carries across to these new experiences. Focus on your visitors and provide them with unique, satisfying content."
  - "We've seen that when people click to a website from search results pages with AI Overviews, these clicks are higher quality, where users are more likely to spend more time on the site."
  - "Make sure structured data matches the visible content."
- **可信度**：**官方（表态，无数据）**
- **对 go_seo 的含义**：不能用来抵消 T01/T02。产品应同时展示"点击数"与"参与/转化"；已有 `ai-referrals` 报表需注意样本口径（T22）。

#### T06. Semrush 2025-12 刷新研究：AIO 覆盖先升后降，零点击率反例

- **来源 URL**：https://www.semrush.com/blog/semrush-ai-overviews-study/ （Jana Garanko 等，2025-12-15 刷新版，本轮直读；原版 2025-03）
- **原文数据**：
  - 分析 10M+ 关键词 + Datos 点击流。AIO 覆盖率：2025-01 为 6.49% → 2025-07 近 25% → 2025-11 降至 15.69%。
  - 反例（重要）：对同一批"开始出现 AIO 前后"的关键词，零点击率从 33.75% **下降**到 31.53%；作者写 "AI Overviews don't automatically increase zero-click behavior"。
- **可信度**：**有数据**（样本大、方法写明；厂商研究）
- **对 go_seo 的含义**：这是"CTR 下降 ≠ AIO 单向因果"的最强反例。做受影响面估计时必须允许方向不确定，不要预设"AIO = 流量损失"。

#### T07. 准实验：维基百科多语言差分中的 AIO 流量效应约 -15%

- **来源 URL**：https://doi.org/10.2139/ssrn.6164926 （SSRN 论文，WebSearch 摘要可读，本轮未直读全文）
- **原文数据（搜索摘要）**：利用 AIO 分地区推出与维基百科多语言结构做差分中的差分；161,382 对匹配的文章-语言对；英文条目日流量因 AIO 暴露下降约 15%；文化类降幅最大、STEM 较小。
- **可信度**：**有数据（学术预印本，摘要级证据；未直读全文）**
- **方法学边界**：单一站点（Wikipedia）、单一语言对照，外推到商业站需谨慎；SSRN 预印本未必已同行评审。
- **对 go_seo 的含义**：比厂商面板更接近因果，且量级（15%）远小于 Ahrefs 的 58%——说明"降幅"高度依赖口径与对象。产品不应宣称统一降幅。

#### T08. 随机现场实验：移除 AIO 后外链点击 0.37 → 0.62

- **来源 URL**：https://ppc.land/researchers-find-google-ai-overviews-cut-publisher-clicks-39-8/ （PPC Land 转述 SSRN 论文，论文 2026-04-03 发布、2026-06-17 修订；本轮直读转述，论文原文未直读）
- **原文数据**：1,065 名桌面 Chrome 用户的随机现场实验；对本应出现 AIO 的查询，移除 AIO 后每次搜索的外链自然点击从 0.37 升至 0.62；零点击概率从 0.73 降至 0.54；赞助点击与内部点击无显著变化。标题口径称"cut publisher clicks 39.8%"。
- **可信度**：**有数据（RCT 的第三方转述）**，是本轮唯一随机干预证据
- **方法学边界**：按 `1 - 0.37/0.62 ≈ 40.3%` 与标题 39.8% 基本吻合；桌面 Chrome 用户样本，是否代表移动端/全量用户未知。
- **对 go_seo 的含义**：可作为"AIO 确实会分流点击"的最强证据引用，但必须写明是转述且样本限定；不得改写成本产品实测。

#### T09. Ahrefs 启发式：GSC 里识别"排名没掉但 CTR 掉"

- **来源 URL**：https://ahrefs.com/blog/how-to-track-ai-overviews/ （Louise Linehan，2026-01-26，本轮直读）
- **原文数据**：
  - "Accurately measuring clicks from AI Overviews is nearly impossible. Google blends AI Overview data into standard organic search."
  - 用信息类问题词正则（`what/how/why/guide/tutorial/definition/vs/difference between` 等），排除品牌与商业词，比较 2025-05 扩张前后：CTR 降 3.76 个百分点（相对 -42%）；用 Brand Radar 确认的 AIO 词重跑：降 3.98 个百分点（相对 -44%），两者只差 2 个百分点相对值。
  - "great decoupling"：平均排名稳定、展示持平甚至上升，但 CTR 明显下降。
  - 可用 `#:~:text=` 片段在 GA4 中追踪，但片段也来自精选摘要与 PAA，存在污染。
- **可信度**：**有数据 + 方法**
- **时效性声明**：文章写于 2026-01，当时称 GSC 无法拆出 AIO 数据。**这一点在 2026-08-31 后对展示次数已过时（T15），对点击仍成立。**
- **对 go_seo 的含义**：最直接可落地的诊断能力——只需 GSC 数据 + 确定性正则 + 时间窗对比。已有 `ctr-underperformers` / `traffic-anomaly` 数据基础可扩展为"脱钩检测"，证据完全来自 GSC，无需 AI API。

#### T10. Sparktoro：2026 年前四月零点击率 68.01%

- **来源 URL**：https://sparktoro.com/blog/in-2026-less-than-one-third-of-google-searches-still-send-a-click/
- **原文数据**：标题 "In 2026, Less Than One Third of Google Searches Still Send a Click"；68.01% zero-click（前四月）——本轮 403 被拦，数字来自 `user-needs-web.md` B-8 既有记录。
- **可信度**：**有数据（二手记录，原文被拦未复核）**
- **对 go_seo 的含义**：作为"零点击是大背景"的叙事可用，但不进评分、不做首页 KPI；与 T06 的"零点击率下降"并列呈现更诚实。

### 1.2 Google 官方对 llms.txt / 结构化数据 / E-E-A-T / "GEO 技巧"的定调

#### T11. 决定性来源：《针对生成式 AI 搜索进行优化》明确忽略 llms.txt

- **来源 URL**：https://developers.google.com/search/docs/fundamentals/ai-optimization-guide （实际直读 `developers.google.cn` 英文版，**最后更新 2026-07-10 UTC**，注意首轮草稿写的 2026-07-15 有误）
- **原文逐字**：
  - "You don't need to create new machine readable files, AI text files, markup, or Markdown to appear in Google Search (including its generative AI capabilities), as Google Search itself doesn't use them. … Doing so will neither harm nor help your site's visibility or rankings in Google Search, as Google Search ignores them."
  - "'Chunking' content: There's no requirement to break your content into tiny pieces for AI to better understand it. … There's no ideal page length, and in the end, make pages for your audience, not just for generative AI search."
  - "Rewriting content just for AI systems: You don't need to write in a specific way just for generative AI search. AI systems can understand synonyms and general meanings … you don't have to worry that you don't have enough 'long-tail' keywords …"
  - "Seeking inauthentic 'mentions': … seeking inauthentic 'mentions' across the web isn't as helpful as it might seem. Our core ranking systems focus on high-quality content while other systems block spam; our generative AI features depend on both."
  - "Overfocusing on structured data: Structured data isn't required for generative AI search, and there's no special schema.org markup you need to add. However, it's a good idea to continue using it as part of your overall SEO strategy, as it helps with being eligible for rich results on Google Search."
  - "Be wary of third-party tools that promise ranking success or claim to use 'internal' Google metrics. No third-party tool has access to our internal ranking or AI systems."
- **可信度**：**官方（最高权重）**
- **对 go_seo 的含义**：这是"哪些是泡沫"的官方判据。`ACCEPTANCE.md:46` 已把 llms.txt 定为"仅展示、不作为排名因子"，完全一致；UI 不应把"缺少 llms.txt"显示为红色警告。结构化数据仍按基础 SEO 保留，但不做"GEO 专用 schema"。

#### T12. 《AI 功能和您的网站》：无额外要求，官方确认"查询扇出"

- **来源 URL**：https://developers.google.com/search/docs/appearance/ai-features （直读镜像，**最后更新 2025-12-10 UTC**；首轮草稿的 2025-12-31 有误）
- **原文逐字**：
  - "The best practices for SEO remain relevant for AI features in Google Search (such as AI Overviews and AI Mode). There are no additional requirements to appear in AI Overviews or AI Mode, nor other special optimizations necessary."
  - "Both AI Overviews and AI Mode may use a 'query fan-out' technique — issuing multiple related searches across subtopics and data sources …"
  - "Making sure that important content is available in textual form."
  - "sites appearing in AI features (such as AI Overviews and AI Mode) are included in the overall search traffic in Search Console … reported in the 'Web' search type of the performance report."
- **可信度**：**官方**
- **对 go_seo 的含义**：
  - "查询扇出"是官方概念，不是厂商发明；但官方**没有**给"扇出词优化"操作清单，因此不做扇出覆盖率评分。
  - "重要内容以文字形式提供"与 raw HTML / 渲染 DOM 词数比对方向一致，保留。
  - 官方明确 AI 展示计入 GSC 总体数据 → 解释了"总量没变但结构变了"，是 CTR 脱钩诊断的官方依据。

#### T13. Google 2026-05 博客：把 AEO/GEO 当"需要澄清的误区"来写

- **来源 URL**：https://developers.google.com/search/blog/2026/05/a-new-resource-for-optimizing （John Mueller，2026-05-15，本轮直读）
- **原文表述**："Mythbusting common 'AEO/GEO' misconceptions"、"Information about why SEO best practices remain relevant and foundational to success with our generative AI features"。
- **可信度**：**官方**
- **对 go_seo 的含义**：官方不把 AEO/GEO 视为独立学科。任何以"GEO 专项优化"命名的评分体系都应重新审视命名与内容；go_seo 用"AI 可见性"这类描述性名称更稳。

#### T14. Google 2026-11《归因与真实性》：引用选择机制首次写明

- **来源 URL**：https://developers.google.com/search/docs/fundamentals/gen-ai-attribution-factuality （**最后更新 2026-11-24 UTC**，本轮直读）
- **原文逐字**：
  - "Grounding and corroboration: The model synthesizes the response using the web results it found for grounding the AI response, and then cites and links to the pages that support the information in the response (also known as 'corroboration')."
  - "Display: … inline link icons, grouped source cards, and expandable link carousels …"
  - "Scenarios and recommended actions / Inaccurate attribution: If you find inaccurate attribution in an AI Overview or AI Mode response, submit feedback …"
- **可信度**：**官方**
- **对 go_seo 的含义**："被引用"不是独立算法，而是搜索排名信号 + 布局 + 来源多样性的下游结果，与既有 22 权重中"技术可抓取 + 内容质量"同向；不需要另起炉灶做 GEO 分。引用错误可通过官方反馈通道处理，不应由产品承诺"修正 AI 引用"。

#### T15. E-E-A-T：本轮核查的诚实结论是"无新官方定义"

- **来源 URL**：无单一 URL；核查范围包括 T11、T12、T13 及 Google Search Central 博客归档。
- **原文数据**：官方 AI 优化指南使用 "helpful, reliable, people-first" 一类表述，未把 E-E-A-T 作为独立评分；2025—2026 未找到 E-E-A-T 专项更新文档。竞品 `ultimate-seo-geo.md` 的"E-E-A-T 内容质量评分"是厂商自造 rubric；Yandex 的 ЭПОСа（T24）是 Yandex 自己的表述。
- **可信度**：**观点（行业术语）/ 官方（无新表态）**
- **对 go_seo 的含义**：不做 "E-E-A-T Score"。把作者署名、发布日期、可核实来源做成**可证伪 finding**（"缺具名作者"是事实；"因此排名低"是假设），符合七字段契约。

#### T16. 2026-10 官方博客：robots.txt 共享 AI 训练控制（IETF AIPREF）

- **来源 URL**：https://developers.google.com/search/blog/2026/10/ai-training-control （John Mueller，2026-10-30，本轮直读）
- **原文逐字**：
  - "Today, we're announcing our plans to support a shared AI training control for websites … based on work from the AIPREF working group at the Internet Engineering Task Force (IETF)."
  - "When a website uses this policy token to opt out of training in its robots.txt file (and Google-Extended is not explicitly specified), Google plans to interpret that as if the publisher had disallowed Google-Extended."
  - "We aim to support this new control along with other AI providers in 2027."
- **可信度**：**官方（计划，尚未生效；目标 2027）**
- **对 go_seo 的含义**：2026 年的结构性变化是 AI 爬虫控制从"逐厂商 UA"走向共享策略令牌。已有 30 UA 矩阵 + RFC 9309 最特定组匹配（`internal/crawl/crawlers.go`，ACCEPTANCE.md:41）容易扩展；但现在只做"检测 + experimental 标注"，不进评分。必须区分 **AI 训练控制**（Google-Extended）与 **AI 搜索抓取控制**（Googlebot 管 AI Overviews），混为一谈是行业常见错误。

#### T17. 智能体友好网站指南：真实但属探索项

- **来源 URL**：https://web.developers.google.cn/articles/ai-agent-site-ux （**最后更新 2026-04-01 UTC**，本轮直读；规范域名 `web.dev/articles/ai-agent-site-ux`）
- **原文要点**：智能体通过截图、原始 HTML、无障碍树三种模态理解页面；建议语义 HTML（`<button>`/`<a>` 而非 `<div>`）、`role`/`tabindex`、`label for`、`cursor: pointer`、交互元素大于 8 平方像素、布局稳定；WebMCP 标注为 "in active development and may change"；UCP 为新兴协议。
- **可信度**：**官方（指南，非排名信号）**
- **对 go_seo 的含义**：与确定性技术审计（语义化 HTML、可访问性、raw HTML 内容可见性）高度重合，可作为已有 finding 的解释文案；不新建 "Agent Readiness Score"。

### 1.3 LLM 引用（GEO/AEO/LLMO）的可测量方法

#### T18. 里程碑：GSC 生成式 AI 效果报告（2026-06 推出，2026-08-31 全量）

- **来源 URL**：https://developers.google.com/search/blog/2026/06/gen-ai-performance-reports （Hillel Maoz、Moshe Samet，2026-06-03，本轮直读）
- **原文逐字**：
  - 页面顶部注记："Note: As of August 31, 2026, we've rolled out these insights to all websites worldwide."
  - "The new Search Console reports are designed to give you dedicated views of your **impressions** within generative AI features on Search, such as AI Overviews and AI Mode, as well as generative AI features in Discover."
  - 维度："Impressions / Pages / Countries / Devices / Dates (hourly, daily, weekly, monthly)"。
  - "This data is included in the overall performance report, where it will continue to be tracked …"
  - "We're continuing to work with website owners to understand what insights and data would be most helpful … such as adding additional metrics over time."（暗示当前**没有点击**）
- **配套帮助文档**：https://support.google.com/webmasters/answer/16984139 （本轮超时，据 `user-needs-web.md` G-12 记录："As of August 31, 2026, we've rolled out these insights to all websites worldwide"；"includes impressions for … AI Overviews, AI Mode"；"usual data limitations (1,000 row limitation …) apply"）
- **可信度**：**官方**
- **关键边界**：只讲 **impressions**，不讲 clicks；数据已计入总体报告。
- **对 go_seo 的含义**：**这是 2026 年最值得接的新数据源**，官方、免费、按站授权、可分批拉取。但必须命名为"AI 展示/曝光"，不能叫"AI 流量"或"AI 点击"。当前 GSC 连接器只支持 `web` 等既有类型（`internal/providers/google/gsc.go:270-310`），属于**明显落后**，详见 §2。

#### T19. GSC 2026-11 Search Analytics API 更新

- **来源 URL**：https://developers.google.com/search/blog/2026/11/search-analytics-api-update （Daniel Waisberg、Nati Yosephian、Karin Gadasi，2026-11-16，本轮直读）
- **原文逐字**：
  - "Branded queries: Group or filter your data by `brandedClassification` … only available for eligible properties. For other properties, the response won't include any rows."
  - "Web multimodal: Set `type` to `webMultimodal` … Google Lens, Circle to Search on Android, and image uploads … also available in BigQuery for properties with an active bulk data export."
  - "Multi-country and multi-device filters: Use the new `filterLists` field to filter by several countries or devices in a single request."
- **可信度**：**官方**
- **对 go_seo 的含义**：`brandedClassification` 可替换 T09 那套正则猜品牌词（但仅对合格资源可用，其他资源返回空行，须降级到现有启发式）；`webMultimodal` 是新维度，现有 `searchType` 唯一索引需扩展。**P0/P1 接入项**。

#### T20. Bing AI Performance：官方主动给引用数据并主动声明局限

- **来源 URL**：https://blogs.bing.com/webmaster/2026/2/Introducing-AI-Performance-in-Bing-Webmaster-Tools-Public-Preview/ （2026-02-10，本轮直读）
- **原文逐字**：
  - "Total Citations … highlights how often your content is referenced by AI systems, **without indicating placement or presentation within a specific answer**."
  - "Average Cited Pages … does not indicate ranking, authority, or the role of any page within an individual answer."
  - "Grounding queries … The data shown represents **a sample of overall citation activity**."
  - "Page-level citation activity … reflects how often pages are cited, **not page importance, ranking, or placement**."
- **可信度**：**官方**
- **对 go_seo 的含义**：Bing 已有官方引用数据源（本轮只核实 UI 公告，公开 API endpoint 未核实）。当前 Bing provider 只有传统报表，落后。接入时照抄 Bing 措辞纪律：citation count ≠ 排名/权威/位次。

#### T21. Bing Topics Portfolio Beta：官方自称"方向性信号"

- **来源 URL**：https://blogs.bing.com/webmaster/2026/10/introducing-topics-portfolio-beta-in-ai-performance/ （2026-10-13，本轮直读）
- **原文逐字**："Treat the numbers as directional signals for planning, not as a precise ledger."、"Topic classification is AI-generated and can occasionally be imperfect …"、"Topics with insufficient site presence … are not shown, so smaller sites may see a shorter list or may not even see this feature."
- **可信度**：**官方（Beta）**
- **对 go_seo 的含义**：观察项，不评分；小站可能完全没有数据，不能设计成必填卡片。

#### T22. Yandex Alice AI 可见性工具：官方数据 + 明确"不影响排名"

- **来源 URL**：https://webmaster.yandex.ru/blog/efficiency-alice （2026-04-07，本轮直读俄语原文）
- **原文数据**：
  - "Быстрые ответы Алисы AI ежемесячно привлекают 46,5 млн пользователей"（Alice AI 快速答案每月触达 4,650 万用户）。
  - 工具提供站点在生成答案来源中的提及份额、动态、示例查询、同赛道对比；"Данные в инструменте обновляются еженедельно … Инструмент **не влияет на ранжирование** сайта, порядок отображения в поиске или трафик"。
  - "На выбор страниц для генеративных ответов влияют принципы ЭПОСа: Экспертность, Полезность, Оригинальность, Содержательность."
- **可信度**：**官方（有数据）**
- **运营风险**：2026-10-11 至 11-23 Webmaster 博客连续 4 篇服务中断/恢复公告（据 `user-needs-web.md` 记录）；接口需超时、重试、显式放弃。
- **对 go_seo 的含义**：Yandex 当前是"评分项 + robots UA，无 provider 适配器"（`docs/integration/00-go-seo-baseline.md:337`）。是否补取决于是否有俄区业务，不应为"三家都接"做空壳适配器。

#### T23. 引用稳定性：单次采样不可信（Ahrefs 43,000 关键词）

- **来源 URL**：https://ahrefs.com/blog/ai-overview-change/ （Xibeijia Guan，2025-11-11，本轮直读）
- **原文数据**：43,000+ 关键词，每个至少 16 条 AIO 记录，跨度一个月：
  - AIO 内容相邻两次观察间 **70% 概率变化**，平均"存续" **2.15 天**；
  - 更新时引用 URL 平均只有 **54.5% 重合**，即约 **45.5% 引用被替换**；
  - 语义相似度平均 0.95/1.0，实体一致性 54%；热门 AIO 未被缓存。
- **可信度**：**有数据**
- **对 go_seo 的含义**：这是 Wilson 区间采样设计的直接证据。`internal/reports/citation_sampling.go` 已实现 95% Wilson 区间、<5 次标 too few runs、`Estimated` 恒 false（ACCEPTANCE.md:41），方向完全正确。坚持：单次 prompt × 单次引擎的快照不得作为"引用率"上报。

#### T24. 查询扇出：官方概念；厂商数据相关非因果，且本轮部分数字未复现

- **来源 URL**：
  - 官方概念：https://developers.google.com/search/docs/appearance/ai-features （T12）
  - 厂商研究：https://surferseo.com/blog/query-fan-out-impact/ （本轮重定向到 `surfer.ai` 且正文 JS 渲染，**关键数字未直读**）
  - 替代学术证据：https://doi.org/10.2139/ssrn.6652059 （WebSearch 摘要可读，本轮未直读全文）
- **原文数据**：
  - Surfer 数字（首轮草稿记录，本轮**未复现**）：1,600 次 Gemini grounding 运行、仅约 27% 扇出查询重复一致、66% 只出现一次；10,000 关键词/33,000 扇出词/173,902 URL；"同时排主词与扇出词"被引用 51.2% vs 只排主词 19.6%；Spearman 0.77；67.82% 被引用页在主词与扇出词均未进 top10；原文自述 "Correlation, not causation"。
  - SSRN 论文摘要（本轮可读）：1,323 条扇出查询 / 540 个父查询 / 3 平台 / 10 垂直行业 / 5 意图类型；ChatGPT 从训练数据注入实体的比例为 32%，Gemini 27% 扩展查询；`gpt-5.4` 仅 29% 查询触发搜索、`gpt-5.4-nano` 100%；字符串一致性 Jaccard：gpt-5.4-mini API 0.012（近乎全随机）、Gemini 0.167、Perplexity 0.157、ChatGPT UI 0.213；top-5 覆盖 59%–76%；**扇出类型层面**一致性 55%–65%，论文建议做类型级而非字符串级优化。
- **可信度**：**观点/有数据（厂商研究未复现；SSRN 摘要级）**
- **对 go_seo 的含义**：可做"主题簇覆盖度"作为内容建议（与已有 `query-clusters` 报告同向，注意该报告是 Jaccard 启发式、官方 query groups 是 AI 聚类，见 T27），但**不做扇出覆盖率评分**：扇出字符串本身高度不稳定，且相关不等于因果。官方 spam 政策反对"为每个扇出词建一页"。

#### T25. 内容长度：near-zero 相关，伪精确篇幅规则被数据否定

- **来源 URL**：https://ahrefs.com/blog/short-vs-long-content-in-ai-overviews/ （2025-12-03，本轮直读）
- **原文数据**：方法为 560,346 个 AIO、1,677,876 条被引用 URL，过滤后 174,048 页有效样本。
  - 被引用页平均 1,282 词，与自然搜索均值 1,188 词接近；词长与被引用 Spearman 相关 **0.04**（近零），与引用位次也是 0.04。
  - 分布：<350 词 16.6%；350–1,000 词 36.8%；1,000–2,000 词 30.6%；>2,000 词 16.0%；合计 53.4% 被引用页 <1,000 词。
  - 原文直接把"10,000+ 词才被 AI 引用"的说法溯源到**只有 20 个品牌的 Reddit 帖**，并称其为 "particularly bad advice"。
- **可信度**：**有数据**
- **对 go_seo 的含义**：`ACCEPTANCE.md:45` 已把 134–167 词等伪精确数字挡在评分外，正确；若内容检查中存在"字数达标"类规则，应降级为展示项。

#### T26. 内容时效：不存在统一的"越新越好"

- **来源 URL**：https://ahrefs.com/blog/do-ai-assistants-prefer-to-cite-fresh-content/ （Xibeijia Guan，2025-07-28，本轮直读）
- **原文数据**：16.975M 条引用 URL、7 个平台（ChatGPT / Perplexity / Gemini / Copilot / AIO / 自然 SERP）。
  - 标题要点："AI assistants prefer content that is 25.7% fresher"；按"最后更新"口径，AI 助手平均 909 天 vs 自然 SERP 1,047 天，差 13.1%。
  - 平台表（自发布天数）：Google AIO 前三 1,432 天、自然 SERP 1,416 天、Perplexity 1,166、Gemini 1,118、Copilot 1,056、ChatGPT references 1,023、ChatGPT citations 958。
  - 即 **Google AIO 引用的内容比自然 SERP 还老**，ChatGPT 引用最新。（首轮草稿的"AI 平均 1,064 天"本轮未在正文直读到，不复用。）
- **可信度**：**有数据**
- **对 go_seo 的含义**：把"内容新鲜度"做成通用加分项会同时伤害 Google AIO 场景、帮助 ChatGPT 场景。最多按引擎分开呈现观察值，不做统一评分。

#### T27. 提及类型与 AI 可见性：强相关但明确非因果

- **来源 URL**：https://ahrefs.com/blog/mention-types-ai-visibility/ （2026-11-03，本轮直读）
- **原文数据**：10,000 个品牌、2.6 亿（260M）非品牌 prompt；Spearman 相关：Reddit 提及约 **0.75**（最高）、普通网页提及 0.70、新闻覆盖 0.67；10 倍 Reddit 提及对应约 5.5 倍 AI 提及，10 倍网页提及约 3.7 倍（边际递减）；ChatGPT 在 7 类因素中有 6 类与站外提及关联最弱。
- **可信度**：**有数据（厂商研究，明确是相关）**
- **对 go_seo 的含义**：可做"品牌事实在可抓取页面上的一致性"检查（事实性 finding），但不能做"刷提及提升引用"的评分或建议；作者自己也提示品牌规模、既有需求与品类同时影响两者。

#### T28. AI 引荐流量：真实但极小，且被严重误传

- **来源 URL**：https://ahrefs.com/blog/ai-search-traffic-by-page-type-ahrefs/ （Patrick Stox，2025-06-16，本轮直读）
- **原文数据**（单站自述，样本边界清楚）：
  - Ahrefs 自己站点近 30 天 **0.5%** 流量来自 AI 搜索，年初至今 **0.3%**；80%+ 流向首页/产品页/免费工具。
  - **3.6% 的 AI 引荐流量指向不存在的"幻觉页面"**（多数来自 ChatGPT），作者建议设阈值（如 10 次/月）做重定向。
  - 国际页占自然点击 22.2%，但只占 AI 引荐 3.1%。
  - 原文 caveat："AI Overviews are also not broken out in a way that can be reliably tracked, so that traffic is lumped in with organic search traffic."
- **可信度**：**有数据（单一站点）**
- **对 go_seo 的含义**：`ai-referrals` 报表（`internal/reports/ai_search.go`，GA4 `sessionSource` 匹配）方向正确，但必须：① 标注"低估，AIO 点击被计入自然流量"；② 增加"幻觉/不存在落地页"检测（现有报表缺失、完全可由 GSC/GA4 验证的高价值功能）；③ 不把 0.5% 外推成行业规律。

#### T29. Semrush "4.4 倍转化 / 2028 超越"：营销外推的典型

- **来源 URL**：https://www.semrush.com/blog/ai-search-seo-traffic-study/ （Rachel Handley，2025-07-21，本轮直读）
- **原文数据**：
  - "AI Search Visitors to Surpass Traditional Search Visitors in 2028"（基于 500+ 数字营销主题与 prompt 的建模）。
  - "The Average LLM Visitor is Worth 4.4x the Average Traditional Organic Search Visitor"（基于转化率）。
  - 原文免责声明："Traffic and value projections are extrapolations of historical data and user adoption rates."；模型显式假设了"点击 AI 链接但无 referrer"、"看完 AI 回答后手动访问"、"被 AI 提及后经品牌词回访"三类不可观测行为。
- **可信度**：**营销（带模型假设的外推，非实测因果）**
- **对 go_seo 的含义**：**不得写进任何 ROI 模型或产品文案**。若用户问 ROI，应要求其用自己的 GA4 转化数据按来源分层实测。

#### T30. 跨引擎可比性：引用重合度低、平台份额在变

- **来源 URL**：
  - https://www.semrush.com/blog/ai-visibility/ （Margarita Loktionova，2026-03-27，本轮直读）
  - https://aisearch.similarweb.com/blog/gen-ai-stats/ （本轮直读）
  - https://www.tryprofound.com/blog/chatgpt-reddit-youtube-citations （本轮直读）
- **原文数据**：
  - Semrush：10 个随机 SaaS query（2026-02），Google top10 页面只有 44.3% 出现在任一 AI 回答中；分平台重合：Perplexity 32%、AI Mode 15.5%、AI Overviews 8.3%、ChatGPT 2.1%。**样本仅 10 个 query**，不能当总体结论。
  - Similarweb：ChatGPT 占全球生成式 AI 网页流量份额约 76% → 53%，Gemini 超过四分之一；美国 ChatGPT prompt 中带引用的比例 2025-06 约 1.6% → 2026-05 约 6.8%，且中间有回落。
  - Profound：约 70 万条社交平台引用（2025-10 至 12，美国英语用户）；Reddit 占 ChatGPT 全部引用 2–3%，其中 99% 指向具体讨论串；YouTube 引用 85% 指向具体视频。
- **可信度**：**有数据（厂商面板；Semrush 样本极小）**
- **对 go_seo 的含义**：
  - "一个引擎的引用"不能代表"AI 可见性"；多引擎分别呈现、不做合并总分。
  - 平台份额半年内大幅变化 → 任何"按 ChatGPT 权重计算"的评分都会快速过期，应让引擎权重可见、可解释、不写死。
  - 社交引用高度平台特定（Reddit 讨论串、YouTube 视频），不适合做成通用 checklist 评分。

---

## 2. 对照 go_seo 已落地能力：已跟上 / 明显落后 / 应忽略

> 依据：`/home/sky/project/go/go_seo/docs/integration/ACCEPTANCE.md` 与当前源码位置核对（2026-11-30）。本节只做研判，不改代码。

### 2.1 已跟上

| 能力 | go_seo 现状 | 对应趋势 | 判断 |
|---|---|---|---|
| Finding 七字段契约 + validator | 已落地（Finding / Evidence / Impact / Fix / Confidence / Falsifiability / Leading Indicator） | T11/T14/T15 官方强调"可验证、非独立算法" | **已跟上**，且优于多数竞品 |
| 22 项权重唯一真源 + 计分/展示分离 | 已落地，GEO 伪精确数字不进评分（ACCEPTANCE:41/45） | T11/T13/T25/T26 | **已跟上**；继续保持"展示项不计分" |
| llms.txt 仅展示、非排名因子 | 已落地（ACCEPTANCE:46） | T11 官方明确忽略 | **已跟上**，与官方完全一致；不要显示红色警告 |
| 确定性技术审计（软 404、hreflang、canonical、title/description、JSON-LD DOM） | 已落地 | T12/T17（"重要内容以文字形式提供"、语义 HTML） | **已跟上**；智能体指南可作为解释文案 |
| RFC 9309 最特定 UA 组 + 30 UA 矩阵 | 已落地（`internal/crawl/crawlers.go`） | T16 AIPREF 共享令牌 | 架构**已跟上**，但令牌本身为 2027 计划 → 只做 experimental 检测 |
| Wilson 95% 区间引用采样，`Estimated` 恒 false | 已落地（`internal/reports/citation_sampling.go`） | T23 引用 70% 变动、45.5% 替换 | **已跟上**，是本报告最推荐保留的资产 |
| 六类 drift 快照 + 首轮基线静默 | 已落地 | T23 内容不稳定 → 需要时间序列而非单点 | **已跟上** |
| GSC 基础设施（按站限流 + 并发单飞 + 配额账本 + change_log + searchType 唯一索引 + SSRF/CSV 防护） | 已落地（ACCEPTANCE:35） | T18/T19 新报告接入 | **底座已就绪**，缺的是新数据源本身 |
| query-clusters 报告 | 已落地（Jaccard 启发式，非官方 AI 聚类） | T24 扇出、T27 主题簇 | **方向对**；不要升级成"扇出覆盖评分" |

### 2.2 明显落后（按优先级）

#### 缺口 P0：GSC AI 报告口径过期（**本轮强调的已确认缺口**）

- **事实 1**：Google 自 **2026-06-03** 推出生成式 AI 效果报告，并自 **2026-08-31** 向全球所有网站全量开放；提供 Impressions / Pages / Countries / Devices / Dates，覆盖 AI Overviews 与 AI Mode（T18，官方原文直读）。
- **事实 2**：当前 `ai-queries` 主报告的 caveat 仍写着：
  > "GSC 不标记 AI Mode 或 AI Overviews，这是基于查询文本的启发式，用户也会输入类似查询。"
  位置：`/home/sky/project/go/go_seo/internal/reports/main_sections.go:767`（本轮核对源码）。`user-needs-web.md` 的 P0-1 也已把这条列为最高优先级口径冲突。
- **判定**：这句话对"查询文本启发式报告本身"仍部分成立（GSC 标准报告确实不逐查询标注 AI 来源、也不拆点击），但对**产品整体口径**已经过期——产品没有接入官方独立 AI 展示报告，也没有任何提示告诉用户该数据已存在。用户会误以为"行业说能看 AI 数据，go_seo 说完全不能看"。
- **应改为的口径**（只给文案方向，不实施）："本报告仍是查询文本启发式；Google 自 2026-08-31 提供独立 Generative AI performance report（展示次数，非点击），本产品尚未接入。"
- **结构性缺口**：`internal/providers/google/gsc.go:270-310` 的 `searchType` 默认 `web`，无生成式 AI 报告类型；没有官方 AI 展示数据接入。这是 2026 年最值得接、也是当前最明显的落后项。
- **注意**：不要把"AI 展示次数"命名为"AI 流量"；数据已包含在总体报告中，直接相加会重复计数（T18）。

#### 其他落后项

| 缺口 | 证据 | 优先级 | 说明 |
|---|---|---|---|
| GSC `brandedClassification` / `webMultimodal` / `filterLists` 未接 | T19 官方 API 2026-11-16 上线 | P0/P1 | 前者可替换正则猜品牌词（仅合格资源），后两者需扩展 `searchType` 唯一索引 |
| Bing AI Performance 未接 | T20 官方 2026-02 公开预览 | P1 | Bing provider 只有 5 类传统报表；引用数据需照抄官方"非排名/非位次"措辞 |
| `ai-referrals` 无"幻觉落地页"检测 | T28 单站 3.6% 引荐流向不存在的页面 | P1 | 完全可由 GA4 referrer + GSC/HTTP 状态验证，是高性价比新增 |
| CTR 脱钩诊断未产品化 | T09 方法、T01/T02 数据 | P1 | `ctr-underperformers` 已有数据基础；加"排名稳定 + 展示持平 + CTR 下降"判定 |
| Yandex 无 provider 适配器 | T22 官方 Alice 可见性工具 | P2（视业务） | 只为俄区业务做；需超时/重试/显式放弃 |
| GSC annotations / 多客户月报模板 | `user-needs-web.md` N11/N26 | P2 | 已有 export + scheduler + notify，缺模板层；与趋势关系较弱 |

### 2.3 应忽略（不做，也不追）

| 喧嚣 | 为什么忽略 | 对应趋势 |
|---|---|---|
| llms.txt 评分 / 缺失告警 | 官方明确"忽略，不伤不帮" | T11 |
| 134–167 词自足块、"10,000 词才被引用" | 官方无理想长度；大样本 Spearman 0.04 | T11/T25 |
| "E-E-A-T Score" | 无 2025/26 官方定义更新；属厂商 rubric | T15 |
| "GEO Score /100" | 把代理指标伪装成因果分数；官方把 AEO/GEO 当误区 | T13/T14 |
| "AI 访客价值 4.4 倍"、2028 超越预测 | 模型外推，含三类不可观测行为假设 | T29 |
| "扇出覆盖率评分" / 为扇出词逐个建页 | 扇出字符串高度随机，且违反 spam 政策 | T24 |
| "新 Web Performance 报告替代 CWV" | 官方归档查无此事，仍称 Core Web Vitals report，三项指标未变（T31，见下） | §3 |
| "Bing 支持 llms.txt" | 本轮在 Bing 官方博客 2025—2026 文章中未找到支持表态 | §3 |
| "五条 lane / 五套算法" | 本质是同一组技术 SEO 动作的包装 | `fire-your-seo-agency.md` §8 |
| 工具/脚本数量对齐（87 工具 / 77 脚本） | 维护成本极高，与 go_seo 强相关的子集已落地 | `ACCEPTANCE.md:47` |

---

## 3. 伪需求甄别：哪些被夸大，哪些数字不可复现

### 3.1 官方直接否定的做法

| 说法 | 官方原文判据 | 结论 |
|---|---|---|
| "必须部署 llms.txt，否则 AI 找不到你" | T11："Google Search ignores them … neither harm nor help" | **伪需求**；仅当用户目标含非 Google 引擎时可提供模板 |
| "AI 搜索需要专用 schema.org 标记" | T11："there's no special schema.org markup you need to add"；T12 同 | **伪需求**；基础结构化数据作为整体 SEO 保留 |
| "把内容切成 134–167 词自足块能提升引用" | T11："no ideal page length"、"no requirement to break … into tiny pieces" | **伪需求 + 数据反证**（T25：0.04 相关） |
| "为每个长尾/扇出词建一页" | T11："you don't have to worry that you don't have enough 'long-tail' keywords" | **伪需求 + 风险**（scaled content abuse） |
| "全网刷提及提升 AI 可见性" | T11："seeking inauthentic 'mentions' … isn't as helpful as it might seem … other systems block spam" | **伪需求 + 风险**；T27 只是相关 |
| "E-E-A-T 是 Google 的评分项" | 2025/26 无官方更新；T14 强调引用是排名信号下游 | **厂商 rubric，非官方指标** |

### 3.2 数字不可复现或口径可疑

1. **"AIO 降低 CTR 58%" / "34.5%"**：可复算但依赖时间窗与对照组选择（T01/T02）；Semrush 同一批词的前后对比甚至得到零点击率**下降**（T06）；维基百科准实验只有约 -15%（T07）。**方向可信、幅度不可承诺**。
2. **"Pew 8% vs 15%"**：本轮原文被网络阻断，只有二手摘录（T03）。不是假数据，但**本轮不可复核**，不进产品文案。
3. **"AI 访客价值 4.4 倍"**：Semrush 自己写明是 extrapolation，并显式建模三类不可观测行为（T29）。**营销外推，不是实测**。
4. **"Gartner：2026 年搜索量下降 25%"**：2024-02-19 的预测（B-10，本轮 403 未直读）。到 2026-11 没有可核验的官方兑现复盘；引用时只能写"2024 年预测"，不能写"2026 年事实"。
5. **"ChatGPT 900M WAU / 2.5B+ AIO 用户 / AI 引荐 +527%"**（竞品文档中的二手数字）：无统一取证；Similarweb 的份额数据（T30）显示平台份额半年内大幅变化，这类绝对数字更容易过期。
6. **"Reddit 提及 0.75 相关 → 多提就能被引用"**：T27 明确是 Spearman 相关，品牌规模与品类是共同原因；因果方向未证明。
7. **"134–167 词 / 44.2% 引用来自前 30% / 2× 引用率 / 154 万曝光"**：竞品文档已判定为二手行业文章与单一 self-reported 案例（见 `ultimate-seo-geo.md` §6、`fire-your-seo-agency.md` §8）。go_seo 的 `ACCEPTANCE.md:45` 已把这些挡在评分外，**必须保持**。
8. **Surfer fan-out 的 27% / 51.2% / Spearman 0.77**：本轮直读时页面重定向且正文 JS 渲染，关键数字未取到（T24）。按"未复现"处理，不引用具体数字；改用可读的 SSRN 摘要（字符串一致性极低、类型级较稳定）。
9. **"AIO 中新闻只占 6%"**：Ahrefs 同一篇文章另一处写 15.1%（T10 来源的姊妹篇 T10/触发因素研究），来源内部口径不一；引用时并列两值或干脆不用。
10. **"14 天后复测有统计依据"**：`fire-your-seo-agency.md` 已指出 14 天是经验值（其他项目用 28 天或 rollout 后一周）。可作为调度默认值，但不可宣称统计显著。
11. **"季度问模型验证品牌事实"**：高度依赖模型版本与会话状态，不可复现（T23）；只能定性观察。
12. **"AI 爬虫 UA 日志检测 = 真实拦截"**：CDN/WAF 先于 robots.txt 拦截，Allow 无效；日志 UA 检测只能报"疑似"。竞品自己也标注不计分，借鉴时保持克制。

### 3.3 Core Web Vitals：传闻中的新报告不成立

- **来源 URL**：https://developers.google.com/search/docs/appearance/core-web-vitals （本轮直读镜像，**最后更新 2025-12-10 UTC**；首轮草稿的 2025-12-18 有误）
- **原文数据**："LCP … within the first 2.5 seconds"、"INP … less than 200 milliseconds"、"CLS … less than 0.1"、"Check the Core Web Vitals report in Search Console"。
- **可信度**：**官方**
- **核查结论**：INP 替换 FID 是 2024-03 既有变更，不属于 2025—2026 新趋势；2025—2026 官方归档中**没有** CWV 新指标、没有报告改名、没有 soft navigation 正式化、没有 TTFB 提级。网传"2025-03 上线 Web Performance report 替代 CWV report"查无此事。
- **对 go_seo 的含义**：`internal/reports/scoring.go` 的 CWV 权重与字段保持 LCP/INP/CLS 三项即可，**不要为传闻中的新报告改 schema**。

---

## 4. 数字可复现性台账（供后续引用时查表）

| 数字 | 来源 | 本轮取证 | 可复现性 | 产品可否引用 |
|---|---|---|---|---|
| 30 万词、CTR -34.5% | Ahrefs 2025-04 | 直读 | 算式可复算，观察性 | 可，带口径与"相关"措辞 |
| 30 万词、CTR -58% | Ahrefs 2026-02 | 直读 | 同上，不同时间窗 | 可，展示区间 |
| 8% vs 15%、68,879 搜索 | Pew 2025-07 | **失败（超时）** | 本轮不可复核 | 不可，除非重新取到原文 |
| 0.37 → 0.62 外链点击（RCT） | PPC Land 转述 SSRN | 转述直读 | 随机干预，原文未读 | 可，注明转述 |
| 161,382 对、-15% | SSRN 准实验 | 摘要级 | 未读全文 | 谨慎，注明预印本 |
| AIO 覆盖 6.49% → 25% → 15.69%；零点击 33.75% → 31.53% | Semrush 2025-12 | 直读 | 方法写明 | 可，注意是反例 |
| 146,122,391 SERP、20.5% 触发 | Ahrefs 触发因素 | 直读 | 样本大，内部小冲突（6%/15.1%） | 可，分层估计 |
| 70% 变动、2.15 天、54.5% URL 重合 | Ahrefs 引用稳定性 | 直读 | 方法写明 | 可，支撑采样纪律 |
| 1,282 词、Spearman 0.04、53.4% <1000 词 | Ahrefs 长度 | 直读 | 方法写明 | 可，否定篇幅规则 |
| 16.975M 引用、平台天数表 | Ahrefs 时效 | 直读 | 方法写明 | 可，否定统一新鲜度加分 |
| 10,000 品牌、260M prompts、Reddit 0.75 | Ahrefs 提及 | 直读 | 相关非因果 | 可，禁止写成因果 |
| 0.5% 流量、3.6% 幻觉页 | Ahrefs 单站 | 直读 | 单站自述 | 可，作为案例非行业规律 |
| 4.4 倍、2028 超越 | Semrush | 直读 | 模型外推 | **不可**进 ROI |
| 76% → 53%、1.6% → 6.8% | Similarweb | 直读 | 厂商面板 | 可，带日期 |
| 10 query、44.3% / 32% / 15.5% / 8.3% / 2.1% | Semrush AI Visibility | 直读 | 样本仅 10 | 不可作总体结论 |
| 46.5M 用户、每周更新、不影响排名 | Yandex 官方 | 直读 | 官方 | 可 |
| Total Citations / Grounding queries 等 | Bing 官方 | 直读 | 官方 UI 公告，API 未核实 | 可，照抄局限措辞 |
| GSC AI 报告 impressions、8-31 全量 | Google 官方 | 直读 | 官方 | 可，**必须叫展示次数** |
| 27% / 51.2% / 0.77 扇出数字 | Surfer | **未取到** | 未复现 | 不可引用具体数字 |
| 25% 搜索量下降 | Gartner 2024 预测 | **403** | 预测，非结果 | 只能写"2024 年预测" |

---

## 5. 优先级建议（仅研判，本轮不实施）

### P0：口径与最值得接的官方数据

1. **更新 `ai-queries` 的 caveat**：明示"启发式 + Google 已有独立 AI 展示报告（2026-08-31 全量）+ 本产品尚未接入"。低改动、高可信度，是当前唯一被两个文档同时点名的口径冲突。
2. **评估 GSC 生成式 AI 效果报告接入**：`impressions` 为唯一指标，维度 pages/countries/devices/dates；复用现有按站限流、单飞、配额账本。命名必须"AI 展示"，且提醒与总体报告重复计数。
3. **评估 `brandedClassification`**：仅合格资源可用，其他资源返回空行时必须降级到现有启发式，不能显示"无数据 = 无品牌词"。

### P1：已有数据基础的增量诊断

4. **CTR 脱钩检测**：GSC 排名稳定 + 展示持平/上升 + CTR 下降，时间窗对比；只报观测与相关，不归因 AIO。
5. **Bing AI Performance**：先核实公开 API，再决定接入；措辞照抄"不代表排名/权威/位次"。
6. **幻觉落地页检测**：GA4 AI referrer 落点 404/软 404 + 阈值（如 10 次/月），是现有报表中缺失且可验证的能力。
7. **`webMultimodal` / `filterLists`**：随 `searchType` 唯一索引调整一并评估。

### P2：视业务决定

8. Yandex Alice（俄区业务才做，含超时/重试/显式放弃）。
9. AIPREF 令牌检测（experimental 标注，不评分，目标 2027）。
10. 多客户月报模板、GSC annotations（与趋势关联弱，按用户需求排期）。

### 明确不做

- 不为任何"GEO Score / llms.txt 分数 / E-E-A-T 分数 / 扇出覆盖率分数"新增评分项。
- 不把本报告的行业数字写进产品承诺、ROI 模型或宣传文案。
- 不追求工具数量对齐竞品；`ACCEPTANCE.md` 已确立的"展示/计分分离 + Finding 证据门禁"继续作为防线。

---

## 6. 附录

### 6.1 本轮来源索引（按用途）

**官方（均本轮直读，链接为规范域名）**

1. https://developers.google.com/search/blog/2026/06/gen-ai-performance-reports
2. https://developers.google.com/search/docs/fundamentals/ai-optimization-guide （更新 2026-07-10）
3. https://developers.google.com/search/docs/appearance/ai-features （更新 2025-12-10）
4. https://developers.google.com/search/docs/fundamentals/gen-ai-attribution-factuality （更新 2026-11-24）
5. https://developers.google.com/search/blog/2026/11/search-analytics-api-update
6. https://developers.google.com/search/blog/2026/09/web-multimodal-in-sc
7. https://developers.google.com/search/blog/2026/10/ai-training-control
8. https://developers.google.com/search/blog/2026/05/a-new-resource-for-optimizing
9. https://developers.google.com/search/blog/2025/05/succeeding-in-ai-search
10. https://developers.google.com/search/docs/appearance/core-web-vitals （更新 2025-12-10）
11. https://web.dev/articles/ai-agent-site-ux （更新 2026-04-01）
12. https://developers.google.com/search/blog/2025/04/san-hourly-data
13. https://developers.google.com/search/blog/2025/10/search-console-query-groups
14. https://developers.google.com/search/blog/2025/11/search-console-branded-filter
15. https://developers.google.com/search/blog/2025/12/weekly-monthly-views-search-console
16. https://blogs.bing.com/webmaster/2026/2/Introducing-AI-Performance-in-Bing-Webmaster-Tools-Public-Preview/
17. https://blogs.bing.com/webmaster/2026/10/introducing-topics-portfolio-beta-in-ai-performance/
18. https://blogs.bing.com/webmaster/2025/7/Keeping-Content-Discoverable-with-Sitemaps-in-AI-Powered-Search/
19. https://blogs.bing.com/webmaster/2025/10/Bing-Introduces-Support-for-the-data-nosnippet-HTML-Attribute/
20. https://webmaster.yandex.ru/blog/efficiency-alice

**有数据研究（本轮直读）**

21. https://ahrefs.com/blog/ai-overviews-reduce-clicks/
22. https://ahrefs.com/blog/ai-overviews-reduce-clicks-update/
23. https://ahrefs.com/blog/ai-overview-triggers/
24. https://ahrefs.com/blog/how-to-track-ai-overviews/
25. https://ahrefs.com/blog/ai-overview-change/
26. https://ahrefs.com/blog/short-vs-long-content-in-ai-overviews/
27. https://ahrefs.com/blog/do-ai-assistants-prefer-to-cite-fresh-content/
28. https://ahrefs.com/blog/mention-types-ai-visibility/
29. https://ahrefs.com/blog/ai-search-traffic-by-page-type-ahrefs/
30. https://www.semrush.com/blog/semrush-ai-overviews-study/
31. https://www.semrush.com/blog/ai-visibility/
32. https://www.semrush.com/blog/ai-search-seo-traffic-study/
33. https://ppc.land/researchers-find-google-ai-overviews-cut-publisher-clicks-39-8/
34. https://www.growth-memo.com/p/ai-search-meta-analysis-q4-2026
35. https://www.tryprofound.com/blog/chatgpt-reddit-youtube-citations
36. https://aisearch.similarweb.com/blog/gen-ai-stats/
37. https://blog.adobe.com/en/publish/2025/03/17/adobe-analytics-traffic-to-us-retail-websites-from-generative-ai-sources-jumps-1200-percent
38. https://arxiv.org/abs/2311.09735
39. https://www.authoritas.com/blog/ai-overview-user-intent-research

**被拦 / 未复现（仅作背景）**

40. https://www.pewresearch.org/short-reads/2025/07/22/google-users-are-less-likely-to-click-on-links-when-an-ai-summary-appears-in-the-results/ （超时）
41. https://sparktoro.com/blog/in-2026-less-than-one-third-of-google-searches-still-send-a-click/ （403）
42. https://www.seerinteractive.com/insights/aio-impact-on-google-ctr-september-2025-update/ （403）
43. https://www.gartner.com/en/newsroom/press-releases/2024-02-19-gartner-predicts-search-engine-volume-will-drop-25-percent-by-2026-due-to-ai-chatbots-and-other-virtual-agents （403）
44. https://surferseo.com/blog/query-fan-out-impact/ （重定向且正文 JS 渲染）
45. https://doi.org/10.2139/ssrn.6652059 （仅搜索摘要）
46. https://doi.org/10.2139/ssrn.6164926 （仅搜索摘要）

### 6.2 对首轮草稿的勘误（本轮修正）

| 项目 | 首轮草稿 | 本轮直读结果 |
|---|---|---|
| AI 优化指南最后更新 | 2026-07-15 UTC | **2026-07-10 UTC** |
| AI 功能文档最后更新 | 2025-12-31 | **2025-12-10 UTC** |
| Core Web Vitals 最后更新 | 2025-12-18 | **2025-12-10 UTC** |
| Semrush AIO 研究 | 2025-07、10 万+10 万词、AIO 长度 119/91 词 | 本轮取到的是 **2025-12-15 刷新版：10M+ 关键词**；旧版数字本轮未复核，故正文改用刷新版 |
| Ahrefs 新闻类 AIO 触发率 | 6% | 同一篇另有 **15.1%**，并列标注 |
| Ahrefs 时效性"AI 平均 1,064 天" | 作为正文数据 | 本轮未在正文取到，改用平台天数表 |
| Surfer fan-out 全部数字 | 作为"有数据"引用 | 本轮**未复现**，降级为未验证并改用 SSRN 摘要 |
| 章节完整性 | 止于 §5.2（Yandex），缺 §6+ | 本轮补齐 §2 对照、§3 伪需求、§4 台账、§5 优先级、§6 附录 |

### 6.3 与项目内文档的衔接

- `docs/research/user-needs-web.md` 的需求编号 N01–N30 与本报告的 T01–T30 **不是同一编号体系**：前者是用户需求，后者是趋势证据；N12 的 P0 口径冲突对应本报告 §2.2 的 P0 缺口。
- `docs/integration/ACCEPTANCE.md` 的 Finding 契约、计分/展示分离、GEO 伪精确数字防护是承接本报告的制度基础，不需要另起炉灶。
- `docs/competitive/ultimate-seo-geo.md` §6 与 `docs/competitive/fire-your-seo-agency.md` §8 的噱头甄别结论与本报告 §3 一致。
- 本轮**未修改任何其他文件，未执行 git 提交**。

---

逻辑检查完成，未发现明显漏洞。剩余风险点：Pew / Sparktoro / Seer / Gartner / Surfer fan-out 五类数字本轮无法直读原文，已在 §0.2、§4、§6.1 分别标注；Bing AI Performance 的公开 API 存在性未核实，接入前需单独确认。
