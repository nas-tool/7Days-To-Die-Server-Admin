package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/auth"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/player"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

type playerDTO struct {
	SteamID          string `json:"steam_id"`
	Name             string `json:"name"`
	FirstSeenAt      int64  `json:"first_seen_at"`
	LastSeenAt       int64  `json:"last_seen_at"`
	TotalPlaySeconds int64  `json:"total_play_seconds"`
	IsAdmin          bool   `json:"is_admin"`
	IsWhitelisted    bool   `json:"is_whitelisted"`
	Note             string `json:"note"`
	Tags             string `json:"tags"`
}

type playerSessionDTO struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	JoinedAt        int64  `json:"joined_at"`
	LeftAt          *int64 `json:"left_at"`
	DurationSeconds int64  `json:"duration_seconds"`
}

type modDTO struct {
	ID          string `json:"id"`
	Folder      string `json:"folder"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Version     string `json:"version"`
	Author      string `json:"author"`
	Source      string `json:"source"`
	SourceURL   string `json:"source_url"`
	Enabled     bool   `json:"enabled"`
	SizeBytes   int64  `json:"size_bytes"`
	State       string `json:"state"`
	InstalledAt int64  `json:"installed_at"`
}

func toModDTO(item store.Mod) modDTO {
	return modDTO{
		ID:          item.ID,
		Folder:      item.Folder,
		Name:        item.Name,
		DisplayName: item.DisplayName,
		Version:     item.Version,
		Author:      item.Author,
		Source:      item.Source,
		SourceURL:   item.SourceURL,
		Enabled:     item.Enabled,
		SizeBytes:   item.SizeBytes,
		State:       item.State,
		InstalledAt: item.InstalledAt.Unix(),
	}
}

func toModDTOList(items []store.Mod) []modDTO {
	result := make([]modDTO, 0, len(items))
	for _, item := range items {
		result = append(result, toModDTO(item))
	}
	return result
}

type banDTO struct {
	ID         string `json:"id"`
	SteamID    string `json:"steam_id"`
	PlayerName string `json:"player_name"`
	Reason     string `json:"reason"`
	BannedBy   string `json:"banned_by"`
	BannedAt   int64  `json:"banned_at"`
	ExpiresAt  *int64 `json:"expires_at,omitempty"`
	LiftedAt   *int64 `json:"lifted_at,omitempty"`
	Source     string `json:"source"`
}

func toPlayerDTO(player store.Player) playerDTO {
	return playerDTO{
		SteamID:          player.SteamID,
		Name:             player.Name,
		FirstSeenAt:      player.FirstSeenAt.Unix(),
		LastSeenAt:       player.LastSeenAt.Unix(),
		TotalPlaySeconds: player.TotalPlaySeconds,
		IsAdmin:          player.IsAdmin,
		IsWhitelisted:    player.IsWhitelisted,
		Note:             player.Note,
		Tags:             player.Tags,
	}
}

func toSessionDTO(session store.PlayerSession) playerSessionDTO {
	return playerSessionDTO{
		ID:              session.ID,
		Name:            session.Name,
		JoinedAt:        session.JoinedAt.Unix(),
		LeftAt:          unixPointer(session.LeftAt),
		DurationSeconds: session.DurationSeconds,
	}
}

func toSessionDTOList(sessions []store.PlayerSession) []playerSessionDTO {
	result := make([]playerSessionDTO, 0, len(sessions))
	for _, session := range sessions {
		result = append(result, toSessionDTO(session))
	}
	return result
}

func toBanDTO(ban store.Ban) banDTO {
	dto := banDTO{
		ID:         ban.ID,
		SteamID:    ban.SteamID,
		PlayerName: ban.PlayerName,
		Reason:     ban.Reason,
		BannedBy:   ban.BannedBy,
		BannedAt:   ban.BannedAt.Unix(),
		Source:     ban.Source,
	}
	if ban.ExpiresAt != nil {
		value := ban.ExpiresAt.Unix()
		dto.ExpiresAt = &value
	}
	if ban.LiftedAt != nil {
		value := ban.LiftedAt.Unix()
		dto.LiftedAt = &value
	}
	return dto
}

func (s *Server) handlePlayers(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 1000 {
			writeError(w, r, validationError("limit", "应为 1-1000 之间的整数"))
			return
		}
		limit = parsed
	}
	players, err := s.deps.Player.List(r.Context(), limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]playerDTO, 0, len(players))
	for _, item := range players {
		items = append(items, toPlayerDTO(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handlePlayersOnline(w http.ResponseWriter, r *http.Request) {
	result, err := s.deps.Player.Online(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handlePlayerCommand(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request player.CommandRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if request.Action == "give" {
		if items, itemErr := s.deps.Catalog.Items(r.Context()); itemErr == nil {
			exists := false
			for _, item := range items {
				if item.Name == request.Item {
					exists = true
					break
				}
			}
			if !exists {
				writeError(w, r, apperr.New(apperr.CodeValidationFailed, "物品不存在，请从物品列表中选择").
					WithField("item", "物品名需与游戏内 ID 完全一致"))
				return
			}
		}
	}
	privileged := auth.HasPermission(principal.Permissions, auth.PermPlatformManage)
	if request.Action == "custom" && !privileged {
		writeError(w, r, apperr.New(apperr.CodeForbidden, "自定义指令仅平台管理员可用"))
		return
	}
	result, err := s.deps.Player.RunCommand(r.Context(), principal.User.Username, chi.URLParam(r, "steam_id"), request, privileged)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleBans(w http.ResponseWriter, r *http.Request) {
	activeOnly := r.URL.Query().Get("active") == "true"
	bans, err := s.deps.Player.Bans(r.Context(), activeOnly, 200)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]banDTO, 0, len(bans))
	for _, ban := range bans {
		items = append(items, toBanDTO(ban))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleKick(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
	}
	if err := s.deps.Player.Kick(r.Context(), principal.User.Username, chi.URLParam(r, "steam_id"), request.Reason); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleBan(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Reason        string `json:"reason"`
		DurationHours int    `json:"duration_hours"`
		Name          string `json:"name"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
	}
	if err := s.deps.Player.Ban(r.Context(), principal.User.Username, chi.URLParam(r, "steam_id"), request.Name, request.Reason, request.DurationHours); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUnban(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	if err := s.deps.Player.Unban(r.Context(), principal.User.Username, chi.URLParam(r, "steam_id")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetAdmin(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Level int `json:"level"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	// -1 = 移除；0 = 最高权限；1000 = 未授权。
	if request.Level < -1 || request.Level > 1000 {
		writeError(w, r, validationError("level", "权限等级应为 -1（移除）或 0-1000（0 为最高权限）"))
		return
	}
	if err := s.deps.Player.SetAdmin(r.Context(), principal.User.Username, chi.URLParam(r, "steam_id"), request.Level); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetWhitelist(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.deps.Player.SetWhitelist(r.Context(), principal.User.Username, chi.URLParam(r, "steam_id"), request.Enabled); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleBatchKick(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		SteamIDs []string `json:"steam_ids"`
		Reason   string   `json:"reason"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	results, err := s.deps.Player.BatchKick(r.Context(), principal.User.Username, request.SteamIDs, request.Reason)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleBroadcast(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Message string `json:"message"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.deps.Player.Broadcast(r.Context(), principal.User.Username, request.Message); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMods(w http.ResponseWriter, r *http.Request) {
	mods, err := s.deps.Mod.List(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	broken := 0
	for _, item := range mods {
		if item.State == "broken" {
			broken++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": toModDTOList(mods), "total": len(mods), "broken_count": broken})
}

func (s *Server) handleModCommunity(w http.ResponseWriter, r *http.Request) {
	items := s.deps.Mod.CommunityList(r.Context(), r.URL.Query().Get("refresh") == "true")
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleModCommunityInstall(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Key string `json:"key"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	job, err := s.deps.Mod.CommunityInstall(r.Context(), request.Key, principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handleModUpload(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 200<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, r, apperr.Wrap(apperr.CodeUploadTooLarge, "上传内容过大或格式不正确", err))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, apperr.New(apperr.CodeValidationFailed, "缺少上传文件").WithField("file", "请选择 zip 模组包"))
		return
	}
	defer func() {
		_ = file.Close()
	}()
	record, err := s.deps.Mod.Upload(r.Context(), header.Filename, file, header.Size, principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toModDTO(record))
}

func (s *Server) handleModEnable(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	record, err := s.deps.Mod.SetEnabled(r.Context(), chi.URLParam(r, "id"), principal.User.Username, true)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mod": toModDTO(record), "needs_restart": true})
}

func (s *Server) handleModDisable(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	record, err := s.deps.Mod.SetEnabled(r.Context(), chi.URLParam(r, "id"), principal.User.Username, false)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mod": toModDTO(record), "needs_restart": true})
}

func (s *Server) handleModUpdate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	record, err := s.deps.Mod.Update(r.Context(), chi.URLParam(r, "id"), principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mod": toModDTO(record), "needs_restart": true})
}

func (s *Server) handleModDelete(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	if r.URL.Query().Get("confirm") != "true" {
		writeError(w, r, apperr.New(apperr.CodeValidationFailed, "删除模组需要二次确认").WithField("confirm", "缺少确认参数"))
		return
	}
	if err := s.deps.Mod.Delete(r.Context(), chi.URLParam(r, "id"), principal.User.Username); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleModRemote(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		URLs []string `json:"urls"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	job, err := s.deps.Mod.Pull(r.Context(), principal.User.Username, request.URLs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "accepted": true})
}

func (s *Server) handleModRefresh(w http.ResponseWriter, r *http.Request) {
	mods, err := s.deps.Mod.List(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": toModDTOList(mods), "total": len(mods)})
}

func (s *Server) handlePlayerProfile(w http.ResponseWriter, r *http.Request) {
	steamID := chi.URLParam(r, "steam_id")
	profile, err := s.deps.Player.Profile(r.Context(), steamID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	entries, err := s.deps.DB.AuditByTarget(r.Context(), "player", steamID, 60)
	if err != nil {
		entries = nil
	}
	audit := make([]auditEntryDTO, 0, len(entries))
	for _, entry := range entries {
		audit = append(audit, toAuditDTO(entry))
	}
	bans := make([]banDTO, 0, len(profile.Bans))
	for _, item := range profile.Bans {
		bans = append(bans, toBanDTO(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"player":   toPlayerDTO(profile.Player),
		"online":   profile.Online,
		"sessions": toSessionDTOList(profile.Sessions),
		"bans":     bans,
		"audit":    audit,
	})
}

func (s *Server) handlePlayerTags(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		Tags string `json:"tags"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.deps.Player.SetTags(r.Context(), principal.User.Username, chi.URLParam(r, "steam_id"), request.Tags); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
