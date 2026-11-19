# ADR 0001：后端参考与许可边界

- 状态：已接受（2026-11-19）
- 决策依据：`docs/01-product-spec.md`、`docs/03-implementation-plan.md` T01

## 背景

产品需要复用 ARTEX 的通用后端机制，同时逐项等价实现 Apache-2.0 的 SEO CLI v0.24.0。两者许可证不同，不能整仓拼装。

## 决策

1. **桌面基座**：采用 MyGo v0.10.0（MIT）；桌面 UI 用 MyGo 原生控件重建，不搬 ARTEX 的 Next.js Web 壳。
2. **唯一业务数据库**：PostgreSQL；使用 pgx 与版本化迁移，不自动降级到 SQLite。
3. **统一入口**：桌面、CLI、MCP 与模型工具都调用同一 Dispatcher；业务状态来自持久化读回，不从模型文本解析。
4. **ARTEX 模块映射**：每个模块先读真实源码、依赖与测试，再归入四类：
   - 可迁移代码：通用机制、无渗透领域耦合；
   - 需解耦：机制可用但需替换状态常量、提示词或领域模型；
   - SEO 替换：机制保留，领域实现换成 SEO；
   - 舍弃：渗透业务、资产与验收指标。
5. **许可边界**：ARTEX 为 AGPL-3.0，本阶段不复制其代码；上游 SEO CLI 为 Apache-2.0，只读参考接口与算法，Go 原生重写，保留归属与修改说明。
6. **外部运行时**：npm provider-sdk v1 通过显式启用、可禁用的独立 JS worker 支持；Lighthouse/Chromium 按能力诊断，Go 核心不宣称零外部运行时。
7. **平台**：首个实机验收平台为 Debian 13/KDE/Wayland；其他平台在独立构建和实机验收前不声明支持。
8. **旧运行时隔离**：任何阶段都禁止旧 Python/Node/shell 脚本或上游 SEO CLI 进入产品运行链；旧实现只作只读需求、规则与离线夹具参考。

## 后果

- 契约（`internal/contracts`）先于业务实现冻结；每条操作必须声明作用域、数据库依赖、权限与来源。
- 未接入能力的映射状态保持 planned，不得填模拟通过。
- 直接复制 ARTEX 代码前必须新开许可评审；当前 `THIRD_PARTY_NOTICES.md` 声明未复制。
- 真实账号、付费接口与 GUI 实机验收只能标 live_pending，直到取得实际证据。
