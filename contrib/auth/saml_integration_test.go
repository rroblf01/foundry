package auth

import (
	"encoding/base64"
	"encoding/pem"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

type parsedHTMLForm struct {
	action string
	inputs url.Values
}

func tagAttribute(tag, name string) string {
	pattern := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(name) + `\s*=\s*"([^"]*)"`)
	if match := pattern.FindStringSubmatch(tag); len(match) == 2 {
		return html.UnescapeString(match[1])
	}
	pattern = regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(name) + `\s*=\s*'([^']*)'`)
	if match := pattern.FindStringSubmatch(tag); len(match) == 2 {
		return html.UnescapeString(match[1])
	}
	return ""
}

func parseHTMLForm(base *url.URL, body string) (*parsedHTMLForm, error) {
	formTag := regexp.MustCompile(`(?is)<form\b[^>]*>`).FindString(body)
	if formTag == "" {
		return nil, os.ErrNotExist
	}
	action := tagAttribute(formTag, "action")
	if action == "" {
		action = base.String()
	}
	actionURL, err := url.Parse(action)
	if err != nil {
		return nil, err
	}
	inputs := url.Values{}
	for _, inputTag := range regexp.MustCompile(`(?is)<input\b[^>]*>`).FindAllString(body, -1) {
		name := tagAttribute(inputTag, "name")
		if name == "" {
			continue
		}
		inputs.Set(name, tagAttribute(inputTag, "value"))
	}
	return &parsedHTMLForm{action: base.ResolveReference(actionURL).String(), inputs: inputs}, nil
}

func fetchFollowingRedirects(client *http.Client, target *url.URL) (*http.Response, string, *url.URL, error) {
	for redirects := 0; redirects < 10; redirects++ {
		response, err := client.Get(target.String())
		if err != nil {
			return nil, "", target, err
		}
		body, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil {
			return nil, "", target, readErr
		}
		if response.StatusCode >= 300 && response.StatusCode < 400 {
			location := response.Header.Get("Location")
			next, err := target.Parse(location)
			if err != nil {
				return nil, "", target, err
			}
			target = next
			continue
		}
		return response, string(body), target, nil
	}
	return nil, "", target, os.ErrDeadlineExceeded
}

func postFormNoRedirect(client *http.Client, target string, values url.Values) (*http.Response, string, error) {
	request, err := http.NewRequest(http.MethodPost, target, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, "", err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(request)
	if err != nil {
		return nil, "", err
	}
	body, readErr := io.ReadAll(response.Body)
	response.Body.Close()
	if readErr != nil {
		return nil, "", readErr
	}
	return response, string(body), nil
}

func chunkPEMCertificate(encoded string) string {
	encoded = strings.Join(strings.Fields(encoded), "")
	var builder strings.Builder
	builder.WriteString("-----BEGIN CERTIFICATE-----\n")
	for len(encoded) > 64 {
		builder.WriteString(encoded[:64])
		builder.WriteByte('\n')
		encoded = encoded[64:]
	}
	if encoded != "" {
		builder.WriteString(encoded)
		builder.WriteByte('\n')
	}
	builder.WriteString("-----END CERTIFICATE-----\n")
	return builder.String()
}

func TestSAMLSimpleSAMLphpIntegration(t *testing.T) {
	idpBase := strings.TrimRight(os.Getenv("TEST_SAML_IDP_URL"), "/")
	spEntityID := os.Getenv("TEST_SAML_SP_ENTITY_ID")
	spACS := os.Getenv("TEST_SAML_SP_ACS_URL")
	if idpBase == "" || spEntityID == "" || spACS == "" {
		testenv.Skip(t, "TEST_SAML_IDP_URL,TEST_SAML_SP_ENTITY_ID,TEST_SAML_SP_ACS_URL", "set TEST_SAML_IDP_URL, TEST_SAML_SP_ENTITY_ID and TEST_SAML_SP_ACS_URL to run SimpleSAMLphp SAML integration")
	}
	idpUsername := os.Getenv("TEST_SAML_USERNAME")
	if idpUsername == "" {
		idpUsername = "user1"
	}
	idpPassword := os.Getenv("TEST_SAML_PASSWORD")
	if idpPassword == "" {
		idpPassword = "user1pass"
	}
	metadataResponse, err := http.Get(idpBase + "/simplesaml/saml2/idp/metadata.php")
	if err != nil {
		t.Fatalf("fetch IdP metadata: %v", err)
	}
	metadataBytes, err := io.ReadAll(metadataResponse.Body)
	metadataResponse.Body.Close()
	if err != nil || metadataResponse.StatusCode != http.StatusOK {
		t.Fatalf("IdP metadata status=%d err=%v", metadataResponse.StatusCode, err)
	}
	metadata := string(metadataBytes)
	entityMatch := regexp.MustCompile(`(?s)<md:EntityDescriptor[^>]*\bentityID="([^"]+)"`).FindStringSubmatch(metadata)
	certMatch := regexp.MustCompile(`(?s)<ds:X509Certificate>([^<]+)</ds:X509Certificate>`).FindStringSubmatch(metadata)
	if len(entityMatch) != 2 || len(certMatch) != 2 {
		t.Fatalf("metadata lacks entityID or certificate: %s", metadata)
	}
	ssoURL := ""
	for _, tag := range regexp.MustCompile(`(?s)<md:SingleSignOnService\b[^>]*>`).FindAllString(metadata, -1) {
		if tagAttribute(tag, "Binding") == "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" {
			ssoURL = tagAttribute(tag, "Location")
			break
		}
	}
	if ssoURL == "" {
		t.Fatalf("metadata has no HTTP-Redirect SSO URL: %s", metadata)
	}
	certificatePEM := chunkPEMCertificate(certMatch[1])
	if block, _ := pem.Decode([]byte(certificatePEM)); block == nil {
		t.Fatal("constructed IdP certificate PEM is invalid")
	}
	config := SAMLConfig{
		EntityID:          spEntityID,
		IdPEntityID:       entityMatch[1],
		SSOURL:            ssoURL,
		ACSURL:            spACS,
		IdPCertificatePEM: certificatePEM,
	}
	connection, ctx := setup(t)
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	acsURL, err := url.Parse(spACS)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", acsURL.Host)
	if err != nil {
		t.Fatalf("listen on SP ACS host %s: %v", acsURL.Host, err)
	}
	startHandler, callbackHandler := SAMLLoginHandlers(SAMLOptions{Config: config, SuccessURL: "/dashboard"})
	mux := http.NewServeMux()
	mux.HandleFunc("/sp/start", func(w http.ResponseWriter, r *http.Request) {
		startHandler(w, &web.Request{Request: r, Params: map[string]string{}})
	})
	mux.HandleFunc(acsURL.Path, func(w http.ResponseWriter, r *http.Request) {
		callbackHandler(w, &web.Request{Request: r, Params: map[string]string{}})
	})
	spServer := httptest.NewUnstartedServer(manager.Middleware(Middleware(mux)))
	spServer.Listener = listener
	spServer.Start()
	defer spServer.Close()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Jar:     jar,
		Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	startURL := "http://" + acsURL.Host + "/sp/start?next=/dashboard"
	startResponse, err := client.Get(startURL)
	if err != nil {
		t.Fatalf("start GET: %v", err)
	}
	startBody, _ := io.ReadAll(startResponse.Body)
	startResponse.Body.Close()
	if startResponse.StatusCode != http.StatusFound {
		t.Fatalf("start status=%d body=%s", startResponse.StatusCode, startBody)
	}
	idpLocation, err := url.Parse(startResponse.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if idpLocation.Query().Get("SAMLRequest") == "" || idpLocation.Query().Get("RelayState") == "" {
		t.Fatalf("SAML redirect missing request/relay state: %s", idpLocation)
	}

	response, body, currentURL, err := fetchFollowingRedirects(client, idpLocation)
	if err != nil {
		t.Fatalf("fetch IdP login page: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("IdP login page status=%d body=%s", response.StatusCode, body)
	}
	loginForm, err := parseHTMLForm(currentURL, body)
	if err != nil {
		t.Fatalf("parse IdP login form: %v\n%s", err, body)
	}
	if _, ok := loginForm.inputs["username"]; !ok {
		t.Fatalf("IdP login form has no username input: %v", loginForm.inputs)
	}
	loginForm.inputs.Set("username", idpUsername)
	loginForm.inputs.Set("password", idpPassword)
	loginResponse, loginBody, err := postFormNoRedirect(client, loginForm.action, loginForm.inputs)
	if err != nil {
		t.Fatalf("submit IdP login form: %v", err)
	}
	if loginResponse.StatusCode == http.StatusFound {
		location := loginResponse.Header.Get("Location")
		next, err := url.Parse(location)
		if err != nil {
			t.Fatal(err)
		}
		if !next.IsAbs() {
			base, _ := url.Parse(loginForm.action)
			next = base.ResolveReference(next)
		}
		response, body, currentURL, err = fetchFollowingRedirects(client, next)
		if err != nil {
			t.Fatalf("follow SAML response flow: %v", err)
		}
	} else {
		response, body = loginResponse, loginBody
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("SAML reply status=%d body=%s", response.StatusCode, body)
	}
	assertionForm, err := parseHTMLForm(currentURL, body)
	if err != nil {
		t.Fatalf("parse SAML POST form: %v\n%s", err, body)
	}
	if assertionForm.inputs.Get("SAMLResponse") == "" {
		t.Fatalf("SAML response form missing SAMLResponse: %v", assertionForm.inputs)
	}
	decodedResponse, err := base64.StdEncoding.DecodeString(assertionForm.inputs.Get("SAMLResponse"))
	if err != nil || len(decodedResponse) == 0 {
		t.Fatalf("invalid SAMLResponse from IdP: %v", err)
	}
	callbackResponse, callbackBody, err := postFormNoRedirect(client, assertionForm.action, assertionForm.inputs)
	if err != nil {
		t.Fatalf("post SAMLResponse to SP: %v", err)
	}
	if callbackResponse.StatusCode != http.StatusFound || callbackResponse.Header.Get("Location") != "/dashboard" {
		t.Fatalf("SAML callback status=%d location=%q body=%s", callbackResponse.StatusCode,
			callbackResponse.Header.Get("Location"), callbackBody)
	}
	user, err := findUserByEmailAddress(ctx, "user1@example.com")
	if err != nil || user == nil || user.HasUsablePassword() || user.LastLogin == nil {
		t.Fatalf("SAML user = %+v, err=%v", user, err)
	}
	var sessionCookie *http.Cookie
	for _, cookie := range callbackResponse.Cookies() {
		if cookie.Name == "sessionid" {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil {
		t.Fatal("SAML login did not set a session cookie")
	}
	values, found, err := store.Load(ctx, sessionCookie.Value)
	if err != nil || !found || values[SessionKey] != UserIDString(user.ID) || values[SessionBackendKey] != "auth.saml" {
		t.Fatalf("SAML session = %v, found=%v, err=%v", values, found, err)
	}
}
