# FixFirst（go_seo）性能优化与 SEO 精度加固任务书

- **文档编号**：`06-ui-perf-and-seo-hardening-spec`
- **基线提交**：`f13a06d`（`perf(ui): 内容面板改为后台加载并缓存到 SQLite`）
- **面向对象**：第三方实施团队 / 工程师
- **验收方式**：第三方按本文逐项交付代码、测试与性能证据包，由委托方（及评审模型）按第 5 节验收门禁逐项审查签收。

---

## 1. 背景与总体目标

FixFirst 桌面端采用 `github.com/egoist/mygo`（Immediate-Mode 即时模式 GUI），每次鼠标移动、悬停、滚轮滚动与输入均会触发 `Shell.Render(c)` 重绘整棵视图树。近期虽已对部分页面做过缓存改造，但多个核心面板仍存在**每帧同步查询 SQLite / 读盘 / 反序列化 JSON / O(N²) 算图**、**单连接 SQLite 读写锁竞争**以及**长列表未虚拟化**等问题，导致实际交互明显卡顿。

同时，底层技术 SEO 规则与 GEO 工作流存在几处与真实 Googlebot / 现代站点标准偏差的明确缺陷（如 JSON-LD `@graph` 误报、`robots.txt` 5xx/429 `Deferred` 丢失、中文 Title 像素截断失准、GEO 未提及被误计为 `Unclassified` 等）。

本任务书分两个阶段共 **7 个工作包（WP-01 ~ WP-07）**：
- **阶段 A（P0，优先交付）：UI 交互卡顿彻底治理**（WP-01 ~ WP-03）
- **阶段 B（P1，紧随交付）：技术 SEO 规则精准度与 GEO 闭环加固**（WP-04 ~ WP-07）

---

## 2. 实施红线与通用约束（违反即退回）

1. **禁止造假与静默降级**：异步加载未就绪时必须显式展示加载态或陈旧缓存提示，严禁把未加载/失败伪装成 `0` 或空数据。
2. **禁止破坏既有契约**：不得修改冻结的 CLI/MCP/28 报告契约语义，不得删除或弱化现有测试断言来绕过门禁。
3. **并发安全必须过 `-race`**：所有新增后台 goroutine、channel、状态快照与取消逻辑必须通过 `go test -race`，防止切站/切换授权/离开页面后迟到回包污染当前状态。
4. **保持既有风格与代码规范**：通过 `gofmt`、`go vet`、`go build ./...`；延续项目已确立的 `content.go` 后台加载模式与 `contracts` 错误口径。
5. **不引入不必要的外部重依赖**：SQLite 继续使用 `modernc.org/sqlite`，桌面列表虚拟化优先使用 `mygo/ui` 原生能力。

---

## 3. 阶段 A：UI 交互卡顿彻底治理（WP-01 ~ WP-03）

### WP-01：SQLite 读写分离，消除后台写事务阻塞 UI 读

- **涉及文件**：`internal/localdb/db.go` 及只读查询调用点
- **现状问题**：`internal/localdb/db.go:31` 对全局唯一 `*sql.DB` 设置了 `db.SetMaxOpenConns(1)`。虽然已启用 WAL，但所有并发读仍被迫与后台写入（概览写缓存、自动化调度器更新任务、研究入库、知识库导入）争抢同一条连接，导致 UI 读取时卡顿甚至短时假死。
- **实施要求**：
  1. 保留现有 `Open(path)` / `OpenDefault()` 的单写连接语义（`SetMaxOpenConns(1)`）以确保写操作串行、不触发写锁冲突；
  2. 新增只读连接池入口（例如 `OpenReadOnly(path string) (*sql.DB, error)` 与 `OpenReadOnlyDefault() (*sql.DB, error)`），使用 `_pragma=query_only(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)`，连接池允许并发读（如 `SetMaxOpenConns(4)`，`SetMaxIdleConns(4)`）；确保只读池初始化前已完成表迁移；
  3. 高频读路径（任务列表/计划列表读取、排名查询、知识库列表/检索/Wiki、记忆检索、API 缓存读取、单站档案读取）优先使用只读连接池，写路径继续走写连接。
- **验收标准**：
  - 新增单元测试 `internal/localdb/db_rw_test.go`：在写连接开启事务并持有未提交写入期间，通过只读连接并发执行读查询，全部成功且无 `SQLITE_BUSY` 报错、不被写事务阻塞；
  - `go test ./internal/localdb/... -race -count=1` 全部通过。

---

### WP-02：彻底消除 `Render()` 主线程同步 I/O、查库与重复计算

- **核心硬指标**：任何面板的 `Render()` 主线程路径上，**禁止同步 SQLite 查询、禁止同步磁盘文件读取、禁止同步 `json.Unmarshal` 大对象、禁止同步进程探测**。所有读取改为后台 goroutine + 代际令牌（防旧结果回写）+ 内存快照 + `c.Invalidate()`。
- **逐项整改清单（全部必做）**：

  1. **站点组合页（`internal/ui/sites.go`）**：
     - 消除 `renderSitePortfolioStats`（L395）和 `renderSitePortfolioList` 循环内 `latestSiteTask`（L196、L414）的 **N+1 全表 `Automation.List()`**；改为读取 WP-02.2 的内存任务快照及预聚合的 `latestBySite map[string]automation.Task`。
     - 修复 `sites.go:160-161` 每帧调用 `list.setRows(rows)` 导致 `detailList.valid` 每帧被重置（`site_detail_list.go:36-38`）的问题：仅当站点列表内容/版本实际变更时才更新 `setRows`，确保普通重绘、hover、翻页不重新筛选与排序。

  2. **自动化页与警报页（`internal/ui/automation.go`、`internal/ui/alerts.go`、`internal/ui/shell.go`）**：
     - 在 `Shell` 中建立统一的自动化只读快照状态（缓存 `presets`、`tasks`、`schedules`、`latestBySite` 及派生并已排序好的 `alerts`）；
     - 首次进入或收到 `Automation.SetOnChange` 回调（合并/节流高频回调，避免任务跑步骤时风暴式刷新）或手动增删计划后，在后台 goroutine 刷新快照并 `c.Invalidate()`；
     - `renderAutomation` 和 `renderAlerts` 仅读取内存快照，每帧 0 次 SQLite 查询、0 次 JSON 解析、0 次全量排序。

  3. **排名页（`internal/ui/rankings.go`）**：
     - 移除 `renderRankings`（L58-59）每帧同步调用 `ListKeywords` 与 `rankPairs`/`RecentPairs`；
     - 按 `siteKey` 维护异步加载快照（缓存 `keywords`、`pairs` 及统计数），仅在进入面板、切换站点、新增/删除关键词或付费检查完成后触发后台重载。

  4. **知识库页与记忆页（`internal/ui/knowledge.go`、`internal/ui/memory.go`）**：
     - 移除 `resolveDocumentKB`（L67）每帧同步 `ListKnowledgeBases`、`renderKnowledgeQA`（L114）每帧同步 `aicfg.Load()`、`renderDocumentCenter`（L476）每帧同步 `CountByCategory`、`renderDocumentList`（L553）每帧同步 `Documents.List`；全部改为按 `(siteKey, kbID, category)` 缓存的异步快照，在文档/知识库写操作完成或切站/切库时失效并后台重载；
     - **重点修复**：移除 `renderKnowledgeWiki`（L332）每帧同步调用 `Documents.Wiki()` 重建文档共现关系图，改为按 `(siteKey, kbID)` 后台异步构建并缓存 `WikiGraph`，仅在文档变更后失效；
     - 移除 `renderMemoryCenter`（`memory.go:38`）每帧同步调用 `Memory.Search(s.memoryQuery, 30)`；改为仅当 `memoryQuery` 变化（带 150ms 级别防抖）或新增笔记/同步任务后，在后台 goroutine 执行搜索并回传结果。

  5. **概览页与跨站对比（`internal/ui/overview.go`、`internal/ui/portfolio_compare.go`）**：
     - `portfolio_compare.go:85` 停止每帧调用 `json.Marshal` 拼缓存 key（改为 `strings.Builder` 拼接，实际发起请求时再序列化 `params`）；
     - `portfolio_compare.go:149` 停止每帧对 `result.Data` 做 `json.Unmarshal`，改为在后台 goroutine 收到结果时解码一次，直接缓存 `*portfolioCompareView` 与预格式化表格行；
     - `overview.go:579`（`renderTrendChart`）与 `overview.go:399-481`（`renderCompareChart`）停止每帧重复 `time.Parse("2006-01-02", ...)` 及在 `Draw` 回调内每帧构建 `byDate` map；在快照更新时预计算绘图所需坐标/点列。

  6. **切站 / 单站档案 / 设置 / Skills 切换零顿挫（`internal/ui/shell.go`、`internal/ui/site_detail_data.go`、`internal/ui/settings.go`、`internal/ui/skills.go`、`internal/ui/panel_cache.go`）**：
     - UI 点击触发切站（`sites.go:205`、`shell.go:1350`）不再同步阻塞执行 `loadTasks`，改用异步 `beginSiteTasks`（注意兼容现有 `tests/ui` 直接调用 `SelectSite` 的测试行为，可提供 `SelectSiteAsync(c, siteID)` 给 UI 点击路径，或确保不破坏既有同步测试契约）；
     - `readDetailLocal`（`site_detail_data.go:32-83`）与 `readPages`（L86）改为后台 goroutine 加载，进入单站档案或切到“页面”标签立即显示加载态而不冻结窗口；
     - `panelCache`（`panel_cache.go`）升级支持异步 stale-while-revalidate：切换进入 Skills / 设置页时，若缓存失效或无缓存，立即触发后台加载（有旧值先展示旧值+刷新提示，无旧值展示加载态），不再在主线程阻塞读盘与探测 `SchedulerStatus()`。

- **验收标准**：
  - 新增回归测试 `internal/ui/render_perf_test.go`：注入带调用计数器的 fake 数据源（20 个站点、200 条任务、200 个关键词、100 篇文档、100 条记忆），在各面板进入并完成首次后台加载后，连续渲染 **30 帧**，断言以下接口在 30 帧内的同步调用次数严格等于 **`0`**：
    - `Automation.List`、`Automation.ListSchedules`
    - `Rankings.ListKeywords`、`Rankings.RecentPairs`
    - `Documents.ListKnowledgeBases`、`Documents.CountByCategory`、`Documents.List`、`Documents.Wiki`
    - `Memory.Search`
    - `Skills.ListSkills`、`Settings.LoadSettings`
  - 验证快速切站、切换标签、关闭弹窗后，迟到的后台回包不会覆盖新站点/新视图状态（沿用代际 token 测试）。

---

### WP-03：长列表虚拟化 / 严格分页与每帧渲染树瘦身

- **涉及文件**：`internal/ui/overview.go`、`internal/ui/reports.go`、`internal/ui/rankings.go`、`internal/ui/automation.go`、`internal/ui/alerts.go`、`internal/ui/knowledge.go`、`internal/ui/styles.go`
- **现状问题**：`internal/ui/` 完全未使用 `mygo/ui` 原生虚拟化列表（`ui.List` / `ui.ListState`），且大量列表无分页上限，每帧把数百行 `ui.Text` + `Tooltip` + `Divider` 全量送入文本排版与阴影绘制。
- **实施要求**：
  1. 对所有可能超过 30 行的列表/表格接入 `mygo/ui` 虚拟化列表（`ui.List` / `ui.ListState`）或统一复用 `detailList` 式分页窗口（单页 ≤ 25–50 行，保留清晰总数、当前页码与翻页控件），必须覆盖：
     - 概览页：跨站涨跌对比表、热门查询、热门页面、GA4 热门落地页；
     - 排名页：关键词列表；
     - 自动化页：任务列表；
     - 警报页：警报卡片列表；
     - 知识库页：文档列表、Wiki 分类文档列表、记忆召回列表。
  2. 优化高频绘制元素的阴影开销：对于密集列表项、小指标卡（如 `automationStat`、`overviewMetric`），移除逐项叠加的模糊 `Shadow`（保留 1px 清晰边框与层级背景色，保留 `nb-brutal` 主题既有硬边框风格），仅在主容器/抽屉/弹窗保留阴影。
  3. 编写基准测试 `BenchmarkShellRender`（覆盖 概览、站点组合、自动化、排名、知识库 5 个核心面板，在 20 站点 / 200 任务 / 200 关键词 / 100 文档规模下测试稳定帧耗时与内存分配）。
- **验收标准**：
  - 上述列表均不再把 > 50 行同时全量展开到非虚拟化 `ui.Column` 中；
  - 交付时提供 `BenchmarkShellRender` 优化前后对比报告，稳定状态单帧 `Render()` CPU 耗时目标 **`< 5ms/帧`**（常规 x86_64 桌面 CPU），且分配次数明显下降；
  - 7 套主题的视觉回归测试与 `tests/ui` 全部通过。

---

## 4. 阶段 B：技术 SEO 规则精准度与 GEO 闭环加固（WP-04 ~ WP-07）

### WP-04：修复 JSON-LD 解析与校验（支持 `@graph` / 数组 / `@context`）

- **涉及文件**：`internal/crawl/technical.go`、`internal/crawl/technical_audit.go`、`internal/crawl/technical_test.go`、`internal/crawl/technical_audit_test.go`
- **现状问题**：`ExtractJSONLD`（`technical.go:164-178`）仅反序列化为顶层 `map[string]any` 并要求顶层存在字符串 `@type`，导致所有使用 `@graph`（Yoast、Rank Math、Shopify、Next.js 主流输出）、顶层 JSON 数组 `[...]`、多类型数组 `@type: ["Article", "NewsArticle"]` 的合法页面均被误报为 `SPM-62` 无效结构化数据。
- **实施要求**：
  1. 重构 `ExtractJSONLD` 解析逻辑，正确支持全部 4 种合规 JSON-LD 结构：
     - 顶层对象 + 字符串 `@type`
     - 顶层对象 + 字符串数组 `@type`
     - 顶层对象 + `@graph: [...]`（递归展开所有有效实体节点）
     - 顶层 JSON 数组 `[ {...}, {...} ]`
  2. 在兼容既有 `JSONLDBlock` 结构体字段（`Valid`、`Type`、`Raw`）的基础上，新增结构化诊断字段：`Types []string`、`Context string`、`Error string`、`Warnings []string`。
     - 合法条件：JSON 语法有效 + 存在有效 `@context`（或兼容说明）+ 至少提取到一个非空 `@type`；
     - 区分报错原因：`invalid_json`、`missing_context`、`missing_type`；
  3. 增加常见 Google Rich Results 类型的核心必填/推荐属性检查（输出到 `Warnings`，不作为语法失败）：
     - `Article` / `NewsArticle` / `BlogPosting`：`headline`、`author`、`datePublished`、`image`
     - `Product`：`name`、`offers`（及 `price`/`availability`）
     - `BreadcrumbList`：`itemListElement`
     - `FAQPage`：`mainEntity`
     - `Organization`：`name`、`url`
  4. 更新 `TechnicalAudit` 中的 `SPM-62` 判定与证据文本，避免合法 `@graph` 站点被扣分；Rich Results 字段缺失仅产出 `Scored: false` 或低级别提示，不夸大严重度。
- **验收标准**：
  - 单元测试覆盖：单对象、多 `@type` 数组、Yoast/Shopify 风格 `@graph`、顶层数组、缺 `@context`、空 `@graph`、语法错误 JSON、Rich Results 缺字段提醒；全部通过。

---

### WP-05：修复 `robots.txt` RFC 9309 容错语义 Bug（5xx / 429 / 网络不可达）

- **涉及文件**：`internal/crawl/robots.go`、`internal/crawl/robots_groups_test.go`、`tests/integration/crawl_test.go`
- **现状问题**：
  1. `robots.go:70-78` 中 `lookup()` 调用 `robotsEvaluateRFC(entry.groups, ...)` 构造新 `robotsDecision` 返回时，**丢弃了 `entry.decision.Deferred` 与 `entry.decision.Reason`**。当 `robots.txt` 返回 500/503/429 时，`fetchRobots` 虽然标记了 `Deferred = true`，但 `lookup` 实际返回的是 `Allowed: true, Deferred: false`，导致 `fetch.go:346` 的 `robots_deferred` 保护形同虚设；
  2. `robots.go:104-111` 在网络不可达/超时/读取失败时采用 fail-open（“按允许处理”），与 RFC 9309 及 Googlebot 对不可达 `robots.txt` 暂缓抓取的规范相反。
- **实施要求**：
  1. `lookup()` 在计算路径规则前，优先检查 `entry.decision != nil && entry.decision.Deferred`：若为真，直接返回 `{Allowed: false, Deferred: true, Reason: entry.decision.Reason, Status: entry.decision.Status}`；
  2. `fetchRobots()` 遇到网络错误（非 `ctx.Err()` 主动取消）、读取响应体失败、HTTP 429 或 HTTP 5xx 时，统一返回 `Deferred: true, Allowed: false` 并写入明确 `Reason`；
  3. 明确保持 4xx（除 429 外，如 404/410/403）视为无 robots 限制（`Allowed: true, Deferred: false`），符合 RFC 9309 §2.3.1；
  4. 确保整站抓取遇到 `robots_deferred` 时，记录 `SkipRecord{Reason: "robots_deferred"}` 且不强行抓取该源站页面。
- **验收标准**：
  - 新增/补充单测与集成测试：覆盖 `robots.txt` 返回 200、404、410、429、500、503、连接被拒/超时 7 种场景，验证 429/5xx/网络失败均准确产出 `robots_deferred` 且目标页不被请求，404/410 正常抓取。

---

### WP-06：升级 Metadata 像素宽度检测（适配 CJK）与 Soft 404 / Hreflang 补强

- **涉及文件**：`internal/crawl/technical.go`、`internal/crawl/technical_audit.go`、`internal/crawl/parse.go`、`internal/crawl/rules.go`
- **实施要求**：
  1. **Metadata 像素宽度估算（`CheckMetadata`）**：
     - 保留原有字符计数语义或新增像素估算函数（如 `EstimatePixelWidth(text string) int`）：区分窄字符（`i l t 1 . ,`）、常规 Latin、宽大写字母（`W M`）与 CJK/全角字符（按约 1.8x–2.0x 基准宽计算，对应 Google SERP 桌面端 Title ~580–600px、Description ~920–960px 阈值）；
     - 扩展 `MetadataCheck` 字段（如 `TitlePixelWidth`、`DescriptionPixelWidth`、`TitleChars`、`DescriptionChars`），当字符数或估算像素宽任一超限时触发 `TitleTooLong` / `DescriptionTooLong`；确保中文 32+ 字标题能准确告警，英文 55 字符短标题不误报。
  2. **Soft 404 扩充（`IsSoft404`）**：
     - 保持纯 DOM 解析驱动（禁止正则扫原始 HTML）；
     - 在现有 `"404" / "not found"` 基础上，支持组合判定：HTTP 2xx +（标题/H1 含错误词如 `404`、`not found`、`page not found`、`不存在`、`找不到`、`找不到该页面`；或正文极短如 < 80 词且命中 `0 results`、`no results found`、`product not found`、`this page could not be found`、`该页面不存在`、`商品已下架` 等明确无内容提示）；
     - 必须以正反样本测试集（含正常短落地页、关于我们页、真实软 404 页、讨论 “HTTP 404 错误如何排查” 的正常技术文章）验证无明显误报。
  3. **Hreflang 补强（`CheckHreflang`、`VerifyHreflangReciprocal`）**：
     - 在解析阶段支持从 HTTP `Link` 响应头提取 `rel="alternate"; hreflang="..."` 并合并进候选集合（标注来源 `html-head` / `http-header`）；
     - 新增 BCP 47 语言/地区码校验（合法示例：`x-default`、`en`、`en-US`、`zh-Hans`、`zh-Hant-TW`、`es-419`；非法示例：`en-UK`、`zh_CN`、空字符串、非法格式），在 `HreflangCheck` 中暴露 `InvalidLangs []string` 并在 `TechnicalAudit` 输出明确 finding；
     - 修正 `VerifyHreflangReciprocal` 逻辑。**现有签名为 `func VerifyHreflangReciprocal(a, b map[string]string) bool`（`internal/crawl/technical.go:74`），是两参数 map 形式，而非逐语言的六参数形式**；改造时保留该签名或平滑演进，并同步更新 `internal/crawl/technical_test.go:63-66` 两处调用点。当前实现遍历两侧 map 做严格双向全等，任一侧多声明了对方未声明的第三方语言即返回 `false`，属误判。正确语义应为：**A 中每个 `hreflang` 条目（`x-default` 除外）若其目标 URL 指向 B 页面，则 B 必须存在反向指向 A 且语言码与规范化 URL 一致的条目**；与对方无关的额外语言项不参与判定，重复 key 以最后一次声明为准。
- **验收标准**：
  - 单元测试覆盖中英文 Title/Description 像素估算边界、技术文章谈论 404 不被误判为 Soft 404、HTTP Link 头 hreflang、BCP 47 非法语言码拦截、双向互指准确判定。

---

### WP-07：打通 GEO `ai_answers` 归一化解析并修复 `Unclassified` 统计 Bug

- **涉及文件**：`internal/skills/native/geo.go`、`internal/skills/native/geo_test.go`（**该目录当前无任何 `_test.go`，此文件为新建**）、`tests/contract/native_workflows_test.go`（现有 `TestNativeGeoSummary` 位于该文件第 262-263 行，改造后必须保持通过）
- **现状问题**：
  1. `geo.go:154-159` 存在严重统计逻辑 Bug：`if record.Mentioned { ... } else { summary.Unclassified++ }`——任何明确未被提及（`Mentioned: false`）的正常监测记录都会被错计为 `Unclassified`，导致汇总状态永久变成 `partial`；
  2. `geo.go:64-76` 调用 `research.ai_answers` 后只把原始 JSON 字符串塞进 `Source`，没有解析 `parseAIAnswers`（`internal/providers/dataforseo/actions.go:672-695`）已提取的 `url`、`domain`、`title`、`markdown` 字段。
- **实施要求**：
  1. 修复 `GeoRecord` 分类语义：增加显式标记（例如 `Classified *bool` 或 `Unclassified bool`，并在兼容旧 JSON 输入时约定：若未提供该字段且 `Source` 为空/为手动输入记录则视为已分类；若显式标注未分类或解析失败才计入 `Unclassified`），彻底消除把“已确认未提及”当“未分类”的缺陷；
  2. 实现确定性解析函数 `normalizeAIAnswersRecord(site string, brandAliases []string, question, date string, raw json.RawMessage) (GeoRecord, bool)`：
     - 支持 `site` 为 `sc-domain:example.com` 或 `https://www.example.com/`，归一化为裸主域（如 `example.com`）；
     - 解析 `outcome.Data` 中的行列表（兼容 `{rows: [...]}` 与直接数组 `[...]` 两种包络）；
     - `Cited`：任一行 `domain` 或 `url` 的 host 等于主域或为其子域（`strings.HasSuffix(host, "."+root)`）；
     - `Mentioned`：`Cited == true` 或 `markdown` / `title` 中不区分大小写命中主域或 `brandAliases`；
     - `Competitors`：提取非本站的去重引用域名列表（按字母稳定排序）；
     - 仅当 JSON 无法识别或无任何可解析结构时标记 `Unclassified = true` 并保留清晰 warning；
  3. 同步更新 `summarizeGeo` 中的比例分母：在有未分类行时明确标注覆盖范围，确保全部分类成功（即使 `Mentioned == false`）时返回 `StatusComplete` 而非 `StatusPartial`。
- **验收标准**：
  - 新增单元测试覆盖：① 命中引用与提及；② 仅正文提及未引用；③ 已解析但未提及未引用（断言 `Unclassified == 0` 且 `status == complete`）；④ 竞品域名提取与去重；⑤ 畸形/未知 schema 降级为 `Unclassified = 1` 且 `status == partial`；⑥ 现有 `TestNativeGeoSummary`（**位于 `tests/contract/native_workflows_test.go:263`，不在 `internal/skills/native/` 下**）全部通过，即 `go test ./tests/contract -run '^TestNativeGeoSummary$' -count=1` 通过。

---

## 5. 交付物与最终验收门禁

### 5.1 第三方必须提交的交付清单
1. **代码与测试变更**：按 WP-01 ~ WP-07 清晰拆分的 commit 或 PR 说明，逐条列出对应修改文件与新增测试。
2. **自动校验日志**：运行以下全部命令的完整原始输出：
   ```bash
   gofmt -l cmd internal migrations tests
   go vet ./...
   go build ./...
   go test ./internal/localdb/... ./internal/ui/... ./internal/crawl/... ./internal/skills/... ./internal/reports/... -race -count=1
   go test ./internal/ui -run TestRenderNoPerFrameIO -v -count=1
   go test ./internal/ui -bench BenchmarkShellRender -benchmem -count=3
   go test ./tests/ui ./tests/contract -count=1
   MYGO_SEO_REQUIRE_FULL_COVERAGE=1 go test ./tests/contract -run '^TestMatrixCoverage$'
   ```
   > 若本地无运行中的 PostgreSQL，允许单独标注 `tests/integration` 中依赖 PG 的用例状态，但所有不依赖 PG 的包测试、UI 测试、契约测试与 `-race` 测试必须 **100% 通过**。
3. **性能对比报告**（Markdown 表格）：记录 WP-02/WP-03 改造前后 5 个核心面板的 `BenchmarkShellRender` 帧耗时（ns/op、allocs/op）及 30 帧同步 I/O 调用次数（改造后须为 `0`）。

### 5.2 委托方（后续）验收标准
验收将按以下 4 个维度逐条核查，任一 P0 项未达标不予签收：
1. **静态与并发门禁**：上述 8 条命令在验收机复跑全部通过，无 data race，无新增 `planned` 或被削弱的断言。
2. **零主线程 I/O 审查**：人工走查 `internal/ui/` 全部 `render*` 入口，确认无遗漏的同步 SQLite/磁盘/大对象 JSON 解码调用；`TestRenderNoPerFrameIO` 非空壳、真正拦截所有目标数据源方法。
3. **实机交互体感**：运行 `go run ./cmd/desktop`，在真实数据下快速切换 概览 / 站点组合 / 自动化 / 警报 / 排名 / 知识库 / 设置，滚轮快速滚动、鼠标划过表格、切站、打开单站档案、后台运行自动化任务期间前台操作，均无卡顿与假死。
4. **SEO 精度复核**：使用真实 `@graph` JSON-LD 样本、中文超长 Title 样本、5xx/429/断网 `robots.txt` 夹具、合法/非法 BCP 47 hreflang 样本以及 `ai_answers` 真实结构样本复跑校验，结果与第 4 节预期完全一致。
