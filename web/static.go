package web

import (
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// StaticServer serves development static files under a URL prefix.
type StaticServer struct {
	Prefix string
	Root   string
}

func (s *StaticServer) matches(requestPath string) bool {
	prefix := s.Prefix
	if prefix == "" {
		prefix = "/static/"
	}
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return strings.HasPrefix(requestPath, prefix)
}

// ServeHTTP implements http.Handler.
func (s *StaticServer) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	prefix := s.Prefix
	if prefix == "" {
		prefix = "/static/"
	}
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	relative := strings.TrimPrefix(request.URL.Path, prefix)
	relative = path.Clean("/" + relative)
	if strings.Contains(relative, "..") {
		http.NotFound(w, request)
		return
	}
	full := filepath.Join(s.Root, filepath.FromSlash(relative))
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		http.NotFound(w, request)
		return
	}
	if contentType := mime.TypeByExtension(filepath.Ext(full)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	file, err := os.Open(full)
	if err != nil {
		http.NotFound(w, request)
		return
	}
	defer file.Close()
	http.ServeContent(w, request, info.Name(), info.ModTime(), file)
}
