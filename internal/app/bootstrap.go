package app

import (
	"context"
	"log/slog"
	"strings"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/auth"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const (
	defaultBootstrapUsername   = "admin"
	defaultBootstrapPassword   = "admin"
	bootstrapPasswordMinLength = 6
	bootstrapPasswordMaxLength = 128
)

func ensureInitialAdmin(ctx context.Context, cfg *config.Config, db *store.DB, service *auth.Service, logger *slog.Logger) error {
	count, err := db.CountUsers(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	username := strings.TrimSpace(cfg.Bootstrap.Username)
	if username == "" {
		username = defaultBootstrapUsername
	}
	password := cfg.Bootstrap.Password
	useDefault := strings.TrimSpace(password) == ""
	if useDefault {
		password = defaultBootstrapPassword
	} else if err := validateBootstrapPassword(password); err != nil {
		return err
	}
	if _, err := service.CreateInitialAdmin(ctx, username, password, true, "", "bootstrap"); err != nil {
		return err
	}
	logger.Info("initial super admin created",
		"username", username,
		"default_password", useDefault,
		"must_change_password", true)
	return nil
}

func validateBootstrapPassword(password string) error {
	if len(password) < bootstrapPasswordMinLength {
		return apperr.Newf(apperr.CodeValidationFailed, "bootstrap.password must be at least %d characters", bootstrapPasswordMinLength)
	}
	if len(password) > bootstrapPasswordMaxLength {
		return apperr.Newf(apperr.CodeValidationFailed, "bootstrap.password must be at most %d characters", bootstrapPasswordMaxLength)
	}
	return nil
}
