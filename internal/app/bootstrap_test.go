package app

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/auth"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

func newBootstrapFixture(t *testing.T) (*store.DB, *auth.Service, *slog.Logger) {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("执行迁移失败: %v", err)
	}
	service := auth.NewService(db, time.Hour, 24*time.Hour, nil)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return db, service, logger
}

func TestEnsureInitialAdmin_WhenNoConfig_ExpectDefaultAdmin(t *testing.T) {
	db, service, logger := newBootstrapFixture(t)
	cfg := config.Defaults()
	cfg.Bootstrap.Username = ""
	cfg.Bootstrap.Password = ""
	if err := ensureInitialAdmin(context.Background(), &cfg, db, service, logger); err != nil {
		t.Fatalf("创建初始管理员失败: %v", err)
	}
	user, err := db.UserByUsername(context.Background(), "admin")
	if err != nil {
		t.Fatalf("应创建 admin 账号: %v", err)
	}
	if !user.MustChangePassword {
		t.Fatal("默认账号应标记为必须修改密码")
	}
	matched, err := auth.VerifyPassword(user.PasswordHash, "admin")
	if err != nil || !matched {
		t.Fatalf("默认密码应为 admin: matched=%v err=%v", matched, err)
	}
}

func TestEnsureInitialAdmin_WhenCustomPassword_ExpectMustChange(t *testing.T) {
	db, service, logger := newBootstrapFixture(t)
	cfg := config.Defaults()
	cfg.Bootstrap.Username = "ops"
	cfg.Bootstrap.Password = "MyPass2026"
	if err := ensureInitialAdmin(context.Background(), &cfg, db, service, logger); err != nil {
		t.Fatalf("创建初始管理员失败: %v", err)
	}
	user, err := db.UserByUsername(context.Background(), "ops")
	if err != nil {
		t.Fatalf("应创建 ops 账号: %v", err)
	}
	if !user.MustChangePassword {
		t.Fatal("首次创建的账号应标记为必须修改密码")
	}
}

func TestEnsureInitialAdmin_WhenPasswordTooShort_ExpectError(t *testing.T) {
	db, service, logger := newBootstrapFixture(t)
	cfg := config.Defaults()
	cfg.Bootstrap.Username = "admin"
	cfg.Bootstrap.Password = "abc12"
	if err := ensureInitialAdmin(context.Background(), &cfg, db, service, logger); err == nil {
		t.Fatal("少于 6 位的密码应被拒绝")
	}
	count, err := db.CountUsers(context.Background())
	if err != nil {
		t.Fatalf("统计账号失败: %v", err)
	}
	if count != 0 {
		t.Fatalf("校验失败不应创建账号，实际 %d", count)
	}
}

func TestEnsureInitialAdmin_WhenUsersExist_ExpectNoop(t *testing.T) {
	db, service, logger := newBootstrapFixture(t)
	cfg := config.Defaults()
	cfg.Bootstrap.Password = ""
	if err := ensureInitialAdmin(context.Background(), &cfg, db, service, logger); err != nil {
		t.Fatalf("创建初始管理员失败: %v", err)
	}
	cfg.Bootstrap.Username = "second"
	if err := ensureInitialAdmin(context.Background(), &cfg, db, service, logger); err != nil {
		t.Fatalf("已有账号时不应报错: %v", err)
	}
	count, err := db.CountUsers(context.Background())
	if err != nil {
		t.Fatalf("统计账号失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("已有账号时不应再创建，实际 %d", count)
	}
}
