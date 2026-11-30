package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const (
	RoleSuper = "super"
	RoleOps   = "ops"
	RoleGame  = "game"

	PermServerControl  = "server.control"
	PermConfigEdit     = "config.edit"
	PermBackupCreate   = "backup.create"
	PermBackupRestore  = "backup.restore"
	PermModManage      = "mod.manage"
	PermPlayerControl  = "player.control"
	PermConsoleSend    = "console.send"
	PermPlatformManage = "platform.manage"
	PermAuditView      = "audit.view"
)

type Clock func() time.Time

type Service struct {
	db          *store.DB
	clock       Clock
	ttl         time.Duration
	rememberTTL time.Duration
}

type Principal struct {
	User        store.User
	SessionID   string
	Permissions []string
}

type LoginResult struct {
	Token     string
	ExpiresAt time.Time
	Principal Principal
}

func NewService(db *store.DB, ttl, rememberTTL time.Duration, clock Clock) *Service {
	if clock == nil {
		clock = time.Now
	}
	return &Service{db: db, clock: clock, ttl: ttl, rememberTTL: rememberTTL}
}

func (s *Service) now() time.Time {
	return s.clock().UTC()
}

func (s *Service) Login(ctx context.Context, username, password, ip, userAgent string, remember bool) (LoginResult, error) {
	user, err := s.db.UserByUsername(ctx, username)
	if err != nil {
		return LoginResult{}, apperr.New(apperr.CodeInvalidCredentials, "账号或密码错误")
	}
	matched, err := VerifyPassword(user.PasswordHash, password)
	if err != nil {
		return LoginResult{}, err
	}
	if !matched {
		return LoginResult{}, apperr.New(apperr.CodeInvalidCredentials, "账号或密码错误")
	}
	if user.Disabled {
		return LoginResult{}, apperr.New(apperr.CodeAccountDisabled, "账号已被禁用")
	}
	token, tokenHash, err := newToken()
	if err != nil {
		return LoginResult{}, err
	}
	now := s.now()
	ttl := s.ttl
	if remember {
		ttl = s.rememberTTL
	}
	session := store.Session{
		ID:         store.NewID(),
		UserID:     user.ID,
		TokenHash:  tokenHash,
		IP:         ip,
		UserAgent:  userAgent,
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now.Add(ttl),
	}
	if err := s.db.CreateSession(ctx, session); err != nil {
		return LoginResult{}, err
	}
	if err := s.db.UpdateLastLogin(ctx, user.ID, now); err != nil {
		return LoginResult{}, err
	}
	user.LastLoginAt = &now
	return LoginResult{
		Token:     token,
		ExpiresAt: session.ExpiresAt,
		Principal: Principal{User: user, SessionID: session.ID, Permissions: PermissionsFor(user.Role)},
	}, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	if token == "" {
		return Principal{}, apperr.New(apperr.CodeUnauthenticated, "未登录")
	}
	session, err := s.db.SessionByTokenHash(ctx, hashToken(token))
	if err != nil {
		return Principal{}, apperr.New(apperr.CodeUnauthenticated, "登录状态已失效")
	}
	now := s.now()
	if !session.Active(now) {
		return Principal{}, apperr.New(apperr.CodeUnauthenticated, "登录状态已失效")
	}
	user, err := s.db.UserByID(ctx, session.UserID)
	if err != nil {
		return Principal{}, apperr.New(apperr.CodeUnauthenticated, "登录状态已失效")
	}
	if user.Disabled {
		return Principal{}, apperr.New(apperr.CodeAccountDisabled, "账号已被禁用")
	}
	if now.Sub(session.LastSeenAt) > time.Minute {
		if err := s.db.TouchSession(ctx, session.ID, now); err != nil {
			return Principal{}, err
		}
	}
	return Principal{User: user, SessionID: session.ID, Permissions: PermissionsFor(user.Role)}, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	session, err := s.db.SessionByTokenHash(ctx, hashToken(token))
	if err != nil {
		return nil
	}
	return s.db.RevokeSession(ctx, session.ID, s.now())
}

func (s *Service) CreateInitialAdmin(ctx context.Context, username, password string, mustChange bool, ip, userAgent string) (store.User, error) {
	count, err := s.db.CountUsers(ctx)
	if err != nil {
		return store.User{}, err
	}
	if count > 0 {
		return store.User{}, apperr.New(apperr.CodeSetupCompleted, "面板已初始化")
	}
	if err := ValidateUsername(username); err != nil {
		return store.User{}, err
	}
	if !mustChange {
		if err := ValidatePassword(username, password); err != nil {
			return store.User{}, err
		}
	}
	passwordHash, err := HashPassword(password)
	if err != nil {
		return store.User{}, err
	}
	now := s.now()
	user := store.User{
		ID:                 store.NewID(),
		Username:           username,
		PasswordHash:       passwordHash,
		Role:               RoleSuper,
		MustChangePassword: mustChange,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.db.CreateUser(ctx, user); err != nil {
		return store.User{}, err
	}
	return user, nil
}

func (s *Service) ChangePassword(ctx context.Context, userID, currentSessionID, oldPassword, newPassword string) error {
	user, err := s.db.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	matched, err := VerifyPassword(user.PasswordHash, oldPassword)
	if err != nil {
		return err
	}
	if !matched {
		return apperr.New(apperr.CodeInvalidCredentials, "当前密码不正确")
	}
	if err := ValidatePassword(user.Username, newPassword); err != nil {
		return err
	}
	passwordHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	now := s.now()
	if err := s.db.UpdatePassword(ctx, user.ID, passwordHash, now); err != nil {
		return err
	}
	return s.db.RevokeUserSessions(ctx, user.ID, currentSessionID, now)
}

func newToken() (string, string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", apperr.Wrap(apperr.CodeInternal, "生成会话令牌失败", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	return token, hashToken(token), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
