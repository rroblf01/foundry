package files

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type s3Server struct {
	mu      sync.Mutex
	objects map[string][]byte
	auth    []string
	hashes  []string
}

func newS3Server(t *testing.T) (*s3Server, *S3Storage) {
	t.Helper()
	state := &s3Server{objects: make(map[string][]byte)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		defer state.mu.Unlock()
		state.auth = append(state.auth, r.Header.Get("Authorization"))
		state.hashes = append(state.hashes, r.Header.Get("x-amz-content-sha256"))
		key := strings.TrimPrefix(r.URL.Path, "/")
		switch r.Method {
		case http.MethodPut:
			data, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			state.objects[key] = data
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := state.objects[key]
			if !ok {
				http.Error(w, "missing", http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		case http.MethodHead:
			if _, ok := state.objects[key]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			if _, ok := state.objects[key]; !ok {
				http.Error(w, "missing", http.StatusNotFound)
				return
			}
			delete(state.objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(server.Close)
	storage := NewS3Storage("test-bucket", "us-east-1", "AKID", "SECRET")
	storage.Endpoint = server.URL
	storage.PathStyle = true
	storage.Prefix = "media"
	return state, storage
}

func TestS3Storage(t *testing.T) {
	state, storage := newS3Server(t)
	key, err := storage.Save("docs/report.txt", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if key != "media/docs/report.txt" {
		t.Fatalf("key = %q", key)
	}
	if string(state.objects["test-bucket/media/docs/report.txt"]) != "hello" {
		t.Fatalf("stored = %q", state.objects)
	}
	if !storage.Exists(key) || storage.Exists("media/missing.txt") {
		t.Fatal("Exists result is wrong")
	}
	reader, err := storage.Open(key)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(reader)
	reader.Close()
	if string(data) != "hello" {
		t.Fatalf("content = %q", data)
	}
	if !strings.HasPrefix(storage.URL(key), "http") || !strings.Contains(storage.URL(key), "test-bucket/media/docs/report.txt") {
		t.Fatalf("url = %q", storage.URL(key))
	}
	if err := storage.Delete(key); err != nil {
		t.Fatal(err)
	}
	if storage.Exists(key) {
		t.Fatal("deleted object still exists")
	}
	if err := storage.Delete(key); err == nil {
		t.Fatal("deleting a missing object succeeded")
	}
	if _, err := storage.Open(key); err == nil {
		t.Fatal("opening a missing object succeeded")
	}
	for _, auth := range state.auth {
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKID/") || !strings.Contains(auth, "SignedHeaders=host;x-amz-content-sha256;x-amz-date") {
			t.Fatalf("authorization = %q", auth)
		}
	}
	if state.hashes[0] != emptySHA256 {
		t.Fatalf("head hash = %q", state.hashes[0])
	}
}

func TestS3UniqueNames(t *testing.T) {
	_, storage := newS3Server(t)
	first, err := storage.Save("same.txt", strings.NewReader("one"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := storage.Save("same.txt", strings.NewReader("two"))
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("duplicate keys: %q", first)
	}
}

func TestS3MissingConfiguration(t *testing.T) {
	storage := NewS3Storage("", "us-east-1", "key", "secret")
	if _, err := storage.Save("x.txt", strings.NewReader("x")); err == nil {
		t.Fatal("empty bucket accepted")
	}
	if _, err := storage.Path("x"); err == nil {
		t.Fatal("Path should fail for S3")
	}
}
