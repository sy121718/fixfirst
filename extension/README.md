# MyGo SEO Browser Bridge（Chrome MV3 扩展）

把**用户主动共享的标签页**只读地桥接给本机 MyGo SEO 工作台。扩展本身很薄：它不读 DOM、不截图、不执行 JS、不注入网页；页面数据由桌面侧通过受白名单约束的 CDP 命令按需读取。所有数据留在本机，不走公网。

## 一、安装

前置条件：Chrome / Chromium 125+，且已安装 MyGo SEO 桌面端及其 native messaging host（host 由桌面端安装器安装，可执行文件随桌面端分发）。

1. 打开 `chrome://extensions`，开启右上角「开发者模式」。
2. 点「加载已解压的扩展程序」，选择本目录（`extension/`）。
3. 在扩展卡片上复制扩展 ID（形如 32 位小写字母串）。
4. 确认桌面端已写入 host manifest：文件名 `com.mygo_seo.browser.json`，其中 `name` 为 `com.mygo_seo.browser`、`type` 为 `stdio`，`allowed_origins` 只含本扩展的 `chrome-extension://<扩展ID>/`。**host manifest 固定唯一扩展 ID，其他扩展无法连接。** 若桌面端安装器尚未提供自动写入，请按桌面端文档的 host 安装章节手动放置后重启浏览器。
5. 工具栏出现 MyGo SEO 图标。未连接时徽标显示 `!`，已连接时徽标清空；把鼠标悬停在图标上可看状态。

> 扩展是"半边桥"：没有桌面端/host 时它几乎不做任何事，工具栏按钮只提示"应用未运行"。

## 二、共享标签

两种方式，效果相同，只有被共享的标签可被桌面侧读取：

- **标签组**：在 Chrome 中新建一个标签组并命名为 **`MyGo SEO`**（大小写一致），把要共享的标签拖进去。
- **工具栏按钮**：点 MyGo SEO 图标，把当前标签加入共享组；再点一次把它移出组并立即断开调试。

共享组用黄色标记，便于一眼看出哪些标签处于共享状态。标签被移出共享组、被关闭，或 host 断开时，桌面侧对该页的读取能力立刻撤销。

浏览器内部页（`chrome://`、`about:`）、扩展商店页和 `file://` 本地文件不在只读采集范围内，不能共享；共享组支持多个窗口各有一个同名组。

## 三、权限说明

manifest 只申请六项权限，逐项用途如下：

| 权限 | 用途 |
| --- | --- |
| `nativeMessaging` | 连接本机 host，是唯一出通道；不走网络、不连云端。 |
| `debugger` | 只在共享标签上按需附着，透传只读 CDP 命令；Chrome 会显示"正在被扩展调试"提示条，用户可随时关闭。 |
| `activeTab` | 仅为让 Chrome 在 `chrome://extensions` 显示"允许访问文件 URL"开关；默认关闭，本桥不读取本地文件。 |
| `tabs` | 列举共享标签、裁剪后返回标签描述、订阅标签事件。 |
| `tabGroups` | 识别 `MyGo SEO` 共享组，按组过滤所有访问与事件。 |
| `alarms` | 每分钟唤醒 service worker 并重连 host，不携带任何业务数据。 |

明确**不申请**：`cookies`、`history`、`webRequest`、`downloads`、`identity`、`clipboardRead`、`content_scripts`（无内容脚本、无逐站注入）。

## 四、桥协议

- 扩展与 host 之间使用 Chrome 标准 native messaging 帧：**4 字节小端无符号长度 + UTF-8 JSON**，由 `chrome.runtime.connectNative` / `port.postMessage` 自动封装；host 侧必须按同一格式读写。
- 握手：host 回报 `{"type":"bridge","connected":true}` 后，扩展发一次
  `{"type":"hello","protocol":1,"capabilities":["cdp.session","subscribe","configure","status"],"browser":...,"engine":...,"version":...,"fileAccess":false}`。
  版本不兼容应 fail closed（提示升级扩展），不降级处理。
- 请求：`{"id":17,"method":"cdp","params":{...}}` → `{"id":17,"result":{...}}` 或 `{"id":17,"error":"..."}`（错误为字符串）。
- 事件：`{"type":"event","event":"tab"|"chrome"|"cdp"|"unshared"|"closed"|"detached",...}`；未连接时事件直接丢弃，不缓存、不重放。
- 断连：清空订阅与配置并释放全部调试附着；由 alarm 每分钟重试连接。

### P0 只读方法集

| 方法 | 参数 | 说明 |
| --- | --- | --- |
| `tabs.list` | — | 只返回共享标签的 `tabId/windowId/title/url/active/loading`。 |
| `cdp` | `tabId`, `method`, `params?`, `sessionId?` | 仅透传只读方法：`Runtime.evaluate`、`DOM.getDocument`、`DOM.getOuterHTML`、`Page.getNavigationHistory`、`Page.captureScreenshot`。先做共享校验；`sessionId` 用于 iframe/worker 子会话。 |
| `subscribe` | `events[]` | 覆盖式订阅浏览器事件，按白名单静默过滤并回显实际生效集合。 |
| `configure` | `followOpeners?` | 仅接受布尔 `followOpeners`；P0 默认 `false`，不自动扩大共享范围。 |
| `detach` | `tabId` | 释放调试附着（标签移出共享组时也由扩展主动调用）。 |
| `status` | — | 返回连接状态、协议版本、能力列表、浏览器/引擎、fileAccess、共享标签数、附着数、配置与订阅集合。 |

未列入的方法（含 `call`、`watch`、`tabs.create/close/activate`）一律返回 `Unknown method X`。

## 五、安全边界

1. **共享闸门**：所有 `tabs`/`cdp` 调用先经 `sharedTab()` 实时校验标签属于 `MyGo SEO` 组；非共享标签、浏览器内部页与本地文件一律拒绝。
2. **CDP 方法白名单**：只有五个只读方法可透传；`Input.*`、`Page.navigate`、`Network.getCookies` 等写命令与凭据相关命令在扩展层即被拒绝。
3. **不读凭据**：不读 Cookie、`Authorization`、`Set-Cookie`、localStorage 令牌；不读浏览历史；不绕过登录或验证码。
4. **不注入脚本**：没有 content script；表达式由桌面侧固定白名单生成，不接受任意 JS 注入。截图仅作人工查看的证据附件，不作为 SEO 数值来源。
5. **出口裁剪**：标签描述只保留六个字段；事件参数中的标签对象先裁剪，非共享对象替换为 `null`。
6. **撤销即时**：移出共享组 → `detach` + `unshared` 事件；标签关闭 → 清理附着与缓存；host 断连 → 清空订阅与配置、释放全部附着。

> 用户仍是最终监督者：Chrome 的调试提示条、黄色共享组、工具栏徽标都能随时看出桥在工作；点工具栏按钮或把标签移出组即可随时收回授权。
