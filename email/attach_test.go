package email

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	message := &Message{}
	if err := message.AttachFile(path); err != nil {
		t.Fatal(err)
	}
	if got := message.Attachments[0]; got.Filename != "notes.txt" || !strings.HasPrefix(got.ContentType, "text/plain") {
		t.Fatalf("attachment = %+v", got)
	}
}
