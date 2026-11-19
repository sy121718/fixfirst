# 安装与首次运行

## 依赖

- Go 1.27.4（`go.mod` 锁定；记录实际 `go env GOVERSION` 与构建信息）
- PostgreSQL 18；迁移角色需要 CREATEROLE 与建表权限
- MyGo v0.10.0（桌面 UI，MIT）
- 可选：Chromium/CDP（JS 渲染）、Lighthouse（`SEO_LIGHTHOUSE_BIN`）、CrUX API Key
- Node 仅用于显式启用的独立 provider-sdk worker，不在默认运行链

## 构建

```bash
go build ./cmd/desktop ./cmd/seoapp ./cmd/service ./cmd/migrate
```

## 数据库初始化

```bash
createdb mygo_seo
MYGO_SEO_DSN="host=/tmp user=sky dbname=mygo_seo" go run ./cmd/migrate
```

迁移会创建 `mygo_seo_app` 与 `mygo_seo_bootstrap` 两个 NOLOGIN、NOBYPASSRLS 角色，并启用 FORCE RLS 与站点组合外键。生产环境应让应用通过可 `SET ROLE mygo_seo_app` 的受限连接运行；不要让应用使用超级用户或 BYPASSRLS 角色。

## 运行

```bash
# 兼容 CLI（报告型命令）
MYGO_SEO_DSN="host=/tmp user=sky dbname=mygo_seo" \
MYGO_SEO_WORKSPACE_ID=1 MYGO_SEO_SITE_ID=2 \
./seoapp reports list --json

# 桌面（未设置 DSN 或 PG 不可达时显式 dependency_missing）
MYGO_SEO_DSN="host=/tmp user=sky dbname=mygo_seo" ./desktop

# 常驻服务
MYGO_SEO_DSN="host=/tmp user=sky dbname=mygo_seo" \
MYGO_SEO_SERVICE_SITES="1:2" MYGO_SEO_SERVICE_INTERVAL=5m ./service
```

DataForSEO/Ahrefs 凭据放在被 `.gitignore` 排除的 `config.local.json`；日志、测试夹具和发行包不得包含凭据。

报告数据可用受控环境令牌注入（短期验收用，仍属 live_pending）：

```bash
export SEO_GSC_ACCESS_TOKEN="..."
export SEO_GSC_PROPERTY="sc-domain:example.com"
export SEO_GA4_ACCESS_TOKEN="..."
export SEO_GA4_PROPERTY="properties/123"
export SEO_BING_API_KEY="..."
```

Google OAuth 登录（loopback + PKCE，令牌保存在本地 0600 文件）：

```bash
export GOOGLE_CLIENT_SECRET="..."
./seoapp auth setup-client --client-id "<client-id>" --credential-ref env:GOOGLE_CLIENT_SECRET
./seoapp auth login --email you@example.com
# 默认自动启动本机 loopback 回调并打开浏览器；授权完成后自动保存令牌
# 无图形环境或浏览器无法打开时，可用两步式回退：
#   ./seoapp auth login --start
#   ./seoapp auth login --callback '<浏览器地址栏完整回调 URL>'
# 之后可只设置属性名，不再手动导出 access token
export SEO_GSC_PROPERTY="sc-domain:example.com"
export SEO_GA4_PROPERTY="properties/123"
```

启动 MCP stdio 服务器（供 MCP 客户端连接）：

```bash
MYGO_SEO_WORKSPACE_ID=1 MYGO_SEO_SITE_ID=2 ./seoapp mcp serve
```

## 未验证项

真实 Google/GSC/GA4/Bing/DataForSEO/Ahrefs 连接、付费提交、Webhook/邮件投递与 Debian/KDE/Wayland GUI 实机旅程均标 `live_pending`，需真实账号与显示服务器单独验收。JS 渲染与 Lighthouse 缺失时显示 `dependency_missing`，不伪造分数。
