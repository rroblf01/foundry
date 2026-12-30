package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/oauth"
	"github.com/rroblf01/foundry/v3/web"
)

// SocialUser is the normalized identity returned by a social provider.
type SocialUser struct {
	Subject       string
	Email         string
	EmailVerified bool
	Username      string
	Name          string
	Claims        map[string]any
}

// SocialProvider wraps an OAuth2/OIDC provider and maps its claims to a
// SocialUser.
type SocialProvider struct {
	Name    string
	OAuth   *oauth.Provider
	UsePKCE bool
	// FetchUserFunc overrides the default OIDC/userinfo claim normalization.
	FetchUserFunc func(ctx context.Context, provider *SocialProvider, token *oauth.Token) (*SocialUser, error)
}

// NewSocialProvider creates a provider from an oauth.Provider.
func NewSocialProvider(name string, provider *oauth.Provider) *SocialProvider {
	return &SocialProvider{Name: name, OAuth: provider, UsePKCE: true}
}

// NewOIDCSocialProvider creates a provider for a standard OIDC issuer
// configuration. The default scopes are openid, email and profile.
func NewOIDCSocialProvider(name string, config oauth.Config) *SocialProvider {
	if len(config.Scopes) == 0 {
		config.Scopes = []string{"openid", "email", "profile"}
	}
	return NewSocialProvider(name, oauth.New(config))
}

// GoogleProvider returns a Google OAuth2/OIDC social provider.
func GoogleProvider(clientID, clientSecret, redirectURL string) *SocialProvider {
	return NewOIDCSocialProvider("google", oauth.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		AuthURL:      "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:     "https://oauth2.googleapis.com/token",
		UserInfoURL:  "https://openidconnect.googleapis.com/v1/userinfo",
		Scopes:       []string{"openid", "email", "profile"},
	})
}

// GitHubProvider returns a GitHub OAuth social provider. GitHub does not
// return a verified email in /user unless it is public, so the provider
// queries /user/emails when needed.
func GitHubProvider(clientID, clientSecret, redirectURL string) *SocialProvider {
	provider := NewSocialProvider("github", oauth.New(oauth.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		AuthURL:      "https://github.com/login/oauth/authorize",
		TokenURL:     "https://github.com/login/oauth/access_token",
		UserInfoURL:  "https://api.github.com/user",
		Scopes:       []string{"read:user", "user:email"},
	}))
	provider.FetchUserFunc = fetchGitHubUser
	return provider
}

// FetchUser exchanges the code's token for a normalized user. ID tokens are
// verified when present and an email is available; otherwise userinfo is
// fetched with the access token.
func (p *SocialProvider) FetchUser(ctx context.Context, token *oauth.Token) (*SocialUser, error) {
	if p == nil || p.OAuth == nil {
		return nil, errors.New("auth: social provider is not configured")
	}
	if p.FetchUserFunc != nil {
		return p.FetchUserFunc(ctx, p, token)
	}
	var claims map[string]any
	if token.IDToken != "" && p.OAuth.Config.Issuer != "" {
		verified, err := p.OAuth.VerifyIDToken(ctx, token.IDToken, "")
		if err == nil {
			claims = map[string]any(verified)
		}
	}
	if len(claims) == 0 {
		var err error
		claims, err = p.OAuth.FetchUserInfo(ctx, token.AccessToken)
		if err != nil {
			return nil, err
		}
	}
	// An ID token need not carry the address; userinfo does. Both must describe
	// the same subject.
	if claims["email"] == nil && token.IDToken != "" && p.OAuth.Config.UserInfoURL != "" {
		info, err := p.OAuth.FetchUserInfo(ctx, token.AccessToken)
		if err == nil && (claims["sub"] == nil || info["sub"] == claims["sub"]) {
			for key, value := range info {
				if claims[key] == nil {
					claims[key] = value
				}
			}
		}
	}
	return socialUserFromClaims(claims), nil
}

func socialUserFromClaims(claims map[string]any) *SocialUser {
	claimString := func(names ...string) string {
		for _, name := range names {
			if value, ok := claims[name]; ok && value != nil {
				text := strings.TrimSpace(fmt.Sprint(value))
				// Numeric identifiers must not turn into 1.23e+08.
				if number, ok := value.(float64); ok {
					text = strconv.FormatFloat(number, 'f', -1, 64)
				}
				if text != "" && text != "<nil>" {
					return text
				}
			}
		}
		return ""
	}
	user := &SocialUser{
		Subject:  claimString("sub", "id", "user_id"),
		Email:    NormalizeEmail(claimString("email")),
		Username: claimString("preferred_username", "login", "username"),
		Name:     claimString("name", "display_name"),
		Claims:   claims,
	}
	switch verified := claims["email_verified"].(type) {
	case bool:
		user.EmailVerified = verified
	case string:
		user.EmailVerified = strings.EqualFold(verified, "true")
	}
	if user.Email != "" && user.Username == "" {
		user.Username = user.Email
		if at := strings.Index(user.Username, "@"); at > 0 {
			user.Username = user.Username[:at]
		}
	}
	user.Username = sanitizeUsername(user.Username)
	return user
}

var usernameUnsafe = regexp.MustCompile(`[^a-zA-Z0-9_.@+-]+`)

func sanitizeUsername(name string) string {
	name = strings.TrimSpace(usernameUnsafe.ReplaceAllString(name, "_"))
	name = strings.Trim(name, "_")
	if len(name) > 150 {
		name = name[:150]
	}
	return name
}

func fetchGitHubUser(ctx context.Context, provider *SocialProvider, token *oauth.Token) (*SocialUser, error) {
	claims, err := provider.OAuth.FetchUserInfo(ctx, token.AccessToken)
	if err != nil {
		return nil, err
	}
	user := socialUserFromClaims(claims)
	// /user carries at most the public address, without saying whether it is
	// verified; the address list does.
	if !user.EmailVerified {
		email, verified, err := fetchGitHubEmail(ctx, provider, token.AccessToken)
		if err == nil && email != "" && (verified || user.Email == "") {
			user.Email = NormalizeEmail(email)
			user.EmailVerified = verified
			user.Claims["email"] = user.Email
			user.Claims["email_verified"] = verified
		}
	}
	if user.Username == "" {
		user.Username = sanitizeUsername(fmt.Sprint(claims["login"]))
	}
	return user, nil
}

func fetchGitHubEmail(ctx context.Context, provider *SocialProvider, accessToken string) (string, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user/emails", nil)
	if err != nil {
		return "", false, err
	}
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set("Accept", "application/vnd.github+json")
	client := provider.OAuth.Config.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return "", false, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", false, fmt.Errorf("auth: GitHub email list returned %s", response.Status)
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&emails); err != nil {
		return "", false, err
	}
	fallback := ""
	for _, item := range emails {
		if item.Primary && item.Verified {
			return item.Email, true, nil
		}
		if fallback == "" {
			fallback = item.Email
		}
	}
	return fallback, false, nil
}

// SocialLoginOptions configures the social login start and callback handlers.
type SocialLoginOptions struct {
	Provider *SocialProvider
	// SuccessURL is the default redirect after login. It defaults to "/".
	SuccessURL string
	// ErrorURL optionally redirects failures instead of returning an error page.
	ErrorURL string
	// DisableUserCreation rejects unknown emails instead of creating a user.
	DisableUserCreation bool
	// AllowedEmailDomains restricts login to these domains (case-insensitive).
	AllowedEmailDomains []string
	// AllowUnverifiedEmail accepts profiles whose provider does not vouch for
	// the address. Only enable it for a provider that verifies addresses without
	// saying so: otherwise anyone can sign in as the owner of an address by
	// typing it into their profile.
	AllowUnverifiedEmail bool
	// LoginBackend records the backend name in the session. It defaults to
	// "auth.social".
	LoginBackend string
	// StateLifetime overrides how long the OAuth state cookie stays valid
	// (default 10 minutes).
	StateLifetime time.Duration
}

type socialState struct {
	State    string `json:"s"`
	Provider string `json:"p"`
	Next     string `json:"n"`
	Relay    string `json:"r,omitempty"`
	Expires  int64  `json:"e"`
}

const socialStateCookiePrefix = "foundry_oauth_"

// SocialStateCookieName returns the cookie name used by a provider.
func SocialStateCookieName(provider string) string {
	cleaned := sanitizeUsername(strings.ToLower(provider))
	if cleaned == "" {
		cleaned = "provider"
	}
	return socialStateCookiePrefix + cleaned
}

func socialSign(payload []byte) []byte {
	mac := hmac.New(sha256.New, passwordResetKey())
	mac.Write([]byte("social-state:"))
	mac.Write(payload)
	return mac.Sum(nil)
}

func encodeSocialState(state socialState) (string, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(socialSign(payload)), nil
}

func decodeSocialState(value string) (socialState, error) {
	var state socialState
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		return state, errors.New("auth: malformed social state")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return state, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return state, err
	}
	if !hmac.Equal(signature, socialSign(payload)) {
		return state, errors.New("auth: invalid social state signature")
	}
	if err := json.Unmarshal(payload, &state); err != nil {
		return state, err
	}
	if state.Expires < time.Now().Unix() {
		return state, errors.New("auth: social state expired")
	}
	return state, nil
}

func derivePKCEVerifier(state string) string {
	mac := hmac.New(sha256.New, passwordResetKey())
	mac.Write([]byte("social-pkce:"))
	mac.Write([]byte(state))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// SocialLoginHandlers returns the start and callback web handlers for a
// provider. Mount the start handler at e.g. /accounts/login/<provider>/ and
// the callback at the provider's configured RedirectURL.
func SocialLoginHandlers(options SocialLoginOptions) (web.Handler, web.Handler) {
	provider := options.Provider
	cookieName := "foundry_oauth_state"
	if provider != nil {
		cookieName = SocialStateCookieName(provider.Name)
	}
	start := func(w http.ResponseWriter, r *web.Request) {
		if provider == nil || provider.OAuth == nil {
			http.Error(w, "Social login is not configured.", http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		state, err := oauth.RandomState()
		if err != nil {
			http.Error(w, "Could not start social login.", http.StatusInternalServerError)
			return
		}
		lifetime := options.StateLifetime
		if lifetime <= 0 {
			lifetime = 10 * time.Minute
		}
		value, err := encodeSocialState(socialState{
			State: state, Provider: provider.Name,
			Next:    safeNext(r.URL.Query().Get("next")),
			Expires: time.Now().Add(lifetime).Unix(),
		})
		if err != nil {
			http.Error(w, "Could not start social login.", http.StatusInternalServerError)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: cookieName, Value: value, Path: "/", HttpOnly: true,
			Secure: socialSecure(r.Request), SameSite: http.SameSiteLaxMode,
			MaxAge: int(lifetime.Seconds()),
		})
		var extra []url.Values
		if provider.UsePKCE {
			verifier := derivePKCEVerifier(state)
			extra = append(extra, url.Values{
				"code_challenge":        {oauth.CodeChallengeS256(verifier)},
				"code_challenge_method": {"S256"},
			})
		}
		http.Redirect(w, r.Request, provider.OAuth.AuthCodeURL(state, extra...), http.StatusFound)
	}
	callback := func(w http.ResponseWriter, r *web.Request) {
		if provider == nil || provider.OAuth == nil {
			http.Error(w, "Social login is not configured.", http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		fail := func(status int, message string) {
			if options.ErrorURL != "" {
				target := options.ErrorURL
				if safeNext(target) == "" {
					target = "/"
				}
				http.Redirect(w, r.Request, target, http.StatusFound)
				return
			}
			http.Error(w, message, status)
		}
		if providerError := r.URL.Query().Get("error"); providerError != "" {
			fail(http.StatusBadRequest, "Social login was cancelled.")
			return
		}
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			fail(http.StatusBadRequest, "Missing social login state.")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: cookieName, Value: "", Path: "/", HttpOnly: true,
			Secure: socialSecure(r.Request), SameSite: http.SameSiteLaxMode, MaxAge: -1,
		})
		state, err := decodeSocialState(cookie.Value)
		if err != nil || state.Provider != provider.Name || state.State != r.URL.Query().Get("state") {
			fail(http.StatusBadRequest, "Invalid social login state.")
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			fail(http.StatusBadRequest, "Missing authorization code.")
			return
		}
		var extra []url.Values
		if provider.UsePKCE {
			extra = append(extra, url.Values{"code_verifier": {derivePKCEVerifier(state.State)}})
		}
		token, err := provider.OAuth.Exchange(r.Context(), code, extra...)
		if err != nil {
			fail(http.StatusBadRequest, "Could not exchange the authorization code.")
			return
		}
		socialUser, err := provider.FetchUser(r.Context(), token)
		if err != nil || socialUser == nil {
			fail(http.StatusBadRequest, "Could not load the social profile.")
			return
		}
		if socialUser.Email == "" {
			fail(http.StatusBadRequest, "The social profile has no email address.")
			return
		}
		if !socialUser.EmailVerified && !options.AllowUnverifiedEmail {
			fail(http.StatusForbidden, "The social profile email address is not verified.")
			return
		}
		if !socialEmailAllowed(socialUser.Email, options.AllowedEmailDomains) {
			fail(http.StatusForbidden, "This email domain is not allowed.")
			return
		}
		user, err := findUserByEmailAddress(r.Context(), socialUser.Email)
		if err != nil {
			fail(http.StatusInternalServerError, "Could not look up the user.")
			return
		}
		if user == nil {
			if options.DisableUserCreation {
				fail(http.StatusForbidden, "No account matches this social profile.")
				return
			}
			username, err := uniqueSocialUsername(r.Context(), socialUser)
			if err != nil {
				fail(http.StatusInternalServerError, "Could not create the user.")
				return
			}
			names := strings.Fields(socialUser.Name)
			firstName, lastName := "", ""
			if len(names) > 0 {
				firstName = names[0]
			}
			if len(names) > 1 {
				lastName = strings.Join(names[1:], " ")
			}
			user = &User{
				Username: username, Email: NormalizeEmail(socialUser.Email),
				FirstName: firstName, LastName: lastName, IsActive: true,
			}
			user.SetUnusablePassword()
			if err := createUserRecord(r.Context(), user); err != nil {
				fail(http.StatusInternalServerError, "Could not create the user.")
				return
			}
		}
		if !user.IsActive {
			fail(http.StatusForbidden, "This account is disabled.")
			return
		}
		_ = user.UpdateLastLogin(r.Context())
		backend := options.LoginBackend
		if backend == "" {
			backend = "auth.social"
		}
		if err := LoginWithBackend(w, r, user, backend); err != nil {
			fail(http.StatusInternalServerError, "Could not start a session.")
			return
		}
		next := state.Next
		if next == "" {
			next = options.SuccessURL
		}
		if next == "" || safeNext(next) == "" {
			next = "/"
		}
		http.Redirect(w, r.Request, next, http.StatusFound)
	}
	return start, callback
}

func socialEmailAllowed(email string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return false
	}
	domain := strings.ToLower(email[at+1:])
	for _, candidate := range allowed {
		if strings.EqualFold(strings.TrimSpace(candidate), domain) {
			return true
		}
	}
	return false
}

func uniqueSocialUsername(ctx context.Context, socialUser *SocialUser) (string, error) {
	base := sanitizeUsername(socialUser.Username)
	if base == "" {
		base = "user"
	}
	for attempt := 0; attempt < 100; attempt++ {
		candidate := base
		if attempt > 0 {
			candidate = fmt.Sprintf("%s_%d", base, attempt+1)
		}
		existing, err := findUserByUsername(ctx, candidate)
		if err != nil {
			return "", err
		}
		if existing == nil {
			return candidate, nil
		}
	}
	return "", errors.New("auth: could not allocate a unique username")
}

func socialSecure(r *http.Request) bool {
	if r == nil {
		return true
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}
