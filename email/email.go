// Package email implements Django-style outgoing mail: message encoding,
// console, SMTP and in-memory backends, and templated sending.
package email

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// DefaultFromEmail is used when a message does not set From.
var DefaultFromEmail = "webmaster@localhost"

// Attachment is one file attached to a message.
type Attachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

// Message is an outgoing email.
type Message struct {
	From    string
	To      []string
	Cc      []string
	Bcc     []string
	Subject string
	Text    string
	HTML    string
	Headers map[string]string
	ReplyTo []string
	// MessageID sets the Message-ID header. When empty, Encode generates a
	// unique value.
	MessageID   string
	Attachments []Attachment
}

// Validate checks that the message has a sender and at least one recipient.
func (m *Message) Validate() error {
	if m == nil {
		return errors.New("email: message is nil")
	}
	if strings.TrimSpace(m.From) == "" {
		return errors.New("email: From is required")
	}
	if _, err := mail.ParseAddress(m.From); err != nil {
		return fmt.Errorf("email: invalid From address: %w", err)
	}
	if len(m.Recipients()) == 0 {
		return errors.New("email: at least one recipient is required")
	}
	if m.Text == "" && m.HTML == "" {
		return errors.New("email: message has no body")
	}
	seenHeaders := make(map[string]bool, len(m.Headers))
	for header, value := range m.Headers {
		if err := validateHeader(header, value); err != nil {
			return err
		}
		canonical := strings.ToLower(header)
		if seenHeaders[canonical] {
			return fmt.Errorf("email: duplicate header %q", header)
		}
		seenHeaders[canonical] = true
	}
	for _, address := range m.ReplyTo {
		if strings.TrimSpace(address) == "" {
			return errors.New("email: empty Reply-To address")
		}
		if _, err := mail.ParseAddress(address); err != nil {
			return fmt.Errorf("email: invalid Reply-To address %q: %w", address, err)
		}
	}
	if err := validateMessageID(m.MessageID); err != nil {
		return err
	}
	for _, attachment := range m.Attachments {
		if strings.TrimSpace(attachment.Filename) == "" ||
			strings.ContainsAny(attachment.Filename, "\r\n") ||
			strings.ContainsAny(attachment.ContentType, "\r\n") {
			return errors.New("email: invalid attachment")
		}
	}
	return nil
}

// Recipients returns every envelope recipient (To, Cc and Bcc), de-duplicated.
func (m *Message) Recipients() []string {
	seen := make(map[string]bool)
	var out []string
	for _, group := range [][]string{m.To, m.Cc, m.Bcc} {
		for _, address := range group {
			address = strings.TrimSpace(address)
			if address == "" || seen[strings.ToLower(address)] {
				continue
			}
			seen[strings.ToLower(address)] = true
			out = append(out, address)
		}
	}
	return out
}

// Encode renders the message as RFC 5322 bytes. Bcc is never written to the
// headers.
func (m *Message) Encode() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	from, err := mail.ParseAddress(m.From)
	if err != nil {
		return nil, fmt.Errorf("email: invalid From address: %w", err)
	}
	to, err := formatAddresses(append(append([]string(nil), m.To...), m.Cc...))
	if err != nil {
		return nil, err
	}
	for _, address := range append(append([]string(nil), m.To...), m.Cc...) {
		if _, err := mail.ParseAddress(address); err != nil {
			return nil, fmt.Errorf("email: invalid recipient %q: %w", address, err)
		}
	}
	for _, address := range m.Bcc {
		if _, err := mail.ParseAddress(address); err != nil {
			return nil, fmt.Errorf("email: invalid recipient %q: %w", address, err)
		}
	}

	var buffer bytes.Buffer
	writeHeader(&buffer, "From", renderAddress(from))
	if len(to) == 0 {
		writeHeader(&buffer, "To", "undisclosed-recipients:;")
	} else {
		writeHeader(&buffer, "To", to)
	}
	if len(m.ReplyTo) > 0 {
		replyTo, err := formatAddresses(m.ReplyTo)
		if err != nil {
			return nil, err
		}
		writeHeader(&buffer, "Reply-To", replyTo)
	}
	writeHeader(&buffer, "Subject", encodeSubject(m.Subject))
	writeHeader(&buffer, "Date", time.Now().Format(time.RFC1123Z))
	messageID, err := m.messageID()
	if err != nil {
		return nil, err
	}
	writeHeader(&buffer, "Message-ID", messageID)
	writeHeader(&buffer, "MIME-Version", "1.0")

	headers := make([]string, 0, len(m.Headers))
	for header := range m.Headers {
		headers = append(headers, header)
	}
	sort.Strings(headers)
	for _, header := range headers {
		writeHeader(&buffer, header, encodeHeaderValue(m.Headers[header]))
	}

	if len(m.Attachments) == 0 {
		switch {
		case m.Text != "" && m.HTML != "":
			if err := writeAlternative(&buffer, m.Text, m.HTML); err != nil {
				return nil, err
			}
		case m.HTML != "":
			writeHeader(&buffer, "Content-Type", `text/html; charset="utf-8"`)
			writeHeader(&buffer, "Content-Transfer-Encoding", "quoted-printable")
			buffer.WriteString("\r\n")
			if err := writeQuotedPrintable(&buffer, m.HTML); err != nil {
				return nil, err
			}
		default:
			writeHeader(&buffer, "Content-Type", `text/plain; charset="utf-8"`)
			writeHeader(&buffer, "Content-Transfer-Encoding", "quoted-printable")
			buffer.WriteString("\r\n")
			if err := writeQuotedPrintable(&buffer, m.Text); err != nil {
				return nil, err
			}
		}
		return buffer.Bytes(), nil
	}

	writer := multipart.NewWriter(&buffer)
	writeHeader(&buffer, "Content-Type", `multipart/mixed; boundary="`+writer.Boundary()+`"`)
	buffer.WriteString("\r\n")
	if err := writeBodyPart(writer, m); err != nil {
		return nil, err
	}
	for _, attachment := range m.Attachments {
		contentType := attachment.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		header := textproto.MIMEHeader{}
		header.Set("Content-Type", mime.FormatMediaType(contentType, map[string]string{"name": attachment.Filename}))
		header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": attachment.Filename}))
		header.Set("Content-Transfer-Encoding", "base64")
		part, err := writer.CreatePart(header)
		if err != nil {
			return nil, err
		}
		encoder := base64.NewEncoder(base64.StdEncoding, part)
		if _, err := encoder.Write(attachment.Data); err != nil {
			return nil, err
		}
		if err := encoder.Close(); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// Sender returns the bare envelope sender address.
func (m *Message) Sender() (string, error) {
	address, err := mail.ParseAddress(m.From)
	if err != nil {
		return "", fmt.Errorf("email: invalid From address: %w", err)
	}
	return address.Address, nil
}

func writeBodyPart(writer *multipart.Writer, message *Message) error {
	if message.Text != "" && message.HTML != "" {
		var body bytes.Buffer
		nested := multipart.NewWriter(&body)
		header := textproto.MIMEHeader{}
		header.Set("Content-Type", `multipart/alternative; boundary="`+nested.Boundary()+`"`)
		part, err := writer.CreatePart(header)
		if err != nil {
			return err
		}
		if err := writePart(nested, `text/plain; charset="utf-8"`, message.Text); err != nil {
			return err
		}
		if err := writePart(nested, `text/html; charset="utf-8"`, message.HTML); err != nil {
			return err
		}
		if err := nested.Close(); err != nil {
			return err
		}
		_, err = part.Write(body.Bytes())
		return err
	}
	contentType := `text/plain; charset="utf-8"`
	body := message.Text
	if message.HTML != "" {
		contentType = `text/html; charset="utf-8"`
		body = message.HTML
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Type", contentType)
	header.Set("Content-Transfer-Encoding", "quoted-printable")
	part, err := writer.CreatePart(header)
	if err != nil {
		return err
	}
	return writeQuotedPrintable(part, body)
}

func writeAlternative(buffer *bytes.Buffer, text, html string) error {
	writer := multipart.NewWriter(buffer)
	writeHeader(buffer, "Content-Type", `multipart/alternative; boundary="`+writer.Boundary()+`"`)
	buffer.WriteString("\r\n")
	if err := writePart(writer, `text/plain; charset="utf-8"`, text); err != nil {
		return err
	}
	if err := writePart(writer, `text/html; charset="utf-8"`, html); err != nil {
		return err
	}
	return writer.Close()
}

func writePart(writer *multipart.Writer, contentType, body string) error {
	header := textproto.MIMEHeader{}
	header.Set("Content-Type", contentType)
	header.Set("Content-Transfer-Encoding", "quoted-printable")
	part, err := writer.CreatePart(header)
	if err != nil {
		return err
	}
	return writeQuotedPrintable(part, body)
}

type stringWriter interface {
	Write([]byte) (int, error)
}

func writeQuotedPrintable(writer stringWriter, body string) error {
	quoted := quotedprintable.NewWriter(writer)
	if _, err := quoted.Write([]byte(body)); err != nil {
		return err
	}
	return quoted.Close()
}

func validateHeader(name, value string) error {
	if name == "" || name != strings.TrimSpace(name) || !validHeaderName(name) {
		return fmt.Errorf("email: invalid header name %q", name)
	}
	if reservedHeader(name) {
		return fmt.Errorf("email: header %q is managed by Message", name)
	}
	if !utf8.ValidString(value) {
		return fmt.Errorf("email: header %q has invalid UTF-8", name)
	}
	for _, r := range value {
		if r == '\r' || r == '\n' || r == 0 || (r < 0x20 && r != '\t') || r == 0x7f {
			return fmt.Errorf("email: invalid header value for %q", name)
		}
	}
	return nil
}

func validHeaderName(name string) bool {
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c < 33 || c > 126 || c == ':' {
			return false
		}
	}
	return true
}

func reservedHeader(name string) bool {
	switch strings.ToLower(name) {
	case "from", "to", "cc", "bcc", "subject", "date", "mime-version",
		"content-type", "content-transfer-encoding", "reply-to", "message-id":
		return true
	}
	return false
}

func encodeHeaderValue(value string) string {
	for i := 0; i < len(value); i++ {
		if value[i] < 0x20 || value[i] > 0x7e {
			return mime.QEncoding.Encode("utf-8", value)
		}
	}
	return value
}

func validateMessageID(id string) error {
	if id == "" {
		return nil
	}
	if !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, ">") || len(id) < 4 {
		return fmt.Errorf("email: invalid Message-ID %q", id)
	}
	inner := id[1 : len(id)-1]
	if strings.ContainsAny(inner, "<> \t\r\n") || strings.Count(inner, "@") != 1 {
		return fmt.Errorf("email: invalid Message-ID %q", id)
	}
	return nil
}

func (m *Message) messageID() (string, error) {
	if m.MessageID != "" {
		return m.MessageID, nil
	}
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		host = "localhost"
	}
	host = strings.Map(func(r rune) rune {
		if r <= ' ' || r == '@' || r == '<' || r == '>' {
			return -1
		}
		return r
	}, host)
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("email: generate Message-ID: %w", err)
	}
	return fmt.Sprintf("<%d.%d.%s@%s>", time.Now().UnixNano(), os.Getpid(), hex.EncodeToString(random), host), nil
}

func writeHeader(buffer *bytes.Buffer, name, value string) {
	buffer.WriteString(name)
	buffer.WriteString(": ")
	buffer.WriteString(strings.ReplaceAll(value, "\n", " "))
	buffer.WriteString("\r\n")
}

func formatAddresses(addresses []string) (string, error) {
	formatted := make([]string, 0, len(addresses))
	for _, raw := range addresses {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		address, err := mail.ParseAddress(raw)
		if err != nil {
			return "", fmt.Errorf("email: invalid recipient %q: %w", raw, err)
		}
		formatted = append(formatted, renderAddress(address))
	}
	return strings.Join(formatted, ", "), nil
}

func renderAddress(address *mail.Address) string {
	if address == nil {
		return ""
	}
	if address.Name == "" {
		return address.Address
	}
	return address.String()
}

func encodeSubject(subject string) string {
	subject = strings.ReplaceAll(strings.ReplaceAll(subject, "\r", " "), "\n", " ")
	ascii := true
	for i := 0; i < len(subject); i++ {
		if subject[i] < 0x20 || subject[i] > 0x7e {
			ascii = false
			break
		}
	}
	if ascii {
		return subject
	}
	return mime.QEncoding.Encode("utf-8", subject)
}
