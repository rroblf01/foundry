package email

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func providerMessage() *Message {
	return &Message{
		From:    "Sender <sender@example.com>",
		To:      []string{"to@example.com"},
		Cc:      []string{"cc@example.com"},
		Bcc:     []string{"bcc@example.com"},
		Subject: "Hello",
		Text:    "plain",
		HTML:    "<b>html</b>",
		ReplyTo: []string{"reply@example.com"},
		Attachments: []Attachment{{
			Filename: "file.txt", ContentType: "text/plain", Data: []byte("data"),
		}},
	}
}

func TestSendGridProvider(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	provider := &SendGrid{APIKey: "key", Endpoint: server.URL}
	if err := provider.Send(context.Background(), providerMessage()); err != nil {
		t.Fatal(err)
	}
	personalizations := payload["personalizations"].([]any)[0].(map[string]any)
	to := personalizations["to"].([]any)[0].(map[string]any)["email"]
	if to != "to@example.com" || payload["subject"] != "Hello" {
		t.Fatalf("payload = %+v", payload)
	}
	content := payload["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("content = %+v", content)
	}
	if payload["attachments"] == nil {
		t.Fatal("attachments missing")
	}
}

func TestMailgunProvider(t *testing.T) {
	var form map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "api" || pass != "key" {
			t.Errorf("basic auth = %q %q %v", user, pass, ok)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse: %v", err)
		}
		form = r.MultipartForm.Value
		if len(r.MultipartForm.File["attachment"]) != 1 {
			t.Errorf("attachments = %v", r.MultipartForm.File)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	provider := &Mailgun{APIKey: "key", Domain: "example.com", Endpoint: server.URL}
	if err := provider.Send(context.Background(), providerMessage()); err != nil {
		t.Fatal(err)
	}
	if form["to"][0] != "to@example.com" || form["subject"][0] != "Hello" || form["h:Reply-To"][0] != "reply@example.com" {
		t.Fatalf("form = %+v", form)
	}
}

func TestPostmarkProvider(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Postmark-Server-Token") != "token" {
			t.Errorf("token = %q", r.Header.Get("X-Postmark-Server-Token"))
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	provider := &Postmark{ServerToken: "token", Endpoint: server.URL}
	if err := provider.Send(context.Background(), providerMessage()); err != nil {
		t.Fatal(err)
	}
	if payload["To"] != "to@example.com" || payload["Subject"] != "Hello" || payload["ReplyTo"] != "reply@example.com" {
		t.Fatalf("payload = %+v", payload)
	}
	if payload["Attachments"] == nil {
		t.Fatal("attachments missing")
	}
}

func TestProviderErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer server.Close()
	if err := (&SendGrid{APIKey: "key", Endpoint: server.URL}).Send(context.Background(), providerMessage()); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("sendgrid error = %v", err)
	}
	if err := (&Postmark{ServerToken: "token", Endpoint: server.URL}).Send(context.Background(), providerMessage()); err == nil {
		t.Fatal("postmark error missing")
	}
	if err := (&SendGrid{}).Send(context.Background(), providerMessage()); err == nil {
		t.Fatal("empty API key accepted")
	}
	if err := (&Mailgun{APIKey: "key"}).Send(context.Background(), providerMessage()); err == nil {
		t.Fatal("empty domain accepted")
	}
	bad := &Message{From: "a@example.com", To: []string{"b@example.com"}}
	if err := (&SendGrid{APIKey: "key", Endpoint: server.URL}).Send(context.Background(), bad); err == nil {
		t.Fatal("message without body accepted")
	}
}
