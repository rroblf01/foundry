// Package passkeys lets users sign in with WebAuthn passkeys instead of a
// password, using only the standard library.
//
//	foundry.Include("passkeys/", passkeys.URLs())
//
// "migrate" creates its tables. Signed-in users manage their passkeys at
// /passkeys/ and sign in at /passkeys/login/; to offer it on a login page of
// your own, add
//
//	<button data-passkey="login" data-csrf="{{ csrf_token }}">Sign in with a passkey</button>
//	<script src="/passkeys/passkeys.js"></script>
//
// It needs the session, CSRF and authentication middleware, and browsers only
// offer passkeys over HTTPS or on localhost.
package passkeys

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

//go:embed passkeys.js
var script []byte

// maxPasskeys bounds how many a user may register.
const maxPasskeys = 20

// Config adjusts the relying party. The zero value derives it from the request,
// whose host Settings.AllowedHosts restricts.
type Config struct {
	// RPName is shown by the browser; the host name by default.
	RPName string
	// RPID is the domain passkeys are bound to, such as "example.com" to share
	// them with its subdomains. The host name of the request by default.
	RPID string
	// Origins are the pages allowed to use them. By default the https origin of
	// the request, and the http one on localhost.
	Origins []string
}

// URLs returns the routes with the default configuration.
func URLs() *web.Router { return Config{}.URLs() }

// URLs returns the management and login pages and the endpoints they call.
func (c Config) URLs() *web.Router {
	return web.Patterns(
		web.Path("", auth.LoginRequired(c.manage), "passkeys"),
		web.Path("login/", c.loginPage, "passkey-login"),
		web.Path("passkeys.js", serveScript, "passkeys-js"),
		web.Path("login/options/", post(c.loginOptions), "passkey-login-options"),
		web.Path("login/verify/", post(c.loginVerify), "passkey-login-verify"),
		web.Path("register/options/", post(signedIn(c.registerOptions)), "passkey-register-options"),
		web.Path("register/verify/", post(signedIn(c.registerVerify)), "passkey-register-verify"),
		web.Path("<int:id>/delete/", post(auth.LoginRequired(c.delete)), "passkey-delete"),
	)
}

func (c Config) relyingParty(r *web.Request) relyingParty {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	rp := relyingParty{id: c.RPID, origins: c.Origins}
	if rp.id == "" {
		rp.id = strings.ToLower(host)
	}
	if len(rp.origins) == 0 {
		rp.origins = []string{"https://" + r.Host}
		if host == "localhost" || strings.HasSuffix(host, ".localhost") {
			rp.origins = append(rp.origins, "http://"+r.Host)
		}
	}
	return rp
}

func post(next web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		next(w, r)
	}
}

// signedIn answers 403 as JSON, where a redirect would confuse the script.
func signedIn(next web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if _, ok := auth.CurrentUser(r); !ok {
			fail(w, http.StatusForbidden, "Sign in first.")
			return
		}
		next(w, r)
	}
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"error": message})
}

func serveScript(w http.ResponseWriter, _ *web.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(script)
}

// userHandle identifies a user to the authenticator without naming them.
func userHandle(user *auth.User) []byte {
	return sign("handle", []byte(strconv.FormatInt(user.ID, 10)+"."+strconv.FormatInt(user.DateJoined.Unix(), 10)))
}

func keysOf(ctx context.Context, user *auth.User) ([]Passkey, error) {
	return orm.Objects[Passkey]().Filter("UserID", user.ID, "Joined", user.DateJoined.Unix()).OrderBy("ID").All(ctx)
}

func credentialHash(id []byte) string {
	sum := sha256.Sum256(id)
	return hex.EncodeToString(sum[:])
}

func (c Config) registerOptions(w http.ResponseWriter, r *web.Request) {
	user, _ := auth.CurrentUser(r)
	var input struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		fail(w, http.StatusBadRequest, "Malformed request.")
		return
	}
	// A stolen session must not be enough to add a permanent way in.
	if user.HasUsablePassword() {
		ok, limited := auth.ConfirmPassword(r.Request, user, input.Password)
		if limited {
			fail(w, http.StatusTooManyRequests, "Too many attempts. Try again later.")
			return
		}
		if !ok {
			fail(w, http.StatusForbidden, "The password is not correct.")
			return
		}
	}
	keys, err := keysOf(r.Context(), user)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	if len(keys) >= maxPasskeys {
		fail(w, http.StatusConflict, "You already have as many passkeys as allowed.")
		return
	}
	// Only this view, after the password, hands out registration challenges.
	rp := c.relyingParty(r)
	name := c.RPName
	if name == "" {
		name = rp.id
	}
	exclude := []map[string]string{}
	for _, key := range keys {
		exclude = append(exclude, map[string]string{"type": "public-key", "id": key.CredentialID})
	}
	parameters := []map[string]any{}
	for _, algorithm := range []int{algES256, algEdDSA, algRS256} {
		parameters = append(parameters, map[string]any{"type": "public-key", "alg": algorithm})
	}
	reply(w, http.StatusOK, map[string]any{
		"challenge": newChallenge("register", user.ID, time.Now()),
		"rp":        map[string]string{"id": rp.id, "name": name},
		"user": map[string]string{
			"id":   encoding.EncodeToString(userHandle(user)),
			"name": user.Username, "displayName": user.Username,
		},
		"pubKeyCredParams":   parameters,
		"excludeCredentials": exclude,
		"authenticatorSelection": map[string]any{
			"residentKey": "required", "requireResidentKey": true, "userVerification": "required",
		},
		"attestation": "none",
		"timeout":     challengeLife.Milliseconds(),
	})
}

// decodeFields reads base64url fields of a response.
func decodeFields(fields ...string) ([][]byte, bool) {
	out := make([][]byte, len(fields))
	for i, field := range fields {
		data, err := encoding.DecodeString(strings.TrimRight(field, "="))
		if err != nil || len(data) == 0 {
			return nil, false
		}
		out[i] = data
	}
	return out, true
}

func (c Config) registerVerify(w http.ResponseWriter, r *web.Request) {
	user, _ := auth.CurrentUser(r)
	var input struct {
		Name              string `json:"name"`
		ClientDataJSON    string `json:"clientDataJSON"`
		AttestationObject string `json:"attestationObject"`
	}
	err := json.NewDecoder(r.Body).Decode(&input)
	data, ok := decodeFields(input.ClientDataJSON, input.AttestationObject)
	if err != nil || !ok {
		fail(w, http.StatusBadRequest, "Malformed request.")
		return
	}
	rp := c.relyingParty(r)
	created, challenge, err := rp.registration(data[0], data[1])
	if err == nil {
		err = useChallenge(r.Context(), challenge, "register", user.ID, time.Now())
	}
	if err != nil {
		rejectOrFail(w, r, err)
		return
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = "Passkey " + time.Now().Format("2006-01-02")
	}
	if runes := []rune(name); len(runes) > 100 {
		name = string(runes[:100])
	}
	key := Passkey{
		UserID: user.ID, Joined: user.DateJoined.Unix(),
		CredentialHash: credentialHash(created.id), CredentialID: encoding.EncodeToString(created.id),
		PublicKey: encoding.EncodeToString(created.publicKey), Algorithm: created.algorithm,
		SignCount: int64(created.signCount), UserHandle: encoding.EncodeToString(userHandle(user)),
		RPID: rp.id, Name: name,
	}
	exists, err := orm.Objects[Passkey]().Filter("CredentialHash", key.CredentialHash).Exists(r.Context())
	if err == nil && exists {
		fail(w, http.StatusConflict, "This passkey is already registered.")
		return
	}
	if err == nil {
		err = orm.Create(r.Context(), &key)
	}
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"id": key.ID, "name": key.Name})
}

func rejectOrFail(w http.ResponseWriter, r *web.Request, err error) {
	if errors.Is(err, ErrVerification) {
		// The reason helps whoever configures the site, not the visitor.
		slog.Warn("passkey rejected", "path", r.URL.Path, "error", err)
		fail(w, http.StatusForbidden, "The passkey could not be verified.")
		return
	}
	web.ServerError(w, r, err)
}

func (c Config) loginOptions(w http.ResponseWriter, r *web.Request) {
	// No list of credentials: the authenticator offers the ones it holds, and
	// nothing tells which users exist.
	reply(w, http.StatusOK, map[string]any{
		"challenge":        newChallenge("login", 0, time.Now()),
		"rpId":             c.relyingParty(r).id,
		"userVerification": "required",
		"timeout":          challengeLife.Milliseconds(),
	})
}

func (c Config) loginVerify(w http.ResponseWriter, r *web.Request) {
	var input struct {
		ID                string `json:"id"`
		ClientDataJSON    string `json:"clientDataJSON"`
		AuthenticatorData string `json:"authenticatorData"`
		Signature         string `json:"signature"`
		UserHandle        string `json:"userHandle"`
		Next              string `json:"next"`
	}
	err := json.NewDecoder(r.Body).Decode(&input)
	data, ok := decodeFields(input.ID, input.ClientDataJSON, input.AuthenticatorData, input.Signature)
	if err != nil || !ok {
		fail(w, http.StatusBadRequest, "Malformed request.")
		return
	}
	user, err := c.authenticate(r, data[0], data[1], data[2], data[3], input.UserHandle)
	if err != nil {
		rejectOrFail(w, r, err)
		return
	}
	if err := auth.Login(w, r, user); err != nil {
		web.ServerError(w, r, err)
		return
	}
	reply(w, http.StatusOK, map[string]string{"redirect": redirectTarget(input.Next)})
}

func (c Config) authenticate(r *web.Request, id, clientData, authData, signature []byte, handle string) (*auth.User, error) {
	ctx := r.Context()
	key, err := orm.Objects[Passkey]().Filter("CredentialHash", credentialHash(id)).First(ctx)
	if errors.Is(err, errs.ErrDoesNotExist) {
		return nil, rejected("unknown credential")
	}
	if err != nil {
		return nil, err
	}
	if handle != "" && strings.TrimRight(handle, "=") != key.UserHandle {
		return nil, rejected("the passkey belongs to another user")
	}
	rp := c.relyingParty(r)
	if key.RPID != rp.id {
		return nil, rejected("registered for %q", key.RPID)
	}
	public, err := encoding.DecodeString(key.PublicKey)
	if err != nil {
		return nil, err
	}
	count, challenge, err := rp.assertion(credential{publicKey: public, algorithm: key.Algorithm, signCount: uint32(key.SignCount)}, clientData, authData, signature)
	if err != nil {
		return nil, err
	}
	if err := useChallenge(ctx, challenge, "login", 0, time.Now()); err != nil {
		return nil, err
	}
	user, err := auth.LoadUser(ctx, auth.DefaultBackendName(), key.UserID)
	if err != nil {
		return nil, err
	}
	if user == nil || !user.IsActive || user.DateJoined.Unix() != key.Joined {
		return nil, rejected("the user cannot sign in")
	}
	if _, err := orm.Objects[Passkey]().Filter("ID", key.ID).Update(ctx, "SignCount", int64(count), "LastUsed", time.Now().UTC()); err != nil {
		return nil, err
	}
	return user, nil
}

// redirectTarget keeps next only when it is a path of this site.
func redirectTarget(next string) string {
	if strings.HasPrefix(next, "/") && !strings.HasPrefix(next, "//") && !slices.ContainsFunc([]rune(next), func(r rune) bool {
		return r < 0x20 || r == 0x7f || r == '\\'
	}) {
		return next
	}
	return auth.LoginRedirectURL
}

func (c Config) loginPage(w http.ResponseWriter, r *web.Request) {
	render(w, r, "Sign in with a passkey", map[string]any{
		"Login": true, "Next": redirectTarget(r.URL.Query().Get("next")),
		"Script": "../passkeys.js",
	})
}

func (c Config) manage(w http.ResponseWriter, r *web.Request) {
	user, _ := auth.CurrentUser(r)
	keys, err := keysOf(r.Context(), user)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	rows := make([]keyRow, len(keys))
	for i, key := range keys {
		rows[i] = keyRow{ID: key.ID, Name: key.Name, Created: key.Created.Format("2006-01-02"), Used: "—"}
		if key.LastUsed != nil {
			rows[i].Used = key.LastUsed.Format("2006-01-02")
		}
	}
	render(w, r, "Passkeys", map[string]any{
		"Keys": rows, "NeedsPassword": user.HasUsablePassword(), "Script": "passkeys.js",
	})
}

func (c Config) delete(w http.ResponseWriter, r *web.Request) {
	user, _ := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.Params["id"], 10, 64)
	if err != nil {
		web.NotFound(w, r)
		return
	}
	count, err := orm.Objects[Passkey]().Filter("ID", id, "UserID", user.ID).Delete(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	if count == 0 {
		web.NotFound(w, r)
		return
	}
	http.Redirect(w, r.Request, "../../", http.StatusFound)
}
