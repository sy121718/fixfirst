# FixFirst · SEO 工作台

当前状态：**T01–T11 已实现并通过契约/集成/UI 测试；T12 严格全量门禁通过（0 planned）；15 个 SEO Skills 已完成原生工作流，4 个浏览器/DNS/图片类按范围排除，5 项按范围延后（login 托管账号 + 4 个外部 Skills）；MCP stdio 服务器与生产 DataDeps 适配器已接通。真实 GSC/GA4 登录与读取已在 2026-11-19 验证（见 live-evidence.json）；付费接口、写入和 GUI 实机仍标 `live_pending`。

已确认路线：MyGo 桌面基座；全面参考 `/home/sky/project/go/artex-ko-main/` 的通用后端；SEO CLI v0.24.0 功能基线；PostgreSQL 唯一主数据库；纳入本地 SEO Skills、模型接入与知识库；范围内旧脚本业务逻辑全部原生 Go 重写，Skills 绑定内置工具，任何阶段均排除旧脚本及上游 SEO CLI 包装/过渡/回退；暂不做 Android。

DataForSEO 测试接入已登记，凭据保存在 Git 忽略的本地配置；配置方式与验证状态见 [提供方测试配置](docs/05-provider-test-setup.md)。

## 文档入口

1. [产品任务书](docs/01-product-spec.md)：目标、架构、数据层、Agent、桌面、范围与验收。
2. [能力矩阵](docs/02-capability-matrix.md)：59 顶层命令、128 帮助入口、28 报告、15 MCP 工具、Skills 与 ARTEX 后端映射。
3. [实施计划](docs/03-implementation-plan.md)：12 个任务、接口、依赖、测试与交付门禁。
4. [ARTEX 知识库参考](docs/04-artex-knowledge-reference.md)：已核实机制、需补差异和源码复用边界。
5. [安装与首次运行](docs/installation.md)、[运行与运维](docs/operations.md)、[验证状态](docs/verification.md)。
6. [机器基线](docs/reference/baseline.json)、[契约清单](docs/reference/contract-manifest.json)、[验证记录](docs/reference/verification.json)：固定版本与逐能力证据。

## 快速校验

```bash
bash scripts/check-all.sh
# 严格全量（存在 planned 即失败）
MYGO_SEO_REQUIRE_FULL_COVERAGE=1 go test ./tests/contract -run '^TestMatrixCoverage$'
```

源码基线：https://github.com/iannuttall/seo/tree/dc76da230f2b21c1272db22097ce07bbc95bcf2d （Apache-2.0）。ARTEX 根 LICENSE 为 AGPL-3.0，直接迁移代码时分别记录归属；当前未复制 ARTEX 模块。许可边界见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) 与 [ADR 0001](docs/adr/0001-backend-adaptation.md)。
