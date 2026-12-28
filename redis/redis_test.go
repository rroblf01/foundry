package redis

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRedisItem struct {
	value   []byte
	expires time.Time
}

type fakeRedisServer struct {
	listener    net.Listener
	mu          sync.Mutex
	items       map[string]fakeRedisItem
	password    string
	authCount   atomic.Int64
	selectCount atomic.Int64
	clientName  atomic.Value
}

func startFakeRedis(t *testing.T, password string) *fakeRedisServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &fakeRedisServer{listener: listener, items: make(map[string]fakeRedisItem), password: password}
	go server.accept()
	t.Cleanup(func() {
		_ = listener.Close()
	})
	return server
}

func startFakeRedisTLS(t *testing.T) (*fakeRedisServer, *tls.Config) {
	t.Helper()
	certificate := generateTestCertificate(t)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{certificate.cert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	server := &fakeRedisServer{listener: listener, items: make(map[string]fakeRedisItem)}
	go server.accept()
	t.Cleanup(func() { _ = listener.Close() })
	return server, certificate.rootConfig()
}

type testCertificate struct {
	cert tls.Certificate
	pool *x509.CertPool
}

func (c testCertificate) rootConfig() *tls.Config {
	return &tls.Config{RootCAs: c.pool, MinVersion: tls.VersionTLS12}
}

func generateTestCertificate(t *testing.T) testCertificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return testCertificate{cert: cert, pool: pool}
}

func (s *fakeRedisServer) accept() {
	for {
		connection, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.serve(connection)
	}
}

func (s *fakeRedisServer) serve(connection net.Conn) {
	defer connection.Close()
	reader := bufio.NewReader(connection)
	writer := bufio.NewWriter(connection)
	authenticated := s.password == ""
	for {
		value, err := readValue(reader)
		if err != nil {
			return
		}
		array, ok := value.([]any)
		if !ok || len(array) == 0 {
			return
		}
		args := make([]string, len(array))
		for i, part := range array {
			switch typed := part.(type) {
			case []byte:
				args[i] = string(typed)
			case string:
				args[i] = typed
			default:
				args[i] = fmt.Sprint(typed)
			}
		}
		command := strings.ToUpper(args[0])
		if !authenticated && command != "AUTH" {
			writeError(writer, "NOAUTH Authentication required")
			_ = writer.Flush()
			continue
		}
		switch command {
		case "AUTH":
			s.authCount.Add(1)
			password := ""
			if len(args) == 2 {
				password = args[1]
			} else if len(args) >= 3 {
				password = args[2]
			}
			if password != s.password {
				writeError(writer, "WRONGPASS invalid username-password pair")
			} else {
				authenticated = true
				writeSimple(writer, "OK")
			}
		case "SELECT":
			s.selectCount.Add(1)
			writeSimple(writer, "OK")
		case "CLIENT":
			if len(args) >= 3 && strings.EqualFold(args[1], "SETNAME") {
				s.clientName.Store(args[2])
				writeSimple(writer, "OK")
			} else {
				writeSimple(writer, "OK")
			}
		case "PING":
			writeSimple(writer, "PONG")
		case "SET":
			s.handleSet(writer, args)
		case "GET":
			s.mu.Lock()
			item, ok := s.lookupLocked(args[1])
			s.mu.Unlock()
			if !ok {
				writeNil(writer)
			} else {
				writeBulk(writer, item.value)
			}
		case "DEL", "UNLINK":
			s.mu.Lock()
			count := 0
			for _, key := range args[1:] {
				if _, ok := s.lookupLocked(key); ok {
					delete(s.items, key)
					count++
				}
			}
			s.mu.Unlock()
			writeInt(writer, int64(count))
		case "EXISTS":
			s.mu.Lock()
			count := 0
			for _, key := range args[1:] {
				if _, ok := s.lookupLocked(key); ok {
					count++
				}
			}
			s.mu.Unlock()
			writeInt(writer, int64(count))
		case "INCRBY":
			s.mu.Lock()
			delta, _ := strconv.ParseInt(args[2], 10, 64)
			item, ok := s.lookupLocked(args[1])
			if !ok {
				item = fakeRedisItem{value: []byte(strconv.FormatInt(delta, 10))}
			} else {
				current, parseErr := strconv.ParseInt(string(bytes.TrimSpace(item.value)), 10, 64)
				if parseErr != nil {
					s.mu.Unlock()
					writeError(writer, "ERR value is not an integer or out of range")
					_ = writer.Flush()
					continue
				}
				item.value = []byte(strconv.FormatInt(current+delta, 10))
			}
			s.items[args[1]] = item
			value := string(item.value)
			s.mu.Unlock()
			parsed, _ := strconv.ParseInt(value, 10, 64)
			writeInt(writer, parsed)
		case "PEXPIRE":
			s.mu.Lock()
			item, ok := s.lookupLocked(args[1])
			if ok {
				ms, _ := strconv.ParseInt(args[2], 10, 64)
				item.expires = time.Now().Add(time.Duration(ms) * time.Millisecond)
				s.items[args[1]] = item
			}
			s.mu.Unlock()
			if ok {
				writeInt(writer, 1)
			} else {
				writeInt(writer, 0)
			}
		case "PERSIST":
			s.mu.Lock()
			item, ok := s.lookupLocked(args[1])
			if ok {
				item.expires = time.Time{}
				s.items[args[1]] = item
			}
			s.mu.Unlock()
			if ok {
				writeInt(writer, 1)
			} else {
				writeInt(writer, 0)
			}
		case "PTTL":
			s.mu.Lock()
			item, ok := s.lookupLocked(args[1])
			s.mu.Unlock()
			switch {
			case !ok:
				writeInt(writer, -2)
			case item.expires.IsZero():
				writeInt(writer, -1)
			default:
				writeInt(writer, time.Until(item.expires).Milliseconds())
			}
		case "SCAN":
			s.handleScan(writer, args)
		case "EVALSHA":
			writeError(writer, "NOSCRIPT No matching script")
		case "EVAL":
			s.handleEval(writer, args)
		default:
			writeError(writer, "ERR unknown command "+args[0])
		}
		if err := writer.Flush(); err != nil {
			return
		}
	}
}

func (s *fakeRedisServer) lookupLocked(key string) (fakeRedisItem, bool) {
	item, ok := s.items[key]
	if !ok {
		return fakeRedisItem{}, false
	}
	if !item.expires.IsZero() && !time.Now().Before(item.expires) {
		delete(s.items, key)
		return fakeRedisItem{}, false
	}
	return item, true
}

func (s *fakeRedisServer) handleSet(writer *bufio.Writer, args []string) {
	if len(args) < 3 {
		writeError(writer, "ERR wrong number of arguments for SET")
		return
	}
	nx := false
	var expires time.Time
	for i := 3; i < len(args); i++ {
		switch strings.ToUpper(args[i]) {
		case "NX":
			nx = true
		case "PX":
			if i+1 >= len(args) {
				writeError(writer, "ERR syntax error")
				return
			}
			ms, _ := strconv.ParseInt(args[i+1], 10, 64)
			expires = time.Now().Add(time.Duration(ms) * time.Millisecond)
			i++
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.lookupLocked(args[1]); nx && exists {
		writeNil(writer)
		return
	}
	s.items[args[1]] = fakeRedisItem{value: []byte(args[2]), expires: expires}
	writeSimple(writer, "OK")
}

func (s *fakeRedisServer) handleScan(writer *bufio.Writer, args []string) {
	pattern := ""
	for i := 2; i < len(args); i++ {
		if strings.EqualFold(args[i], "MATCH") && i+1 < len(args) {
			pattern = args[i+1]
			i++
		}
	}
	s.mu.Lock()
	keys := make([][]byte, 0, len(s.items))
	for key := range s.items {
		if pattern == "" || pattern == "*" || (strings.HasSuffix(pattern, "*") && strings.HasPrefix(key, strings.TrimSuffix(pattern, "*"))) {
			keys = append(keys, []byte(key))
		}
	}
	s.mu.Unlock()
	fmt.Fprint(writer, "*2\r\n$1\r\n0\r\n")
	writeArrayLength(writer, len(keys))
	for _, key := range keys {
		writeBulk(writer, key)
	}
}

func (s *fakeRedisServer) handleEval(writer *bufio.Writer, args []string) {
	if len(args) < 4 {
		writeError(writer, "ERR wrong number of arguments for EVAL")
		return
	}
	script := args[1]
	keyCount, _ := strconv.Atoi(args[2])
	if len(args) < 3+keyCount {
		writeError(writer, "ERR wrong number of arguments for EVAL")
		return
	}
	keys := args[3 : 3+keyCount]
	argv := args[3+keyCount:]
	switch {
	case strings.Contains(script, "incrby"):
		delta, _ := strconv.ParseInt(argv[0], 10, 64)
		ttl, _ := strconv.ParseInt(argv[1], 10, 64)
		s.mu.Lock()
		item, ok := s.lookupLocked(keys[0])
		current := int64(0)
		if ok {
			current, _ = strconv.ParseInt(strings.TrimSpace(string(item.value)), 10, 64)
		}
		current += delta
		if !ok {
			item = fakeRedisItem{expires: time.Now().Add(time.Duration(ttl) * time.Millisecond)}
		}
		item.value = []byte(strconv.FormatInt(current, 10))
		s.items[keys[0]] = item
		s.mu.Unlock()
		writeInt(writer, current)
	case strings.Contains(script, "del"):
		s.mu.Lock()
		item, ok := s.lookupLocked(keys[0])
		deleted := ok && string(item.value) == argv[0]
		if deleted {
			delete(s.items, keys[0])
		}
		s.mu.Unlock()
		if deleted {
			writeInt(writer, 1)
		} else {
			writeInt(writer, 0)
		}
	case strings.Contains(script, "pexpire"):
		ttl, _ := strconv.ParseInt(argv[1], 10, 64)
		s.mu.Lock()
		item, ok := s.lookupLocked(keys[0])
		updated := ok && string(item.value) == argv[0]
		if updated {
			item.expires = time.Now().Add(time.Duration(ttl) * time.Millisecond)
			s.items[keys[0]] = item
		}
		s.mu.Unlock()
		if updated {
			writeInt(writer, 1)
		} else {
			writeInt(writer, 0)
		}
	default:
		writeBulk(writer, []byte(argv[0]))
	}
}

func writeSimple(writer *bufio.Writer, value string) {
	fmt.Fprintf(writer, "+%s\r\n", value)
}

func writeError(writer *bufio.Writer, message string) {
	fmt.Fprintf(writer, "-%s\r\n", message)
}

func writeInt(writer *bufio.Writer, value int64) {
	fmt.Fprintf(writer, ":%d\r\n", value)
}

func writeNil(writer *bufio.Writer) {
	fmt.Fprint(writer, "$-1\r\n")
}

func writeBulk(writer *bufio.Writer, data []byte) {
	fmt.Fprintf(writer, "$%d\r\n", len(data))
	_, _ = writer.Write(data)
	_, _ = writer.WriteString("\r\n")
}

func writeArrayLength(writer *bufio.Writer, count int) {
	fmt.Fprintf(writer, "*%d\r\n", count)
}

func TestParseURLAndOptions(t *testing.T) {
	options, err := ParseURL("rediss://user:secret@example.com:6380/2?dial_timeout=2s&read_timeout=1s&write_timeout=3s&pool_size=4")
	if err != nil {
		t.Fatal(err)
	}
	if options.Addr != "example.com:6380" || options.Username != "user" || options.Password != "secret" || options.DB != 2 ||
		options.DialTimeout != 2*time.Second || options.ReadTimeout != time.Second || options.WriteTimeout != 3*time.Second ||
		options.PoolSize != 4 || options.TLSConfig == nil || options.TLSConfig.ServerName != "example.com" {
		t.Fatalf("options = %+v", options)
	}
	if _, err := ParseURL("http://localhost"); err == nil {
		t.Fatal("accepted non-redis scheme")
	}
	if _, err := ParseURL("redis://localhost/notanumber"); err == nil {
		t.Fatal("accepted invalid DB")
	}
	if _, err := ParseURL("redis://localhost?db=-1"); err == nil {
		t.Fatal("accepted negative DB")
	}
}

func TestClientPoolPipelineAndTLS(t *testing.T) {
	server := startFakeRedis(t, "secret")
	client, err := NewClient(Options{
		Addr:        server.listener.Addr().String(),
		Username:    "user",
		Password:    "secret",
		DB:          3,
		ClientName:  "foundry-test",
		PoolSize:    2,
		DialTimeout: time.Second,
		ReadTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	if err := client.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(ctx, "SET", "a", "1"); err != nil {
		t.Fatal(err)
	}
	reply, err := client.Do(ctx, "GET", "a")
	if err != nil || string(reply.([]byte)) != "1" {
		t.Fatalf("GET = %#v, %v", reply, err)
	}
	pipeline := client.Pipeline()
	pipeline.Do("SET", "a", "2").Do("GET", "a").Do("INCRBY", "counter", 3).Do("GET", "missing")
	replies, err := pipeline.Exec(ctx)
	if err != nil || len(replies) != 4 {
		t.Fatalf("pipeline replies=%d err=%v", len(replies), err)
	}
	if replies[0].Err != nil || string(replies[1].Value.([]byte)) != "2" || replies[2].Value != int64(3) || replies[3].Value != nil {
		t.Fatalf("pipeline = %#v", replies)
	}
	// Error replies are per-command and do not poison the connection.
	bad := client.Pipeline()
	bad.Do("SET", "text", "hello").Do("INCRBY", "text", 1).Do("PING")
	replies, err = bad.Exec(ctx)
	if err != nil || replies[0].Err != nil || replies[1].Err == nil || replies[2].Err != nil || replies[2].Value != "PONG" {
		t.Fatalf("bad pipeline = %#v, %v", replies, err)
	}
	// Invalid argument types fail before touching the network.
	if _, err := client.Do(ctx, "SET", "k", struct{}{}); err == nil {
		t.Fatal("unsupported argument type was accepted")
	}
	if server.authCount.Load() == 0 || server.selectCount.Load() == 0 || server.clientName.Load() != "foundry-test" {
		t.Fatalf("auth=%d select=%d name=%v", server.authCount.Load(), server.selectCount.Load(), server.clientName.Load())
	}
	stats := client.Stats()
	if stats.PoolSize != 2 || stats.CommandCount == 0 || stats.PipelineCount == 0 || stats.DialCount == 0 {
		t.Fatalf("stats = %+v", stats)
	}

	// Wrong password surfaces the Redis error and does not leave a broken
	// connection in the pool.
	wrong, err := NewClient(Options{Addr: server.listener.Addr().String(), Password: "wrong", PoolSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer wrong.Close()
	if err := wrong.Ping(ctx); err == nil || !strings.Contains(err.Error(), "WRONGPASS") {
		t.Fatalf("wrong password error = %v", err)
	}

	tlsServer, tlsConfig := startFakeRedisTLS(t)
	tlsClient, err := NewClient(Options{Addr: tlsServer.listener.Addr().String(), TLSConfig: tlsConfig, PoolSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer tlsClient.Close()
	if err := tlsClient.Ping(ctx); err != nil {
		t.Fatalf("TLS PING: %v", err)
	}
}

func TestClientScanScriptLockAndWindow(t *testing.T) {
	server := startFakeRedis(t, "")
	client, err := NewClient(Options{Addr: server.listener.Addr().String(), PoolSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	for _, key := range []string{"app:1:a", "app:1:b", "other:1:c"} {
		if _, err := client.Do(ctx, "SET", key, "value"); err != nil {
			t.Fatal(err)
		}
	}
	cursor, keys, err := client.Scan(ctx, 0, "app:1:*", 10)
	if err != nil || cursor != 0 || len(keys) != 2 {
		t.Fatalf("Scan = %d %v, %v", cursor, keys, err)
	}
	script := NewScript("return ARGV[1]")
	value, err := script.Run(ctx, client, nil, "hello")
	if err != nil || string(value.([]byte)) != "hello" {
		t.Fatalf("script = %#v, %v", value, err)
	}
	first, acquired, err := client.TryLock(ctx, "lock:key", time.Second)
	if err != nil || !acquired {
		t.Fatalf("TryLock = %v, %v, %v", first, acquired, err)
	}
	if _, second, err := client.TryLock(ctx, "lock:key", time.Second); err != nil || second {
		t.Fatalf("second TryLock acquired=%v err=%v", second, err)
	}
	if extended, err := first.Extend(ctx, 2*time.Second); err != nil || !extended {
		t.Fatalf("Extend = %v, %v", extended, err)
	}
	if released, err := first.Unlock(ctx); err != nil || !released {
		t.Fatalf("Unlock = %v, %v", released, err)
	}
	if released, err := first.Unlock(ctx); err != nil || released {
		t.Fatalf("second Unlock = %v, %v", released, err)
	}
	windowValue, err := client.IncrementWindow(ctx, "window:key", 1, time.Minute)
	if err != nil || windowValue != 1 {
		t.Fatalf("IncrementWindow = %v, %v", windowValue, err)
	}
	windowValue, err = client.IncrementWindow(ctx, "window:key", 2, time.Minute)
	if err != nil || windowValue != 3 {
		t.Fatalf("IncrementWindow second = %v, %v", windowValue, err)
	}
}

func TestClientContextCancellation(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		connection, err := listener.Accept()
		if err == nil {
			accepted <- connection
		}
	}()
	client, err := NewClient(Options{Addr: listener.Addr().String(), PoolSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := client.Do(ctx, "PING"); err == nil {
		t.Fatal("PING against silent server succeeded")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("cancellation took %v", time.Since(start))
	}
	select {
	case connection := <-accepted:
		_ = connection.Close()
	case <-time.After(time.Second):
	}
	closed, err := NewClient(Options{Addr: listener.Addr().String()})
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close()
	if _, err := closed.Do(context.Background(), "PING"); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed client error = %v", err)
	}
}

func redisIntegrationOptions(t *testing.T) Options {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("TEST_REDIS_URL"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("TEST_REDIS_ADDR"))
	}
	if raw == "" {
		t.Skip("set TEST_REDIS_URL or TEST_REDIS_ADDR to run Redis integration tests")
	}
	if strings.HasPrefix(raw, "redis://") || strings.HasPrefix(raw, "rediss://") {
		options, err := ParseURL(raw)
		if err != nil {
			t.Fatal(err)
		}
		return options
	}
	return Options{Addr: raw}
}

func TestIntegrationClientFeatures(t *testing.T) {
	options := redisIntegrationOptions(t)
	if options.DB == 0 {
		options.DB = 3
	}
	client, err := NewClient(options)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	if err := client.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	prefix := fmt.Sprintf("foundry_redis_client_%d", time.Now().UnixNano())
	key := prefix + ":key"
	defer client.Do(context.Background(), "DEL", key, prefix+":counter", prefix+":lock", prefix+":window")
	if _, err := client.Do(ctx, "SET", key, "value", "PX", 5000); err != nil {
		t.Fatal(err)
	}
	reply, err := client.Do(ctx, "GET", key)
	if err != nil || string(reply.([]byte)) != "value" {
		t.Fatalf("GET = %#v, %v", reply, err)
	}
	pipeline := client.Pipeline()
	pipeline.Do("SET", prefix+":a", "1").Do("GET", prefix+":a").Do("DEL", prefix+":a", prefix+":b")
	replies, err := pipeline.Exec(ctx)
	if err != nil || len(replies) != 3 || replies[0].Err != nil || string(replies[1].Value.([]byte)) != "1" || replies[2].Value != int64(1) {
		t.Fatalf("pipeline = %#v, %v", replies, err)
	}
	cursor, keys, err := client.Scan(ctx, 0, prefix+":*", 100)
	if err != nil || len(keys) < 1 {
		t.Fatalf("Scan cursor=%d keys=%v err=%v", cursor, keys, err)
	}
	script := NewScript("return {KEYS[1], ARGV[1]}")
	scriptKey := prefix + ":script"
	value, err := script.Run(ctx, client, []string{scriptKey}, "payload")
	if err != nil {
		t.Fatal(err)
	}
	array := value.([]any)
	if len(array) != 2 || string(array[0].([]byte)) != scriptKey || string(array[1].([]byte)) != "payload" {
		t.Fatalf("script = %#v", value)
	}
	// EVALSHA must hit the cached script on the second call.
	value, err = script.Run(ctx, client, []string{scriptKey}, "again")
	if err != nil || string(value.([]any)[1].([]byte)) != "again" {
		t.Fatalf("second script = %#v, %v", value, err)
	}
	first, acquired, err := client.TryLock(ctx, prefix+":lock", 2*time.Second)
	if err != nil || !acquired {
		t.Fatalf("TryLock = %v, %v, %v", first, acquired, err)
	}
	if _, acquired, err := client.TryLock(ctx, prefix+":lock", time.Second); err != nil || acquired {
		t.Fatalf("competing lock acquired=%v err=%v", acquired, err)
	}
	if extended, err := first.Extend(ctx, 3*time.Second); err != nil || !extended {
		t.Fatalf("Extend = %v, %v", extended, err)
	}
	if released, err := first.Unlock(ctx); err != nil || !released {
		t.Fatalf("Unlock = %v, %v", released, err)
	}
	windowValue, err := client.IncrementWindow(ctx, prefix+":window", 1, time.Minute)
	if err != nil || windowValue != 1 {
		t.Fatalf("IncrementWindow = %d, %v", windowValue, err)
	}
	windowValue, err = client.IncrementWindow(ctx, prefix+":window", 4, time.Minute)
	if err != nil || windowValue != 5 {
		t.Fatalf("IncrementWindow second = %d, %v", windowValue, err)
	}
	if ttl, err := client.Do(ctx, "PTTL", prefix+":window"); err != nil || ttl.(int64) <= 0 {
		t.Fatalf("PTTL = %#v, %v", ttl, err)
	}
	// Pub/Sub over a dedicated subscribed connection.
	subscription, err := client.Subscribe(ctx, prefix+":events")
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan Message, 1)
	go func() {
		if message, err := subscription.Receive(ctx); err == nil {
			received <- message
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := client.Do(ctx, "PUBLISH", prefix+":events", "hello"); err != nil {
			t.Fatal(err)
		}
		select {
		case message := <-received:
			if string(message.Payload) != "hello" || message.Channel != prefix+":events" {
				t.Fatalf("message = %+v", message)
			}
			_ = subscription.Close()
			return
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			_ = subscription.Close()
			t.Fatal("Pub/Sub message not received")
		}
	}
}
