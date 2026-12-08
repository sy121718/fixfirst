# BaoCode 浏览器插件（Chrome 扩展）能力与架构调研

> 调研日期：2026-11-30
> 调研性质：只读调研，不写代码、不改其他文件、不提交 git。
> 目标：为「go_seo 内置 agent 通过浏览器插件操作网页」的自研方案提供事实基础与设计参照。

## 0. 证据分级与来源清单

本文每条结论尽量给出来源，来源分三级：

- **[源码]** 直接读到的代码/清单，用户提供的真实插件包与官方开源库逐字节核对一致：
  - 用户提供的 zip 解压目录：`/tmp/baocode-ext/`（由协调者提供；`manifest.json` 713 字节、`background.js` 18,842 字节、`_locales/{en,zh_CN}/messages.json`、4 个图标、`_metadata/verified_contents.json`）。
  - 官方开源库 `github.com/baocode-dev/baocode` 的 `main` 分支（2026-11-29 最后更新）：本地副本 `/tmp/bc/`，关键路径 `browser_extension/background.js`、`lib/browser/*.dart`、`macos/BrowserBridge/host.c`、`windows/BrowserBridge/dev.baocode.browser.json`、`site/browser-privacy.html`、`docs/browser-extension-store/README.md`、`release-notes/*`。
  - 已核验：用户提供的 `background.js` 与 GitHub 的 `browser_extension/background.js` **逐字节一致**（`diff -q` 无差异，均 18,842 字节），用户包即商店 0.2.1 版本源码。
- **[商店]** Chrome 应用商店信息，通过第三方镜像 Crx搜搜页面 DOM 与内嵌 `window.__NUXT__` JSON 读取（官方 `chromewebstore.google.com` 域名被当前环境拦截）：
  - <https://www.crxsoso.com/webstore/detail/jfjagocghaaheooicmdnhcholmgdkngk>
- **[官网]** 官方站页面（curl 取回 HTML）：
  - <https://baocode.dev/zh/download>、<https://baocode.dev/browser-privacy>、<https://baocode.dev/zh/browser-privacy>
  - README：<https://github.com/baocode-dev/baocode>（`README.md` 第 43–45、80 行）
  - 发布说明：`release-notes/1.3.0.en.md`、`1.5.0.en.md`、`1.9.0.en.md`、`1.9.1.zh.md`、`2.0.1.en.md`
- **[推断]** 无法直接证明、由代码结构推导的结论，文中逐一标注。

复现命令（本次调研实际使用）：

```bash
# 官方仓库与用户包核对
curl -sSL https://codeload.github.com/baocode-dev/baocode/tar.gz/refs/heads/main -o /tmp/baocode2.tar.gz
tar xzf /tmp/baocode2.tar.gz -C /tmp/bc --strip-components=1
diff -q /tmp/baocode-ext/background.js /tmp/bc/browser_extension/background.js  # 无输出=一致
```

## 1. 产品定位与基本事实

### 1.1 一句话概括

BaoCode 扩展是**把桌面端 AI 编码 agent 的“手和眼”借给用户浏览器里已登录的标签页**的桥接层：扩展本身几乎没有业务逻辑（只有一个 18.8 KB 的 service worker），所有“读页面、点击、输入、调试”的智能都在桌面应用一侧；扩展只负责（a）把浏览器原生消息转成 CDP 命令与标签页 API 调用，（b）守住“只有用户共享的标签页可被操作”这条安全边界。[源码：`browser_extension/background.js` 文件头注释]

官方 README 原文（[官网] <https://github.com/baocode-dev/baocode>）：

> With the BaoCode extension (Chrome, Edge, Brave, Arc), agents work in your live, signed-in browser rather than in a loop of blind screenshots: stylus-grade input, React and Vue state, WebSocket tracing, source breakpoints and 1 ms performance profiling. They only see the tabs you share with them, and everything stays on your computer.
> （借助 BaoCode 扩展，agent 在你真实的、已登录的浏览器里工作，而不是盲目截图循环：压感级输入、React/Vue 状态、WebSocket 追踪、源码断点、1 ms 性能剖析。它们只能看到你共享的标签页，一切数据留在本机。）

### 1.2 商店元数据

| 项目 | 值 | 来源 |
| --- | --- | --- |
| 扩展 ID | `jfjagocghaaheooicmdnhcholmgdkngk` | [商店] 页面 URL、`window.__NUXT__` JSON；[源码] `lib/browser/browser_bridge.dart:32` |
| 名称 / 语言 | BaoCode；English（默认）+ 中文（中国） | [商店] `availableLanguages: ["English","中文（中国）"]` |
| 版本 | 0.2.1（商店与本地包一致） | [商店]；[源码] manifest.json `"version": "0.2.1"` |
| 类别 | 开发者工具（Developer Tools） | [商店] |
| 上架时间线 | 更新日期 2026-11-17（商店镜像 lastUpdateDate=1794898465） | [商店] |
| 用户量 / 评分 | 1000 位用户；5.0 分（5 条评价，均为 5 星） | [商店] |
| 包大小 | 17.23 KiB（crx 压缩后） | [商店]；解压后 `background.js` 18,842 字节 |
| 最低浏览器内核 | Chromium 125 | [商店] `"minKernelVersion": "125"`；[源码] manifest `minimum_chrome_version` |
| 开发者 / 联系 | Jable；`leokuncn@gmail.com` | [商店] |
| 隐私政策 | <https://baocode.dev/browser-privacy> | [商店]；[官网] |
| 隐私实践声明 | 单一用途：让桌面 app 的 AI agent 使用用户共享的标签页……；数据使用勾选「网站内容」+「用户活动」 | [源码] `docs/browser-extension-store/README.md` 「隐私（Privacy practices）」节 |
| 分发 | Public（公开，所有地区）；审核备注强调“必须安装桌面 app 才能工作，不装时工具栏按钮只打开说明页” | [源码] 同上「分发」节 |
| 自动发布 | GitHub Actions `extension.yml` 的 `store` 任务通过 Chrome Web Store API 上传并提交审核 | [源码] 同上「CI 自动提交」节 |

注意：商店镜像详情页的中文概述与官方 `docs/browser-extension-store/README.md` 的详细说明一致。[商店] [源码]

### 1.3 依赖形态：扩展是“半边大脑”，桌面 app 是另一半

商店说明明确：需要在 macOS 上安装 BaoCode（[商店] 详细描述的英文原文：`Requires BaoCode (https://baocode.dev/download) on macOS`）。但源码实际已扩展到 macOS / Windows / Linux 三平台：

- [源码] `lib/browser/browser_bridge.dart:119-120`：`supported => Platform.isMacOS || Platform.isWindows || Platform.isLinux`。
- [官网] 发布说明 `release-notes/1.5.0.en.md:13`：“The browser extension works on Linux, in Chrome, Chromium, Edge, Brave and Vivaldi.”
- [官网] 下载页当前文案仍写 Chrome/Edge/Brave/Arc 与“macOS 和 Windows 都支持”，Linux 支持通过发布说明体现；设置页还提示 Snap/Flatpak 沙箱浏览器连不上（[源码] `lib/l10n/app_localizations_zh.dart` `browserSettingsSandboxedDescription`）。

即：**扩展单独安装几乎不做事**；未连接桌面 app 时工具栏按钮只打开 `https://baocode.dev/download#browser` 说明页（[源码] `background.js` 的 `HELP` 常量与 `chrome.action.onClicked` 处理）。

### 1.4 与编辑器（桌面 app）的关系

用户说“BaoCode 就是你（编辑器）现在用的这个编辑器”——准确说法是：

- BaoCode 是一个 Flutter 原生桌面应用（控制面），运行 Claude Code（或用户配置的其他模型服务），自带代码编辑器、终端、Git、会话、MCP、Skills 等；[官网] <https://github.com/baocode-dev/baocode>、<https://www.builderoom.com/zh-CN/product/baocode>（后者为第三方评测）。
- agent 的浏览器能力不是扩展给的，而是桌面 app 在 agent 会话里注册的一组 MCP 风格工具，名字统一为 `mcp__baocode__browser_*`（[源码] `lib/browser/browser_tools.dart:36` 注释；本次调研会话中这些工具确实以 `mcp__baocode__browser_tabs` 等名称暴露给 agent，属于一手观察）。
- 扩展只是这些工具到真实浏览器的“线”。

## 2. 插件的全部功能清单

### 2.1 功能总览（按用户可感知的维度）

| 功能 | 说明 | 来源 |
| --- | --- | --- |
| 共享标签页隔离 | agent 只能操作黄色「BaoCode」标签页分组里的标签页：agent 自己开的、用户拖入的、用户点工具栏按钮共享的。其他标签页“仍归用户所有”。 | [商店] 详细描述；[官网] 隐私页；[源码] `background.js` `sharedTabs()/sharedTab()/isShared()` |
| 工具栏按钮共享/取消 | 点击按钮把当前标签页加入 BaoCode 分组；再点一次移出分组并断开调试。录制模式下按钮变成“完成”。 | [商店] 详细描述；[源码] `chrome.action.onClicked` |
| 实时可视 | BaoCode 侧边栏实时显示 agent 正在操作的标签页；用户随时接管。（注意：1.9.0 起侧边栏的“浏览器页”被移除，但“每一步在对话里可见、agent 工具照常可用”，[官网] `release-notes/1.9.0.en.md:27`） | [商店] 详细描述；[源码] `lib/browser/browser_welcome.dart` 文案 |
| 演示一次就会（watch） | agent 请求“看你操作”，用户同意后在共享标签页里自己操作一遍；扩展把点击、输入、按键、滚动、导航等逐步记录（密码框内容永不记录），点「完成」后 agent 收到步骤、截图与网络错误，并可存成 JSON 回放。 | [商店] 详细描述；[官网] 隐私页；[源码] `lib/browser/browser_watch.dart`（注入脚本 `_watchScript`、`Runtime.addBinding('__baoWatchStep')`，最长 30 分钟，单次工具调用等待 10 分钟） |
| 真正调试 | agent 读取共享标签页的 console、网络请求、性能追踪；设置断点、单步、查看作用域变量；读 React/Vue 组件与事件处理器；模拟手机/慢网；拦截/改写请求。 | [商店] 详细描述；[官网] `release-notes/1.3.0.en.md:7`；[源码] `lib/browser/browser_debug_tools.dart`、`browser_sources.dart` |
| 多浏览器、多实例 | 可同时连接 Chrome、Edge、Brave、Arc（Linux 还支持 Chromium、Vivaldi）；设置里显示浏览器名、引擎版本、程序路径，可指定“使用这个浏览器”，未连接时回退到最近连接的。 | [商店]；[官网] `release-notes/2.0.1.en.md:9`；[源码] `lib/browser/browser_bridge.dart` `_macHostFolders()`、`_linuxHostFolders()`、`BrowserConnection.displayName` |
| 本地文件（需用户授权） | 打开本地 HTML、给页面上传文件：需用户在 `chrome://extensions` 打开「允许访问文件网址」；未开时 agent 收到明确原因说明。 | [官网] `release-notes/1.9.1.en.md:8`；[源码] `background.js` `hello()` 里 `chrome.extension.isAllowedFileSchemeAccess()`；`lib/browser/browser_bridge.dart` `fileAccessHelp` |
| 持久化调试历史 | 从首次使用某共享标签页起持续记录页面访问、请求、控制台、弹窗、下载；重启后仍在（本地）；详细模式额外记录请求/响应体、用户点击与输入（不含密码）。不保存 Cookie/令牌。 | [官网] `release-notes/1.3.0.en.md:8`；[源码] `lib/browser/browser_records.dart`、`browser_history.dart` |

### 2.2 agent 可用的 28 个 `mcp__baocode__browser_*` 工具

以下清单来自 [源码] `grep -rh "name: 'browser_" lib/browser/*.dart`（28 个声明）。扩展的 `background.js` 里**没有这些工具名**——它们全在桌面 app 侧，通过通用 `cdp` 通道下发 CDP 命令实现。

| 分类 | 工具 | 能做什么 | 主要实现机制 |
| --- | --- | --- | --- |
| 页签生命周期（5） | `browser_tabs` | 列出共享标签页（id/标题/URL/激活/加载中） | `tabs.list` → `chrome.tabs.query({groupId})` |
| | `browser_open` | 在 BaoCode 分组新开标签页、等待加载、返回页面概览 | `tabs.create`（先 about:blank）+ `Page.navigate` |
| | `browser_navigate` | 导航/后退/前进/刷新 | `Page.navigate` / `Page.getNavigationHistory` 等 |
| | `browser_close` | 关闭共享标签页 | `tabs.close` → `chrome.tabs.remove` |
| | `browser_history` | 按时间/类型/URL 查历史记录，可导出请求为 HAR | 本地记录（非扩展） |
| 读页面与视觉（4） | `browser_snapshot` | 读标题、URL、可操作元素（带 `[12]` 编号 ref）、页面文字（屏幕/整页） | 注入 `window.__bao` 页面助手 + `Runtime.evaluate` |
| | `browser_screenshot` | 截图（可选把元素编号画框） | `Page.captureScreenshot`（JPEG q75）+ 本地降采样 |
| | `browser_inspect` | 元素的 HTML、CSS 规则、盒模型、计算样式、监听器、a11y、React/Vue 组件 props/state | `DOM.*` + `CSS.*` + `Runtime.evaluate` |
| | `browser_evaluate` | 在页面执行任意 JS（含 Promise），返回 JSON | `Runtime.evaluate`（`returnByValue/awaitPromise/userGesture=true`） |
| 输入操作（6） | `browser_click` | 按 ref/文字/角色/CSS 选择器/坐标点击；左右中键、双击、修饰键 | `Input.dispatchMouseEvent` |
| | `browser_type` | 向元素/焦点输入文字；颜色/日期/滑块可直接设值；可回车提交 | `Input.insertText` / `Input.dispatchKeyEvent` / `Runtime.evaluate` |
| | `browser_press` | 按键（Enter、Tab、组合键等） | `Input.dispatchKeyEvent` |
| | `browser_scroll` | 滚动页面或元素 | `Runtime.evaluate` / `Input.*` |
| | `browser_act` | 一次执行多步：click/type/press/scroll/wait/navigate/upload/drag/hover；支持修饰键、压感、从 JSON 文件重放 | 上述 CDP 命令组合；`DOM.setFileInputFiles` 上传；`Input.setInterceptDrags` + `dispatchDragEvent` 拖拽 |
| | `browser_watch` | 录制用户操作、等待“完成”，生成可回放步骤 | `Runtime.addBinding` + `Page.addScriptToEvaluateOnNewDocument` 注入捕获脚本 |
| 调试（11） | `browser_console` | 控制台日志、异常、浏览器消息；源码映射 | `Runtime.enable`/`Log.enable` 事件流 |
| | `browser_network` | 请求列表（方法/状态/类型/大小/时间/URL），导出 HAR | `Network.enable` 事件流 |
| | `browser_request` | 单条请求详情：请求头（含 cookies）、响应体、WebSocket/EventSource 消息；可改参数重放、导出 curl/fetch | 本地记录 + `Fetch`/`Runtime` 重放 |
| | `browser_performance` | Web Vitals（LCP/CLS/INP/FCP/TTFB）、长动画帧、主线程忙碌、长任务、CPU profile、trace 文件 | `Tracing.start/end` + `Performance.enable` |
| | `browser_emulate` | CPU 降速、网络节流、设备/视口、深色模式、 reduced motion、打印媒体、语言/时区/地理、UA、禁用缓存/脚本、视觉缺陷模拟 | `Emulation.setCPUThrottlingRate`、`Network.emulateNetworkConditions`、`Emulation.setDeviceMetricsOverride` 等 |
| | `browser_coverage` | CSS/JS 未使用比例 | `CSS.startRuleUsageTracking`、`DOM.enable` 等 |
| | `browser_memory` | JS 堆、DOM 节点、监听器、对象计数、GC、快照差异（泄漏检查） | `HeapProfiler.*` / `Runtime.*` |
| | `browser_debugger` | 断点暂停状态、调用栈、源码、作用域变量、单步/继续 | `Debugger.*` |
| | `browser_breakpoints` | 按脚本 URL/源码行设断点、条件断点、日志点 | `Debugger.setBreakpointByUrl` 等 |
| | `browser_sources` | 列出脚本和 source map 映射的源码，按行读取 | `Debugger.enable` + 本地 source map 解析 |
| | `browser_intercept` | 请求拦截：block/mock/改请求头/改响应体/延迟；按 URL 匹配，跨刷新保持 | `Fetch.enable` / `Network.setRequestInterception` 类命令 |
| | `browser_dialog` | 应答 alert/confirm/prompt/离开页面确认 | `Page.javascriptDialogOpening` + `Page.handleJavaScriptDialog` |
| | `browser_storage` | cookies（含 HttpOnly）、local/sessionStorage、IndexedDB、Cache Storage、Service Workers 的列举/读写/清空 | `Storage.*` / `DOMStorage.*` / `IndexedDB.*` |
| 辅助（2） | `browser_coverage` 已列；`browser_screenshot` 已列；`browser_request` 已列；合计去重后 28 个工具声明 | — | — |

说明：工具总数按源码 `name:` 声明计数为 28；上表按功能归类，部分工具跨类，故分类计数相加不等于 28。桌面 app 会按浏览器 capability 协商决定注册哪些工具（`BRIDGE` 协议版本 + `CAPABILITIES = ['cdp.session','call','subscribe','configure']`，见 `background.js` 头部）。

### 2.3 与本次调研会话的一手对照

本次调研使用的就是 BaoCode 编辑器，其 MCP 工具清单可在会话中直接观察，与源码一致：`browser_open`、`browser_tabs`、`browser_snapshot`、`browser_evaluate`、`browser_click`、`browser_type`、`browser_press`、`browser_scroll`、`browser_act`、`browser_screenshot`、`browser_inspect`、`browser_network`、`browser_request`、`browser_history`、`browser_console`、`browser_dialog`、`browser_breakpoints`、`browser_debugger`、`browser_sources`、`browser_files`(本地文件) 等。`browser_act` 的 `steps` 结构与源码描述一致（"For many strokes, write the steps to a file"），`browser_snapshot` 返回 `[ref] kind "name"` 格式的元素行，均印证源码。

### 2.4 扩展自身实际暴露的“方法”（细粒度 API）

[源码] `/tmp/baocode-ext/background.js` 的 `handle(method, params)` switch 只有 9 个方法（这是扩展侧的全部能力面）：

| method | 作用 | 关键守卫 |
| --- | --- | --- |
| `tabs.list` | 返回共享标签页描述数组 | 只查 BaoCode 分组 |
| `tabs.create` | 建标签页并自动共享 | 建后加入黄色分组 |
| `tabs.close` | 关闭标签页 | 必须先通过 `sharedTab()` 校验 |
| `tabs.activate` | 激活标签页并聚焦窗口 | 同上 |
| `cdp` | **透传任意 CDP 命令**，可带 `sessionId` | 必须先通过 `sharedTab()`；`chrome.debugger.sendCommand()` |
| `call` | 透传 `chrome.tabs/windows/tabGroups` 的 API 调用 | `guard()` 校验所有参数涉及的 tab/window/group 必须是共享的；`within()` 过滤返回值 |
| `subscribe` | 订阅 14 类浏览器事件 | 只转发与共享标签页相关的事件 |
| `configure` | 配置 `followOpeners`（共享页打开的新标签页自动共享） | 连接断开时恢复默认 |
| `detach` / `watch` | 断开调试 / 开启录制徽章（REC） | `watch` 由工具栏按钮结束 |

可订阅事件白名单（[源码] `background.js` `EVENTS`）：`tabs.onCreated/onUpdated/onActivated/onMoved/onRemoved/onReplaced/onAttached/onDetached/onZoomChange`、`windows.onCreated/onRemoved/onFocusChanged/onBoundsChanged`、`tabGroups.onUpdated`。

**关键设计结论**：真正的浏览器控制力来自 `cdp` 方法——它几乎不限制具体 CDP 命令，由桌面 app 侧决定怎么用；扩展只守“目标标签页必须共享”这一道门。[源码]

## 3. 架构推断（含已证实的链路）

### 3.1 总体链路

```
┌─────────────────────────────────────────────────────────────────────┐
│ BaoCode 桌面 app（Flutter）                                          │
│  ├─ agent（Claude Code 或其他模型）调用 mcp__baocode__browser_* 工具   │
│  ├─ BrowserTools：工具注册、决策、截图/输入/调试语义                   │
│  ├─ BrowserRecords / BrowserHistory：CDP 事件落地为可查询记录          │
│  └─ BrowserBridge：Unix socket 服务（或 Windows 回环 TCP）             │
│         ↑ 4 字节小端长度 + JSON 消息（双向）                          │
└─────────┼───────────────────────────────────────────────────────────┘
          │ /tmp/baocode-browser.sock（macOS/Linux，$XDG_RUNTIME_DIR 优先）
          │ 或 127.0.0.1:<port> + 32 字节令牌（Windows）
┌─────────┼───────────────────────────────────────────────────────────┐
│ Native Messaging host（baocode-browser-host，C/C++）                  │
│  ├─ 浏览器启动的 stdio 进程；与浏览器之间同样是 4 字节长度 + JSON       │
│  ├─ 校验扩展 origin = chrome-extension://jfjagoc.../                  │
│  ├─ Linux 用 SO_PEERCRED 校验对端 UID                                 │
│  └─ 未连接 app 时等待并每 1 秒重连；用 {"type":"bridge",...} 告知扩展   │
└─────────┼───────────────────────────────────────────────────────────┘
          │ Chrome Native Messaging（stdin/stdout）
┌─────────┼───────────────────────────────────────────────────────────┐
│ 浏览器扩展 background service worker（MV3，background.js 18.8 KB）     │
│  ├─ chrome.runtime.connectNative('dev.baocode.browser')               │
│  ├─ handle() 9 方法：tabs.* / cdp / call / subscribe / configure / ...│
│  ├─ chrome.debugger.attach → sendCommand（CDP 透传）                   │
│  ├─ 分组守卫：tabGroups.query({title:'BaoCode'}) → 仅共享页            │
│  ├─ 工具栏按钮：共享/取消、REC 完成                                    │
│  └─ chrome.alarms 每 1 分钟重连                                       │
└─────────┼───────────────────────────────────────────────────────────┘
          │ chrome.debugger（CDP）→ 目标标签页渲染进程
┌─────────┴───────────────────────────────────────────────────────────┐
│ 用户浏览器里黄色「BaoCode」分组的标签页（已登录、带用户扩展与设置）       │
└─────────────────────────────────────────────────────────────────────┘
```

### 3.2 Manifest V3 及权限（已证实）

[源码] `/tmp/baocode-ext/manifest.json`（与商店内嵌 manifest 一致，仅多一个 `key` 字段用于固定扩展 ID）：

```json
{
  "manifest_version": 3,
  "version": "0.2.1",
  "minimum_chrome_version": "125",
  "background": { "service_worker": "background.js" },
  "permissions": ["nativeMessaging", "debugger", "activeTab", "tabs", "tabGroups", "alarms"],
  "action": { "default_title": "BaoCode", "default_icon": {...} },
  "icons": {...},
  "key": "MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8A..."  // 仅 GitHub 版有，用于固定 ID
}
```

- **无 content script**（manifest 没有 `content_scripts` 字段）：所有页面内脚本均由桌面 app 通过 CDP 的 `Page.addScriptToEvaluateOnNewDocument` / `Runtime.evaluate` 按需注入，不在扩展包内静态声明。[源码] manifest；[源码] `lib/browser/browser_watch.dart` 与 `browser_page.dart`。
- **无 `host_permissions`**、**无 `sidePanel` 权限**：不是靠网页注入或任意站点网络抓取工作，而是靠 debugger 附着共享标签页。[源码] manifest。
- 六项权限逐一说明（[源码] `docs/browser-extension-store/README.md` 的“权限理由”表即为官方提交给商店的理由）：

| 权限 | 官方理由（提交给 Chrome Web Store 的原文要点） | 实际代码用途 |
| --- | --- | --- |
| `debugger` | agent 通过 CDP 在共享标签页读页面/元素、以真实输入事件点击输入、截图、读 console/网络/性能；只附着 BaoCode 分组的标签页 | `chrome.debugger.attach({tabId}, '1.3')`、`sendCommand`、监听 `onEvent/onDetach` |
| `nativeMessaging` | 扩展唯一连接：通过本机 native messaging host 与 BaoCode 通信，不走网络 | `chrome.runtime.connectNative('dev.baocode.browser')` |
| `tabs` | 列出分组标签页、为 agent 开新页、按要求关闭或前置 | `tabs.query/get/create/remove/update/move` 等 |
| `tabGroups` | 共享标签页即 BaoCode 分组；创建分组并放入用户共享的页 | `tabGroups.query/get/update`、`tabs.group/ungroup` |
| `alarms` | app 未运行时每分钟重连一次，便于 app 一启动即可用 | `chrome.alarms.create('connect',{periodInMinutes:1})` |
| `activeTab` | manifest 注释解释：让浏览器允许扩展申请「允许访问文件网址」开关（本地 HTML/上传文件） | `chrome.extension.isAllowedFileSchemeAccess()`；按钮点击时读取当前标签页 |

注意 [源码] `background.js` 注释明确：`activeTab` 在 manifest 中“for that alone”，即主要是为了获得文件 URL 访问开关的资格，不是用来任意抓取当前页内容。

### 3.3 通信协议（已证实）

1. **扩展 ↔ host**：Chrome Native Messaging 标准帧格式——4 字节长度（本机字节序）+ JSON；host 的 stdout 向扩展送消息，stdin 接收扩展消息（[源码] `macos/BrowserBridge/host.c`）。
2. **host ↔ 桌面 app**：
   - macOS/Linux：Unix domain socket `<临时目录>/baocode-browser.sock`（Linux 优先 `$XDG_RUNTIME_DIR`，避免跨用户共享；macOS 用 `confstr(_CS_DARWIN_USER_TEMP_DIR)`）；
   - Windows：因为 Dart 无 Unix socket，绑定 `127.0.0.1:<随机端口>`，把 `<port> <token>` 写入 `baocode-browser.port` 文件，host 先报令牌才被接受；文件锁保证同一时刻只有一个 BaoCode 占用；Linux 还用 `SO_PEERCRED` 校验对端 UID（同用户）。
   - [源码] `lib/browser/browser_bridge.dart` `socketPath/portPath/_bindLoopback()`、`macos/BrowserBridge/host.c` `socket_path()/connect_bao()`。
   - [商店] 详细描述：“Everything stays on your computer: the extension talks only to BaoCode, through native messaging, never over the network.” 与源码一致（Windows 的 loopback TCP 仍属本机，不出网）。
3. **消息格式**：
   - app → 扩展：`{id, method, params}`；扩展 → app：`{id, result}` 或 `{id, error}`；
   - 事件：`{type:"event", event, ...}`（事件名 `cdp`、`chrome`、`tab`、`tab`、`unshared`、`closed`、`detached`、`watchDone`）；
   - 连接状态：`{type:"bridge", connected: bool}`；
   - 握手：扩展连上后发 `hello`（`protocol: BRIDGE=1`、`capabilities`、`browser`、`engine`、`version`、`fileAccess`）；host 也发自己的 `hello`（`origin`、`path` 可执行文件）。[源码] `background.js`、`browser_bridge.dart`、`host.c`
4. **CDP 版本**：`chrome.debugger.attach({tabId}, '1.3')` 使用协议字符串 `"1.3"`（表示兼容版本，非真实 CDP 版本号）；通过 `Target.setAutoAttach(autoAttach:true, flatten:true)`  attaches iframe 与 worker 的独立 session，事件带 `sessionId` 一并回传。[源码] `background.js` `PROTOCOL='1.3'`、`lib/browser/browser_records.dart` `_autoAttach`。

### 3.4 native host 的注册与生命周期（已证实）

- 名称：`dev.baocode.browser`，`type: stdio`，`allowed_origins: ["chrome-extension://jfjagocghaaheooicmdnhcholmgdkngk/"]`（[源码] `windows/BrowserBridge/dev.baocode.browser.json`；macOS/Linux 由 app 启动时动态写入各浏览器配置目录的 `NativeMessagingHosts/dev.baocode.browser.json`）。
- macOS 覆盖 Chrome/Edge/Brave/Vivaldi/Arc 及 Beta/Dev/Canary 变体；Linux 覆盖 google-chrome/chromium/microsoft-edge/Brave/Vivaldi 及变体（[源码] `browser_bridge.dart` `_macHostFolders/_linuxHostFolders`）。
- 关闭浏览器功能时 app 删除 host manifest，扩展“找不到 host”，从而断开（[源码] `BrowserBridge.enabled` setter + `removeHost()`）。
- app 未运行时 host 仍循环等待重连；扩展侧还有 `chrome.alarms` 每分钟 `connect()`，service worker 被唤醒即重连。[源码] 两处

### 3.5 “用户当前打开的网页”如何提供给 agent（已证实机制）

这是用户最关心的点，答案分三层：

1. **共享边界不是“当前标签页”，而是分组**：扩展不读取浏览器「当前标签页」内容给 agent；它维护一个 `Set` 与黄色分组 `BaoCode` 作为白名单。`sharedTabs()` = `chrome.tabGroups.query({title:'BaoCode'})` 再查这些组里的标签页；任何 `cdp`/`tabs.close`/`call` 请求都先经 `sharedTab(tabId)` 校验“属于该组”，否则抛 `Tab X is not shared with BaoCode.`。[源码] `background.js` 424–463 行。
2. **用户主动共享方式**：点工具栏按钮 → `share(tab)` 把当前标签页加入黄色分组（或移出）；也可把标签页手动拖进分组。agent 自己通过 `tabs.create` 开的标签页自动入组。还有 `followOpeners: true` 默认配置：共享页里点击打开的新标签页（含弹窗）自动继承共享状态。[源码] `background.js` `share()`、`chrome.tabs.onCreated` 监听、`DEFAULTS`。
3. **内容获取是“按需、现取”**：agent 调用工具时才 attach debugger 并通过 CDP 取——`Runtime.evaluate`（`window.__bao` 助手返回的 DOM 概览/元素/文字）、`Page.captureScreenshot`（截图）、`DOM/CSS`（样式与组件）、`Network/Runtime/Log`（事件流从首次使用时开始记录）。隐私页明确：“被要求时读取什么……网页地址、标题和文字，可以点击或输入的元素，截图，网页在控制台输出的信息，它发出的网络请求，以及性能数据。”[官网] `browser-privacy.html`；[源码] `browser_page.dart`、`browser_records.dart`。

补充：隐私页说明扩展“查看标签页列表只是为了判断哪些在分组里”，不读历史、书签、密码、Cookie（[官网]）；但 `browser_storage` 工具可以在 agent 明确调用时读共享页的 cookies（含 HttpOnly）——这不是矛盾：前者指无请求不读，后者是用户共享标签页后 agent 按需读取。[源码] `browser_inspect.dart`；[推断] 两者边界的解释。

### 3.6 agent 如何反过来操控页面（已证实机制）

1. 所有输入都走 `chrome.debugger.sendCommand` 的 CDP `Input.*` 域：`Input.dispatchMouseEvent`（含 `buttons/clickCount/modifiers`）、`Input.dispatchKeyEvent`、`Input.insertText`、`Input.setInterceptDrags`/`dispatchDragEvent`（拖拽/画笔压感）、`DOM.setFileInputFiles`（文件上传）。这些是**浏览器级可信输入事件**，与真人点击等效，能穿过普通 DOM 事件模拟无法绕过的前端校验。[源码] `lib/browser/browser_actions.dart` 523–822 行；[官网] README “stylus-grade input”。
2. 元素定位靠注入的 `window.__bao` 助手（v3）：给可操作元素分配稳定 ref 编号，支持 `find({text, role, near, nth, selector})`、`state()`、`settling()`、`overview(scope)`；每个动作前后比较状态，告诉 agent “出现了什么、焦点在哪、跳到新页”。[源码] `browser_page.dart` 366–515 行。
3. 特殊交互：弹窗用 `Page.handleJavaScriptDialog`；导航用 `Page.navigate`；模拟环境用 `Emulation.*`；请求改写用 `Fetch.*`。[源码] `browser_inspect.dart`、`browser_debug_tools.dart`、`browser_intercept.dart`。
4. 操作被桌面 app 包装成“步骤摘要”，实时显示在会话/侧边栏/手机端（[官网] `release-notes/1.7.2.en.md:14`：手机显示浏览器每一步）。[推断] 具体渲染为 app 内部 UI，扩展不参与。

### 3.7 演示录制（browser_watch）的实现要点（已证实）

- 桌面 app 用 CDP `Runtime.addBinding('__baoWatchStep')` + `Page.addScriptToEvaluateOnNewDocument`（并立即 `Runtime.evaluate` 一次）注入捕获脚本；脚本监听 capture 阶段的 `input/click/change/scroll/drop/pagehide/keydown/submit` 事件，只认 `ev.isTrusted === true`（真人操作），过滤密码字段（值记为 `(hidden)`），输入做 800 ms 防抖，滚动 600 ms 防抖；通过 binding 把 JSON 步送回 app。[源码] `lib/browser/browser_watch.dart` `_watchScript`。
- 扩展侧 `watch` 方法只负责把工具栏按钮徽章设为 `REC`，用户点按钮后发 `watchDone` 事件结束录制。[源码] `background.js` `showState()`、`watch`。
- 录制最长 30 分钟；工具单次等待 10 分钟后返回“仍在进行”，agent 可再次调用继续等。[源码] `browser_watch.dart` `_watchWait/_watchLimit`。

## 4. 合规与隐私边界

### 4.1 授权模型：哪些是用户主动授权，哪些靠权限声明

| 能力 | 授权方式 | 说明 |
| --- | --- | --- |
| 安装扩展 | 用户从商店安装或开发者模式加载 zip | 浏览器弹出权限安装确认 |
| 附着调试某标签页 | 用户把标签页加入黄色 BaoCode 分组（点工具栏按钮或拖入） | 这就是“主动授权”动作；Chrome 顶部显示“正在调试此标签页”提示条（[官网] 隐私页）；移出分组即撤销。技术上是 `debugger` 权限 + `sharedTab()` 白名单双重约束。[源码] |
| 读页面文字/元素/截图/console/网络/性能 | 共享后 agent 调用工具即时读取；权限面由 `debugger` 声明 | 隐私页明确“被要求时读取”。[官网] |
| 点击/输入/上传/拖拽 | 共享后 agent 调用工具；CDP 可信输入 | 用户可在侧边栏实时观察并随时接管。[商店] |
| “看你操作”录制 | agent 请求 + 用户同意开始、用户点「完成」结束；密码字段永不在记录中 | [商店]；[官网] 隐私页；[源码] `_watchScript` |
| 本地文件访问 | 用户需在 `chrome://extensions` 手动开「允许访问文件网址」；`activeTab` 只让扩展有资格看到这个开关 | [源码] `background.js` 注释、`browser_bridge.dart` `fileAccessHelp`；[官网] `release-notes/1.9.1.en.md` |
| 历史记录 | 共享标签页的记录自动开始，无额外录制动作；详细模式（含用户操作、请求/响应体）用户在设置里开启；记录只在本机，不存 Cookie/令牌，超过 1 GB 提醒清理 | [官网] `release-notes/1.3.0.en.md:8`；[源码] 设置文案 |
| 浏览器 ↔ app 通信 | Native Messaging host 的 manifest 限定 `allowed_origins` 只有该扩展 ID；Linux 校验 UID、Windows 用随机令牌 | [源码] `host.c`、`dev.baocode.browser.json`、`browser_bridge.dart` |
| app 关闭 | 设置 → 浏览器可关闭 agent 使用浏览器：app 删除 host manifest、扩展失去连接 | [官网] 隐私页；[源码] |

### 4.2 隐私承诺（官方原文要点，[官网] <https://baocode.dev/browser-privacy>）

- 只读共享标签页；不读其他标签页、历史、书签、密码、Cookie（无请求时）。
- 数据只发到同一台电脑上的 BaoCode，扩展“never over the network”；BaoCode 和扩展都不发送给开发者，“we have no server it could go to”。
- agent 会把对话（含页面内容）发给用户配置的 AI 模型服务商（Claude Code 默认 Anthropic），适用服务商条款——**真正的外部数据流出点是模型 API，而不是插件本身**。[官网] 隐私页“Where it goes”
- 无统计/追踪/广告；无远程代码（“everything it runs is in the extension”）；不出售数据；遵守 Chrome Web Store 用户数据政策与“有限使用”要求。[官网]；[源码] 商店提交资料
- 注意措辞细节：Chrome Web Store 的 Data usage 勾选了 Website content 与 User activity，这是商店合规声明；隐私页的“不读 Cookie”与 `browser_storage` 可按需读 Cookie 并不冲突（见 3.5 末尾）。[推断]

### 4.3 对自研插件的合规启示

1. **最小权限面可复制**：BaoCode 只用 6 个权限、无 host_permissions、无 content script，靠 debugger + 白名单分组实现“按需、可见、可撤销”。自研时把“共享/取消共享”做成显式的用户动作和可视化边界（黄色分组、REC 徽章），比隐式的“agent 可操作任意页面”更容易过商店审核、也更可控。[推断，基于 [源码] 商店提交资料]
2. **Native Messaging host 必须校验来源**：`allowed_origins` 固定扩展 ID、本机 socket 文件权限/`SO_PEERCRED`/令牌，缺一不可。[源码]
3. **本地文件是单独授权**：默认关闭，用户显式开启后才能读 `file://` 与给页面上传本地文件。[源码]
4. **录制要显式同意 + 密码脱敏**：`isTrusted` 过滤、password 字段值写 `(hidden)`、可随时点“完成”结束。[源码]
5. **隐私政策与商店声明需一致**：官方把“只读共享标签页”“不经过网络”“无远程代码”写进隐私页，并在商店提交资料里逐权限给出理由。[源码] `docs/browser-extension-store/README.md`

## 5. BaoCode 插件 vs go_seo 需求：对照表

### 5.1 go_seo 需求基线（来自项目文档，[源码=项目内文档]）

- 项目路线明确：“MyGo WebView 是桌面 UI，不等于抓取浏览器、Playwright、Chromium、Lighthouse 或云 Browser Run”；“浏览器仅可作为 Page Indexing/Crawl stats 的只读 DOM/结构化采集适配，避免截图/OCR 取数”（[项目文档] `/home/sky/project/go/go_seo/docs/01-product-spec.md` 第 54、156 行）。
- 能力矩阵把“JS 渲染”登记为 `Chromium/受控 CDP`，要求 robots、并发、取消、动态内容、版本诊断（[项目文档] `docs/02-capability-matrix.md` 第 209 行）；Lighthouse/CrUX 走 Node/browser/API，且注明 playwright 版本失配需核对。
- 调研素材里已实际使用 BaoCode 的 `browser_open` + `browser_evaluate` 读取 Google 官方与 Screaming Frog 正文、`curl` 读 Ahrefs/Semrush/Moz 正文（[项目文档] `docs/research/user-needs-web.md` 第 40 行）。
- 范围排除：“暂不做 Android/iOS、浏览器扩展复制、公开 SaaS 商业运营或自动更改现有 SEO 站点”（`01-product-spec.md` 第 56 行）——注意“浏览器扩展复制”指不做逐字复制，但“让内置 agent 操作浏览器”是本次新需求，需另行界定。

### 5.2 能力对照

| 维度 | BaoCode 插件现状 | go_seo agent 需要什么 | 差距/取舍建议 |
| --- | --- | --- | --- |
| 运行形态 | MV3 service worker + Native Messaging host + 桌面 Flutter app；无 content script | Go 桌面基座 MyGo + 内置 Go agent；agent 工具走 Go 侧 MCP/工具注册（`internal/agent`、`internal/mcp` 已存在） | 思路可照搬：扩展只做薄桥，智能与工具语义放 Go 侧；host 用 Go 重写 Unix socket/Windows loopback 服务 [推断] |
| 连接通道 | 扩展 ↔ host：Native Messaging；host ↔ app：Unix socket / 127.0.0.1+token | 需要一个本机 host（Go）与 MyGo 主进程通信；可复用现有本地 RPC/MCP stdio 体系 | 用 Go 实现 host 与桥接服务；Windows 注意令牌校验 [推断] |
| 页面来源 | 用户共享的标签页（黄色分组），带用户真实登录态与扩展 | 竞品/官方帮助/SERP/GSC/GA4 等已登录页面；当前调研流程就是“用用户浏览器读原文” | 直接复用“分组白名单 + 用户共享”模型最省事；若只需只读采集，可缩小到“仅共享页只读工具” [推断] |
| 只读采集 | `browser_snapshot` 文本、`browser_evaluate` DOM、`browser_inspect` CSS/组件 | 正文/结构化数据（DOM/结构化采集为主），明确“避免截图/OCR 取数” | BaoCode 能力过剩；go_seo 可只启用 snapshot/evaluate/network/console，禁用截图相关工具以省成本 [推断] |
| JS 渲染 / CDP | 完整 `cdp` 透传、自动 attach iframe/worker、事件订阅 |  capability matrix 的 “Chromium/受控 CDP” JS 渲染；动态内容抓取 | 这是最值得复用的部分：`Runtime.evaluate` + `Network.enable` + `Page.navigate` 三件套即可覆盖 [推断] |
| 交互操作 | 点击/输入/滚动/按键/上传/拖拽/弹窗/录制回放全套 | agent 需要登录后的页面导航、点选报表、导出 CSV；是否需要“操作”而不只是“读”，需求书尚未细化 | 最小可用集：navigate、click、type、snapshot、evaluate、dialog、download 监听；watch/drag/压感/模拟可后置 [推断] |
| 调试能力 | 断点、单步、作用域、source map、性能、内存、请求拦截、模拟 | SEO 场景基本不需要“断点调试自己的前端”；但需要网络请求/响应诊断（API 返回、失败原因） | 只需 console/network/request/history 的只读子集；断点/拦截/性能剖析暂不做 [推断] |
| 历史与证据 | 持续记录页面/请求/console，重启后仍在；可导出 HAR；详细模式记用户输入 | “验证状态/证据”是项目强约束（live-evidence.json、契约清单）；浏览器抓取过程需要可审计证据 | 可借鉴“自动历史 + HAR 导出”，但须考虑 PostgreSQL 唯一主库与数据留存策略 [推断] |
| 多浏览器 | Chrome/Edge/Brave/Arc/Vivaldi/Chromium，app 可指定使用哪个 | 用户机器通常只装一两个 Chromium 浏览器；MyGo 桌面基座本身带 WebView（不等于抓取浏览器） | 先支持一个默认浏览器即可；host manifest 覆盖主流 Chromium 变体 [推断] |
| 本地文件 | 默认关；用户开「允许访问文件网址」后可读 file://、上传文件 | 采集本地 HTML 样本/上传文件到站点后台时有价值，非核心 | 后置；保持默认关闭 [推断] |
| 合规边界 | 隐私页/商店资料齐全；禁止抓取政府/医疗/教育站点（agent 系统提示词硬规则） | Go agent 也要遵守 robots、限速、授权边界；项目已明确“浏览器仅只读采集”，且范围排除“自动更改现有站点” | 在 agent 提示词与工具白名单里双重落实：只读优先、写操作（POST/点击提交）需用户确认 [推断] |
| 数据流向 | 扩展 → 本机 app → 用户配置的模型 API | Go agent → 本机服务 → 用户配置的模型 API（项目已有 `internal/ai`、`internal/aicfg`） | 可沿用“本机桥 + 模型服务商是唯一出口”的叙事 [推断] |

### 5.3 建议的 MVP 裁剪（结论性建议，均标注 [推断]）

1. **扩展侧只做三件事**：Native Messaging 连接、CDP 透传、共享标签页白名单（分组或等价机制）。不要一上来复制 28 个工具。
2. **Go 侧先注册 6 类工具**：`tabs`（列/开/关）、`snapshot`（文本+元素）、`evaluate`（受控 JS）、`navigate`、`click/type`（仅用户共享页）、`network/console`（只读）。这与 go_seo “只读 DOM/结构化采集”的定位最匹配。
3. **证据链优先**：每次采集把 URL、时间、request id、响应摘要写入本地证据（对接现有 `docs/reference/verification.json` 思路），比“截图 OCR”更契合项目宪法。
4. **明确不做**：截图/OCR 取数、浏览器扩展的逐字复制、政府/医疗/教育站点批量采集、绕过登录/验证码/限速、自动更改站点内容（与项目范围一致）。
5. **时机**：这份调研是第一步；下一步应由架构任务把“Go host + 扩展 + 工具白名单”细化成实现计划，并补权限与隐私说明。

## 6. 关键发现速览（供汇报）

1. 扩展本体极小且几乎无业务逻辑：一个 MV3 service worker（18.8 KB）+ 6 个权限 + 无 content script；真正能力在桌面 app 的 28 个 `mcp__baocode__browser_*` 工具里，通过通用 CDP 透传实现。
2. 通信是“双层”的：浏览器 ↔ 扩展用 Native Messaging（stdio），扩展 ↔ 桌面 app 其实经 host 转发到本机 Unix socket（Windows 是 127.0.0.1 + 令牌）。**不走公网**，唯一外发出口是 agent 的模型 API。
3. “用户当前网页”不是隐式读取当前标签页，而是用户主动把标签页放进黄色「BaoCode」分组；所有 CDP/`tabs.*` 调用都先过白名单校验，移出分组即切断。
4. agent 反向操控靠 CDP `Input.*` 可信事件（不是 DOM 模拟），并注入 `window.__bao` 助手提供稳定元素 ref；还支持“演示一遍”录制（只认真人 `isTrusted` 事件、密码脱敏）。
5. 权威来源全部可离线复核：用户提供的 zip 与 GitHub 开源库 `browser_extension/background.js` 逐字节一致；商店页（经镜像）元数据与官方隐私页、商店提交资料相互印证。
6. 对 go_seo 的最大价值是架构范式（薄扩展 + 本机桥 + agent 侧工具 + 显式共享边界），而不是全套 28 工具；按项目“只读 DOM/结构化采集、避免截图 OCR”的定位，MVP 应裁剪到 6 类工具。

## 7. 参考链接

- 官方产品：<https://baocode.dev>、<https://baocode.dev/zh/download>、<https://github.com/baocode-dev/baocode>
- 隐私说明：<https://baocode.dev/browser-privacy>、<https://baocode.dev/zh/browser-privacy>
- 商店（官方域名，当前环境被拦）：<https://chromewebstore.google.com/detail/baocode/jfjagocghaaheooicmdnhcholmgdkngk>
- 商店元数据镜像：<https://www.crxsoso.com/webstore/detail/jfjagocghaaheooicmdnhcholmgdkngk>
- 扩展源码：<https://github.com/baocode-dev/baocode/tree/main/browser_extension>
- Native Messaging host：<https://github.com/baocode-dev/baocode/tree/main/macos/BrowserBridge>、<https://github.com/baocode-dev/baocode/tree/main/windows/BrowserBridge>
- 桌面侧工具实现：<https://github.com/baocode-dev/baocode/tree/main/lib/browser>
- 商店提交资料（权限理由/隐私实践）：<https://github.com/baocode-dev/baocode/blob/main/docs/browser-extension-store/README.md>
- 发布说明（功能沿革）：<https://github.com/baocode-dev/baocode/tree/main/release-notes>
