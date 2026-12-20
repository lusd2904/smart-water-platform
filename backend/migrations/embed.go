// Package migrations 嵌入平台版本化 SQL 迁移脚本（按文件名升序执行）。
package migrations

import "embed"

// FS 包含全部 *.sql 版本化迁移脚本。
//
//go:embed *.sql
var FS embed.FS
