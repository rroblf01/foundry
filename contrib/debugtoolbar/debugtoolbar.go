// Package debugtoolbar shows the SQL queries, templates and timing of a page at
// its foot, like django-debug-toolbar:
//
//	Middleware: []foundry.Middleware{middleware.Security{}, debugtoolbar.Middleware{}, ...}
//
// It only acts with Settings.Debug, on HTML responses to requests from this
// machine (or from Middleware.InternalIPs) that did not come through a proxy.
// Only the ORM queries run with the request's context are listed. Put it after a
// compressing middleware and before the others, so that it sees their queries.
package debugtoolbar

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/templates"
)

// maxQueries bounds the queries listed; all of them are counted.
const maxQueries = 200

// repeated is how many queries of one shape are reported as a likely N+1.
const repeated = 4

// Middleware is the toolbar.
type Middleware struct {
	// InternalIPs may see the toolbar besides the loopback addresses.
	InternalIPs []string
}

// Process wraps next when Settings.Debug is on.
func (m Middleware) Process(next http.Handler) http.Handler {
	if settings, ok := conf.Lookup(); !ok || !settings.Debug {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !m.internal(r) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		page := &recording{}
		ctx := r.Context()
		previousQuery := db.ObserverFromContext(ctx)
		ctx = db.WithObserver(ctx, func(event db.QueryEvent) {
			page.query(event)
			if previousQuery != nil {
				previousQuery(event)
			}
		})
		previousRender := templates.RenderObserver(ctx)
		ctx = templates.WithRenderObserver(ctx, func(name string) {
			page.template(name)
			if previousRender != nil {
				previousRender(name)
			}
		})
		r = r.WithContext(ctx)
		writer := &htmlWriter{ResponseWriter: w, head: r.Method == http.MethodHead}
		next.ServeHTTP(writer, r)
		writer.finish(func(status int) []byte {
			return page.render(r, status, time.Since(start), middleware.CSPNonce(r))
		})
	})
}

func (m Middleware) internal(r *http.Request) bool {
	// Behind a proxy every client looks local.
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() || slices.Contains(m.InternalIPs, host)
}

type query struct {
	SQL      string
	Duration time.Duration
	Rows     int64
	Error    string
	args     uint64
}

type recording struct {
	mu        sync.Mutex
	queries   []query
	count     int
	sqlTime   time.Duration
	shapes    map[string]int
	identical map[string]int
	templates []string
}

func (p *recording) query(event db.QueryEvent) {
	switch event.Kind {
	case "query", "exec", "select":
	default:
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shapes == nil {
		p.shapes, p.identical = map[string]int{}, map[string]int{}
	}
	sql := db.RedactSQL(event.SQL)
	p.count++
	p.sqlTime += event.Duration
	if event.Kind != "exec" && len(p.shapes) < maxQueries {
		p.shapes[sql]++
		p.identical[sql+"\x00"+strconv.FormatUint(event.ArgsFingerprint, 16)]++
	}
	if len(p.queries) < maxQueries {
		p.queries = append(p.queries, query{SQL: sql, Duration: event.Duration, Rows: event.Rows, Error: event.Error, args: event.ArgsFingerprint})
	}
}

func (p *recording) template(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.templates) < maxQueries {
		p.templates = append(p.templates, name)
	}
}

// htmlWriter holds back an HTML response so that the toolbar can be added to
// it, and passes anything else through.
type htmlWriter struct {
	http.ResponseWriter
	head    bool
	status  int
	decided bool
	holding bool
	body    bytes.Buffer
}

func (w *htmlWriter) WriteHeader(status int) {
	if status >= 100 && status < 200 {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.status == 0 {
		w.status = status
	}
}

func (w *htmlWriter) decide(data []byte) {
	if w.decided {
		return
	}
	w.decided = true
	if w.status == 0 {
		w.status = http.StatusOK
	}
	header := w.Header()
	contentType := header.Get("Content-Type")
	if contentType == "" && len(data) > 0 {
		contentType = http.DetectContentType(data)
		header.Set("Content-Type", contentType)
	}
	w.holding = !w.head && header.Get("Content-Encoding") == "" && strings.HasPrefix(contentType, "text/html")
	if !w.holding {
		w.ResponseWriter.WriteHeader(w.status)
	}
}

func (w *htmlWriter) Write(data []byte) (int, error) {
	w.decide(data)
	if w.holding {
		return w.body.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

// release sends what was held and stops holding, for streamed responses.
func (w *htmlWriter) release() {
	w.decide(nil)
	if w.holding {
		w.holding = false
		w.ResponseWriter.WriteHeader(w.status)
		_, _ = w.ResponseWriter.Write(w.body.Bytes())
		w.body.Reset()
	}
}

func (w *htmlWriter) Flush() {
	w.release()
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Hijack keeps WebSocket upgrades working.
func (w *htmlWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, buffer, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.decided = true
	}
	return conn, buffer, err
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *htmlWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *htmlWriter) finish(toolbar func(status int) []byte) {
	if !w.decided {
		// A status without a body, or nothing at all.
		if w.status != 0 {
			w.ResponseWriter.WriteHeader(w.status)
		}
		return
	}
	if !w.holding {
		return
	}
	body := w.body.Bytes()
	if at := bytes.LastIndex(bytes.ToLower(body), []byte("</body>")); at >= 0 {
		body = slices.Concat(body[:at], toolbar(w.status), body[at:])
		w.Header().Del("ETag")
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.ResponseWriter.WriteHeader(w.status)
	_, _ = w.ResponseWriter.Write(body)
}
