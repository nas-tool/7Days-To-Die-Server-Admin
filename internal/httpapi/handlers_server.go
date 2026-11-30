package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/servercfg"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/server"
)

type serverResponse struct {
	State          string `json:"state"`
	PID            int    `json:"pid"`
	StartedAt      int64  `json:"started_at"`
	Version        string `json:"version"`
	InstallDir     string `json:"install_dir"`
	Installed      bool   `json:"installed"`
	Healthy        bool   `json:"healthy"`
	Reason         string `json:"reason"`
	UptimeSeconds  int64  `json:"uptime_seconds"`
	AutoRestart    bool   `json:"auto_restart"`
	PendingRestart bool   `json:"pending_restart"`
	Driver         string `json:"driver"`
}

type metricsResponse struct {
	Current struct {
		CPUPercent float64 `json:"cpu_percent"`
		MemUsed    uint64  `json:"mem_used"`
		MemTotal   uint64  `json:"mem_total"`
		SwapUsed   uint64  `json:"swap_used"`
		SwapTotal  uint64  `json:"swap_total"`
		DiskUsed   uint64  `json:"disk_used"`
		DiskTotal  uint64  `json:"disk_total"`
	} `json:"current"`
	History []metricPoint `json:"history"`
}

type metricPoint struct {
	TS         int64   `json:"ts"`
	CPUPercent float64 `json:"cpu_percent"`
	MemUsed    uint64  `json:"mem_used"`
	DiskUsed   uint64  `json:"disk_used"`
	HostCPU    float64 `json:"host_cpu_percent"`
	HostMem    uint64  `json:"host_mem_used"`
}

type dashboardResponse struct {
	Server      serverResponse    `json:"server"`
	Game        gameInfo          `json:"game"`
	Metrics     metricsSummary    `json:"metrics"`
	Players     []onlinePlayerDTO `json:"players"`
	RecentAudit []auditEntryDTO   `json:"recent_audit"`
	GameTime    server.GameTime   `json:"game_time"`
}

type gameInfo struct {
	World      string `json:"world"`
	GameName   string `json:"game_name"`
	MaxPlayers string `json:"max_players"`
	Version    string `json:"version"`
}

type metricsSummary struct {
	CPUPercent float64 `json:"cpu_percent"`
	MemUsed    uint64  `json:"mem_used"`
	MemTotal   uint64  `json:"mem_total"`
	SwapUsed   uint64  `json:"swap_used"`
	SwapTotal  uint64  `json:"swap_total"`
	DiskUsed   uint64  `json:"disk_used"`
	DiskTotal  uint64  `json:"disk_total"`
}

type onlinePlayerDTO struct {
	SteamID       string `json:"steam_id"`
	Name          string `json:"name"`
	OnlineSeconds int64  `json:"online_seconds"`
}

func toServerResponse(snapshot server.Snapshot) serverResponse {
	return serverResponse{
		State:          string(snapshot.State),
		PID:            snapshot.PID,
		StartedAt:      snapshot.StartedAt,
		Version:        snapshot.Version,
		InstallDir:     snapshot.InstallDir,
		Installed:      snapshot.Installed,
		Healthy:        snapshot.Healthy,
		Reason:         snapshot.Reason,
		UptimeSeconds:  snapshot.UptimeSeconds,
		AutoRestart:    snapshot.AutoRestart,
		PendingRestart: snapshot.PendingRestart,
		Driver:         snapshot.Driver,
	}
}

func (s *Server) handleServer(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, toServerResponse(s.deps.Server.Snapshot(r.Context())))
}

func (s *Server) handleServerVersion(w http.ResponseWriter, r *http.Request) {
	snapshot := s.deps.Server.Snapshot(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"version": snapshot.Version,
		"panel":   s.deps.Version,
		"driver":  snapshot.Driver,
	})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	snapshot := s.deps.Server.Snapshot(r.Context())
	metrics := s.deps.Server.Metrics(r.Context())
	online := make([]onlinePlayerDTO, 0)
	if snapshot.State == driver.StateRunning {
		result, err := s.deps.Player.Online(r.Context())
		if err == nil {
			for index, item := range result.Players {
				if index >= 8 {
					break
				}
				online = append(online, onlinePlayerDTO{SteamID: item.SteamID, Name: item.Name, OnlineSeconds: item.OnlineSeconds})
			}
		}
	}
	entries, _ := s.deps.DB.ListAudit(r.Context(), 10)
	recent := make([]auditEntryDTO, 0, len(entries))
	for _, entry := range entries {
		recent = append(recent, toAuditDTO(entry))
	}
	game := s.readGameInfo()
	game.Version = snapshot.Version
	writeJSON(w, http.StatusOK, dashboardResponse{
		Server: toServerResponse(snapshot),
		Game:   game,
		Metrics: metricsSummary{
			CPUPercent: metrics.CPUPercent,
			MemUsed:    metrics.MemUsed,
			MemTotal:   metrics.MemTotal,
			SwapUsed:   metrics.SwapUsed,
			SwapTotal:  metrics.SwapTotal,
			DiskUsed:   metrics.DiskUsed,
			DiskTotal:  metrics.DiskTotal,
		},
		Players:     online,
		RecentAudit: recent,
		GameTime:    s.deps.Server.GameTime(r.Context()),
	})
}

func (s *Server) handleGameTime(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Server.GameTime(r.Context()))
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	minutes := 1440
	if raw := r.URL.Query().Get("minutes"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 10080 {
			writeError(w, r, validationError("minutes", "应为 1-10080 之间的整数"))
			return
		}
		minutes = parsed
	}
	since := time.Now().UTC().Add(-time.Duration(minutes) * time.Minute)
	samples, err := s.deps.Server.MetricHistory(r.Context(), since)
	if err != nil {
		writeError(w, r, err)
		return
	}
	current := s.deps.Server.Metrics(r.Context())
	response := metricsResponse{History: make([]metricPoint, 0, len(samples))}
	response.Current.CPUPercent = current.CPUPercent
	response.Current.MemUsed = current.MemUsed
	response.Current.MemTotal = current.MemTotal
	response.Current.SwapUsed = current.SwapUsed
	response.Current.SwapTotal = current.SwapTotal
	response.Current.DiskUsed = current.DiskUsed
	response.Current.DiskTotal = current.DiskTotal
	for _, sample := range samples {
		response.History = append(response.History, metricPoint{
			TS:         sample.TS.Unix(),
			CPUPercent: sample.CPUPercent,
			MemUsed:    sample.MemUsed,
			DiskUsed:   sample.DiskUsed,
			HostCPU:    sample.HostCPU,
			HostMem:    sample.HostMem,
		})
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) readGameInfo() gameInfo {
	info := gameInfo{}
	document, err := servercfg.Load(s.deps.Driver.Paths().ConfigFile)
	if err != nil {
		return info
	}
	info.World, _ = document.Get("GameWorld")
	info.GameName, _ = document.Get("GameName")
	info.MaxPlayers, _ = document.Get("ServerMaxPlayerCount")
	return info
}

func (s *Server) handleServerStart(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	job, err := s.deps.Server.Start(r.Context(), principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.recordServerAudit(r, principal.User.Username, audit.ActionServerStart, job.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handleServerStop(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Force bool `json:"force"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
	}
	job, err := s.deps.Server.Stop(r.Context(), principal.User.Username, request.Force)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.recordServerAudit(r, principal.User.Username, audit.ActionServerStop, job.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handleServerRestart(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	job, err := s.deps.Server.Restart(r.Context(), principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.recordServerAudit(r, principal.User.Username, audit.ActionServerRestart, job.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handleServerUpdate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Branch      string `json:"branch"`
		BackupFirst bool   `json:"backup_first"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
	}
	job, err := s.deps.Server.Update(r.Context(), principal.User.Username, request.Branch, request.BackupFirst)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.recordServerAudit(r, principal.User.Username, "server.update", job.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handleServerVerify(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	job, err := s.deps.Server.Verify(r.Context(), principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handleServerInstall(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Branch string `json:"branch"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
	}
	job, err := s.deps.Server.Install(r.Context(), principal.User.Username, request.Branch)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) recordServerAudit(r *http.Request, actor, action, jobID string) {
	_ = s.deps.Audit.Record(r.Context(), audit.Entry{
		ActorID:    actor,
		ActorName:  actor,
		Action:     action,
		TargetType: "server",
		TargetID:   jobID,
		IP:         s.clientIP(r),
		UserAgent:  r.UserAgent(),
		RequestID:  requestIDFrom(r.Context()),
	})
}
