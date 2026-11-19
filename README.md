# MyGo SEO 工作台

当前状态：**T01 契约基座已落地**（契约冻结、MyGo/CLI 最小入口、PostgreSQL 尚未接入）。T02–T12 进行中。

已确认路线：MyGo 桌面基座；全面参考 /home/sky/project/go/artex-ko-main/ 的通用后端；SEO CLI v0.24.0 功能基线；PostgreSQL 唯一主数据库；纳入本地 SEO Skills、模型接入与知识库；范围内旧脚本业务逻辑全部原生 Go 重写，Skills 绑定内置工具，任何阶段均排除旧脚本及上游 SEO CLI 包装/过渡/回退；暂不做 Android。

DataForSEO 测试接入已登记，凭据保存在 Git 忽略的本地配置；配置方式与验证状态见 [提供方测试配置](docs/05-provider-test-setup.md)。

## 文档入口

1. [产品任务书](docs/01-product-spec.md)：目标、架构、数据层、Agent、桌面、范围与验收。
2. [能力矩阵](docs/02-capability-matrix.md)：59 顶层命令、128 帮助入口、28 报告、15 MCP 工具、Skills 与 ARTEX 后端映射。
3. [实施计划](docs/03-implementation-plan.md)：12 个任务、接口、依赖、测试与交付门禁。
4. [ARTEX 知识库参考](docs/04-artex-knowledge-reference.md)：已核实机制、需补差异和源码复用边界。
5. [机器基线](docs/reference/baseline.json)、[命令帮助](docs/reference/upstream-help.json)、[报告目录](docs/reference/upstream-reports.json)：固定版本证据；逐报告参数保存于同目录 report-*.json。

源码基线：https://github.com/iannuttall/seo/tree/dc76da230f2b21c1272db22097ce07bbc95bcf2d （Apache-2.0）。ARTEX 根 LICENSE 为 AGPL-3.0，直接迁移代码时分别记录归属。当前未复制 ARTEX 模块、未更改其运行实例或数据库，也未将原 SEO 工作区改为新项目。

当前已有 go.mod、契约层与最小入口；业务能力与数据库部署按 T02–T12 推进，未接入命令明确返回 not_implemented。
