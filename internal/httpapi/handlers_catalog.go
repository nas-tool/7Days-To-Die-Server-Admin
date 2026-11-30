package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/gamecatalog"
)

func (s *Server) handleGameItems(w http.ResponseWriter, r *http.Request) {
	items, err := s.deps.Catalog.Items(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, convErr := strconv.Atoi(raw); convErr == nil && parsed > 0 && parsed <= 2000 {
			limit = parsed
		}
	}
	filtered := make([]gamecatalog.Item, 0, limit)
	for _, item := range items {
		if query != "" &&
			!strings.Contains(strings.ToLower(item.Name), query) &&
			!strings.Contains(strings.ToLower(item.Label), query) {
			continue
		}
		filtered = append(filtered, item)
		if len(filtered) >= limit {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     filtered,
		"total":     len(filtered),
		"available": len(items),
	})
}

func (s *Server) handleGameEntities(w http.ResponseWriter, r *http.Request) {
	entities, total, err := s.deps.Server.Entities(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	if entities == nil {
		entities = []game.Entity{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": entities,
		"total": total,
	})
}

func (s *Server) handleGameCommands(w http.ResponseWriter, r *http.Request) {
	commands, err := s.deps.Catalog.Commands(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	filtered := make([]gamecatalog.Command, 0, len(commands))
	for _, command := range commands {
		if query != "" &&
			!strings.Contains(strings.ToLower(command.Name), query) &&
			!strings.Contains(strings.ToLower(command.Description), query) &&
			!containsAlias(command, query) {
			continue
		}
		filtered = append(filtered, command)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     filtered,
		"total":     len(filtered),
		"available": len(commands),
	})
}

func (s *Server) handleGameCommandHelp(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	output, err := s.deps.Catalog.CommandHelp(r.Context(), name)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"command": name, "output": output})
}

func containsAlias(command gamecatalog.Command, query string) bool {
	for _, alias := range command.Aliases {
		if strings.Contains(strings.ToLower(alias), query) {
			return true
		}
	}
	return false
}
