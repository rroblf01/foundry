package email

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/conf"
	"github.com/rroblf01/foundry/templates"
)

func TestMessageEncoding(t *testing.T) {
	message := &Message{
		From:    "Sender Name <sender@example.com>",
		To:      []string{"one@example.com"},
		Cc:      []string{"two@example.com"},
		Bcc:     []string{"secret@example.com"},
		Subject: "Hello world",
		Text:    "First line\nSecond line",
		Headers: map[string]string{"X-Test": "yes"},
	}
	encoded, err := message.Encode()
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	for _, want := range []string{
		`From: "Sender Name" <sender@example.com>`,
		"To: one@example.com, two@example.com",
		"Subject: Hello world",
		"X-Test: yes",
		"Content-Type: text/plain",
		"First line",
		"Second line",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("encoded message missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "secret@example.com") {
		t.Error("Bcc leaked into headers")
	}
	if len(message.Recipients()) != 3 {
		t.Errorf("recipients = %v", message.Recipients())
	}
}

func TestMultipartMessage(t *testing.T) {
	message := &Message{
		From:    "sender@example.com",
		To:      []string{"one@example.com"},
		Subject: "Unicode: café",
		Text:    "plain body",
		HTML:    "<p>html body</p>",
	}
	encoded, err := message.Encode()
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	if !strings.Contains(text, "multipart/alternative") || !strings.Contains(text, "text/html") {
		t.Fatalf("not multipart:\n%s", text)
	}
	if !strings.Contains(text, "plain body") || !strings.Contains(text, "html body") {
		t.Errorf("bodies missing:\n%s", text)
	}
	if !strings.Contains(text, "Subject: =?utf-8?") {
		t.Errorf("unicode subject not encoded: %s", firstLine(text, "Subject:"))
	}
}

func TestMessageValidation(t *testing.T) {
	if err := (&Message{From: "a@example.com", To: []string{"b@example.com"}}).Validate(); err == nil {
		t.Error("empty body accepted")
	}
	if err := (&Message{To: []string{"b@example.com"}, Text: "x"}).Validate(); err == nil {
		t.Error("missing From accepted")
	}
	bad := &Message{From: "a@example.com", To: []string{"b@example.com"}, Text: "x",
		Headers: map[string]string{"X-Bad": "value\r\nInjected: yes"}}
	if err := bad.Validate(); err == nil {
		t.Error("header injection accepted")
	}
	badRecipient := &Message{From: "a@example.com", To: []string{"not an address"}, Text: "x"}
	if _, err := badRecipient.Encode(); err == nil {
		t.Error("invalid recipient accepted")
	}
}

func TestLocmemAndSendDefaults(t *testing.T) {
	outbox := &LocmemBackend{}
	previous := DefaultBackend
	SetBackend(outbox)
	defer SetBackend(previous)

	if err := SendMail(context.Background(), "Hi", "Body", "", "one@example.com"); err != nil {
		t.Fatal(err)
	}
	messages := outbox.Messages()
	if len(messages) != 1 {
		t.Fatalf("outbox = %d", len(messages))
	}
	if messages[0].From == "" || messages[0].From != DefaultFrom() {
		t.Errorf("From = %q", messages[0].From)
	}
	messages[0].Subject = "mutated"
	if outbox.Messages()[0].Subject != "Hi" {
		t.Error("outbox does not copy messages")
	}
	outbox.Clear()
	if len(outbox.Messages()) != 0 {
		t.Error("Clear did not empty the outbox")
	}
}

func TestConsoleBackend(t *testing.T) {
	var buffer bytes.Buffer
	backend := &ConsoleBackend{Writer: &buffer}
	if err := backend.Send(context.Background(), &Message{
		From: "a@example.com", To: []string{"b@example.com"}, Subject: "Console", Text: "hello",
	}); err != nil {
		t.Fatal(err)
	}
	output := buffer.String()
	if !strings.Contains(output, "Subject: Console") || !strings.Contains(output, "hello") {
		t.Fatalf("console output = %q", output)
	}
}

func TestSendTemplated(t *testing.T) {
	outbox := &LocmemBackend{}
	previous := DefaultBackend
	SetBackend(outbox)
	defer SetBackend(previous)

	err := SendTemplated(context.Background(), TemplatedMessage{
		To:      []string{"one@example.com"},
		Subject: "Hello {{ name }}",
		Text:    "Open {{ url }} for {{ name }}.",
		Context: templates.D{"name": "Alice", "url": "https://example.com/reset"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(outbox.Messages()) != 1 {
		t.Fatalf("outbox = %d", len(outbox.Messages()))
	}
	message := outbox.Messages()[0]
	if message.Subject != "Hello Alice" {
		t.Errorf("subject = %q", message.Subject)
	}
	if message.Text != "Open https://example.com/reset for Alice." {
		t.Errorf("text = %q", message.Text)
	}
}

func TestBackendFromSettings(t *testing.T) {
	console, err := BackendFromSettings(&conf.Settings{EmailBackend: "console"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := console.(*ConsoleBackend); !ok {
		t.Fatalf("console backend = %T", console)
	}
	locmem, err := BackendFromSettings(&conf.Settings{EmailBackend: "locmem"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := locmem.(*LocmemBackend); !ok {
		t.Fatalf("locmem backend = %T", locmem)
	}
	smtpBackend, err := BackendFromSettings(&conf.Settings{
		EmailBackend: "smtp", EmailHost: "mail.example.com", EmailPort: 2525,
		EmailUsername: "user", EmailPassword: "secret", EmailUseTLS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	smtp, ok := smtpBackend.(*SMTPBackend)
	if !ok || smtp.Host != "mail.example.com" || smtp.Port != 2525 || !smtp.UseTLS {
		t.Fatalf("smtp backend = %#v", smtpBackend)
	}
	if _, err := BackendFromSettings(&conf.Settings{EmailBackend: "smtp"}); err == nil {
		t.Error("SMTP backend without host accepted")
	}
	if _, err := BackendFromSettings(&conf.Settings{EmailBackend: "carrier-pigeon"}); err == nil {
		t.Error("unknown backend accepted")
	}
}

func firstLine(text, prefix string) string {
	for _, line := range strings.Split(text, "\r\n") {
		if strings.HasPrefix(line, prefix) {
			return line
		}
	}
	return ""
}

func TestMessageAttachments(t *testing.T) {
	message := &Message{
		From:    "sender@example.com",
		To:      []string{"one@example.com"},
		Subject: "Attachment",
		Text:    "body",
		Attachments: []Attachment{
			{Filename: "report.txt", ContentType: "text/plain", Data: []byte("hello attachment")},
			{Filename: "data.bin", Data: []byte{0x00, 0x01, 0x02}},
		},
	}
	encoded, err := message.Encode()
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	for _, want := range []string{
		"multipart/mixed",
		"filename=report.txt",
		"filename=data.bin",
		"application/octet-stream",
		"Content-Transfer-Encoding: base64",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("encoded message missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "aGVsbG8gYXR0YWNobWVudA==") {
		t.Errorf("attachment data not base64 encoded:\n%s", text)
	}
	if !strings.Contains(text, "body") {
		t.Errorf("body missing:\n%s", text)
	}
	if err := (&Message{From: "a@example.com", To: []string{"b@example.com"}, Text: "x",
		Attachments: []Attachment{{Filename: "bad\r\nname"}}}).Validate(); err == nil {
		t.Error("invalid attachment filename accepted")
	}
}

type failingBackend struct{ err error }

func (b failingBackend) Send(context.Context, *Message) error { return b.err }

func TestSendFailSilently(t *testing.T) {
	previous := DefaultBackend
	t.Cleanup(func() { SetBackend(previous) })
	SetBackend(failingBackend{err: errors.New("smtp down")})
	message := &Message{From: "a@example.com", To: []string{"b@example.com"}, Text: "x"}
	if err := Send(context.Background(), message); err == nil {
		t.Fatal("delivery error was not returned")
	}
	if err := SendWithOptions(context.Background(), message, SendOptions{FailSilently: true}); err != nil {
		t.Fatalf("explicit FailSilently = %v", err)
	}
	if err := SendMailWithOptions(context.Background(), "subject", "text", "a@example.com", SendOptions{FailSilently: true}, "b@example.com"); err != nil {
		t.Fatalf("SendMailWithOptions = %v", err)
	}
	settings := conf.Settings{
		SecretKey: strings.Repeat("k", 32), Debug: true,
		Databases:         map[string]conf.Database{"default": {Engine: conf.EngineSQLite, Name: ":memory:"}},
		EmailFailSilently: true,
	}
	if err := conf.Configure(settings); err != nil {
		t.Fatal(err)
	}
	settings.EmailFailSilently = false
	t.Cleanup(func() { _ = conf.Configure(settings) })
	if err := Send(context.Background(), message); err != nil {
		t.Fatalf("settings FailSilently = %v", err)
	}
}
