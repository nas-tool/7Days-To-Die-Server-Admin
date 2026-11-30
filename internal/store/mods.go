package store

import (
	"context"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type Mod struct {
	ID          string
	Folder      string
	Name        string
	DisplayName string
	Version     string
	Author      string
	Source      string
	SourceURL   string
	Enabled     bool
	SizeBytes   int64
	SHA256      string
	State       string
	InstalledAt time.Time
	InstalledBy string
}

func (db *DB) UpsertMod(ctx context.Context, mod Mod) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO mods
		(id, folder, name, display_name, version, author, source, source_url, enabled, size_bytes, sha256, state, installed_at, installed_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(folder) DO UPDATE SET
			name = excluded.name, display_name = excluded.display_name, version = excluded.version,
			author = excluded.author, enabled = excluded.enabled, size_bytes = excluded.size_bytes,
			sha256 = excluded.sha256, state = excluded.state`,
		mod.ID, mod.Folder, mod.Name, mod.DisplayName, mod.Version, mod.Author, mod.Source, mod.SourceURL,
		boolToInt(mod.Enabled), mod.SizeBytes, mod.SHA256, mod.State, mod.InstalledAt.Unix(), mod.InstalledBy)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "写入模组记录失败", err)
	}
	return nil
}

func (db *DB) ListMods(ctx context.Context) ([]Mod, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT id, folder, name, display_name, version, author, source, source_url,
		enabled, size_bytes, sha256, state, installed_at, installed_by FROM mods ORDER BY folder`)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询模组失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]Mod, 0)
	for rows.Next() {
		mod, err := scanMod(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, mod)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历模组失败", err)
	}
	return result, nil
}

func (db *DB) ModByID(ctx context.Context, id string) (Mod, error) {
	row := db.sql.QueryRowContext(ctx, `SELECT id, folder, name, display_name, version, author, source, source_url,
		enabled, size_bytes, sha256, state, installed_at, installed_by FROM mods WHERE id = ?`, id)
	return scanMod(row)
}

func (db *DB) ModByFolder(ctx context.Context, folder string) (Mod, error) {
	row := db.sql.QueryRowContext(ctx, `SELECT id, folder, name, display_name, version, author, source, source_url,
		enabled, size_bytes, sha256, state, installed_at, installed_by FROM mods WHERE folder = ?`, folder)
	return scanMod(row)
}

func (db *DB) SetModEnabled(ctx context.Context, id string, enabled bool) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE mods SET enabled = ?, state = ? WHERE id = ?`,
		boolToInt(enabled), modState(enabled), id)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新模组状态失败", err)
	}
	return nil
}

func (db *DB) DeleteMod(ctx context.Context, id string) error {
	if _, err := db.sql.ExecContext(ctx, `DELETE FROM mods WHERE id = ?`, id); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "删除模组记录失败", err)
	}
	return nil
}

func (db *DB) DeleteModsExcept(ctx context.Context, folders []string) error {
	if len(folders) == 0 {
		_, err := db.sql.ExecContext(ctx, `DELETE FROM mods`)
		if err != nil {
			return apperr.Wrap(apperr.CodeInternal, "清理模组记录失败", err)
		}
		return nil
	}
	query := `DELETE FROM mods WHERE folder NOT IN (?` + repeatPlaceholder(len(folders)-1) + `)`
	args := make([]any, 0, len(folders))
	for _, folder := range folders {
		args = append(args, folder)
	}
	if _, err := db.sql.ExecContext(ctx, query, args...); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "清理模组记录失败", err)
	}
	return nil
}

func modState(enabled bool) string {
	if enabled {
		return "installed"
	}
	return "disabled"
}

func repeatPlaceholder(count int) string {
	if count <= 0 {
		return ""
	}
	result := ""
	for i := 0; i < count; i++ {
		result += ", ?"
	}
	return result
}

func scanMod(row rowScanner) (Mod, error) {
	var (
		mod         Mod
		enabled     int
		installedAt int64
	)
	err := row.Scan(&mod.ID, &mod.Folder, &mod.Name, &mod.DisplayName, &mod.Version, &mod.Author,
		&mod.Source, &mod.SourceURL, &enabled, &mod.SizeBytes, &mod.SHA256, &mod.State, &installedAt, &mod.InstalledBy)
	if err != nil {
		if isNoRows(err) {
			return Mod{}, apperr.New(apperr.CodeNotFound, "模组不存在")
		}
		return Mod{}, apperr.Wrap(apperr.CodeInternal, "读取模组失败", err)
	}
	mod.Enabled = enabled != 0
	mod.InstalledAt = time.Unix(installedAt, 0)
	return mod, nil
}
