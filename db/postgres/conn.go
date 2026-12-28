package postgres

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/db"
)

// Backend message types.
const (
	msgAuthentication  = 'R'
	msgBackendKeyData  = 'K'
	msgParameterStatus = 'S'
	msgReadyForQuery   = 'Z'
	msgErrorResponse   = 'E'
	msgNoticeResponse  = 'N'
	msgRowDescription  = 'T'
	msgDataRow         = 'D'
	msgCommandComplete = 'C'
	msgEmptyQuery      = 'I'
	msgParseComplete   = '1'
	msgBindComplete    = '2'
	msgCloseComplete   = '3'
	msgNoData          = 'n'
	msgParamDesc       = 't'
	msgPortalSusp      = 's'
	msgNotification    = 'A'
	msgCopyInResponse  = 'G'
	msgCopyOutResponse = 'H'
	msgCopyData        = 'd'
	msgCopyDone        = 'c'
)

// Protocol version 3.0 and the SSLRequest magic number.
const (
	protocolVersion       = 196608
	sslRequestCode        = 80877103
	maxMessageSize        = 1 << 30
	maxRetainedReadBuffer = 64 << 10
)

type conn struct {
	nc        net.Conn
	br        *bufio.Reader
	bw        *bufio.Writer
	cfg       Config
	params    map[string]string
	pid       uint32
	secret    uint32
	txState   byte
	broken    bool
	closed    bool
	id        uint64
	created   time.Time
	idleSince time.Time

	statementCache   map[string]string
	statementFormats map[string][]int16
	statementSeq     int
	typeInfo         map[uint32]typeInfo
	typeDecoders     map[string]TypeDecoder
	readBuf          []byte
}

type typeInfo struct {
	name    string
	element uint32
}

// typeCatalog is shared by every connection in a pool. PostgreSQL's built-in
// type OIDs are stable for a running server; extension types must exist when
// the first connection loads the catalog.
type typeCatalog struct {
	mu    sync.Mutex
	types map[uint32]typeInfo
}

func (c *typeCatalog) get() (map[uint32]typeInfo, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.types, c.types != nil
}

func (c *typeCatalog) setOrGet(types map[uint32]typeInfo) map[uint32]typeInfo {
	if c == nil {
		return types
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.types != nil {
		return c.types
	}
	c.types = types
	return types
}

func connect(ctx context.Context, cfg Config, catalog *typeCatalog) (*conn, error) {
	dialer := net.Dialer{Timeout: cfg.ConnectTimeout, KeepAlive: 30 * time.Second}
	nc, err := dialer.DialContext(ctx, "tcp", cfg.address())
	if err != nil {
		return nil, fmt.Errorf("postgres: dial %s: %w", cfg.address(), err)
	}
	c := &conn{
		nc:               nc,
		cfg:              cfg,
		params:           make(map[string]string),
		created:          time.Now(),
		statementCache:   make(map[string]string),
		statementFormats: make(map[string][]int16),
		typeInfo:         make(map[uint32]typeInfo),
		typeDecoders:     cfg.TypeDecoders,
	}
	if err := c.run(ctx, func() error { return c.negotiateTLS(ctx) }); err != nil {
		nc.Close()
		return nil, err
	}
	c.br = bufio.NewReaderSize(c.nc, 32*1024)
	c.bw = bufio.NewWriterSize(c.nc, 32*1024)
	if err := c.run(ctx, c.startup); err != nil {
		c.nc.Close()
		return nil, err
	}
	if err := c.run(ctx, func() error { return c.loadTypeCatalog(catalog) }); err != nil {
		c.nc.Close()
		return nil, err
	}
	return c, nil
}

func (c *conn) negotiateTLS(ctx context.Context) error {
	if c.cfg.SSLMode == "disable" {
		return nil
	}
	var request [8]byte
	binary.BigEndian.PutUint32(request[0:4], 8)
	binary.BigEndian.PutUint32(request[4:8], sslRequestCode)
	if _, err := c.nc.Write(request[:]); err != nil {
		return fmt.Errorf("postgres: TLS negotiation: %w", err)
	}
	var reply [1]byte
	if _, err := io.ReadFull(c.nc, reply[:]); err != nil {
		return fmt.Errorf("postgres: TLS negotiation: %w", err)
	}
	switch reply[0] {
	case 'N':
		if c.cfg.SSLMode != "prefer" && c.cfg.SSLMode != "allow" {
			return fmt.Errorf("postgres: server does not support TLS (sslmode=%s)", c.cfg.SSLMode)
		}
		return nil
	case 'S':
	default:
		return fmt.Errorf("postgres: unexpected TLS negotiation reply %q", reply[0])
	}

	tlsConfig, err := tlsConfigFor(c.cfg)
	if err != nil {
		return err
	}
	secured := tls.Client(c.nc, tlsConfig)
	if err := secured.HandshakeContext(ctx); err != nil {
		return fmt.Errorf("postgres: TLS handshake: %w", err)
	}
	c.nc = secured
	return nil
}

func tlsConfigFor(cfg Config) (*tls.Config, error) {
	tlsConfig := &tls.Config{
		ServerName: cfg.Host,
		MinVersion: tls.VersionTLS12,
	}
	switch cfg.SSLMode {
	case "require", "prefer", "allow":
		// libpq only verifies certificates in verify-ca and verify-full modes.
		tlsConfig.InsecureSkipVerify = true
	case "verify-ca":
		// Verify the chain against the system roots but, like libpq, do not
		// require the host name to match.
		tlsConfig.InsecureSkipVerify = true
		tlsConfig.VerifyPeerCertificate = verifyCertificateChain
	case "verify-full":
		// Default verification with cfg.Host as ServerName.
	}
	return tlsConfig, nil
}

func verifyCertificateChain(rawCerts [][]byte, _ [][]*x509.Certificate) error {
	if len(rawCerts) == 0 {
		return fmt.Errorf("postgres: server presented no certificates")
	}
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	certs := make([]*x509.Certificate, len(rawCerts))
	for i, raw := range rawCerts {
		cert, err := x509.ParseCertificate(raw)
		if err != nil {
			return fmt.Errorf("postgres: parse server certificate: %w", err)
		}
		certs[i] = cert
	}
	intermediates := x509.NewCertPool()
	for _, cert := range certs[1:] {
		intermediates.AddCert(cert)
	}
	_, err = certs[0].Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	return err
}

func (c *conn) startup() error {
	var body bytes.Buffer
	binary.Write(&body, binary.BigEndian, int32(protocolVersion))

	writePair := func(key, value string) {
		body.WriteString(key)
		body.WriteByte(0)
		body.WriteString(value)
		body.WriteByte(0)
	}
	for key, value := range c.cfg.Options {
		writePair(key, value)
	}
	writePair("user", c.cfg.User)
	writePair("database", c.cfg.Database)
	writePair("application_name", c.cfg.ApplicationName)
	writePair("client_encoding", "UTF8")
	body.WriteByte(0)

	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(4+body.Len()))
	if _, err := c.bw.Write(header[:]); err != nil {
		return err
	}
	if _, err := c.bw.Write(body.Bytes()); err != nil {
		return err
	}
	if err := c.bw.Flush(); err != nil {
		return err
	}
	return c.authenticate()
}

func (c *conn) authenticate() error {
	var scram *scramClient

	for {
		messageType, body, err := c.readMessage()
		if err != nil {
			return err
		}
		switch messageType {
		case msgAuthentication:
			if len(body) < 4 {
				return fmt.Errorf("postgres: short authentication message")
			}
			code := binary.BigEndian.Uint32(body[:4])
			switch code {
			case 0: // AuthenticationOk
			case 3: // cleartext
				if err := c.writeMessage('p', cString(c.cfg.Password)); err != nil {
					return err
				}
			case 5: // md5
				if len(body) < 8 {
					return fmt.Errorf("postgres: short md5 authentication message")
				}
				if err := c.writeMessage('p', cString(md5Password(c.cfg.User, c.cfg.Password, body[4:8]))); err != nil {
					return err
				}
			case 10: // SASL
				mechanisms, err := parseMechanisms(body[4:])
				if err != nil {
					return err
				}
				if !contains(mechanisms, "SCRAM-SHA-256") {
					return fmt.Errorf("postgres: server does not offer SCRAM-SHA-256 (offered: %v)", mechanisms)
				}
				scram, err = newSCRAMClient(c.cfg.User, c.cfg.Password)
				if err != nil {
					return err
				}
				first := scram.clientFirst()
				var payload bytes.Buffer
				payload.WriteString("SCRAM-SHA-256")
				payload.WriteByte(0)
				binary.Write(&payload, binary.BigEndian, int32(len(first)))
				payload.Write(first)
				if err := c.writeMessage('p', payload.Bytes()); err != nil {
					return err
				}
			case 11: // SASLContinue
				if scram == nil {
					return fmt.Errorf("postgres: unexpected SASL continue message")
				}
				final, err := scram.clientFinal(body[4:])
				if err != nil {
					return err
				}
				if err := c.writeMessage('p', final); err != nil {
					return err
				}
			case 12: // SASLFinal
				if scram == nil {
					return fmt.Errorf("postgres: unexpected SASL final message")
				}
				if err := scram.verifyServerFinal(body[4:]); err != nil {
					return err
				}
			default:
				return fmt.Errorf("postgres: unsupported authentication method %d", code)
			}
		case msgParameterStatus:
			name, next, err := readCString(body, 0)
			if err != nil {
				return err
			}
			value, _, err := readCString(body, next)
			if err != nil {
				return err
			}
			c.params[name] = value
		case msgBackendKeyData:
			if len(body) >= 8 {
				c.pid = binary.BigEndian.Uint32(body[0:4])
				c.secret = binary.BigEndian.Uint32(body[4:8])
			}
		case msgNoticeResponse:
			// Notices do not affect the connection state.
		case msgErrorResponse:
			return parseErrorResponse(body)
		case msgReadyForQuery:
			if len(body) > 0 {
				c.txState = body[0]
			}
			return nil
		default:
			return fmt.Errorf("postgres: unexpected message %q during startup", messageType)
		}
	}
}

func parseMechanisms(body []byte) ([]string, error) {
	var mechanisms []string
	offset := 0
	for offset < len(body) {
		mechanism, next, err := readCString(body, offset)
		if err != nil {
			return nil, err
		}
		offset = next
		if mechanism == "" {
			break
		}
		mechanisms = append(mechanisms, mechanism)
	}
	return mechanisms, nil
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func cString(s string) []byte {
	return append([]byte(s), 0)
}

func (c *conn) readMessage() (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(c.br, header[:]); err != nil {
		return 0, nil, err
	}
	length := int(binary.BigEndian.Uint32(header[1:]))
	if length < 4 || length > maxMessageSize {
		return 0, nil, fmt.Errorf("postgres: invalid message length %d", length)
	}
	size := length - 4
	var body []byte
	if size <= maxRetainedReadBuffer {
		if cap(c.readBuf) < size {
			c.readBuf = make([]byte, size)
		} else {
			c.readBuf = c.readBuf[:size]
		}
		body = c.readBuf
	} else {
		// Very large rows are rare (exports, large documents, bytea). Do not
		// pin their frame size in a pooled connection forever.
		body = make([]byte, size)
	}
	if _, err := io.ReadFull(c.br, body); err != nil {
		return 0, nil, err
	}
	return header[0], body, nil
}

func (c *conn) queueMessage(messageType byte, body []byte) error {
	var header [5]byte
	header[0] = messageType
	binary.BigEndian.PutUint32(header[1:], uint32(4+len(body)))
	if _, err := c.bw.Write(header[:]); err != nil {
		return err
	}
	_, err := c.bw.Write(body)
	return err
}

func (c *conn) writeMessage(messageType byte, body []byte) error {
	if err := c.queueMessage(messageType, body); err != nil {
		return err
	}
	return c.bw.Flush()
}

// run executes fn with the connection deadline derived from ctx and interrupts
// blocking I/O when the context is cancelled. I/O failures and protocol
// desynchronisation mark the connection as broken so that the pool discards it;
// SQL errors keep the connection alive.
func (c *conn) run(ctx context.Context, fn func() error) error {
	if c.broken {
		return fmt.Errorf("postgres: connection is broken")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	deadlineSet := false
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.nc.SetDeadline(deadline)
		deadlineSet = true
	}

	done := make(chan struct{})
	var watcherDone chan struct{}
	if ctx.Done() != nil {
		watcherDone = make(chan struct{})
		go func() {
			defer close(watcherDone)
			select {
			case <-ctx.Done():
				_ = c.nc.SetDeadline(time.Now())
			case <-done:
			}
		}()
	}
	defer func() {
		if deadlineSet || watcherDone != nil {
			_ = c.nc.SetDeadline(time.Time{})
		}
	}()

	err := func() error {
		defer func() {
			close(done)
			if watcherDone != nil {
				<-watcherDone
			}
		}()
		return fn()
	}()

	if ctx.Err() != nil {
		c.broken = true
		return ctx.Err()
	}
	if err != nil {
		var serverErr *db.Error
		if !errors.As(err, &serverErr) {
			c.broken = true
		}
	}
	return err
}

// query runs a statement in the simple protocol when there are no arguments and
// in the extended protocol otherwise.
func (c *conn) query(ctx context.Context, sql string, args ...any) (*rows, error) {
	var result *rows
	var pendingName string
	err := c.run(ctx, func() error {
		if len(args) == 0 {
			if err := c.writeMessage('Q', cString(sql)); err != nil {
				return err
			}
		} else {
			name, err := c.extendedQuery(sql, args)
			if err != nil {
				return err
			}
			pendingName = name
		}
		var err error
		result, err = c.readResults()
		if err == nil && pendingName != "" {
			c.rememberStatement(sql, pendingName, result.fields)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (c *conn) rememberStatement(sql, name string, fields []field) {
	if c.statementCache == nil {
		c.statementCache = make(map[string]string)
	}
	if c.statementFormats == nil {
		c.statementFormats = make(map[string][]int16)
	}
	c.statementCache[sql] = name
	c.statementFormats[sql] = c.resultFormats(fields)
}

func (c *conn) resultFormats(fields []field) []int16 {
	if len(fields) == 0 {
		return nil
	}
	formats := make([]int16, len(fields))
	binaryResult := false
	for i, f := range fields {
		if !binaryResultOID(f.typeOID) {
			continue
		}
		if decoder := c.typeDecoders[c.typeInfo[f.typeOID].name]; decoder != nil {
			continue
		}
		formats[i] = 1
		binaryResult = true
	}
	if !binaryResult {
		return nil
	}
	return formats
}

func appendMessageTo(buf *bytes.Buffer, messageType byte, body []byte) {
	var header [5]byte
	header[0] = messageType
	binary.BigEndian.PutUint32(header[1:], uint32(4+len(body)))
	buf.Write(header[:])
	buf.Write(body)
}

// queueExtendedTo appends one extended-query exchange (Parse when needed,
// Bind, Describe portal, Execute, Sync) to buf without flushing it.
func (c *conn) queueExtendedTo(buf *bytes.Buffer, sql string, args []any) (string, error) {
	name, cached := c.statementName(sql)
	if !cached {
		var parse bytes.Buffer
		parse.WriteString(name)
		parse.WriteByte(0) // statement name
		parse.WriteString(sql)
		parse.WriteByte(0)
		binary.Write(&parse, binary.BigEndian, int16(0)) // infer parameter types
		appendMessageTo(buf, 'P', parse.Bytes())
	}

	var bind bytes.Buffer
	bind.WriteByte(0) // unnamed portal
	bind.WriteString(name)
	bind.WriteByte(0)
	binary.Write(&bind, binary.BigEndian, int16(0)) // all parameters in text format
	binary.Write(&bind, binary.BigEndian, int16(len(args)))
	for _, arg := range args {
		if arg == nil {
			binary.Write(&bind, binary.BigEndian, int32(-1))
			continue
		}
		encoded, err := encodeText(arg)
		if err != nil {
			return "", err
		}
		binary.Write(&bind, binary.BigEndian, int32(len(encoded)))
		bind.Write(encoded)
	}
	var formats []int16
	if cached {
		formats = c.statementFormats[sql]
	}
	if len(formats) == 0 {
		binary.Write(&bind, binary.BigEndian, int16(0)) // all results in text format
	} else {
		binary.Write(&bind, binary.BigEndian, int16(len(formats)))
		for _, format := range formats {
			binary.Write(&bind, binary.BigEndian, format)
		}
	}
	appendMessageTo(buf, 'B', bind.Bytes())
	// Describe the unnamed portal so the RowDescription carries the actual
	// per-column formats selected above, then execute and synchronise.
	appendMessageTo(buf, 'D', []byte{'P', 0})
	appendMessageTo(buf, 'E', []byte{0, 0, 0, 0, 0})
	appendMessageTo(buf, 'S', nil)
	return name, nil
}

func (c *conn) extendedQuery(sql string, args []any) (string, error) {
	var buf bytes.Buffer
	name, err := c.queueExtendedTo(&buf, sql, args)
	if err != nil {
		return "", err
	}
	if _, err := c.bw.Write(buf.Bytes()); err != nil {
		return "", err
	}
	return name, c.bw.Flush()
}

func (c *conn) statementName(sql string) (string, bool) {
	if c.cfg.PreparedStatements != "" && c.cfg.PreparedStatements != "named" {
		return "", false
	}
	if c.cfg.StatementCacheSize <= 0 {
		return "", false
	}
	if name, ok := c.statementCache[sql]; ok {
		return name, true
	}
	if len(c.statementCache) >= c.cfg.StatementCacheSize {
		return "", false
	}
	c.statementSeq++
	return "foundry_stmt_" + strconv.Itoa(c.statementSeq), false
}

func (c *conn) readResults() (*rows, error) {
	result := &rows{}
	var serverErr *db.Error

	for {
		messageType, body, err := c.readMessage()
		if err != nil {
			return nil, err
		}
		switch messageType {
		case msgRowDescription:
			fields, err := parseRowDescription(body)
			if err != nil {
				return nil, err
			}
			result.fields = fields
			result.columns = columnNames(fields)
		case msgDataRow:
			if result.fields == nil {
				return nil, fmt.Errorf("postgres: DataRow before RowDescription")
			}
			values, err := decodeDataRow(result.fields, body, c.typeInfo, c.typeDecoders)
			if err != nil {
				return nil, err
			}
			result.data = append(result.data, values)
		case msgCommandComplete:
			result.affected = parseCommandTag(extractCommandTag(body))
		case msgErrorResponse:
			serverErr = parseErrorResponse(body)
		case msgReadyForQuery:
			if len(body) > 0 {
				c.txState = body[0]
			}
			if serverErr != nil {
				return nil, serverErr
			}
			return result, nil
		case msgEmptyQuery, msgParseComplete, msgBindComplete, msgCloseComplete,
			msgNoData, msgParamDesc, msgPortalSusp, msgNotification,
			msgParameterStatus, msgBackendKeyData, msgNoticeResponse:
			// Harmless messages that do not need bookkeeping here.
		default:
			return nil, fmt.Errorf("postgres: unexpected message %q", messageType)
		}
	}
}

func (c *conn) loadTypeCatalog(catalog *typeCatalog) error {
	if types, ok := catalog.get(); ok {
		c.typeInfo = types
		return nil
	}
	rows, err := c.query(context.Background(),
		`SELECT oid, typname, typelem FROM pg_type WHERE typtype IN ('b','e','d','r','c')`)
	if err != nil {
		return fmt.Errorf("postgres: load type catalog: %w", err)
	}
	defer rows.Close()
	types := make(map[uint32]typeInfo)
	for rows.Next() {
		var oid, typelem int64
		var typname string
		if err := rows.Scan(&oid, &typname, &typelem); err != nil {
			return err
		}
		types[uint32(oid)] = typeInfo{name: typname, element: uint32(typelem)}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	c.typeInfo = catalog.setOrGet(types)
	return nil
}

func (c *conn) exec(ctx context.Context, sql string, args ...any) (db.Result, error) {
	result, err := c.query(ctx, sql, args...)
	if err != nil {
		return db.Result{}, err
	}
	return db.Result{RowsAffected: result.affected}, nil
}

func (c *conn) close() error {
	if c.nc == nil || c.closed {
		return nil
	}
	c.closed = true
	if c.id != 0 && db.GlobalObserverActive() {
		db.ObserveGlobal(db.QueryEvent{
			Kind: "close", Time: time.Now().UTC(), ConnectionID: c.id,
		})
	}
	if !c.broken {
		_ = c.writeMessage('X', nil)
	}
	return c.nc.Close()
}

// rows is a fully buffered result set. Buffering keeps the protocol state
// machine small and lets callers reuse the connection immediately; the ORM
// relies on LIMIT/OFFSET to bound memory.
type rows struct {
	fields   []field
	columns  []string
	data     [][]any
	affected int64
	pos      int
}

func (r *rows) Columns() []string { return r.columns }

func (r *rows) Next() bool {
	if r.pos >= len(r.data) {
		return false
	}
	r.pos++
	return true
}

func (r *rows) Scan(dest ...any) error {
	if r.pos == 0 || r.pos-1 >= len(r.data) {
		return fmt.Errorf("postgres: Scan called without Next")
	}
	return db.Assign(dest, r.data[r.pos-1])
}

func (r *rows) Err() error { return nil }

// RemainingRows lets the ORM preallocate its model slice to the exact size.
func (r *rows) RemainingRows() int {
	if r.pos >= len(r.data) {
		return 0
	}
	return len(r.data) - r.pos
}

// ScanValues exposes the current decoded row to the ORM's fast scalar scanner.
func (r *rows) ScanValues() ([]any, bool) {
	if r.pos == 0 || r.pos-1 >= len(r.data) {
		return nil, false
	}
	return r.data[r.pos-1], true
}

func (r *rows) Close() error {
	r.data = nil
	r.pos = 0
	return nil
}
