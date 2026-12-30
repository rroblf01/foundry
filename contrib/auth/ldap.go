package auth

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"
)

// LDAPConfig configures a standard-library LDAP authentication backend.
// It supports direct DN binding (UserDNFormat) and directory search followed
// by a user bind (BaseDN + UserFilterAttribute + optional service BindDN).
type LDAPConfig struct {
	// URL is ldap://host:389, ldap://host:389 with StartTLS, or ldaps://host:636.
	URL string
	// BaseDN is the search base for user lookups.
	BaseDN string
	// BindDN and BindPassword are optional service credentials used to search.
	BindDN       string
	BindPassword string
	// UserFilterAttribute is the attribute matched against the username. It
	// defaults to "uid".
	UserFilterAttribute string
	// UserDNFormat, when set, builds the user DN directly, for example
	// "uid=%s,ou=people,dc=example,dc=com". %s receives the escaped username.
	UserDNFormat string
	// StartTLS negotiates TLS on an ldap:// connection.
	StartTLS bool
	// TLSConfig overrides the TLS settings for ldaps:// and StartTLS.
	TLSConfig *tls.Config

	EmailAttribute     string
	FirstNameAttribute string
	LastNameAttribute  string
	// AutoCreateUser creates a local user with an unusable password when the
	// directory entry has no local account.
	AutoCreateUser bool
	// AllowInactive permits authentication for locally inactive users.
	AllowInactive bool
	// Timeout bounds connection and request time. It defaults to 5 seconds.
	Timeout time.Duration
	// SASLMechanism enables SASL authentication instead of simple bind. PLAIN
	// and EXTERNAL are supported.
	SASLMechanism string
	// SASLAuthorizationID is the optional authorization identity sent with
	// SASL PLAIN.
	SASLAuthorizationID string
	// PageSize enables RFC 2696 paged search when greater than zero.
	PageSize int
	// FollowReferrals follows search result references using their LDAP URLs.
	FollowReferrals bool
	// MaxReferralHops limits referral chasing depth. Zero defaults to 3.
	MaxReferralHops int
}

// LDAPBackend authenticates against an LDAP directory using the LDAP v3 wire
// protocol (simple bind and subtree search) with no external dependencies.
type LDAPBackend struct {
	Config LDAPConfig
	// Name overrides the backend name stored in sessions.
	Name string
}

// NewLDAPBackend returns an LDAP backend with config.
func NewLDAPBackend(config LDAPConfig) LDAPBackend {
	return LDAPBackend{Config: config}
}

// RegisterLDAPBackend registers an LDAP backend factory under name.
func RegisterLDAPBackend(name string, config LDAPConfig) {
	RegisterBackend(name, func() Backend { return NewLDAPBackend(config) })
}

// BackendName implements NamedBackend.
func (b LDAPBackend) BackendName() string {
	if strings.TrimSpace(b.Name) != "" {
		return b.Name
	}
	return "foundry.auth.LDAPBackend"
}

// GetUser implements UserLoader.
func (b LDAPBackend) GetUser(ctx context.Context, id int64) (*User, error) {
	if b.Config.AllowInactive {
		return findUserByID(ctx, id)
	}
	return findActiveUser(ctx, id)
}

// Authenticate implements Backend. Invalid credentials return (nil, nil) so
// other backends can run; connection and configuration errors are returned.
func (b LDAPBackend) Authenticate(ctx context.Context, credentials Credentials) (*User, error) {
	username := strings.TrimSpace(credentials.Username)
	if username == "" || credentials.Password == "" {
		return nil, nil
	}
	config := b.Config.withDefaults()
	if strings.TrimSpace(config.URL) == "" {
		return nil, errors.New("auth: LDAP backend requires URL")
	}
	// An EXTERNAL bind identifies the connection and ignores the password, so
	// it cannot check a user's credentials.
	if strings.EqualFold(strings.TrimSpace(config.SASLMechanism), "EXTERNAL") {
		return nil, errors.New("auth: LDAP SASL EXTERNAL cannot authenticate users")
	}
	if config.UserDNFormat != "" {
		dn := strings.ReplaceAll(config.UserDNFormat, "%s", escapeLDAPDNValue(username))
		var ok bool
		var err error
		if strings.TrimSpace(config.SASLMechanism) != "" {
			ok, err = ldapBindSASLUser(ctx, config, dn, username, credentials.Password)
		} else {
			ok, err = ldapBindUser(ctx, config, dn, credentials.Password)
		}
		if err != nil || !ok {
			return nil, err
		}
		return b.localUser(ctx, config, username, nil)
	}
	if strings.TrimSpace(config.BaseDN) == "" {
		return nil, errors.New("auth: LDAP backend requires BaseDN or UserDNFormat")
	}
	entry, err := ldapSearchUser(ctx, config, username)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, nil
	}
	var ok bool
	if strings.TrimSpace(config.SASLMechanism) != "" {
		ok, err = ldapBindSASLUser(ctx, config, entry.dn, username, credentials.Password)
	} else {
		ok, err = ldapBindUser(ctx, config, entry.dn, credentials.Password)
	}
	if err != nil || !ok {
		return nil, err
	}
	return b.localUser(ctx, config, username, entry)
}

func (config LDAPConfig) withDefaults() LDAPConfig {
	if config.UserFilterAttribute == "" {
		config.UserFilterAttribute = "uid"
	}
	if config.EmailAttribute == "" {
		config.EmailAttribute = "mail"
	}
	if config.FirstNameAttribute == "" {
		config.FirstNameAttribute = "givenName"
	}
	if config.LastNameAttribute == "" {
		config.LastNameAttribute = "sn"
	}
	if config.Timeout <= 0 {
		config.Timeout = 5 * time.Second
	}
	return config
}

type ldapEntry struct {
	dn         string
	attributes map[string][]string
}

func (e *ldapEntry) first(name string) string {
	if e == nil {
		return ""
	}
	for key, values := range e.attributes {
		if strings.EqualFold(key, name) && len(values) > 0 {
			return strings.TrimSpace(values[0])
		}
	}
	return ""
}

func (b LDAPBackend) localUser(ctx context.Context, config LDAPConfig, username string, entry *ldapEntry) (*User, error) {
	user, err := findUserByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	if user == nil && entry != nil {
		email := entry.first(config.EmailAttribute)
		if email != "" {
			if found, err := findUserByEmailAddress(ctx, NormalizeEmail(email)); err != nil {
				return nil, err
			} else if found != nil {
				user = found
			}
		}
	}
	if user == nil {
		if !config.AutoCreateUser {
			return nil, nil
		}
		user = &User{Username: username, IsActive: true}
		if entry != nil {
			user.Email = NormalizeEmail(entry.first(config.EmailAttribute))
			user.FirstName = entry.first(config.FirstNameAttribute)
			user.LastName = entry.first(config.LastNameAttribute)
		}
		user.SetUnusablePassword()
		if err := createUserRecord(ctx, user); err != nil {
			return nil, err
		}
	}
	if !user.IsActive && !config.AllowInactive {
		return nil, nil
	}
	if err := user.UpdateLastLogin(ctx); err != nil {
		return nil, err
	}
	return user, nil
}

// ldapConnection is a minimal BER/LDAP v3 client connection.
type ldapConnection struct {
	conn net.Conn
	next int
}

func dialLDAP(ctx context.Context, config LDAPConfig) (*ldapConnection, error) {
	parsed, err := url.Parse(config.URL)
	if err != nil {
		return nil, fmt.Errorf("auth: invalid LDAP URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	host := parsed.Host
	if host == "" {
		return nil, errors.New("auth: LDAP URL has no host")
	}
	useTLS := scheme == "ldaps"
	if scheme != "ldap" && scheme != "ldaps" {
		return nil, fmt.Errorf("auth: unsupported LDAP URL scheme %q", parsed.Scheme)
	}
	if _, _, err := net.SplitHostPort(host); err != nil {
		if useTLS {
			host = net.JoinHostPort(host, "636")
		} else {
			host = net.JoinHostPort(host, "389")
		}
	}
	dialer := &net.Dialer{Timeout: config.Timeout}
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	applyDeadline := func() {
		if deadline, ok := ctx.Deadline(); ok {
			_ = conn.SetDeadline(deadline)
		} else if config.Timeout > 0 {
			_ = conn.SetDeadline(time.Now().Add(config.Timeout))
		}
	}
	applyDeadline()
	if useTLS {
		tlsConn, err := wrapTLS(ctx, conn, host, config.TLSConfig)
		if err != nil {
			conn.Close()
			return nil, err
		}
		conn = tlsConn
	}
	client := &ldapConnection{conn: conn, next: 1}
	if config.StartTLS && !useTLS {
		if err := client.startTLS(ctx, host, config.TLSConfig); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return client, nil
}

func wrapTLS(ctx context.Context, conn net.Conn, host string, base *tls.Config) (net.Conn, error) {
	var config *tls.Config
	if base != nil {
		config = base.Clone()
	} else {
		config = &tls.Config{}
	}
	if config.ServerName == "" {
		serverName := host
		if parsedHost, _, err := net.SplitHostPort(host); err == nil {
			serverName = parsedHost
		}
		config.ServerName = serverName
	}
	tlsConn := tls.Client(conn, config)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	return tlsConn, nil
}

func (c *ldapConnection) close() {
	if c != nil && c.conn != nil {
		_ = c.conn.Close()
	}
}

func (c *ldapConnection) startTLS(ctx context.Context, host string, tlsConfig *tls.Config) error {
	messageID := c.next
	c.next++
	// ExtendedRequest [APPLICATION 23] requestName StartTLS OID.
	op := berTLV(0x77, berOctet(0x80, "1.3.6.1.4.1.1466.20037"))
	if err := c.send(messageID, op); err != nil {
		return err
	}
	responseID, opTag, content, err := c.readMessage()
	if err != nil {
		return err
	}
	if responseID != messageID || opTag != 0x78 {
		return errors.New("auth: unexpected LDAP StartTLS response")
	}
	if code, err := ldapResultCode(content); err != nil || code != 0 {
		return fmt.Errorf("auth: LDAP StartTLS failed with code %d", code)
	}
	tlsConn, err := wrapTLS(ctx, c.conn, host, tlsConfig)
	if err != nil {
		return err
	}
	c.conn = tlsConn
	return nil
}

func (c *ldapConnection) send(messageID int, protocolOp []byte) error {
	payload := append(berInteger(0x02, int64(messageID)), protocolOp...)
	_, err := c.conn.Write(berTLV(0x30, payload))
	return err
}

func (c *ldapConnection) readMessage() (int, byte, []byte, error) {
	messageID, tag, content, _, err := c.readMessageWithControls()
	return messageID, tag, content, err
}

func (c *ldapConnection) readMessageWithControls() (int, byte, []byte, []byte, error) {
	tag, content, err := readBERTLV(c.conn)
	if err != nil {
		return 0, 0, nil, nil, err
	}
	if tag != 0x30 {
		return 0, 0, nil, nil, errors.New("auth: malformed LDAP message")
	}
	children, err := parseBERTLV(content)
	if err != nil || len(children) < 2 {
		return 0, 0, nil, nil, errors.New("auth: malformed LDAP message")
	}
	if children[0].tag != 0x02 {
		return 0, 0, nil, nil, errors.New("auth: malformed LDAP message id")
	}
	messageID := int(berDecodeInt(children[0].value))
	var controls []byte
	for _, child := range children[2:] {
		if child.tag == 0xa0 {
			controls = child.value
		}
	}
	return messageID, children[1].tag, children[1].value, controls, nil
}

func (c *ldapConnection) bind(name, password string) (bool, error) {
	messageID := c.next
	c.next++
	payload := append(berInteger(0x02, 3), berOctet(0x04, name)...)
	payload = append(payload, berOctet(0x80, password)...)
	if err := c.send(messageID, berTLV(0x60, payload)); err != nil {
		return false, err
	}
	responseID, tag, content, err := c.readMessage()
	if err != nil {
		return false, err
	}
	if responseID != messageID || tag != 0x61 {
		return false, errors.New("auth: unexpected LDAP bind response")
	}
	code, err := ldapResultCode(content)
	if err != nil {
		return false, err
	}
	if code == 0 {
		return true, nil
	}
	if code == 49 {
		return false, nil
	}
	return false, fmt.Errorf("auth: LDAP bind failed with code %d", code)
}

func (c *ldapConnection) search(baseDN, attribute, value string, attributes []string) (*ldapEntry, error) {
	messageID := c.next
	c.next++
	payload := berOctet(0x04, baseDN)
	payload = append(payload, berEnumerated(0x0a, 2)...) // wholeSubtree
	payload = append(payload, berEnumerated(0x0a, 0)...) // never dereference
	payload = append(payload, berInteger(0x02, 2)...)    // size limit
	payload = append(payload, berInteger(0x02, 10)...)   // time limit seconds
	payload = append(payload, berTLV(0x01, []byte{0x00})...)
	filter := berTLV(0xa3, append(berOctet(0x04, attribute), berOctet(0x04, value)...))
	payload = append(payload, filter...)
	attrList := make([]byte, 0)
	for _, name := range attributes {
		attrList = append(attrList, berOctet(0x04, name)...)
	}
	payload = append(payload, berTLV(0x30, attrList)...)
	if err := c.send(messageID, berTLV(0x63, payload)); err != nil {
		return nil, err
	}
	var found *ldapEntry
	for {
		responseID, tag, content, err := c.readMessage()
		if err != nil {
			return nil, err
		}
		if responseID != messageID {
			continue
		}
		switch tag {
		case 0x64: // SearchResultEntry
			entry, err := parseLDAPEntry(content)
			if err != nil {
				return nil, err
			}
			if found == nil {
				found = entry
			}
		case 0x65: // SearchResultDone
			code, err := ldapResultCode(content)
			if err != nil {
				return nil, err
			}
			if code != 0 && code != 32 { // success or noSuchObject
				return nil, fmt.Errorf("auth: LDAP search failed with code %d", code)
			}
			return found, nil
		case 0x73: // SearchResultReference
			continue
		}
	}
}

func ldapBindUser(ctx context.Context, config LDAPConfig, dn, password string) (bool, error) {
	client, err := dialLDAP(ctx, config)
	if err != nil {
		return false, err
	}
	defer client.close()
	return client.bind(dn, password)
}

func ldapSearchUser(ctx context.Context, config LDAPConfig, username string) (*ldapEntry, error) {
	client, err := dialLDAP(ctx, config)
	if err != nil {
		return nil, err
	}
	defer client.close()
	if config.BindDN != "" {
		ok, err := client.bind(config.BindDN, config.BindPassword)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("auth: LDAP service bind failed")
		}
	}
	attributes := []string{
		config.EmailAttribute, config.FirstNameAttribute, config.LastNameAttribute,
		config.UserFilterAttribute, "cn", "displayName",
	}
	if config.PageSize > 0 || config.FollowReferrals {
		entries, err := ldapSearchConnection(ctx, config, client, config.BaseDN, 2,
			equalityFilter(config.UserFilterAttribute, username), attributes, config.PageSize)
		if err != nil {
			return nil, err
		}
		if len(entries) == 0 {
			return nil, nil
		}
		return entries[0], nil
	}
	return client.search(config.BaseDN, config.UserFilterAttribute, username, attributes)
}

func parseLDAPEntry(content []byte) (*ldapEntry, error) {
	children, err := parseBERTLV(content)
	if err != nil || len(children) < 2 || children[0].tag != 0x04 || children[1].tag != 0x30 {
		return nil, errors.New("auth: malformed LDAP search entry")
	}
	entry := &ldapEntry{dn: string(children[0].value), attributes: make(map[string][]string)}
	attributes, err := parseBERTLV(children[1].value)
	if err != nil {
		return nil, err
	}
	for _, attribute := range attributes {
		if attribute.tag != 0x30 {
			continue
		}
		parts, err := parseBERTLV(attribute.value)
		if err != nil || len(parts) < 2 || parts[0].tag != 0x04 || parts[1].tag != 0x31 {
			continue
		}
		values, err := parseBERTLV(parts[1].value)
		if err != nil {
			continue
		}
		list := make([]string, 0, len(values))
		for _, value := range values {
			if value.tag == 0x04 {
				list = append(list, string(value.value))
			}
		}
		entry.attributes[string(parts[0].value)] = list
	}
	return entry, nil
}

// --- minimal BER helpers ---

type berValue struct {
	tag   byte
	value []byte
}

func berLength(n int) []byte {
	if n < 0x80 {
		return []byte{byte(n)}
	}
	var raw [8]byte
	index := len(raw)
	for n > 0 {
		index--
		raw[index] = byte(n & 0xff)
		n >>= 8
	}
	length := append([]byte{byte(0x80 | (len(raw) - index))}, raw[index:]...)
	return length
}

func berTLV(tag byte, content []byte) []byte {
	out := make([]byte, 0, 1+len(berLength(len(content)))+len(content))
	out = append(out, tag)
	out = append(out, berLength(len(content))...)
	out = append(out, content...)
	return out
}

func berInteger(tag byte, value int64) []byte {
	if value == 0 {
		return berTLV(tag, []byte{0})
	}
	var raw [8]byte
	index := len(raw)
	for value > 0 {
		index--
		raw[index] = byte(value & 0xff)
		value >>= 8
	}
	if raw[index]&0x80 != 0 {
		index--
		raw[index] = 0
	}
	return berTLV(tag, raw[index:])
}

func berEnumerated(tag byte, value int) []byte { return berInteger(tag, int64(value)) }

func berOctet(tag byte, value string) []byte { return berTLV(tag, []byte(value)) }

func readBERTLV(r io.Reader) (byte, []byte, error) {
	var tag [1]byte
	if _, err := io.ReadFull(r, tag[:]); err != nil {
		return 0, nil, err
	}
	var first [1]byte
	if _, err := io.ReadFull(r, first[:]); err != nil {
		return 0, nil, err
	}
	length := int(first[0])
	if first[0]&0x80 != 0 {
		count := int(first[0] & 0x7f)
		if count == 0 || count > 8 {
			return 0, nil, errors.New("auth: unsupported BER length")
		}
		raw := make([]byte, count)
		if _, err := io.ReadFull(r, raw); err != nil {
			return 0, nil, err
		}
		length = 0
		for _, b := range raw {
			length = length<<8 | int(b)
		}
	}
	if length < 0 || length > 16<<20 {
		return 0, nil, errors.New("auth: invalid BER length")
	}
	content := make([]byte, length)
	if _, err := io.ReadFull(r, content); err != nil {
		return 0, nil, err
	}
	return tag[0], content, nil
}

func parseBERTLV(content []byte) ([]berValue, error) {
	var out []berValue
	for len(content) > 0 {
		tag := content[0]
		content = content[1:]
		if len(content) == 0 {
			return nil, errors.New("auth: truncated BER value")
		}
		length := int(content[0])
		content = content[1:]
		if length&0x80 != 0 {
			count := length & 0x7f
			if count == 0 || count > 8 || len(content) < count {
				return nil, errors.New("auth: invalid BER length")
			}
			length = 0
			for i := 0; i < count; i++ {
				length = length<<8 | int(content[i])
			}
			content = content[count:]
		}
		if length < 0 || length > len(content) {
			return nil, errors.New("auth: truncated BER value")
		}
		out = append(out, berValue{tag: tag, value: append([]byte(nil), content[:length]...)})
		content = content[length:]
	}
	return out, nil
}

func berDecodeInt(value []byte) int64 {
	var out int64
	for _, b := range value {
		out = out<<8 | int64(b)
	}
	return out
}

func ldapResultCode(content []byte) (int, error) {
	children, err := parseBERTLV(content)
	if err != nil || len(children) == 0 || children[0].tag != 0x0a {
		return 0, errors.New("auth: malformed LDAP result")
	}
	code := berDecodeInt(children[0].value)
	return int(code), nil
}

func escapeLDAPDNValue(value string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`, `,`, `\,`, `+`, `\+`, `"`, `\"`, `<`, `\<`, `>`, `\>`, `;`, `\;`, `=`, `\=`,
	)
	escaped := replacer.Replace(value)
	if strings.HasPrefix(escaped, " ") || strings.HasPrefix(escaped, "#") {
		escaped = `\` + escaped
	}
	if strings.HasSuffix(escaped, " ") {
		escaped = escaped[:len(escaped)-1] + `\ `
	}
	return escaped
}
