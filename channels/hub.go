// Package channels provides in-process pub/sub rooms, Server-Sent Events and
// a minimal RFC 6455 WebSocket implementation for realtime Foundry handlers.
package channels

import (
	"encoding/json"
	"sync"
	"time"
)

// Message is one event published to a room.
type Message struct {
	Room  string
	Event string
	Data  []byte
	Time  time.Time
}

// Subscription receives room messages.
type Subscription struct {
	hub      *Hub
	room     string
	messages chan Message
	done     chan struct{}
	once     sync.Once
}

// Messages returns the receive channel.
func (s *Subscription) Messages() <-chan Message { return s.messages }

// Close removes the subscription and closes its channel.
func (s *Subscription) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		close(s.done)
		if s.hub != nil {
			s.hub.remove(s)
		}
	})
}

// Hub is a concurrent room registry. Slow subscribers drop messages instead of
// blocking publishers.
type Hub struct {
	mu     sync.RWMutex
	rooms  map[string]map[*Subscription]struct{}
	closed bool
}

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{rooms: make(map[string]map[*Subscription]struct{})}
}

// Subscribe joins a room. Buffer controls how many pending messages a slow
// subscriber keeps; values below 1 default to 16.
func (h *Hub) Subscribe(room string, buffer int) *Subscription {
	if buffer < 1 {
		buffer = 16
	}
	subscription := &Subscription{
		hub: h, room: room,
		messages: make(chan Message, buffer),
		done:     make(chan struct{}),
	}
	h.mu.Lock()
	if h.rooms == nil {
		h.rooms = make(map[string]map[*Subscription]struct{})
	}
	if h.rooms[room] == nil {
		h.rooms[room] = make(map[*Subscription]struct{})
	}
	h.rooms[room][subscription] = struct{}{}
	h.mu.Unlock()
	return subscription
}

// Publish sends a message to every subscriber in room and returns the number
// of deliveries queued.
func (h *Hub) Publish(room, event string, data []byte) int {
	message := Message{Room: room, Event: event, Data: append([]byte(nil), data...), Time: time.Now().UTC()}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return 0
	}
	delivered := 0
	for subscription := range h.rooms[room] {
		select {
		case subscription.messages <- message:
			delivered++
		case <-subscription.done:
		default:
		}
	}
	return delivered
}

// PublishJSON encodes value and publishes it.
func (h *Hub) PublishJSON(room, event string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	h.Publish(room, event, data)
	return nil
}

// RoomCount returns the number of subscribers in room.
func (h *Hub) RoomCount(room string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.rooms[room])
}

// Close closes every subscription.
func (h *Hub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	rooms := h.rooms
	h.rooms = make(map[string]map[*Subscription]struct{})
	h.mu.Unlock()
	for _, subscriptions := range rooms {
		for subscription := range subscriptions {
			subscription.Close()
		}
	}
}

func (h *Hub) remove(subscription *Subscription) {
	h.mu.Lock()
	if room := h.rooms[subscription.room]; room != nil {
		delete(room, subscription)
		if len(room) == 0 {
			delete(h.rooms, subscription.room)
		}
	}
	h.mu.Unlock()
	close(subscription.messages)
}
