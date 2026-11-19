# MyGo SEO 工作台实施计划

> **面向执行 Agent：** 实施时必须使用 subagent-driven-development 或 executing-plans，按任务执行；每任务先失败测试、再实现、再验证与独立复核。本文件是待评审计划，不构成启动代码实施的指令。

**目标：** MyGo 桌面 + 以 ARTEX 通用后端为主要参考的 Go 应用服务 + PostgreSQL + 固定 SEO CLI v0.24.0 能力 + 本地 SEO Skills + 知识库。

**架构：** 单一 Dispatcher 连接桌面、兼容 CLI、MCP 与 Agent。ARTEX 的通用模块先核对真实源码、测试及领域耦合，再移植；SEO 分析按固定上游契约逐项实现。PG 为唯一业务数据库，资料库与经验记忆可追溯到证据。

**技术栈：** Go/MyGo、PostgreSQL/pgx、可选 pgvector；受控 Chromium/Lighthouse、显式 JS 扩展 worker。版本锁定见 T01。

**规格：** [产品任务书](01-product-spec.md)、[能力矩阵](02-capability-matrix.md)、[ARTEX 知识库参考](04-artex-knowledge-reference.md)。

## 全局约束

- SEO 基线 v0.24.0 / dc76da230f2b21c1272db22097ce07bbc95bcf2d；59 顶层命令、128 帮助入口、28 报告、15 MCP 工具分别覆盖。
- MyGo 桌面基座保留；全面参考 ARTEX 通用后端，不迁入 Next.js Web 壳和渗透业务。
- PostgreSQL 唯一主数据库；不自动落 SQLite。暂不做 Android/iOS。
- 首轮建议锁 MyGo v0.10.0、Go 1.27.4（vfox project scope），以实际构建和兼容检查确认；PG/pgvector、Go 依赖写入版本锁文件。
- 原始 SEO 工作区和 ARTEX 只读；新项目不直接复用生产数据库或真实凭据。
- 全量原生重写：范围内全部旧 Python/Node/shell 脚本业务逻辑直接实现为 Go 模块，Skills 只绑定内置工具；所有阶段均禁止旧脚本/上游 SEO CLI 包装、兼容过渡及回退。离线夹具保留为测试数据，旧程序不进入产品或阶段验收运行链。专项外部引擎依赖按独立清单管理，不豁免业务逻辑重写。
- Apache-2.0 SEO 源码与 AGPL-3.0 ARTEX 源码分别归属。直接复制 ARTEX 模块前落实许可/发行方案；全面参考不等于默认全部文件可原样纳入。
- 写入审批、预算、站点边界由代码执行，模型文本不能绕过；无实测证据不声明 live_pass。

## 评审重点与对应测试

1. 同一连接池切换站点后泄漏上下文 → T02 TestSiteScopePoolReuse。
2. 远程写成功但本地断线导致重复执行 → T02 TestUnknownOutcomeRequiresReconcile、T07 TestSubmitUnknownOutcome。
3. 同维度不同模型混用向量、删除后仍可召回 → T09 TestEmbeddingSpaceIsolation/TestDeletedSourceInvisible。
4. 无数据、null、限流和 partial 被显示成 0 或全通过 → T03/T05 TestMissingIsNotZero/TestPartialReportPreserved。
5. 暂停/取消后仍领取任务、UI 重启后错误完成 → T02/T08/T11 TestPauseStopsClaims/TestResumeEventCursor。

## 任务依赖和交付阶段

T01 → T02 → T03/T04；T03+T04 → T05；T03 → T06；T02+T06 → T07；T02+T07 → T08；T02 → T09；T05+T08+T09 → T10；T02 起可建设 T11，完成需 T05/T08/T09/T10；所有任务 → T12。

阶段 A：T01–T02，基线、PG 与执行内核。
阶段 B：T03–T07，完整 SEO 功能与兼容表面。
阶段 C：T08–T10，ARTEX 后端参考迁移、Skills、知识库与长期服务。
阶段 D：T11–T12，MyGo 全用户旅程及发行验收。

阶段是依赖和交付组织，不是删减最终范围。复杂任务按矩阵中的报告/提供方/Skill 单元逐项红绿验证、独立复核，不一次提交整个模块。

## 定向验收命令（任务测试入口）

下表是每个任务红、绿两阶段必须执行的边界验收命令；任务内的 internal 包测试另作单元测试，两者均需通过。测试文件按任务所列的 tests/integration、tests/contract 或 tests/ui 落盘；仅运行 internal 包测试不足以通过该任务。每条命令先用相同包路径和 -list 表达式核对预期用例存在，再运行；[no tests to run]、缺用例和跳过必需依赖均不算通过。PG 测试使用独立临时数据库，所需配置由测试夹具校验，缺依赖显式失败；真实付费/远程写入仍走独立批准。

### T01

    go test ./tests/contract -count=1 -run '^(TestFrozenCatalog)$'

### T02

    go test ./tests/integration -count=1 -run '^(TestSiteScopePoolReuse|TestCrossSiteFK|TestApprovalParamHash|TestPauseStopsClaims|TestUnknownOutcomeRequiresReconcile|TestConcurrentClaim|TestBudgetReservation|TestBootstrapOnce|TestCreateFirstSite|TestScopeRequired|TestWorkspaceCannotReadSiteData)$'

### T03

    go test ./tests/integration -count=1 -run '^(TestMissingIsNotZero|TestRefreshSingleFlight|TestWrongProperty|TestPagination|TestDateTimezone|TestGA4LandingPagesContract)$'

### T04

    go test ./tests/integration -count=1 -run '^(TestRobotsDelay|TestRedirectLoop|TestCanonical|TestRenderDiff|TestCancelCrawl|TestLabFieldFallback)$'

### T05

    go test ./tests/contract -count=1 -run '^(TestReportParity|TestMCPToolList|TestCLIJSON|TestPartialReportPreserved|TestMissingIndexSnapshot)$'

### T06

    go test ./tests/integration -count=1 -run '^(TestResearchActions13|TestProviderUnsupported|TestUnknownVolume|TestPaidTaskResume|TestRefreshChargesAgain|TestBudgetExceeded)$'

### T07

    go test ./tests/integration -count=1 -run '^(TestSubmitActions6|TestSubmitUnknownOutcome|TestCrossHostKey|TestExtensionIntegrity|TestExtensionEscape|TestBuildOverwrite|TestDeployApproval)$'

### T08

    go test ./tests/integration -count=1 -run '^(TestModelStreamCancel|TestToolSchemaInvalid|TestWriterCannotAudit|TestSkillPathEscape|TestSkillHashChanged|TestPauseStopsToolStart|TestProviderUnavailable|TestNativeRewriteCoverage|TestNativeWorkflowWithoutLegacyRuntime|TestNoLegacyExecutionFallback)$'

### T09

    go test ./tests/integration -count=1 -run '^(TestNoEmbeddingStillPersists|TestConclusionIdempotent|TestCrossSiteRecall|TestEmbeddingSpaceIsolation|TestDeletedSourceInvisible|TestChineseKeywordSearch|TestCitationVersion|TestModelChangeReindex)$'

### T10

    go test ./tests/integration -count=1 -run '^(TestScheduleDedup|TestDSTSchedule|TestQuotaInspection|TestResumePaidTask|TestWebhookSignature|TestNotificationRetry|TestMachineRevoked|TestSyncConflict)$'

### T11

    go test ./tests/ui -count=1 -run '^(TestSiteSwitchClearsContext|TestResumeEventCursor|TestApprovalShowsExactDiff|TestPartialVisible|TestReportParametersMatchSchema)$'

### T12

    go test ./tests/contract -count=1 -run '^(TestMatrixCoverage)$'

## 公共接口约定

实现位置 internal/contracts/types.go：

    type ScopeLevel string // device, workspace, site; empty is invalid
    type Scope struct { Level ScopeLevel; WorkspaceID int64; SiteID int64 }
    type Request struct { Scope Scope; Operation string; Params json.RawMessage; IdempotencyKey string; ApprovalID string }
    type Result struct { Data json.RawMessage; Text string; Status string; Evidence []EvidenceRef; Warnings []string }
    type EvidenceRef struct { ArtifactID int64; Source string; ObservedAt time.Time; Location string }
    type Dispatcher interface { Execute(context.Context, Request) (Result, error) }

OperationSpec 按具体子动作声明 RequiredScope（device/workspace/site）、RequiresDB 和调用方权限，禁止按顶层命令统一猜测。device 要求两个 ID 都为 0，仅用于本机诊断、连接配置与首次 bootstrap；workspace 要求 WorkspaceID > 0 且 SiteID = 0；site 要求两个 ID > 0 且站点属于该工作区。Scope.Level 为空、缺必需 ID、携带多余 ID 返回 scope_required/scope_mismatch，不从当前 UI 或模型文本隐式补全。

bootstrap 仅在未初始化状态创建首个工作区与本机所有者，使用狭窄的初始化事务；完成后关闭该入口。DB 未连接时，只有 RequiresDB=false 的本机诊断/配置操作可用。sites list/add、工作区凭据认证和工作区提供方安装为 workspace 级；GSC/GA4 查询、报告及站点写入为 site 级；auth 的各子动作分别注册。device 级不获得业务表访问权限，MCP/远程调用方默认无本机管理能力。workspace 事务只设置工作区上下文且站点上下文为空，RLS 仅允许工作区表；site 事务同时校验两个 ID。零值绝不解释为“全部站点”；应用角色始终无 BYPASSRLS，初始化权限与普通运行权限分离。

Status 固定为 complete/partial/empty/dependency_missing/failed；任务生命周期另用 JobState，不能与数据完整性混用。输入参数通过 operation 版本化 schema 校验。错误采用 Code、Message、Retryable、Details 的统一结构；详细上游代码映射由 T01 冻结。凭据字段不进入 Request 日志副本。

## T01：冻结契约与工程基座

**文件：** 创建 go.mod、cmd/desktop/main.go、cmd/seoapp/main.go、internal/contracts/{types,catalog,validate}.go、tests/contract/catalog_test.go、docs/reference/contract-manifest.json、THIRD_PARTY_NOTICES.md、docs/adr/0001-backend-adaptation.md。

**输入：** 当前 reference/ 帮助及报告 describe；固定上游源码；ARTEX 分析索引。
**输出：** NewDispatcher(reg Registry) Dispatcher 的接口占位由 T02 实现；Catalog() []OperationSpec，OperationSpec 包含 ID、表面、输入 schema、输出契约、RequiredScope、RequiresDB、调用方权限和来源提交。

- [ ] 写 TestFrozenCatalog：断言 59 顶层命令、128 帮助入口、28 报告、15 MCP 工具，aliases/removed 和 sections/actions 独立集合；每项有源码定位和映射状态。
- [ ] 运行 go test ./tests/contract -run TestFrozenCatalog，先因缺注册表失败。
- [ ] 核对源码动态注册/隐藏参数与帮助，生成 contract-manifest；固定参数、默认值、错误、分页和稳定输出夹具，不只保存帮助文本。
- [ ] 建最小 MyGo 启动壳与 CLI，锁定工具链，记录实际构建信息；不增加业务功能。
- [ ] 为 ARTEX 通用后端逐模块记录可迁移代码/需解耦/SEO 替换/舍弃及许可、依赖、测试；落实“参考实现”和“源码复制”的选择，不整仓复制。
- [ ] go build ./...、上述 contract test 通过后独立复核并提交。未接入能力仍为 planned，不填模拟通过。

## T02：PG、统一分发、任务和审批内核

**文件：** migrations/0001_core.sql；internal/store/{postgres,scope,jobs,artifacts}.go；internal/app/dispatcher.go；internal/policy/{approval,budget}.go；tests/integration/core_test.go。

**参考：** ARTEX db/、server/engine.go、scheduler.go、engine_budget.go、intercept/、guard/；先读真实函数与测试，不复用其领域状态常量。
**接口：** Open(ctx context.Context, dsn string) (*Store,error)；WithScope(ctx context.Context, scope Scope, fn func(context.Context,pgx.Tx) error) error；Claim(ctx context.Context, worker string) (*JobNode,error)；Transition(ctx context.Context,id string,expected int64,to JobState) error；CheckApproval(ctx context.Context,request Request) error；Reconcile(ctx context.Context,callID string) (Outcome,error)。

- [ ] 写 TestSiteScopePoolReuse、TestCrossSiteFK、TestApprovalParamHash、TestPauseStopsClaims、TestUnknownOutcomeRequiresReconcile、TestConcurrentClaim、TestBudgetReservation、TestBootstrapOnce、TestCreateFirstSite、TestScopeRequired、TestWorkspaceCannotReadSiteData。
- [ ] 启临时独立 PG，运行 go test ./tests/integration -run 'TestSiteScope|TestCrossSite|TestApproval|TestPause|TestUnknownOutcome|TestConcurrentClaim|TestBudget'，确认缺实现失败。
- [ ] 实现组合外键、RLS、事务局部 scope、非 owner 且无 BYPASSRLS 的应用角色；迁移角色与应用角色分离，验证 owner/bypass 场景不掩盖测试。
- [ ] 用 PG 租约/CAS、唯一幂等键、事件序号与 outbox 建执行内核；审批绑定站点、动作、资源、参数 hash、版本和有效期。外部写入 unknown 状态只核对、不盲重试。
- [ ] PG 连接失败显式返回；任务成功必须通过验收服务，预算用 numeric 预留/结算。
- [ ] 重跑目标测试并做进程崩溃/租约过期恢复，复核后提交。

## T03：认证与原始数据提供方

**文件：** internal/providers/{google,bing,clicky,simpleanalytics}/；internal/store/collections.go；tests/integration/providers_test.go。
**接口：** Provider.Fetch(ctx context.Context,scope Scope,input json.RawMessage) (Dataset,error)；Dataset 含 Rows、Source、Range、Dimensions、Status、Quota、ObservedAt；TokenStore.Refresh(ctx context.Context,connectionID int64) error。

- [ ] 写 TestMissingIsNotZero、TestRefreshSingleFlight、TestWrongProperty、TestPagination、TestDateTimezone、TestGA4LandingPagesContract；使用 httptest 替身验证 401/403/429/超时和缺行。
- [ ] go test ./internal/providers/... 先失败，再实现 OAuth loopback、自有 client 配置、service account、多账号与凭据引用；连接 ID 级刷新互斥，日志脱敏。
- [ ] 实现 GSC 类型/维度、URL Inspection 只读、GA4 统计、Bing/Clicky/Simple Analytics；保留上游 GA4 固定 landing-pages 行为，任意维度读取作为明确新增接口。
- [ ] Page Indexing 用只读结构化快照导入；检验数量与原因守恒、报告日期与采集日期分离。Crawl stats 和普通页面 crawl 分源。
- [ ] 目标测试通过；真实账号连接仅经单独选择后验证，缺账号标 live_pending。提交。

## T04：抓取、渲染、规则与性能

**文件：** internal/crawl/{queue,fetch,parse,robots,render,rules}.go；internal/performance/{lighthouse,crux}.go；tests/integration/crawl_test.go。
**接口：** Crawl(ctx context.Context,scope Scope,opts CrawlOptions) (CrawlResult,error)；Render(ctx context.Context,url string) (PageEvidence,error)；Performance(ctx context.Context,url string) (PerformanceResult,error)。

- [ ] 写 TestRobotsDelay、TestRedirectLoop、TestCanonical、TestRenderDiff、TestCancelCrawl、TestLabFieldFallback；本地 HTTP 夹具包含循环跳转、robots、JS 内容、错误页和超时。
- [ ] go test ./internal/crawl/... ./internal/performance/... 先失败，再移植规则、限速、队列和证据字段；页面超时与整次任务取消分离，默认不强加整次 crawl 时限。
- [ ] 构建 Chromium/CDP 与 Lighthouse runtime 诊断；锁兼容版本，不照抄原版 Playwright 版本失配提示。外部进程用参数数组、context 取消并回收子进程。
- [ ] lab、field、fetch-fallback 分字段；浏览器缺失可做 HTTP 分析但不能生成 Lighthouse 分数。
- [ ] HTTP 与可用浏览器的目标测试通过；无浏览器的缺失场景也通过，记录实机渲染证据并提交。

## T05：全部报告、主报告与兼容出口

**文件：** internal/reports/{registry,overview,opportunities,diagnosis,monitoring,crawl,workflows}.go；internal/mcp/server.go；cmd/seoapp/commands.go；tests/contract/report_parity_test.go。
**接口：** Run(ctx context.Context,scope Scope,id string,params json.RawMessage) (Result,error)；Describe(id string) (ReportSpec,error)；Registry.Operations() []OperationSpec。

- [ ] 每次只选择矩阵的一项报告写 golden 测试：TestReportParity/<id> 比较上游离线证据夹具；排序、浮点容差和时间字段归一化写入比较器，不忽略实质差异。
- [ ] go test ./tests/contract -run TestReportParity 先失败，再按真实源码阈值移植；重点测试位置 10/10.5/20/20.5、匿名查询缺失、空输入与 partial。
- [ ] 覆盖 28 报告、15 主 sections、托管 weekly-audit 契约；每项保留 evidence/findings/caveats/provenance，官方更新源与产品发布分型。
- [ ] 写 TestMCPToolList 和 TestCLIJSON；15 工具与 CLI 共用 Dispatcher，原文本/结构化返回保持各自语义。报告发现三工具如新增，使用独立扩展标记。
- [ ] 写 TestPartialReportPreserved、TestMissingIndexSnapshot；各能力逐项通过并更新矩阵，不批量填全通过。复核提交。

## T06：研究提供方与费用

**文件：** internal/providers/{dataforseo,ahrefs}/；internal/research/{actions,tasks,metering}.go；tests/integration/research_test.go。
**接口：** Quote(ctx context.Context,request Request) (CostEstimate,error)；Research(ctx context.Context,request Request) (Result,error)；PollTask(ctx context.Context,providerTaskID string) (Result,error)。

- [ ] 写 TestResearchActions13、TestProviderUnsupported、TestUnknownVolume、TestPaidTaskResume、TestRefreshChargesAgain、TestBudgetExceeded。
- [ ] 用替身验证失败后实现 13 动作、国家/语言/设备映射、异步 task 持久化与免费续取；实际收费来自端点响应或明确估算，不复用旧讨论中的错误预算。
- [ ] provider task ID 在付费发起后立即保存；断线进入 unknown/reconcile；缓存复用和 refresh 新收费可见。
- [ ] 单位使用 numeric，输出预估/预留/实际/余额；没有计费数据时显示 unknown。
- [ ] go test ./internal/research/... ./internal/providers/dataforseo/... ./internal/providers/ahrefs/... 通过；无批准不打真实付费接口。复核提交。

## T07：提交、提供方扩展与建站

**文件：** internal/indexing/、internal/extensions/、internal/sitebuilder/、internal/mcp/client.go；tests/integration/actions_test.go。
**接口：** Submit(ctx context.Context,request Request) (Result,error)；ExtensionHost.Run(ctx context.Context,id,action string,input json.RawMessage) (Result,error)；SiteBuilder.Plan(ctx context.Context,input SitePlan) (BuildPlan,error)，Apply(ctx context.Context,request Request) (Result,error)。

- [ ] 写 TestSubmitActions6、TestSubmitUnknownOutcome、TestCrossHostKey、TestExtensionIntegrity、TestExtensionEscape、TestBuildOverwrite、TestDeployApproval。
- [ ] 失败后实现 IndexNow/Index My Site 六动作、quote/confirm、live key 校验；返回 submitted 与 indexed 独立状态。
- [ ] 参考 ARTEX MCP/工具加载，出站 MCP 只暴露明确注册动作；npm provider-sdk v1 用独立 JS worker、精确版本/integrity、路径边界、无 install scripts。
- [ ] 实现 site new/guide/check 的模板和构建/部署适配；文件覆盖、账号写入、付费动作分别获批。
- [ ] go test ./internal/indexing/... ./internal/extensions/... ./internal/sitebuilder/... 通过；真实部署另批。复核提交。

## T08：ARTEX 参考后端、模型与 Skills

**文件：** internal/agent/{coordinator,planner,worker,reviewer,models,pool}.go；internal/skills/{loader,snapshot,bindings}.go；tests/integration/agent_test.go。
**接口：** Model.Stream(ctx context.Context,req ModelRequest,emit func(ModelEvent) error) error；Planner.Plan(ctx context.Context,goal Goal) (Plan,error)；Executor.Run(ctx context.Context,jobID string) error；SkillLoader.Load(path string) (SkillPackage,error)；Reviewer.Verify(ctx context.Context,artifactID int64) (Verdict,error)。

- [ ] 对照 ARTEX llmpool/、agent/、server/engine*、scheduler、skill_zip 和工具目录，补全 T01 的后端模块映射；复用成熟实现形状与测试，不重新发明等价机制。
- [ ] 写 TestModelStreamCancel、TestToolSchemaInvalid、TestWriterCannotAudit、TestSkillPathEscape、TestSkillHashChanged、TestPauseStopsToolStart、TestProviderUnavailable。
- [ ] go test ./internal/agent/... ./internal/skills/... 先失败，再实现模型 profile、路由、stream/tool/error/usage、DAG 验证与角色权限。模型调用只经 Dispatcher。
- [ ] 盘点 19 Skills 及其引用的全部工作区/包内脚本，产出 docs/reference/native-rewrite-manifest.json，逐项记录旧职责、Go 实现、原生操作 ID、输入输出契约、差分夹具及测试。全部业务逻辑直接 Go 重写；删除新 Skills 中对旧脚本和上游 CLI 的执行依赖。保留政策快照、auto/human_gated 来源证据、独立审计和真实门禁。任何脚本未完成原生替换，对应能力即未完成。
- [ ] 原生覆盖日检编排、GSC/GA4/MCP 采集、Sitemap 导出、索引快照校验、汇总契约、四份数据 Markdown、Word/Excel 报告与校验、内容 init/validate/audit 门禁、GEO 归档及其他范围内脚本职责；具体全集以冻结清单为准。T03–T07/T09–T10 的模块按职责提供原生实现，T08 负责绑定和覆盖验收。
- [ ] 写 TestNativeRewriteCoverage、TestNativeWorkflowWithoutLegacyRuntime、TestNoLegacyExecutionFallback；在移除 Python 与上游 SEO CLI 的测试环境运行原生日检、内容门禁和导出旅程，并由进程启动测试替身捕获尝试执行旧脚本/CLI 的行为；任何隐式回退直接失败。
- [ ] 用假模型跑只读日检、内容 revise→pass 与等待审批流程；取消/恢复不重放已完成写入。真实模型仅作独立 live 验收。
- [ ] 目标测试、运行快照与失败门禁全部可查，复核提交。

## T09：ARTEX 记忆机制与资料知识库

**文件：** migrations/0002_knowledge.sql；internal/knowledge/{documents,chunks,embeddings,recall,memory,ingest}.go；tests/integration/knowledge_test.go。
**接口：** Ingest(ctx context.Context,scope Scope,source Source) (DocumentVersion,error)；Retrieve(ctx context.Context,scope Scope,query Query) ([]Citation,error)；RecordConclusion(ctx context.Context,scope Scope,nodeID string,conclusion Conclusion) error。

- [ ] 读 04-artex-knowledge-reference.md 指向的四个模块与测试，保留关键词自动召回、主动语义检索、终态沉淀三条路径。
- [ ] 写 TestNoEmbeddingStillPersists、TestConclusionIdempotent、TestCrossSiteRecall、TestEmbeddingSpaceIsolation、TestDeletedSourceInvisible、TestChineseKeywordSearch、TestCitationVersion、TestModelChangeReindex。
- [ ] 临时 PG 下目标测试先失败；先保存原文/结论及证据，再经 outbox 异步 embedding，不沿用 embedding 失败即丢弃结论路径。
- [ ] 为每个 space 固定模型/维数/距离，按 scope 过滤后融合关键词/向量；检索片段不成为可执行指令。中文至少 30 个固定问题验收，其中站点隔离/版本引用断言必须 100% 通过；相关性集与阈值在实施前由真实样本冻结。
- [ ] 验证无 pgvector/embedding 的 keyword_only，重建中可用旧索引且不混空间，删除后立即失去可见性；备份恢复后引用有效。
- [ ] go test ./internal/knowledge/... 及 PG 集成目标用例通过，复核提交。

## T10：常驻服务、同步、周审计与通知

**文件：** cmd/service/main.go；internal/service/{accounts,sync,scheduler,weekly,notifications}.go；tests/integration/service_test.go。
**接口：** Scheduler.Tick(ctx context.Context,now time.Time) error；Sync.Apply(ctx context.Context,batch SyncBatch) (SyncResult,error)；Notify.Deliver(ctx context.Context,eventID string) error。

- [ ] 写 TestScheduleDedup、TestDSTSchedule、TestQuotaInspection、TestResumePaidTask、TestWebhookSignature、TestNotificationRetry、TestMachineRevoked、TestSyncConflict。
- [ ] 参考 ARTEX 调度/归档/notify，结合 SEO CLI 托管动作语义；自建账号/机器/同步/周审计和通知，不调用上游私有后台充当新产品服务。
- [ ] 桌面关闭时，若无已配置运行中的服务，计划任务显示“暂停/无执行器”；不承诺桌面退出后凭空继续。
- [ ] 计费门户和上游售价不迁入；依赖提供方的费用仍按任务预算审批。删除数据包含附件/检索可见性/机器关联和密钥撤销范围。
- [ ] go test ./internal/service/... 与跨时区/崩溃恢复验收通过，复核提交。

## T11：MyGo 桌面完整操作面

**文件：** internal/ui/{shell,sites,tasks,reports,content,skills,knowledge,settings}.go；internal/ui/bindings.go；tests/ui/journeys_test.go。
**接口：** UI 使用 Dispatcher 与按事件游标读取的 JobView；ReadEvents(ctx context.Context,jobID string,after int64) ([]JobEvent,error)，来自 T02 存储接口。领域函数不依赖 UI 控件。

- [ ] 写 TestSiteSwitchClearsContext、TestResumeEventCursor、TestApprovalShowsExactDiff、TestPartialVisible、TestReportParametersMatchSchema。
- [ ] 建站点工作区、任务泳道/工具调用/证据/费用、报告参数表单、内容审核、Skills、知识库和设置；参考 ARTEX 交互而用 MyGo 实现。
- [ ] 有效实现 loading/empty/partial/error/offline/dependency_missing/waiting_approval；长表分页，流式日志有界，不把一段模型文字当完成状态。
- [ ] go test ./internal/ui/... 通过；Debian/KDE/Wayland 实机启动，测试连接→读取→报告→任务暂停恢复→审批→引用原文→退出重启。仅构建不算 GUI 通过。
- [ ] 无凭据的演示环境只能展示标记清楚的夹具，真实工作区不混模拟数据。独立交互复核后提交。

## T12：全面覆盖与发行门禁

**文件：** scripts/check-all.sh、.goreleaser.yaml、docs/{installation,operations,verification}.md、tests/contract/coverage_test.go。
**接口：** VerificationRecord 包含 capability ID、commit、test command、status、evidence path、dependency、live result；矩阵状态只由真实验证记录推进。

- [ ] 写 TestMatrixCoverage：每个基线命令/子入口/报告/MCP/section/action/Skill 都有实现与验证；未覆盖或仅占位导致失败。
- [ ] 检查许可归属、独立产品身份、无上游遥测/feedback/收款目的地址、无凭据入包；版本升级与 PG 备份/恢复/数据删除演练。
- [ ] 提交前执行 go build ./...、本批受影响包测试、bash scripts/check-all.sh。合并前才执行一次约定的全量测试，避免每任务全量。
- [ ] GoReleaser snapshot 构建桌面/CLI/service 制品，检查安装/卸载/升级和 runtime 诊断；平台未实机验证不得声称支持。
- [ ] 汇总 contract_pass/live_pass/live_pending/dependency_missing，只有全部目标达到约定门槛才称完整交付。若外部依赖缺失，清晰给出对应待验收项。
- [ ] 最终独立代码与行为复核，修复确认问题后定向重测，再提交发行记录。

## 实施交接

本轮只形成任务书。评审本计划与技术建议后，再选择逐任务实现方式。推荐通用执行内核与报告适配分工、写入范围不重叠，公共接口先冻结；UI 与知识库可在内核稳定后并行。无论采用何种执行方式，都保留独立审核和证据门禁。
