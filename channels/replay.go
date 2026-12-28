package channels

import (
	"sync"
	"time"
)

// ReplayEvent is one retained room event with a monotonically increasing ID.
type ReplayEvent struct {
	ID    uint64
	Event string
	Data  []byte
	Time  time.Time
}

// ReplayBuffer keeps the most recent events per room for SSE Last-Event-ID
// reconnects. It is safe for concurrent publish and replay snapshots.
type ReplayBuffer struct {
	Size int

	mu    sync.Mutex
	seq   uint64
	rooms map[string][]ReplayEvent
}

// NewReplayBuffer returns a per-room ring buffer; size defaults to 256.
func NewReplayBuffer(size int) *ReplayBuffer {
	if size <= 0 {
		size = 256
	}
	return &ReplayBuffer{Size: size, rooms: make(map[string][]ReplayEvent)}
}

func (b *ReplayBuffer) size() int {
	if b == nil {
		return 0
	}
	if b.Size <= 0 {
		return 256
	}
	return b.Size
}

// Add assigns a new event ID and records the event in room.
func (b *ReplayBuffer) Add(room, event string, data []byte, at time.Time) uint64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rooms == nil {
		b.rooms = make(map[string][]ReplayEvent)
	}
	b.seq++
	record := ReplayEvent{ID: b.seq, Event: event, Data: append([]byte(nil), data...), Time: at}
	events := append(b.rooms[room], record)
	if limit := b.size(); len(events) > limit {
		events = append([]ReplayEvent(nil), events[len(events)-limit:]...)
	}
	b.rooms[room] = events
	return record.ID
}

// Record stores a remotely-published event with its existing ID. IDs that are
// already present or non-increasing are ignored to keep replay snapshots
// ordered.
func (b *ReplayBuffer) Record(id uint64, room, event string, data []byte, at time.Time) {
	if b == nil || id == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rooms == nil {
		b.rooms = make(map[string][]ReplayEvent)
	}
	if id > b.seq {
		b.seq = id
	}
	events := b.rooms[room]
	for _, existing := range events {
		if existing.ID == id {
			return
		}
	}
	events = append(events, ReplayEvent{ID: id, Event: event, Data: append([]byte(nil), data...), Time: at})
	if limit := b.size(); len(events) > limit {
		events = append([]ReplayEvent(nil), events[len(events)-limit:]...)
	}
	b.rooms[room] = events
}

// Since returns retained events after lastID in order.
func (b *ReplayBuffer) Since(room string, lastID uint64) []ReplayEvent {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	events := b.rooms[room]
	out := make([]ReplayEvent, 0, len(events))
	for _, event := range events {
		if event.ID > lastID {
			out = append(out, ReplayEvent{
				ID: event.ID, Event: event.Event,
				Data: append([]byte(nil), event.Data...), Time: event.Time,
			})
		}
	}
	return out
}
