package channels

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func TestHubPubSub(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	first := hub.Subscribe("room", 2)
	second := hub.Subscribe("room", 2)
	if hub.RoomCount("room") != 2 {
		t.Fatalf("room count = %d", hub.RoomCount("room"))
	}
	if delivered := hub.Publish("room", "greeting", []byte(`{"hello":"world"}`)); delivered != 2 {
		t.Fatalf("delivered = %d", delivered)
	}
	for _, subscription := range []*Subscription{first, second} {
		select {
		case message := <-subscription.Messages():
			if message.Event != "greeting" || string(message.Data) != `{"hello":"world"}` {
				t.Fatalf("message = %+v", message)
			}
		case <-time.After(time.Second):
			t.Fatal("message not delivered")
		}
	}
	first.Close()
	if hub.RoomCount("room") != 1 {
		t.Fatalf("room count after close = %d", hub.RoomCount("room"))
	}
	if err := hub.PublishJSON("other", "event", map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	hub.Close()
	if delivered := hub.Publish("room", "after", nil); delivered != 0 {
		t.Fatalf("closed hub delivered %d", delivered)
	}
}

func TestSSEStream(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	handler := SSE(SSEOptions{
		Hub:       hub,
		Room:      func(r *web.Request) string { return "updates" },
		KeepAlive: time.Hour,
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("content type = %q", contentType)
	}
	deadline := time.Now().Add(time.Second)
	for hub.RoomCount("updates") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if hub.RoomCount("updates") != 1 {
		t.Fatal("SSE handler did not subscribe")
	}
	hub.Publish("updates", "update", []byte("line1\nline2"))
	reader := bufio.NewReader(response.Body)
	var lines []string
	for len(lines) < 4 {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read: %v (lines=%v)", err, lines)
		}
		lines = append(lines, strings.TrimRight(line, "\r\n"))
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "event: update") || !strings.Contains(joined, "data: line1") || !strings.Contains(joined, "data: line2") {
		t.Fatalf("stream = %q", joined)
	}
	cancel()
}

func TestWebSocketUpgradeAndEcho(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, err := Upgrade(w, r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer connection.Close()
		for {
			opcode, payload, err := connection.ReadMessage()
			if err != nil {
				return
			}
			if opcode == OpText {
				if err := connection.WriteMessage(OpText, payload); err != nil {
					return
				}
			}
		}
	}))
	defer server.Close()
	address := strings.TrimPrefix(server.URL, "http://")
	connection, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(5 * time.Second))
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	fmt.Fprintf(connection, "GET / HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", address, key)
	reader := bufio.NewReader(connection)
	status, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status, "101 Switching Protocols") {
		t.Fatalf("status = %q", status)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	if err := writeClientFrame(connection, OpText, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	opcode, payload, err := readServerFrame(reader)
	if err != nil {
		t.Fatal(err)
	}
	if opcode != OpText || string(payload) != "hello" {
		t.Fatalf("echo = %d %q", opcode, payload)
	}
}

func writeClientFrame(connection net.Conn, opcode int, payload []byte) error {
	header := []byte{0x80 | byte(opcode)}
	mask := []byte{1, 2, 3, 4}
	switch {
	case len(payload) < 126:
		header = append(header, 0x80|byte(len(payload)))
	default:
		header = append(header, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	}
	header = append(header, mask...)
	masked := make([]byte, len(payload))
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := connection.Write(header); err != nil {
		return err
	}
	_, err := connection.Write(masked)
	return err
}

func readServerFrame(reader *bufio.Reader) (int, []byte, error) {
	header := make([]byte, 2)
	if _, err := io.ReadFull(reader, header); err != nil {
		return 0, nil, err
	}
	opcode := int(header[0] & 0x0f)
	length := int(header[1] & 0x7f)
	if length == 126 {
		extended := make([]byte, 2)
		if _, err := io.ReadFull(reader, extended); err != nil {
			return 0, nil, err
		}
		length = int(binary.BigEndian.Uint16(extended))
	} else if length == 127 {
		extended := make([]byte, 8)
		if _, err := io.ReadFull(reader, extended); err != nil {
			return 0, nil, err
		}
		length = int(binary.BigEndian.Uint64(extended))
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return 0, nil, err
	}
	return opcode, payload, nil
}
