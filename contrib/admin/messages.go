package admin

import (
	"github.com/rroblf01/foundry/contrib/auth"
	"github.com/rroblf01/foundry/messages"
	"github.com/rroblf01/foundry/web"
)

func (admin *ModelAdmin) messageUser(r *web.Request, user *auth.User, level, text string) {
	if admin.Options.MessageUser != nil {
		admin.Options.MessageUser(r, user, level, text)
		return
	}
	messages.Add(r.Request, level, text)
}
