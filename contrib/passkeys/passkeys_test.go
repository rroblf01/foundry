//go:build !production

package passkeys_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/contrib/passkeys"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

var b64 = base64.RawURLEncoding

// cbor encodes the few types a test authenticator sends.
func cbor(value any) []byte {
	head := func(major byte, n uint64) []byte {
		switch {
		case n < 24:
			return []byte{major<<5 | byte(n)}
		case n < 256:
			return []byte{major<<5 | 24, byte(n)}
		}
		return binary.BigEndian.AppendUint16([]byte{major<<5 | 25}, uint16(n))
	}
	switch typed := value.(type) {
	case int:
		if typed < 0 {
			return head(1, uint64(-1-typed))
		}
		return head(0, uint64(typed))
	case []byte:
		return append(head(2, uint64(len(typed))), typed...)
	case string:
		return append(head(3, uint64(len(typed))), typed...)
	case [][2]any:
		out := head(5, uint64(len(typed)))
		for _, pair := range typed {
			out = append(append(out, cbor(pair[0])...), cbor(pair[1])...)
		}
		return out
	}
	panic("unsupported")
}

// authenticator is a software passkey.
type authenticator struct {
	id     []byte
	signer crypto.Signer
	cose   []byte
	handle string
	count  uint32

	// What the browser reports; tests change these to attack.
	origin, rpID string
	flags        byte
}

func newAuthenticator(t *testing.T, origin, rpID, kind string) *authenticator {
	t.Helper()
	a := &authenticator{id: make([]byte, 32), origin: origin, rpID: rpID, flags: 1 | 4}
	_, _ = rand.Read(a.id)
	switch kind {
	case "es256":
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		point, err := key.PublicKey.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		a.signer = key
		a.cose = cbor([][2]any{{1, 2}, {3, -7}, {-1, 1}, {-2, point[1:33]}, {-3, point[33:]}})
	case "ed25519":
		public, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		a.signer = private
		a.cose = cbor([][2]any{{1, 1}, {3, -8}, {-1, 6}, {-2, []byte(public)}})
	case "rs256":
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		a.signer = key
		a.cose = cbor([][2]any{{1, 3}, {3, -257}, {-1, key.N.Bytes()}, {-2, []byte{1, 0, 1}}})
	}
	return a
}

func (a *authenticator) clientData(kind, challenge string) []byte {
	data, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": a.origin})
	return data
}

func (a *authenticator) data(attested bool) []byte {
	hash := sha256.Sum256([]byte(a.rpID))
	flags := a.flags
	if attested {
		flags |= 64
	}
	out := append(hash[:], flags)
	out = binary.BigEndian.AppendUint32(out, a.count)
	if attested {
		out = append(out, make([]byte, 16)...)
		out = binary.BigEndian.AppendUint16(out, uint16(len(a.id)))
		out = append(append(out, a.id...), a.cose...)
	}
	return out
}

func (a *authenticator) create(challenge, name string) map[string]string {
	object := cbor([][2]any{{"fmt", "none"}, {"attStmt", [][2]any{}}, {"authData", a.data(true)}})
	return map[string]string{
		"name":              name,
		"clientDataJSON":    b64.EncodeToString(a.clientData("webauthn.create", challenge)),
		"attestationObject": b64.EncodeToString(object),
	}
}

func (a *authenticator) get(t *testing.T, challenge string) map[string]string {
	t.Helper()
	clientData, authData := a.clientData("webauthn.get", challenge), a.data(false)
	hash := sha256.Sum256(clientData)
	signed := append(bytes.Clone(authData), hash[:]...)
	digest := sha256.Sum256(signed)
	var signature []byte
	var err error
	if _, ok := a.signer.(ed25519.PrivateKey); ok {
		signature, err = a.signer.Sign(rand.Reader, signed, crypto.Hash(0))
	} else {
		signature, err = a.signer.Sign(rand.Reader, digest[:], crypto.SHA256)
	}
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"id":                b64.EncodeToString(a.id),
		"clientDataJSON":    b64.EncodeToString(clientData),
		"authenticatorData": b64.EncodeToString(authData),
		"signature":         b64.EncodeToString(signature),
		"userHandle":        a.handle,
		"next":              "/private/",
	}
}

type browser struct {
	t      *testing.T
	client *http.Client
	base   string
}

var tokenPattern = regexp.MustCompile(`data-csrf="([^"]+)"`)

func (b browser) get(path string) (int, string) {
	b.t.Helper()
	response, err := b.client.Get(b.base + path)
	if err != nil {
		b.t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

// token reads the CSRF token of the login page.
func (b browser) token() string {
	b.t.Helper()
	_, body := b.get("/passkeys/login/")
	found := tokenPattern.FindStringSubmatch(body)
	if found == nil {
		b.t.Fatalf("no token in %s", body)
	}
	return found[1]
}

func (b browser) post(path string, input any) (int, map[string]any) {
	b.t.Helper()
	data, _ := json.Marshal(input)
	request, _ := http.NewRequest(http.MethodPost, b.base+path, bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-CSRFToken", b.token())
	response, err := b.client.Do(request)
	if err != nil {
		b.t.Fatal(err)
	}
	defer response.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(response.Body).Decode(&out)
	return response.StatusCode, out
}

func (b browser) challenge(path string, input any) string {
	b.t.Helper()
	status, options := b.post(path, input)
	challenge, _ := options["challenge"].(string)
	if status != http.StatusOK || challenge == "" {
		b.t.Fatalf("%s = %d %v", path, status, options)
	}
	return challenge
}

func TestPasskeys(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "passkeys.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	if err := auth.Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	createTables(t, ctx, connection)

	const password = "correct-horse-battery"
	ada, err := auth.CreateUser(ctx, "ada", "ada@example.com", password)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewUnstartedServer(nil)
	// "localhost" is the one name browsers allow passkeys on without TLS.
	base := "http://localhost:" + server.Listener.Addr().String()[strings.LastIndex(server.Listener.Addr().String(), ":")+1:]
	handler, err := foundry.NewHandler(foundry.Settings{
		Debug: true, SecretKey: strings.Repeat("s", 40),
		Databases: map[string]foundry.Database{"default": {Engine: foundry.EngineSQLite, Path: ":memory:"}},
		Middleware: []foundry.Middleware{
			middleware.Session{Manager: sessions.NewCookieManager(strings.Repeat("s", 40))},
			middleware.CSRF{}, middleware.Authentication{},
		},
		RootHandler: foundry.Patterns(
			foundry.Include("passkeys/", passkeys.URLs()),
			foundry.Path("private/", auth.LoginRequired(func(w http.ResponseWriter, r *web.Request) {
				user, _ := auth.CurrentUser(r)
				_, _ = io.WriteString(w, "hello "+user.Username)
			}), "private"),
			foundry.Path("accounts/login/", auth.LoginView, "login"),
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = handler
	server.Start()
	t.Cleanup(server.Close)
	visit := func() browser {
		jar, _ := cookiejar.New(nil)
		return browser{t: t, base: base, client: &http.Client{Jar: jar}}
	}

	// Ada signs in with her password to register passkeys.
	owner := visit()
	_, page := owner.get("/accounts/login/")
	csrf := regexp.MustCompile(`name="csrfmiddlewaretoken" value="([^"]+)"`).FindStringSubmatch(page)
	response, err := owner.client.PostForm(base+"/accounts/login/", url.Values{
		"csrfmiddlewaretoken": {csrf[1]}, "username": {"ada"}, "password": {password}, "next": {"/private/"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()

	// A session alone cannot add a passkey.
	if status, _ := owner.post("/passkeys/register/options/", map[string]string{"password": "wrong"}); status != http.StatusForbidden {
		t.Fatalf("wrong password = %d", status)
	}
	if status, _ := visit().post("/passkeys/register/options/", map[string]string{"password": password}); status != http.StatusForbidden {
		t.Fatalf("anonymous registration = %d", status)
	}

	register := func(a *authenticator) (int, map[string]any) {
		challenge := owner.challenge("/passkeys/register/options/", map[string]string{"password": password})
		return owner.post("/passkeys/register/verify/", a.create(challenge, "key <b>"))
	}
	var keys []*authenticator
	for _, kind := range []string{"es256", "ed25519", "rs256"} {
		a := newAuthenticator(t, base, "localhost", kind)
		if status, out := register(a); status != http.StatusOK {
			t.Fatalf("register %s = %d %v", kind, status, out)
		}
		keys = append(keys, a)
	}
	if status, _ := register(keys[0]); status != http.StatusConflict {
		t.Fatalf("registering twice = %d", status)
	}
	for name, change := range map[string]func(*authenticator){
		"another origin":    func(a *authenticator) { a.origin = "https://evil.example" },
		"another site":      func(a *authenticator) { a.rpID = "evil.example" },
		"user not verified": func(a *authenticator) { a.flags = 1 },
	} {
		a := newAuthenticator(t, base, "localhost", "es256")
		change(a)
		if status, _ := register(a); status != http.StatusForbidden {
			t.Errorf("register from %s = %d", name, status)
		}
	}
	if _, body := owner.get("/passkeys/"); !strings.Contains(body, "key &lt;b&gt;") || strings.Count(body, "/delete/") != 3 {
		t.Fatalf("management page = %s", body)
	}

	login := func(who browser, a *authenticator, challenge string) (int, map[string]any) {
		if challenge == "" {
			challenge = who.challenge("/passkeys/login/options/", nil)
		}
		return who.post("/passkeys/login/verify/", a.get(t, challenge))
	}
	for _, a := range keys {
		who := visit()
		status, out := login(who, a, "")
		if status != http.StatusOK || out["redirect"] != "/private/" {
			t.Fatalf("login = %d %v", status, out)
		}
		if _, body := who.get("/private/"); body != "hello ada" {
			t.Fatalf("private = %q", body)
		}
	}

	// A response cannot be replayed.
	key := keys[0]
	challenge := visit().challenge("/passkeys/login/options/", nil)
	if status, _ := login(visit(), key, challenge); status != http.StatusOK {
		t.Fatalf("first use = %d", status)
	}
	if status, _ := login(visit(), key, challenge); status != http.StatusForbidden {
		t.Fatalf("replay = %d", status)
	}
	// Challenges are bound to their purpose.
	registration := owner.challenge("/passkeys/register/options/", map[string]string{"password": password})
	if status, _ := login(visit(), key, registration); status != http.StatusForbidden {
		t.Fatalf("login with a registration challenge = %d", status)
	}
	if status, _ := login(visit(), key, b64.EncodeToString(make([]byte, 56))); status != http.StatusForbidden {
		t.Fatalf("forged challenge = %d", status)
	}
	// A counter that goes back reveals a copy.
	key.count = 5
	if status, _ := login(visit(), key, ""); status != http.StatusOK {
		t.Fatalf("counter 5 = %d", status)
	}
	key.count = 5
	if status, _ := login(visit(), key, ""); status != http.StatusForbidden {
		t.Fatalf("repeated counter = %d", status)
	}
	// Someone else's key with a known credential id does not work.
	impostor := newAuthenticator(t, base, "localhost", "es256")
	impostor.id = key.id
	if status, _ := login(visit(), impostor, ""); status != http.StatusForbidden {
		t.Fatalf("impostor = %d", status)
	}

	// Deactivated users cannot sign in.
	if _, err := orm.Objects[auth.User]().Filter("ID", ada.ID).Update(ctx, "IsActive", false); err != nil {
		t.Fatal(err)
	}
	if status, _ := login(visit(), keys[1], ""); status != http.StatusForbidden {
		t.Fatalf("inactive user = %d", status)
	}
}

func createTables(t *testing.T, ctx context.Context, connection *sqlite.DB) {
	t.Helper()
	schema, err := orm.SchemaFor[passkeys.Passkey]()
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.CreateModelTables(ctx, connection, schema); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, "CREATE TABLE foundry_passkey_challenge (id INTEGER PRIMARY KEY, challenge TEXT NOT NULL UNIQUE, expires INTEGER NOT NULL)"); err != nil {
		t.Fatal(err)
	}
}
