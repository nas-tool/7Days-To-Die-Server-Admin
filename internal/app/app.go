package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/auth"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver/native"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/gamecatalog"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/httpapi"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/scheduler"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/backup"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/configsvc"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/gift"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/mod"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/player"
	gamesrv "github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/server"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/settings"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/update"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/user"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/whitelist"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/worldmap"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/web"
)

type App struct {
	cfg           *config.Config
	logger        *slog.Logger
	db            *store.DB
	httpServer    *http.Server
	telnet        *game.Client
	gameService   *gamesrv.Service
	jobManager    *jobs.Manager
	taskScheduler *scheduler.Scheduler
	daemonStop    context.CancelFunc
	closeOnce     sync.Once
	closeErr      error
}

func resolveDriverPaths(cfg *config.Config) error {
	if strings.TrimSpace(cfg.Driver.Native.InstallDir) == "" {
		return nil
	}
	installDir, err := filepath.Abs(cfg.Driver.Native.InstallDir)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "解析服务端安装目录失败", err)
	}
	cfg.Driver.Native.InstallDir = installDir
	if strings.TrimSpace(cfg.Driver.Native.UserDataDir) == "" {
		return nil
	}
	userDataDir, err := filepath.Abs(cfg.Driver.Native.UserDataDir)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "解析存档目录失败", err)
	}
	cfg.Driver.Native.UserDataDir = userDataDir
	return nil
}

func New(cfg *config.Config, version string, logger *slog.Logger) (*App, error) {
	if logger == nil {
		return nil, apperr.New(apperr.CodeInternal, "日志组件未初始化")
	}
	ctx := context.Background()
	dataDir, err := cfg.AbsDataDir()
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "解析数据目录失败", err)
	}
	if err := resolveDriverPaths(cfg); err != nil {
		return nil, err
	}
	backupDir := cfg.Backup.Dir
	if backupDir == "" {
		backupDir = filepath.Join(dataDir, "backups")
	} else {
		backupDir, err = filepath.Abs(backupDir)
		if err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "解析备份目录失败", err)
		}
	}
	logDir := filepath.Join(dataDir, "logs")
	runDir := filepath.Join(dataDir, "run")
	for _, dir := range []string{dataDir, logDir, runDir, backupDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "创建运行目录失败", err).WithField("path", dir)
		}
	}

	db, err := store.Open(ctx, filepath.Join(dataDir, "panel.db"))
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}

	bus := events.NewBus()
	jobManager := jobs.NewManager(db, bus, 2)
	if affected, err := jobManager.Recover(ctx); err != nil {
		logger.Warn("failed to recover interrupted jobs", "err", apperr.LogText(err))
	} else if affected > 0 {
		logger.Info("marked interrupted jobs from previous run", "count", affected)
	}

	telnet := game.NewClient(cfg.Telnet.Addr, cfg.Telnet.Password,
		cfg.Telnet.DialTimeout.Value(), cfg.Telnet.CommandTimeout.Value())
	gameDriver := native.New(native.Options{
		InstallDir:     cfg.Driver.Native.InstallDir,
		UserDataDir:    cfg.Driver.Native.UserDataDir,
		Executable:     cfg.Driver.Native.Executable,
		ExtraArgs:      cfg.Driver.Native.ExtraArgs,
		DataDir:        dataDir,
		LogDir:         logDir,
		RunDir:         runDir,
		Branch:         cfg.SteamCMD.Branch,
		SteamCMDPath:   cfg.SteamCMD.Path,
		SteamCMDMirror: cfg.SteamCMD.DownloadMirror,
	})

	recorder := audit.NewRecorder(db, nil)
	authService := auth.NewService(db, cfg.Session.TTL.Value(), cfg.Session.RememberTTL.Value(), nil)
	if err := ensureInitialAdmin(ctx, cfg, db, authService, logger); err != nil {
		_ = db.Close()
		return nil, err
	}
	environment := &env.Env{
		Config:    cfg,
		DB:        db,
		Audit:     recorder,
		Jobs:      jobManager,
		Events:    bus,
		Driver:    gameDriver,
		Telnet:    telnet,
		Platform:  platform.Current(),
		DataDir:   dataDir,
		LogDir:    logDir,
		BackupDir: backupDir,
		Version:   version,
	}

	gameService := gamesrv.New(environment)
	configService := configsvc.New(environment)
	backupService := backup.New(environment, gameService)
	playerService := player.New(environment)
	modService := mod.New(environment)
	settingsService := settings.New(environment)
	userService := user.New(environment)
	worldService := worldmap.New(environment)
	catalogService := gamecatalog.New(environment)
	giftService := gift.New(environment)
	whitelistService := whitelist.New(environment)
	updateService := update.New(environment)

	gameService.SetBeforeUpdateHook(func(hookCtx context.Context, actorID, note string) error {
		return backupService.CreateBeforeUpdate(hookCtx, actorID, note)
	})

	playerService.SetJoinHook(func(hookCtx context.Context, steamID string, entityID int, name string) {
		giftService.AutoJoin(hookCtx, steamID, entityID, name)
	})
	playerService.StartWatcher(ctx)

	taskScheduler := scheduler.New(db, logger)
	taskScheduler.Register(scheduler.KindBackup, func(runCtx context.Context, options map[string]any) error {
		policy, err := backupService.Policy(runCtx)
		if err != nil {
			return err
		}
		stopFirst := policy.StopBeforeBackup
		if value, ok := options["stop_server"].(bool); ok {
			stopFirst = value
		}
		_, err = backupService.Create(runCtx, "system", "定时备份", "scheduled", stopFirst)
		return err
	})
	taskScheduler.Register(scheduler.KindRestart, func(runCtx context.Context, options map[string]any) error {
		_, err := gameService.Restart(runCtx, "system")
		return err
	})
	taskScheduler.Register(scheduler.KindUpdate, func(runCtx context.Context, options map[string]any) error {
		branch := cfg.SteamCMD.Branch
		if value, ok := options["branch"].(string); ok && value != "" {
			branch = value
		}
		_, err := gameService.Update(runCtx, "system", branch, cfg.SteamCMD.BackupBeforeUpdate)
		return err
	})
	taskScheduler.Register(scheduler.KindVerify, func(runCtx context.Context, options map[string]any) error {
		_, err := gameService.Verify(runCtx, "system")
		return err
	})
	if err := taskScheduler.EnsureDefaults(ctx, cfg); err != nil {
		logger.Warn("failed to initialize default schedules", "err", apperr.LogText(err))
	}

	storedTelnet := settingsService.LoadTelnet(ctx)
	if storedTelnet.Addr != "" && (storedTelnet.Addr != cfg.Telnet.Addr || storedTelnet.Password != cfg.Telnet.Password) {
		telnet.Reconfigure(storedTelnet.Addr, storedTelnet.Password)
	}

	handler := httpapi.New(httpapi.Deps{
		Config:        cfg,
		Logger:        logger,
		Version:       version,
		Driver:        gameDriver,
		Telnet:        telnet,
		DB:            db,
		Auth:          authService,
		Audit:         recorder,
		Assets:        web.Dist(),
		StartedAt:     time.Now(),
		Server:        gameService,
		ConfigService: configService,
		Backup:        backupService,
		Player:        playerService,
		Mod:           modService,
		Catalog:       catalogService,
		Settings:      settingsService,
		Users:         userService,
		Jobs:          jobManager,
		Events:        bus,
		Scheduler:     taskScheduler,
		World:         worldService,
		Gift:          giftService,
		Whitelist:     whitelistService,
		Update:        updateService,
	})

	httpServer := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	return &App{
		cfg:           cfg,
		logger:        logger,
		db:            db,
		httpServer:    httpServer,
		telnet:        telnet,
		gameService:   gameService,
		jobManager:    jobManager,
		taskScheduler: taskScheduler,
	}, nil
}

func (a *App) Run(ctx context.Context) error {
	daemonCtx, cancel := context.WithCancel(ctx)
	a.daemonStop = cancel
	a.httpServer.BaseContext = func(net.Listener) context.Context {
		return daemonCtx
	}
	a.gameService.StartDaemon(daemonCtx)
	go a.taskScheduler.Run(daemonCtx)

	errCh := make(chan error, 1)
	go func() {
		if err := a.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	var runErr error
	select {
	case <-ctx.Done():
		a.logger.Info("shutdown signal received, closing panel")
	case err := <-errCh:
		runErr = apperr.Wrap(apperr.CodeInternal, "面板监听失败", err)
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := a.httpServer.Shutdown(shutdownCtx); err != nil {
		a.logger.Warn("failed to shut down http server", "err", apperr.LogText(err))
	}
	cancel()
	if a.cfg.Lifecycle.StopGameOnExit {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), a.cfg.Health.ShutdownTimeout.Value())
		if err := a.gameService.StopSync(stopCtx, "system", false); err != nil {
			a.logger.Warn("failed to stop game service on exit", "err", apperr.LogText(err))
		}
		stopCancel()
	}
	if err := a.telnet.Close(); err != nil {
		a.logger.Warn("failed to close telnet connection", "err", apperr.LogText(err))
	}
	return runErr
}

func (a *App) Close() error {
	a.closeOnce.Do(func() {
		if a.daemonStop != nil {
			a.daemonStop()
		}
		a.closeErr = a.db.Close()
	})
	return a.closeErr
}

func (a *App) DatabasePath() string {
	return a.db.Path()
}
