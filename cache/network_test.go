package cache

import (
	"bufio"
	"context"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
)

type fakeItem struct {
	flags   string
	value   []byte
	expires time.Time
}

type fakeMemcached struct {
	mu    sync.Mutex
	items map[string]fakeItem
}

func startFakeMemcached(t *testing.T) (string, *fakeMemcached) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	state := &fakeMemcached{items: make(map[string]fakeItem)}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go state.serve(conn)
		}
	}()
	return listener.Addr().String(), state
}

func (f *fakeMemcached) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "get", "gets":
			f.mu.Lock()
			item, ok := f.items[fields[1]]
			if ok && !item.expires.IsZero() && time.Now().After(item.expires) {
				delete(f.items, fields[1])
				ok = false
			}
			f.mu.Unlock()
			if ok {
				unique := ""
				if fields[0] == "gets" {
					unique = fmt.Sprintf(" %d", crc32.ChecksumIEEE(item.value))
				}
				fmt.Fprintf(conn, "VALUE %s %s %d%s\r\n", fields[1], item.flags, len(item.value), unique)
				_, _ = conn.Write(item.value)
				_, _ = io.WriteString(conn, "\r\nEND\r\n")
			} else {
				_, _ = io.WriteString(conn, "END\r\n")
			}
		case "set", "add", "cas":
			if len(fields) < 5 {
				_, _ = io.WriteString(conn, "CLIENT_ERROR bad command\r\n")
				return
			}
			size, _ := strconv.Atoi(fields[4])
			data := make([]byte, size+2)
			if _, err := io.ReadFull(reader, data); err != nil {
				return
			}
			exptime, _ := strconv.ParseInt(fields[3], 10, 64)
			f.mu.Lock()
			current, exists := f.items[fields[1]]
			if fields[0] == "cas" && (!exists || fields[5] != strconv.FormatUint(uint64(crc32.ChecksumIEEE(current.value)), 10)) {
				f.mu.Unlock()
				_, _ = io.WriteString(conn, "EXISTS\r\n")
				continue
			}
			if fields[0] == "add" && exists {
				f.mu.Unlock()
				_, _ = io.WriteString(conn, "NOT_STORED\r\n")
				continue
			}
			expires := time.Time{}
			if exptime > memcachedMaxRelative {
				expires = time.Unix(exptime, 0)
			} else if exptime > 0 {
				expires = time.Now().Add(time.Duration(exptime) * time.Second)
			}
			f.items[fields[1]] = fakeItem{value: append([]byte(nil), data[:size]...), expires: expires, flags: fields[2]}
			f.mu.Unlock()
			_, _ = io.WriteString(conn, "STORED\r\n")
		case "delete":
			f.mu.Lock()
			_, exists := f.items[fields[1]]
			delete(f.items, fields[1])
			f.mu.Unlock()
			if exists {
				_, _ = io.WriteString(conn, "DELETED\r\n")
			} else {
				_, _ = io.WriteString(conn, "NOT_FOUND\r\n")
			}
		case "touch":
			f.mu.Lock()
			item, exists := f.items[fields[1]]
			if exists {
				exptime, _ := strconv.ParseInt(fields[2], 10, 64)
				if exptime > 0 {
					item.expires = time.Now().Add(time.Duration(exptime) * time.Second)
				} else {
					item.expires = time.Time{}
				}
				f.items[fields[1]] = item
			}
			f.mu.Unlock()
			if exists {
				_, _ = io.WriteString(conn, "TOUCHED\r\n")
			} else {
				_, _ = io.WriteString(conn, "NOT_FOUND\r\n")
			}
		case "incr", "decr":
			if len(fields) < 3 {
				_, _ = io.WriteString(conn, "CLIENT_ERROR bad command\r\n")
				return
			}
			amount, _ := strconv.ParseInt(fields[2], 10, 64)
			f.mu.Lock()
			item, exists := f.items[fields[1]]
			if !exists {
				f.mu.Unlock()
				_, _ = io.WriteString(conn, "NOT_FOUND\r\n")
				continue
			}
			number, err := strconv.ParseInt(strings.TrimSpace(string(item.value)), 10, 64)
			if err != nil {
				f.mu.Unlock()
				_, _ = io.WriteString(conn, "CLIENT_ERROR cannot increment or decrement non-numeric value\r\n")
				continue
			}
			if fields[0] == "incr" {
				number += amount
			} else {
				number -= amount
				if number < 0 {
					number = 0
				}
			}
			item.value = []byte(strconv.FormatInt(number, 10))
			f.items[fields[1]] = item
			f.mu.Unlock()
			fmt.Fprintf(conn, "%d\r\n", number)
		case "flush_all":
			f.mu.Lock()
			f.items = make(map[string]fakeItem)
			f.mu.Unlock()
			_, _ = io.WriteString(conn, "OK\r\n")
		default:
			_, _ = io.WriteString(conn, "ERROR\r\n")
		}
	}
}

func TestMemcachedCache(t *testing.T) {
	address, _ := startFakeMemcached(t)
	cache := NewMemcachedCache(address)
	cache.Prefix = "site"
	ctx := context.Background()
	if err := cache.Set(ctx, "name", "alice", 0); err != nil {
		t.Fatal(err)
	}
	if value, ok := cache.Get(ctx, "name"); !ok || value != "alice" {
		t.Fatalf("get = %v, %v", value, ok)
	}
	if added, err := cache.Add(ctx, "name", "bob", 0); err != nil || added {
		t.Fatalf("add existing = %v, %v", added, err)
	}
	if added, err := cache.Add(ctx, "other", 42, 0); err != nil || !added {
		t.Fatalf("add missing = %v, %v", added, err)
	}
	if value, ok := cache.Get(ctx, "other"); !ok || value != 42 {
		t.Fatalf("int value = %v, %v", value, ok)
	}
	if values, err := cache.GetMany(ctx, []string{"name", "other", "missing"}); err != nil || len(values) != 2 {
		t.Fatalf("get many = %v, %v", values, err)
	}
	if value, err := cache.Incr(ctx, "counter", 3); err != nil || value != 3 {
		t.Fatalf("incr missing = %d, %v", value, err)
	}
	if value, err := cache.Decr(ctx, "counter", 1); err != nil || value != 2 {
		t.Fatalf("decr = %d, %v", value, err)
	}
	if !cache.Has(ctx, "counter") || !cache.Touch(ctx, "counter", time.Hour) {
		t.Fatal("has/touch failed")
	}
	if err := cache.Delete(ctx, "name"); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "name") {
		t.Fatal("delete left key")
	}
	if err := cache.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "other") {
		t.Fatal("clear left key")
	}
}

type fakeRedis struct {
	mu    sync.Mutex
	items map[string]fakeItem
}

func startFakeRedis(t *testing.T) (string, *fakeRedis) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	state := &fakeRedis{items: make(map[string]fakeItem)}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go state.serve(conn)
		}
	}()
	return listener.Addr().String(), state
}

func (f *fakeRedis) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		value, err := readRESP(reader)
		if err != nil {
			return
		}
		parts, ok := value.([]any)
		if !ok || len(parts) == 0 {
			_, _ = io.WriteString(conn, "-ERR bad request\r\n")
			continue
		}
		args := make([]string, len(parts))
		for i, part := range parts {
			switch typed := part.(type) {
			case []byte:
				args[i] = string(typed)
			default:
				args[i] = fmt.Sprint(typed)
			}
		}
		command := strings.ToUpper(args[0])
		f.mu.Lock()
		switch command {
		case "GET":
			item, exists := f.items[args[1]]
			if exists && !item.expires.IsZero() && time.Now().After(item.expires) {
				delete(f.items, args[1])
				exists = false
			}
			if exists {
				fmt.Fprintf(conn, "$%d\r\n", len(item.value))
				_, _ = conn.Write(item.value)
				_, _ = io.WriteString(conn, "\r\n")
			} else {
				_, _ = io.WriteString(conn, "$-1\r\n")
			}
		case "SET":
			nx := false
			expires := time.Time{}
			for i := 3; i < len(args); i++ {
				switch strings.ToUpper(args[i]) {
				case "NX":
					nx = true
				case "PX":
					if i+1 < len(args) {
						if ms, err := strconv.ParseInt(args[i+1], 10, 64); err == nil {
							expires = time.Now().Add(time.Duration(ms) * time.Millisecond)
						}
						i++
					}
				}
			}
			if _, exists := f.items[args[1]]; nx && exists {
				_, _ = io.WriteString(conn, "$-1\r\n")
				break
			}
			f.items[args[1]] = fakeItem{value: []byte(args[2]), expires: expires}
			_, _ = io.WriteString(conn, "+OK\r\n")
		case "EXISTS":
			count := 0
			for _, key := range args[1:] {
				if item, exists := f.items[key]; exists {
					if item.expires.IsZero() || time.Now().Before(item.expires) {
						count++
					} else {
						delete(f.items, key)
					}
				}
			}
			fmt.Fprintf(conn, ":%d\r\n", count)
		case "DEL", "UNLINK":
			count := 0
			for _, key := range args[1:] {
				if _, exists := f.items[key]; exists {
					delete(f.items, key)
					count++
				}
			}
			fmt.Fprintf(conn, ":%d\r\n", count)
		case "PTTL":
			item, exists := f.items[args[1]]
			switch {
			case !exists || (!item.expires.IsZero() && time.Now().After(item.expires)):
				_, _ = io.WriteString(conn, ":-2\r\n")
			case item.expires.IsZero():
				_, _ = io.WriteString(conn, ":-1\r\n")
			default:
				fmt.Fprintf(conn, ":%d\r\n", time.Until(item.expires).Milliseconds())
			}
		case "EVALSHA":
			_, _ = io.WriteString(conn, "-NOSCRIPT No matching script\r\n")
		case "EVAL":
			// Only the compare-and-swap used to convert counters.
			item, exists := f.items[args[3]]
			if args[1] != redisCounterTextScript.Source || !exists || string(item.value) != args[4] {
				_, _ = io.WriteString(conn, ":0\r\n")
				break
			}
			item.value = []byte(args[5])
			f.items[args[3]] = item
			_, _ = io.WriteString(conn, ":1\r\n")
		case "SCAN":
			pattern := ""
			for i := 2; i < len(args); i++ {
				if strings.EqualFold(args[i], "MATCH") && i+1 < len(args) {
					pattern = args[i+1]
					i++
				}
			}
			var keys []any
			for key := range f.items {
				matched := pattern == "" || pattern == "*"
				if !matched && strings.HasSuffix(pattern, "*") {
					matched = strings.HasPrefix(key, strings.TrimSuffix(pattern, "*"))
				}
				if matched {
					keys = append(keys, []byte(key))
				}
			}
			fmt.Fprintf(conn, "*2\r\n$1\r\n0\r\n*%d\r\n", len(keys))
			for _, key := range keys {
				data := key.([]byte)
				fmt.Fprintf(conn, "$%d\r\n", len(data))
				_, _ = conn.Write(data)
				_, _ = io.WriteString(conn, "\r\n")
			}
		case "PEXPIRE", "PERSIST":
			item, exists := f.items[args[1]]
			if !exists {
				_, _ = io.WriteString(conn, ":0\r\n")
				break
			}
			if command == "PERSIST" {
				item.expires = time.Time{}
			} else if ms, err := strconv.ParseInt(args[2], 10, 64); err == nil {
				item.expires = time.Now().Add(time.Duration(ms) * time.Millisecond)
			}
			f.items[args[1]] = item
			_, _ = io.WriteString(conn, ":1\r\n")
		case "INCRBY", "DECRBY":
			amount, err := strconv.ParseInt(args[2], 10, 64)
			if err != nil {
				_, _ = io.WriteString(conn, "-ERR value is not an integer or out of range\r\n")
				break
			}
			item, exists := f.items[args[1]]
			number := int64(0)
			if exists {
				if parsed, parseErr := strconv.ParseInt(strings.TrimSpace(string(item.value)), 10, 64); parseErr == nil {
					number = parsed
				} else {
					_, _ = io.WriteString(conn, "-ERR value is not an integer or out of range\r\n")
					break
				}
			}
			if command == "INCRBY" {
				number += amount
			} else {
				number -= amount
			}
			f.items[args[1]] = fakeItem{value: []byte(strconv.FormatInt(number, 10)), expires: item.expires}
			fmt.Fprintf(conn, ":%d\r\n", number)
		case "FLUSHDB":
			f.items = make(map[string]fakeItem)
			_, _ = io.WriteString(conn, "+OK\r\n")
		default:
			_, _ = io.WriteString(conn, "-ERR unknown command\r\n")
		}
		f.mu.Unlock()
	}
}

func TestRedisCache(t *testing.T) {
	address, _ := startFakeRedis(t)
	cache := NewRedisCache(address)
	cache.Prefix = "site"
	ctx := context.Background()
	if err := cache.Set(ctx, "name", "alice", 0); err != nil {
		t.Fatal(err)
	}
	if value, ok := cache.Get(ctx, "name"); !ok || value != "alice" {
		t.Fatalf("get = %v, %v", value, ok)
	}
	if added, err := cache.Add(ctx, "name", "bob", 0); err != nil || added {
		t.Fatalf("add existing = %v, %v", added, err)
	}
	if added, err := cache.Add(ctx, "other", 42, 0); err != nil || !added {
		t.Fatalf("add missing = %v, %v", added, err)
	}
	if values, err := cache.GetMany(ctx, []string{"name", "other", "missing"}); err != nil || len(values) != 2 {
		t.Fatalf("get many = %v, %v", values, err)
	}
	if value, err := cache.Incr(ctx, "counter", 3); err != nil || value != 3 {
		t.Fatalf("incr missing = %d, %v", value, err)
	}
	if value, err := cache.Decr(ctx, "counter", 1); err != nil || value != 2 {
		t.Fatalf("decr = %d, %v", value, err)
	}
	if !cache.Has(ctx, "counter") || !cache.Touch(ctx, "counter", time.Hour) {
		t.Fatal("has/touch failed")
	}
	if err := cache.Delete(ctx, "name"); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "name") {
		t.Fatal("delete left key")
	}
	if err := cache.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "other") {
		t.Fatal("clear left key")
	}
}

func TestNetworkBackendsFromSettings(t *testing.T) {
	memcached, _ := startFakeMemcached(t)
	redisAddress, _ := startFakeRedis(t)
	for _, test := range []struct {
		backend string
		address string
	}{
		{"memcached", memcached},
		{"redis", redisAddress},
	} {
		settings := confSettings(test.backend, test.address)
		cache, err := BackendFromSettings(&settings)
		if err != nil {
			t.Fatalf("%s: %v", test.backend, err)
		}
		if err := cache.Set(context.Background(), "x", "y", 0); err != nil {
			t.Fatalf("%s set: %v", test.backend, err)
		}
		if value, ok := cache.Get(context.Background(), "x"); !ok || value != "y" {
			t.Fatalf("%s get = %v, %v", test.backend, value, ok)
		}
	}
}

func confSettings(backend, address string) conf.Settings {
	return conf.Settings{CacheBackend: backend, CacheServers: []string{address}}
}

func readRESP(reader *bufio.Reader) (any, error) {
	prefix, err := reader.ReadByte()
	if err != nil {
		return nil, err
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	switch prefix {
	case '+':
		return line, nil
	case '-':
		return nil, fmt.Errorf("%s", line)
	case ':':
		return strconv.ParseInt(line, 10, 64)
	case '$':
		length, err := strconv.Atoi(line)
		if err != nil {
			return nil, err
		}
		if length < 0 {
			return nil, nil
		}
		data := make([]byte, length+2)
		if _, err := io.ReadFull(reader, data); err != nil {
			return nil, err
		}
		return data[:length], nil
	case '*':
		count, err := strconv.Atoi(line)
		if err != nil || count < 0 {
			return nil, fmt.Errorf("invalid array %q", line)
		}
		values := make([]any, count)
		for i := range values {
			values[i], err = readRESP(reader)
			if err != nil {
				return nil, err
			}
		}
		return values, nil
	default:
		return nil, fmt.Errorf("unknown prefix %q", prefix)
	}
}
