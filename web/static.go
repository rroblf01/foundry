package web

import (
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// StaticServer serves development static files under a URL prefix.
type StaticServer struct {
	Prefix string
	Root   string

	// MaxAge, when positive, sets Cache-Control max-age for served files.
	MaxAge time.Duration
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
	root, err := filepath.Abs(s.Root)
	if err != nil {
		http.NotFound(w, request)
		return
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = root
	}
	full := filepath.Join(root, filepath.FromSlash(relative))
	realFull, err := filepath.EvalSymlinks(full)
	if err != nil {
		http.NotFound(w, request)
		return
	}
	inside, err := filepath.Rel(realRoot, realFull)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) || filepath.IsAbs(inside) {
		http.NotFound(w, request)
		return
	}
	full = realFull
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		http.NotFound(w, request)
		return
	}
	if contentType := mime.TypeByExtension(filepath.Ext(full)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if s.MaxAge > 0 {
		w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(int(s.MaxAge.Seconds())))
	}
	file, err := os.Open(full)
	if err != nil {
		http.NotFound(w, request)
		return
	}
	defer file.Close()
	http.ServeContent(w, request, info.Name(), info.ModTime(), file)
}
