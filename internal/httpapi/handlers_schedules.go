package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/scheduler"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

type scheduleDTO struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Cron       string `json:"cron"`
	Enabled    bool   `json:"enabled"`
	Options    any    `json:"options"`
	LastRunAt  *int64 `json:"last_run_at,omitempty"`
	NextRunAt  *int64 `json:"next_run_at,omitempty"`
	LastResult string `json:"last_result"`
}

func toScheduleDTO(item store.Schedule) scheduleDTO {
	var options any = map[string]any{}
	if item.Options != "" {
		_ = json.Unmarshal([]byte(item.Options), &options)
	}
	return scheduleDTO{
		ID:         item.ID,
		Kind:       item.Kind,
		Cron:       item.Cron,
		Enabled:    item.Enabled,
		Options:    options,
		LastRunAt:  unixPointer(item.LastRunAt),
		NextRunAt:  unixPointer(item.NextRunAt),
		LastResult: item.LastResult,
	}
}

func validScheduleKind(kind string) bool {
	switch kind {
	case scheduler.KindBackup, scheduler.KindRestart, scheduler.KindUpdate, scheduler.KindVerify:
		return true
	default:
		return false
	}
}

func (s *Server) handleSchedules(w http.ResponseWriter, r *http.Request) {
	items, err := s.deps.DB.ListSchedules(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := make([]scheduleDTO, 0, len(items))
	for _, item := range items {
		result = append(result, toScheduleDTO(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result, "total": len(result)})
}

type scheduleCreateRequest struct {
	Kind    string         `json:"kind"`
	Cron    string         `json:"cron"`
	Enabled *bool          `json:"enabled"`
	Options map[string]any `json:"options"`
}

func (s *Server) handleScheduleCreate(w http.ResponseWriter, r *http.Request) {
	var request scheduleCreateRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	request.Kind = strings.TrimSpace(request.Kind)
	request.Cron = strings.TrimSpace(request.Cron)
	if !validScheduleKind(request.Kind) {
		writeError(w, r, validationError("kind", "不支持的任务类型"))
		return
	}
	if err := s.deps.Scheduler.Validate(request.Cron); err != nil {
		writeError(w, r, err)
		return
	}
	rawOptions := "{}"
	if request.Options != nil {
		encoded, err := json.Marshal(request.Options)
		if err != nil {
			writeError(w, r, apperr.Wrap(apperr.CodeValidationFailed, "任务参数不合法", err))
			return
		}
		rawOptions = string(encoded)
	}
	now := time.Now().UTC()
	next, err := s.deps.Scheduler.Next(request.Cron, now)
	if err != nil {
		writeError(w, r, err)
		return
	}
	enabled := true
	if request.Enabled != nil {
		enabled = *request.Enabled
	}
	item := store.Schedule{
		ID:        store.NewID(),
		Kind:      request.Kind,
		Cron:      request.Cron,
		Enabled:   enabled,
		Options:   rawOptions,
		NextRunAt: &next,
	}
	if err := s.deps.DB.CreateSchedule(r.Context(), item); err != nil {
		writeError(w, r, err)
		return
	}
	principal, _ := principalFrom(r.Context())
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    principal.User.ID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "schedule",
		TargetID:   item.ID,
		Detail:     map[string]any{"operation": "create", "kind": item.Kind, "cron": item.Cron},
	}); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toScheduleDTO(item))
}

type scheduleUpdateRequest struct {
	Cron    *string         `json:"cron"`
	Enabled *bool           `json:"enabled"`
	Options *map[string]any `json:"options"`
}

func (s *Server) findSchedule(r *http.Request) (store.Schedule, error) {
	id := chi.URLParam(r, "id")
	items, err := s.deps.DB.ListSchedules(r.Context())
	if err != nil {
		return store.Schedule{}, err
	}
	for _, item := range items {
		if item.ID == id {
			return item, nil
		}
	}
	return store.Schedule{}, apperr.New(apperr.CodeNotFound, "计划任务不存在")
}

func (s *Server) handleScheduleUpdate(w http.ResponseWriter, r *http.Request) {
	item, err := s.findSchedule(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var request scheduleUpdateRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	changed := false
	if request.Cron != nil {
		expression := strings.TrimSpace(*request.Cron)
		if err := s.deps.Scheduler.Validate(expression); err != nil {
			writeError(w, r, err)
			return
		}
		if expression != item.Cron {
			next, err := s.deps.Scheduler.Next(expression, time.Now().UTC())
			if err != nil {
				writeError(w, r, err)
				return
			}
			item.Cron = expression
			item.NextRunAt = &next
			changed = true
		}
	}
	if request.Enabled != nil && *request.Enabled != item.Enabled {
		item.Enabled = *request.Enabled
		changed = true
	}
	if request.Options != nil {
		encoded, err := json.Marshal(*request.Options)
		if err != nil {
			writeError(w, r, apperr.Wrap(apperr.CodeValidationFailed, "任务参数不合法", err))
			return
		}
		item.Options = string(encoded)
		changed = true
	}
	if changed {
		if err := s.deps.DB.UpdateSchedule(r.Context(), item); err != nil {
			writeError(w, r, err)
			return
		}
		principal, _ := principalFrom(r.Context())
		if err := s.recordAudit(r, audit.Entry{
			ActorID:    principal.User.ID,
			Action:     audit.ActionSettingsUpdate,
			TargetType: "schedule",
			TargetID:   item.ID,
			Detail:     map[string]any{"operation": "update", "cron": item.Cron, "enabled": item.Enabled},
		}); err != nil {
			writeError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, toScheduleDTO(item))
}

func (s *Server) handleScheduleDelete(w http.ResponseWriter, r *http.Request) {
	item, err := s.findSchedule(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.deps.DB.DeleteSchedule(r.Context(), item.ID); err != nil {
		writeError(w, r, err)
		return
	}
	principal, _ := principalFrom(r.Context())
	if err := s.recordAudit(r, audit.Entry{
		ActorID:    principal.User.ID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "schedule",
		TargetID:   item.ID,
		Detail:     map[string]any{"operation": "delete", "kind": item.Kind},
	}); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
