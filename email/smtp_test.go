package email

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSMTPBackend(t *testing.T) {
	host, port, messages := startFakeSMTP(t)
	backend := &SMTPBackend{Host: host, Port: port, Timeout: 5 * time.Second}
	err := backend.Send(context.Background(), &Message{
		From:    "sender@example.com",
		To:      []string{"one@example.com"},
		Cc:      []string{"two@example.com"},
		Bcc:     []string{"secret@example.com"},
		Subject: "SMTP test",
		Text:    "hello over smtp",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	select {
	case raw := <-messages:
		for _, want := range []string{"Subject: SMTP test", "hello over smtp", "one@example.com", "two@example.com"} {
			if !strings.Contains(raw, want) {
				t.Errorf("message missing %q:\n%s", want, raw)
			}
		}
		if strings.Contains(raw, "secret@example.com") {
			t.Error("Bcc leaked into SMTP message")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SMTP server did not receive a message")
	}
}

func TestSMTPBackendErrors(t *testing.T) {
	if err := (&SMTPBackend{}).Send(context.Background(), &Message{}); err == nil {
		t.Error("missing host accepted")
	}
	backend := &SMTPBackend{Host: "127.0.0.1", Port: 1, Timeout: 200 * time.Millisecond}
	err := backend.Send(context.Background(), &Message{
		From: "a@example.com", To: []string{"b@example.com"}, Text: "x",
	})
	if err == nil {
		t.Error("connection to a closed port succeeded")
	}
}

func startFakeSMTP(t *testing.T) (string, int, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	messages := make(chan string, 1)
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go serveFakeSMTP(connection, messages)
		}
	}()
	address := listener.Addr().(*net.TCPAddr)
	return address.IP.String(), address.Port, messages
}

func serveFakeSMTP(connection net.Conn, messages chan<- string) {
	defer connection.Close()
	reader := bufio.NewReader(connection)
	write := func(line string) { _, _ = connection.Write([]byte(line + "\r\n")) }
	write("220 localhost ESMTP")
	inData := false
	var data strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		if inData {
			if line == ".\r\n" {
				messages <- data.String()
				data.Reset()
				inData = false
				write("250 OK")
				continue
			}
			data.WriteString(line)
			continue
		}
		command := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(command, "EHLO"):
			write("250-localhost")
			write("250-8BITMIME")
			write("250 OK")
		case strings.HasPrefix(command, "HELO"):
			write("250 localhost")
		case strings.HasPrefix(command, "MAIL FROM"):
			write("250 OK")
		case strings.HasPrefix(command, "RCPT TO"):
			write("250 OK")
		case command == "DATA":
			inData = true
			write("354 End data with <CR><LF>.<CR><LF>")
		case command == "RSET":
			write("250 OK")
		case command == "QUIT":
			write("221 Bye")
			return
		default:
			write("250 OK")
		}
	}
}

func TestSMTPBackendReusesConnection(t *testing.T) {
	host, port, messages := startFakeSMTP(t)
	backend := &SMTPBackend{Host: host, Port: port, Timeout: 5 * time.Second}
	collected := make(chan []string, 1)
	go func() {
		var received []string
		for i := 0; i < 2; i++ {
			select {
			case raw := <-messages:
				received = append(received, raw)
			case <-time.After(5 * time.Second):
				collected <- received
				return
			}
		}
		collected <- received
	}()
	err := backend.SendMessages(context.Background(), []*Message{
		{From: "sender@example.com", To: []string{"one@example.com"}, Subject: "first", Text: "one"},
		{From: "sender@example.com", To: []string{"two@example.com"}, Subject: "second", Text: "two"},
	})
	if err != nil {
		t.Fatalf("send messages: %v", err)
	}
	received := <-collected
	if len(received) != 2 {
		t.Fatalf("received %d messages", len(received))
	}
	if !strings.Contains(received[0], "Subject: first") || !strings.Contains(received[1], "Subject: second") {
		t.Fatalf("unexpected messages: %#v", received)
	}
}
