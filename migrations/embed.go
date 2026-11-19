// Package migrations 内置版本化 SQL 迁移。
package migrations

import "embed"

// FS 保存按文件名排序执行的迁移文件。
//
//go:embed *.sql
var FS embed.FS
