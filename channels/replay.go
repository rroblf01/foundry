package channels

import (
	"crypto/rand"
	"encoding/binary"
	"sync"
	"time"
)

// replayNodeBits is the number of low bits that identify the issuing buffer in
// the IDs of a hub connected to a broker. The IDs stay below 2^53.
const replayNodeBits = 11

// ReplayEvent is one retained room event with a monotonically increasing ID.
type ReplayEvent struct {
	ID    uint64
	Event string
	Data  []byte
	Time  time.Time
}

// ReplayBuffer keeps the most recent events per room for SSE Last-Event-ID
// reconnects. It is safe for concurrent publish and replay snapshots.
//
// IDs count up from the creation time of the buffer, so those of an earlier
// process are recognised as such. Once its Hub is connected to a broker they
// are built from the clock and a random buffer identifier instead, so that
// instances do not issue the same ID. A zero ReplayBuffer counts from 1.
type ReplayBuffer struct {
	Size int

	mu    sync.Mutex
	seq   uint64
	first uint64 // the ID preceding the first one a standalone buffer issues
	rooms map[string][]ReplayEvent

	shared bool
	node   uint64
}

// NewReplayBuffer returns a per-room ring buffer; size defaults to 256.
func NewReplayBuffer(size int) *ReplayBuffer {
	if size <= 0 {
		size = 256
	}
	first := uint64(time.Now().UnixMilli()) << replayNodeBits
	return &ReplayBuffer{Size: size, seq: first, first: first, rooms: make(map[string][]ReplayEvent)}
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

// distribute switches to IDs that are unique across instances.
func (b *ReplayBuffer) distribute() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.shared {
		return
	}
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	b.node = binary.BigEndian.Uint64(raw[:]) & (1<<replayNodeBits - 1)
	b.shared = true
}

func (b *ReplayBuffer) nextIDLocked() uint64 {
	if !b.shared {
		return b.seq + 1
	}
	id := uint64(time.Now().UnixMilli())<<replayNodeBits | b.node
	if id <= b.seq {
		id = (b.seq>>replayNodeBits+1)<<replayNodeBits | b.node
	}
	return id
}

// resumeFrom returns the ID to replay after. When a standalone buffer never
// issued lastID, the process was restarted, so everything it retains is new to
// the client.
func (b *ReplayBuffer) resumeFrom(lastID uint64) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.shared && (lastID > b.seq || lastID < b.first) {
		return 0
	}
	return lastID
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
	b.seq = b.nextIDLocked()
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

// Since returns the retained events that follow lastID, in the order they were
// recorded. When lastID is no longer retained it returns those with a greater
// ID.
func (b *ReplayBuffer) Since(room string, lastID uint64) []ReplayEvent {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	events := b.rooms[room]
	position := -1
	for i, event := range events {
		if event.ID == lastID {
			position = i
			break
		}
	}
	out := make([]ReplayEvent, 0, len(events))
	for i, event := range events {
		if i > position && (position >= 0 || event.ID > lastID) {
			out = append(out, ReplayEvent{
				ID: event.ID, Event: event.Event,
				Data: append([]byte(nil), event.Data...), Time: event.Time,
			})
		}
	}
	return out
}
