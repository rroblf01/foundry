// Package messages implements one-shot user messages stored in the session.
package messages

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/rroblf01/foundry/v2/sessions"
)

// Message levels.
const (
	Debug   = "debug"
	Info    = "info"
	Success = "success"
	Warning = "warning"
	Error   = "error"
)

// Message is one user-facing notification.
type Message struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

const sessionKey = "_messages"

type contextKey struct{}

var messagesKey contextKey

type holder struct {
	display []Message
	outbox  []Message
}

// Add queues a message for the next request.
func Add(r *http.Request, level, text string) {
	current, _ := r.Context().Value(messagesKey).(*holder)
	if current == nil {
		return
	}
	current.outbox = append(current.outbox, Message{Level: level, Text: text})
}

// Get returns the messages queued for this request.
func Get(r *http.Request) []Message {
	current, _ := r.Context().Value(messagesKey).(*holder)
	if current == nil {
		return nil
	}
	return append([]Message(nil), current.display...)
}

// Middleware moves messages between the session and the request.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := sessions.FromContext(r)
		current := &holder{}
		if session != nil {
			if raw, ok := session.Get(sessionKey); ok {
				current.display = decode(raw)
				session.Delete(sessionKey)
			}
		}
		request := r.WithContext(context.WithValue(r.Context(), messagesKey, current))
		next.ServeHTTP(w, request)
		if session != nil && len(current.outbox) > 0 {
			session.Set(sessionKey, current.outbox)
		}
	})
}

func decode(raw any) []Message {
	payload, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var out []Message
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil
	}
	return out
}
