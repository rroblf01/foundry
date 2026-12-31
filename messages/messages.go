// Package messages implements one-shot user messages stored in the session.
package messages

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

// Message levels.
const (
	// Debug messages are dropped unless the level is lowered to Debug.
	Debug   = "debug"
	Info    = "info"
	Success = "success"
	Warning = "warning"
	Error   = "error"
)

var levelRank = map[string]int{Debug: 10, Info: 20, Success: 25, Warning: 30, Error: 40}

// SetLevel changes the minimum level Add records during this request, like
// Django's set_level. An empty level restores Settings.MessageLevel.
func SetLevel(r *http.Request, level string) {
	if current := currentHolder(r); current != nil {
		current.level = level
	}
}

// GetLevel returns the minimum level Add records: the one of SetLevel, else
// Settings.MessageLevel, else Info.
func GetLevel(r *http.Request) string {
	if current := currentHolder(r); current != nil && current.level != "" {
		return current.level
	}
	if settings, ok := conf.Lookup(); ok && settings.MessageLevel != "" {
		return strings.ToLower(settings.MessageLevel)
	}
	return Info
}

// Message is one user-facing notification.
type Message struct {
	Level string `json:"level"`
	Text  string `json:"text"`
	// ExtraTags are added to Tags, for example CSS classes.
	ExtraTags string `json:"extra_tags,omitempty"`
}

// String returns the text, so {{ message }} prints it.
func (m Message) String() string { return m.Text }

// Message returns the text ({{ message.message }}).
func (m Message) Message() string { return m.Text }

// LevelTag is the level name ({{ message.level_tag }}).
func (m Message) LevelTag() string { return m.Level }

// Tags joins the extra tags and the level, as used for CSS classes
// ({{ message.tags }}).
func (m Message) Tags() string {
	return strings.TrimSpace(m.ExtraTags + " " + m.Level)
}

const sessionKey = "_messages"

type contextKey struct{}

var messagesKey contextKey

type holder struct {
	session *sessions.Session
	display []Message
	outbox  []Message
	loaded  bool
	level   string
}

var holderPool = sync.Pool{New: func() any { return &holder{} }}

func acquireHolder(session *sessions.Session) *holder {
	current := holderPool.Get().(*holder)
	current.session = session
	current.display = current.display[:0]
	current.outbox = current.outbox[:0]
	current.loaded = false
	current.level = ""
	return current
}

func releaseHolder(current *holder) {
	if current == nil {
		return
	}
	current.session = nil
	if cap(current.display) > 64 {
		current.display = nil
	} else {
		current.display = current.display[:0]
	}
	if cap(current.outbox) > 64 {
		current.outbox = nil
	} else {
		current.outbox = current.outbox[:0]
	}
	current.loaded = false
	holderPool.Put(current)
}

func currentHolder(r *http.Request) *holder {
	if state := web.State(r); state != nil {
		if raw, ok := state.Get(messagesKey); ok {
			if current, ok := raw.(*holder); ok {
				return current
			}
		}
	}
	current, _ := r.Context().Value(messagesKey).(*holder)
	return current
}

func (h *holder) load() {
	if h.loaded {
		return
	}
	h.loaded = true
	if h.session == nil {
		return
	}
	if raw, ok := h.session.Get(sessionKey); ok {
		h.display = decode(raw)
		h.session.Delete(sessionKey)
	}
}

// Add queues a message for the next request. extraTags are optional. Messages
// below GetLevel are ignored; levels other than the built-in ones are kept.
func Add(r *http.Request, level, text string, extraTags ...string) {
	current := currentHolder(r)
	if current == nil {
		return
	}
	if rank, known := levelRank[level]; known && rank < levelRank[GetLevel(r)] {
		return
	}
	current.outbox = append(current.outbox, Message{Level: level, Text: text, ExtraTags: strings.Join(extraTags, " ")})
}

// Get returns the pending messages, including those added during this request,
// and marks them as shown.
func Get(r *http.Request) []Message {
	current := currentHolder(r)
	if current == nil {
		return nil
	}
	current.load()
	current.display = append(current.display, current.outbox...)
	current.outbox = current.outbox[:0]
	return append([]Message(nil), current.display...)
}

// Peek returns the pending messages without consuming them.
func Peek(r *http.Request) []Message {
	current := currentHolder(r)
	if current == nil {
		return nil
	}
	current.load()
	return append(append([]Message(nil), current.display...), current.outbox...)
}

// Middleware moves messages between the session and the request. Reading and
// writing session messages is deferred until Get or Add is used.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := sessions.FromContext(r)
		current := acquireHolder(session)
		state, request := web.EnsureState(r)
		state.Set(messagesKey, current)
		defer func() {
			if len(current.outbox) > 0 && session != nil {
				// Keep earlier messages that nobody has read yet.
				var pending []Message
				if !current.loaded {
					if raw, ok := session.Get(sessionKey); ok {
						pending = decode(raw)
					}
				}
				session.Set(sessionKey, append(pending, current.outbox...))
			}
			state.Delete(messagesKey)
			releaseHolder(current)
		}()
		next.ServeHTTP(w, request)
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
