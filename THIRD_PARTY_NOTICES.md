# 第三方组件与许可声明

本项目包含或参考以下第三方作品。发行时必须保留本文件与对应许可证原文。

## seo（iannuttall/seo）v0.24.0

- 许可：Apache License 2.0
- 仓库：https://github.com/iannuttall/seo
- 固定基线：tag `v0.24.0`，提交 `dc76da230f2b21c1272db22097ce07bbc95bcf2d`
- 使用方式：只读参考其接口语义、算法规则、测试样例与离线差分夹具；业务逻辑以 Go 原生重写，产品运行链不调用上游 CLI、不包装旧脚本。
- 未继承：上游商标、图标、Google OAuth 应用、服务密钥、托管账号、付费额度，以及 seoskill.dev 的收款、遥测、feedback 与自动更新目的地址。
- 本机 `seo@0.24.0` 安装包（含 dist 与 source map）仅作离线差分参考，不进入产品运行链，其源码不复制入库。

## ARTEX

- 许可：GNU Affero General Public License v3.0（根目录 LICENSE）
- 参考位置：`/home/sky/project/go/artex-ko-main/`，只读。
- 当前状态：未复制 ARTEX 代码；仅参考模型池、Agent 编排、调度、MCP、Skills、知识库、审批与审计的机制。
- 若后续直接复制任何模块，必须单独记录归属、依赖与衍生发行方案，并保留许可与修改标记；不得把 ARTEX 代码当作 Apache-2.0 使用。

## MyGo v0.10.0

- 许可：MIT License，Copyright (c) 2026 MyGo contributors
- 模块：`github.com/egoist/mygo`
- 用途：桌面 UI 基座；未修改其源码。

## unitedrhino/docling

- 许可：MIT License，Copyright (c) 2026 联犀
- 模块：`github.com/unitedrhino/docling`，固定版本 `v1.6.2`
- 用途：纯 Go 文档解析，供本机知识库处理 PDF、Office、CSV、EML、EPUB、CHM 等格式；不要求 Python 服务。
- 副本：源码与许可证随 Go 模块发行，可按 MIT 条款使用；未修改其源码。

## Go 标准库与间接依赖

Go 模块依赖及其许可证以 `go.sum` 与实际发行清单为准；发行前须由 T12 汇总核对。

## gorilla/websocket

- 许可：BSD-2-Clause License
- 模块：`github.com/gorilla/websocket`
- 用途：内置 QQ OneBot v11 正向/反向 WebSocket 通信。

## larksuite/oapi-sdk-go/v3

- 许可：MIT License
- 模块：`github.com/larksuite/oapi-sdk-go/v3`
- 用途：内置飞书/Lark 开放平台 WebSocket 长连接与 IM 消息收发。
