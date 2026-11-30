package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

func (db *DB) Migrate(ctx context.Context) error {
	if _, err := db.sql.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "创建迁移表失败", err)
	}
	files, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "读取迁移文件失败", err)
	}
	sort.Strings(files)
	for _, file := range files {
		version, err := migrationVersion(file)
		if err != nil {
			return err
		}
		applied, err := db.migrationApplied(ctx, version)
		if err != nil {
			return err
		}
		if applied {
			continue
		}
		if err := db.applyMigration(ctx, version, file); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) AppliedMigrations(ctx context.Context) ([]int, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询迁移记录失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	var versions []int
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取迁移记录失败", err)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历迁移记录失败", err)
	}
	return versions, nil
}

func (db *DB) migrationApplied(ctx context.Context, version int) (bool, error) {
	var count int
	err := db.sql.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, version).Scan(&count)
	if err != nil {
		return false, apperr.Wrap(apperr.CodeInternal, "查询迁移状态失败", err)
	}
	return count > 0, nil
}

func (db *DB) applyMigration(ctx context.Context, version int, file string) error {
	raw, err := migrationsFS.ReadFile(file)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "读取迁移脚本失败", err)
	}
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "开启迁移事务失败", err)
	}
	rollback := func(cause error) error {
		_ = tx.Rollback()
		return cause
	}
	for _, statement := range SplitStatements(string(raw)) {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return rollback(apperr.Wrap(apperr.CodeInternal, fmt.Sprintf("执行迁移 %s 失败", file), err))
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, strftime('%s','now'))`, version, file); err != nil {
		return rollback(apperr.Wrap(apperr.CodeInternal, "记录迁移版本失败", err))
	}
	if err := tx.Commit(); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "提交迁移事务失败", err)
	}
	return nil
}

func migrationVersion(file string) (int, error) {
	base := strings.TrimPrefix(file, "migrations/")
	parts := strings.SplitN(base, "_", 2)
	if len(parts) < 2 {
		return 0, apperr.Newf(apperr.CodeInternal, "迁移文件名不规范：%s", file)
	}
	var version int
	if _, err := fmt.Sscanf(parts[0], "%d", &version); err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "解析迁移版本失败", err)
	}
	return version, nil
}

func SplitStatements(script string) []string {
	var statements []string
	var buffer strings.Builder
	inTrigger := false
	for _, line := range strings.Split(script, "\n") {
		trimmed := strings.TrimSpace(line)
		if buffer.Len() == 0 {
			if trimmed == "" {
				continue
			}
			inTrigger = strings.HasPrefix(strings.ToUpper(trimmed), "CREATE TRIGGER")
		}
		buffer.WriteString(line)
		buffer.WriteString("\n")
		if inTrigger {
			if strings.EqualFold(trimmed, "END;") {
				statements = append(statements, strings.TrimSpace(buffer.String()))
				buffer.Reset()
				inTrigger = false
			}
			continue
		}
		if strings.HasSuffix(trimmed, ";") {
			statements = append(statements, strings.TrimSpace(buffer.String()))
			buffer.Reset()
		}
	}
	if rest := strings.TrimSpace(buffer.String()); rest != "" {
		statements = append(statements, rest)
	}
	return statements
}

var errNoRows = sql.ErrNoRows

func isNoRows(err error) bool {
	return errors.Is(err, errNoRows)
}
