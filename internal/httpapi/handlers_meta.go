package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

type capabilityDTO struct {
	CanUpdate        bool `json:"can_update"`
	CanAttach        bool `json:"can_attach"`
	CanStreamLogs    bool `json:"can_stream_logs"`
	CanMetrics       bool `json:"can_metrics"`
	ManageModsByFS   bool `json:"manage_mods_by_fs"`
	RestartOwnedByUs bool `json:"restart_owned_by_us"`
}

type metaResponse struct {
	PanelVersion string         `json:"panel_version"`
	Driver       string         `json:"driver"`
	GameVersion  string         `json:"game_version,omitempty"`
	Capabilities *capabilityDTO `json:"capabilities"`
	OS           string         `json:"os"`
	Arch         string         `json:"arch"`
	Initialized  bool           `json:"initialized"`
	StartedAt    int64          `json:"started_at"`
}

type setupStatusResponse struct {
	Initialized bool `json:"initialized"`
	DriverReady bool `json:"driver_ready"`
}

type userDTO struct {
	ID                 string `json:"id"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	MustChangePassword bool   `json:"must_change_password"`
	CreatedAt          int64  `json:"created_at"`
	LastLoginAt        *int64 `json:"last_login_at,omitempty"`
}

type auditEntryDTO struct {
	ID         string `json:"id"`
	TS         int64  `json:"ts"`
	ActorID    string `json:"actor_id"`
	ActorName  string `json:"actor_name"`
	Action     string `json:"action"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
	Detail     string `json:"detail"`
	IP         string `json:"ip"`
	Result     string `json:"result"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.deps.DB.Ping(ctx); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	initialized, err := s.isInitialized(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	capabilities := s.deps.Driver.Capabilities()
	status, _ := s.deps.Driver.Inspect(r.Context())
	writeJSON(w, http.StatusOK, metaResponse{
		PanelVersion: s.deps.Version,
		Driver:       s.deps.Driver.Kind(),
		GameVersion:  status.Version,
		Capabilities: &capabilityDTO{
			CanUpdate:        capabilities.CanUpdate,
			CanAttach:        capabilities.CanAttach,
			CanStreamLogs:    capabilities.CanStreamLogs,
			CanMetrics:       capabilities.CanMetrics,
			ManageModsByFS:   capabilities.ManageModsByFS,
			RestartOwnedByUs: capabilities.RestartOwnedByUs,
		},
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		Initialized: initialized,
		StartedAt:   s.deps.StartedAt.Unix(),
	})
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	initialized, err := s.isInitialized(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, setupStatusResponse{
		Initialized: initialized,
		DriverReady: s.driverReady(),
	})
}

func (s *Server) isInitialized(ctx context.Context) (bool, error) {
	count, err := s.deps.DB.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Server) driverReady() bool {
	installDir := s.deps.Config.Driver.Native.InstallDir
	if installDir == "" {
		return false
	}
	executable := s.deps.Config.Driver.Native.Executable
	if executable == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(installDir, executable))
	if err != nil {
		return false
	}
	return !info.IsDir()
}

func toAuditDTO(entry store.AuditEntry) auditEntryDTO {
	return auditEntryDTO{
		ID:         entry.ID,
		TS:         entry.TS.Unix(),
		ActorID:    entry.ActorID,
		ActorName:  entry.ActorName,
		Action:     entry.Action,
		TargetType: entry.TargetType,
		TargetID:   entry.TargetID,
		Detail:     entry.Detail,
		IP:         entry.IP,
		Result:     entry.Result,
	}
}

func toUserDTO(user store.User) userDTO {
	return userDTO{
		ID:                 user.ID,
		Username:           user.Username,
		Role:               user.Role,
		MustChangePassword: user.MustChangePassword,
		CreatedAt:          user.CreatedAt.Unix(),
		LastLoginAt:        unixPointer(user.LastLoginAt),
	}
}
