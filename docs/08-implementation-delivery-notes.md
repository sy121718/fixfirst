# 交付说明：UI 性能与 SEO 精度加固

对应任务书：`docs/06-ui-perf-and-seo-hardening-spec.md`
配套结项报告：`docs/07-wp03-list-paging-report.md`

本文记录实际交付内容、与任务书的偏差、已知限制与验收证据。凡任务书未写而实施中新增或调整的决定，均在第 2 节列出。

---

## 1. 交付范围

| 工作包 | 状态 | 主要交付 |
|---|---|---|
| WP-01 SQLite 读写分离 | 完成 | `localdb.OpenReadOnly` / `OpenReadOnlyDefault`（`query_only(1)`、4 连接、`ensureMigrated`）；`LocalDataCache` 读路径接入只读池；`db_rw_test.go`、`db_reader_isolation_test.go` |
| WP-02 Render 零同步 I/O | 完成 | `snapshotState[T]` 骨架（代际令牌 + stale-while-revalidate）；10 个面板全部改为后台加载；`render_perf_test.go` 闸门 |
| WP-03 长列表分页 + 帧耗时 | 完成（改走分页） | `pagedList` 组件；排名、自动化、文档、Wiki、概览（查询/翻页/落地）、警报、站点组合、记忆共 9 处分页接入；`render_bench_test.go`（含 `-整表` 同 run A/B 子基准） |
| WP-04 JSON-LD 解析 | 完成 | `expandJSONLD`（顶层数组 / `@graph` / 数组型 `@type` / `@context`）；Rich Results 必填字段进 Warnings |
| WP-05 robots RFC 9309 | 完成 | `lookup()` 保留 `Deferred`；5xx/429/不可达统一 `robots_deferred`；4xx 保持 allowed |
| WP-06 Metadata / Soft404 / hreflang | 完成 | CJK 像素宽度估算；Soft404 纯 DOM 三档判定；`IsValidHreflang` + `SPM-68`；HTTP `Link` 头 hreflang 解析与接线 |
| WP-07 GEO ai_answers | 完成 | `Classified *bool` 三态；`Unclassified` 独立计数；`MentionRate` 分母修正；`normalizeAIAnswersRecord` 确定性解析 |

---

## 2. 与任务书的偏差（全部经实施方判断后调整）

### 2.1 WP-01：`db.go` 的单连接位置

任务书写 `db.go:31` 的 `SetMaxOpenConns(1)`。实际代码中该调用位于 `Open()` 内部——**每次调用 `Open()` 都会返回一个独立的写连接池**，真正被复用为单例的是 `OpenDefault()` 里的 `defaultDB`。因此"保留单写连接"这一条的正确表述是：*默认库入口复用单写连接单例，`OpenReadOnly` 的只读池与之分离*。实施按此语义落地，未改动既有 `Open()` 行为。

### 2.2 WP-02：单站档案的 200ms 有界首帧等待

任务书要求"单站档案改为后台加载"。实施做到了后台读盘，但保留了**首帧最多 200ms 的有界等待**（`site_detail.go` 的 `detailFirstWait`），而非完全异步返回。

原因：4 个既有 `site_detail_test.go` 用例依赖"首帧同步就绪"的断言。原实现是 **8 秒同步阻塞**（代码常量 + 一次实测确认，非基准测量），200ms 有界等待已把最坏情况降了一个数量级；且它不是同步 I/O——后台 goroutine 在读，UI 线程只是等 channel（`localWaited` 保证只等一次，之后的帧只做非阻塞收取）。

改动既有断言的风险大于收益，故取此折中。

### 2.3 WP-03：采用严格分页，不做真虚拟化

任务书原文允许「虚拟化 **或** 严格分页」。实施选择严格分页，理由：

- 全站只有一个页面级滚动容器 `ui.Scroll(c).Grow(1)`（`internal/ui/shell.go:1104`），所有面板都挂在里面。
- `mygo@v0.10.0/ui` 的 `ui.List` 依赖"有限视口高度"，`plan()`（`ui/list.go:765`）用 `e.st.h` 定可视区。嵌进页面级 Scroll 后内容区高度等于内容总高，`plan()` 会把全部行算进可视区，虚拟化失效。
- 要真用它必须先改 `shell.go` 的滚动结构，成本与风险都远高于分页。

**分页覆盖 8 个面板、9 处 `pagedList`**：排名、自动化、文档、Wiki（按分类一组一份）、概览（查询列表 / 结果翻页 / 落地列表三处）、警报、站点组合、记忆（见第 3 节基准）。第二批（概览/警报/记忆）是验收方驳回 P0-3 后补做的，起因见 §8。

### 2.4 WP-03：Wiki 按分类分组、每组独立页码状态

`Shell` 新增 `wikiPages map[string]*pagedList`，每个分类组一份页码状态，所有分类同帧可见。

不做成"单个共享 pagedList"的原因：共享一个 `page` 时，同帧内后面的组会 `SetTotal` 把前面的组夹回第 1 页，页码根本留不住。

分页控件的 `Label` 带分类名（`wikiPagerName`），保证同帧多个 pager 的 `Label` 唯一。

### 2.5 WP-03：Shadow 瘦身不做

任务书 WP-03 列了"阴影瘦身"。实测后**放弃**：

- `Shadow()` 在构建期只是 `e.shadows = append(...)`（`mygo@v0.10.0/ui/element.go:1732`），不分配、不栅格化。
- `BenchmarkShellRender` 走无头 `Tester` 的帧管线（layout + 构建 + 绘制调用），**不进光栅化**，所以这条链路结构上测不到阴影成本。`-benchmem` 删除前后 `allocs/op` 完全相同即为证。
- 交错 A/B 三组九样本，逐组配对降幅符号不一致（整机 −20.2% / −3.0% / −25.7%），属测量噪声。
- 代价（卡片失去 3px 柔和投影，只剩 55% alpha 描边）是全站 52 处调用点共享的真实视觉退化。

结论：不值得。`styles.go` 未改动（`md5sum` 逐字节一致）。

### 2.6 WP-03：警报面板已分页（原"不分页"结论作废）

**原结论作废。** 初版写的是"警报面板不分页"，依据是 `BenchmarkShellRender/警报` 的 0.113–0.125 ms/帧——但那份夹具里**警报是 0 条**，测到的是空态页。验收方驳回后改用真实规模夹具（100 条告警整表）：**整表 0.84 ms/帧、分页后 0.30 ms/帧**（强度：中，真实规模夹具的首轮测量；同 run A/B 复跑为 −67.3%，强度强，见 §3.2），真实开销约为初版数字的 **7 倍**，结论直接反转。

教训写在这一节，因为它比数字重要：**夹具规模不对时，越精确的数字越危险**。空态页让一个 0.84 ms 的面板看起来像 0.12 ms，于是"不值得分页"的判定成立；同一份基准换真实数据后，它恰恰是收益最大的面板之一（−67.3%，见 §3.2）。

改造：警报列表接入 `alertsPage`（与排名/自动化/文档同一套 `pagedList`），默认单页 20 条，翻页与筛选复位逻辑与其它列表面板一致。

### 2.7 WP-06：`SPM-68` 的口径与 HTTP `Link` 头 hreflang

`SPM-68` 是 **"hreflang 语言码不符合 BCP 47"**（`internal/crawl/technical_audit.go:125-128`），由 `CheckHreflang` 汇总的 `InvalidLangs` 触发，严重度 medium、参与计分。**这条规则与声明来源无关**：HTML `rel=alternate` 与 HTTP `Link` 头里的非法语言码走同一条规则、同一档严重度。

HTTP `Link` 头解析（`internal/crawl/parse.go:228-277`，候选标记 `Source = "http-header"`）只做一件事：把 Link 头里的 hreflang 候选并入页面候选集合，使 `InvalidLangs` 能带上来自 HTTP 头的非法语言码。**没有为 Link 头单独新增规则码**——自指检查仍走 `SPM-26`（hreflang 集合不包含自身）、x-default 仍走 `SPM-27`、非法语言码仍走 `SPM-68`；即 Link 头 hreflang 复用这三条既有规则，只是多了一个证据来源。

同步更新 `docs/integration/03-audit-geo-mapping.md` 的统计口径（67 → 68，页面级 43 项为 `SPM-26..68`）。补登的是 `SPM-68` 这条**规则本身**（HEAD 无此规则码），不是"Link 头专用规则"。

`tests/contract` 的 `TestMatrixCoverage` 读 `docs/reference/contract-manifest.json`，不校验 finding 规则码，故新增 `SPM-68` 未触发契约扩展。

---

## 3. 性能数据

### 3.1 WP-02 验收闸门

`internal/ui/render_perf_test.go` 的 `TestRenderNoPerFrameIO`：稳态连续 30 帧内，10 个面板对 11 个数据源方法的调用次数**严格为 0**。

```
--- PASS: TestRenderNoPerFrameIO (0.46s)
    --- PASS: .../概览 .../站点组合 .../自动化 .../警报 .../排名
    --- PASS: .../知识库/文档资料 .../知识库/知识_Wiki .../知识库/记忆笔记
    --- PASS: .../Skills .../设置
```

### 3.2 WP-03 分页前后对比

数字分两批，**口径不同、强度不同，引用时必须带强度标注**。

**第一批（排名 / 自动化 / 文档）—— 强度：中。** 两个构建、不同时段的配对测量，`-count=3` 取中位数。跨 run 有漂移，故只作中等强度证据。

| 列表 | 改造前 | 改造后 | 降幅 | 内存 | 分配 |
|---|---|---|---|---|---|
| 排名 | 3.796 ms | **0.4621 ms** | −87.8%（8.2×） | 5725 → 2925 B | 262 → 85 |
| 自动化 | 2.632 ms | **0.9000 ms** | −65.8%（2.9×） | 2856 → 2937 B | 75 → 78 |
| 文档 | 0.964 ms | **0.310 ms** | −68% | 11449 → 6323 B | 447 → 207 |

**第二批（概览 / 警报 / 记忆）—— 强度：强。** `BenchmarkShellRender` 的 `-整表` 子基准把 `pageSize` 设成 `1<<20`（`internal/ui/render_bench_test.go:101-114`），**同一 run 内 A/B**：同一份夹具、同一机器状态、紧邻执行，排除跨 run 漂移。`-benchtime=100x -count=3` 的独立复跑结果：

| 面板 | 分页 | `-整表` | 降幅（强度：强） |
|---|---|---|---|
| 概览 | 1.712 ms | 2.938 ms | **−41.7%** |
| 警报 | 0.4322 ms | 1.321 ms | **−67.3%** |
| 记忆 | 0.3445 ms | 1.025 ms | **−66.4%** |

同批次的其它子基准（**绝对值，强度：弱**——只反映这一次运行的机器状态）：整机 1.422、站点组合 0.7743、自动化 0.5726、排名 0.5615、知识库 0.5341 ms/帧。

**绝对值不可跨 run 比较，降幅可以。** 实例证据：验收方独立复跑（`-benchtime=100x -count=3`，机器上有其它负载）整机 **1.422 ms**，而实施方报 **0.878 ms**，差 1.6 倍；但同 run 内 A/B 的降幅两边几乎重合——概览 −41.7% vs −41.8%、警报 −67.3% vs −64.5%、记忆 −66.4% vs −64.5%。因此本文所有降幅都标注"同 run A/B"，所有绝对值都标注"强度弱"。

---

## 4. 门禁结果

最终收敛复跑（验收方独立执行，机器上仍有其它工作负载）：

| 项 | 结果 |
|---|---|
| `gofmt -l .` | 5 个 HEAD 既有债（清单见 §5.3），**本批新增/修改文件 0 债**，未变 |
| `go build ./...` | OK |
| `go vet ./...` | 无输出 |
| `go test ./internal/ui -race -count=1` | ok **259.288s** |
| `go test ./internal/crawl/... ./internal/localdb/... ./internal/skills/... ./internal/docbase/... -race` | 四个包全 ok |
| `go test ./tests/contract -count=1` | ok |
| `MYGO_SEO_REQUIRE_FULL_COVERAGE=1 go test ./tests/contract -run '^TestMatrixCoverage$'` | PASS（`implemented=220 planned=0 dependency_missing=5`） |
| `go test ./internal/ui -run 'TestRenderNoPerFrameIO' -v` | 10 个面板全 PASS，全部数据源方法调用次数 = 0 |

追溯：同一命令在实施过程中出现过 `222.551s` / `259.288s` 两档耗时，差异来自机器负载与并行工作包，不是回归；两次结果均为 `ok`。

---

## 5. 已知限制与既有债务

### 5.1 `BenchmarkShellRender` 不覆盖光栅化

该基准测的是**构建 + 布局**成本，不包含 GPU 绘制。因此 `<5ms/帧` 是**回归闸门**，不是真实帧率保证。若要量真实绘制成本，需换真渲染后端，或对 renderer 的 blur/裁剪区扩张单独计时。

一个正向推论：分页在真实帧率上的收益只会比基准更大——少构建 180 行就少 180 行的文本测量，而基线 profile 里 36% 恰好是字体度量（`cgocall` → libc/libfontconfig，**强度：中**，单次 pprof 采样，未做多次复测）。

### 5.2 `TestMatrixCoverage` 当前无收紧空间

`MYGO_SEO_REQUIRE_FULL_COVERAGE=1` 在当前数据下**不改变判定**：`planned=0` 已满足该环境变量唯一能收紧的维度。`dependency_missing=5` 是被允许的（环境依赖缺失，不算覆盖缺口）。若要让这条闸门真正有牙齿，需另行约束 `dependency_missing` 的上限。

### 5.3 gofmt 既有债（HEAD 上就不干净，本批未动）

```
internal/crawl/ssrf_test.go
internal/reports/contribution_report.go
internal/reports/portfolio_compare.go
internal/reports/portfolio_compare_test.go
internal/ui/verdict_test.go
```

判定依据：这 5 个文件既在 `gofmt -l` 里，又 `git status` 为空，且 `git show HEAD:<file> | gofmt -l /dev/stdin` 直接打印 `/dev/stdin`。

### 5.4 Wiki 多组渲染：分页后基准覆盖的是"当前页"

原句"多组渲染在基准中测不到"已不成立。Wiki 现已接入 `wikiPages map[string]*pagedList`（按分类分组、每组独立页码，见 §2.4），`知识库` 面板基准（0.5341 ms/帧，绝对值、**强度：弱**）测的是**分页后的单页渲染**：多组同屏时，每组只构建自己当前页的卡片。

真实开销结构：每组一次 `SetTotal`+`Window`+`PageInfo`（O(分类数)，8 组最多 8 次整数运算）+ 每组最多 20 张卡片。

限制说明在"测得的是当前页，不是全量"：要拿多组全量同屏的数字，得把知识库页也设成全量页大小——当前 `-整表` 子基准只覆盖概览/警报/记忆（`render_bench_test.go:150-156`），知识库不在其中。另外 `render_perf_test.go` 的 `perfDocuments` 仍未设置 `graph`，Wiki 的**零同步取数**闸门走的是空图分支；分页逻辑本身由 `knowledge_paging_test.go` 覆盖。

### 5.5 只读池与写连接的一致性

只读池使用 `query_only(1)`，与写连接共享同一 WAL 文件。只读连接看不到未提交的写事务（`db_reader_isolation_test.go` 断言 `count==0`）；跨连接的可见性由 SQLite WAL 的 checkpoint 机制保证，不额外引入一致性风险。

---

## 6. 测试资产清单

| 文件 | 覆盖 |
|---|---|
| `internal/ui/render_perf_test.go` | 10 面板 30 帧零同步取数 |
| `internal/ui/render_bench_test.go` | `BenchmarkShellRender` + 7 个子基准 |
| `internal/ui/paged_list_test.go` | `pagedList` 边界（越界、单页、空、pageSize≤0） |
| `internal/ui/rankings_paging_test.go` | 排名分页、末页部分行、删词后夹取 |
| `internal/ui/automation_paging_test.go` | 自动化分页、筛选复位、布局切换保页码 |
| `internal/ui/knowledge_paging_test.go` | 文档分页、Wiki 多组独立分页、作用域变化复位 |
| `internal/ui/overview_loading_test.go` | 趋势/对比图缓存失效（含中间日原地改写） |
| `internal/ui/portfolio_compare_test.go` | 跨站对比解码一次、空载荷、解码失败 |
| `internal/localdb/db_rw_test.go` | 只读池 `query_only`、迁移、写拒绝 |
| `internal/localdb/db_reader_isolation_test.go` | 写池饱和时只读池不阻塞、看不到未提交数据 |
| `internal/ui/live_cache_inject_test.go` | 注入 store 时读路径不越界 |
| `internal/crawl/robots_semantics_test.go` | RFC 9309 语义 + 全链路 deferred |
| `internal/crawl/hreflang_test.go` | Link 头合并、BCP 47 校验、双向互指 |
| `internal/crawl/jsonld_test.go` | `@graph` / 顶层数组 / 数组型 `@type` / `@context` |
| `internal/crawl/metadata_pixel_test.go` | CJK 像素宽度截断 |
| `internal/skills/native/geo_test.go` | GEO 三态分类与引用归一化 |

---

## 7. 协作过程中的方法学结论

以下四条来自本轮实施与返工中暴露的真实问题，记备后续参考。

1. **判"是不是同一份快照"要按全量值比较，且缓存必须持有副本。** 只比较指针不够（对象可能被原地改写），只做全量比较也不够（缓存持同一个切片 header 时，两边看同一底层数组，比较恒等）。必须 `append([]T(nil), src...)` 复制。

2. **一次 `tt.Frame()` 可能渲染多帧。** `mygo/ui` 的 `Tester.settle()` 是循环：后台 `Invalidate()` 会置位 `requested` 并继续 `runFrame()`。任何"用户动作标志"必须用掉即复位（`atomic.Bool.Swap(false)`），任何"每帧次数"断言必须改成"每次动作事件恰好一次"。

3. **测试依赖实现细节，比代码本身错更难发现——因为它是绿的。** 这轮返工里同一个病出现了**四次**：

| 测试 | 依赖的实现细节 | 后果 |
|---|---|---|
| `overviewFingerprint` 采样首尾 | 缓存持同一切片 header（别名） | 原地改写后连全量比较都恒等，漏判 |
| `TestOverviewSiteLoadStopsWithoutAuthorization` | 一次 `Frame()` 只渲染一帧 | `settle()` 循环把"一次重试"变成三次加载，计数断言红 |
| `panel_cache_swr_test.go` | `load()` 会阻塞 200ms | 靠"等"把后台 goroutine 等出来才读到计数；修掉阻塞等待后该断言立刻失效 |
| `TestRenderNoPerFrameIO` 的 30 帧 | 站点组合有 15s TTL | 30 帧落在 TTL 内，同步查库一次都没触发，闸门"绿得没有意义" |

   结论句：**绿色测试给出的"已完成"信号，其可信度等于"该测试断言的是对外行为还是内部时序"。** 上表四个用例当时全绿，其中三个把 bug 藏了整轮。

   本轮找到的对策是**用闸门代替计数**：`wp07` 的 `gatedPortfolioAutomation`（`internal/ui/sites_snapshot_test.go:28-60`）让后台 `List()` 卡在闸门上——只要有同步取数，`Frame()` 就永远挂住，测试超时失败；而计数断言可以被缓存 TTL、被一次渲染多帧、被 goroutine 调度骗过，闸门不会。凡"某面板不得同步取数"这类断言，优先用闸门。

4. **实现约束不是需求约束。** 当实现层的字段/接口限制与需求冲突时，应扩实现，不应拿限制去改需求。本轮曾出现"因为 `Shell` 只有一个 `wikiPage` 字段而把 Wiki 从多分类同屏改成分类下拉"，已回退为 `wikiPages map[string]*pagedList`。

---

## 8. 验收方驳回与返工记录

首次提交被驳回 3 项 P0 + 2 项 P2，全部完成返工。本节按条记录根因、修法与红绿证据——**一次被驳回 3 项 P0 的交付，其价值在于返工过程可追溯**，而不是把最终数字擦干净。

### 8.1 P0-1 读路径仍会排在单写连接上

- **根因**：SQLite 默认库入口是单写连接池（`SetMaxOpenConns(1)`），而面板读路径（文档、记忆、排名、自动化、来源、变更审查）都从同一个 `*sql.DB` 取连接。写事务在途时读被一并排住——"面板零同步 I/O"名义成立，实际卡在等连接。

- **两个计数口径（都正确，数的是不同东西，别当成有一个是错的）**：
  - **判定对象 = 9 个消费者**：6 个 `live_*.go` 面板 + 变更审查面板 + `live_research.go`（判定为纯写，不接）+ `live_search_detail.go`（判定为读写混合，且其表不在 `localdb` migrate 范围，不接）。
  - **接入落点 = 7 个**：6 处 `localdb.OpenReadOnlyDefault()` 调用 + 1 处 `desktop.go` 注入。

  6 处直接调用（行号取自当前工作区）：`internal/ui/live_documents.go:94`、`live_memory.go:69`、`live_cache.go:63`、`live_sources.go:201`、`live_rankings.go:86`、`live_automation.go:85`；定义在 `internal/localdb/db.go:80`。第 7 处是注入点 `internal/ui/desktop.go:79`（`dep.OpenWorkspaceReadDB = localdb.OpenReadOnlyDefault`，`shell.go:68` 声明该字段）——**变更审查面板不直接调 `OpenReadOnlyDefault`，它消费 `s.dep.OpenWorkspaceReadDB`**（`internal/ui/change_review.go:88`，未注入时回退到 `dep.OpenWorkspaceDB` 同一库）。所以"7 个落点"是注入/调用点计数，"9 个消费者"是面板计数，两者不冲突。

- **修法**：新增 `localdb.OpenReadOnly` / `OpenReadOnlyDefault`（`query_only(1)`、独立连接池、与写连接共享 WAL 文件），读连接池与写连接池彻底分离。

- **连带修（本节要点）**：`docbase.OpenReadOnly`（`internal/docbase/docbase.go:210-231`）不能在 `query_only` 连接上跑 DDL 或回填，改为**列探针**验证结构——用 `PRAGMA table_info` 在这条路径上不可用，于是改用列名查询：`SELECT COUNT(*) FROM knowledge_documents WHERE kb_id IS NOT NULL AND category IS NOT NULL` 与 `knowledge_hits.semantic_score >= 0`，列缺失时查询直接报错；失败时用 `%w` 保留原始 SQL 错误返回，**不把旧结构静默当成空库**（两者对用户的表现完全不同：一个是"没有数据"，一个是"库是旧版"）。

- **证据一：1 个子进程测试覆盖 5 条只读路径。** `TestReadOnlyPoolServesLiveStoresUnderSaturatedWriter`（`internal/ui/live_read_pool_test.go:17`）用标准 Go 子进程模式：父进程在 `:18` 检查 `MYGO_READPOOL_CHILD != "1"`，不是子进程就 `exec.Command(os.Args[0], "-test.run=TestReadOnlyPoolServesLiveStoresUnderSaturatedWriter", "-test.v", "-test.timeout=90s")`（`internal/ui/live_read_pool_test.go:20`）拉起自身，注入 `HOME` 与 `MYGO_READPOOL_CHILD=1`（`:26`）。**子进程是必需的**：`localdb` 的默认开库是包级单例，同进程内无法同时"让写池饱和"和"验证只读池可用"——两者会指向同一个单例连接池。

  子进程内的 5 条只读路径（`:69-91`）：`rankings.ListKeywords`（`:74`）、`automation.ListSchedules`（`:78`）、`documents.ListKnowledgeBases`（`:82`）、`documents.List`（`:86`）、`documents.Wiki`（`:90`）——后台持写事务时逐个调用，均需在超时内返回。

- **证据二：`internal/localdb` 的 4 条进程内测试。** `TestReadOnlyPoolReadsDuringUncommittedWrite`（写未提交时读仍读到已提交数据）、`TestReaderIsolatedFromSaturatedWriterPool`（写池饱和不阻塞读池）、`TestOpenReadOnlyEnsuresSchema`、`TestOpenReadOnlyDefaultMigratesOnce`（迁移只做一次）。这一批不需要子进程，因为它们测的是"两个池彼此隔离"，单例在本进程内可控。

- **勘误记录**：初版本节把这一节写成"4 条进程内测试"，漏了上面的子进程用例。漏的原因是**时间点而不是 grep 范围**——`internal/ui/live_read_pool_test.go` 的落盘时间是 19:46，而我那轮全仓 grep 在 17:47 执行，文件当时还不存在。重跑 `grep -rn "exec.Command" --include='*.go' internal/ui/` 命中 `live_read_pool_test.go:20` 与 `scheduler_control.go:57`，证实如下。

### 8.2 P0-2a 站点组合面板绕开快照自己查库

- **根因**：站点组合有自己的 `portfolioTaskSnapshot` 与 `portfolioTaskTTL`，与自动化面板的 `autoSnap` 是两套快照；于是同一份 `Automation.List()` 数据被两条路径各自读取，站点组合一侧还带着 TTL 缓存，渲染路径上仍可能同步取数。
- **修法**：`portfolioTaskSnapshot` 改读 `s.autoSnap`（`internal/ui/automation.go:22-23` 的同一个 `snapshotState`），删除 `portfolioTaskTTL` 常量与相关失效逻辑，两条路径共用一份快照与一个刷新时机。
- **证据**：`TestPortfolioTaskSnapshotReadsOnlySnapshot`（`internal/ui/sites_snapshot_test.go:133`）断言它只读快照；闸门夹具 `gatedPortfolioAutomation`（同文件 `:28-60`）让后台 `List()` 卡在闸门上——一旦渲染路径同步取数，`Frame()` 直接挂死而不是"计数 +1"。

### 8.3 P0-2b `panelCache.load` 每帧重复等待 200ms

- **根因**：`load()` 里的有界等待（`panelFirstWait = 200ms`）无条件执行。只要后台未返回，**每一帧重绘（每次鼠标移动）都要再等 200ms**，实测 5 FPS；而且 stale-while-revalidate 语义下有旧值根本不该等。
- **修法**：新增 `waited` 闸（新加载起点与 `invalidate` 时复位）——只有"没有旧值 + 本轮还没等过"的那一帧做有界等待，之后各帧只做非阻塞收取；`hasValue == true` 时直接返回旧值并标 `Stale`，刷新完全交给后台。
- **红绿证据**（红：修前；绿：修后）：

```
修前（红）:
panel_cache_test.go:82: 加载在途时单帧仍在等待：200.441748ms（应远小于 200ms）
--- FAIL: TestPanelCacheDoesNotRewaitWhileLoading (0.90s)
panel_cache_test.go:111: 有旧值时 UI 线程仍在等待：201.096971ms
--- FAIL: TestPanelCacheStaleValueSkipsWait (0.20s)

修后（绿）:
--- PASS: TestPanelCacheDoesNotRewaitWhileLoading (0.20s)
--- PASS: TestPanelCacheStaleValueSkipsWait (0.00s)
ok  	mygo-seo/internal/ui	0.259s
```

   连带：`panel_cache_swr_test.go` 原有断言依赖"`load()` 会阻塞"才读得到计数，修掉阻塞后立刻失效；改为等后台刷新起跑再断言（阈值与文本不变，未放宽强度）。见 §7 第 3 条。

### 8.4 P0-2c 点击切站在 UI 线程同步等任务列表

- **根因**：站点切换只有同步版 `SelectSite`，点击后当帧要等任务列表 IO 完成才返回，慢库直接冻结窗口。
- **修法**：抽出 `applySiteSwitch`（`internal/ui/shell.go:821`）只做当帧状态切换（`currentSite`、清旧站快照、复位分页），`SelectSiteAsync` 调用它后立即返回、任务列表 IO 交给后台；同步版 `SelectSite` 内部同样走 `applySiteSwitch`（`shell.go:812`），两条路径状态机保持一致，行为不变。
- **证据**：`TestSelectSiteAsyncSwitchesImmediatelyWithoutBlocking`（`internal/ui/select_site_async_test.go:34`）断言 `SelectSiteAsync` 返回时 `currentSite` 已是新站点、且未在 UI 线程等待任务列表。

### 8.5 P0-3 性能基准建立在空态夹具上

- **根因**：基准夹具是空态页——警报 0 条、Wiki 无 `graph`、列表行数远小于真实规模。于是 `BenchmarkShellRender` 变成"空页闸门"：`<5ms/帧` 轻松通过，而它给出的结论（警报 0.12ms"不值得分页"）比真实值（100 条整表 0.84ms）低约 **7 倍**（两处数字的强度口径见 §2.6 与 §3.2），直接导致一次错误决策（见 §2.6）。
- **修法**：①夹具改成真实规模（100 条告警、Wiki 带多组 `graph`、列表按真实行数），并加 `TestPerfFixtureIsRealScale`（`internal/ui/render_perf_test.go:639`）断言夹具规模，防止夹具再退化成空页；②`BenchmarkShellRender` 增加 `-整表` 子基准（`pageSize = 1<<20`），在**同一 run 内**做分页/整表 A/B，把"绝对值跨 run 不可比"的坑绕开（见 §3.2）。
- **证据**：`TestPerfFixtureIsRealScale` 在夹具退化时直接失败；§3.2 第二批降幅（概览 −41.7%、警报 −67.3%、记忆 −66.4%）为同 run A/B，强度标"强"。

### 8.6 P2-1 `SPM-68` 口径写错

- **根因**：初版文档写"为 HTTP `Link` 头声明的 hreflang 单独开一条 finding"，与代码不符——`SPM-68` 是"hreflang 语言码不符合 BCP 47"，由 `InvalidLangs` 触发，与声明来源无关；Link 头解析只是让 `InvalidLangs` 能带上 `Source == "http-header"` 的条目。
- **修法**：§2.7 重写为该口径，并明确"Link 头 hreflang 复用 `SPM-26`/`SPM-27`/`SPM-68` 既有规则，没有为它单独新增规则码"。
- **证据**：`git show HEAD:internal/crawl/technical_audit.go | grep -c SPM-68` → **0**，即 `SPM-68` 这个规则码本身是本批新增的；因此"未新增规则码"会被 git 直接反驳，正确表述是"未为 Link 头单独新增规则码"。

### 8.7 P2-2 `automationHooked` 是进程级开关

- **根因**：调度器变化回调的接管标志曾是包级变量（`automationHooked`），进程内首个 `Shell` 接管后其余 `Shell` 不再挂回调，多窗口/测试内多 `Shell` 场景下调度刷新直接失效。
- **修法**：改为 `Shell.autoHooked` 字段（`internal/ui/shell.go:180-181`、`internal/ui/snapshot_automation.go:115-118`），每 `Shell` 一次，随 `Shell` 回收。
- **证据强度：中**——该中间态从未入库，`git` 无法取证（`git show HEAD:internal/ui/automation.go` 无 `automationHooked`），判断依据是评审意见与当前代码；行为由 `TestRenderNoPerFrameIO/自动化` 与站点组合快照用例间接覆盖，**没有专门用例**，这是本节唯一证据强度不足的一条。

### 8.8 返工带来的口径变化

| 项 | 返工前 | 返工后 |
|---|---|---|
| 警报面板 | "不值得分页"（0.113–0.125 ms） | 已分页，同 run A/B −67.3% |
| 分页覆盖面 | 4 个列表 | 8 个面板 / 9 处 `pagedList` |
| 性能结论强度 | 一律"配对测量" | 分"同 run A/B（强）"与"跨 run 配对（中/弱）" |
| 方法学结论 | 3 条 | 4 条（新增"测试依赖实现细节"，含四次实例） |
