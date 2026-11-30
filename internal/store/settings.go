package store

import (
	"context"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

func (db *DB) Setting(ctx context.Context, key string) (string, error) {
	var value string
	err := db.sql.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if err != nil {
		if isNoRows(err) {
			return "", apperr.Newf(apperr.CodeNotFound, "配置项 %s 不存在", key)
		}
		return "", apperr.Wrap(apperr.CodeInternal, "读取配置项失败", err)
	}
	return value, nil
}

func (db *DB) SetSetting(ctx context.Context, key, value, updatedBy string, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at, updated_by)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		key, value, at.Unix(), updatedBy)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "写入配置项失败", err)
	}
	return nil
}

func (db *DB) DeleteSetting(ctx context.Context, key string) error {
	_, err := db.sql.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "删除配置项失败", err)
	}
	return nil
}
