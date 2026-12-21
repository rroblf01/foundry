package scaffold

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/api"
)

type securityClient struct {
	jar    http.CookieJar
	client *http.Client
}

func newSecurityClient(t *testing.T) *securityClient {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &securityClient{jar: jar, client: &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Timeout: 10 * time.Second,
	}}
}

func (c *securityClient) request(t *testing.T, method, target, contentType string, body []byte) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(method, target, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := c.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(data)
}

func (c *securityClient) form(t *testing.T, method, target string, values url.Values) (*http.Response, string) {
	t.Helper()
	return c.request(t, method, target, "application/x-www-form-urlencoded", []byte(values.Encode()))
}

var csrfInputPattern = regexp.MustCompile(`name="csrfmiddlewaretoken" value="([^"]+)"`)
var adminCountPattern = regexp.MustCompile(`<p class="muted">(\d+) object\(s\)</p>`)

func securityCSRF(body string) string {
	match := csrfInputPattern.FindStringSubmatch(body)
	if len(match) == 2 {
		return match[1]
	}
	return ""
}

func adminObjectCount(body string) int {
	match := adminCountPattern.FindStringSubmatch(body)
	if len(match) != 2 {
		return -1
	}
	count := 0
	fmt.Sscanf(match[1], "%d", &count)
	return count
}

func multipartFields(t *testing.T, fields map[string]string) ([]byte, string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes(), writer.FormDataContentType()
}

func TestGeneratedProjectRejectsSQLInjectionCSRFAndXSS(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "securitysite")
	if err := StartProject(ProjectOptions{
		Dir:            dir,
		Name:           "securitysite",
		Module:         "example.com/securitysite",
		ReplaceFoundry: repoRoot(t),
	}); err != nil {
		t.Fatalf("StartProject: %v", err)
	}
	installSecurityEndpoints(t, dir)
	runCommand(t, dir, 120*time.Second, "go", "build", "./...")
	runCommand(t, dir, 120*time.Second, "go", "run", ".", "migrate")
	runCommand(t, dir, 120*time.Second, "go", "run", ".", "installadmin")
	runCommand(t, dir, 120*time.Second, "go", "run", ".", "createsuperuser",
		"--username", "admin", "--email", "admin@example.com", "--password", "S3cure-passw0rd!")
	for _, code := range []string{
		`Post.Objects.Create(map[string]any{"Title": "Alpha", "Slug": "alpha", "Body": "Alpha body", "Published": true})`,
		`Post.Objects.Create(map[string]any{"Title": "Beta", "Slug": "beta", "Body": "Beta body", "Published": false})`,
		`Post.Objects.Create(map[string]any{"Title": "<script>alert(1)</script>", "Slug": "xss-test", "Body": "<img src=x onerror=alert(1)>", "Published": true})`,
	} {
		runCommand(t, dir, 120*time.Second, "go", "run", ".", "shell", "-c", code)
	}

	binary := filepath.Join(dir, "securitysite")
	runCommand(t, dir, 120*time.Second, "go", "build", "-o", binary, ".")
	port := freePort(t)
	process := exec.Command(binary, "serve", "--addr", "127.0.0.1:"+port)
	process.Dir = dir
	process.Stdout = io.Discard
	process.Stderr = io.Discard
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = process.Process.Kill()
		_, _ = process.Process.Wait()
	})
	base := "http://127.0.0.1:" + port
	waitFor(t, base+"/blog/", 15*time.Second)

	anonymous := newSecurityClient(t)
	login, loginBody := anonymous.request(t, http.MethodGet, base+"/accounts/login/?next=/admin/", "", nil)
	if login.StatusCode != http.StatusOK {
		t.Fatalf("login page = %d", login.StatusCode)
	}
	if login.Header.Get("X-Content-Type-Options") != "nosniff" || login.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("security headers = %v", login.Header)
	}
	token := securityCSRF(loginBody)
	if token == "" {
		t.Fatal("login page has no CSRF token")
	}

	// CSRF: a valid password without the token must not create a session.
	response, _ := anonymous.form(t, http.MethodPost, base+"/accounts/login/", url.Values{
		"username": {"admin"}, "password": {"S3cure-passw0rd!"}, "next": {"/admin/"},
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("login without CSRF token = %d, want 403", response.StatusCode)
	}

	// SQL injection in authentication must not authenticate.
	for _, payload := range []string{"' OR 1=1 --", `admin' UNION SELECT 1 --`} {
		client := newSecurityClient(t)
		_, body := client.request(t, http.MethodGet, base+"/accounts/login/?next=/admin/", "", nil)
		response, body := client.form(t, http.MethodPost, base+"/accounts/login/", url.Values{
			"username": {payload}, "password": {"wrong"}, "next": {"/admin/"},
			"csrfmiddlewaretoken": {securityCSRF(body)},
		})
		if response.StatusCode != http.StatusOK || !strings.Contains(body, "Invalid username or password") {
			t.Fatalf("SQL injection login %q = %d", payload, response.StatusCode)
		}
	}

	admin := newSecurityClient(t)
	_, loginBody = admin.request(t, http.MethodGet, base+"/admin/login/?next=/admin/", "", nil)
	response, _ = admin.form(t, http.MethodPost, base+"/admin/login/", url.Values{
		"username": {"admin"}, "password": {"S3cure-passw0rd!"}, "next": {"/admin/"},
		"csrfmiddlewaretoken": {securityCSRF(loginBody)},
	})
	if response.StatusCode != http.StatusFound || response.Header.Get("Location") != "/admin/" {
		t.Fatalf("admin login = %d %q", response.StatusCode, response.Header.Get("Location"))
	}
	if response, dashboardBody := admin.request(t, http.MethodGet, base+"/admin/", "", nil); response.StatusCode != http.StatusOK || !strings.Contains(dashboardBody, "Dashboard") {
		t.Fatalf("admin dashboard after login = %d body=%s", response.StatusCode, dashboardBody[:minIntTest(len(dashboardBody), 200)])
	}

	// CSRF on admin mutations and multipart form handling.
	_, addBody := admin.request(t, http.MethodGet, base+"/admin/blog/post/add/", "", nil)
	addToken := securityCSRF(addBody)
	if addToken == "" {
		t.Fatal("admin add form has no CSRF token")
	}
	response, _ = admin.form(t, http.MethodPost, base+"/admin/blog/post/add/", url.Values{
		"Title": {"No token"}, "Slug": {"no-token"}, "Body": {"x"}, "Published": {"on"},
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("admin POST without CSRF = %d, want 403", response.StatusCode)
	}
	multipartPayload, contentType := multipartFields(t, map[string]string{
		"Title": "Multipart", "Slug": "multipart", "Body": "upload-like form", "Published": "on",
		"csrfmiddlewaretoken": addToken,
	})
	response, _ = admin.request(t, http.MethodPost, base+"/admin/blog/post/add/", contentType, multipartPayload)
	if response.StatusCode != http.StatusFound {
		t.Fatalf("multipart admin POST with CSRF = %d, want 302", response.StatusCode)
	}
	if response, _ := admin.request(t, http.MethodGet, base+"/blog/multipart/", "", nil); response.StatusCode != http.StatusOK {
		t.Fatalf("multipart post was not saved: %d", response.StatusCode)
	}

	// SQL injection in search and typed filters must stay parameterized.
	response, body := admin.request(t, http.MethodGet, base+"/admin/blog/post/?q=Alpha", "", nil)
	if response.StatusCode != http.StatusOK || adminObjectCount(body) != 1 {
		t.Fatalf("benign admin search = %d count=%d", response.StatusCode, adminObjectCount(body))
	}
	for _, payload := range []string{"' OR 1=1 --", "%", "_", "Alpha%"} {
		response, body = admin.request(t, http.MethodGet, base+"/admin/blog/post/?"+url.Values{"q": {payload}}.Encode(), "", nil)
		if response.StatusCode != http.StatusOK || adminObjectCount(body) != 0 {
			t.Fatalf("admin search %q = %d count=%d", payload, response.StatusCode, adminObjectCount(body))
		}
	}
	for _, payload := range []string{"1 OR 1=1", "1;DROP TABLE blog_posts", "'"} {
		response, _ = admin.request(t, http.MethodGet, base+"/admin/blog/post/?"+url.Values{"Published": {payload}}.Encode(), "", nil)
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("admin filter %q = %d, want 400", payload, response.StatusCode)
		}
	}

	// SQL injection in public lookup and reflected/stored XSS.
	for _, payload := range []string{"' OR 1=1 --", "alpha' OR '1'='1", "1;DROP TABLE blog_posts"} {
		response, body = anonymous.request(t, http.MethodGet, base+"/blog/"+url.PathEscape(payload)+"/", "", nil)
		if response.StatusCode != http.StatusNotFound || strings.Contains(body, "Alpha body") {
			t.Fatalf("public SQL injection %q = %d", payload, response.StatusCode)
		}
	}
	_, home := anonymous.request(t, http.MethodGet, base+"/blog/", "", nil)
	if strings.Contains(home, `<script>alert(1)</script>`) || !strings.Contains(home, `&lt;script&gt;alert(1)&lt;/script&gt;`) {
		t.Fatal("stored XSS was not escaped on the blog list")
	}
	_, detail := anonymous.request(t, http.MethodGet, base+"/blog/xss-test/", "", nil)
	if strings.Contains(detail, `<script>alert(1)</script>`) || !strings.Contains(detail, `&lt;script&gt;alert(1)&lt;/script&gt;`) {
		t.Fatal("stored XSS was not escaped on the blog detail")
	}
	_, adminList := admin.request(t, http.MethodGet, base+"/admin/blog/post/", "", nil)
	if strings.Contains(adminList, `<script>alert(1)</script>`) || !strings.Contains(adminList, `&lt;script&gt;alert(1)&lt;/script&gt;`) {
		t.Fatal("stored XSS was not escaped in the admin")
	}
	response, body = admin.request(t, http.MethodGet, base+"/admin/blog/post/?q="+url.QueryEscape(`<script>alert(1)</script>`), "", nil)
	if response.StatusCode != http.StatusOK || strings.Contains(body, `<script>alert(1)</script>`) ||
		!strings.Contains(body, `&lt;script&gt;alert(1)&lt;/script&gt;`) {
		t.Fatal("reflected XSS in admin search")
	}

	// Tampered signed session cookies must not grant access.
	adminURL, _ := url.Parse(base + "/admin/")
	var sessionCookie string
	for _, cookie := range admin.jar.Cookies(adminURL) {
		if cookie.Name == "sessionid" {
			sessionCookie = cookie.Value
		}
	}
	if sessionCookie == "" {
		t.Fatal("admin session cookie missing")
	}
	// Flip a character in the signed payload/signature body; changing only
	// the final base64 character can leave the decoded bytes unchanged.
	index := len(sessionCookie) / 2
	replacement := byte('A')
	if sessionCookie[index] == 'A' {
		replacement = 'B'
	}
	tampered := sessionCookie[:index] + string(replacement) + sessionCookie[index+1:]
	request, err := http.NewRequest(http.MethodGet, base+"/admin/", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Cookie", "sessionid="+tampered)
	response, _ = (&securityClient{client: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       10 * time.Second,
	}}).requestWith(t, request)
	if response.StatusCode != http.StatusFound || !strings.Contains(response.Header.Get("Location"), "/admin/login/") {
		t.Fatalf("tampered session = %d %q", response.StatusCode, response.Header.Get("Location"))
	}

	// Open redirects in the login next parameter are rejected.
	redirect := newSecurityClient(t)
	_, body = redirect.request(t, http.MethodGet, base+"/accounts/login/?next=/admin/", "", nil)
	response, _ = redirect.form(t, http.MethodPost, base+"/accounts/login/", url.Values{
		"username": {"admin"}, "password": {"S3cure-passw0rd!"}, "next": {"//evil.example/steal"},
		"csrfmiddlewaretoken": {securityCSRF(body)},
	})
	if response.StatusCode != http.StatusFound || strings.Contains(response.Header.Get("Location"), "evil.example") {
		t.Fatalf("open redirect = %d %q", response.StatusCode, response.Header.Get("Location"))
	}
	for _, next := range []string{`/\\evil.example/steal`} {
		redirect = newSecurityClient(t)
		_, body = redirect.request(t, http.MethodGet, base+"/accounts/login/?next=/admin/", "", nil)
		response, _ = redirect.form(t, http.MethodPost, base+"/accounts/login/", url.Values{
			"username": {"admin"}, "password": {"S3cure-passw0rd!"}, "next": {next},
			"csrfmiddlewaretoken": {securityCSRF(body)},
		})
		if response.StatusCode != http.StatusFound || strings.Contains(response.Header.Get("Location"), "evil.example") {
			t.Fatalf("backslash open redirect %q = %d %q", next, response.StatusCode, response.Header.Get("Location"))
		}
	}

	// OpenAPI: JSON-only, no internal/admin paths, escaped content and nosniff.
	response, openapiBody := anonymous.request(t, http.MethodGet, base+"/openapi.json", "", nil)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("openapi status=%d content-type=%q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	if response.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("openapi response is missing nosniff")
	}
	var openapiDoc map[string]any
	if err := json.Unmarshal([]byte(openapiBody), &openapiDoc); err != nil {
		t.Fatalf("openapi is not valid JSON: %v", err)
	}
	paths, _ := openapiDoc["paths"].(map[string]any)
	if len(paths) != 2 || paths["/api/posts/"] == nil || paths["/api/posts/{id}/"] == nil {
		t.Fatalf("unexpected OpenAPI paths: %v", paths)
	}
	if strings.Contains(openapiBody, "/admin/") || strings.Contains(openapiBody, "/accounts/") || strings.Contains(openapiBody, "<script>") {
		t.Fatalf("OpenAPI exposes internal/unsafe content: %s", openapiBody)
	}
	response, docsBody := anonymous.request(t, http.MethodGet, base+"/docs/", "", nil)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") ||
		!strings.Contains(docsBody, "Security API Docs") || !strings.Contains(docsBody, "?asset=swagger-ui-bundle.js") {
		t.Fatalf("Swagger UI page status=%d type=%q body=%s", response.StatusCode, response.Header.Get("Content-Type"), docsBody)
	}
	response, _ = anonymous.request(t, http.MethodGet, base+"/docs/?asset=swagger-ui.css", "", nil)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("Swagger UI CSS status=%d type=%q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	response, _ = anonymous.request(t, http.MethodGet, base+"/docs/?asset=swagger-ui-bundle.js", "", nil)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/javascript") {
		t.Fatalf("Swagger UI bundle status=%d type=%q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	response, _ = anonymous.request(t, http.MethodGet, base+"/docs-disabled/", "", nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled Swagger UI status=%d, want 404", response.StatusCode)
	}

	// API authentication: JWT issuer/algorithm/expiry and permissions.
	response, _ = secureAPIRequest(t, http.MethodGet, base+"/api/posts/", "")
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous API status = %d, want 401", response.StatusCode)
	}
	apiAuth := &api.JWTAuth{Secret: []byte("security-test-secret"), Issuer: "security-test", TTL: time.Minute}
	adminToken, err := apiAuth.Issue("admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, apiBody := secureAPIRequest(t, http.MethodGet, base+"/api/posts/", adminToken)
	if response.StatusCode != http.StatusOK || !strings.Contains(apiBody, `"results"`) {
		t.Fatalf("authorized API status=%d body=%s", response.StatusCode, apiBody)
	}
	deniedToken, _ := apiAuth.Issue("someone-else", nil)
	if response, _ := secureAPIRequest(t, http.MethodGet, base+"/api/posts/", deniedToken); response.StatusCode != http.StatusForbidden {
		t.Fatalf("permission denied status = %d, want 403", response.StatusCode)
	}
	wrongIssuer, _ := (&api.JWTAuth{Secret: []byte("security-test-secret"), Issuer: "other", TTL: time.Minute}).Issue("admin", nil)
	expiredToken, _ := (&api.JWTAuth{Secret: []byte("security-test-secret"), Issuer: "security-test", TTL: -time.Minute}).Issue("admin", nil)
	for name, token := range map[string]string{"wrong issuer": wrongIssuer, "expired": expiredToken, "garbage": "not.a.jwt"} {
		if response, _ := secureAPIRequest(t, http.MethodGet, base+"/api/posts/", token); response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s token status = %d, want 401", name, response.StatusCode)
		}
	}
	noneHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	nonePayload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"admin","iss":"security-test","exp":9999999999}`))
	if response, _ := secureAPIRequest(t, http.MethodGet, base+"/api/posts/", noneHeader+"."+nonePayload+"."); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("alg=none token status = %d, want 401", response.StatusCode)
	}
	if response, _ := secureAPIRequest(t, http.MethodGet, base+"/api/posts/?ordering="+url.QueryEscape("id;DROP TABLE blog_posts"), adminToken); response.StatusCode != http.StatusBadRequest {
		t.Fatalf("API ordering injection status = %d, want 400", response.StatusCode)
	}

	// Realtime: authentication is required, cross-origin WebSocket handshakes
	// are rejected, and SSE event names are sanitized.
	if response, _ := anonymous.request(t, http.MethodGet, base+"/events/?room=chat", "", nil); response.StatusCode != http.StatusFound {
		t.Fatalf("anonymous SSE status = %d, want 302", response.StatusCode)
	}
	cookieHeader := securityCookieHeader(t, admin.jar, base)
	if code, connection, _ := dialSecurityWebSocket(t, base, "/ws/?room=chat", "", base); code != http.StatusFound {
		connection.Close()
		t.Fatalf("anonymous WebSocket status = %d, want 302", code)
	}
	if code, connection, _ := dialSecurityWebSocket(t, base, "/ws/?room=chat", cookieHeader, "http://evil.example"); code != http.StatusForbidden {
		connection.Close()
		t.Fatalf("cross-origin WebSocket status = %d, want 403", code)
	}
	if code, connection, _ := dialSecurityWebSocket(t, base, "/ws-trusted/?room=chat", cookieHeader, "https://trusted.example"); code != http.StatusSwitchingProtocols {
		connection.Close()
		t.Fatalf("trusted-origin WebSocket status = %d, want 101", code)
	} else {
		connection.Close()
	}

	sseCtx, cancelSSE := context.WithCancel(context.Background())
	defer cancelSSE()
	streamRequest, err := http.NewRequestWithContext(sseCtx, http.MethodGet, base+"/events/?room=chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	streamRequest.Header.Set("Accept", "text/event-stream")
	for _, cookie := range admin.jar.Cookies(mustParseURL(t, base+"/")) {
		streamRequest.AddCookie(cookie)
	}
	streamResponse, err := (&http.Client{Transport: http.DefaultTransport}).Do(streamRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer streamResponse.Body.Close()
	if streamResponse.StatusCode != http.StatusOK || !strings.HasPrefix(streamResponse.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("SSE status=%d content-type=%q", streamResponse.StatusCode, streamResponse.Header.Get("Content-Type"))
	}
	if streamResponse.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("SSE Cache-Control = %q", streamResponse.Header.Get("Cache-Control"))
	}
	wsCode, wsConn, _ := dialSecurityWebSocket(t, base, "/ws/?room=chat", cookieHeader, base)
	if wsCode != http.StatusSwitchingProtocols {
		wsConn.Close()
		t.Fatalf("same-origin WebSocket status = %d, want 101", wsCode)
	}
	defer wsConn.Close()
	if err := writeSecurityWSFrame(wsConn, []byte(`{"event":"task\r\ndata: forged","data":{"ok":true}}`)); err != nil {
		t.Fatal(err)
	}
	event := readSecuritySSEEvent(t, bufio.NewReader(streamResponse.Body))
	if !strings.Contains(event, "event: taskdata: forged\n") || !strings.Contains(event, `data: {"ok":true}`) {
		t.Fatalf("unexpected SSE event: %q", event)
	}
	cancelSSE()

	// The connection remains functional and the table survived the attacks.
	if response, _ := anonymous.request(t, http.MethodGet, base+"/blog/alpha/", "", nil); response.StatusCode != http.StatusOK {
		t.Fatalf("blog detail after attacks = %d", response.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(dir, "db.sqlite3")); err != nil {
		t.Fatalf("database disappeared: %v", err)
	}
}

func (c *securityClient) requestWith(t *testing.T, request *http.Request) (*http.Response, string) {
	t.Helper()
	response, err := c.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(data)
}

func installSecurityEndpoints(t *testing.T, dir string) {
	t.Helper()
	source := `package main

import (
	"time"

	"github.com/rroblf01/foundry/v3/api"
	"github.com/rroblf01/foundry/v3/channels"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"

	"example.com/securitysite/blog"
)

var securityHub = channels.NewHub()

func newSecurityAPIRouter() *api.Router {
	serializer, err := api.NewSerializer[blog.Post]()
	if err != nil {
		panic(err)
	}
	viewset := &api.ViewSet[blog.Post]{
		Serializer:     serializer,
		Queryset:       func(*web.Request) *orm.QuerySet[blog.Post] { return orm.Objects[blog.Post]() },
		PerPage:        10,
		SearchFields:   []string{"Title", "Body"},
		FilterFields:   []string{"Published"},
		OrderingFields: []string{"Title", "Created"},
		Authenticator:  &api.JWTAuth{Secret: []byte("security-test-secret"), Issuer: "security-test", TTL: time.Minute},
		Permission: func(_ *web.Request, principal *api.Principal) bool {
			return principal != nil && principal.Subject == "admin"
		},
	}
	router := api.NewRouter("api")
	if err := router.Register("posts", viewset); err != nil {
		panic(err)
	}
	return router
}

var securityAPIRouter = newSecurityAPIRouter()
var securityOpenAPI = securityAPIRouter.OpenAPIHandler(api.OpenAPIOptions{Title: "Security API", Version: "1.0.0"})
var securityDocs = securityAPIRouter.SwaggerUIHandler(api.SwaggerUIOptions{
	Enabled: true,
	Title:   "Security API Docs",
	SpecURL: "/openapi.json",
})
var securityDocsDisabled = securityAPIRouter.SwaggerUIHandler(api.SwaggerUIOptions{})
var securitySSE = channels.SSE(channels.SSEOptions{
	Hub:       securityHub,
	Room:      func(r *web.Request) string { return r.URL.Query().Get("room") },
	KeepAlive: time.Hour,
})
var securityWS = channels.WebSocket(channels.WebSocketOptions{
	Hub:  securityHub,
	Room: func(r *web.Request) string { return r.URL.Query().Get("room") },
})
var securityWSTrusted = channels.WebSocket(channels.WebSocketOptions{
	Hub:            securityHub,
	Room:           func(r *web.Request) string { return r.URL.Query().Get("room") },
	AllowedOrigins: []string{"https://trusted.example"},
})
`
	if err := os.WriteFile(filepath.Join(dir, "security_endpoints.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	urlsPath := filepath.Join(dir, "urls.go")
	data, err := os.ReadFile(urlsPath)
	if err != nil {
		t.Fatal(err)
	}
	old := "var URLs = foundry.Patterns(\n"
	addition := "\tfoundry.Path(\"openapi.json\", securityOpenAPI, \"openapi\"),\n" +
		"\tfoundry.Path(\"docs/\", securityDocs, \"docs\"),\n" +
		"\tfoundry.Path(\"docs-disabled/\", securityDocsDisabled, \"docs-disabled\"),\n" +
		"\tfoundry.Include(\"\", securityAPIRouter.URLs()),\n" +
		"\tfoundry.Path(\"events/\", auth.LoginRequired(securitySSE), \"events\"),\n" +
		"\tfoundry.Path(\"ws/\", auth.LoginRequired(securityWS), \"ws\"),\n" +
		"\tfoundry.Path(\"ws-trusted/\", auth.LoginRequired(securityWSTrusted), \"ws-trusted\"),\n"
	if !strings.Contains(string(data), old) {
		t.Fatalf("cannot find URL pattern declaration in urls.go")
	}
	updated := strings.Replace(string(data), old, old+addition, 1)
	if err := os.WriteFile(urlsPath, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
}

func secureAPIRequest(t *testing.T, method, target, token string) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(method, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       5 * time.Second,
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(body)
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func securityCookieHeader(t *testing.T, jar http.CookieJar, base string) string {
	t.Helper()
	cookies := jar.Cookies(mustParseURL(t, base+"/"))
	parts := make([]string, 0, len(cookies))
	for _, cookie := range cookies {
		parts = append(parts, cookie.Name+"="+cookie.Value)
	}
	return strings.Join(parts, "; ")
}

func dialSecurityWebSocket(t *testing.T, base, path, cookieHeader, origin string) (int, net.Conn, *bufio.Reader) {
	t.Helper()
	parsed := mustParseURL(t, base)
	connection, err := net.Dial("tcp", parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	_ = connection.SetDeadline(time.Now().Add(5 * time.Second))
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	request := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", path, parsed.Host, key)
	if origin != "" {
		request += "Origin: " + origin + "\r\n"
	}
	if cookieHeader != "" {
		request += "Cookie: " + cookieHeader + "\r\n"
	}
	request += "\r\n"
	if _, err := connection.Write([]byte(request)); err != nil {
		connection.Close()
		t.Fatal(err)
	}
	reader := bufio.NewReader(connection)
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		connection.Close()
		t.Fatal(err)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			connection.Close()
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}
	fields := strings.Fields(statusLine)
	code := 0
	if len(fields) >= 2 {
		fmt.Sscanf(fields[1], "%d", &code)
	}
	return code, connection, reader
}

func writeSecurityWSFrame(connection net.Conn, payload []byte) error {
	mask := []byte{1, 2, 3, 4}
	header := []byte{0x81}
	if len(payload) < 126 {
		header = append(header, 0x80|byte(len(payload)))
	} else {
		header = append(header, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	}
	header = append(header, mask...)
	masked := make([]byte, len(payload))
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := connection.Write(header); err != nil {
		return err
	}
	_, err := connection.Write(masked)
	return err
}

func readSecuritySSEEvent(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	lines := make(chan string, 1)
	go func() {
		var event []string
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				lines <- strings.Join(event, "\n")
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				lines <- strings.Join(event, "\n")
				return
			}
			event = append(event, line)
		}
	}()
	select {
	case event := <-lines:
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SSE event")
		return ""
	}
}

func minIntTest(a, b int) int {
	if a < b {
		return a
	}
	return b
}
