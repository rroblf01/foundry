package channels

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

// SSEOptions configures an event-stream handler.
type SSEOptions struct {
	Hub       *Hub
	Room      func(*web.Request) string
	KeepAlive time.Duration
	Retry     time.Duration
	// Replay optionally enables numeric event IDs and Last-Event-ID replay from
	// a ReplayBuffer.
	Replay *ReplayBuffer
	// ReplayBuffer is an alias for Replay.
	ReplayBuffer *ReplayBuffer
}

// SSE streams published room messages as Server-Sent Events. The room defaults
// to the request path.
func SSE(options SSEOptions) web.Handler {
	hub := options.Hub
	if hub == nil {
		hub = NewHub()
	}
	roomOf := options.Room
	if roomOf == nil {
		roomOf = func(r *web.Request) string { return r.URL.Path }
	}
	keepAlive := options.KeepAlive
	if keepAlive <= 0 {
		keepAlive = 15 * time.Second
	}
	return func(w http.ResponseWriter, r *web.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			web.ServerError(w, r, fmt.Errorf("channels: streaming is not supported"))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		if options.Retry > 0 {
			fmt.Fprintf(w, "retry: %d\n\n", options.Retry.Milliseconds())
		}
		room := roomOf(r)
		subscription := hub.Subscribe(room, 32)
		defer subscription.Close()
		replay := options.Replay
		if replay == nil {
			replay = options.ReplayBuffer
		}
		// Events published between Subscribe and Since arrive twice; remember
		// what was replayed to skip the live copy.
		replayed := make(map[uint64]struct{})
		if replay != nil {
			if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
				if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil {
					for _, event := range replay.Since(room, replay.resumeFrom(parsed)) {
						if err := writeSSE(w, Message{ID: event.ID, Room: room, Event: event.Event, Data: event.Data, Time: event.Time}); err != nil {
							return
						}
						replayed[event.ID] = struct{}{}
					}
				}
			}
		}
		flusher.Flush()
		ticker := time.NewTicker(keepAlive)
		defer ticker.Stop()
		drain := web.DrainDone(r.Context())
		for {
			select {
			case <-r.Context().Done():
				return
			case <-drain:
				return
			case <-ticker.C:
				if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
					return
				}
				flusher.Flush()
			case message, ok := <-subscription.Messages():
				if !ok {
					return
				}
				if _, duplicate := replayed[message.ID]; duplicate {
					delete(replayed, message.ID)
					continue
				}
				if err := writeSSE(w, message); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	}
}

func writeSSE(w http.ResponseWriter, message Message) error {
	if message.ID != 0 {
		if _, err := fmt.Fprintf(w, "id: %d\n", message.ID); err != nil {
			return err
		}
	}
	if message.Event != "" {
		if _, err := fmt.Fprintf(w, "event: %s\n", sanitizeEvent(message.Event)); err != nil {
			return err
		}
	}
	data := message.Data
	if len(data) == 0 {
		data = []byte("{}")
	}
	// Normalize every SSE line ending so CR/CRLF in payloads cannot inject
	// forged event or data fields.
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		if _, err := fmt.Fprintf(w, "data: %s\n", line); err != nil {
			return err
		}
	}
	_, err := fmt.Fprint(w, "\n")
	return err
}

func sanitizeEvent(event string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, event)
}

// SSEJSON is a convenience publisher for JSON payloads.
func SSEJSON(hub *Hub, room, event string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	hub.Publish(room, event, data)
	return nil
}
