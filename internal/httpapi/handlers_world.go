package httpapi

import (
	"net/http"
	"strings"
)

func (s *Server) handleWorldMap(w http.ResponseWriter, r *http.Request) {
	result, err := s.deps.World.Map(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result.Meta)
}

func (s *Server) handleWorldMapImage(w http.ResponseWriter, r *http.Request) {
	result, err := s.deps.World.Map(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("ETag", `"`+result.Meta.Key+`"`)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if strings.Contains(r.Header.Get("If-None-Match"), result.Meta.Key) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	http.ServeFile(w, r, result.Path)
}
