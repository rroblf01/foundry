package email

import (
	"mime"
	"net/http"
	"os"
	"path/filepath"
)

// Attach adds an attachment. An empty content type is guessed from the file
// name and then from the data.
func (m *Message) Attach(filename, contentType string, data []byte) {
	if contentType == "" {
		contentType = mime.TypeByExtension(filepath.Ext(filename))
	}
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	m.Attachments = append(m.Attachments, Attachment{Filename: filename, ContentType: contentType, Data: data})
}

// AttachFile attaches a file from disk under its base name.
func (m *Message) AttachFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	m.Attach(filepath.Base(path), "", data)
	return nil
}
