package email

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSMTPBackendIntegration(t *testing.T) {
	address := os.Getenv("TEST_SMTP_ADDR")
	apiURL := strings.TrimRight(os.Getenv("TEST_SMTP_API_URL"), "/")
	if address == "" || apiURL == "" {
		testenv.Skip(t, "TEST_SMTP_ADDR,TEST_SMTP_API_URL", "set TEST_SMTP_ADDR and TEST_SMTP_API_URL to run Mailpit SMTP integration")
	}
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatalf("invalid TEST_SMTP_ADDR %q: %v", address, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("invalid TEST_SMTP_ADDR port %q: %v", portText, err)
	}
	backend := &SMTPBackend{Host: host, Port: port, Timeout: 10 * time.Second}
	subject := fmt.Sprintf("Foundry SMTP integration %d", time.Now().UnixNano())
	message := &Message{
		From:    "foundry-sender@example.test",
		To:      []string{"foundry-recipient@example.test"},
		Cc:      []string{"foundry-copy@example.test"},
		Bcc:     []string{"foundry-hidden@example.test"},
		Subject: subject,
		Text:    "real SMTP body for integration verification",
		HTML:    "<p>real SMTP <strong>HTML</strong> body</p>",
		Attachments: []Attachment{{
			Filename:    "note.txt",
			ContentType: "text/plain",
			Data:        []byte("attachment-over-real-smtp"),
		}},
	}
	if err := backend.Send(context.Background(), message); err != nil {
		t.Fatalf("SMTP send: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	var raw string
	for time.Now().Before(deadline) {
		response, err := http.Get(apiURL + "/api/v1/messages?limit=100")
		if err != nil {
			t.Fatalf("mailpit list: %v", err)
		}
		body, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil {
			t.Fatalf("mailpit list body: %v", readErr)
		}
		var listing struct {
			Messages []map[string]any `json:"messages"`
		}
		if err := json.Unmarshal(body, &listing); err != nil {
			t.Fatalf("mailpit list JSON: %v\n%s", err, body)
		}
		for _, item := range listing.Messages {
			if stringField(item, "Subject", "subject") != subject {
				continue
			}
			id := stringField(item, "ID", "id")
			if id == "" {
				continue
			}
			rawResponse, err := http.Get(apiURL + "/api/v1/message/" + url.PathEscape(id) + "/raw")
			if err != nil {
				t.Fatalf("mailpit raw endpoint: %v", err)
			}
			rawBytes, readErr := io.ReadAll(rawResponse.Body)
			rawResponse.Body.Close()
			if readErr != nil {
				t.Fatalf("mailpit raw body: %v", readErr)
			}
			if rawResponse.StatusCode != http.StatusOK {
				t.Fatalf("mailpit raw status %d: %s", rawResponse.StatusCode, rawBytes)
			}
			raw = string(rawBytes)
			break
		}
		if raw != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if raw == "" {
		t.Fatalf("Mailpit did not expose message %q", subject)
	}
	for _, want := range []string{
		"foundry-recipient@example.test",
		"foundry-copy@example.test",
		"real SMTP body for integration verification",
		"real SMTP",
		"YXR0YWNobWVudC1vdmVyLXJlYWwtc210cA==",
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("raw SMTP message missing %q:\n%s", want, raw)
		}
	}

}

func stringField(item map[string]any, names ...string) string {
	for _, name := range names {
		if value, ok := item[name]; ok {
			if text, ok := value.(string); ok {
				return text
			}
		}
	}
	return ""
}
