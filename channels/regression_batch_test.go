package channels

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func TestWebSocketHubCloseUnblocksClientAndHandler(t *testing.T) {
	hub := NewHub()
	handler := WebSocket(WebSocketOptions{Hub: hub, Room: func(*web.Request) string { return "hubclose" }})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer server.Close()
	connection, reader := dialWebSocket(t, server.URL)
	defer connection.Close()
	deadline := time.Now().Add(time.Second)
	for hub.RoomCount("hubclose") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if hub.RoomCount("hubclose") != 1 {
		t.Fatalf("room count = %d", hub.RoomCount("hubclose"))
	}
	hub.Close()
	_ = connection.SetReadDeadline(time.Now().Add(2 * time.Second))
	opcode, _, err := readServerFrame(reader)
	if err != nil {
		t.Fatalf("hub.Close did not close idle WebSocket: %v", err)
	}
	if opcode != OpClose {
		t.Fatalf("opcode after hub.Close = %d, want Close", opcode)
	}
	deadline = time.Now().Add(time.Second)
	for hub.RoomCount("hubclose") != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if hub.RoomCount("hubclose") != 0 {
		t.Fatalf("room count after close = %d", hub.RoomCount("hubclose"))
	}
}
