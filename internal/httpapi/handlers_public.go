package httpapi

import (
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/settings"
)

type publicStatusResponse struct {
	Title              string `json:"title"`
	State              string `json:"state"`
	Healthy            bool   `json:"healthy"`
	Online             int    `json:"online"`
	MaxPlayers         string `json:"max_players"`
	World              string `json:"world"`
	Day                int    `json:"day"`
	Clock              string `json:"clock"`
	BloodMoonDay       int    `json:"blood_moon_day"`
	DaysUntilBloodMoon int    `json:"days_until_blood_moon"`
	NextRestartAt      int64  `json:"next_restart_at"`
	LastBackupAt       int64  `json:"last_backup_at"`
	UpdatedAt          int64  `json:"updated_at"`
	Version            string `json:"version"`
}

// handlePublicStatus 是唯一不需要登录的接口，靠 token 做访问控制，只暴露只读的概况。
func (s *Server) handlePublicStatus(w http.ResponseWriter, r *http.Request) {
	config, err := s.deps.Settings.PublicStatus(r.Context())
	if err != nil || !config.Enabled {
		writeError(w, r, apperr.New(apperr.CodeNotFound, "状态页未开启"))
		return
	}
	token := r.URL.Query().Get("token")
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(config.Token)) != 1 {
		writeError(w, r, apperr.New(apperr.CodeNotFound, "访问链接无效"))
		return
	}

	snapshot := s.deps.Server.Snapshot(r.Context())
	response := publicStatusResponse{
		Title:         config.Title,
		State:         string(snapshot.State),
		Healthy:       snapshot.Healthy,
		Version:       snapshot.Version,
		UpdatedAt:     time.Now().UTC().Unix(),
		NextRestartAt: 0,
		LastBackupAt:  0,
	}
	info := s.readGameInfo()
	response.MaxPlayers = info.MaxPlayers
	response.World = info.World

	if snapshot.State == driver.StateRunning {
		if result, onlineErr := s.deps.Player.Online(r.Context()); onlineErr == nil {
			response.Online = result.Total
		}
	}
	gameTime := s.deps.Server.GameTime(r.Context())
	if gameTime.Available {
		response.Day = gameTime.Day
		response.Clock = gameTime.Clock
		response.BloodMoonDay = gameTime.BloodMoonDay
		response.DaysUntilBloodMoon = gameTime.DaysUntilBloodMoon
	}
	if schedules, scheduleErr := s.deps.DB.ListSchedules(r.Context()); scheduleErr == nil {
		for _, item := range schedules {
			if item.Kind != "restart" || !item.Enabled || item.NextRunAt == nil {
				continue
			}
			if response.NextRestartAt == 0 || item.NextRunAt.Unix() < response.NextRestartAt {
				response.NextRestartAt = item.NextRunAt.Unix()
			}
		}
	}
	if backups, backupErr := s.deps.DB.ListBackups(r.Context(), 1); backupErr == nil && len(backups) > 0 {
		response.LastBackupAt = backups[0].CreatedAt.Unix()
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handlePublicStatusConfig(w http.ResponseWriter, r *http.Request) {
	config, err := s.deps.Settings.PublicStatus(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handlePublicStatusUpdate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request settings.PublicStatus
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	config, err := s.deps.Settings.SavePublicStatus(r.Context(), principal.User.Username, request)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handlePublicStatusRotate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	config, err := s.deps.Settings.RotatePublicToken(r.Context(), principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, config)
}
