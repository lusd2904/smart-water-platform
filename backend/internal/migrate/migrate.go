// Package migrate 实现平台版本化 SQL 迁移引擎，兼容 MySQL 8.0 与 SQLite。
package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"swplatform/migrations"

	"gorm.io/gorm"
)

// TableName 版本化 SQL 迁移记录表名。
const TableName = "sw_schema_migrations"

// SchemaMigration 记录已应用的 SQL 迁移版本与 SHA-256 校验和。
type SchemaMigration struct {
	Version    string    `gorm:"primaryKey;size:32" json:"version"`
	Name       string    `gorm:"size:128;not null" json:"name"`
	Checksum   string    `gorm:"size:64;not null" json:"checksum"`
	AppliedAt  time.Time `json:"appliedAt"`
	DurationMs int64     `json:"durationMs"`
}

func (SchemaMigration) TableName() string { return TableName }

// RunResult 表示一次 Run/RunFS 执行摘要。
type RunResult struct {
	Applied           []string `json:"applied"`
	Skipped           []string `json:"skipped"`
	StatementsSkipped int      `json:"statementsSkipped"`
	LatestVersion     string   `json:"latestVersion"`
	DurationMs        int64    `json:"durationMs"`
}

// MigrationItem 表示单个迁移脚本的状态视图。
type MigrationItem struct {
	Version    string     `json:"version"`
	Name       string     `json:"name"`
	Checksum   string     `json:"checksum"`
	Applied    bool       `json:"applied"`
	AppliedAt  *time.Time `json:"appliedAt,omitempty"`
	DurationMs int64      `json:"durationMs"`
	ChecksumOK bool       `json:"checksumOk"`
}

// StatusReport 表示当前数据库与迁移脚本目录的只读对比报告。
type StatusReport struct {
	LatestVersion string          `json:"latestVersion"`
	AppliedCount  int             `json:"appliedCount"`
	PendingCount  int             `json:"pendingCount"`
	Dialect       string          `json:"dialect"`
	Items         []MigrationItem `json:"items"`
}

type migrationFile struct {
	Filename string
	Version  string
	Name     string
	Checksum string
	Content  string
}

type directive struct {
	Key   string
	Value string
}

type sqlStatement struct {
	Directives []directive
	SQL        string
}

// Run 使用内置嵌入式迁移脚本执行增量 SQL 迁移。
func Run(ctx context.Context, db *gorm.DB) (RunResult, error) {
	return RunFS(ctx, db, migrations.FS)
}

// RunFS 使用指定 fs.FS 执行增量 SQL 迁移（先校验历史校验和，再顺序执行未应用版本）。
func RunFS(ctx context.Context, db *gorm.DB, fsys fs.FS) (RunResult, error) {
	started := time.Now()
	result := RunResult{
		Applied: make([]string, 0),
		Skipped: make([]string, 0),
	}
	if db == nil {
		return result, fmt.Errorf("数据库实例为空，无法执行 SQL 迁移")
	}
	if fsys == nil {
		return result, fmt.Errorf("迁移脚本文件系统为空")
	}

	files, err := loadMigrationFiles(fsys)
	if err != nil {
		return result, err
	}

	if err := db.WithContext(ctx).AutoMigrate(&SchemaMigration{}); err != nil {
		return result, fmt.Errorf("初始化迁移记录表 %s 失败: %w", TableName, err)
	}

	var appliedRows []SchemaMigration
	if err := db.WithContext(ctx).Find(&appliedRows).Error; err != nil {
		return result, fmt.Errorf("读取已应用迁移记录失败: %w", err)
	}
	appliedMap := make(map[string]SchemaMigration, len(appliedRows))
	for _, row := range appliedRows {
		appliedMap[row.Version] = row
	}

	// 执行任何待迁移脚本前，先全量校验已应用脚本的 SHA-256 校验和防篡改。
	for _, f := range files {
		rec, ok := appliedMap[f.Version]
		if !ok {
			continue
		}
		if rec.Checksum != f.Checksum {
			return result, fmt.Errorf(
				"迁移版本 %s (%s) 校验和不一致：记录=%s，当前=%s，拒绝继续执行",
				f.Version, f.Name, rec.Checksum, f.Checksum,
			)
		}
	}

	dialect := strings.ToLower(db.Dialector.Name())
	for _, f := range files {
		if _, ok := appliedMap[f.Version]; ok {
			result.Skipped = append(result.Skipped, f.Version)
			continue
		}

		stmts, err := parseStatements(f.Content)
		if err != nil {
			return result, fmt.Errorf("解析迁移脚本 %s 失败: %w", f.Filename, err)
		}

		fileStart := time.Now()
		executedCount := 0
		schemaSkippedCount := 0

		for idx, stmt := range stmts {
			skip, reason, err := shouldSkipStatement(db, dialect, stmt.Directives)
			if err != nil {
				return result, fmt.Errorf("迁移脚本 %s 第 %d 条语句指令无效: %w", f.Filename, idx+1, err)
			}
			if skip {
				result.StatementsSkipped++
				if reason == skipReasonSchema {
					schemaSkippedCount++
				}
				continue
			}

			if err := db.WithContext(ctx).Exec(stmt.SQL).Error; err != nil {
				if isCreateIndexStatement(stmt.SQL) && isIndexAlreadyExistsError(err) {
					executedCount++
					continue
				}
				return result, fmt.Errorf("执行迁移脚本 %s 第 %d 条语句失败: %w", f.Filename, idx+1, err)
			}
			executedCount++
		}

		// 若脚本内全部可执行语句均因缺失表/列被跳过，暂不标记已应用，
		// 以便后续建表/补列后再次执行迁移时能够正常补建索引。
		if schemaSkippedCount > 0 && executedCount == 0 {
			continue
		}

		rec := SchemaMigration{
			Version:    f.Version,
			Name:       f.Name,
			Checksum:   f.Checksum,
			AppliedAt:  time.Now(),
			DurationMs: time.Since(fileStart).Milliseconds(),
		}
		if err := db.WithContext(ctx).Create(&rec).Error; err != nil {
			return result, fmt.Errorf("写入迁移版本记录 %s 失败: %w", f.Version, err)
		}
		appliedMap[f.Version] = rec
		result.Applied = append(result.Applied, f.Version)
	}

	result.LatestVersion = LatestVersion(ctx, db)
	result.DurationMs = time.Since(started).Milliseconds()
	return result, nil
}

// Status 只读查询内置迁移脚本的应用状态（绝不主动建表或写库）。
func Status(ctx context.Context, db *gorm.DB) (StatusReport, error) {
	return StatusFS(ctx, db, migrations.FS)
}

// StatusFS 只读查询指定 fs.FS 迁移脚本的应用状态（绝不主动建表或写库）。
func StatusFS(ctx context.Context, db *gorm.DB, fsys fs.FS) (StatusReport, error) {
	report := StatusReport{
		Items: make([]MigrationItem, 0),
	}
	if db == nil {
		return report, fmt.Errorf("数据库实例为空，无法查询迁移状态")
	}
	if fsys == nil {
		return report, fmt.Errorf("迁移脚本文件系统为空")
	}
	report.Dialect = strings.ToLower(db.Dialector.Name())

	files, err := loadMigrationFiles(fsys)
	if err != nil {
		return report, err
	}

	appliedMap := make(map[string]SchemaMigration)
	if db.WithContext(ctx).Migrator().HasTable(TableName) {
		var rows []SchemaMigration
		if err := db.WithContext(ctx).Order("version ASC").Find(&rows).Error; err != nil {
			return report, fmt.Errorf("读取迁移记录表 %s 失败: %w", TableName, err)
		}
		for _, r := range rows {
			appliedMap[r.Version] = r
			if r.Version > report.LatestVersion {
				report.LatestVersion = r.Version
			}
		}
	}

	for _, f := range files {
		item := MigrationItem{
			Version:    f.Version,
			Name:       f.Name,
			Checksum:   f.Checksum,
			ChecksumOK: true,
		}
		if rec, ok := appliedMap[f.Version]; ok {
			appliedAt := rec.AppliedAt
			item.Applied = true
			item.AppliedAt = &appliedAt
			item.DurationMs = rec.DurationMs
			item.ChecksumOK = rec.Checksum == f.Checksum
			report.AppliedCount++
		} else {
			report.PendingCount++
		}
		report.Items = append(report.Items, item)
	}
	return report, nil
}

// Verify 校验内置迁移脚本均已应用且历史校验和未被篡改。
func Verify(ctx context.Context, db *gorm.DB) error {
	return VerifyFS(ctx, db, migrations.FS)
}

// VerifyFS 校验指定 fs.FS 迁移脚本均已应用且历史校验和未被篡改。
func VerifyFS(ctx context.Context, db *gorm.DB, fsys fs.FS) error {
	report, err := StatusFS(ctx, db, fsys)
	if err != nil {
		return err
	}

	var tampered []string
	var pending []string
	for _, item := range report.Items {
		if item.Applied && !item.ChecksumOK {
			tampered = append(tampered, item.Version)
		} else if !item.Applied {
			pending = append(pending, item.Version)
		}
	}
	if len(tampered) > 0 {
		return fmt.Errorf("检测到已应用迁移脚本校验和不一致: %s", strings.Join(tampered, ", "))
	}
	if len(pending) > 0 {
		return fmt.Errorf("存在待执行的 SQL 迁移版本: %s", strings.Join(pending, ", "))
	}
	return nil
}

// LatestVersion 返回当前数据库已应用的最新迁移版本号；表不存在或空记录时返回空字符串。
func LatestVersion(ctx context.Context, db *gorm.DB) string {
	if db == nil {
		return ""
	}
	if !db.WithContext(ctx).Migrator().HasTable(TableName) {
		return ""
	}
	var rec SchemaMigration
	if err := db.WithContext(ctx).Select("version").Order("version DESC").Limit(1).Take(&rec).Error; err != nil {
		return ""
	}
	return rec.Version
}

func loadMigrationFiles(fsys fs.FS) ([]migrationFile, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("读取迁移目录失败: %w", err)
	}

	var names []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	files := make([]migrationFile, 0, len(names))
	seenVersion := make(map[string]string, len(names))
	for _, filename := range names {
		base := strings.TrimSuffix(filename, ".sql")
		sep := strings.IndexByte(base, '_')
		if sep <= 0 || sep >= len(base)-1 {
			return nil, fmt.Errorf("迁移文件名 %q 格式非法，必须满足 <version>_<name>.sql", filename)
		}
		version := base[:sep]
		name := base[sep+1:]
		if prev, dup := seenVersion[version]; dup {
			return nil, fmt.Errorf("检测到重复的迁移版本号 %s：%s 与 %s", version, prev, filename)
		}
		seenVersion[version] = filename

		raw, err := fs.ReadFile(fsys, filename)
		if err != nil {
			return nil, fmt.Errorf("读取迁移文件 %s 失败: %w", filename, err)
		}
		sum := sha256.Sum256(raw)
		files = append(files, migrationFile{
			Filename: filename,
			Version:  version,
			Name:     name,
			Checksum: hex.EncodeToString(sum[:]),
			Content:  string(raw),
		})
	}
	return files, nil
}

type skipReason int

const (
	skipReasonNone skipReason = iota
	skipReasonSchema
	skipReasonDialect
)

func shouldSkipStatement(db *gorm.DB, dialect string, dirs []directive) (bool, skipReason, error) {
	m := db.Migrator()
	for _, d := range dirs {
		switch d.Key {
		case "dialect":
			want := strings.ToLower(strings.TrimSpace(d.Value))
			if want != "mysql" && want != "sqlite" {
				return false, skipReasonNone, fmt.Errorf("不支持的方言指令值 %q", d.Value)
			}
			if dialect != want {
				return true, skipReasonDialect, nil
			}
		case "require-table":
			tbl := strings.TrimSpace(d.Value)
			if tbl == "" {
				return false, skipReasonNone, fmt.Errorf("@require-table 缺少表名")
			}
			if !m.HasTable(tbl) {
				return true, skipReasonSchema, nil
			}
		case "require-column":
			spec := strings.TrimSpace(d.Value)
			dot := strings.IndexByte(spec, '.')
			if dot <= 0 || dot >= len(spec)-1 {
				return false, skipReasonNone, fmt.Errorf("@require-column 格式应为 <table>.<column>，实际 %q", spec)
			}
			tbl := strings.TrimSpace(spec[:dot])
			col := strings.TrimSpace(spec[dot+1:])
			if tbl == "" || col == "" {
				return false, skipReasonNone, fmt.Errorf("@require-column 格式应为 <table>.<column>，实际 %q", spec)
			}
			if !m.HasTable(tbl) || !m.HasColumn(tbl, col) {
				return true, skipReasonSchema, nil
			}
		default:
			return false, skipReasonNone, fmt.Errorf("未知元数据指令 @%s", d.Key)
		}
	}
	return false, skipReasonNone, nil
}

// parseStatements 按顶层分号拆分 SQL 语句，并提取每个语句块顶部的 -- @... 指令。
func parseStatements(content string) ([]sqlStatement, error) {
	chunks := splitSQLChunks(content)
	stmts := make([]sqlStatement, 0, len(chunks))
	for _, chunk := range chunks {
		lines := strings.Split(chunk, "\n")
		var dirs []directive
		sqlStart := -1
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "--") {
				commentBody := strings.TrimSpace(strings.TrimPrefix(trimmed, "--"))
				if strings.HasPrefix(commentBody, "@") {
					dir, err := parseDirectiveLine(commentBody)
					if err != nil {
						return nil, err
					}
					dirs = append(dirs, dir)
				}
				continue
			}
			sqlStart = i
			break
		}
		if sqlStart == -1 {
			continue
		}
		sqlBody := strings.TrimSpace(strings.Join(lines[sqlStart:], "\n"))
		if sqlBody == "" {
			continue
		}
		stmts = append(stmts, sqlStatement{
			Directives: dirs,
			SQL:        sqlBody,
		})
	}
	return stmts, nil
}

func parseDirectiveLine(commentBody string) (directive, error) {
	raw := strings.TrimSpace(strings.TrimPrefix(commentBody, "@"))
	if raw == "" {
		return directive{}, fmt.Errorf("空的元数据指令")
	}
	parts := strings.Fields(raw)
	if len(parts) < 2 {
		return directive{}, fmt.Errorf("元数据指令 @%s 缺少参数", parts[0])
	}
	return directive{
		Key:   strings.ToLower(parts[0]),
		Value: strings.Join(parts[1:], " "),
	}, nil
}

func splitSQLChunks(content string) []string {
	var chunks []string
	var buf strings.Builder
	var quote byte
	inLineComment := false
	inBlockComment := false

	for i := 0; i < len(content); i++ {
		ch := content[i]
		var next byte
		if i+1 < len(content) {
			next = content[i+1]
		}

		if inLineComment {
			buf.WriteByte(ch)
			if ch == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			buf.WriteByte(ch)
			if ch == '*' && next == '/' {
				buf.WriteByte(next)
				i++
				inBlockComment = false
			}
			continue
		}
		if quote != 0 {
			buf.WriteByte(ch)
			if ch == '\\' && i+1 < len(content) && quote != '`' {
				buf.WriteByte(next)
				i++
				continue
			}
			if ch == quote {
				if next == quote {
					buf.WriteByte(next)
					i++
					continue
				}
				quote = 0
			}
			continue
		}

		if ch == '-' && next == '-' {
			inLineComment = true
			buf.WriteByte(ch)
			buf.WriteByte(next)
			i++
			continue
		}
		if ch == '/' && next == '*' {
			inBlockComment = true
			buf.WriteByte(ch)
			buf.WriteByte(next)
			i++
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			quote = ch
			buf.WriteByte(ch)
			continue
		}
		if ch == ';' {
			chunks = append(chunks, buf.String())
			buf.Reset()
			continue
		}
		buf.WriteByte(ch)
	}
	if strings.TrimSpace(buf.String()) != "" {
		chunks = append(chunks, buf.String())
	}
	return chunks
}

func isCreateIndexStatement(sql string) bool {
	fields := strings.Fields(strings.ToUpper(sql))
	if len(fields) < 3 {
		return false
	}
	return fields[0] == "CREATE" && (fields[1] == "INDEX" || (fields[1] == "UNIQUE" && fields[2] == "INDEX"))
}

func isIndexAlreadyExistsError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	return strings.Contains(msg, "Error 1061") ||
		strings.Contains(lower, "duplicate key name") ||
		strings.Contains(lower, "already exists")
}
