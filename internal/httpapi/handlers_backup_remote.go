package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/backup"
)

func (s *Server) handleBackupRemote(w http.ResponseWriter, r *http.Request) {
	config, err := s.deps.Backup.RemoteConfig(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handleBackupRemoteUpdate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var config backup.RemoteConfig
	if err := decodeJSON(w, r, &config); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.deps.Backup.SaveRemoteConfig(r.Context(), principal.User.Username, config); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handleBackupRemoteTest(w http.ResponseWriter, r *http.Request) {
	var config backup.RemoteConfig
	if err := decodeJSON(w, r, &config); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.deps.Backup.TestRemote(r.Context(), config); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleBackupUpload(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	remoteURL, err := s.deps.Backup.UploadBackup(r.Context(), chi.URLParam(r, "id"), principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": remoteURL})
}
