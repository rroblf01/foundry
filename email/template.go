package email

import (
	"bytes"
	"context"
	"fmt"

	"github.com/rroblf01/foundry/v2/i18n"
	"github.com/rroblf01/foundry/v2/templates"
)

// TemplatedMessage is a Message whose Subject, Text and HTML fields are
// Foundry templates rendered with Context.
type TemplatedMessage struct {
	From      string
	To        []string
	Cc        []string
	Bcc       []string
	Subject   string
	Text      string
	HTML      string
	Headers   map[string]string
	ReplyTo   []string
	MessageID string
	Context   templates.D
}

// SendTemplated renders the templates and sends the resulting message.
func SendTemplated(ctx context.Context, message TemplatedMessage) error {
	engine := templates.New()
	engine.Translate = func(msgid string) string {
		return i18n.Gettext(ctx, msgid)
	}
	render := func(name, source string) (string, error) {
		if source == "" {
			return "", nil
		}
		var buffer bytes.Buffer
		if err := engine.RenderString(&buffer, name, source, message.Context); err != nil {
			return "", fmt.Errorf("email: render %s: %w", name, err)
		}
		return buffer.String(), nil
	}
	subject, err := render("subject", message.Subject)
	if err != nil {
		return err
	}
	text, err := render("text", message.Text)
	if err != nil {
		return err
	}
	htmlBody, err := render("html", message.HTML)
	if err != nil {
		return err
	}
	return Send(ctx, &Message{
		From:      message.From,
		To:        append([]string(nil), message.To...),
		Cc:        append([]string(nil), message.Cc...),
		Bcc:       append([]string(nil), message.Bcc...),
		Subject:   subject,
		Text:      text,
		HTML:      htmlBody,
		Headers:   message.Headers,
		ReplyTo:   append([]string(nil), message.ReplyTo...),
		MessageID: message.MessageID,
	})
}

// SendTemplateMail is the simple templated helper.
func SendTemplateMail(ctx context.Context, subject, text string, data templates.D, from string, to ...string) error {
	return SendTemplated(ctx, TemplatedMessage{
		From: from, To: append([]string(nil), to...),
		Subject: subject, Text: text, Context: data,
	})
}
