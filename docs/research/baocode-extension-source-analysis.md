# BaoCode Chrome 扩展 0.2.1 源码逐行技术分析

> 分析对象：`/home/sky/下载/BaoCode 0.2.1.zip`（18,644 字节）解压出的 Chrome MV3 扩展，解压目录 `/tmp/baocode-ext/`。
> 分析日期：2026-11-30。
> 分析性质：**纯只读研究**。未修改用户提供的 ZIP、未修改解压目录、未修改扩展安装、未提交 git。
> 行号基准：本文所有 `L###` 均指 `/tmp/baocode-ext/background.js` 的原始行号（共 557 行，18,842 字节）。

---

## 0. 取证范围、方法与可信度标注

### 0.1 实际拿到的文件清单

ZIP 内共 9 个文件，全部位于 `/tmp/baocode-ext/`：

| 文件 | 字节数 | 分析价值 |
|---|---:|---|
| `manifest.json` | 713 | MV3 权限声明、后台入口、版本、最低 Chrome 版本 |
| `background.js` | 18,842 | **全部逻辑**，本文逐行分析对象 |
| `_locales/en/messages.json` | 172 | 名称与商店描述 |
| `_locales/zh_CN/messages.json` | 190 | 中文描述：「让 BaoCode 的 agent 使用你共享给它的标签页：打开、阅读、点击和输入，全程在你眼前。」 |
| `icons/icon-16.png` | 651 | 无逻辑价值 |
| `icons/icon-32.png` | 1,220 | 无逻辑价值 |
| `icons/icon-48.png` | 1,774 | 无逻辑价值 |
| `icons/icon-128.png` | 3,238 | 无逻辑价值 |
| `_metadata/verified_contents.json` | 2,140 | Chrome Web Store 的 treehash 签名清单，**不是运行时代码** |

**关键事实：整个扩展只有 557 行 JavaScript，没有 content script、没有 popup 页面、没有 options 页面、没有依赖库、没有构建产物混淆。**

`_metadata/verified_contents.json` 的 `signed_content.payload` 解码后是一个 Web Store treehash 结构：`format: "treehash"`、`hash_block_size: 4096`、逐文件 `root_hash`，`item_id` 为 `jfjagocghahaooicmdnhchollmdkngak`，`item_version: 0.2.1`，`protocol_version: 1`，带 `publisher` 与 `webstore` 两个 RS256 签名。它只证明商店分发完整性，与运行时行为无关。注意它列出的文件哈希是商店打包时的快照；本文分析的是解压后的明文源码，二者在未篡改前提下等价。

### 0.2 源码明确提到的、但不在 ZIP 内的组件

`background.js` 开头注释（L1–L17）点名了两个外部组件：

- `macos/BrowserBridge/host.c`：原生消息宿主（native messaging host），负责把扩展的 port 消息转给 BaoCode；
- `lib/browser/browser_bridge.dart`：BaoCode 侧的 Dart 实现，负责协议对端。

这两个文件**不在扩展 ZIP 内**，因此本文对原生宿主的实现（进程模型、字节帧格式、重连策略、与 Dart 侧的 IPC 方式）只能从扩展侧调用方式做**有标注的推断**，不能当作已验证事实。

### 0.3 可信度标注约定

本文所有结论按以下三类标注：

- **[源码事实]**：可直接从 `background.js` / `manifest.json` 逐行读出；
- **[Chrome API 语义]**：由 Chrome 扩展平台对该 API 的既定行为推出，源码只提供调用点；
- **[推断]**：源码注释或参数形态暗示、但对端实现不可见，需以宿主/Dart 源码复核。

这一点对第 4 部分尤其重要：**扩展源码里没有任何硬编码的 CDP 命令名**（例如 `Runtime.evaluate`、`Page.captureScreenshot` 均未出现）。扩展是 CDP 的**透明转发代理**，具体发什么命令由 native 侧决定。任何声称「该扩展发送了 X 个具体 CDP 命令」的说法，若不标注推断属性，都是对源码的误读。

### 0.4 一句话定性

**[源码事实]** 这是一个「用户显式共享标签组 + Chrome DevTools Protocol 透明转发」的浏览器桥：**它自己不读 DOM、不截图、不执行 JS、不注入网页**；它只做三件事——维持到原生宿主的管道、守住「哪些标签页算用户的、哪些算 BaoCode 的」这条线、把 native 侧发来的任意 CDP 命令原样投递给 `chrome.debugger.sendCommand` 并把事件原样回传。

---

## 1. `manifest.json` 逐字段分析

```json
{
  "update_url": "https://clients2.google.com/service/update2/crx",
  "manifest_version": 3,
  "name": "__MSG_name__",
  "version": "0.2.1",
  "description": "__MSG_description__",
  "default_locale": "en",
  "minimum_chrome_version": "125",
  "background": { "service_worker": "background.js" },
  "permissions": ["nativeMessaging", "debugger", "activeTab", "tabs", "tabGroups", "alarms"],
  "action": { "default_title": "BaoCode", "default_icon": { "16": "...", "32": "..." } },
  "icons": { "16": "...", "32": "...", "48": "...", "128": "..." }
}
```

逐字段含义与代码中对应使用点：

| 行 | 字段 | 值与用途 | 代码对应 |
|---:|---|---|---|
| 2 | `update_url` | Chrome Web Store 自更新端点 | 运行时无代码引用 |
| 4 | `manifest_version` | `3`，MV3 | `service_worker`、`chrome.action`、`chrome.alarms` |
| 5–7 | `name` / `description` | 走 i18n 占位符 | `_locales/en` 与 `zh_CN` |
| 8 | `default_locale` | `en` | — |
| 9 | `minimum_chrome_version` | `125` | 与 `navigator.userAgentData.getHighEntropyValues(['fullVersionList'])`（L98）相关：UA-CH 在高版本中稳定可用；Chrome 125 也保证 `tabGroups` 等 API 行为 |
| 10–12 | `background.service_worker` | `background.js`，事件驱动、非持久 | L552–L556 的 `onStartup` / `onInstalled` / `alarms` / 立即 `connect()` 都是为了对抗 SW 被回收 |
| 13–20 | `permissions` | 六项权限，见下表 | — |
| 21–27 | `action` | 工具栏按钮，无 popup | `chrome.action.onClicked`（L469）、`setBadgeText`/`setTitle`（L109–L118） |
| 28–33 | `icons` | 四档图标 | — |

### 1.1 六项权限各自被用到的位置

| 权限 | 声明目的 | 源码使用点 | 是否必需 |
|---|---|---|---|
| `nativeMessaging` | `chrome.runtime.connectNative(HOST)` | L45 | 必需，整条链路的地基 |
| `debugger` | `chrome.debugger.attach/detach/sendCommand`、`onEvent`、`onDetach` | L493/L504/L190/L510/L521 | 必需，CDP 通道 |
| `activeTab` | **不是**用来拿当前标签页；唯一用途是让 `chrome.extension.isAllowedFileSchemeAccess()` 这一开关在 `chrome://extensions` 中对本扩展可见（源码注释 L73–L77 明说） | L78 | 仅为了 file:// 访问开关；这是很克制的设计 |
| `tabs` | `tabs.query/get/create/remove/update/group/ungroup/move` 以及大量 `tabs.on*` 事件 | 全文 | 必需 |
| `tabGroups` | `tabGroups.query/get/update` 与 `tabGroups.onUpdated` | L316/L392/L463/L336 | 必需，是「共享边界」的载体 |
| `alarms` | `chrome.alarms.create('connect', {periodInMinutes: 1})` | L554–L555 | 保活/重连，MV3 SW 必需 |

**没有声明的权限同样值得注意**：

- 没有 `host_permissions`：因此不能用 `fetch` 任意跨域读网页，也不靠 XHR 抓页面；
- 没有 `cookies`、`webRequest`、`storage`、`scripting`、`contentSettings`、`downloads`、`history`；
- 没有 `content_scripts` 字段：**没有网页注入**；
- 没有 `devtools_page`、`options_ui`。

这直接印证了任务前提：走的是「原生消息 + CDP」路线，不是网页注入路线。

---

## 2. 常量与全局状态（L19–L38）

### 2.1 四个常量

```js
const HOST = 'dev.baocode.browser';                       // L19
const GROUP = 'BaoCode';                                  // L20
const PROTOCOL = '1.3';                                   // L21
const BRIDGE = 1;                                         // L24
const CAPABILITIES = ['cdp.session', 'call', 'subscribe', 'configure']; // L27
const HELP = 'https://baocode.dev/download#browser';      // L29
```

| 常量 | 值 | 逐行解读 |
|---|---|---|
| `HOST` | `dev.baocode.browser` | `connectNative` 的宿主名。**注意这是反向域名风格的 ID**，对应 native messaging host manifest（通常装在 `~/Library/Application Support/Google/Chrome/NativeMessagingHosts/dev.baocode.browser.json` 一类位置，**该宿主 manifest 不在 ZIP 内**）。Chrome 会据此在注册表中查找宿主可执行文件。 |
| `GROUP` | `BaoCode` | 标签组标题。**整个安全模型的锚点**：一个标签只有被放进标题精确等于 `BaoCode` 的标签组，才算「共享给 BaoCode」。比较是严格字符串相等（L303、L317、L354、L413），大小写敏感、无 trim。 |
| `PROTOCOL` | `1.3` | `chrome.debugger.attach({tabId}, PROTOCOL)` 的第二个参数，即 Chrome DevTools Protocol 版本字符串。注意 `1.3` 是 CDP 版本号，与下面的 `BRIDGE`/`hello.protocol` 是**两套独立版本体系**，不要混淆。 |
| `BRIDGE` | `1` | 扩展 ↔ BaoCode 的**应用层**协议版本，通过 `hello.protocol` 告知对端（L85）。注释 L22–L23 说明：每次需要对方配合的变更都要 +1。 |
| `CAPABILITIES` | 四项 | `BRIDGE 1` 基线之外的新增能力，在 hello 中上报（L86）：`cdp.session`（支持 frame/worker 的 sessionId）、`call`（透传 `chrome.tabs/windows/tabGroups` 方法）、`subscribe`（订阅浏览器事件）、`configure`（改运行配置）。**注意 `watch`、`detach` 等基础方法不在 CAPABILITIES 里，属于 BRIDGE 1 原生集合。** |
| `HELP` | `https://baocode.dev/download#browser` | 工具栏按钮在「BaoCode 未运行」时打开的帮助页（L472）。 |

头部注释 L10–L17 的设计意图值得逐句拆开：

- L10–L12「保持薄，让 BaoCode 能自行成长」——扩展不定义页面操作语义，CDP 原样透传；
- L12–L14「cdp，带页面的 frame 与 worker 的 session 及其事件」——解释了为什么需要 `CAPABILITIES` 里的 `cdp.session`；
- L13–L14「浏览器的标签与窗口 API 也原样透传（call、subscribe）」——扩展不封装高级操作；
- L14–L16「它独自保留的是共享标签的界线和工具栏按钮」——**这句话是理解全部代码的总纲**；
- L16–L17「新方法写进 CAPABILITIES；BRIDGE 只在旧版 BaoCode 会理解错时才 +1」——向后兼容策略：新增方法不需要 bump 版本，只有语义变更才 bump。

### 2.2 五个可变状态

```js
let port = null;                              // L31  原生消息端口
let connected = false;                        // L32  注意注释：连的是 BaoCode，不只是宿主
const attached = new Set();                   // L33  已 attach debugger 的 tabId
let watching = null;                          // L34  正在录制用户操作的 tabId
const DEFAULTS = { followOpeners: true };     // L36
let config = { ...DEFAULTS };                 // L37
const subscribed = new Set();                 // L38  已订阅的浏览器事件名
```

逐条分析：

1. **`port` / `connected` 分离（L31–L32）**：这是全文件最容易误读的地方。`port` 非空只表示「宿主进程的连接对象存在」；`connected === true` 表示「宿主那头的 BaoCode 真的在运行并确认了」。`connected` 只能由 native 侧发来的 `{type:'bridge', connected:true}` 消息置位（L150–L152）。这意味着：宿主可能已连上但 BaoCode 没启动，此时 UI 显示 `!`，所有事件都不发，但请求仍会被处理（见下文 2.3）。

2. **`attached` 集合（L33）**：记录「本扩展认为已 attach 的 tabId」。它是**进程内**状态，MV3 SW 重启后清空，而 Chrome 侧 debugger attach 状态可能仍在——这就是 L494–L497 要吞掉 `already attached` 错误的原因。注意它按 `tabId` 去重，**不按 sessionId**，但 CDP 子会话由 `chrome.debugger` 内部管理。

3. **`watching`（L34）**：录制的 tabId。注意它**没有任何对应的 CDP 录制实现**在扩展里：`watch` 只是设置变量 + 改 badge/title（L207–L211）。真正的录制逻辑在 BaoCode 侧（通过 `subscribe` 订阅事件 + `cdp` 收 CDP 事件自行实现）。扩展只在工具栏按钮被点击时发一个 `watchDone` 事件（L475–L477）。这是「扩展保持薄」原则的又一个体现。

4. **`config` / `DEFAULTS`（L36–L37）**：目前只有一个开关 `followOpeners`，默认 `true`。语义：BaoCode 通过 `cdp` 点击链接新开的标签页，是否自动也纳入共享（L375–L386）。**这是配置而非权限**：它只能让「共享组标签页开启的子标签」继续共享，不能凭空把用户自己的标签纳入。

5. **`subscribed`（L38）**：已订阅事件名集合。`subscribe` 方法会先 `clear()` 再按入参重建（L194–L200），是**覆盖式**而非增量式。

### 2.3 一个重要的不对称性

**[源码事实]** `received`（L149–L161）处理请求时**没有检查 `connected`**：

```js
async function received(message) {
  if (message.type === 'bridge') { setConnected(message.connected === true); return; }
  if (message.id === undefined) return;
  try {
    const result = await handle(message.method, message.params ?? {});
    send({ id: message.id, result: result ?? null });
  } catch (error) {
    send({ id: message.id, error: String(error?.message ?? error) });
  }
}
```

也就是说：只要 port 存在，即使 `connected === false`，带 `id` 的方法调用仍会执行并返回。只有 `event()`（L145–L147）会检查 `connected`。这是一个实际设计选择：**事件需要消费者在场才有意义，请求则可能在启动握手阶段就被发出**（例如 BaoCode 启动后先发 `configure` 再让宿主报 `bridge:true`）。对 go_seo 的启示：不要在桥接层把所有入站请求都用「是否已握手」一刀切拦掉，否则会破坏启动序列。

---

## 3. 连接层逐行分析（L40–L161）

### 3.1 `connect()`（L42–L56）

```js
function connect() {
  if (port) return;                                  // L43  幂等：已有 port 直接返回
  try {
    port = chrome.runtime.connectNative(HOST);       // L45  建立原生消息连接
  } catch (error) {
    port = null;
    return;                                          // L48  宿主未安装 → 静默失败
  }
  port.onMessage.addListener(received);              // L50
  port.onDisconnect.addListener(() => {              // L51
    port = null;
    setConnected(false);                             // L54  重置所有会话态
  });
}
```

逐行要点：

- **L43 幂等**：`port` 非空即返回，不重复 `connectNative`。这使 `connect()` 可以被 `onStartup`、`onInstalled`、`alarms`、工具栏按钮反复调用而安全。
- **L45 `connectNative`**：同步调用，宿主不存在时**同步抛异常**（Chrome 行为），所以 try/catch 是必需的。
- **L46–L49 失败处理**：宿主未安装是**正常状态**（BaoCode 可能根本没装），因此静默吞掉，靠 UI 的 `!` 徽标提示，而不是抛错或弹窗。
- **L50 单一消息入口**：所有 native → extension 消息都进 `received`。
- **L51–L55 断连处理**：宿主关闭、BaoCode 退出、SW 被回收都会触发。`port = null` + `setConnected(false)` 是**全量状态重置**的触发器。

### 3.2 `setConnected(value)`（L58–L70）：状态机的核心

```js
function setConnected(value) {
  if (connected === value) return;                   // L59  无变化直接返回
  connected = value;
  if (!value) {
    watching = null;                                 // L64
    config = { ...DEFAULTS };                        // L65
    subscribed.clear();                              // L66
  }
  showState();                                       // L68
  if (value) hello();                                // L69
}
```

这是整个扩展唯一的「会话状态机」：

| 转换 | 触发 | 副作用 |
|---|---|---|
| `false → true` | native 发来 `{type:'bridge', connected:true}` | `showState()`（清 REC/显示已连接）+ **立即 `hello()`** |
| `true → false` | native 发来 `{type:'bridge', connected:false}` 或 `onDisconnect` | 清 `watching`、重置 `config`、清 `subscribed`、`showState()`（显示 `!`） |

注释 L61–L62 解释了清理逻辑：「BaoCode  gone: nothing watches any more, and the next one says again what it wants」——**不保留旧会话的订阅/配置/录制状态**，防止下一个 BaoCode 实例继承上一个的授权范围。这是一个很好的安全默认值，go_seo 若做类似桥应照搬。

**注意：`hello()` 只在 `false → true` 时发一次**，不是每次 `connect()` 都发。宿主重连但 BaoCode 没变（`connected` 一直 true）时不会重发 hello。

### 3.3 `hello()`（L72–L92）

```js
async function hello() {
  const fileAccess = await chrome.extension.isAllowedFileSchemeAccess().catch(() => null);  // L78
  const version = await chromiumVersion();                                                  // L81
  if (!connected) return;                                                                   // L82  竞态保护
  send({
    type: 'hello',
    protocol: BRIDGE,
    capabilities: CAPABILITIES,
    browser: browserName(),
    engine: version ? `Chromium ${version}` : 'Chromium',
    version: chrome.runtime.getManifest().version,
    fileAccess,
  });
}
```

逐行解读：

- **L73–L78 的注释极有价值**：它说明了 `activeTab` 权限的真实动机——Chrome 只在扩展「可能想要 file 访问」时向用户展示 "Allow access to file URLs" 开关，而声明 `activeTab` 就会让本扩展出现在该开关列表里。默认关闭，用户打开后需要**重新加载扩展**才生效。这是非常隐蔽但正确的 MV3 技巧。
- **L78 `.catch(() => null)`**：API 不可用时降级为 `null`，不阻断 hello。
- **L79–L80 注释**：「borrows another's name」——举例 Cent Browser 自称 Google Chrome，因此用 Chromium 引擎版本区分真实内核。
- **L82 竞态保护**：两个 `await` 期间可能发生断连，因此发消息前复查 `connected`。这是全文件唯一显式的异步竞态保护，值得在 go_seo 的桥接实现中借鉴。

**hello 消息完整字段表**：

| 字段 | 类型 | 示例 | 来源 |
|---|---|---|---|
| `type` | string | `"hello"` | 字面量 |
| `protocol` | number | `1` | `BRIDGE` |
| `capabilities` | string[] | `["cdp.session","call","subscribe","configure"]` | `CAPABILITIES` |
| `browser` | string | `"Google Chrome"` / `"Cent Browser"` | `browserName()` |
| `engine` | string | `"Chromium 138.0.0.0"` | `chromiumVersion()` |
| `version` | string | `"0.2.1"` | manifest |
| `fileAccess` | boolean \| null | `false` | `isAllowedFileSchemeAccess()` |

### 3.4 `chromiumVersion()`（L96–L105）

```js
async function chromiumVersion() {
  try {
    const { fullVersionList } = await navigator.userAgentData.getHighEntropyValues(['fullVersionList']);
    const chromium = fullVersionList?.find((b) => b.brand === 'Chromium');
    if (chromium?.version) return chromium.version;
  } catch (error) { /* 降级 */ }
  return /(?:Chrome|Chromium)\/([\d.]+)/.exec(navigator.userAgent)?.[1] ?? null;
}
```

- 优先走 **UA-CH（User Agent Client Hints）** 的 `fullVersionList`，找 `brand === 'Chromium'` 的条目，拿到**完整**版本号（普通 UA 在新版 Chrome 中已冻结为major版本，如 `Chrome/130.0.0.0`，拿不到真实补丁号）；
- 失败时回退到 UA 字符串正则 `/(?:Chrome|Chromium)\/([\d.]+)/`；
- 两者都失败返回 `null`，hello 中表现为 `engine: "Chromium"`。

这是「同一内核、不同品牌浏览器」识别问题的务实解法，对应 `minimum_chrome_version: 125` 的 UA-CH 支持前提。

### 3.5 `showState()`（L108–L119）：三种 UI 状态

```js
function showState() {
  chrome.action.setBadgeBackgroundColor({ color: '#c0392b' });
  chrome.action.setBadgeText({ text: watching !== null ? 'REC' : connected ? '' : '!' });
  chrome.action.setTitle({
    title: watching !== null
      ? 'BaoCode is watching: click when you are done'
      : connected ? 'BaoCode: connected' : 'BaoCode: not running',
  });
}
```

三种状态严格互斥，优先级 **watching > connected > 未连接**：

| 条件 | 徽标 | 悬停标题 | 含义 |
|---|---|---|---|
| `watching !== null` | `REC`（红底） | `BaoCode is watching: click when you are done` | 录制中，**再点一次按钮结束录制** |
| `connected === true` | 空 | `BaoCode: connected` | 已连上 BaoCode |
| 否则 | `!`（红底） | `BaoCode: not running` | 未连上；点击会打开帮助页 |

注意 L550–L551 还在文件底部**无条件**设置了一次同样的红色徽标初值——这是为了 SW 冷启动时在 `showState()` 被调用前就有视觉反馈。

### 3.6 `connection()`（L123–L128）：带超时的「等待连接」

```js
async function connection() {
  for (let waited = 0; !connected && port && waited < 1500; waited += 100) {
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  return connected;
}
```

- **用途唯一**：工具栏按钮点击时（L471）等待最多 **1500 ms**，让刚被 alarm/启动唤醒的 SW 有时间完成 `connectNative` + 宿主回报 `bridge:true`，避免用户一点按钮就误判为「BaoCode 未运行」而打开帮助页。
- 这是一个**忙轮询 + 硬超时**，没有指数退避、没有取消。
- 边界行为：若 `port === null`（宿主不存在），循环一次都不进，立即返回 `false`。
- 风险 [推断]：在极端慢启动的机器上 1.5 s 可能不够；设计上用 alarm 预热来缓解。

### 3.7 `browserName()`（L130–L134）

```js
function browserName() {
  const brands = navigator.userAgentData?.brands ?? [];
  const named = brands.find((b) => !/Not.A.Brand|Chromium/i.test(b.brand));
  return named?.brand ?? brands.find((b) => /Chromium/i.test(b.brand))?.brand ?? 'Chromium';
}
```

- 从 UA-CH `brands` 里挑第一个**既不是 `Not A Brand` 也不是 `Chromium`** 的条目作为品牌名；
- 没有则退而取 `Chromium` 条目；再没有就返回字符串 `'Chromium'`；
- 与 `chromiumVersion()` 配合，让 BaoCode 知道「外壳品牌」与「内核版本」。

### 3.8 `send()` / `event()`（L136–L147）

```js
function send(message) {
  if (!port) return;
  try { port.postMessage(message); } catch (error) { /* onDisconnect 会处理 */ }
}

function event(name, fields) {
  if (connected) send({ type: 'event', event: name, ...fields });
}
```

- `send()` 不检查 `connected`：结果/错误响应在断连途中也要尽量发出；
- `send()` 吞掉 `postMessage` 异常，注释明确「Gone: onDisconnect says so」——**错误恢复交给 onDisconnect 单一通道**，避免重复状态转换；
- `event()` 是**唯一的事件出口**，且 `connected` 为 false 时**静默丢弃事件**（不缓存、不重放）。这是重要的语义：**事件是尽力而为（best-effort）的，断连期间的事件永久丢失**。

### 3.9 `received()`（L149–L161）：唯一入站分发器

```js
async function received(message) {
  if (message.type === 'bridge') { setConnected(message.connected === true); return; }
  if (message.id === undefined) return;
  try {
    const result = await handle(message.method, message.params ?? {});
    send({ id: message.id, result: result ?? null });
  } catch (error) {
    send({ id: message.id, error: String(error?.message ?? error) });
  }
}
```

协议要点：

1. **两种入站消息形态**：`{type:'bridge', connected:boolean}`（控制面）与 `{id, method, params}`（调用面）。
2. **`id` 缺失即丢弃**：没有日志、没有错误回包。这是严格的请求-响应配对要求。
3. **`params` 默认 `{}`**。
4. **统一 try/catch**：任何异常都变成 `{id, error: String(...)}`，且**错误信息是字符串而非对象**——Stack、code 全部丢失。注释之外的好处是协议简单，坏处是 BaoCode 侧无法按错误类型分支，只能匹配文本（扩展自己也在内部匹配文本，见 L396、L496）。
5. **`result ?? null`**：`undefined` 被规范化为 `null`，保证 JSON 序列化后字段存在。
6. **`await handle(...)`**：串行等待，因此**同一 port 上的请求是按到达顺序处理的**吗？不完全——`received` 是 async 回调，多个消息可并发进入 `handle`，彼此不排队。对 `configure` / `subscribe` 这类覆盖式状态操作，若对端并发发送，存在竞态 [推断]。

---

## 4. 请求分发 `handle()` 逐 case 分析（L165–L215）

### 4.1 总体结构

```js
async function handle(method, params) {
  switch (method) {
    case 'tabs.list': ...
    case 'tabs.create': ...
    case 'tabs.close': ...
    case 'tabs.activate': ...
    case 'cdp': ...
    case 'call': ...
    case 'subscribe': ...
    case 'configure': ...
    case 'detach': ...
    case 'watch': ...
    default: throw new Error(`Unknown method ${method}`);
  }
}
```

**共 10 个方法**，无别名、无版本分支。未知方法抛 `Unknown method X`，由 `received` 转成 error 回包。

### 4.2 `tabs.list`（L167–L169）

```js
return (await sharedTabs()).map(describe);
```

- 只列共享标签：`sharedTabs()` = 所有标题为 `BaoCode` 的标签组里的标签（详见第 8 节）；
- `describe()` 把 Chrome 的 `Tab` 对象裁剪为 6 个字段（见 4.11）；
- **不返回未共享标签**，这是「界线」原则的第一道闸门。

### 4.3 `tabs.create`（L170–L171）

```js
return describe(await createTab(params.url, params.active !== false));
```

- `params.url` 可为 `undefined`，`createTab` 里兜底为 `about:blank`（L443/L446）；
- `params.active !== false` 意味着**默认激活**，只有显式传 `false` 才后台打开；
- 创建的标签会自动 `share()` 进 BaoCode 组（L448）。

### 4.4 `tabs.close`（L172–L175）

```js
await sharedTab(params.tabId);
await chrome.tabs.remove(params.tabId);
return null;
```

- **先校验后操作**：`sharedTab()` 不可替代（见 8.4）；
- 注意这里**没有显式 `detach()`**——关闭标签由 `chrome.tabs.onRemoved` 监听器（L540–L545）清理 `attached` 并发出 `closed` 事件。

### 4.5 `tabs.activate`（L176–L181）

```js
const tab = await sharedTab(params.tabId);
await chrome.tabs.update(tab.id, { active: true });
await chrome.windows.update(tab.windowId, { focused: true });
return null;
```

- 两步：激活标签 + 聚焦窗口。少了第二步，窗口中另一个标签可能仍在前台视觉上抢焦点；
- 这是「全程在你眼前」的产品承诺在代码里的落点：**agent 的操作会主动把用户的注意力带到那个标签**；
- 仍先过 `sharedTab()` 校验。

### 4.6 `cdp`（L182–L191）：全扩展最核心的方法

```js
case 'cdp': {
  await sharedTab(params.tabId);                       // 界线校验
  await attach(params.tabId);                          // 按需 attach
  const target = params.sessionId
    ? { tabId: params.tabId, sessionId: params.sessionId }   // 子会话
    : { tabId: params.tabId };                               // 主会话
  return await chrome.debugger.sendCommand(target, params.method, params.params ?? {});
}
```

逐行深度解读：

1. **L183 校验**：`sharedTab()` 确保只能调试共享标签。这是 debugger 权限的**唯一运行时闸门**。
2. **L184 按需 attach**：`attach()` 幂等（L490–L499）。**只有第一次 `cdp` 调用会触发 Chrome 的调试授权提示**，之后同 tab 复用。
3. **L185–L189 sessionId 分支**：
   - 不传 `sessionId`：`target = {tabId}` → 发到页面主目标；
   - 传 `sessionId`：`target = {tabId, sessionId}` → 发到 iframe frame 或 worker 的扁平会话。
   - 注释 L185–L186 明确：这些子会话是通过 **`Target.setAutoAttach` with `flatten`** 建立的——但**该命令不在本扩展源码里**，必须由 BaoCode 侧用 `cdp` 方法自己调用 [推断]。这解释了 `CAPABILITIES` 中 `cdp.session` 的含义：**扩展支持透传带 sessionId 的 target，但需要客户端自己管理会话树**。
4. **L190 完全透传**：`params.method` 是任意 CDP 方法名字符串，`params.params ?? {}` 是任意参数对象。**扩展不校验、不白名单、不改写**。这意味着：
   - 源码中**不存在** `Runtime.evaluate` / `DOM.getDocument` / `Page.captureScreenshot` / `Input.dispatchMouseEvent` 等任何具体命令名；
   - 「如何取 DOM / 截图 / 执行 JS」的答案是：**由 BaoCode 的 Dart 侧构造相应 CDP 命令，通过本方法透传** [推断，依据 L10–L12 注释和 Chrome debugger API 语义]；
   - 具体能力集合取决于 Chrome 开放的 CDP 域：`Page.*`、`Runtime.*`、`DOM.*`、`Input.*`、`Network.*`、`Target.*`、`CSS.*`、`Overlay.*`、`Emulation.*` 等，扩展一概不限制。
5. **返回值**：`chrome.debugger.sendCommand` 的 resolved 值原样作为 `result` 返回。例如 `Runtime.evaluate` 的 `{result: {type,value,...}}`、`Page.captureScreenshot` 的 base64 数据，都会**未经加工**回到 native 侧。大体积截图走 native messaging 可能有大小限制 [推断]，源码没有任何分片逻辑。

### 4.7 `call`（L192–L193）

```js
return await call(params.api, params.args ?? []);
```

把 `chrome.tabs/windows/tabGroups` 的方法名和参数数组透传给第 7 节的护栏实现。

### 4.8 `subscribe`（L194–L200）

```js
subscribed.clear();
for (const name of params.events ?? []) {
  if (EVENTS.includes(name)) subscribed.add(name);
}
return [...subscribed];
```

- **覆盖语义**：每次调用先清空，再按白名单过滤；
- **白名单**：只有 `EVENTS` 数组（L322–L337）里的 14 个事件名可订阅；
- **回显实际值**：返回过滤后的数组，让调用方知道哪些被接受了（注释 L195 "Those not passed on are left out: said back"）。这是很好的协议设计：**静默过滤 + 显式回执**，避免客户端以为订阅成功。

### 4.9 `configure`（L201–L203）

```js
config = { ...DEFAULTS, ...(params ?? {}) };
return config;
```

- 合并默认值而非完全替换：漏传 `followOpeners` 时保持 `true`；
- **没有字段白名单**：调用方可以塞任意键进 `config`（例如 `{"foo":1}` 会被接受并回显），但只有 `followOpeners` 会被 L378 读取。这是一个小瑕疵 [源码事实]：缺乏 schema 校验。
- 断开时由 `setConnected(false)` 重置为 `DEFAULTS`（L65）。

### 4.10 `detach` / `watch`（L204–L211）

```js
case 'detach':  await detach(params.tabId); return null;
case 'watch':   watching = params.tabId ?? null; showState(); return null;
```

- `detach`：**不先做 `sharedTab()` 校验**——任何 tabId 都能要求 detach。但 `detach()` 本身只从 `attached` 集合里删，若不在集合中直接返回（L502），因此实际只能 detach 本扩展 attach 过的标签，风险有限。这仍是一个**轻微的边界不一致**（与 `cdp`/`tabs.close` 的严格校验相比）。
- `watch`：**不校验 tabId 是否共享**。`watching` 可以是任意数；效果只是徽标变成 `REC` 和按钮点击时发 `watchDone`。真正的录制仍需 `subscribe` + `cdp` 事件，因此不构成越权读网页。
- `watch` 没有对应的「停止录制」方法：停止靠**用户点击工具栏按钮**（L475–L477），这是刻意的人机交互设计。

### 4.11 `describe()`（L217–L226）：输出裁剪

```js
function describe(tab) {
  return {
    tabId: tab.id,
    windowId: tab.windowId,
    title: tab.title ?? '',
    url: tab.url ?? tab.pendingUrl ?? '',
    active: tab.active,
    loading: tab.status === 'loading',
  };
}
```

六个字段，两个降级：

- `title` 缺失 → `''`；
- `url` 缺失（加载中）→ 用 `pendingUrl` → 再缺失用 `''`；
- `loading` 由 `tab.status === 'loading'` 派生为布尔，而不是透传字符串状态。

**注意它刻意丢弃了**：`favIconUrl`、`groupId`、`incognito`、`pinned`、`audible`、`discarded` 等。这是最小必要信息原则。其中 `groupId` 被丢弃是有意义的：**不让 BaoCode 直接看到组结构**，组只在 `call('tabGroups.*')` 时以白名单形式有限暴露（见第 7 节）。

---

## 5. 浏览器 API 透传层 `call()` / `guard()` / `within()`（L228–L318）

这一层是「扩展保持薄」原则与「守住共享界线」原则的折中点：**允许调用 Chrome 原生 API，但入口校验 + 出口过滤**。

### 5.1 `APIS` 白名单（L231）

```js
const APIS = ['tabs', 'windows', 'tabGroups'];
```

只有这三个命名空间可透传。`runtime`、`storage`、`downloads`、`cookies`、`scripting` 等一概拒绝。

### 5.2 `call()`（L237–L255）逐行

```js
async function call(api, args) {
  const [space, name, ...rest] = String(api).split('.');       // L238
  const fn = chrome[space]?.[name];                            // L239
  if (!APIS.includes(space) || rest.length || typeof fn !== 'function' || name.startsWith('on')) {
    throw new Error(`Not a method BaoCode may call: ${api}`);  // L241
  }
  if (!Array.isArray(args)) throw new Error('args is a list'); // L243
  await guard(space, name, args);                              // L244
  const result = await fn.apply(chrome[space], args);          // L245
  if (space === 'tabs' && name === 'create' && result?.id !== undefined) {
    await share(result);                                       // L247  新建标签自动纳入共享
    return describe(await chrome.tabs.get(result.id));         // L248
  }
  if (space === 'windows' && name === 'create') {
    for (const tab of result?.tabs ?? []) await share(tab);    // L251
    return await chrome.windows.get(result.id, { populate: true }); // L252
  }
  return await within(result);                                 // L254  出口过滤
}
```

四道入口校验（L240）：

| 校验 | 拒绝示例 | 原因 |
|---|---|---|
| `APIS.includes(space)` | `call('runtime.getURL',[])` | 命名空间白名单 |
| `rest.length === 0` | `call('tabs.get.x',[])` | 只允许**一层**方法名，防止嵌套属性逃逸 |
| `typeof fn === 'function'` | `call('tabs.TAB_ID_NONE',[])` | 常量不是方法 |
| `!name.startsWith('on')` | `call('tabs.onCreated.addListener',[])`（已被 rest 拦） | 双保险：禁止通过 call 注册事件监听器 |

特别值得注意 **`name.startsWith('on')`**：它防止 BaoCode 用 `call('tabs.onRemoved.addListener', [...])` 绕过 `subscribe` 的白名单机制去注册任意监听器。这是一个有意识的加固。

`args` 必须是数组（L243），否则 `fn.apply` 参数形态不可控。

**两个特例**：

- `tabs.create`（L246–L249）：创建后自动 `share()`，然后**返回裁剪后的 `describe()`** 而不是原始 `Tab`——等于把 `call('tabs.create')` 提升到与 `tabs.create` 专用方法同等的安全级别；
- `windows.create`（L250–L253）：把新窗口里的所有 tab 都 `share()`，然后返回 `chrome.windows.get(id, {populate:true})`（仍会再经 `within()` 吗？**不会**——这里是 `return await chrome.windows.get(...)`，直接返回，绕过了 L254 的 `within()`）。这是一个潜在不一致 [源码事实]：因为刚创建的窗口里所有 tab 都已被 share，所以实际不会泄漏未共享标签；但如果浏览器在 `windows.create` 时又插入了别的标签，理论上可能泄漏。属于低风险边界瑕疵。

### 5.3 `guard()`（L257–L284）：入口的共享界线校验

这是全扩展最精细的一段，按命名空间分三种规则。

#### 5.3.1 tabs（L259–L273）

```js
const [first, second] = args;
const ids =
  typeof first === 'number' ? [first] :
  Array.isArray(first) ? first :
  typeof first?.tabIds === 'number' ? [first.tabIds] :
  (first?.tabIds ?? []);
for (const tabId of ids) await sharedTab(tabId);       // L268
if (first?.groupId !== undefined) await ourGroup(first.groupId); // L270
if (name === 'move' && second?.windowId !== undefined) await sharedWindow(second.windowId); // L271
if (['query','create','getCurrent'].includes(name)) return; // L272
if (!ids.length && name !== 'create') throw new Error(`tabs.${name} needs a shared tab`); // L273
```

四种 tabId 提取形态，覆盖 Chrome API 的不同签名：

| 形态 | 示例调用 | 提取结果 |
|---|---|---|
| 裸数字 | `call('tabs.remove',[5])` | `[5]` |
| 数字数组 | `call('tabs.remove',[ [5,6] ])` | `[5,6]` |
| `{tabIds: number}` | `call('tabs.group',[{tabIds:5, groupId:...}])` | `[5]` |
| `{tabIds: number[]}` | `call('tabs.group',[{tabIds:[5,6],...}])` | `[5,6]` |

三层额外校验：

- `groupId`（L270）：把标签移入某组时，目标组必须是 BaoCode 的组，否则 agent 可以把共享标签移进用户自己的组（相当于「取消共享」并污染用户组）；
- `tabs.move` 的 `windowId`（L271）：目标窗口必须含共享标签，防止把标签搬到纯用户窗口；
- L272 的三个例外：`query`/`create`/`getCurrent` 本身不需要已有 tabId（出口过滤负责 `query` 的结果）。

**L273 是默认拒绝**：任何没有可识别共享 tabId 且不在例外列表的 tabs 方法一律抛错。这覆盖了 `tabs.update` 无 id、`tabs.sendMessage` 无 id 等情况。

#### 5.3.2 windows（L274–L280）

```js
if (typeof first === 'number') await sharedWindow(first);
if (name === 'remove') {
  for (const tab of await chrome.tabs.query({ windowId: first })) await sharedTab(tab.id);
}
```

- 传 windowId 时校验该窗口含共享标签；
- **`windows.remove` 特判**：注释 L276–L277 点出「关闭窗口会连带关掉用户的标签」，因此要求该窗口里**每一个**标签都是共享的（逐个 `sharedTab()`），否则拒绝。这是全文件最严格的一处校验，体现了对用户数据的强保护。
- 反过来说，`windows.remove` 只能关「纯 BaoCode 窗口」，非常克制。

#### 5.3.3 tabGroups（L281–L283）

```js
if (typeof first === 'number') await ourGroup(first);
```

- 任何带数字 groupId 的 tabGroups 调用，目标组标题必须精确等于 `BaoCode`；
- 因此不能改用户自己的组名/颜色，不能折叠用户组。

### 5.4 `within()`（L288–L306）：出口的递归过滤

```js
async function within(value) {
  if (Array.isArray(value)) {
    const kept = [];
    for (const item of value) {
      const inside = await within(item);
      if (inside !== undefined) kept.push(inside);
    }
    return kept;
  }
  if (value === null || typeof value !== 'object') return value;
  if (typeof value.index === 'number' && typeof value.windowId === 'number' && 'pinned' in value) {
    return (await isShared(value)) ? value : undefined;   // Tab 识别
  }
  if ('collapsed' in value && 'color' in value && 'title' in value) {
    return value.title === GROUP ? value : undefined;     // TabGroup 识别
  }
  if (Array.isArray(value.tabs)) return { ...value, tabs: await within(value.tabs) }; // Window 识别
  return value;
}
```

三种对象识别启发式（**鸭子类型**，因为没有类型标签）：

| 识别目标 | 判别式 | 处理 |
|---|---|---|
| Tab | `typeof index === 'number' && typeof windowId === 'number' && 'pinned' in value` | `isShared()` 为假则**整个丢弃**（返回 `undefined`，父数组过滤掉） |
| TabGroup | `'collapsed' in value && 'color' in value && 'title' in value` | `title !== GROUP` 则丢弃 |
| Window | `Array.isArray(value.tabs)` | 保留外壳，递归过滤 `tabs` 数组 |

注意几点：

1. **顺序敏感**：Tab 判别在 Window 之前；一个 Window 对象没有 `index`，所以不会误判。TabGroup 没有 `tabs`，不会误判为 Window。
2. **数组过滤用 `undefined` 作哨兵**，递归时只 push 非 undefined 项。
3. **Tab 被 `within()` 返回时是原始 Chrome Tab 对象**，没有经过 `describe()` 裁剪。也就是说 `call('tabs.query',[])` 的返回值里可能包含 `favIconUrl`、`groupId`、`incognito` 等字段，而 `tabs.list` 不会。**这是一个真实的信息暴露差异** [源码事实]。
4. **未知对象原样透传**（L305）：例如 `chrome.windows.get` 返回的 Window 对象里，非 `tabs` 字段全保留。这是「薄」的代价。

### 5.5 `sharedWindow()` / `ourGroup()`（L308–L318）

```js
async function sharedWindow(windowId) {
  const tabs = await sharedTabs();
  if (!tabs.some((tab) => tab.windowId === windowId)) {
    throw new Error(`Window ${windowId} has no tab shared with BaoCode.`);
  }
}

async function ourGroup(groupId) {
  const group = await chrome.tabGroups.get(groupId);
  if (group.title !== GROUP) throw new Error(`Group ${groupId} is not BaoCode's.`);
}
```

- `sharedWindow` 每次都重新查 `sharedTabs()`（**实时性优先**，不用缓存的 `shared` Set）；
- `ourGroup` 直接 `tabGroups.get`，组不存在时抛出的 Chrome 错误会冒泡成 error 回包（未做降级）。

---

## 6. 事件系统（L320–L386）

### 6.1 可订阅事件白名单 `EVENTS`（L322–L337）

共 14 个：

| # | 事件名 | 所属 API | 说明 |
|---:|---|---|---|
| 1 | `tabs.onCreated` | tabs | 新标签 |
| 2 | `tabs.onUpdated` | tabs | URL/title/status 变化 |
| 3 | `tabs.onActivated` | tabs | 切换标签 |
| 4 | `tabs.onMoved` | tabs | 移动标签 |
| 5 | `tabs.onRemoved` | tabs | 关闭标签 |
| 6 | `tabs.onReplaced` | tabs | 标签被预渲染页替换 |
| 7 | `tabs.onAttached` | tabs | 标签换窗口 |
| 8 | `tabs.onDetached` | tabs | 标签从窗口脱离 |
| 9 | `tabs.onZoomChange` | tabs | 缩放变化 |
| 10 | `windows.onCreated` | windows | 新窗口 |
| 11 | `windows.onRemoved` | windows | 关闭窗口 |
| 12 | `windows.onFocusChanged` | windows | 焦点变化 |
| 13 | `windows.onBoundsChanged` | windows | 尺寸/位置变化 |
| 14 | `tabGroups.onUpdated` | tabGroups | 组属性变化 |

**没有的**：`tabs.onHighlighted`、`windows.onRestored`、`tabGroups.onMoved`、`tabGroups.onCreated`、`tabs.onHighlightChanged` 等——体现了最小集原则。

### 6.2 统一监听器注册（L343–L350）

```js
for (const name of EVENTS) {
  const [space, on] = name.split('.');                  // 例如 ['tabs','onCreated']
  chrome[space][on].addListener(async (...args) => {
    if (!connected || !subscribed.has(name)) return;    // L346  双重门禁
    if (!(await concerns(space, on, args))) return;     // L347  共享界线
    event('chrome', { name, args: await within(args) }); // L348
  });
}
```

三层过滤：

1. `connected`：BaoCode 不在场时**完全不处理**，连 `concerns()` 都不调用；
2. `subscribed.has(name)`：必须显式订阅；
3. `concerns()`：事件必须与共享标签/组有关。

**事件输出格式**：`{type:'event', event:'chrome', name:'tabs.onUpdated', args:[...]}`。`args` 经过 `within()` 递归过滤，因此 `tabs.onUpdated` 的第三个参数（Tab 对象）若是未共享标签，会被替换为 `undefined`——**注意：数组中 undefined 会被 JSON 序列化为 `null`**，BaoCode 侧需要容忍这个形态 [推断]。

### 6.3 `concerns()`（L352–L365）：事件与共享界线的关联判断

```js
async function concerns(space, on, args) {
  if (space === 'windows') return true;                       // L353
  if (space === 'tabGroups') return args[0]?.title === GROUP;  // L354
  const [first] = args;
  if (typeof first === 'object' && first !== null) {
    if (typeof first.tabId === 'number') return shared.has(first.tabId) || (await sharedTabIs(first.tabId));
    return await isShared(first);
  }
  if (typeof first === 'number') return shared.has(first) || (await sharedTabIs(first));
  return false;
}
```

- `windows.*` **全部放行**（L353）——因为窗口级事件没有细粒度 tab 边界，且出口 `within()` 会过滤窗内标签；这可能导致通知量偏大（用户操作其他窗口也会通知），是设计上的取舍。
- `tabGroups.*` 只放行标题为 `BaoCode` 的组。
- tabs 事件按首个参数形态判断：
  - 对象且带数字 `tabId`（`onActivated` 的 `{tabId,windowId}`、`onZoomChange` 的 `{tabId,oldZoomFactor,newZoomFactor}`）→ 查集合或实时校验；
  - 其他对象（Tab 本体）→ `isShared(first)`；
  - 裸数字（多数事件）→ 同上；
  - 其他 → false。

**`shared` Set 的作用**：L341 注释说「Tabs of the group once, for the events of one closed since (onRemoved can no longer tell)」——即**缓存曾经共享过的 tabId，供标签关闭后仍能识别事件来源**。`chrome.tabs.get(已关闭的id)` 会失败，所以 `sharedTabIs()` 返回 false，但有 `shared.has()` 兜底。清理时机在 `onRemoved` 的 `setTimeout(..., 0)`（L543），让同一次关闭的其他监听器先跑完。

### 6.4 `sharedTabIs()`（L367–L373）

```js
async function sharedTabIs(tabId) {
  try { return await isShared(await chrome.tabs.get(tabId)); }
  catch (error) { return false; }
}
```

吞掉所有错误（标签已关闭、id 非法），保守返回 false。

### 6.5 `followOpeners`：子标签自动共享（L375–L386）

```js
chrome.tabs.onCreated.addListener(async (tab) => {
  if (!config.followOpeners || tab.openerTabId === undefined) return;  // L378
  if (!(await sharedTabIs(tab.openerTabId))) return;                   // L379
  try {
    await share(tab);                                                 // L381
    event('tab', { tab: describe(await chrome.tabs.get(tab.id)) });    // L382
  } catch (error) { /* 已关闭 / 弹窗窗口无组 */ }
});
```

语义：agent 在共享标签中点击 `target="_blank"` 链接或触发 `window.open`，新标签的 `openerTabId` 指向共享标签，因此新标签自动纳入共享——**保证 agent 不会因为打开新页而「失去视线」**。

关键点：

- 这是**独立的第二个 `tabs.onCreated` 监听器**（第一个是 L343 循环注册的白名单监听器），两者互不干扰；
- 它**不检查 `connected`**（L346 是另一个监听器里的检查）——即使 BaoCode 不在场，共享标签新开的子标签也会被 `share()`！这是一个微妙的行为 [源码事实]：用户自己点击共享标签里的链接时，新标签也会自动进 BaoCode 组，即使 BaoCode 没运行。考虑到这些标签本来就在共享组里，用户预期应该能接受，但严格说这是一个「无消费者时仍改变分组」的副作用。
- 发出的是 `event('tab', ...)` 而非 `event('chrome', ...)`，因此受 `connected` 门禁（在 `event()` 内部），BaoCode 不在场时事件被丢弃。

---

## 7. 共享标签组模型（L388–L464）

这是扩展的「权限模型」实现，值得单独成章。

### 7.1 `groups()`（L390–L399）

```js
async function groups() {
  try {
    return await chrome.tabGroups.query({ title: GROUP });
  } catch (error) {
    if (/No current window/i.test(String(error?.message))) return [];
    throw error;
  }
}
```

- 按**精确标题**查询所有窗口中的 BaoCode 组；
- 特殊处理 "No current window" 错误：浏览器后台运行、没有任何窗口时 Chrome 会抛此错，此时返回空数组，后续 `createTab()` 会新建一个窗口（L442–L444）。这是针对无头/后台场景的务实降级。
- **文本匹配错误**是脆弱点：Chrome 本地化后错误消息可能不同 [推断]。

### 7.2 `sharedTabs()`（L401–L408）

```js
async function sharedTabs() {
  const tabs = [];
  for (const group of await groups()) {
    tabs.push(...(await chrome.tabs.query({ groupId: group.id })));
  }
  for (const tab of tabs) shared.add(tab.id);
  return tabs;
}
```

- 支持**多个窗口各有自己的 BaoCode 组**（`groups()` 返回数组）；
- 每次调用都刷新 `shared` 缓存（L406）。

### 7.3 `isShared()`（L410–L419）

```js
async function isShared(tab) {
  if (tab.groupId === undefined || tab.groupId < 0) return false;   // L411
  try {
    const yes = (await chrome.tabGroups.get(tab.groupId)).title === GROUP;
    if (yes) shared.add(tab.id);
    return yes;
  } catch (error) { return false; }
}
```

- `groupId < 0` 表示未分组（Chrome 用 `-1` 表示 TAB_GROUP_ID_NONE），先短路；
- 实时查 `tabGroups.get`，**不信任 tab 对象自带的信息**；
- 所有错误（组不存在、权限问题）保守返回 false。

### 7.4 `sharedTab()`（L421–L427）：统一闸门

```js
async function sharedTab(tabId) {
  const tab = await chrome.tabs.get(tabId);
  if (!(await isShared(tab))) throw new Error(`Tab ${tabId} is not shared with BaoCode.`);
  return tab;
}
```

**这是 `cdp`、`tabs.close`、`tabs.activate`、`guard()` 共用的唯一权威校验函数**。错误信息文本结构化（`Tab N is not shared with BaoCode.`），便于 BaoCode 侧匹配。

### 7.5 `createTab()`（L431–L450）：新标签落在哪

```js
async function createTab(url, active) {
  const [group] = await groups();                              // L432  取第一个 BaoCode 组
  let windowId = group?.windowId;
  if (windowId === undefined) {
    try {
      windowId = (await chrome.windows.getLastFocused({ windowTypes: ['normal'] })).id; // L436
    } catch (error) { windowId = undefined; }
  }
  let tab;
  if (windowId === undefined) {
    const window = await chrome.windows.create({ url: url || 'about:blank', focused: active }); // L443
    tab = window.tabs[0];
  } else {
    tab = await chrome.tabs.create({ url: url || 'about:blank', windowId, active });            // L446
  }
  await share(tab, group);                                     // L448
  return chrome.tabs.get(tab.id);
}
```

窗口选择优先级（注释 L429–L430 明说）：

1. 第一个已存在的 BaoCode 组所在窗口；
2. 否则最近聚焦的普通窗口（`windowTypes: ['normal']`，排除 devtools/弹窗）；
3. 否则新建窗口。

注意 L432 只取 `groups()[0]`——若存在多个 BaoCode 组，新标签总是进第一个组所在窗口，即使传入的 `group` 来自另一个窗口。`share()` 会在 L454–L455 检查 `group.windowId === tab.windowId`，不匹配时**新建组**（而不是加入错误的组）。这保证一致性，但可能产生多个 BaoCode 组。

### 7.6 `share()`（L452–L464）：把标签纳入共享

```js
async function share(tab, group) {
  shared.add(tab.id);                                          // L453  先加缓存
  group ??= (await groups()).find((g) => g.windowId === tab.windowId); // L454
  if (group && group.windowId === tab.windowId) {
    await chrome.tabs.group({ tabIds: tab.id, groupId: group.id });     // L456  复用本窗口的组
    return;
  }
  const groupId = await chrome.tabs.group({
    tabIds: tab.id, createProperties: { windowId: tab.windowId },       // L459–L461  新建组
  });
  await chrome.tabGroups.update(groupId, { title: GROUP, color: 'yellow' }); // L463
}
```

- 优先加入**同一窗口**已有的 BaoCode 组；
- 否则新建组并立刻设置 `title: 'BaoCode'`、`color: 'yellow'`（黄色便于用户视觉识别哪些标签被共享）；
- `shared.add()` 在 `chrome.tabs.group()` **之前**执行，因此即使分组调用失败，缓存里也已认定共享——这是一个小的竞态窗口 [源码事实]，但下次 `isShared()` 实时查组会纠正。

### 7.7 工具栏按钮（L469–L485）

```js
chrome.action.onClicked.addListener(async (tab) => {
  connect();                                                   // L470  先尝试连接
  if (!(await connection())) {                                 // L471  最多等 1.5s
    await chrome.tabs.create({ url: HELP, index: tab.index + 1 }); // L472
    return;
  }
  if (watching !== null) {                                     // L475
    event('watchDone', { tabId: watching });                   // L476  结束录制
    return;
  }
  if (await isShared(tab)) {                                   // L479
    await chrome.tabs.ungroup(tab.id);                         // L480  取消共享
    await detach(tab.id);                                      // L481  断开调试
  } else {
    await share(tab);                                          // L483  加入共享
  }
});
```

四种行为分支：

| 状态 | 点击结果 |
|---|---|
| BaoCode 未运行 | 在当前标签右侧打开 `https://baocode.dev/download#browser` |
| 正在录制 | 发 `watchDone` 事件（**不清 `watching`！**由 BaoCode 侧收到事件后决定；实际上 `watching` 会一直保持 REC 直到连接断开或再次 watch [源码事实]） |
| 当前标签已共享 | `ungroup` + `detach`，**撤销 BaoCode 对该页的调试访问** |
| 当前标签未共享 | `share`，加入黄色 BaoCode 组 |

**这是整个安全模型的用户侧入口**：用户通过点击工具栏按钮，显式决定「这个标签页可以给 BaoCode 看和操作」。没有这个动作（或把标签拖进黄色组），BaoCode 的所有 tab/cdp 操作都会被 `sharedTab()` 拒绝。

关于 `watchDone` 后 `watching` 未清零：这看起来像遗漏，但从协议角度看，`watchDone` 是通知对端「用户点完了」，对端可以回一个 `watch` 方法带 `null` 来清（L209 `params.tabId ?? null`）。因此不一定是 bug [推断]，但源码里确实没有自动清零。

---

## 8. debugger 与 CDP 桥（L487–L525）

### 8.1 `attach()`（L490–L499）

```js
async function attach(tabId) {
  if (attached.has(tabId)) return;                             // L491  幂等
  try {
    await chrome.debugger.attach({ tabId }, PROTOCOL);          // L493  '1.3'
  } catch (error) {
    if (!/already attached/i.test(String(error?.message))) throw error; // L496
  }
  attached.add(tabId);                                          // L498
}
```

- **Chrome 会向用户显示调试授权提示**（「BaoCode 已开始调试此页面」/ 首次附着的确认），这是浏览器级强制行为，扩展无法绕过 [Chrome API 语义]。这构成**第二道用户确认**：即使标签已共享，attach 时用户仍会看到 Chrome 的调试指示；若用户拒绝或关闭提示，attach 抛错，错误回传给 BaoCode。
- `already attached` 文本匹配是**跨 SW 重启的恢复机制**：SW 内存里的 `attached` 清空了，但 Chrome 仍保持 attach 状态。
- 注意 `attach()` **不检查 `sharedTab()`**——但唯一调用点 `cdp` 已在 L183 检查过；工具栏按钮的 `ungroup` 路径调用 `detach()` 不调 `attach()`。

### 8.2 `detach()`（L501–L508）

```js
async function detach(tabId) {
  if (!attached.delete(tabId)) return;                         // L502  只管自己 attach 过的
  try { await chrome.debugger.detach({ tabId }); }
  catch (error) { /* Gone already. */ }
}
```

- 用 `Set.delete()` 的返回值做「是否需要 detach」判断，简洁；
- 吞掉所有 detach 错误（标签已关闭等）；
- `tabs.onRemoved` 只做 `attached.delete(tabId)`（L541），不调 `chrome.debugger.detach`——关闭标签时 Chrome 自动 detach [Chrome API 语义]。

### 8.3 `onEvent`：CDP 事件回传（L510–L519）

```js
chrome.debugger.onEvent.addListener((source, method, params) => {
  if (source.tabId === undefined) return;
  event('cdp', {
    tabId: source.tabId,
    ...(source.sessionId ? { sessionId: source.sessionId } : {}),
    method,
    params: params ?? {},
  });
});
```

- **所有附加标签的 CDP 事件**无条件转发（只要 `connected`，见 `event()`）；
- **不过滤事件来源是否共享**：理论上若某标签曾 attach 后被移出组但 detach 失败，其事件仍会回传 [源码事实]；正常路径由 `tabs.onUpdated` 的 groupId 变化检测（L531–L536）触发 detach；
- `sessionId` 只在存在时携带，支持 frame/worker 事件；
- 输出形态：`{type:'event', event:'cdp', tabId, sessionId?, method, params}`。

**这就是 BaoCode 获取页面变化、网络请求、DOM 变更等实时信息的通道**：它先通过 `subscribe`/`cdp` 打开 `Network.enable`、`Runtime.enable`、`Page.enable` 等域（具体由 Dart 侧决定 [推断]），然后被动接收这里转发的事件。

### 8.4 `onDetach`（L521–L525）

```js
chrome.debugger.onDetach.addListener((source, reason) => {
  if (source.tabId === undefined) return;
  attached.delete(source.tabId);
  event('detached', { tabId: source.tabId, reason });
});
```

- 处理**外部原因**的 detach（用户关闭 DevTools、页面导航导致目标失效、浏览器策略）；
- `reason` 原样回传（Chrome 给出 `canceled_by_user` / `target_closed` 等字符串）；
- 这是 BaoCode 重新 attach 或降级处理的信号。

### 8.5 关于「具体发送了哪些 CDP 命令」的严格回答

**源码事实**：`background.js` 全文只有一处 `chrome.debugger.sendCommand`（L190），其方法名来自 `params.method`，参数来自 `params.params`。因此：

- **扩展没有硬编码任何 CDP 命令**；
- 不会主动开启任何 CDP 域；
- 不会主动取 DOM、截图或执行 JS；
- `Target.setAutoAttach` **不在源码里**（只在 L185–L186 注释中被提及为客户端应做的事）；
- 「用 CDP 读 DOM / 截图 / 执行 JS / 监听网络」是**BaoCode Dart 侧的责任**，本扩展仅提供通道。

**合理推断（需核对 Dart 源码）**：基于产品描述「打开、阅读、点击和输入」（`_locales/*/messages.json`）以及扩展暴露的通用 CDP 通道，Dart 侧大概率使用如下命令族：

| 用途 | 可能的 CDP 命令 | 证据等级 |
|---|---|---|
| 读取 DOM / 文本 | `Runtime.evaluate`、`DOM.getDocument`、`DOM.getOuterHTML` | 推断（产品描述 + CDP 常规做法） |
| 截图 | `Page.captureScreenshot`、`CaptureScreenshot` | 推断 |
| 点击 / 输入 | `Input.dispatchMouseEvent`、`Input.dispatchKeyEvent`、`Input.insertText` | 推断 |
| 导航 | `Page.navigate` | 推断 |
| 网络记录 | `Network.enable` + `Network.requestWillBeSent` 等事件 | 推断 |
| frame/worker 会话 | `Target.setAutoAttach`（`flatten:true`） | 源码注释明确提及，但调用方是对端 |

**必须强调**：上表不是从源码读出的，不能当作已验证事实写入依赖文档。

---

## 9. 标签生命周期事件（L527–L545）

### 9.1 `tabs.onUpdated`（L529–L538）

```js
chrome.tabs.onUpdated.addListener(async (tabId, change, tab) => {
  if (!('url' in change || 'title' in change || 'status' in change || 'groupId' in change)) return;
  if ('groupId' in change && !(await isShared(tab))) {
    await detach(tabId);
    event('unshared', { tabId });
    return;
  }
  if (await isShared(tab)) event('tab', { tab: describe(tab) });
});
```

- 只关心四类变化：`url`、`title`、`status`、`groupId`。忽略 `favIconUrl`、`pinned`、`audible` 等噪声；
- **`groupId` 变化是撤销授权的触发点**：标签被移出 BaoCode 组时立刻 `detach()`（终止调试），并发 `unshared` 事件；
- 否则若仍共享，发 `tab` 事件带裁剪后的描述；
- 注意它**不检查 `connected`**——但 `event()` 内部会丢弃，因此副作用（detach）在无消费者时仍会发生，这是期望行为（撤销授权应立即生效）。

### 9.2 `tabs.onRemoved`（L540–L545）

```js
chrome.tabs.onRemoved.addListener((tabId) => {
  attached.delete(tabId);
  setTimeout(() => shared.delete(tabId), 0);
  event('closed', { tabId });
});
```

- `attached.delete`：清理调试状态；
- `setTimeout(..., 0)`：**刻意延后清理 `shared` 缓存**，注释 L542 说明「After the subscribed events' listeners have looked」——因为 L343 注册的 `tabs.onRemoved` 监听器是 async，需要 `shared.has()` 判断该标签是否曾共享；若同步清掉，`concerns()` 会失效（`chrome.tabs.get` 对已关闭标签也会失败），导致关闭事件漏报。用宏任务队列保证顺序，这是很细致的竞态处理。
- `event('closed', {tabId})`：不管是否共享都发（但 `event()` 内部按 `connected` 门禁；**没有按共享门禁**）。因此 BaoCode 可能收到用户自己标签的 `closed` 事件，只有 tabId、无 URL，信息量很小 [源码事实]。

---

## 10. 保活与启动（L547–L556）

```js
chrome.action.setBadgeText({ text: '!' });                       // L550
chrome.action.setBadgeBackgroundColor({ color: '#c0392b' });    // L551
chrome.runtime.onStartup.addListener(connect);                  // L552
chrome.runtime.onInstalled.addListener(connect);                // L553
chrome.alarms.create('connect', { periodInMinutes: 1 });        // L554
chrome.alarms.onAlarm.addListener(connect);                     // L555
connect();                                                      // L556
```

逐行解读：

- **L550–L551**：冷启动徽标初值，让用户在 SW 还没跑 `showState()` 前就看到 `!`；
- **L552 `onStartup`**：浏览器配置文件启动时触发；
- **L553 `onInstalled`**：安装/更新/Chrome 更新后触发；
- **L554 `alarms.create('connect', {periodInMinutes:1})`**：**每分钟**触发一次 `connect`。这是 MV3 SW 保活的核心：alarm 会**唤醒**被回收的 SW，然后 `connect()` 建立/复用 native 端口。注意注释 L547–L548 说「the host waits for it, which keeps this worker running」——原生宿主会**阻塞等待** 扩展的连接，这个挂起的连接本身又让 SW 保持存活，形成互保；
- **L555 `onAlarm`**：所有 alarm 都调用 `connect()`。源码没有检查 `alarm.name === 'connect'`，因为目前只有一个 alarm；若将来新增 alarm，会误触发 connect（幂等，无害）；
- **L556 立即 `connect()`**：脚本每次被加载（包括 SW 被回收后重启）都尝试连接。

**没有的东西**（对任务中「重连/心跳」问题的明确回答）：

- **没有 ping/pong 心跳消息**：协议里没有 `ping`、`heartbeat`、`keepalive` 类型的消息；
- **没有指数退避**：失败后固定 1 分钟由 alarm 重试；
- **`connect()` 在 port 非空时直接返回**，因此 alarm 不会重建已经存在但可能僵死的 port；真正的重连依赖 `onDisconnect` 把 port 置 null；
- **没有超时检测**：如果 native 侧进程卡死但不关闭管道，`connected` 会一直为 true 而没有心跳探测 [推断的风险]；
- **没有连接重试次数上限或告警**：完全静默。

`alarms` 的价值可归纳为两点：**（1）把 MV3 SW 从回收中周期性唤醒；（2）在宿主/ BaoCode 重启后最多 1 分钟内自动恢复连接。**

---

## 11. 完整消息协议表

### 11.1 扩展 → BaoCode（outbound）

| 消息 | 触发点 | 字段 | 门禁 | 说明 |
|---|---|---|---|---|
| `hello` | `setConnected(true)`，L69 | `{type:'hello', protocol:1, capabilities:[...], browser, engine, version, fileAccess}` | 无（构造前有 `connected` 复查 L82） | 只在 `false→true` 时发一次 |
| `event` 通用 | `event(name, fields)`，L146 | `{type:'event', event:<name>, ...fields}` | `connected === true` | 所有事件的统一信封 |
| `event: 'chrome'` | L348 | `{type:'event', event:'chrome', name, args}` | `connected` + `subscribed.has(name)` + `concerns()` + `within()` | 14 种浏览器事件 |
| `event: 'cdp'` | L512 | `{type:'event', event:'cdp', tabId, sessionId?, method, params}` | `connected` + `source.tabId !== undefined` | CDP 事件透明转发 |
| `event: 'tab'` | L382 / L537 | `{type:'event', event:'tab', tab:{tabId,windowId,title,url,active,loading}}` | `connected`（内部） | 共享标签创建/更新 |
| `event: 'watchDone'` | L476 | `{type:'event', event:'watchDone', tabId}` | `connected`（内部） | 用户点击按钮结束录制 |
| `event: 'detached'` | L524 | `{type:'event', event:'detached', tabId, reason}` | `connected`（内部） | CDP 连接被外部断开 |
| `event: 'unshared'` | L534 | `{type:'event', event:'unshared', tabId}` | `connected`（内部） | 标签被移出共享组 |
| `event: 'closed'` | L544 | `{type:'event', event:'closed', tabId}` | `connected`（内部） | 标签关闭 |
| 响应（成功） | L157 | `{id, result:<值或null>}` | 无 | `undefined` 规范化为 `null` |
| 响应（失败） | L159 | `{id, error:<字符串>}` | 无 | 只保留 message，丢 stack/code |

### 11.2 BaoCode → 扩展（inbound）

| 消息形态 | 处理位置 | 行为 |
|---|---|---|
| `{type:'bridge', connected:boolean}` | L150–L153 | 切换会话状态；不产生响应 |
| `{id, method, params?}` | L154–L160 | 调 `handle()` 并回 `{id,result}` / `{id,error}` |
| 无 `id` 且非 bridge | L154 | 静默丢弃 |

### 11.3 命令 → 参数 → CDP/Chrome 调用 → 返回 总表

| 命令名 | 参数 | 内部校验 | Chrome / CDP 调用 | 返回 |
|---|---|---|---|---|
| `tabs.list` | — | 无（只列共享） | `groups()` → `tabs.query({groupId})` 每组 | `describe()` 后的共享标签数组 |
| `tabs.create` | `url?`, `active?`(默认 true) | 创建后自动 share | `createTab()` → `windows.create` 或 `tabs.create` → `tabs.group`/`tabGroups.update` → `tabs.get` | `describe(tab)` |
| `tabs.close` | `tabId` | `sharedTab(tabId)` | `tabs.remove(tabId)` | `null` |
| `tabs.activate` | `tabId` | `sharedTab(tabId)` | `tabs.update({active:true})` + `windows.update({focused:true})` | `null` |
| `cdp` | `tabId`, `method`, `params?`, `sessionId?` | `sharedTab(tabId)` + `attach()` | **`debugger.sendCommand({tabId,sessionId?}, method, params??{})`** | CDP 命令原始 result |
| `call` | `api`(字符串), `args`(数组) | `APIS` 白名单 + 一层方法名 + 非 `on*` + `guard()` | `chrome[space][name].apply(chrome[space], args)`，特判 `tabs.create`/`windows.create` | `within(result)`；两个特例返回裁剪/完整对象 |
| `subscribe` | `events?`(字符串数组) | `EVENTS` 白名单过滤 | 无（只改 `subscribed` Set） | 实际订阅的事件名数组 |
| `configure` | 任意对象 | 无字段白名单 | 无 | 合并后的 `config` 对象 |
| `detach` | `tabId` | 仅 `attached.delete()` | `debugger.detach({tabId})`（若曾 attach） | `null` |
| `watch` | `tabId?`（null 表示停） | 无 | 无（只改 `watching` + `showState()`） | `null` |

### 11.4 `call` 可调用方法清单（按 `guard()` 规则推导）

`call(api, args)` 理论上是 `chrome.tabs.*`、`chrome.windows.*`、`chrome.tabGroups.*` 的所有方法，但受以下条件约束：

- `api` 必须恰好 `space.name` 两段；
- `name` 不能以 `on` 开头；
- tabs 类方法除 `query`/`create`/`getCurrent` 外，必须能从 args 提取出共享 tabId；
- tabGroups 类方法带数字 groupId 时，组标题必须为 `BaoCode`；
- windows 类方法带数字 windowId 时，窗口须含共享标签；`windows.remove` 要求窗口内**全部**标签共享。

常见可用示例：`tabs.query`（结果过滤）、`tabs.get`、`tabs.update`、`tabs.move`、`tabs.group`、`tabs.ungroup`、`tabs.reload`、`tabs.duplicate`、`windows.get`、`windows.getAll`、`windows.create`、`windows.update`、`tabGroups.query`、`tabGroups.get`、`tabGroups.update`、`tabGroups.move`。

### 11.5 错误文本全集（可用于客户端匹配）

| 错误字符串 | 位置 | 含义 |
|---|---|---|
| `Unknown method ${method}` | L213 | 方法名不在 10 个之内 |
| `Not a method BaoCode may call: ${api}` | L241 | `call` 的命名空间/形态/事件名校验失败 |
| `args is a list` | L243 | `call` 的 `args` 不是数组 |
| `Tab ${tabId} is not shared with BaoCode.` | L424 | 标签不在共享组 |
| `Window ${windowId} has no tab shared with BaoCode.` | L311 | 窗口无共享标签 |
| `Group ${groupId} is not BaoCode's.` | L317 | 组标题不是 `BaoCode` |
| `tabs.${name} needs a shared tab` | L273 | tabs 方法缺少可识别的共享 tabId |
| Chrome 原生错误（如 `No tab with id`、`No current window`、`already attached`） | 各处 | 由 `String(error.message)` 透传 |

**协议设计评价 [分析]**：错误全部是字符串，没有结构化 code，客户端只能做脆弱的文本匹配——扩展自己对 Chrome 错误消息也做了文本匹配（L396、L496）。这是最简单但最脆弱的方案。go_seo 若实现同类桥，建议用 `{id, error:{code,message}}` 结构化错误（同时保持字符串兼容）。

---

## 12. 架构图（文字版）

### 12.1 端到端五层链路

```
┌──────────────────────────────────────────────────────────────────────────┐
│ ① BaoCode 编辑器 / Agent（Dart，lib/browser/browser_bridge.dart）        │
│    - 构造 {id, method, params} 请求                                       │
│    - 消费 {id,result} / {id,error} 与 {type:'event',...}                   │
│    - 决定具体 CDP 命令（Runtime.evaluate / Page.captureScreenshot / ...） │
│    - 维护 frame/worker 会话树（Target.setAutoAttach, flatten）             │
│    - 实现录制逻辑（订阅 chrome 事件 + CDP 事件）                          │
└───────────────────────────┬──────────────────────────────────────────────┘
                            │ 本地 IPC（实现不在 ZIP 内；宿主为 host.c）
                            ▼
┌──────────────────────────────────────────────────────────────────────────┐
│ ② Native Messaging Host（dev.baocode.browser，macOS host.c）              │
│    - Chrome 按 ID 从注册表找到并启动可执行文件                             │
│    - 在 stdin/stdout 上按 Chrome native messaging 帧格式收发 JSON         │
│    - 转发 extension ⇄ BaoCode；断开时回报 {type:'bridge', connected:false}│
│    - 注释 L547–L548 暗示宿主会"等待"扩展，形成互保                        │
└───────────────────────────┬──────────────────────────────────────────────┘
                            │ chrome.runtime.connectNative（port）
                            │ JSON 消息（无 content script、无 HTTP）
                            ▼
┌──────────────────────────────────────────────────────────────────────────┐
│ ③ Chrome MV3 Service Worker（background.js，557 行，本分析对象）          │
│                                                                          │
│   连接层：connect / setConnected / hello / send / event / received         │
│   分发层：handle（10 个方法）                                              │
│   界线层：sharedTab / isShared / sharedTabs / groups / share               │
│   透传层：call / guard / within（tabs/windows/tabGroups）                  │
│   事件层：EVENTS 14 项 + concerns + followOpeners                         │
│   CDP 层：attach / detach / onEvent / onDetach                            │
│   保活层：alarms(1min) + onStartup + onInstalled + 工具栏按钮              │
└──────────┬──────────────────────────────────────────┬────────────────────┘
           │ chrome.tabs/windows/tabGroups API        │ chrome.debugger
           │ （call / 专用方法）                       │ （attach + sendCommand）
           ▼                                          ▼
┌──────────────────────────────┐        ┌──────────────────────────────────┐
│ ④ Chrome 浏览器 API          │        │ ⑤ CDP（Chrome DevTools Protocol）│
│   - 标签组 "BaoCode"（黄色）  │        │   - 目标：共享标签的页面主目标    │
│   - 工具栏按钮（REC/!/空）    │        │   - 子会话：iframe frame / worker │
│   - 14 种浏览器事件           │        │   - 事件：onEvent → BaoCode       │
└──────────────┬───────────────┘        └──────────────┬───────────────────┘
               │                                       │
               ▼                                       ▼
        ┌──────────────────────────────────────────────────────┐
        │ ⑥ 用户当前标签页（网页）                              │
        │   - 无注入脚本，网页完全不知道扩展存在                 │
        │   - 所有 DOM 读取/点击/输入由 CDP 从外部完成           │
        │   - 用户可见：黄色标签组、工具栏徽标、Chrome 调试提示  │
        └──────────────────────────────────────────────────────┘
```

### 12.2 一次典型交互的时序（以「读取当前页面标题和正文」为例）

```
用户点击工具栏按钮 → 标签加入黄色 "BaoCode" 组（share()）
BaoCode → host → ext : {id:1, method:'cdp', params:{tabId:42, method:'Runtime.enable'}}
ext : sharedTab(42) ✓ → attach(42) → debugger.sendCommand(...) → {id:1,result:{}}
BaoCode → ext : {id:2, method:'cdp', params:{tabId:42, method:'Runtime.evaluate',
                 params:{expression:'document.title',returnByValue:true}}}
ext : sendCommand → {id:2, result:{result:{type:'string',value:'...'}}}
网页发生 DOM 变化（若 Dart 侧已开 Mutation 观察或相关域）→ debugger.onEvent → ext
ext → host → BaoCode : {type:'event', event:'cdp', tabId:42, method:'...', params:{...}}
用户点击工具栏按钮取消共享 → ungroup + detach → ext 发 unshared（若仍连着）
```

### 12.3 信任边界示意

```
        用户显式动作                     浏览器强制提示
   ┌──────────────────┐            ┌──────────────────────┐
   │ 把标签放进黄色组  │            │ 首次 attach 的调试提示│
   │ 或点工具栏按钮    │            │ （用户可拒绝/关闭）  │
   └────────┬─────────┘            └──────────┬───────────┘
            │                                 │
            ▼                                 ▼
   ┌──────────────────────────────────────────────────────┐
   │ sharedTab() 闸门 + guard() 入口校验 + within() 出口过滤│
   └────────────────────────┬─────────────────────────────┘
                            ▼
                  CDP 命令（无白名单限制）
```

**结论**：边界建立在「选择目标」上，而不是「限制操作」上。一旦标签被共享且 attach 成功，CDP 命令本身不受任何限制——这是能力强大但风险集中的设计。

---

## 13. 对照 go_seo：可借鉴、不适用、最小可用版本

### 13.1 go_seo 现状（已核实的相关代码位置）

为了让对照落地，我核查了项目内的相关实现：

| 位置 | 现状 |
|---|---|
| `/home/sky/project/go/go_seo/internal/crawl/render.go` | 已定义 `Renderer` 接口（`RenderPage(ctx, RenderRequest) (RenderOutput, error)`）与 `SetBrowserRenderer()` 注入点；默认实现**不内嵌浏览器**，未注入时返回 `dependency_missing`。已有 `Render`（原始 HTML vs 渲染后 DOM 的 `RenderDiff` 证据）与 `DocumentSnapshot` 指纹体系 |
| `/home/sky/project/go/go_seo/internal/crawl/fetch.go` | HTTP 抓取（含 UA/robots/SSRF 检查），是 raw DOM 的来源 |
| `/home/sky/project/go/go_seo/internal/extensions/extensions.go` | npm provider-sdk v1 的独立 JS worker 宿主，有精确版本 + SRI + 路径越界防护；说明项目对「外部代码执行」已有严格安全范式 |
| `/home/sky/project/go/go_seo/docs/01-product-spec.md` L56 | 明确「暂不做……浏览器扩展复制」 |
| `/home/sky/project/go/go_seo/docs/02-capability-matrix.md` L209 | 「JS 渲染 | Chromium/受控 CDP | robots、并发、取消、动态内容、版本诊断 | T04」——即能力矩阵里 CDP 定位为**受控渲染器**，不是通用浏览器自动化 |
| `/home/sky/project/go/go_seo/README.md` | 桌面基座为 MyGo（Go + mygo v0.10.0），CLI + MCP stdio + 本地 DB |

**关键差异**：BaoCode 是「Agent 要操作用户正在看的网页」；go_seo 是「SEO 工具要获取页面的渲染后 DOM 做证据」。两者的**目标函数不同**：前者要交互与实时性，后者要可复现、可审计、可并发。这决定了大量设计不可直接照搬。

### 13.2 可直接借鉴的设计（按优先级）

| # | 设计 | 源码位置 | 对 go_seo 的适用性 |
|---:|---|---|---|
| 1 | **薄桥 + 透明透传**：桥层不定义页面语义，语义在 Agent/Dart 侧 | L10–L17、L190 | 高。go_seo 的 `Renderer` 接口已经是这个形态；可把 CDP 适配器做成独立实现，不污染 crawl 主链 |
| 2 | **能力协商**：`hello` 上报 `protocol` + `capabilities` + 引擎/版本/fileAccess | L72–L92 | 高。若 go_seo 做桌面 ↔ 渲染器 IPC，应第一时间交换版本与能力，避免旧客户端误用新命令 |
| 3 | **覆盖式 subscribe + 实际回执** | L194–L200 | 高。比增量订阅和静默失败都更容易调试；go_seo 的事件流（若加）应照搬 |
| 4 | **断连即清空会话态**（watching/config/subscribed） | L58–L70 | 高。防止下一个会话继承上一个的授权与订阅 |
| 5 | **入口校验 + 出口过滤双向护栏**（`guard()` + `within()`） | L257–L306 | 中高。go_seo 若允许 Agent 调浏览器 API（例如抓取时开新标签），应有同构的双向过滤 |
| 6 | **`shared` Set 延后清理（setTimeout 0）解决事件竞态** | L540–L545 | 中。Go 里对应做法：在事件处理完成后再删缓存，或用带代际的 map |
| 7 | **逐行日志/注释说明「为什么」而非「做什么」** | 全文 | 高。源码注释几乎都在解释设计取舍（如 L73–L77 的 activeTab 技巧、L276 的 windows.remove 理由），是可学习的工程习惯 |
| 8 | **UA-CH 识别真实内核版本** | L96–L105 | 中。go_seo 的「版本诊断」能力矩阵项可直接采用此方案 |
| 9 | **fileAccess 显式上报而不是默默假设** | L78/L90 | 高。go_seo 若支持本地 HTML 文件渲染，应显式探测并在证据中标注能力 |

### 13.3 不适用或需谨慎的设计

| # | BaoCode 设计 | 为什么不适合 go_seo |
|---:|---|---|
| 1 | **标签组作为授权边界** | go_seo 是后台工具，没有「用户当前标签页」概念；用 Chrome 标签组做访问控制需要用户手工分组，与 SEO 批量抓取的自动化目标冲突 |
| 2 | **依赖用户点击按钮授权每个标签** | SEO 抓取是批量、无人值守的；不能每页都弹确认 |
| 3 | **CDP 命令完全无白名单** | go_seo 的证据链要求可复现、最小权限。允许任意 `Runtime.evaluate` 会引入页面脚本副作用、SSRF/本地文件读取等风险 [推断]；应限制为只读域与只读命令 |
| 4 | **MV3 Service Worker 架构** | go_seo 是常驻 Go 进程（CLI / service / desktop），不需要靠 alarms 保活；直接持有 CDP 连接更简单 |
| 5 | **事件尽力而为、断连即丢** | SEO 证据要求完整；丢失的网络事件会导致报告不可复现。go_seo 应做持久化/重放或显式失败 |
| 6 | **文本错误信息 + 文本匹配错误类型** | Go 侧应定义结构化错误（如 `CodeDependencyMissing`、`CodeRenderFailed`），项目已有此范式（`render.go`） |
| 7 | **`windows.remove` 之类的桌面向交互 API** | 服务器/CI 场景没有窗口概念 |
| 8 | **`config` 无字段白名单** | go_seo 有契约清单（`docs/reference/contract-manifest.json`）与严格门禁文化，不应接受任意配置键 |

### 13.4 go_seo 最小可用版本（MVU）建议

**目标**：让 `Render()` 在注入适配器后真正产出渲染后 DOM 与 `RenderDiff`，且不破坏现有 `dependency_missing` 语义。

#### 阶段 A：最小命令集（3 条 CDP 命令即可闭环）

基于 `render.go` 的需求（`RenderOutput{HTML, FinalURL}`），最小只需要：

| 步骤 | CDP 命令 | 用途 | 必需性 |
|---|---|---|---|
| 1 | `Page.enable`（可选） | 开页面域以接收事件 | 可选 |
| 2 | `Page.navigate` | 导航到 `RenderRequest.URL` | 必需（若复用已打开页） |
| 3 | 等待 `Page.loadEventFired` 或轮询 `document.readyState` | 确定渲染完成时机 | 必需 |
| 4 | `Runtime.evaluate` with `{expression:"document.documentElement.outerHTML", returnByValue:true}` | 取渲染后 DOM | 必需 |
| 5 | `Page.getNavigationHistory` 或 `Runtime.evaluate("location.href")` | 得到 `FinalURL` | 必需（`RenderDiff` 需要） |

**不需要**的命令：`Target.setAutoAttach`（除非要处理 iframe/worker，SEO 首版可不要）、`Network.*`（首版证据来自 HTML）、`Input.*`（无交互）、`Page.captureScreenshot`（`RenderDiff` 是 DOM 快照对比，不是视觉对比）。

#### 阶段 B：Go 侧接口落地位置

最小改动应是**新增一个实现 `crawl.Renderer` 的文件**，而不是改 `render.go` 主链：

```
/home/sky/project/go/go_seo/internal/crawl/render_cdp.go   （新增，实现 Renderer）
```

要点：

1. `RenderPage(ctx, req)` 内部：启动/复用 Chromium → 建立 CDP WebSocket → 发上述命令 → 组装 `RenderOutput`；
2. 全程尊重 `ctx`（取消必须关闭会话），对应能力矩阵中的「取消」要求；
3. 并发与超时：每个页面独立 target/session，避免共享页面互相污染；
4. 错误映射到现有 `Error` code：`CodeRenderFailed` / `CodeDependencyMissing`（已有，见 `render.go` 的 `Render()`）；
5. 通过 `SetBrowserRenderer()` 注入，默认仍为 nil → 现有测试与契约不受影响。

#### 阶段 C：若未来要做「BaoCode 式用户协同浏览」才需要的扩展侧命令

只有在产品明确要求「Agent 操作用户当前标签」时，才需要实现 BaoCode 的完整命令集：

```
tabs.list / tabs.create / tabs.close / tabs.activate
cdp（透明转发）+ detach + watch
call / subscribe / configure
```

此时应优先照搬：共享边界模型、`guard()`/`within()`、能力协商、断连清态；并改进：结构化错误、CDP 命令白名单、事件持久化。

#### 阶段 D：验证标准（按全局规则 6 的目标驱动）

| 步骤 | 验证 |
|---|---|
| A. 新增 `render_cdp_test.go`，用 fake CDP server 返回固定 HTML | 单测通过，`RenderOutput.HTML/FinalURL` 正确 |
| B. 未注入渲染器时调 `Render()` | 仍返回 `CodeDependencyMissing`（不回归） |
| C. 注入 fake 后调 `Render()`，`RenderDiff.Changed` 非空 | 证明 raw vs rendered 证据链闭环 |
| D. 取消 context | 连接关闭、无 goroutine 泄漏（`go test -race`） |
| E. 契约测试 | `bash scripts/check-all.sh` 与严格全量门禁仍通过 |

**注意**：本任务只要求分析文档，**未实现任何代码**，以上为建议路线而非已实施改动。

---

## 14. 限制、风险与边界

### 14.1 MV3 Service Worker 生命周期限制

| 限制 | 源码表现 | 后果 |
|---|---|---|
| SW 非持久，空闲即回收 | 整个设计靠 L552–L556 的 alarm/onStartup/onInstalled/立即 connect 唤醒 | 回收后 `attached`、`watching`、`config`、`subscribed` 全部丢失 |
| attach 状态在 Chrome 侧残留但扩展侧丢失 | L494–L497 文本匹配 `already attached` 兜底 | 依赖错误文本，Chrome 本地化可能失效 |
| 事件不会在 SW 死亡期间缓存 | `event()` 内 `connected` 门禁，无队列 | 断连/回收期间事件永久丢失 |
| 每分钟 alarm 精度 | L554 `periodInMinutes:1` | 连接恢复最坏延迟约 1 分钟 |
| 单一 alarm 无命名检查 | L555 任意 alarm 都 connect | 目前无害，扩展性差 |
| 无心跳探测 | 全文无 ping/pong | 宿主僵死但管道未关时无法察觉 [推断] |
| 大量跨进程消息 | 每个 CDP 事件都 `postMessage` 到 native | 高频事件（如 Network）可能有性能/大小瓶颈 [推断] |

### 14.2 debugger attach 的用户授权提示

- `chrome.debugger.attach()` 由 Chrome **强制显示调试提示/确认**，扩展无法静默附着 [Chrome API 语义]；
- 用户可随时通过提示条关闭调试 → 触发 `onDetach` → BaoCode 收到 `detached`；
- 首次对某标签 `cdp` 调用才有提示（L491 幂等），但 SW 重启后第一次调用会再次尝试 attach（虽然 Chrome 可能仍保持 attach 状态，被 `already attached` 分支吞掉）；
- **`debugger` 权限本身在扩展安装时就是高权限声明**，商店审核与用户信任成本高；
- 注意：Chrome 自 某些版本起对 debugger 附加有更严格的提示，源码没有处理用户拒绝 attach 的特殊 UX（只是把错误回传）。

### 14.3 权限范围与信息暴露

| 项 | 结论 |
|---|---|
| 域名白名单 | **没有**。源码没有任何 host/域名判断。访问什么网页完全由「标签是否在共享组」决定，而组的成员由用户点击按钮或拖放决定 |
| URL scheme 限制 | 没有代码层限制；`file://` 取决于 Chrome 的 "Allow access to file URLs" 开关（L78 探测，默认关） |
| 只读性 | **不是只读**。CDP 透传允许 `Input.*` 点击/输入、`Page.navigate` 导航、`Runtime.evaluate` 执行任意 JS——「打开、阅读、点击和输入」正是产品描述（语言包） |
| 网页侧可见性 | 无 content script，网页无法通过 DOM 感知扩展；但 Chrome 会显示「正在被调试」的提示条，用户可见 |
| 用户数据访问 | 不能读 cookie（无 `cookies` 权限）、不能读历史、不能跨未共享标签、不能读未共享组；但 `windows.*` 事件全放行，`call('windows.get',[...])` 可拿到窗口元数据（出口会过滤 tabs） |
| 信息暴露差异 | `tabs.list` 返回裁剪后的 6 字段；`call('tabs.query')` 经 `within()` 返回**原始 Tab 对象**（含 favIconUrl、groupId、incognito 等），二者信息量不同 [源码事实] |
| `call('windows.create')` 出口 | 直接返回 `windows.get(populate:true)`，**绕过 `within()`**（L252），理论上可含非共享 tab（低风险）[源码事实] |
| `detach` / `watch` 无共享校验 | 可对任意 tabId 调用，但因不接触网页内容、且 detach 只作用于本扩展 attach 过的 tab，风险有限 [源码事实] |
| `configure` 无 schema | 可写入任意键，但只有 `followOpeners` 被读取 |

### 14.4 协议层面的局限

1. **无请求超时/取消**：`received()` 里 `await handle(...)` 没有超时，若某个 Chrome API 永不 resolve，响应永不回来，且 SW 可能被回收；
2. **并发无排序**：多个 `received` 并发执行，`subscribe`/`configure` 这类覆盖式操作可能竞态；
3. **错误无结构**：只有 message 字符串；
4. **响应大小无限制**：`Page.captureScreenshot` 的 base64 可能很大，native messaging 有单条消息大小上限（Chrome 文档层面 [推断]），源码无分片；
5. **事件无序号/无重放**：无法检测丢事件；
6. **`hello` 只发一次**：对端若错过 hello（在 `connected:true` 之前 postMessage），没有重新请求机制；
7. **文本匹配 Chrome 错误**：`No current window`、`already attached` 两处依赖英文错误文本。

### 14.5 安全模型总结（给 go_seo 的取舍提示）

BaoCode 的安全模型可概括为三句话：

1. **默认拒绝**：未共享的标签一律 `sharedTab()` 抛错；未订阅的事件一律不发；未白名单的 `call` 一律拒绝；
2. **用户显式授权 + 浏览器二次确认**：工具栏按钮/标签组是用户动作，debugger attach 是浏览器动作；
3. **一旦授权，能力不受限**：CDP 完全透传，没有命令白名单，也没有对「读 / 写 / 执行」分级。

对 go_seo 而言，第 1、2 点值得学习；第 3 点在 SEO 工具场景应**反向收紧**：只开放渲染证据所需的最小命令集，并对 `Runtime.evaluate` 的表达式做固定模板化（例如只允许 `document.documentElement.outerHTML`、`location.href`、`document.readyState`），而不是开放任意表达式。

---

## 15. 关键发现速查（供汇报）

1. **源码极薄**：557 行、零依赖、零 content script；全部逻辑在 `background.js`。
2. **扩展不执行任何 CDP 命令**：唯一 `sendCommand` 在 L190，`method`/`params` 全由 native 侧提供。具体 DOM/截图/JS 命令**不在扩展里**。
3. **六权限各司其职**：`activeTab` 只为让 file:// 开关可见；`alarms` 只为每分钟唤醒保活与重连。
4. **共享边界 = 标签组标题精确等于 `BaoCode`**；`sharedTab()` 是 `cdp`/关闭/激活/`call` 的统一闸门。
5. **用户授权两道**：用户把标签放进黄色组或点按钮；Chrome 自身在 debugger attach 时提示。
6. **无域名白名单、非只读**：CDP 透传意味着任意 JS 执行与输入模拟；安全完全依赖「选哪个标签」。
7. **协议**：`{id,method,params}` → `{id,result}` / `{id,error:string}`；事件统一 `{type:'event',event,name...}`；hello 上报 BRIDGE=1 + 4 项 capabilities。
8. **10 个方法**：`tabs.list/create/close/activate`、`cdp`、`call`、`subscribe`、`configure`、`detach`、`watch`。
9. **14 种可订阅浏览器事件**；`followOpeners` 让 agent 点开的新标签自动共享。
10. **MV3 生命周期是核心约束**：内存态随 SW 回收丢失；靠 alarm、错误文本匹配、事件尽力而为来适应。
11. **对 go_seo**：可直接借鉴薄桥/能力协商/双向过滤/断连清态；不适用标签组授权与无限制 CDP；最小可用只需 `Page.navigate` + `Runtime.evaluate` + `FinalURL` 获取，落到 `internal/crawl/render_cdp.go` 实现现有 `Renderer` 接口。
12. **本报告未修改任何用户文件、未提交 git**。

---

*文档结束。分析基于 `/tmp/baocode-ext/` 解压源码与 `/home/sky/project/go/go_seo/` 现有实现；所有推断均已显式标注，未把推断当作源码事实。*
