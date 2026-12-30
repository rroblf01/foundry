package channels

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/redis"
	"github.com/rroblf01/foundry/v3/web"
)

// collectSSE connects to room "r", runs publish once subscribed and returns the
// event IDs received until want of them arrived or a timeout expired.
func collectSSE(t *testing.T, hub *Hub, replay *ReplayBuffer, lastID string, want int, publish func()) []string {
	t.Helper()
	handler := SSE(SSEOptions{Hub: hub, Replay: replay, Room: func(*web.Request) string { return "r" }})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r})
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if lastID != "" {
		request.Header.Set("Last-Event-ID", lastID)
	}
	published := make(chan struct{})
	go func() {
		defer close(published)
		for hub.RoomCount("r") == 0 && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		publish()
	}()
	var ids []string
	// Headers are only flushed once the handler is subscribed.
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	<-published
	scanner := bufio.NewScanner(response.Body)
	for len(ids) < want && scanner.Scan() {
		if id, ok := strings.CutPrefix(scanner.Text(), "id: "); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func replayHub(broker Broker, t *testing.T) (*Hub, *ReplayBuffer) {
	t.Helper()
	hub, buffer := NewHub(), NewReplayBuffer(256)
	hub.SetReplayBuffer(buffer)
	if broker != nil {
		if _, err := hub.Connect(context.Background(), broker, "topic"); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(hub.Close)
	return hub, buffer
}

func TestSSEKeepsEveryConcurrentPublish(t *testing.T) {
	for round := 0; round < 10; round++ {
		hub, buffer := replayHub(nil, t)
		ids := collectSSE(t, hub, buffer, "", 30, func() {
			var wg sync.WaitGroup
			for i := 0; i < 30; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					hub.Publish("r", "e", []byte("1"))
				}()
			}
			wg.Wait()
		})
		if len(ids) != 30 {
			t.Fatalf("received %d of 30 events", len(ids))
		}
	}
}

func TestSSEResumesAfterServerRestart(t *testing.T) {
	hub, buffer := replayHub(nil, t)
	ids := collectSSE(t, hub, buffer, "5000", 3, func() {
		for i := 0; i < 3; i++ {
			hub.Publish("r", "e", []byte("1"))
		}
	})
	if len(ids) != 3 {
		t.Fatalf("received %v", ids)
	}
}

type loopBroker struct {
	mu       sync.Mutex
	handlers []func([]byte)
}

func (b *loopBroker) Publish(_ context.Context, _ string, payload []byte) error {
	b.mu.Lock()
	handlers := append([]func([]byte){}, b.handlers...)
	b.mu.Unlock()
	for _, handler := range handlers {
		handler(payload)
	}
	return nil
}

func (b *loopBroker) Subscribe(_ context.Context, _ string, handler func([]byte)) (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers = append(b.handlers, handler)
	return func() {}, nil
}

func TestReplayIDsAreUniqueAcrossInstances(t *testing.T) {
	broker := &loopBroker{}
	first, buffer := replayHub(broker, t)
	for i := 0; i < 5; i++ {
		first.Publish("r", "old", []byte("0"))
	}
	old := buffer.Since("r", 0)
	lastID := old[len(old)-1].ID
	late, lateBuffer := replayHub(broker, t)
	// Distinct nodes, so that the random identifiers cannot collide.
	buffer.node, lateBuffer.node = 1, 2
	ids := collectSSE(t, first, buffer, strconv.FormatUint(lastID, 10), 1, func() {
		late.Publish("r", "new", []byte("1"))
	})
	if len(ids) != 1 {
		t.Fatalf("received %v", ids)
	}
	if got := len(buffer.Since("r", 0)); got != 6 {
		t.Fatalf("retained %d events", got)
	}
	if after := buffer.Since("r", lastID); len(after) != 1 || after[0].ID >= 1<<53 {
		t.Fatalf("after %d = %+v", lastID, after)
	}
}

func TestSinceFollowsRecordOrder(t *testing.T) {
	buffer := NewReplayBuffer(8)
	buffer.Record(10, "r", "a", nil, time.Now())
	buffer.Record(7, "r", "b", nil, time.Now())
	if got := buffer.Since("r", 10); len(got) != 1 || got[0].ID != 7 {
		t.Fatalf("Since = %+v", got)
	}
}

func TestDBPresenceCountPrefixIsExact(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "presence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	presence := NewPostgresPresence(connection)
	for _, room := range []string{"tenant_1:lobby", "tenantX1:lobby", "Room:x", "año%:a"} {
		if err := presence.Join(ctx, room, "member", time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	for prefix, want := range map[string]int{"tenant_1:": 1, "room:": 0, "Room:": 1, "año%": 1, "": 4} {
		got, err := presence.CountPrefix(ctx, prefix)
		if err != nil || got != want {
			t.Fatalf("CountPrefix(%q) = %d, %v; want %d", prefix, got, err, want)
		}
	}
}

func TestRedisPresenceNeverShortensRoomExpiry(t *testing.T) {
	var mu sync.Mutex
	var commands [][]string
	client, err := redis.NewClient(redis.Options{Dial: func(context.Context, string, string) (net.Conn, error) {
		local, remote := net.Pipe()
		go func() {
			reader := bufio.NewReader(remote)
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				count, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
				args := make([]string, count)
				for i := range args {
					header, _ := reader.ReadString('\n')
					size, _ := strconv.Atoi(strings.TrimSpace(header[1:]))
					data := make([]byte, size+2)
					if _, err := io.ReadFull(reader, data); err != nil {
						return
					}
					args[i] = string(data[:size])
				}
				mu.Lock()
				commands = append(commands, args)
				mu.Unlock()
				if _, err := remote.Write([]byte(":1\r\n")); err != nil {
					return
				}
			}
		}()
		return local, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := NewRedisPresence(client).Join(context.Background(), "r", "m", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(commands) != 1 || commands[0][0] != "EVALSHA" || commands[0][len(commands[0])-1] != "20000" {
		t.Fatalf("commands = %v", commands)
	}
	if !strings.Contains(redisPresenceJoinScript.Source, `redis.call("PTTL", KEYS[1]) < tonumber(ARGV[3])`) {
		t.Fatal("join script does not guard the expiry")
	}
}

func TestWebSocketSurvivesNonJSONPublish(t *testing.T) {
	for data, want := range map[string]string{"plain text": `"plain text"`, `{"a":1}`: `{"a":1}`, "": "null"} {
		encoded, err := json.Marshal(socketData([]byte(data)))
		if err != nil || string(encoded) != want {
			t.Fatalf("socketData(%q) = %s, %v", data, encoded, err)
		}
	}
}
