# Fuck SEO 视觉主题规范：New-Brutalism（新粗野主义）

> 调研日期：2026-11-29。来源：落地页 `https://fuckseo.io/` 的 SSR HTML（109,958 B）+ CSS `/_astro/ToolLayout.CeqlFiqd.css`（44,806 B）；应用 `https://fuckseo.io/app` 的 CSS `/assets/index-CjiEx0ee.css`（77,600 B）+ JS `/assets/index-DrfJh3__.js`（381,050 B）；以及用户提供的 3 张截图。
> 用途：为 `go_seo` 复刻一套同风格主题提供**可直接实现的完整规范**（变量、组件、动效、文案语气、落地路径）。配套文案与排版素材见 [fuckseo-theme-assets.md](fuckseo-theme-assets.md)。

## 1. 主题一句话

**奶油底 + 22px 点阵网格 + 2px 墨黑实线边框 + 硬阴影（无模糊）+ 荧光黄高亮 + 等宽字体标签**。它把"数据面板"做成印刷海报/贴纸的质感——信息密度很高，但每个区块像一张贴纸一样有清晰边界和物理感。

截图对应：
- 图 2（Hero）：奶油底、右上粉色圆形「100% 免费」贴纸、黑色大标题 + 黄色旋转高亮块、蓝色登录按钮
- 图 1（PRINCIPLES 三卡）：黄/粉/绿三张硬阴影卡片，编号 01/02/03 用等宽字体
- 图 3（引用卡）：蓝色大卡 + 黑色硬阴影 + 黄色圆形点缀 + 黄色按钮
- 顶部滚动的彩色胶囊导航条（黄/紫/绿/粉/蓝多色）

## 2. 设计变量（可从 CSS 逐字复刻）

### 2.1 落地页 `body.theme-brutal`（海报风格）

```css
:root {
  --font-sans: "Inter Variable", "Inter", system-ui, -apple-system, sans-serif;
  --font-mono: "JetBrains Mono Variable", "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;

  --nb-ink:       #111;       /* 墨黑：所有边框、正文、阴影 */
  --nb-ink-2:     #3b3b3b;    /* 次级正文 */
  --nb-ink-3:     #6b6456;    /* 三级文字/说明 */
  --nb-cream:     #fff4dc;    /* 页面底色 */
  --nb-paper:     #fff;       /* 卡片底色 */
  --nb-yellow:    #ffd60a;    /* 主强调：按钮/高亮/激活态 */
  --nb-blue:      #3d5afe;    /* 主行动：登录/引用卡 */
  --nb-pink:      #ff7ac6;    /* 贴纸/编号卡 */
  --nb-green:     #00c27a;    /* 第三张原则卡 */
}

body.theme-brutal {
  background-color: var(--nb-cream);
  color: var(--nb-ink);
  background-image: radial-gradient(#11111121 1px, #0000 1.3px);
  background-size: 22px 22px;   /* 点阵网格：1px 点 / 22px 间距 / 13% 黑 */
}
body.theme-brutal .nb-nav-scrolled { background: var(--nb-cream); }
```

### 2.2 应用 `/app`（同一品牌的克制版）

应用内基于 shadcn/ui 的 HSL 变量，**只保留墨黑 + 荧光黄作为 nb 品牌色**，背景以纯白/深灰为主，避免海报风格干扰数据阅读：

```css
:root {
  --background: 0 0% 100%;  --foreground: 0 0% 3.9%;
  --card: 0 0% 100%;        --primary: 0 0% 9%;
  --secondary: 0 0% 95%;    --muted: 0 0% 95%;
  --muted-foreground: 0 0% 40%;
  --border: 0 0% 90%;       --input: 0 0% 89.8%;
  --radius: .5rem;
  --sidebar-background: 0 0% 98%;

  --nb-ink: #111111;  --nb-ink-rgb: 17 17 17;
  --nb-paper: #ffffff; --nb-yellow: #ffd60a;
  --chart-axis: 0 0% 60%;
  --chart-impressions: #9333ea;   /* 展示 = 紫 */
}
.dark {
  --background: 0 0% 7%;   --foreground: 0 0% 93%;
  --card: 0 0% 7%;         --primary: 0 0% 93%;
  --secondary: 0 0% 12%;   --muted: 0 0% 12%;
  --muted-foreground: 0 0% 62%;
  --border: 0 0% 18%;      --input: 0 0% 18%;
  --nb-ink: #ececec; --nb-ink-rgb: 236 236 236;
  --nb-paper: #121212;
  --chart-axis: 0 0% 50%;
  --chart-impressions: #b37cf7;  /* 暗色下紫色提亮 */
  color-scheme: dark;
}
```

**关键设计决策：落地页 = 海报（强风格），应用内 = 白底数据面板（弱风格）**。两者共用 nb 变量与组件语义，但应用内不铺点阵网格、不铺奶油底——这是"品牌外层 + 工具内层"的分层策略，值得 go_seo 直接采用。

### 2.3 数据可视化配色（从 JS 提取，逐字）

```js
const METRICS = {
  clicks:      { label: "Clicks",      color: "#4285f4",  prevKey: "prev"            }, // Google 蓝
  impressions: { label: "Impressions", color: "var(--chart-impressions)", prevKey: "prev_impressions" }, // 紫 #9333ea
  ctr:         { label: "CTR",         color: "#f59e0b",  prevKey: "prev_ctr"        }, // 琥珀
  position:    { label: "Position",    color: "#22c55e",  prevKey: "prev_position"   }, // 绿
};
```

- 当期曲线：**实线**；对比周期：同色浅一档**虚线**，按天一一对应。
- 涨跌：改善 `text-emerald-500 dark:text-emerald-400` + `▲`；恶化 `text-red-500 dark:text-red-400` + `▼`；排名数字越小越好。
- Google 算法更新区域：`#4285f4` 浅蓝底 + G 图标。
- 变更笔记标记 `N` 在曲线上方；查询统计四段堆叠按 1-3/4-10/11-20/21+ 分色。

## 3. 组件规范

### 3.1 落地页组件（`landing.css` 逐字）

```css
/* 主按钮：硬阴影 + 按下位移，物理感 */
.nb-btn {
  border: 2px solid var(--nb-ink);
  background: var(--nb-yellow);
  height: 50px; color: var(--nb-ink);
  box-shadow: 4px 4px 0 var(--nb-ink);
  border-radius: 12px;
  display: inline-flex; align-items: center; justify-content: center;
  gap: 10px; padding: 0 22px;
  font-size: 15px; font-weight: 700; text-decoration: none;
  transition: transform .12s, box-shadow .12s;
}
.nb-btn:hover  { box-shadow: 6px 6px 0 var(--nb-ink); transform: translate(-2px,-2px); }
.nb-btn:active { box-shadow: 0 0 0 var(--nb-ink);      transform: translate(4px,4px); }
.nb-btn-sm     { height: 38px; box-shadow: 3px 3px 0 var(--nb-ink);
                 border-radius: 999px; padding: 0 14px; font-size: 14px; gap: 8px; }
.nb-btn-sm:hover { box-shadow: 5px 5px 0 var(--nb-ink); }

/* 卡片：2px 边框 + 5px 硬阴影 + 16px 圆角 */
.nb-card {
  background: var(--nb-paper);
  border: 2px solid var(--nb-ink);
  box-shadow: 5px 5px 0 var(--nb-ink);
  border-radius: 16px;
}
.nb-lift { transform: rotate(var(--r, 0deg)); transition: transform .14s, box-shadow .14s; }
.nb-lift:hover { box-shadow: 8px 8px 0 var(--nb-ink); transform: rotate(0) translate(-3px,-3px); }

/* 黄色高亮：轻微旋转的"马克笔"效果 */
.nb-highlight {
  background: var(--nb-yellow);
  border: 3px solid var(--nb-ink);
  box-shadow: 5px 5px 0 var(--nb-ink);
  border-radius: 14px;
  padding: 0 .14em;
  display: inline-block;
  transform: rotate(-1.5deg);
  -webkit-box-decoration-break: clone; box-decoration-break: clone;
}
.nb-highlight [data-l=zh] { word-break: keep-all; overflow-wrap: break-word; }

/* 等宽胶囊标签 */
.nb-tag {
  border: 2px solid var(--nb-ink); background: var(--nb-yellow);
  color: var(--nb-ink); font-family: var(--font-mono);
  letter-spacing: .08em; text-transform: uppercase;
  box-shadow: 2px 2px 0 var(--nb-ink); border-radius: 999px;
  padding: 5px 12px; font-size: 12px; font-weight: 700;
  display: inline-flex; align-items: center; gap: 8px;
}

/* 分段控件 / 控件 / 面板 */
.nb-seg { box-shadow: inset 0 0 0 1.5px var(--nb-ink); background: transparent; }
.nb-seg-active { background: var(--nb-yellow); color: var(--nb-ink);
                 box-shadow: inset 0 0 0 1.5px var(--nb-ink); }
.nb-ctl { border: 1.5px solid var(--nb-ink); background: transparent; }
.nb-panel { border: 2px solid var(--nb-ink); background: transparent; }

/* 顶部跑马灯：36 秒线性无限滚动 */
.nb-marquee-track { width: max-content; display: flex; animation: 36s linear infinite nb-marquee; }
@keyframes nb-marquee { to { transform: translate(-50%); } }
@media (prefers-reduced-motion: reduce) { .nb-marquee-track { animation: none; } }
```

### 3.2 应用组件（`fuckseo.css` 逐字）

```css
.nb-shell  { background: var(--nb-paper); border-right: 2px solid var(--nb-ink); } /* 侧栏 */
.nb-canvas { background: var(--nb-paper); }
.nb-panel  { background: transparent; border: 2px solid var(--nb-ink); }
.nb-btn-primary {
  background: var(--nb-yellow); color: #111;
  border: 1.5px solid var(--nb-ink);
  box-shadow: 2px 2px 0 var(--nb-ink);
  font-weight: 600;
  transition: transform .12s ease, box-shadow .12s ease;
}
.nb-btn-primary:hover  { transform: translate(-1px,-1px); box-shadow: 3px 3px 0 var(--nb-ink); }
.nb-btn-primary:active { transform: translate(2px,2px);  box-shadow: 0 0 0 var(--nb-ink); }
.nb-nav-active { background: var(--nb-yellow); color: #111;
                 box-shadow: inset 0 0 0 2px var(--nb-ink); }
.nb-seg        { background: transparent; box-shadow: inset 0 0 0 1.5px var(--nb-ink); }
.nb-seg-active { background: var(--nb-yellow); color: #111;
                 box-shadow: inset 0 0 0 1.5px var(--nb-ink); }
.nb-ctl   { background: transparent; border: 1.5px solid var(--nb-ink); }
.nb-logo  { border: 2px solid var(--nb-ink); border-radius: 9999px; }
.nb-pop   { background: var(--nb-paper); border: 2px solid var(--nb-ink);
            box-shadow: 4px 4px 0 var(--nb-ink); }       /* 弹出层 */
.nb-tap, .nb-seg > button { min-height: 40px; min-width: 40px; }  /* 触控目标 */
.nb-tap-x::after { content:""; position:absolute; inset:-11px; }  /* 扩大点击热区 */

/* 自定义复选框：未选透明、选中黄底 + 内联 SVG 勾 */
.nb-check {
  appearance:none; width:18px; height:18px; margin:0;
  border:2px solid var(--nb-ink); border-radius:5px;
  background: transparent center / 14px no-repeat; cursor:pointer;
}
.nb-check:checked { background-color: var(--nb-yellow);
  background-image: url("data:image/svg+xml,... stroke='%23111' stroke-width='2.4' ..."); }
.nb-check:indeterminate { /* 横线 SVG */ }
.nb-check:focus-visible { outline:2px solid var(--nb-ink); outline-offset:2px; }

/* 加载态：面板内容变淡，面板边框保持 */
.nb-dim > :not(.nb-panel), .nb-dim > .nb-panel > * { transition: opacity .3s ease-out; }
.nb-dim.is-loading > :not(.nb-panel), .nb-dim.is-loading > .nb-panel > * {
  opacity: .6; transition: opacity .4s ease-in-out .25s;
}

/* 暗色下边框仍需黑色，保证"描边"语义 */
.dark .nb-nav-active { box-shadow: inset 0 0 0 2px #111; }
.dark .nb-seg-active { box-shadow: inset 0 0 0 1.5px #111; }
.dark .nb-btn-primary, .dark .nb-yellow-edge { border-color: #111; --tw-ring-color:#111; }
```

### 3.3 排版规则

| 用途 | 类 / 值 | 说明 |
|---|---|---|
| 正文与标题 | `font-sans` = Inter Variable | 应用与落地页一致 |
| 数字、标签、编号、代码 | `font-mono` = JetBrains Mono Variable | 主题"印刷感"的一半来自它 |
| 大标题 | `font-extrabold`（800）+ `tracking-tight`（-0.025em） | Hero 标题两行、字重 800 |
| 小标签 | `font-mono text-[12px] uppercase`，字距 0.08em | PRINCIPLES、01/02/03、导航胶囊 |
| 次级说明 | `font-bold text-[12px]`，色 `text-nb-ink-2` / `text-nb-ink-3` | 卡片正文 |
| 表格数字 | `tabular-nums`（`font-variant-numeric: tabular-nums`） | 右对齐列必须启用，保证列对齐 |
| 强调 | `.nb-highlight` 黄色块 + -1.5° 旋转 | 每屏只用 1–2 处，避免滥用 |

## 4. 交互与动效纪律

1. **硬阴影位移反馈**：所有主按钮/卡片 hover 时阴影从 4px → 6px 并向左上位移 2px；active 时阴影归零并向右下位移 4px（模拟"按下去"）。时长 0.12–0.14s，缓动 `ease` / `ease-out`。
2. **卡片轻微旋转**：`--r` 自定义属性控制初始角度（截图 01/02/03 卡约 -1°），hover 归零 + 阴影放大——静止时像随手贴上的贴纸，交互时"摆正"。
3. **跑马灯**：顶部彩色导航胶囊 36s 线性无限滚动，`prefers-reduced-motion` 下完全停止。
4. **加载态不破坏布局**：`nb-dim.is-loading` 只降内容透明度到 0.6，延迟 0.25s 再过渡，避免闪烁。
5. **触控目标 ≥40px**：`nb-tap` 与 `nb-seg > button` 强制 min 40×40；`nb-tap-x` 用伪元素把热区外扩 11px。
6. **无模糊阴影**：全主题只用 `0 0 0 <offset> var(--nb-ink)` 的硬投影，不用 `box-shadow` 的 blur 参数——这是新粗野主义的核心手势。

## 5. 文案语气（从落地页逐字观察，完整对照见 assets 文档）

- **短句 + 具体数字 + 反差**：「GSC 给你数据，大多数工具给你图表。我们想要的是中间那一环——明确告诉你'先修这一页'，而且说到做到。」
- **原则卡标题用口语化祈使句**：「在暴跌之前发现衰退。」「实时读取，不存数据。」「从第一天起原生支持 MCP。」
- **标签全大写等宽**：`PUBLIC BETA · LIVE GSC DATA / 公测中 · 实时 GSC 数据`、`PRINCIPLES / 原则`、`100% free / 100% 免费`。
- **双语文案并列**：中英对照在同一视觉块内（`<span data-l=zh>`），不是切换后完全不同布局。
- **消除付费焦虑的副文案**：`// permanently free · no credit card`、`// 永久免费 · 无需信用卡`。
- **引用卡用"反主流"口吻**：「别再盯着 GSC 原始报表了。动手修它指出的问题。」

## 6. go_seo 落地方案

### 6.1 分层策略（强烈建议照搬）

| 层 | 风格 | 适用 |
|---|---|---|
| 外层（官网、启动页、关于页） | 完整 theme-brutal：奶油底 + 点阵 + 海报卡 + 跑马灯 | go_seo 若做公开介绍页 |
| 内层（桌面工作台 UI） | 只取变量与组件语义：白底 + 墨黑 2px 边框 + 黄激活态 + 硬阴影弹层；**不铺点阵、不用大旋转** | `internal/ui` 日常使用 |
| 数据可视化 | 照搬 4 指标配色与实线/虚线对比语义 | 报告图表 |

理由：fuckseo.io 自己就是这么做的（落地页 vs `/app` 两套 CSS），长时间看数据的工作台需要克制。

### 6.2 实现位置建议（贴合现有结构）

- 主题变量：新增 `internal/ui/theme/brutal.css`（若 UI 用嵌入资源）或直接写入现有样式入口；提供 `light` / `dark` 两套 `:root` / `.dark`。
- 组件：按第 3 节逐字实现 `.nb-*` 类；Go template 侧用 class 组合，避免引入前端构建链。
- 图表：现有图表库若可配置颜色，直接套 METRICS 配色；对比周期虚线 + 图例写两段日期。
- 文案：中文为主，关键标签（SEGMENTS / PRINCIPLES / 状态胶囊）用等宽大写英文，呼应主题。
- 动效：只保留按钮位移 + hover 阴影 + reduced-motion 停止跑马灯；不做花哨转场。

### 6.3 不要照搬的部分

- 落地页大标题旋转高亮块在密集数据表格上方会干扰阅读——只在营销页/空状态使用。
- 顶部彩色跑马灯导航在桌面工作台里没有信息价值——仅外层公开页可用。
- 点阵网格在深色模式会显得脏——应用内两种模式都用纯色背景。
- 原文的"永久免费/无需信用卡"等商业文案不适用于 go_seo，替换为你自己的定位表述。

## 7. 验收清单

- [ ] `:root` / `.dark` 变量与本文第 2 节逐字一致
- [ ] 主按钮 hover/active 阴影与位移符合 4→6→0 px 规律
- [ ] 卡片 2px 墨黑边框 + 5px 硬阴影 + 16px 圆角
- [ ] 等宽字体用于所有编号、标签、数字
- [ ] 表格数字 `tabular-nums`
- [ ] 涨跌颜色/箭头语义正确（排名越小越好）
- [ ] 图表四指标配色正确，对比周期为浅色虚线
- [ ] 所有可点区域 ≥40×40px，复选框 18×18px
- [ ] `prefers-reduced-motion` 下动效停止
- [ ] 暗色模式仍保留黑色描边（`--nb-ink: #ececec` 时边框固定 `#111` 的例外需注意：应用内暗色边框实际为 `#111`，亮黄按钮仍能形成对比）

---

**关联文档**：[fuckseo-theme-assets.md](fuckseo-theme-assets.md)（逐字文案与排版素材） · [fuckseo-io.md](../competitive/fuckseo-io.md)（产品功能解析） · [synthesis.md](../competitive/synthesis.md)（规划建议）
