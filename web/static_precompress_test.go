package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type readerFromRecorder struct {
	*httptest.ResponseRecorder
	usedReaderFrom bool
}

func (r *readerFromRecorder) ReadFrom(src io.Reader) (int64, error) {
	r.usedReaderFrom = true
	return io.Copy(r.ResponseRecorder, src)
}

func TestStaticServerServesPrecompressedVariants(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "css"), 0o755); err != nil {
		t.Fatal(err)
	}
	plain := strings.Repeat("body { color: red; } ", 100)
	if err := os.WriteFile(filepath.Join(root, "css", "app.css"), []byte(plain), 0o644); err != nil {
		t.Fatal(err)
	}
	var compressed strings.Builder
	gz := gzip.NewWriter(&compressed)
	_, _ = io.WriteString(gz, plain)
	_ = gz.Close()
	if err := os.WriteFile(filepath.Join(root, "css", "app.css.gz"), []byte(compressed.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	brContent := "fake-brotli"
	if err := os.WriteFile(filepath.Join(root, "css", "app.css.br"), []byte(brContent), 0o644); err != nil {
		t.Fatal(err)
	}
	server := &StaticServer{Prefix: "/static/", Root: root, MaxAge: time.Hour}

	req := httptest.NewRequest(http.MethodGet, "/static/css/app.css", nil)
	req.Header.Set("Accept-Encoding", "gzip, br;q=0.8")
	rec := &readerFromRecorder{ResponseRecorder: httptest.NewRecorder()}
	server.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "br" || rec.Header().Get("Content-Type") == "" || rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("br response headers = %v", rec.Header())
	}
	if rec.Body.String() != brContent {
		t.Fatalf("br body = %q", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/static/css/app.css", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = &readerFromRecorder{ResponseRecorder: httptest.NewRecorder()}
	server.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Body.String() != compressed.String() {
		t.Fatalf("gzip response encoding=%q body=%q", rec.Header().Get("Content-Encoding"), rec.Body.String())
	}
	if !rec.usedReaderFrom {
		t.Fatal("precompressed static response did not preserve ReaderFrom/sendfile path")
	}

	req = httptest.NewRequest(http.MethodGet, "/static/css/app.css", nil)
	rec = &readerFromRecorder{ResponseRecorder: httptest.NewRecorder()}
	server.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != plain {
		t.Fatalf("identity response encoding=%q len=%d", rec.Header().Get("Content-Encoding"), rec.Body.Len())
	}
}

func TestStaticServerCompressedVariantSymlinkCannotEscapeRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.gz")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "app.js.gz")); err != nil {
		t.Fatal(err)
	}
	server := &StaticServer{Prefix: "/static/", Root: root}
	req := httptest.NewRequest(http.MethodGet, "/static/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != "console.log(1)" {
		t.Fatalf("escaped compressed variant was served: encoding=%q body=%q", rec.Header().Get("Content-Encoding"), rec.Body.String())
	}
}

func TestParseAcceptedEncodingsQualities(t *testing.T) {
	cases := []struct {
		header   string
		wantBr   bool
		wantGzip bool
	}{
		{"gzip, br", true, true},
		{"gzip;q=0, *;q=1", true, false},
		{"br;q=0, *;q=0.5", false, true},
		{"identity", false, false},
		{"gzip;q=0.5, br;q=0", false, true},
	}
	for _, test := range cases {
		br, gzip := parseAcceptedEncodings(test.header)
		if br != test.wantBr || gzip != test.wantGzip {
			t.Errorf("parseAcceptedEncodings(%q) = br=%v gzip=%v, want %v %v", test.header, br, gzip, test.wantBr, test.wantGzip)
		}
	}
}
