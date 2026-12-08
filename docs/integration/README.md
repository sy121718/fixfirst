# 以 go_seo 为主体的竞品吸收总纲

> 日期：2026-11-29。原则：**go_seo 是主体，竞品是素材库**。不照搬、不重写、不稀释既有契约；每个吸收项都必须落到 go_seo 已有的模块、命令、报告或 UI 上。

## 1. 本轮产出

| 文档 | 内容 |
|---|---|
| [00-go-seo-baseline.md](00-go-seo-baseline.md) | go_seo 全量现状基线（基于代码，不是文档宣称） |
| [01-fuckseo-mapping.md](01-fuckseo-mapping.md) | fuckseo.io 逐功能原子项映射 |
| [02-gsc-projects-mapping.md](02-gsc-projects-mapping.md) | 5 个 GSC 数据类竞品逐项映射 |
| [03-audit-geo-mapping.md](03-audit-geo-mapping.md) | open-seo + 3 个审计/GEO 类竞品逐项映射 |
| [04-theme-mapping.md](04-theme-mapping.md) | Neo-Brutalism 主题逐项改造清单 |

上游素材：[../competitive/synthesis.md](../competitive/synthesis.md)（横向对比）、[../design/fuckseo-theme-spec.md](../design/fuckseo-theme-spec.md)（主题规范）。

## 2. 主体边界（不可动摇）

来自 `docs/01-product-spec.md` 与 README 的既有决策：

1. **Go + PostgreSQL 唯一主库**（基线文档已注意到实际代码可能用 SQLite，需核实；以代码为准）。
2. **全量原生重写**：禁止调用旧脚本或上游 SEO CLI，禁止子进程包装回退。
3. **UI / CLI / MCP 共用同一 Dispatcher**，业务状态来自服务端持久化，不从模型自由文本解析。
4. **59 顶层命令 / 128 帮助入口 / 28 报告 / 15 MCP 工具**的冻结契约不可漂移。
5. 桌面优先；暂不做 Android、浏览器扩展复制、公开 SaaS 运营。
6. 当前工作区 `internal/ui/` 有用户未提交改动，任何改造都必须避开或合并。

## 3. 吸收判定准则

对每个竞品原子项按四类处理：

- **保留（already）**：go_seo 已有等价或更强实现 → 只补文档映射，不动代码。
- **增强（extend）**：go_seo 有基础但缺关键细节 → 在现有文件上小改。
- **新增（add）**：竞品有、go_seo 确实缺，且符合主体边界 → 作为新任务，给出具体落点。
- **不做（reject）**：与主体边界冲突、伪精确营销、或投入产出比低 → 写明原因，不进入计划。

优先级：P0 = 一个迭代内可完成且效果直接；P1 = 一个季度内形成差异化；P2 = 选择性投入。

## 4. 当前已知的高价值吸收点（待各映射文档细化）

- MCP：15 → 25–30 工具 + 提示词模板，schema 复用 `docs/reference/report-*.json`。
- `internal/gsc/limiter.go` + single-flight + 加权排名语义 + searchType 隔离。
- `change_log` 变更事件流 + 基线静默；共享站点记忆（带 `updated_by`）。
- Finding 契约 + 计分/展示分离；确定性技术审计检查项移植。
- 主题：外层强风格 / 内层弱风格分层，变量与组件逐项落地。

这些点在各映射文档中会被拆成原子项并给出验收标准。
