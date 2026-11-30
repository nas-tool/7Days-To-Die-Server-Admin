package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/server"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

type configPatchRequest struct {
	Changes      map[string]string `json:"changes"`
	ExpectedHash string            `json:"expected_hash"`
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	response, err := s.deps.ConfigService.Get(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleConfigRaw(w http.ResponseWriter, r *http.Request) {
	content, err := s.deps.ConfigService.Raw(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func (s *Server) handleConfigSnapshot(w http.ResponseWriter, r *http.Request) {
	content, hash, err := s.deps.ConfigService.Snapshot(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	short := hash
	if len(short) > 8 {
		short = short[:8]
	}
	filename := fmt.Sprintf("serverconfig-%s-%s.xml", time.Now().Format("20060102-150405"), short)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func (s *Server) handleConfigPatch(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request configPatchRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.deps.ConfigService.Patch(r.Context(), request.Changes, request.ExpectedHash, principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type sandboxPatchRequest struct {
	Values       map[string]int `json:"values"`
	ExpectedHash string         `json:"expected_hash"`
}

func (s *Server) handleConfigSandbox(w http.ResponseWriter, r *http.Request) {
	view, err := s.deps.ConfigService.Sandbox(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleConfigSandboxPatch(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request sandboxPatchRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.deps.ConfigService.PatchSandbox(r.Context(), request.Values, request.ExpectedHash, principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type logHistoryResponse struct {
	Items []server.LogEntry `json:"items"`
	Total int               `json:"total"`
}

func (s *Server) handleLogHistory(w http.ResponseWriter, r *http.Request) {
	limit := 500
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 2000 {
			writeError(w, r, validationError("limit", "应为 1-2000 之间的整数"))
			return
		}
		limit = parsed
	}
	items := s.deps.Server.RecentLogs(limit)
	writeJSON(w, http.StatusOK, logHistoryResponse{Items: items, Total: len(items)})
}

func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	s.streamEvents(w, r, func(event events.Event) bool {
		return event.Type == "log"
	})
}

func (s *Server) handleConsole(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Command string `json:"command"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if len(request.Command) > 400 {
		writeError(w, r, apperr.New(apperr.CodeValidationFailed, "指令过长").WithField("command", "最多 400 字"))
		return
	}
	output, err := s.deps.Server.Console(r.Context(), principal.User.Username, principal.User.Role, request.Command)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"accepted": true, "output": output})
}

type consoleTemplate struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Command    string `json:"command"`
	NeedsInput bool   `json:"needs_input"`
	MinRole    string `json:"min_role"`
}

func (s *Server) handleConsoleTemplates(w http.ResponseWriter, r *http.Request) {
	templates := []consoleTemplate{
		{ID: "broadcast", Label: "全服公告", Command: "say ", NeedsInput: true, MinRole: "game"},
		{ID: "save", Label: "保存世界", Command: "saveworld", MinRole: "game"},
		{ID: "players", Label: "查看在线玩家", Command: "lp", MinRole: "game"},
		{ID: "time", Label: "服务器时间", Command: "gettime", MinRole: "game"},
		{ID: "memory", Label: "内存占用", Command: "mem", MinRole: "ops"},
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": templates})
}

func (s *Server) handleConsoleHistory(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	entries, err := s.deps.DB.ListAuditFiltered(r.Context(), store.AuditFilter{Action: "console.command", Limit: 50})
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]auditEntryDTO, 0, len(entries))
	for _, entry := range entries {
		if entry.ActorName != principal.User.Username {
			continue
		}
		items = append(items, toAuditDTO(entry))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) environmentChecks(ctx context.Context) (string, []map[string]any) {
	paths := s.deps.Driver.Paths()
	checks := make([]map[string]any, 0, 7)
	checks = append(checks, map[string]any{
		"key": "os", "status": "ok", "label": "操作系统", "detail": runtime.GOOS + "/" + runtime.GOARCH,
	})

	installStatus := "ok"
	installDetail := paths.InstallDir
	installFix := ""
	if !s.installReady(paths.InstallDir) {
		installStatus = "fail"
		installDetail = "未找到服务端可执行文件"
		installFix = "install_game"
	}
	checks = append(checks, map[string]any{
		"key": "install_dir", "status": installStatus, "label": "游戏安装目录", "detail": installDetail, "fix": installFix,
	})

	steam := s.deps.Settings.SteamCMDStatus(ctx)
	steamStatus := "warn"
	steamDetail := "未检测到，可一键下载"
	steamFix := "install_steamcmd"
	switch steam.State {
	case "ready":
		steamStatus = "ok"
		steamDetail = steam.Path
		steamFix = ""
	case "unsupported":
		steamStatus = "fail"
		steamDetail = "当前架构不支持 x86 服务端，需要 box64 环境"
		steamFix = ""
	}
	checks = append(checks, map[string]any{
		"key": "steamcmd", "status": steamStatus, "label": "SteamCMD", "detail": steamDetail, "fix": steamFix,
	})

	telnetStatus := "ok"
	telnetDetail := s.deps.Config.Telnet.Addr
	telnetFix := ""
	if err := s.deps.Telnet.Ping(ctx); err != nil {
		telnetStatus = "fail"
		telnetDetail = err.Error()
		telnetFix = "enable_telnet"
	}
	checks = append(checks, map[string]any{
		"key": "telnet", "status": telnetStatus, "label": "Telnet", "detail": telnetDetail, "fix": telnetFix,
	})

	metrics := s.deps.Server.Metrics(ctx)
	diskStatus := "warn"
	diskDetail := "无法读取磁盘信息"
	if metrics.DiskTotal > 0 {
		free := metrics.DiskTotal - metrics.DiskUsed
		diskDetail = humanBytes(free) + " 可用"
		diskStatus = "ok"
		if free < 2<<30 {
			diskStatus = "warn"
		}
	}
	checks = append(checks, map[string]any{"key": "disk", "status": diskStatus, "label": "磁盘空间", "detail": diskDetail})

	memoryStatus := "warn"
	memoryDetail := "无法读取内存信息"
	if metrics.MemTotal > 0 {
		memoryDetail = humanBytes(metrics.MemTotal)
		memoryStatus = "ok"
		if metrics.MemTotal < 8<<30 {
			memoryStatus = "warn"
			memoryDetail += "，建议 8GB 以上"
		}
	}
	checks = append(checks, map[string]any{"key": "memory", "status": memoryStatus, "label": "内存", "detail": memoryDetail})

	overall := "ok"
	for _, check := range checks {
		status, _ := check["status"].(string)
		if status == "fail" {
			overall = "blocked"
			break
		}
		if status == "warn" && overall == "ok" {
			overall = "degraded"
		}
	}
	return overall, checks
}

func (s *Server) handleSetupDetect(w http.ResponseWriter, r *http.Request) {
	overall, checks := s.environmentChecks(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"overall": overall, "checks": checks})
}

func (s *Server) installReady(installDir string) bool {
	if installDir == "" {
		return false
	}
	executable := s.deps.Config.Driver.Native.Executable
	if executable == "" {
		if runtime.GOOS == "windows" {
			executable = "7DaysToDieServer.exe"
		} else {
			executable = "7DaysToDieServer.x86_64"
		}
	}
	info, err := os.Stat(filepath.Join(installDir, executable))
	if err != nil {
		return false
	}
	return !info.IsDir()
}

func humanBytes(value uint64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	index := 0
	size := float64(value)
	for size >= 1024 && index < len(units)-1 {
		size /= 1024
		index++
	}
	return fmt.Sprintf("%.1f %s", size, units[index])
}

func (s *Server) handleChatHistory(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 500 {
			limit = parsed
		}
	}
	messages := s.deps.Server.ChatHistory(limit)
	writeJSON(w, http.StatusOK, map[string]any{"items": messages, "total": len(messages)})
}
