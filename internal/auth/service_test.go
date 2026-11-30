package auth

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const testPassword = "Sup3rSecret!2026"

func newTestService(t *testing.T) (*Service, *store.DB) {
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
	return NewService(db, time.Hour, 24*time.Hour, nil), db
}

func TestCreateInitialAdmin_WhenFirst_ExpectSuperRole(t *testing.T) {
	service, _ := newTestService(t)
	user, err := service.CreateInitialAdmin(context.Background(), "admin", testPassword, false, "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("创建初始管理员失败: %v", err)
	}
	if user.Role != RoleSuper {
		t.Fatalf("初始账号角色应为 super，实际 %s", user.Role)
	}
}

func TestCreateInitialAdmin_WhenAlreadyInitialized_ExpectConflict(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.CreateInitialAdmin(context.Background(), "admin", testPassword, false, "127.0.0.1", "test"); err != nil {
		t.Fatalf("首次创建失败: %v", err)
	}
	_, err := service.CreateInitialAdmin(context.Background(), "admin2", testPassword, false, "127.0.0.1", "test")
	if err == nil {
		t.Fatal("重复初始化应被拒绝")
	}
	if !apperr.Is(err, apperr.CodeSetupCompleted) {
		t.Fatalf("错误码应为 SETUP_COMPLETED，实际 %s", apperr.Code(err))
	}
}

func TestLogin_WhenCredentialsValid_ExpectSession(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.CreateInitialAdmin(context.Background(), "admin", testPassword, false, "127.0.0.1", "test"); err != nil {
		t.Fatalf("创建初始管理员失败: %v", err)
	}
	result, err := service.Login(context.Background(), "admin", testPassword, "127.0.0.1", "test", false)
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if result.Token == "" {
		t.Fatal("登录应返回会话令牌")
	}
	if !HasPermission(result.Principal.Permissions, PermPlatformManage) {
		t.Fatal("超级管理员应拥有平台管理权限")
	}
	principal, err := service.Authenticate(context.Background(), result.Token)
	if err != nil {
		t.Fatalf("校验会话失败: %v", err)
	}
	if principal.User.Username != "admin" {
		t.Fatalf("会话用户应为 admin，实际 %s", principal.User.Username)
	}
}

func TestLogin_WhenPasswordWrong_ExpectInvalidCredentials(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.CreateInitialAdmin(context.Background(), "admin", testPassword, false, "127.0.0.1", "test"); err != nil {
		t.Fatalf("创建初始管理员失败: %v", err)
	}
	_, err := service.Login(context.Background(), "admin", "WrongPassword123", "127.0.0.1", "test", false)
	if err == nil {
		t.Fatal("错误密码应被拒绝")
	}
	if !apperr.Is(err, apperr.CodeInvalidCredentials) {
		t.Fatalf("错误码应为 INVALID_CREDENTIALS，实际 %s", apperr.Code(err))
	}
}

func TestLogin_WhenUserMissing_ExpectInvalidCredentials(t *testing.T) {
	service, _ := newTestService(t)
	_, err := service.Login(context.Background(), "ghost", testPassword, "127.0.0.1", "test", false)
	if !apperr.Is(err, apperr.CodeInvalidCredentials) {
		t.Fatalf("不存在的账号应返回 INVALID_CREDENTIALS，实际 %s", apperr.Code(err))
	}
}

func TestLogin_WhenUserDisabled_ExpectAccountDisabled(t *testing.T) {
	service, db := newTestService(t)
	user, err := service.CreateInitialAdmin(context.Background(), "admin", testPassword, false, "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("创建初始管理员失败: %v", err)
	}
	if err := db.SetUserDisabled(context.Background(), user.ID, true, time.Now()); err != nil {
		t.Fatalf("禁用账号失败: %v", err)
	}
	_, err = service.Login(context.Background(), "admin", testPassword, "127.0.0.1", "test", false)
	if !apperr.Is(err, apperr.CodeAccountDisabled) {
		t.Fatalf("禁用账号应返回 ACCOUNT_DISABLED，实际 %s", apperr.Code(err))
	}
}

func TestAuthenticate_WhenTokenUnknown_ExpectUnauthenticated(t *testing.T) {
	service, _ := newTestService(t)
	_, err := service.Authenticate(context.Background(), "unknown-token")
	if !apperr.Is(err, apperr.CodeUnauthenticated) {
		t.Fatalf("未知令牌应返回 UNAUTHENTICATED，实际 %s", apperr.Code(err))
	}
}

func TestLogout_WhenCalled_ExpectTokenRevoked(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.CreateInitialAdmin(context.Background(), "admin", testPassword, false, "127.0.0.1", "test"); err != nil {
		t.Fatalf("创建初始管理员失败: %v", err)
	}
	result, err := service.Login(context.Background(), "admin", testPassword, "127.0.0.1", "test", false)
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if err := service.Logout(context.Background(), result.Token); err != nil {
		t.Fatalf("注销失败: %v", err)
	}
	if _, err := service.Authenticate(context.Background(), result.Token); err == nil {
		t.Fatal("注销后令牌不应再有效")
	}
}

func TestChangePassword_WhenCalled_ExpectOtherSessionsRevoked(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.CreateInitialAdmin(context.Background(), "admin", testPassword, false, "127.0.0.1", "test"); err != nil {
		t.Fatalf("创建初始管理员失败: %v", err)
	}
	first, err := service.Login(context.Background(), "admin", testPassword, "10.0.0.1", "test", false)
	if err != nil {
		t.Fatalf("第一次登录失败: %v", err)
	}
	second, err := service.Login(context.Background(), "admin", testPassword, "10.0.0.2", "test", false)
	if err != nil {
		t.Fatalf("第二次登录失败: %v", err)
	}
	newPassword := "N3wSecret!2026"
	if err := service.ChangePassword(context.Background(), first.Principal.User.ID, first.Principal.SessionID, testPassword, newPassword); err != nil {
		t.Fatalf("修改密码失败: %v", err)
	}
	if _, err := service.Authenticate(context.Background(), second.Token); err == nil {
		t.Fatal("修改密码后其他会话应失效")
	}
	if _, err := service.Authenticate(context.Background(), first.Token); err != nil {
		t.Fatalf("当前会话不应失效: %v", err)
	}
	if _, err := service.Login(context.Background(), "admin", newPassword, "127.0.0.1", "test", false); err != nil {
		t.Fatalf("新密码登录失败: %v", err)
	}
}

func TestPermissionsFor_WhenRoleGame_ExpectLimited(t *testing.T) {
	permissions := PermissionsFor(RoleGame)
	if HasPermission(permissions, PermServerControl) {
		t.Fatal("游戏管理员不应拥有启停服务器权限")
	}
	if !HasPermission(permissions, PermPlayerControl) {
		t.Fatal("游戏管理员应拥有玩家管理权限")
	}
	if len(PermissionsFor("unknown")) != 0 {
		t.Fatal("未知角色不应拥有任何权限")
	}
}
