package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleWhitelist(w http.ResponseWriter, r *http.Request) {
	view, err := s.deps.Whitelist.List(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleWhitelistAdd(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request struct {
		SteamID string `json:"steam_id"`
		Name    string `json:"name"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	item, err := s.deps.Whitelist.Add(r.Context(), principal.User.Username, request.SteamID, request.Name)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleWhitelistRemove(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	if err := s.deps.Whitelist.Remove(r.Context(), principal.User.Username, chi.URLParam(r, "steam_id")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleWhitelistSync(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	count, err := s.deps.Whitelist.SyncFromFile(r.Context(), principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": count})
}
