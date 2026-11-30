package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
)

var logFileNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}\.log$`)

func (s *Server) handleConfigSchema(w http.ResponseWriter, r *http.Request) {
	schema, err := s.deps.ConfigService.Schema()
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, schema)
}

type configRevertRequest struct {
	Scope        string `json:"scope"`
	Group        string `json:"group"`
	ExpectedHash string `json:"expected_hash"`
}

func (s *Server) handleConfigRevert(w http.ResponseWriter, r *http.Request) {
	var request configRevertRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if request.Scope == "" {
		request.Scope = "all"
	}
	principal, _ := principalFrom(r.Context())
	result, err := s.deps.ConfigService.Revert(r.Context(), request.Scope, request.Group,
		request.ExpectedHash, principal.User.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type logFileDTO struct {
	Name    string `json:"name"`
	Size    int64  `json:"size_bytes"`
	ModTime int64  `json:"modified_at"`
}

func (s *Server) handleLogFiles(w http.ResponseWriter, r *http.Request) {
	directory := s.deps.Driver.Paths().LogDir
	entries, err := os.ReadDir(directory)
	if err != nil && !os.IsNotExist(err) {
		writeError(w, r, apperr.Wrap(apperr.CodeInternal, "读取日志目录失败", err))
		return
	}
	items := make([]logFileDTO, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !logFileNamePattern.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		items = append(items, logFileDTO{
			Name:    entry.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime().Unix(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleLogFileDownload(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if !logFileNamePattern.MatchString(name) {
		writeError(w, r, validationError("name", "日志文件名不合法"))
		return
	}
	directory := s.deps.Driver.Paths().LogDir
	path := filepath.Join(directory, name)
	if filepath.Dir(path) != filepath.Clean(directory) {
		writeError(w, r, validationError("name", "日志文件名不合法"))
		return
	}
	if _, err := os.Stat(path); err != nil {
		writeError(w, r, apperr.New(apperr.CodeNotFound, "日志文件不存在"))
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	http.ServeFile(w, r, path)
}

type rawCommandRequest struct {
	Line string `json:"line"`
}

func (s *Server) handleConsoleRaw(w http.ResponseWriter, r *http.Request) {
	enabled, err := s.deps.DB.Setting(r.Context(), "console.raw_enabled")
	if err != nil || enabled != "1" {
		writeError(w, r, apperr.New(apperr.CodeForbidden, "原始指令入口未开启"))
		return
	}
	var request rawCommandRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	line := strings.TrimSpace(request.Line)
	if line == "" || len(line) > 512 {
		writeError(w, r, validationError("line", "指令长度需在 1-512 字节之间"))
		return
	}
	output, err := s.deps.Telnet.Send(r.Context(), line)
	if err != nil {
		writeError(w, r, err)
		return
	}
	principal, _ := principalFrom(r.Context())
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    principal.User.ID,
		Action:     audit.ActionConsoleCommand,
		TargetType: "console_raw",
		Detail:     map[string]any{"command": line},
	}); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"output": output})
}

func (s *Server) handlePlayerDetail(w http.ResponseWriter, r *http.Request) {
	steamID := chi.URLParam(r, "steam_id")
	player, err := s.deps.Player.Get(r.Context(), steamID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	sessions, err := s.deps.DB.ListPlayerSessions(r.Context(), steamID, 50)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(sessions))
	for _, session := range sessions {
		items = append(items, map[string]any{
			"id":               session.ID,
			"name":             session.Name,
			"joined_at":        session.JoinedAt.Unix(),
			"left_at":          unixPointer(session.LeftAt),
			"duration_seconds": session.DurationSeconds,
		})
	}
	bans, err := s.deps.DB.ListBans(r.Context(), false, 50)
	if err != nil {
		writeError(w, r, err)
		return
	}
	related := make([]banDTO, 0, len(bans))
	for _, item := range bans {
		if item.SteamID == steamID {
			related = append(related, toBanDTO(item))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"player":   toPlayerDTO(player),
		"sessions": items,
		"bans":     related,
	})
}

type batchUnbanRequest struct {
	SteamIDs []string `json:"steam_ids"`
}

func (s *Server) handleBatchUnban(w http.ResponseWriter, r *http.Request) {
	var request batchUnbanRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if len(request.SteamIDs) == 0 || len(request.SteamIDs) > 200 {
		writeError(w, r, validationError("steam_ids", "需要 1-200 个玩家 ID"))
		return
	}
	principal, _ := principalFrom(r.Context())
	results := make(map[string]string, len(request.SteamIDs))
	for _, steamID := range request.SteamIDs {
		if err := s.deps.Player.Unban(r.Context(), principal.User.ID, steamID); err != nil {
			results[steamID] = err.Error()
			continue
		}
		results[steamID] = "ok"
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

type modDetailDTO struct {
	ID          string `json:"id"`
	Folder      string `json:"folder"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Version     string `json:"version"`
	Author      string `json:"author"`
	Source      string `json:"source"`
	SourceURL   string `json:"source_url"`
	Enabled     bool   `json:"enabled"`
	SizeBytes   int64  `json:"size_bytes"`
	State       string `json:"state"`
	InstalledAt int64  `json:"installed_at"`
	ModInfo     string `json:"mod_info"`
}

func (s *Server) handleModDetail(w http.ResponseWriter, r *http.Request) {
	item, raw, err := s.deps.Mod.Detail(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, modDetailDTO{
		ID:          item.ID,
		Folder:      item.Folder,
		Name:        item.Name,
		DisplayName: item.DisplayName,
		Version:     item.Version,
		Author:      item.Author,
		Source:      item.Source,
		SourceURL:   item.SourceURL,
		Enabled:     item.Enabled,
		SizeBytes:   item.SizeBytes,
		State:       item.State,
		InstalledAt: item.InstalledAt.Unix(),
		ModInfo:     raw,
	})
}

func (s *Server) handleAuditActions(w http.ResponseWriter, r *http.Request) {
	actions := []string{
		audit.ActionLogin, audit.ActionLoginFailed, audit.ActionLogout,
		audit.ActionPasswordChange, audit.ActionSetup,
		audit.ActionServerStart, audit.ActionServerStop, audit.ActionServerRestart, audit.ActionServerCrash,
		audit.ActionConfigUpdate, audit.ActionPlayerKick, audit.ActionConsoleCommand,
		audit.ActionModUpload, audit.ActionBackupCreate, audit.ActionBackupRestore,
		audit.ActionSettingsUpdate, audit.ActionUserCreate,
		"settings.steamcmd_install", "player.ban", "player.unban", "mod.delete", "backup.delete",
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": actions, "total": len(actions)})
}

func (s *Server) handleTelnetTest(w http.ResponseWriter, r *http.Request) {
	if err := s.deps.Telnet.Ping(r.Context()); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "addr": s.deps.Telnet.Addr()})
}

func (s *Server) handleDriverTest(w http.ResponseWriter, r *http.Request) {
	overall, checks := s.environmentChecks(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"overall": overall, "checks": checks})
}

type driverChangeRequest struct {
	Kind string `json:"kind"`
}

func (s *Server) handleDriverChange(w http.ResponseWriter, r *http.Request) {
	var request driverChangeRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if strings.TrimSpace(request.Kind) != "native" {
		writeError(w, r, apperr.New(apperr.CodeDriverUnsupported, "当前版本只支持原生进程模式"))
		return
	}
	principal, _ := principalFrom(r.Context())
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    principal.User.ID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "driver",
		TargetID:   "native",
		Detail:     map[string]any{"operation": "validate", "changed": false},
	}); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": "native", "changed": false,
		"message": "当前版本仅提供原生进程模式，运行方式无需切换"})
}

func (s *Server) handleRawEntrance(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if request.Enabled == nil {
		writeError(w, r, validationError("enabled", "不能为空"))
		return
	}
	value := "0"
	if *request.Enabled {
		value = "1"
	}
	principal, _ := principalFrom(r.Context())
	if err := s.deps.DB.SetSetting(r.Context(), "console.raw_enabled", value,
		principal.User.ID, time.Now().UTC()); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    principal.User.ID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "console",
		TargetID:   "raw_enabled",
		Detail:     map[string]any{"enabled": *request.Enabled},
	}); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": *request.Enabled})
}
