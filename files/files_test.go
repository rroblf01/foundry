package files

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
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
