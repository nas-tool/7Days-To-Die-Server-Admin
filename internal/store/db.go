package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	sqlite "modernc.org/sqlite"
)

type DB struct {
	sql  *sql.DB
	path string
}

func Open(ctx context.Context, path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "创建数据目录失败", err)
	}
	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "打开数据库失败", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, apperr.Wrap(apperr.CodeInternal, "连接数据库失败", err)
	}
	pragmas := []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
		"PRAGMA synchronous = NORMAL",
	}
	for _, statement := range pragmas {
		if _, err := sqlDB.ExecContext(ctx, statement); err != nil {
			_ = sqlDB.Close()
			return nil, apperr.Wrap(apperr.CodeInternal, "初始化数据库参数失败", err)
		}
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = sqlDB.Close()
		return nil, apperr.Wrap(apperr.CodeInternal, "设置数据库文件权限失败", err)
	}
	return &DB{sql: sqlDB, path: path}, nil
}

func (db *DB) Close() error {
	return db.sql.Close()
}

func (db *DB) Ping(ctx context.Context) error {
	if err := db.sql.PingContext(ctx); err != nil {
		return apperr.Wrap(apperr.CodeServiceUnavailable, "数据库不可用", err)
	}
	return nil
}

func (db *DB) Path() string {
	return db.path
}

func isUniqueViolation(err error) bool {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		code := sqliteErr.Code()
		return code == 1555 || code == 2067
	}
	return false
}
