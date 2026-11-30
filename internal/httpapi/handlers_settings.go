package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/settings"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/user"
)

type userView struct {
	ID                 string `json:"id"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	Disabled           bool   `json:"disabled"`
	MustChangePassword bool   `json:"must_change_password"`
	CreatedAt          int64  `json:"created_at"`
	LastLoginAt        *int64 `json:"last_login_at,omitempty"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	view, err := s.deps.Settings.Get(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSettingsTelnet(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request settings.UpdateRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.deps.Settings.UpdateTelnet(r.Context(), request, principal.User.Username); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

func (s *Server) handleSteamCMDStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Settings.SteamCMDStatus(r.Context()))
}

type enableTelnetRequest struct {
	Port int `json:"port"`
}

func (s *Server) handleTelnetEnable(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request enableTelnetRequest
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
	}
	result, err := s.deps.Settings.EnableTelnet(r.Context(), principal.User.Username, request.Port)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleSteamCMDInstall(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	force := r.URL.Query().Get("force") == "1"
	result, err := s.deps.Settings.InstallSteamCMD(r.Context(), principal.User.Username, force)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if result.Accepted {
		writeJSON(w, http.StatusAccepted, result)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.deps.Users.List(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]userView, 0, len(users))
	for _, item := range users {
		items = append(items, userView{
			ID:                 item.ID,
			Username:           item.Username,
			Role:               item.Role,
			Disabled:           item.Disabled,
			MustChangePassword: item.MustChangePassword,
			CreatedAt:          item.CreatedAt.Unix(),
			LastLoginAt:        unixPointer(item.LastLoginAt),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleUserCreate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request user.CreateRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	created, err := s.deps.Users.Create(r.Context(), request, principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": created.ID, "username": created.Username, "role": created.Role})
}

func (s *Server) handleUserUpdate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request user.UpdateRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	updated, err := s.deps.Users.Update(r.Context(), chi.URLParam(r, "id"), principal.User.Username, request)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, userView{
		ID:          updated.ID,
		Username:    updated.Username,
		Role:        updated.Role,
		Disabled:    updated.Disabled,
		CreatedAt:   updated.CreatedAt.Unix(),
		LastLoginAt: unixPointer(updated.LastLoginAt),
	})
}

func (s *Server) handleUserDelete(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	if err := s.deps.Users.Delete(r.Context(), chi.URLParam(r, "id"), principal.User.Username); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUserRevoke(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	if err := s.deps.Users.RevokeSessions(r.Context(), chi.URLParam(r, "id"), principal.User.Username); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
