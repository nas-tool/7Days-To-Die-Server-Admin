package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type User struct {
	ID                 string
	Username           string
	PasswordHash       string
	Role               string
	Disabled           bool
	MustChangePassword bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
	LastLoginAt        *time.Time
}

func NewID() string {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return id.String()
}

func (db *DB) CountUsers(ctx context.Context) (int, error) {
	var count int
	if err := db.sql.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&count); err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "统计账号数量失败", err)
	}
	return count, nil
}

func (db *DB) CountActiveSuperAdmins(ctx context.Context) (int, error) {
	var count int
	err := db.sql.QueryRowContext(ctx, `SELECT COUNT(1) FROM users WHERE role = 'super' AND disabled = 0`).Scan(&count)
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "统计超级管理员数量失败", err)
	}
	return count, nil
}

func (db *DB) CreateUser(ctx context.Context, user User) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO users
		(id, username, password_hash, role, disabled, must_change_password, created_at, updated_at, last_login_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
		user.ID, user.Username, user.PasswordHash, user.Role,
		boolToInt(user.Disabled), boolToInt(user.MustChangePassword),
		user.CreatedAt.Unix(), user.UpdatedAt.Unix())
	if err != nil {
		if isUniqueViolation(err) {
			return apperr.New(apperr.CodeConflict, "账号已存在").WithField("username", user.Username)
		}
		return apperr.Wrap(apperr.CodeInternal, "创建账号失败", err)
	}
	return nil
}

func (db *DB) UserByUsername(ctx context.Context, username string) (User, error) {
	row := db.sql.QueryRowContext(ctx, `SELECT id, username, password_hash, role, disabled, must_change_password,
		created_at, updated_at, last_login_at FROM users WHERE username = ?`, username)
	return scanUser(row)
}

func (db *DB) UserByID(ctx context.Context, id string) (User, error) {
	row := db.sql.QueryRowContext(ctx, `SELECT id, username, password_hash, role, disabled, must_change_password,
		created_at, updated_at, last_login_at FROM users WHERE id = ?`, id)
	return scanUser(row)
}

func (db *DB) UpdateLastLogin(ctx context.Context, id string, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE users SET last_login_at = ?, updated_at = ? WHERE id = ?`, at.Unix(), at.Unix(), id)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新登录时间失败", err)
	}
	return nil
}

func (db *DB) UpdatePassword(ctx context.Context, id, passwordHash string, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = 0, updated_at = ? WHERE id = ?`,
		passwordHash, at.Unix(), id)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新密码失败", err)
	}
	return nil
}

func (db *DB) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT id, username, password_hash, role, disabled, must_change_password,
		created_at, updated_at, last_login_at FROM users ORDER BY created_at`)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询账号失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]User, 0)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, user)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历账号失败", err)
	}
	return result, nil
}

func (db *DB) DeleteUser(ctx context.Context, id string) error {
	if _, err := db.sql.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "删除账号失败", err)
	}
	return nil
}

func (db *DB) SetUserDisabled(ctx context.Context, id string, disabled bool, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE users SET disabled = ?, updated_at = ? WHERE id = ?`,
		boolToInt(disabled), at.Unix(), id)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新账号状态失败", err)
	}
	return nil
}

func (db *DB) SetUserRole(ctx context.Context, id, role string, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE users SET role = ?, updated_at = ? WHERE id = ?`, role, at.Unix(), id)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新账号角色失败", err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(row rowScanner) (User, error) {
	var (
		user        User
		disabled    int
		mustChange  int
		createdAt   int64
		updatedAt   int64
		lastLoginAt *int64
	)
	err := row.Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Role, &disabled, &mustChange,
		&createdAt, &updatedAt, &lastLoginAt)
	if err != nil {
		if isNoRows(err) {
			return User{}, apperr.New(apperr.CodeNotFound, "账号不存在")
		}
		return User{}, apperr.Wrap(apperr.CodeInternal, "读取账号失败", err)
	}
	user.Disabled = disabled != 0
	user.MustChangePassword = mustChange != 0
	user.CreatedAt = time.Unix(createdAt, 0)
	user.UpdatedAt = time.Unix(updatedAt, 0)
	if lastLoginAt != nil {
		converted := time.Unix(*lastLoginAt, 0)
		user.LastLoginAt = &converted
	}
	return user, nil
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
