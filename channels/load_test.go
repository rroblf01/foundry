package channels

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func waitRoomCount(t *testing.T, hub *Hub, room string, want int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for hub.RoomCount(room) != want && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := hub.RoomCount(room); got != want {
		t.Fatalf("room %q subscribers = %d, want %d", room, got, want)
	}
}

func TestSSELoadManyConcurrentClients(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	const (
		clients  = 64
		messages = 8
	)
	handler := SSE(SSEOptions{
		Hub:       hub,
		Room:      func(*web.Request) string { return "load-sse" },
		KeepAlive: time.Hour,
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer server.Close()
	results := make(chan error, clients)
	var wg sync.WaitGroup
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
			if err != nil {
				results <- err
				return
			}
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				results <- fmt.Errorf("client %d connect: %w", index, err)
				return
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK {
				results <- fmt.Errorf("client %d status %d", index, response.StatusCode)
				return
			}
			reader := bufio.NewReader(response.Body)
			received := 0
			for received < messages {
				line, err := reader.ReadString('\n')
				if err != nil {
					results <- fmt.Errorf("client %d read after %d messages: %w", index, received, err)
					return
				}
				if strings.HasPrefix(line, "data: msg-") {
					received++
				}
			}
			results <- nil
		}(i)
	}
	waitRoomCount(t, hub, "load-sse", clients, 5*time.Second)
	var publishWG sync.WaitGroup
	for i := 0; i < messages; i++ {
		publishWG.Add(1)
		go func(i int) {
			defer publishWG.Done()
			hub.Publish("load-sse", fmt.Sprintf("ev-%d", i), []byte(fmt.Sprintf("msg-%d", i)))
		}(i)
	}
	publishWG.Wait()
	for i := 0; i < clients; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("timed out waiting for SSE clients (%d/%d completed)", i, clients)
		}
	}
	wg.Wait()
	waitRoomCount(t, hub, "load-sse", 0, 3*time.Second)
}

func TestWebSocketLoadManyClientsConcurrentBroadcast(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	const clients = 24
	handler := WebSocket(WebSocketOptions{
		Hub:  hub,
		Room: func(*web.Request) string { return "load-ws" },
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer server.Close()
	connections := make([]net.Conn, clients)
	readers := make([]*bufio.Reader, clients)
	for i := 0; i < clients; i++ {
		connection, reader := dialWebSocket(t, server.URL)
		connections[i] = connection
		readers[i] = reader
		defer connection.Close()
	}
	waitRoomCount(t, hub, "load-ws", clients, 5*time.Second)
	results := make(chan error, clients)
	var wg sync.WaitGroup
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			connection := connections[index]
			_ = connection.SetDeadline(time.Now().Add(15 * time.Second))
			payload := []byte(fmt.Sprintf(`{"event":"chat","data":{"client":%d}}`, index))
			if err := writeClientFrame(connection, OpText, payload); err != nil {
				results <- fmt.Errorf("client %d write: %w", index, err)
				return
			}
			received := 0
			for received < clients {
				opcode, data, err := readServerFrame(readers[index])
				if err != nil {
					results <- fmt.Errorf("client %d read after %d frames: %w", index, received, err)
					return
				}
				if opcode == OpText && strings.Contains(string(data), `"client"`) {
					received++
				}
			}
			results <- nil
		}(i)
	}
	for i := 0; i < clients; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("timed out waiting for websocket clients (%d/%d completed)", i, clients)
		}
	}
	wg.Wait()
	for _, connection := range connections {
		_ = connection.Close()
	}
	waitRoomCount(t, hub, "load-ws", 0, 3*time.Second)
}
