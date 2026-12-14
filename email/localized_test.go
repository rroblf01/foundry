package email

import (
	"context"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/templates"
)

func TestSendTemplatedUsesLocale(t *testing.T) {
	previousBundle := i18n.DefaultBundle
	bundle := i18n.NewBundle("en")
	if err := bundle.LoadPO("es", strings.NewReader(`msgid ""
msgstr "Content-Type: text/plain; charset=UTF-8"

msgid "Reset your password"
msgstr "Restablece tu contraseña"

msgid "Hello"
msgstr "Hola"

msgid "Open the link below."
msgstr "Abre el enlace de abajo."
`)); err != nil {
		t.Fatal(err)
	}
	i18n.SetDefaultBundle(bundle)
	defer i18n.SetDefaultBundle(previousBundle)

	outbox := &LocmemBackend{}
	previousBackend := DefaultBackend
	SetBackend(outbox)
	defer SetBackend(previousBackend)

	ctx := i18n.WithLocale(context.Background(), "es")
	err := SendTemplated(ctx, TemplatedMessage{
		From:    "mailer@example.com",
		To:      []string{"user@example.com"},
		Subject: `{% trans "Reset your password" %}`,
		Text:    `{% trans "Hello" %} {{ name }}. {{ "Open the link below."|trans }}`,
		HTML:    `<p>{{ "Hello"|trans }} {{ name }}</p>`,
		Context: templates.D{"name": "Ana"},
	})
	if err != nil {
		t.Fatal(err)
	}
	messages := outbox.Messages()
	if len(messages) != 1 {
		t.Fatalf("outbox = %d", len(messages))
	}
	message := messages[0]
	if message.Subject != "Restablece tu contraseña" {
		t.Errorf("subject = %q", message.Subject)
	}
	if message.Text != "Hola Ana. Abre el enlace de abajo." {
		t.Errorf("text = %q", message.Text)
	}
	if message.HTML != "<p>Hola Ana</p>" {
		t.Errorf("html = %q", message.HTML)
	}
}

func TestSendTemplatedLocaleFallback(t *testing.T) {
	previousBundle := i18n.DefaultBundle
	i18n.SetDefaultBundle(i18n.NewBundle("en"))
	defer i18n.SetDefaultBundle(previousBundle)

	outbox := &LocmemBackend{}
	previousBackend := DefaultBackend
	SetBackend(outbox)
	defer SetBackend(previousBackend)

	if err := SendTemplated(context.Background(), TemplatedMessage{
		From:    "mailer@example.com",
		To:      []string{"user@example.com"},
		Subject: `{% trans "Hello" %}`,
		Text:    `{{ "Hello"|trans }}`,
	}); err != nil {
		t.Fatal(err)
	}
	message := outbox.Messages()[0]
	if message.Subject != "Hello" || message.Text != "Hello" {
		t.Fatalf("fallback = %q / %q", message.Subject, message.Text)
	}
}
