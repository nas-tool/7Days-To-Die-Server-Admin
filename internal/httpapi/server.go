package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/auth"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/gamecatalog"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/scheduler"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/backup"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/configsvc"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/gift"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/mod"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/player"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/server"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/settings"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/update"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/user"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/whitelist"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/worldmap"
)

type Deps struct {
	Config        *config.Config
	Logger        *slog.Logger
	Version       string
	Driver        driver.Driver
	Telnet        *game.Client
	DB            *store.DB
	Auth          *auth.Service
	Audit         *audit.Recorder
	Assets        fs.FS
	Platform      platform.Platform
	StartedAt     time.Time
	Server        *server.Service
	ConfigService *configsvc.Service
	Backup        *backup.Service
	Player        *player.Service
	Mod           *mod.Service
	Catalog       *gamecatalog.Service
	Settings      *settings.Service
	Users         *user.Service
	Jobs          *jobs.Manager
	Events        *events.Bus
	Scheduler     *scheduler.Scheduler
	World         *worldmap.Service
	Gift          *gift.Service
	Whitelist     *whitelist.Service
	Update        *update.Service
}

type Server struct {
	deps    Deps
	handler http.Handler
}

func New(deps Deps) *Server {
	validateDeps(deps)
	if deps.Platform == nil {
		deps.Platform = platform.Current()
	}
	if deps.StartedAt.IsZero() {
		deps.StartedAt = time.Now()
	}
	instance := &Server{deps: deps}
	instance.handler = instance.routes()
	return instance
}

func validateDeps(deps Deps) {
	missing := make([]string, 0, 16)
	if deps.Config == nil {
		missing = append(missing, "Config")
	}
	if deps.Logger == nil {
		missing = append(missing, "Logger")
	}
	if deps.DB == nil {
		missing = append(missing, "DB")
	}
	if deps.Auth == nil {
		missing = append(missing, "Auth")
	}
	if deps.Audit == nil {
		missing = append(missing, "Audit")
	}
	if deps.Assets == nil {
		missing = append(missing, "Assets")
	}
	if deps.Driver == nil {
		missing = append(missing, "Driver")
	}
	if deps.Telnet == nil {
		missing = append(missing, "Telnet")
	}
	if deps.Server == nil {
		missing = append(missing, "Server")
	}
	if deps.ConfigService == nil {
		missing = append(missing, "ConfigService")
	}
	if deps.Backup == nil {
		missing = append(missing, "Backup")
	}
	if deps.Player == nil {
		missing = append(missing, "Player")
	}
	if deps.Mod == nil {
		missing = append(missing, "Mod")
	}
	if deps.Settings == nil {
		missing = append(missing, "Settings")
	}
	if deps.Users == nil {
		missing = append(missing, "Users")
	}
	if deps.Jobs == nil {
		missing = append(missing, "Jobs")
	}
	if deps.Events == nil {
		missing = append(missing, "Events")
	}
	if deps.Scheduler == nil {
		missing = append(missing, "Scheduler")
	}
	if deps.World == nil {
		missing = append(missing, "World")
	}
	if len(missing) > 0 {
		panic("httpapi: 装配缺少必需依赖 " + strings.Join(missing, ", "))
	}
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) routes() http.Handler {
	router := chi.NewRouter()
	router.Use(s.withRequestID)
	router.Use(s.withRecovery)
	router.Use(s.withLogging)
	router.Get("/healthz", s.handleHealth)
	router.Get("/readyz", s.handleReady)

	router.Route("/api/v1", func(api chi.Router) {
		api.Use(s.withCSRF)
		api.Get("/meta", s.handleMeta)
		api.Get("/public/status", s.handlePublicStatus)
		api.Get("/setup/status", s.handleSetupStatus)
		api.Post("/auth/login", s.handleLogin)

		api.Group(func(private chi.Router) {
			private.Use(s.withSession)
			private.Get("/auth/me", s.handleMe)
			private.Post("/auth/logout", s.handleLogout)
			private.Post("/auth/password", s.handleChangePassword)

			private.Get("/dashboard", s.handleDashboard)
			private.Get("/server", s.handleServer)
			private.Get("/server/version", s.handleServerVersion)
			private.Get("/metrics", s.handleMetrics)
			private.Get("/system/resources", s.handleSystemResources)
			private.Get("/game/time", s.handleGameTime)
			private.With(s.requirePermission(auth.PermServerControl)).Post("/server/start", s.handleServerStart)
			private.With(s.requirePermission(auth.PermServerControl)).Post("/server/stop", s.handleServerStop)
			private.With(s.requirePermission(auth.PermServerControl)).Post("/server/restart", s.handleServerRestart)
			private.With(s.requirePermission(auth.PermServerControl)).Post("/server/update", s.handleServerUpdate)
			private.With(s.requirePermission(auth.PermServerControl)).Post("/server/verify", s.handleServerVerify)
			private.With(s.requirePermission(auth.PermServerControl)).Post("/server/install", s.handleServerInstall)

			private.Get("/config", s.handleConfig)
			private.Get("/config/raw", s.handleConfigRaw)
			private.Get("/config/snapshot", s.handleConfigSnapshot)
			private.Get("/config/schema", s.handleConfigSchema)
			private.Get("/config/sandbox", s.handleConfigSandbox)
			private.With(s.requirePermission(auth.PermConfigEdit)).Patch("/config/sandbox", s.handleConfigSandboxPatch)
			private.With(s.requirePermission(auth.PermConfigEdit)).Patch("/config", s.handleConfigPatch)
			private.With(s.requirePermission(auth.PermConfigEdit)).Post("/config/revert", s.handleConfigRevert)
			private.Get("/config/presets", s.handleConfigPresets)
			private.With(s.requirePermission(auth.PermConfigEdit)).Post("/config/presets/{preset}", s.handleConfigApplyPreset)
			private.Get("/config/template", s.handleConfigTemplate)
			private.With(s.requirePermission(auth.PermConfigEdit)).Post("/config/template", s.handleConfigCreateFromTemplate)

			private.Get("/chat/history", s.handleChatHistory)
			private.Get("/logs/history", s.handleLogHistory)
			private.Get("/logs/stream", s.handleLogStream)
			private.Get("/logs/files", s.handleLogFiles)
			private.Get("/logs/files/{name}/download", s.handleLogFileDownload)
			private.With(s.requirePermission(auth.PermConsoleSend)).Post("/console/commands", s.handleConsole)
			private.Get("/console/templates", s.handleConsoleTemplates)
			private.Get("/console/history", s.handleConsoleHistory)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/console/raw", s.handleConsoleRaw)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/console/raw/entrance", s.handleRawEntrance)

			private.Get("/players", s.handlePlayers)
			private.Get("/players/online", s.handlePlayersOnline)
			private.Get("/players/{steam_id}", s.handlePlayerDetail)
			private.Get("/players/{steam_id}/profile", s.handlePlayerProfile)
			private.With(s.requirePermission(auth.PermPlayerControl)).Patch("/players/{steam_id}/tags", s.handlePlayerTags)
			private.Get("/bans", s.handleBans)
			private.Get("/world/map", s.handleWorldMap)
			private.Get("/world/map.png", s.handleWorldMapImage)
			private.Get("/gift-packs", s.handleGiftPacks)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/gift-packs", s.handleGiftPackCreate)
			private.With(s.requirePermission(auth.PermPlayerControl)).Patch("/gift-packs/{id}", s.handleGiftPackUpdate)
			private.With(s.requirePermission(auth.PermPlayerControl)).Delete("/gift-packs/{id}", s.handleGiftPackDelete)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/gift-packs/{id}/send", s.handleGiftPackSend)

			private.Get("/game/items", s.handleGameItems)
			private.Get("/game/entities", s.handleGameEntities)
			private.Get("/game/commands", s.handleGameCommands)
			private.With(s.requirePermission(auth.PermConsoleSend)).Get("/game/commands/help", s.handleGameCommandHelp)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/players/batch/kick", s.handleBatchKick)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/players/batch/unban", s.handleBatchUnban)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/players/broadcast", s.handleBroadcast)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/players/{steam_id}/kick", s.handleKick)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/players/{steam_id}/command", s.handlePlayerCommand)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/players/{steam_id}/ban", s.handleBan)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/players/{steam_id}/unban", s.handleUnban)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/players/{steam_id}/admin", s.handleSetAdmin)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/players/{steam_id}/whitelist", s.handleSetWhitelist)

			private.Get("/whitelist", s.handleWhitelist)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/whitelist", s.handleWhitelistAdd)
			private.With(s.requirePermission(auth.PermPlayerControl)).Delete("/whitelist/{steam_id}", s.handleWhitelistRemove)
			private.With(s.requirePermission(auth.PermPlayerControl)).Post("/whitelist/sync", s.handleWhitelistSync)

			private.Get("/mods", s.handleMods)
			private.Get("/mods/community", s.handleModCommunity)
			private.With(s.requirePermission(auth.PermModManage)).Post("/mods/community/install", s.handleModCommunityInstall)
			private.Get("/mods/{id}", s.handleModDetail)
			private.With(s.requirePermission(auth.PermModManage)).Post("/mods/upload", s.handleModUpload)
			private.With(s.requirePermission(auth.PermModManage)).Post("/mods/remote", s.handleModRemote)
			private.With(s.requirePermission(auth.PermModManage)).Post("/mods/refresh", s.handleModRefresh)
			private.With(s.requirePermission(auth.PermModManage)).Post("/mods/{id}/enable", s.handleModEnable)
			private.With(s.requirePermission(auth.PermModManage)).Post("/mods/{id}/disable", s.handleModDisable)
			private.With(s.requirePermission(auth.PermModManage)).Post("/mods/{id}/update", s.handleModUpdate)
			private.With(s.requirePermission(auth.PermModManage)).Delete("/mods/{id}", s.handleModDelete)

			private.Get("/backups", s.handleBackups)
			private.Get("/backups/policy", s.handleBackupPolicy)
			private.With(s.requirePermission(auth.PermPlatformManage)).Get("/backups/remote", s.handleBackupRemote)
			private.With(s.requirePermission(auth.PermPlatformManage)).Put("/backups/remote", s.handleBackupRemoteUpdate)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/backups/remote/test", s.handleBackupRemoteTest)
			private.With(s.requirePermission(auth.PermBackupCreate)).Post("/backups/{id}/upload", s.handleBackupUpload)
			private.With(s.requirePermission(auth.PermBackupCreate)).Post("/backups", s.handleBackupCreate)
			private.With(s.requirePermission(auth.PermBackupCreate)).Patch("/backups/policy", s.handleBackupPolicyUpdate)
			private.With(s.requirePermission(auth.PermBackupRestore)).Post("/backups/{id}/restore", s.handleBackupRestore)
			private.With(s.requirePermission(auth.PermBackupRestore)).Delete("/backups/{id}", s.handleBackupDelete)
			private.Get("/backups/{id}/download", s.handleBackupDownload)

			private.Get("/jobs", s.handleJobs)
			private.Get("/jobs/{id}", s.handleJob)
			private.Get("/jobs/{id}/stream", s.handleJobStream)
			private.Post("/jobs/{id}/cancel", s.handleJobCancel)
			private.Delete("/jobs", s.handleJobsClear)
			private.Get("/events", s.handleEvents)

			private.With(s.requirePermission(auth.PermAuditView)).Get("/audit", s.handleAudit)
			private.With(s.requirePermission(auth.PermAuditView)).Get("/audit/export", s.handleAuditExport)
			private.Get("/audit/actions", s.handleAuditActions)

			private.With(s.requirePermission(auth.PermPlatformManage)).Get("/settings/public-status", s.handlePublicStatusConfig)
			private.With(s.requirePermission(auth.PermPlatformManage)).Put("/settings/public-status", s.handlePublicStatusUpdate)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/settings/public-status/rotate", s.handlePublicStatusRotate)

			private.Get("/settings", s.handleSettings)
			private.Get("/system/panel-version", s.handleUpdateStatus)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/system/update", s.handleUpdateApply)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/system/restart", s.handlePanelRestart)
	
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/settings/driver/test", s.handleDriverTest)
			private.Get("/settings/steamcmd", s.handleSteamCMDStatus)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/settings/telnet/enable", s.handleTelnetEnable)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/settings/steamcmd/detect", s.handleSteamCMDStatus)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/settings/steamcmd/install", s.handleSteamCMDInstall)

			private.Get("/schedules", s.handleSchedules)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/schedules", s.handleScheduleCreate)
			private.With(s.requirePermission(auth.PermPlatformManage)).Patch("/schedules/{id}", s.handleScheduleUpdate)
			private.With(s.requirePermission(auth.PermPlatformManage)).Delete("/schedules/{id}", s.handleScheduleDelete)

			private.Get("/users", s.handleUsers)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/users", s.handleUserCreate)
			private.With(s.requirePermission(auth.PermPlatformManage)).Patch("/users/{id}", s.handleUserUpdate)
			private.With(s.requirePermission(auth.PermPlatformManage)).Delete("/users/{id}", s.handleUserDelete)
			private.With(s.requirePermission(auth.PermPlatformManage)).Post("/users/{id}/sessions/revoke", s.handleUserRevoke)
		})
	})

	router.NotFound(s.handleStatic)
	return normalizeAPIPath(router)
}
