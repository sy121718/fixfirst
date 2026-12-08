# WP-03 长列表分页收口报告

> 本文档由实施方在 WP-03 收口时生成，作为交付说明的一节。所有数字都来自本工作包的原始基准输出与真实渲染测试；每条结论标注文件:行号或基准数据。
>
> 基准口径（2026-12-08 修订）：`go test ./internal/ui -run '^$' -bench 'BenchmarkShellRender' -benchmem -count=3`，取三次的**中位数**。改动前后的对比只在**同一次 run 内**成立——同一 run 里既跑分页后的子基准，也跑 `-整表` 子基准（把新接入分页的 `pageSize` 设为 `1<<20`），因此不受并行工作包的机器负载漂移影响。跨 run 的绝对值不可相减，理由见 §3.4。

---

## 1. 决策记录：为什么走严格分页，而不是真虚拟化

任务书允许「虚拟化 **或** 严格分页」。选择后者的依据是机制层面的，不是偏好：

**1.1 `ui.List` 在本仓库的布局里退化成"全量构建"。**
`ListState.plan()`（`github.com/egoist/mygo@v0.10.0/ui/list.go:765`）决定构建哪些行，起点是把 place 的高度当可视区：

```go
// list.go:765-795（节选）
view := float64(e.st.h)
if view <= 0 {
    view = float64(e.c.h)
}
...
last = a
for yy := y; last < n && yy < view && last-a < listMaxRows; last++ {
    yy += hs.height(last) + gap
}
```

全站唯一的页面级滚动区是 `shell.go:1165` 的 `ui.Scroll(c).Grow(1)`，它把内容高度交给内容自己决定。于是这个 `view` 等于整页内容高度而不是窗口高度，`yy < view` 恒成立，`plan()` 会把每一行都算进可视区——虚拟化只剩 `listMaxRows = 4096`（`list.go:29`）这一个上限。200 行远小于 4096，等于没有裁剪。

**1.2 要让 `ui.List` 真正生效，得先造一个"有界内层滚动区"。**
即在一个已经可以整页滚动的面板里再嵌一层独立滚动条。仓库现状是**零处** `ui.List(` 调用，这条路等于先做一套嵌套滚动交互，再把表格换进去——风险与收益不成比例。

**1.3 pprof 证明瓶颈是元素数，不是分配。**
排名面板改造前（`-benchtime=300x -cpuprofile`）：

```
flat  flat%   cum    cum%
220ms 13.58% 13.58%  [libc.so.6]                          ← 字体度量（cgo）
220ms 13.58% 25.93%  ui.(*engine).commitElement
150ms  9.26% 36.42%  [libfontconfig.so.1.12.1]
110ms  6.79% 43.21%  ui.(*context).alloc
 90ms  5.56% 48.77%  runtime.cgocall
 60ms  3.70%  8.64%  ui.sameLayout
```

约 36% 在字体度量/字体查找、26% 在逐元素 `commitElement`，而每帧分配只有 262 allocs / 5.7 KB。**减少分配或 memcpy 对帧时间无感**；把每帧重建的元素数从 1400+ 降到 140 才有效，这正是分页做的事。

**结论**：在"整页滚动 + 每帧重建"的现有架构下，20 行/页是唯一能立刻拿到数量级收益的做法；真虚拟化需要的嵌套滚动区被显式记为后续项，不在 WP-03 范围内。

---

## 2. 改造清单

### 2.1 公共组件 `internal/ui/paged_list.go`（本包新建）

| 符号 | 行号 | 职责 |
|---|---|---|
| `type pagedList struct` | `paged_list.go:8` | `name/page/pageSize/total` 四个字段，零 I/O |
| `newPagedList` | `paged_list.go:17` | 初始化 |
| `(*pagedList).Window` | `paged_list.go:46` | 夹取页码后返回半开区间 `[start,end)` |
| `(*pagedList).PageInfo` | `paged_list.go:72` | 返回 `(当前页 1-based, 总页数≥1)` |
| `(*pagedList).Reset` | `paged_list.go:82` | 回到第 1 页 |
| `(*pagedList).SetTotal` | `paged_list.go:87` | 更新总数并**把越界页码夹回合法范围** |
| `renderPager` | `paged_list.go:94` | 翻页条；返回本次是否发生翻页 |

### 2.2 排名页 `internal/ui/rankings.go`（第一批）

| 位置 | 行号 | 改动 |
|---|---|---|
| 切站复位 | `rankings.go:64` | `if snap.siteKey != s.currentSite.Key { s.rankPage.Reset() }` |
| 表格同步总数与窗口 | `rankings.go:210-214` | `SetTotal(len(keywords))` + `Window()` |
| 行循环 | `rankings.go:227` | `for _, kw := range keywords[start:end]` |
| 底部翻页条 | `rankings.go:257-265` | `pages > 1` 才画；`renderPager` 返回 true 时 `c.Invalidate()` |

**复位依据（不使用额外字段）**：`snapshotRefresh` 在 key 变化时会把快照值清成零值（`snapshot.go:89-98`），因此切站后的加载帧里 `snap.siteKey == ""`，与当前站点 key 不等 → 自然复位；加载完成后两者相等 → 不再复位。写操作 `invalidate()` 保留旧值（`snapshot.go:67-72`），所以同站新增/删除关键词**不会**把用户从第 5 页踢回第 1 页，越界只由 `SetTotal` 夹取。

### 2.3 自动化页 `internal/ui/automation.go`（第一批）

| 位置 | 行号 | 改动 |
|---|---|---|
| 同步总数与窗口 | `automation.go:112-116` | `name = "任务列表"`、`SetTotal(len(filtered))`、`Window()` |
| 筛选组切换复位 | `automation.go:121-124` | `segmented(...).Changed()` 分支内 `s.autoPage.Reset()` |
| compact 布局行循环 | `automation.go:145` | `filtered[start:end]` |
| 宽屏布局行循环 | `automation.go:155` | `filtered[start:end]`（**与 compact 同一窗口**） |
| 翻页条 | `automation.go:148` / `:158` | 两套布局各调用一次 `renderAutomationPager` |
| 翻页条 helper | `automation.go:168-178` | `pages > 1` 才画；翻页时 `c.Invalidate()` |

`autoSnap` 的 key 是常量 `"automation"`（`snapshot_automation.go:25`，跨站视图），不含站点，因此**不能用 siteKey 判断复位**；改为"筛选组变化必须复位"。切换 compact/宽屏只是布局变化，两套布局读同一个 `start/end`，页码不会跳。

### 2.4 警报 / 概览三表 / 跨站对比 / 记忆（第二批）

夹具补成真实规模后（§4），新增的四处列表也全部接 `pagedList`：

| 列表 | 位置 | 改动 |
|---|---|---|
| 警报收件箱 | `alerts.go:60-69` | 统计改 `alertSeverityCount`（`alerts.go:105`，不物化整表）；`SetTotal` + `Window()` 取 20 条；翻页条在卡片列之后 |
| 警报合并 | `alerts.go:125` `mergeAlertWindow` | 删除每帧对 100+ 条的 `sort.SliceStable`，改为**归并两条已排序流并只取区间**；摘要按钮点击时才合并整表（`alerts.go:82`） |
| 概览热门查询 | `overview.go:888` | `overviewTableCardPaged(..., &s.overviewQueryPage)` |
| 概览热门页面 | `overview.go:897` | `overviewTableCardPaged(..., &s.overviewPagePage)` |
| GA4 热门落地页 | `overview.go:863` | `overviewTableCardPaged(..., &s.overviewLandingPage)` |
| 跨站涨跌对比 | `portfolio_compare.go:216` | `overviewTableCardPaged(..., &s.portfolioPage)` |
| 记忆召回结果 | `memory.go:69-70` | `SetTotal` + `Window()`；搜索框 `.Changed()` 时 `s.memoryPage.Reset()`（`memory.go:21`） |

`overviewTableCardPaged`（`overview.go:910`）是 `overviewTableCard` 的带分页版本：`page == nil` 时行为与改造前逐字节一致，因此 20 行以内的表格（如概览顶部"站点指标对比"）继续整表渲染。

**警报为什么不能"整体排序后切片"**：`snap.items` 在快照里已按时间倒序（`snapshot_alerts.go:28`），`deriveDataAlerts(overview)` 只有 ≤6 条。两条已排序流用一次线性归并就能得到任意窗口，无需对 106 条整体比较；归并的稳定性与原先 `append(data, tasks...)` + `SliceStable` 一致——同一时刻数据警报排在任务警报之前。

### 2.5 跨帧存活字段 `internal/ui/shell.go`

```go
	// 排名表按 20 行一页；分页状态跨帧存活，切站时由 renderRankings 复位。
	rankPage pagedList

	// 自动化任务列表按 20 行一页；跨站视图，只在筛选组切换时复位。
	autoPage pagedList

	// 文档列表与知识 Wiki 同样分页；作用域（站点/知识库/分类）变化时复位。
	docPage   pagedList
	wikiPages map[string]*pagedList

	// 警报收件箱按 20 条一页；跨站视图且按时间倒序，新条目进顶部靠夹取而非复位。
	alertsPage pagedList

	// 概览表格与跨站对比表按 20 行一页；行集随站点/周期变化，页码由 SetTotal 夹取。
	overviewQueryPage    pagedList
	overviewPagePage     pagedList
	overviewLandingPage  pagedList
	portfolioPage        pagedList

	// 记忆召回结果按 20 条一页；搜索词变化即复位到第一页。
	memoryPage pagedList
```

字段必须留在 `Shell` 上而非 `render*` 的局部变量：`render*` 每帧重跑，局部变量会立刻丢掉页码。

### 2.6 测试

| 文件 | 覆盖 |
|---|---|
| `internal/ui/rankings_paging_test.go`（新建） | 200 关键词首页/第 2 页/末页；195 关键词末页 15 行；45→5 删词后页码夹回首页且翻页条消失 |
| `internal/ui/automation_paging_test.go`（新建） | 200 任务首页/第 2 页/末页；切筛选组复位；150 条已完成组末页 10 行；compact↔宽屏切换页码不变 |
| `internal/ui/paged_list_test.go`（组件方提供） | `Window` 边界、`Prev/Next` 边界、翻页条可见性、点击翻页 |
| `internal/ui/render_perf_test.go`（第二批新增 3 个） | `TestMergeAlertWindowKeepsTimeOrder`（`render_perf_test.go:553`）、`TestAlertsPaginationTracksRealInbox`（`:601`）、`TestPerfFixtureIsRealScale`（`:639`） |

后三个测试刻意留在 `render_perf_test.go`：它们是**夹具自防护**，必须与夹具同文件，改夹具的人才会在同一个文件里看到断言。

---

## 3. 基准对比（真实规模）

### 3.1 第一批：改动前后配对（有效数字）

| 面板 | 改动前中位数 | 改动后中位数 | 降幅 | 倍数 | allocs/op | B/op |
|---|---|---|---|---|---|---|
| 排名（200 关键词 × 7 列） | **3.796 ms/帧** | **0.4621 ms/帧** | **−87.8%** | **8.2×** | 262 → 85 | 5725 → 2925 |
| 自动化（200 任务列表） | **2.632 ms/帧** | **0.9000 ms/帧** | **−65.8%** | **2.9×** | 75 → 78 | 2856 → 2937 |

自动化面板 allocs 从 75 涨到 78、B/op 涨 81 字节，是翻页条本身（一个 Row + 3 个子元素）的固定开销，**与行数无关**。

### 3.2 第二批：同 run 内 A/B（分页 vs 整表）

同一份真实规模夹具，同一次 `-count=3`；`-整表` 子基准把 2.4 节的六处分页的 `pageSize` 设为 `1<<20`，即"改造前的整表渲染"。

| 面板 | 整表（改造前） | 分页（改造后） | 降幅 | allocs/op（整表 → 分页） | B/op（整表 → 分页） |
|---|---|---|---|---|---|
| 概览（50×3 表格行 + 28 天趋势 + GA4 卡片） | 1.522 ms/帧 | **0.886 ms/帧** | **−41.8%** | 1622 → 1631 | 45379 → 45617 |
| 警报（100 条真实告警） | 0.844 ms/帧 | **0.300 ms/帧** | **−64.5%** | 203 → 126 | 15899 → 6098 |
| 记忆（30 条命中） | 0.648 ms/帧 | **0.230 ms/帧** | **−64.5%** | 175 → 98 | 5419 → 3553 |

概览的 allocs 反而 +9：三张表各多一个翻页条（Row + 3 元素），而表格行只占概览成本的一小部分（余下是 28 天趋势图与 GA4 卡片，见 §7）；警报与记忆的分配随行数线性下降，这是分页的直接结果。

### 3.3 当前全量快照（同一次 run，真实规模夹具）

| 子基准 | 中位数 ms/帧 | allocs/op | B/op |
|---|---|---|---|
| 整机（默认落地概览） | 0.878 | 1631 | 45615 |
| 概览 | 0.886 | 1631 | 45617 |
| 站点组合 | 0.558 | 347 | 21111 |
| 自动化 | 0.374 | 83 | 3097 |
| 警报 | 0.300 | 126 | 6098 |
| 排名 | 0.334 | 85 | 2925 |
| 知识库 | 0.329 | 329 | 11091 |
| 记忆 | 0.230 | 98 | 3553 |

**结论（基于数据，不预设）**：真实规模下**没有任何列表面板再需要分页**——最重的概览 0.886 ms/帧，离 5 ms 闸门还有 5.6× 余量。跨站对比表 20 站 = 1 页，分页当前**无收益**，保留纯为规模增长预留（`renderPager` 在 `pages <= 1` 时整体不渲染，`SetTotal` 保证 >20 站才出现翻页）。

### 3.4 口径声明（重要）

- §3.1 是两个不同时段的配对测量，§3.2/§3.3 是**同一次 run 内**的同源对比。**跨 run 的绝对值不可相减**：同一份代码下整机指标在两次 run 间从 0.86 抬到 2.09（2.4×），原因是本机同时有其它工作包在跑 `go test`。
- 因此 §3.2 的降幅是本报告唯一"干净"的分页收益数字；§3.3 只用于表达"绝对余量还剩多少"，不用于计算降幅。
- 早期另有一次基线得到排名 3.94–4.87 ms、自动化 3.90–4.74 ms；那是更早时段（自动化/警报尚未异步化）的负载状态，仅作为"改造前确实贴近 5 ms 红线"的历史佐证。

---

## 4. 夹具规模与自防护

**这一节是本报告的防伪层。** 上一版报告曾写"警报面板实测无需分页"，依据是 0.113–0.125 ms/帧——而那个数字是**空态页**的成绩：200 条任务全部 `StatusComplete`、`Result == nil`，`deriveAlerts` 派生 0 条警报，基准渲染的是"没有需要处理的警报"。

| 夹具项 | 改造前 | 现在 | 断言 |
|---|---|---|---|
| 自动化任务 | 200 条全部完成态（0 条告警） | 200 条，其中 **100 条失败**并带错误信息 | `len(deriveAlerts(tasks)) ≥ 100` |
| 概览 `Daily` | 空 | **28 天**逐日 clicks/impressions/sessions/users/keyEvents | `len(Daily) == 28` |
| 概览表格行 | 空 | 热门查询/热门页面/GA4 落地页**各 50 行** | 三者均为 50 |
| 概览合计与环比 | 空 | `Search`/`Previous` 非空 | `Clicks != 0` |
| 知识图谱 | 空 | **100 节点 / 4 分类**（带 Related 边） | `len(Nodes) == 100`、分类 ≥3 |
| 跨站对比 | `Deps.Portfolio == nil`（整个区块不渲染） | 20 站合法 JSON 载荷 | 解码后 `len(Sites) == 20` |

`TestPerfFixtureIsRealScale`（`render_perf_test.go:639`）跑在 `go test`（非基准）路径上，任何削弱夹具的改动都会立刻红：

```
=== RUN   TestPerfFixtureIsRealScale
    render_perf_test.go:641: 夹具规模：告警 100 条 / 趋势 28 天 / 查询·页面·落地页各 50 行 / 图谱 100 节点 4 分类 / 跨站对比 20 站
--- PASS: TestPerfFixtureIsRealScale (0.00s)
```

**A/B 的口径**：`benchWholeTables`（`render_bench_test.go:102`）在进入计时窗口前把 `alertsPage / overviewQueryPage / overviewPagePage / overviewLandingPage / portfolioPage / memoryPage` 的 `pageSize` 设为 `1<<20`，于是 `Window()` 返回全量行——这就是"改造前"的整表渲染，**与改造后跑在同一份夹具、同一次 run、同一台机器状态上**。用两个 run 对比分页前后是无效的：机器负载漂移可达 2.4×，比大多数分页收益还大。

**代价对照**：空态夹具给出的 0.113–0.125 ms（旧基线，测于改造前时段）与真实 100 条告警的整表 0.844 ms（本轮 run）相差 **6.7–7.5 倍**。这一条是**跨 run 的量级对比**，精确倍数受 §3.4 的负载漂移影响，但方向无歧义——0 条告警与 100 条告警渲染的不是同一个页面。一个 7 倍量级的错误结论，只靠"夹具看起来规模够大"是发现不了的。

---

## 5. 不做分页的列表及依据

| 列表 | 规模 | 理由 |
|---|---|---|
| 站点组合 | = 工作区站点数（基准取 20） | **已是 20 行/页手写分页**：`sites.go:158` 的 `for _, site := range view.Sites` 只**构建行数据**，`sites.go:166` 调 `detailListWindow` 切页，真正渲染的是 `sites.go:170` 的 `for i, row := range window`；分页逻辑在 `site_detail_list.go:102-118`（按 `TaskPageSize = 20`）。改造前写"行数少所以不做"，那是想当然——它本来就有分页 |
| 单站档案任务列表 | 20 行/页（`tasks.go:128-139`，`s.taskPage` + `TaskPageSize`） | **已是手写分页**，本工作包未改；后续如需统一可迁到 `pagedList`，属可选清理 |
| 概览顶部"站点指标对比" | = 工作区站点数 | 该表未接 `pagedList`（`overview.go:245` 仍走 `overviewTableCard`）：20 行时成本 <0.1 ms，且它与跨站对比表同源同规模，若将来站点数增长，两处一起接即可 |

> 行号辨析（避免误读）：`sites.go` 里有两个 `for _, site := range view.Sites`——`sites.go:158` 在 `renderSitePortfolioList` 里**构建 `detailRow` 行数据**，`sites.go:392` 在 `renderSitePortfolioStats` 里**统计 GA4 绑定数**。两者都不是渲染循环；站点组合的列表渲染发生在 `sites.go:170`，遍历的是 `detailListWindow` 返回的 `window`。

---

## 6. HTTP 口径：`BenchmarkShellRender` 不是帧率保证

`BenchmarkShellRender` 度量的是 **`Shell.Render` 的构建 + 布局**，即每帧花在 Go 侧 UI 树上的时间。它**不包含光栅化**（绘制、圆角/阴影栅格化、合成），那部分在 mygo 的渲染后端里，基准计时器看不到。

一条直接证据是 `Shadow()` 的语义：它只往节点的 shadows 切片里 append 一条描述，不做任何描边计算（`element.go:1732-1736`）：

```go
func (e *node) Shadow(x, y, blur, spread float32, c Color) *node {
	e.shadows = append(e.shadows, shadow{x, y, blur, spread, c, false})
	return e
}
```

因此：

- `<5 ms/帧` 是**回归闸门**——它保证"构建 + 布局"不退化，也让"每帧重建元素数"这个真正的可控变量可量化；
- 它**不是**真实帧率保证。真机帧率还取决于光栅化、字体度量（cgo，见 1.3 的 pprof）与合成；减少阴影/模糊确实能改善真实帧率，但那条曲线的度量发生在基准之外，不能拿本报告的 ms 去推 FPS。
- 反过来，分页的收益在真实帧率上只会更大：少构建 180 行意味着少 180 行的圆角卡片分片与文本测量，而基线里的 36% 字体度量正是按行数线性增长的。

---

## 7. 下一步优化方向（本轮**未**实施）

排完分页后，概览仍是全表最重的一个（0.886 ms/帧），而它的余下成本**不在表格**：三张表各 50 行、分页后只渲染 20 行，整表→分页只从 1.522 降到 0.886，说明表格不是主要成本。剩下的 ~0.88 ms 落在表格之外，以下是两个候选，**都未度量**：

1. **28 天趋势图的三份重复解析**：`buildTrendPlot`（`overview.go:744`）逐点调 `overviewParseDate` 把日期串解析成 `time.Time`，而概览要画 clicks/impressions/sessions 三条曲线，等于对同一段 `Daily` 解析三遍。已有内容级缓存（`trendPlotCache`，`overview.go:711-742`）按"内容全等 + 指标"命中，因此这是**每次快照切换后的一次性成本**（28×3 = 84 次解析），不是每帧成本——所以它的收益上限有限，值不值得做得先 profile 确认；登记在此是因为它是唯一能解释"表格只占一小部分、余下 0.88 ms 在哪"的候选。
2. **GA4 卡片与顶部指标块的重复结构**：卡片区每帧重建 4 个指标块 + 1 张趋势图，与概览顶部的指标块结构相同，但代码分两套（`overviewMetric` 在 `overview.go:626`、`overviewMetricPlain` 在 `overview.go:868`）。合并只在"每帧少建几十个元素"的量级上有意义，**未经度量**，属待验证方向。

这两条都属于"减少每帧元素数"，与分页同源；但**不在本轮范围内，也未做任何度量**——此处只登记方向、行号与"为什么它是候选"，不附改动、不作为结论。下一轮若要动，先跑 `-cpuprofile` 确认热点确实在这里，再改。

---

## 8. 接入契约（后续列表复用 `pagedList` 时遵守）

1. **跨帧存活**：状态字段必须放在 `Shell`（或其它长生命周期结构）上，不能是 `render*` 里的局部变量；`render*` 每帧重跑，局部变量等于没有页码。
2. **Reset 的三个时机**：
   - **作用域变化必须 Reset**：排名页是"换站点"（`snap.siteKey != s.currentSite.Key`，零额外字段）；自动化页是"换筛选组"（`segmented(...).Changed()` 分支内）；概览三表是"换站点/换周期"（`ensureOverview` 的 `loadCache` 分支，`shell.go:1611-1613` 三行）；记忆是"换搜索词"（`memory.go:21`）。判据是"这一页的行集合是不是换了一批"，而不是"用户点了什么"。
   - **`SetTotal` 夹不住"新作用域也有第 2 页"**：这是概览三表必须显式 `Reset` 的原因——切到一个全新站点后若停在第 2 页，是行为错误，不是可接受的近似。
   - **布局变化绝不 Reset**：`compactLayout`（`styles.go:132`，宽度 < 900）在窄屏/宽屏下切同一批数据，两套布局必须读同一个 `Window()` 结果，否则拖动窗口就会跳页。
   - **同作用域内的增删不 Reset**：只调 `SetTotal(len(items))`，让 `SetTotal` 夹取越界页码（`paged_list.go:87-90`）。用户删了一行不该被踢回第 1 页。
3. **总数同步**：每次渲染都调 `SetTotal`，不要只在"数量变了"时才调——判断"变没变"需要额外字段，而 `SetTotal` 本身是幂等且 O(1)。渲染前先 `SetTotal`、再 `Window()`，顺序不能反。
4. **翻页条的可访问名必须唯一**：`renderPager` 用 `p.name` 拼标签（`paged_list.go:99-113`），例如"关键词列表下一页"。同一屏有两个分页控件时（知识库 Wiki 的多分组、警报列表 + 概览表格），`name` 必须互不相同，否则测试与读屏软件都定位不到目标。表格类的 `name` 由 `overviewTableCardPaged` 用表标题自动填。
5. **`renderPager` 的返回值**：返回 true 表示"本次真的翻页了"，调用方负责 `c.Invalidate()`；不要在翻页条内部直接请求重绘，否则每次绘制都多一次冗余帧。
6. **分页条位置**：与列表容器同侧、贴列表末尾。排名页在表格卡片底部（`rankings.go:258`）；自动化页宽屏挂左列底部（`automation.go:158`）、compact 下在列表与详情之间（`automation.go:148`）；表格类在表体下方的卡片内；警报与记忆在列表之后独立一行。

---

## 9. 记录在案的设计决策

- **翻页不改变选中项**：排名页的选中关键词与自动化页的选中任务都在**整组**里解析（`automation.go:133-142` 的 `selected` 扫描），不是在当前页窗口内。翻页后右列可能展示一个当前页看不到的条目——反过来（翻页清空选中、右列变空）是更明确的体验倒退。
- **警报不做每帧整体排序**：`snap.items` 已排序、数据警报 ≤6 条，因此用 `mergeAlertWindow` 归并取窗（`alerts.go:125`）。摘要通知需要全量时，在按钮点击回调里再合并一次（`alerts.go:82`）——渲染路径不为"可能被点击"付每帧成本。
- **警报翻页不复位**：收件箱是跨站、按时间倒序的流，新条目进顶部；用户翻到第 3 页时不该因为来了一条新警报被弹回第 1 页，越界由 `SetTotal` 夹取。
- **跨站对比表保留分页代码**：20 站 = 1 页时 `renderPager` 不渲染任何控件（用户看不到空壳），`SetTotal` 保证 >20 站才出现翻页；留着的成本是一行参数，删掉反而要多改一次。
- **`pagedList` 不持有数据**：它只有 `name/page/pageSize/total`，筛选、排序、统计仍由各面板的快照负责。这保证它可以直接放在渲染路径上而不引入任何 I/O（`paged_list.go:5-7`）。
- **`TaskPageSize = 20`（`shell.go:371`）作为默认页长**：`effectiveSize()` 在 `pageSize <= 0` 时回落到它（`paged_list.go:22-27`）。
