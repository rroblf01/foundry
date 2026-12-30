// Package channels provides in-process pub/sub rooms, Server-Sent Events and
// a minimal RFC 6455 WebSocket implementation for realtime Foundry handlers.
package channels

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// Message is one event published to a room.
type Message struct {
	ID    uint64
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
//
// A Hub can be connected to a Broker (for example PostgresBroker) so several
// application instances share rooms. Local subscribers still receive
// messages immediately; the broker forwards them to the other instances.
type Hub struct {
	mu     sync.RWMutex
	rooms  map[string]map[*Subscription]struct{}
	closed bool

	origin       string
	broker       Broker
	brokerTopic  string
	brokerCancel func()
	replay       *ReplayBuffer

	// publishMu keeps replay IDs in the same order as local delivery.
	publishMu sync.Mutex
}

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{rooms: make(map[string]map[*Subscription]struct{}), origin: newOriginID()}
}

func (h *Hub) ensureOriginLocked() {
	if h.origin == "" {
		h.origin = newOriginID()
	}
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

// Publish sends a message to every local subscriber in room, forwards it to
// the connected broker when present and returns the number of local deliveries
// queued. Broker errors are reported by PublishContext; Publish ignores them so
// existing fire-and-forget callers keep their signature.
func (h *Hub) Publish(room, event string, data []byte) int {
	delivered, _ := h.PublishContext(context.Background(), room, event, data)
	return delivered
}

// PublishContext is Publish with error reporting for the broker transport.
func (h *Hub) PublishContext(ctx context.Context, room, event string, data []byte) (int, error) {
	message := Message{Room: room, Event: event, Data: append([]byte(nil), data...), Time: time.Now().UTC()}
	h.mu.RLock()
	replay := h.replay
	h.mu.RUnlock()
	h.publishMu.Lock()
	if replay != nil {
		message.ID = replay.Add(room, event, message.Data, message.Time)
	}
	delivered := h.publishLocal(message)
	h.publishMu.Unlock()

	h.mu.RLock()
	broker, topic := h.broker, h.brokerTopic
	origin := h.origin
	closed := h.closed
	h.mu.RUnlock()
	if closed || broker == nil {
		return delivered, nil
	}
	payload, err := json.Marshal(hubEnvelope{
		ID: message.ID, Origin: origin, Room: message.Room, Event: message.Event,
		Data: message.Data, Time: message.Time,
	})
	if err != nil {
		return delivered, err
	}
	if err := broker.Publish(ctx, topic, payload); err != nil {
		return delivered, err
	}
	return delivered, nil
}

func (h *Hub) publishLocal(message Message) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return 0
	}
	delivered := 0
	for subscription := range h.rooms[message.Room] {
		select {
		case subscription.messages <- message:
			delivered++
		case <-subscription.done:
		default:
		}
	}
	return delivered
}

type hubEnvelope struct {
	ID     uint64    `json:"i,omitempty"`
	Origin string    `json:"o"`
	Room   string    `json:"r"`
	Event  string    `json:"e"`
	Data   []byte    `json:"d,omitempty"`
	Time   time.Time `json:"t"`
}

// Connect attaches the hub to a broker topic. Messages published on this hub
// are forwarded to the broker and messages from other hubs are delivered to
// local subscribers. The returned function detaches the broker, and Close
// detaches it automatically.
func (h *Hub) Connect(ctx context.Context, broker Broker, topic string) (func(), error) {
	if h == nil {
		return nil, errNilHub
	}
	if broker == nil {
		return nil, errNilBroker
	}
	h.mu.Lock()
	h.ensureOriginLocked()
	if h.brokerCancel != nil {
		cancel := h.brokerCancel
		h.brokerCancel = nil
		h.mu.Unlock()
		cancel()
		h.mu.Lock()
	}
	h.broker = broker
	h.brokerTopic = topic
	h.replay.distribute()
	h.mu.Unlock()

	cancelBroker, err := broker.Subscribe(ctx, topic, func(payload []byte) {
		var envelope hubEnvelope
		if err := json.Unmarshal(payload, &envelope); err != nil {
			return
		}
		h.mu.RLock()
		if h.closed || h.broker != broker || h.origin == envelope.Origin {
			h.mu.RUnlock()
			return
		}
		h.mu.RUnlock()
		h.mu.RLock()
		replay := h.replay
		h.mu.RUnlock()
		h.publishMu.Lock()
		defer h.publishMu.Unlock()
		if replay != nil && envelope.ID != 0 {
			replay.Record(envelope.ID, envelope.Room, envelope.Event, envelope.Data, envelope.Time)
		}
		h.publishLocal(Message{
			ID: envelope.ID, Room: envelope.Room, Event: envelope.Event,
			Data: append([]byte(nil), envelope.Data...), Time: envelope.Time,
		})
	})
	if err != nil {
		h.mu.Lock()
		if h.broker == broker {
			h.broker = nil
			h.brokerTopic = ""
		}
		h.mu.Unlock()
		return nil, err
	}
	h.mu.Lock()
	if h.closed || h.broker != broker {
		h.mu.Unlock()
		if cancelBroker != nil {
			cancelBroker()
		}
		return func() {}, nil
	}
	h.brokerCancel = cancelBroker
	h.mu.Unlock()
	detach := func() {
		h.mu.Lock()
		if h.broker == broker {
			h.broker = nil
			h.brokerTopic = ""
		}
		brokerCancel := h.brokerCancel
		h.brokerCancel = nil
		h.mu.Unlock()
		if brokerCancel != nil {
			brokerCancel()
		}
	}
	return detach, nil
}

// SetReplayBuffer enables per-room event replay and ID assignment. Call it
// before publishing; pass nil to disable replay.
func (h *Hub) SetReplayBuffer(buffer *ReplayBuffer) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.replay = buffer
	if h.broker != nil {
		buffer.distribute()
	}
	h.mu.Unlock()
}

// MemberRoom returns the conventional hub room used for peer-targeted
// messages. A peer subscribes to MemberRoom(id) and other instances publish
// with PublishMember.
func MemberRoom(member string) string { return "member:" + member }

// PublishMember publishes an event to a specific peer room across brokers.
func (h *Hub) PublishMember(member, event string, data []byte) int {
	return h.Publish(MemberRoom(member), event, data)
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
	h.broker = nil
	h.brokerTopic = ""
	brokerCancel := h.brokerCancel
	h.brokerCancel = nil
	h.mu.Unlock()
	if brokerCancel != nil {
		brokerCancel()
	}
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
