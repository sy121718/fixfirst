#!/usr/bin/env bash
# 统一本地校验：格式、静态检查、构建与全部测试。
# PG 集成测试依赖本机 PostgreSQL；不可达时测试会显式失败而不是跳过。
set -euo pipefail

cd "$(dirname "$0")/.."

echo "== gofmt =="
unformatted="$(gofmt -l cmd internal migrations tests 2>/dev/null || true)"
if [[ -n "${unformatted}" ]]; then
  echo "以下文件未格式化："
  echo "${unformatted}"
  exit 1
fi

echo "== go vet =="
go vet ./...

echo "== go build =="
go build ./...

echo "== go test =="
go test ./... -count=1
