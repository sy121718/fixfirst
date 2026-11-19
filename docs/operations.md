# 运行与运维

## 备份与恢复

标准备份至少覆盖：

1. PostgreSQL：`pg_dump --format=custom mygo_seo > mygo_seo.dump`
2. 附件与导出文件目录（按部署配置）
3. 凭据引用对应的密钥/密文材料
4. 版本与迁移清单：`schema_migrations` 表与当前构建信息

恢复演练必须验证：站点/工作区隔离、文档引用（document_version + chunk）、任务事件游标、预算与审批记录仍可读。恢复不得把历史记忆当作当前事实。

```bash
createdb mygo_seo_restore
pg_restore --dbname=mygo_seo_restore mygo_seo.dump
MYGO_SEO_DSN="host=/tmp user=sky dbname=mygo_seo_restore" go run ./cmd/migrate
```

## 数据删除

删除按 workspace/site 范围执行，包含附件、知识库文档/分块/向量、机器绑定、计划任务、通知 outbox 与凭据撤销。删除后知识检索立即不可见；不得只删业务表而留下可召回向量或密钥关联。

## 预算与付费

- DataForSEO/Ahrefs 调用经 numeric 预算预留与结算；超预算在发起付费请求前失败。
- Index My Site 先报价/确认，写前读余额，写后读回，保留回滚值与公开 URL。
- 外部写入结果 `unknown` 时只核对远端状态，不盲重试。

## 常驻服务与通知

- 桌面关闭且没有运行中的服务时，计划任务显示“暂停/无执行器”，不承诺继续。
- 通知 outbox 去重、指数退避、HMAC 签名与 secret 轮换；日志不打印秘密。
- 机器撤销后认证、同步与调度全部拒绝。

## 故障排查

- `dependency_missing`：缺少账号、API Key、浏览器或 Lighthouse；先补配置，不要改写成 0 或全通过。
- `scope_required` / `scope_mismatch`：缺 workspace/site ID 或层级不匹配；零值不代表全部站点。
- PG 不可达：显式失败并进入只读/修复状态，不自动降级到 SQLite。
- 校验入口：`bash scripts/check-all.sh`；严格覆盖：`MYGO_SEO_REQUIRE_FULL_COVERAGE=1 go test ./tests/contract -run '^TestMatrixCoverage$'`。
