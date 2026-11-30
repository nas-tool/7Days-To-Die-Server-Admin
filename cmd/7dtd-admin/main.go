package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sort"
	"syscall"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/app"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
)

var version = "dev"

func main() {
	platform.EnableConsoleUTF8()
	configPath := flag.String("config", "", "配置文件路径，留空使用内置默认值")
	listen := flag.String("listen", "", "监听地址，覆盖配置文件")
	dataDir := flag.String("data-dir", "", "数据目录，覆盖配置文件")
	logLevel := flag.String("log-level", "", "日志级别：debug/info/warn/error")
	printVersion := flag.Bool("version", false, "打印版本号后退出")
	flag.Parse()

	if *printVersion {
		fmt.Println(version)
		return
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		reportFatal(err)
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}
	if *logLevel != "" {
		cfg.LogLevel = *logLevel
	}
	cfg.ResolveDefaults()
	if err := cfg.Validate(); err != nil {
		reportFatal(err)
	}

	logger := newLogger(cfg.LogLevel)
	application, err := app.New(cfg, version, logger)
	if err != nil {
		logFatal(logger, err)
	}
	defer func() {
		if err := application.Close(); err != nil {
			logger.Error("failed to close database", "err", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("panel starting",
		"version", version,
		"listen", cfg.Listen,
		"data_dir", cfg.DataDir,
		"driver", cfg.Driver.Kind,
		"database", application.DatabasePath())

	if err := application.Run(ctx); err != nil {
		logFatal(logger, err)
	}
	logger.Info("panel stopped")
}

func newLogger(level string) *slog.Logger {
	parsed := slog.LevelInfo
	switch level {
	case "debug":
		parsed = slog.LevelDebug
	case "warn":
		parsed = slog.LevelWarn
	case "error":
		parsed = slog.LevelError
	}
	handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: parsed})
	return slog.New(handler)
}

func reportFatal(err error) {
	fmt.Fprintf(os.Stderr, "failed to start: %s\n", apperr.LogText(err))
	var typed *apperr.Error
	if errors.As(err, &typed) {
		if fields, ok := typed.Details["fields"].(map[string]string); ok && len(fields) > 0 {
			keys := make([]string, 0, len(fields))
			for key := range fields {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				fmt.Fprintf(os.Stderr, "  %-28s %s\n", key, fields[key])
			}
		}
	}
	fmt.Fprintln(os.Stderr, "hint: use -config <file> or SEVEN_DAYS_ADMIN_* environment variables")
	os.Exit(1)
}

func logFatal(logger *slog.Logger, err error) {
	if apperr.Code(err) == apperr.CodeInternal {
		root := err
		for {
			next := errors.Unwrap(root)
			if next == nil {
				break
			}
			root = next
		}
		logger.Error("panel failed", "code", apperr.Code(err), "cause", root.Error())
		os.Exit(1)
	}
	logger.Error("panel failed", "error", apperr.LogText(err))
	os.Exit(1)
}
