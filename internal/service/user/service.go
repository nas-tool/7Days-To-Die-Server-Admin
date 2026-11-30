package user

import (
	"context"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/auth"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

type Service struct {
	env *env.Env
}

type CreateRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

type UpdateRequest struct {
	Role     *string `json:"role"`
	Disabled *bool   `json:"disabled"`
	Password *string `json:"password"`
}

func New(environment *env.Env) *Service {
	return &Service{env: environment}
}

func (s *Service) List(ctx context.Context) ([]store.User, error) {
	return s.env.DB.ListUsers(ctx)
}

func (s *Service) Create(ctx context.Context, request CreateRequest, actorID string) (store.User, error) {
	username := strings.TrimSpace(request.Username)
	if err := auth.ValidateUsername(username); err != nil {
		return store.User{}, err
	}
	if err := auth.ValidatePassword(username, request.Password); err != nil {
		return store.User{}, err
	}
	if err := validateRole(request.Role); err != nil {
		return store.User{}, err
	}
	passwordHash, err := auth.HashPassword(request.Password)
	if err != nil {
		return store.User{}, err
	}
	now := time.Now().UTC()
	user := store.User{
		ID:           store.NewID(),
		Username:     username,
		PasswordHash: passwordHash,
		Role:         request.Role,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.env.DB.CreateUser(ctx, user); err != nil {
		return store.User{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionUserCreate,
		TargetType: "user",
		TargetID:   user.ID,
		Detail:     map[string]any{"username": username, "role": request.Role},
	})
	return user, nil
}

func (s *Service) Update(ctx context.Context, id, actorID string, request UpdateRequest) (store.User, error) {
	user, err := s.env.DB.UserByID(ctx, id)
	if err != nil {
		return store.User{}, err
	}
	now := time.Now().UTC()
	if request.Role != nil {
		if err := validateRole(*request.Role); err != nil {
			return store.User{}, err
		}
		if user.Role == auth.RoleSuper && *request.Role != auth.RoleSuper {
			remaining, err := s.env.DB.CountActiveSuperAdmins(ctx)
			if err != nil {
				return store.User{}, err
			}
			if remaining <= 1 {
				return store.User{}, apperr.New(apperr.CodeLastSuperAdmin, "不能降级最后一个超级管理员")
			}
		}
		if err := s.env.DB.SetUserRole(ctx, id, *request.Role, now); err != nil {
			return store.User{}, err
		}
	}
	if request.Disabled != nil {
		if *request.Disabled && user.Username == "admin" {
			return store.User{}, apperr.New(apperr.CodeValidationFailed, "内置 admin 账号不允许禁用")
		}
		if *request.Disabled && user.Role == auth.RoleSuper {
			remaining, err := s.env.DB.CountActiveSuperAdmins(ctx)
			if err != nil {
				return store.User{}, err
			}
			if remaining <= 1 {
				return store.User{}, apperr.New(apperr.CodeLastSuperAdmin, "不能禁用最后一个超级管理员")
			}
		}
		if err := s.env.DB.SetUserDisabled(ctx, id, *request.Disabled, now); err != nil {
			return store.User{}, err
		}
		if *request.Disabled {
			if err := s.env.DB.RevokeUserSessions(ctx, id, "", now); err != nil {
				return store.User{}, err
			}
		}
	}
	if request.Password != nil && *request.Password != "" {
		if err := auth.ValidatePassword(user.Username, *request.Password); err != nil {
			return store.User{}, err
		}
		passwordHash, err := auth.HashPassword(*request.Password)
		if err != nil {
			return store.User{}, err
		}
		if err := s.env.DB.UpdatePassword(ctx, id, passwordHash, now); err != nil {
			return store.User{}, err
		}
		if err := s.env.DB.RevokeUserSessions(ctx, id, "", now); err != nil {
			return store.User{}, err
		}
	}
	updated, err := s.env.DB.UserByID(ctx, id)
	if err != nil {
		return store.User{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "user.update",
		TargetType: "user",
		TargetID:   id,
		Detail:     map[string]any{"username": updated.Username, "role": updated.Role, "disabled": updated.Disabled},
	})
	return updated, nil
}

func (s *Service) Delete(ctx context.Context, id, actorID string) error {
	user, err := s.env.DB.UserByID(ctx, id)
	if err != nil {
		return err
	}
	if user.Role == auth.RoleSuper {
		remaining, err := s.env.DB.CountActiveSuperAdmins(ctx)
		if err != nil {
			return err
		}
		if remaining <= 1 {
			return apperr.New(apperr.CodeLastSuperAdmin, "不能删除最后一个超级管理员")
		}
	}
	if err := s.env.DB.DeleteUser(ctx, id); err != nil {
		return err
	}
	_ = s.env.DB.RevokeUserSessions(ctx, id, "", time.Now().UTC())
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "user.delete",
		TargetType: "user",
		TargetID:   id,
		Detail:     map[string]any{"username": user.Username},
	})
}

func (s *Service) RevokeSessions(ctx context.Context, id, actorID string) error {
	user, err := s.env.DB.UserByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.env.DB.RevokeUserSessions(ctx, id, "", time.Now().UTC()); err != nil {
		return err
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "user.sessions_revoke",
		TargetType: "user",
		TargetID:   id,
		Detail:     map[string]any{"username": user.Username},
	})
}

func validateRole(role string) error {
	switch role {
	case auth.RoleSuper, auth.RoleOps, auth.RoleGame:
		return nil
	default:
		return apperr.New(apperr.CodeValidationFailed, "角色不合法").WithField("role", "只能是 super/ops/game")
	}
}
