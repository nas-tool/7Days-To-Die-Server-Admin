package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
)

type jobListResponse struct {
	Items []jobs.Job `json:"items"`
	Total int        `json:"total"`
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	limit := 30
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 200 {
			writeError(w, r, validationError("limit", "应为 1-200 之间的整数"))
			return
		}
		limit = parsed
	}
	items, err := s.deps.Jobs.List(r.Context(), r.URL.Query().Get("state"), limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, jobListResponse{Items: items, Total: len(items)})
}

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.deps.Jobs.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleJobCancel(w http.ResponseWriter, r *http.Request) {
	if err := s.deps.Jobs.Cancel(chi.URLParam(r, "id")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleJobsClear(w http.ResponseWriter, r *http.Request) {
	if state := r.URL.Query().Get("state"); state != "" && state != jobs.StateFailed {
		writeError(w, r, validationError("state", "仅支持 failed"))
		return
	}
	affected, err := s.deps.Jobs.ClearFailed(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	principal, _ := principalFrom(r.Context())
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    principal.User.ID,
		ActorName:  principal.User.Username,
		Action:     audit.ActionJobsClear,
		TargetType: "job",
		IP:         s.clientIP(r),
		Detail:     map[string]any{"cleared": affected},
	}); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": affected})
}

func (s *Server) handleJobStream(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	job, err := s.deps.Jobs.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if job.State == jobs.StateSucceeded || job.State == jobs.StateFailed || job.State == jobs.StateCanceled || job.State == jobs.StateInterrupted {
		writeJSON(w, http.StatusOK, job)
		return
	}
	s.streamEvents(w, r, func(event events.Event) bool {
		if event.Type != "job" {
			return false
		}
		payload, ok := event.Data.(jobs.Job)
		if !ok {
			return false
		}
		return payload.ID == id
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	s.streamEvents(w, r, func(event events.Event) bool {
		return event.Type != "log"
	})
}
