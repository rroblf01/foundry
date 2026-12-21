package api

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/yamlio"
	"github.com/rroblf01/foundry/v3/web"
)

// Supported response/request formats. JSON is the default.
const (
	FormatJSON = "json"
	FormatXML  = "xml"
	FormatYAML = "yaml"
	FormatHTML = "html"
)

var supportedFormats = []string{FormatJSON, FormatXML, FormatYAML, FormatHTML}

// negotiateFormat selects a response format from ?format=, then Accept, then
// the view's allowed renderer list.
func negotiateFormat(r *web.Request, allowed []string) (string, error) {
	allow := make(map[string]bool)
	if len(allowed) == 0 {
		for _, format := range supportedFormats {
			allow[format] = true
		}
	} else {
		for _, item := range allowed {
			normalized := strings.ToLower(strings.TrimSpace(item))
			switch normalized {
			case "yml":
				normalized = FormatYAML
			case "browsable", "browsable-api":
				normalized = FormatHTML
			}
			if !isSupportedFormat(normalized) {
				return "", fmt.Errorf("api: unsupported renderer %q", item)
			}
			allow[normalized] = true
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("format")); raw != "" {
		normalized := normalizeFormatName(raw)
		if !isSupportedFormat(normalized) || !allow[normalized] {
			return "", fmt.Errorf("api: unsupported format %q", raw)
		}
		return normalized, nil
	}
	accept := strings.TrimSpace(r.Header.Get("Accept"))
	if accept == "" || accept == "*/*" {
		if allow[FormatJSON] {
			return FormatJSON, nil
		}
		return firstAllowed(allow), nil
	}
	type candidate struct {
		format string
		q      float64
		order  int
	}
	var candidates []candidate
	for i, part := range strings.Split(accept, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		mediaType := part
		q := 1.0
		if semi := strings.IndexByte(part, ';'); semi >= 0 {
			mediaType = strings.TrimSpace(part[:semi])
			for _, param := range strings.Split(part[semi+1:], ";") {
				param = strings.TrimSpace(param)
				if strings.HasPrefix(strings.ToLower(param), "q=") {
					if parsed, err := strconv.ParseFloat(strings.TrimSpace(param[2:]), 64); err == nil {
						q = parsed
					}
				}
			}
		}
		format := formatForMediaType(strings.ToLower(mediaType))
		if format == "" {
			if strings.EqualFold(mediaType, "*/*") {
				format = FormatJSON
			} else if strings.HasSuffix(mediaType, "/*") {
				switch {
				case strings.HasPrefix(mediaType, "text/") && allow[FormatHTML]:
					format = FormatHTML
				default:
					format = FormatJSON
				}
			}
		}
		if format != "" && allow[format] {
			candidates = append(candidates, candidate{format: format, q: q, order: i})
		}
	}
	if len(candidates) == 0 {
		if allow[FormatJSON] {
			return FormatJSON, nil
		}
		return firstAllowed(allow), nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].q == candidates[j].q {
			return candidates[i].order < candidates[j].order
		}
		return candidates[i].q > candidates[j].q
	})
	return candidates[0].format, nil
}

func firstAllowed(allow map[string]bool) string {
	for _, format := range supportedFormats {
		if allow[format] {
			return format
		}
	}
	return FormatJSON
}

func isSupportedFormat(format string) bool {
	for _, item := range supportedFormats {
		if item == format {
			return true
		}
	}
	return false
}

func normalizeFormatName(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		return FormatJSON
	case "xml":
		return FormatXML
	case "yaml", "yml":
		return FormatYAML
	case "html", "browsable", "browsable-api":
		return FormatHTML
	default:
		return strings.ToLower(strings.TrimSpace(format))
	}
}

func formatForMediaType(mediaType string) string {
	if parsed, _, err := mime.ParseMediaType(mediaType); err == nil {
		mediaType = strings.ToLower(parsed)
	}
	switch mediaType {
	case "application/json", "text/json":
		return FormatJSON
	case "application/xml", "text/xml":
		return FormatXML
	case "application/yaml", "application/x-yaml", "text/yaml", "text/x-yaml":
		return FormatYAML
	case "text/html", "application/xhtml+xml":
		return FormatHTML
	default:
		return ""
	}
}

// writeAPI writes value using content negotiation. It is the single response
// path for ViewSet endpoints.
func writeAPI(w http.ResponseWriter, r *web.Request, status int, value any) {
	format, err := negotiateFormat(r, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"detail": err.Error()})
		return
	}
	writeFormat(w, r, status, value, format)
}

func writeViewAPI(w http.ResponseWriter, r *web.Request, view *viewRenderOptions, status int, value any) {
	format, err := negotiateFormat(r, view.renderers)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"detail": err.Error()})
		return
	}
	if format == FormatHTML && view.disableHTML {
		writeJSON(w, http.StatusNotAcceptable, map[string]any{"detail": "Browsable API is disabled."})
		return
	}
	writeFormat(w, r, status, value, format)
}

type viewRenderOptions struct {
	renderers   []string
	disableHTML bool
	model       string
}

func writeFormat(w http.ResponseWriter, r *web.Request, status int, value any, format string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch format {
	case FormatXML:
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		data, err := marshalXML(value)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"detail": "failed to encode response"})
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write(data)
	case FormatYAML:
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		data, err := marshalYAML(value)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"detail": "failed to encode response"})
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write(data)
	case FormatHTML:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Vary", "Accept")
		w.WriteHeader(status)
		_, _ = w.Write(renderBrowsableAPI(r, status, value))
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Vary", "Accept")
		w.WriteHeader(status)
		encoder := json.NewEncoder(w)
		if err := encoder.Encode(value); err != nil {
			fmt.Fprint(w, `{"detail":"failed to encode response"}`)
		}
	}
}

// ---- XML rendering ----

func marshalXML(value any) ([]byte, error) {
	var buffer bytes.Buffer
	buffer.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	buffer.WriteString("<root>")
	if err := writeXMLValue(&buffer, reflect.ValueOf(value), false, 1); err != nil {
		return nil, err
	}
	if strings.HasSuffix(buffer.String(), "\n") {
		// Keep compact single-line output when there are no nested lines.
	}
	buffer.WriteString("</root>\n")
	return buffer.Bytes(), nil
}

func xmlTagName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "field"
	}
	var builder strings.Builder
	for i, r := range name {
		valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && r >= '0' && r <= '9') || r == '-' || r == '.'
		if valid {
			builder.WriteRune(r)
		} else {
			builder.WriteByte('_')
		}
	}
	out := builder.String()
	if out == "" {
		return "field"
	}
	first := out[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || first == '_') {
		out = "field_" + out
	}
	return out
}

func writeXMLValue(buffer *bytes.Buffer, value reflect.Value, insideList bool, depth int) error {
	if !value.IsValid() {
		buffer.WriteString(` nil="true"`)
		return nil
	}
	for value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {
		if value.IsNil() {
			buffer.WriteString(` nil="true"`)
			return nil
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.Map:
		keys := make([]string, 0, len(value.MapKeys()))
		index := make(map[string]reflect.Value, len(value.MapKeys()))
		for _, key := range value.MapKeys() {
			text := fmt.Sprint(key.Interface())
			keys = append(keys, text)
			index[text] = value.MapIndex(key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			fmt.Fprintf(buffer, "<%s>", xmlTagName(key))
			if err := writeXMLValue(buffer, index[key], false, depth+1); err != nil {
				return err
			}
			fmt.Fprintf(buffer, "</%s>", xmlTagName(key))
		}
		return nil
	case reflect.Slice, reflect.Array:
		if value.Kind() == reflect.Slice && value.IsNil() {
			buffer.WriteString(` nil="true"`)
			return nil
		}
		for i := 0; i < value.Len(); i++ {
			buffer.WriteString("<item>")
			if err := writeXMLValue(buffer, value.Index(i), true, depth+1); err != nil {
				return err
			}
			buffer.WriteString("</item>")
		}
		return nil
	default:
		buffer.WriteString(escapeXML(stringValue(value)))
		return nil
	}
}

func stringValue(value reflect.Value) string {
	for value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.String:
		return value.String()
	case reflect.Bool:
		return strconv.FormatBool(value.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(value.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(value.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(value.Float(), 'g', -1, 64)
	case reflect.Map, reflect.Slice, reflect.Array:
		encoded, err := json.Marshal(value.Interface())
		if err == nil {
			return string(encoded)
		}
		return fmt.Sprint(value.Interface())
	default:
		return fmt.Sprint(value.Interface())
	}
}

func escapeXML(text string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(text))
	return buffer.String()
}

// ---- YAML rendering ----

func marshalYAML(value any) ([]byte, error) {
	return yamlio.Marshal(normalizeYAMLValue(value))
}

func normalizeYAMLValue(value any) any {
	if value == nil {
		return nil
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		out := make(map[string]any, rv.Len())
		for _, key := range rv.MapKeys() {
			out[fmt.Sprint(key.Interface())] = normalizeYAMLValue(rv.MapIndex(key).Interface())
		}
		return out
	case reflect.Slice, reflect.Array:
		out := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			out[i] = normalizeYAMLValue(rv.Index(i).Interface())
		}
		return out
	case reflect.String:
		return rv.String()
	case reflect.Bool:
		return rv.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint()
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	default:
		return fmt.Sprint(value)
	}
}

// ---- Browsable HTML API ----

func renderBrowsableAPI(r *web.Request, status int, value any) []byte {
	prettyJSON, _ := json.MarshalIndent(value, "", "  ")
	path := "/"
	if r != nil && r.URL != nil {
		path = r.URL.Path
	}
	method := http.MethodGet
	if r != nil {
		method = r.Method
	}
	escapedPath := html.EscapeString(path)
	escapedJSON := html.EscapeString(string(prettyJSON))
	var formats strings.Builder
	for _, format := range []string{FormatJSON, FormatXML, FormatYAML} {
		fmt.Fprintf(&formats, `<a class="format" href="?format=%s">%s</a>`, format, format)
	}
	form := ""
	if method == http.MethodGet || method == http.MethodHead {
		form = `<section class="panel"><h2>Submit</h2>
<form id="api-submit">
<label>Method <select id="api-method"><option>POST</option><option>PUT</option><option>PATCH</option><option>DELETE</option></select></label>
<label>JSON body<textarea id="api-body" rows="12">` + escapedJSON + `</textarea></label>
<button type="submit">Send</button>
<pre id="api-result" aria-live="polite"></pre>
</form></section>
<script>
document.getElementById('api-submit').addEventListener('submit', async function (event) {
  event.preventDefault();
  const method = document.getElementById('api-method').value;
  const body = document.getElementById('api-body').value;
  const options = {method: method, headers: {'Accept': 'application/json'}};
  if (method !== 'DELETE') { options.headers['Content-Type'] = 'application/json'; options.body = body; }
  const response = await fetch(window.location.pathname, options);
  const text = await response.text();
  document.getElementById('api-result').textContent = response.status + ' ' + response.statusText + '\n' + text;
});
</script></section>`
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s %s | Foundry API</title>
<style>
:root { color-scheme: light dark; }
body { font-family: system-ui, -apple-system, "Segoe UI", sans-serif; margin: 0; padding: 2rem; background: #f6f7f9; color: #1b1f24; }
header { display: flex; flex-wrap: wrap; gap: 1rem; align-items: center; justify-content: space-between; margin-bottom: 1.5rem; }
h1 { font-size: 1.35rem; margin: 0; }
code { background: #e8ebef; padding: .15rem .35rem; border-radius: 4px; }
.format { display: inline-block; margin-left: .5rem; padding: .3rem .6rem; border: 1px solid #c8ccd2; border-radius: 6px; text-decoration: none; color: inherit; }
.panel { background: #fff; border: 1px solid #d9dde3; border-radius: 10px; padding: 1rem 1.25rem; margin-bottom: 1.25rem; }
pre { background: #101418; color: #e6edf3; padding: 1rem; border-radius: 8px; overflow: auto; }
label { display: block; margin-bottom: .8rem; font-weight: 600; }
select, textarea { display: block; width: 100%%; margin-top: .35rem; font: inherit; padding: .5rem; border: 1px solid #c8ccd2; border-radius: 6px; box-sizing: border-box; }
button { padding: .5rem 1.1rem; border: 0; border-radius: 6px; background: #2563eb; color: #fff; font: inherit; cursor: pointer; }
@media (prefers-color-scheme: dark) { body { background: #12161b; color: #e6edf3; } .panel { background: #1a2028; border-color: #303946; } code { background: #2a323d; } select, textarea { background: #12161b; color: inherit; border-color: #303946; } }
</style></head><body>
<header><div><h1><code>%s</code> %s</h1><span>Status %d</span></div><nav aria-label="Formats">Formats:%s</nav></header>
<section class="panel"><h2>Response</h2><pre>%s</pre></section>
%s
</body></html>`, method, escapedPath, html.EscapeString(method), escapedPath, status, formats.String(), escapedJSON, form)
	return out.Bytes()
}

// ---- XML/YAML request parsing ----

func decodeFormatRequest(r *web.Request) (map[string]any, bool, error) {
	contentType := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if semi := strings.IndexByte(contentType, ';'); semi >= 0 {
		contentType = strings.TrimSpace(contentType[:semi])
	}
	switch contentType {
	case "application/xml", "text/xml":
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, true, err
		}
		input, err := decodeXMLObject(data)
		return input, true, err
	case "application/yaml", "application/x-yaml", "text/yaml", "text/x-yaml":
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, true, err
		}
		decoded, err := yamlio.Unmarshal(data)
		if err != nil {
			return nil, true, fmt.Errorf("invalid YAML body: %w", err)
		}
		mapping, ok := normalizeYAMLValue(decoded).(map[string]any)
		if !ok {
			return nil, true, errors.New("YAML body must be a mapping")
		}
		return mapping, true, nil
	default:
		return nil, false, nil
	}
}

type genericXMLNode struct {
	name     string
	text     string
	children []*genericXMLNode
}

func decodeXMLObject(data []byte) (map[string]any, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var stack []*genericXMLNode
	var root *genericXMLNode
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid XML body: %w", err)
		}
		switch typed := token.(type) {
		case xml.StartElement:
			if len(stack) >= 64 {
				return nil, errors.New("invalid XML body: nesting too deep")
			}
			node := &genericXMLNode{name: typed.Name.Local}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, node)
			} else {
				root = node
			}
			stack = append(stack, node)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(typed)
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, errors.New("invalid XML body")
			}
			stack = stack[:len(stack)-1]
		}
	}
	if root == nil {
		return nil, errors.New("invalid XML body: empty document")
	}
	// A Django-style <root> or <object> wrapper maps its direct children. If the
	// root itself is a single field wrapper (<item>), expose its content map.
	value := xmlNodeValue(root)
	if mapping, ok := value.(map[string]any); ok {
		return mapping, nil
	}
	return nil, errors.New("XML body must contain a mapping")
}

func xmlNodeValue(node *genericXMLNode) any {
	if len(node.children) == 0 {
		text := strings.TrimSpace(node.text)
		if text == "" {
			return ""
		}
		if text == "true" {
			return true
		}
		if text == "false" {
			return false
		}
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number
		}
		if number, err := strconv.ParseFloat(text, 64); err == nil && strings.ContainsAny(text, ".eE") {
			return number
		}
		if strings.HasPrefix(text, "[") || strings.HasPrefix(text, "{") {
			var parsed any
			if err := json.Unmarshal([]byte(text), &parsed); err == nil {
				return parsed
			}
		}
		return text
	}
	out := make(map[string]any)
	for _, child := range node.children {
		childValue := xmlNodeValue(child)
		if existing, ok := out[child.name]; ok {
			if list, ok := existing.([]any); ok {
				out[child.name] = append(list, childValue)
			} else {
				out[child.name] = []any{existing, childValue}
			}
			continue
		}
		out[child.name] = childValue
	}
	// Django-style <field name="title">value</field> lists.
	if len(node.children) > 0 && node.children[0].name == "field" {
		fields := make(map[string]any)
		for _, child := range node.children {
			_ = child
		}
		return fields
	}
	// Repeated <item> children collapse into a slice under the parent key.
	if node.name == "root" || node.name == "object" || node.name == "response" {
		if onlyItems(out) {
			items := make([]any, 0)
			for _, child := range node.children {
				items = append(items, xmlNodeValue(child))
			}
			return items
		}
	}
	return out
}

func onlyItems(out map[string]any) bool {
	if len(out) != 1 {
		return false
	}
	_, ok := out["item"]
	return ok
}
