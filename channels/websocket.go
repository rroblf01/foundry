package channels

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

const (
	OpContinuation = 0x0
	OpText         = 0x1
	OpBinary       = 0x2
	OpClose        = 0x8
	OpPing         = 0x9
	OpPong         = 0xA

	websocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxFrameSize  = 1 << 20
)

// Conn is a server-side WebSocket connection.
type Conn struct {
	conn      net.Conn
	br        *bufio.Reader
	mu        sync.Mutex
	done      bool
	closeSent bool
}

// ErrOriginNotAllowed is returned when a browser WebSocket handshake comes
// from a different origin than the request host.
var ErrOriginNotAllowed = errors.New("channels: cross-origin WebSocket request rejected")

// UpgradeOptions configures the WebSocket handshake.
type UpgradeOptions struct {
	// CheckOrigin overrides the default same-origin check. Returning true
	// allows the handshake. Requests without an Origin header (non-browser
	// clients) are allowed unless CheckOrigin rejects them.
	CheckOrigin func(*http.Request) bool
	// AllowedOrigins lists exact origins (scheme://host[:port]) to accept in
	// addition to CheckOrigin. The default same-origin check applies when both
	// fields are empty. "*" allows any origin.
	AllowedOrigins []string
}

// Upgrade performs the RFC 6455 handshake and hijacks the HTTP connection.
// Browser requests with an Origin header must match the request host; use
// UpgradeWithOptions to configure proxies or trusted cross-origin clients.
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	return UpgradeWithOptions(w, r, UpgradeOptions{})
}

// UpgradeWithOptions performs the RFC 6455 handshake with explicit origin
// policy.
func UpgradeWithOptions(w http.ResponseWriter, r *http.Request, options UpgradeOptions) (*Conn, error) {
	if r.Method != http.MethodGet {
		return nil, errors.New("channels: WebSocket upgrade requires GET")
	}
	if !headerContains(r.Header.Get("Connection"), "upgrade") || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, errors.New("channels: not a WebSocket upgrade request")
	}
	if r.Header.Get("Sec-WebSocket-Version") != "13" {
		return nil, errors.New("channels: unsupported WebSocket version")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if raw, err := base64.StdEncoding.DecodeString(key); err != nil || len(raw) != 16 {
		return nil, errors.New("channels: invalid Sec-WebSocket-Key")
	}
	if !webSocketOriginAllowed(r, options) {
		return nil, ErrOriginNotAllowed
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("channels: response writer does not support hijacking")
	}
	connection, buffer, err := hijacker.Hijack()
	if err != nil {
		return nil, err
	}
	accept := websocketAccept(key)
	response := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := buffer.WriteString(response); err != nil {
		connection.Close()
		return nil, err
	}
	if err := buffer.Flush(); err != nil {
		connection.Close()
		return nil, err
	}
	return &Conn{conn: connection, br: buffer.Reader}, nil
}

func webSocketOriginAllowed(r *http.Request, options UpgradeOptions) bool {
	if options.CheckOrigin != nil {
		return options.CheckOrigin(r)
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	if len(options.AllowedOrigins) > 0 {
		normalized := strings.ToLower(parsed.Scheme + "://" + parsed.Host)
		for _, allowed := range options.AllowedOrigins {
			allowed = strings.TrimSpace(allowed)
			if allowed == "*" {
				return true
			}
			if strings.EqualFold(strings.TrimRight(allowed, "/"), normalized) {
				return true
			}
		}
		return false
	}
	return r.Host != "" && strings.EqualFold(parsed.Host, r.Host)
}

// ReadMessage reads the next data message. Ping frames are answered and close
// frames are echoed before returning io.EOF.
func (c *Conn) ReadMessage() (int, []byte, error) {
	var opcode int
	var payload []byte
	for {
		frame, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch frame.opcode {
		case OpPing:
			if err := c.WriteMessage(OpPong, frame.payload); err != nil {
				return 0, nil, err
			}
			continue
		case OpPong:
			continue
		case OpClose:
			_ = c.closeWithPayload(frame.payload)
			return OpClose, frame.payload, io.EOF
		case OpContinuation:
			if opcode == 0 {
				return 0, nil, errors.New("channels: unexpected continuation frame")
			}
			payload = append(payload, frame.payload...)
		case OpText, OpBinary:
			if opcode != 0 {
				return 0, nil, errors.New("channels: nested data frame")
			}
			opcode = int(frame.opcode)
			payload = append(payload, frame.payload...)
		default:
			return 0, nil, fmt.Errorf("channels: unsupported opcode %d", frame.opcode)
		}
		if len(payload) > maxFrameSize {
			return 0, nil, errors.New("channels: message too large")
		}
		if frame.fin {
			return opcode, payload, nil
		}
	}
}

// WriteMessage writes one data or control frame.
func (c *Conn) WriteMessage(opcode int, payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done || c.closeSent {
		return net.ErrClosed
	}
	if err := c.writeFrameLocked(opcode, payload); err != nil {
		return err
	}
	if opcode == OpClose {
		c.closeSent = true
	}
	return nil
}

// WriteJSON marshals value and writes it as text.
func (c *Conn) WriteJSON(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.WriteMessage(OpText, data)
}

// Close sends a normal-closure frame, if one has not been sent already, and
// closes the connection.
func (c *Conn) Close() error {
	return c.closeWithPayload([]byte{0x03, 0xE8})
}

func (c *Conn) closeWithPayload(payload []byte) error {
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		return nil
	}
	c.done = true
	if !c.closeSent {
		c.closeSent = true
		_ = c.writeFrameLocked(OpClose, payload)
	}
	conn := c.conn
	c.mu.Unlock()
	return conn.Close()
}

// SetReadDeadline sets the read deadline on the underlying connection.
func (c *Conn) SetReadDeadline(deadline time.Time) error {
	return c.conn.SetReadDeadline(deadline)
}

// SetWriteDeadline sets the write deadline on the underlying connection.
func (c *Conn) SetWriteDeadline(deadline time.Time) error {
	return c.conn.SetWriteDeadline(deadline)
}

type frame struct {
	fin     bool
	opcode  byte
	payload []byte
}

func (c *Conn) readFrame() (frame, error) {
	var header [2]byte
	if _, err := io.ReadFull(c.br, header[:]); err != nil {
		return frame{}, err
	}
	fin := header[0]&0x80 != 0
	opcode := header[0] & 0x0f
	masked := header[1]&0x80 != 0
	length := uint64(header[1] & 0x7f)
	switch length {
	case 126:
		var extended [2]byte
		if _, err := io.ReadFull(c.br, extended[:]); err != nil {
			return frame{}, err
		}
		length = uint64(binary.BigEndian.Uint16(extended[:]))
	case 127:
		var extended [8]byte
		if _, err := io.ReadFull(c.br, extended[:]); err != nil {
			return frame{}, err
		}
		length = binary.BigEndian.Uint64(extended[:])
	}
	if length > maxFrameSize {
		return frame{}, errors.New("channels: frame too large")
	}
	if !masked {
		return frame{}, errors.New("channels: client frames must be masked")
	}
	var mask [4]byte
	if _, err := io.ReadFull(c.br, mask[:]); err != nil {
		return frame{}, err
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(c.br, payload); err != nil {
		return frame{}, err
	}
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	if opcode >= 8 && (!fin || len(payload) > 125) {
		return frame{}, errors.New("channels: invalid control frame")
	}
	return frame{fin: fin, opcode: opcode, payload: payload}, nil
}

func (c *Conn) writeFrameLocked(opcode int, payload []byte) error {
	var header [10]byte
	header[0] = 0x80 | byte(opcode)
	length := len(payload)
	offset := 2
	switch {
	case length < 126:
		header[1] = byte(length)
	case length <= 0xffff:
		header[1] = 126
		binary.BigEndian.PutUint16(header[2:], uint16(length))
		offset = 4
	default:
		header[1] = 127
		binary.BigEndian.PutUint64(header[2:], uint64(length))
		offset = 10
	}
	if _, err := c.conn.Write(header[:offset]); err != nil {
		return err
	}
	_, err := c.conn.Write(payload)
	return err
}

func headerContains(header, token string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func websocketAccept(key string) string {
	sum := sha1.Sum([]byte(key + websocketGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// WebSocketOptions configures the realtime WebSocket handler.
type WebSocketOptions struct {
	Hub  *Hub
	Room func(*web.Request) string

	// CheckOrigin overrides the default same-origin Origin check.
	CheckOrigin func(*http.Request) bool
	// AllowedOrigins lists exact trusted origins allowed to connect.
	AllowedOrigins []string
}

type socketEnvelope struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

// socketData embeds JSON payloads as they are and sends any other payload as a
// JSON string, so that one publisher cannot break the room's connections.
func socketData(data []byte) any {
	switch {
	case len(data) == 0:
		return nil
	case json.Valid(data):
		return json.RawMessage(data)
	default:
		return string(data)
	}
}

// WebSocket upgrades the request, subscribes to a room and broadcasts JSON
// envelopes between the client and the room.
func WebSocket(options WebSocketOptions) web.Handler {
	hub := options.Hub
	if hub == nil {
		hub = NewHub()
	}
	roomOf := options.Room
	if roomOf == nil {
		roomOf = func(r *web.Request) string { return r.URL.Path }
	}
	return func(w http.ResponseWriter, r *web.Request) {
		connection, err := UpgradeWithOptions(w, r.Request, UpgradeOptions{
			CheckOrigin:    options.CheckOrigin,
			AllowedOrigins: options.AllowedOrigins,
		})
		if err != nil {
			if errors.Is(err, ErrOriginNotAllowed) {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			web.BadRequest(w, r, err.Error())
			return
		}
		room := roomOf(r)
		subscription := hub.Subscribe(room, 32)
		done := make(chan struct{})
		var once sync.Once
		stop := func() { once.Do(func() { close(done) }) }
		if drain := web.DrainDone(r.Context()); drain != nil {
			go func() {
				select {
				case <-drain:
					stop()
					_ = connection.Close()
				case <-done:
				}
			}()
		}
		go func() {
			defer func() {
				stop()
				_ = connection.SetReadDeadline(time.Now())
			}()
			for {
				select {
				case <-done:
					return
				case message, ok := <-subscription.Messages():
					if !ok {
						return
					}
					if err := connection.WriteJSON(map[string]any{"event": message.Event, "data": socketData(message.Data)}); err != nil {
						return
					}
				}
			}
		}()
		for {
			opcode, payload, err := connection.ReadMessage()
			if err != nil {
				break
			}
			if opcode != OpText {
				continue
			}
			var envelope socketEnvelope
			if err := json.Unmarshal(payload, &envelope); err != nil {
				continue
			}
			data := envelope.Data
			if len(data) == 0 {
				data = []byte("null")
			}
			hub.Publish(room, envelope.Event, data)
		}
		stop()
		subscription.Close()
		_ = connection.Close()
	}
}
