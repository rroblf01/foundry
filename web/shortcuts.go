package web

import (
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/signing"
)

// FileResponse serves content with range support and a content type taken from
// the file name; asAttachment makes the browser download it under that name.
func FileResponse(w http.ResponseWriter, r *Request, name string, content io.ReadSeeker, asAttachment bool) {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	disposition := "inline"
	if asAttachment {
		disposition = "attachment"
	}
	if value := mime.FormatMediaType(disposition, map[string]string{"filename": name}); value != "" {
		w.Header().Set("Content-Disposition", value)
	}
	http.ServeContent(w, r.Request, name, time.Time{}, content)
}

// Redirect sends the client to the route called name, like Django's
// redirect(). An unknown route answers 500.
func (r *Router) Redirect(w http.ResponseWriter, request *Request, name string, args ...any) {
	target, err := r.ReverseContext(request.Context(), name, args...)
	if err != nil {
		ServerError(w, request, err)
		return
	}
	http.Redirect(w, request.Request, target, http.StatusFound)
}

// SetSignedCookie stores cookie with its value signed for its name and salt.
// Read it back with Request.SignedCookie.
func SetSignedCookie(w http.ResponseWriter, cookie http.Cookie, salt string) error {
	signed, err := signing.New(cookieSalt(cookie.Name, salt)).SignTimestamp(cookie.Value)
	if err != nil {
		return err
	}
	cookie.Value = signed
	http.SetCookie(w, &cookie)
	return nil
}

// SignedCookie returns the value of a cookie set by SetSignedCookie. It fails
// when the cookie is missing, was tampered with or is older than a positive
// maxAge.
func (r *Request) SignedCookie(name, salt string, maxAge time.Duration) (string, error) {
	cookie, err := r.Cookie(name)
	if err != nil {
		return "", err
	}
	return signing.New(cookieSalt(name, salt)).UnsignTimestamp(cookie.Value, maxAge)
}

func cookieSalt(name, salt string) string { return "foundry.cookie." + name + "\x00" + salt }
