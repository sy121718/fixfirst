// FixFirst Browser Bridge 的 MV3 service worker。
//
// 这是只读薄桥：扩展自己不读 DOM、不截图、不执行 JS、不注入网页。它只做三件事——
// 维持到本机 native messaging host 的管道、守住"哪些标签是用户主动共享的"这条线、
// 把 Go 侧发来的只读 CDP 命令投递给 chrome.debugger 并把事件回传。
//
// 帧格式由 Chrome 的 connectNative 负责：port.postMessage 的对象会被 Chrome 封装成
// 4 字节小端长度前缀 + UTF-8 JSON，host 侧必须按同一格式读写。
// 请求 {id, method, params} → {id, result} / {id, error}；事件 {type:'event', event, ...}。

const HOST = 'com.mygo_seo.browser'; // host manifest 中 allowed_origins 固定本扩展 ID
const GROUP = 'FixFirst'; // 用户把标签拖入此组即表示授权
const CDP_PROTOCOL = '1.3'; // chrome.debugger.attach 的 CDP 版本
const BRIDGE = 1; // 应用层协议版本；语义变更时才递增
// 基线之外新增的能力；不声明 call/watch，它们不在 P0 方法集中。
const CAPABILITIES = ['cdp.session', 'subscribe', 'configure', 'status'];
// P0 只允许只读 CDP 方法；截图仅作人工查看的证据，不作取数来源。
const CDP_METHODS = [
  'Runtime.evaluate',
  'DOM.getDocument',
  'DOM.getOuterHTML',
  'Page.getNavigationHistory',
  'Page.captureScreenshot',
];
// 可订阅的浏览器事件（只读）。未列入的一律不接受。
const EVENTS = [
  'tabs.onCreated', 'tabs.onUpdated', 'tabs.onActivated', 'tabs.onMoved',
  'tabs.onRemoved', 'tabs.onReplaced', 'tabs.onAttached', 'tabs.onDetached',
  'tabs.onZoomChange', 'windows.onCreated', 'windows.onRemoved',
  'windows.onFocusChanged', 'windows.onBoundsChanged', 'tabGroups.onUpdated',
];
const DEFAULTS = { followOpeners: false }; // P0 默认不自动扩大共享范围

let port = null;
let connected = false; // 指 Go 侧在席，而不只是 host 进程存在
let fileAccess = false;
let browser = 'Chromium';
let engine = 'Chromium';
const attached = new Set(); // 本扩展 attach 过的 tabId
const shared = new Set(); // 曾共享过的 tabId，供关闭事件识别来源
let config = { ...DEFAULTS };
const subscribed = new Set();

// --- 连接层。

function connect() {
  if (port) return; // 幂等，alarm 与启动事件可重复调用
  try {
    port = chrome.runtime.connectNative(HOST);
  } catch (error) {
    port = null; // host 未安装；由 alarm 每分钟重试
    showState();
    return;
  }
  port.onMessage.addListener(received);
  port.onDisconnect.addListener(() => {
    port = null;
    setConnected(false);
  });
}

function setConnected(value) {
  if (connected === value) return;
  connected = value;
  if (!value) {
    // 对端消失即撤销全部运行时授权状态。
    config = { ...DEFAULTS };
    subscribed.clear();
    // 释放调试附着，避免断连后仍保留页面读取能力。
    for (const tabId of [...attached]) void detach(tabId);
  }
  showState();
  if (value) void hello();
}

async function hello() {
  fileAccess = await chrome.extension.isAllowedFileSchemeAccess().catch(() => false);
  browser = browserName();
  engine = await engineName();
  if (!connected) return; // 异步期间可能已断连
  send({
    type: 'hello',
    protocol: BRIDGE,
    capabilities: CAPABILITIES,
    browser,
    engine,
    version: chrome.runtime.getManifest().version,
    fileAccess,
  });
}

// 用 UA-CH 的完整版本列表识别真实内核，失败则回退到 UA 字符串。
async function engineName() {
  try {
    const { fullVersionList } = await navigator.userAgentData.getHighEntropyValues(['fullVersionList']);
    const chromium = fullVersionList?.find((item) => item.brand === 'Chromium');
    if (chromium?.version) return `Chromium ${chromium.version}`;
  } catch (error) {
    // 不支持 UA-CH 时走下面的回退。
  }
  const version = /(?:Chrome|Chromium)\/([\d.]+)/.exec(navigator.userAgent)?.[1];
  return version ? `Chromium ${version}` : 'Chromium';
}

function browserName() {
  const brands = navigator.userAgentData?.brands ?? [];
  const named = brands.find((item) => !/Not.A.Brand|Chromium/i.test(item.brand));
  return named?.brand ?? brands.find((item) => /Chromium/i.test(item.brand))?.brand ?? 'Chromium';
}

function send(message) {
  if (!port) return;
  try {
    port.postMessage(message); // Chrome 负责 4 字节小端长度前缀的帧封装
  } catch (error) {
    // 发送失败由 onDisconnect 统一处理状态转换。
  }
}

function event(name, fields) {
  if (connected) send({ type: 'event', event: name, ...fields });
}

async function received(message) {
  if (message.type === 'bridge') {
    setConnected(message.connected === true);
    return;
  }
  if (message.id === undefined) return;
  try {
    const result = await handle(message.method, message.params ?? {});
    send({ id: message.id, result: result ?? null });
  } catch (error) {
    send({ id: message.id, error: String(error?.message ?? error) });
  }
}

// --- 方法分发：P0 只读白名单，其余方法一律 unknown。

async function handle(method, params) {
  switch (method) {
    case 'tabs.list':
      return (await sharedTabs()).map(describe);
    case 'cdp': {
      const cdpMethod = params.method;
      if (typeof cdpMethod !== 'string' || !CDP_METHODS.includes(cdpMethod)) {
        throw new Error(`CDP method not allowed: ${cdpMethod}`);
      }
      if (!Number.isInteger(params.tabId)) throw new Error('tabId must be an integer');
      if (params.params !== undefined && (typeof params.params !== 'object' || params.params === null)) {
        throw new Error('cdp params must be an object');
      }
      await sharedTab(params.tabId); // 任何 CDP 调用前的唯一权威闸门
      await attach(params.tabId);
      const target = params.sessionId
        ? { tabId: params.tabId, sessionId: params.sessionId }
        : { tabId: params.tabId };
      return await chrome.debugger.sendCommand(target, cdpMethod, params.params ?? {});
    }
    case 'subscribe': {
      subscribed.clear();
      if (!Array.isArray(params.events)) throw new Error('events must be an array');
      for (const name of params.events) {
        if (EVENTS.includes(name)) subscribed.add(name);
      }
      return [...subscribed]; // 静默过滤，但显式回执实际生效的集合
    }
    case 'configure': {
      const next = { ...DEFAULTS };
      if (params.followOpeners !== undefined) {
        if (typeof params.followOpeners !== 'boolean') throw new Error('followOpeners must be boolean');
        next.followOpeners = params.followOpeners;
      }
      config = next;
      return { ...config };
    }
    case 'detach':
      // 只释放本扩展附着过、且当前仍共享的标签；移出共享组时由扩展自行 detach。
      if (attached.has(params.tabId)) await sharedTab(params.tabId);
      await detach(params.tabId);
      return null;
    case 'status':
      return {
        connected,
        protocol: BRIDGE,
        capabilities: [...CAPABILITIES],
        browser,
        engine,
        version: chrome.runtime.getManifest().version,
        fileAccess,
        sharedTabs: (await sharedTabs()).length,
        attachedTabs: attached.size,
        followOpeners: config.followOpeners,
        subscriptions: [...subscribed],
      };
    default:
      throw new Error(`Unknown method ${method}`);
  }
}

// 只保留描述标签所需的最小字段，避免把 Chrome Tab 的完整信息外送。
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

async function attach(tabId) {
  if (attached.has(tabId)) return;
  try {
    await chrome.debugger.attach({ tabId }, CDP_PROTOCOL);
  } catch (error) {
    // worker 重启后内存集合清空，但 Chrome 侧可能仍保持附着。
    if (!/already attached/i.test(String(error?.message))) throw error;
  }
  attached.add(tabId);
}

async function detach(tabId) {
  if (!attached.delete(tabId)) return; // 只释放自己附着过的
  try {
    await chrome.debugger.detach({ tabId });
  } catch (error) {
    // 标签可能已经关闭。
  }
}

// --- 共享边界。

// 只共享普通网页；浏览器内部页、扩展页与本地文件不属于只读 SEO 采集范围。
function shareable(tab) {
  const url = tab?.url ?? tab?.pendingUrl ?? '';
  return /^https?:\/\//i.test(url);
}

async function groups() {
  try {
    return await chrome.tabGroups.query({ title: GROUP });
  } catch (error) {
    if (/No current window/i.test(String(error?.message))) return [];
    throw error;
  }
}

async function sharedTabs() {
  const tabs = [];
  for (const group of await groups()) {
    const members = await chrome.tabs.query({ groupId: group.id });
    for (const tab of members) {
      if (!shareable(tab)) continue; // 内部页与本地文件不属于只读采集范围
      shared.add(tab.id);
      tabs.push(tab);
    }
  }
  return tabs;
}

async function isShared(tab) {
  if (!tab || !shareable(tab)) return false;
  if (tab.groupId === undefined || tab.groupId < 0) return false;
  try {
    const yes = (await chrome.tabGroups.get(tab.groupId)).title === GROUP;
    if (yes) shared.add(tab.id);
    return yes;
  } catch (error) {
    return false; // 组不存在等异常一律保守拒绝
  }
}

async function sharedTab(tabId) {
  const tab = await chrome.tabs.get(tabId).catch(() => null);
  if (!(await isShared(tab))) throw new Error(`Tab ${tabId} is not shared with FixFirst.`);
  return tab;
}

async function share(tab) {
  if (!shareable(tab)) return;
  const group = (await groups()).find((item) => item.windowId === tab.windowId);
  if (group) {
    await chrome.tabs.group({ tabIds: tab.id, groupId: group.id });
  } else {
    const groupId = await chrome.tabs.group({
      tabIds: tab.id,
      createProperties: { windowId: tab.windowId },
    });
    await chrome.tabGroups.update(groupId, { title: GROUP, color: 'yellow' });
  }
  shared.add(tab.id);
}

function showState() {
  chrome.action.setBadgeBackgroundColor({ color: '#c0392b' });
  chrome.action.setBadgeText({ text: connected ? '' : '!' });
  chrome.action.setTitle({
    title: connected ? 'FixFirst Browser Bridge: 已连接' : 'FixFirst Browser Bridge: 应用未运行',
  });
}

// 工具栏按钮：用户显式加入或撤回共享；不依赖 host 是否在席。
chrome.action.onClicked.addListener(async (tab) => {
  connect();
  if (!shareable(tab)) {
    chrome.action.setTitle({ title: 'FixFirst: 浏览器内部页与本地文件不可共享' });
    return;
  }
  if (await isShared(tab)) {
    await chrome.tabs.ungroup(tab.id);
    await detach(tab.id); // 撤回授权立即终止页面读取能力
    void event('unshared', { tabId: tab.id });
  } else {
    await share(tab);
    void event('tab', { tab: describe(tab) });
  }
  showState();
});

// --- 事件层：所有出站事件都经 event()，未连接时静默丢弃。

async function concerns(space, on, args) {
  if (space === 'tabGroups') return args[0]?.title === GROUP;
  if (space === 'windows') {
    const windowId = args[0];
    return (await sharedTabs()).some((tab) => tab.windowId === windowId);
  }
  const first = args[0];
  if (typeof first === 'number') return shared.has(first) || Boolean(await sharedTabIs(first));
  if (first && typeof first === 'object') {
    if (typeof first.tabId === 'number') return shared.has(first.tabId) || Boolean(await sharedTabIs(first.tabId));
    return isShared(first);
  }
  return false;
}

async function sharedTabIs(tabId) {
  const tab = await chrome.tabs.get(tabId).catch(() => null);
  return Boolean(await isShared(tab));
}

// 出口过滤：事件参数里的 Tab 对象先裁剪，非共享标签替换为 null。
async function within(value, depth = 0) {
  if (depth > 6) return null;
  if (Array.isArray(value)) return Promise.all(value.map((item) => within(item, depth + 1)));
  if (value && typeof value === 'object') {
    if (typeof value.id === 'number' && typeof value.windowId === 'number' && 'url' in value) {
      return (await isShared(value)) ? describe(value) : null;
    }
    const result = {};
    for (const [key, item] of Object.entries(value)) result[key] = await within(item, depth + 1);
    return result;
  }
  return value;
}

for (const name of EVENTS) {
  const [space, on] = name.split('.');
  chrome[space][on].addListener(async (...args) => {
    if (!connected || !subscribed.has(name)) return;
    if (!(await concerns(space, on, args))) return;
    event('chrome', { name, args: await within(args) });
  });
}

chrome.tabs.onUpdated.addListener(async (tabId, change, tab) => {
  if (!('url' in change || 'title' in change || 'status' in change || 'groupId' in change)) return;
  if ('groupId' in change && !(await isShared(tab))) {
    await detach(tabId); // 移出共享组即撤销授权
    event('unshared', { tabId });
    return;
  }
  if (await isShared(tab)) event('tab', { tab: describe(tab) });
});

chrome.tabs.onRemoved.addListener((tabId) => {
  attached.delete(tabId);
  setTimeout(() => shared.delete(tabId), 0); // 让本次关闭的其他监听器先读缓存
  event('closed', { tabId });
});

chrome.tabs.onCreated.addListener(async (tab) => {
  if (!config.followOpeners || tab.openerTabId === undefined) return;
  if (!(await sharedTabIs(tab.openerTabId))) return;
  try {
    await share(tab);
    event('tab', { tab: describe(await chrome.tabs.get(tab.id)) });
  } catch (error) {
    // 弹窗窗口无组等情况，忽略即可。
  }
});

chrome.debugger.onEvent.addListener((source, method, params) => {
  if (source.tabId === undefined || !attached.has(source.tabId)) return; // 非共享来源不转发
  event('cdp', {
    tabId: source.tabId,
    ...(source.sessionId ? { sessionId: source.sessionId } : {}),
    method,
    params: params ?? {},
  });
});

chrome.debugger.onDetach.addListener((source, reason) => {
  if (source.tabId === undefined) return;
  attached.delete(source.tabId);
  event('detached', { tabId: source.tabId, reason });
});

// --- 保活：alarm 唤醒被回收的 worker 并重建连接，不携带业务数据。

chrome.runtime.onStartup.addListener(connect);
chrome.runtime.onInstalled.addListener(connect);
chrome.alarms.create('connect', { periodInMinutes: 1 });
chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === 'connect') connect();
});
showState();
connect();
