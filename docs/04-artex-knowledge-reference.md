# ARTEX 知识库复用参考

## 结论

参考项目：/home/sky/project/go/artex-ko-main/。已确认它有可用的源码机制，不必从零发明长期记忆。当前证据为静态源码核查，未连接其运行数据库、未运行测试、未导出记忆，也未复制源码。

## 已核实机制

| 能力 | 源码证据 | 迁入 SEO 的方式 |
| --- | --- | --- |
| PG 长期记忆表 | db/memory.go:33-52，memories 保存正文、任务、类别、时间、正文 hash、模型、维数、元数据 | 借鉴结构；增加 workspace/site、来源版本、证据引用与有效期 |
| 可选 pgvector | db/memory.go:17-30、69-92，vector 可用时余弦检索，否则 BYTEA + Go 余弦 | 可以保留可选扩展思路；新设计按 embedding space 隔离模型/维数；关键词降级独立可用 |
| 正文 hash 去重 | db/memory.go:31、47，body_sha256 唯一 | 改成范围内去重，不能因不同站正文相同而共享私有来源 |
| 主动语义召回 | db/memory.go:159-178，SearchMemories 与 <=> | 绑定站点权限、模型空间和检索记录，不直接复用跨任务的全局可见语义 |
| 自动历史回溯 | db/knowledge.go:20-53、70，ILIKE ALL/ANY，默认 6 条，每类最多 2 条 | 站点 ID/规范域名先做结构化过滤；文本匹配只用于该范围内排序，不用 ANY 跨站扩张 |
| Agent 上下文注入 | agent/knowledge.go:58-88，priorKnowledgeBlock | 保留“先查已知结论再执行”；加入日期、来源、失效和部分匹配标识 |
| 终态自动沉淀 | server/knowledge.go:15-29、57-106，done/exhausted/blocked 结论自动写入 | 用代码保证沉淀，成功/未完成/阻塞分型；原始证据先落盘，embedding 异步补齐 |

## 与新项目规格的差异

1. ARTEX 自动沉淀路径先请求 embedding，未配置或请求失败即跳过写入（server/knowledge.go:71-84）。SEO 设计要求先保存结论及出处，再排队 embedding；向量失败不得丢结论。
2. memories 表展示的是长期结论单元，不直接等于“原文文档 → 版本 → 分块 → 引用位置”的资料库。新项目同时建设资料库和经验记忆，并以证据引用连接两者。
3. 所核查表的正文 hash 为全局唯一；PriorKnowledge 按正文关键词跨任务查找。SEO 必须加 workspace/site 结构化边界及组合外键/RLS 验证，不能只靠域名出现在正文中。
4. 已读注释说明向量维数不固定，当前不建 HNSW。新项目选择按 embedding space 固定维数；是否上近似索引由规模、召回率及延迟实测决定，不因“用了 PG”就默认已有高性能向量索引。
5. 经验结论只能作为带日期的辅助证据。收录数、流量、库存等动态事实必须查询对应结构化数据源，不能以历史记忆回答成当前事实。

## 复用决策与许可

ARTEX 根 LICENSE:1-2 为 GNU Affero General Public License Version 3。SEO CLI 上游则为 Apache-2.0，两者分别记录。当前确定“MyGo 为基座，全面参考 ARTEX 通用后端实现”；若后续选择直接复制 ARTEX Go 模块，必须在实施前确认该部分归属、依赖与衍生项目发行方案，保留许可和修改标记。此处不默认取得整个 ARTEX 的改造授权，也不改其运行实例。

实施任务：见 03-implementation-plan.md 的 T08/T09。验收必须覆盖站点隔离、无 embedding 仍入库、重复终态幂等、引用有效性、旧知识失效与跨模型重建。
