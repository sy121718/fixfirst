# FixFirst（MyGo SEO 工作台）：产品任务书

版本：评审稿 1.0 · 2026-11-19。本文规定要建设的产品，**并非已实现功能清单**。本轮交付仅为任务书与证据基线，不启动应用实施。

## 1. 目标与已确认决策

在 /home/sky/project/go/seo/ 建设一个桌面优先的 SEO 工作台：完整覆盖固定版本 SEO CLI 的有效功能，同时接入本地 SEO Skills、可切换模型、ARTEX 式可观察任务执行和可追溯知识库。分阶段完成全部范围，不把“先交一阶段”表述为完整复刻。

已确认：
- 使用 **MyGo** 作为桌面基座，**全面参考 ARTEX 的通用后端实现**：模型池、Agent 编排、任务调度、工具/MCP、Skills、PG 知识库、审批、记录与恢复；不切换为 ARTEX 的 Next.js Web 界面，不整仓导入渗透业务。
- 数据库按部署形态分层（2026-11-29 修订）：**桌面单机以 SQLite 为事实存储**，PG 仅作为可选常驻服务后端；两者不混用同一份业务数据，也不宣称"唯一主库"。该口径以实际代码为准，原"PG 唯一主库、不采用 SQLite"表述已废止，详见 [基线差异 §8](integration/00-go-seo-baseline.md#8-差异总表本文最重要产出)。
- 纳入知识库、本地 SEO Skills 和 AI 接入。
- **全量原生重写**：当前 SEO 工作区中纳入产品范围的 Python/Node/shell 脚本，其业务逻辑全部重写为内置 Go 模块；Skills 重新绑定原生工具和工作流。任何阶段交付及正式运行链均禁止调用旧脚本、上游 SEO CLI 或以子进程包装代替重写，亦无此类回退通道。旧实现仅作只读需求、规则和离线差分夹具参考。
- 当前不建设 Android；本轮只写任务书。

已确认实现路线：内置 SEO 引擎及本地脚本业务逻辑全部用 Go 重写，桌面、CLI、MCP 共用应用服务。其余待评审建议：首个实机验收平台为 Debian 13/KDE/Wayland，其他桌面平台通过独立构建和实机验收后声明支持。CLI/MCP 作为兼容与自动化接口保留，而非让桌面通过 shell 拼接原版 CLI。

发行名称于 2026-11-30 定为 **FixFirst**（中文可称「先修」），英文名 FixFirst；图标与 OAuth 应用身份随发行名独立设置。

## 2. 固定基线与复制边界

上游：https://github.com/iannuttall/seo ，tag **v0.24.0**，提交 **dc76da230f2b21c1272db22097ce07bbc95bcf2d**。以此提交的有效注册入口和行为为准，不追随 main 漂移。

来源入口：
- CLI：packages/cli/src/index.ts:231-291，59 个顶层命令；子命令、flags、默认值以 docs/reference/upstream-help.json 为冻结帮助基线。
- 报告：packages/mcp/src/report-registry.ts:17-123，28 个报告、8 个分类；逐报告 describe JSON 保存在 docs/reference/report-*.json。
- MCP：packages/mcp/src/index.ts:81-84；共享工具、两个本机工具、三个扩展管理工具共 15 个标准工具。当前服务器没有注册旧 Skill 所写的报告发现三工具。
- 现行主报告 sections 与旧报告目录并列验收，不能用覆盖一个代替另一个。

源码公开，许可证为 Apache-2.0；可参考、复制及修改适用源码。TypeScript 不能直接作为 Go 编译：优先搬迁接口语义、算法、测试样例与数据契约，逐项移植并做差分测试。保留 LICENSE、版权、归属及存在时的 NOTICE，标记修改。上游商标、图标、Google OAuth 应用、服务密钥、托管账号、付费额度独立处理；不继承 seoskill.dev 的收款、遥测、feedback 或自动更新目的地址。

上游源码参考根：
https://github.com/iannuttall/seo/tree/dc76da230f2b21c1272db22097ce07bbc95bcf2d

ARTEX 参考包括 /home/sky/桌面/artex-功能分析/ 的分析文档，以及 /home/sky/project/go/artex-ko-main/ 中已核查的知识库源码：db/memory.go、db/knowledge.go、agent/knowledge.go、server/knowledge.go。源码证实已有 PG 长期记忆、可选 pgvector、关键词历史召回与终态结论沉淀；这不是正在运行实例的动态验收。新项目以这些机制为参考，重点增补 SEO 站点隔离、资料版本与引用。ARTEX 根许可证为 AGPL-3.0，直接复制代码时单独记录归属并评审衍生发行要求，不将其代码当作 Apache-2.0。后端整体以 ARTEX 通用模块为实现参考，按模块拆出“可迁移代码、需解耦、SEO 替换、舍弃”映射；当前尚未执行代码复制。模型池、Agent、调度、MCP、Skills、知识库、审批和审计均在参考范围内；不导入渗透工具、提示词、资产或验收指标。

## 3. 完整范围及非目标

### 3.1 必达范围

A. 固定 CLI 的全部有效命令、子命令、flags、别名、错误与 JSON 契约；正式移除项返回清晰迁移说明，不复活为现行功能。
B. 28 个报告、主报告所有 sections、原始数据读取、分析、抓取、导出、提供方和本地管理。
C. Google/GSC/GA4、Bing、Clicky、Simple Analytics，以及 DataForSEO、Ahrefs、Index My Site 和提供方扩展协议。
D. 抓取、JS 渲染、规则解释、内链、性能审计；区别 Lighthouse lab、CrUX field 和普通抓取回退。
E. 桌面站点工作区、任务中心、Agent 执行视图、Skills 管理、知识库、设置、权限与审计。
F. 本地 SEO 工作流迁移：日检、索引快照、Sitemap、内容研究/写作/独立审核/获批发布、GEO 与证据归档。
G. CLI 触及的托管语义：账号/机器关联、状态同步、周审计、通知、告警、长期任务。采用自有服务实现或用户显式配置的服务适配；不把单机图表当作等价完成。

### 3.2 依赖与边界

- 外部 API 需要真实用户账号、可用额度及各提供方权限；缺少配置时显示 dependency_missing，不伪造结果。
- SEO 核心算法使用 Go；原版 npm provider-sdk API v1 兼容采用显式启用的独立 JS worker。其 Node 运行时、精确包版本与 integrity 可见可禁用。禁用后显示扩展能力缺失，不声称原版扩展全兼容。
- Lighthouse、Astro 建站及部分部署工具可能需要 Node/浏览器/外部 CLI；按能力诊断和安装，不将“Go 核心”宣传成所有功能零外部运行时。
- MyGo WebView 是桌面 UI，不等于抓取浏览器、Playwright、Chromium、Lighthouse 或云 Browser Run。
- 原版营销网站、公开免费工具站、上游订阅售价及 Stripe 收款体系不自动变成本项目桌面产品需求；与 CLI 直接相关的服务能力必须覆盖。公开工具站若要单独发行，另立规格，不计入 CLI 等价率。
- 暂不做 Android/iOS、公开 SaaS 商业运营或自动更改现有 SEO 站点。
- 浏览器桥（2026-11-30 修订）：原"暂不做浏览器扩展复制"已解除。新增自研 MV3 扩展 + nativeMessaging + CDP 只读桥，作为用户主动共享标签的结构化证据采集通道；遵守 [浏览器桥架构设计](design/browser-bridge-architecture.md) 的安全边界，P0 只读，写操作需另行批准并补本地审批存储。

## 4. 架构与边界

建议结构：

    cmd/desktop        MyGo 桌面入口
    cmd/seoapp         独立命名的兼容 CLI
    cmd/service        可选常驻任务/同步服务
    internal/app       站点上下文、统一命令与报告分发
    internal/contracts 版本化参数、结果、错误和证据契约
    internal/providers Google/Bing/统计/研究/索引适配
    internal/reports   28 报告与主报告 sections
    internal/crawl     队列、抓取、解析、规则、渲染
    internal/agent     模型适配、规划、执行、独立审核
    internal/skills    文件加载、版本快照、能力绑定
    internal/knowledge 导入、分块、混合检索与引用
    internal/store     pgx、迁移、事务、站点隔离
    internal/policy    动作分类、审批、预算和读回门禁
    internal/mcp       入站 MCP 服务及出站 MCP 客户端
    internal/ui        MyGo 页面、任务视图与操作表单
    migrations         PostgreSQL 版本化迁移
    tests/contract     上游冻结契约与差分夹具
    tests/integration  PG、提供方替身、崩溃恢复与隔离

UI、CLI、MCP 必须调用同一个 Dispatcher；模型通过同一工具注册表调用，不能另开绕过审批的 shell 通路。业务状态来自服务端事件/持久化读回，不从模型自由文本解析“已完成”。

MyGo 初始验证基线为 v0.10.0。已有 demo 的 go.mod 为 go 1.27.4；正式项目建议用 vfox project scope 锁定 Go 1.27.4，记录 go env GOVERSION 与实际构建信息，而不是用外层 go version 推定编译工具链。发行依赖和运行时版本必须在实施首任务锁定并测试。

## 5. PostgreSQL 与知识库

### 5.1 部署原则

- 使用 pgx 与版本化 SQL 迁移。连接外置 PG 为基础部署方式；本地开发可用显式启动的容器。桌面安装包不静默安装系统数据库，不静默开放公网端口。
- PG 不可达时进入明确的离线只读/连接修复状态；可查看已导出的文件，但不谎称后台任务继续或偷偷写 SQLite。
- DB 版本与 pgvector 版本在实施时通过兼容测试锁定；pgvector 属于语义检索扩展，不是 SEO 数值采集的依赖。
- 标准备份覆盖数据库、附件、加密密钥的独立恢复流程；恢复演练必须验证引用和任务状态。

### 5.2 数据域

建议表族：
- workspace/site：workspaces、sites、provider_connections、credential_refs。
- evidence：collections、raw_artifacts、gsc_rows、ga4_rows、index_snapshots、sitemap_urls、crawl_runs、crawl_pages、crawl_links、rule_findings、report_runs。
- execution：jobs、job_nodes、job_events、tool_calls、approvals、artifacts、review_verdicts、scheduled_jobs、notification_outbox。
- skills：skill_packages、skill_versions、skill_bindings、run_skill_snapshots。
- knowledge：documents、document_versions、chunks、embedding_spaces、chunk_embeddings、retrieval_runs、retrieval_hits。
- metering：usage_ledger、provider_tasks、budget_reservations。

要求：常规键用 BIGINT identity，公开任务标识可用 UUID；事件时间 timestamptz，报表日期 date，计费 numeric，非密钥元数据 jsonb。规范化存储核心字段，jsonb 不替代全部关系模型。FK 引用列按查询建立索引。原始响应和执行证据追加保留，修订生成新版本，不覆盖历史事实。

操作注册表明确 device/workspace/site 三级作用域及数据库依赖：本机诊断与首次初始化使用受限 device scope；站点列表/创建、工作区认证和提供方安装使用 workspace scope；SEO 数据读取和写入使用 site scope。缺少作用域显式报错，零值不代表全部站点。workspace scope 不访问站点数据，device scope 不访问业务表；首次 bootstrap 权限与正常应用角色分离。所有站点对象、查询和写入携带 workspace_id/site_id。用组合外键防止跨站引用；应用查询过滤与 RLS 双重约束，连接池每事务设置上下文并在结束后清理。worker 只领取绑定范围的任务，越界任务返回 scope_mismatch。凭据内容不进入向量、日志或普通业务 JSON；数据库只保存凭据引用或有独立密钥管理的密文。

### 5.3 知识库不是自动记忆

导入本地 Markdown、研究资料、原始报告和批准的公开页面，保存来源 URI、站点归属、版本、hash、采集日期、许可/可见范围。二进制附件保留文件并在 DB 保存 hash/路径；解析器输出文本和位置，禁止用 OCR 代替本任务要求的直接读数。

检索流程：范围过滤 → 关键词/全文检索 + pgvector 语义检索 → 融合排序 → 可选重排 → 带引用上下文 → 模型回答。中文资料不得只依赖默认英文分词；需要中文查询集验收，基线可用 simple 全文配置配合 pg_trgm，语义检索补充，后续分词方案需单独实测。

每个 embedding space 固定 provider/model/revision/dimensions/distance/normalization。不同空间不混算距离；换模型建立新索引，后台重建后切换，保留回滚。没有 embedding 服务或扩展时，显示 keyword_only，仍可检索与引用，不把它记为完整语义检索通过。

答案引用到 document_version + chunk + 原文位置；删除/权限收紧后及时移除检索可见性。失败、重复导入、hash 未变、重分块、旧向量删除均有幂等契约。知识库中的文字是证据材料，不获得执行指令权限。历史 GSC 数值问答优先结构化 SQL/报告计算，不让相似文本覆盖最新事实。

## 6. Skills 与 Agent 执行

### 6.1 Skills

以本地文件为规范源，原工作区只读导入，禁止改写原 Skill。DB 保存包清单、启用配置、版本、hash、依赖和运行快照；允许用户审阅后发布新版本。引用文件和脚本必须随包验证，限制路径穿越和符号链接越界。仅复制 SKILL.md 不算流程移植完成。新 Skills 的执行说明全部指向内置工具；旧脚本承担的采集、校验、快照、审计、发布、归档及报告导出均需有原生实现，完成前对应能力保持未完成。

首批纳入本地 19 包，详见能力矩阵。现有规则和 CLI 版本失配必须在适配层显式修正；不直接将旧 Skill 的 projects 命令或未注册 MCP 工具当作事实。

### 6.2 模型与工具

统一模型适配接口，覆盖 OpenAI-compatible 和其他按真实协议实现的适配；支持流式文本、工具调用、错误、取消、token/费用记录、模型能力探测。模型配置保存为 profile，密钥来自系统密钥环/受控密文引用；UI 不显示完整密钥。

模型负责理解意图、规划、解释和写作；确定性引擎负责指标、阈值、契约校验、权限和完成判定。模型切换不改变工具授权，也不保证供应商支持所有内容或工具模式；错误应原样分类记录。

### 6.3 ARTEX 式可观察工作流

角色：Coordinator 接受目标；Planner 生成可校验 DAG；Worker 执行已授权节点；独立 Reviewer 验收证据。角色是独立执行上下文和权限，不只是聊天中的四个称呼。writer 不写自己的 audit verdict。

任务状态：draft → ready → running；运行可转 waiting_approval、waiting_input、paused、failed、cancelled；只有验收通过进入 succeeded。恢复到 ready/running 必须重新检查范围、依赖与审批有效性。节点同样记录 pending/running/succeeded/failed/skipped/cancelled。终态转换用版本号 CAS 与事务，事件序号单调。

暂停停止领取新节点；正在执行的动作按 cancellation/context 处理。恢复重放事件但不重放已完成远程写入。每个工具动作记录参数脱敏摘要、输入 hash、attempt、来源证据、响应、费用、审批 ID 和读回结果。外部写入没有“天然 exactly once”；断线后先查远端状态，再决定重试或人工核对。

## 7. 桌面信息架构

- 站点工作区：当前站点、连接状态、数据日期、指标与缺失来源；切站清理任务上下文。
- 任务中心：目标、DAG、Agent 泳道/执行流、工具调用、证据、费用、等待原因、暂停/取消/恢复。
- 分析中心：报告目录、参数表单、主报告 sections、原始行、对比与导出；表单由共享 schema 生成。
- 内容/GEO：独立 writer/auditor 流程，规范快照、来源、修订、预览文本、发布审批与读回。
- Skills 与知识库：版本、启用范围、依赖、索引状态、检索原文与引用；明确区分两者。
- 设置与操作审计：数据库、模型、提供方、OAuth、浏览器运行时、预算、计划任务、通知、备份、数据删除。

视觉上借鉴 ARTEX 的任务可观察性，不照抄品牌或渗透界面。必须处理加载、无数据、partial、失败、断网、超额、等待审批；键盘可操作，长列表分页/虚拟化，流式输出不阻塞 UI。

## 8. SEO 数据与写入硬口径

- 全站收录仅接受 GSC Page Indexing 快照：indexed、not_indexed、total、原因、报告更新日、observed_at、source、scope、evidence；总数和原因守恒。无证据写未采集，不用 Sitemap/Inspection/site: 回填。
- GSC 分搜索类型、日期、维度与属性；匿名查询缺失、截断、抽样、配额和数据延迟显式标记。GA4 不把 missing/null 当 0。
- URL Inspection 是只读状态；IndexNow 不代表提交到 Google；付费服务响应也不等于已收录。
- 普通文章不通过 Google Indexing API 或浏览器自动化提交索引。浏览器仅可作为 Page Indexing/Crawl stats 的只读 DOM/结构化采集适配，避免截图/OCR 取数。
- 算法更新优先官方事件源，保存来源和时间；产品发布与算法更新分类型，时间重合不是因果。GSC Visualizer 的硬编码标记不当作官方事件证据。
- 远程写入必须绑定站点、对象、字段/动作和批准版本；先读取旧值，执行后读取验证，保存回滚值和公开 URL。付款/订阅/额度消耗另有报价、预算与明确确认。
- 模板可记录用户已经明确授予的连续步骤权限；审批未覆盖的新对象或参数不得被模型扩张。已有内容流程 auto/human_gated 语义按迁移后的规则和证据快照执行，独立审计及读回门禁始终保留。
- 数据输出区分 evidence/findings/caveats/provenance；lab 与 field、观测与启发式、0 与未采集保持独立。

## 9. 完成定义

完整交付要求同时满足：
1. 全部范围内旧脚本业务逻辑已有 Go 原生实现，Skills 绑定内置工具；在无 Python 和上游 SEO CLI 的环境通过核心旅程，且进程调用检查证实无旧脚本/CLI 包装或回退。能力矩阵每行都有实现映射、测试及状态；59 个顶层命令、递归子命令、28 个报告、15 个 MCP 工具及主报告 sections 无静默遗漏。
2. 冻结参数/默认值/别名/错误/分页语义通过契约检查；分析逻辑通过上游离线夹具差分，明确排序、浮点容差和时间容差。
3. 真 PG 集成测试覆盖站点隔离、并发、迁移、备份恢复、任务崩溃恢复、审批与幂等。
4. 模型、embedding、提供方、浏览器缺失时的降级真实可用；付费与远程写入只在单独批准后验收。
5. MyGo 桌面实机启动、核心用户旅程、取消与恢复验证通过；构建成功不替代 GUI 验收。
6. 无真实凭据/付费服务的能力可标 contract_pass/live_pending，但不能把 live_pending 计为 live_pass 或发布“全功能实测通过”。
7. 文档、依赖、许可、安装、升级、卸载、备份及数据删除可操作；发行不向上游账户发送遥测、反馈或业务数据。

## 10. 实施前评审事项

已确认的 MyGo/PG/知识库/Skills/桌面及全量 Go 原生重写方向保持不变。审阅本任务书时集中确认其余建议：独立 JS 扩展/Lighthouse 运行时、自建服务部署范围、首发桌面平台和发行名称。评审后再进入代码实施，不将这些建议默认为用户已批准的实现。
