package mysql

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func okPacket(affected, lastID byte) []byte {
	return []byte{0x00, affected, lastID, 0x02, 0x00, 0x00, 0x00}
}

func errorPacket(code uint16, state, message string) []byte {
	out := []byte{0xff, byte(code), byte(code >> 8), '#'}
	out = append(out, state...)
	out = append(out, message...)
	return out
}

func columnPackets(names ...string) [][]byte {
	out := make([][]byte, 0, len(names)+2)
	out = append(out, []byte{byte(len(names))})
	for _, name := range names {
		packet := []byte{3, 'd', 'e', 'f', 0, 0, 0, byte(len(name))}
		packet = append(packet, name...)
		packet = append(packet, byte(len(name)))
		packet = append(packet, name...)
		out = append(out, packet)
	}
	out = append(out, []byte{0xfe, 0, 0, 2, 0})
	return out
}

func rowPacket(values ...any) []byte {
	var out []byte
	for _, value := range values {
		if value == nil {
			out = append(out, 0xfb)
			continue
		}
		text := value.(string)
		out = append(out, byte(len(text)))
		out = append(out, text...)
	}
	return out
}

func extraProtocolServer(t *testing.T, handler func(net.Conn) error) (int, func() error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		var firstErr error
		for {
			connection, err := listener.Accept()
			if err != nil {
				done <- firstErr
				return
			}
			_ = connection.SetDeadline(time.Now().Add(10 * time.Second))
			if err := func() error {
				defer connection.Close()
				salt := []byte("12345678901234567890")
				if err := writeTestPacket(connection, 0, testHandshakePayload("mysql_native_password", salt, 0, false)); err != nil {
					return err
				}
				response, _, err := readTestPacket(connection)
				if err != nil {
					return err
				}
				if len(response) < 32 {
					return errors.New("short handshake response")
				}
				if err := writeTestPacket(connection, 1, okPacket(0, 0)); err != nil {
					return err
				}
				return handler(connection)
			}(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, func() error {
		_ = listener.Close()
		return <-done
	}
}

func writePackets(c net.Conn, packets ...[]byte) error {
	for i, packet := range packets {
		if err := writeTestPacket(c, byte(i+1), packet); err != nil {
			return err
		}
	}
	return nil
}

func TestPoolProtocolQueryExecTx(t *testing.T) {
	seen := make(chan string, 8)
	port, stop := extraProtocolServer(t, func(c net.Conn) error {
		for {
			packet, _, err := readTestPacket(c)
			if err != nil {
				return nil
			}
			if len(packet) == 0 {
				return errors.New("empty command packet")
			}
			command := packet[0]
			switch command {
			case 0x01: // COM_QUIT
				return nil
			case 0x0e: // COM_PING
				if err := writeTestPacket(c, 1, okPacket(0, 0)); err != nil {
					return err
				}
			case 0x03: // COM_QUERY
				statement := string(packet[1:])
				seen <- statement
				switch {
				case strings.HasPrefix(statement, "ERR"):
					if err := writePackets(c, errorPacket(1064, "42000", "syntax error")); err != nil {
						return err
					}
				case strings.HasPrefix(statement, "EMPTY"):
					if err := writePackets(c, []byte{0x00}); err != nil {
						return err
					}
				case strings.HasPrefix(statement, "INSERT"):
					if err := writePackets(c, okPacket(3, 42)); err != nil {
						return err
					}
				case strings.HasPrefix(statement, "RESULT_EXEC"):
					packets := append(columnPackets("id"), rowPacket("1"), []byte{0xfe, 0, 0, 2, 0})
					if err := writePackets(c, packets...); err != nil {
						return err
					}
				case strings.HasPrefix(statement, "SELECT"):
					packets := append(columnPackets("id", "name"), rowPacket("1", "alpha"), rowPacket("2", nil), []byte{0xfe, 0, 0, 2, 0})
					if err := writePackets(c, packets...); err != nil {
						return err
					}
				default:
					if err := writePackets(c, okPacket(1, 2)); err != nil {
						return err
					}
				}
			default:
				return errors.New("unexpected command")
			}
		}
	})
	ctx := context.Background()
	pool, err := Open(ctx, Config{Host: "127.0.0.1", Port: port, User: "user", Password: "pw", MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	if pool.Dialect().Name() != "mysql" {
		t.Fatal("dialect name")
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	result, err := pool.Exec(ctx, "INSERT INTO t VALUES (?)", "it's")
	if err != nil || result.RowsAffected != 3 || result.LastInsertID != 42 {
		t.Fatalf("Exec = %+v, %v", result, err)
	}
	if got := <-seen; got != "INSERT INTO t VALUES ('it\\'s')" {
		t.Fatalf("interpolated statement = %q", got)
	}
	if _, err := pool.Exec(ctx, "RESULT_EXEC"); err != nil {
		t.Fatalf("exec result set = %v", err)
	}
	if got := <-seen; got != "RESULT_EXEC" {
		t.Fatalf("seen = %q", got)
	}
	rows, err := pool.Query(ctx, "SELECT id, name FROM t")
	if err != nil {
		t.Fatal(err)
	}
	<-seen
	if columns := rows.Columns(); len(columns) != 2 || columns[0] != "id" || columns[1] != "name" {
		t.Fatalf("columns = %v", columns)
	}
	var id int64
	var name *string
	if !rows.Next() {
		t.Fatal("missing first row")
	}
	if err := rows.Scan(&id, &name); err != nil || id != 1 || name == nil || *name != "alpha" {
		t.Fatalf("first row = %d %v %v", id, name, err)
	}
	if !rows.Next() {
		t.Fatal("missing second row")
	}
	if err := rows.Scan(&id, &name); err != nil || id != 2 || name != nil {
		t.Fatalf("second row = %d %v %v", id, name, err)
	}
	if rows.Next() {
		t.Fatal("unexpected third row")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}

	// Closing rows early drains the result set and returns the connection.
	rows, err = pool.Query(ctx, "SELECT id, name FROM t")
	if err != nil {
		t.Fatal(err)
	}
	<-seen
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	emptyRows, err := pool.Query(ctx, "EMPTY")
	if err != nil || len(emptyRows.Columns()) != 0 || emptyRows.Next() {
		t.Fatalf("empty query = %v, %v", emptyRows, err)
	}
	<-seen
	emptyRows.Close()

	if _, err := pool.Query(ctx, "ERR bad"); err == nil || !strings.Contains(err.Error(), "1064") {
		t.Fatalf("query error = %v", err)
	}
	<-seen
	if _, err := pool.Exec(ctx, "ERR bad"); err == nil || !strings.Contains(err.Error(), "42000") {
		t.Fatalf("exec error = %v", err)
	}
	<-seen

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := <-seen; got != "BEGIN" || tx.Dialect().Name() != "mysql" {
		t.Fatalf("begin = %q", got)
	}
	if _, err := tx.Exec(ctx, "UPDATE t SET x = 1"); err != nil {
		t.Fatal(err)
	}
	<-seen
	if rows, err := tx.Query(ctx, "SELECT id, name FROM t"); err != nil {
		t.Fatal(err)
	} else {
		<-seen
		rows.Close()
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := <-seen; got != "COMMIT" {
		t.Fatalf("commit = %q", got)
	}
	if err := tx.Commit(ctx); err == nil {
		t.Fatal("double commit succeeded")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal("rollback after commit should be no-op")
	}
	if _, err := tx.Exec(ctx, "SELECT 1"); err == nil {
		t.Fatal("finished tx exec succeeded")
	}
	if _, err := tx.Query(ctx, "SELECT 1"); err == nil {
		t.Fatal("finished tx query succeeded")
	}

	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	<-seen
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if got := <-seen; got != "ROLLBACK" {
		t.Fatalf("rollback = %q", got)
	}
	if err := tx.Commit(ctx); err == nil {
		t.Fatal("commit after rollback succeeded")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal("second rollback should be no-op")
	}

	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if err := pool.Close(); err != nil {
		t.Fatalf("second close = %v", err)
	}
	if _, err := pool.Query(ctx, "SELECT 1"); err == nil {
		t.Fatal("query after close succeeded")
	}
	if _, err := pool.Exec(ctx, "SELECT 1"); err == nil {
		t.Fatal("exec after close succeeded")
	}
	if _, err := pool.Begin(ctx); err == nil {
		t.Fatal("begin after close succeeded")
	}
	if err := pool.Ping(ctx); err == nil {
		t.Fatal("ping after close succeeded")
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
}

func TestProtocolParsingHelpers(t *testing.T) {
	if !isEOFPacket([]byte{0xfe, 0, 0, 2, 0}) || !isEOFPacket([]byte{0xfe}) || isEOFPacket([]byte{0xff}) || isEOFPacket(nil) {
		t.Fatal("isEOFPacket mismatch")
	}
	if isEOFPacket(make([]byte, 10)) {
		t.Fatal("long packet reported as EOF")
	}
	lengthCases := []struct {
		packet []byte
		value  uint64
		next   int
	}{
		{[]byte{5}, 5, 1},
		{[]byte{0xfc, 0x01, 0x02}, 513, 3},
		{[]byte{0xfd, 0x01, 0x02, 0x03}, 0x030201, 4},
		{[]byte{0xfe, 1, 0, 0, 0, 0, 0, 0, 0}, 1, 9},
	}
	for _, test := range lengthCases {
		value, next, err := readLengthEncoded(test.packet, 0)
		if err != nil || value != test.value || next != test.next {
			t.Errorf("readLengthEncoded(%x) = %d, %d, %v", test.packet, value, next, err)
		}
	}
	for _, bad := range [][]byte{
		{},
		{0xfb},
		{0xfc, 1},
		{0xfd, 1, 2},
		{0xfe, 1, 2, 3},
	} {
		if _, _, err := readLengthEncoded(bad, 0); err == nil {
			t.Errorf("readLengthEncoded(%x) succeeded", bad)
		}
	}

	if _, err := parseColumnName([]byte{1}); err == nil {
		t.Fatal("truncated column accepted")
	}
	if _, err := parseOK([]byte{0x00}); err == nil {
		t.Fatal("truncated OK accepted")
	}
	result, err := parseOK([]byte{0x00, 0xfc, 0x2c, 0x01, 42})
	if err != nil || result.RowsAffected != 300 || result.LastInsertID != 42 {
		t.Fatalf("parseOK = %+v, %v", result, err)
	}
	if err := parseError([]byte{0xff}); err == nil {
		t.Fatal("short error packet accepted")
	}
	dbErr := parseError(errorPacket(1146, "42S02", " missing table "))
	if errorString := dbErr.Error(); !strings.Contains(errorString, "42S02") || !strings.Contains(errorString, "missing table") || !strings.Contains(errorString, "1146") {
		t.Fatalf("parseError = %v", dbErr)
	}
	if got := string(trimAuthSalt([]byte("salt\x00  "))); got != "salt" {
		t.Fatalf("trimAuthSalt = %q", got)
	}
	if data := RandomScramble(); len(data) != 20 {
		t.Fatalf("RandomScramble length = %d", len(data))
	}

	if response, err := authResponse("mysql_native_password", "", []byte("salt")); err != nil || response != nil {
		t.Fatalf("native empty password = %v, %v", response, err)
	}
	if response, err := authResponse("caching_sha2_password", "", []byte("salt")); err != nil || response != nil {
		t.Fatalf("sha2 empty password = %v, %v", response, err)
	}
	if _, err := authResponse("unknown", "pw", []byte("salt")); err == nil {
		t.Fatal("unknown auth plugin accepted")
	}
	if response, err := authResponse("caching_sha2_password", "secret", []byte("salt")); err != nil || len(response) != 32 {
		t.Fatalf("sha2 response = %d, %v", len(response), err)
	}
	if _, err := parseHandshake([]byte{0x0a}); err == nil {
		t.Fatal("short handshake accepted")
	}
	badVersion := make([]byte, 40)
	badVersion[0] = 0x0a
	for i := 1; i < len(badVersion); i++ {
		badVersion[i] = 'x'
	}
	if _, err := parseHandshake(badVersion); err == nil {
		t.Fatal("handshake without version terminator accepted")
	}
	shortTail := testHandshakePayload("plugin", []byte("12345678901234567890"), 0, false)
	shortTail = shortTail[:len(shortTail)-10]
	if _, err := parseHandshake(shortTail); err != nil {
		t.Fatalf("short tail handshake = %v", err)
	}
}

func TestDialectQuoteAndInterpolation(t *testing.T) {
	d := Dialect{}
	if d.Name() != "mysql" || d.Placeholder(1) != "?" || !strings.HasPrefix(d.LikeOperator(false), "LIKE") ||
		d.LikeOperator(true) != "LIKE" || d.SupportsReturning() || d.QuoteIdent("a`b") != "`a``b`" {
		t.Fatal("dialect mismatch")
	}
	if got := interpolate("SELECT 1"); got != "SELECT 1" {
		t.Fatalf("no args = %q", got)
	}
	if got := interpolate("SELECT ?, ?, ?", "a'b", nil, 5); got != "SELECT 'a\\'b', NULL, 5" {
		t.Fatalf("interpolate = %q", got)
	}
	if got := interpolate("SELECT ?", "x"); got != "SELECT 'x'" {
		t.Fatalf("interpolate one arg = %q", got)
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 6000, time.UTC)
	if got := quoteValue(now); got != "'2026-01-02 03:04:05.000006'" {
		t.Fatalf("quote time = %q", got)
	}
	if got := quoteValue(true); got != "1" {
		t.Fatalf("quote bool = %q", got)
	}
	if got := quoteValue(false); got != "0" {
		t.Fatalf("quote bool false = %q", got)
	}
	if got := quoteValue([]byte("x")); got != "'x'" {
		t.Fatalf("quote bytes = %q", got)
	}
	if got := quoteValue(float32(1.5)); got != "1.5" {
		t.Fatalf("quote float32 = %q", got)
	}
	if got := quoteValue(struct{ A int }{1}); got != "'{1}'" {
		t.Fatalf("quote default = %q", got)
	}
	if got := escapeString("a\\b'c\x00d\ne\rf"); got != `a\\b\'c\0d\ne\rf` {
		t.Fatalf("escapeString = %q", got)
	}
}

func TestResolveTLSModes(t *testing.T) {
	supported := uint32(clientSSL)
	cases := []struct {
		mode   string
		caps   uint32
		useTLS bool
		err    bool
	}{
		{"", supported, false, false},
		{"disable", supported, false, false},
		{"prefer", 0, false, false},
		{"prefer", supported, true, false},
		{"require", 0, true, true},
		{"require", supported, true, false},
		{"verify-full", supported, true, false},
		{"verify-ca", supported, true, false},
		{"verify-full", 0, true, true},
		{"verify-ca", 0, true, true},
		{"unknown", supported, false, true},
	}
	for _, test := range cases {
		c := &conn{cfg: Config{Host: "[::1]", TLSMode: test.mode}}
		cfg, useTLS, err := c.resolveTLS(test.caps)
		if useTLS != test.useTLS || (err != nil) != test.err {
			t.Errorf("resolveTLS(%q, %d) = %v, %v, %v", test.mode, test.caps, cfg, useTLS, err)
		}
		if err == nil && useTLS && cfg == nil {
			t.Errorf("resolveTLS(%q) returned nil config", test.mode)
		}
	}
	custom := &conn{cfg: Config{TLSConfig: nil, Host: "example.com", ServerName: "override"}}
	if c := (&conn{cfg: Config{ServerName: "override"}}).serverName(); c != "override" {
		t.Fatalf("serverName override = %q", c)
	}
	if c := (&conn{cfg: Config{Host: "[::1]"}}).serverName(); c != "::1" {
		t.Fatalf("serverName bracket = %q", c)
	}
	cfg, useTLS, err := (&conn{cfg: Config{Host: "example.com", TLSMode: "verify-ca"}}).resolveTLS(supported)
	if err != nil || !useTLS || cfg.VerifyPeerCertificate == nil {
		t.Fatal("verify-ca config missing callback")
	}
	if err := cfg.VerifyPeerCertificate(nil, nil); err == nil {
		t.Fatal("verify-ca accepted no certificate")
	}
	if err := cfg.VerifyPeerCertificate([][]byte{[]byte("bad")}, nil); err == nil {
		t.Fatal("verify-ca accepted bad certificate")
	}
	if got := (&conn{cfg: Config{Host: "example.com"}}).serverName(); got != "example.com" {
		t.Fatalf("serverName = %q", got)
	}
	custom.cfg.TLSConfig = cfg
	if customConfig, used, err := custom.resolveTLS(0); err != nil || !used || customConfig != cfg {
		t.Fatalf("custom TLSConfig = %v, %v, %v", customConfig, used, err)
	}
}
