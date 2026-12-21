package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestStaticServerRejectsSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks require privileges on Windows")
	}
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("public"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	server := &StaticServer{Prefix: "/static/", Root: root, MaxAge: time.Minute}
	for _, testCase := range []struct {
		path string
		code int
		body string
	}{
		{"/static/ok.txt", http.StatusOK, "public"},
		{"/static/escape.txt", http.StatusNotFound, ""},
		{"/static/../secret.txt", http.StatusNotFound, ""},
		{"/static/%2e%2e/secret.txt", http.StatusNotFound, ""},
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, testCase.path, nil)
		server.ServeHTTP(recorder, request)
		if recorder.Code != testCase.code {
			t.Errorf("%s status = %d, want %d", testCase.path, recorder.Code, testCase.code)
		}
		if testCase.body != "" && recorder.Body.String() != testCase.body {
			t.Errorf("%s body = %q, want %q", testCase.path, recorder.Body.String(), testCase.body)
		}
		if testCase.code == http.StatusNotFound && strings.Contains(recorder.Body.String(), "top-secret") {
			t.Errorf("%s leaked secret", testCase.path)
		}
	}
}
