# fuck-competitors 技术分析

> 调研对象：[tod-zhang/fuck-competitors](https://github.com/tod-zhang/fuck-competitors)
> GitHub 元数据（2026-11-29 通过 `api.github.com/repos/...` 核实）：25 stars / 6 forks / 0 open issues，语言 Python，MIT，创建 2026-06-10，最近 push 2026-10-17，未归档。活跃时间约 4 个月，属于小而新的项目。
> 调研方式：`curl -L https://codeload.github.com/tod-zhang/fuck-competitors/tar.gz/refs/heads/main` 下载源码到 `/tmp/gsc-research/fc`（64 个文件，1.4 MB）后逐文件阅读。本文所有路径均相对于该源码根目录。
> 说明：该项目**不是 GSC 数据分析器**，而是竞品 sitemap 变更监控 + 内容选题工具；作者另有姊妹项目 Fuck SEO 做 GSC 分析。收录它是因为它的「变更日志 + Feed 分诊 + AI 增强 + MCP 暴露」模式对 go_seo 的报告产品设计有直接参考价值。

---

## 1. 产品定位

一句话定位（README 原文）：「盯住对手新发的内容，找到你下一篇该写什么。」用户填入竞品的 `sitemap.xml`，工具每月巡检一次，把新发布页面排进一个类似收件箱的「内容 Feed」；对每条新文章给出：自己博客里最相似的 3 篇、是否值得写的 AI 写作思路、按需拉取的关键词数据；再叠加每个竞品的 30 天内容策略解读。姊妹项目 Fuck SEO（fuckseo.io）才是自托管 GSC 分析工具，两者共享作者和 UI 语言（中文界面），但**代码仓库独立、无数据互通**。

目标用户是独立站长 / 内容型 SEO，典型节奏是「每月打开 Feed 分诊一次」，不是日频看板。这个定位决定了它的架构选择：低频定时任务、无登录、单 worker、单 SQLite 文件，一切从简。

## 2. 功能矩阵

| 功能 | 实现位置 | 关键说明 |
| --- | --- | --- |
| 多站点（"我的站点"） | `app/models.py` 的 `Site`；`app/web.py:210` | 每站点独立竞品、博客 sitemap、Feed、DataForSEO 国家/语言；首页是站点卡片墙 |
| 竞品 sitemap 巡检 | `app/monitor/sitemap.py`、`app/service.py` | sitemapindex 递归展开、gzip、按 URL 对比新增/删除/疑似修改；每月一次（默认 720 h） |
| 内容 Feed | `app/feed.py:78 ingest()`、`app/feed_web.py:76 /list` | 新文章列表，状态 `new / saved / declined`，可写笔记；首次巡检用近 30 天 `lastmod` 种子填充 |
| 相似文章 | `app/feed.py:181 _match()` | 标题 + 正文开头约 6000 字做 embedding，余弦相似度，只与**同站点**自己的博客文章比，取 Top 3；≥0.8 视为已写过，<0.6 触发写作思路 |
| AI 写作思路 | `app/feed.py:268 needs_idea()` / `285 make_ideas()` | 相似度低于 0.6 的未处理条目，每条一次 LLM 调用，输出 `{title, angle, keyword}` JSON；单次巡检上限 `feed_idea_batch=60` |
| 关键词数据 | `app/feed.py:363 fetch_keywords()` | 用户点击时按需调用 DataForSEO：该 URL 已排名词 + LLM 生成 3 个种子词 + related_keywords；结果整体 JSON 存 `FeedItem.keywords` |
| 竞品策略趋势 | `app/feed.py:436 summarize_strategy()` | 30 天内最多 150 篇文章喂给 LLM，输出 `{strategy, themes, ideas}`；7 天或文章数变化视为陈旧（`STALE_DAYS=7`） |
| 推荐竞品 | `app/feed.py:463 suggest_competitors()` | DataForSEO `competitors_domain`；过滤自身域名和 18 个巨头域名（`GIANTS`，如 youtube.com / reddit.com / amazon.com），结果缓存 |
| MCP 服务 | `app/mcp_server.py` | 8 个只读工具：`list_sites`、`get_feed`、`get_trends`、`list_competitors`、`get_changes`、`get_diff`、`get_page_history`、`summarize_window`；HTTP 挂在 `/mcp`，也支持 stdio |
| 演示模式 | `app/demo.py`、`app/main.py` | `FC_DEMO_MODE=true`：每天 00:05 用假数据重置数据库，所有非 GET 请求 403（MCP 例外），**会清空真实数据** |

## 3. 技术栈与运行形态

- **Python 3.12 + FastAPI**，`uvicorn app.main:app --port 9527`，**必须单 worker**：APScheduler 在进程内跑，多 worker 会重复巡检（`app/scheduler.py` 文件注释、`Dockerfile` CMD 的 `--workers 1`）。
- **SQLModel 0.0.38**（固定版本：0.0.48+ 拒绝项目使用的 naive UTC datetime）；SQLite 单文件 `./data/app.db`。
- **Jinja2 服务端渲染 + 原生 JS/CSS**（`app/templates/`、`app/static/`），没有前端构建步骤，模板热挂载进容器（compose 中 `./app:/srv/app`）。
- 依赖极少：`fastapi, uvicorn[standard], sqlmodel, httpx, jinja2, python-multipart, apscheduler, pydantic-settings, defusedxml, selectolax<1, mcp<2, anthropic>=1.13,<2`。
- 配置全部是 `FC_` 前缀环境变量（`pydantic-settings`），UI 里填的 key 存数据库且优先于 `.env`（`app/integrations.py: cfg()`）。部署：`docker compose up -d` 或 `make up`（固定项目名 + `DOCKER_BUILDKIT=0`，兼容中文路径），数据库是**目录 bind mount** 而非 named volume，`down -v` 不会删数据。
- CI（`.github/workflows/ci.yml`）跑 8 个无网络的测试脚本 + 一个本地 HTTP 端到端脚本，Python 3.12。

## 4. 数据模型（`app/models.py`，9 张表）

| 表 | 关键字段 | 设计要点 |
| --- | --- | --- |
| `Site` | id, name, domain, blog_sitemap, location_code, language_code | 多站点根实体；国家/语言是 DataForSEO 市场参数 |
| `Competitor` | site_id, name, sitemap_url, color, check_interval_hours(=720), favicon_url, status(ok/error), last_checked_at | 巡检间隔统一由配置写入，不允许逐竞品设置；`detailed_on` 字段已废弃 |
| `Page` | competitor_id, url(index), status(active/removed), lastmod, latest_content_hash, etag, last_modified, first_seen_at, last_seen_at | **etag / last_modified 用于条件 GET**；`is_pinned` 已废弃 |
| `Change` | competitor_id, page_id, type(added/removed/modified/suspected), detail(JSON), detected_at(index), is_read | 变更日志是全系统的事件源，`get_changes/get_diff` MCP 工具直接读它 |
| `Snapshot` | page_id, content_hash, title, content_text | 历史内容快照，**已不再写入**，仅作为 Feed 抓正文失败时的兜底读取 |
| `FeedItem` | competitor_id, page_id(unique), title, excerpt, description, image, read_minutes, source(new/lastmod), status(new/saved/declined), note, embedding(JSON), embed_model, matches(JSON), keywords(JSON), idea(JSON), fetched | 一张宽表承载 Feed + AI 产物；`unique(page_id)` 防重复入库；`embed_model` 形如 `qwen/qwen3-embedding-8b@6000`，模型/截取长度变化会自动重算 |
| `MyPost` | site_id, url(unique), title, embedding, embed_model, synced_at | 自己博客的文章向量 |
| `StrategySummary` | competitor_id, days(=30), article_count, text(JSON) | 趋势解读缓存；用 `article_count` 判断是否陈旧 |
| `AppSetting` | key(PK), value | UI 填写的 API key / 站点级状态文本，key 形如 `suggestions_cache:{site_id}` |

数据库层（`app/db.py`）有三个值得注意的工程细节：启动时 `PRAGMA journal_mode=WAL` + `busy_timeout=30000` + `synchronous=NORMAL`，解决后台线程写入与 Web 请求写入的锁冲突；`_migrate()` 用 `ALTER TABLE ... ADD COLUMN` 的 try/except 做最简迁移（6 个增量字段）；巡检批量提交 `write_batch=200`，避免首次基线入库时长时间持有写锁。

## 5. GSC / 第三方 API 接入方式

**本项目不接 GSC API**。所有外部调用集中在 `app/integrations.py`，通过 httpx 直接打 REST：

- **DataForSEO Labs**（`https://api.dataforseo.com/v3/dataforseo_labs/google/{endpoint}/live`，HTTP Basic 账号密码，超时 60 s）：`competitors_domain`（推荐竞品，limit 30）、`ranked_keywords`（某 URL 排名词，按搜索量降序）、`related_keywords`（一次调用同时返回种子词数据 + 15 个相关词）；任务 `status_code != 20000` 视为失败。连接测试打 `/v3/appendix/user_data` 并返回账户余额。
- **Embeddings**：任意 OpenAI 兼容 `/embeddings`，默认 OpenRouter + `qwen/qwen3-embedding-8b`，每批 32 条、超时 90 s；可选 `provider.order` 路由，若接口拒绝 `provider` 字段则去掉后重试一次。相似度用纯 Python `cosine()`（无 numpy）。
- **Chat**：OpenAI 兼容 `/chat/completions`（默认 DeepSeek `deepseek-chat`，temperature 0.3，超时 120 s）或 Anthropic Messages API（默认 `claude-opus-5-5`，`max_tokens=16000`，启用 `server-side-fallback-2026-07-01` beta 的服务端回退，遇 `stop_reason=refusal` 抛错）。空内容会被识别为推理模型耗尽预算并提示换非推理模型。
- 每个客户端都有 `*_ready()` 检查；缺 key 抛 `NotConfigured`，UI 显示「去设置里填」而不是报错。设置页每个服务都有「测试连接」按钮（`test_service()`），一次廉价调用验证可用性。

## 6. 缓存与配额策略

这是该项目对 go_seo 最有参考价值的部分之一——**分层缓存 + 按需付费调用**：

1. **抓取礼貌性**（`app/monitor/fetch.py`）：模块级字典 + 线程锁维护 robots 缓存、每 host 下次可请求时间、每 host 冷却截止时间；同一域名最小间隔 `crawl_delay_seconds=1.0`（robots `Crawl-delay` 可覆盖）；429/403 触发 `block_cooldown_seconds=900` 冷却（有 `Retry-After` 则用其值）；所有请求带统一 User-Agent；sitemap 单次最多 `max_sitemap_urls=50000` 个 URL。
2. **条件 GET**：`Page.etag/last_modified` 作为 `If-None-Match / If-Modified-Since` 回传，304 直接跳过正文重抓。
3. **付费 API 按需触发**：DataForSEO 关键词只在用户点按钮时拉取并存 JSON，不随巡检批量消耗；竞品推荐结果用 `AppSetting` 缓存。
4. **AI 批处理上限**：正文补全每次 30 条（`feed_enrich_batch`），写作思路每次 60 条（`feed_idea_batch`），策略解读最多 150 行、2500 tokens；嵌入 32 条一批。
5. **幂等与基线**：第一次巡检只建基线、不写「新增」变更（`is_baseline`），避免几万条噪音；种子 Feed 有反常检测——若某站超过 30 篇且过半文章 `lastmod` 都是「最近」，判定该站时间戳不可信，完全不从 `lastmod` 种子（`feed.py:113`）。

## 7. UI 页面与交互

- `/`：无 `?site=` 时是站点卡片墙（每卡显示竞品数、本周新文章、new/saved 计数）；带 `?site=N` 时是该站点的竞品列表（每行显示追踪页面数、本周文章数、favicon）。
- `/list`：内容 Feed 主界面（分组、保存/忽略、笔记、展开相似文章、按需拉关键词）。
- `/suggestions`、`/trends`、`/config`、`/settings`：推荐竞品、趋势解读、API Key 设置与连接测试。
- 表单端点：`/competitors`、`/competitors/{id}/check|update|delete`、`/sites`、`/item/{id}/status|note|matches|keywords`、`/refresh`、`/sync-my-blog`、`/strategy/{id}`、`/trends/generate`。
- 全部是 Jinja2 `templates/partials/*.html` 分片 + HTMX 风格的局部刷新（`app/static/app.js` 原生 JS 发起 fetch 后替换片段），无 SPA 构建链。
- 安全：sitemap 是不可信输入，用 `defusedxml` 防 XXE / 实体炸弹（`tests/test_security.py` 回归）；**Web UI 无登录**，公网部署需反向代理加认证；MCP 另有 Bearer 令牌（`FC_MCP_TOKEN`，设置里可生成）。

## 8. 测试与成熟度

`tests/` 下 9 个脚本，均为可直接运行的 Python 脚本（不用 pytest，CI 逐个 `python tests/test_*.py`）：`test_basic.py`（sitemap 解析/diff）、`test_security.py`（XXE）、`test_concurrency.py`（WAL + busy_timeout）、`test_batched_write.py`（批量提交）、`test_fetch.py`（robots、429/403 冷却、304、同 host 间隔）、`test_feed.py`（ingest、embedding 匹配、站点隔离、推荐过滤、LLM 解析、Claude provider）、`test_mcp.py`（空库工具 + Bearer 鉴权）、`test_demo.py`、`tests/e2e_local.py`（起本地 HTTP 服务 → 抓取 → diff → 入库全链路）。测试针对具体故障模式（锁冲突、重复入库、实体攻击），质量在 25-star 项目中属于上乘。成熟度：功能完整、有在线演示站、有中文帮助中心和 Makefile，但项目仅 4 个月大、单人维护、无 release 版本号（依赖直接写 latest），不能视为长期稳定基础设施。

---

## 9. 对 go_seo 的借鉴分析

### 9.1 值得借鉴（具体模块 / 报告 / UI 模式）

1. **「变更事件表」作为一等公民**（`Change` 表）：go_seo 现有 30+ 报告多为「每次查询即时计算」的横切面，缺少跨周期的事件流。可以引入 `change_log(report_type, ref_id, kind, detected_at, detail JSON)`，供「异动报告」「新页面/掉出 Top 10」「排名波动」复用；`get_changes/get_diff/get_page_history` 这类工具也能直接建在事件流上。
2. **基线静默策略**：首次接入数据源时不产生「新增」噪音，只建基线；种子数据用时间窗口且有「时间戳不可信」的兜底判定。go_seo 接入新 GSC 属性或新数据源时同样应避免首屏灌满伪异动。
3. **按需付费调用 + 结果 JSON 落库**（`fetch_keywords`）：用户点按钮才打 DataForSEO/LLM，结果整体序列化到行内字段并带 `fetched_at`。go_seo 可以把昂贵的第三方富化（AI 解读、SERP 快照、竞价难度）设计成「报告行上的按需富化」，而不是后台定时全量跑。
4. **配置分层**：UI 填写的 key 存 SQLite 且覆盖环境变量，每项带「测试连接」并显示余额 / 向量维度。go_seo 若做多 provider（LLM / 搜索 API），这套 `AppSetting` + `cfg()` + `test_service()` 模式可原样移植到 Go。
5. **缓存键带模型/算法指纹**：`embed_model = "{model}@{EXCERPT_CHARS}"` 一变就自动重算。go_seo 的 AI 报告缓存也应把 prompt 版本、模型名、参数一起算进 cache key，避免模型升级后仍展示旧结论。
6. **fetch 礼貌层**：单 host 节流 + robots + 429/403 冷却 + 条件 GET，是一个独立的、可单测的模块（`app/monitor/fetch.py` 127 行）。go_seo 抓取 sitemap / 页面 / SERP 时值得照此封装一个 `internal/fetch/polite.go`。
7. **UI 分片 + URL 状态**：`?site=` 决定当前站点，所有 JS fetch 自动带上；无前端构建。与 go_seo「Go + 内置 UI」的形态高度一致，可直接借鉴其「卡片墙 → 站点详情 → 条目分诊」三级导航和部分局部刷新做法。
8. **MCP 只读工具面**：把已有报告能力以 8 个只读工具暴露给 AI 客户端，描述符中文、参数少而明确。go_seo 有 30+ 报告，挑 8-10 个高频报告做 MCP 工具是成本很低的能力放大。

### 9.2 不适合借鉴（及原因）

1. **不接 GSC，数据源不重叠**：它的核心信号来自 sitemap diff + DataForSEO + LLM，而 go_seo 的核心资产是 GSC Search Analytics 的 query/page/country 维度数据。它 9 张表里没有一张存 GSC 指标，不能当作数据模型蓝本。
2. **进程内 APScheduler + 单 worker**：与 Go 的并发模型不匹配，且是明确的扩展性瓶颈（多实例即重复巡检）。go_seo 若需要定时同步，应使用带租约/唯一约束的任务表或独立 worker，而不是 `time.Ticker` 直接嵌在 HTTP 进程里（可参考 `gsc-hub` 的 `backlink_jobs` 唯一索引做法）。
3. **`ALTER TABLE try/except` 式迁移**：靠吞异常判断列是否存在，遇到真正的 SQL 错误也会静默通过。go_seo 已有 `migrations/` 目录，应继续用显式、有序、可测试的迁移。
4. **宽表 JSON 字段**：`FeedItem` 一个表塞了 embedding（可能上千维）、matches、keywords、idea 四份 JSON。SQLite 里大 JSON 会拖慢列表查询；go_seo 报告多，宜拆「摘要列 + 详情表」，列表页只查摘要（gsc-hub 的 portfolio snapshot 也采用「紧凑副本」思路）。
5. **无认证 Web UI + 演示模式会清空数据库**：`FC_DEMO_MODE` 直接 reseed 整个库，误开即丢数据；这适合演示站，不适合 go_seo 这类可能承载真实客户数据的工具。若要演示模式，应改用独立数据库文件。
6. **向量相似度纯 Python 计算**：`cosine()` 逐条 in-memory 算，站点文章上千时没问题，但不适合 go_seo 未来可能的大规模语料；Go 侧若做相似文章应走 SQLite 的向量扩展或批量矩阵计算。
7. **每月一次的巡检节奏**：由内容选题场景决定，SEO 排名分析需要日级粒度；不要把它的低频假设带进 go_seo 的调度设计。

### 9.3 一句话结论

把 fuck-competitors 当作「**事件流 + 按需富化 + 分片 UI + 只读 MCP**」的模式参考，而不是数据模型或 GSC 能力参考；它的抓取礼貌层和基线静默逻辑是可以逐行移植到 Go 的成熟小模块。
