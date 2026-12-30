package channels

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/web"
)

func TestInMemoryPresenceExpiryAndCounts(t *testing.T) {
	now := time.Unix(1000, 0)
	presence := NewInMemoryPresence()
	presence.Now = func() time.Time { return now }
	ctx := context.Background()
	if err := presence.Join(ctx, "room:a", "peer1", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := presence.Join(ctx, "room:a", "peer2", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := presence.Join(ctx, "room:b", "peer3", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if count, _ := presence.Count(ctx, "room:a"); count != 2 {
		t.Fatalf("room count = %d", count)
	}
	if members, _ := presence.Members(ctx, "room:a"); len(members) != 2 || members[0] != "peer1" {
		t.Fatalf("members = %v", members)
	}
	if count, _ := presence.CountPrefix(ctx, "room:"); count != 3 {
		t.Fatalf("prefix count = %d", count)
	}
	// peer1 refreshes while peer2 expires.
	now = now.Add(8 * time.Second)
	if err := presence.Join(ctx, "room:a", "peer1", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(3 * time.Second)
	if members, _ := presence.Members(ctx, "room:a"); len(members) != 1 || members[0] != "peer1" {
		t.Fatalf("members after expiry = %v", members)
	}
	if err := presence.Leave(ctx, "room:a", "peer1"); err != nil {
		t.Fatal(err)
	}
	if count, _ := presence.Count(ctx, "room:a"); count != 0 {
		t.Fatalf("count after leave = %d", count)
	}
	if err := presence.Join(ctx, "", "x", time.Second); err == nil {
		t.Fatal("empty room accepted")
	}
}

func TestDBPresenceSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "presence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	now := time.Unix(2000, 0)
	presence := NewPostgresPresence(connection)
	presence.Now = func() time.Time { return now }
	ctx := context.Background()
	if err := presence.Join(ctx, "webrtc:1", "peer-a", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := presence.Join(ctx, "webrtc:1", "peer-b", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := presence.Join(ctx, "webrtc:2", "peer-c", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if count, err := presence.Count(ctx, "webrtc:1"); err != nil || count != 2 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if members, err := presence.Members(ctx, "webrtc:1"); err != nil || len(members) != 2 {
		t.Fatalf("members = %v, %v", members, err)
	}
	if count, err := presence.CountPrefix(ctx, "webrtc:"); err != nil || count != 3 {
		t.Fatalf("prefix count = %d, %v", count, err)
	}
	now = now.Add(31 * time.Second)
	if count, err := presence.CountPrefix(ctx, "webrtc:"); err != nil || count != 0 {
		t.Fatalf("expired count = %d, %v", count, err)
	}
	// Joining again after expiry works; explicit leave removes.
	if err := presence.Join(ctx, "webrtc:1", "peer-a", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := presence.Leave(ctx, "webrtc:1", "peer-a"); err != nil {
		t.Fatal(err)
	}
	if count, err := presence.Count(ctx, "webrtc:1"); err != nil || count != 0 {
		t.Fatalf("count after leave = %d, %v", count, err)
	}
}

func TestReplayBufferAndSSELastEventID(t *testing.T) {
	buffer := NewReplayBuffer(3)
	hub := NewHub()
	defer hub.Close()
	hub.SetReplayBuffer(buffer)
	for i := 1; i <= 4; i++ {
		hub.Publish("room", "update", []byte(strings.Repeat("x", i)))
	}
	// Only the last three of the four events are retained.
	since := buffer.Since("room", buffer.first+1)
	id := func(n uint64) string { return fmt.Sprintf("id: %d\n", buffer.first+n) }
	if len(since) != 3 || since[0].ID != buffer.first+2 || since[2].ID != buffer.first+4 {
		t.Fatalf("replay since 1 = %+v", since)
	}
	handler := SSE(SSEOptions{
		Hub:       hub,
		Room:      func(*web.Request) string { return "room" },
		KeepAlive: time.Hour,
		Replay:    buffer,
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	request.Header.Set("Last-Event-ID", strconv.FormatUint(buffer.first+2, 10))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	var lines []string
	for len(lines) < 8 {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read: %v lines=%v", err, lines)
		}
		lines = append(lines, strings.TrimRight(line, "\r\n"))
	}
	body := strings.Join(lines, "\n")
	if strings.Contains(body, id(1)) || strings.Contains(body, id(2)) {
		t.Fatalf("replayed events at or before Last-Event-ID: %q", body)
	}
	if !strings.Contains(body, id(3)) || !strings.Contains(body, id(4)) {
		t.Fatalf("missing replayed ids: %q", body)
	}
	if strings.Index(body, id(3)) > strings.Index(body, id(4)) {
		t.Fatalf("replayed events out of order: %q", body)
	}
	cancel()
}

func TestHubPublishMemberAcrossBroker(t *testing.T) {
	broker := newMemoryBroker()
	nodeA, nodeB := NewHub(), NewHub()
	defer nodeA.Close()
	defer nodeB.Close()
	if _, err := nodeA.Connect(context.Background(), broker, "app"); err != nil {
		t.Fatal(err)
	}
	if _, err := nodeB.Connect(context.Background(), broker, "app"); err != nil {
		t.Fatal(err)
	}
	remote := nodeA.Subscribe(MemberRoom("peer-7"), 2)
	defer remote.Close()
	if _, err := nodeB.PublishContext(context.Background(), MemberRoom("peer-7"), "signal", []byte("offer")); err != nil {
		t.Fatal(err)
	}
	select {
	case message := <-remote.Messages():
		if string(message.Data) != "offer" {
			t.Fatalf("peer message = %+v", message)
		}
	case <-time.After(time.Second):
		t.Fatal("peer-targeted message was not bridged")
	}
}

func TestRedisPresenceIntegration(t *testing.T) {
	client := testRedisClient(t)
	prefix := "foundry_test_presence_" + time.Now().Format("150405.000000000")
	presence := &RedisPresence{Client: client, Prefix: prefix}
	ctx := context.Background()
	if err := presence.Join(ctx, "room:1", "peer-a", time.Second); err != nil {
		t.Fatal(err)
	}
	if err := presence.Join(ctx, "room:1", "peer-b", time.Second); err != nil {
		t.Fatal(err)
	}
	if err := presence.Join(ctx, "room:2", "peer-c", time.Second); err != nil {
		t.Fatal(err)
	}
	if count, err := presence.Count(ctx, "room:1"); err != nil || count != 2 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if members, err := presence.Members(ctx, "room:1"); err != nil || len(members) != 2 || members[0] != "peer-a" {
		t.Fatalf("members = %v, %v", members, err)
	}
	if count, err := presence.CountPrefix(ctx, "room:"); err != nil || count != 3 {
		t.Fatalf("prefix count = %d, %v", count, err)
	}
	if err := presence.Leave(ctx, "room:1", "peer-a"); err != nil {
		t.Fatal(err)
	}
	if count, err := presence.Count(ctx, "room:1"); err != nil || count != 1 {
		t.Fatalf("count after leave = %d, %v", count, err)
	}
}

func TestSSEStopsOnDrain(t *testing.T) {
	drain := web.NewDrain()
	hub := NewHub()
	defer hub.Close()
	handler := SSE(SSEOptions{Hub: hub, Room: func(*web.Request) string { return "drain" }, KeepAlive: time.Hour})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/events", nil)
	request = request.WithContext(drain.WithContext(request.Context()))
	done := make(chan struct{})
	go func() {
		handler(recorder, &web.Request{Request: request, Params: map[string]string{}})
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for hub.RoomCount("drain") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if hub.RoomCount("drain") != 1 {
		t.Fatal("SSE did not subscribe")
	}
	drain.Start()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE did not stop on drain")
	}
	if hub.RoomCount("drain") != 0 {
		t.Fatalf("room count after drain = %d", hub.RoomCount("drain"))
	}
}
