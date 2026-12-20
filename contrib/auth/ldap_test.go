package auth

import (
	"net"
	"strings"
	"testing"
)

type fakeLDAPServer struct {
	address string
	closed  chan struct{}
}

func startFakeLDAP(t *testing.T) *fakeLDAPServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &fakeLDAPServer{address: listener.Addr().String(), closed: make(chan struct{})}
	go func() {
		defer close(server.closed)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveFakeLDAPConn(conn)
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		<-server.closed
	})
	return server
}

func serveFakeLDAPConn(conn net.Conn) {
	defer conn.Close()
	for {
		tag, content, err := readBERTLV(conn)
		if err != nil || tag != 0x30 {
			return
		}
		children, err := parseBERTLV(content)
		if err != nil || len(children) < 2 || children[0].tag != 0x02 {
			return
		}
		messageID := berDecodeInt(children[0].value)
		opTag := children[1].tag
		opContent := children[1].value
		switch opTag {
		case 0x60: // BindRequest
			parts, _ := parseBERTLV(opContent)
			if len(parts) < 3 {
				return
			}
			name := string(parts[1].value)
			password := string(parts[2].value)
			code := int64(49)
			if name == "cn=admin,dc=example,dc=com" && password == "adminpw" {
				code = 0
			}
			if (name == "uid=alice,ou=people,dc=example,dc=com" || name == "uid=bob,ou=people,dc=example,dc=com") && password == "secret" {
				code = 0
			}
			body := append(berEnumerated(0x0a, int(code)), berOctet(0x04, "")...)
			body = append(body, berOctet(0x04, "")...)
			response := berTLV(0x30, append(berInteger(0x02, messageID), berTLV(0x61, body)...))
			_, _ = conn.Write(response)
		case 0x63: // SearchRequest
			dn := "uid=alice,ou=people,dc=example,dc=com"
			attributes := map[string][]string{
				"uid": {"alice"}, "mail": {"alice@example.com"},
				"givenName": {"Alice"}, "sn": {"Smith"}, "cn": {"Alice Smith"},
			}
			entryContent := berOctet(0x04, dn)
			var attrList []byte
			for name, values := range attributes {
				var valueSet []byte
				for _, value := range values {
					valueSet = append(valueSet, berOctet(0x04, value)...)
				}
				attrList = append(attrList, berTLV(0x30, append(berOctet(0x04, name), berTLV(0x31, valueSet)...))...)
			}
			entryContent = append(entryContent, berTLV(0x30, attrList)...)
			entry := berTLV(0x30, append(berInteger(0x02, messageID), berTLV(0x64, entryContent)...))
			_, _ = conn.Write(entry)
			doneBody := append(berEnumerated(0x0a, 0), berOctet(0x04, "")...)
			doneBody = append(doneBody, berOctet(0x04, "")...)
			done := berTLV(0x30, append(berInteger(0x02, messageID), berTLV(0x65, doneBody)...))
			_, _ = conn.Write(done)
		default:
			return
		}
	}
}

func TestLDAPBackendSearchAndBind(t *testing.T) {
	_, ctx := setup(t)
	server := startFakeLDAP(t)
	backend := NewLDAPBackend(LDAPConfig{
		URL:                 "ldap://" + server.address,
		BaseDN:              "dc=example,dc=com",
		BindDN:              "cn=admin,dc=example,dc=com",
		BindPassword:        "adminpw",
		UserFilterAttribute: "uid",
		AutoCreateUser:      true,
	})
	user, err := backend.Authenticate(ctx, Credentials{Username: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if user == nil || user.Username != "alice" || user.Email != "alice@example.com" ||
		user.FirstName != "Alice" || user.LastName != "Smith" || user.HasUsablePassword() {
		t.Fatalf("LDAP user = %+v", user)
	}
	if user.LastLogin == nil {
		t.Fatal("LDAP login did not update LastLogin")
	}
	if bad, err := backend.Authenticate(ctx, Credentials{Username: "alice", Password: "wrong"}); err != nil || bad != nil {
		t.Fatalf("wrong LDAP password = %+v, %v", bad, err)
	}
	if empty, err := backend.Authenticate(ctx, Credentials{Username: "alice", Password: ""}); err != nil || empty != nil {
		t.Fatalf("empty LDAP password = %+v, %v", empty, err)
	}
	// Existing inactive users are rejected unless AllowInactive is set.
	user.IsActive = false
	if err := saveUserRecord(ctx, user); err != nil {
		t.Fatal(err)
	}
	if inactive, err := backend.Authenticate(ctx, Credentials{Username: "alice", Password: "secret"}); err != nil || inactive != nil {
		t.Fatalf("inactive LDAP user = %+v, %v", inactive, err)
	}
	backend.Config.AllowInactive = true
	if inactive, err := backend.Authenticate(ctx, Credentials{Username: "alice", Password: "secret"}); err != nil || inactive == nil {
		t.Fatalf("allowed inactive LDAP user = %+v, %v", inactive, err)
	}
	if loaded, err := backend.GetUser(ctx, user.ID); err != nil || loaded == nil {
		t.Fatalf("GetUser = %+v, %v", loaded, err)
	}
}

func TestLDAPBackendDirectDN(t *testing.T) {
	_, ctx := setup(t)
	server := startFakeLDAP(t)
	backend := NewLDAPBackend(LDAPConfig{
		URL:            "ldap://" + server.address,
		UserDNFormat:   "uid=%s,ou=people,dc=example,dc=com",
		AutoCreateUser: true,
	})
	user, err := backend.Authenticate(ctx, Credentials{Username: "bob", Password: "secret"})
	if err != nil || user == nil || user.Username != "bob" {
		t.Fatalf("direct bind user = %+v, %v", user, err)
	}
	backend.Config.AutoCreateUser = false
	if missing, err := backend.Authenticate(ctx, Credentials{Username: "carol", Password: "secret"}); err != nil || missing != nil {
		// The fake server only knows alice and bob, so carol fails at bind.
		t.Fatalf("unknown direct bind = %+v, %v", missing, err)
	}
	// Escaping of special characters in the DN value.
	if got := escapeLDAPDNValue(`a,b+c=d`); !strings.Contains(got, `\,`) || !strings.Contains(got, `\+`) || !strings.Contains(got, `\=`) {
		t.Fatalf("DN escape = %q", got)
	}
	if _, err := (&LDAPBackend{}).Authenticate(ctx, Credentials{Username: "a", Password: "b"}); err == nil {
		t.Fatal("LDAP backend without URL accepted")
	}
	if backend.BackendName() != "foundry.auth.LDAPBackend" {
		t.Fatalf("backend name = %q", backend.BackendName())
	}
	RegisterLDAPBackend("tests.ldap", LDAPConfig{URL: "ldap://" + server.address})
	t.Cleanup(func() { UnregisterBackend("tests.ldap") })
	if _, ok := BackendByName("tests.ldap"); !ok {
		t.Fatal("registered LDAP backend not found")
	}
}
