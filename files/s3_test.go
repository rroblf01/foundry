package files

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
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

func TestS3PresignedURLs(t *testing.T) {
	storage := NewS3Storage("bucket", "eu-west-1", "AKID", "SECRET")
	storage.SessionToken = "TOKEN"
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	storage.Now = func() time.Time { return fixed }
	raw, err := storage.PresignedURL(http.MethodGet, "docs/report.pdf", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	if query.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" ||
		query.Get("X-Amz-Expires") != "3600" ||
		query.Get("X-Amz-Date") != "20260102T030405Z" ||
		query.Get("X-Amz-Security-Token") != "TOKEN" ||
		query.Get("X-Amz-SignedHeaders") != "host" ||
		!strings.HasPrefix(query.Get("X-Amz-Credential"), "AKID/20260102/eu-west-1/s3/aws4_request") {
		t.Fatalf("presigned query = %v", query)
	}
	if len(query.Get("X-Amz-Signature")) != 64 {
		t.Fatalf("signature = %q", query.Get("X-Amz-Signature"))
	}
	if strings.Contains(raw, "SECRET") {
		t.Fatal("presigned URL leaked the secret key")
	}
	put, err := storage.PresignedURL(http.MethodPut, "docs/report.pdf", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if put == raw {
		t.Fatal("GET and PUT presigned URLs have the same signature")
	}
	endpointStorage := NewS3Storage("bucket", "us-east-1", "AKID", "SECRET")
	endpointStorage.Endpoint = "http://127.0.0.1:9000"
	endpointStorage.PathStyle = true
	endpointStorage.Now = func() time.Time { return fixed }
	endpointURL, err := endpointStorage.PresignedURL(http.MethodGet, "docs/report.pdf", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	parsedEndpoint, err := url.Parse(endpointURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsedEndpoint.Path != "/bucket/docs/report.pdf" {
		t.Fatalf("endpoint presigned path = %q", parsedEndpoint.Path)
	}
	if _, err := storage.PresignedURL(http.MethodDelete, "x", time.Hour); err == nil {
		t.Fatal("DELETE presigning accepted")
	}
	if _, err := storage.PresignedURL(http.MethodGet, "x", 0); err == nil {
		t.Fatal("zero expiry accepted")
	}
	if _, err := storage.PresignedURL(http.MethodGet, "x", 8*24*time.Hour); err == nil {
		t.Fatal("overlong expiry accepted")
	}
	if _, err := (&S3Storage{}).PresignedURL(http.MethodGet, "x", time.Hour); err == nil {
		t.Fatal("missing bucket accepted")
	}
}

func TestS3MultipartUpload(t *testing.T) {
	var mu sync.Mutex
	objects := make(map[string][]byte)
	parts := map[string][]byte{}
	partCount := 0
	auths := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "" {
			auths++
		}
		key := strings.TrimPrefix(r.URL.Path, "/")
		if r.Method == http.MethodHead {
			if _, ok := objects[key]; ok {
				w.WriteHeader(http.StatusOK)
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		if r.Method == http.MethodPost && r.URL.Query().Has("uploads") {
			fmt.Fprint(w, `<InitiateMultipartUploadResult><UploadId>UPLOAD1</UploadId></InitiateMultipartUploadResult>`)
			return
		}
		if r.Method == http.MethodPut && r.URL.Query().Get("uploadId") == "UPLOAD1" {
			data, _ := io.ReadAll(r.Body)
			part := r.URL.Query().Get("partNumber")
			parts[part] = data
			partCount++
			w.Header().Set("ETag", `"etag-`+part+`"`)
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodPost && r.URL.Query().Get("uploadId") == "UPLOAD1" {
			body, _ := io.ReadAll(r.Body)
			var complete struct {
				Parts []struct {
					PartNumber int    `xml:"PartNumber"`
					ETag       string `xml:"ETag"`
				} `xml:"Part"`
			}
			if err := xml.Unmarshal(body, &complete); err != nil || len(complete.Parts) == 0 {
				http.Error(w, "bad complete XML", http.StatusBadRequest)
				return
			}
			var assembled []byte
			for index, part := range complete.Parts {
				number := fmt.Sprintf("%d", index+1)
				if part.PartNumber != index+1 || part.ETag == "" {
					http.Error(w, "bad part", http.StatusBadRequest)
					return
				}
				assembled = append(assembled, parts[number]...)
			}
			objects[key] = assembled
			fmt.Fprint(w, `<CompleteMultipartUploadResult></CompleteMultipartUploadResult>`)
			return
		}
		if r.Method == http.MethodDelete && r.URL.Query().Get("uploadId") == "UPLOAD1" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Error(w, "unexpected request "+r.Method+" "+r.URL.String(), http.StatusBadRequest)
	}))
	defer server.Close()
	storage := NewS3Storage("bucket", "us-east-1", "AKID", "SECRET")
	storage.Endpoint = server.URL
	storage.PathStyle = true
	storage.Prefix = "media"
	key, err := storage.UploadMultipart("docs/big.txt", strings.NewReader("abcdefghij"), 4)
	if err != nil {
		t.Fatal(err)
	}
	if key != "media/docs/big.txt" || string(objects["bucket/media/docs/big.txt"]) != "abcdefghij" {
		t.Fatalf("multipart key=%q object=%q", key, objects["bucket/media/docs/big.txt"])
	}
	if partCount != 3 {
		t.Fatalf("part count = %d, want 3", partCount)
	}
	if auths < 5 {
		t.Fatalf("multipart upload made only %d signed requests", auths)
	}
	// Save switches to multipart above MultipartThreshold.
	storage.PartSize = 3
	storage.MultipartThreshold = 5
	if _, err := storage.Save("docs/auto.txt", strings.NewReader("0123456789")); err != nil {
		t.Fatal(err)
	}
	if string(objects["bucket/media/docs/auto.txt"]) != "0123456789" {
		t.Fatalf("automatic multipart object = %q", objects["bucket/media/docs/auto.txt"])
	}
	if _, err := storage.UploadMultipart("x", nil, 0); err == nil {
		t.Fatal("nil multipart content accepted")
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
