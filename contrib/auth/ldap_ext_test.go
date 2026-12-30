package auth

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type extendedLDAPState struct {
	mu         sync.Mutex
	pages      int
	saslBinds  int
	passwords  map[string]string
	portalName string
	portalAddr string
}

func startExtendedLDAP(t *testing.T) (*extendedLDAPState, string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	state := &extendedLDAPState{passwords: map[string]string{}, portalAddr: listener.Addr().String()}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveExtendedLDAP(conn, state)
		}
	}()
	t.Cleanup(func() { listener.Close() })
	return state, listener.Addr().String()
}

func ldapSendResponse(conn net.Conn, messageID int64, opTag byte, body []byte, controls []byte) {
	payload := append(berInteger(0x02, messageID), berTLV(opTag, body)...)
	if len(controls) > 0 {
		payload = append(payload, berTLV(0xa0, controls)...)
	}
	_, _ = conn.Write(berTLV(0x30, payload))
}

func ldapResultBody(code int) []byte {
	body := berEnumerated(0x0a, code)
	body = append(body, berOctet(0x04, "")...)
	body = append(body, berOctet(0x04, "")...)
	return body
}

func ldapEntryBER(dn string, attributes map[string][]string) []byte {
	content := berOctet(0x04, dn)
	var list []byte
	for name, values := range attributes {
		var valueSet []byte
		for _, value := range values {
			valueSet = append(valueSet, berOctet(0x04, value)...)
		}
		list = append(list, berTLV(0x30, append(berOctet(0x04, name), berTLV(0x31, valueSet)...))...)
	}
	return append(content, berTLV(0x30, list)...)
}

func serveExtendedLDAP(conn net.Conn, state *extendedLDAPState) {
	defer conn.Close()
	for {
		tag, content, err := readBERTLV(conn)
		if err != nil || tag != 0x30 {
			return
		}
		children, err := parseBERTLV(content)
		if err != nil || len(children) < 2 {
			return
		}
		messageID := berDecodeInt(children[0].value)
		opTag := children[1].tag
		opContent := children[1].value
		var requestControls []byte
		if len(children) > 2 && children[2].tag == 0xa0 {
			requestControls = children[2].value
		}
		switch opTag {
		case 0x60:
			parts, _ := parseBERTLV(opContent)
			if len(parts) < 3 {
				ldapSendResponse(conn, messageID, 0x61, ldapResultBody(2), nil)
				continue
			}
			auth := parts[2]
			if auth.tag == 0xa3 {
				state.mu.Lock()
				state.saslBinds++
				state.mu.Unlock()
				saslParts, _ := parseBERTLV(auth.value)
				if len(saslParts) < 1 || string(saslParts[0].value) != "PLAIN" {
					ldapSendResponse(conn, messageID, 0x61, ldapResultBody(7), nil)
					continue
				}
				creds := ""
				if len(saslParts) > 1 {
					creds = string(saslParts[1].value)
				}
				fields := strings.Split(creds, "\x00")
				ok := len(fields) >= 3 && fields[len(fields)-2] == "alice" && fields[len(fields)-1] == "secret"
				if ok {
					ldapSendResponse(conn, messageID, 0x61, ldapResultBody(0), nil)
				} else {
					ldapSendResponse(conn, messageID, 0x61, ldapResultBody(49), nil)
				}
				continue
			}
			name := string(parts[1].value)
			password := string(parts[2].value)
			if name == "cn=admin,dc=example,dc=com" && password == "adminpw" {
				ldapSendResponse(conn, messageID, 0x61, ldapResultBody(0), nil)
			} else {
				ldapSendResponse(conn, messageID, 0x61, ldapResultBody(49), nil)
			}
		case 0x63:
			parts, _ := parseBERTLV(opContent)
			baseDN := ""
			if len(parts) > 0 && parts[0].tag == 0x04 {
				baseDN = string(parts[0].value)
			}
			switch baseDN {
			case "":
				entry := ldapEntryBER("", map[string][]string{
					"subschemaSubentry": {"cn=Subschema"},
					"namingContexts":    {"dc=example,dc=com"},
				})
				ldapSendResponse(conn, messageID, 0x64, entry, nil)
				ldapSendResponse(conn, messageID, 0x65, ldapResultBody(0), nil)
			case "cn=Subschema":
				entry := ldapEntryBER("cn=Subschema", map[string][]string{
					"objectClasses":  {"( 2.5.6.6 NAME 'person' SUP top STRUCTURAL MUST ( sn $ cn ) )"},
					"attributeTypes": {"( 2.5.4.3 NAME ( 'cn' 'commonName' ) SUP name )", "( 0.9.2342.19200300.100.1.1 NAME ( 'uid' 'userid' ) EQUALITY caseIgnoreMatch )"},
					"ldapSyntaxes":   {"( 1.3.6.1.4.1.1466.115.121.1.15 DESC 'Directory String' )"},
				})
				ldapSendResponse(conn, messageID, 0x64, entry, nil)
				ldapSendResponse(conn, messageID, 0x65, ldapResultBody(0), nil)
			case "ou=ref,dc=example,dc=com":
				referralURL := "ldap://" + state.portalAddr + "/ou=people,dc=example,dc=com??sub?(uid=alice)"
				ldapSendResponse(conn, messageID, 0x73, berOctet(0x04, referralURL), nil)
				ldapSendResponse(conn, messageID, 0x65, ldapResultBody(0), nil)
			case "ou=people,dc=example,dc=com":
				entry := ldapEntryBER("uid=alice,ou=people,dc=example,dc=com", map[string][]string{
					"uid": {"alice"}, "mail": {"alice@example.com"},
				})
				ldapSendResponse(conn, messageID, 0x64, entry, nil)
				ldapSendResponse(conn, messageID, 0x65, ldapResultBody(0), nil)
			default:
				// Paged results over the directory root.
				state.mu.Lock()
				state.pages++
				state.mu.Unlock()
				cookie, _ := parsePagedControl(requestControls)
				if len(cookie) == 0 {
					entry := ldapEntryBER("uid=alice,dc=example,dc=com", map[string][]string{"uid": {"alice"}})
					ldapSendResponse(conn, messageID, 0x64, entry, nil)
					control := pagedResultsControl(1, []byte("page2"))
					ldapSendResponse(conn, messageID, 0x65, ldapResultBody(0), control)
				} else {
					entry := ldapEntryBER("uid=bob,dc=example,dc=com", map[string][]string{"uid": {"bob"}})
					ldapSendResponse(conn, messageID, 0x64, entry, nil)
					control := pagedResultsControl(1, nil)
					ldapSendResponse(conn, messageID, 0x65, ldapResultBody(0), control)
				}
			}
		case 0x77:
			parts, _ := parseBERTLV(opContent)
			if len(parts) < 2 || string(parts[0].value) != "1.3.6.1.4.1.4203.1.11.1" {
				ldapSendResponse(conn, messageID, 0x78, ldapResultBody(2), nil)
				continue
			}
			// requestValue holds a SEQUENCE (RFC 3062).
			sequence, _ := parseBERTLV(parts[1].value)
			if len(sequence) != 1 || sequence[0].tag != 0x30 {
				ldapSendResponse(conn, messageID, 0x78, ldapResultBody(2), nil)
				continue
			}
			requestParts, _ := parseBERTLV(sequence[0].value)
			user, password := "", ""
			for _, part := range requestParts {
				switch part.tag {
				case 0x80:
					user = string(part.value)
				case 0x82:
					password = string(part.value)
				}
			}
			state.mu.Lock()
			state.passwords[user] = password
			state.mu.Unlock()
			ldapSendResponse(conn, messageID, 0x78, ldapResultBody(0), nil)
		default:
			return
		}
	}
}

func TestLDAPSASLAndPagedSearch(t *testing.T) {
	_, ctx := setup(t)
	state, address := startExtendedLDAP(t)
	backend := NewLDAPBackend(LDAPConfig{
		URL:                 "ldap://" + address,
		BaseDN:              "dc=example,dc=com",
		UserFilterAttribute: "uid",
		SASLMechanism:       "PLAIN",
		AutoCreateUser:      true,
		PageSize:            1,
	})
	// The extended server only returns alice during search; verify SASL wire bind
	// through the direct bind path.
	backend.Config.UserDNFormat = "uid=%s,ou=people,dc=example,dc=com"
	user, err := backend.Authenticate(ctx, Credentials{Username: "alice", Password: "secret"})
	if err != nil || user == nil || user.Username != "alice" {
		t.Fatalf("SASL login = %+v, %v", user, err)
	}
	if bad, err := backend.Authenticate(ctx, Credentials{Username: "alice", Password: "wrong"}); err != nil || bad != nil {
		t.Fatalf("wrong SASL password = %+v, %v", bad, err)
	}
	state.mu.Lock()
	saslBinds := state.saslBinds
	state.mu.Unlock()
	if saslBinds < 2 {
		t.Fatalf("SASL binds = %d, want at least 2", saslBinds)
	}

	entries, err := LDAPSearch(ctx, LDAPConfig{URL: "ldap://" + address, PageSize: 1}, "dc=example,dc=com", 2, "(objectClass=*)", []string{"uid"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].First("uid") != "alice" || entries[1].First("uid") != "bob" {
		t.Fatalf("paged entries = %+v", entries)
	}
	state.mu.Lock()
	pages := state.pages
	state.mu.Unlock()
	if pages != 2 {
		t.Fatalf("paged requests = %d, want 2", pages)
	}

	followed, err := LDAPSearch(ctx, LDAPConfig{URL: "ldap://" + address, FollowReferrals: true}, "ou=ref,dc=example,dc=com", 2, "(uid=alice)", []string{"uid", "mail"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(followed) != 1 || followed[0].First("uid") != "alice" {
		t.Fatalf("followed referral entries = %+v", followed)
	}
	notFollowed, err := LDAPSearch(ctx, LDAPConfig{URL: "ldap://" + address}, "ou=ref,dc=example,dc=com", 2, "(uid=alice)", []string{"uid"}, 0)
	if err != nil || len(notFollowed) != 0 {
		t.Fatalf("unfollowed referral = %+v, %v", notFollowed, err)
	}
	// Filter builders.
	if _, err := encodeLDAPFilter(`(&(uid=alice)(|(cn=Alice*)(mail=a@example.com)))`); err != nil {
		t.Fatalf("complex filter: %v", err)
	}
	if _, err := encodeLDAPFilter(`(uid=alice`); err == nil {
		t.Fatal("unterminated filter accepted")
	}
}

func TestLDAPPasswordModifyAndSchema(t *testing.T) {
	state, address := startExtendedLDAP(t)
	ctx := context.Background()
	config := LDAPConfig{
		URL:          "ldap://" + address,
		BindDN:       "cn=admin,dc=example,dc=com",
		BindPassword: "adminpw",
	}
	if err := LDAPPasswordModify(ctx, config, "uid=alice,dc=example,dc=com", "oldpw", "newpw"); err != nil {
		t.Fatal(err)
	}
	state.mu.Lock()
	stored := state.passwords["uid=alice,dc=example,dc=com"]
	state.mu.Unlock()
	if stored != "newpw" {
		t.Fatalf("stored password = %q", stored)
	}
	schema, err := FetchLDAPSchema(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	if schema.SubschemaDN != "cn=Subschema" || len(schema.ObjectClasses) != 1 || len(schema.AttributeTypes) != 2 || len(schema.LDAPSyntaxes) != 1 {
		t.Fatalf("schema = %+v", schema)
	}
	if class, ok := schema.LDAPObjectClassDefinition("person"); !ok || class.OID != "2.5.6.6" {
		t.Fatalf("object class lookup = %+v, %v", class, ok)
	}
	if attribute, ok := schema.LDAPAttribute("userid"); !ok || len(attribute.Names) != 2 {
		t.Fatalf("attribute lookup = %+v, %v", attribute, ok)
	}
}

var _ = binary.BigEndian
var _ = fmt.Sprint
var _ = time.Second
