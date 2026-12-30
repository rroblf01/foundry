package files

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type scriptedS3 func(*http.Request) (int, string)

func (s scriptedS3) Do(r *http.Request) (*http.Response, error) {
	code, body := s(r)
	return &http.Response{StatusCode: code, Status: http.StatusText(code), Header: http.Header{"Etag": {`"e"`}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestS3EncodesReservedCharacters(t *testing.T) {
	storage := NewS3Storage("b", "us-east-1", "k", "s")
	storage.BaseURL = ""
	signed, err := storage.PresignedURL("GET", "a b/photo (1)+#?.jpg", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	want := "/a%20b/photo%20%281%29%2B%23%3F.jpg?"
	if !strings.Contains(signed, want) {
		t.Errorf("presigned = %s", signed)
	}
	if got := storage.URL("a b/photo (1)+#?.jpg"); !strings.HasSuffix(got, strings.TrimSuffix(want, "?")) {
		t.Errorf("URL = %s", got)
	}
	var sent string
	storage.Client = scriptedS3(func(r *http.Request) (int, string) {
		sent = r.URL.EscapedPath()
		return http.StatusNoContent, ""
	})
	if err := storage.Delete("x (1).txt"); err != nil || sent != "/x%20%281%29.txt" {
		t.Errorf("sent path = %q, %v", sent, err)
	}
}

func TestS3ReportsFailedCompletion(t *testing.T) {
	storage := NewS3Storage("b", "us-east-1", "k", "s")
	storage.Client = scriptedS3(func(r *http.Request) (int, string) {
		switch {
		case r.Method == http.MethodHead:
			return http.StatusNotFound, ""
		case r.URL.Query().Has("uploads"):
			return http.StatusOK, "<InitiateMultipartUploadResult><UploadId>1</UploadId></InitiateMultipartUploadResult>"
		case r.Method == http.MethodPost:
			return http.StatusOK, "<Error><Code>InternalError</Code></Error>"
		}
		return http.StatusOK, ""
	})
	if _, err := storage.UploadMultipart("a.bin", strings.NewReader("hello"), 0); err == nil {
		t.Fatal("failed completion reported as success")
	}
}

func TestS3DoesNotOverwriteWhenHeadFails(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusServiceUnavailable} {
		storage := NewS3Storage("b", "us-east-1", "k", "s")
		puts := 0
		storage.Client = scriptedS3(func(r *http.Request) (int, string) {
			if r.Method == http.MethodPut {
				puts++
				return http.StatusOK, ""
			}
			return status, ""
		})
		if _, err := storage.Save("existing.txt", strings.NewReader("x")); err == nil || puts != 0 {
			t.Errorf("status %d: err=%v puts=%d", status, err, puts)
		}
	}
}

func TestS3EmptyFileHasLength(t *testing.T) {
	var length int64 = -2
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		length = r.ContentLength
	}))
	defer server.Close()
	storage := NewS3Storage("b", "us-east-1", "k", "s")
	storage.Endpoint = server.URL
	if _, err := storage.Save("empty.txt", strings.NewReader("")); err != nil || length != 0 {
		t.Fatalf("length = %d, %v", length, err)
	}
}

func TestConcurrentSavesGetDistinctNames(t *testing.T) {
	storage := NewFileSystemStorage(t.TempDir(), "/m/")
	var wait sync.WaitGroup
	var names sync.Map
	for range 50 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			name, err := storage.Save("a.txt", strings.NewReader("x"))
			if err != nil {
				t.Error(err)
				return
			}
			if _, duplicate := names.LoadOrStore(name, true); duplicate {
				t.Errorf("name %s used twice", name)
			}
		}()
	}
	wait.Wait()
}

func TestInMemoryKeepsEmptyFileAndURLIsEscaped(t *testing.T) {
	memory := NewInMemoryStorage()
	first, err := memory.Save("e.txt", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	second, err := memory.Save("e.txt", strings.NewReader("y"))
	if err != nil || first == second {
		t.Fatalf("names %q %q, %v", first, second, err)
	}
	for _, storage := range []Storage{memory, NewFileSystemStorage(t.TempDir(), "/m/")} {
		if got := storage.URL("report#1?.png"); !strings.HasSuffix(got, "/report%231%3F.png") {
			t.Errorf("URL = %q", got)
		}
	}
}

func TestResizeLimitsPixels(t *testing.T) {
	var content bytes.Buffer
	if err := png.Encode(&content, image.NewGray(image.Rect(0, 0, 100, 100))); err != nil {
		t.Fatal(err)
	}
	for name, options := range map[string]ResizeOptions{
		"source": {Width: 10, MaxPixels: 9999},
		"output": {Width: 200, Height: 200, MaxPixels: 10000},
		"huge":   {Width: 100000, Height: 100000},
	} {
		if _, _, err := Resize(content.Bytes(), options); !errors.Is(err, ErrImageTooLarge) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, _, err := Resize(content.Bytes(), ResizeOptions{Width: 10, MaxPixels: -1}); err != nil {
		t.Fatal(err)
	}
}
