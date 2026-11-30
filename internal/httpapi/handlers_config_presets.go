package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

type applyPresetRequest struct {
	ExpectedHash string `json:"expected_hash"`
}

func (s *Server) handleConfigPresets(w http.ResponseWriter, r *http.Request) {
	presets, err := s.deps.ConfigService.Presets()
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": presets})
}

func (s *Server) handleConfigApplyPreset(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	var request applyPresetRequest
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
	}
	result, err := s.deps.ConfigService.ApplyPreset(r.Context(), chi.URLParam(r, "preset"), request.ExpectedHash, principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleConfigTemplate(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.ConfigService.Template(r.Context()))
}

func (s *Server) handleConfigCreateFromTemplate(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFrom(r.Context())
	result, err := s.deps.ConfigService.CreateFromTemplate(r.Context(), principal.User.Username)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
