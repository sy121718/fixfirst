# go_seo 全量现状基线（以代码为准）

> 日期：2026-11-29。分支：`ui/browse-first-refit`（`main` 为默认分支）。
> 方法：对 `/home/sky/project/go/go_seo` 全仓做只读扫描——`cmd/`、`internal/` 全部 39 个一级子目录与 7 个嵌套子目录、`migrations/`、`tests/`、`scripts/`、`docs/`、`go.mod`，逐文件读取注册中心、导出符号与测试；所有数字均为实测，不采信文档宣称。`go build ./...` 实测通过（退出码 0）；`go test ./... -list '.*'` 实测发现 400 个 `Test*` 函数。
> 用途：后续"以 go_seo 为主体吸收竞品功能"的对照基准。每个结论均带文件路径（相对路径前缀统一为 `/home/sky/project/go/go_seo/`）。
> 注意：`internal/ui/ai_chat.go`、`internal/ui/research.go` 有用户未提交改动，另有 3 个 UI 测试文件被删除（`docling_vision_test.go`、`research_hub_test.go`、`research_plan_test.go`）；本基线记录的是**当前工作树**状态，且本次研究未修改任何文件、未提交 git。

## 0. 读法与口径定义

| 术语 | 本文定义 |
|---|---|
| 真实注册 | 代码中有明确的 map/slice/switch/init 注册动作，且运行时能被分发到（调用链可追踪）。仅有冻结 JSON 清单不算注册。 |
| 真实实现 | 有实质计算/网络请求/持久化代码；"显式 `dependency_missing` 降级"算诚实实现但未接线数据源；固定返回降级的桩不算真实实现。 |
| 未接线 | 代码存在且完成度不低，但生产调用链无任何调用方（仅测试引用），或 handler 是固定降级桩。 |
| 文档宣称 | 出现在 README、`docs/*.md`、`docs/reference/*.json` 中但代码无法验证的陈述。 |

基线文档分四层证据：**冻结契约清单**（`docs/reference/contract-manifest.json` 及嵌入副本 `internal/contracts/catalog_data.json`）→ **代码注册表**（`internal/contracts/catalog.go`、`internal/reports/catalog.go` 等）→ **handler 实现**（`internal/cli/`、`internal/reports/`、`internal/mcp/`）→ **测试**（`tests/contract/`、`tests/integration/`）。四层都齐才算"闭环"；缺任一层在差异清单中标注。

---

## 1. 仓库总览

### 1.1 规模与语言栈

| 项目 | 实测值 | 证据 |
|---|---|---|
| Go 源文件 | 348 个（含测试），其中生产代码约 260 个 | `find . -name '*.go'` |
| Go 代码行数 | 97,518 行（含测试）；生产代码 `internal/` 约 71,829 行 | `wc -l` 汇总 |
| `internal/` 一级目录 | 39 个；另有 7 个嵌套目录（providers 6 + skills/native 1） | `ls internal/` |
| `internal/ui/` | 100 个 Go 文件、26,864 行（含测试），403 个导出声明——全仓最大模块 | 逐目录统计 |
| 测试函数 | 400 个（含 UI 103、集成 69、契约 32、netproxy 24、researchdata 24、dashboard 18、docbase 16 等） | `go test ./... -list '.*'` |
| 直接依赖 | 5 个：`github.com/egoist/mygo v0.10.0`、`github.com/jackc/pgx/v5 v5.13.0`、`github.com/unitedrhino/docling v1.6.2`、`golang.org/x/net v0.59.0`、`golang.org/x/sys v0.49.0`、`modernc.org/sqlite v1.62.0`（实际 6 个） | `go.mod` |
| go 版本 | `go 1.27.4` | `go.mod:3` |
| 前端资源 | **无** TS/JS/CSS/HTML 模板目录；UI 全部是 Go 内嵌 MyGo DSL 控件 | `find internal -type f ! -name '*.go'` 仅 2 个 JSON |

### 1.2 cmd/ 入口清单（6 个）

| 入口 | 文件 | 职责 | 装配链 |
|---|---|---|---|
| `seoapp` | `cmd/seoapp/main.go`（12 行） | 兼容 CLI 薄壳，`os.Exit(cli.Run(os.Args[1:], ...))` | 唯一调用 `internal/cli.Run` |
| `desktop` | `cmd/desktop/main.go`（52 行） | MyGo 桌面 shell | `netproxy.Bootstrap()` → `contracts.NewRegistry()` → `app.New(registry)` → `reports.NewService(ProductionDepsFromEnv())` → `mcp.RegisterReportHandlers` + 28 个 `report.*` 注册 → `ui.NewDesktopShell(Deps{...})`。手工构造注入，无 DI 框架 |
| `service` | `cmd/service/main.go`（103 行） | PG 常驻服务 | 需 `MYGO_SEO_DSN` + `MYGO_SEO_SERVICE_SITES`，缺失即退出码 2 并声明"暂停/无执行器" |
| `scheduler` | `cmd/scheduler/main.go`（130 行） | 本地 SQLite 常驻调度器 | automation + 心跳文件防双开 + `-once`/`-interval`；报告经 `reportAdapter.RunReport` 剥离 `report.` 前缀调 `service.RunReport` |
| `migrate` | `cmd/migrate/main.go`（21 行） | PG 迁移 | 仅读 `MYGO_SEO_DSN` → `store.Migrate(ctx, dsn)`；无 dry-run、无版本查看、无回滚子命令 |
| `uipreview` | `cmd/uipreview/`（10 文件，约 1800 行） | UI 预览/截图工具 | 独立装配 shell 与场景（`scenes.go`、`home.go`、`research.go`、`chat.go`、`documents.go`、`workspace.go`），6 个测试 |

### 1.3 模块依赖图（实测 import 关系）

```
contracts  ←── cli, reports, mcp, service, crawl, providers, knowledge, research,
             indexing, skills, dashboard, extensions, app, agent, memory, sitefile,
             sitebuilder, automation, rank(间接), ui, researchdata
store      ←── agent, research, service, sitebuilder, indexing, knowledge (均 PG)
localdb    ←── aichat, automation, memory, rank, researchdata, sitefile, ui,
             datacache, scheduler, uipreview
localvec   ←── docbase, memory
ai         ←── aicfg, docbase, ui
research   ←── researchdata, rank, service, skills/native, providers(dataforseo/ahrefs), ui
reports    ←── cli, mcp, service, ui, skills/native
ui         ←── 依赖几乎所有业务模块（39 个 internal 包中直接 import 27 个）
```

关键观察：
- `internal/agent` 与 `internal/knowledge` **零生产调用方**，仅被集成测试引用（详见 §9.1、§9.2）。
- `internal/seoteam`、`internal/dshteam`、`internal/localvec`、`internal/notify`、`internal/extensions`、`internal/sitemap`、`internal/docparse`、`internal/policy` 无内部依赖（纯叶子模块）。
- `internal/datacache` 自引用是因为其测试包 import 自身；生产只依赖 `localdb`。
- `internal/ui` 是唯一的"上帝模块"，把 CLI、MCP、报告、研究、知识、AI 等全部装配到桌面控件层；业务后端没有独立 HTTP API 服务（`docs/integration/README.md` 亦确认"没有 HTTP API 服务路由"）。

### 1.4 构建与质量门禁

- `go build ./...` 实测通过。
- `scripts/check-all.sh` 四步：gofmt 检查（`gofmt -l cmd internal migrations tests` 非空即失败）→ `go vet ./...` → `go build ./...` → `go test ./... -count=1`。脚本头注释明确"PG 集成测试依赖本机 PostgreSQL；不可达时测试会显式失败而不是跳过"。脚本**不调用 `cmd/migrate`**。
- README 给出的严格门禁：`MYGO_SEO_REQUIRE_FULL_COVERAGE=1 go test ./tests/contract -run '^TestMatrixCoverage$'`；由于 `verification.json` 无 `planned` 记录（220 implemented + 5 dependency_missing），该开关实际总是通过。
- `.code-review-graph/` 目录存在但只有 `.gitignore`（空图谱缓存）；项目根**没有 CLAUDE.md**，规则来自用户全局 `~/.claude/CLAUDE.md`。

### 1.5 验证基线的时效与 Dispatcher 真实覆盖面（关键前提）

**验证记录滞后 40 个提交**：`docs/reference/verification.json` 的 `.commit = 0c4d4fae`（2026-11-19），当前 HEAD 为 `b4ee2ef`；`git rev-list --count 0c4d4fae..HEAD` 实测 **40**。其间 SQLite 切换、内置 Skills 清单、Docling 全格式解析、研究动作台、UI 浏览优先重做、代理支持等提交**全部未反映**在 225 条验证记录中。`docs/01-product-spec.md:3`、`docs/02-capability-matrix.md:3` 自声明"并非已实现功能清单"，`docs/03-implementation-plan.md:3` 自声明"待评审计划"，三份计划文档状态列仍全部 `planned`（`docs/02` 中 88 次），与 README 的"T01–T11 已实现"构成**文档内部口径冲突**。

**严格门禁 ≠ 能力真实通过**：`tests/contract/coverage_test.go:145-158` 的 `TestMatrixCoverage` 只检查"无 planned"+ implemented 记录"有 go test 命令字符串+ evidence 文件存在"，不校验测试函数真实存在、不运行测试、不检查 evidence 内容；`docs/verification.md:36` 引用的 `TestOAuth` 无同名函数（实际是 `TestOAuthPKCEAndRefresh` 等 4 个），76 条 CLI 记录统一引用 `TestCLIManagementSurface`（它只是遍历 verification.json 做路由批量检查）。全库 `contract_pass=0`、`live_pass=0`（`docs/verification.md:50` 已诚实注明"28 报告使用合成夹具、未取得上游 golden"）。

**"统一 Dispatcher"实际只覆盖 MCP + 报告**：`internal/app/dispatcher.go:36-46` 实现完整，但生产代码只有两处注册——`internal/mcp/report_handlers.go:28-45`（15 个 MCP 工具）与 `:49-58`（28 个 report），合计 **43 项**。冻结契约的 225 个核心 operation 中，`cli.*`(128)、`research.*`(13)、`submit.*`(6)、`skill.*`(19)、`section.*`(16) 均无 Dispatcher handler，走独立路由（CLI 多层 switch、`reports.Runner`、native registry）。未注册操作返回 `CodeNotImplemented`（`dispatcher.go:42`、`cli.go:56-63`），不是静默失败，但"UI/CLI/MCP/模型工具同一入口"的宣称只在一部分成立。

---

## 2. 契约体系：59 命令 / 128 帮助入口 / 28 报告的真实注册

### 2.1 冻结契约的单一数据源

`docs/reference/contract-manifest.json`（211 KB）与 `internal/contracts/catalog_data.json`（208 KB）**字节完全一致**（agent 实测 MD5 均为 `762942fd26e3922875a79a31c06a504a`；另有 SHA-256 `8fe747e7ef750d630b5c2769e8af4862cf5dbcad046f314c1822c359092ee29b` 的记录，两者口径不同但都证明一致）。后者由 `internal/contracts/catalog.go:13` 的 `//go:embed catalog_data.json` 编入二进制。因此"文档契约"与"二进制契约"不是两份东西，而是同一份数据——这是理解本项目数量核对的关键。

`internal/contracts/catalog.go` 的 `NewRegistry()` 从清单生成 **267 个 `OperationSpec`**（`tests/contract/catalog_test.go` 断言值），覆盖 128 CLI + 28 报告 + 15 MCP + 16 section + 13 research + 6 submit + 19 skill + 42 removed。注意：`OperationSpec.MappingStatus` 全部为 `"planned"`，这是"上游映射计划"字段，**不代表实现状态**；与 `verification.json` 的 220 `implemented` 是两套口径，不可混用。

`internal/contracts/types.go` 定义 `Scope`（device/workspace/site 三级）、`Request`、`Result`、`EvidenceRef`、`Dispatcher` 接口、稳定错误码；`validate.go` 实现 `Scope.Validate()` 与 `Request.Validate(reg)`（removed/group 拒绝、scope 匹配、params 必须是 JSON 对象）。`app.New(registry)`（`internal/app/dispatcher.go`，48 行）实现 `Dispatcher.Execute`：先校验再查处理器，未注册返回 `CodeNotImplemented`。

### 2.2 CLI 分发结构

入口：`cmd/seoapp/main.go:10-12` → `internal/cli/cli.go:16` 的 `Run(args, stdout, stderr) int`。

**没有传统"命令名 → handler"的大注册表**，而是"冻结清单（数据）+ 多层分发（代码）"：

| 分发层 | 位置 | 内容 |
|---|---|---|
| 顶层 switch | `internal/cli/cli.go:23-68` | `help`/`-h`/`--help`、`version`、`catalog`、`reports`（list/describe/run）、`report`（主报告） |
| 特例 | `cli.go:37-42` | `content optimize` → `content-optimization` 报告；`crawl-queue` → `runCrawlQueue`（复用 `top-fixes` + 抓取器，注释明确"不是持久任务队列"） |
| 报告别名表 | `internal/cli/reports.go:192-222` | `reportCommandIDs map[string]string`，28 个键，把上游命令别名映射到报告 ID |
| 管理命令 switch | `internal/cli/manage.go:37-99` | `runManaged()` 内 23 个 case 覆盖 25 个词（本地管理面 + 外部能力显式降级） |
| 契约兜底 | `cli.go:60-68` | 拼 `cli.<path>` 在 registry 查找；group → `group_not_executable`、未接入 → `not_implemented`（退出码 2，`--json` 为 3） |

### 2.3 59 个顶层命令（全部有代码路由）

数据源：`internal/contracts/catalog.go:131,369-372` 的 `ManifestRegistry.commands`（直接复制自 manifest 的 59 条字符串），`cli.go:125-140` 的 `printHelp()` 打印其长度。59 条命令与 `baseline.json.commands`、`contract-manifest.json.cli.commands` 三方一致。

| # | 命令 | 代码路由 | 实现性质 |
|---|---|---|---|
| 1 | `init` | runManaged → `runOnboarding` | 本机初始化（`start` 别名） |
| 2 | `analytics` | runManaged → `runAnalytics` | 已连接 provider 数据读取；部分仅保存凭据引用 |
| 3 | `auth` | runManaged → `runAuth` | OAuth 登录/刷新/账号管理 |
| 4 | `mcp` | runManaged → `runMCP` | MCP 本机配置/构造 |
| 5 | `doctor` | runManaged → `runDoctor` | 本机诊断 |
| 6 | `status` | runManaged → `runDoctor` | `doctor` 别名（help 原文与哈希完全相同） |
| 7 | `privacy` | runManaged → `runPrivacy` | 本地隐私设置 |
| 8 | `telemetry` | runManaged → `runTelemetry` | 遥测开关持久化 |
| 9 | `reset` | runManaged → `runReset` | 需 `--confirm` 否则拒绝 |
| 10 | `cache` | runManaged → `runCache` | 本地缓存统计/清理 |
| 11 | `logs` | runManaged → `runLogs` | 本地日志修剪 |
| 12 | `crawl` | `reportCommandIDs` → `site-crawl` | 真实抓取报告 |
| 13 | `crawl-queue` | `cli.Run` 特例 → `runCrawlQueue` | 复用 top-fixes；`runManaged` 中同名 case 为**死分支** |
| 14 | `content` | `content optimize` 特例 | → `content-optimization` 报告 |
| 15 | `providers` | runManaged → `runProviders` | provider 连接/断开/状态（仅保存凭据引用） |
| 16 | `export` | runManaged → `runExport` | 本地导出 |
| 17 | `index-coverage` | `reportCommandIDs` | 真实报告 |
| 18 | `link-recover` | `reportCommandIDs` → `link-recovery` | 真实报告 |
| 19 | `rules` | `reportCommandIDs` → `crawler-rules` | 静态规则，无外部依赖，返回 complete |
| 20 | `explain` | `reportCommandIDs` → `explain-crawl-issue` | 真实报告 |
| 21 | `refresh-priorities` | `reportCommandIDs` | 真实报告 |
| 22 | `redirect-trace` | `reportCommandIDs` | 真实报告 |
| 23 | `skill` | runManaged → `runSkill` | 本地 skills 安装/列表/运行 |
| 24 | `start` | runManaged → `runOnboarding` | 本机初始化 |
| 25 | `setup` | runManaged → `runOnboarding` | 本机配置 |
| 26 | `site` | runManaged → `runSite` | 站点新建/检查/引导 |
| 27 | `login` | runManaged → `runAccount` | **`verification.json` 标 `dependency_missing`**：seoskill.dev 云账号未实现；本机 Google 授权走 `auth login` |
| 28 | `logout` | runManaged → `runAccount` | 本地登出 |
| 29 | `next` | `reportCommandIDs` → `search-performance-overview` | 真实报告 |
| 30 | `report` | `Run` switch → `runMainReport` | 主报告 15 section / 单 section |
| 31 | `page` | `reportCommandIDs` → `page-opportunities` | 真实报告 |
| 32 | `compare` | `reportCommandIDs` → `segment-impact` | 真实报告 |
| 33 | `index` | `reportCommandIDs` → `index-coverage` | 真实报告 |
| 34 | `data` | runManaged → `runGSCData` | GSC 数据读取 |
| 35 | `research` | runManaged → `runResearch` | 研究服务（需 DB/凭据，否则 dependency_missing） |
| 36 | `lint` | runManaged → `runLint` | 本地文案 lint |
| 37 | `submit` | runManaged → `runSubmit` | 提交（需 PG，否则 dependency_missing） |
| 38 | `feedback` | runManaged → `runFeedback` | 本地反馈落盘 |
| 39 | `reports` | `Run` switch → `runReports` | list/describe/run |
| 40 | `segment-impact` | `reportCommandIDs` | 真实报告 |
| 41 | `striking-distance` | `reportCommandIDs` | 真实报告 |
| 42 | `update-postmortem` | `reportCommandIDs` | 真实报告 |
| 43 | `sites` | runManaged → `runSites` | 站点列表（接 GSC `ListSites`） |
| 44 | `gsc-query` | runManaged → `runGSCData` | GSC 数据读取 |
| 45 | `url-inspect` | `reportCommandIDs` → `audit-page` | 真实报告 |
| 46 | `updates` | runManaged → `runUpdates` | Google 更新事件 |
| 47 | `traffic-anomaly` | `reportCommandIDs` | 真实报告 |
| 48 | `update-correlate` | `reportCommandIDs` → `update-correlation` | 真实报告 |
| 49 | `ai-referrals` | `reportCommandIDs` | 真实报告（需 GA4） |
| 50 | `audit-page` | `reportCommandIDs` | 真实报告 |
| 51 | `second-page` | `reportCommandIDs` | 真实报告 |
| 52 | `cannibal` | `reportCommandIDs` → `cannibalisation` | 真实报告 |
| 53 | `decaying` | `reportCommandIDs` → `decaying-pages` | 真实报告 |
| 54 | `quick-wins` | `reportCommandIDs` | 真实报告 |
| 55 | `page-opportunities` | `reportCommandIDs` | 真实报告 |
| 56 | `perf` | `reportCommandIDs` → `performance-audit` | 真实报告 |
| 57 | `internal-links` | `reportCommandIDs` | 真实报告 |
| 58 | `ctr-underperformers` | `reportCommandIDs` | 真实报告 |
| 59 | `query-cluster` | `reportCommandIDs` → `query-clusters` | 真实报告 |

### 2.4 128 帮助入口的构成

| 项目 | 实测 | 证据 |
|---|---|---|
| `docs/reference/upstream-help.json` 键数 | 128（如 `init`、`analytics clicky connect`） | Python 解析 |
| `contract-manifest.json.cli.helpEntries` | 128 条，字段 `path/topLevel/depth/isGroup/usage/arguments/flags/helpSha256/sourceLocator` | jq |
| path 双向差集 | 空（128/128 匹配）；`helpSha256` 128/128 与原文 SHA-256 一致 | `tests/contract/catalog_test.go:243-247,305-378` 逐字节断言 |
| 层级分布 | depth=0：59（顶层）；depth=1：47；depth=2：22 | 统计 |
| 分组入口 | 13 个：`analytics`、`auth`、`cache`、`content`、`export`、`logs`、`mcp`、`perf`、`providers`、`reports`、`site`、`skill`、`telemetry`（全为 depth=0） | helpEntries `isGroup=true` |
| 唯一 help 哈希 | 127（doctor/status 重复） | 统计 |

**59 与 128 的关系**：59 顶层命令 + 69 子命令 = 128 帮助入口。`cli.helpEntries` 是帮助原文与参数契约，`cli.commands` 是顶层可执行名；CLI 的 `help` 输出只打印后者。

### 2.5 28 个报告的注册与实现

| 层次 | 位置 | 说明 |
|---|---|---|
| 冻结目录 | `internal/reports/catalog.go:12-14,41-63` | `//go:embed catalog_data.json`，`mustLoadCatalog()` 强制 `len == 28`，校验 ID/分类/schema/DescribeSHA256 完整且无重复，否则 panic |
| 处理器注册 | `internal/reports/register.go:9-24` | `Registrar`/`registrars []Registrar`/`AddRegistrar()`/`RegisterAll()`；各实现文件 `init()` 追加 |
| 执行器 | `internal/reports/runner.go:10-59` | `Runner{handlers map[string]Handler}`、`Register`（重复 ID panic）、`Run`（校验 scope/site/schema 后调用 handler；未接入返回 `not_implemented`） |
| 服务装配 | `internal/reports/service.go:10-46` | `Service{Runner, Sections}`、`RunReport`、`RunMain` |
| 参数校验 | `internal/reports/validate.go:38-56` | JSON Schema 子集（object/array/string/integer/number/boolean/anyOf/const/enum/pattern/format） |
| 依赖降级 | `internal/reports/deps.go:110-138` | `DataDeps`、`MissingDependency()` → `dependency_missing`，不伪造数据 |
| 生产依赖 | `internal/reports/production.go:37-95` | `ProductionDeps()` / `ProductionDepsFromEnv()`：GSC/GA4/Bing + OAuth；Clicky/Simple/DataForSEO/Ahrefs 不在报告数据依赖中 |
| 主报告 section | `internal/reports/sections.go:13-107`、`section_runner.go:12-162` | 15 常规 section + 1 托管 `weekly-audit` |

28 个报告全部有真实 handler（0 stub、0 缺失、0 未注册）。关键实现文件分布：

| 实现文件 | 行数 | 承载报告 |
|---|---|---|
| `internal/reports/opportunities.go` | 3359 | quick-wins、striking-distance、ctr-underperformers、second-page、query-clusters、cannibalisation、decaying-pages（注册在 L3337-3355，分析函数数千行） |
| `internal/reports/technical.go` | 2434 | site-crawl、audit-urls、audit-page、top-fixes、internal-links、crawler-rules、explain-crawl-issue、redirect-trace、performance-audit（注册在 L36-44） |
| `internal/reports/diagnosis.go` | 2128 | traffic-anomaly、segment-impact、search-performance-overview、refresh-priorities、update-correlation、update-postmortem（注册在 L2109-2124） |
| `internal/reports/monitoring.go` | 823 | index-coverage、link-recovery、setup-check（注册在 L24-26） |
| `internal/reports/ai_search.go` | 1854 | ai-referrals、content-optimization、page-opportunities（注册在 L30-32） |
| `internal/reports/main_sections.go` | 1798 | 15 主 section 中的 7 个额外 section 处理器 |

`docs/reference/report-*.json` 共 28 个文件，文件名与 28 个目录 ID 双向差集为空；`describeSha256` 28/28 一致。另有 8 个 ID 在 section 执行器注册但不属于 28 冻结报告：`overview`、`ai-queries`、`image-search`、`bing`、`issues`、`progress`、`teardown`（`main_sections.go:30-36`）与 `weekly-audit`（`weekly.go:13`，映射到 search-performance-overview）——这是设计分层，不是差异。

### 2.6 契约层的差异与盲区

| 差异 | 证据 |
|---|---|
| 17 个 `cli.renamed` 命令仍可在 `reportCommandIDs` 正常执行且**无弃用警告**。`upstream-behavior.json` 冻结行为是 `quick-wins` 退出码 2 并打印"`seo quick-wins` is now `seo report --section quick-wins`…"，当前实现直接执行报告 | `cli.Run` 无弃用逻辑；`catalog_test.go:597-602` 只校验 JSON 夹具本身，不校验 CLI 实际输出 |
| `crawl-queue` 在 `runManaged` 的 case 为不可达死分支 | `cli.go:40-42` 提前拦截；`manage.go:95-96` 永不命中；无测试能发现 |
| `OperationSpec.MappingStatus` 全为 `planned` 而 `verification.json` 220 项为 `implemented` | 两套口径并存，易被误读 |
| `verification.json` 备注"92 项 CLI 管理入口已路由"无明细 | 文件内无定义，无法与 59/128 映射 |
| 测试 `TestCLIManagementSurface` 遍历 128 入口只断言"不落回 unknown/not_implemented、退出码∈{0,2,3}、stdout 是合法 JSON" | `tests/contract/cli_manage_test.go:12-46`；`dependency_missing` 与成功同等通过，无语义断言 |
| 报告 parity 用例覆盖约 22/28 报告 + 7 section | `tests/contract/parity_*_test.go` 共 39 例；`docs/verification.md:50` 明示"合成契约夹具、未取得上游逐字节 golden，未标 contract_pass" |

---

## 3. MCP 工具与 Skills 的真实状态

### 3.1 MCP 服务端：15 个工具，6 真 9 桩

| 环节 | 位置 | 说明 |
|---|---|---|
| 工具元数据 | `internal/mcp/server.go:10-16` | `Tool{Name,Description,RequiredScope,Permissions}` |
| 描述表 | `internal/mcp/server.go:18-34` | 静态 map，**恰好 15 条**中文描述 |
| 目录生成 | `internal/mcp/server.go:47-67` | `ListTools()` 过滤 `contracts.NewRegistry().Catalog()` 的 `SurfaceMCP` |
| 权限策略 | `internal/contracts/catalog.go:435-447` | `mcpPolicy` 三档 |
| stdio 协议 | `internal/mcp/protocol.go:69-108` | `initialize`/`ping`/`tools/list`/`tools/call`，协议版本 `2024-11-05` |
| 输入 schema | `internal/mcp/protocol.go:129-139` | **所有工具共用** `{"type":"object","additionalProperties":true}`（L136），无逐工具真实 schema |
| 处理器注册 | `internal/mcp/report_handlers.go:11-46` | 15 个 `dispatcher.Register("mcp.<name>")` |
| 唯一启动点 | `internal/cli/manage.go:699-705` | `seoapp mcp serve` 才启动 stdio 服务；桌面 UI 不启动服务端 |
| 出站客户端 | `internal/mcp/client.go:10-69` | `OutboundClient` 有白名单校验，**生产零调用**，仅测试使用 |

15 个工具逐一如下（处理器映射来自 `internal/mcp/report_handlers.go:28-45`）：

| # | 工具名 | RequiredScope / 权限 | 处理器 | 状态 |
|---|---|---|---|---|
| 1 | `seo_sites` | Workspace / `remote_client,workspace_member` | L37 `missing("GSC 属性列表的生产适配器")` | **桩** |
| 2 | `seo_next` | Site / `remote_client,site_read` | L31 → `report("search-performance-overview")` | 复用报告 |
| 3 | `seo_report` | Site / 同上 | L28-30 → `service.RunMain` | 复用报告（唯一端到端验证过的工具） |
| 4 | `seo_page` | Site / 同上 | L38 `missing(...)` | **桩** |
| 5 | `seo_compare` | Site / 同上 | L32 → `report("segment-impact")` | 复用报告 |
| 6 | `seo_index` | Site / 同上 | L33 → `report("index-coverage")` | 复用报告 |
| 7 | `seo_submit` | Site / `remote_client,site_write,budget_approval` | L41 `missing("IndexNow/... 凭据")` | **桩** |
| 8 | `seo_research` | Site / `remote_client,site_read,budget_approval` | L42 `missing("DataForSEO/Ahrefs 凭据")` | **桩** |
| 9 | `seo_data` | Site / `remote_client,site_read` | L39 `missing(...)` | **桩** |
| 10 | `seo_lint` | Site / 同上 | L40 `missing(...)` | **桩** |
| 11 | `seo_crawl` | Site / 同上 | L34 → `report("site-crawl")` | 复用报告 |
| 12 | `seo_internal_links` | Site / 同上 | L35 → `report("internal-links")` | 复用报告 |
| 13 | `seo_list_providers` | Workspace / `remote_client,workspace_member` | L43 `missing(...)` | **桩** |
| 14 | `seo_describe_provider` | Workspace / 同上 | L44 `missing(...)` | **桩** |
| 15 | `seo_run_provider` | Site / `remote_client,site_read,budget_approval` | L45 `missing(...)` | **桩** |

**关键结论**：15 个工具全部注册，但只有 6 个接到真实报告服务；另外 9 个是固定返回 `dependency_missing` 的桩（`reports.MissingDependency`，`internal/reports/deps.go:133-138`）。桩不是 panic/空函数，行为诚实，但**不能算"已接真实数据"**。旧 Skill 所写的 `seo_list_reports`/`seo_describe_report`/`seo_run_report` 三个发现工具**未注册**（`contract-manifest.json.sourceVerification.mcpRegistration.legacyReportToolsRegistered:false` 与代码一致）。

manifest 对照结果：`.mcpTools` 是 15 个纯字符串数组，与 `server.go` 描述表、`report_handlers.go` 注册逐一完全一致；manifest 中**不包含** `inputSchema`/handler 映射字段（全文件 `inputSchema` 命中 0 次）；`.sourceVerification.mcpRegistration = {standardTools:15, sharedTools:10, localExtraTools:2, providerExtensionTools:3, legacyReportToolsRegistered:false}`，10+2+3=15 自洽。`live-evidence.json` 的 7 条真实验收中**无任何 MCP 条目**，即"15 工具已实现"没有 live 证据支撑。

MCP 测试覆盖（`tests/contract/mcp_test.go`、`mcp_all_test.go`、`mcp_protocol_test.go`、`mcp_report_test.go`，共 6 文件 11 个测试函数）：

- `TestMCPToolList`：只断言 ListTools 元数据。
- `TestMCPAllToolsRegistered`：**弱断言**——仅当错误码为 `CodeNotImplemented` 才失败；`dependency_missing`/`StatusFailed` 都算通过；固定 `ScopeSite{1,2}` 让 3 个 workspace 工具被 `scope_mismatch` 拦在 handler 外，连"是否注册"都没验证。
- `TestMCPStdioProtocol`：唯一真实 stdio 端到端测试，5 行请求→4 行响应，`tools/list==15`，`seo_report` 有内容；`tools/call` 只覆盖 1/15 个工具。
- `TestMCPReportDispatch`：只测 `seo_report` 有数据、`seo_data` 返回 dependency_missing。
- **没有任何测试能证明 15 个工具都真实实现了业务**；真正有数据验证的只有 `seo_report` 一个。

### 3.2 Skills：19 个冻结包，15 个有原生工作流

| 口径 | 数字 | 证据 |
|---|---|---|
| 冻结 Skill 包总数 | **19** | `contract-manifest.json.skillPackages`（19 个纯名字字符串）、`internal/skills/native/registry.go:20-26` 的 `SkillPackages`、`native-rewrite-manifest.json.packages` 三处一致 |
| 注册原生工作流 | **15** | `native/registry.go` 的 `Workflows()`；4 个文件 `init()` 注册：`workflows_core.go:20-56`（11 个）、`content.go:18-29`（2 个）、`geo.go:24-34`（1 个）、`avoid_ai_writing.go:14-22`（1 个） |
| 明确排除、无原生工作流 | **4** | `semrush`、`relay-image-generation`、`namecheap-dns`、`alidns-dns`（`verification.json` 标 `dependency_missing`） |
| 磁盘真实 `SKILL.md` | **19 份，但全部在仓库外** | `/home/sky/project/seo/.agents/skills/`（19 个子目录，4222–100231 字节）；仓库内 `SKILL.md` 数量为 0；`native-rewrite-manifest.json.sourceRoot` 即该外部路径 |

**"15 个 Skills"这个说法只在"15 个已完成 Go 原生工作流"口径下成立**；准确表述是 19 包 = 15 原生 + 4 排除。

15 个工作流与 Steps 绑定见 `native/registry.go:78-83` 和 `native-rewrite-manifest.json.packages[i].nativeWorkflow.steps`（两者逐项一致）。代表性实现：`seo-daily-monitoring` 由 4 个 report + `skill.seo-daily-monitoring` 组成（`workflows_core.go:23-28`）；`content-writer`/`content-auditor` 有真实文件校验与独立 verdict（`content.go:89-170,234-398`）；`geo` 有提及率/引用率汇总（`geo.go:132-211`）；`avoid-ai-writing` 是确定性正则检测（`avoid_ai_writing.go:91-160`）。`catalog.go:271-285` 把 19 包注册为 `skill.<pkg>`（Workspace scope / `workspace_admin`）。

**代码存在但未接线的重点**：`internal/skills/loader.go`（`Loader.Load`，符号链接/path 穿越防护、YAML 前置元数据、文件 SHA-256 包 hash）、`bindings.go`（`Binder.Validate`，绑定校验、拒绝 `.py/.mjs/.js/.sh/.ts` 与 `python/node/npx/seoskill` 前缀）、`snapshot.go`（`TakeSnapshot`/`DiffSnapshots`）这三件套**在生产链路中完全未被调用**，仅测试引用（`tests/integration/agent_test.go:150,188`、`tests/contract/native_bindings_test.go:18`）。UI 侧 `internal/ui/live_sources.go:107-136` 自建简化读取：直接 `os.ReadFile(SKILL.md)` + SHA-256 前 8 位作版本，绕过了 Loader 的防护、manifest 校验与 hash 机制；执行则走 `native.Registry`（`ui/live_skills.go:17-39` 的 `nativeSkillRunner` → `registry.Run`，`cmd/desktop/main.go:34` 注入 `automation.SkillRunner`）。即：**SKILL.md 内容只用于 UI 展示描述，不参与执行或校验**。

`native_workflows_test.go`（`tests/contract/`）是唯一超出 smoke 的测试：15 个 skill 全部真实 `registry.Run` 一遍，daily monitoring 校验 6 个落盘文件、content writer/auditor 校验幂等与独立审核、geo 校验汇总数值、avoid-ai-writing 校验命中分类。但没有任何 contract 测试验证 19 份外部 `SKILL.md` 的真实正文内容。

### 3.3 MCP/Skills 的 UI 接线

| 位置 | 状态 |
|---|---|
| `internal/ui/shell.go:928-929,1095-1100` | 侧栏"知识与能力"分组含 `PanelSkills`/`PanelTools`，路由到 `renderSkillsCenter`/`renderToolsCenter`——真实入口 |
| `internal/ui/skills.go:43-115` | Skills 面板：启用数、版本、范围、流程链、依赖说明 |
| `internal/ui/tools.go:18-50` | MCP 工具目录页：15 张卡片、作用域徽标、权限、只读/写入标记；**只读展示，无 `tools/call` 交互按钮** |
| `internal/ui/builtin_skills.go:36-72` | `builtinImplemented` 用 `native.NewRegistry().Workflows()` 标记 15 个可执行、4 个"未接入"——诚实降级 |
| `internal/ui/capabilities.go:27-41` | 能力目录支持 `SurfaceMCP`/`SurfaceSkill` 筛选 |
| `cmd/desktop/main.go:21-37` | 桌面装配 Dispatcher、MCP handlers、报告服务、Skills 数据源与执行器 |
| `internal/ui/` 与 `cmd/` 中 `tools/list`、`tools/call` 精确短语 | **零命中**（只在 `internal/mcp/protocol.go`），桌面不启动 MCP 服务端 |

---

## 4. Provider 适配器与 OAuth

### 4.1 文件与统一接口

`internal/providers/` 共 6 个子目录 14 个文件（含 1 个测试），全部为**纯原生 `net/http` 实现**，无外部 SDK（`google.golang.org/api`、`golang.org/x/oauth2` 均未出现在 `go.mod` 或代码中）。

| 接口/组件 | 位置 | 说明 |
|---|---|---|
| `Provider` | `internal/providers/provider.go:97` | 单方法 `Fetch(ctx, scope, input json.RawMessage) (Dataset, error)` |
| `TokenStore` | `provider.go:103` | `AccessToken(ctx, connectionID)` / `Refresh(ctx, connectionID)` |
| `research.Adapter` | `internal/research/actions.go:176` | `Name()`/`Run()`/`Poll()`；DataForSEO 与 Ahrefs 实现此接口，不实现 `providers.Provider` |
| `OAuthTokenStore` | `provider.go:354-490` | 按 connectionID 的进程内缓存 + single-flight + 提前 60s 刷新——**仅测试使用，生产零调用** |
| CLI 静态 provider 表 | `internal/cli/manage.go:413-427` | `providerInfos` map 7 项：`dataforseo`、`ahrefs`、`bing`、`indexmysite`、`clicky`、`google`、`simple-analytics` |
| 连接存储 | `internal/localcfg/localcfg.go:148-157` | `connections.json` 本地文件；**PG 表 `provider_connections` 无任何 Go 读写代码** |

**没有 provider registry/manager/factory**：`contracts.ManifestRegistry` 是命令契约注册表，与 provider 无关；只有 CLI 内的静态 `providerInfos` 与研究侧的两个 Adapter 集合。

### 4.2 各适配器实现深度

| Provider | 核心类型/构造函数 | 支持操作 | HTTP 实现 | 依赖与凭据 |
|---|---|---|---|---|
| **GSC** | `GSC`/`GSCConfig`/`NewGSC`/`WalkSearchDetail`/`ListSites` | Search Analytics（`""`/`search`）、URL Inspection（`inspection`，只读）、逐行明细、属性归属校验 | 真实 POST `POST {BaseURL}/sites/{property}/searchAnalytics/query`（Bearer、startRow 分页）、URL Inspection、属性列表 GET | `TokenStore`；`GSCSource="google.gsc"`（`provider.go:48-59`） |
| **GA4** | `GA4`/`GA4Config`/`NewGA4`/`ListProperties` | `""`/`landing-pages`（固定维度+Organic Search 过滤+sessions 降序）、`report`（显式 dimensions/metrics、分页）、GA4 Admin 属性列表 | 真实 POST `{BaseURL}/v1beta/properties/{id}:runReport`；GET `analyticsadmin.googleapis.com/v1beta/accountSummaries` | `TokenStore`；`GA4Source="google.ga4"` |
| **Bing** | `Bing`/`Config`/`New` | `traffic`、`queries`、`pages`、`page-queries`、`sites` | 真实 GET `ssl.bing.com/webmaster/api.svc/json/{method}?apikey=...`；解析 .NET `/Date(...)/`；错误分类 invalidapikey/notauthorized/ThrottleIP | API key 直接放 query 参数（`SEO_BING_API_KEY`） |
| **Clicky** | `Clicky`/`Config`/`New` | `type`（字符串或数组，缺省 pages）、`date`（含 last-30-days）、`limit` | 真实 GET `api.clicky.com/api/stats/4?...` | site_id + sitekey |
| **Simple Analytics** | `SimpleAnalytics`/`Config`/`New` | `hostname`（必需）、`fields`（缺省 pages,referrers,utm_sources）、日期窗口、总量+列表 | 真实 GET `simpleanalytics.com/{hostname}.json?...`，`Api-Key` 头 | `sa_api_key_` 前缀校验 |
| **DataForSEO** | `Client`/`Options`/`Adapter`/`NewAdapter` | **13 个研究动作全实现**：8 个 live（keyword_metrics、ranked_keywords、competitors、backlinks、top_pages、pages_by_backlinks、mentions、index_check）+ 5 个特殊（serp、serp_overlap、keyword_ideas、ai_answers、link_gap）；`Run` + `Poll` 任务队列 | 真实 Basic Auth POST live 端点 / `task_post`、GET `task_get`；状态码 20000/40102/40106/20100/40601/40602；传输错误用 `research.TransportError` 保证"结果未知不重发付费请求"；记录 cost | `config.local.json`；不实现 `providers.Provider` |
| **Ahrefs** | `Client`/`Options`/`Adapter`/`NewAdapter` | **10/13 个动作**：keyword_metrics、ranked_keywords、serp、competitors、backlinks、link_gap、top_pages、pages_by_backlinks、keyword_ideas、serp_overlap；mentions/index_check/ai_answers 返回 `provider_unsupported`；`Poll` 恒返回 `provider_unsupported`（无异步任务） | 真实 GET `api.ahrefs.com/v3/...`，Bearer；无费用字段保持 unknown | `SEO_AHREFS_API_KEY` |
| `indexmysite` | 实现在 `internal/indexing/indexmysite.go`（不在 providers 层） | quote→submit→status→approve→readback 全流程 | 真实 HTTP；`indexMySiteConnect` 仅生成授权 URL，不发网络请求 | CLI `providerInfos` 中注册；`IMSToken` 从本机凭据注入（`manage.go:1226`） |

源标识常量只有 5 个（`provider.go:48-59`）；DataForSEO/Ahrefs 用 `research.ProviderDataForSEO`/`ProviderAhrefs`（`internal/research/actions.go:21-22`）。**Yandex、Semrush、Moz 等 provider 在代码中完全不存在**。缺失凭据时各 `Fetch` 返回 `DependencyMissing(...)` 数据集（`status=dependency_missing`、不写 0），不返回 error——这是有意设计。

### 4.3 接线情况

| 调用方 | 状态 |
|---|---|
| CLI `analytics google properties` | `runGA4Properties` → `oauth.StoreFromLocal` → `GA4.ListProperties`（`manage.go:1375-1387`），**已接** |
| CLI `analytics clicky|simple-analytics report` | `analyticsReport` → `clicky.New`/`simpleanalytics.New` → `Fetch`（`manage.go:1023-1084`），**已接** |
| CLI `data`/`gsc-query` | `runGSCData` → `reports.ProductionDepsFromEnv().GSC`（`manage.go:843-882`），**已接** |
| CLI `sites` | `runSites` → `GSC.ListSites`，无 token 时回退本地 connections（`manage.go:614-640`），**已接** |
| CLI `providers connect` | `providerAction` **只保存 `CredentialRef` 并设 `Connected=true`**，明确警告"真实连接仍为 live_pending"（`manage.go:508-540`）——未验真 |
| CLI `providers run`/`research` | `openResearchService()`（`manage.go:1108-1130`）构造 DataForSEO+Ahrefs Adapter，需 `--confirm` + DB 预算预留，**已接** |
| 报告层 | `internal/reports/production.go:37-95`：只用 GSC/GA4/Bing；Clicky/Simple/DataForSEO/Ahrefs 不在报告数据依赖中 |
| 仪表盘 | `internal/dashboard/dashboard.go:136,160-165`：有 TokenStore 时构造 GSC+GA4；无 Clicky/Bing |
| UI | `live_overview.go`/`live_sources.go` 接 LocalTokenStore→GSC/GA4；`live_search_detail.go:175` 用 `boundDetailTokens` 接 `GSC.WalkSearchDetail`；`live_research.go` 接 DataForSEO |
| MCP | 6 个 provider/data 工具全是 `missing()` 桩（§3.1），未接 |

### 4.4 OAuth 实现深度

文件：`internal/oauth/oauth.go`、`login.go`。

| 方面 | 实测 |
|---|---|
| 支持 provider | **仅 Google**。`DefaultConfig` 端点 `accounts.google.com/o/oauth2/v2/auth` + `oauth2.googleapis.com/token`，scope 固定 `webmasters.readonly` + `analytics.readonly`（`oauth.go:30-41`） |
| 核心导出 | `Config`、`Token`、`DefaultConfig`、`GenerateVerifier`、`Challenge`、`AuthCodeURL`、`Exchange`、`Refresh`、`tokenRequest`、`LocalTokenStore`、`StoreFromLocal`、`ResolveSecret`、`LoginService`、`LoginOptions`、`LoginSession`、`Begin`、`Wait`、`ConfigFromSettings`、`OpenBrowser`、`DecodeIDTokenEmail` |
| 授权流程 | PKCE S256 + state + `access_type=offline` + `prompt=consent`；两种模式：默认 loopback 自动监听 `127.0.0.1:0`、`/oauth/callback` 校验 state（`login.go:77-192`）；两步式 `auth login --start` → `auth login --callback` |
| token 存储 | `localcfg.Store.SaveTokens` → `tokens.json` 0600（`localcfg.go:228-249`），单文件全局令牌，**无按账号/连接隔离** |
| refresh | `Config.Refresh` 真实 POST `grant_type=refresh_token`；`LocalTokenStore.AccessToken` 过期前 1 分钟刷新并写回；`auth refresh` 已接 CLI。**无 single-flight、无 connectionID 区分**（这些只在测试用的 `OAuthTokenStore`） |
| 凭据保护 | `ResolveSecret` 只接受 `env:NAME`/`file:/path`，明文字面量拒绝；`DecodeIDTokenEmail` 注释明确"仅用于显示，不校验签名" |
| service account | **无实现**（能力矩阵写"Google OAuth/service account"） |
| 环境变量 | `SEO_OAUTH_AUTH_URL`/`SEO_OAUTH_TOKEN_URL` 可覆盖端点；报告层另有 `SEO_GSC_ACCESS_TOKEN`/`SEO_GSC_PROPERTY`、`SEO_GA4_ACCESS_TOKEN`/`SEO_GA4_PROPERTY`、`SEO_BING_API_KEY` |

### 4.5 Provider/OAuth 测试覆盖

| 测试文件或函数 | 覆盖 |
|---|---|
| `tests/integration/providers_test.go`（8 个测试） | GSC、GA4 深覆盖（缺凭据非零、single-flight refresh、wrong property、分页、日期时区、GA4 landing pages、动态 property）；Bing/Clicky/Simple 仅缺凭据分支；全部 httptest |
| `tests/contract/ga4_admin_test.go` | GA4 Admin 属性列表 CLI 输出 |
| `tests/contract/oauth_test.go`（5 个测试） | PKCE、refresh、CLI 守卫、ResolveSecret、loopback 自动 callback；全部 httptest |
| `internal/providers/dataforseo/actions_test.go`（5 个测试） | 失败无 task 不 panic、AI answers 保留任务、13 动作全分发 |
| `tests/integration/research_test.go` | DataForSEO + Ahrefs 替身；`TestProviderUnsupported`、超预算不发付费请求、Basic Auth 头、凭据不进日志；`TestReadLocalCredentials` 本地无配置时跳过 |
| `tests/contract/production_deps_test.go` | 用 fake `DatasetProvider` 注入，非真实适配器 |

**缺口**：Bing/Clicky/Simple Analytics 无成功读取路径测试；`providers/{bing,clicky,simpleanalytics,google,ahrefs}` 目录内无 `_test.go`；GSC `ListSites`/`WalkSearchDetail`/inspection 成功响应无专门测试；无任何 live 测试。

---

## 5. 持久化层：PG migrations 与 SQLite 双栈

### 5.1 PG 迁移文件与 37 张表

`migrations/` 共 5 个 SQL 文件 + `embed.go`（仅 `//go:embed *.sql` + `var FS embed.FS`）。共定义 **37 张业务表**；`store.Migrate()` 运行时另建 `schema_migrations`，实际 PG 表 **38 张**。

**0001_core.sql（13 表）**：`workspaces`、`sites`、`provider_connections`、`jobs`、`job_nodes`、`job_events`、`tool_calls`、`approvals`、`budgets`、`budget_reservations`、`artifacts`、`outbox`、`bootstrap_state`。同时创建角色 `mygo_seo_app`/`mygo_seo_bootstrap`（NOLOGIN/NOSUPERUSER/NOBYPASSRLS）与 `current_workspace_id()`/`current_site_id()` 上下文函数；13 表全部 `ENABLE + FORCE ROW LEVEL SECURITY`，按站点隔离。`bootstrap_state` 为 SMALLINT PK DEFAULT 1 CHECK(id=1)，app 角色 `REVOKE ALL`。`budgets`/`budget_reservations` 的 limit/reserved/spent NUMERIC(18,6) 带非负 CHECK。

**0002_providers.sql（5 表）**：`collections`、`raw_artifacts`、`collection_rows`、`gsc_rows`、`ga4_rows`。全部 FORCE RLS + 组合 FK→sites。其中 `gsc_rows` 有 clicks/impressions/ctr/position NUMERIC（可空）、`data_state`、`search_appearance` 等结构化列。

**0003_knowledge.sql（9 表）**：`documents`（doc_type、visibility CHECK、软删）、`document_versions`（内容 SHA-256 去重、部分唯一索引 current）、`chunks`（`tsv TSVECTOR GENERATED ALWAYS AS (to_tsvector('simple',content)) STORED` + GIN 索引）、`embedding_spaces`（provider/model/revision/dimensions/distance/normalization 8 列 UNIQUE）、`chunk_embeddings`（`embedding BYTEA`，chunk_id/memory_id 互斥 CHECK）、`retrieval_runs`（mode CHECK keyword_only/hybrid）、`retrieval_hits`（source CHECK keyword/vector、kind CHECK document/conclusion）、`conclusions`、`memories`。文件末尾 4 条延后的 `ADD CONSTRAINT` 补 FK（因表定义顺序依赖）。文件头注释明确"向量存储使用 BYTEA 小端 float32（不要求 pgvector），余弦计算在 Go 侧完成"。

**0004_research.sql（3 表）**：`provider_tasks`（provider/action/request_hash/provider_task_id/status/cost_amount NUMERIC）、`usage_ledger`（estimated/reserved/actual NUMERIC 可空、cost_source、cache_hit）、`research_cache`（workspace_id+site_id+cache_key PK、expires_at）。

**0005_service.sql（7 表）**：`machines`（token_hash、credential_version）、`scheduled_jobs`、`scheduled_job_runs`、`notification_outbox`（dedupe_key、status CHECK、attempts、next_attempt_at）、`quota_usage`、`sync_records`、`sync_conflicts`。全部 FORCE RLS；文件头声明"机器凭据只保存摘要；webhook 签名密钥由服务内存密钥环保存，不入库"。本文件与 0004 均无新增列的 ALTER TABLE（PG 侧只有 0003 的 4 条约束补充）。

### 5.2 internal/store（8 文件，非 Repository 模式）

| 文件 | 导出 API | 深度 |
|---|---|---|
| `postgres.go` | `OpenOptions`/`Store`/`Open`/`OpenWithOptions`/`Migrate`/`Close`/`Ping`/`WithScope`/`Bootstrap`/`CreateSite` | pgxpool 连接不可达直接失败无降级；`Migrate` 单事务执行整份 SQL + 版本记录，失败回滚；`WithScope` 校验 scope→事务→`SET LOCAL ROLE` + `set_config`→回调→提交 |
| `scope.go` | `WithScopeContext`/`ScopeFromContext` | 事务内作用域上下文 |
| `jobs.go` | `JobNode`/`Outcome`/`ErrNoJob`/`ErrVersionConflict`/`CreateJob`/`CreateJobNode`/`Claim`/`Transition`/`Reconcile`/`RetryToolCall`（各含 InScope 版本） | 最深：`FOR UPDATE ... SKIP LOCKED` 租约、版本 CAS、单调 seq、unknown 状态禁止盲重试、readback |
| `approvals.go` | `CheckApproval` | 操作/对象/参数哈希/有效期四要素核对 |
| `budget.go` | `ReserveBudget`/`SettleBudget` | atomic NUMERIC 预留与结算 |
| `collections.go` | `Collection`/`CollectionRow`/`SaveCollection`/`GetCollection` | 通用 JSONB 路径 |
| `events.go` | `JobEvent`/`ReadEvents` | 游标读取 |
| `artifacts.go` | `Artifact`/`CreateArtifact`/`GetArtifact` | 简单 insert/select |

`Store` 是单一胖结构体，方法直接挂业务 SQL，没有按表拆分的 Repository 接口或泛型 CRUD。**8 个文件仅直接操作 37 表中的 13 张**；其余 20 张由业务包在 `store.WithScope(...)` 回调内直接写 pgx SQL（`internal/knowledge/*`、`internal/research/metering.go`、`internal/service/*`、`internal/agent/worker.go`、`internal/indexing/*`）。store 包自身没有单元测试，PG 正确性/RLS/并发只由 `tests/integration/` 覆盖（依赖本机 PG）。

### 5.3 SQLite 独立栈（20 + 8 张表）

桌面侧存在完整 SQLite 栈，与"PostgreSQL 唯一主库"的文档宣称冲突：

| 模块 | 文件 | 表/说明 |
|---|---|---|
| `localdb` | `internal/localdb/db.go`（349 行） | `Open(path)`、`OpenDefault()`（sync.Once 单例）、`DBPath()`；modernc.org/sqlite 纯 Go；WAL + busy_timeout=5000 + 单连接串行写；文件 0600。**自建 20 表**：`automation_tasks`、`automation_schedules`、`memory_entries`、`rank_keywords`、`rank_checks`、`knowledge_documents`、`knowledge_bases`、`knowledge_versions`、`knowledge_chunks`、`knowledge_embeddings`、`knowledge_runs`、`knowledge_hits`、`api_cache`、`research_runs`、`research_rows`、`research_tasks`、`research_projects`、`research_batches`、`ai_chat_sessions`、`ai_chat_messages`。唯一列新增迁移：`research_runs` 加 `batch_id`/`view`（吞 "duplicate column" 错误） |
| `datacache` | `internal/datacache/datacache.go` | `Store`/`New`/`Get`/`Put`/`Delete`/`GetInto`/`PutJSON`；KV 表 `api_cache`（BLOB payload + fetched_at） |
| `localvec` | `internal/localvec/localvec.go`（205 行） | `Dimensions=256`、`Space="local-feature-v1"`、`Vector`/`Cosine`/`Encode`/`Decode`/`Terms`/`Snippet`；**FNV-1a 哈希 n-gram**（英文词/中文双字）→256 维 L2 归一化，非模型语义 embedding（文件头自述） |
| `memory` | `internal/memory/{store,sqlite,task}.go` | `Entry`/`Hit`/`Store`、`Open`（JSON 文件）/ `OpenSQLite`（SQLite）、`Add`/`Seed`/`Recent`/`Search`、`EntryFromTask`；双后端，检索=关键词计数 + localvec 余弦混合（阈值 0.25，权重×6） |
| 其他模块自建 | `sitefile/search_sqlite.go`、`sitefile/history.go`、`seoteam/store.go`、`ui/team_evidence.go`、`aichat/store.go`、`researchdata/store.go` | 另建 `site_search_snapshots`、`site_history_runs`、`site_history_pages`、`seoteam_runs`/`seoteam_events`/`seoteam_findings`、`site_ai_locators`，以及与 localdb **重复定义**的 `ai_chat_*`（7 张）和 `research_*`（5 张） |

测试：`localdb/db_test.go`（建表、0600 权限、legacy 补列）、`memory/*_test.go`（召回、去重、legacy 导入、Seed 幂等）、`datacache/datacache_test.go`（JSON 往返、空参数校验）、`rank/sqlite_test.go`、`automation/sqlite_test.go`。

### 5.4 持久化层差异清单

| 差异 | 证据 |
|---|---|
| **4 张 PG 表无任何 Go 读写代码**：`provider_connections`、`raw_artifacts`、`gsc_rows`、`ga4_rows` | 全仓 grep 零命中（仅 `google/gsc.go`、`ga4.go` 注释提及 provider_connections 主键） |
| PG 设计的"原始响应证据 + GSC/GA4 结构化行"只落 schema，没有读写路径；`collections`/`collection_rows` 只有通用 JSONB | 同上 + `store/collections.go` |
| 文档宣称"PG 唯一主库、不采用 SQLite 业务存储或自动降级"（`docs/01-product-spec.md:11,90`、`docs/adr/0001-backend-adaptation.md:13`）与桌面实际 28 表 SQLite 栈直接冲突 | `internal/localdb/db.go` 等 |
| `docs/01-product-spec.md:98-102` 建议的 13 张表（`credential_refs`、`index_snapshots`、`sitemap_urls`、`crawl_runs`、`crawl_pages`、`crawl_links`、`rule_findings`、`report_runs`、`review_verdicts`、`skill_packages`、`skill_versions`、`skill_bindings`、`run_skill_snapshots`）在 5 个迁移文件和代码中**全部不存在** | grep |
| "pgvector 语义检索"宣称（`docs/01-product-spec.md:112`、`docs/03-implementation-plan.md`）：无 `CREATE EXTENSION vector` / `vector(N)` / `<=>`；PG 侧是 BYTEA+Go 余弦，本地侧是哈希特征 | `migrations/0003_knowledge.sql`、`internal/knowledge/embeddings.go`、`internal/localvec/` |
| `docs/03-implementation-plan.md:211` 写 `migrations/0002_knowledge.sql`，实际是 `0003_knowledge.sql`（0002 是 providers） | 文件名对照 |
| `cmd/migrate` 无 dry-run/版本查看/回滚；`scripts/check-all.sh` 不调用迁移 | 源码 |

---

## 6. 逐模块清单（39 个一级目录 + 7 个嵌套目录）

下表"导出"列为该模块导出符号数（`grep` 实测），测试列给出测试文件/函数数。实现深度判定见 §0 口径。

### 6.1 业务与 AI 模块

| 模块 | 主要文件 | 导出数 | 核心导出类型/函数 | 实现深度 | 依赖 → 被依赖 | 测试 |
|---|---|---:|---|---|---|---|
| `agent` | `models.go`568、`planner.go`307、`pool.go`291、`reviewer.go`257、`worker.go`245、`coordinator.go`57 | 79 | `Model`/`openAIModel.Stream`（SSE + tool_call 分片聚合）、`Pool.Stream`（熔断 1/5/30min）、`PlanValidator.Validate`（DAG+授权）、`Planner.Plan`、`RulePlanSource.Generate`、`Worker.Run`（租约+CAS）、`Coordinator.Dispatch`、`Reviewer.Verify`（writer 不得自审） | 逻辑真实但**零生产调用方**：`NewCoordinator/NewPlanner/NewReviewer/NewPool` 仅测试引用。`RulePlanSource.Generate` 硬编码 3 个只读报告节点（注释"模型规划后续接入"）；`PlanSource` 无生产注入；**`EventToolCall` 无消费方，不存在 agentic loop** | → contracts、store(PG)；被 `tests/integration/agent_test.go` 引用 | 仅集成测试 12 例 |
| `ai` | `client.go`295、`openai.go`247 | 26 | `Client.Embed/Chat/ChatDetailed/Rerank`、`Backend`（openai/ollama）、`ErrNotConfigured`、`EmbeddingReady/ChatReady/RerankReady` | 真实 HTTP（OpenAI 兼容 + Ollama，rerank 两种返回格式，错误脱敏）；`openai.go` 全部 `"stream":false`（流式在 agent 层） | 无内部依赖；被 aicfg、docbase、ui、seoteam 用 | 13 测试 |
| `aicfg` | `profiles.go`329、`aicfg.go`115 | 27 | `ChatProfile`/`ProfileEditor`、`ChatProfiles()`、`ChatClient(id)`、`DefaultProfileID="default"`、`Config.Normalized` | 真实：`chat-profiles.json`、SHA-256 revision 乐观锁、禁止把原密钥搬到新端点、0600 原子写 | → ai、localcfg；被 ui 14 文件、uipreview 用 | 7 测试 |
| `aichat` | `store.go`320 | 14 | `Store`（Open/CreateSession/Sessions/Session/UpdateProfile/Messages/Append）、`Session`/`Message`/`Scope` | 真实 SQLite 会话持久化（`ai_chat_sessions`/`ai_chat_messages` + 2 索引）；token 未知存 NULL 不补 0；消息 32KB 上限、refs 16 条 | → localdb；被 `ui/ai_chat.go`、`live_ai_workspace.go`、`uipreview/chat.go` 用 | 2 测试 |
| `automation` | `tasks.go`368、`service.go`318、`sqlite.go`248、`heartbeat.go`48 | 47 | `Service.Start/StartScheduled/RunDue`、`Workflow`/`Workflows()`（12 预设）、`Task`/`Schedule`/`Step`/`Evidence`、`Store`（文件+SQLite）、`Heartbeat` | 真实：scheduler 每 30s `RunDue`、心跳防止双开、报告/技能/通知回调注入 | → contracts、localdb；被 scheduler、ui 18 文件、memory/task.go 用 | 5 测试 |
| `research` | `tasks.go`615、`actions.go`481、`metering.go`329 | 51 | `Service.Execute/Poll`、`Adapter`（Run/Poll）、13 动作常量、`Normalize`、`CacheKey`、`Metering`（预留 20% 保证金 / 结算）、`Estimate` | 真实：参数归一化、目标域解析、缓存、计费、任务轮询；`ai_answers`/`mentions` 仅 DataForSEO 支持 | → contracts/store/policy；被 researchdata、rank、service、skills/native、ui、providers 用 | 集成 `research_test.go` |
| `researchdata` | `views.go`776、`runner.go`570、`store.go`542、`types.go`225、`batches.go`202、`projects.go`159 | 107 | `Store.Begin/Finish/SetKB/MarkInterrupted`、`Prepare`/`PrepareBatch`/`ExecuteWithOptions`/`Continue`、`Batch`/`Project`/`Run`/`Task`/`Row`、`DiffRuns`、`Markdown`、`ResearchSiteKey` | 真实且深：批次需确认才落库、run↔batch 关联、断点续跑、SQLite `migrationStatements` | → research/localdb/sitefile/contracts；被 ui 10 文件 + uipreview 用 | **24 测试**（全仓单包最多之一） |
| `seoteam` | `engine.go`299、`store.go`296、`input.go`173、`protocol.go`172、`types.go`90 | 32 | `Store.Start/StartTracked`、`Request`/`Evidence`/`Finding`/`Detail`、`Runner.Chat`、`EngineNative/NativeSingle/NativeTeam`、`analyze`/`review` | 真实多角色分析：2 分析员并行 + 1 独立复核员、2+1 调用预算、5 分钟超时、严格封闭 JSON、SQLite 事件账本；**不是 tool-use agent**（注释明确"无工具文本调用"） | 无内部依赖；被 `ui/live_ai_workspace.go:107` 注入本地 `ai.Client` | 13 测试（含 501 行注入防护） |
| `dshteam` | `events.go`409、`fixture.go`157、`status.go`54、`manifest_linux.go`34、`manifest_other.go`8 | 11 | `LocalStatus`、`CheckFixture`、`Fixture`/`Member`/`Event` | **只读验约工具，不是执行后端**。`status.go:11` 明确"未验证真实 Agent Team…不可启动或发送本站数据"；`manifest_other.go` 直接返回 nil；生产仅 `ui/live_ai_workspace.go:136` 显示状态文案 | 无内部依赖 | 5 测试 |
| `service` | `scheduler.go`427、`sync.go`374、`notifications.go`331、`accounts.go`257、`weekly.go`121 | 67 | `Scheduler.Tick/claimRun`、`Accounts.Bind/Authenticate/Rotate`、`Notify.Enqueue/Deliver`、`Sync.Apply`（冲突检测）、`Quota.ConsumeInspection`、`LongTasks.ResumePaidTask`、`Weekly` | PG 深实现；`cmd/service` 缺配置即退出码 2 | → contracts/reports/research/store；被 cmd/service 用 | 集成 `service_test.go` |
| `app` | `dispatcher.go`48 | 5 | `Handler`、`Dispatcher.New/Register/Execute` | 轻量显式注册表，无 DI 框架 | → contracts；被 cli/mcp/desktop 用 | 无 |
| `extensions` | `extensions.go`281 | 11 | `Host.Run`、`VerifyPackage`、`CommandRunner` | 真实，`CodeDisabled` 错误码 | → contracts；集成测试用 | 无内包测试 |

### 6.2 知识与检索模块

| 模块 | 主要文件 | 导出数 | 核心导出 | 实现深度 | 依赖 → 被依赖 | 测试 |
|---|---|---:|---|---|---|---|
| `knowledge` | `recall.go`620、`embeddings.go`331、`memory.go`234、`ingest.go`211、`documents.go`201、`chunks.go`141 | 22 | `Engine.New/Retrieve/Ingest/Reindex/ReindexSite/RecordConclusion`、`SpaceSpec`、`Embedder`、`Query`/`Citation` | PG 深实现：`tsvector('simple')` + ILIKE 中文兜底、向量空间按 provider/model/revision/dimensions 隔离、outbox 异步 embedding、`fuseCandidates`（向量分覆盖）、无 embedding 降级 `keyword_only`。**但零生产调用方**，`knowledge.New` 仅集成测试引用 10 次；产品实际用 `docbase` | → contracts/store(PG)；被测试引用 | 8 集成测试 |
| `docbase` | `docbase.go`914、`ai.go`307、`wiki.go`209 | 65 | `Store.SearchByKB`、`Ask`、`RebuildVectors`、`Ingest`、`ImportDirectoryByKB`、`Wiki`、`Categories()` | SQLite 完整知识库：3 路打分（关键词 + localvec×6 + AI embedding×10）、可选 rerank 前 30、`Ask` 带 `[n]` 引用提示词（资料中指令视为文本不执行）、Wiki 图上限 300 文档 | → ai/docparse/localvec/localdb；被 ui 13 文件、uipreview 用；`ui/live_research.go:561` 研究完成自动 RebuildVectors | 16 测试 |
| `docparse` | `docparse.go`427、`docx.go`170、`pptx.go`130、`html.go`117、`pdf.go`81 | 23 | `Parse`/`ParseWithOptions`、`SupportedExtensions()`（27 种）、`Options`(OCRHook/PDFVisualHook/MaxPDFVisualPages)、`Error`/`CodeOf` | 真实：纯 Go `docling.ParseByExtWithOptions` + 轻量回退；DOCX/PPTX 走 zip XML；PDF 60s 超时+limitedWriter；panic 恢复 | 无内部依赖；被 docbase、ui 用 | 14 测试 |
| `knowledgepack` | `knowledgepack.go`197 | 3 | `Entries()`、`SourcePrefix="seed:seo-playbook/"` | 13 条内置 SEO 规范（审计阈值、数据口径红线、URL Inspection 边界、GEO 检查等） | → memory；被 `ui/live_memory.go` 用 | 1 测试 |
| `indexing` | `indexnow.go`449、`indexmysite.go`410、`indexing.go`305、`keys.go`105、`dispatch.go`42 | 15 | `Submitter.Submit`、`Actions`（6）、`RegisterActions`、`ValidIndexNowKey`/`NewIndexNowKey`、`indexNow`/`indexMySite*` | 真实：key 文件校验（不跟随重定向）、IndexNow POST、IMS quote→submit→status→approve→readback。**`RegisterActions` 全仓无调用点**（CLI 直接 `NewSubmitter().Submit()`）；MCP `seo_submit` 是桩；IMSToken 仅 CLI 注入 | → contracts/policy/store；被 cli、集成测试用 | 集成测试 3 例 |
| `rank` | `store.go`233、`sqlite.go`209、`service.go`162、`dataforseo.go`130 | 30 | `Service.CheckSite/AddKeyword/History`、`DataForSEORunner.Check`、`Store`（文件+SQLite） | 真实关键词增删/历史/SERP runner，调 DataForSEO | → dataforseo/research/localdb；被 ui 7 文件、uipreview 用 | 2 测试 |
| `policy` | `approval.go`45、`budget.go`29 | 4 | `HashParams`（规范化 JSON→SHA-256）、`Target`、`ValidateAmount`（≤6 位小数）、`PositiveAmount`（big.Rat） | **不是空壳但极小**：4 个纯函数，无策略引擎/规则表；被 4 处生产调用（`store/approvals.go:26,30`、`store/budget.go:18,75`、`research/metering.go:56`、`indexing/indexing.go:240`） | 无内部依赖 | 无自有测试（间接覆盖） |
| `localvec` | `localvec.go`205 | 6 | 见 §5.3 | 哈希 n-gram，非语义 embedding | 无内部依赖；被 docbase、memory 用 | 无（docbase 间接） |

### 6.3 基础设施与其余模块

| 模块 | 主要文件 | 导出数 | 核心导出 | 实现深度 | 测试 |
|---|---|---:|---|---|---|
| `cli` | `cli.go`179、`manage.go`1486、`reports.go`515 | 1（`Run`） | `Run` | 多层分发（§2.2），管理面 23 case；`providers connect` 只存凭据引用；`crawl-queue` 死分支 | contract 三文件 + `cli_manage` 128 入口遍历 |
| `contracts` | `catalog.go`455、`types.go`168、`validate.go`105 | 22 | `ManifestRegistry`（267 spec）、`NewRegistry`、`Request.Validate`、`Scope.Validate`、错误码 | 冻结清单 + 分层 scope；`MappingStatus` 全 planned（口径问题） | `tests/contract/catalog_test.go` 8 子测试 |
| `reports` | 19 文件 14,002 行 | 61 | 见 §2.5 | 28 报告 + 15 section 全部真实实现 | 32 contract parity/一致性测试 |
| `mcp` | `server.go`78、`protocol.go`240、`client.go`69、`report_handlers.go`59 | 12 | 见 §3.1 | 15 工具 6 真 9 桩；`OutboundClient` 生产零调用 | 4 contract 文件 11 测试 |
| `skills` + `skills/native` | `loader.go`329、`bindings.go`205、`snapshot.go`89、`native/{registry,workflows_core,content,geo,avoid_ai_writing}.go` | 50（含 native） | 见 §3.2 | 19 包/15 原生；Loader/Binder/Snapshot 生产零调用 | 2 contract 文件 + 集成 |
| `crawl` | `fetch.go`511、`rules.go`397、`robots.go`319、`parse.go`243、`render.go`226、`queue.go`203 | 21 | `FetchPage`、`Crawl`、`Renderer`、`SetBrowserRenderer`、`parseRobots`、`evaluateRules` | 真实（robots/Crawl-delay/host limiter/canonical/JS 渲染差异）；默认无浏览器渲染器时 dependency_missing；最近 `netproxy` 3 行接入代理 | 1 内包 + 4 集成 |
| `sitemap` | `sitemap.go`491 | 11 | `Discover`、`Result` | 真实：robots Sitemap 发现、sitemapindex 递归、静态资源过滤、truncated 上限 | 8 测试（323 行） |
| `sitefile` | `history.go`305、`history_url.go`96、`search.go`95、`search_sqlite.go`86 | 30 | `Store.Begin/Record/RunsPage/PageHistory`、`CollectSearch`、`CachedSearch`/`PublishSearch` | 真实 SQLite 历史 + GSC 快照缓存 | 2 测试 |
| `sitebuilder` | `sitebuilder.go`477 | 18 | `Builder.Plan/Apply/Build/Deploy/Check/Guide`、`Deployer` | `Build` 是**占位实现**：把 `src/pages/index.astro` 复制成 `dist/index.html`，无内容时写最小 HTML（源码注释自述"生成占位 index"），非 Astro 真构建；仅首页模板 | 无 |
| `dashboard` | `dashboard.go`743、`inspect.go`118 | 40 | `Service.Load/InspectURL/BindGA4`、`Overview`/`Health` | 真实 GSC+GA4 汇总、健康分、URL Inspection 解析 | 2 内包 + 集成 |
| `performance` | `lighthouse.go`446、`crux.go`323 | 19 | `Performance`、`SetLighthouseRunner`、`fetchField`、`FieldReport` | 真实 CrUX API + Lighthouse runner 注入；未配置返回 `ErrDependencyMissing` | 集成 `TestLabFieldFallback` |
| `notify` | `notify.go`180、`config.go`98 | 14 | `Client.Send`（webhook/Telegram/Email）、`Config.Validate` | 真实三通道 | 1 内包 + 集成 |
| `netproxy` | `resolver.go`245、`system.go`259、`system_linux.go`86、`config.go`109、`system_windows.go`20、`system_other.go`8 | 38 | `Bootstrap`/`Configure`/`Proxy`/`InstallDefaultTransport`、`Default={Enabled:true,Mode:"auto"}`、`ModeManual`、`detectSystem` | 提交 `b4ee2ef` 的实现：默认自动（系统代理→环境变量）、回环强制直连（保护本地 Ollama）、`network.json` 0600、损坏配置降级直连；Linux 读 GNOME gsettings / KDE ini，Windows 读注册表；**`system_other.go` 返回零值**（其他平台无探测）；只管 HTTP(S)，不覆盖 SMTP。`Bootstrap()` 在 3 个 cmd 首行调用 | 4 文件 24 测试 |
| `localcfg` | `localcfg.go`290 | 28 | `Store.Load/Save` 0600、`Settings`/`Tokens`/`Account`/`Connection`、`DirStats`/`PruneLogs`/`ClearDir` | 真实本机文件底座（connections.json、tokens.json 等） | 无 |
| `localdb` / `datacache` | 见 §5.3 | 5 / 14 | 见 §5.3 | 真实 SQLite | 2 / 7 测试 |
| `oauth` | `oauth.go`、`login.go` | 24 | 见 §4.4 | 仅 Google，PKCE 完整；token 单文件 | 5 contract + 8 集成 |
| `providers` + 6 子目录 | 14 文件 | 81 | 见 §4.2 | 7 类数据源，全原生 HTTP | 5 类测试文件 |
| `researchdata` | 13 文件 | 107 | 见 §6.1 | 深实现，产品主线 | 24 测试 |
| `ui` | 100 文件 26,864 行 | 403 | 见 §7 | 全仓最大模块 | 103 测试（当前工作树删了 3 文件共 8 测试） |

---

## 7. UI 页面清单与路由（internal/ui/）

### 7.1 规模与结构

`internal/ui/` 共 **100 个 .go 文件 / 26,864 行**：非测试 73 文件 / 20,878 行，测试 27 文件 / 5,986 行（103 个 Test 函数）。无子目录、无 TS/JS/CSS/HTML 模板——全部是 Go 内嵌 MyGo DSL 控件（`github.com/egoist/mygo/ui`）。

**没有 HTTP 路由**，所谓"页面"是内存状态切换的桌面面板（无 URL、无浏览器前进/后退语义）。

| 定义位置 | 内容 |
|---|---|
| `internal/ui/shell.go:276-309` | **16 个 Panel 常量**（侧栏分区 ID） |
| `internal/ui/shell.go:910-937` | `PanelGroups()`：5 个分组 / **14 个侧栏导航项** |
| `shell.go:895-901` | `Panels()` 展平分组 |
| `shell.go:339-353` | `NavTo()` 只接受 14 个侧栏 ID + 2 个二级 ID |
| `shell.go:1071-1121` | `renderPanel()` switch：15 显式分支 + `default`→概览 |
| `shell.go:998-1029` | `renderCompactNav()`：窄屏与宽屏导航项完全一致 |

### 7.2 16 个面板（14 侧栏 + 2 二级页）

| # | 面板 | 路由 key | 渲染函数/文件 | 侧栏 | 实现深度 |
|---|---|---|---|---|---|
| 1 | 概览 | `overview` | `renderOverview()` — `overview.go:33` | 是（工作台） | 真实：指标卡/双趋势图/多站对比 |
| 2 | 站点组合 | `sites` | `renderSiteWorkspace()` — `sites.go:41` | 是（工作台） | 真实：站点列表 + GA4 绑定 |
| 3 | AI 工作台 | `ai-workbench` | `renderAIWorkspace()` — `ai_workspace.go:195+` | 是（工作台） | 真实：对话/分析运行/任务板/依赖链/发现/报告 |
| 4 | 排名 | `rankings` | `renderRankings()` — `rankings.go:21` | 是（运营） | 真实：关键词 CRUD + 付费检查 |
| 5 | 分析中心 | `reports` | `renderReportCenter()` — `reports.go:356` | 是（运营） | 真实：28 报告目录 + 参数 + 结果 + 研究历史/项目 3 子标签 |
| 6 | 警报 | `alerts` | `renderAlerts()` — `alerts.go:30` | 是（运营） | 真实：从任务/概览派生的只读卡片 |
| 7 | 自动化 | `automation` | `renderAutomation()` — `automation.go:14` | 是（自动化） | 真实：预设启动与计划任务 |
| 8 | 内容 / GEO | `content` | `renderContentCenter()` — `content.go:27` | 是（自动化） | **生产永远显示 dependency_missing**（`Deps.Content` 从未注入） |
| 9 | 知识库 | `knowledge` | `renderKnowledgeCenter()` — `knowledge.go:36` | 是（知识与能力） | 真实：4 子标签，走 `docbase.Store` |
| 10 | Skills | `skills` | `renderSkillsCenter()` — `skills.go:43` | 是（知识与能力） | 真实只读：SKILL.md 展示，执行走 native registry |
| 11 | 工具 | `tools` | `renderToolsCenter()` — `tools.go:19` | 是（知识与能力） | 真实只读：15 张 MCP 工具卡，**无调用按钮** |
| 12 | 审批 | `approvals` | `renderApprovals()` — `settings.go:116` | 是（系统） | 真实差异审阅，`ResolveApproval()` 落地 |
| 13 | 能力与命令 | `capabilities` | `renderCapabilities()` — `capabilities.go:34` | 是（系统） | 真实能力表 + `cli.Run` 后台执行命令台 |
| 14 | 设置 / 审计 | `settings` | `renderSettingsCenter()` — `settings.go:213` | 是（系统） | 真实：9 个二级分区 |
| 15 | 单站工作区 | `site-detail` | `renderSiteDetail()` — `site_detail.go` | 否（二级页） | 真实：6 标签 + 页面详情抽屉 |
| 16 | 本地任务 | `tasks` | `renderTaskCenter()` — `tasks.go:80` | 否（二级页） | 真实：任务详情；暂停/取消/恢复按钮**生产隐藏**（`Deps.TaskCtl` 未注入） |

侧栏 5 分组：工作台（3）、运营（3）、自动化（2）、知识与能力（3）、系统（3）。二级子结构：设置 9 标签（`settings.go:200-210`）；知识库 3–4 标签（`knowledge.go:38-46`）；AI 工作台 2 模式 + 运行详情 5 标签（`ai_run_views.go:81`）；分析中心 3 标签（`reports.go:358`）；单站 6 标签（`site_detail.go:12`）。

### 7.3 交互动作层

`internal/ui/action_layer.go` **只实现模态/抽屉外壳**（`actionSpec`/`actionScope` 防跨站沿用/`openAction`/`renderAction`/Esc 脏数据确认）；**没有集中式 action 注册表**，业务动作散落在各页面，`openAction("id")` + `renderAction(...)` 成对出现。共 **31 个不同 action ID**，代表性：

| 来源文件 | action ID | 后端动作 |
|---|---|---|
| `capabilities.go` | `capabilities-command-console` | `cli.Run(args,...)` 真执行（输出截断 2 万字符） |
| `report_params.go` | `report-params` | 参数校验 → `startReportFromCatalog` → Dispatcher |
| `audit.go` | `report-site-audit`/`report-check-url` | 站点地图发现 + URL 检查 + RunReport |
| `rankings.go` | `rank-keyword-add`/`rank-paid-check` | `RankSource.AddKeyword`/`CheckSite`（付费需确认） |
| `research_hub.go` | `research-batch`/`research-batch-view`/`research-advanced`/`research-plan` | `PrepareBatch`/`Run`/AI 方案解析 |
| `knowledge_forms.go` | `knowledge.new`/`knowledge.delete`/`document.add`/`document.import`/`document.delete`/`memory.add` | `docbase.Store`/`memory.Store` 真实写入 |
| `ai_workspace.go` | `ai-workspace-config` | 经 `seoteam.Engine` 启动分析 |
| `settings_forms_ai.go`/`settings_forms_network.go`/`settings_forms_notify.go` | `settings-ai`/`settings-network`/`settings-notifications` | `aicfg.Save`/`netproxy.Save`/`notify.Save` |
| `automation.go` | `automation-schedule-create` | `AutomationSource.AddSchedule` |

14 个 `live_*.go` 适配器全部是真实本机调用（非 mock）：`live_sources.go`（站点/Skill/设置）、`live_overview.go`（`dashboard.Service`）、`live_tasks.go`（`automation.Service`）、`live_automation.go`、`live_rankings.go`、`live_documents.go`（`docbase`）、`live_memory.go`、`live_notifications.go`、`live_cache.go`、`live_research.go`（`researchdata` + `newResearchAdapter()` 可注入）、`live_search_detail.go`（按 OAuth 授权 ID 隔离）、`live_sitemap.go`、`live_skills.go`（`native.Registry.Run`）、`live_ai_workspace.go`（`ai.Client`/`seoteam`/`aichat`/`dshteam.LocalStatus()` 仅展示）。

**明确未接线/只读点**：

1. `Deps.Content` 从未被赋值（`desktop.go:22-86`、`cmd/desktop/main.go:29-35`）→ 内容页永远空态。
2. `Deps.Knowledge` 从未被赋值 → `knowledge.go:74-80` 旧分支不可达；实际走 `Deps.Documents`，功能正常。
3. `Deps.TaskCtl` 从未被赋值（全仓无 `TaskCtl:`）→ `tasks.go:222` 的暂停/取消/恢复按钮直接 return 隐藏。
4. `renderResearchCenter()`（`research.go:29`）是**死代码**，全仓无调用方；"研究数据"独立页不可达，研究入口实际是 `renderResearchHub()`（`research_hub.go:86`，被 `site_detail.go:243`、`research_projects.go:201` 调用）与分析中心的研究标签。
5. 工具页只读、无 `tools/call`；命令台"打开抽屉"无副作用但"运行命令"是真 `cli.Run`。
6. AI 文案诚实性：`ai_chat.go:737` 只发送本机聚合摘要 + 引用，不发送原始 GSC/GA4 行；`team_evidence.go` 校验同站授权。

### 7.4 页面实现深度与测试覆盖

| 领域 | 深度 | 证据 |
|---|---|---|
| AI 聊天 | 深：`aichat.Store` SQLite 持久化、profile、引用、费用提示、取消、迟到结果丢弃 | `ai_chat.go:162-190,701-801` + 3 测试 |
| AI 分析运行 | 深：2 分析员 + 1 复核员、事件账本、证据定位、显式同意 | `ai_workspace_prepare.go:417` + 7 journey 测试 |
| 研究 | 深但在重构：批次/预设/方案/项目/归档齐全；`renderResearchCenter()` 死代码；3 个研究相关测试文件被用户在当前工作树删除 | `research*.go`、`live_research.go`、git status |
| 文档/知识库 | 深：KB CRUD、导入、问答带 `[n]` 引用、Wiki、分类、记忆 | `knowledge.go`、`knowledge_forms.go`、`live_documents.go` + 4 测试 |
| 报告 | 深：28 报告目录、schema 参数抽屉、异步执行（token 防迟到覆盖）、结果表 | `reports.go:356-470`、`history_hook.go` + 多 journey |
| 设置 | 深：9 分区，表单调用 `aicfg.Save`/`netproxy.Save`/`notify.Save` | `settings.go:200-210` + 11 表单测试 |
| 内容/GEO | **仅骨架 UI + 空态**：生产依赖未接入，完全无测试 | `content.go:27-41` |

`tests/ui/journeys_test.go`（564 行，10 测试）覆盖：切站清上下文、事件游标恢复、审批精确差异、partial 状态、报告参数、事件日志上限（MaxEventRows=500）、8 种 LoadStatus、任务分页（TaskPageSize=20）、报告表渲染、站点加载失败可重试。`internal/ui/*_test.go`（27 文件 103 测试）覆盖：AI 工作台强、报告强、站点强、知识库强、设置中、排名/自动化中；**无 UI 层测试**：content、tools、skills 面板渲染、alerts、approvals（仅 tests/ui 覆盖差异展示）。

### 7.5 骨架标记检查（正面事实）

对 `internal/ui/` 全目录 grep `TODO|FIXME|not implemented|NotImplemented|panic\(|占位|待实现|coming soon|stub|mock|暂无|未实现|空实现`：生产代码中**零 TODO/FIXME/panic("TODO")/空函数骨架**。唯一 `CodeNotImplemented`（`history_hook.go:98`）是正常错误码分支；"暂无"均为真实空状态文案。问题性质是**依赖未接线**（§7.3），不是写了假实现。

### 7.6 UI 层文档差异

| 差异 | 证据 |
|---|---|
| `docs/integration/01-fuckseo-mapping.md:113` 写"侧栏 16 个分区常量"——代码确有 16 常量，但侧栏实际只有 **14 项**（`site-detail`、`tasks` 是二级页）；文档把常量数当侧栏页面数 | `shell.go:276-309`、`PanelGroups()` |
| `docs/02-capability-matrix.md:13-70` 把 59 命令的"桌面位置"写成"**连接中心**"（C01–C03、C15、C24–C28、C43）与"**技术审计**"（C12、C17、C22、C50、C56、C57）——代码中**不存在这两个页面**：无 `PanelConnections`/`PanelTechnical`，`internal/ui/`+`cmd/` grep 两词零命中 | 实际落点是 `settings` 的账号/数据源分区与 `reports`/`alerts`/`audit` 表单 |
| `docs/competitive/synthesis.md:45` 描述竞品 14 类可视化页面（热图/新页/蚕食/striking distance）；go_seo 侧**没有独立页面**，这些是报告 ID（`decaying-pages`、`second-page` 等），只有通用目录卡片 + `ReportView` 结果表 | 不能按页面数对等比较 |
| `cmd/uipreview/` 是预览/截图工具而非生产服务：10 文件约 1800 行，`main.go:328-375` 临时 `MYGO_SEO_HOME` + 临时 SQLite + 全套假依赖；场景注释明确"只检查抽屉，不运行 CLI"（`scenes.go:207`） | 预览数据不代表生产行为 |

---

## 8. 差异总表（本文最重要产出）

按严重程度分为三类：**A. 文档宣称已实现但代码找不到**；**B. 代码存在但未接线/降级桩**；**C. 口径歧义与行为不符**。

### 8.1 A 类：文档宣称已实现但代码找不到

| # | 文档宣称 | 出处 | 代码事实 |
|---|---|---|---|
| A1 | "PostgreSQL 唯一主数据库，不采用 SQLite 业务存储或自动降级到 SQLite" | `docs/01-product-spec.md:11,90`、`docs/adr/0001-backend-adaptation.md:13` | 完整 SQLite 栈：`localdb` 20 表 + 其他模块 8 表；桌面 UI 约 28 个文件直接依赖 SQLite（§5.3） |
| A2 | 建议表族 `credential_refs`、`index_snapshots`、`sitemap_urls`、`crawl_runs`、`crawl_pages`、`crawl_links`、`rule_findings`、`report_runs`、`review_verdicts`、`skill_packages`、`skill_versions`、`skill_bindings`、`run_skill_snapshots`（13 张） | `docs/01-product-spec.md:98-102` | 5 个迁移文件中全部不存在，代码中也无对应操作 |
| A3 | "pgvector 语义检索" | `docs/01-product-spec.md:112`、`docs/03-implementation-plan.md` | 无 `CREATE EXTENSION vector`、`vector(N)`、`<=>`；PG 侧 BYTEA+Go 余弦，本地侧哈希 n-gram（§5.1、§5.3） |
| A4 | "DataForSEO 非收费账号/连接读取端点已实施"，`live-evidence.json` 记录 `GET https://api.dataforseo.com/v3/appendix/user_data` HTTP 200 | `docs/05-provider-test-setup.md`、`docs/reference/live-evidence.json` | 全仓 grep `appendix/user_data` 零命中；DataForSEO 适配器只实现 13 个研究动作（§4.5） |
| A5 | "Google OAuth/**service account**" | `docs/02-capability-matrix.md:204` | 无 JWT/service account 代码；OAuth 仅 Google PKCE（§4.4） |
| A6 | `docs/integration/01-fuckseo-mapping.md:859` 写"工具 schema 用真实 inputSchema" | 该映射文档 | 所有 15 个 MCP 工具共用通用对象 schema（`internal/mcp/protocol.go:136`）；同库 `03-audit-geo-mapping.md:30` 反而正确描述 |
| A7 | "MCP 15 工具已实现"在 `verification.json` 15 条 `mcp.*` 全标 `implemented` | `docs/reference/verification.json` | 9/15 是固定 `dependency_missing` 桩，6 个复用报告，端到端验证过的只有 `seo_report` 一个；`live-evidence.json` 无 MCP 条目（§3.1） |
| A8 | "Coordinator/Planner/Worker/Reviewer 四角色独立执行"作为产品能力 | `docs/01-product-spec.md:134` | 四角色代码齐备、质量高，但**零生产调用方**，只有 `tests/integration/agent_test.go` 驱动（§6.1） |
| A9 | PG 知识库（embedding space 隔离/重建/回滚）作为产品能力 | `docs/01-product-spec.md:114` | `internal/knowledge` 实现齐备且有 8 集成测试，但产品实际使用 `docbase`（SQLite + localvec），`knowledge.Engine` 零生产调用（§6.2） |
| A10 | 上游冻结行为：`quick-wins` 退出码 2 并打印弃用提示 | `docs/reference/upstream-behavior.json` | CLI 直接执行 quick-wins 报告，无弃用警告；`catalog_test.go:597-602` 只校验 JSON 夹具，不校验 CLI 输出（§2.6） |
| A11 | `docs/03-implementation-plan.md:211` 写迁移文件 `0002_knowledge.sql` | 实施计划 | 实际是 `0003_knowledge.sql`；0002 是 providers |
| A12 | 4 个 UI 测试文件相关能力（Docling 视觉 opt-in、研究批次只确认一次、无 GSC 建项目、AI 方案需同意、方案解析上限/非法输入） | 被删除的测试（git status D） | `internal/ui/docling_vision_test.go`（2 测试）、`research_hub_test.go`（4 测试）、`research_plan_test.go`（2 测试）共 8 个 UI 层测试在当前工作树中被删除，回归保护下降；模块内与集成测试仍在 |
| A13 | 59 命令的"桌面位置"有"**连接中心**"（C01–C03、C15、C24–C28、C43）与"**技术审计**"（C12、C17、C22、C50、C56、C57）两个页面 | `docs/02-capability-matrix.md:13-70` | 代码中不存在这两个页面：无 `PanelConnections`/`PanelTechnical`，`internal/ui/`+`cmd/` grep 两词零命中；实际落点是 settings 的数据源分区与 reports/alerts/audit 表单（§7.6） |
| A14 | "侧栏 16 个分区" | `docs/integration/01-fuckseo-mapping.md:113` | 代码有 16 个 Panel 常量，但侧栏实际 14 项，`site-detail`/`tasks` 是二级页（`PanelGroups()`、`NavTo()`） |
| A15 | "UI/CLI/MCP/模型工具必须调用同一 Dispatcher，不能另开通路" | `docs/01-product-spec.md:81`、`docs/03-implementation-plan.md:7`、`docs/adr/0001-backend-adaptation.md:14` | 生产只注册 43 项（15 MCP + 28 report）；128 cli/13 research/6 submit/19 skill/16 section 走独立路由（§1.5） |
| A16 | 6 个计划文件路径不存在：`internal/reports/registry.go`、`overview.go`、`crawl.go`、`workflows.go`、`cmd/seoapp/commands.go`、`migrations/0002_knowledge.sql` | `docs/03-implementation-plan.md:164,211` | 实测 6 路径缺失（分别实际为 `register.go`/`main_sections.go`/`technical.go`/`weekly.go`/`internal/cli/`/`0003_knowledge.sql`）；其余 108 个计划路径存在 |
| A17 | 报告 section 名 `updates` | `docs/02-capability-matrix.md:188` | 代码与契约是 `google-updates`（`sections.go:82`，注释明确指出文档曾误写） |

### 8.2 B 类：代码存在但未接线 / 降级桩

| # | 现象 | 代码事实 | 影响 |
|---|---|---|---|
| B1 | MCP 9 个工具是 `missing()` 桩 | `internal/mcp/report_handlers.go:37-45`：`seo_sites`、`seo_page`、`seo_submit`、`seo_research`、`seo_data`、`seo_lint`、`seo_list_providers`、`seo_describe_provider`、`seo_run_provider` | 占 15 工具的 60%；文档"15 工具已实现"不成立 |
| B2 | `agent` 整套编排（Planner/Pool/Worker/Coordinator/Reviewer）零生产调用 | 全仓 import 扫描仅 `tests/integration/agent_test.go`；生产入口 `cmd/desktop`、`cli`、`service` 均不 import | 高完成度代码孤岛 |
| B3 | `knowledge.Engine` 整套 PG 知识库零生产调用 | `knowledge.New` 仅 `tests/integration/knowledge_test.go` 引用 10 次 | 产品走 SQLite `docbase`；两套知识栈并存 |
| B4 | `skills.Loader`/`Binder`/`Snapshot` 三件套生产零调用 | `internal/skills/{loader,bindings,snapshot}.go` 只被测试引用；UI 自建 `os.ReadFile(SKILL.md)`（`live_sources.go:107-136`）绕过路径防护、manifest 校验、hash 机制 | SKILL.md 内容只用于展示，不参与执行/校验 |
| B5 | `mcp.OutboundClient` 生产零调用 | `internal/mcp/client.go:10-69`，唯一使用在 `tests/integration/actions_test.go:714-726` | 出站 MCP 能力未启用 |
| B6 | `providers.OAuthTokenStore`（connectionID 缓存、single-flight、提前刷新）生产零调用 | `provider.go:354-490` 仅测试使用；生产 `LocalTokenStore` 单文件全局、无单飞、无 connectionID 隔离；GSC/GA4 生产构造时 `ConnectionID` 恒为 0（生产代码 `grep ConnectionID:` 无命中） | "多账号、刷新互斥"宣称只在测试实现 |
| B7 | 4 张 PG 表无读写路径 | `provider_connections`、`raw_artifacts`、`gsc_rows`、`ga4_rows`（§5.4） | 0002 的结构化行设计只落 schema |
| B8 | `indexing.RegisterActions` 无调用方 | 全仓 grep；CLI 直接 `NewSubmitter().Submit()` | 6 个 submit action 的 operation 注册未生效 |
| B9 | CLI `providers connect` 只存凭据引用不验真 | `internal/cli/manage.go:508-540`，明确警告"真实连接仍为 live_pending" | 统一凭据引用机制与 DataForSEO（config.local.json）、Ahrefs（环境变量）三套通道并存 |
| B10 | `dshteam` 不是执行后端 | `internal/dshteam/status.go:11` 明确"未验证真实 Agent Team…不可启动或发送本站数据"；生产只调 `LocalStatus()` 显示文案 | 与"ARTEX 式 Agent Team"宣称有距离 |
| B11 | `seoteam` 不是 tool-use agent | `engine.go` 注释明确"无工具文本调用"，只做 2+1 角色文本分析 | 工具调用 loop 在 agent 包但无消费方（B2） |
| B12 | `sitebuilder.Build` 是占位构建 | 复制 astro 源文件为 `dist/index.html`，无内容时写最小 HTML；仅首页 | 不是 Astro 真构建、非多页生成器 |
| B13 | `crawl-queue` 在 `runManaged` 中的 case 不可达 | `cli.go:40-42` 提前拦截，`manage.go:95-96` 永不命中 | 无测试能发现 |
| B14 | `netproxy` 在非 Linux/Windows 平台无系统代理探测 | `system_other.go` 的 `detectSystem()` 返回零值 | 仅 HTTP(S) 出站，不覆盖 SMTP |
| B15 | UI 工具页只读展示，无 `tools/call` 交互 | `internal/ui/tools.go:18-50`；`internal/ui/` 与 `cmd/` 中 `tools/list`/`tools/call` 零命中 | 桌面不启动 MCP 服务端 |
| B16 | `Deps.Content` 从未被赋值 | `desktop.go:22-86`、`cmd/desktop/main.go:29-35`；`content.go:27-41` | 内容/GEO 面板生产中永远空态，且无 UI 测试 |
| B17 | `Deps.TaskCtl` 从未被赋值（全仓无 `TaskCtl:`） | `tasks.go:222` | 任务暂停/取消/恢复按钮生产隐藏 |
| B18 | `renderResearchCenter()` 是死代码，全仓无调用方 | `internal/ui/research.go:29` | "研究数据"独立页不可达；实际入口是 `renderResearchHub()` + 分析中心研究标签 |
| B19 | `Deps.Knowledge` 从未被赋值，旧 KnowledgeSource 分支不可达 | `knowledge.go:74-80` | 实际走 `Deps.Documents` 分支（功能正常），属于遗留接口 |
| B20 | `internal/skills/bindings.go:23` 注释宣称 `Packages==nil` 表示"按冻结清单 19 包"校验，但 `:119` 实现 `if b.Packages != nil && !b.Packages[binding.Package]` 在 nil 时**完全跳过包名校验**；生产代码无内置 Binding 表 | `bindings.go:23,119`；唯一绑定表在 `tests/contract/native_bindings_test.go:19-39` 动态生成 | "19 个绑定"实质只是冻结契约里的 19 个 `skill.*` ID（`contracts/catalog.go:268-280`） |
| B21 | `runSEO` 工作流只返回契约目录计数与包名，未实现"真实工具发现、CLI 版本漂移适配" | `skills/native/workflows_core.go:59-71` vs `docs/02-capability-matrix.md:222` | 实现偏薄 |
| B22 | `registry.go:47-51` 的 `Deps.Browser/Crawl/FetchPage/HTTPClient` 为排除包预留，在 5 个 native 文件中全部未被消费 | `skills/native/registry.go:47-51` | 死依赖 |
| B23 | `crawl.Renderer` 接口没有生产实现 | `internal/crawl/render.go:29-32`；`SetBrowserRenderer` 仅测试调用（`tests/integration/crawl_test.go:265-277`） | JS 渲染依赖注入，产品已声明缺浏览器时 dependency_missing（预期降级） |

### 8.3 C 类：口径歧义与行为不符

| # | 现象 | 证据 |
|---|---|---|
| C1 | "59 顶层命令 / 128 帮助入口 / 28 报告 / 15 MCP / 15 Skills"五个数字中，前三个与代码完全一致；后两个需澄清：MCP 只有 6 个工具真接数据；Skill 包是 19 个（15 原生 + 4 排除） | §2、§3 |
| C2 | `OperationSpec.MappingStatus` 全为 `planned` 而 `verification.json` 220/225 为 `implemented` | 两套状态口径，`planned` 描述上游映射计划，不代表未实现；易被误读 |
| C3 | `verification.json` 内部矛盾：notes 同时写"未接入 MCP 工具、19 Skills 原生航班仍需完成"和 15 条 `mcp.*=implemented`，且明言"当前没有 live_pass" | `docs/reference/verification.json:notes` |
| C4 | `docs/verification.md:50` 明确"28 报告使用合成契约夹具，未取得上游逐字节 golden，未标 contract_pass" | 所有"已实现"判断来自源码注册关系与测试入口，不代表真实上游数据逐项验收 |
| C5 | `TestMCPAllToolsRegistered` 弱断言：`dependency_missing`/`StatusFailed` 都算通过；3 个 workspace 工具被固定 ScopeSite 拦在 handler 外 | `tests/contract/mcp_all_test.go:16-40` |
| C6 | `TestCLIManagementSurface` 只验证路由不验证语义，退出码 2/3（缺凭据）与成功同等通过 | `tests/contract/cli_manage_test.go:12-46` |
| C7 | `live-evidence.json` 是静态人工证据文件，仓库内无生成该 JSON 的代码/脚本，也无 live 测试 | 7 条 `status:complete` 不可由代码复现 |
| C8 | `verification.json` 备注"92 项 CLI 管理入口已路由"无明细 | 无法与 59/128 映射 |
| C9 | `docs/02-capability-matrix.md` 全表仍是 `planned`（88 次），README 却宣称 T01–T11 已实现 | 计划文档未更新；以代码和 `verification.md` 为准 |
| C10 | 报告按 ` reports run <id>` 之外还有 8 个 section-only ID，不属于 28 冻结报告 | `main_sections.go:30-36`、`weekly.go:13`，属设计分层 |
| C11 | `verification.json.commit=0c4d4fae`，其后 40 个提交未纳入验证记录；严格门禁只静态检查"有测试命令字符串+证据文件存在"，不运行测试、不校验函数名 | §1.5；`tests/contract/coverage_test.go:145-158`；`docs/verification.md:36` 的 `TestOAuth` 无同名函数 |
| C12 | 三份计划文档自声明"非实现清单/待评审"，状态列全 `planned`，与 README"T01–T11 已实现"冲突 | `docs/01-product-spec.md:3`、`docs/02-capability-matrix.md:3`、`docs/03-implementation-plan.md:3` |
| C13 | `native-rewrite-manifest.json` 的 19 包状态标注与代码**完全一致**（15 implemented 真实注册、4 明确 dependency_missing）——这是**正面事实**，不是差异 | 实测 34 处 step 引用双向零差异、6 个测试名全真实 |
| C14 | "简单分析"provider 命名不一致：契约/CLI 用 `simple-analytics`，代码包名/源常量用 `simpleanalytics` | `provider.go:48-59`、`internal/cli/manage.go:413-427` |

### 8.4 差异严重度排序（供吸收决策参考）

1. **P0 口径诚实性**：A7（MCP 9 桩被标 implemented）、B1、C3/C5 —— 直接影响"能力已实现"的判断。
2. **P0 架构路线冲突**：A1（SQLite vs PG 唯一主库）、A2/A3（13 表缺失、pgvector 宣称）。
3. **P1 高价值孤岛**：B2（agent 编排）、B3（PG 知识库）、B5（出站 MCP）——代码质量高、只需接线即可释放能力。
4. **P1 机制未接线**：B4（SKILL.md 加载/绑定/快照）、B6（connectionID token 管理）、B7（结构化行表）。
5. **P2 明确限制**：A4（DataForSEO 账号读取）、A5（service account）、B8–B15（各类 smoke/占位/降级）。

---

## 9. 测试覆盖总览

| 测试集 | 文件数 | 测试函数数 | 覆盖重点 | 系统性盲区 |
|---|---:|---:|---|---|
| `tests/contract/` | 19 | 32 | 59/128/28/15/19 冻结契约一致性、CLI 路由遍历、MCP 协议、原生工作流、provider 替身、parity 比较 | 只验证"路由可达/JSON 合法/夹具一致"，不验证业务语义；弃用行为、CLI 实际输出与上游行为不符无人校验 |
| `tests/integration/` | 10 | 69 | 核心流程、agent、knowledge、providers、research、service、crawl、actions、events | 依赖本机 PG（不可达显式失败不跳过）；无 live 测试 |
| `tests/ui/` | 1 | 10 | 桌面旅程 | 当前工作树删除 3 个 UI 测试文件（8 测试） |
| `internal/ui/` | 30 | 103 | 页面渲染、表单、主题、研究旅程、AI 对话 | 删除文件导致覆盖范围收缩 |
| 其他内包测试 | 26 | 约 186 | netproxy 24、researchdata 24、dashboard 18、docbase 16、docparse 14、seoteam 13、ai 13 等 | 见各模块表 |

`go test ./... -list '.*'` 实测共 400 个 `Test*` 函数。业务逻辑改动默认补测试（全局规则），后续吸收竞品功能时应优先在已有测试文件内扩展，避免新增孤立测试文件。

---

## 10. 基线结论速查（供后续映射文档引用）

| 编号 | 结论 | 一句话证据 |
|---|---|---|
| §基线-1 | 59 顶层命令、128 帮助入口、28 报告均为**真实注册且真实实现** | `internal/cli/cli.go`、`reports.go:192-222`、`internal/reports/catalog.go` 强制 28、28 handler 全注册 |
| §基线-2 | 15 MCP 工具注册真实，但 6 真 9 桩、schema 通用 | `internal/mcp/server.go:18-34`、`report_handlers.go:37-45`、`protocol.go:136` |
| §基线-3 | 19 Skill 包 / 15 原生工作流；加载/绑定/快照机制未接生产 | `native/registry.go:20-26`、`skills/{loader,bindings,snapshot}.go` 仅测试引用 |
| §基线-4 | 7 类 provider 全原生 HTTP；仅 Google OAuth；无 service account | `internal/providers/`、`internal/oauth/` |
| §基线-5 | PG 37 表 + 运行时 1 表；store 只操作 13 表；4 表零读写 | `migrations/*.sql`、`internal/store/` |
| §基线-6 | 桌面 SQLite 独立栈 28 表，与"PG 唯一主库"冲突 | `internal/localdb/db.go` 等 |
| §基线-7 | `agent`/`knowledge` 两套高完成度实现为零生产调用孤岛 | 全仓 import 扫描 |
| §基线-8 | `seoteam` 真实多角色文本分析；`dshteam` 是只读验约工具，不是执行后端 | `internal/dshteam/status.go:11`、`seoteam/engine.go` |
| §基线-9 | 报告输出是 `contracts.Result{Status,Text,Data,Warnings}`，无统一 finding 契约/评分权重/Markdown 导出 | `internal/contracts/types.go`、`internal/reports/runner.go` |
| §基线-10 | 无 Web 前端、无 HTTP API 服务路由；UI 全部 Go 内嵌 MyGo DSL | `internal/ui/` 100 文件、`find internal -type f ! -name '*.go'` 仅 2 JSON |
| §基线-11 | 严格门禁实际总通过（0 planned），但 220 implemented 中含 9 MCP 桩、4 排除 Skill、4 缺凭据 CLI | `docs/reference/verification.json` vs 代码 |
| §基线-12 | 当前工作树有用户未提交 UI 改动与 3 个被删测试文件，后续改造须避开或合并 | `git status --short` |
| §基线-13 | UI 是 16 面板常量 / 14 侧栏项 / 2 二级页，无 HTTP 路由；生产代码零 TODO/骨架 | `internal/ui/shell.go:276-309,910-937` |
| §基线-14 | UI 有 31 个 action ID + 14 个 live_*.go 真实本机适配器；`Deps.Content`/`TaskCtl` 未注入、研究数据页死代码 | `internal/ui/action_layer.go`、`desktop.go`、`research.go:29` |
| §基线-15 | 文档里的"连接中心""技术审计"两个桌面页面在代码中不存在 | `docs/02-capability-matrix.md:13-70` vs `internal/ui/` |
| §基线-16 | 验证基线冻结于 `0c4d4fae`，其后 40 提交未纳入；统一 Dispatcher 只覆盖 43 项（15 MCP + 28 report） | `verification.json.commit`、`git rev-list`、`internal/mcp/report_handlers.go:28-58` |
| §基线-17 | `contract_pass=0`、`live_pass=0`；220 implemented 中 9 个是 MCP 降级桩、4 个是排除 Skill | `docs/verification.md:3-50`、`docs/reference/verification.json` |

---

## 11. 使用说明与复核建议

1. 本文记录的是**当前工作树**（分支 `ui/browse-first-refit`，HEAD `b4ee2ef`）的事实。`internal/ui/ai_chat.go`、`internal/ui/research.go` 有用户未提交改动，3 个 UI 测试文件处于删除状态；任何后续改造须先与这些改动合并。
2. 所有数字均可复核：计数类用 `jq`/`grep`/`wc`，注册类看对应 `catalog.go`/`register.go`/`registry.go` 与 `init()`，测试类用 `go test ./... -list '.*'`（实测 400 个 Test 函数）。`go build ./...` 实测通过。
3. 后续竞品映射文档中引用本文时，用 §10 的 `§基线-N` 编号；"已实现"必须区分**真实实现 / 显式降级 / 降级桩 / 未接线孤岛**四档（§0 口径）。
4. 若后续接入竞品功能，优先复用已有实现而非新建：agent 编排（§6.1）、PG 知识库（§6.2）、出站 MCP 客户端（§3.1）是现成的高完成度代码，只差生产接线；MCP 9 桩（§3.1）与 UI 未注入依赖（§7.3）是最直接的能力释放点。
5. 本文是只读研究产出，未修改任何现有文件、未执行 git 提交。
