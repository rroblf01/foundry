package auth

import (
	"fmt"

	"github.com/rroblf01/foundry/v3/signals"
)

// Auth signals mirror Django's user_logged_in, user_logged_out and
// user_login_failed.
var (
	UserLoggedIn    signals.Signal
	UserLoggedOut   signals.Signal
	UserLoginFailed signals.Signal
)

func sendAuthSignal(signal *signals.Signal, sender any, kwargs map[string]any) error {
	errs := signal.Send(sender, kwargs)
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("auth: signal receiver failed: %w", errs[0])
}
