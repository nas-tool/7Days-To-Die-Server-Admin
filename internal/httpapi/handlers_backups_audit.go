package httpapi

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/backup"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

type auditListResponse struct {
	Items []auditEntryDTO `json:"items"`
	Total int             `json:"total"`
}

type backupDTO struct {
	ID            string `json:"id"`
	Filename      string `json:"filename"`
	SizeBytes     int64  `json:"size_bytes"`
	Kind          string `json:"kind"`
	World         string `json:"world"`
	GameName      string `json:"game_name"`
	ServerVersion string `json:"server_version"`
	Note          string `json:"note"`
	Consistent    bool   `json:"consistent"`
	State         string `json:"state"`
	CreatedBy     string `json:"created_by"`
	CreatedAt     int64  `json:"created_at"`
	RemoteState   string `json:"remote_state"`
	RemoteURL     string `json:"remote_url"`
}

func toBackupDTO(backup store.Backup) backupDTO {
	return backupDTO{
		ID:            backup.ID,
		Filename:      backup.Filename,
		SizeBytes:     backup.SizeBytes,
		Kind:          backup.Kind,
		World:         backup.World,
		GameName:      backup.GameName,
		ServerVersion: backup.ServerVersion,
		Note:          backup.Note,
		Consistent:    backup.Consistent,
		State:         backup.State,
		CreatedBy:     backup.CreatedBy,
		CreatedAt:     backup.CreatedAt.Unix(),
		RemoteState:   backup.RemoteState,
		RemoteURL:     backup.RemoteURL,
	}
}

func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 500 {
			writeError(w, r, validationError("limit", "应为 1-500 之间的整数"))
			return
		}
		limit = parsed
	}
	backups, err := s.deps.Backup.List(r.Context(), limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]backupDTO, 0, len(backups))
	for _, backup := range backups {
		items = append(items, toBackupDTO(backup))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleBackupCreate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Note       string `json:"note"`
		StopServer bool   `json:"stop_server"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
	}
	job, err := s.deps.Backup.Create(r.Context(), principal.User.Username, request.Note, "manual", request.StopServer)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Note       string `json:"note"`
		StartAfter bool   `json:"start_after"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
	}
	job, err := s.deps.Backup.Restore(r.Context(), chi.URLParam(r, "id"), principal.User.Username, request.Note, request.StartAfter)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handleBackupDelete(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	if r.URL.Query().Get("confirm") != "true" {
		writeError(w, r, apperr.New(apperr.CodeValidationFailed, "删除备份需要二次确认").WithField("confirm", "缺少确认参数"))
		return
	}
	if err := s.deps.Backup.Delete(r.Context(), chi.URLParam(r, "id"), principal.User.Username); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	path, filename, err := s.deps.Backup.FilePath(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	http.ServeFile(w, r, path)
}

func (s *Server) handleBackupPolicy(w http.ResponseWriter, r *http.Request) {
	policy, err := s.deps.Backup.Policy(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

func (s *Server) handleBackupPolicyUpdate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var policy backup.Policy
	if err := decodeJSON(w, r, &policy); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.deps.Backup.UpdatePolicy(r.Context(), policy, principal.User.Username); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	filter, err := parseAuditFilter(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	entries, err := s.deps.DB.ListAuditFiltered(r.Context(), filter)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]auditEntryDTO, 0, len(entries))
	for _, entry := range entries {
		items = append(items, toAuditDTO(entry))
	}
	writeJSON(w, http.StatusOK, auditListResponse{Items: items, Total: len(items)})
}

func (s *Server) handleAuditExport(w http.ResponseWriter, r *http.Request) {
	filter, err := parseAuditFilter(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if filter.Limit > 10000 {
		filter.Limit = 10000
	}
	entries, err := s.deps.DB.ListAuditFiltered(r.Context(), filter)
	if err != nil {
		writeError(w, r, err)
		return
	}
	filename := "audit-" + time.Now().Format("20060102-150405") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"时间", "操作人", "动作", "对象类型", "对象", "结果", "IP", "详情"})
	for _, entry := range entries {
		_ = writer.Write([]string{
			entry.TS.Format("2006-01-02 15:04:05"),
			entry.ActorName,
			entry.Action,
			entry.TargetType,
			entry.TargetID,
			entry.Result,
			entry.IP,
			entry.Detail,
		})
	}
	writer.Flush()
}

func parseAuditFilter(r *http.Request) (store.AuditFilter, error) {
	filter := store.AuditFilter{
		Actor:  r.URL.Query().Get("actor"),
		Action: r.URL.Query().Get("action"),
		Result: r.URL.Query().Get("result"),
		Limit:  50,
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 10000 {
			return filter, validationError("limit", "应为 1-10000 之间的整数")
		}
		filter.Limit = parsed
	}
	if raw := r.URL.Query().Get("from"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return filter, validationError("from", "应为 Unix 时间戳")
		}
		value := time.Unix(parsed, 0)
		filter.From = &value
	}
	if raw := r.URL.Query().Get("to"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return filter, validationError("to", "应为 Unix 时间戳")
		}
		value := time.Unix(parsed, 0)
		filter.To = &value
	}
	return filter, nil
}
