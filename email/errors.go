package email

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/web"
)

// errorMails bounds the reports being delivered at once, so that a failing
// site does not pile up goroutines; further errors are only logged.
var errorMails = make(chan struct{}, 4)

// Server errors are mailed to Settings.Admins when Debug is off, like Django's
// AdminEmailHandler.
func init() {
	web.OnServerError(mailServerError)
}

func mailServerError(r *http.Request, err error, stack []byte) {
	settings, ok := conf.Lookup()
	if !ok || settings.Debug || len(settings.Admins) == 0 {
		return
	}
	subject, text := "ERROR", fmt.Sprintf("%v\n", err)
	if r != nil && r.URL != nil {
		// Headers, cookies and the query string are left out on purpose.
		subject = fmt.Sprintf("ERROR: %s %s", r.Method, r.URL.Path)
		text += fmt.Sprintf("\n%s %s\nHost: %s\n", r.Method, r.URL.Path, r.Host)
	}
	text += "\n" + string(stack)
	select {
	case errorMails <- struct{}{}:
	default:
		return
	}
	go func() {
		defer func() { <-errorMails }()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := MailAdmins(ctx, subject, text); err != nil {
			slog.Warn("could not mail the server error to the admins", "error", err)
		}
	}()
}
