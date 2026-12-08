# 独立审核：技术型站长 / 开发者视角

> 审核对象：`/home/sky/project/go/go_seo`，分支 `ui/browse-first-refit`，HEAD `67a822f`（`docs/integration/ACCEPTANCE.md` 记录的阶段 5 终点为 `f977251`）。
> 方法：只读通读 README、`docs/01-product-spec.md`、`docs/integration/00-go-seo-baseline.md`、`docs/integration/ACCEPTANCE.md`、`docs/integration/03-audit-geo-mapping.md`，对 `internal/mcp/`、`internal/cli/`、`internal/reports/`、`internal/crawl/`、`internal/providers/`、`internal/agent/`、`internal/service/`、`cmd/`、`tests/` 做定向源码核查，并实跑 CLI 链路。本文不修改其他文件、不提交 git。
> 身份假设：我自己运营几个站，SEO 是工程系统而不是玄学。我的日常是 CLI + CI + 只读 MCP 给 Agent 喂数；桌面点选只在排查时用。我按这个标准判断，不按"有多少个工具/多少行代码"判断。

## 0. 一句话结论

**这是一个"库比产品好"的项目**：底层数据适配、契约冻结、报告算法写得扎实，但本轮新能力的大半是**测试岛**——函数正确、测试漂亮、生产无人调用。我不会把它接进日常 CI，因为我加不了 gate；我会把它的 GSC/GA4 provider 层和 28 报告当库复用，但绝不会相信 `verification.json` 的"220 implemented"。修复优先级应是"把已有代码接上，并且让退出码/错误语义可信"，而不是再加工具。

---

## 1. 我会怎么接入日常

### 1.1 CLI 跑批：想用，但现在用不了

我理想中的批处理是这样的：

```
seoapp report site-crawl --params '{"url":"https://x"}' --json > out.json
# 出问题时按严重度失败
seoapp report technical-live ... --fail-on P1
```

实际跑出来是什么？我实测了：

- `go run ./cmd/seoapp reports run nonexistent-xyz --json` 输出 `{"ok":false,"error":{"code":"UNKNOWN_REPORT",...}}`，退出码 2。这部分像样。
- `go run ./cmd/seoapp nonexistent-xyz --json` 输出的是 stderr 上的 `unknown_command: nonexistent-xyz --json`，退出码 2 —— **`--json` 在未知命令路径上完全没生效**。CI 里想统一解析 JSON？先自己判流。
- 最致命的是：`writeResult` 对 `status=complete/partial/empty/dependency_missing/failed` 一律返回 0（`internal/cli/reports.go:379-407`）。我把 `--fail-on` 写进命令根本没用——全仓 `--fail-on` 只出现在冻结的上游 help 镜像 `internal/contracts/catalog_data.json:1616,2781`，`internal/` 没有任何实现。
- `dependency_missing` 和"真的跑完"都是 exit 0。CI 会全绿，然后用一份空数据发版。这是阻断级缺陷，不是体验问题。

其他让我不敢接的细节：

- `hasFlag` 只认精确的 `--json`（`internal/cli/cli.go:173-180`），`--json=true` 静默退回人类可读输出。`flagValue` 却支持 `--name=value`。同一套 flag 解析器两种口径。
- `--limit abc` 之类的解析错误被静默吞掉回退默认值（`internal/cli/reports.go:274-280`、`internal/cli/manage.go:920-930`）。CI 里我以为限了 50 页，实际跑了默认 20。
- 除 doctor 的 3 秒和两处 OAuth 的 30 秒外，业务调用全是 `context.Background()`（`internal/cli/reports.go:185,245,317,466` 等多处）。上游挂住，我的 job 就永久挂住。对 CI 来说，没有超时等于没有工具。
- `runManaged` 无条件先 `localcfg.Open()`（`internal/cli/manage.go:45-49`），只读命令也会在 CI 容器里创建 `~/.config/mygo-seo/...`；无家目录直接 exit 3。
- JSON 信封成功态是 `{status,data,text,warnings}`，错误态是 `{ok:false,error:{code,message,retryable}}`，形状不一致；`retryable` 恒为 `false`（`internal/cli/reports.go:436-441`），连 `provider_failed` 都被标死；信封无 schemaVersion，`contracts.Result.Evidence` 在 `writeResult` 里被直接丢弃（`reports.go:380-385`）——证据链在出口处断了。
- 发行二进制的 `productVersion` 硬编码 `0.1.0-dev`（`internal/cli/cli.go:13`），`.goreleaser.yaml` 没有 ldflags 注入。我无法在 CI 里锁定/校验工具版本。

**结论**：现在只能当交互式探针用，不能当 gate 用。

### 1.2 CI gate：本项目自身就没有 gate

`.github/` 不存在。`scripts/check-all.sh` 是 gofmt+vet+build+test，不是 SEO 门禁。README 吹嘘的严格门禁 `MYGO_SEO_REQUIRE_FULL_COVERAGE=1 go test ./tests/contract -run '^TestMatrixCoverage$'` 有两层问题：

1. `coverage_test.go:109-117` 只检查 `verification.json` 里的 `TestCommand` 字符串包含 `"go test"` 且证据文件存在；不运行测试、不核对函数是否存在。这是自证。
2. 验证基线冻结在 `0c4d4fae`（`docs/reference/verification.json`），其后 40+ 提交全部未纳入。`docs/verification.md:15` 自己承认了。`live-evidence.json` 是静态人工证据文件，仓库里没有生成它的代码。

`TestCLIManagementSurface`（`tests/contract/cli_manage_test.go:12-45`）遍历 128 个入口，只断言不落回 `unknown_command`/`not_implemented`、退出码属于 `{0,2,3}`，然后就算通过——`dependency_missing` 与成功等价。这类"测试通过"对我没有信息量。

### 1.3 MCP 给 Claude 读数据：这是我最想用的通道，现在半残

`seoapp mcp serve` 是唯一 stdio 起点（`internal/cli/manage.go:684-708`）；桌面进程不启动 MCP 服务端，只在自己的 Dispatcher 里注册 handlers（`cmd/desktop/main.go:45-54`）。这个分工合理：桌面是 GUI，Agent 用 stdio。

25 个工具确实注册了，协议层 `tools/list`/`tools/call`/`prompts/list`/`prompts/get` 都实现了（`internal/mcp/protocol.go:69-209`）。但我实际会让 Agent 调用的那几个，问题成串：

- **错误语义**：`MissingDependency` 返回 `error=nil`（`internal/reports/deps.go:132-138`），MCP 层走 success 分支、`isError=false`、没有 `structuredContent`，只把 warning 拼进文本（`protocol.go:173-194`）。Agent 分不清"没数据"和"依赖没配"，会继续编。
- **执行错误丢结构化 code**：`tools/call` 的错误被压成 `code: message` 字符串塞进 `isError:true`（`protocol.go:173-179`），`contracts.Error.Retryable` 在 MCP 路径根本没人设置。Agent 无法据此重试。
- **schema 是外壳**：25 个工具都有非通用 schema，但字段级对不上 handler。我抽查到几个硬证据：`seo_portfolio_notes` 的 `onlyDue/includeMetrics/sites/tags` 四个参数 handler 全不读，只调 `store.Recent(limit)`（`internal/mcp/extended_handlers.go:273-316`），"到期提醒"描述是虚标；`seo_query_detail` 声明 `limit` 但 handler 不读，一次拉 250000 行再内存过滤（`:47-89`）；`seo_portfolio_summary` 的 `compareStart/compareEnd/tags` 不读（`:108-174`）；`seo_data` 的 schema 派生自 `gsc-query`，没有 `kind=ga4` 字段，而 handler 支持它（`report_handlers.go:98-179`）。测试只检查 `type=="object"` 且 properties 非空（`tests/contract/mcp_extensions_test.go:32-38`），所以全部漏检。
- **七个提示词模板有两个是坏的**：`before_and_after_a_note` 调 `seo_report section=notes`（`internal/mcp/prompts.go:94`），但冻结 section 列表里没有 `notes`；`multi_engine_summary` 调 `provider=yandex`（`:143`），`catalogProviders()` 里没有 yandex（`internal/mcp/deps.go:46-54`）。模板纪律"只报数字、日期、口径，不给建议、不猜原因"（`prompts.go:10`）我很赞同，但第一步就调不通，说明这些模板是照竞品文案翻译的，没有对自己的工具表跑过一遍。
- **UI 工具页只列 15 个**，且 `mcp.New(contracts.NewRegistry(), nil)` 用冻结注册表、dispatcher 为 nil（`internal/ui/tools.go:21-25`），文案却写"全部通过统一 Dispatcher 执行"。桌面既是 15 又不能调用，跟 CLI 的 25 对不上。
- **出站 MCP client 生产零调用**（`internal/mcp/client.go:10-69` 仅在测试用）。这倒不急，我暂时只需要入站。

还有一个我必须说的：`serve` 逐行扫描、无 panic recover（`protocol.go:86`）。任何 handler 的类型断言 panic 会直接杀掉 stdio 进程，Agent 侧只看到连接断开。

### 1.4 桌面点选：只适合排查，不适合自动化

UI 是 Go 内嵌 MyGo DSL，没有 HTTP 路由，没有 URL/前进后退语义（`internal/ui/shell.go`）。14 个侧栏项 + 2 个二级页，报告执行、AI 分析、知识库做得挺深。本轮 `Deps.Content`/`Deps.TaskCtl` 确实注入了（`cmd/desktop/main.go:65-82`），但内容页现在只是把自动化任务列出来，状态固定 `WriterState: "not_available"`、等待原因写"writer/auditor/发布读回尚未接入"（`cmd/desktop/deps.go:20-40`）——比空态诚实，但仍不是内容工作台。

我不会把桌面放进日常流程：它无 URL、无可脚本化入口、状态在内存里。排查一个具体 URL 可以，批量治理不行。

---

## 2. 本轮能力逐项：我会用什么，哪些只是"看起来高级"

我的判据只有一条：**有没有生产调用方，以及我能不能从中得到一个可验证的结论**。

| 能力 | 我的判断 | 证据与理由 |
|---|---|---|
| **Finding 契约**（七字段 + validator） | 部分有用，但没接到输出 | `internal/contracts/finding.go:41-57` 字段齐，`ValidateFinding` 强制 9 个非空字段、枚举、critical/high 附加字段。但 `Evidence` 只是自由字符串，validator 不校验引用格式、URL、哈希；生产只有 `internal/crawl/technical_audit.go` 用，而 `TechnicalAudit` 的调用点全在测试（`technical_audit_test.go`）。我的 28 报告输出里看不到这个契约。 |
| **22 权重 / 计分** | 看起来高级，且注释和代码自相矛盾 | `internal/reports/scoring.go:11-13` 注释写"合计 100"，实际 22 项逐项相加是 **132**（我算过），`scoring_test.go:66-72` 把 132 固化成期望还加注"上游亦如此"。`ScoreFindings`/`ScoreChecklist`/`ExplainScore` 全仓生产调用方为零。`ScoreChecklist` 有"不足 5 项 not scored"和竞品站不评分的克制，这点对；但 `NotScoredText` 注释说"供 UI 与 CLI 共用"，实际无人调用。启发式分值（P1=12）本来就不该对外宣称，现在连代码内部都没统一。 |
| **RFC 9309 最特定 UA 组** | 真有用，我会用 | `internal/crawl/robots.go:323-397` 实现最特定组选择、同长度合并、Allow 优先；`lookup` 在 `:72` 逐 URL 调用它，接进了抓取链。这是本轮少数"代码改完真的跑起来"的能力。 |
| **30 UA 矩阵** | 看起来高级 | `internal/crawl/crawlers.go:27-106` 8 搜索引擎 + 22 AI 爬虫 + fallback 链，质量不错，但 `CrawlerRobotsMatrix` 只在 `crawlers_test.go` 出现，没进任何报告。`crawler-rules` 报告是静态规则目录、明确"不执行抓取"。我看不到矩阵输出。 |
| **软 404 / hreflang / canonical / title / JSON-LD 检查** | 一半真用、一半测试岛 | 真接的：`internal/crawl/rules.go:276,347-354` 的 soft_404（2xx + 标题含 404/not found + 正文含 "page not found"）和 title/description 长度，经 `PageEvidence.Rules` 进 9 个技术报告。未接的：`internal/crawl/technical.go` 的 `CheckHreflang`/`VerifyHreflangReciprocal`/`ValidateCanonical`/`CheckMetadata`/`ExtractJSONLD` 只吃 DOM，且 `TechnicalAudit` 全仓只在测试用。JSON-LD 只验语法与 `@type` 存在，不做 schema.org 语义校验。阈值全是硬编码启发式，无配置项。注意技术报告明确只支持静态 HTML（`technical.go:753-755,1152-1157`），`js=true` 等参数只给 warning。 |
| **drift 快照** | 设计对，但接不上 | `internal/reports/drift.go:17-164`：规范化哈希、六类变更、首轮基线静默，纪律正确；历史落 `localdb.change_log`。但 `DriftSnapshotOf`/`RecordDrift`/`LoadDriftBaseline` 全仓调用点只在 `drift_test.go`，报告/CLI/UI 都不消费。文档说 17 条规则，实现 6 类。我要的是"这次改版后 title 从 A 变 B"出现在报告里，现在拿不到。 |
| **Wilson 采样** | 方法对，但纯函数 | `internal/reports/citation_sampling.go:12-58` 公式和门槛（lower>0.5 / upper<0.3、至少 5 次）正确，`Estimated` 恒 false 的克制非常好。但样本来自手工 CSV，`ParseCitationCSV`/`SummarizeCitationRows` 只在 `citation_sampling_test.go` 用，没有导入命令、没有采集器、没有 GSC AI 曝光 CSV 通路。**统计方法正确但无数据来源 = 0 价值**。 |
| **SSRF 防护** | 看起来高级，工程上不可用 | `internal/crawl/ssrf.go` 的 `CheckPublicURL`/`PublicTransport`/`pinnedDialer` 全仓只有自身与测试调用。爬虫 `fetch.go:264-278` 自建 Transport；所有 provider、OAuth、webhook、AI client、agent 模型（可配任意 BaseURL）都不经过它。而且 `pinnedDialer` 解析后仍用原始 host 拨号（`:86`），存在 DNS rebinding 窗口；网段清单漏了 192.0.0/24、198.18/15、IPv6 文档段。**这不是"防护"，是未接线的样例代码**。 |
| **OAuth 连接级令牌** | 单飞真有用，多账号是假的 | `internal/providers/provider.go:374-496` 的 connectionID 隔离 + generation 单飞 + 60s 提前刷新，在 `reports/production.go:133-195` 有生产构造——但 `productionConnectionID` 恒为 1（`:61`），`Refresh` 忽略传入 ID 读写同一份 `tokens.json`。CLI `runSites`、GA4 properties、UI live 页走 `oauth.StoreFromLocal`，其 `AccessToken(ctx, _ int64)` 直接忽略 connectionID（`internal/oauth/oauth.go:154-166`），无单飞。MCP 还有第三份 `staticTokenStore`（`mcp/production.go:124-164`），不刷新。三条链语义分叉。我只有一个 Google 账号，所以"按 ID 单飞"帮到我一点点；"多账号"别宣传。 |
| **agent 编排（MYGO_SEO_AGENT_ENABLED）** | 有真实价值，但不是我日常会开的 | 开关只在 `cmd/service/main.go:105`，生产链 `NewAgentDAGExecutor` + Planner/Worker/Reviewer/Pool 真实跑（`internal/service/agent_dag.go:59-98`），任务/节点/事件落 PG，版本 CAS、租约、暂停/取消都有。克制得对：唯一 profile 是 `guardModel`，`Stream` 直接返回错误（`:44-56`），**不跑模型**。所以它是"确定性 DAG 执行器"，不是"Agent 自动分析"。我需要显式配置 `MYGO_SEO_AGENT_PLANS` 才有计划（`service/agent_dag.go:210-227`）。节点结果只在内存（`agent/worker.go:230-245`），节点执行无独立超时。长期任务可用，但不能当自动 SEO Agent 宣传。 |
| **可选 PG 知识库（MYGO_SEO_KNOWLEDGE_ENABLED）** | 只写入端接了 | `knowledge.New(st, nil)`（`cmd/service/main.go:116`），embedder 恒 nil → `keyword_only`。生产唯一调用是 `agent_dag.go:184-193` 的 `RecordConclusion`，写 `conclusions`/`memories`/`outbox`。`Ingest`/`Retrieve`/`EnsureSpace`/`SetActiveSpace` 生产调用方为零，只有集成测试。UI 知识库走 SQLite `docbase`。**两套知识栈并存，PG 那套 90% 是测试岛**。 |
| **GSC 限流 / 配额账本 / change_log** | 三套都无生产调用方 | `internal/providers/google/limiter.go` 的 `Limiter.Acquire`/`CallGroup` 只在 `limiter_test.go` 用，GSC provider 没注入；SQLite `gsc_quota`（`localdb/changes.go`）和 PG `quota_usage`（`service/sync.go`）都不在 GSC/报告/MCP 链路上；`change_log` 唯一生产写者是未接线的 `RecordDrift`。我做 CI 跑批时，限流和配额根本不生效——这是我真正会出事的地方。 |
| **波动贡献拆解** | 真接了，是少数亮点 | `internal/reports/contribution_report.go:16-83` 是 `Service.Contribution` 服务方法，经 UI `ContributionSource` 消费（`internal/ui/contribution.go:16`），站点页已接（`cmd/... 提交 37f951d、67a822f`）。纯函数 `ContributionBreakdown`（`contribution.go:82-233`）分母取"已载入同向总变化"，明确不是全站比例，零变化不产生 NaN，警告字段写清口径。无额外 API。这才是我认可的"零成本高信息量"。 |

---

## 3. 工程层面的硬伤（按我能受伤害的程度排序）

1. **退出码与状态脱钩（阻断 CI）**：`writeResult` 恒返 0（`internal/cli/reports.go:379-407`），无 `--fail-on`/`--fail-under`/`--digest`；`--json=true` 静默失效；`retryable` 恒 false。CI 无法对 SEO 回归设门禁。
2. **"已实现"口径不可信**：`TestMatrixCoverage` 只查 JSON 和文件存在；`TestMCPAllToolsRegistered` 唯一断言是"错误码不是 not_implemented"（`tests/contract/mcp_all_test.go:15-40`），`dependency_missing`/`StatusFailed` 都算过；`wiring_test.go:153-161` 对 10 个扩展工具只查 `len(Data)>0`，所以 tags/limit 全被忽略也测不出来；`docs/verification.md:15` 和基线文档 §8 已自认。我不根据这些数字做选型。
3. **大量测试岛**：SSRF、GSC limiter、两套配额、drift、Wilson/CSV、22 权重、Finding validator、30 UA 矩阵、PG knowledge 的检索/embedding——代码质量不差，但生产调用方为零。**本轮交付的"落地"很多是"写了并测了"，不是"跑了"**。
4. **schema 与 handler 脱节、错误语义丢失**（MCP 部分见 §1.3）。工具描述里 4 个参数无效、2 个提示词模板必然失败；`dependency_missing` 在 stdio 上伪装成功。Agent 会被错误引导。
5. **无超时、无结构化日志、无 trace/metric**：CLI 几乎全用 `context.Background()`；`go.mod` 无 `log/slog`/otel/prometheus；出问题时只有 stderr 自由文本。常驻服务有 outbox/heartbeat，但 CLI 和 MCP 无对应可观测性。我作为站长无法回答"昨晚那次抓取为什么失败"。
6. **文档与代码长期不同步**：README 仍写"15 MCP 工具"与实际 25 矛盾；`docs/02-capability-matrix.md` 状态列仍大量 `planned`；`docs/integration/README.md:21` 还写"PG 唯一主库"（本轮只改了 `01-product-spec.md` 和 ADR）；`docs/integration/03-audit-geo-mapping.md` 的 go_seo 现状表冻结在改造前，本轮 AC 没回填，导致它说的"缺失"一半已经补了代码（但没接线）。验收文档 `ACCEPTANCE.md:59` 写"逻辑检查完成，未发现明显漏洞"——至少 §2 的 132 vs 100 和 SSRF 孤岛是明显漏洞。
7. **安全边界只做了一半**：CSV 公式注入转义有，但 `seo_lint` 可经 MCP 读本机任意 `file` 路径，只有 site scope 没有 device scope 提示；`pinnedDialer` 的 TOCTOU 窗口意味着即使接线也不彻底。
8. **版本不可锁**：`.goreleaser.yaml` 无 ldflags，`version --json` 永远 `0.1.0-dev`。

---

## 4. 我希望优先增加的三个能力

按"我自己每天会不会因此少干活"排序，而且要**先接线、后加新东西**：

1. **可信的 CI gate**：`--fail-on critical|high|medium`、`--fail-under <score>`、`--digest`/`--previous` 增量摘要；`status` 与退出码绑定（`dependency_missing`/`failed` 非零，`partial` 可配置）；`--json=true` 正确识别；所有网络调用带可配置超时；成功/错误统一信封 + schemaVersion + evidence（别再丢 `Result.Evidence`）。配套：把测试从"路由可达"改成"语义断言"，尤其是 output 字段与退出码。这是我能把工具放进 pipeline 的前提。
2. **把已有的高价值纯函数接进真实输出**（零新算法，纯接线）：`CrawlerRobotsMatrix` → `crawler-rules` 或新 section；`RecordDrift` → 抓取后自动快照 + 报告里显示 delta digest；`ScoreFindings`/`ExplainScore` → 技术审计报告末尾的分类明细（同时把 132/100 矛盾修掉）；Finding validator → 所有技术 finding 的出口守门；`pinnedDialer` → 所有出站 client 的默认 Transport（并修掉重新解析的 TOCTOU）。这些代码已经写好且测过，接线成本远低于再造轮子。
3. **MCP 契约可执行化**：逐工具 inputSchema 加字段级校验（不是只查 `type=="object"`），补 outputSchema 与 `readOnly/destructive/openWorld/cost` 注解；`isError` 携带结构化 code/retryable；`dependency_missing` 必须是可判定的结构化状态而不是一句 warning；提示词模板加一致性测试（引用的 section/provider/参数必须存在）；UI 工具页改用扩展注册表并标注"只读展示"。我要让 Agent 能可靠地区分"没数据"和"工具坏了"。

这三项都不需要新 UI、不需要新 provider、不需要更多"高级"名词。

---

## 5. 绝对不需要做成 UI 的清单

这些做成网页/桌面面板只会增加维护面、不增加我的决策质量：

- **Finding 七字段的逐条编辑表单**：让我看结果、看证据、看修复建议就够了。`Confidence`/`Falsifiability`/`Leading Indicator` 是报告的文本段，不是我要点选的字段。
- **22 项权重的可视化调参器**：权重是启发式，不是官方规则；暴露成 UI 滑杆会诱导站长"调到 100 分"。要改就改代码常量 + 测试。
- **30 UA 矩阵的交互式勾选面板**：这是 robots.txt 的只读判定结果，一张表 + 导出 JSON 足够。我不想在 UI 里"切换 Googlebot 的开关"——开关在目标站的 robots.txt 里。
- **Wilson 区间的图表编辑器**：95% 区间、`too few runs`、区间重叠这些是统计结论，写成一行文字 + 原始 CSV 引用即可。做置信区间拖拽滑块是自我欺骗。
- **drift 的六类变更时间线拖拽视图**：我要的是"本次 vs 上次"的 delta digest 和 change_log，按时间排序的列表足够；可交互时间轴是锦上添花，不能先于报告接线。
- **SSRF/配额/限流的仪表盘**：这些是我的运行约束，应该出现在日志和指标里（结构化日志 + Prometheus），不是让我打开桌面看红绿灯。
- **OAuth connectionID 的账号管理界面**：本机一个 Google 授权，CLI `auth login --start/--callback` 已经够。生产里 connectionID 恒为 1，做多账号 UI 是给不存在的功能画皮。
- **agent DAG 的泳道拖拽编排**：我需要看任务状态、节点证据、失败原因、暂停/取消按钮（这些现有 UI 已有基础）；让我在画布上拖 Planner/Worker/Reviewer 节点没有意义，角色是代码约束，不是用户编排对象。
- **MCP 工具卡片页的"运行"按钮**：桌面不是 MCP 客户端；Agent 用 stdio。把 25 张卡片做成可点击执行器只会制造第二条绕过审批的通路。只读目录 + 指到 CLI 命令就够了。
- **报告模板/主题的所见即所得编辑器**：`nb-brutal` 这类主题是开发者偏好，做主题选择页（已有 theme gallery）已到上限；不要升级成拖拽配色器。

---

## 6. 收尾判断

本轮最值的三件事是：波动贡献拆解真接了线、RFC 9309 真进了抓取链、agent DAG 的持久化纪律（CAS/租约/事件）写得像样。最不值的是：把九个测试岛当成"能力落地"写进验收报告、把 132 说成 100、把没有调用方的 SSRF 说成"防护"。

如果我明天要接这个工具：先 `go build`，然后 `seoapp reports run --json` 看看能不能拿到一份**非零退出码**的失败。拿不到，就不会进我的 CI。这不是苛刻，是自动化系统对"可判定"的最低要求。

逻辑检查完成：本次为只读审核，未修改源码、未执行 git 提交；上述结论均已对照源码调用点或实测 CLI 输出。剩余风险点：本轮验收文档宣称的全绿没有覆盖本文列出的接线缺口；`verification.json` 落后当前 HEAD 40+ 提交，若后续补录需以实际调用链为准。
