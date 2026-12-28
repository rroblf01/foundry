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
	selectedPath, selectedInfo, encoding := selectStaticEncoding(request.Header.Get("Accept-Encoding"), realRoot, full, info)
	if encoding != "br" && encoding != "gzip" {
		selectedPath, selectedInfo, encoding = full, info, ""
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if encoding != "" {
		w.Header().Set("Content-Encoding", encoding)
	}
	file, err := os.Open(selectedPath)
	if err != nil {
		http.NotFound(w, request)
		return
	}
	defer file.Close()
	http.ServeContent(w, request, info.Name(), selectedInfo.ModTime(), file)
}

func resolveStaticVariant(root, full, ext string) (string, os.FileInfo, bool) {
	candidate := full + ext
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", nil, false
	}
	inside, err := filepath.Rel(root, resolved)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) || filepath.IsAbs(inside) {
		return "", nil, false
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() {
		return "", nil, false
	}
	return resolved, info, true
}

func selectStaticEncoding(acceptEncoding, root, full string, original os.FileInfo) (string, os.FileInfo, string) {
	br, gzipOK := parseAcceptedEncodings(acceptEncoding)
	if br {
		if path, info, ok := resolveStaticVariant(root, full, ".br"); ok {
			return path, info, "br"
		}
	}
	if gzipOK {
		if path, info, ok := resolveStaticVariant(root, full, ".gz"); ok {
			return path, info, "gzip"
		}
	}
	return full, original, ""
}

func parseAcceptedEncodings(header string) (br, gzip bool) {
	brExplicit, gzipExplicit := false, false
	brQuality, gzipQuality, wildcardQuality := 0.0, 0.0, 0.0
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(part, ";")
		encoding := strings.ToLower(strings.TrimSpace(fields[0]))
		if encoding != "br" && encoding != "gzip" && encoding != "*" {
			continue
		}
		quality := 1.0
		for _, param := range fields[1:] {
			key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") {
				continue
			}
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				quality = parsed
			}
		}
		if quality < 0 {
			quality = 0
		}
		switch encoding {
		case "br":
			brExplicit = true
			brQuality = quality
		case "gzip":
			gzipExplicit = true
			gzipQuality = quality
		case "*":
			wildcardQuality = quality
		}
	}
	if brExplicit {
		br = brQuality > 0
	} else {
		br = wildcardQuality > 0
	}
	if gzipExplicit {
		gzip = gzipQuality > 0
	} else {
		gzip = wildcardQuality > 0
	}
	return br, gzip
}
