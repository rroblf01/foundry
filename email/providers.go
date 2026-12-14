package email

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
)

// HTTPClient is the subset of http.Client used by HTTP email providers.
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

func providerClient(client HTTPClient) HTTPClient {
	if client != nil {
		return client
	}
	return http.DefaultClient
}

func providerRequest(ctx context.Context, method, target string, body io.Reader) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	return request, nil
}

func providerError(provider string, response *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	return fmt.Errorf("email: %s returned %s: %s", provider, response.Status, strings.TrimSpace(string(body)))
}

func recipientEmails(message *Message) (to, cc, bcc []string, err error) {
	for _, raw := range message.To {
		address, err := mailAddress(raw)
		if err != nil {
			return nil, nil, nil, err
		}
		to = append(to, address)
	}
	for _, raw := range message.Cc {
		address, err := mailAddress(raw)
		if err != nil {
			return nil, nil, nil, err
		}
		cc = append(cc, address)
	}
	for _, raw := range message.Bcc {
		address, err := mailAddress(raw)
		if err != nil {
			return nil, nil, nil, err
		}
		bcc = append(bcc, address)
	}
	return to, cc, bcc, nil
}

func senderEmail(message *Message) (string, error) {
	return mailAddress(message.From)
}

// SendGrid sends email through the SendGrid v3 API.
type SendGrid struct {
	APIKey   string
	Endpoint string
	Client   HTTPClient
}

// Send implements Backend.
func (s *SendGrid) Send(ctx context.Context, message *Message) error {
	if s == nil || s.APIKey == "" {
		return errors.New("email: SendGrid API key is required")
	}
	if err := message.Validate(); err != nil {
		return err
	}
	to, cc, bcc, err := recipientEmails(message)
	if err != nil {
		return err
	}
	from, err := senderEmail(message)
	if err != nil {
		return err
	}
	personalization := map[string]any{
		"to": emailObjects(to),
	}
	if len(cc) > 0 {
		personalization["cc"] = emailObjects(cc)
	}
	if len(bcc) > 0 {
		personalization["bcc"] = emailObjects(bcc)
	}
	content := []map[string]any{}
	if message.Text != "" {
		content = append(content, map[string]any{"type": "text/plain", "value": message.Text})
	}
	if message.HTML != "" {
		content = append(content, map[string]any{"type": "text/html", "value": message.HTML})
	}
	payload := map[string]any{
		"personalizations": []any{personalization},
		"from":             map[string]any{"email": from},
		"subject":          message.Subject,
		"content":          content,
	}
	if len(message.ReplyTo) > 0 {
		reply, err := mailAddress(message.ReplyTo[0])
		if err != nil {
			return err
		}
		payload["reply_to"] = map[string]any{"email": reply}
	}
	if len(message.Attachments) > 0 {
		attachments := make([]map[string]any, 0, len(message.Attachments))
		for _, attachment := range message.Attachments {
			attachments = append(attachments, map[string]any{
				"content":  base64.StdEncoding.EncodeToString(attachment.Data),
				"filename": attachment.Filename,
				"type":     attachmentContentType(attachment),
			})
		}
		payload["attachments"] = attachments
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	endpoint := s.Endpoint
	if endpoint == "" {
		endpoint = "https://api.sendgrid.com/v3/mail/send"
	}
	request, err := providerRequest(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+s.APIKey)
	request.Header.Set("Content-Type", "application/json")
	return providerSend("SendGrid", providerClient(s.Client), request)
}

// Mailgun sends email through the Mailgun messages API.
type Mailgun struct {
	APIKey   string
	Domain   string
	Endpoint string
	Client   HTTPClient
}

// Send implements Backend.
func (m *Mailgun) Send(ctx context.Context, message *Message) error {
	if m == nil || m.APIKey == "" || m.Domain == "" {
		return errors.New("email: Mailgun API key and domain are required")
	}
	if err := message.Validate(); err != nil {
		return err
	}
	to, cc, bcc, err := recipientEmails(message)
	if err != nil {
		return err
	}
	from, err := senderEmail(message)
	if err != nil {
		return err
	}
	endpoint := m.Endpoint
	if endpoint == "" {
		endpoint = "https://api.mailgun.net"
	}
	target := strings.TrimSuffix(endpoint, "/") + "/v3/" + url.PathEscape(m.Domain) + "/messages"
	values := url.Values{}
	values.Set("from", from)
	for _, address := range to {
		values.Add("to", address)
	}
	for _, address := range cc {
		values.Add("cc", address)
	}
	for _, address := range bcc {
		values.Add("bcc", address)
	}
	values.Set("subject", message.Subject)
	if message.Text != "" {
		values.Set("text", message.Text)
	}
	if message.HTML != "" {
		values.Set("html", message.HTML)
	}
	if len(message.ReplyTo) > 0 {
		reply, err := mailAddress(message.ReplyTo[0])
		if err != nil {
			return err
		}
		values.Set("h:Reply-To", reply)
	}
	var body io.Reader
	contentType := ""
	if len(message.Attachments) == 0 {
		body = strings.NewReader(values.Encode())
		contentType = "application/x-www-form-urlencoded"
	} else {
		buffer := &bytes.Buffer{}
		writer := multipart.NewWriter(buffer)
		for key, list := range values {
			for _, value := range list {
				if err := writer.WriteField(key, value); err != nil {
					return err
				}
			}
		}
		for _, attachment := range message.Attachments {
			part, err := writer.CreateFormFile("attachment", attachment.Filename)
			if err != nil {
				return err
			}
			if _, err := part.Write(attachment.Data); err != nil {
				return err
			}
		}
		if err := writer.Close(); err != nil {
			return err
		}
		body = buffer
		contentType = writer.FormDataContentType()
	}
	request, err := providerRequest(ctx, http.MethodPost, target, body)
	if err != nil {
		return err
	}
	request.SetBasicAuth("api", m.APIKey)
	request.Header.Set("Content-Type", contentType)
	return providerSend("Mailgun", providerClient(m.Client), request)
}

// Postmark sends email through the Postmark API.
type Postmark struct {
	ServerToken string
	Endpoint    string
	Client      HTTPClient
}

// Send implements Backend.
func (p *Postmark) Send(ctx context.Context, message *Message) error {
	if p == nil || p.ServerToken == "" {
		return errors.New("email: Postmark server token is required")
	}
	if err := message.Validate(); err != nil {
		return err
	}
	to, cc, bcc, err := recipientEmails(message)
	if err != nil {
		return err
	}
	from, err := senderEmail(message)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"From":     from,
		"To":       strings.Join(to, ", "),
		"Subject":  message.Subject,
		"TextBody": message.Text,
		"HtmlBody": message.HTML,
	}
	if len(cc) > 0 {
		payload["Cc"] = strings.Join(cc, ", ")
	}
	if len(bcc) > 0 {
		payload["Bcc"] = strings.Join(bcc, ", ")
	}
	if len(message.ReplyTo) > 0 {
		reply, err := mailAddress(message.ReplyTo[0])
		if err != nil {
			return err
		}
		payload["ReplyTo"] = reply
	}
	if len(message.Attachments) > 0 {
		attachments := make([]map[string]any, 0, len(message.Attachments))
		for _, attachment := range message.Attachments {
			attachments = append(attachments, map[string]any{
				"Name":        attachment.Filename,
				"Content":     base64.StdEncoding.EncodeToString(attachment.Data),
				"ContentType": attachmentContentType(attachment),
			})
		}
		payload["Attachments"] = attachments
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	endpoint := p.Endpoint
	if endpoint == "" {
		endpoint = "https://api.postmarkapp.com/email"
	}
	request, err := providerRequest(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("X-Postmark-Server-Token", p.ServerToken)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	return providerSend("Postmark", providerClient(p.Client), request)
}

func providerSend(provider string, client HTTPClient, request *http.Request) error {
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return providerError(provider, response)
	}
	return nil
}

func emailObjects(addresses []string) []map[string]any {
	out := make([]map[string]any, len(addresses))
	for i, address := range addresses {
		out[i] = map[string]any{"email": address}
	}
	return out
}

func attachmentContentType(attachment Attachment) string {
	if attachment.ContentType != "" {
		return attachment.ContentType
	}
	return "application/octet-stream"
}
