# go_seo 浏览器控制插件与内置 Agent 技术方案

> 状态：**架构设计提案，未实施**。本文只写方案，不改代码、不改契约清单、不提交 git。
> 日期：2026-11-30。分支：`ui/browse-first-refit`（HEAD `cc3f8e2`）。
> 依据：
> - 任务书 [docs/01-product-spec.md](../01-product-spec.md)（§3.2、§4、§6、§7、§8）。
> - 代码基线 [docs/integration/00-go-seo-baseline.md](../integration/00-go-seo-baseline.md)（以 `cc3f8e2` 工作树为准；基线文档记录的 HEAD `b4ee2ef` 之后又有若干 UI 提交，但本文引用的模块事实未变）。
> - 实际 Go 源码：`internal/app/dispatcher.go`、`internal/contracts/{types,validate,catalog,extensions}.go`、`internal/policy/{approval,budget}.go`、`internal/store/approvals.go`、`internal/agent/*.go`、`internal/mcp/*.go`、`internal/oauth/*.go`、`internal/crawl/render.go`、`internal/ui/{desktop,shell,sites,live_tasks}.go`、`internal/localcfg/localcfg.go`、`internal/netproxy/config.go`、`migrations/0001_core.sql`。
> - 用户提供的 BaoCode 扩展真实源码：`/tmp/baocode-ext/manifest.json`（713 B）、`/tmp/baocode-ext/background.js`（18,842 B）；以及 `/tmp/bc_lib_browser_browser_bridge.dart`（843 行）作为桌面侧对照实现。这是实测源码，不是猜测。
>
> **前置决策提醒**：任务书 §3.2 原文明确"暂不做……浏览器扩展复制"。本文是**待批准的方案**，任何实施都须先由用户显式修订该边界；本文不自行解读为已批准。另需注意任务书 §8 的硬口径：浏览器只可作 Page Indexing/Crawl stats 的**只读 DOM/结构化采集适配**，禁止截图/OCR 取数；本文的全部设计遵守该口径，截图仅作人工查看的证据附件，不作为数值来源。

---

## 1. 结论摘要

### 1.1 推荐方案

推荐 **A′：MV3 浏览器扩展 + nativeMessaging 原生消息桥 + Chrome DevTools Protocol（CDP）透传**，并在 Go 侧实现与 go_seo 统一 Dispatcher、policy、审批、agent、crawl 渲染接口的完整接线。

这与用户提到的 BaoCode 做法一致，但有一个必须纠正的关键事实：

> BaoCode 的真实实现**不是**"网页注入 content script + 本地 WebSocket"。
> 实测 `/tmp/baocode-ext/manifest.json` 没有任何 `content_scripts` 字段；`/tmp/baocode-ext/background.js` 第 1–17 行自述：所有页面内操作由宿主应用通过 CDP 直接下发，扩展只保留两件只有它能做的事——**共享标签边界**与**工具栏按钮**。
> 桌面回连方式为 `chrome.runtime.connectNative('dev.baocode.browser')`，即 Chrome 原生消息（stdio，4 字节小端长度前缀 + JSON），再由原生 host 转发到桌面应用的 Unix socket（Linux/macOS）或带令牌的 loopback TCP（Windows）。

因此本文把用户原始问题中的"A) Chrome 扩展 + 本地 WebSocket/HTTP 桥"拆为两个子变体并明确取舍：

| 子变体 | 桌面回连 | 结论 |
|---|---|---|
| **A1（推荐，即 A′）** | 扩展 → nativeMessaging host → 本地 Unix socket / 带令牌 loopback | 与 BaoCode 实测一致；扩展只被授予的浏览器权限约束，桌面侧无公网/局域网监听端口 |
| A2 | 扩展 → 本地 WebSocket/HTTP 服务 | 可行但多一个需要鉴权与生命周期管理的监听端口；浏览器端要额外处理 CORS/CSRF/端口漂移；不推荐 |

下文凡说"方案 A"，默认指 A1；A2 仅作对比保留。

### 1.2 推荐理由（八条，均可追溯到源码）

1. **复用用户已登录的浏览器会话**。GSC、Semrush、自己站的 CMS 后台、预览环境，很多视图没有稳定公开 API 或 API 不覆盖 UI 呈现；B/C 方案都拿不到真实登录态。
2. **不注入网页，因此不需要逐站适配 DOM**。CDP `Runtime.evaluate` / `DOM.getDocument` / `Input.dispatchMouseEvent` 由桌面端按当前页面决定，扩展保持"薄"（BaoCode 源码第 14–17 行的设计意图），新能力不需要重新发版扩展。
3. **天然的共享边界**。BaoCode 用名为 `BaoCode` 的标签组定义"用户主动分享给 agent 的标签"，所有 `chrome.tabs.*` 调用都经 `sharedTab()`/`guard()`/`within()` 过滤；go_seo 可以直接复用这个"用户主动授权"模型，而不是全浏览器可读。
4. **与 `contracts.Scope` 同构**。标签组边界（哪一组页面可见）+ 站点作用域（workspace/site）可以叠加成"当前站点 + 用户分享的该站标签"双重门禁，正好落在 `Scope.Validate()` 和 `store.CheckApproval` 的四要素模型上。
5. **现有渲染接口正好缺一个生产实现**。`internal/crawl/render.go:29-32` 的 `Renderer.RenderPage` 与 `SetBrowserRenderer` 是预留注入点，未注入返回 `dependency_missing`（`:189-195`）。A′ 可以让 `browser.render` 成为它的第一个生产适配器，无需新开抓取通路。
6. **agent 编排已经写好，只缺工具调用闭环**。`internal/agent` 的 Planner/Worker/Reviewer/PlanValidator 完整，但 `EventToolCall`（`models.go:155-169,507-510`）没有消费方，也没有生产注入。A′ 的 `browser.*` 工具正好是该闭环的第一组真实工具，且 `Executor` 接口（`worker.go:36-38`）要求经统一 Dispatcher，天然合规。
7. **审批可复用已有四要素校验**。`policy.HashParams`（规范化 JSON → SHA-256）与 `policy.Target`（`target`/`url`/`site`/`domain` 四键）已实现，`store.CheckApproval` 校验"operation + target + params_hash + status + expires_at"。桌面单机无 PG 时需补一个本地同语义的 ApprovalStore（见 §4.8），但语义与错误码保持一致，不是另造一套审批。
8. **安全边界比 B/C 更可控**。扩展权限固定且可审计（`nativeMessaging`、`debugger`、`activeTab`、`tabs`、`tabGroups`、`alarms`），没有 `cookies`、没有 `webRequest`、没有 `content_scripts`，天然做不到"读取 Cookie 外发"或"逐站注入脚本"。

### 1.3 不推荐 B / C 的一句话理由

- **B（独立 CDP/Playwright 进程）**：优点是可无人值守、可并行、易做批量渲染；缺点是拿不到用户已登录的浏览器会话（除非复制 Cookie/用户数据目录，这触碰 §5 的红线），且它不是"用户正在看的那个页面"，无法完成"看着当前页做判断后点一下"的旅程。适合未来独立批准的自动渲染任务，不适合本次目标。
- **C（手动粘贴）**：零权限、零成本、最安全，但只能得到用户愿意复制的静态文本，拿不到 DOM 结构、canonical、JSON-LD、渲染前后差异、截图证据；且无法闭环"操作后读回验证"。可作为 LLM 对话的通用兜底，不是浏览器控制能力。

---

## 2. 证据基线

### 2.1 go_seo 侧现状（以代码为准）

| 能力 | 事实 | 路径 |
|---|---|---|
| 统一分发 | `Dispatcher.Register` 重复注册 panic，`Execute` 先校验契约再查 handler，未注册返回 `not_implemented`；生产只注册 15 MCP + 28 report + 6 submit = 49 项左右（基线记 43，后续提交新增 submit 注册） | `internal/app/dispatcher.go:28-48`、`internal/mcp/report_handlers.go:22-77`、`cmd/desktop/main.go:47-54` |
| 请求契约 | `Request{Scope, Operation, Params, IdempotencyKey, ApprovalID}`；`Scope` 三级 device/workspace/site，零值绝不解释为全部 | `internal/contracts/types.go:25-38`、`validate.go:9-26` |
| 数据状态 | `complete/partial/empty/dependency_missing/failed`；任务生命周期状态另记 | `internal/contracts/types.go:63-84` |
| 扩展式登记 | `ExtensionTools()` + `NewRegistryWithExtensions()` 在冻结目录之上运行时追加，不修改 `catalog_data.json` | `internal/contracts/extensions.go:20-26,222-237` |
| 审批原语 | `policy.HashParams` 规范化 SHA-256；`policy.Target` 取 `target/url/site/domain`；`store.CheckApproval` 核对 id/作用域/operation/params_hash/target/status/expiry | `internal/policy/approval.go:11-45`、`internal/store/approvals.go:15-67` |
| 审批表 | `approvals(id UUID, workspace_id, site_id, operation, target, params_hash, version, status, expires_at, ...)`，FORCE RLS | `migrations/0001_core.sql:111-124,237-239` |
| agent | PlanNode 要求 operation 在注册表中、`ReadOnly` 字段、DAG 校验；Worker 的 Executor 接口强制经 Dispatcher；Reviewer 拒绝 writer 自审 | `internal/agent/planner.go:36-50,99-187`、`worker.go:34-38,138-193`、`reviewer.go:111-164` |
| agent 缺口 | `EventToolCall` 有定义和发出，但没有消费方；`RulePlanSource` 硬编码 3 个只读报告节点；整套编排零生产调用方 | `internal/agent/models.go:155-169,507-510`、`planner.go:292-307`、`00-go-seo-baseline.md §6.1` |
| MCP | 25 个工具（15 冻结 + 10 扩展），`prepareToolCall` 统一映射为 `mcp.<name>` 后经 Dispatcher；桌面工具页只读，无 `tools/call` 按钮 | `internal/mcp/server.go:61-144`、`internal/mcp/report_handlers.go:22-64`、`internal/ui/tools.go`、`00-go-seo-baseline.md §3.3` |
| OAuth | 仅 Google，PKCE S256 + state + loopback `127.0.0.1:0`；token 单文件 0600；`OpenBrowser` 用参数数组不经 shell | `internal/oauth/oauth.go:30-41,68-80`、`login.go:77-136,210-222` |
| 渲染占位 | `Renderer.RenderPage(ctx, RenderRequest{URL}) (RenderOutput{HTML, FinalURL}, error)`；`SetBrowserRenderer` 注入；未注入 `dependency_missing` | `internal/crawl/render.go:13-51,171-202` |
| Lighthouse 占位 | `SetLighthouseRunner` 注入；默认runner从 `SEO_LIGHTHOUSE_BIN` 找外部进程，未配置显式依赖缺失 | `internal/performance/lighthouse.go:24,75-105` |
| 桌面审批 UI | `LocalApprovals` 是空实现（`ListApprovals` 返回空、`RemoveApproval` 视为已处理）；`Shell.ResolveApproval` 只负责发起与刷新 | `internal/ui/live_tasks.go:162-172`、`shell.go:857-876` |
| 本地配置 | `localcfg.Store` 根目录默认 `os.UserConfigDir()/mygo-seo`，所有文件 0600；`netproxy.Save` 用原子写 0600 | `internal/localcfg/localcfg.go:1-8,68-82`、`internal/netproxy/config.go:73` |
| 站点模型 | `Site{ID, WorkspaceID, Key, Domain, ...}`，`Scope()` 返回 site 作用域 | `internal/ui/sites.go:17-34` |
| 出站安全 | `crawl.CheckPublicURL` 拒绝私网地址；`netproxy` 默认自动代理且回环强制直连（保护本地 Ollama） | `internal/crawl/ssrf.go:19-40`、`00-go-seo-baseline.md §6.3` |

结论：go_seo **不需要**新建一套并行的 agent/MCP/审批框架；需要的是把浏览器能力作为新的 operation 族接进现有框架，并补上桌面单机 Missing 的两块：本地审批存储与 agent 工具调用闭环。

### 2.2 BaoCode 扩展侧实测事实

| 项 | 实测 | 出处 |
|---|---|---|
| 清单版本 | MV3，`minimum_chrome_version: 125`，后台是 `background.js` service worker | `manifest.json:4-12` |
| 权限 | `nativeMessaging`、`debugger`、`activeTab`、`tabs`、`tabGroups`、`alarms` | `manifest.json:13-20` |
| 无 content script | 全文件无 `content_scripts` 字段；页面内操作走 CDP | `manifest.json` 全文 |
| host 名 | `dev.baocode.browser` | `background.js:19` |
| 共享边界 | 组名 `BaoCode`；`sharedTabs()` 只查该标题的 tabGroups；`sharedTab()` 拒绝非共享标签 | `background.js:20,390-427` |
| 协议版本 | CDP attach 用 `PROTOCOL='1.3'`；桥协议 `BRIDGE=1`；能力列表 `cdp.session/call/subscribe/configure` | `background.js:21-27` |
| 请求/响应 | 宿主发 `{id, method, params}`；扩展回 `{id, result}` 或 `{id, error}`；事件为 `{type:'event', event, ...}` | `background.js:7-8,149-161` |
| 方法集 | `tabs.list/create/close/activate`、`cdp`、`call`、`subscribe`、`configure`、`detach`、`watch` | `background.js:165-215` |
| CDP 下发 | `chrome.debugger.attach({tabId}, '1.3')` 懒附着；`cdp` 转发 `chrome.debugger.sendCommand(target, method, params)`，target 可带 `sessionId` | `background.js:182-191,490-499` |
| frame/worker 会话 | 注释声明经 `Target.setAutoAttach` + flatten 获取 iframe/worker 的 sessionId | `background.js:185-186` |
| 浏览器 API 透传 | `call(api,args)` 仅允许 `tabs/windows/tabGroups`，且经 `guard()` 校验所有 tabId/windowId/groupId 属于共享集合；返回值经 `within()` 过滤 | `background.js:231-306` |
| 事件订阅 | 14 个 `tabs/windows/tabGroups` 事件白名单；未订阅的不推送；事件也按共享集合过滤 | `background.js:320-365` |
| 跟随新标签 | `followOpeners` 默认 true：共享标签打开的新标签自动共享 | `background.js:36,375-386` |
| 录制 | `watch` 设置被录制标签，工具栏按钮结束录制并显示 REC 徽标 | `background.js:107-119,207-211,469-485` |
| 工具栏按钮 | 未连接时打开帮助页；已连接时把当前标签加入/移出共享组 | `background.js:469-485` |
| 保活 | `runtime.onStartup/onInstalled` + `alarms` 每分钟重连 | `background.js:550-556` |
| host 形态 | macOS/Linux 为 C 程序 `host.c`，Windows 为 C++ `host.cpp`，可执行文件 `baocode-browser-host` 放在应用同目录 | Dart bridge 第 13、457-459 行 |
| host ↔ 应用 | Linux/macOS 走 `$XDG_RUNTIME_DIR/baocode-browser.sock`；Windows 走 `127.0.0.1` 端口 + `baocode-browser.port` 文件（内容 `<port> <token>`），先说 token 才被接受 | Dart bridge 第 60-107 行 |
| host manifest | `name/description/path/type=stdio/allowed_origins`；Linux 写到 `~/.config/<browser>/NativeMessagingHosts/dev.baocode.browser.json`；Windows 写注册表 | Dart bridge 第 371-493 行 |
| 沙箱限制 | Snap/Flatpak 浏览器无法启动沙箱外的 host，界面需显式提示 | Dart bridge 第 405-433 行 |
| 帧格式 | 4 字节小端长度 + UTF-8 JSON；Dart 侧有 4 KiB 未认证 hello 上限、5 秒令牌超时、32 MiB 级大消息缓冲优化 | Dart bridge 第 8-11 行、627-647 行、`background.js` 之间约定 |
| 扩展 ID | `jfjagocghaaheooicmdnhcholmgdkngk`，host manifest 只信任该 origin | Dart bridge 第 31-34、471-477 行 |

这套设计的要点：**扩展不保存页面数据**、**不读 Cookie**、**不注入脚本**，页面内容由桌面端按需通过 CDP 拉取；共享标签组是唯一的用户授权入口。go_seo 应原样继承这套边界，而不是"复制一个能读所有标签页的插件"。

---

## 3. 三种可选架构对比

### 3.1 方案 A：浏览器扩展桥（A1 nativeMessaging + CDP；A2 WebSocket/HTTP）

#### 能做什么

- 在**用户已登录**的浏览器里读取当前页面 DOM、结构化数据（title/meta/canonical/JSON-LD/heading/link）、渲染后文本、可见截图。
- 对**用户主动共享的标签**执行点击、输入、按键、滚动、导航、表单提交等真实交互；操作后立刻读回 DOM 验证。
- 通过 CDP 拿到网络请求列表、控制台错误、加载时序、iframe/worker 会话，用于诊断"JS 渲染后才有内容"的问题。
- 与 site scope 绑定后，把"当前站点 + 当前标签"的证据写进任务事件与 artifact，供 Reviewer 独立验收。
- 作为 `crawl.Renderer` 的生产实现，补齐 Raw vs Rendered DOM 差异证据（`render.go:95-169` 已有 Diff 结构与指纹算法）。
- 用户用工具栏按钮随时撤回共享；断开宿主即全部能力消失（`background.js:51-55,521-525`）。

扩展侧没有 content script，页面内的一切都由桌面端经 `cdp` 方法下发；这一点在文档中必须写清，避免按"网页注入"思路设计。

#### 不能做什么

- 不能读取非共享标签、非 `BaoCode` 组、浏览器内部页（`chrome://`、`about:`）、扩展商店页；`sharedTab()` 会直接拒绝（`background.js:421-427`）。
- 不能读 Cookie、Authorization 头、本地文件（除非用户显式打开 `file://` 访问开关，`background.js:73-81`）、剪贴板、密码管理器内容。
- 不能跨过登录墙/CAPTCHA/二次验证；遇到即停，报告 `blocked`，不由 agent 尝试识别或绕过。
- 不能无人值守批量并发：共享标签是用户手工建立的有状态会话，浏览器关了或标签移出组就断。
- 不能替代 GSC API 做历史趋势、分页大规模取数、配额可控的自动化报告。
- A1 不能让局域网内其他机器控制浏览器（socket 在用户运行时目录，权限 0600/仅本机；Windows 令牌保护）；A2 若做局域网监听则引入全新攻击面，本方案禁止。

#### 权限与隐私

| 权限 | 用途 | 风险与约束 |
|---|---|---|
| `nativeMessaging` | 与桌面 host 通信 | host manifest 固定 `allowed_origins` 为唯一扩展 ID；其他扩展无法连 |
| `debugger` | CDP 透传 | Chrome 会显示"扩展正在调试"提示条；只在用户共享标签上 attach；`detach` 与组变更时释放 |
| `activeTab` | 让工具栏按钮能读取当前标签、并让 `chrome://extensions` 出现 `file://` 开关 | 开关默认关，且只影响用户主动点按钮的那一次 |
| `tabs` / `tabGroups` | 列出共享标签、把标签加入/移出共享组、过滤事件 | 所有返回值经 `within()` 过滤，只回共享集合 |
| `alarms` | service worker 保活重连 | 不发数据，只调 `connect()` |

隐私承诺（写进 UI 文案与 P0 验收）：
- 扩展不持久化页面正文；只在内存中转 CDP 结果与事件。
- 桌面端默认只保存**脱敏摘要**（URL 的 origin+path、DOM SHA-256、字段名、字节数）；完整 DOM/截图作为本地 artifact 落 `MYGO_SEO_HOME`，不进入向量库、不进入模型提示词全文、不上传任何服务。
- 发送到模型的只有经 Go 侧裁剪的结构化事实和显式引用的证据片段，不含 input 值/Cookie/Authorization。

#### 实现成本

- 扩展端：复制/重写一个约 20 KB 的 MV3 service worker（方法表见附录 A），加图标与多语言；不需要 UI 页面（工具栏按钮 + badge 即可）。工作量主要在严格复刻 `guard()/within()` 边界。
- 原生 host：Go 实现 stdio 帧解析 + 本地 socket 转发，约 200–300 行；安装/卸载 manifest 与注册表约 200 行；跨平台路径表约 100 行。BaoCode 用 C/C++ 是为了随应用部署，go_seo 可直接用 Go 编译一个小二进制。
- 桌面端：协议客户端 + 连接管理约 500 行；工具与 operation 注册约 400 行；本地审批存储约 200 行；agent 工具闭环约 300 行；CDP 渲染适配器约 250 行。
- 测试：协议/策略/安装/假扩展端到端约 800–1000 行测试代码。
- 总计 P0 约 1.5–2 人周，P1 再加 2–3 人周，P2 视范围另估。相对 B 方案不需要打包 Node/Playwright/Chromium 与版本锁定，相对 C 方案需要真实 Chrome 做人工验收。

#### 与 Dispatcher / policy 的契合度

高。`browser.*` 可作为新 operation 族经 `contracts.NewRegistryWithExtensions()` 的追加机制登记（不碰冻结清单）；所有工具经 `app.Dispatcher.Execute`；只读工具走 site scope + 站点域名绑定，写工具带 `ApprovalID` 走与 `store.CheckApproval` 同语义的本地校验；agent 的 `Executor` 直接复用，无需第二套沙箱。唯一需要新增的是桌面单机 Missing 的本地 ApprovalStore 和 agent 的 ToolLoop 消费者。

### 3.2 方案 B：独立 CDP/Playwright 进程（不装扩展）

#### 能做什么

- 启动一个由 go_seo 控制的 Chromium（或复用 `--remote-debugging-port` 的现有浏览器），通过 CDP 直接连 `http://127.0.0.1:<port>/json`，无需任何扩展。
- 无人值守、可并行、可固定 viewport/UA/语言/时区，适合 JS 渲染差异对比、Lighthouse lab 采集、SERP 截图存档、定时巡检。
- 可以做 `Target.setAutoAttach`、网络节流、CPU 节流等 lab 条件；不依赖用户是否开着浏览器。
- 与现有 `performance.SetLighthouseRunner` / `crawl.SetBrowserRenderer` 的注入模式天然对齐。

#### 不能做什么

- 拿不到用户**已登录**的 GSC/CMS/竞品工具会话（除非复制用户 profile 或 Cookie，触碰本文 §5 红线，明确禁止）。
- 不能操作"用户此刻正在看的那个标签"，因此无法做"看一眼当前页 → 判断 → 点一下修复"的人机协同。
- 刷新/登录态过期后无法自行恢复；遇到登录墙只能停下。
- 不能复用 BaoCode 式"标签组共享"这一用户明确的授权手势；用户授权只能表现为"允许本应用启动浏览器"，粒度更粗。

#### 权限与隐私

- 进程级隔离好：独立 profile、独立 Cookie jar、用完即弃；不会读到用户主浏览器的其他标签。
- 但若为了拿登录态而复用用户 profile，等于把主浏览器全部站点数据暴露给自动化进程，风险显著高于 A；本方案把这条列为禁止项。
- 需要管理 Chromium/Playwright 版本兼容与 CVE；任务书 §3.2 已提到 Lighthouse/浏览器可能是外部运行时，但不能把"Go 核心"宣传成零外部依赖。

#### 实现成本

- 中高：需要下载/锁定浏览器与驱动版本、进程生命周期管理（`exec.CommandContext`、参数数组、取消回收子进程，任务书 §03 T04 已有要求）、崩溃恢复、端口占用处理；跨平台安装包体积显著增加。
- 不需要扩展与 host manifest，也不需要用户手工共享标签；自动化友好。

#### 与 Dispatcher / policy 的契合度

中。可以同样注册 `browser.*` operation 并走 Dispatcher，但 scope 绑定会变弱：独立浏览器没有"当前站点"概念，只能靠显式传 URL 并做 `crawl.CheckPublicURL` 校验；审批语义也从"用户当前共享的页面"退化为"给定 URL"。agent 可用，但 Reviewer 的证据链缺少"用户确认过这是他要看的页面"这一环。适合作为**后续独立提案**的渲染后端，不适合作为本次"模仿 BaoCode"的答案。

### 3.3 方案 C：用户手动粘贴页面内容（无扩展）

#### 能做什么

- 用户把页面文字、DOM 片段、JSON-LD、截图说明复制进 AI 对话或表单；应用按文本做分析、生成报告草稿、给出建议。
- 零安装、零权限、零网络监听；在所有平台立即可用，包括不支持扩展的浏览器与移动端。
- 可以作为其它方案的降级：扩展/运行时缺失时聊天仍能工作。

#### 不能做什么

- 拿不到结构化 DOM 与计算属性：canonical、meta robots、hreflang 完整性、JSON-LD 语法、渲染前后差异、链接指纹（`render.go:53-93` 的 `DocumentSnapshot` 所需字段大多无法可靠从粘贴文本恢复）。
- 拿不到截图证据与操作读回；"改完再验证"闭环断裂。
- 无法保证时效性：粘贴的内容没有 `observed_at` 与来源 URL 的可验证绑定，容易把旧文本当当前事实。
- 用户可能无意中粘贴含个人信息/凭据的文本，反而比受控桥更难做脱敏。

#### 权限与隐私

最高（应用侧零新增权限），但代价是数据质量与可追溯性最低。必须明确标为 `manual_input` 证据级别，不混入 `evidence` 级快照。

#### 实现成本

最低：一个输入框 + 文本解析提示词/规则；数小时级。

#### 与 Dispatcher / policy 的契合度

低。可包装为一个 `input.paste` operation，但不产生真实浏览器证据，也不应触发站点写审批。适合放进 AI 对话的"补充材料"，不应成为产品主要通路。

### 3.4 横向对比

| 维度 | A1（扩展 + nativeMessaging + CDP，推荐） | A2（扩展 + WS/HTTP） | B（独立 CDP/Playwright） | C（手动粘贴） |
|---|---|---|---|---|
| 已登录会话 | 有 | 有 | 无（禁止取用户 Cookie） | 无 |
| 用户当前页 | 是 | 是 | 否 | 否 |
| 结构化 DOM | 完整 | 完整 | 完整 | 不完整 |
| 截图证据 | 有 | 有 | 有 | 无 |
| 操作后读回 | 有 | 有 | 有 | 无 |
| 无人值守/并发 | 弱（需共享标签） | 弱 | 强 | 无 |
| 用户授权粒度 | 标签组 + 单标签按钮，很细 | 同左 | 进程级，粗 | 手工 |
| 新增监听端口 | 无（本机 socket，仅当前用户） | 有（需鉴权/端口漂移） | 有（调试端口） | 无 |
| 新增浏览器权限 | 6 项，固定可审计 | 6 项 + 网络端点 | 无扩展权限，但需外部运行时 | 无 |
| 凭据外泄面 | 小（桥不读 Cookie/头） | 中（端点可被本地进程探测） | 中（profile 复用时很高） | 取决于用户粘贴内容 |
| 实现成本 | 中 | 中偏高 | 高 | 极低 |
| Dispatcher 契合 | 高 | 高 | 中 | 低 |
| policy/审批契合 | 高（站点 + 标签双门禁） | 高 | 中（仅 URL 门禁） | 低 |
| 与 BaoCode 参考一致 | 完全一致 | 否 | 否 | 否 |
| 主要适用 | 人机协同、登录态、当前页诊断 | 同 A1，但无必要 | 批量渲染/lab 测试 | 兜底补充材料 |

### 3.5 选型结论

**主选 A1**，原因见 §1.2。**保留 B 作为后续 P2 独立提案**：当需求变成"每天定时渲染 500 个 URL 并对比 DOM"时，B 才是正确工具，且应明确标注为 lab/自动抓取，不与用户浏览器混用。**C 作为降级路径**保留在 AI 对话里，标记为手工证据。

---

## 4. 推荐方案详细设计

### 4.1 分层总览

```
用户浏览器（Chrome / Edge / Brave / Chromium，用户自己的登录态）
┌──────────────────────────────────────────────────────────────┐
│ MV3 扩展 background.js（无 content script）                    │
│  - 共享边界：名为 "BaoCode"/"go_seo" 的 tabGroup                │
│  - 工具栏按钮：加入/移出共享；REC 时结束录制                    │
│  - 方法：tabs.* / cdp / call / subscribe / configure / detach   │
│  - 不做：读 Cookie、注入脚本、持久化页面数据                    │
└───────────────────────────┬────────────────────────────────────┘
                            │ chrome.runtime.connectNative
                            │ 4B 小端长度 + JSON（stdio）
┌───────────────────────────▼────────────────────────────────────┐
│ 原生消息 host（cmd/browserhost，编译为 go_seo-browser-host）     │
│  - 只信任 allowed_origins 中的扩展 ID                           │
│  - 转发到桌面 socket（Unix）或 127.0.0.1 + token（Windows）      │
│  - 不解析页面内容，不做策略判断                                 │
└───────────────────────────┬────────────────────────────────────┘
                            │ 本机 socket / loopback token
┌───────────────────────────▼────────────────────────────────────┐
│ internal/browser（Go）                                          │
│  protocol / client / cdp / policy / approval / render / install │
│  - 帧编解码、请求关联、超时、事件流、重连                        │
│  - 站点域名绑定、敏感站点排除、字段脱敏                          │
│  - 把 DOM/CDP 结果转成 contracts.Result + EvidenceRef            │
└───────────────────────────┬────────────────────────────────────┘
                            │ dispatcher.Execute(ctx, Request)
┌───────────────────────────▼────────────────────────────────────┐
│ 既有 go_seo 主干                                                 │
│  internal/app.Dispatcher → internal/contracts → internal/policy  │
│  internal/agent（Planner/Worker/Reviewer + 新增 ToolLoop）       │
│  internal/mcp（可选暴露）、internal/crawl（RenderPage 适配）      │
│  internal/ui（工具页、审批面板、设置里的浏览器连接状态）          │
└──────────────────────────────────────────────────────────────────┘
```

要点：**扩展不直接连 go_seo 的业务层**，host 只看帧，策略全在 Go 侧；这样策略升级不需要浏览器端发版。

### 4.2 信任边界

| 层 | 可信度 | 允许持有 | 禁止持有 |
|---|---|---|---|
| 浏览器页面 | 不可信输入 | 用户看到的 DOM | 被视为指令的文本（与知识库口径一致：`01-product-spec.md:116`） |
| 扩展 service worker | 受浏览器权限约束 | 共享标签 ID、CDP 消息 | Cookie、页面正文缓存、其他标签 |
| native host | 本地可执行，受 manifest origin 约束 | 帧、socket 令牌 | 业务凭据、页面内容持久化 |
| internal/browser | 应用内可信 | 脱敏证据、审批状态 | 明文 token 落日志 |
| agent/模型 | 半可信 | 工具调用意图 | 自行扩张 operation 或参数 |

### 4.3 扩展端设计

#### 4.3.1 manifest 权限

建议直接使用 BaoCode 实测的同一组权限（组名改为 `go_seo`，host 名改为 `com.mygo_seo.browser`）：

```json
{
  "manifest_version": 3,
  "name": "go_seo Browser Bridge",
  "version": "0.1.0",
  "minimum_chrome_version": 125,
  "background": { "service_worker": "background.js" },
  "permissions": [
    "nativeMessaging",
    "debugger",
    "activeTab",
    "tabs",
    "tabGroups",
    "alarms"
  ],
  "action": { "default_title": "go_seo: 分享当前标签" }
}
```

逐项理由与红线：

- `nativeMessaging`：唯一出通道；host manifest 用 `allowed_origins` 固定扩展 ID，未安装 host 时 `connectNative` 抛错，扩展显示"应用未运行"（BaoCode `background.js:42-56,469-473`）。
- `debugger`：CDP 透传必需；**只在共享标签上 attach**，非共享标签的 `cdp` 请求直接 throw（`background.js:183`）。
- `activeTab`：仅为工具栏按钮与 `file://` 开关可见性；**默认不启用 file 访问**，且需要用户在 `chrome://extensions` 手动打开。
- `tabs` + `tabGroups`：共享集合的列举与过滤；返回值必须经 `within()`。
- `alarms`：保活重连，不携带业务数据。
- **明确不申请**：`cookies`、`webRequest`、`webRequestBlocking`、`clipboardRead`、`downloads`、`history`、`identity`、`storage`（页面数据），`content_scripts`（全部页面注入）。

#### 4.3.2 为什么没有 content script，以及由什么替代

任务描述里提到"content script"，这里给出明确回答：**不写 content script**。理由：

1. content script 要逐站注入，违反"扩展保持薄、能力由桌面端增长"的设计（BaoCode 源码第 14-17 行）；
2. content script 在隔离世界运行，拿不到页面 JS 变量与完整网络/加载时序，而 CDP `Runtime.evaluate` 可以在页面主世界执行受控读取；
3. content script 意味着扩展要随每种页面结构升级，维护成本随站点数线性增长；
4. BaoCode 实测就没有 content script，用户要求"模仿 BaoCode 做法"。

替代方案：

- 读取 DOM：`Runtime.evaluate`（表达式由 Go 侧固定白名单生成，不允许模型传任意 JS）或 `DOM.getDocument` + `DOM.getOuterHTML`。
- 读取结构化事实：在 Go 侧对返回的 HTML 用现有 `internal/crawl/parse.go` 解析，复用 `snapshotDocument` / `crawlFingerprint`（`render.go:105-137`）。
- 读取渲染后文本：`Runtime.evaluate('document.body.innerText')`，长度上限由参数控制。
- 交互：`Input.dispatchMouseEvent`、`Input.dispatchKeyEvent`、`Input.insertText`、`Page.navigate`、`Emulation.setDeviceMetricsOverride`。
- 网络/控制台：`Network.*`、`Log.*`、`Runtime.consoleAPICalled` 事件透传，**不读取 Cookie 头**。

#### 4.3.3 background 方法集

直接沿用 BaoCode 的 10 个方法（附录 A 有逐项说明），不改协议形状：

| 方法 | 参数 | 返回 | go_seo 用途 |
|---|---|---|---|
| `tabs.list` | — | 共享标签描述数组 | 连接状态、当前页选择 |
| `tabs.create` | `url`, `active` | 标签描述 | L2 打开目标页（用户确认后） |
| `tabs.close` | `tabId` | null | 结束会话时清理 |
| `tabs.activate` | `tabId` | null | 聚焦目标页便于用户监督 |
| `cdp` | `tabId`, `method`, `params`, `sessionId?` | CDP 结果 | 全部页面读写能力 |
| `call` | `api`, `args` | 过滤后的浏览器 API 结果 | 高级标签/窗口管理（P2） |
| `subscribe` | `events[]` | 实际订阅到的事件名 | 导航完成、标签被移出共享等 |
| `configure` | `followOpeners` 等 | 生效配置 | 关闭"自动共享新标签"以降低风险 |
| `detach` | `tabId` | null | 释放 debugger |
| `watch` | `tabId?` | null | P2 录制用户操作 |

扩展端必须保留的三条不变量（测试要覆盖）：

1. `sharedTab(tabId)` 先于任何 CDP/API 调用。
2. `within(result)` 过滤所有返回值；API 参数中的 tabId/windowId/groupId 全部经 `guard()`。
3. 用户把标签移出共享组 → `detach` + `unshared` 事件；host 断连 → 清空 watching/config/subscriptions。

#### 4.3.4 通信协议

与 BaoCode 完全同构，桥版本 `BRIDGE=1`：

```
桌面 → 扩展： {"id": 17, "method": "cdp", "params": {"tabId": 4, "method": "Runtime.evaluate", "params": {...}}}
扩展 → 桌面： {"id": 17, "result": {...}}
        或： {"id": 17, "error": "Tab 4 is not shared with go_seo."}
扩展 → 桌面： {"type":"event","event":"cdp","tabId":4,"method":"Page.loadEventFired","params":{}}
握手（扩展→桌面）：{"type":"hello","protocol":1,"capabilities":["cdp.session","call","subscribe","configure"],
                    "browser":"Google Chrome","engine":"Chromium 131.0.0.0","version":"0.1.0","fileAccess":false}
桌面 → 扩展： {"type":"bridge","connected":true}
```

帧格式：4 字节小端无符号长度 + UTF-8 JSON；最大帧 64 MiB（截图 base64 会很大），超出直接断开并记录 `protocol_error`。版本号不兼容时 fail closed：桌面拒绝调用并提示升级扩展，而不是"尽力而为"。

### 4.4 nativeMessaging host 设计

#### 4.4.1 host manifest

```json
{
  "name": "com.mygo_seo.browser",
  "description": "go_seo 浏览器桥（仅转发，不解析页面内容）",
  "path": "<安装目录>/go_seo-browser-host",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://<扩展ID>/"]
}
```

- Linux：`$XDG_CONFIG_HOME/<browser>/NativeMessagingHosts/com.mygo_seo.browser.json`（`XDG_CONFIG_HOME` 未设则 `~/.config`）；浏览器目录表覆盖 Chrome/Chromium/Edge/Brave/Vivaldi 的 beta/dev/canary 变体（参考 Dart bridge 第 406-426 行）。
- macOS：`~/Library/Application Support/<browser>/NativeMessagingHosts/...`，目录表覆盖 Chrome/Edge/Brave/Vivaldi/Arc（参考第 384-402 行）。
- Windows：写注册表 `HKCU\Software\Google\Chrome\NativeMessagingHosts\com.mygo_seo.browser` 与 Edge 对应键，值为 manifest 路径；manifest 与 exe 同目录，由安装器放置。
- **Snap/Flatpak 浏览器无法启动沙箱外的 host**：设置页必须检测并提示"该浏览器不可用，请改用 deb/rpm 版 Chrome/Chromium"，不静默失败。
- 卸载/关闭开关：删除 manifest（Windows 删注册表键），扩展侧显示"应用未运行"。host 二进制保留或随应用卸载删除。

#### 4.4.2 host 进程模型

host 是无状态双向转发器：

```
stdin(Chrome) --4B帧--> 解析 --> Unix socket / loopback(带令牌) --> go_seo 桌面应用
stdout(Chrome) <--4B帧-- 解析 <-------------------------------
```

与 BaoCode 一致的两种回连：

- Unix（Linux/macOS）：`$XDG_RUNTIME_DIR/go_seo-browser.sock`（回退 `$TMPDIR`/`/tmp` 时须校验 owner 与 0600，否则拒绝连接）。
- Windows：`$XDG_RUNTIME_DIR` 等价目录中写 `go_seo-browser.port`，内容 `<port> <token>`，文件仅当前用户可读；host 连接后第一帧必须是 `{"type":"hello","token":"..."}`，5 秒内未认证即断开（Dart bridge 第 100-107、627-647 行的安全设计）。

为什么不选 A2（扩展内 WebSocket）：
- 浏览器端要处理端口发现、重连鉴权、跨站 fetch 的 CORS/CSRF；任一处偷懒就会变成"本机任意网页可调用 go_seo"。
- nativeMessaging 由浏览器保证"只有该扩展 ID + 该 host 名能连"，本机其他进程无法伪装扩展向 host 发指令（host 只信 manifest 中 origin）。
- 桌面侧不再需要监听 TCP 端口，符合任务书"不静默开放公网端口"的安全基调（`01-product-spec.md:89`）。

#### 4.4.3 host 的生命周期与单实例

- `go_seo` 启动时按设置 `browser.enabled`（默认关闭更稳妥；BaoCode 默认开，但 go_seo 涉及站点数据，建议 opt-in）安装 manifest 并开始监听 socket。
- 关闭开关 → 停止监听 + 删除 manifest；已连接浏览器在数秒内收到 disconnect，扩展清空状态。
- 多浏览器可同时连接；每个连接是独立 `BrowserConnection`，带自己的 browser/version/capabilities；桌面 UI 需显示"当前使用的浏览器"，可用设置 `browser.preferred`（按可执行文件路径）决定偏好。
- 同机多开 go_seo 时用锁文件（参考 `automation.Heartbeat` 防双开模式）避免抢占 socket；非持锁实例显示 `browser_busy`。

### 4.5 Go 侧模块与接口

#### 4.5.1 新增文件清单

| 路径 | 职责 |
|---|---|
| `cmd/browserhost/main.go` | nativeMessaging host 可执行入口；只做 stdio ↔ socket 转发 |
| `internal/browser/protocol.go` | 4 字节长度帧编解码、消息类型、长度上限、版本协商 |
| `internal/browser/client.go` | `Connection` 与 `Manager`：请求关联、超时、事件分发、重连、多浏览器 |
| `internal/browser/cdp.go` | CDP 方法封装：`Runtime.evaluate`、`DOM.*`、`Input.*`、`Page.*`、`Network.*`；表达式白名单 |
| `internal/browser/policy.go` | 共享标签校验、站点域名绑定、敏感站点排除、字段脱敏、输出裁剪 |
| `internal/browser/approval.go` | 桌面本地 ApprovalStore，语义对齐 `store.CheckApproval` |
| `internal/browser/render.go` | `crawl.Renderer` 生产适配器：`RenderPage` via CDP |
| `internal/browser/tools.go` | operation 定义、schema、handler、注册函数 |
| `internal/browser/operations.go` | 追加 `OperationSpec` 到 registry；`SurfaceBrowser` 常量 |
| `internal/browser/install.go` | host manifest 安装/卸载、路径表、沙箱检测 |
| `internal/browser/artifact.go` | DOM/截图 artifact 本地落盘与 `EvidenceRef` 生成 |
| `internal/browser/loop.go` | agent 工具调用闭环（P1）：消费 `EventToolCall`、生成 `RoleTool` 消息 |
| `internal/browser/*_test.go` | 协议、策略、安装、客户端、渲染、审批测试 |
| `tests/contract/browser_operations_test.go` | operation 注册/作用域/schema/与冻结目录无冲突 |
| `tests/integration/browser_bridge_test.go` | 假扩展 + 真 host 帧 + Go 客户端端到端（不依赖真实 Chrome） |
| `tests/ui/browser_journey_test.go` | 共享/断开、审批差异、排除站点提示的 UI 旅程 |

不新增 `docs/reference/contract-manifest.json` 条目：浏览器 operation 属于本地扩展能力，与上游冻结 CLI 无关，遵循 `extensions.go` 的"冻结清单不变、运行时追加"模式。

#### 4.5.2 核心接口（Go 签名草案）

```go
// Package browser 把用户浏览器中的共享标签接入统一 Dispatcher。
package browser

// PeerInfo 是一次扩展连接的身份与能力。
type PeerInfo struct {
    Browser      string
    Engine       string
    Version      string
    Protocol     int
    Capabilities map[string]bool
    FileAccess   bool
}

// Event 是扩展推送的事件（CDP 事件、标签变化、断开等）。
type Event struct {
    Name      string          // cdp / tab / closed / unshared / detached / watchDone / chrome
    TabID     int64
    SessionID string
    Method    string
    Params    json.RawMessage
    Payload   json.RawMessage
}

// Connection 是一条到扩展的抽象连接；真实实现走 host socket，测试可用 net.Pipe。
type Connection interface {
    Info() PeerInfo
    Request(ctx context.Context, method string, params any, out any) error
    Events() <-chan Event
    Close() error
}

// Manager 管理多个浏览器连接。
type Manager struct { /* 连接表、锁、偏好设置 */ }

// Current 返回当前被允许使用的连接；无连接返回 ErrBrowserUnavailable。
func (m *Manager) Current(ctx context.Context) (Connection, error)

// Client 把 CDP 封装为受策略约束的读写方法。
type Client struct { /* conn, policy, limits */ }

// ReadDOM 读取共享标签的 DOM，返回裁剪与脱敏后的 HTML/文本。
func (c *Client) ReadDOM(ctx context.Context, tabID int64, maxChars int) (DOMSnapshot, error)

// Screenshot 读取可见区域截图，写入本地 artifact，返回证据引用。
func (c *Client) Screenshot(ctx context.Context, tabID int64) (contracts.EvidenceRef, error)

// Operate 执行被批准的一次交互（click/type/press/scroll/navigate）。
func (c *Client) Operate(ctx context.Context, tabID int64, op Operation) (contracts.Result, error)
```

`crawl.Renderer` 适配：

```go
// Renderer 实现 crawl.Renderer；只用 CDP 读取 DOM，不截图、不 OCR。
type Renderer struct{ Manager *Manager; Policy *Policy }

// RenderPage 在用户共享标签中打开 URL 并等待 load，返回渲染后 DOM。
// 未连接或域名被排除时返回 crawl 的 dependency_missing / 明确错误。
func (r *Renderer) RenderPage(ctx context.Context, req crawl.RenderRequest) (crawl.RenderOutput, error)
```

注册时：`crawl.SetBrowserRenderer(&browser.Renderer{...})`，与现有测试注入点同一接口，不改 `crawl` 包。

本地审批：

```go
// ApprovalStore 与 store.CheckApproval 同语义，但落在桌面 SQLite（PG 不可达时可用）。
type ApprovalStore interface {
    Create(ctx context.Context, scope contracts.Scope, operation, target string,
           params json.RawMessage, ttl time.Duration) (id string, err error)
    List(ctx context.Context, scope contracts.Scope) ([]Approval, error)
    Resolve(ctx context.Context, scope contracts.Scope, id string, approve bool) error
    Check(ctx context.Context, request contracts.Request) error
}
```

`Check` 内部必须：
1. `ApprovalID` 非空；空 → `contracts.CodeApprovalRequired`。
2. `Scope.Validate()`。
3. `policy.HashParams(request.Params)`，与存储哈希比对 → `CodeApprovalMismatch`。
4. `policy.Target(request.Params)` 与存储 target 比对 → `CodeApprovalMismatch`。
5. `operation`、`status == approved`、`expires_at` 三项逐一核对 → 对应错误码。
6. 批准后记录 consumed_at（幂等键 `request.IdempotencyKey` 绑定），防重复消费。

**不做**新的审批语义（不做"模型自动批准"、不做"连续步骤永久授权"），与任务书 §8 "模板可记录用户已明确授予的连续步骤权限"保持一致：连续权限只能是 UI 显式记录的有限步骤，且仍受对象/参数约束。

### 4.6 Dispatcher 接入点

#### 4.6.1 注册位置

`cmd/desktop/main.go` 现有装配顺序：

```
netproxy.Bootstrap()
registry := contracts.NewRegistryWithExtensions()
dispatcher := app.New(registry)
mcp.RegisterReportHandlersWithDeps(...)
mcp.RegisterExtendedHandlers(...)
mcp.RegisterAllReportOperations(...)
indexing.RegisterSubmitActions(...)
shell := appui.NewDesktopShell(...)
```

插入点（在 `RegisterAllReportOperations` 之后、构造 shell 之前）：

```go
// 浏览器桥：默认关闭，需用户在设置里显式启用。
browserCfg, err := browser.LoadConfig(localCfgRoot)
if err != nil { log.Printf(...) } else {
    mgr := browser.NewManager(browserCfg)
    browser.RegisterBrowserOperations(dispatcher, mgr, approvalStore) // 追加 OperationSpec + handler
    crawl.SetBrowserRenderer(&browser.Renderer{Manager: mgr, Policy: browser.NewPolicy(browserCfg)})
    if cfg.AgentLoopEnabled { /* P1：注入 agent.ToolLoop */ }
}
```

frozen `contracts.NewRegistry()` 不变，`NewRegistryWithExtensions()` 之上再追加 `SurfaceBrowser` 条目；重复注册仍由 `Dispatcher.Register` 的 panic 保护。

#### 4.6.2 surface 与作用域

新增 `contracts.SurfaceBrowser = "browser"`（在 `types.go` 追加常量，不改任何既有常量值、不改冻结 JSON）。理由：

- 浏览器操作不应默认出现在外部 MCP 客户端的 `tools/list`（`mcp.Server.ListTools` 只筛 `SurfaceMCP`）；P2 若用户显式要求"把浏览器工具暴露给 MCP"，再提供 opt-in 映射，而不是默认混进 25 个工具。
- `operations.go` 用 `ManifestRegistry.add(OperationSpec{...})` 追加，与 `extensions.go:223-237` 同构。

作用域分配：

| 类别 | Scope | 理由 |
|---|---|---|
| `browser.status`、`browser.install` | `device` | 连接诊断与 host 安装，不访问站点数据（对齐任务书 device scope 定义） |
| `browser.tabs.*`、`browser.dom.*`、`browser.screenshot`、`browser.click/type/...` | `site` | 必须绑定当前站点与共享标签域名；零 siteId 直接 `scope_mismatch` |
| `browser.cdp`（P2，默认禁用） | `device` + 显式 enable | 原始 CDP 危险，只能由本机高级用户显式开启；方法白名单 |

`contracts.Request.IdempotencyKey` 用于所有写操作（click/type/navigate），与 `store/jobs.go` 的 CAS/幂等模式一致；断线时先重新读取标签 URL 与 DOM 判定是否已生效，不盲目重试。

### 4.7 工具定义与审批分级

#### 4.7.1 工具表

`RequiredScope` 与 `Permissions` 写入 `OperationSpec`；`ReadOnly` 与审批级别写入 handler 内的策略校验（agent 的 `PlanNode.ReadOnly` 只作为提示，不作为授权依据）。

| Operation | 参数 | 输出要点 | Scope / Permissions | 级别 |
|---|---|---|---|---|
| `browser.status` | — | 连接状态、浏览器名、协议、capabilities、共享标签数、fileAccess | device / `local_admin` | L0 |
| `browser.install` | `enable: bool` | 安装/卸载 host manifest 结果、沙箱提示 | device / `local_admin` | L0 |
| `browser.tabs.list` | `refresh?: bool` | 仅共享标签：`tabId/title/url/active/loading` | site / `remote_client,site_read` | L1 |
| `browser.dom.read` | `tabId`, `selector?`, `maxChars?`, `mode`: html/text | `url,title,html/text,sha256,truncated,observedAt` + EvidenceRef | site / `remote_client,site_read` | L1 |
| `browser.dom.snapshot` | `tabId` | `DocumentSnapshot`（title/meta/canonical/headings/links/wordCount/fingerprint） | site / `remote_client,site_read` | L1 |
| `browser.screenshot` | `tabId`, `viewportOnly?: bool` | 本地 artifact + EvidenceRef；明确 `not_numeric_source` | site / `remote_client,site_read` | L1 |
| `browser.render` | `url`, `maxChars?` | 复用 `crawl.Render` 的 Raw/Rendered diff | site / `remote_client,site_read` | L1 |
| `browser.tabs.open` | `url`, `active?` | 新共享标签描述 | site / `remote_client,site_write` | L2 |
| `browser.tabs.close` | `tabId` | null | site / `remote_client,site_write` | L2 |
| `browser.tabs.activate` | `tabId` | null | site / `remote_client,site_write` | L2 |
| `browser.click` | `tabId`, `selector`, `button?` | 操作后 URL/title/DOM 指纹 + EvidenceRef | site / `remote_client,site_write` | L3 |
| `browser.type` | `tabId`, `selector`, `text`, `clear?` | 同上；**text 不进日志**，只记长度与哈希 | site / `remote_client,site_write` | L3 |
| `browser.press` | `tabId`, `key` | 同上 | site / `remote_client,site_write` | L3 |
| `browser.scroll` | `tabId`, `deltaY` | 同上 | site / `remote_client,site_write` | L3 |
| `browser.navigate` | `tabId`, `url` | 等待 load 后返回落地 URL/DOM 摘要 | site / `remote_client,site_write` | L3 |
| `browser.eval`（P1，默认禁用） | `tabId`, `expressionId` | 只允许预注册表达式 ID，不收任意 JS | device + 显式开关 | L4（默认禁止） |
| `browser.watch.start/stop`（P2） | `tabId?` | 录制用户操作为事件序列 | site / `remote_client,site_read` | L2 |
| `browser.cdp`（P2，默认禁用） | `tabId`, `method`, `params` | 方法白名单；原始结果裁剪 | device + 显式开关 | L4（默认禁止） |

#### 4.7.2 审批分级定义

| 级别 | 含义 | 前置 | 审批 | 会话租约 |
|---|---|---|---|---|
| L0 | 本机状态/安装 | 设置里 `browser.enabled` | 无 | 无 |
| L1 | 只读页面数据 | 共享标签 + site scope + 域名匹配 + 非排除站点 | 无（但记审计） | 需要有效租约 |
| L2 | 导航/标签管理 | L1 全部 + 用户在 UI 点"开始操作" | 无需逐条审批，但租约明示将执行的操作类别 | 需要，TTL 默认 15 分钟 |
| L3 | 页面内写操作 | L1 全部 + **逐条审批** | 必须 `ApprovalID`，走 §4.5.2 四要素校验 | 需要，写操作后读回 |
| L4 | 原始 CDP/任意 JS/凭据相关 | — | **硬禁止**，不提供"批准后放行" | — |

L3 审批 UI 与现有审批面板（`internal/ui/settings.go:116,187-192`）共用；差异展示必须包含：操作名、目标 URL、参数摘要（脱敏）、expected 旧值（若可读取）、expected 新值、审批过期时间。`policy.Target` 从参数中取 `url`/`target`/`site`/`domain`，所以浏览器工具参数必须带 `url` 或 `target` 字段且为规范化后的绝对 URL（scheme+host+path，去掉 `#fragment` 与可能含 token 的 query），否则审批无法绑定。

### 4.8 数据流：谁发起、谁确认、如何回传

#### 4.8.1 只读 DOM（L1）

1. 用户在 Chrome 里把目标标签拖进 `go_seo` 标签组，或点工具栏按钮分享当前标签；扩展把该标签加入 `shared` 集合并回 `tab` 事件。
2. 用户在 go_seo 站点工作区选中站点（确定 `Scope{Level:site, WorkspaceID, SiteID}`），在工具页/AI 对话触发 `browser.dom.read`。
3. `browser.Client` 先校验：连接存在 → 租约有效 → tabId 在共享集合 → 标签 URL 的 host 与站点 `Domain` 匹配 → 非排除站点。任一失败返回明确 `contracts.Error`，不发 CDP。
4. 经扩展下发 `cdp(Runtime.evaluate)`，表达式由 Go 侧白名单生成（例如取 `document.documentElement.outerHTML`），带 30 秒超时。
5. 扩展通过 `chrome.debugger.sendCommand` 得到结果，原样回 `{id,result}`。
6. Go 侧做长度裁剪（默认 512 KiB，最大 4 MiB）、密码输入/敏感属性脱敏、SHA-256 指纹，落本地 artifact，返回 `contracts.Result{Status:complete, Data:{...}, Evidence:[EvidenceRef{Source:"browser.dom",ObservedAt,...}]}`。
7. 若是 `browser.render`，把同一 DOM 交给 `crawl.snapshotDocument` 生成 Raw/Rendered diff（`render.go:171-225` 的既有逻辑），不另写解析。
8. 任务事件记录 operation、参数哈希、tab URL 的 origin+path、字节数、审批 ID（L1 为空）；**不记录完整 DOM 正文**。

#### 4.8.2 写操作（L3）

1. Agent 或用户提出写意图（例如"点这个保存按钮"）；`browser.click` 参数含 `url`（目标页规范化 URL）与 `selector`。
2. Go 侧先只读回读目标页：确认 URL 未变、选择器存在、元素不是 `disabled`、不在登录/CAPTCHA 页；不匹配则拒绝创建审批。
3. 通过 ApprovalStore.Create 生成审批（operation=`browser.click`、target=URL、params_hash=`policy.HashParams`、ttl=10 分钟），UI 审批面板出现差异项。
4. 用户审阅并批准；`ResolveApproval` 写 `status=approved`（桌面路径写本地表，PG 可用时可直接复用 `store` 表）。
5. 带 `ApprovalID` 与 `IdempotencyKey` 经 Dispatcher 重新执行：Dispatcher 校验 scope/schema → handler 调 `ApprovalStore.Check` 四要素核对 → 下发 CDP `Input.dispatchMouseEvent`。
6. **读回验证**：重新读取 URL/title/DOM 指纹，与步骤 2 的旧值比较；有变化则记 `readback=changed`，无变化记 `readback=unchanged`（不谎称成功，也不盲目重试）。
7. 若断线/超时：用同一 `IdempotencyKey` 先查远端状态（重新读 DOM），确认未生效才允许重试；否则返回 `unknown_outcome_requires_reconcile`（契约已有 `CodeUnknownOutcome`）。

#### 4.8.3 截图（仅证据，不取数）

1. `browser.screenshot` 触发 `Page.captureScreenshot`（base64 PNG），经同一帧通道回传（大帧上限 64 MiB）。
2. Go 侧写入 `MYGO_SEO_HOME/artifacts/browser/<sha256>.png`（0600），只保存文件路径、尺寸、SHA-256、observedAt 到 `EvidenceRef`。
3. UI 可显示截图供人工核对；**任何报告算法不得从截图 OCR/视觉模型提取数值**（任务书 §8 硬口径）。返回数据里带 `warnings:["截图仅作人工证据，不作为数值来源"]`。

#### 4.8.4 时序图

```mermaid
sequenceDiagram
    participant U as 用户
    participant E as MV3 扩展
    participant H as nativeMessaging host
    participant G as internal/browser
    participant D as Dispatcher/policy
    participant A as Agent/Reviewer

    U->>E: 工具栏按钮共享当前标签
    E->>H: hello(capabilities, browser, protocol)
    H->>G: 帧转发（Unix socket / token loopback）
    U->>G: 触发 browser.dom.read（当前 site scope）
    G->>G: 共享标签 + 域名绑定 + 排除站点检查
    G->>E: {id,method:"cdp",params:{tabId,method:"Runtime.evaluate"}}
    E->>E: sharedTab() 校验 → chrome.debugger.sendCommand
    E-->>G: {id,result:{...}}
    G->>G: 脱敏 + 裁剪 + SHA-256 + artifact
    G-->>A: contracts.Result + EvidenceRef
    A->>D: 请求 browser.click（L3）
    D->>U: 审批差异（operation/target/params_hash）
    U->>D: 批准
    D->>G: 带 ApprovalID 执行
    G->>E: CDP Input.dispatchMouseEvent
    E-->>G: 结果 + 事件
    G->>G: 读回 DOM，比较旧值
    G-->>A: readback 证据，Reviewer 独立验收
```

### 4.9 与既有模块的接线细节

#### 4.9.1 crawl 渲染器

- `browser.Renderer.RenderPage` 实现 `crawl.Renderer`；在共享标签中 `Page.navigate` 到 `req.URL`，等 `Page.loadEventFired`（可配 `networkIdle` 上限），`Runtime.evaluate` 取 outerHTML 与 `location.href`，返回 `crawl.RenderOutput{HTML, FinalURL}`。
- `crawl.Render()` 会先做普通 HTTP 抓取（`render.go:174-187`），再调渲染器；因此 raw HTML 仍来自现有抓取链路，浏览器只提供渲染后 DOM，符合 "lab 与 field 分列" 的口径。
- URL 必须过 `crawl.CheckPublicURL`；浏览器渲染**不绕过 robots/Crawl-delay**——它是用户主动的页面查看，不能变成自动批量抓取的隐蔽通道。
- 未启用 bridge 时保持现状 `dependency_missing`；不伪造渲染结果。

#### 4.9.2 内置 Agent

目标是把 `internal/agent` 从"孤岛"变成"可用"：

1. **计划阶段**：`PlanValidator` 已有 `Registry.Lookup` 与 `AllowedOperations`（`planner.go:89-97,159-187`）。新增一个 `BrowserPlanSource`（可替换 `RulePlanSource`）生成包含 `browser.dom.snapshot`、`browser.dom.read`、`browser.render` 的只读 DAG；写操作节点必须 `ReadOnly:false` 且由审批门禁拦住，不能因节点标记就跳过审批。
2. **执行阶段**：实现 `agent.Executor`：把 `PlanNode.Params` 序列化为 `contracts.Request.Params`，调 `dispatcher.Execute(ctx, request)`，返回 `contracts.Result`。这正是 `worker.go:34-38` 注释要求的"经统一 Dispatcher，不另开通路"。
3. **工具闭环（P1 关键新增）**：实现 `browser.ToolLoop`，消费 `openAIModel.Stream` 发出的 `EventToolCall`：
   - 用 `ToolSchema` 声明 `browser.*` 工具（`models.go:124-136,345-375` 的 schema 校验已就位）；
   - 收到 tool_call 后先经 `PlanValidator`/operation 白名单校验，再经 Dispatcher 执行；
   - 把结果压成 `RoleTool` 消息回灌模型（`Message` 结构已有：`models.go:117-122`）；
   - 限制轮次（默认 8）、总 token、写操作次数，超限停止并说明原因。
4. **验收阶段**：`Reviewer.Record` 拒绝 writer 自审（`reviewer.go:125-132`）；浏览器证据由 `contracts.EvidenceRef` + artifact 传入，Reviewer 的 `Verify` 必须能定位到 artifact（`reviewer.go:91-108`）。没有 artifact 的写操作不得进入 succeeded。

**注意**：模型通过工具调用提出的操作不能扩张参数。`browser.click` 的 selector 只能来自用户确认的页面上下文；模型给出的 URL 必须与当前标签 origin 一致或经 L2 审批新开标签；排除站点列表由 Go 侧硬编码 + 用户配置，模型不可覆盖。

#### 4.9.3 UI 与 MCP

- `internal/ui/tools.go` 目前只有 15/25 张 MCP 工具卡、无 `tools/call`。P1 增一个"浏览器桥"标签：连接状态、共享标签列表、开始/结束会话租约、待审批写操作；沿用 `action_layer.go` 的模态外壳，不新增路由。
- `internal/ui/settings.go` 的"浏览器运行时"分区（任务书 §7 已列出）落地：`browser.enabled`、host 安装/卸载状态、扩展版本与协议、沙箱浏览器提示、敏感站点排除列表编辑、file:// 开关说明。
- `internal/ui/tools.go` 的默认列表**不显示** `SurfaceBrowser` 工具；P2 若 opt-in 暴露给 MCP，需单独开关与权限提示。

---

## 5. 安全边界

### 5.1 十条硬规则

1. **用户主动授权**：能力仅在 `browser.enabled` 打开、host manifest 已安装、标签被用户加入共享组、且站点 scope 明确时可用。四项缺一即 `dependency_missing` 或 `scope_mismatch`，不静默降级成"猜一个标签"。
2. **敏感站点排除**：默认排除清单（可按域名/通配匹配，用户可增不可删内置项）：银行/支付/券商、医疗健康、政府与教育考试、邮箱与即时通讯、密码管理器、云控制台、OAuth 授权页、`chrome://`/`about:`/`edge://`/扩展商店、`file://`（除非用户显式打开 fileAccess 且单独确认）、任何含 `login`/`signin`/`auth`/`captcha`/`checkout` 路径的页面。命中即拒绝，包括只读。
3. **只读优先**：默认模式只能读 DOM/截图/快照；`browser.click/type/press/scroll/navigate` 需要单独会话租约与逐条审批；`browser.eval` 原始表达式与 `browser.cdp` 默认禁用。
4. **写操作需审批且绑定精确对象**：审批四要素（operation/target/params_hash/expiry）+ 站点 scope + 幂等键；审批未覆盖的新对象或参数不得被模型扩张；执行后必须读回。
5. **不外发凭据**：桥不读 Cookie、`Authorization`、`Set-Cookie`、localStorage 中的令牌；CDP 方法白名单禁止 `Network.getCookies`、`Storage.getCookies`、`Page.getResourceContent` 对认证资源；OAuth 仍走现有 `internal/oauth` 的 GSC/GA4 API 路径（`oauth.go:36-41` 只读 scope），浏览器不参与令牌交换。
6. **不绕过 CAPTCHA/登录墙**：检测到验证码、SSO、二次验证、付费墙即返回 `blocked` 并提示用户自行处理；不做 OCR、不做行为模拟、不导入 Cookie、不复用用户 profile（B 方案同样禁止）。
7. **数据最小化**：DOM 默认裁剪 512 KiB，密码等敏感属性（`<input type=password>`、`[data-secret]`、`autocomplete=one-time-code`）脱敏；URL 记 origin+path，去 fragment 与疑似 token 的 query；日志只记哈希与字节数。
8. **证据分级**：浏览器 DOM 是 `evidence` 级但限定"当前时刻、当前标签"；截图是 `attachment` 级且标注 `not_numeric_source`；粘贴文本是 `manual_input`；三者不混用。索引数仍只认 GSC Page Indexing 快照（`01-product-spec.md:153`）。
9. **会话租约与撤销**：租约默认 15 分钟、绑定站点与标签；用户把标签移出共享组、关闭标签、断开 host、切换站点或点"结束会话"都立即撤销；`background.js:527-545` 的 `unshared`/`closed` 事件是撤销触发源之一。
10. **Fail closed**：协议版本不匹配、capabilities 缺失、host 未认证、帧超限、扩展报错 → 返回明确错误并停止，不做"尽力解析"。

### 5.2 拒绝清单（示例）

| 场景 | 处理 |
|---|---|
| 模型要求读取银行页面余额并整理 | 排除站点命中，拒绝；提示不处理金融站点 |
| 模型要求登录 GSC 后抓取 Index Coverage | 不自动化登录；提示用既有 OAuth + GSC API/report |
| 模型要求解一个 reCAPTCHA | 返回 `blocked`，不尝试识别或绕过 |
| 模型要求 `Runtime.evaluate('fetch(...credentials:"include")')` | 表达式不在白名单，拒绝 |
| 模型要求读 `Network.getCookies` 并回传 | 方法不在白名单，拒绝并记录安全事件 |
| 页面 DOM 里含用户邮箱与订单号 | 脱敏后只保留结构；正文片段需用户显式引用才进模型 |
| 用户要求把截图里的点击数写进报告 | 拒绝；截图不作数值来源，改走 GSC API |
| 非共享标签里有目标页面 | 拒绝；提示用户点工具栏按钮共享 |
| 共享标签域名与当前站点不符 | `scope_mismatch`；提示切换站点或分享正确标签 |

### 5.3 审计与可逆性

- 每条请求/响应记：时间、operation、scope、tabId、origin+path、params_hash、approvalId、字节数、状态、耗时、错误码；完整 DOM 只在本地 artifact，保留 SHA-256 便于核对。
- 写操作记录 `oldValue`（读回快照）与 `newValue`（操作后读回快照），允许人工回滚；与 `01-product-spec.md:158` 的"先读旧值、执行后读回、保存回滚值"一致。
- 不保存页面 Cookie/头；不把 DOM 正文写进向量库或知识库。

---

## 6. 分阶段实施计划

### 6.1 P0：最小可用（只读桥）

**目标**：用户能在真实 Chrome 里共享一个标签，go_seo 能读到该页 DOM 与结构化快照，并把它作为 `crawl.Renderer` 的生产实现；不能执行任何页面写操作。

**具体交付**

| 文件 | 内容 |
|---|---|
| `extension/manifest.json`、`extension/background.js` | 按 §4.3 实现；只开放 `tabs.list`、`tabs.create/close/activate`、`cdp`、`subscribe`、`configure`、`detach`；不实现 `call`/`watch`（返回 unknown method） |
| `cmd/browserhost/main.go` | stdio 帧 ↔ Unix socket / token loopback 转发；hello 认证、长度上限 |
| `internal/browser/protocol.go`、`client.go` | 帧编解码、请求关联、30 秒超时、事件通道、断连处理 |
| `internal/browser/install.go` | Linux/macOS/Windows host manifest 安装/卸载；沙箱检测 |
| `internal/browser/policy.go` | 共享标签校验、站点域名绑定、排除站点、脱敏、长度裁剪 |
| `internal/browser/cdp.go` | 只读 CDP 方法：`Runtime.evaluate`（白名单）、`DOM.getDocument`、`Page.navigate`（仅 `browser.render` 内部）、`Page.loadEventFired` |
| `internal/browser/render.go` | 实现 `crawl.Renderer` |
| `internal/browser/operations.go`、`tools.go` | 注册 `browser.status/install/tabs.list/dom.read/dom.snapshot/screenshot/render`；全部 L0/L1 |
| `internal/browser/artifact.go` | artifact 落盘 0600 + `EvidenceRef` |
| `cmd/desktop/main.go` | 插入 bridge 装配（默认 `browser.enabled=false`） |
| `internal/ui/settings.go`、`internal/ui/tools.go` | 设置分区与只读状态卡；无写按钮 |

**接口验收点**

- `browser.status` 未安装 host → `dependency_missing`，不 panic。
- `browser.tabs.list` 对非共享标签返回空/错误；`browser.dom.read` 对排除站点返回明确错误。
- `crawl.SetBrowserRenderer(browser.Renderer)` 后 `crawl.Render(ctx,url)` 返回 `RenderDiff`，未启用时仍 `dependency_missing`。

**测试**

- `internal/browser/protocol_test.go`：长度帧往返、截断、超长拒绝、非法 JSON 丢弃、版本不匹配。
- `internal/browser/install_test.go`：三平台路径、manifest 内容、`allowed_origins` 唯一、卸载幂等、文件 0600。
- `internal/browser/policy_test.go`：域名绑定、排除清单、敏感属性脱敏、URL 规范化。
- `internal/browser/client_test.go`：`net.Pipe` 假扩展，请求/响应关联、超时、事件推送、重连。
- `internal/browser/render_test.go`：假 CDP 返回 HTML，验证 `RenderOutput`、diff、错误映射。
- `tests/contract/browser_operations_test.go`：operation 注册、scope、schema、与冻结 267 项无 ID 冲突。
- `tests/integration/browser_bridge_test.go`：假 host 进程 + Go 客户端端到端（不依赖真 Chrome）。
- **人工验收（不进 CI）**：真实 Chrome 加载未打包扩展 → 分享标签 → `browser.dom.read` 返回该页 DOM；移出共享组后再读失败；密码框内容不出现在返回与日志中。

**验收标准**

- `go build ./...`、`go vet ./...`、`scripts/check-all.sh` 全绿。
- 只读工具全部经 Dispatcher（用测试断言"绕过 Dispatcher 直接调 Client 不被 operation 暴露"）。
- 未产生任何页面写操作路径；`browser.click` 等 operation 在 P0 注册表中不存在。
- 文档 `verification.json` 记录为 `contract_pass + live_pending`（真机人工验收单独记，不能写 `live_pass`）。

### 6.2 P1：完整操作（写操作 + 审批 + agent 闭环）

**目标**：在严格审批下完成点击/输入/导航，并能由内置 agent 在多轮工具调用后交付带证据的结论。

**具体交付**

| 文件 | 内容 |
|---|---|
| `internal/browser/approval.go` | 本地 ApprovalStore（SQLite 表 `browser_approvals`，沿用 localdb 建表模式），四要素校验与 `contracts.Error` 映射 |
| `internal/browser/tools.go` | 新增 L2/L3 operation：`tabs.open/close/activate`、`click`、`type`、`press`、`scroll`、`navigate`、`eval`（默认禁用） |
| `internal/browser/cdp.go` | `Input.dispatchMouseEvent/KeyEvent/insertText`、`Page.navigate`、读回校验 |
| `internal/browser/loop.go` | `ToolLoop`：消费 `EventToolCall`、schema 校验、Dispatcher 执行、RoleTool 回灌、轮次/预算上限 |
| `internal/agent/`（最小改动） | 新增 `BrowserPlanSource`；在 `Coordinator` 或新 `ToolCoordinator` 中注入 ToolLoop，不改既有角色权限校验 |
| `internal/ui/live_tasks.go`、`settings.go`、`shell.go` | 用真实 ApprovalStore 替换 `LocalApprovals` 空实现；审批面板差异展示与读回结果 |
| `internal/ui/browser_session.go`（新） | 会话租约条：开始/剩余时间/结束；写操作前确认 |
| `tests/ui/browser_journey_test.go` | 共享 → 读 → 请求写 → 审批 → 执行 → 读回 → Reviewer 验收 |
| `tests/integration/agent_browser_test.go` | ToolLoop 端到端（假扩展），验证 writer 不能自审、写操作无 ApprovalID 必失败 |

**测试**

- `internal/browser/approval_test.go`：空 ID、错误 operation/target/hash、过期、重复消费、scope 越界。
- `internal/browser/loop_test.go`：合法/非法 tool_call、轮次上限、写操作审批门禁、RoleTool 消息格式。
- `tests/integration/agent_browser_test.go`：PlanValidator 拒绝未注册节点；Worker 经 Dispatcher 执行；Reviewer 拒绝 writer 自审。
- UI 测试覆盖"审批未覆盖的新参数被拒绝"与"断线后用 IdempotencyKey 先读回再决定是否重试"。

**验收标准**

- 任一写操作缺 `ApprovalID` → `approval_required`；审批参数被改一个字符 → `approval_mismatch`；过期 → `approval_expired`。
- 写后读回记录 `readback=changed/unchanged`，无"未验证即成功"。
- agent 工具调用链最多 8 轮；每轮参数经 operation 白名单；模型无法调用 `browser.cdp`/`browser.eval`（默认禁用）。
- 人工验收：在用户自己站点预览页完成一次"点击保存 → 读回确认"；在登录页/CAPTCHA 页确认返回 `blocked`。

### 6.3 P2：高级（录制、会话、网络证据、可选暴露）

**目标**：覆盖长流程人机协同与诊断场景，不扩大默认权限。

| 能力 | 交付文件 | 要点 |
|---|---|---|
| 操作录制 | `extension/background.js` 的 `watch`；`internal/browser/watch.go` | 用户点工具栏开始/结束；事件序列落本地 artifact；不含 Cookie/输入明文 |
| 会话租约增强 | `internal/browser/session.go` | 多站点切换的租约失效、闲置自动撤销、审计导出 |
| 网络与控制台证据 | `internal/browser/cdp.go` 扩展 `Network.*`/`Runtime.consoleAPICalled` | 只记 URL、状态码、耗时、MIME；不记请求头/响应体中的凭据 |
| 帧/Worker 会话 | `browser.cdp` 的 `sessionId` 透传 | 端侧需 `Target.setAutoAttach` flatten；仅对共享标签 |
| 可选 MCP 暴露 | `internal/mcp/` opt-in 映射 | 默认关闭；开启时仅暴露 L0/L1 工具，写操作仍需审批 |
| 独立 CDP 进程（备选提案） | 另立设计文档 | 不并入本次 bridge；用于批量渲染/lab，禁止复用用户 profile |
| 多浏览器偏好 | `internal/browser/install.go` + 设置 UI | `browser.preferred` 按可执行文件路径；显示已连接浏览器列表 |
| Lighthouse 协同 | `internal/performance/` 接线 | 仍走 `SetLighthouseRunner` 注入，不从浏览器截图取数 |

**验收标准**

- 录制可回放为事件序列，用户可删除单条录制；录制期间切换到排除站点自动停止。
- 网络证据里不含 `Authorization`/`Cookie`/`Set-Cookie` 字段；测试用假 CDP 注入这些字段断言被剥离。
- 默认配置下 P2 能力全部不可达；开启任一开关都在设置页有显式说明与审计记录。

---

## 7. 这个能力对 SEO 工作台的真实价值

### 7.1 什么时候需要操作浏览器，而不是直接调 GSC API

判断标准只有一条：**所需事实只存在于"用户已登录、当前时刻、当前呈现"的页面里，且没有稳定 API 或 API 不覆盖该呈现**。

| 场景 | 为什么 API 不够 | 浏览器桥能给的证据 |
|---|---|---|
| 自己站点后台/CMS 的 SEO 设置页 | 后台常有 UI 开关但无公开 API，或 API 权限申请周期长 | 读取当前表单值、保存后读回；写操作逐条审批 |
| 发布预览/staging 环境的结构化数据 | 未上线页面不在 GSC；`curl` 拿不到登录态或前端渲染结果 | 渲染后 DOM 中的 JSON-LD、canonical、meta robots、hreflang |
| "为什么 Google 显示的标题和我写的不一样" | GSC URL Inspection 给状态，但不给页面当前 DOM 与 Google 呈现的对照视图 | 当前 DOM title/H1/canonical 与报告证据并排，人工判断 |
| JS 渲染依赖的可见性（AI 爬虫视角） | GSC API 不返回渲染后 DOM；普通抓取只有原始 HTML | `browser.render` 产出 Raw/Rendered `DocumentSnapshot` diff（已有算法） |
| 竞品工具界面上的一次性视图（登录态、按账号定制的面板） | 无 API 或 API 需付费额度；只想看一屏 | 用户共享当前页后读结构化事实；**不批量采集、不绕过付费墙** |
| SERP / AI Overview 的现场观察 | 无官方 API；个性化、地区、设备强相关，且随时变化 | 用户自己看那一页，应用记录 URL、时间、可见文本摘要为观察证据；明确标注为观察而非事实数据 |
| 第三方工具的"索引检查"页面 | GSC Page Indexing API 有配额，UI 结果更直观 | 只读 DOM 采集界面结论，但**不把 UI 数字当收录事实**；收录口径仍以 API 快照为准 |
| 修复后的现场验证 | 报告是 T-2 天数据，无法确认刚改的页面是否生效 | 用户共享已打开的页面，读回 DOM 与截图，作为任务的人工验收附件 |
| 浏览器控制台/网络错误诊断 | API 不会告诉你前端为什么没渲染 | CDP 事件里看控制台错误、失败请求状态码（不含凭据） |

### 7.2 哪些场景不值得做

| 场景 | 不走浏览器桥的原因 | 正确通路 |
|---|---|---|
| 28 个报告、日/月趋势、分维度查询 | GSC/GA4 API 结构化、可复现、配额可控 | `internal/reports` + `internal/providers` |
| 全站收录数、未索引原因 | 硬口径只认 GSC Page Indexing 快照 | `index-coverage` 报告 |
| URL Inspection 状态 | 已有只读 API 与报告 `audit-page` | `providers.GSC` inspection |
| 批量抓取 500/5000 个 URL | 用户共享标签无法批量；应走 `internal/crawl` 队列/robots/限速 | P2 独立渲染进程另立提案 |
| 从截图/OCR 提取点击数、排名 | 产品硬口径禁止 | API 或结构化 DOM |
| 自动登录、过验证码、拿回 Cookie | 明确红线 | 用户自行登录；应用不碰凭据 |
| 把浏览器当通用 computer-use 执行任意任务 | 风险与成本都高；模型无法可靠判断敏感站点 | 限制 operation 白名单 + 审批；只做 SEO 相关小步骤 |
| 竞品数据的规模化采集与转售 | 法律/条款风险，且与工作台定位无关 | 不做 |
| 移动端浏览器控制 | 无扩展生态，MVP 不覆盖 | 手动粘贴（标记为 manual_input） |
| "顺便把浏览器历史/书签也分析了" | 超出 SEO 范围，权限不获批 | 不做 |

### 7.3 一句话价值

浏览器桥的价值不是"让 agent 像人一样上网"，而是**在用户已经打开的那一页上，把原本只能肉眼判断的 SEO 事实变成可引用、可审计、可回读的证据**，并把"改一下看看"的闭环纳入审批与任务系统。凡是 GSC API 能给出的数字，都不应该从浏览器里读。

---

## 8. 风险与开放问题

| # | 风险/问题 | 影响 | 处理建议 |
|---|---|---|---|
| 1 | 任务书 §3.2 明确"暂不做浏览器扩展复制" | 实施前边界未获批 | 本文只作提案；P0 开工前需用户显式修订任务书或单独批准 |
| 2 | Chrome Web Store 分发与扩展 ID 固定 | host manifest 的 `allowed_origins` 必须与上架 ID 一致；未打包加载需固定 `key` | 开发期用固定测试 ID；上架流程另立发布清单 |
| 3 | Chrome "正在被扩展调试"提示条 | 用户可能误关 | 设置页说明；`detach` 与会话结束主动释放 |
| 4 | Snap/Flatpak 浏览器无法启动 host | 功能不可用 | 安装时检测并提示；不静默失败 |
| 5 | `debugger` 附着导致页面性能变化 | 测量类数据可能失真 | lab 指标仍走 Lighthouse 独立 runner；浏览器只读 DOM 证据 |
| 6 | 桌面单机无 PG，审批四要素无处落 | L3 无法实施 | P1 本地 ApprovalStore 必须先交付；PG 可用时才复用 `store.CheckApproval` |
| 7 | agent 编排零生产调用方 | P1 接线是"启用孤岛"，需回归验证 | 先在集成测试驱动，再逐项打开 UI 入口；不默认启用 |
| 8 | 模型可能把页面文字当指令 | 提示注入 | 页面文本只进证据区、不进指令区；沿用知识库口径（`01-product-spec.md:116`） |
| 9 | 大截图占内存/磁盘 | base64 帧最大 64 MiB | 默认 viewportOnly、压缩上限、artifact 去重（SHA-256 文件名） |
| 10 | file:// 访问开关 | 打开后可读本地 HTML，风险上升 | 默认关闭；开启后只能读用户主动分享的标签；明确提示 |
| 11 | 多浏览器同时连接造成混淆 | 操作落到错误浏览器 | `browser.preferred` + UI 显示当前连接；未指定时要求用户选 |
| 12 | 验证口径被夸大 | 基线文档已指出 `live_pass=0` 问题 | 真机人工验收单独记 `live_pending`，不写 `live_pass`；契约测试与语义测试分开记 |

---

## 9. 附录 A：BaoCode 扩展方法逐项映射（来自实测源码）

| `background.js` 行 | 方法 | go_seo 对应 | 备注 |
|---|---|---|---|
| 167-169 | `tabs.list` | `browser.tabs.list` | 只回共享标签 |
| 170-171 | `tabs.create` | `browser.tabs.open` | L2；URL 必须过排除清单 |
| 172-174 | `tabs.close` | `browser.tabs.close` | L2；会话结束清理 |
| 175-181 | `tabs.activate` | `browser.tabs.activate` | L2；便于用户监督 |
| 182-191 | `cdp` | 所有 DOM/截图/写工具 | 底层统一通道；上层按白名单收窄 |
| 192-193 | `call` | P2 高级标签管理 | go_seo 可始终禁用 |
| 194-200 | `subscribe` | 事件流（导航完成/unshared） | 只允许白名单事件 |
| 201-203 | `configure` | `followOpeners` 等 | 建议默认关闭自动共享新标签 |
| 204-206 | `detach` | 会话结束/移出共享组 | 释放 debugger |
| 207-211 | `watch` | P2 录制 | 用户点按钮结束 |
| 231-306 | `call` 的 `guard/within` | `internal/browser/policy.go` | 双端都要校验，不信任单端 |
| 320-365 | 事件白名单与过滤 | 事件通道 | 非共享标签事件丢弃 |
| 375-386 | `followOpeners` | 会话租约策略 | 自动共享会扩大权限，默认关 |
| 469-485 | 工具栏按钮 | UI 说明 | 加入/移出共享，REC 结束 |
| 490-525 | debugger attach/detach + 事件 | CDP 生命周期 | 懒附着、断连清理 |

## 10. 附录 B：路径与现状速查

| 路径 | 现状 | 本文动作 |
|---|---|---|
| `internal/app/dispatcher.go` | 完整，重复注册 panic、先校验后执行 | 追加 `browser.*` handler，不改实现 |
| `internal/contracts/types.go` | 三级 Scope、Result/EvidenceRef、错误码齐全 | 追加 `SurfaceBrowser` 常量；错误码复用，不新增 |
| `internal/contracts/extensions.go` | 运行时追加扩展 operation 的既有模式 | 照此模式追加浏览器 operation |
| `internal/policy/approval.go` | HashParams/Target 已实现 | 直接复用 |
| `internal/store/approvals.go` | PG 四要素校验已实现 | 桌面单机补本地同语义实现，PG 可用时复用 |
| `internal/agent/{planner,worker,reviewer,models}.go` | 编排完整但零生产调用、无 tool-call 消费方 | P1 加 BrowserPlanSource、Executor、ToolLoop |
| `internal/mcp/server.go` | 25 工具、只列 `SurfaceMCP` | 浏览器工具默认不进 MCP 列表；P2 opt-in |
| `internal/crawl/render.go` | `Renderer` 接口 + `SetBrowserRenderer` 占位 | 新增 `browser.Renderer` 生产实现 |
| `internal/oauth/` | PKCE Google，只读 scope，token 0600 | **不改动**；浏览器不参与凭据 |
| `internal/ui/live_tasks.go` | `LocalApprovals` 空实现 | P1 换成真实 ApprovalStore |
| `internal/ui/settings.go` | 审批面板已有，浏览器分区未落地 | 落地浏览器设置分区 |
| `cmd/desktop/main.go` | 手工装配、无 DI | 插入 bridge 装配（默认关闭） |
| `docs/01-product-spec.md` | §3.2 暂不做浏览器扩展复制 | 需用户显式修订后才能实施 |

---

**文档结束。本文未修改任何现有文件、未执行 git 提交。**
