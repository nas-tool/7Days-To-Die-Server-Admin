package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
)

func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request, filter func(events.Event) bool) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "event: hello\ndata: {\"ok\":true}\n\n")
	controller := http.NewResponseController(w)
	if err := controller.Flush(); err != nil {
		s.deps.Logger.Warn("streaming response unavailable", "path", r.URL.Path, "err", apperr.LogText(err))
		return
	}
	flush := func() bool {
		if err := controller.Flush(); err != nil {
			return false
		}
		return true
	}

	id, channel := s.deps.Events.Subscribe(256)
	defer s.deps.Events.Unsubscribe(id)
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, "event: ping\ndata: {}\n\n")
			if !flush() {
				return
			}
		case event, open := <-channel:
			if !open {
				return
			}
			if filter != nil && !filter(event) {
				continue
			}
			payload, err := json.Marshal(event.Data)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, payload)
			if !flush() {
				return
			}
		}
	}
}
