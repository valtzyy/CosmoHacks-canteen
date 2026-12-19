package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/realtime"
)

// stream sends Server-Sent Events for one topic until the client disconnects.
// It uses only the standard library: http.Flusher pushes each event out.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, topic string, first realtime.Event) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // tell nginx not to buffer
	w.WriteHeader(http.StatusOK)

	events, stop := s.hub.Subscribe(topic)
	defer stop()

	send := func(ev realtime.Event) bool {
		b, err := json.Marshal(ev.Data)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !send(first) {
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-events:
			if !ok || !send(ev) {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
