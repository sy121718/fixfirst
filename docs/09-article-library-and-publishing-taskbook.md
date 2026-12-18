# 文章库与发布基座任务书

> 状态：v6 实施基线；设计契约已修订，代码实现与验收尚未完成。
> 版本：v6（2026-12-09，补齐发布审批版本与崩溃恢复、自定义渠道对账、付费阶段续跑、各目标站硬门，并限定向量升级范围、解除 T6/T7 验收环）
> 评审输入：本机 `go_seo` 代码（含 `seoteam`/`ui/role_tools.go`/`ui/ai_chat.go`/`ai`/`docbase`/`localvec`）、`/home/sky/project/seo` 工作区现状、实读 `content-writer` / `content-auditor` / `avoid-ai-writing`（101,355 字节）及 `market-redlines/*.json`、`human-reading-and-layout.md`
> 说明：本文为工程任务书。文中“现状”均来自静态核查，未运行远程写入或真实发布。

## 1. 背景与目标

现状痛点：

1. 文章、审核、发布散落在 `/home/sky/project/seo` 的文件与脚本里，桌面端只能看到只读任务列表。
2. 文章与站点强绑定，无法把一篇基础文章发布到多个站点，也无法保存每站变体。
3. WordPress 发布只有占位审批，没有可执行的发布通道；其他 CMS 更无入口。
4. 产品推荐、对比、选购、口味指南类文章依赖商品卡，而基座没有任何商品数据源，模型只能编造。

本轮目标：

1. 在 `go_seo` 内建立工作区级本地文章库：文章不绑站点，发布目标多对多。
2. 以现有 SEO 技能为规则源，以两层知识库为事实源，完成选题、brief、草稿、独立审核、发布清单的闭环。
3. 建立站点级发布渠道：先通 WordPress（草稿优先），再提供通用 HTTP 渠道，为 Shopify 和私有系统留出扩展位。
4. 建立站点级商品源与代码渲染的商品卡，使产品推荐类文章可用，且不伪造商品、图片与规格。
5. 同一篇基础文章可按站点生成差异化变体，版本化保存、可 diff、可审批；发布成功后回填远端链接，供后续 SEO 评审与回溯。

本轮不做：

- Shopify、定时发布、自动选图、自动通过审核。
- 执行技能包内的 Python 脚本，或复刻 Lean Schema v3 校验脚本的全部 2638 行规则。
- 多用户协作、云同步、把凭据上传到任何远程服务。
- 绕过人工审批的正式发布；**所有开发、联调与验收测试均不向真实 WordPress 或任何外部平台写入文章/草稿**（全部在本地假服务、Dry-Run 与沙盒预览中闭环）。

## 2. 现状核查

### 2.1 SEO 技能

| 项目 | 现状 |
| --- | --- |
| 位置 | `/home/sky/project/seo/.agents/skills`，共 19 个技能 |
| 版本状态 | `content-writer` 与 `content-auditor` 已升级为 Lean Schema v3；工作区有 70 个未提交改动，属于用户近期更新的多版本 |
| content-writer | 13,881 字节；6 个核心文件（`run.json`、`brief.md`、`draft.html`、`editorial-review.json`、`publish-manifest.json`、`revision-required.md`）；覆盖意图匹配、市场用语、商品卡、图片槽位、WordPress 发布 |
| content-auditor | 5,629 字节；9 项定性审核、独立审核人约束、YMYL 隔离、市场红线、链接隔离、草稿哈希绑定 |
| 其他技能 | 关键词、SERP、竞品、内容缺口、单页检查、GEO、PageSpeed、WordPress/GSC、DNS、图片中继等 |
| 执行依赖 | 技能大量引用 `references/`、`assets/` 与 `scripts/`；部分流程依赖站点 MCP 或 Python 脚本 |

当前 `go_seo` 的技能接入只读取 `SKILL.md` 正文，单条截断 8KB。`content-writer` 会被截掉约 5.8KB，且 `references/` 完全不可见，模型拿不到 Lean v3 的完整规则。

### 2.2 知识库

| 层级 | 现状 |
| --- | --- |
| Tier 1 共享公共知识 | `/home/sky/project/seo/knowledge/`，31 条：法规 12、品牌规格 11、地区用语 5、技术基线 3 |
| 元数据 | `index.json` 记录 kb_id、来源 URL、来源等级、fact_class、TTL、最后核验日、新鲜度 |
| 新鲜度 | 24 条 fresh，7 条 expired（AE 航空、AE 烟草税、AU 边境、ACCC 电池、NZ 无烟零售、NZ SVR、US FDA） |
| Tier 2 单站私有知识 | 各站 `knowledge/`：`store-facts.yaml`、`catalog-clean.json`、`page-role-ledger.json` |
| Google 官方文档 | 非全文存档，已提炼为 `google-search-essentials-baseline.md` 与 `technical-primitives/wordpress-seo-and-cwv.yaml`，附官方 URL |
| 程序入口 | `scripts/kb-query.py`（查询与隔离检查）、`scripts/kb-check.py`（校验、hash、重建索引） |

`go_seo` 现有 `docbase` 是单站文档知识库：支持 Markdown/HTML/DOCX/PPTX/PDF 导入、版本、分块、关键词与向量检索，但没有共享参考库，角色也没有知识检索工具。另：仓库中的 `internal/knowledge` 与 `internal/knowledgepack` 属于内置静态规范与记忆库召回，不承载外部事实文档，与 `docbase` 职责分离，本轮不混用。

### 2.3 go_seo 基座

| 能力 | 现状 |
| --- | --- |
| 站点来源 | 本机 Google 令牌读取 GSC 属性；站点 ID 按列表下标临时生成，`WorkspaceID` 固定为 1 |
| AI 运行时与编排 | `seoteam` 硬编码为 1 轮并行分析 + 1 轮复核（5 分钟总截止）；`ai_chat` 已有 150 秒外层截止但未接入工具循环；`ai/client` 单次请求默认超时为 30 秒；工具注册、工具循环与技能目录耦合在 `internal/ui/role_tools.go`，CLI/后台服务无法复用 |
| 技能加载 | `internal/skills` 校验 SKILL.md、路径与内容 hash，但 `role_tools.go` 丢弃了 `Hash`/`Root`/`Files`，仅截断 8KB 返回 `SKILL.md` |
| 角色工具 | `use_skill`、`list_skills`、`get_evidence`、报告与 MCP 工具；只读、白名单、站点锁定、写操作审批；但工具循环硬上限仅 4 轮/4 次，且超上下文预算时会依次将所有 `tool` 消息截断至 1200、300、80 字节（不区分技能规则与临时结果） |
| 知识库召回 | `docbase` 分块按 700 字符尽量找句段边界但无重叠、原始词频与向量分直接相加（尺度失衡）、全表扫 BLOB、`localvec` 英文无 3-gram/词干且只按维度判断兼容性、`SearchByKB` 末尾带写库副作用 `recordRun`，配置远端模型时检索会自动发起 embedding/rerank 网络请求；且不支持 `(本站 + _shared)` 联合召回 |
| 文章库 | 无；只有“内容 / GEO”只读面板，writer/auditor/publish 均显示未接入 |
| 知识检索工具 | 无 |
| 商品/WooCommerce | 无任何读取代码 |
| WordPress 客户端 | 无；`runWPGSC` 遇到发布请求直接返回“需要审批”的占位错误 |
| 审批与审计 | 已有内存审批代理（2 分钟等待）、写操作审计事件、站点参数强制覆盖 |

### 2.4 商品数据

- `vapecentralau.com/knowledge/catalog-clean.json`：27 个商品，但 `id` 为空、`sku` 为空、`attributes_clean` 为空，且没有主图字段；部分条目只来自 sitemap。
- `ipigame.com/knowledge/catalog-clean.json`：5 个商品，有 ID、SKU、属性，但同样没有主图字段。
- 结论：本地 catalog 可作型号清单，不能作为商品卡的主图与规格来源；必须接入站点实时商品源。

### 2.5 关键结论

1. 技能是规则源，不是可直接执行的依赖；应当读取并固定版本，而不是把内容复制进代码。
2. 知识库需要“共享参考 + 单站私有”两层，并保留来源、TTL 与新鲜度，过期条目不能默认引用。
3. 文章必须是工作区级实体；站点只是发布目标与变体维度。
4. 商品卡必须由代码根据真实商品记录渲染，模型不得手写商品 HTML。
5. 发布必须默认为草稿，正式发布需人工审批；超时等未知结果必须对账，不能盲目重试。

## 3. 总体设计

```mermaid
flowchart LR
  S["GSC 站点列表"] --> C["站点发布渠道"]
  S --> P["站点商品源"]
  K1["Tier 1 共享知识"] --> KB["知识检索工具"]
  K2["站点私有知识"] --> KB
  SK["SEO 技能包（版本固定）"] --> W["写作角色"]
  KB --> W
  P --> W
  W --> A["基础文章"]
  A --> R["独立审核"]
  A --> V["站点变体（可选 AI 差异化）"]
  C --> T["发布目标"]
  V --> T
  R --> T
  T --> WPC["WordPress / 通用 HTTP"]
  WPC --> L["远端链接与回读"]
  L --> A
```

### 3.1 概念模型

- **基础文章**：工作区级，不属于任何站点；保存正文、标题、摘要、文章类型、审核状态与技能快照。
- **站点变体**：某篇文章面向某个站点的版本；保存正文、SEO 字段、来源（AI/人工）、模型与版本号。
- **发布目标**：文章 × 站点 × 渠道；保存所用变体、远端 ID、远端 URL、状态与错误。
- **发布渠道**：站点级配置；只保存非敏感配置与凭据引用，凭据本身独立存储。
- **商品引用**：文章或变体引用的真实商品；保存商品快照与核验时间，用于发布前复查和多站重映射。

### 3.2 数据模型

全部新增表落在现有工作区 SQLite，随 `localdb` 迁移。**只读池约束**：`localdb` 维护了写池（`Open`）与 UI 读路径只读池（`OpenReadOnly`），所有新增表必须同步登记到 `internal/localdb/db.go` 的 `localTables` 清单中，避免只读池启动时探针失败。

`skill_snapshots`（按 `pkg_hash` 去重的技能包基线表）

| 字段 | 说明 |
| --- | --- |
| `pkg_hash` | 主键；技能包 SHA-256 |
| `skill_name`、`manifest_version` | 技能名称与 manifest 版本（缺失取 hash 前 8 位） |
| `skill_md` | 该版本 `SKILL.md` 文本快照 |
| `created_at` | 首次入库时间 |

`article_skill_reads`（按次记录实际读取的参考文件与注入范围，与包版本分离）

| 字段 | 说明 |
| --- | --- |
| `id`、`run_id`、`article_id` | 关联生产运行与文章 |
| `pkg_hash`、`file_path`、`file_sha256` | 所用技能包版本、相对路径与单文件摘要 |
| `injected_range`、`content_snapshot` | 实际注入上下文的起止字节/节锚点与文本快照，确保两次同包不同读取可精确还原 |
| `created_at` | 时间 |

`article_runs` 与 `article_run_stages`（T5 分阶段断点续跑的持久化运行记录）

| 表 / 字段 | 说明 |
| --- | --- |
| `article_runs` | `id`、`article_id`、`current_stage`（`topic`/`brief`/`draft`/`hard_gate`/`audit`/`revise`/`manifest`/`done`）、`revision_count`（0..4）、`status`（`running`/`paused`/`completed`/`failed`/`blocked`）、`created_at`、`updated_at` |
| `article_run_stages` | `run_id`、`stage`、`revision_no`、`attempt`（四者唯一）、`input_sha256`、`output_json`、`status`（`claimed`/`in_flight`/`committed`/`failed`/`unknown`）、`claimed_by`、`claimed_at`、`committed_at`；同一 run 同时只允许一个活跃阶段 attempt，恢复时按持久化状态判定，不重复执行已提交阶段 |

`site_policies`（站点策略档案，承接原单站 `site.yaml` / `content-style-guide.md` 边界）

| 字段 | 说明 |
| --- | --- |
| `site_key` | 主键；规范化后的 GSC 属性 URL（禁止为 `_shared`） |
| `industry_scope` | 行业作用域（如 `vape`、`hardware`、`general`）；用于过滤红线规则，防止把电子烟/TGA 法规套到非电子烟站（如 `ipigame.com`） |
| `market_code` | 市场代码（如 `AU`、`NZ`、`AE`、`US`），决定加载哪份 `market-redlines/{market}.json` 与地区用语 |
| `image_policy` | 图片策略（如 `allow_product_images` / `ban_vape_product_images`，NZ 市场自动去商品图） |
| `style_guide_md`、`policy_sha256` | 站点语气/风格规范与哈希快照 |
| `updated_at` | 时间 |

`articles`

| 字段 | 说明 |
| --- | --- |
| `id` | `a_` 前缀 |
| `workspace_id` | 工作区 |
| `title`、`slug`、`excerpt` | 基础信息；slug 可在各目标覆盖 |
| `format` | `comparison`、`buying_guide`、`product_guide`、`flavour_guide`、`troubleshooting`、`regulatory_guide`、`technical_explainer` |
| `body_html` | 规范化源码正文（商品卡保留占位符，如 `{{product-card:SKU:dual}}`） |
| `status` | `draft`、`reviewing`、`approved`、`archived` |
| `base_sha256` | 源码正文哈希；用于检测基文变更 |
| `rendered_sha256` | 展开商品卡后的最终渲染哈希；审核与审批绑定此哈希 |
| `source_run_id`、`skill_snapshot_json` | 生成来源与所引用的 `skill_snapshots.pkg_hash` 列表 |
| `created_at`、`updated_at` | 时间 |

`article_reviews`

| 字段 | 说明 |
| --- | --- |
| `article_id`、`variant_id` | 关联文章；审基文时 `variant_id` 为空，审变体时绑定具体变体 |
| `draft_sha256`、`rendered_sha256`、`review_policy_sha256` | 同时绑定源码、展开商品卡后的渲染结果与本次审核适用的市场/行业规则版本；只有三者均匹配才能复用审核 |
| `reviewer` | 独立审核人标识，必须不等于 writer |
| `verdict` | `pass`、`revise`、`reject`、`blocked` |
| `checks_json` | 9 项定性审核结果、确定性硬门结果、未覆盖规则说明与 `redline_overrides`（独立审核员对官方监管引用误报的合法覆写记录 `{rule_id, matched_text, auditor_justification}`） |
| `created_at` | 时间 |

约束：
- 基础文章只有最新一条 `pass` 同时匹配当前源码与渲染哈希时，才可进入变体生成或目标站发布准备。
- 所有发布目标，不论使用基础文章还是变体，都必须按目标站策略重映射商品、渲染最终正文并通过确定性硬门，才能生成发布审批快照。若目标正文的源码或渲染哈希与可复用的独立审核不一致，或审核适用的市场/行业规则不同，则须重新独立审核该目标内容（复用站点变体保存目标稿，包括无 AI 改写的站点渲染稿）；验收不得用人工发布审批替代内容审核。

`article_variants`

| 字段 | 说明 |
| --- | --- |
| `article_id`、`site_key`、`version` | 唯一键 |
| `body_html`、`seo_meta_json` | 该站源码正文（含该站重映射后的商品卡占位符）与 Yoast 7 字段等 |
| `variant_sha256`、`rendered_sha256` | 变体源码哈希与展开商品卡后的最终渲染哈希 |
| `source` | `manual` 或 `ai` |
| `model`、`base_sha256` | 生成模型与所基于的基础文章哈希 |
| `diff_json` | 与基础文章的差异摘要 |
| `created_at`、`approved_at` | 时间 |
| `status` | `draft`、`approved`、`stale`、`superseded` |

`publish_channels`

| 字段 | 说明 |
| --- | --- |
| `id`、`site_key`、`kind`、`name` | `kind` 采用“**内置固定选项 + 自定义兜底**”注册表模式：首版内置 `wordpress`（后续每适配一个平台即固化一个选项，如 `shopify`、`ghost` 等）+ 兜底项 `custom_http`（自定义渠道） |
| `config_json` | 非敏感配置（固定选项存该平台专属配置；`custom_http` 存用户自填的地址、方法、请求头、结构化字段映射与响应提取路径） |
| `credential_ref` | 凭据引用键；凭据本身不落此表 |
| `enabled` | 只有启用的渠道可被文章选择 |
| `created_at`、`updated_at` | 时间 |

`publish_targets`

| 字段 | 说明 |
| --- | --- |
| `article_id`、`site_key`、`channel_id` | 唯一键 |
| `variant_id` | 所用变体（为空表示直接使用基础文章） |
| `status` | `pending`、`generating`、`needs_review`、`approved`、`publishing`、`draft_confirmed`、`published`、`unknown`、`failed`、`blocked` |
| `approval_id`、`approved_payload_json`、`approved_payload_sha256`、`approved_at` | 每次批准生成全新的 `approval_id`，对应不可变请求快照及其哈希（含目标、动作、渠道配置摘要、最终标题/slug/canonical/Yoast 7 字段/特色图/展开后正文）；即使重新批准的内容相同也不复用 ID |
| `claimed_by`、`claimed_at` | 领取时同时匹配 `status='approved'` 和预期 `approval_id`，在同一事务切换为 `publishing` 并取出该版本的快照 |
| `idempotency_key` | 发送前持久化的稳定客户端创建标记，用于支持该能力的渠道在首次建稿超时后确认归属（不依赖原 slug 唯一匹配） |
| `remote_id`、`remote_url`、`remote_status` | 远端结果 |
| `last_error` | 脱敏错误 |
| `published_at`、`updated_at` | 时间 |

`publish_attempts`：每次创建草稿、更新、发布、回读的审计记录；只存脱敏摘要，不存正文、凭据或完整响应。

`article_products`：文章或变体引用的真实商品快照（含 `product_id`、`sku`、`product_content_hash`、`verified_at`），用于发布前复查、变更检测与多站重映射。

### 3.3 状态机

- 文章：`draft` → `reviewing` → `approved` →（可回 `draft`）→ `archived`。
- 变体：`draft` → `approved` → `stale` / `superseded`：
  - 基础文章再次编辑后，已有 `approved` 变体不自动覆盖，而是自动标记为 `stale`（待同步），由人工决定是否基于新基文生成新版本变体。
  - 新版本变体生成后，旧版本标记为 `superseded`，不删除。
- 发布目标：`pending` → `generating`（可选）→ `needs_review` → `approved` → `publishing`。建稿或草稿更新经回读确认后进入 `draft_confirmed`，保存远端 ID，不显示为正式发布；草稿转正式发布回到 `needs_review`，以该远端 ID 和发布动作申请新审批，公开状态经回读确认后才进入 `published`。
- 审批领取：标题、slug、canonical、Yoast 字段、特色图、动作、渠道配置或商品数据变更时，使未领取审批失效并退回 `needs_review`。校验与领取在同一事务中匹配目标、状态和预期 `approval_id`，并取出同版本快照；撤销或重新批准后的旧执行者不能领取新审批。领取后冻结本次执行，后续编辑只影响新审批，不覆盖进行中的快照或状态；发送仅消费冻结的 `approved_payload_json`。
- 恢复：正常运行中的 `publishing` 不被并发执行者接管；确认原执行者已退出后，重启将遗留 `publishing` 转为 `unknown`，只进入回读对账，不重新发送。对账确认动作生效后，根据远端状态进入 `draft_confirmed` 或 `published`；仅在能确认写入未生效时进入 `failed`，再次发送须重新审批。没有充分证据时保持 `unknown`，不得直接重试或重新创建。前置校验失败进入 `blocked`；商品内容变化需重新渲染并退回 `needs_review`。

### 3.4 存储与凭据

- 业务数据进 SQLite；凭据通过统一的 `SecretStore` 接口抽象，首版实现为本机 `localcfg` 目录下独立的 `0600` 文件 `secrets.json`（与普通配置分离，保持纯 Go 无 cgo 构建），后续可无缝切换系统钥匙串。
- 凭据只写不读：界面只显示“已配置/未配置”，不回显；错误与日志统一脱敏。
- 同一站点不同用途的凭据分开：发布用、商品读取用、媒体读取用，避免权限混用。
- 站点键统一使用规范化后的 GSC 属性 URL（例如 `https://example.com/` 或 `sc-domain:example.com`），不使用临时站点 ID；站点键规范化层显式禁止任何外部站点映射为保留键 `_shared`。

### 3.5 站点与发布渠道

- 站点列表继续来自 GSC；发布渠道与商品源是本机附加配置，按站点键保存，与 Google 账号解耦。
- 站点详情新增“发布渠道”和“商品目录”两块；未配置的站点在文章发布选择器中不出现。
- 同一站点可配置多个渠道，但同一时刻只允许一个发布任务写同一站点，避免并发写坏。

### 3.5.1 AI 运行时与工具底座（`internal/airuntime`）

- **解耦运行时**：将原耦合在 `internal/ui/role_tools.go` 的工具注册表、工具循环（`chatWithRoleTools`）、上下文预算管理、技能目录加载器抽离到独立包 `internal/airuntime`，供 `seoteam`、`ai_chat`（同步开放只读工具循环）、文章写作/审核流水线及 CLI 共用。
- **四级预算与超时治理**：分别定义并可测试四类预算——**整次任务截止**（聊天 150s / 团队 5m / 文章单阶段可配）、**单次模型请求超时**（长文生成/审核 120–180s，替代全局 30s 默认值）、**工具调用配额**（按角色可配，如写作 12–16 次、复核 6–8 次）与**最终回答收尾预算**（达到工具配额后停止派发新工具调用，保留最后一次无工具调用的收尾轮次，确保仍能产出最终回答而非直接报错丢弃）。
- **分级上下文压缩（防静默裁规则）**：改造 `compressMessages`，按时间从旧到新优先压缩临时列表/诊断类工具输出；对本轮加载的技能规范、知识事实与商品记录加保护标记。**若受保护内容本身超出上下文预算，明确停机报错，绝不悄悄裁掉规则。**
- **分阶段持久化编排**：T0 只交付无状态运行时；T1 定义 `article_runs` / `article_run_stages`；T5 实现阶段领取、提交与恢复（选题 → Brief → 草稿 → 硬门 → 独立审核 → 最多 4 轮修订）。
- **阶段执行与恢复**：以 run 的当前阶段及修订轮次为条件原子领取，领取时持久化 attempt。阶段首次发起付费请求前，必须先将 attempt 写为 `in_flight`。产物、`committed`、下一阶段和修订计数同事务提交；重启只从持久化的待执行阶段继续。
- **付费结果不明**：确认原执行者已退出后，遗留 `claimed` 可重新领取（尚未发起付费请求）；遗留 `in_flight` 转为 `unknown` 并暂停 run，不自动重发。能查证并取得结果时接续提交；否则由人工决定放弃或显式授权新 attempt。修订计数只在提交该轮修订时递增，重启和重试都不重置。

### 3.6 技能融入（三层深度融合方案）

现有 SEO 技能不是纯文本提示词，而是“**JSON 机器规则包 + M3 排版/图片槽位组件协议 + 分角色写作/审核规则**”。本轮将其拆为三层融入 `go_seo`，而非整包塞进 prompt：

1. **机器规则层（Go 原生直接加载上游 JSON）**：
   - 直接加载 `content-auditor/references/market-redlines/` 下的 `ymyl-scope.json`、`AU.json`、`NZ.json`、`AE.json`、`US.json`、`common.json`、`common-en.json`。
   - **正则引擎兼容**：上述 JSON 规则大量使用 PCRE 前瞻/后瞻断言（如 `(?<![不非未没禁])`、`(?<!\bnot\s)`），Go 标准库 `regexp`（RE2）无法编译；Go 规则引擎采用纯 Go 无 cgo 的回溯正则引擎（如 `github.com/dlclark/regexp2`）或否定窗口语义解析，实现零改代码直接复用上游 JSON 规则。
   - **行业与市场作用域**：按目标站的 `site_policies`（`industry_scope` + `market_code`）自动过滤规则（例如 `scope: "vape"` 仅对电子烟站生效，非电子烟站如 `ipigame.com` 自动跳过）。
   - **合法误报覆写（`redline_overrides`）**：支持独立审核员在 `article_reviews.checks_json` 中登记 `{rule_id, matched_text, auditor_justification}`，放行合法引用官方监管警示原文触发的正则误报。
2. **代码组件与槽位协议层（Go 原生渲染与解析）**：
   - 除 Component F 商品卡（`.seo-product-card`）外，支持解析和校验 `human-reading-and-layout.md` 中的 M3 主题安全组件（`.seo-summary-card`、`.seo-split-grid`、横向滚动 `<table>`、`.seo-callout`、`<details>` FAQ）及 `<!-- IMAGE_SLOT: id="..." subject="..." caption="..." -->` 不可见图片占位协议。
   - 写作阶段缺少真图时，模型留 `IMAGE_SLOT` 锚点并登记 `pending_slots`（绝不用 AI 伪造实拍商品）；桌面端文章库 UI 直接展示“待补图槽位清单”，支持人工上传替换。
3. **Prompt 按需注入与快照层（增强 `use_skill` + 内容寻址快照）**：
   - 技能目录只读；使用现有 `skills.Loader` 的路径、符号链接与 hash 校验。
   - **增强 `use_skill`**：支持可选子路径及分段/节锚点参数（如 `{"name": "content-writer", "file": "references/human-reading-and-layout.md"}`），将单次文本上限从 `8KB` 放宽至 `24KB`（带总读取预算与 UTF-8 安全截断），拒绝脚本、二进制与越界路径；解决 `content-writer`（13.8KB）被腰斩的问题。对于超大技能如 `avoid-ai-writing/SKILL.md`（实测 101,355 字节），24KB 上限无法整篇读取，首版明确只按节锚点提取其顶部 `Workspace Integration Rule` 与核心检测清单，不整篇灌入上下文。
   - **角色隔离与优先级**：Writer 读取 `content-writer` 及对应 `references/`；Auditor 只读 `content-auditor` 及 `audit-rubric.md`；`avoid-ai-writing` 仅作为可选润色参考，严格服从其顶部 `Workspace Integration Rule`（禁止破坏对比表格/清单，禁止注入编造的第一人称实测）。
   - **包版本与读取清单分离**：`skill_snapshots` 按 `pkg_hash` 去重存技能包基线；每次运行通过 `article_skill_reads` 记录实际读取的文件列表、单文件 `sha256`、注入范围与内容快照，确保同一技能包在不同运行读取不同参考文件时也能精确还原注入上下文，并在技能更新时提示漂移。
- 首版确定性 Go 校验（作用于基础文章，并对**每个发布目标按目标站策略渲染后的最终 HTML**重跑，不论是否启用 AI 差异化），按严重度分层：
  - **P0 阻断发布（硬门）**：
    - 站点策略快照（`site_policies`）与来源域名一致。
    - 文章类型、意图、证据模式、YMYL 分类必填且合法；命中 `ymyl-scope.json` 时强制人工门禁。
    - 正文无 `<h1>`，标题层级不跳级；禁止正文注入外部字体 `<link>`/`@import`。
    - 加载上游 `market-redlines/*.json` 执行市场法律红线、违禁词、地区用语泄漏、虚构实测话术拦截（支持 `redline_overrides` 合法豁免）。
    - 链接不得指向 quarantine、跨站或已过期目标；站内链接发布前复检。
    - 商品卡必须引用真实商品，禁价格，禁图市场（`image_policy`）自动去图。
    - 图片槽位（`IMAGE_SLOT`）必须登记，已配图片的尺寸、alt、懒加载必填；禁止用 AI 伪造真实商品外观。
    - 法规与医疗类文章的结构化来源段；过期知识默认拒引校验。
  - **Warning 提示（不硬阻断，交由模型与人工复核）**：
    - 段落长度（> 120 词）与连续段落数（≥ 4 个 `<p>`）超限；AI 写作模式诊断信号（不因技术表格机械误杀）。
- 明确不复刻的部分：完整 Node.js `check-ai-patterns.js` 规则集、中式直译全部词典、旧 Schema v2 兼容。未覆盖项在审核记录中列出，由模型审核与人工审核兜底。
- 不执行技能包内的 Python / Node 脚本，遵循项目既有“原生重写”约束。

### 3.7 知识库

- **共享参考库方案**：采用“**保留 `site_key`（固定常量 `_shared`）+ 独立共享库 ID（`kb-shared-tier1`）**”，复用 `docbase` 现有 `knowledge_documents_kb_source(site_key, kb_id, source)` 索引与 `backfillKnowledgeBases()`（迁移风险较低，但仍须带旧库回归测试与显式索引重建路径，不能视为零迁移风险）。
  - 写入口拦截 `site_key == "_shared"`，强制只读（仅 Tier 1 导入器可写）。
  - 站点键规范化层显式拒绝任何外部/GSC 站点映射为 `_shared`。
  - 若对 `knowledge_documents` 新增元数据列（来源等级、TTL、最后核验日、快照 hash 等），必须同步更新 `docbase.OpenReadOnly` 的列探针，并明确旧库未归类/未填新鲜度资料的迁移规则（默认不误放行给受限市场）。
- 导入映射：`kb_id` → 唯一来源键，标题、来源 URL、分类、市场、来源等级、TTL、最后核验日、快照 hash 一并保存；原分类映射到扩展后的 docbase 分类。
- 单站知识：`store-facts.yaml`、`catalog-clean.json`、`page-role-ledger.json` 导入当前站点库，保留 quarantine 标记。
- **召回底座升级与旧索引迁移（职责切分：T0 交付索引与重建，T3 交付共享库与过滤）**：
  - **版本化特征空间与可重建路径**：英文字符 3-gram 使用独立的 `local-feature-v2`，首版仅 `docbase` 迁移到 v2；`internal/memory` 的查询、写入与存量向量继续使用 v1，不改变 `localvec` 既有 v1 接口的行为。`docbase` 按空间版本过滤，不按维度混算 v1/v2；提供绕过同哈希跳过逻辑的显式重建，保留历史引用所需的 `version_id` 与字符偏移定位。
  - **结构感知分块与 RRF 融合**：升级 `chunkContent`，保留 Markdown 标题路径上下文前缀并增加约 100 字符重叠；替换“原始词频硬加向量分”的失衡打分，改用 **RRF（倒数排名融合）** 融合关键词/BM25（可选 SQLite FTS5 初筛）、本地特征向量与可选 AI embedding。
  - **离线零出网与零计费默认策略**：只读角色工具与离线验收**默认仅使用本地召回（不调用远端 embedding/rerank，零网络、零计费）**；如允许远端模型增强，必须单独授权、明示外发数据范围（query 与候选正文片段）及失败退回本地策略。
  - **多库联合召回与只读无副作用**：支持一次查询 `site_key IN (currentSite, '_shared')` 并按 `market` / `fact_class` / `freshness != expired` 过滤；将 `recordRun` 写日志逻辑从只读搜索路径剥离（`OpenReadOnly` 或只读工具调用不触发写库）。
- 新增角色工具：
  - `search_knowledge`：按查询、市场、分类检索；固定查询范围 `site_key IN (currentSite, '_shared')`；返回分块、kb_id、来源 URL、新鲜度、快照 hash。
  - `get_knowledge`：按 kb_id 返回条目正文与结构化事实；**严禁直接按 ID 裸调现有 `docbase.Get`**，必须复用与 `search_knowledge` 完全一致的 `site_key IN (currentSite, '_shared')`、库权限与新鲜度（`expired` 拒引）校验。
- 检索范围固定为“共享库 + 当前站点库”，禁止跨站；共享库只读。
- **新鲜度与复核治理**：
  - 复核责任人为工作区 SEO/内容负责人人工核验，**禁止 AI 自动续期**。
  - 复核周期按 `fact_class` 分级：法规/合规类 90 天，品牌规格类 180 天，技术基线 180–365 天；到期前 14 天标为 `expiring_soon` 并返回警告。
  - `expired` 默认不可引用；确需引用时必须人工显式复核并记录原因。
  - 现有 7 条已过期法规不阻塞 T3 开发，入库即标记 `expired` 拒引；但在某市场首篇实发文章前，必须先人工核验该市场对应的过期条目。

### 3.8 商品与商品卡

- 站点级商品源，按优先级：
  1. WooCommerce REST 只读凭据：`/wp-json/wc/v3/products`，读取 ID、SKU、名称、链接、主图、属性、分类、状态、库存状态。
  2. 站点商品页解析：`og:image` 与 JSON-LD Product，作为无凭据兜底。
  3. 本地 `catalog-clean.json`：只作型号清单与兜底，不提供主图。
- 统一商品记录：`product_id`、`sku`、`name`、`permalink`、`status`、`stock_status`、`categories`、`brand`、`attributes`、`main_image {url, alt, width, height}`、`source`、`fetched_at`、`content_hash`。
- **源码占位符 + 渲染快照**：模型只在草稿中放占位符（如 `{{product-card:SKU:dual}}`）；预览、审核、发布前统一由代码展开为最终 HTML，并计算 `rendered_sha256` 连同商品 `content_hash` 写入 `article_products`。
- 卡片使用标准标签 + 自有 class + 内联样式，沿用技能 F1/F2 布局：主图、标题、规格标签、规范链接；不写价格、不加购、不伪造参数。T4/T7 使用本地 WordPress 测试实例（或高保真过滤规则集）完成保存、回读与 `wp_kses_post` 样式过滤验收；真实站点样式兼容性留到首篇经用户人工审批的业务草稿核对。
- 图片限制：法规禁止在线商品图的站点自动去图；主图必须来自站点媒体；alt、宽高、懒加载必填。
- 写作工具：`search_products`、`get_product`，只读、站点锁定、默认不返回价格。
- 发布前复查每个被引用商品：仍为发布状态、链接可用、实际使用的主图可访问，且 `content_hash` 未变。商品内容变更则退回 `needs_review`，重新渲染、审核并审批；来源不可用或商品失效则进入 `blocked`。未使用主图的目标不因缺图而阻断；不静默删卡或替换。
- 多站变体按各站商品源重新选品；目标站没有该商品时必须替换或明确报错。

### 3.9 写作与审核流水线

1. 选题：来自 GSC 查询、关键词库或内容缺口；必须带量化需求或真实展示量。
2. Brief：意图、文章类型、证据模式、来源账本、结构计划；调用 `search_knowledge` 与 `get_product`。
3. 草稿：生成 `body_html`，商品卡用占位符；Go 硬门校验。
4. 独立审核：使用独立模型调用与独立审核人标识，作者不得自审；审核结果绑定草稿哈希。
5. 修订：最多 4 轮；草稿变更即失效旧审核。
6. 发布清单：生成各目标所需 SEO 字段、slug、分类、图片与变体。
7. 审批与发布：人工审批后执行；默认草稿，正式发布需再次确认。
8. 回读：校验远端标题、状态、SEO 字段与公开 URL；记录链接。

### 3.10 发布通道

采用**渠道适配器注册表（Adapter Registry）+ 固定选项优先、自定义兜底**的设计：
- **内置固定选项（随版本逐个固化）**：每完成一个平台的适配，就固化为一个内置标准选项（首版内置 `WordPress`，后续按需逐个增加 `Shopify`、`Ghost` 等）。固定选项自带专属配置表单、字段映射、幂等对账与回读逻辑，用户只需填站点地址与凭据。
- **自定义渠道（`custom_http` 兜底）**：用于对接尚未内置的私有 CMS、自建后台或第三方平台，由用户自行填写接口参数与字段映射，复用同一套审批、审计与安全防线。
- 统一适配器接口：配置校验、连接测试、创建草稿、更新、发布、回读、可选清缓存。

WordPress 固定渠道（首版内置）：

- WordPress REST：`/wp-json/wp/v2/posts`，使用应用密码（Basic Auth）。不依赖外部站点 MCP，便于统一审批、对账与脱敏审计。
- 创建为 `draft`，保存 `remote_id` 后再发布；已有 `remote_id` 时走更新，不重复创建。
- Yoast 7 字段通过 `meta` 写入；T7 编码前先对 1 个真实目标站做只读探测，确认 Yoast REST meta 是否已暴露。未暴露时降级为“核心字段成功、Yoast 标记未写入”，并在结果与 UI 中显著提示需人工补填。
- 特色图通过媒体接口上传并设置 `featured_media`；正文图片引用站点媒体地址。已有远端媒体 ID 可直接纳入审批快照；需要新上传时，媒体上传单独审批并确认远端 ID，再生成文章写入的审批快照，避免执行时临时替换请求字段。
- 发布后回读文章与公开页面，校验标题、状态、slug、关键 SEO 字段。
- 清缓存为可选站点配置；不支持时在结果中标记“未清缓存”。
- **超时对账与幂等**：发送首次建稿请求前，先在本地持久化稳定的 `idempotency_key`，并在请求中写入可回读的创建标记（自定义 `meta` 或文首 HTML 注释 `<!-- go-seo-idempotency: <idempotency_key> -->`）。网络超时或进程崩溃后：
  - 已有 `remote_id` 时直接按 ID 回读确认。
  - 尚无 `remote_id` 时，**不以原 `slug` 精确筛选作为唯一入口**（避免漏掉 WP 自动加 `-2` 后缀的草稿），而是拉取近期草稿候选并按可回读的 `idempotency_key` 唯一确认归属；若站点剥离了标记、查不到、查出多条候选或无法唯一确认归属，一律保持 `unknown` 交人工处理，**严禁重新创建**。

自定义渠道（`custom_http`，兜底未内置平台）：

- 配置：URL、方法、请求头、结构化字段映射/body 模板、响应 ID/URL 提取路径、成功状态码。
- **SSRF 与注入防护**：
  - 仅允许 HTTPS；禁止跟随重定向。
  - 在 `DialContext` 解析出最终目标 IP 后校验，拒绝回环、链路本地、云元数据、RFC1918 私网（`10/8`、`172.16/12`、`192.168/16`）、IPv6 ULA（`fc00::/7`）与 CGNAT（`100.64/10`），防御 DNS Rebinding。
  - JSON body 必须通过结构化字段映射或 `encoding/json` 严格转义生成，禁止 `text/template` 裸拼接字符串，防止标题/正文中的引号与换行破坏 JSON 或触发模板注入。
  - 凭据全链路脱敏。
- 连接测试只做连通或最小只读请求，不发送正文。
- 正式发布必须审批；每次请求落审计摘要。
- **自动对账为显式渠道能力**：只有远端接受并可回读稳定幂等键、且配置了只读查询方式与唯一归属判据时，才启用自动对账。发送前持久化该键；超时或崩溃后先执行只读查询，不以写请求探测。未配置或无法确认时保持 `unknown`，仅提供人工对账入口，隐藏直接重试；人工确认已生效则登记远端结果，只有能确认未生效才允许发起新审批。对账请求同样执行本渠道的 HTTPS、目标校验、禁重定向和凭据脱敏规则。

审批：

- **不可变发布快照 + 原子领取持久化审批（不复用 2 分钟内存态 `toolApprovalBroker`）**：`toolApprovalBroker` 仅保留给 AI 对话中的即时工具调用；文章发布审批落 SQLite，绑定**不可变的完整发布请求快照**（`approved_payload_json` 与 `approved_payload_sha256`，涵盖目标、动作、渠道配置摘要、最终标题/slug/canonical/Yoast 7 字段/特色图/展开后正文），无 2 分钟超时、重启不丢失。
- 审批卡显示站点、渠道、动作、远端 ID、完整字段/变体差异摘要、硬门结果与未覆盖规则提示。
- 标题、slug、canonical、Yoast 字段、特色图、动作、渠道配置或商品数据任一变更，旧审批即失效。
- 发送前通过 SQLite 事务以目标、`status='approved'` 和预期 `approval_id` 原子领取一次，并取得同版本快照；并发执行者只能有一个成功，旧执行者不能领取重批后的版本。发送直接消费冻结的 `approved_payload_json`；模型不能自行批准；无持久授权。

### 3.11 多站差异化与批量

- 差异化可选：按目标站生成变体（标题、首段、slug、内链、分类、canonical），保存版本并保留原文。
- 不用 AI 时可直接复用基础文章，但仍需按目标站渲染、跑硬门，并按源码、渲染及审核规则哈希判断是否需重新独立审核。改用变体时同样执行这套校验，展示差异后再发起人工发布审批。
- **多站 canonical 默认策略**：
  - 经过实质性站点差异化的变体（不同市场法规/用语/商品）：**默认各站自指 canonical**。
  - 未差异化、直接复用同一基础文章发多站：**默认保留主站原文 canonical**（需选定主站）并在 UI 强提示重复内容风险，允许人工显式覆写为自指。
- 批量发布：每个目标独立状态与重试，单站失败不影响其他站；同站串行。

### 3.12 回读与链接回溯

- 发布成功必须保存 `remote_id`、`remote_url`、远端状态与发布时间。
- 链接作为后续关联键：SEO 评审、GSC 表现、内容回溯按远端 URL 关联。
- 回读失败不视为发布成功；写入可能已经生效但无法确认时保持 `unknown`，不显示为成功；只有明确未生效才进入 `failed`。

### 3.13 界面

- 复用现有“内容 / GEO”入口，升级为文章库，不新增一级菜单。
- 文章库：全部/当前站点切换、搜索、状态筛选、文章列表、编辑器、审核记录、差异化 diff、发布目标。
- 站点详情：发布渠道（按注册表列出“已内置固定选项 + 自定义渠道”下拉创建、启用开关、凭证表单、连接测试）、商品目录（同步时间、失效商品）。
- 发布选择器只列启用渠道；未配置时给出跳转配置入口。
- 商品卡选择器：搜索商品、选择卡片样式、插入占位符、预览。
- 发布进度：逐目标状态、远端链接、错误摘要；`draft_confirmed` 显示为远端草稿，`unknown` 只提供对账，不提供直接重试。
- **HTML 预览方案（已定稿）**：生成沙盒化临时 HTML 文件（写入用户 `0700` 缓存目录，内联基础排版 CSS 并强制注入 `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src https: data:; style-src 'unsafe-inline';">` 彻底禁用 JS），交系统默认浏览器打开，兼顾商品卡/表格审阅体验与纯 Go 无 cgo 构建约束。

### 3.14 安全与合规边界

- 本地优先；凭据 0600、只写不读、错误与日志脱敏。
- 所有工具站点锁定；跨站工具必须显式白名单。
- 正式发布必须人工审批；**所有开发、联调与验收测试严禁写入真实 WordPress 或外部平台**（全部在本地假服务、Dry-Run 与本地沙盒预览完成；对真实站点最多只做只读连通性/字段探测）。
- 共享知识库只读；单站知识严格隔离；过期知识默认拒引。
- 禁止执行技能脚本；禁止自动安装 WordPress 插件；禁止绕过市场红线与 YMYL 约束。
- 商品卡不伪造商品、规格、价格、实测与图片；缺数据就留空并提示。
- 一篇文章多站发布必须提示重复内容风险，并允许每站 canonical 与 slug 独立。

## 4. 任务拆分

依赖（区分 mock 先行开发与正式集成验收）：
- **可并行起步**：T0（运行时解耦与召回索引）与 T1（基础表结构）。
- **核心链路**：T0+T1 → T2、T3；T1 → T4；T0+T1+T2+T3+T4 → T5（T5 可先用商品只读 mock 并行开发，正式联调依赖 T4）。
- **界面与渠道**：T6 基础列表/编辑器依赖 T1+T4，可先行验收；T7 渠道依赖 T5 与审批仓储契约，可用本地服务独立验收，不依赖 T6 完成。T5 与 T7 就绪后，再做 T6 审核记录、审批面板和 T7 发布链路的联合验收。T7 → T8、T9、T10；全部 → T11。

### T0 AI 核心运行时与知识召回底座升级

交付：从 `internal/ui/role_tools.go` 抽离无状态独立包 `internal/airuntime`（统一工具注册表、四级预算——整次任务截止/单次模型超时/工具调用配额/最终回答收尾预算、分级上下文压缩保护受保护技能与知识消息、`seoteam`/`ai_chat`/文章流水线共用）；升级 `docbase` 召回底座（版本化特征空间 `local-feature-v2` 与显式索引重建路径并保留历史引用定位、Markdown 标题前缀 + 100 字符重叠分块、RRF 融合与 `localvec` 英文 3-gram、剥离只读查询的 `recordRun` 写副作用、只读工具与离线验收默认仅用本地召回不发起远端 embedding/rerank）。

验收：`ai_chat` 与 `seoteam` 通过 `airuntime` 正常运行且测试全绿；工具达到配额后仍能产出最终回答；受保护技能/知识本身超预算时明确停机报错、不悄悄裁掉规则；`OpenReadOnly` 只读搜索零写库操作；用假提供方验证未授权时远端 embedding/rerank 调用次数严格为 `0`；用升级前的旧 SQLite 库验证 docbase 索引重建、历史引用及记忆库继续使用 v1。

### T1 数据模型与本地存储

交付：`skill_snapshots`、`article_skill_reads`、`article_runs`、`article_run_stages`、`site_policies`、`articles`、`article_reviews`、`article_variants`、`publish_channels`、`publish_targets`（含 `approval_id`、不可变请求快照、领取标记及 `idempotency_key`）、`publish_attempts`、`article_products` 与迁移；将新表同步登记至 `localdb.localTables` 并保持 `OpenReadOnly` 兼容；仓储层（含按审批版本及按运行阶段领取的原子事务）；`SecretStore` 接口与本机 0600 `secrets.json` 实现；站点键规范化（禁止外部站点映射为 `_shared`）。

验收：一篇文章可挂多个站点目标；基文修改将 `approved` 变体标为 `stale`；同一审批并发领取仅一者成功，撤销并重批后旧 `approval_id` 领取失败；站点断开不影响文章；只读池与写池并发无误；重启后状态、运行断点与持久化审批一致；凭据不出现在数据库与日志；`go test -race` 通过。

### T2 技能接入增强

交付：`use_skill` 支持可选子路径与节锚点读取所选技能的 `references/` 与 `assets/` 文本，单次上限提至 24KB（带总预算与 UTF-8 安全截断；对 101KB 的 `avoid-ai-writing` 明确只按节锚点提取 `Workspace Integration Rule` 与核心清单）；技能包基线写 `skill_snapshots`，每次实际读取清单与注入范围写 `article_skill_reads`；Go 原生加载 `content-auditor/references/market-redlines/*.json` 与 `ymyl-scope.json`（使用纯 Go 无 cgo 的回溯正则引擎如 `regexp2` 兼容 PCRE 前瞻/后瞻断言）；大小、类型、路径防护；技能变更漂移提示。

验收：模型能完整读取 `content-writer`（13.8KB）及 Lean v3 关键参考；同一技能包两次读取不同参考文件可由 `article_skill_reads` 精确区分还原；上游 JSON 红线规则可被 Go 原生编译并按 `site_policies.industry_scope`/`market_code` 准确触发与跳过；越界、脚本、二进制被拒绝；本地技能文件被修改后，旧文章仍可复现原注入上下文。

### T3 知识库入库与检索

交付：在 `docbase` 中以保留键 `_shared` + `kb-shared-tier1` 导入 Tier 1；站点三件套导入单站库；元数据迁移（含旧库未归类/未填新鲜度资料的安全降级规则）、TTL、新鲜度与 `OpenReadOnly` 列探针更新；`(currentSite + _shared)` 联合检索与过滤；`search_knowledge`、`get_knowledge` 工具（`get_knowledge` 复用与 `search_knowledge` 相同的站点、库和新鲜度权限，不裸调 `docbase.Get`）；过期拒引；`_shared` 只读拦截。

验收：检索结果带来源、kb_id、新鲜度；升级前旧库回归通过且未归类旧资料不会误放行；`get_knowledge` 跨站或读过期条目被拒绝；非导入器写入 `_shared` 被拒绝；外部站点不可映射为 `_shared`；导入可重复执行且幂等。

### T4 商品源与商品卡

交付：Woo REST 只读适配器、商品页兜底、catalog 兜底；统一商品记录；商品工具；代码渲染的 F1/F2 卡片；占位符展开与 `rendered_sha256` / `product_content_hash` 快照；发布前复查；本地 WordPress 测试实例（或高保真过滤规则集）`wp_kses_post` 样式过滤验收。

验收：真实格式商品可渲染主图与规格；缺图/禁图市场正确降级；无价格；编造 SKU 被拒；商品变更触发阻塞并提示重渲染；多站商品重映射；本地假服务与样式过滤测试通过。

### T5 写作与审核流水线

交付：基于 `article_runs` / `article_run_stages` 的分阶段持久化与重启恢复；选题、brief、草稿（含 M3 布局组件与 `IMAGE_SLOT` 占位协议）、独立审核、发布清单；`rendered_sha256` 哈希绑定；审核人独立性；分层确定性 Go 硬门校验（P0 阻断 + Warning 提示），直接消费 `market-redlines/*.json` 并支持独立审核员 `redline_overrides` 误报覆写，同时覆盖基础文章与站点变体。

验收：在 Brief、草稿、审核之间中断并重启，已提交阶段不重复执行，修订计数不重置；两个恢复入口并发只领取一次；付费调用进行中或返回后、提交前崩溃，恢复为 `unknown` 并暂停，未获新授权时远端请求次数不增加；作者不能自审，草稿或商品变更使旧审核与旧审批失效；直接复用带商品图的基础文发往禁图站时，按目标站去图、重跑硬门并重新独立审核，未通过不得生成审批快照；非电子烟站跳过 `scope: "vape"` 红线，合法监管引用可经 `redline_overrides` 放行，未覆盖规则在审核记录中可见。

### T6 文章库界面

交付：文章列表、过滤器、编辑器、商品选择器、`IMAGE_SLOT` 待补图槽位面板（支持人工上传替换）、审核记录（含 `redline_overrides` 展示）、diff、发布目标、不可变发布快照审批面板、沙盒化临时 HTML 文件（强制 CSP 禁 JS）系统浏览器预览。

验收：列表与编辑器可在 T1+T4 后先行验证；审核记录与审批面板在 T5+T7 联调后完成整体验收；全部/当前站过滤正确；状态机（含变体 `stale`）可测；预览文件落 0700 缓存目录且禁 JS；空态与错误态完整；UI Tester 用例通过。

### T7 WordPress 渠道

交付：编码前单站只读接口探测（确认连通性与 Yoast REST `meta` 能力）；REST 适配器、应用密码、草稿→发布、更新幂等、Yoast 字段（含降级显著提示）、特色图、回读、发送前持久化 `idempotency_key` 与非原 slug 唯一入口的对账机制、不可变快照审批原子领取与发送。

验收：假 WP 服务与本地 WP 实例覆盖建稿、更新及正式发布；草稿确认后保存远端 ID、不会显示为已发布；正式发布须新审批；只改 canonical/slug、撤销再批准均使旧执行者不能领取；两个并发执行者仅一者发送；领取后崩溃、远端已建稿但未保存 ID 均只对账、不重发；能认回带 `-2` 的草稿；标记丢失、多条候选或回读不明时保持 `unknown` 且禁止重建；错误脱敏、同站串行。

### T8 自定义渠道（`custom_http` 兜底）

交付：URL、方法、头、结构化字段映射/安全 JSON 模板、响应提取；HTTPS/禁重定向/`DialContext` 级私网与元数据 IP 拦截（覆盖 RFC1918/IPv6 ULA/CGNAT/防 DNS Rebinding）；凭证脱敏；测试模式；按审批版本原子领取；可选的幂等键映射与只读对账配置，未配置时只提供人工对账。

验收：SSRF、重定向、JSON/模板注入、凭据脱敏及审批门测试；假服务写入成功但响应丢失时，支持对账的渠道只读认回原记录，不支持的渠道保持 `unknown` 且界面无直接重试；两条路径均不发送第二次创建。

### T9 差异化与批量发布

交付：每站变体生成、版本、diff、目标站硬门校验、不可变快照审批；差异化自指 / 未差异化指主站的默认 canonical 策略；批量目标状态；独立重试；重复内容强提示。

验收：原文不被覆盖；基文编辑后变体标 `stale`；旧版本可回看；单站失败不连带；同站串行；多站链接分别回填。

### T10 回读与链接回溯

交付：远端链接回填、状态核对、与 SEO 评审的关联入口。

验收：回读无法判定写入结果时保持 `unknown`，不显示成功、不开放直接重试；确认公开后链接可用于后续查询；重复执行不产生重复文章。

### T11 端到端验收

交付：全链路本地离线端到端验收（高保真本地假 WordPress / 本地 WP 测试实例 / 假 WooCommerce / 假通用 HTTP 服务 + Dry-Run 导出 + 沙盒 HTML 浏览器预览）、操作文档、未覆盖规则清单。

验收：`go test ./... -race`、`go vet`、`gofmt` 通过；**测试与验收全程不向真实 WordPress 或外部平台写入任何文章/草稿**（仅可选做只读连通性/能力探测）；真实业务文章发布完全由用户后续手动审批触发；无凭据泄露。

## 5. 总体验收标准

1. 本地文章库可独立于 Google 授权使用；重新授权不丢文章与渠道。
2. 技能（包基线 + 读取清单）、知识、商品三类来源均有版本或内容快照，发布结果可追溯且可复现。
3. 所有写操作与付费调用（含远端 embedding/rerank 增强）均经人工授权或审批（文章发布走不可变完整请求快照 + 原子单次领取）；**测试与验收全程离线，绝不向真实 WP 或外部平台写入测试文章，未授权时远端模型调用为零**。
4. 商品卡、知识引用、链接均来自真实数据，缺数据或数据变更时明确报错而非编造或静默替换。
5. 多站发布逐目标可审计。支持自动对账的渠道以稳定标记确认归属；不支持的渠道仅人工对账。无法确认时保持 `unknown`，禁止直接重试或重建。
6. 测试覆盖站点隔离、旧库索引升级、断点续跑恢复、只读池兼容、凭据脱敏、SSRF、UTF-8、并发领取、幂等与失败恢复。

## 6. 风险

1. Lean Schema v3 校验脚本约 2638 行，首版只能覆盖高频硬门；审核深度依赖模型与人工，需在验收中列明未覆盖项。
2. 技能仍在频繁更新；已通过 `skill_snapshots` + `article_skill_reads` 保证历史可复现，但需监控规则漂移。
3. 7 条法规知识已过期；不阻塞 T3 开发，但在对应市场首篇实发文章前必须完成人工核验。
4. WooCommerce 只读凭据、Yoast REST 字段、WordPress `wp_kses_post` 样式过滤均依赖站点实际配置，需在 T4/T7 用本地 WP 测试实例与只读探测验证，并在后续首篇真实业务草稿发布时人工核对样式。
5. 同文多站存在重复内容与 canonical 风险；产品与市场规则可能互相冲突。
6. GSC 站点键可能改名或换协议；渠道绑定需要迁移策略。

## 7. 关键架构决策（经两轮独立源码评审修订）

1. **文章模型**：采用工作区级 + 多对多站点变体，不采用纯副本；基础文章编辑后，已审批变体自动标记 `stale`，绝不静默覆盖。
2. **WordPress 接入与 Yoast**：首版走原生 REST + 应用密码，不依赖站点 MCP；T7 前仅做只读探测确认 Yoast REST `meta` 暴露情况，未暴露时降级并在 UI 显著提示。
3. **商品卡渲染**：代码渲染 + 占位符；通过不可变发布请求快照与 `article_products.product_content_hash` 绑定审批，本地 WP 测试实例验证 `wp_kses_post` 样式兼容性。
4. **首版确定性硬门**：高风险项作为 P0 阻断，基础文章和每个目标站最终正文（无论有无变体）均须通过对应硬门；审核内容或适用规则不一致须重新独立审核；段落长度/连续段落数为 Warning。
5. **共享知识库与旧库升级**：采用 `_shared` + `kb-shared-tier1`；`local-feature-v2` 只在 `docbase` 启用，记忆库留在 v1；保留历史引用并验证旧库重建；`get_knowledge` 与 `search_knowledge` 共用隔离与新鲜度规则。
6. **凭据存储**：抽 `SecretStore` 接口，首版用本机 `localcfg` 独立 `0600` 文件 `secrets.json`，保持纯 Go 无 cgo 构建，为系统钥匙串留出扩展位。
7. **发布审批与超时对账**：按 `approval_id` 单次领取不可变快照，远端草稿确认后须新审批才能正式发布。遗留 `publishing` 只做对账；WordPress 按稳定标记认回创建结果，不依赖原 slug；`custom_http` 无自动对账能力时转人工，未确认前不重发。
8. **同文多站 canonical**：实质性差异化变体默认各站自指；未差异化复用默认指向主站原文并强提示重复内容风险，允许人工覆写。
9. **7 条过期知识复核**：责任人为工作区 SEO/内容负责人人工核验（禁 AI 自动续期）；周期按 `fact_class` 分级（法规 90 天、品牌规格 180 天、技术基线 180–365 天，提前 14 天告警）；不阻塞 T3 开发，但阻塞对应市场首篇实发。
10. **HTML 预览方案**：生成沙盒化临时 HTML 文件（0700 缓存目录 + 严格 CSP 禁 JS）交系统默认浏览器打开，兼顾审核体验与纯 Go 无 cgo 安全边界。

## 8. 评审与验收清单

### 8.1 设计契约已核对（v6 修订完成）

- [x] AI 运行时解耦（`internal/airuntime`）、四级预算与受保护内容超预算停机策略已明确
- [x] 数据模型支持多站发布、变体 `stale`、`article_runs`/`article_run_stages` 断点续跑与 `localTables` 只读池约束
- [x] 技能包基线（`skill_snapshots`）与单次读取清单（`article_skill_reads`）已分离，101KB `avoid-ai-writing` 已明确按节提取
- [x] 知识库已明确版本化索引（`local-feature-v2`）、旧库重建、`get_knowledge` 权限对齐与只读工具默认离线零出网策略
- [x] 发布审批已改为绑定不可变完整请求快照 + 事务原子单次领取
- [x] WordPress 超时对账已改为持久化 `idempotency_key` + 非原 slug 唯一入口 + 无法确认保持 `unknown` 禁重建
- [x] 通用 HTTP SSRF（`DialContext` 私网/ULA/CGNAT）与安全 JSON 映射边界已明确
- [x] 验收口径已统一为全程离线闭环，严禁向真实 WP 或外部平台写入测试文章

### 8.2 实现与验收（2026-12-09 离线全仓验收通过）

- [x] T0 运行时解耦、预算、压缩、docbase v2 索引重建、记忆库 v1 回归与未授权零远端调用测试通过
- [x] T1 新表迁移、只读池兼容、同一审批并发仅一领及重批后旧执行者领取失败测试通过
- [x] T2 `use_skill` 子路径/节锚点读取、`article_skill_reads` 还原与 `regexp2` 加载上游 JSON 红线测试通过
- [x] T3 共享库导入、旧库未归类资料回归与 `get_knowledge` 跨站/过期拦截测试通过
- [x] T4 商品源适配、占位符展开、变更阻断与禁图市场降级测试通过（真实 WP 站点 `wp_kses_post` 样式留待首篇人工审批业务草稿核对）
- [x] T5 阶段续跑、并发领取、付费结果不明不重发、直接复用基础文时的目标站硬门与复审测试通过
- [x] T6 文章库 UI（含 `IMAGE_SLOT` 待补图面板、固定选项+自定义渠道注册表、沙盒 HTML 预览）与 204 项 UI 竞态测试通过
- [x] T7 草稿确认与正式发布分离、改 canonical 审批失效、重批拒绝旧领取、崩溃只对账及 `-2` slug 归属测试通过
- [x] T8 自定义渠道 SSRF（私网/元数据/ULA/CGNAT）、禁重定向、结构化 JSON 映射与凭据脱敏测试通过
- [x] T9–T11 多站批量串行/失败隔离、回读失败保持 `unknown`、链接反查、全仓 `go vet ./...`、`gofmt` 与 `go test ./... -race` 通过（全程离线，未向真实平台写入）
