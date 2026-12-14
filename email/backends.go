package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
)

// Backend delivers an encoded message. Implementations may decrypt TLS, write
// to stdout or hand the message to a test outbox.
type Backend interface {
	Send(ctx context.Context, message *Message) error
}

// ConsoleBackend writes messages to Writer, defaulting to os.Stdout.
type ConsoleBackend struct {
	Writer io.Writer
}

// Send implements Backend.
func (b *ConsoleBackend) Send(ctx context.Context, message *Message) error {
	encoded, err := message.Encode()
	if err != nil {
		return err
	}
	writer := b.Writer
	if writer == nil {
		writer = os.Stdout
	}
	if _, err := writer.Write(encoded); err != nil {
		return err
	}
	if len(encoded) == 0 || encoded[len(encoded)-1] != '\n' {
		_, err = io.WriteString(writer, "\n")
	}
	return err
}

// LocmemBackend keeps sent messages in memory. It is the test equivalent of
// Django's locmem backend.
type LocmemBackend struct {
	mu       sync.Mutex
	messages []*Message
}

// Send implements Backend.
func (b *LocmemBackend) Send(ctx context.Context, message *Message) error {
	clone := cloneMessage(message)
	b.mu.Lock()
	b.messages = append(b.messages, clone)
	b.mu.Unlock()
	return nil
}

// Messages returns a copy of the outbox.
func (b *LocmemBackend) Messages() []*Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]*Message, len(b.messages))
	for i, message := range b.messages {
		out[i] = cloneMessage(message)
	}
	return out
}

// Clear empties the outbox.
func (b *LocmemBackend) Clear() {
	b.mu.Lock()
	b.messages = nil
	b.mu.Unlock()
}

// SMTPBackend delivers messages through SMTP, optionally with STARTTLS or
// implicit TLS and PLAIN authentication.
type SMTPBackend struct {
	Host     string
	Port     int
	Username string
	Password string
	UseTLS   bool
	UseSSL   bool
	Timeout  time.Duration
}

// Send implements Backend.
func (b *SMTPBackend) Send(ctx context.Context, message *Message) error {
	return b.SendMessages(ctx, []*Message{message})
}

// BatchBackend delivers several messages over one backend session.
type BatchBackend interface {
	SendMessages(ctx context.Context, messages []*Message) error
}

// SendMessages delivers messages over a single SMTP connection, reusing the
// greeting, TLS handshake and authentication.
func (b *SMTPBackend) SendMessages(ctx context.Context, messages []*Message) error {
	if strings.TrimSpace(b.Host) == "" {
		return errors.New("email: SMTP host is required")
	}
	if len(messages) == 0 {
		return nil
	}
	port := b.Port
	if port == 0 {
		port = 25
	}
	timeout := b.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	address := net.JoinHostPort(b.Host, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: timeout}
	var connection net.Conn
	var err error
	if b.UseSSL {
		connection, err = tls.DialWithDialer(dialer, "tcp", address, &tls.Config{
			ServerName: b.Host,
			MinVersion: tls.VersionTLS12,
		})
	} else {
		connection, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return fmt.Errorf("email: connect to %s: %w", address, err)
	}
	defer connection.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	} else {
		_ = connection.SetDeadline(time.Now().Add(timeout))
	}

	client, err := smtp.NewClient(connection, b.Host)
	if err != nil {
		return fmt.Errorf("email: SMTP greeting: %w", err)
	}
	defer client.Close()
	if b.UseTLS && !b.UseSSL {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("email: SMTP server does not support STARTTLS")
		}
		if err := client.StartTLS(&tls.Config{
			ServerName: b.Host,
			MinVersion: tls.VersionTLS12,
		}); err != nil {
			return fmt.Errorf("email: STARTTLS: %w", err)
		}
	}
	if b.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", b.Username, b.Password, b.Host)); err != nil {
			return fmt.Errorf("email: SMTP auth: %w", err)
		}
	}
	for _, message := range messages {
		if message == nil {
			return errors.New("email: message is nil")
		}
		if err := sendSMTPMessage(client, message); err != nil {
			return err
		}
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("email: QUIT: %w", err)
	}
	return nil
}

func sendSMTPMessage(client *smtp.Client, message *Message) error {
	sender, err := message.Sender()
	if err != nil {
		return err
	}
	if err := client.Mail(sender); err != nil {
		return fmt.Errorf("email: MAIL FROM: %w", err)
	}
	for _, recipient := range message.Recipients() {
		address, err := mailAddress(recipient)
		if err != nil {
			return err
		}
		if err := client.Rcpt(address); err != nil {
			return fmt.Errorf("email: RCPT TO %s: %w", address, err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("email: DATA: %w", err)
	}
	encoded, err := message.Encode()
	if err != nil {
		_ = writer.Close()
		return err
	}
	if _, err := writer.Write(encoded); err != nil {
		_ = writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("email: finish message: %w", err)
	}
	return nil
}

// DefaultBackend receives Send calls. When nil, the active Settings choose the
// backend (console when settings are not configured). Tests can replace it
// with a LocmemBackend.
var DefaultBackend Backend

// SetBackend installs the backend used by Send.
func SetBackend(backend Backend) {
	DefaultBackend = backend
}

// SendOptions controls delivery behaviour.
type SendOptions struct {
	// FailSilently suppresses delivery errors.
	FailSilently bool
}

// SendWithOptions is Send with explicit delivery options.
func SendWithOptions(ctx context.Context, message *Message, options SendOptions) error {
	err := Send(ctx, message)
	if err != nil && options.FailSilently {
		return nil
	}
	return err
}

// SendMailWithOptions is SendMail with explicit delivery options.
func SendMailWithOptions(ctx context.Context, subject, text, from string, options SendOptions, to ...string) error {
	return SendWithOptions(ctx, &Message{From: from, To: append([]string(nil), to...), Subject: subject, Text: text}, options)
}

// Send delivers message through DefaultBackend, filling in DefaultFromEmail
// and a default subject when needed.
func Send(ctx context.Context, message *Message) error {
	return SendMany(ctx, []*Message{message})
}

// SendMany delivers messages through DefaultBackend. Batch-capable backends
// receive them in one session (SMTP reuses one connection).
func SendMany(ctx context.Context, messages []*Message) error {
	if len(messages) == 0 {
		return nil
	}
	backend := DefaultBackend
	if backend == nil {
		active, err := FromSettings()
		if err != nil {
			return err
		}
		backend = active
	}
	prepared := make([]*Message, 0, len(messages))
	for _, message := range messages {
		if message == nil {
			return errors.New("email: message is nil")
		}
		clone := cloneMessage(message)
		if strings.TrimSpace(clone.From) == "" {
			clone.From = DefaultFrom()
		}
		if strings.TrimSpace(clone.Subject) == "" {
			clone.Subject = "(no subject)"
		}
		prepared = append(prepared, clone)
	}
	var err error
	if batch, ok := backend.(BatchBackend); ok {
		err = batch.SendMessages(ctx, prepared)
	} else {
		for _, message := range prepared {
			if sendErr := backend.Send(ctx, message); sendErr != nil {
				err = sendErr
				break
			}
		}
	}
	if err != nil {
		if settings, ok := conf.Lookup(); ok && settings.EmailFailSilently {
			return nil
		}
	}
	return err
}

// DefaultFrom returns the configured default sender, falling back to
// DefaultFromEmail.
func DefaultFrom() string {
	if settings, ok := conf.Lookup(); ok && strings.TrimSpace(settings.DefaultFromEmail) != "" {
		return settings.DefaultFromEmail
	}
	return DefaultFromEmail
}

// SendMail is the simple send helper: subject, text body, sender and
// recipients.
func SendMail(ctx context.Context, subject, text, from string, to ...string) error {
	return Send(ctx, &Message{
		From: from, To: append([]string(nil), to...), Subject: subject, Text: text,
	})
}

// FromSettings builds the backend described by the active Settings.
func FromSettings() (Backend, error) {
	settings, ok := conf.Lookup()
	if !ok {
		return &ConsoleBackend{}, nil
	}
	return BackendFromSettings(settings)
}

// BackendFromSettings builds a backend from explicit settings.
func BackendFromSettings(settings *conf.Settings) (Backend, error) {
	if settings == nil {
		return &ConsoleBackend{}, nil
	}
	switch strings.ToLower(strings.TrimSpace(settings.EmailBackend)) {
	case "", "console":
		return &ConsoleBackend{}, nil
	case "locmem":
		return &LocmemBackend{}, nil
	case "smtp":
		if settings.EmailHost == "" {
			return nil, errors.New("email: EmailHost is required for the smtp backend")
		}
		return &SMTPBackend{
			Host:     settings.EmailHost,
			Port:     settings.EmailPort,
			Username: settings.EmailUsername,
			Password: settings.EmailPassword,
			UseTLS:   settings.EmailUseTLS,
			UseSSL:   settings.EmailUseSSL,
			Timeout:  settings.EmailTimeout,
		}, nil
	default:
		return nil, fmt.Errorf("email: unknown backend %q", settings.EmailBackend)
	}
}

func cloneMessage(message *Message) *Message {
	if message == nil {
		return nil
	}
	clone := *message
	clone.To = append([]string(nil), message.To...)
	clone.Cc = append([]string(nil), message.Cc...)
	clone.Bcc = append([]string(nil), message.Bcc...)
	if message.Headers != nil {
		clone.Headers = make(map[string]string, len(message.Headers))
		for key, value := range message.Headers {
			clone.Headers[key] = value
		}
	}
	if len(message.Attachments) > 0 {
		clone.Attachments = make([]Attachment, len(message.Attachments))
		for i, attachment := range message.Attachments {
			clone.Attachments[i] = Attachment{
				Filename: attachment.Filename, ContentType: attachment.ContentType,
				Data: append([]byte(nil), attachment.Data...),
			}
		}
	}
	return &clone
}

func mailAddress(raw string) (string, error) {
	address, err := mail.ParseAddress(raw)
	if err != nil {
		return "", fmt.Errorf("email: invalid recipient %q: %w", raw, err)
	}
	return address.Address, nil
}
