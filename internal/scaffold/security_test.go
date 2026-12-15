package scaffold

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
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
	tampered := sessionCookie[:len(sessionCookie)-1] + "A"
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
