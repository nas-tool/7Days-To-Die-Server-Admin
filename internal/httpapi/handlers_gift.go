package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/gift"
)

func (s *Server) handleGiftPacks(w http.ResponseWriter, r *http.Request) {
	packs, err := s.deps.Gift.List(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": packs, "total": len(packs)})
}

func (s *Server) handleGiftPackCreate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request gift.SaveRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	pack, err := s.deps.Gift.Create(r.Context(), principal.User.Username, request)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, pack)
}

func (s *Server) handleGiftPackUpdate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request gift.SaveRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	pack, err := s.deps.Gift.Update(r.Context(), principal.User.Username, chi.URLParam(r, "id"), request)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pack)
}

func (s *Server) handleGiftPackDelete(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	if err := s.deps.Gift.Delete(r.Context(), principal.User.Username, chi.URLParam(r, "id")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGiftPackSend(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request gift.SendRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.deps.Gift.Send(r.Context(), principal.User.Username, chi.URLParam(r, "id"), request)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
