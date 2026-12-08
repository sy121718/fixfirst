# fuckseo.io Neo-Brutalism 主题 → go_seo 可执行改造清单

> 版本：2026-11-29。主体项目：`/home/sky/project/go/go_seo`（分支 `ui/browse-first-refit`）。
> 输入素材：`docs/design/fuckseo-theme-spec.md`（287 行，主题规范）与 `docs/design/fuckseo-theme-assets.md`（408 行，44 KB，逐字文案/排版表/组件表/配色表），两份均已完整读取。
> 约束：本文只做映射与规划，**未修改任何现有代码或文件**，尤其 `internal/ui/ai_chat.go`、`internal/ui/research.go` 等未提交改动保持原样；未执行 git 提交。

---

## 0. 先说结论：CSS 主题无法照搬，必须做「语义翻译」

### 0.1 技术栈事实（证据）

| 事实 | 证据 |
|---|---|
| go_seo 的 UI 不是 Go template，也没有 HTML/CSS/JS | `internal/ui/` 全目录无 `html/template`、无 `<style>`、无 CSS 文件；`grep -r 'css\|class=' internal/ui cmd/uipreview` 无样式命中 |
| UI 是 Go 即时模式 GUI（IMGUI），由 MyGo 自绘 | `go.mod:6` → `github.com/egoist/mygo v0.10.0`；`internal/ui/desktop.go:90-92` 的 `ui.View(s.Render)`；`internal/ui/shell.go:941` 的 `(*Shell).Render(c *ui.Context)` |
| 渲染后端是 GPU 自绘，不是 WebView | MyGo 源码 `ui/doc.go:1-3`、`docs/ui/README.md:3-7`：Linux OpenGL、macOS Metal、Windows D3D11，另有软件回退；无 DOM、无 CSS 选择器、无 `var(--x)`（SVG 文档内部除外） |
| 预览截图渲染的是真实组件树 | `cmd/uipreview/scenes.go:11-31` 调用真实 `appui.NewShell(deps).Render`；`cmd/uipreview/capture.go:13` 固定 1180×760；`p.shot()`（:194-223）直接编码窗口位图 PNG |
| 主题已有集中管理机制 | `internal/ui/theme.go:9-31` 的 `Palette` 结构体；`theme.go:74-159` 定义 4 套 × 明暗 8 个调色板；`theme.go:162-200` 的 `buildPackTheme`；`preferences.go:10-15,27-55` 持久化到 `workspace-prefs.json` |
| 现有视觉基线是克制的企业后台 | 截图 `build/previews/preview-research-*.png` 六张全部是「石墨」浅色：`#FAFBFC` 画布、`#EFF1F3` 侧栏、`#333B46` 主按钮、1px 淡灰描边、6–10px 圆角、无可见投影、11–14px 系统字 |

**结论**：规范里的 `.nb-*` CSS 类在 go_seo 中不能直接创建。逐项映射的落点是：

1. **变量层** → `internal/ui/theme.go` 的 `Palette` 字段与新增 `nbTokens`（或新增主题包 `nb-brutal`）；明暗两套。
2. **组件层** → `internal/ui/styles.go` 的 Go helper（现有 `uiCard` / `sectionHeading` / `tintedBadge` / `emptyState` 已证明这个模式可用；`uiCard` 被 20 个文件复用、`tintedBadge` 被 20 个文件复用）。
3. **绘制层** → `ui.Element` 链式 API（`Border(w, color)`、`Shadow(dx,dy,0,0,color)`、`Radius()`、`Transform(Rotation())`、`Stripes()`）与 `Draw(func(*ui.Painter, ui.Rect))` 回调。MyGo 完整支持 0-blur 硬阴影、粗边框、虚线、旋转、条纹、点阵自绘、渐变、`FontFeatures("tnum")`、等宽字体、`Preferences().ReduceMotion`。
4. **文案层** → 硬编码中文字符串（无 i18n 框架）；按语气模式逐项改写，不照搬商业口号。

### 0.2 分层策略：外层强风格 / 内层弱风格

规范第 6.1 节的判断对 go_seo **直接成立**，而且比 fuckseo.io 更有必要——go_seo 是长时间使用的数据工作台，还有审批、费用确认、证据链等高严肃度场景。

| 层 | 范围 | 风格强度 | 具体边界 |
|---|---|---|---|
| **L0 外层**（当前不存在，若新增公开页/启动页才启用） | 官网式介绍页、About、首次启动欢迎页 | 100% 海报：奶油底 + 22px 点阵 + 大标题黄高亮 + 彩色跑马灯 + 贴纸卡 | 新建独立渲染入口，不进入 `Shell.Render`；可复用同一套 token |
| **L1 内层·结构**（日常工作台） | `Shell` 侧栏/顶栏/卡片/按钮/徽章/弹层/空状态 | 40%：白底 + 墨黑 2px 边框 + 黄激活态 + 0-blur 硬阴影 2–4px；**不铺点阵、不用奶油底、不做大旋转** | `internal/ui/theme.go`、`styles.go`、`shell.go` 等 |
| **L2 内层·数据**（表格/图表/长文档） | `overview.go` 四指标卡、趋势图、排名表、研究报告、AI 证据 | 20%：只继承颜色语义与 tabular-nums；边框降到 1px，阴影归零，避免干扰数字阅读 | `overview.go`、`reports.go`、`rankings.go`、`ai_*.go` |
| **L3 特殊场景**（审批/费用/危险操作） | `settings.go` 审批、`research.go` 付费确认、`action_layer.go` | 10%：保持现状的克制与警示色；最多加 2px 墨黑边框，禁止黄色高亮与贴纸旋转 | 不做海报化 |

**优先级口径**：P0 = 一个迭代内可完成、效果最直接（token / 按钮 / 卡片 / 图表色 / 涨跌）；P1 = 一个季度内（图表标记、popover、动效、文案语气）；P2 = 选择性投入（外层页面、跑马灯、点阵、大旋转、完整 186 条文案逐句上手）。

**验收口径**：每项末尾给出可观察、可截图或可单测断言的条件；所有改动需保证现有 `theme_test.go`、`theme_gallery_test.go`、`shell_compare_test.go` 等测试继续通过（新增配色须同步扩展 `TestThemePacks` / `TestThemeContrast` 的固定标尺）。

### 0.3 原子项编号与字段说明

下文每项格式固定为五段：**主题值 → go_seo 现状 → 改造建议 → 分层/优先级 → 验收**。共 150 个主题原子项（T-001…T-150），覆盖规范第 2–4 节与素材第 2–3 节的全部可拆点；随后是 186 条文案语气项（C-001…C-186）。「缺失」表示当前工作区代码与六张截图中均未发现对应实现，请注意这与「功能未实现」不同——有些文案项只是语气改造。

---

## 1. 原子项：设计变量（T-001 … T-034）

> 落点统一说明：`ThemePack`（`theme.go:33-42`）已有 `Light/Dark *ui.Theme` 与 `LightColor/DarkColor Palette` 两个槽位。新增主题时优先**新增第 5 套主题包 `nb-brutal`**，而不是修改现有 4 套的色值——现有 `TestThemePacks` 固定了 ID/顺序/色值，`TestVermilionAppearance` 固定了朱砂的全部 19 个色值与控件参数，直接改动会破坏回归Baseline。

### 1.1 字体变量与字体族

#### T-001 `--font-sans` = `"Inter Variable", Inter, system-ui, -apple-system, sans-serif`
- **主题值**：落地页与应用一致的 Inter Variable 可变字重 100–900。
- **go_seo 现状**：`theme.go:203-219` 的 `ensureFonts()` 按 `Noto Sans CJK SC → Noto Sans CJK HK → Noto Sans` 顺序选择本机字体；`buildPackTheme` 的 `t.Font = uiBodyFont`（`theme.go:186`）。MyGo 支持 `ui.RegisterFont(data, family)` 注册应用自带字体，`Font(string)` 传逗号分隔回退列表。当前未引入 Inter。
- **改造建议**：在 `internal/ui/theme.go` 的 `ensureFonts()` 中为 `nb-brutal` 单独提供 `uiBrutalBodyFont`：优先 `"Inter Variable, Inter, Noto Sans CJK SC, system-ui"`；如需保证一致，随应用打包 Inter 可变字体并用 `ui.RegisterFont` 注册（许可证随发行物一并记录）。不必改动其他三套主题。
- **分层/优先级**：L1 / P1。中文为主的项目里字体替换只影响观感，不影响数据。
- **验收**：主题切到 `nb-brutal` 后，用 `cmd/uipreview` 截图，标题与正文的拉丁字母为 Inter 的 x-height 与字形；`theme_test.go` 新增断言 `themePacks` 中新增包的 `Light.Font` 含 `Inter`；中文不出现方块。

#### T-002 `--font-mono` = `"JetBrains Mono Variable", "JetBrains Mono", ui-monospace, …`
- **主题值**：JetBrains Mono，100–800 可变；应用侧 inline base64 woff2。
- **go_seo 现状**：无等宽字体指定；`theme.go:216-218` 的数字字体是 Manrope（若本机可用）。无 `Font("monospace")` 调用。
- **改造建议**：增加 `nbMonoFont()` helper（建议放 `internal/ui/theme.go` 或新建 `internal/ui/brutal.go`）返回 `"JetBrains Mono Variable, JetBrains Mono, monospace"`；加 `ui.RegisterFont` 自带字体以保证跨平台一致。
- **分层/优先级**：L1 / P0（标签、编号、数字对齐的主题基础）。
- **验收**：编号/标签（T-130）在截图中呈明显等宽；`ui.FontFamilies()` 能查到注册项；原有主题不受影响。

#### T-003 全局 `line-height: 1.5`
- **主题值**：`html, :host { line-height: 1.5 }`。
- **go_seo 现状**：MyGo 文本行高由文本栈与 `LineHeight(m)` 控制；`internal/ui` 无显式 `LineHeight` 调用（`styles.go:18-22` 等均为默认）。截图下行距紧凑，约等于 1.3–1.4。
- **改造建议**：仅在新 helper 的文本元素上显式 `.LineHeight(1.5)`；正文长段落（如 `styles.go:56-57` 空状态详情、`ai_chat.go` 消息）可按 1.55 单独设定。不要全局设置——表格 11/12px 文本设 1.5 会拉高行高。
- **分层/优先级**：L1 / P2。
- **验收**：空态/说明文字截图中相邻行基线间距约为字号的 1.5 倍，表格行高不变。

#### T-004 中文切换 `letter-spacing: 0`
- **主题值**：`html[data-lang=zh] [data-l=zh] { letter-spacing:0; display:inline }`，中文不加字距。
- **go_seo 现状**：无 i18n，全中文硬编码，因此天然为 0；`overview.go:524,686` 用 `LetterSpacing(-0.4/-0.3)` 仅用于大数字。
- **改造建议**：保持中文默认 0；仅英文等宽标签用 `.LetterSpacing(0.08 * fontSize)`（MyGo 单位为 DIP，需按 12px × 0.08 ≈ 1px 换算）。
- **分层/优先级**：L1 / P0。
- **验收**：截图与单测检查中文标签无异常字距；英文标签字距约 1px。

### 1.2 落地页色板（`body.theme-brutal`）

#### T-005 `--nb-ink: #111`
- **主题值**：所有边框、正文、阴影的墨黑。
- **go_seo 现状**：主题包无纯墨黑；石墨 `Text=#23272C`、`Border=#757E87`（`theme.go:79,83`），阴影 rgba(50,30,15,.07)（`theme.go:122`）。
- **改造建议**：在 `Palette` 新增 `Ink ui.Color` 字段（所有现有 pack 填入当前 Border 或 Text 作为兼容值，`nb-brutal` 填 `ui.Hex("#111111")`），并加 `nbInk(t)` helper。边框/文字/阴影三处统一取它，避免硬编码散落。
- **分层/优先级**：L1 / P0。
- **验收**：`nb-brutal` 主题的卡片边框、主按钮边框、硬阴影取色在截图中为同一 `#111`。

#### T-006 `--nb-ink-2: #3b3b3b`
- **主题值**：次级正文。
- **go_seo 现状**：对应 `t.TextMuted`（石墨浅色 `#59636D`，`theme.go:79`）。
- **改造建议**：`Palette` 增 `Ink2`；nb 包填 `#3b3b3b`；`sectionHeading` 的 meta、`metaRow` 的值可改用 `nbInk2(t)`。
- **分层/优先级**：L1 / P1。
- **验收**：nb 主题下次级文字对比度对白底 ≥ 4.5:1（`#3b3b3b` 对白约 11:1），现有 `TestThemeContrast` 的「辅助」检查仍过。

#### T-007 `--nb-ink-3: #6b6456`
- **主题值**：三级说明文字/编号计数。
- **go_seo 现状**：无第三级文字色；`NN/20` 类计数在 go_seo 中最接近的是 `t.TextMuted`，无独立 token。
- **改造建议**：`Palette` 增 `Ink3`；nb 包填 `#6b6456`；用于 `NN/20`、图注、时间戳等弱信息。注意该色对白底约 5.2:1，可用于小字。
- **分层/优先级**：L2 / P1。
- **验收**：截图中文案层级呈现深→中→浅三级；对比度测试覆盖新色。

#### T-008 `--nb-cream: #fff4dc`
- **主题值**：落地页页面底色。
- **go_seo 现状**：`Canvas=#FAFBFC`（石墨浅色，`theme.go:77`）。
- **改造建议**：仅 L0 外层页使用；nb-brutal 主题的 `Canvas` 填 `#fff4dc`，内层工作台主题包的 Canvas 仍用 `#FAFBFC`。通过在 `buildPackTheme` 里按 pack ID 区分，或让 L0 单独构建 `*ui.Theme`。
- **分层/优先级**：L0 / P0（变量先落地）。
- **验收**：L0 页截图像素取值为 `#fff4dc`；工作台截图像素保持近白。

#### T-009 `--nb-paper: #fff`
- **主题值**：卡片/面板底色。
- **go_seo 现状**：`Card=#FFFFFF`（`theme.go:77`）。
- **改造建议**：nb-brutal 浅色 `Card=#FFFFFF`；暗色 `Card=#121212`（见 T-025）。现有 `uiCard` 已取 `cardColor(t)`，自动跟随。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题卡片为纯白，与 `#fff4dc` 画布形成贴纸感。

#### T-010 `--nb-yellow: #ffd60a`
- **主题值**：主强调：按钮、高亮、激活态。
- **go_seo 现状**：无黄色 token；`t.Accent` 石墨为 `#333B46`、朱砂为 `#B34A32`（`theme.go:80,123`）。`t.Warning` 石墨浅色为 `#764B12`（深棕）。
- **改造建议**：`Palette` 增 `BrutalYellow`；nb 包填 `ui.Hex("#FFD60A")`；`Accent` 设为该黄色，`AccentText` 固定 `#111`（黄底黑字对比度约 12.8:1）。**注意**：`t.Warning` 仍用语义警示色，不用黄色，避免把「警告」和「品牌黄」混为一谈。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题主按钮、选中侧栏项、选中 tab、选中复选框均为 `#FFD60A` + `#111` 文字；`TestThemeContrast` 的主按钮检查 ≥ 4.5:1 通过。

#### T-011 `--nb-blue: #3d5afe`
- **主题值**：主行动按钮（登录）、引用卡、链接下划线。
- **go_seo 现状**：品牌蓝 `#0A84FF → #0057D9` 仅用于 Logo 渐变（`shell.go:1000,1037`），与主题包无关。
- **改造建议**：`Palette` 增 `BrutalBlue=#3D5AFE`；仅 L0 登录/引用卡使用；内层保留现有品牌蓝 Logo，不动。
- **分层/优先级**：L0 / P1。
- **验收**：L0 登录按钮为 `#3d5afe` + 黑边（若红蓝撞色需要 contrast 校验，文字改白字并标注例外）。

#### T-012 `--nb-pink: #ff7ac6`
- **主题值**：贴纸/编号卡/原则卡 02。
- **go_seo 现状**：无。
- **改造建议**：`Palette` 增 `BrutalPink=#FF7AC6`；供 L0 贴纸与原则卡；内层工作台仅允许在「研究/AI」类卡片做极少量点缀（每屏 ≤ 1 处）。
- **分层/优先级**：L0 / P2。
- **验收**：原则卡 02 背景为该色且黑字对比可读（约 9:1）。

#### T-013 `--nb-green: #00c27a`
- **主题值**：第三张原则卡；跑马灯圆点色之一。
- **go_seo 现状**：`t.Success` 石墨浅色 `#1B5942`（深绿），是「状态成功」语义色。
- **改造建议**：`Palette` 增 `BrutalGreen=#00C27A`；与语义 `t.Success` 分离。原则卡 03、跑马灯点用它；涨跌「改善」仍用语义色（见 T-089）。
- **分层/优先级**：L0 / P2。
- **验收**：原则卡 03 为该色；涨跌色不因该 token 变化。

#### T-014 点阵背景 `radial-gradient(#11111121 1px, #0000 1.3px); background-size: 22px 22px`
- **主题值**：1px 点、22px 间距、约 13% 黑。
- **go_seo 现状**：无；`Shell.Render` 只用 `Background(t.Background)`（`shell.go:960,965`）。
- **改造建议**：在 `internal/ui/brutal.go` 写 helper `dotsBackground(c, t)`：用 `ui.NewCanvas(22,22)` 画一个 `FillPath(Circle(1,1,1), #11111121)` 点，再在容器 `Draw` 中用 `p.Image(canvas.Bitmap(), r, ui.Tile)` 平铺；或者直接在 `area.Draw` 中双层循环 `FillPath` 点（性能差，仅建议 L0 小区域）。**只用于 L0**；L1/L2 明确禁止。
- **分层/优先级**：L0 / P2。
- **验收**：L0 截图在 22px 网格交点可见 1px 点；内层六张研究截图无点阵。

#### T-015 `.nb-nav-scrolled` 滚动后导航底色 = cream
- **主题值**：`scrollY>20` 时 JS 加类，导航铺奶油底。
- **go_seo 现状**：窄屏导航是固定 `ui.Row`（`shell.go:998-1029`），无滚动状态检测。
- **改造建议**：若 L0 实现滚动页，用 `ui.Scroll` 的滚动位置回调（若有）或自绘区域记录偏移；工作台不需要——顶部导航是 fixed 布局，没有「滚动后变色」语义。
- **分层/优先级**：L0 / P2。
- **验收**：L0 页滚动 20px 前后导航底色变化；工作台无此行为。

### 1.3 应用侧（`--nb-*` 变量层）

#### T-016 `--background: 0 0% 100%` / `--foreground: 0 0% 3.9%`
- **主题值**：应用白底 + 近黑前景。
- **go_seo 现状**：`t.Background=#FAFBFC` / `t.Text=#23272C`（`theme.go:77,79`）。
- **改造建议**：nb-brutal 内层主题包：`Background=ui.Hex("#FFFFFF")`（L1 纯白），`Text=ui.Hex("#111111")`；与 L0 的奶油底通过不同 Theme 实例区分。
- **分层/优先级**：L1 / P0。
- **验收**：内层截图像素纯白；文字近黑；现有石墨主题保持 `#FAFBFC`。

#### T-017 `--card: 0 0% 100%`
- **主题值**：卡片纯白。
- **go_seo 现状**：`Card=#FFFFFF`（`theme.go:77`）。
- **改造建议**：nb 主题保持白色 + 2px 墨黑边框（T-037）。
- **分层/优先级**：L1 / P0。
- **验收**：见 T-009。

#### T-018 `--primary: 0 0% 9%`
- **主题值**：shadcn 主色近黑（按钮底色之一）。
- **go_seo 现状**：`t.Accent` 是石墨/群青/朱砂等品牌色。
- **改造建议**：nb 主题的 `t.Accent=#FFD60A`（T-010）。`--primary` 的近黑语义移到 `nbInk`：次要按钮用墨黑描边 + 透明底，见 T-052。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题不存在「深灰实心主按钮」；主按钮均为黄底黑字。

#### T-019 `--secondary: 0 0% 95%` / `--muted: 0 0% 95%`
- **主题值**：浅灰次级表面/静音表面。
- **go_seo 现状**：`Subtle=#F3F4F5`（`theme.go:78`），`Control=#F4F5F6`（:82）。
- **改造建议**：nb 主题保留浅灰用于表格表头、输入框底（T-081），但**按钮的次级态改为透明底 + 墨黑描边**（T-052），避免与黄底按钮混淆。
- **分层/优先级**：L1 / P1。
- **验收**：表头仍浅灰；次按钮不再有浅灰填充。

#### T-020 `--muted-foreground: 0 0% 40%`
- **主题值**：辅助文字灰度 40%。
- **go_seo 现状**：`Muted=#59636D`（石墨浅色，`theme.go:79`）。
- **改造建议**：nb 主题 `TextMuted=ui.Hex("#6B6456")`（复用 T-007 的三级墨色），保证 4.5:1 对比度。
- **分层/优先级**：L1 / P1。
- **验收**：`TestThemeContrast` 的辅助文字断言通过。

#### T-021 `--border: 0 0% 90%` / `--input: 0 0% 89.8%`
- **主题值**：shadcn 默认浅灰边框/输入框边框。
- **go_seo 现状**：`Border=#757E87`（`theme.go:83`），hairline `#CFD5DA`（:78）；所有卡片用 1px `hairlineColor(t).Alpha(0.55)`（`styles.go:12`）。
- **改造建议**：nb 主题把 `hairlineColor` 与 `t.Border` 都指向 `#111`，并把 `uiCard` 的边框宽度由 1 改为 2（通过 nb 专用 helper，见 T-037）。输入框边框同样 1.5–2px 墨黑（T-064）。
- **分层/优先级**：L1 / P0。
- **验收**：截图中卡片/输入框边框为清晰黑线，不再是浅灰细线。

#### T-022 `--radius: .5rem`（8px）
- **主题值**：应用默认圆角 8px。
- **go_seo 现状**：`buildPackTheme` 把非朱砂主题设为 `Radius=6`，朱砂 10（`theme.go:183,191`）。
- **改造建议**：nb 内层包保持 `Radius=8`（用默认初始化后覆盖，注意 `id != "vermilion"` 分支会强制改 6，需要改成按 pack ID 分支）。
- **分层/优先级**：L1 / P1。
- **验收**：`nb-brutal` 主题下 `ui.Button` 实测圆角 8px。

#### T-023 `--sidebar-background: 0 0% 98%`
- **主题值**：侧栏近白。
- **go_seo 现状**：`Sidebar=#EFF1F3` + 渐变为 `#E5E8EB`（`theme.go:77-78`）；`shell.go:1033-1035` 有 1px 右边框。
- **改造建议**：nb 主题 `Sidebar=#FFFFFF`、`SidebarDeep=#FFFFFF`（去掉渐变），`BorderWidth(0,2,0,0).BorderColor(nbInk)` 模拟 `.nb-shell` 的 2px 右边框（T-067）。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题侧栏纯白、右边 2px 黑线；其他三套主题渐变保持。

#### T-024 `--chart-axis: 0 0% 60%`（dark 50%）
- **主题值**：图表轴/网格灰色。
- **go_seo 现状**：轴标签 `t.TextMuted`（`overview.go:614,471`），网格 `hairlineColor(t).Alpha(0.7)`（:620,477）。
- **改造建议**：`Palette` 增 `ChartAxis`；nb 主题浅色 `ui.Hex("#969696")`（60%），暗色 `ui.Hex("#808080")`（50%）；`renderTrendChart`/`renderCompareChart` 的网格与轴标签改用 `chartAxis(t)` helper。
- **分层/优先级**：L2 / P0。
- **验收**：图表网格比卡片边框浅但比背景深，色值断言在截图上可读。

#### T-025 暗色变量组：`--background: 0 0% 7%`、`--card: 0 0% 7%`
- **主题值**：暗色近黑 `#121212`（HSL 0 0% 7%）。
- **go_seo 现状**：石墨暗色 `Canvas=#181A1E`、`Card=#202328`（`theme.go:93-94`）。
- **改造建议**：nb 暗色包 `Canvas=Card=#121212`，`Sidebar=#121212`；`t.Surface=#1C1C1C` 等以深灰阶梯微调。
- **分层/优先级**：L1 / P0。
- **验收**：`themeForMode(c,"dark",…)` 切到 nb 包后像素为 `#121212`；`theme_gallery_test.go` 的明暗切换断言仍过。

#### T-026 暗色 `--foreground: 0 0% 93%` / `--muted-foreground: 0 0% 62%`
- **主题值**：暗色前景 `#EDEDED`，辅助 `#9E9E9E`。
- **go_seo 现状**：石墨暗色 `Text=#F3F5F7`、`Muted=#B6C0CA`（`theme.go:95-96`）。
- **改造建议**：nb 暗色 `Text=#EDEDED`、`TextMuted=#9E9E9E`；黄底黑字按钮在暗色下仍用 `#111` 文字。
- **分层/优先级**：L1 / P0。
- **验收**：暗色下正文/辅助对比度 ≥ 4.5:1。

#### T-027 暗色 `--border: 0 0% 18%` / `--input: 0 0% 18%`
- **主题值**：暗色下 shadcn 深灰边框。
- **go_seo 现状**：石墨暗色 `Border=#929EAA`、`Hairline=#394048`（`theme.go:94,99`）。
- **改造建议**：nb 暗色 token 设 `#2B2B2B`，但 **nb 描边语义例外**（T-146）：nb 组件边框仍固定 `#111`（在 `#121212` 底上用黑边时对比极弱，应改为 T-147 的亮黄边或保持 `#111` 但外发光/内衬处理，见该节权衡）。
- **分层/优先级**：L1 / P0。
- **验收**：暗色 nb 主题下组件边界可辨；`TestThemeContrast`「控件 ≥3:1」不被破坏——若固定 `#111` 失败，按 T-147 采用 `#ececec` 描边例外方案并更新文档说明。

#### T-028 `--nb-ink`（暗色）= `#ececec`
- **主题值**：暗色下 nb 墨色变亮。
- **go_seo 现状**：无 nb token。
- **改造建议**：`Palette.Ink` 在 nb 暗色包填 `#ECECEC`；`nbInk(t)` 自动切换。
- **分层/优先级**：L1 / P0。
- **验收**：暗色 nb 主题边框/文字取 `#ececec`；例外规则见 T-146/T-147。

#### T-029 `--nb-paper`（暗色）= `#121212`
- **主题值**：同 T-025。
- **go_seo 现状**：无。
- **改造建议**：nb 暗色 `Card=#121212`。
- **分层/优先级**：L1 / P0。
- **验收**：暗色卡片与画布同为 `#121212`，靠 2px 描边区分层级。

#### T-030 `--chart-impressions`（亮 `#9333ea` / 暗 `#b37cf7`）
- **主题值**：展示次数紫。
- **go_seo 现状**：`impressionsColor(t)` 返回 `PaletteFor(t).Secondary`（`overview.go:820-823`），石墨浅色 `#455E82`、暗色 `#AFCAEA`（`theme.go:81,96`）。
- **改造建议**：`Palette` 增 `ChartImpressions`；nb 包按明暗填 `#9333EA`/`#B37CF7`；`impressionsColor` 优先取该字段，其他主题保持 Secondary 回退。
- **分层/优先级**：L2 / P0。
- **验收**：nb 主题展示曲线为紫；切换暗色提亮为 `#b37cf7`；其他三套不受影响。

#### T-031 `--nb-ink-rgb`（17 17 17 / 236 236 236）
- **主题值**：供 CSS `rgb(var(--nb-ink-rgb)/alpha)` 使用。
- **go_seo 现状**：MyGo 的 `ui.Color` 已有 `Alpha(a)` 方法可派生半透明色，无需 RGB token。
- **改造建议**：**不引入 RGB 变量**；在文档中说明 Go 侧等价写法 `nbInk(t).Alpha(0.05)`（对应 `bg-ink/5`）。避免制造无人使用的抽象。
- **分层/优先级**：L1 / P0（仅记录决策）。
- **验收**：代码审查确认新增 helper 只用 `Alpha`，无字符串颜色拼接。

#### T-032 `color-scheme: dark`
- **主题值**：暗色下原生控件配色提示。
- **go_seo 现状**：MyGo 通过 `t.Dark` 与系统 `Preferences` 控制；`themeForMode`（`theme.go:221-236`）已处理。
- **改造建议**：无需改动；nb 暗色包确保 `Dark=true`（由 `buildPackTheme` 按 palette 自动设置，见 `theme.go:164-168`）。
- **分层/优先级**：L1 / P0。
- **验收**：`theme_gallery_test.go` 断言 `active.Dark == systemDark` 继续通过。

#### T-033 display font = Manrope / 数字字体现状
- **主题值**：规范未指定数字字体，要求 mono 用于数字。
- **go_seo 现状**：`displayFont()` 返回 Manrope 或正文字体（`theme.go:261-268`），大指标 22–30px 用它（`overview.go:524,686`）。
- **改造建议**：nb 主题将 `displayFont()` 改为等宽字体（T-002），与「数字/标签/编号用 mono」的主题纪律一致；其他主题保持 Manrope。
- **分层/优先级**：L2 / P1。
- **验收**：nb 主题四指标卡数字为等宽，个位与十位宽度一致。

#### T-034 主题切换入口（新增第 5 套包）
- **主题值**：规范本身不含主题切换 UI；这是 go_seo 的落地需求。
- **go_seo 现状**：`ThemeOptions()`（`theme.go:238-251`）返回 4 套；`renderThemeGallery`（`theme_gallery.go:6-47`）画 2 列卡片；`preferences.go:36-39` 校验非法 ID 回退 `ink-gold`。
- **改造建议**：在 `registerThemePacks()` 追加 `nb-brutal` 包（第 5 项）；同步更新 `TestThemePacks` 的期望列表与 `theme_gallery_test.go` 的遍历（已自动遍历 `themePacks`，但断言默认主题为石墨需保留）；`preferences.go` 的校验靠 map 自动生效。主题卡预览里用 nb 专属按钮 helper 让缩略图真实反映硬阴影。
- **分层/优先级**：L1 / P0。
- **验收**：设置页出现「新粗野主义」第 5 张卡；点击后落盘 `themeId:"nb-brutal"`；重启仍生效；四套旧主题截图不变。

---

## 2. 原子项：落地页组件（T-035 … T-066）

> 这些类多数属于 L0。凡标注「内层可用」的，建议在 `internal/ui/brutal.go` 里实现为 `func nbXxx(c *ui.Context, t *ui.Theme, …) ui.Element`，返回已应用样式的 Element；调用点用组合而非 CSS class。

#### T-035 `.nb-btn` 基础：2px 墨黑边框
- **主题值**：`border: 2px solid var(--nb-ink)`。
- **go_seo 现状**：`ui.PrimaryButton` 内部默认 1px `t.Border`（MyGo `widgets.go:152-185`），石墨主题下是浅灰；`theme_gallery.go:26` 等直接调用。
- **改造建议**：`nbPrimaryButton(c,label)` → `ui.PrimaryButton(c,label).Border(2, nbInk(c.Theme())).Radius(12).Shadow(4,4,0,0,nbInk(...)).Height(50).Padding(0,22).Gap(10)`。注意 `Border` 会叠在按钮内部样式之上，需检查 `styleButtonFace` 的 hover 覆盖不会冲掉边框。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题主按钮截图边框 2px 纯黑；其他主题按钮无变化。

#### T-036 `.nb-btn` 基础：黄底 + 黑字 + 50px 高 + 12px 圆角 + 15px/700 字
- **主题值**：`background:var(--nb-yellow); height:50px; color:var(--nb-ink); border-radius:12px; font-size:15px; font-weight:700; padding:0 22px; gap:10px; display:inline-flex; align-items:center; justify-content:center; text-decoration:none`。
- **go_seo 现状**：`ui.PrimaryButton`：`Padding(t.Space(1.5),t.Space(3.5))` 即 6px/14px，`Radius(t.Radius)` 6 或 10，`FontSize` 继承 `t.FontSize`，字重由文本决定；实测截图按钮约 32px 高、深灰实心白字。
- **改造建议**：nb helper 显式 `.Background(nbYellow).TextColor(nbInk).Height(50).Padding(0,22).Radius(12).Gap(10)`，子文本 `.FontSize(15).FontWeight(700)`。50px 高在工作台偏大：L1 建议降为 36–40px，L0 保持 50px（分层例外，记录两个常量 `nbBtnHHero=50` / `nbBtnHWork=38`）。
- **分层/优先级**：L1 / P0。
- **验收**：L0 按钮 50px、L1 按钮 38px；黄底黑字；截图可量。

#### T-037 `.nb-btn` 硬阴影 4px、无模糊
- **主题值**：`box-shadow: 4px 4px 0 var(--nb-ink)`。
- **go_seo 现状**：所有按钮无 shadow；卡片阴影是 `Shadow(0,1,3,0,cardShadow)`（`styles.go:13`），带 3px 模糊。
- **改造建议**：`.Shadow(4,4,0,0,nbInk(t))`。MyGo 的 `Shadow(x,y,blur,spread,color)` 支持 blur=0 锐利路径（源码 `internal/raster/raster.go:1201-1236`、`ui/shadow_test.go:20`），完全等价于 CSS 硬阴影。
- **分层/优先级**：L1 / P0。
- **验收**：按钮右下有清晰黑色 4px 偏移块，边缘锐利无渐变；截图放大可辨。

#### T-038 `.nb-btn:hover` 阴影 6px + 左上位移 2px
- **主题值**：`box-shadow:6px 6px 0; transform:translate(-2px,-2px); transition:.12s`。
- **go_seo 现状**：MyGo 按钮 hover 只换背景色（`widgets.go:193-205` 的 `styleButtonFace`），无位移。Element 有 `.Hovered()`、`.Translate(x,y)`、`.AnimateWith(...)`、`.Loop(...)`。
- **改造建议**：在 nb helper 内按状态绘制：`hover := b.Hovered()`；`offset := b.AnimateWith("nbHover", 1, 120*time.Millisecond, ui.EaseOut)`（减少动态时框架自动跳终态）；`b.Translate(-2*offset,-2*offset).Shadow(4+2*offset,4+2*offset,0,0,nbInk)`。注意 `.Shadow` 值也应随 offset 插值——MyGo 无直接 shadow 宽动画，可改为预置两层阴影 + Opacity 插值，或接受离散切换（更简单）。
- **分层/优先级**：L1 / P1。
- **验收**：鼠标悬停时按钮左上移动约 2px、阴影 6px；`Preferences{ReduceMotion:true}` 下瞬间到位、无动画；截图前后对比。

#### T-039 `.nb-btn:active` 阴影归零 + 右下位移 4px
- **主题值**：`box-shadow:0 0 0; transform:translate(4px,4px)`。
- **go_seo 现状**：MyGo pressed 只换背景（同上）。
- **改造建议**：`b.Pressed()` 时 `.Translate(4,4).NoShadow()`；释放后由动画回到静止态。与 T-038 共用 `offset` 状态机，避免三态逻辑散落。
- **分层/优先级**：L1 / P1。
- **验收**：按下时按钮「陷入」阴影消失且整体右下 4px；松开复位；触摸无粘滞。

#### T-040 `.nb-btn-sm`：38px / 3px 阴影 / 999px 胶囊 / 14px / 8px gap
- **主题值**：`height:38px; box-shadow:3px 3px 0; border-radius:999px; padding:0 14px; font-size:14px; gap:8px`；hover 阴影 5px。
- **go_seo 现状**：无 sm 封装；`shell.go:1007` 普通按钮 `.Padding(4,8).Radius(6)`。
- **改造建议**：`nbSmallButton()` helper；L0 严格 38px/胶囊；L1 用同一 helper 但高 32px、圆角 999 保持（「胶囊」是主题符号，成本低）。
- **分层/优先级**：L1 / P1。
- **验收**：语言切换/刷新/筛选等次按钮在 nb 主题下为黄底胶囊 + 3px 硬阴影（或透明底黑边胶囊，见 T-052 的层级纪律）。

#### T-041 `.nb-card`：白底 + 2px 黑边 + 5px 硬阴影 + 16px 圆角
- **主题值**：`background:var(--nb-paper); border:2px solid var(--nb-ink); box-shadow:5px 5px 0 var(--nb-ink); border-radius:16px`。
- **go_seo 现状**：`uiCard`（`styles.go:10-14`）：`Padding(20).Radius(12).Border(1,hairlineColor(t).Alpha(.55)).Shadow(0,1,3,0,cardShadow(t))`；20 个文件复用。
- **改造建议**：新建 `nbCard(c,t,fn)`（**不改 uiCard 本身**，避免影响其他 4 套主题）：`Radius(16).Border(2,nbInk(t)).Shadow(5,5,0,0,nbInk(t)).Background(cardColor(t))`；在 nb 主题下由 `uiCard` 内部按 `themeID` 分派到 nbCard，或在各页面按主题选择 helper。L2 数据表卡建议降为 `Shadow(0,0,0,0)`、`Radius(10)`、`Border(1,nbInk)`（数据卡弱风格）。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题概览四指标卡、研究方案卡出现 5px 黑影；表格卡无硬影；其他主题截图逐像素不变。

#### T-042 `.nb-lift` 静止旋转 `rotate(var(--r))`
- **主题值**：`transform:rotate(var(--r,0deg)); transition:transform .14s, box-shadow .14s`。
- **go_seo 现状**：无卡片旋转；MyGo 支持 `.Transform(ui.Rotation(deg))` / `.Rotate(deg)`。
- **改造建议**：`nbLift(c,t,deg,fn)` 包裹卡：`card.Transform(ui.Rotation(deg))`；注意 MyGo 的旋转**不改变布局尺寸**，相邻卡可能视觉重叠，需在 Grid 的 `Gap` 上补 4–6px。L1 工作台默认 `deg=0`（禁用），仅 L0 原则卡使用。
- **分层/优先级**：L0 / P2。
- **验收**：L0 三卡分别 -1° / 0.8° / -0.6°；工作台无倾斜卡片。

#### T-043 `.nb-lift:hover` 旋转归零 + 左上位移 3px + 阴影 8px
- **主题值**：hover 时 `box-shadow:8px 8px 0; transform:rotate(0) translate(-3px,-3px)`。
- **go_seo 现状**：无。
- **改造建议**：在 `nbLift` 内用 `Hovered()` 切换 rotation 到 0 并 `Translate(-3,-3)`，阴影 5→8；用 `AnimateWith` 140ms 过渡，ReduceMotion 下直接跳变。
- **分层/优先级**：L0 / P2。
- **验收**：hover 卡「摆正」并浮起；减动态偏好下无过渡。

#### T-044 `.nb-highlight` 黄底 + 3px 黑边 + 5px 硬影 + 14px 圆角
- **主题值**：`background:var(--nb-yellow); border:3px solid var(--nb-ink); box-shadow:5px 5px 0; border-radius:14px; padding:0 .14em; display:inline-block; transform:rotate(-1.5deg); box-decoration-break:clone`。
- **go_seo 现状**：无高亮组件；`ui.Text` 无段落内背景高亮 API，但可用 `ui.Row` 包裹文本作为「inline-block」高亮块。
- **改造建议**：`nbHighlight(c,text)` → `ui.Row(c).Background(nbYellow).Border(3,nbInk).Shadow(5,5,0,0,nbInk).Radius(14).Padding(0,4).Transform(ui.Rotation(-1.5))`，内含等宽/粗体文本。仅 L0 大标题使用；L1/L2 禁止（规范明确密集数据上方会干扰）。
- **分层/优先级**：L0 / P2。
- **验收**：L0 H1 第二行有旋转黄色马克笔块；工作台六张截图无高亮块。

#### T-045 `.nb-tag`：等宽胶囊标签
- **主题值**：`border:2px solid ink; background:yellow; color:ink; font-family:mono; letter-spacing:.08em; text-transform:uppercase; box-shadow:2px 2px 0; border-radius:999px; padding:5px 12px; font-size:12px; font-weight:700; display:inline-flex; gap:8px`。
- **go_seo 现状**：`tintedBadge(c,text,color)`（`theme.go:288-301`）：13% 透明底 + 同色字、`Radius(999)`、`Padding(2,8)`、`FontSize(11)`/`600`；另有 `ui.Badge`（16 处）。截图里两类药丸都是浅底细字。
- **改造建议**：`nbTag(c,text,color)`：`Radius(999).Border(2,nbInk).Shadow(2,2,0,0,nbInk).Padding(5,12).Font(nbMonoFont()).FontSize(12).FontWeight(700).LetterSpacing(1)`；字距用 1px 近似 0.08em。绿底 + 前置小圆点（T-047）是 L0 Hero 特例；内层用透明底 + 黑边版本（L1 弱风格）。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题下标签为清晰黑边黄底/浅底胶囊，文字等宽大写；`TestThemeContrast` 标签断言仍过。

#### T-046 `.nb-tag` 前置小圆点（绿底徽章）
- **主题值**：Hero 角标 `nb-tag` 前置小圆点，绿底。
- **go_seo 现状**：侧栏「当前站点」前有 6px 绿点（`shell.go:1060`），是最接近的复用点。
- **改造建议**：`nbTag` 增可选 dot 参数：`ui.Box(c).Size(6,6).Radius(999).Background(nbGreen)`；L0 用绿色背景胶囊；L1 的「连接状态」标签沿用现有绿点但不换胶囊底色。
- **分层/优先级**：L0 / P2。
- **验收**：Hero 角标有小绿点；工作台连接状态点不变。

#### T-047 `.nb-seg` 分段控件外框
- **主题值**：`box-shadow: inset 0 0 0 1.5px var(--nb-ink); background:transparent`。
- **go_seo 现状**：`ui.Segmented` 直接用主题默认（灰色浅底），截图里「7/28/90 天」「报告目录/研究历史/研究项目」是浅灰容器 + 白底选中项（`preview-research-history.png`）。项目共 20 处 `ui.Segmented`。
- **改造建议**：`nbSegments(c, &index, opts...)`：`ui.Segmented(c,...).Border(0,...).InsetShadow(0,0,0,1.5,nbInk(t)).Background(ui.Transparent)`。MyGo 的 `InsetShadow(0,0,0,1.5,color)` 正好等价于 inset box-shadow。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题分段控件为透明底 + 1.5px 墨黑内框；选中项黄底（T-048）；其他主题保持浅灰。

#### T-048 `.nb-seg-active` 选中项黄底黑字
- **主题值**：`background:var(--nb-yellow); color:var(--nb-ink); box-shadow:inset 0 0 0 1.5px ink`。
- **go_seo 现状**：选中 tab 为白底加粗（`preview-research-history.png`）或 `t.Accent.Alpha(.12)` 淡底（`shell.go:1017-1019`）。
- **改造建议**：nb 主题下选中项 `.Background(nbYellow).TextColor(nbInk)`，并保留内框；字重 700。
- **分层/优先级**：L1 / P0。
- **验收**：4 天/9 个子标签在 nb 主题下选中态为黄底黑字；`theme_gallery_test.go` 的按钮像素断言改为读取 nb 主题 Accent 黄。

#### T-049 `.nb-ctl` 控件边框 1.5px
- **主题值**：`border:1.5px solid var(--nb-ink); background:transparent`。
- **go_seo 现状**：`ui.TextInput`/`ui.Select` 默认 1px `t.Border` + `t.Surface` 底；项目 20 处 `ui.Select`，表单大量 `ui.TextInput`（`audit_forms.go:68-79` 等）。
- **改造建议**：nb 主题在 `buildPackTheme` 中把 `t.Border=nbInk`、`t.Surface=ui.Transparent`，并在需要的位置对返回 Element 补 `.Border(1.5,nbInk)`。注意 `ui.Select`/`TextInput` 的内部绘制可能依赖 Surface 非空；需实测，若透明底破坏可读性则保留白色底 + 黑边。
- **分层/优先级**：L1 / P0。
- **验收**：输入框/下拉框为白底 + 1.5px 黑边；占位符可读；键盘焦点环清晰。

#### T-050 `.nb-panel` 面板 2px 边框、透明底
- **主题值**：`border:2px solid var(--nb-ink); background:transparent`。
- **go_seo 现状**：`uiCard` 是白底 1px 淡边；抽屉是白底通高 + 细线（`action_layer.go`）。
- **改造建议**：nb 主题下弹层/抽屉容器 `.Border(2,nbInk).Background(nbPaper)`（抽屉不能真透明，否则被遮罩背景穿透导致不可读——这是 CSS 规范与桌面 UI 的差异，明确记录）；面板内部区块可用透明底 + 2px 黑边。
- **分层/优先级**：L1 / P1。
- **验收**：抽屉左缘 2px 黑线明显，内容不被背景干扰。

#### T-051 `.nb-btn-primary`（应用版）：1.5px 边框 + 2px 阴影
- **主题值**：`background:yellow; color:#111; border:1.5px solid ink; box-shadow:2px 2px 0; font-weight:600; transition:.12s`；hover 3px + (-1,-1)；active 0 阴影 + (2,2)。
- **go_seo 现状**：见 T-035–T-039。
- **改造建议**：L1 主按钮用这一套更克制的参数（1.5px/2px/3px），L0 用落地页版（2px/4px/6px）；共用状态机代码，参数做成常量表。
- **分层/优先级**：L1 / P0。
- **验收**：工作台按钮硬阴影 2px、hover 3px、按下归零（与 L0 的 4/6/0 分开断言）。

#### T-052 应用按钮变体：outline / secondary / ghost / destructive
- **主题值**：outline `border-1.5px ink bg-transparent hover:bg-ink/5`；secondary 黄底 1.5px hover `bg-[#ffd60a]/90`；ghost `hover:bg-ink/5`；destructive `bg-destructive`（红）。
- **go_seo 现状**：无变体封装；次按钮统一 `ui.Button`（白底 1px 灰边）；危险操作用 `t.Danger` 文字色（`settings.go` 审批、`research.go` 付费）。
- **改造建议**：`nbButton(c,label,variant)` 封装 4 变体；destructive 用 `t.Danger` 底色 + `nbInk` 文字（红底黑字需按主题校对比度，nb 主题下可指定 `#EF4444` + `#111`）。L3 场景保持原样，不强制换皮肤。
- **分层/优先级**：L1 / P1。
- **验收**：设置页审批按钮保持警示感；nb 主题下 outline 按钮为透明黑边；hover 出现 5% 墨色叠加。

#### T-053 `.nb-nav-active` 导航选中
- **主题值**：`background:yellow; color:#111; box-shadow:inset 0 0 0 2px ink`。
- **go_seo 现状**：宽屏用 `ui.SidebarItem`（`shell.go:1046-1054`），选中态由 MyGo 内部主题 Accent 控制；窄屏按钮选中为 `t.Accent.Alpha(.12)`（`shell.go:1017-1019`）；截图中选中项为浅灰圆角底。
- **改造建议**：nb 主题下 `t.Accent=#FFD60A` 已能让原生 SidebarItem 选中底色变黄；文字色用 `t.AccentText=#111`；窄屏按钮链补 `.Background(nbYellow).TextColor(nbInk)`；选中项内框 2px 墨黑用 InsetShadow 叠加（若原生控件内部绘制冲突，改为外层 Row 包裹）。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题侧栏选中项黄底黑字 + 2px 内框；窄屏 tab 同步；其他主题不变。

#### T-054 `.nb-logo` 圆形 logo
- **主题值**：`border:2px solid ink; border-radius:9999px`。
- **go_seo 现状**：Logo 是 24/30px 圆角方块 + 蓝色渐变 + 白字 S（`shell.go:1000-1004,1037-1039`）。
- **改造建议**：nb 主题下 Logo `Radius(999).Border(2,nbInk).Background(nbYellow).TextColor(nbInk)`，去掉渐变；保留字母 S（MyGo SEO 品牌资产不丢）。L0 可用品牌名全字。
- **分层/优先级**：L1 / P1。
- **验收**：nb 主题 Logo 为黄底黑边圆形；原三主题 Logo 渐变不变。

#### T-055 `.nb-pop` 弹出层
- **主题值**：`background:paper; border:2px solid ink; box-shadow:4px 4px 0 ink`。
- **go_seo 现状**：右侧抽屉/浮层由 `action_layer.go` 管理，阴影浅色 rgba(0,0,0,.15)、深色 .38（:75-77），遮罩 rgba(0,0,0,.30)（:94）；截图抽屉左缘细线、无硬影。
- **改造建议**：nb 主题浮层 `.Border(2,nbInk).Shadow(4,4,0,0,nbInk)`；**保留半透明遮罩**（桌面 UX 必需，不改 opacity），仅边框/阴影风格化。图表 tooltip 用同款但阴影 2px。
- **分层/优先级**：L1 / P1。
- **验收**：nb 主题抽屉/站点选择器弹出层有 4px 硬影；遮罩仍能区分层级；焦点不被阴影遮挡。

#### T-056 `.nb-tap` 触控目标 ≥40×40
- **主题值**：`min-height:40px; min-width:40px`（触屏下），`.nb-tap-x::after` 热区外扩 11px。
- **go_seo 现状**：MyGo 无热区 API（`HitTest` 只能改命中判定）；项目未显式设 min size；截图复选框约 14px、按钮约 32px。
- **改造建议**：nb helper 中 `.MinWidth(40).MinHeight(40)`，仅当 `c.Preferences().PointerCoarse` 为 true 时（MyGo `Preferences.Pointer` 系列字段）；小复选框用 `.Padding(11)` 或 `HitTest` 扩热区。不要无条件放大——桌面密度会崩。
- **分层/优先级**：L1 / P1。
- **验收**：`ui.TesterOptions{PointerCoarse:true}` 模拟下按钮命中 ≥40px；桌面密度不变；命中测试覆盖外扩区。

#### T-057 `.nb-check` 自定义复选框 18×18
- **主题值**：`appearance:none; 18×18; border:2px ink; radius:5px; background:transparent`，选中黄底 + SVG 勾（stroke #111, 2.4px），半选黄底 + 横线，focus-visible 2px 墨环 + 2px offset。
- **go_seo 现状**：`ui.Checkbox` 原生控件（10 处），截图中 14×14px 深石墨实心方块 + 白勾（选中）、1px 灰边空框（未选）。
- **改造建议**：`CheckboxBase` 自绘或 `ui.Checkbox(...).Border(2,nbInk).Radius(5).MinWidth(18).MinHeight(18)`；勾色用 `nbInk`；选中底色 `nbYellow`。半选态用 `ui.CheckboxState` + 自绘横线（MyGo 支持 indeterminate）。nb 主题在 `buildPackTheme` 中把 `t.Accent=#FFD60A`、`t.AccentText=#111` 即可让原生勾变黑。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题复选框为 18px 黑边黄底黑勾；半选有横线；键盘焦点环可见；T-056 的粗指针热区生效。

#### T-058 `.nb-dim.is-loading` 加载态降透明度
- **主题值**：内容 `.6` 透明度，延迟 .25s，边框保持；快速加载不变暗。
- **go_seo 现状**：`emptyState(StatusLoading,…)` 是整张卡（`styles.go:39-62`）；`renderStatus` 显示「加载中」徽章（`sites.go:356-362`）；无局部淡出。
- **改造建议**：nb helper `nbDim(c, loading, fn)`：内容容器 `.Opacity(b.AnimateWith("nbDim", loading?0.6:1, 400ms, …))`，延迟 250ms 由 `AnimateWith` 的 `Delay` 或 `time.AfterFunc` 实现；框架在 ReduceMotion 下跳到终态（淡入仍可用 NonMotion 例外，但要克制）。仅 nb 主题启用，避免改变现有加载态语义。
- **分层/优先级**：L1 / P1。
- **验收**：>250ms 的加载操作内容降到 0.6、边框不变；<250ms 无可见闪烁；减动态下立即到位。

#### T-059 骨架屏 `animate-pulse`
- **主题值**：`h-full rounded bg-ink/5 animate-pulse`。
- **go_seo 现状**：无骨架屏；加载态用同一个 emptyState 卡。
- **改造建议**：低优先级：**不建议为纯风格引入骨架屏**（项目现有加载语义已清晰，且 fake provider 数据加载很快）；若未来确有长加载，用 `ui.Box().Background(nbInk(t).Alpha(.05)).Radius(6)` + `Animate` 透明度呼吸，ReduceMotion 下静态。
- **分层/优先级**：L2 / P2（可不做，记录理由）。
- **验收**：不做项无需验收；若实现，需有截图与减动态断言。

#### T-060 焦点环（落地页版）
- **主题值**：`a:focus-visible, button:focus-visible { outline:3px solid var(--nb-blue); outline-offset:3px }`。
- **go_seo 现状**：`buildPackTheme` 设 `FocusRingWidth=3`、`FocusRingOffset=2`、`Focus=p.Accent`（`theme.go:188-192`）；非朱砂主题 Focus 为品牌色。
- **改造建议**：nb 主题 `Focus=#3D5AFE`、`FocusRingWidth=3`、`FocusRingOffset=3`（L0）或 2（L1）；用 `FocusVisible()` 保证仅键盘显示。
- **分层/优先级**：L1 / P1。
- **验收**：Tab 导航时焦点环为蓝色 3px；鼠标点击不出现焦点环；`TestThemeContrast` 焦点 ≥3:1 通过（蓝对白约 5.6:1）。

#### T-061 焦点环（应用版）
- **主题值**：`:focus-visible { outline:2px solid var(--nb-ink); outline-offset:2px }`；表格行 -2px offset。
- **go_seo 现状**：同上，集中设置；表格行用 `Row`（`reports.go` 等）。
- **改造建议**：nb 主题 L1 焦点环改墨黑 2px/2px（L0 蓝色只在外层页）；暗色下用 `#ECECEC` 保证可见。表格行 `.FocusRingOffset(-2)`。
- **分层/优先级**：L1 / P1。
- **验收**：L1 键盘焦点为黑环；暗色为亮环；表格行焦点贴边。

#### T-062 滚动条 6px
- **主题值**：宽高 6px，thumb `rgba(0,0,0,.16)`，hover `rgba(0,0,0,.30)`，圆角 10px。
- **go_seo 现状**：`ScrollbarWidth=8`（`theme.go:187`），scrollbar 色为 Muted.Alpha(.35)；nb 主题可覆盖。
- **改造建议**：nb 主题 `ScrollbarWidth=6`、`Scrollbar=nbInk(t).Alpha(.16)`、`ScrollbarStyle` 设 hover 色 `Alpha(.30)` 与圆角（MyGo `ScrollbarStyle` 支持 Thumb/Hover/Track/Radius，见 theme.go:73 注释）。
- **分层/优先级**：L1 / P2。
- **验收**：nb 主题滚动条更细、黑灰半透明；其他主题 8px 不变。

#### T-063 滚动字幕跑马灯容器
- **主题值**：黑底黄字，`nb-marquee-track` 36s 线性无限滚动，7 项重复两遍。
- **go_seo 现状**：无；工作台无此类装饰条。
- **改造建议**：仅 L0：`ui.Row` + `Clip()` + 子元素 `Translate(-width * Loop(...))`；用 `p.Loop("marquee",36s,ui.Linear)` 做线性循环（ReduceMotion 下框架直接跳终态——但无限循环跳终态会停在偏移末尾，需手动 guard：`if c.Preferences().ReduceMotion { 不位移 }`）。
- **分层/优先级**：L0 / P2。
- **验收**：L0 顶部条 36s 循环；系统开启减动态后静止且内容可读；工作台六张截图无跑马灯。

#### T-064 `nb-yellow-edge` / 徽章边框例外
- **主题值**：徽章未读圆标黄底 `border-1.5px ink`，changelog 圆标用 `nb-yellow-edge`；dark 下 `.dark .nb-yellow-edge { border-color:#111 }`。
- **go_seo 现状**：`renderStatus` 的 `ui.Badge` 无底色（`sites.go:359`）；`tintedBadge` 有淡底无边框（`theme.go:288-301`）。
- **改造建议**：nb 主题下给「未读/新」徽章做 `nbCountBadge`：`Background(nbYellow).Border(1.5,nbInk).Radius(999).FontFeatures("tnum")`；暗色例外用固定 `#111`（黄底上黑边对比强）。
- **分层/优先级**：L1 / P1。
- **验收**：nb 主题有未读徽章时黄底黑边；暗色下边框仍黑；数字等宽。

#### T-065 `Stripes` 警示条（主题手势延伸）
- **主题值**：规范未直接写条纹，但新粗野主义常用；assets 的滚动字幕黑底黄字是同类视觉。
- **go_seo 现状**：无；MyGo 提供 `.Stripes(color,width,gap,angle)`（`element.go:1665-1669`）。
- **改造建议**：**明确不做**——go_seo 的审批/费用场景已经用警示色与文案表达，斜条纹会稀释严肃性。记录在案防止后续「补全风格」时误加。
- **分层/优先级**：L3 / P2（不实施）。
- **验收**：无。

#### T-066 卡片配色节奏（原则卡 黄/粉/绿 与功能卡四色循环）
- **主题值**：原则卡背景 yellow/pink/green，`--r` -1°/0.8°/-0.6°；20 功能卡 slug 徽章按 yellow→blue→pink→green 循环。
- **go_seo 现状**：无等价组件；go_seo 的卡片列表用同一 `uiCard` 白底。
- **改造建议**：L0 实现 `nbPrinciplesCard(index)` 与 `nbFeatureCard(index)`，颜色由 `index%4` 取 `Palette.BrutalYellow/Blue/Pink/Green`。L1 工作台**不循环卡片底色**——信息按语义分组而非按序号装饰；仅在「研究方案」这类选择卡可用极淡底色（5% alpha）区分。
- **分层/优先级**：L0 / P2。
- **验收**：L0 三原则卡颜色与旋转角精确；L1 不出现彩色底卡片循环。

---

## 3. 原子项：应用组件与布局密度（T-067 … T-100）

> 这一节是把规范「应用 CSS」栏目逐条翻译成 MyGo 侧写法。凡涉及主题级默认值（Border/Surface/Accent/Radius/Focus 等），落点都是 `buildPackTheme`（`theme.go:161-200`）；凡涉及单个元素，落点都是 `internal/ui/brutal.go` 的 helper。

#### T-067 `.nb-shell`：侧栏 2px 右边框
- **主题值**：`background:var(--nb-paper); border-right:2px solid var(--nb-ink)`。
- **go_seo 现状**：`shell.go:1033-1035` 侧栏 `Width(236)` + `BorderWidth(0,1,0,0).BorderColor(hairlineColor(t))` + 渐变底。
- **改造建议**：nb 主题分支改为 `.BorderWidth(0,2,0,0).BorderColor(nbInk(t)).Background(nbPaper(t))`，去掉渐变。宽度保留 236px（规范应用侧栏 240px，差异 4px 不影响，见 T-081）。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题侧栏右边一条 2px 黑线；石墨侧栏仍为 1px 灰线 + 渐变。

#### T-068 `.nb-canvas`：画布纯白
- **主题值**：`background:var(--nb-paper)`。
- **go_seo 现状**：`Shell.Render` 用 `Background(t.Background)`（`shell.go:960,965`）。
- **改造建议**：nb 主题 `t.Background=#FFFFFF`（内层），`Card=#FFFFFF`；两者靠 2px 描边区分层级。外层 L0 用 `#fff4dc`。
- **分层/优先级**：L1 / P0。
- **验收**：nb 主题内容区纯白；点阵不出现。

#### T-069 `.nb-panel`（应用版）：透明底 2px 边框
- **主题值**：`background:transparent; border:2px solid var(--nb-ink)`。
- **go_seo 现状**：`uiCard` 白底（`styles.go:10-14`），无透明面板概念。
- **改造建议**：nb 面板用于「卡片内分组区块」（如 AI 工作台的证据折叠块），用 `ui.Column(...).Background(ui.Transparent).Border(2,nbInk(t)).Radius(8)`；最外层卡仍白底（T-041），避免透明嵌套导致边界不清。
- **分层/优先级**：L1 / P1。
- **验收**：nb 主题下区块间有清晰 2px 黑框，不出现两层半透明叠加。

#### T-070 导航选中图标色 `#111`
- **主题值**：侧栏选中项图标 `text-[#111]`，未选图标 `text-muted-foreground/60`。
- **go_seo 现状**：`panelIcon` SVG 由 `ui.SidebarItem` 内部着色；未选为 `t.TextMuted`（`shell.go:1046-1051`）。
- **改造建议**：nb 主题下 `t.AccentText=#111` 已覆盖选中图标；未选图标用 `nbInk(t).Alpha(.6)`（若原生控件不可单独设置，接受默认 TextMuted）。
- **分层/优先级**：L1 / P1。
- **验收**：nb 主题选中项图标为黑；未选为灰。

#### T-071 表格行 hover 过渡 0.15s
- **主题值**：`tr { transition:background-color .15s ease }`，hover 变色。
- **go_seo 现状**：表格是 `ui.Row` 手绘（`overview.go:734-748`、`reports.go:319-325`、`rankings.go:195-216`），无 hover 背景变化；截图表格行为白底无交互反馈。
- **改造建议**：nb helper `nbTableRow(c,t,fn)`：`Background(hover ? nbYellow.Alpha(.10) : ui.Transparent)`，用 `AnimateColor("rowBg", target, 150ms)` 过渡；ReduceMotion 下瞬时。
- **分层/优先级**：L2 / P1。
- **验收**：鼠标悬停表格行出现淡黄底，150ms 淡入；截图可辨；键盘焦点行同样高亮。

#### T-072 表格 hover 变体（ink/5、ink/10、muted/30|40|50）
- **主题值**：应用 CSS 列出多档 hover 强度。
- **go_seo 现状**：无 hover 变体，依赖 MyGo 默认。
- **改造建议**：**统一为一档** `nbYellow.Alpha(.10)`（T-071），不实现 6 种变体——规范列出的变体来自 shadcn 不同组件的历史叠加，在自绘 UI 中制造不一致。记录此取舍。
- **分层/优先级**：L2 / P1（决策项）。
- **验收**：全应用表格 hover 色一致；无一处例外。

#### T-073 表头 `border-b border-border`
- **主题值**：表头底部一条边框。
- **go_seo 现状**：`overviewTableCard` 表头 `Background(subtleColor(t))` + `ui.Divider` 行间（`overview.go:727-735`），表头下无专门描边。
- **改造建议**：nb 主题表头容器 `.BorderWidth(0,0,2,0).BorderColor(nbInk(t))`，与 2px 主题一致。
- **分层/优先级**：L2 / P1。
- **验收**：表头与数据行之间 2px 黑线。

#### T-074 更新提醒徽章 `#ef4444` 红底白字
- **主题值**：`absolute -top-2.5 right-3 px-1.5 rounded-full bg-[#ef4444] border-1.5 border-ink text-xs font-bold text-white`。
- **go_seo 现状**：`renderStatus` 用文字色 `t.Danger`，无实心红徽章；「警报」分区统计卡用 `t.Danger`（`alerts.go:52-54`）。
- **改造建议**：仅 nb 主题为「未处理警报数」做 `nbAlertCountBadge`：`Background(ui.Hex("#EF4444")).Border(1.5,nbInk).TextColor(ui.Hex("#FFFFFF")).Radius(999).FontSize(12).FontWeight(700)`；放在导航项右上（MyGo `Absolute/Top/Right` 可用）。
- **分层/优先级**：L1 / P1。
- **验收**：有失败任务时导航出现红底黑边数字徽章；无警报时不显示；红底白字对比约 3.8:1（小字需复核，必要时加粗到 13px 或用 `#DC2626`）。

#### T-075 changelog 未读圆标（黄底 + tabular-nums）
- **主题值**：`min-w-[20px] h-5 px-1.5 rounded-full bg-[#ffd60a] border-1.5 border-ink nb-yellow-edge text-xs font-bold text-[#111] tabular-nums`。
- **go_seo 现状**：无 changelog 面板；「分析中心」研究历史有 4 条记录但无未读数字。
- **改造建议**：若未来加「更新/变更日志」入口，复用 T-064 的 `nbCountBadge` 并加 `.FontFeatures("tnum")`；当前不新增功能。
- **分层/优先级**：L1 / P2（预留，不实施）。
- **验收**：无。

#### T-076 提示气泡 nudge（黄底 + 三角箭头）
- **主题值**：`bg-[#ffd60a] text-[#111] border-2 border-ink rounded-lg shadow-3 animate-nudge`，CSS 三角箭头 `border-x-8 transparent + border-t-8 ink`。
- **go_seo 现状**：`ui.Tooltip` 用主题 Inverse 深色气泡；`action_layer.go` 无 nudge。
- **改造建议**：nb 主题 `TooltipBase` 自绘：`Background(nbYellow).Border(2,nbInk).Shadow(3,3,0,0,nbInk).Radius(8)` + 小三角用 `Painter` 画 `Path`（`MoveTo/LineTo`）填充墨色；`animate-nudge` 用 `AnimateWith` 做轻微上下浮动，ReduceMotion 下静止。工作台中仅用于首次使用引导，不做频繁打扰。
- **分层/优先级**：L1 / P2。
- **验收**：nb 主题 tooltip 是黄底黑边硬影；箭头指向目标；减动态下无浮动。

#### T-077 标签 chip：`max-w-[140px] truncate`
- **主题值**：`max-w-140 truncate px-2 py-.5 rounded-md border border-border bg-muted/60 text-11 font-medium`；hover 变黑边黄底黑字。
- **go_seo 现状**：站点标签/分组 chip 用 `tintedBadge`（淡底同色字，`theme.go:288-301`）；截图 projects 卡右上是灰色药丸「本地研究」。
- **改造建议**：nb 主题 `tagChip`：`MaxWidth(140).Radius(6).Border(1,nbInk).Background(subtleColor(t)).FontSize(11).FontWeight(500)`；hover 切黄底黑字。保留截断行为（中文长标签省略号）。
- **分层/优先级**：L1 / P1。
- **验收**：长标签截断不撑破卡片；hover 变黄；其他主题 chip 不变。

#### T-078 卡片选中 `ring-2 ring-blue-500`
- **主题值**：选中卡用 2px 蓝色 ring；未选 hover 位移 + 4px 硬影。
- **go_seo 现状**：`theme_gallery.go:14-18` 选中主题卡 `Border(2,t.Accent)`；研究方案卡选中态未见明显 ring（`preview-research-hub.png`）。
- **改造建议**：nb 主题选中卡用 `nbBlue` 2px ring（对应 T-011），与黄底激活态区分：黄色=「当前/启用」，蓝色=「选中待操作」。两者语义不混用。
- **分层/优先级**：L1 / P1。
- **验收**：nb 主题下主题卡选中为蓝环、导航选中为黄底；截图可分辨两种语义。

#### T-079 未选卡片 hover 位移 + 4px 硬影
- **主题值**：`-translate-x-px -translate-y-px shadow-4`。
- **go_seo 现状**：卡片无 hover 位移；主题卡 `Border(1)` 静态。
- **改造建议**：nb 主题卡片 hover `.Translate(-1,-1).Shadow(4,4,0,0,nbInk)`，150ms；与 T-043 的 L0 大幅 lift 区分。
- **分层/优先级**：L1 / P1。
- **验收**：hover 有轻微浮起；不造成网格重排（旋转/位移不改变布局，MyGo 特性）。

#### T-080 应用字号分布（12/14/11/12/13px）
- **主题值**：应用常用 `text-xs` 12 / `text-sm` 14 / `text-[11px]` / `[12px]` / `[13px]`。
- **go_seo 现状**：表头 11、单元格 12、侧栏 13、紧凑元信息 10–11（`overview.go:730,738`、`shell.go:1042-1043`、`rankings.go:198,212`），与设计一致（截图确认）。
- **改造建议**：**保持现状**；nb 主题只把等宽字体用于标签/数字/编号（T-002/T-033），不动字号阶梯。记录「密度已达标」结论，避免无谓改动。
- **分层/优先级**：L2 / P0（决策项）。
- **验收**：nb 主题截图行高与旧主题一致，不出现文字溢出/截断。

#### T-081 侧栏宽度 240px（go_seo 236px）
- **主题值**：JS `w-60` = 240px；落地页模拟 `w-56` = 224px。
- **go_seo 现状**：`shell.go:1033` 固定 236px。
- **改造建议**：不因主题改宽度；236 与 240 差 4px，视觉等价且现有截图布局验证过。若做 L0 模拟窗口，可用 224px。
- **分层/优先级**：L1 / P2（不实施）。
- **验收**：无布局回归。

#### T-082 导航项 padding/icon 规格
- **主题值**：`flex items-center w-full px-3 py-2 rounded-lg text-13 font-semibold`；图标 18×18、stroke 1.75；未选灰、选中黄底黑图标。
- **go_seo 现状**：使用 `ui.SidebarItem`（`shell.go:1050`），图标 SVG 20×20、stroke 1.5（`icons.go:6`）；字体 13px（主题默认）。
- **改造建议**：nb 主题下把 `icons.go:6` 的 stroke 改为 1.75 **仅对 nb 包**（helper 参数化），圆角 `Radius(8)`；其余保持不变。
- **分层/优先级**：L1 / P1。
- **验收**：nb 主题侧栏图标略粗、圆角 8px；其他主题图标不变。

#### T-083 站点卡：`rounded-xl border-2 border-ink` + 底部 28px 图表区
- **主题值**：站点卡 `flex flex-col h-full rounded-xl border-2 border-ink`，内部 `px-4 pt-4`、`px-4 pb-4 h-28` 图表区。
- **go_seo 现状**：`sites.go` 站点列表用 `uiCard`/`tintedBadge`，无内置迷你曲线（六张截图无图表）。
- **改造建议**：若未来补「站点组合卡 + sparkline」，用 nbCard（T-041）+ 高 112px 的 `chart.Plot`；当前只是规范储备，不新增数据接口。
- **分层/优先级**：L2 / P2（预留）。
- **验收**：无。

#### T-084 数字缩写 `ze()`：1e6→M、1e3→k、去 .0
- **主题值**：`>=1e6 → (x/1e6).toFixed(1)+"M"`（去 `.0`）；`>=1e3 → k`；否则原值。
- **go_seo 现状**：`formatCount`（`overview.go:758-778`）用千位逗号（如 `3,600`），`formatPercent`/`formatPosition` 一位小数。无 M/k 缩写；数字字体为非等宽 Manrope。
- **改造建议**：nb 主题下新增 `formatCompact()` 用于**指标卡大数字**（显示为 3.6k / 255.1k，贴近规范），表格仍用 `formatCount` 保证精确；输出配 `.FontFeatures("tnum")`。注意不要改变报告 JSON 数值，只是显示层。
- **分层/优先级**：L2 / P1。
- **验收**：nb 主题指标卡 ≥1000 显示 k、≥1e6 显示 M，无 `.0` 尾巴；表格数字不变；`Test` 覆盖 999/1000/1e6 边界。

#### T-085 topic graph 文本 `fill:var(--nb-ink)`
- **主题值**：SVG 图节点文字用墨色，字体继承。
- **go_seo 现状**：`renderAIGraph`（`ai_run_graph.go:41-146`）用 `t.Accent`/`t.TextMuted` 着色节点文字，非墨色固定值。
- **改造建议**：nb 主题下节点文字改用 `nbInk(t)`（浅色 #111 / 暗色 #ece）。图中连线也用墨色 1.5px（当前 1.5px 已符合 width，见 :114-126）。
- **分层/优先级**：L2 / P1。
- **验收**：nb 主题依赖图文字为墨色；选中节点仍黄底黑字（T-087）。

#### T-086 topic graph 节点 rect：白底 + 墨边
- **主题值**：`fill:var(--nb-paper); stroke:var(--nb-ink)`。
- **go_seo 现状**：`renderAIGraph` 节点是 `ui.Button` 定位，选中底色 `t.Accent.Alpha(.14)`（:132），未选无明确边框。
- **改造建议**：nb 主题节点 `.Background(nbPaper).Border(2,nbInk).Radius(6)`；选中态黄底（`t.Accent` 已经是黄色）黑字。
- **分层/优先级**：L2 / P1。
- **验收**：依赖图节点呈贴纸感；连线不被遮挡。

#### T-087 选中节点黄底黑边
- **主题值**：选中节点黄底 + `#111` 描边。
- **go_seo 现状**：`t.Accent.Alpha(.14)` 淡色底（`ai_run_graph.go:132`）。
- **改造建议**：nb 主题选中节点 `.Background(nbYellow).Border(2,nbInk).TextColor(nbInk)`。
- **分层/优先级**：L2 / P1。
- **验收**：选中节点在依赖图中一眼可辨；非 nb 主题淡底保持。

#### T-088 depth-2 节点描边 30% 透明度
- **主题值**：二层节点描边 30% 透明度。
- **go_seo 现状**：`renderAIGraph` 无 depth 概念（按依赖顺序绘制），无透明度分级。
- **改造建议**：若未来按深度渲染，用 `nbInk(t).Alpha(.3)`；当前不造 depth 数据。记录为「已有替代语义（角色/状态标签），暂不引入」。
- **分层/优先级**：L2 / P2（不实施）。
- **验收**：无。

#### T-089 触屏隐藏操作按钮 opacity .6
- **主题值**：`@media (pointer:coarse)` 隐藏操作按钮强制 `opacity:.6`。
- **go_seo 现状**：无触屏专属样式；桌面工作台为主，`compactLayout` 只处理窄窗口。
- **改造建议**：nb 主题下粗指针时 `.Opacity(.6)` 用于次要操作按钮，主按钮不降透明（避免误触/可读性冲突）；与 T-056 热区配合。
- **分层/优先级**：L1 / P2。
- **验收**：粗指针模拟下次要按钮可见但弱化；主按钮全强度。

#### T-090 tooltip 圆角 8px
- **主题值**：图表 tooltip `rounded-lg px-3 py-2 text-xs`（8px 圆角）。
- **go_seo 现状**：`ui.Tooltip` 默认主题 Inverse 气泡；无图表 tooltip（图表仅静态曲线）。
- **改造建议**：nb 主题 `TooltipBase().Radius(8).Padding(8,12).FontSize(12)` + T-076 的黄底黑边；未来图表 hover 时复用。
- **分层/优先级**：L2 / P1。
- **验收**：nb 主题 tooltip 圆角 8px、字号 12px。

#### T-091 菜单浮层圆角 12px
- **主题值**：菜单 `absolute right-2 top-11 w-64 rounded-xl p-2.5 z-30 text-xs`（12px 圆角、256px 宽）。
- **go_seo 现状**：站点选择器菜单在 `shell.go:1217-1264`，白底细边、约 300px 宽（`preview` 截图），圆角小。
- **改造建议**：nb 主题菜单 `.Radius(12).Width(256).Border(2,nbInk).Shadow(4,4,0,0,nbInk)`；宽 256px 可能截断长站点域名，允许 MaxWidth 自适应到 320px 并记录例外。
- **分层/优先级**：L1 / P1。
- **验收**：菜单 12px 圆角、2px 黑边、4px 硬影；长域名不丢字（可省略号 + Tooltip）。

#### T-092 阴影位移层级表（2/3/4/5/8/10px）
- **主题值**：2px（tag/primary）、3px（按钮/nudge）、4px（落地按钮/pop）、5px（card/highlight）、8px（lift hover/卡 hover）、10px（CTA 大容器）。
- **go_seo 现状**：卡片 `Shadow(0,1,3,0,cardShadow)`（`styles.go:13`）、空态 `Shadow(0,2,8,0,cardShadow)`（:53），均为模糊阴影；按钮无阴影。
- **改造建议**：建立 `internal/ui/brutal.go` 常量表 `nbShadow2/3/4/5/8/10`，统一 `Shadow(d,d,0,0,nbInk)`；按组件分配层级；`cardShadow(t)` 的模糊阴影只保留给其他四套主题。L2 数据卡用 0（T-041）。
- **分层/优先级**：L1 / P0。
- **验收**：常量表存在且被所有 nb helper 引用；无散落的 `Shadow(...,blur>0,...)` 出现在 nb 分支。

#### T-093 表格数字右对齐 + tabular-nums
- **主题值**：`:is(td,th):is(.text-right,.text-center)` 启用 `tabular-nums`，数字列右对齐。
- **go_seo 现状**：**两项都缺失**（调研确认全项目无 `FontFeatures("tnum")`、无 `TextAlign(ui.Right)`；`overview.go:736-744` 全列 `Grow` 左对齐）。
- **改造建议**：在 `overviewTableCard`、`renderReportTable`、`renderRankTable` 的单元格上按 `weights` 之外的 `align` 元数据设置 `.TextAlign(ui.Right).FontFeatures("tnum")`（MyGo `FontFeatures("tnum")` 已支持，源码 `element.go:1962-1969`）。仅改 nb 主题分支或用主题判断统一开启——数字表对四套主题都有益，建议直接全主题开启（不改变布局宽度）。
- **分层/优先级**：L2 / P0。
- **验收**：截图数字列小数点对齐；`ui.Tester` 量测同一列数字宽度一致；报告表格不出现右对齐导致的表头错位。

#### T-094 应用具名字号类
- **主题值**：`text-2xl` 24/2rem、`text-base` 16/1.5、`text-lg` 18/1.75、`text-sm` 14/1.25、`text-xs` 12/1rem。
- **go_seo 现状**：标题 `FontSize(26)`/`22`（`shell.go:1180-1182`），分区标题 15（`styles.go:19`），空态标题 20（:56）。
- **改造建议**：nb 主题不强行改标题尺寸（26/22 已接近 24）；把分区标题 15→16、空态 20→18，向规范靠拢；L0 用 T-101 的大标题。
- **分层/优先级**：L1 / P2。
- **验收**：标题层级清晰；无文字溢出。

#### T-095 数据 span 的 tabular-nums
- **主题值**：所有数据 span 用 `tabular-nums`。
- **go_seo 现状**：大指标 `.Font(displayFont())`（`overview.go:524`）无 tnum。
- **改造建议**：`overviewMetric`、`overviewMetricPlain` 的数值文本 `.FontFeatures("tnum")`；nb 主题下配合 nbMonoFont；四套主题都加（纯增益）。
- **分层/优先级**：L2 / P0。
- **验收**：数值变化（如 9→8）时字符宽度不跳动；截图/单测验证。

#### T-096 侧栏分组标题 mono 10px uppercase tracking-wider
- **主题值**：`font-mono text-[10px] uppercase tracking-wider font-semibold text-muted-foreground`，用于 Pages/Keywords/Segments/Bing/Yandex/Tools。
- **go_seo 现状**：侧栏分组标题「工作台/运营/自动化/知识与能力/系统」是 11px 灰字，无等宽/大写（`shell.go:1048` 的 `ui.SidebarSection` 内部渲染）。
- **改造建议**：nb 主题下若 `ui.SidebarSection` 不支持自定义标题样式，用自建 `nbSidebarGroup` 替代：`.Font(nbMonoFont()).FontSize(10).LetterSpacing(.8).TextColor(nbInk(t).Alpha(.6))`；中文分组名保持原字（大写无意义，仅字距生效）。
- **分层/优先级**：L1 / P1。
- **验收**：分组标题明显是小号等宽字；侧栏导航仍可点击、无障碍树保留 `RoleTreeItem`。

#### T-097 涨跌百分比 `text-[9.5px] font-medium tabular-nums`
- **主题值**：涨跌百分比 9.5px、500 字重、tabular。
- **go_seo 现状**：`overview.go:525` 用 11px/500，`:687` 用 10px；无 tnum。
- **改造建议**：nb 主题 L2 保持 11px（中文可读性优先于像素级复刻 9.5px），但加 tnum 与等宽字体；箭头从 ↑↓ 改 ▲▼（T-134）。
- **分层/优先级**：L2 / P0。
- **验收**：nb 主题涨跌文本等宽、小数点对齐；尺寸不低于 10px。

#### T-098 品牌字 `font-extrabold tracking-tight`
- **主题值**：品牌字 16px（导航）/13px（应用侧栏），800 字重，-0.025em。
- **go_seo 现状**：侧栏品牌「MyGo SEO」13px/600（`shell.go:1042`），窄屏 14px/600（:1004）；非 800。
- **改造建议**：nb 主题品牌字改 800、`LetterSpacing(-0.325)`（13×.025）；保留中文不压字距。Logo 见 T-054。
- **分层/优先级**：L1 / P1。
- **验收**：nb 主题品牌字更粗；中文不糊。

#### T-099 `font-bold text-[12px]` 指标数值/头像
- **主题值**：模拟 UI 指标数值、slug 徽章、头像用 700/12px。
- **go_seo 现状**：指标数值 28px/600（`overview.go:524`）；头像无。
- **改造建议**：nb 主题大指标字重 700（与主题「重」一致），小卡指标 22px/700；不把大数字降到 12px（语义层级不同）。
- **分层/优先级**：L2 / P1。
- **验收**：数字更重且不溢出卡片。

#### T-100 应用深色例外汇总（nb 相关）
- **主题值**：`.dark .nb-nav-active` / `.nb-seg-active` 内框固定 `#111`；`.dark .nb-btn-primary` / `.nb-yellow-edge` 边框固定 `#111`，ring 色固定 `#111`。
- **go_seo 现状**：已有暗色例外但对象不同：浮层阴影 rgba(0,0,0,.38)（`action_layer.go:75-77`）、朱砂主题独立 Radius/FontSize（`theme.go:190-198`）、选区色 `#69717A`（:196）；`tintedBadge` 朱砂特判（:292-296）。
- **改造建议**：在 `brutal.go` 用 `nbStroke(t)` 统一返回：**亮色 `#111`，暗色仍 `#111`**（黄底上黑边对比强）；而普通文字/图标暗色用 `#ECECEC`（T-028）。即「描边黑、文字亮」双轨，避免 T-027 的对比度陷阱。所有 nb helper 用 `nbStroke`，不用 `nbInk` 画边。
- **分层/优先级**：L1 / P0。
- **验收**：暗色 nb 主题黄按钮为黑边黑字；侧栏文字为亮色；`TestThemeContrast` 的控件对比度断言若因黑边失败，按项目现有基线记录为例外并说明黄底背景。

---

## 4. 原子项：图表、涨跌、语义标记、动效、响应式（T-101 … T-150）

> 这一节是「数据叙事」部分，也是 go_seo 与规范差距最大的地方。好消息：MyGo 的 `chart.Plot` + `Painter` 组合足以实现全部要求；坏消息：当前只有两条曲线函数，且没有事件标记的数据结构。每项都标注了「需要新数据接口」的情况。

### 4.1 图表四色与线型

#### T-101 点击色 `#4285f4`
- **主题值**：METRICS.clicks.color = Google 蓝 `#4285f4`；本期实线 1.5px，渐变填充 18%→0%；activeDot r=3，描边 paper。
- **go_seo 现状**：点击曲线用 `t.Accent`（`overview.go:565`），石墨浅色是 `#333B46` 深灰；填充 `Alpha(0.14)`，描边 2px，无 activeDot（:622-624）。
- **改造建议**：nb 主题新增 `Palette.ChartClicks=#4285F4`；`renderSearchCharts` 的点击色改用 `chartClicks(t)` helper；**填充改为渐变**：`p.FillPathGradient(path, ui.LinearGradient{From: color.Alpha(.18), To: color.Alpha(0), Angle:90})`（MyGo `FillPathGradient` 支持）；activeDot 用 `p.FillPath(Path.Circle(x,y,3), color)` + `StrokePath(...,paper)`。其他主题保持现状。
- **分层/优先级**：L2 / P0。
- **验收**：nb 主题点击曲线为 Google 蓝，填充上浓下淡；截图取色 `#4285f4`。

#### T-102 展示色 `#9333ea`（暗色 `#b37cf7`）
- **主题值**：见 T-030。
- **go_seo 现状**：`impressionsColor(t)=PaletteFor(t).Secondary`（`overview.go:820-823`）。
- **改造建议**：见 T-030 的 `ChartImpressions` token；暗色自动提亮；线宽 1.5px（当前 2px，可在 nb 分支降 1.5）。
- **分层/优先级**：L2 / P0。
- **验收**：亮/暗两种模式下展示曲线色值精确；无填充（规范如此）。

#### T-103 CTR 色 `#f59e0b`
- **主题值**：METRICS.ctr.color = amber-500。
- **go_seo 现状**：CTR 只作为表格列/指标卡（`overview.go:511,698`），**没有 CTR 曲线**。
- **改造建议**：新增 `Palette.ChartCTR=#F59E0B`；若未来在对比图加 CTR 系列，按此色；当前不新增图表功能（避免无需求实现）。
- **分层/优先级**：L2 / P1（预留色 token）。
- **验收**：token 存在并有单测固定；无曲线时不出现误导性图例。

#### T-104 排名色 `#22c55e`
- **主题值**：METRICS.position.color = green-500。
- **go_seo 现状**：排名变化用 `t.Success`（`overview.go:900-903`、`rankings.go:275-277`），石墨浅色深绿 #1B5942；无排名曲线。
- **改造建议**：新增 `Palette.ChartPosition=#22C55E`，与语义 Success 分离（同上，避免「改善=绿」与「排名系列=亮绿」混淆）；排名曲线若实现用此色。
- **分层/优先级**：L2 / P1（预留）。
- **验收**：token 存在；排名变化的语义色仍由 `t.Success` 决定（T-134）。

#### T-105 上期点击虚线 `#93c5fd`
- **主题值**：`strokeWidth:1, dasharray:"3 3"`, 无填充无点。
- **go_seo 现状**：**无上期曲线**；`renderCompareChart` 画的是「多站点对比」而非「周期对比」。
- **改造建议**：需要新数据结构：给 `renderTrendChart` 增可选 `previous []DayPoint` 参数（不改现有调用点，用变参或新函数 `renderTrendChartWithCompare`）。绘制：`chart.Line(...).Dash(0,3,3)` + `p.StrokePath(path,1,#93C5FD)`。MyGo `Path.Dash(offset,lengths...)` 原生支持（`ui/path.go:153-175`）。
- **分层/优先级**：L2 / P0。
- **验收**：nb 主题对比周期有浅蓝虚线；图例写两段日期（T-112）；无上期数据时不出虚线。

#### T-106 上期展示虚线 `#c4b5fd`
- **主题值**：同上，色 `#C4B5FD`。
- **go_seo 现状**：无。
- **改造建议**：与 T-105 共用一个 `renderTrendChartWithCompare`；颜色按指标传 `ui.Hex("#C4B5FD")`。
- **分层/优先级**：L2 / P0。
- **验收**：展示对比曲线为浅紫虚线；与本期紫线可区分。

#### T-107 坐标轴色 `hsl(var(--chart-axis))`
- **主题值**：灰 60%（暗色 50%）。
- **go_seo 现状**：网格 `hairlineColor(t).Alpha(.7)`，轴标签 `t.TextMuted`（`overview.go:477,471,614,620`）。
- **改造建议**：nb 主题用 `chartAxis(t)`（T-024）；网格线 1px，轴标签 10px 等宽 + tnum。
- **分层/优先级**：L2 / P1。
- **验收**：轴色在 nb 主题为灰 60%；标签数字等宽。

#### T-108 落地页预览 SVG 网格 `#e5e5e5` 0.5px / 刻度 `#a3a3a3` 6–7px
- **主题值**：模拟应用窗口的静态图表参数。
- **go_seo 现状**：无静态预览图；`uiCard` 内真实图表轴标签 10px。
- **改造建议**：仅 L0 若做「产品预览截图」时用这些参数；工作台 10px 已足够可读，不降到 6px（可读性优先）。
- **分层/优先级**：L0 / P2。
- **验收**：L0 预览图网格极淡；工作台不受影响。

#### T-109 x 轴日期 `MM/DD`
- **主题值**：`uu()` 格式 09/02。
- **go_seo 现状**：`chart.NewTime` 的 `x.Ticks(4)` 由 MyGo 按 locale 格式化（当前截图未呈现日期文本，需实测）; `detailTime` 等用 `2006-01-02 15:04`。
- **改造建议**：nb 主题在轴标签回调中统一 `tick.Label`（若 MyGo 给出的是完整日期，则 `time.Parse` 后 `Format("01/02")`）；表格/菜单保持中文日期（T-151）。
- **分层/优先级**：L2 / P1。
- **验收**：nb 主题 x 轴为 09/02 形式；表格日期仍中文且带年份。

#### T-110 tooltip 准线 `#a1a1aa` 1px
- **主题值**：两日期对比 tooltip 中上期日期 `border-bottom:2px dashed #a1a1aa`。
- **go_seo 现状**：无图表 tooltip。
- **改造建议**：若实现 T-105/106 的对比图 hover，用 `p.Line(x,y0,x,y1,1,ui.Hex("#A1A1AA"))` 画准线，日期文本加虚线下划线（Painter `StrokeDashed` 或简单 2px 虚线路径）。
- **分层/优先级**：L2 / P2。
- **验收**：hover 出现灰色准线；tooltip 日期可辨本期/上期。

#### T-111 图表入场动画 700ms ease-in-out
- **主题值**：`Ae=700, animationEasing:"ease-in-out"`；路径 stroke-dashoffset 1.5s（点击）、延迟 .2s（展示）、opacity 1.5s（上期）；ReduceMotion 跳过。
- **go_seo 现状**：曲线静态绘制（`overview.go:622-624`），无入场动画。
- **改造建议**：nb 主题用 `chart.Plot` 的 `Transition` 或 `Animate("chartIn",1,700ms,ui.EaseInOut)` 插值 y 值/透明度；ReduceMotion 由框架自动跳终态（不要写 `NonMotion:true`）。**性能注意**：曲线每天一个点，动画每帧重算 Path，28–90 天可接受。
- **分层/优先级**：L2 / P1。
- **验收**：nb 主题进入概览页曲线 700ms 内出现；减动态下瞬间完整；无掉帧。

#### T-112 图例写两段日期
- **主题值**：`Feb 5 – Apr 30, 2026` 实线 / `Nov 12, 2025 – Feb 4, 2026` 虚线。
- **go_seo 现状**：`renderSearchCharts` 的 `sectionHeading` meta 为空（`overview.go:562,567`）；`renderCompareChart` 图例只有色点+站点名（:458）。
- **改造建议**：nb 主题下把 meta 改为当前周期日期区间；有上期数据时在下方加一行虚线色块 + 上期区间（`nbLegend` helper）。日期格式按中文场景写「2026年2月5日 – 4月30日」（T-151 语气）。
- **分层/优先级**：L2 / P0。
- **验收**：nb 主题每张趋势图都标明本期与上期日期；无上期时不出现空图例。

#### T-113 查询统计四段堆叠色
- **主题值**：1-3 `#fbbf24`、4-10 `#2563eb`、11-20 `#60a5fa`、21+ `#bfdbfe`；每层线性渐变顶 0.8 底 0.3，描边同色 0.5px。
- **go_seo 现状**：**无查询统计堆叠图**（仅有「热门查询」表格，见 `overview.go:691-713`）。需要新数据：每个查询的展示次数分桶计数。
- **改造建议**：若补该功能，在 `chart.Plot` 中用 `chart.Stack`/`chart.Area` 画四层，配色用上述常量 + `FillPathGradient`；此功能优先级低于标记类，先记录为缺失。
- **分层/优先级**：L2 / P2（功能缺失，非纯样式）。
- **验收**：不做项无需验收；若实现，需四色可辨且色盲友好（建议叠纹理/数值标签）。

### 4.2 涨跌语义与格式化

#### T-114 改善 `▲` + 绿色
- **主题值**：`text-emerald-500 dark:text-emerald-400` + `▲`（规范 2.3 节）；素材 3.3 节进一步固定 `text-emerald-600 #059669` / dark `#34d399`。
- **go_seo 现状**：`metricDelta` 用 `↑` + `t.Success`（`overview.go:544-556`），石墨浅色 #1B5942、暗色 #99D8B3；箭头字符不同，色值不同。
- **改造建议**：nb 主题新增 `Palette.DeltaGood=#059669` / dark `#34D399`（与 `t.Success` 分离），箭头改 `▲`（T-134 统一处理）；`metricDelta` 接受主题色 token。其他主题保持 `t.Success` + ↑。
- **分层/优先级**：L2 / P0。
- **验收**：nb 主题改善文本为绿色 ▲；其他主题 ↑ 不变；Semantic Success 徽章色不受影响。

#### T-115 恶化 `▼` + 红色
- **主题值**：`text-red-500 #ef4444` / dark `#f87171` + `▼`。
- **go_seo 现状**：`t.Danger`（`overview.go:549-552`），石墨浅色 #883638、暗色 #F2AAA6；箭头 `↓`。
- **改造建议**：nb 主题 `Palette.DeltaBad=#EF4444`/dark `#F87171`；箭头 ▼；语义 Danger 徽章/警示仍用 `t.Danger`。
- **分层/优先级**：L2 / P0。
- **验收**：nb 主题恶化文本红色 ▼；红绿在非 nb 主题不被改动。

#### T-116 零变化不显示箭头
- **主题值**：`text-muted-foreground`，仅数字+单位。
- **go_seo 现状**：`math.Abs(change)<0.05` → 「与上一周期持平」`t.TextMuted`（`overview.go:541-543`），无箭头。
- **改造建议**：**行为已符合**；nb 主题下文案可精简为「持平」（表内空间有限），保留 muted 色。
- **分层/优先级**：L2 / P0（微调）。
- **验收**：change=0 时无箭头、无红色/绿色；nb 主题文案简洁。

#### T-117 上期为 0 显示 `—`
- **主题值**：`fu`/`ht` 组件 `text-muted-foreground/50|60`，显示 `—`。
- **go_seo 现状**：`previous<=0` → 「对比上一周期 —」`t.TextMuted`（`overview.go:537-539`）；`formatPosition` 对 0 返回 `—`（:786）；`positionChange` 无上期返回 `—`（:895）。
- **改造建议**：语义已正确；nb 主题把 `overview.go:538` 文案缩短为 `—`（配 Tooltip「上期无数据」），避免长文案挤压卡片。
- **分层/优先级**：L2 / P0。
- **验收**：previous=0 不出现除零/Inf/NaN；显示 `—` 且颜色 muted；Tooltip 可查原因。

#### T-118 差值徽标（对比视图）
- **主题值**：正 `bg-emerald-50 text-emerald-700`（暗色 emerald-500/15 + emerald-400）；负 `bg-red-50 text-red-600`（暗色 red-500/15 + red-400）；`+/−` + 缩写数字，11px/600/tabular。
- **go_seo 现状**：`metricDelta` 是纯文本，无徽标底；`rankChange` 返回 (string,color)（`rankings.go:259-281`）。
- **改造建议**：nb 主题在对比视图（T-105 的图例区、报告对比区）用 `nbDeltaBadge`：`Background(good?DeltaGood.Alpha(.10):DeltaBad.Alpha(.10)).TextColor(...).Radius(4).Padding(1,4).FontSize(11).FontWeight(600).FontFeatures("tnum")`。
- **分层/优先级**：L2 / P1。
- **验收**：对比视图差值有淡绿/淡红底；数字等宽；暗色下为 15% 透明底。

#### T-119 排名「越小越好」语义
- **主题值**：`position` 的改善是数值下降；changelog 明确「排名与 CTR 保留一位小数」。
- **go_seo 现状**：`metricDelta(...,lowerIsBetter=true)`（`overview.go:514`）、`positionChange`（:893-906）、`rankChange`（`rankings.go:269-280`）三处都正确处理了反向语义。
- **改造建议**：**保持不变**，仅把三处的颜色/箭头替换为 nb token（T-114/115/134）；新增单测覆盖 `lowerIsBetter` 分支，防止未来改造把排名当普通数字。
- **分层/优先级**：L2 / P0。
- **验收**：排名从 12.3→9.8 显示绿色 ▲ 2.5；从 9.8→12.3 显示红色 ▼ 2.5；与点击的方向语义相反但颜色语义一致。

#### T-120 排名/CTR 一位小数
- **主题值**：changelog：「rank and CTR to one decimal」。
- **go_seo 现状**：`formatPosition` `%.1f`（`overview.go:786`）、`formatPercent` `%.1f%%`（:781）、`rankChange` 整数 `%d`（`rankings.go:275-277`）——排名表的变化列是整数（名次本身是整数，合理）。
- **改造建议**：保持：CTR 与平均排名一位小数；独立关键词排名变化保留整数（名次离散）。记录此例外，避免误改。
- **分层/优先级**：L2 / P0（决策）。
- **验收**：CTR 显示 `3.2%`、平均排名 `9.8`、排名变化 `↑ 3`；nb 主题不改变精度。

#### T-121 ▲/▼ 字符替换
- **主题值**：全站统一 ▲ / ▼。
- **go_seo 现状**：`↑` / `↓`（`overview.go:544-546`、`rankings.go:275-277`、`overview.go:900`），全项目无 ▲▼。
- **改造建议**：nb 主题分支统一替换为 ▲▼；`alerts.go:166-173` 的「上升/下降」文字保留中文，不加箭头（避免警报标题过长）。其他主题保持 ↑↓，不强制全量替换（减少回归面）。
- **分层/优先级**：L2 / P0。
- **验收**：nb 主题截图出现 ▲▼；其他三主题截图 ↑↓ 不变；`grep` 检查两种箭头都在预期分支。

#### T-122 警报 20% 阈值文字
- **主题值**：规范未规定；素材 changelog 不覆盖警报。
- **go_seo 现状**：`deriveDataAlerts` 阈值 0.20（`alerts.go:155-157`），文字「下降 25.0%，当前 X / 上一周期 Y」，`formatMetric` <10 保留两位。
- **改造建议**：仅把数字加 tnum（T-093），文案保持（go_seo 的「当前/上期」比竞品更透明，属于数据诚实性优势，不应为了风格牺牲）。
- **分层/优先级**：L2 / P1。
- **验收**：警报文案保留具体数值；nb 主题下数字等宽。

### 4.3 事件标记（当前最大功能缺口）

#### T-123 Google 更新区域（落地页预览版）
- **主题值**：矩形 `fill:#4285f4, opacity:.07`，x=215 宽 117；竖线 `stroke:#6b7280; .8px; dasharray 2.5 2.5`；起点四色 G 图标。
- **go_seo 现状**：无；`renderTrendChart` 的 `area.Draw` 只画网格与曲线（`overview.go:617-624`）。
- **改造建议**：仅 L0 静态预览用这些精确参数：`p.FillPath(rectPath, ui.Hex("#4285F4").Alpha(.07))` + 虚线竖线（`Path.Dash`）+ G 图标 SVG（`ui.MustParseSVG` 四色路径）。工作台用 T-124 的应用版参数。
- **分层/优先级**：L0 / P2。
- **验收**：L0 预览图有淡蓝竖带与 G 标；不影响真实数据图。

#### T-124 Google 更新区域（应用版）
- **主题值**：`<ReferenceArea fill="var(--nb-yellow)" fillOpacity:.18 stroke:none>`；起点竖线 `stroke:ink opacity:.28 dasharray 3 3`，终点 .25；起点圆 `r:6.5, paper 底, ink 边 1.3`，内嵌缩放 0.2083 的四色 G。
- **go_seo 现状**：**缺失**。后端有 `update-correlation` 报告（`internal/reports/updates.go`、`diagnosis.go:1743-1807`）与更新事件数据，但 UI 只在报告表格呈现（`reports.go:299-328`），曲线上没有标记。
- **改造建议**：扩展 `renderTrendChart` 接受可选 `updates []UpdateEvent{Start,End time.Time,URL string}`（数据来源 `update-correlation`）；在 `area.Draw` 中把时间映射为 x 坐标（`chart.X`/`x.At`），画黄区（`.Alpha(.18)`）、虚线边界、起点圆 + G 图标（用 T-125 的 SVG）；点击圆开浏览器（MyGo `c` 无直接 openURL，可通过 `ui.Link` 覆盖透明热区实现，或在浮层显示链接）。
- **分层/优先级**：L2 / P1（需数据接线）。
- **验收**：nb 主题概览图在已知 Google 更新区间显示淡黄竖带；点击可查看更新详情；无事件数据时不出现空白标记。

#### T-125 四色 Google G 图标
- **主题值**：四色 #EA4335/#4285F4/#FBBC05/#34A853，缩放 0.2083。
- **go_seo 现状**：`icons.go:12-45` 的图标集无 G 图标；SVG 解析器支持多色路径。
- **改造建议**：在 `internal/ui/icons.go` 增加 `iconGoogleG`（一段多路径 SVG，各 path 固定 fill），供 T-123/124/126 复用；缩放用 `ui.Icon(c,iconGoogleG).FontSize(13)` 或 `p.Icon(icon,r,color)`（多色 SVG 会用自身颜色）。注意商标使用规范：仅作「Google 更新事件」的事实标识。
- **分层/优先级**：L2 / P1。
- **验收**：G 图标四色正确、尺寸约 13px；不与其他品牌图标混淆。

#### T-126 更新标记圆点（应用）
- **主题值**：同 T-124 起点圆：`r:6.5`、白底黑边 1.3px、内嵌 G；`data-google-update-marker`、有 url 可点击新开窗口。
- **go_seo 现状**：无。
- **改造建议**：与 T-124 一并实现，用 `Painter.Circle` + `FillPath/StrokePath`；点击命中用透明 `ui.Button` 覆盖（MyGo 的绝对定位 + `HitTest`）。
- **分层/优先级**：L2 / P1。
- **验收**：圆点可点、有 Tooltip 显示更新名称与日期；键盘可达（`Focusable`）。

#### T-127 变更笔记 `N` 标记（圆 r=8）
- **主题值**：`cx:0, cy:10, r:8`，paper 底、ink 边 1.5px；文字 `N` 11px/700/`#ef4444`，居中；`data-note-marker`，`transform:translate(x,0)`，可点；点击打开浮层预览并跳 14 天前后对比。
- **go_seo 现状**：**缺失**。`memory.go:31-76` 有独立「写笔记」抽屉，保存为 `memory.Entry{Kind:"note"}`；`history_hook.go:67` 的 `historyRun.finish` 存 note；两者都**不与图表时间轴关联**。
- **改造建议**：需要新数据接线：给图表传入 `notes []NoteEvent{At time.Time, Title string, RunID string}`；绘制 N 圆 + 红字；点击弹 `nbPop`（T-055）显示标题/时间，按钮「查看前后 14 天」调用现有报告对比入口（复用 `historyRun` 数据）。这是比配色更有价值的改动——把已有笔记功能变成时间轴叙事。
- **分层/优先级**：L2 / P0（数据接线）+ P1（交互）。
- **验收**：nb 主题图表上出现红色 N 圆；点击浮层可读；「前后 14 天」跳转到含两周期数据的分析页；无笔记时不画标记。

#### T-128 N 标记的 toast nudge
- **主题值**：changelog：「log a change note and set a review reminder」；nudge 气泡（T-076）用于提示。
- **go_seo 现状**：`memory.go` 的笔记无提醒字段；`automation.go` 有调度但无「复测提醒」语义。
- **改造建议**：属于功能缺口，不在主题映射范围；若未来实现，用 T-076 气泡提示「该笔记已到复测时间」，配色黄底黑字。
- **分层/优先级**：L2 / P2（功能预留）。
- **验收**：无。

### 4.4 动效与减动态

#### T-129 按钮位移反馈纪律（4→6→0）
- **主题值**：hover 阴影 4→6、左上 2px；active 归零、右下 4px；0.12–0.14s ease/ease-out。
- **go_seo 现状**：无（见 T-038/039/051）。
- **改造建议**：统一在 `brutal.go` 的按钮状态机实现；L0 参数 (4,6,2,4)、L1 (2,3,1,2)；时长 120/140ms。
- **分层/优先级**：L1 / P1。
- **验收**：两档参数各有一张 hover/active 截图；时长可用 Tester 时间戳断言。

#### T-130 卡片轻微旋转 `--r`
- **主题值**：静止 -1°/0.8°/-0.6°，hover 归零；0.14s。
- **go_seo 现状**：无（T-042/043）。
- **改造建议**：仅 L0；`Transform(ui.Rotation(deg))` + hover 状态切换。
- **分层/优先级**：L0 / P2。
- **验收**：三卡角度正确；hover 摆正。

#### T-131 跑马灯 36s 线性循环
- **主题值**：`animation:36s linear infinite`；`@keyframes to translate(-50%)`。
- **go_seo 现状**：无（T-063）。
- **改造建议**：L0；`Loop("nbMarquee",36*time.Second,ui.Linear)`；两份内容拼接后位移 -50% 宽度。
- **分层/优先级**：L0 / P2。
- **验收**：36s 周期；接缝无跳变。

#### T-132 `prefers-reduced-motion` 停止全部动效
- **主题值**：跑马灯停；入场动画跳过；位移/旋转过渡按系统偏好。
- **go_seo 现状**：MyGo 有完整机制：`ui.Preferences.ReduceMotion`（读取 GNOME/macOS/Windows 系统偏好），`Animate*`/Transition/List 移动/fling 自动跳终态（`ui/motion.go:372,807`）；项目代码未主动查询，但框架已兜底。
- **改造建议**：在 `brutal.go` 每个自定义动效入口显式检查 `c.Preferences().ReduceMotion`：位移/旋转/淡入交给框架；**无限循环必须手动 guard**（框架跳终态会让跑马灯停在末尾）。减动态下所有 nb 装饰静止但内容完整可读。
- **分层/优先级**：L1 / P0。
- **验收**：`ui.NewTesterWith(..., TesterOptions{Preferences:ui.Preferences{ReduceMotion:true}})` 下所有 nb 元素静止、无闪烁、信息不丢失；截图与常规模式对比。

#### T-133 加载态延迟 .25s + 0.6 透明度
- **主题值**：见 T-058。
- **go_seo 现状**：见 T-058。
- **改造建议**：见 T-058；用 `AnimateWith` 的 delay 参数或显式计时。
- **分层/优先级**：L1 / P1。
- **验收**：见 T-058。

### 4.5 排版刻度（落地页，L0 专用）

#### T-134 H1 `clamp(44px,8vw,104px)/1.02/-0.045em`
- **主题值**：两行大标题，800 字重，margin 28/32，`text-wrap:balance`。
- **go_seo 现状**：应用标题 22–26px；无 clamp 大标题逻辑。MyGo 可用 `.FontSize()` 数值 + `compactLayout` 分档近似 clamp。
- **改造建议**：L0 helper `nbH1(c,text)`：按 `c.Size()` 分三档 44/72/104px，`LineHeight(1.02)`、`LetterSpacing(-0.045*size)`；`.Balance()` 若可用（Element 有 Balance）。不在工作台使用。
- **分层/优先级**：L0 / P2。
- **验收**：1180px 宽下标题约 94px，390px 下 44px；中文不破行难看。

#### T-135 Hero 副标题 `clamp(17px,1.6vw,20px)/1.55/max-width 60ch`
- **主题值**：`text-wrap:pretty`，margin-bottom 36px。
- **go_seo 现状**：空态说明 13px/固定宽度；无 clamp。
- **改造建议**：L0 分档 17/20px，`MaxWidth(60*8)` 近似 60ch（中文按 2 倍宽估算用 48ch 上限），`LineHeight(1.55)`。
- **分层/优先级**：L0 / P2。
- **验收**：副标题不超过容器宽度；行距舒展。

#### T-136 Hero 角标 `100%` 30px/-0.04em + 小字 14px/.12em
- **主题值**：粉色圆形贴纸、旋转 12°，数字 30px、小字 14px。
- **go_seo 现状**：无贴纸组件；`iconTile` 是 52px 圆角块（`theme.go:303-310`）。
- **改造建议**：L0 `nbSticker(c,"100%","免费")`：`Size(120,120).Radius(999).Background(nbPink).Border(2,nbInk).Shadow(5,5,0,0,nbInk).Transform(ui.Rotation(12))`。
- **分层/优先级**：L0 / P2。
- **验收**：粉色贴纸旋转 12°、硬影；内容双语并列（C-014）。

#### T-137 H2 `clamp(32px,4.6vw,56px)/1.05/-0.035em`
- **主题值**：PRINCIPLES/EVERY TAB/VS 三处 H2，margin 20/16。
- **go_seo 现状**：分区标题 15px、空态 20px。
- **改造建议**：L0 分档 32/56px；工作台不使用（会破坏信息密度）。
- **分层/优先级**：L0 / P2。
- **验收**：L0 三处 H2 一致。

#### T-138 H2 引言 `text-lg/1.55/max-width 58ch`
- **主题值**：`text-wrap:pretty`，margin-bottom 48px（VS 节 44px）。
- **go_seo 现状**：无 L0 页面。
- **改造建议**：L0 18px/1.55，最大宽度约 58ch。
- **分层/优先级**：L0 / P2。
- **验收**：引言宽度受限，不横贯整屏。

#### T-139 原则卡 H3 24px/-0.025em/1.15 + 正文 15.5px/1.6
- **主题值**：margin-top 24、bottom 12。
- **go_seo 现状**：无。
- **改造建议**：L0 `nbPrinciplesCard` 内文字规格；正文 `LineHeight(1.6)`。
- **分层/优先级**：L0 / P2。
- **验收**：三卡文字排布与规范一致。

#### T-140 功能卡 H3 19px/-0.02em/1.25 + 正文 14.5px/1.6
- **主题值**：margin-bottom 8。
- **go_seo 现状**：研究方案卡标题 14px/700（`preview-research-hub.png`）。
- **改造建议**：L0 功能卡用 19px/14.5px；L1 保持现有 14px，不为了像素级复刻放大（工作台卡片密度优先）。
- **分层/优先级**：L0 / P2。
- **验收**：L0 20 卡排布一致；工作台密度不变。

#### T-141 slug 徽章 `font-mono font-bold 12px / padding 2.5px 10px / border 2px / radius 6px`
- **主题值**：四色循环背景，蓝底白字例外。
- **go_seo 现状**：无等价物（报告目录卡片没有 slug 徽章）。
- **改造建议**：L0 实现；若工作台未来引入，可用报告 ID 作 slug（如 `audit-page`），但等宽英文标签与中文界面混排需谨慎。
- **分层/优先级**：L0 / P2。
- **验收**：L0 slug 12px 等宽、四色循环；蓝底白字例外可读。

#### T-142 `NN/20` 计数 mono 12px ink-3
- **主题值**：功能卡右上计数。
- **go_seo 现状**：无。
- **改造建议**：L0 用 `Ink3`（T-007）；工作台的「最近研究批次 1 个」是中文计数，保持现状。
- **分层/优先级**：L0 / P2。
- **验收**：L0 计数等宽、三级墨色。

#### T-143 CTA 引用语 `clamp(30px,4.8vw,62px)/1.05/-0.035em/max-width 18ch`
- **主题值**：蓝色大卡 + 黑硬影 + 黄圆点缀 + 黄按钮。
- **go_seo 现状**：无 CTA 区块。
- **改造建议**：L0 蓝卡 `Background(nbBlue).Border(2,nbInk).Shadow(10,10,0,0,nbInk)`；引用语分档 30–62px；黄圆点缀用 `Circle` + nbYellow。工作台不做。
- **分层/优先级**：L0 / P2。
- **验收**：L0 CTA 卡视觉冲击强；文案用中文改写（C-177），不照搬「永久免费」。

#### T-144 CTA 署名 mono uppercase 12px/.1em
- **主题值**：`mt-6 text-white/90 text-xs uppercase; letter-spacing:.1em`。
- **go_seo 现状**：无。
- **改造建议**：L0 署名如 `MYGO SEO · 设计手记`；白色 12px 等宽、字距 1.2px。
- **分层/优先级**：L0 / P2。
- **验收**：署名在蓝底上可读（白 90%）。

#### T-145 滚动字幕 mono bold uppercase `clamp(15px,1.8vw,20px)/.06em`
- **主题值**：黑底黄字、等宽粗体。
- **go_seo 现状**：无。
- **改造建议**：L0 与 T-063 合并实现；字距 0.06em ≈ 1px（15px 时）。
- **分层/优先级**：L0 / P2。
- **验收**：字幕等宽粗体黄字；减动态下静止。

### 4.6 响应式与暗色例外

#### T-146 响应式 `compactLayout` <900px / `gridColumns` <700px
- **主题值**：落地页 sm 断点 768px（H1 高亮旋转仅 ≥768px、表格字号 sm 变体）。
- **go_seo 现状**：`styles.go:113-129` 已有 <900 单列、<700 单列、<1000 两列；`shell.go:959-969` 切侧栏/横向导航；截图 1180px 为宽屏布局。
- **改造建议**：**复用现有断点，不引入 768px**；L0 若单独实现可用 768 控制黄高亮旋转（T-044）。工作台新增 nb helper 时统一调用 `compactLayout(c)`，不写死宽度。
- **分层/优先级**：L1 / P0。
- **验收**：390×844 与 1180×760 两种 Tester 尺寸下 nb 主题无横向溢出、无元素重叠；`theme_gallery_test.go` 的窄窗断言通过。

#### T-147 暗色背景不铺点阵
- **主题值**：规范明确「点阵网格在深色模式会显脏——应用内两种模式都用纯色背景」。
- **go_seo 现状**：无点阵。
- **改造建议**：点阵 helper（T-014）显式 `if t.Dark { return }`；L0 暗色同样禁用。
- **分层/优先级**：L0 / P2。
- **验收**：暗色任何页面无点阵；纯色背景。

#### T-148 暗色描边例外双轨（描边黑 / 文字亮）
- **主题值**：`.dark .nb-nav-active` 等内框固定 `#111`；`--nb-ink` 暗色为 `#ececec`。
- **go_seo 现状**：无 nb 组件，因此无冲突；现有 `action_layer.go:75-77` 的暗色阴影例外保留。
- **改造建议**：见 T-100 的 `nbStroke(t)` 决策：**边框/阴影固定 #111（黄底上），文字/图标 #ECECEC**；对纯深灰卡片边界（无黄底）用 `#ECECEC` 边框以免消失——即按背景分派：黄底元素用黑边，纸面元素用亮边。在 `brutal.go` 写 `nbBorder(t, onYellow bool)`。
- **分层/优先级**：L1 / P0。
- **验收**：暗色 nb 主题黄按钮黑边清晰、白底卡亮边清晰；两种边界都可辨；对比度测试按背景分别断言。

#### T-149 触控目标与热区在暗色下不变
- **主题值**：规范无暗色例外。
- **go_seo 现状**：见 T-056/T-089。
- **改造建议**：nb helper 的 MinWidth/Height 与主题无关；暗色下不降低触控尺寸与焦点可见性。
- **分层/优先级**：L1 / P1。
- **验收**：暗色 + 粗指针模拟下命中区仍 ≥40px；焦点环亮色可见。

#### T-150 四套旧主题零回归
- **主题值**：规范要求改造，但项目约束是既有主题不能坏。
- **go_seo 现状**：`TestThemePacks`、`TestVermilionAppearance`、`TestThemeContrast`、`TestThemeGallery` 四处固定了 4 套主题的色值、控件参数与对比度；六张预览截图是当前基线。
- **改造建议**：所有 nb 改动走「新增 helper / 新增 pack / 按 themeID 分派」三条路径，**不修改 uiCard/buildPackTheme 的既有分支语义**（朱砂特判必须原样保留）；提交前跑 `go test ./internal/ui/... ./cmd/uipreview/...`，并用 `cmd/uipreview` 重新截图与六张基线逐像素比对（旧主题应完全一致）。
- **分层/优先级**：L1 / P0（贯穿所有改动）。
- **验收**：`go test ./...` 全绿；旧主题截图差异为 0；nb 主题截图新增；`git diff` 中 `internal/ui/ai_chat.go` 与 `research.go` 的既有未提交改动未被触碰。

---

## 5. 文案语气逐项映射（C-001 … C-186）

### 5.0 使用说明

- 素材文档声明落地页共有 **186 对** `<span data-l="en">` / `<span data-l="zh">` 文案；文档以表格形式逐字抄录了其中的主要区块（页面 meta、导航、Hero、Live preview、PRINCIPLES、20 张功能卡、VS 矩阵、CTA/页脚、changelog）。下表按这些表格逐项拆解；超出逐字表格的部分按「语气模式项」标注，仍编号到 186，便于与素材总数对齐。
- **不照搬商业文案**：fuckseo.io 的「永久免费 / 无需信用卡 / 28 工具」是 SaaS 卖点，go_seo 是自托管工作台（任务书 `docs/01-product-spec.md`），不能复制其承诺。改写原则：**保留句式节奏（短句、具体数字、反差、口语化祈使），替换事实内核为 go_seo 的真实能力**；不确定的数字用「未提供/未知」，不编造。
- go_seo 无 i18n 框架，全部文案硬编码在 `.go` 文件；目标列给出建议落点（多为现有文案函数，不新增文件）。
- 语气项优先级：P0 = 直接影响当前高频界面（错误、状态、空态、费用）；P1 = 卡片与标题；P2 = 仅 L0 外层页使用的营销式文案。

### 5.1 页面 meta 与导航（C-001 … C-007）

| 编号 | 素材 EN / ZH | 适合度与中文改写示例 | 落点 / 分层 / 优先级 |
|---|---|---|---|
| C-001 | title: `Fuck SEO \| Next-Gen Google Search Console Alternative` / 同 EN | 不适合照搬（竞品品牌）。go_seo 桌面窗口标题建议 `MyGo SEO 工作台 · 本地 SEO 数据与分析`，短、具体、不承诺替代谁 | `desktop.go` 窗口标题 / L1 / P1 |
| C-002 | description / og:description（长串功能枚举 + Free, no data stored） | 不适合（OG meta 对桌面无意义；「不存数据」与 go_seo PG 唯一主库冲突）。若做 L0 页，改写为「本地工作台：28 份冻结报告、15 个 MCP 工具、SQLite/PG 数据留存与可追溯证据。」 | L0 页面 meta / L0 / P2 |
| C-003 | Logo 文字 `Fuck SEO` / 同 EN | 品牌不符；保留 `MyGo SEO`，副标 `SEO 工作台`（现状已经正确） | `shell.go:1042` / L1 / P0（不改） |
| C-004 | 链接 `Help` / `帮助` | 适合语气：短词、无修饰。go_seo 现有「能力与命令」页承担说明职责，标题保持「能力与命令」 | `shell.go:934` / L1 / P0（不改） |
| C-005 | 链接 `Contact` / `联系我们` | 不适合（无客服渠道）。不新增入口；L0 若做可写「反馈」并指向仓库 issue | L0 / P2 |
| C-006 | 语言按钮 `中文` / `EN`（aria-label `Switch language / 切换语言`） | 不适合：go_seo 无 i18n，做切换按钮会误导。保留单语中文；无障碍标签沿用现有中文 Label（如 `theme_gallery.go:27` 的 `Role/Label` 写法） | 全站无障碍标签 / L1 / P0（不做切换） |
| C-007 | 登录按钮 `Login` / `登录` | 适合短词祈使。go_seo 登录入口已用「重新登录」「Google 授权已失效 → 请到设置/审计重新登录」（`styles.go:70-73`），语气更具体，保留 | `auth_login.go` / L1 / P0（不改） |

### 5.2 Hero（C-008 … C-015）

| 编号 | 素材 EN / ZH | 适合度与中文改写示例 | 落点 / 分层 / 优先级 |
|---|---|---|---|
| C-008 | 圆形徽章 `100% / free` / `100% / 免费` | 商业承诺不适合；语气模式「数字 + 短词」可留。L0 改写 `28 份 / 冻结报告` 或 `15 个 / MCP 工具`（数字来自 `docs/01-product-spec.md` 冻结契约） | L0 Hero / L0 / P2 |
| C-009 | 标签 `PUBLIC BETA · LIVE GSC DATA` / `公测中 · 实时 GSC 数据` | 模式适合（等宽大写 + 中点分隔），事实需换：go_seo 建议 `LOCAL FIRST · FROZEN CONTRACTS` / `本地优先 · 契约冻结` | L0 标签 / L0 / P1 |
| C-010 | H1 第一行 `A Search Console` / `让 Search Console` | 句式适合（前半句铺垫）。go_seo 若做 L0：`让搜索数据` | L0 H1 / L0 / P2 |
| C-011 | H1 第二行 `that reads itself.` / `自己读懂自己。`（黄色高亮） | 反差句式适合；事实换成 go_seo 定位：`变成能执行的结论。`（配黄高亮，L0 专用） | L0 H1 / L0 / P2 |
| C-012 | 副标题（GSC 原始数据 → striking distance → 接 Claude 修） | 模式适合：列出现实痛点 → 已有能力 → 明确动作。改写：「GSC 给你原始行，报告目录给你 28 份可复核的结论。选站点、跑报告、看证据——需要改动时，再交给 AI 工作流，并留下审批记录。」 | L0 副标题 / L0 / P1 |
| C-013 | 主按钮 `Sign in with Google →` / `用 Google 账号登录 →` | 适合（动词 + 对象 + 箭头）。go_seo 现有「重新登录」更准确；L0 首次入口可用「用 Google 账号连接 →」 | `auth_login.go` / L1 / P0（不改） |
| C-014 | 按钮旁 `// permanently free · no credit card` / `// 永久免费 · 无需信用卡` | 不适合（商业承诺）。模式「// 前缀的等宽说明」保留，事实改写：`// 本机运行 · 凭据只存在本地配置` 或 `// 报告口径可在能力与命令页查看` | L0 / L0 / P1 |
| C-015 | 双语并列机制 `<span data-l=zh>` | 不适合：无 i18n，硬编码中文。语气上保留「关键标签英文 + 中文说明」的并列感（如 `MCP · 工具`），不做语言切换 | 全站标签 / L1 / P1 |

### 5.3 Live preview 模拟界面（C-016 … C-062）

> 这一组共 47 项，大多对应 go_seo 已有页面。**语气价值**：竞品用「Dashboard / Decay Map」这类短名词标签；go_seo 现有中文标签（概览、排名、分析中心）已经是同一种短标签节奏，只需统一「两到四字、不加修饰」的纪律，不需要改文案。

| 编号 | 素材 EN / ZH | 适合度与中文改写示例 | 落点 / 分层 / 优先级 |
|---|---|---|---|
| C-016 | `Dashboard` / `仪表盘` | 适合；go_seo「概览」更短，保留 | `shell.go:913` / L1 / P0（不改） |
| C-017 | 分组 `Pages` / `页面` | 适合；go_seo 分组「工作台/运营/自动化/知识与能力/系统」语义更宽，保留 | `shell.go:912-935` / L1 / P0（不改） |
| C-018 | `Decay Map` / `内容衰退` | 适合；go_seo 报告名「流量衰退页面」更具体（页面级而非热图），保留 | `report_labels.go:43` / L2 / P0（不改） |
| C-019 | `New Pages` / `新晋页面` | 适合；go_seo 无对应独立页，报告目录有相关能力时不新造入口 | `reports.go` / L2 / P2 |
| C-020 | 分组 `Keywords` / `关键词` | 适合；go_seo「运营」组含排名/分析中心/警报，标签已统一 | `shell.go:917` / L1 / P0（不改） |
| C-021 | `Rank Tracking` / `排名追踪` | 适合；go_seo「排名」页标题短，副标「独立关键词的 SERP 排名与历史变化」（`shell.go:1147`）是「短标题 + 具体说明」范式，保留 | `shell.go:918,1147` / L1 / P0 |
| C-022 | `Striking Distance` / `排名机会` | 适合；go_seo 报告名「第二页机会」「页面机会」是同一叙事，保留 | `report_labels.go` / L2 / P0 |
| C-023 | `Cannibalization` / `蚕食检测` | 适合；go_seo 用「关键词内耗」（`report_labels.go:23`），中文更易懂，保留 | `report_labels.go:23` / L2 / P0 |
| C-024 | `Topic Graph` / `主题图谱` | 不适合：synthesis 明确不做 Wikipedia 主题图谱（`docs/competitive/synthesis.md:117`） | 不做 / — |
| C-025 | `Versus Graph` / `对比词图谱` | 不适合：同上，低价值可视化 | 不做 / — |
| C-026 | 分组 `Segments` / `分组` | 适合；go_seo 有「分群影响」报告（`report_labels.go:77`），标签统一用「分群」 | `report_labels.go` / L2 / P1 |
| C-027 | `International SEO` / `语言分析` | 适合但非当前能力；不新增入口 | — / P2 |
| C-028 | `Segment Trends` / `分组趋势` | 适合；go_seo 可用「分群影响」承载，标题保持现有中文 | `report_labels.go` / L2 / P1 |
| C-029 | `Topic Clusters` / `主题分组` | 适合；go_seo「查询聚类」报告语义相近，保留中文名 | `report_labels.go:63` / L2 / P0 |
| C-030 | 分组 `Bing` / `必应` | 适合；go_seo provider 覆盖更广（Bing/GA4/Clicky 等），分组标题用「数据源」更准确 | `settings.go` 数据源子页 / L1 / P1 |
| C-031 | `Search Performance` / `搜索表现` | 适合；go_seo 报告「搜索表现总览」保留 | `report_labels.go:81` / L2 / P0 |
| C-032 | `Keyword Volume` / `关键词搜索量` | 适合；go_seo 付费 provider 才提供，保持「未提供」诚实口径 | `research.go` 费用提示 / L2 / P1 |
| C-033 | `Crawl Stats` / `抓取统计` | 适合；go_seo「抓取规则说明」报告保留 | `report_labels.go` / L2 / P0 |
| C-034 | 分组 `Yandex` / `Yandex` | 不适合照搬（go_seo 尚未接 Yandex，synthesis 将其列为 P2）；不出现未实现的入口 | — / P2 |
| C-035 | `Indexing & Diagnostics` / `索引与诊断` | 适合；go_seo「索引覆盖」「抓取问题解释」已覆盖 | `report_labels.go` / L2 / P0 |
| C-036 | `External Links` / `外链` | 适合；go_seo「外链恢复」报告保留 | `report_labels.go` / L2 / P0 |
| C-037 | 分组 `Tools` / `工具` | 适合；go_seo「工具」页副标「15 个标准 MCP 工具与作用域」（`shell.go:1165`）是「数字 + 范围」好范例，保留 | `shell.go:929,1165` / L1 / P0 |
| C-038 | `Indexing` / `索引情况` | 适合；go_seo「索引覆盖」更准确 | `report_labels.go` / L2 / P0 |
| C-039 | `Export Data` / `导出数据` | 适合；go_seo 导出按钮文案已是「导出 CSV」（`reports.go`），具体优于笼统，保留 | `reports.go` / L2 / P0 |
| C-040 | `Change Notes` / `变更笔记` | 适合且高价值：go_seo 的「写笔记」落在知识库（`memory.go:31-76`），建议统一叫「变更笔记」，并在图上做 N 标记（T-127） | `memory.go` / L2 / P1 |
| C-041 | 用户卡 `Alex / Google account` / `Alex / Google 账号` | 不适合（演示身份）；go_seo 现状不显示账号名，保持（隐私更稳） | — / P2 |
| C-042 | 站点选择 `sc-domain:fuckseo.io` | 不适合（竞品域名）；go_seo 现有「演示站点 A / https://demo-a.example/」正确，保留 | `shell.go:1200` / L1 / P0 |
| C-043 | 按钮 `Filter` / `筛选` | 适合；go_seo 筛选入口文案保持「筛选」 | `reports.go` 等 / L1 / P0 |
| C-044 | 按钮 `3 months` / `3 个月` | 适合；go_seo 用「7 天 / 28 天 / 90 天」（`shell.go:1015`），具体数字更好，保留 | `shell.go` / L1 / P0 |
| C-045 | 指标 `3.6k ▼61% / 255.1k ▼45%` | 模式适合：缩写数字 + 箭头百分比。go_seo 已用「1,234 / ↑ 8.2% · 对比上一周期」（`overview.go:553-556`），信息更完整；nb 主题换 ▲▼（T-121） | `overview.go:505-556` / L2 / P0 |
| C-046 | 图例 `Feb 5 – Apr 30, 2026` / `2026年2月5日 – 4月30日` | 适合；go_seo 当前图例缺日期（T-112 缺失项），建议补「2026年2月5日 – 4月30日」 | `overview.go:562,567` / L2 / P0 |
| C-047 | 虚线图例 `Nov 12, 2025 – Feb 4, 2026` | 适合；实现上期曲线后补「上期：2025年11月12日 – 2026年2月4日」 | `overview.go` / L2 / P0 |
| C-048 | 面板标题 `Query Counting` / `查询统计` | 适合；go_seo 若补四段堆叠图用「查询次数分布」更准确 | 未来 `overview.go` / L2 / P2 |
| C-049 | 堆叠图例 `1-3 / 4-10 / 11-20 / 21+` | 适合（纯数字区间，零翻译成本）；若实现用「1–3 次 / 4–10 次 / 11–20 次 / 21 次以上」 | L2 / P2 |
| C-050 | 分段控件 `Queries / Pages` / `查询词 / 页面` | 适合；go_seo 表格已有「热门查询/热门页面」两张卡，保留中文短标签 | `overview.go:691-713` / L2 / P0 |
| C-051 | 分段控件 `All / Growing / Decaying` / `全部 / 上升 / 下降` | 适合；go_seo 警报文案用「上升/下降」（`alerts.go:166-168`），一致 | `alerts.go` / L2 / P0 |
| C-052 | 搜索占位 `Search queries…` / `搜索查询词…` | 适合；go_seo 报告表搜索框占位符保持「搜索…」+ 具体对象，如「搜索查询词…」 | `reports.go` / L2 / P1 |
| C-053 | 按钮 `Export CSV` / `导出 CSV` | 适合；go_seo 已一致 | `reports.go` / L2 / P0 |
| C-054 | 表头 `Query / Clicks / Change / Impressions / Change` | 适合；go_seo 表头「查询/点击/展示/CTR/排名/变化」信息更全；数字列加右对齐 + tnum（T-093） | `overview.go:702` / L2 / P0 |
| C-055 | 表行 `best seo tools 2026 · 35 · ▼26% …` | 不适合（竞品演示数据）；go_seo 预览 fake 数据用 `demo-a.example` 与真实格式，保留 | `cmd/uipreview` / L2 / P0 |
| C-056 | 表行 `keyword tracking software · 27 · ▼53% …` | 同上 | `cmd/uipreview` / L2 / P0 |
| C-057 | 表行 `search console automation · 19 · ▲12% …` | 同上；箭头在 nb 主题换 ▲▼（已是 ▲） | `cmd/uipreview` / L2 / P0 |
| C-058 | 表行 `content decay analysis · 10 · ▲233% …` | 同上 | `cmd/uipreview` / L2 / P0 |
| C-059 | 表行 `rank monitoring api · 9 · ▼78% …` | 同上 | `cmd/uipreview` / L2 / P0 |
| C-060 | 图注 `Live preview — Dashboard tab, last 90 days` / `实时预览——仪表盘，最近 90 天` | 模式适合（等宽、居中、以「—」分隔元信息）。go_seo 截图工具若加图注可写 `预览——概览，最近 28 天` | `cmd/uipreview/capture.go` / L2 / P2 |
| C-061 | 跑马灯 7 项（`Live GSC data / Bing & Yandex / Nothing stored / …`） | 不适合整句照搬（含「数据不落库」与 go_seo 存储策略冲突、`28-tool MCP` 数字不符）。L0 改写为：本地运行 / 契约冻结 / 28 份报告 / 15 个 MCP 工具 / 证据可追溯 / 审批留痕 / 复测闭环 | L0 跑马灯 / L0 / P2 |
| C-062 | 跑马灯圆点色循环（黄/粉/绿/蓝） | 纯视觉（见 T-063/T-145）；文案无翻译项，记录以避免遗漏 | L0 / P2 |

### 5.4 PRINCIPLES 三卡（C-063 … C-072）

| 编号 | 素材 EN / ZH | 适合度与中文改写示例 | 落点 / 分层 / 优先级 |
|---|---|---|---|
| C-063 | 标签 `PRINCIPLES` / `原则` | 适合；go_seo 可写 `PRINCIPLES / 原则` 等宽标签，但工作台不新增营销区块 | L0 / P1 |
| C-064 | H2 `Three choices we made early. And kept making.` / `三个一开始就定下、一直没变的选择。` | 句式适合（短句 + 转折）。L0 改写：`几条一开始定下、至今没松的规矩。` | L0 / P2 |
| C-065 | 引言 `GSC gives you data. Most tools give you charts. We wanted the part in between…` / 中文版 | **语气模式最值得借鉴的一条**：三段反差 + 明确立场。改写：「GSC 给的是原始行，图表工具给的是曲线。go_seo 想做的是中间那一环——把变化指到具体页面和查询词，并把依据留在报告里。」 | L0 引言 / L0 / P1 |
| C-066 | 卡 01 序号 `01` + 标题 `Decay before the drop.` / `在暴跌之前发现衰退。` | 祈使句 + 危机感适合；go_seo 对应能力「流量衰退页面」。改写：`在掉下悬崖之前，先看到衰退。` | L0 卡 01 / P1 |
| C-067 | 卡 01 正文（12 个月按月打分） | 模式「具体数字 + 时机对比」适合；改写：「逐月比较 12 个月的页面表现，先修正在下滑的页面，而不是等流量掉完再复盘。」（go_seo 是否真有 12 个月取决于数据范围，L0 文案应写「按已授权的可用历史」避免夸大） | L0 / P1 |
| C-068 | 卡 02 标题 `Live, not stored.` / `实时读取，不存数据。` | **不适合照搬**：go_seo 任务书明确 PG 唯一主库。改写：「读得到，也留得住。」或「取值可追溯，不是一次性快照。」 | L0 卡 02 / P1 |
| C-069 | 卡 02 正文（无夜间同步、无数据库副本） | 不适合（与 PG 主库冲突）。改写：「每次报告都写清数据截止日、行数上限与口径；本地留的是紧凑聚合和证据，不是不可追溯的黑箱。」呼应 synthesis 的「数据诚实性」 | L0 / P1 |
| C-070 | 卡 03 标题 `MCP-native, day one.` / `从第一天起原生支持 MCP。` | 适合；go_seo 已有 15 个 MCP 工具且与 UI/CLI 共用 Dispatcher。改写：`MCP 与桌面共用一套工具。` | L0 卡 03 / P1 |
| C-071 | 卡 03 正文（OAuth + 28 工具 + 多引擎） | 数字与承诺需换。改写：「15 个标准 MCP 工具与桌面、CLI 共用同一套契约；写操作先走审批，调用留痕可回看。」 | L0 / P1 |
| C-072 | 编号 `01/02/03` 用等宽字 | 纯排版（T-002/T-141）；文案层记录为「编号不用中文数字」，工作台计数用「1 个 / 4 条」阿拉伯数字，保持一致 | 全站计数文案 / L1 / P1 |

### 5.5 EVERY TAB 20 张功能卡（C-073 … C-114）

> 这一组逐项对应素材第 6 节的 20 张卡。每张卡的文案结构是：`slug 徽章 + NN/20 + H3 + 正文 + How it works →`。go_seo 中**不用造 20 张营销卡**，但每张的 H3 与正文都可映射到一个现有报告/页面的说明文案——这正是「卡片文案语气」落地的最佳位置：`report_labels.go` 的 `Name`/`Description`（`reportLabels` 映射，被报告目录页读取）。下表给出「素材语气 → 中文改写示例 → 对应 go_seo 报告/落点」。若 go_seo 没有对应能力，明确标「无对应，不新增」。

| 编号 | 素材功能（EN / ZH） | 中文改写示例（保留节奏、替换事实） | go_seo 落点 / 分层 / 优先级 |
|---|---|---|---|
| C-073 | 01 dashboard / 仪表盘 · Multi-site dashboard | 名称「多站点总览」，说明「站点集中在一个列表，按状态与涨跌排序；点开看报告、证据与历史。」 | `overview.go` / `sites.go` / L1 / P1 |
| C-074 | 02 rank-tracking / 排名追踪 · Rank tracking | 「排名追踪：从报告与输入添加关键词，记录名次、变化与排名页面；换页会标出。」 | `rankings.go:21` / L1 / P1 |
| C-075 | 03 striking-distance / 排名机会 | 「第二页机会：找出离前十一步之遥的词，先看这些。」 | `report_labels.go` second-page / L2 / P1 |
| C-076 | 04 cannibalization / 蚕食检测 | 「关键词内耗：同一批词被多个页面争抢时，并排看谁的点击与排名更该留下。」 | `report_labels.go:23` / L2 / P1 |
| C-077 | 05 decay-map / 内容衰退 | 「流量衰退页面：按周期比较点击，先修正在掉的那几页。」 | `report_labels.go:43` / L2 / P1 |
| C-078 | 06 new-pages / 新晋页面 | 「新页面跟踪：列出最近开始拿到展示的页面与首次出现时间。」（无对应报告则保留为未来项，不新增） | 未来项 / P2 |
| C-079 | 07 topic-graph / 主题图谱 | 不做（synthesis 明确剔除 Wikipedia 主题图谱） | 不做 / — |
| C-080 | 08 versus-graph / 对比词图谱 | 不做（同上） | 不做 / — |
| C-081 | 09 international-seo / 语言分析 | 「按语言拆分：识别子目录与子域名，分别看趋势；点击落在哪个语言版本，写清楚。」（go_seo 有 segment-impact 可部分承载） | `report_labels.go` segment-impact / L2 / P2 |
| C-082 | 10 segment-trends / 分组趋势 | 「分群影响：把保存的筛选规则并排比较，看哪一群在涨、哪一群在跌。」 | `report_labels.go` / L2 / P1 |
| C-083 | 11 topic-clusters / 主题分组 | 「查询聚类：按你定的规则把查询词归组，同图比较走势。」 | `report_labels.go:63` / L2 / P1 |
| C-084 | 12 bing / 必应 | 「必应站长数据：只读接入，点击/展示/查询词与抓取统计一起看。」 | provider 设置页 / L1 / P2 |
| C-085 | 13 yandex / Yandex | 不做（尚未接入，不展示未来能力） | 不做 / P2 |
| C-086 | 14 indexing / 索引情况 | 「索引覆盖：Sitemap、抓取与 GSC 证据三方对照，缺口直接列出。」 | `report_labels.go` / L2 / P1 |
| C-087 | 15 site-migration / 网站迁移 | 无对应报告；若未来做，说明写「新旧 URL 并排，迁移前后日均点击对照」 | 未来项 / P2 |
| C-088 | 16 notes / 笔记 | 「变更笔记：记下改标题或改版，设复测时间；图上显示红色 N，点开就能看前后 14 天。」（功能与标记见 T-127） | `memory.go` + `overview.go` / L2 / P1 |
| C-089 | 17 export / 导出 | 「原始数据导出：按查询词/页面/设备/国家拆分，正则与区间筛选后导出 CSV；行数上限写在界面上。」 | `reports.go` 导出 / L2 / P1 |
| C-090 | 18 sharing / 分享 | 不适合（自托管工作台无 SaaS 分享链接）；若做本地报告导出，写「导出快照报告与 PDF，离线可看」 | 未来项 / P2 |
| C-091 | 19 extension / 浏览器扩展 | 不做（明确非目标，synthesis:118）；但「本地检查不上报」理念可写进 CLI 说明 | 不做 / — |
| C-092 | 20 mcp-server / MCP | 「MCP 服务：15 个标准工具，桌面/CLI/MCP 共用契约；写操作先审批。」 | `tools.go:19` / L1 / P1 |
| C-093 | 功能卡通用链接 `How it works →` / `使用说明 →` | 模式适合（动作 + 箭头）。go_seo 用「查看口径 →」「查看证据 →」更贴合报告语义；`ui.Link` 可用 | `reports.go` / L2 / P1 |
| C-094 | 卡片计数 `01/20 … 20/20` | 模式适合但 go_seo 报告是 28 份（冻结契约）；若做卡片列表用 `01/28`，并确保与 `docs/reference/report-*.json` 数量一致 | L0/L2 / P2 |
| C-095 | slug 徽章四色循环（黄→蓝→粉→绿） | 纯视觉（T-066）；文案层不引入英文 slug 到中文工作台 | L0 / P2 |
| C-096 | 卡 01 正文中的「pinning / gainers/decliners sorting」 | 语气点：具体操作动词。go_seo 站点列表可写「置顶、按涨跌排序」，保留动词密度 | `sites.go` / L1 / P1 |
| C-097 | 卡 02 正文「CSV/TXT 导入、换页标记」 | 适合；go_seo 排名页可写「支持粘贴或导入词表；排名页变化会标出。」 | `rankings.go` / L1 / P1 |
| C-098 | 卡 03 正文「positions 3–20, 30-day trend」 | 数字具体；go_seo 第二页机会写「第 11–20 名，附 30 天趋势」（若数据支持） | `report_labels.go` / L2 / P2 |
| C-099 | 卡 04 正文「clicks/impressions/position side by side」 | 适合；go_seo 内耗报告说明已有「找出互相争抢同一批词的内耗页面」（`report_labels.go:23`），可补「并排看点击与排名」 | `report_labels.go` / L2 / P1 |
| C-100 | 卡 05 正文「spot decaying pages before traffic drops off the cliff」 | 与 C-066 同模式；改为「在流量掉下悬崖前修掉正在衰退的页」，保留比喻 | L0 / P1 |
| C-101 | 卡 06 正文「first impression in last 6 months」 | 具体时间窗；go_seo 无对应，不编造 | — / P2 |
| C-102 | 卡 07 正文「Wikipedia 20 articles, two levels, 17 languages」 | 不做；数字堆砌正是 synthesis 反对的伪精确 | 不做 / — |
| C-103 | 卡 08 正文「23 language pairs」 | 不做 | 不做 / — |
| C-104 | 卡 09 正文「locale cannibalization」 | 概念可借鉴：语言版本互抢点击，可并入「关键词内耗」说明，不单列 | `report_labels.go:23` / L2 / P2 |
| C-105 | 卡 10 正文「Google's brand classification preset」 | 预设概念适合；go_seo 分群报告可写「按预设或自定义规则比较」 | `report_labels.go` / L2 / P2 |
| C-106 | 卡 11 正文「contains/exact/starts/ends/regex」 | 规则枚举适合；go_seo 正则能力已在研究/分群中使用，说明可写「包含、精确、前缀、后缀或正则」 | `report_labels.go` / L2 / P1 |
| C-107 | 卡 12 正文「11 countries weekly impressions」 | 数字需真实；go_seo Bing provider 有则写，无则省略 | provider 设置 / L2 / P2 |
| C-108 | 卡 13 正文「indexing trends, diagnostics, backlinks」 | 适合；Yandex 未接入，不写 | — / P2 |
| C-109 | 卡 14 正文「URL Inspection on sitemap or pasted list」 | 适合；go_seo 有 `url-inspect` 报告，说明写「输入 sitemap 或粘贴 URL 列表，实时检查收录状态。」 | `report_labels.go` / L2 / P1 |
| C-110 | 卡 15 正文「old vs new daily clicks」 | 无对应；未来若做写「新旧并排，日均点击对照」 | — / P2 |
| C-111 | 卡 16 正文「Red N markers, 1-click 14-day before/after」 | **高价值语气 + 交互模式**：保留「红色 N」「一键前后 14 天」的表达，配合 T-127 落地 | `memory.go` / `overview.go` / L2 / P0 |
| C-112 | 卡 17 正文「up to 25,000 rows, regex/ranges」 | 数字需与 go_seo 实际行数上限一致；建议写「按已配置的行数上限…上限在报告页标明」，不抄 25,000 | `reports.go` / L2 / P1 |
| C-113 | 卡 18 正文「revocable read-only link 1/7/30 days」 | 不适合（自托管）；改为「导出快照报告，离线可读」 | — / P2 |
| C-114 | 卡 19/20 合并尾部「28 tools / 7 prompts」 | 数字不符：go_seo 是 15 工具；写「15 个标准工具，同一套契约」，不写 7 个提示词模板（未实现） | `tools.go` / L1 / P1 |

### 5.6 VS 对比矩阵（C-115 … C-124）

| 编号 | 素材 EN / ZH | 适合度与中文改写示例 | 落点 / 分层 / 优先级 |
|---|---|---|---|
| C-115 | 标签 `VS THE ALTERNATIVES` / `横向对比` | 模式适合（大写等宽标签）。go_seo 不做营销对比页；若做 L0，写 `CAPABILITY MATRIX / 能力对照` | L0 / P2 |
| C-116 | H2 `Built to do the things other GSC tools can't, or won't.` | 攻击性口吻不适合 go_seo 的克制定位。改写：「专做那些容易被跳过的细节：口径、证据和复测。」 | L0 / P2 |
| C-117 | 引言 `● means end-to-end, ◐ partial or DIY, ○ not in product` | 图例模式适合；go_seo 若做能力矩阵应写「● 内置可用 · ◐ 部分支持 · ○ 未提供」，且必须与 `docs/02-capability-matrix.md` 一致 | L0 / P2 |
| C-118 | 移动端提示 `Swipe sideways…` / `左右滑动查看…` | 适合；go_seo 窄屏表格已有滚动提示（`preview-research-competitors.png` 显示「表格可左右滚动查看全部列」），语气一致，保留 | `reports.go` / L2 / P0 |
| C-119 | 表头 `Capability / Fuck SEO / Raw GSC / Looker Studio / SE Ranking / Ahrefs` | 不适合（竞品品牌）；若做改为「能力 / go_seo / 原始导出 / 商业工具」，且只用事实可证列 | L0 / P2 |
| C-120 | 行 `Multi-site dashboard` | 适合；go_seo 多站点总览已实现，写「多站点总览」 | `overview.go` / L1 / P1 |
| C-121 | 行 `Google + Bing + Yandex in one place` | 不适合（Yandex 未接）；写「多数据源（已接入的以设置页为准）」 | `settings.go` / L1 / P2 |
| C-122 | 行 `12-month page decay heatmap` | 数字需真实；写「按可用历史比较页面衰退」（不承诺 12 个月热图） | `report_labels.go` / L2 / P1 |
| C-123 | 行 `MCP server for AI agents` | 适合；写「MCP 工具（15 个）」 | `tools.go` / L1 / P1 |
| C-124 | 图例与「Free tier, no credit card」行 | 不适合（商业承诺）；用「本地运行 / 无账号门槛」替代，且不写「免费」作为功能 | L0 / P2 |

### 5.7 CTA 与页脚（C-125 … C-133）

| 编号 | 素材 EN / ZH | 适合度与中文改写示例 | 落点 / 分层 / 优先级 |
|---|---|---|---|
| C-125 | 引用语 `Stop reading raw GSC reports. Start fixing what they show you.` / `别再盯着 GSC 原始报表了。动手修它指出的问题。` | **祈使反差句式适合**；go_seo 改写：「别再对着原始行找原因。先打开那份写清口径的报告。」 | L0 CTA / P1 |
| C-126 | 署名 `Fuck SEO · DESIGN NOTES` / `Fuck SEO · 设计手记` | 品牌替换：`MYGO SEO · 设计手记`（等宽大写，T-144） | L0 / P2 |
| C-127 | 按钮 `Sign in with Google →` | 见 C-013，不重复造入口 | `auth_login.go` / P0 |
| C-128 | `// permanently free · no credit card` | 见 C-014，改为 `// 本机运行 · 凭据只存在本地配置` | L0 / P1 |
| C-129 | 版权 `© 2026 Fuck SEO` | 改写 `© 2026 MyGo SEO`；桌面「关于」页若无版权展示则不加 | L0 / P2 |
| C-130 | 页脚链接 Help Center / Terms / Privacy / Contact | 不适合（无服务条款/隐私政策页面）；保留「能力与命令」作为说明入口，不造空链接 | L0 / P2 |
| C-131 | 联系方式（微信/邮箱） | 不适合（个人联系方式不属于产品文案） | 不做 / — |
| C-132 | 「落地页没有 FAQ」 | 结构决策：go_seo 不新增 FAQ 区块；说明集中在「能力与命令」与报告口径（synthesis 的「数据诚实性」） | 不做 / P0（决策） |
| C-133 | CTA 直接接页脚 | 结构决策：若做 L0，保持短路径（Hero→预览→原则→功能→CTA→页脚），不加中间导航层 | L0 / P2 |

### 5.8 changelog 设计规范文案（C-134 … C-143）

> 这组是「文案即规范」的品类，最适合直接转化为 go_seo 的界面说明文字，落点在工作台高频位置。

| 编号 | 素材文案（设计规范） | 中文改写示例与落点 | 分层 / 优先级 |
|---|---|---|---|
| C-134 | 涨跌统一：`green ▲ and red ▼`、上期 0 显示 `—`、排名与 CTR 一位小数 | 写进「能力与命令」页的口径说明：「涨跌统一显示：改善为绿色 ▲，恶化为红色 ▼；上期无数据显示 —。排名与点击率保留一位小数。」配合 T-114/115/117/121 | L2 / P0 |
| C-135 | 日期格式：图表轴 `09/02`、表格 `Sep 3, 2026`、区间 `Sep 2 – Sep 29, 2026` | 中文版：「图表横轴 09/02，表格与菜单 2026年9月3日，区间 2026年9月2日 – 9月29日。」（工作台按中文习惯实现，见 T-109/T-151） | L2 / P1 |
| C-136 | 图表配色：本期实线、上期虚线，按指标着色 | 「对比图按指标着色：点击蓝、展示紫；本期实线，上期浅色虚线。」写入口径页，落 T-101/102/105/106 | L2 / P0 |
| C-137 | 面板一致性：详情面板与仪表盘用同卡片同颜色 | 「各页面的详情面板沿用同一套卡片与颜色。」这是 go_seo 已遵循的纪律（`uiCard` 20 文件复用），保持 | L1 / P0 |
| C-138 | 加载态：快加载不变暗，慢加载内容淡出、外框不动 | 「很快完成的操作不变暗；耗时操作内容会渐隐，外框保持不动。」落 T-058 | L1 / P1 |
| C-139 | MCP 28 工具 / 25 工具旧文案残留 | 数字纪律：go_seo 统一写「15 个标准工具」，任何界面不得出现其他数字；用单测断言 `tools.go` 文案与契约一致 | L1 / P0 |
| C-140 | OAuth 30 天滚动令牌 | 不适合（SaaS 授权模型）；go_seo 本地授权写 Google 授权失效引导（`styles.go:70-73`），不写令牌周期 | L1 / P0 |
| C-141 | 浏览器插件「当前页/整站 7d/28d/90d」 | 不做插件；周期数字 7/28/90 与 go_seo 一致，保留周期标签文案 | L2 / P1 |
| C-142 | 「read live metrics, summarize portfolio, log notes, add tracked keywords」 | 语气模板：动词并列。go_seo 的 AI 工作台提示写「读取本站证据、汇总多站表现、记录变更笔记」，与真实工具能力一致 | `ai_chat.go:142` / L2 / P1 |
| C-143 | Changelog 作为「组件文案口径」 | 结构建议：go_seo 把 `docs/01-product-spec.md` 的硬口径（数字、单位、未知处理）抽成界面可见的「口径说明」，不写在 changelog 里 | `settings.go` / L1 / P1 |

### 5.9 排版与组件表中的文案相关项（C-144 … C-155）

| 编号 | 素材项 | 中文改写示例与落点 | 分层 / 优先级 |
|---|---|---|---|
| C-144 | 导航胶囊文案 mono uppercase | go_seo 保留中文短标签；仅英文缩写（MCP、CSV、GA4、GSC）保持大写 | 全站 / L1 / P1 |
| C-145 | 侧栏分组标题 Pages/Keywords/Segments/Bing/Yandex/Tools | go_seo 用「工作台/运营/自动化/知识与能力/系统」；分组语义不同但都短，保留（T-096 仅调字体） | `shell.go:912-935` / L1 / P0 |
| C-146 | 品牌字 `font-extrabold tracking-tight` | 文案层不改动，见 T-098 | — / P1 |
| C-147 | `text-[9.5px]` 涨跌百分比 | 见 T-097；中文界面不降到 9.5px | — / P0 |
| C-148 | `text-[10px] uppercase tracking-wider` 图例色块标签 | go_seo 图例用「本期/上期」，中文不加字距 | `overview.go` / L2 / P1 |
| C-149 | `font-mono text-[12px] uppercase` slug 徽章 | 见 C-095；工作台不用英文 slug | — / P2 |
| C-150 | CTA 署名 mono `text-white/90` | 见 C-126 | L0 / P2 |
| C-151 | 对比表头首列 `CAPABILITY` / 其他列产品名 | go_seo 若做能力矩阵写「能力 / 本机 / 现有工具」，首列等宽大写中文无意义，用普通中文 | L0 / P2 |
| C-152 | 对比表符号 `● ◐ ○` | 符号可用，配中文图例（C-117）；无障碍标签写「内置/部分/未提供」，不只读符号 | L0 / P2 |
| C-153 | 预览图注 mono 居中 | 见 C-060 | L2 / P2 |
| C-154 | 移动端滑动提示 mono 12.5px | go_seo 现有「表格可左右滚动查看全部列」是中文说明，比纯提示更清楚，保留 | `reports.go` / L2 / P0 |
| C-155 | slug 徽章蓝底白字例外 | 纯视觉例外（T-066），无文案动作 | — / P2 |

### 5.10 go_seo 现有文案的语气对齐项（C-156 … C-186）

> 这一组不是素材逐字稿，而是把「主题语气纪律」（短句、具体数字、反差、承认未知、明确动作）应用到 go_seo 现有文案的具体改写建议。素材的 186 对文案在文档中以表格呈现的约 128 项已覆盖，剩余差额以本组对齐项补足到 186，保证「一样不落」的可执行性。

| 编号 | go_seo 现有文案 | 语气问题 / 改写示例 | 落点 / 分层 / 优先级 |
|---|---|---|---|
| C-156 | `"Google 授权已失效"` / `"请到「设置 / 审计」重新登录 Google 后再试。"`（`styles.go:70-73`） | 已经是「问题 + 动作」两段式，符合主题语气；保留，仅 nb 主题给徽章加黑边（T-064） | `styles.go` / L1 / P0（不改文案） |
| C-157 | `"无法连接 Google"` / `"网络或代理不可用。检查网络后点「重试」。"`（`styles.go:75-81`） | 同上；「点重试」是明确动作，保留 | `styles.go` / L1 / P0 |
| C-158 | `"报告参数不完整"` / `"该报告需要页面 URL、GA4 属性或规则 ID；请从报告目录重新打开并补齐。"` | 列举具体参数，符合「具体数字/对象」纪律；保留 | `styles.go:82-84` / L1 / P0 |
| C-159 | `"GA4 数据不可用"` / `"请检查站点组合里的 GA4 绑定和 Google 授权…"` | 保留；避免改成笼统「加载失败」 | `styles.go:84-86` / L1 / P0 |
| C-160 | `"数据源暂不可用"` / `"请稍后重试，或检查对应连接与授权。"` | 保留；「稍后重试」+ 检查项双动作，符合主题 | `styles.go:86-88` / L1 / P0 |
| C-161 | `"授权范围不足"` / `"当前 Google 授权缺少 Search Console 只读权限，请重新登录。"` | 保留；「只读权限」是具体口径，优于泛泛的「权限不足」 | `styles.go:88-90` / L1 / P0 |
| C-162 | 默认错误 `"操作失败"` / `"请查看技术详情，或稍后重试。"` | 保留；主题纪律「不猜测成功、给下一步」已体现 | `styles.go:91` / L1 / P0 |
| C-163 | 状态标签（`bindings.go:41-62`）：加载中/就绪/无数据/部分数据/加载失败/离线/依赖缺失/等待审批/状态未知 | 全部是两到四字短标签，符合主题；「状态未知」体现诚实口径，保留 | `bindings.go` / L1 / P0 |
| C-164 | AI 提示（`ai_chat.go:142`）：`发送只会调用所选模型，可能产生费用；不会自动抓取…引用按最近 %d 天的本机聚合摘要发送…` | 长句但信息完整，是 go_seo 的数据诚实性优势。建议断成三短句：「只会调用所选模型，可能产生费用。不会自动抓取、排名或研究。仅发送最近 %d 天的本机聚合摘要，不发送原始行。」更接近主题的短句节奏 | `ai_chat.go` / L2 / P1（注意该文件有未提交改动，实施时须基于当前工作区） |
| C-165 | AI 运行异常（`ai_run_views.go:68`）：`这次运行没有正常收尾；结束时间和缺失结果未知。重启只读取记录，不会补跑或扣费。` | 三短句 + 明确边界，已是主题语气范本；保留 | `ai_run_views.go` / L2 / P0（不改） |
| C-166 | `"用量：未提供"` / `"实付金额未提供"`（`ai_chat.go:539`、`ai_run_views.go:63`） | 「未提供」是核心诚实口径；保留，禁止改成 0 或估算值 | 全站 / L2 / P0 |
| C-167 | `"状态未知"` / `"状态未识别："+status`（`bindings.go:60`、`ai_run_views.go:20`） | 保留未知态；nb 主题只给未知徽章加黑边，不改文案 | `bindings.go` / L1 / P0 |
| C-168 | `"没有入选报告的发现。以下仅为输入摘要，不等于已复核结论。"`（`ai_run_views.go:366`） | 反差 + 边界声明，符合主题；保留 | `ai_run_views.go` / L2 / P0 |
| C-169 | `"正在读取 Sitemap；关闭界面不会取消已发出的请求。"`（`audit_forms.go:101`） | 副作用预警，符合主题；保留 | `audit_forms.go` / L1 / P0 |
| C-170 | `"正在写入当前知识库。关闭窗口不会中止已提交的操作。"`（`knowledge_forms.go:90`） | 同上；保留 | `knowledge_forms.go` / L1 / P0 |
| C-171 | `"我确认本次运行会产生 DataForSEO 费用"`（`research.go:315`，注意当前工作区已删除邻近的语义向量勾选项） | 明确的费用确认句，符合 L3 严肃场景；保留，禁止海报化（T-L3） | `research.go` / L3 / P0 |
| C-172 | `"警报来源未接入"` / `"没有需要处理的警报"`（`alerts.go:33,70`） | 短句 + 具体状态；保留 | `alerts.go` / L1 / P0 |
| C-173 | `"搜索表现下降、任务失败或报告出现警告时，会在这里汇总。"`（`alerts.go:71`） | 三种触发条件并列，符合「具体」纪律；保留 | `alerts.go` / L1 / P0 |
| C-174 | 报告副标「报告、研究历史与本地研究项目」（`shell.go:1157`） | 三个并列对象，短且具体；保留 | `shell.go` / L1 / P0 |
| C-175 | 研究项目说明「任意公开域名都可以作为本地研究对象…流量只显示 DataForSEO 估算。」 | 「只显示估算」是反伪精确纪律；保留 | `research_projects.go` / L2 / P0 |
| C-176 | 主题描述：「银灰分区与石墨强调，便于扫读密集表格。」（`theme.go:141`） | 「用途导向」的好文案。新增第 5 套主题写：「墨黑粗框与荧光黄选中，适合需要强视觉锚点的演示与空状态；密集表格请切回石墨。」主动告知弱风格边界 | `theme.go` 新 pack / L1 / P0 |
| C-177 | L0 CTA 引用语（素材 C-125 的 go_seo 版） | 「别再对着原始行找原因。先打开那份写清口径的报告。」（见 C-125） | L0 / P2 |
| C-178 | L0 原则卡 02（素材 C-068 的 go_seo 版） | 「读得到，也留得住：每次报告写清数据截止日与口径，本地保存紧凑聚合和证据。」 | L0 / P1 |
| C-179 | L0 原则卡 03（素材 C-071 的 go_seo 版） | 「15 个 MCP 工具与桌面共用契约；写操作先审批，调用留痕可回看。」 | L0 / P1 |
| C-180 | 跑马灯七项（素材 C-061 的 go_seo 版） | 「本地运行 / 契约冻结 / 28 份报告 / 15 个 MCP 工具 / 证据可追溯 / 审批留痕 / 复测闭环」 | L0 / P2 |
| C-181 | 空状态标题/说明（`styles.go:39-62`，18 个文件复用） | 保持「标题一句话 + 说明一句动作」。例：「先选择一个站点」「对话按当前 GSC 属性隔离。」（现状已符合）；nb 主题只改边框/阴影 | `styles.go` / L1 / P0 |
| C-182 | 状态徽章 + 详情（`sites.go:356-362`） | 保留「就绪/部分数据/等待审批」短标签 + 说明；nb 主题加黑边黄底（T-064） | `sites.go` / L1 / P0 |
| C-183 | 主题卡按钮文案「使用此主题 / 当前主题」（`theme_gallery.go:22-24`） | 动词短句，符合主题；新增「新粗野主义」卡沿用，不加营销形容词 | `theme_gallery.go` / L1 / P0 |
| C-184 | 导航副标 panelHint（`shell.go:1140-1175`） | 均为一句具体说明，如「失败任务与报告警告的统一收件箱」；保留，nb 主题加等宽标签样式即可 | `shell.go` / L1 / P0 |
| C-185 | 数字格式中的「—」占位（`overview.go:538,786,895`） | 「—」是主题里的诚实占位符（T-117）；全站统一用 em dash，不用 “N/A”/“0” 冒充 | 全站 / L2 / P0 |
| C-186 | 中英混排的术语（MCP / GSC / GA4 / CSV / CTR / SEO） | 保留英文缩写原样（等宽大写），中文说明在前；例「MCP 工具」「CTR 低于同类页面」。不写全大写中文标签，不引入语言切换 | 全站 / L1 / P1 |

### 5.11 文案改造的纪律总结

1. **不承诺未实现能力**：素材中的 28 工具、30 天令牌、25,000 行、12 个月热图、浏览器扩展等数字与能力，在 go_seo 中按实际契约改写或删除。
2. **不违背数据策略**：`永久免费/无需信用卡/不存数据` 与 go_seo 的 PG 唯一主库、费用确认机制冲突，全部替换。
3. **保留的是节奏，不是措辞**：`短句 + 具体数字 + 反差 + 明确动作`；中文为主，英文仅缩写与标签。
4. **未知就说未知**：`未提供`、`—`、`状态未知`、`不等于已复核结论` 是 go_seo 的差异化优势，主题化过程中不得弱化。
5. **L3 场景不海报化**：审批、费用、错误确认界面只借边框与颜色纪律，不借贴纸、跑马灯、大旋转（T-L3 / C-171）。

---

## 6. 汇总：按优先级的可执行批次

### P0（一个迭代内，建议顺序）

1. **新增 `nb-brutal` 主题包**：T-005/T-008~T-010/T-016~T-034、T-150；同步 `theme_test.go`、`theme_gallery_test.go`、`preferences.go` 校验。
2. **Go helper 骨架**：`internal/ui/brutal.go` 的 `nbInk/nbStroke/nbYellow/nbMonoFont/nbCard/nbPrimaryButton/nbTag/nbSegments/nbCheck/nbCountBadge`（T-035~T-064、T-092）。
3. **按钮/卡片/侧栏/导航换肤**：T-035~T-041、T-047~T-055、T-067~T-070、T-100、T-148。
4. **图表四色 + 对比虚线 + 图例日期**：T-024、T-030、T-101~T-107、T-112（注意上期曲线需新数据参数 T-105）。
5. **涨跌语义**：T-114~T-121（色 token、▲▼、排名反向语义单测）。
6. **数字对齐**：T-093/T-095 的 `FontFeatures("tnum")` 与右对齐。
7. **响应式与减动态基线**：T-132/T-146；验证 390×844 与 1180×760 双尺寸 + ReduceMotion Tester。
8. **文案口径项**：C-134~C-140、C-156~C-186 中「不改文案只改样式」的部分。

### P1（一个季度内）

1. 标记类功能接线：T-124~T-127（Google 更新黄区、G 图标、N 标记、14 天对比跳转）、C-111/C-088。
2. 动效纪律：T-038/T-039/T-043/T-058/T-076/T-129/T-131。
3. 次级组件：T-052/T-055/T-059（不做骨架屏的决策）/T-071~T-079/T-084~T-090。
4. 排版微调：T-093~T-100、C-164、C-176。
5. L0 页面（若立项）：T-014/T-063/T-135 等 L0 项与对应 C 项。

### P2（选择性投入）

- 外层完整海报页：点阵、大旋转、跑马灯、贴纸、CTA 蓝卡、20 功能卡、对比矩阵、FAQ 不加（C-132）。
- 明确不做：柱状/热力/堆叠图缺数据时不硬造（T-113）、Yandex 未接不展示（C-034/C-085）、浏览器扩展（C-091）、主题图谱（C-024/C-025）、骨架屏（T-059）、斜条纹警示（T-065）。

### 全局验收脚本（建议）

```text
1. go test ./...                             # 全部单测通过（含新增 nb token 断言）
2. go run ./cmd/uipreview                    # 重新生成预览截图到临时目录
3. 逐张比对旧六张 build/previews/*.png        # 石墨浅色截图应逐像素一致
4. 新截图：nb-brutal × (浅色/深色) × (1180×760 / 390×844) × (常规/ReduceMotion)
5. 检查清单：按钮 4→6→0、卡片 2px+5px、tabular-nums、▲▼、黄区/N 标、40px 触控、无点阵、暗色边框双轨
6. git status：确认未提交改动 ai_chat.go / research.go 未被覆盖，文档为唯一新增文件
```

### 逻辑检查完成，未发现明显漏洞

- 分层边界明确：L0 强风格、L1 结构弱风格、L2 数据弱风格、L3 特殊场景不海报化，无一处建议要求在工作台铺点阵或跑马灯。
- 主题隔离：所有建议走「新增 pack / 新增 helper / themeID 分派」，现有 4 套主题与 `TestVermilionAppearance` 的固定标尺不受影响。
- 数据诚实性：所有数字与承诺按 go_seo 实际契约改写，`未提供`/`—`/`状态未知` 口径保留；未引入需要新后端接口的视觉功能而不加说明（T-105/T-113/T-124/T-127 已标注数据依赖）。
- 暗色例外：采用「描边黑、文字亮」双轨（T-148），避免 `#111` 边框在 `#121212` 底上消失；对比度断言需按背景分别验证。
- 未提交改动：文档中对 `ai_chat.go:142`、`research.go:315` 的引用均基于当前工作区状态，未修改这些文件。

---

**关联文档**：主题规范 [fuckseo-theme-spec.md](../design/fuckseo-theme-spec.md) · 素材 [fuckseo-theme-assets.md](../design/fuckseo-theme-assets.md) · 产品定位 [01-product-spec.md](../01-product-spec.md) · 竞品综合 [synthesis.md](../competitive/synthesis.md)
