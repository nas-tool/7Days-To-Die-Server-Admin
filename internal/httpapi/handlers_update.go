package httpapi

import (
	"net/http"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
)

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	status, err := s.deps.Update.Check(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	job, err := s.deps.Update.Apply(r.Context(), principal.User.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    principal.User.ID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "panel",
		TargetID:   "update",
		Detail:     map[string]any{"job_id": job.ID},
	}); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handlePanelRestart(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    principal.User.ID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "panel",
		TargetID:   "restart",
		Detail:     map[string]any{},
	}); err != nil {
		writeError(w, r, err)
		return
	}
	s.deps.Update.Restart(700 * time.Millisecond)
	writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true})
}
