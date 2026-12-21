package files

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestInMemoryStorage(t *testing.T) {
	storage := NewInMemoryStorage()
	name, err := storage.Save("docs/readme.txt", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if name != "docs/readme.txt" || !storage.Exists(name) {
		t.Fatalf("saved name = %q", name)
	}
	reader, err := storage.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(reader)
	reader.Close()
	if string(data) != "hello" {
		t.Fatalf("content = %q", data)
	}
	again, err := storage.Save("docs/readme.txt", strings.NewReader("second"))
	if err != nil {
		t.Fatal(err)
	}
	if again == name {
		t.Fatal("existing file was overwritten")
	}
	if !strings.HasPrefix(again, "docs/readme_") {
		t.Errorf("available name = %q", again)
	}
	if got := storage.URL("docs/readme.txt"); got != "/docs/readme.txt" {
		t.Errorf("URL = %q", got)
	}
	storage.BaseURL = "https://cdn.example.com/media"
	if got := storage.URL("docs/readme.txt"); got != "https://cdn.example.com/media/docs/readme.txt" {
		t.Errorf("URL with base = %q", got)
	}
	if err := storage.Delete(name); err != nil {
		t.Fatal(err)
	}
	if storage.Exists(name) {
		t.Error("file still exists after delete")
	}
	if err := storage.Delete(name); err != nil {
		t.Errorf("deleting a missing file: %v", err)
	}
}

func TestFileSystemStorage(t *testing.T) {
	root := t.TempDir()
	storage := NewFileSystemStorage(root, "/media/")
	name, err := storage.Save("photos/a.txt", strings.NewReader("content"))
	if err != nil {
		t.Fatal(err)
	}
	if name != "photos/a.txt" {
		t.Fatalf("name = %q", name)
	}
	path, err := storage.Path(name)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, root) {
		t.Fatalf("path escaped root: %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "content" {
		t.Fatalf("content = %q, %v", data, err)
	}
	if got := storage.URL(name); got != "/media/photos/a.txt" {
		t.Errorf("URL = %q", got)
	}
	other, err := storage.Save("photos/a.txt", strings.NewReader("other"))
	if err != nil {
		t.Fatal(err)
	}
	if other == name || !storage.Exists(other) {
		t.Fatalf("duplicate save = %q", other)
	}
	if err := storage.Delete(other); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Save("../escape.txt", strings.NewReader("bad")); err == nil {
		t.Error("path traversal accepted")
	}
}

func TestUploadedFileAndImages(t *testing.T) {
	storage := NewInMemoryStorage()
	file := NewUploadedFile("hello.txt", "text/plain", []byte("hello"))
	if file.Size != 5 || file.Filename != "hello.txt" {
		t.Fatalf("file = %+v", file)
	}
	buffer := make([]byte, 3)
	if n, err := file.Read(buffer); err != nil || n != 3 || string(buffer) != "hel" {
		t.Fatalf("read = %d %q %v", n, buffer, err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	saved, err := file.Save(storage, "files/hello.txt")
	if err != nil || saved != "files/hello.txt" {
		t.Fatalf("save = %q, %v", saved, err)
	}

	var encoded bytes.Buffer
	imageData := image.NewRGBA(image.Rect(0, 0, 1, 1))
	imageData.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&encoded, imageData); err != nil {
		t.Fatal(err)
	}
	if !IsImage(encoded.Bytes()) {
		t.Error("valid PNG not detected")
	}
	if IsImage([]byte("not an image")) {
		t.Error("text detected as an image")
	}
}

func TestCleanName(t *testing.T) {
	valid := map[string]string{
		"a.txt":      "a.txt",
		"dir/a.txt":  "dir/a.txt",
		"/dir/a.txt": "dir/a.txt",
		"dir/./a":    "dir/a",
	}
	for input, want := range valid {
		got, err := CleanName(input)
		if err != nil || got != want {
			t.Errorf("CleanName(%q) = %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"", ".", "..", "../a", "/../a", "dir/../../a"} {
		if _, err := CleanName(input); err == nil {
			t.Errorf("CleanName(%q) accepted", input)
		}
	}
}

func TestStreamToStorage(t *testing.T) {
	storage := NewInMemoryStorage()
	content := strings.Repeat("streamed-", 1024)
	name, size, err := StreamToStorage(storage, "docs/stream.txt", strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	if name != "docs/stream.txt" || size != int64(len(content)) {
		t.Fatalf("name = %q, size = %d", name, size)
	}
	reader, err := storage.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil || string(data) != content {
		t.Fatalf("content length = %d, err = %v", len(data), err)
	}
}

func TestStreamMultipart(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("attachment", "large.txt")
	if err != nil {
		t.Fatal(err)
	}
	content := strings.Repeat("x", 4096)
	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	header := request.MultipartForm.File["attachment"][0]
	storage := NewInMemoryStorage()
	name, size, err := StreamMultipart(header, storage, "uploads/large.txt")
	if err != nil {
		t.Fatal(err)
	}
	if name != "uploads/large.txt" || size != int64(len(content)) {
		t.Fatalf("name = %q, size = %d", name, size)
	}
	if _, _, err := StreamToStorage(nil, "x", strings.NewReader("x")); err == nil {
		t.Fatal("nil storage accepted")
	}
	if _, _, err := StreamToStorage(storage, "x", nil); err == nil {
		t.Fatal("nil source accepted")
	}
	if _, _, err := StreamMultipart(nil, storage, "x"); err == nil {
		t.Fatal("nil header accepted")
	}
}

func TestFromPartStream(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	partWriter, err := writer.CreateFormFile("attachment", "stream.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := partWriter.Write([]byte("streamed content")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	reader, err := request.MultipartReader()
	if err != nil {
		t.Fatal(err)
	}
	part, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	file, err := FromPartStream(part, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if file.Filename != "stream.txt" || file.Size != int64(len("streamed content")) {
		t.Fatalf("file = %+v", file)
	}
	if string(file.Bytes()) != "streamed content" {
		t.Fatalf("content = %q", file.Bytes())
	}
	tempPath := file.tempPath
	if _, err := os.Stat(tempPath); err != nil {
		t.Fatalf("temp file missing: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temp file still exists: %v", err)
	}
}

func TestFromMultipartLargeSpoolsToDisk(t *testing.T) {
	content := bytes.Repeat([]byte("z"), (1<<20)+1)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("attachment", "large.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	header := request.MultipartForm.File["attachment"][0]
	file, err := FromMultipart(header)
	if err != nil {
		t.Fatal(err)
	}
	if file.file == nil || file.tempPath == "" {
		t.Fatal("large multipart upload was not spooled to a temporary file")
	}
	if file.Size != int64(len(content)) || !bytes.Equal(file.Bytes(), content) {
		t.Fatalf("large upload content mismatch: size=%d", file.Size)
	}
	tempPath := file.tempPath
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temporary upload file still exists: %v", err)
	}
}
