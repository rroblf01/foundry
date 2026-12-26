package channels

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func TestHubEdgesAndJSONErrors(t *testing.T) {
	var hub Hub
	if hub.RoomCount("missing") != 0 {
		t.Fatal("empty hub reported subscribers")
	}
	if delivered := hub.Publish("missing", "event", nil); delivered != 0 {
		t.Fatalf("publish to empty room = %d", delivered)
	}
	subscription := hub.Subscribe("room", 0)
	if cap(subscription.messages) != 16 {
		t.Fatalf("default buffer = %d", cap(subscription.messages))
	}
	if delivered := hub.Publish("room", "first", []byte("one")); delivered != 1 {
		t.Fatalf("first publish = %d", delivered)
	}
	message := <-subscription.Messages()
	if message.Event != "first" || string(message.Data) != "one" || message.Room != "room" {
		t.Fatalf("message = %+v", message)
	}
	// Make a tiny-buffer subscriber drop excess messages instead of blocking.
	slow := hub.Subscribe("slow", 1)
	defer slow.Close()
	if hub.Publish("slow", "one", nil) != 1 || hub.Publish("slow", "two", nil) != 0 {
		t.Fatal("slow subscriber did not drop messages")
	}
	if err := hub.PublishJSON("room", "bad", make(chan int)); err == nil {
		t.Fatal("PublishJSON accepted a channel")
	}
	if err := hub.PublishJSON("room", "json", map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	if err := SSEJSON(&hub, "room", "sse-json", map[string]any{"x": 2}); err != nil {
		t.Fatal(err)
	}
	if err := SSEJSON(&hub, "room", "bad", make(chan int)); err == nil {
		t.Fatal("SSEJSON accepted a channel")
	}
	subscription.Close()
	subscription.Close()
	var nilSubscription *Subscription
	nilSubscription.Close()
	if hub.RoomCount("room") != 0 {
		// The subscription was closed; publishing helpers add no subscribers.
		t.Fatalf("room count = %d", hub.RoomCount("room"))
	}
	hub.Close()
	hub.Close()
	if hub.Publish("room", "after", nil) != 0 {
		t.Fatal("closed hub delivered messages")
	}
}

type nonFlusher struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *nonFlusher) Header() http.Header         { return w.header }
func (w *nonFlusher) Write(p []byte) (int, error) { return w.body.Write(p) }
func (w *nonFlusher) WriteHeader(status int)      { w.status = status }

type failingWriter struct {
	writes int
	failAt int
}

func (w *failingWriter) Header() http.Header { return make(http.Header) }
func (w *failingWriter) WriteHeader(int)     {}
func (w *failingWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes >= w.failAt {
		return 0, errors.New("write failed")
	}
	return len(p), nil
}

type failingResponseWriter struct {
	header http.Header
	status int
	after  int
}

func (w *failingResponseWriter) Header() http.Header { return w.header }
func (w *failingResponseWriter) WriteHeader(status int) {
	w.status = status
}
func (w *failingResponseWriter) Write(p []byte) (int, error) {
	w.after++
	if w.after > 1 {
		return 0, errors.New("stream write failed")
	}
	return len(p), nil
}
func (w *failingResponseWriter) Flush() {}

func TestSSEAndWriteSSE(t *testing.T) {
	handler := SSE(SSEOptions{})
	recorder := &nonFlusher{header: make(http.Header)}
	handler(recorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/sse", nil), Params: map[string]string{}})
	if recorder.status != http.StatusInternalServerError {
		t.Fatalf("non-flusher status = %d body=%s", recorder.status, recorder.body.String())
	}

	hub := NewHub()
	defer hub.Close()
	recorder2 := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/events", nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	request = request.WithContext(ctx)
	handler = SSE(SSEOptions{Hub: hub, Retry: 150 * time.Millisecond, KeepAlive: time.Hour})
	handler(recorder2, &web.Request{Request: request, Params: map[string]string{}})
	if body := recorder2.Body.String(); !strings.Contains(body, "retry: 150\n\n") {
		t.Fatalf("retry line missing: %q", body)
	}
	if hub.RoomCount("/events") != 0 {
		t.Fatal("subscription leaked after canceled request")
	}

	rec := httptest.NewRecorder()
	if err := writeSSE(rec, Message{Event: "e", Data: []byte("a\nb")}); err != nil {
		t.Fatal(err)
	}
	if got := rec.Body.String(); got != "event: e\ndata: a\ndata: b\n\n" {
		t.Fatalf("writeSSE = %q", got)
	}
	rec = httptest.NewRecorder()
	if err := writeSSE(rec, Message{Event: "line\r\nbreak"}); err != nil {
		t.Fatal(err)
	}
	if got := rec.Body.String(); got != "event: linebreak\ndata: {}\n\n" {
		t.Fatalf("writeSSE default data = %q", got)
	}
	if sanitizeEvent("a\r\nb") != "ab" {
		t.Fatal("sanitizeEvent did not strip newlines")
	}
	for _, failAt := range []int{1, 2, 3} {
		writer := &failingWriter{failAt: failAt}
		if err := writeSSE(writer, Message{Event: "e", Data: []byte("d")}); err == nil {
			t.Errorf("writeSSE did not fail at write %d", failAt)
		}
	}
	for _, failAt := range []int{1, 2} {
		writer := &failingWriter{failAt: failAt}
		if err := writeSSE(writer, Message{Data: []byte("d")}); err == nil {
			t.Errorf("writeSSE without event did not fail at write %d", failAt)
		}
	}

	// Keep-alive ticker branch.
	hub2 := NewHub()
	streamHandler := SSE(SSEOptions{Hub: hub2, KeepAlive: 5 * time.Millisecond})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		streamHandler(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer server.Close()
	streamCtx, streamCancel := context.WithCancel(context.Background())
	streamRequest, _ := http.NewRequestWithContext(streamCtx, http.MethodGet, server.URL, nil)
	response, err := http.DefaultClient.Do(streamRequest)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(response.Body)
	line, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != ": keep-alive" {
		t.Fatalf("keep-alive line = %q, %v", line, err)
	}
	streamCancel()
	response.Body.Close()

	// A closed hub terminates an active stream.
	hub3 := NewHub()
	recorder3 := httptest.NewRecorder()
	done := make(chan struct{})
	handler3 := SSE(SSEOptions{Hub: hub3, KeepAlive: time.Hour})
	go func() {
		handler3(recorder3, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/stop", nil), Params: map[string]string{}})
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for hub3.RoomCount("/stop") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if hub3.RoomCount("/stop") != 1 {
		t.Fatal("stream did not subscribe")
	}
	hub3.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE did not stop after hub close")
	}

	// Stream write failure exits the handler.
	failingHub := NewHub()
	defer failingHub.Close()
	failingRecorder := &failingResponseWriter{header: make(http.Header)}
	failingDone := make(chan struct{})
	go func() {
		handler4 := SSE(SSEOptions{Hub: failingHub, Retry: 10 * time.Millisecond, KeepAlive: time.Hour})
		handler4(failingRecorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/fail", nil), Params: map[string]string{}})
		close(failingDone)
	}()
	deadline = time.Now().Add(time.Second)
	for failingHub.RoomCount("/fail") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	failingHub.Publish("/fail", "event", []byte("data"))
	select {
	case <-failingDone:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE did not stop after write failure")
	}
}

func TestUpgradeValidationAndAccept(t *testing.T) {
	if headerContains("keep-alive, upgrade", "Upgrade") != true || headerContains("", "upgrade") {
		t.Fatal("headerContains mismatch")
	}
	if accept := websocketAccept("dGhlIHNhbXBsZSBub25jZQ=="); accept != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("websocketAccept = %q", accept)
	}
	valid := func() *http.Request {
		request := httptest.NewRequest(http.MethodGet, "/ws", nil)
		request.Header.Set("Connection", "keep-alive, Upgrade")
		request.Header.Set("Upgrade", "websocket")
		request.Header.Set("Sec-WebSocket-Version", "13")
		request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		return request
	}
	cases := []struct {
		name   string
		mutate func(*http.Request)
		want   string
	}{
		{"method", func(r *http.Request) { r.Method = http.MethodPost }, "requires GET"},
		{"connection", func(r *http.Request) { r.Header.Set("Connection", "close") }, "not a WebSocket"},
		{"upgrade", func(r *http.Request) { r.Header.Set("Upgrade", "h2c") }, "not a WebSocket"},
		{"version", func(r *http.Request) { r.Header.Set("Sec-WebSocket-Version", "12") }, "unsupported"},
		{"key base64", func(r *http.Request) { r.Header.Set("Sec-WebSocket-Key", "!!!") }, "invalid Sec-WebSocket-Key"},
		{"key length", func(r *http.Request) { r.Header.Set("Sec-WebSocket-Key", "AAAA") }, "invalid Sec-WebSocket-Key"},
	}
	for _, test := range cases {
		request := valid()
		test.mutate(request)
		if _, err := Upgrade(httptest.NewRecorder(), request); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s error = %v, want %q", test.name, err, test.want)
		}
	}
	if _, err := Upgrade(httptest.NewRecorder(), valid()); err == nil || !strings.Contains(err.Error(), "hijacking") {
		t.Fatalf("non-hijacker error = %v", err)
	}
}

type memAddr string

func (a memAddr) Network() string { return "mem" }
func (a memAddr) String() string  { return string(a) }

type memConn struct {
	mu            sync.Mutex
	in            bytes.Buffer
	out           bytes.Buffer
	closed        bool
	closeCount    int
	readDeadline  time.Time
	writeDeadline time.Time
	failWrites    bool
}

func (c *memConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.in.Len() == 0 {
		return 0, io.EOF
	}
	return c.in.Read(p)
}
func (c *memConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failWrites {
		return 0, errors.New("write failed")
	}
	if c.closed {
		return 0, net.ErrClosed
	}
	return c.out.Write(p)
}
func (c *memConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.closeCount++
	c.mu.Unlock()
	return nil
}
func (c *memConn) LocalAddr() net.Addr  { return memAddr("local") }
func (c *memConn) RemoteAddr() net.Addr { return memAddr("remote") }
func (c *memConn) SetDeadline(deadline time.Time) error {
	c.mu.Lock()
	c.readDeadline, c.writeDeadline = deadline, deadline
	c.mu.Unlock()
	return nil
}
func (c *memConn) SetReadDeadline(deadline time.Time) error {
	c.mu.Lock()
	c.readDeadline = deadline
	c.mu.Unlock()
	return nil
}
func (c *memConn) SetWriteDeadline(deadline time.Time) error {
	c.mu.Lock()
	c.writeDeadline = deadline
	c.mu.Unlock()
	return nil
}

func clientFrame(fin bool, opcode byte, payload []byte, masked bool) []byte {
	header := []byte{opcode}
	if fin {
		header[0] |= 0x80
	}
	maskBit := byte(0)
	if masked {
		maskBit = 0x80
	}
	length := len(payload)
	switch {
	case length < 126:
		header = append(header, maskBit|byte(length))
	case length <= 0xffff:
		header = append(header, maskBit|126, byte(length>>8), byte(length))
	default:
		header = append(header, maskBit|127)
		var extended [8]byte
		binary.BigEndian.PutUint64(extended[:], uint64(length))
		header = append(header, extended[:]...)
	}
	if !masked {
		return append(header, payload...)
	}
	mask := []byte{1, 2, 3, 4}
	header = append(header, mask...)
	maskedPayload := make([]byte, len(payload))
	for i := range payload {
		maskedPayload[i] = payload[i] ^ mask[i%4]
	}
	return append(header, maskedPayload...)
}

func newMemConn(input []byte) (*Conn, *memConn) {
	raw := &memConn{}
	raw.in.Write(input)
	return &Conn{conn: raw, br: bufio.NewReader(raw)}, raw
}

func readOutputFrame(t *testing.T, raw *memConn) (int, []byte) {
	t.Helper()
	raw.mu.Lock()
	data := append([]byte(nil), raw.out.Bytes()...)
	raw.mu.Unlock()
	reader := bufio.NewReader(bytes.NewReader(data))
	opcode, payload, err := readServerFrame(reader)
	if err != nil {
		t.Fatalf("read output frame: %v (data=%x)", err, data)
	}
	return opcode, payload
}

func TestConnReadMessageControlAndData(t *testing.T) {
	frame := clientFrame(true, OpText, []byte("hello"), true)
	conn, raw := newMemConn(frame)
	opcode, payload, err := conn.ReadMessage()
	if err != nil || opcode != OpText || string(payload) != "hello" {
		t.Fatalf("text = %d %q %v", opcode, payload, err)
	}
	if _, _, err := conn.ReadMessage(); !errors.Is(err, io.EOF) {
		t.Fatalf("EOF error = %v", err)
	}

	// Ping is answered and a following pong is ignored.
	conn, raw = newMemConn(append(clientFrame(true, OpPing, []byte("ping"), true), append(clientFrame(true, OpPong, []byte("pong"), true), clientFrame(true, OpText, []byte("after"), true)...)...))
	opcode, payload, err = conn.ReadMessage()
	if err != nil || opcode != OpText || string(payload) != "after" {
		t.Fatalf("after control frames = %d %q %v", opcode, payload, err)
	}
	if pongOpcode, pong := readOutputFrame(t, raw); pongOpcode != OpPong || string(pong) != "ping" {
		t.Fatalf("pong = %d %q", pongOpcode, pong)
	}

	// Fragmented text message.
	conn, _ = newMemConn(append(clientFrame(false, OpText, []byte("hel"), true), clientFrame(true, OpContinuation, []byte("lo"), true)...))
	opcode, payload, err = conn.ReadMessage()
	if err != nil || opcode != OpText || string(payload) != "hello" {
		t.Fatalf("fragmented = %d %q %v", opcode, payload, err)
	}

	// Extended payload lengths for 16-bit and 64-bit headers.
	for _, size := range []int{200, 130} {
		payloadBytes := bytes.Repeat([]byte("x"), size)
		var frameBytes []byte
		if size == 130 {
			// Force the 64-bit extended length form.
			header := []byte{0x81, 0x80 | 127}
			var extended [8]byte
			binary.BigEndian.PutUint64(extended[:], uint64(size))
			header = append(header, extended[:]...)
			mask := []byte{1, 2, 3, 4}
			header = append(header, mask...)
			masked := make([]byte, size)
			for i := range masked {
				masked[i] = payloadBytes[i] ^ mask[i%4]
			}
			frameBytes = append(header, masked...)
		} else {
			frameBytes = clientFrame(true, OpBinary, payloadBytes, true)
		}
		conn, _ = newMemConn(frameBytes)
		opcode, payload, err = conn.ReadMessage()
		if err != nil || len(payload) != size {
			t.Fatalf("extended length %d = %d %d %v", size, opcode, len(payload), err)
		}
	}

	// Close frame is echoed exactly once and closes the connection.
	conn, raw = newMemConn(clientFrame(true, OpClose, []byte{0x03, 0xe8}, true))
	opcode, payload, err = conn.ReadMessage()
	if !errors.Is(err, io.EOF) || opcode != OpClose || len(payload) != 2 {
		t.Fatalf("close = %d %v %v", opcode, payload, err)
	}
	reader := bufio.NewReader(bytes.NewReader(raw.out.Bytes()))
	if closeOpcode, closePayload, err := readServerFrame(reader); err != nil || closeOpcode != OpClose || len(closePayload) != 2 {
		t.Fatalf("close echo = %d %v %v", closeOpcode, closePayload, err)
	}
	if closeOpcode, closePayload, err := readServerFrame(reader); !errors.Is(err, io.EOF) {
		t.Fatalf("unexpected extra frame after close: opcode=%d payload=%v err=%v", closeOpcode, closePayload, err)
	}
	if !raw.closed {
		t.Fatal("connection not closed after close frame")
	}
	if err := conn.Close(); err != nil || raw.closeCount != 1 {
		t.Fatalf("Close after client close = %v, count=%d", err, raw.closeCount)
	}

	// Malformed frames.
	badFrames := []struct {
		name string
		data []byte
		want string
	}{
		{"unmasked", clientFrame(true, OpText, []byte("x"), false), "must be masked"},
		{"unexpected continuation", clientFrame(true, OpContinuation, []byte("x"), true), "unexpected continuation"},
		{"nested data", append(clientFrame(false, OpText, []byte("a"), true), clientFrame(true, OpText, []byte("b"), true)...), "nested data frame"},
		{"unsupported opcode", clientFrame(true, 0x3, nil, true), "unsupported opcode"},
		{"invalid control fragmentation", clientFrame(false, OpPing, nil, true), "invalid control frame"},
		{"control payload too large", clientFrame(true, OpPing, bytes.Repeat([]byte("x"), 126), true), "invalid control frame"},
		{"frame too large", append([]byte{0x82, 0x80 | 127}, append([]byte{0, 0, 0, 0, 0, 0x20, 0, 0}, []byte{1, 2, 3, 4}...)...), "frame too large"},
		{"truncated header", []byte{0x81}, "EOF"},
		{"truncated extended", []byte{0x81, 0xfe, 0x00}, "EOF"},
		{"truncated mask", []byte{0x81, 0x81, 1}, "EOF"},
		{"truncated payload", []byte{0x81, 0x81, 1, 2, 3, 4}, "EOF"},
	}
	for _, test := range badFrames {
		conn, _ = newMemConn(test.data)
		if _, _, err := conn.ReadMessage(); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s error = %v, want %q", test.name, err, test.want)
		}
	}
}

func TestConnWriteJSONCloseAndDeadlines(t *testing.T) {
	raw := &memConn{}
	conn := &Conn{conn: raw, br: bufio.NewReader(raw)}
	if err := conn.WriteMessage(OpText, []byte("hi")); err != nil {
		t.Fatal(err)
	}
	if opcode, payload := readOutputFrame(t, raw); opcode != OpText || string(payload) != "hi" {
		t.Fatalf("small frame = %d %q", opcode, payload)
	}
	raw.out.Reset()
	if err := conn.WriteMessage(OpBinary, bytes.Repeat([]byte("a"), 126)); err != nil {
		t.Fatal(err)
	}
	header := raw.out.Bytes()[:4]
	if header[0] != 0x80|OpBinary || header[1] != 126 || binary.BigEndian.Uint16(header[2:4]) != 126 {
		t.Fatalf("126 header = %x", header)
	}
	raw.out.Reset()
	if err := conn.WriteMessage(OpText, bytes.Repeat([]byte("b"), 70000)); err != nil {
		t.Fatal(err)
	}
	header = raw.out.Bytes()[:10]
	if header[1] != 127 || binary.BigEndian.Uint64(header[2:10]) != 70000 {
		t.Fatalf("70000 header = %x", header)
	}
	raw.out.Reset()
	if err := conn.WriteJSON(map[string]any{"event": "e"}); err != nil {
		t.Fatal(err)
	}
	_, payload := readOutputFrame(t, raw)
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil || decoded["event"] != "e" {
		t.Fatalf("WriteJSON payload = %s, %v", payload, err)
	}
	if err := conn.WriteJSON(make(chan int)); err == nil {
		t.Fatal("WriteJSON accepted channel")
	}

	now := time.Now()
	if err := conn.SetReadDeadline(now); err != nil || !raw.readDeadline.Equal(now) {
		t.Fatalf("read deadline = %v, %v", raw.readDeadline, err)
	}
	if err := conn.SetWriteDeadline(now); err != nil || !raw.writeDeadline.Equal(now) {
		t.Fatalf("write deadline = %v, %v", raw.writeDeadline, err)
	}
	raw.out.Reset()
	if err := conn.Close(); err != nil || !raw.closed || raw.closeCount != 1 {
		t.Fatalf("Close = %v closed=%v count=%d", err, raw.closed, raw.closeCount)
	}
	if opcode, payload := readOutputFrame(t, raw); opcode != OpClose || len(payload) != 2 {
		t.Fatalf("close frame = %d %v", opcode, payload)
	}
	if err := conn.Close(); err != nil || raw.closeCount != 1 {
		t.Fatal("second Close was not idempotent")
	}
	if err := conn.WriteMessage(OpText, []byte("x")); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("write after close error = %v", err)
	}

	// A Close frame written explicitly must not be followed by another one
	// when Close closes the connection.
	manualRaw := &memConn{}
	manual := &Conn{conn: manualRaw, br: bufio.NewReader(manualRaw)}
	if err := manual.WriteMessage(OpClose, []byte{0x03, 0xe8}); err != nil {
		t.Fatal(err)
	}
	if err := manual.Close(); err != nil || !manualRaw.closed {
		t.Fatalf("manual Close = %v closed=%v", err, manualRaw.closed)
	}
	manualReader := bufio.NewReader(bytes.NewReader(manualRaw.out.Bytes()))
	if opcode, payload, err := readServerFrame(manualReader); err != nil || opcode != OpClose || len(payload) != 2 {
		t.Fatalf("manual close frame = %d %v %v", opcode, payload, err)
	}
	if opcode, payload, err := readServerFrame(manualReader); !errors.Is(err, io.EOF) {
		t.Fatalf("unexpected extra frame after manual close: opcode=%d payload=%v err=%v", opcode, payload, err)
	}

	// Write errors propagate.
	failRaw := &memConn{failWrites: true}
	failing := &Conn{conn: failRaw, br: bufio.NewReader(failRaw)}
	if err := failing.WriteMessage(OpText, []byte("x")); err == nil {
		t.Fatal("WriteMessage ignored writer error")
	}
	if err := failing.Close(); err != nil || !failRaw.closed {
		t.Fatalf("Close after write failure = %v", err)
	}
}

func dialWebSocket(t *testing.T, serverURL string) (net.Conn, *bufio.Reader) {
	t.Helper()
	address := strings.TrimPrefix(serverURL, "http://")
	connection, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	_ = connection.SetDeadline(time.Now().Add(5 * time.Second))
	key := "dGhlIHNhbXBsZSBub25jZQ=="
	if _, err := io.WriteString(connection, "GET /ws HTTP/1.1\r\nHost: "+address+"\r\nUpgrade: websocket\r\nConnection: keep-alive, Upgrade\r\nSec-WebSocket-Key: "+key+"\r\nSec-WebSocket-Version: 13\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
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
	return connection, reader
}

func readFrameWithTimeout(t *testing.T, reader *bufio.Reader) (int, []byte) {
	t.Helper()
	type result struct {
		opcode  int
		payload []byte
		err     error
	}
	ch := make(chan result, 1)
	go func() {
		opcode, payload, err := readServerFrame(reader)
		ch <- result{opcode, payload, err}
	}()
	select {
	case got := <-ch:
		if got.err != nil {
			t.Fatal(got.err)
		}
		return got.opcode, got.payload
	case <-time.After(2 * time.Second):
		t.Fatal("timed out reading websocket frame")
		return 0, nil
	}
}

func TestWebSocketHandlerAndDefaults(t *testing.T) {
	// A plain GET without upgrade headers returns 400.
	plain := WebSocket(WebSocketOptions{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plain(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer server.Close()
	response, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("plain GET status = %d", response.StatusCode)
	}

	hub := NewHub()
	defer hub.Close()
	handler := WebSocket(WebSocketOptions{Hub: hub, Room: func(*web.Request) string { return "chat" }})
	wsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer wsServer.Close()
	connection, reader := dialWebSocket(t, wsServer.URL)
	defer connection.Close()
	deadline := time.Now().Add(time.Second)
	for hub.RoomCount("chat") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if hub.RoomCount("chat") != 1 {
		t.Fatal("websocket handler did not subscribe")
	}
	subscriber := hub.Subscribe("chat", 4)
	defer subscriber.Close()

	if err := writeClientFrame(connection, OpText, []byte(`{"event":"chat","data":{"x":1}}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case message := <-subscriber.Messages():
		if message.Event != "chat" || string(message.Data) != `{"x":1}` {
			t.Fatalf("published = %+v", message)
		}
	case <-time.After(time.Second):
		t.Fatal("websocket envelope was not published")
	}

	hub.Publish("chat", "reply", []byte(`{"ok":true}`))
	foundReply := false
	for i := 0; i < 2; i++ {
		opcode, payload := readFrameWithTimeout(t, reader)
		if opcode == OpText && strings.Contains(string(payload), `"event":"reply"`) && strings.Contains(string(payload), `"ok":true`) {
			foundReply = true
			break
		}
	}
	if !foundReply {
		t.Fatal("server reply was not broadcast")
	}

	// Invalid JSON and binary frames are ignored; empty data publishes null.
	if err := writeClientFrame(connection, OpText, []byte("not json")); err != nil {
		t.Fatal(err)
	}
	if err := writeClientFrame(connection, OpBinary, []byte("binary")); err != nil {
		t.Fatal(err)
	}
	if err := writeClientFrame(connection, OpText, []byte(`{"event":"empty"}`)); err != nil {
		t.Fatal(err)
	}
	foundEmpty := false
	for i := 0; i < 2; i++ {
		select {
		case message := <-subscriber.Messages():
			if message.Event == "empty" {
				if string(message.Data) != "null" {
					t.Fatalf("empty data message = %+v", message)
				}
				foundEmpty = true
			}
		case <-time.After(time.Second):
			t.Fatal("empty data envelope was not published")
		}
		if foundEmpty {
			break
		}
	}
	if !foundEmpty {
		t.Fatal("empty data envelope missing")
	}
	subscriber.Close()
	if err := writeClientFrame(connection, OpClose, nil); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for hub.RoomCount("chat") != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if hub.RoomCount("chat") != 0 {
		t.Fatal("websocket handler did not unsubscribe after close")
	}

	// Default options: nil hub and nil room function use the request path.
	defaultServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WebSocket(WebSocketOptions{})(w, &web.Request{Request: r, Params: map[string]string{}})
	}))
	defer defaultServer.Close()
	defaultConn, _ := dialWebSocket(t, defaultServer.URL)
	_ = defaultConn.Close()
	time.Sleep(20 * time.Millisecond)
}
