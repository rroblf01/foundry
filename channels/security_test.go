package channels

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func webSocketHandshake(t *testing.T, serverURL string, headers map[string]string) (int, net.Conn, *bufio.Reader) {
	t.Helper()
	parsed, err := url.Parse(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := net.Dial("tcp", parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	_ = connection.SetDeadline(time.Now().Add(5 * time.Second))
	var request strings.Builder
	fmt.Fprintf(&request, "GET / HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n", parsed.Host)
	for key, value := range headers {
		fmt.Fprintf(&request, "%s: %s\r\n", key, value)
	}
	request.WriteString("\r\n")
	if _, err := connection.Write([]byte(request.String())); err != nil {
		connection.Close()
		t.Fatal(err)
	}
	reader := bufio.NewReader(connection)
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		connection.Close()
		t.Fatal(err)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			connection.Close()
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	fields := strings.Fields(statusLine)
	code := 0
	if len(fields) >= 2 {
		fmt.Sscanf(fields[1], "%d", &code)
	}
	return code, connection, reader
}

func TestWebSocketOriginPolicy(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	handler := WebSocket(WebSocketOptions{Hub: hub, Room: func(*web.Request) string { return "origin" }})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer server.Close()

	// Non-browser clients without Origin remain allowed.
	code, connection, _ := webSocketHandshake(t, server.URL, nil)
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("no-origin status = %d", code)
	}
	connection.Close()

	code, connection, _ = webSocketHandshake(t, server.URL, map[string]string{"Origin": server.URL})
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("same-origin status = %d", code)
	}
	connection.Close()

	for _, origin := range []string{"http://evil.example", "https://evil.example", "null", "not a url"} {
		code, connection, _ = webSocketHandshake(t, server.URL, map[string]string{"Origin": origin})
		connection.Close()
		if code != http.StatusForbidden {
			t.Errorf("origin %q status = %d, want 403", origin, code)
		}
	}

	allowedHub := NewHub()
	defer allowedHub.Close()
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WebSocket(WebSocketOptions{
			Hub: allowedHub, Room: func(*web.Request) string { return "allowed" },
			AllowedOrigins: []string{"https://trusted.example"},
		})(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer allowed.Close()
	code, connection, _ = webSocketHandshake(t, allowed.URL, map[string]string{"Origin": "https://trusted.example"})
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("allowed origin status = %d", code)
	}
	connection.Close()
	code, connection, _ = webSocketHandshake(t, allowed.URL, map[string]string{"Origin": "https://evil.example"})
	connection.Close()
	if code != http.StatusForbidden {
		t.Fatalf("unlisted origin status = %d", code)
	}

	custom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WebSocket(WebSocketOptions{
			Hub: NewHub(), Room: func(*web.Request) string { return "custom" },
			CheckOrigin: func(r *http.Request) bool {
				return r.Header.Get("Origin") == "https://custom.example" || r.Header.Get("Origin") == ""
			},
		})(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer custom.Close()
	code, connection, _ = webSocketHandshake(t, custom.URL, map[string]string{"Origin": "https://custom.example"})
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("custom allowed status = %d", code)
	}
	connection.Close()
	code, connection, _ = webSocketHandshake(t, custom.URL, map[string]string{"Origin": "https://other.example"})
	connection.Close()
	if code != http.StatusForbidden {
		t.Fatalf("custom rejected status = %d", code)
	}
}

func TestUpgradeRejectsCrossOrigin(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, err := Upgrade(w, r)
		if errors.Is(err, ErrOriginNotAllowed) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		connection.Close()
	}))
	defer server.Close()
	code, connection, _ := webSocketHandshake(t, server.URL, map[string]string{"Origin": "http://evil.example"})
	connection.Close()
	if code != http.StatusForbidden {
		t.Fatalf("upgrade cross-origin status = %d, want 403", code)
	}
	code, connection, _ = webSocketHandshake(t, server.URL, map[string]string{"Origin": server.URL})
	connection.Close()
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade same-origin status = %d", code)
	}
}

func TestWriteSSENormalizesInjectedLineEndings(t *testing.T) {
	recorder := httptest.NewRecorder()
	if err := writeSSE(recorder, Message{
		Event: "task\r\ndata: forged\r\n",
		Data:  []byte("line1\r\nline2\rline3\nline4"),
	}); err != nil {
		t.Fatal(err)
	}
	got := recorder.Body.String()
	want := "event: taskdata: forged\ndata: line1\ndata: line2\ndata: line3\ndata: line4\n\n"
	if got != want {
		t.Fatalf("writeSSE = %q, want %q", got, want)
	}
	if strings.Contains(got, "\r") {
		t.Fatal("SSE output contains a raw carriage return")
	}
}
