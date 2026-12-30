package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/files"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/views"
	"github.com/rroblf01/foundry/v3/web"
)

// ViewSet exposes a model over JSON. It implements list, create, retrieve,
// update, partial update and delete.
type ViewSet[T any] struct {
	Serializer *Serializer[T]

	// Queryset returns the base query. It runs per request, so tenant and
	// permission filters can use the request context.
	Queryset func(*web.Request) *orm.QuerySet[T]

	// LookupField is the model field used by detail routes. It defaults to ID.
	LookupField string

	// LookupParam is the path parameter name. It defaults to id.
	LookupParam string

	PerPage    int
	MaxPerPage int

	// MaxBodyBytes limits JSON and multipart request bodies. Zero defaults to
	// 32 MiB.
	MaxBodyBytes int64

	// Pagination selects "page" (default), "cursor" or "none".
	Pagination string
	// CursorField is the unique, ordered field used by cursor pagination. It
	// defaults to LookupField or ID.
	CursorField string
	// Throttle limits requests per principal or client IP.
	Throttle *Throttle

	// FilterFields lists query parameters accepted as exact filters. Names
	// may be Go fields or JSON names.
	FilterFields []string

	// SearchFields lists fields matched by ?search= with icontains.
	SearchFields []string

	// OrderingFields lists fields accepted by ?ordering=. A leading minus
	// sorts descending.
	OrderingFields []string

	// Authenticator enables bearer authentication when set.
	Authenticator Authenticator

	// Permission runs after authentication. A false result returns 403.
	Permission func(*web.Request, *Principal) bool

	// Renderers limits response formats (json, xml, yaml, html). Empty allows
	// all of them. Clients select a format with ?format= or the Accept header.
	Renderers []string
	// DisableBrowsableAPI rejects text/html responses instead of rendering the
	// browsable HTML API.
	DisableBrowsableAPI bool
}

func (v *ViewSet[T]) renderOptions() viewRenderOptions {
	options := viewRenderOptions{
		renderers:   v.Renderers,
		disableHTML: v.DisableBrowsableAPI,
	}
	if v.Serializer != nil {
		options.model = v.Serializer.ModelName()
	}
	return options
}

func (v *ViewSet[T]) write(w http.ResponseWriter, r *web.Request, status int, value any) {
	options := v.renderOptions()
	writeViewAPI(w, r, &options, status, value)
}

// Collection returns the handler for the collection route.
func (v *ViewSet[T]) Collection() web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if v == nil || v.Serializer == nil {
			v.write(w, r, http.StatusInternalServerError, map[string]any{"detail": "ViewSet is not configured."})
			return
		}
		principal, ok := v.authenticate(w, r)
		if !ok {
			return
		}
		if !v.allowed(r, principal) {
			v.writeForbidden(w, r)
			return
		}
		if !v.checkThrottle(w, r, principal) {
			return
		}
		if !v.checkFormat(w, r) {
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			v.list(w, r)
		case http.MethodPost:
			v.create(w, r)
		default:
			w.Header().Set("Allow", "GET, HEAD, POST")
			v.write(w, r, http.StatusMethodNotAllowed, map[string]any{"detail": "Method not allowed."})
		}
	}
}

// Detail returns the handler for the detail route.
func (v *ViewSet[T]) Detail() web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if v == nil || v.Serializer == nil {
			v.write(w, r, http.StatusInternalServerError, map[string]any{"detail": "ViewSet is not configured."})
			return
		}
		principal, ok := v.authenticate(w, r)
		if !ok {
			return
		}
		if !v.allowed(r, principal) {
			v.writeForbidden(w, r)
			return
		}
		if !v.checkThrottle(w, r, principal) {
			return
		}
		if !v.checkFormat(w, r) {
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			v.retrieve(w, r)
		case http.MethodPut, http.MethodPatch:
			v.update(w, r)
		case http.MethodDelete:
			v.destroy(w, r)
		default:
			w.Header().Set("Allow", "GET, HEAD, PUT, PATCH, DELETE")
			v.write(w, r, http.StatusMethodNotAllowed, map[string]any{"detail": "Method not allowed."})
		}
	}
}

func (v *ViewSet[T]) authenticate(w http.ResponseWriter, r *web.Request) (*Principal, bool) {
	if v.Authenticator == nil {
		return nil, true
	}
	if retry, blocked := v.Throttle.authBlocked(r); blocked {
		v.writeThrottled(w, r, retry)
		return nil, false
	}
	principal, err := v.Authenticator.Authenticate(r.Request)
	if err != nil {
		v.Throttle.recordAuthFailure(r)
		v.writeUnauthorized(w, r)
		return nil, false
	}
	r.Request = r.Request.WithContext(ContextWithPrincipal(r.Context(), principal))
	return principal, true
}

// checkFormat rejects an unusable ?format= or Accept header before anything is
// read or written.
func (v *ViewSet[T]) checkFormat(w http.ResponseWriter, r *web.Request) bool {
	options := v.renderOptions()
	format, err := negotiateFormat(r, options.renderers)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"detail": err.Error()})
		return false
	}
	if format == FormatHTML && options.disableHTML {
		writeJSON(w, http.StatusNotAcceptable, map[string]any{"detail": "Browsable API is disabled."})
		return false
	}
	return true
}

func (v *ViewSet[T]) allowed(r *web.Request, principal *Principal) bool {
	return v.Permission == nil || v.Permission(r, principal)
}

func (v *ViewSet[T]) queryset(r *web.Request) *orm.QuerySet[T] {
	if v.Queryset != nil {
		return v.Queryset(r)
	}
	return orm.Objects[T]()
}

func (v *ViewSet[T]) list(w http.ResponseWriter, r *web.Request) {
	qs := v.queryset(r)
	if qs == nil {
		v.write(w, r, http.StatusInternalServerError, map[string]any{"detail": "The queryset is not configured."})
		return
	}
	qs, err := v.applyFilters(qs, r)
	if err != nil {
		v.write(w, r, http.StatusBadRequest, map[string]any{"detail": err.Error()})
		return
	}
	mode := strings.ToLower(strings.TrimSpace(v.Pagination))
	if mode == "none" {
		items, err := qs.All(r.Context())
		if err != nil {
			v.writeServerError(w, r, err)
			return
		}
		v.write(w, r, http.StatusOK, map[string]any{
			"results": v.Serializer.SerializeManyWithContext(r.Context(), items),
		})
		return
	}
	perPage, ok := v.pageSize(w, r)
	if !ok {
		return
	}
	if mode == "cursor" {
		v.listCursor(w, r, qs, perPage)
		return
	}
	count, err := qs.Count(r.Context())
	if err != nil {
		v.writeServerError(w, r, err)
		return
	}
	paginator := views.NewPaginator(int(count), perPage)
	page, err := views.PageFromRequest(r, paginator)
	if err != nil {
		v.write(w, r, http.StatusNotFound, map[string]any{"detail": "Invalid page."})
		return
	}
	offset := int64((page.Number - 1) * paginator.PerPage)
	items, err := qs.Limit(int64(paginator.PerPage)).Offset(offset).All(r.Context())
	if err != nil {
		v.writeServerError(w, r, err)
		return
	}
	results := v.Serializer.SerializeManyWithContext(r.Context(), items)
	response := map[string]any{
		"count":    count,
		"next":     pageURL(r, page.Number+1, page.HasNext),
		"previous": pageURL(r, page.Number-1, page.HasPrev),
		"results":  results,
	}
	v.write(w, r, http.StatusOK, response)
}

func (v *ViewSet[T]) pageSize(w http.ResponseWriter, r *web.Request) (int, bool) {
	perPage := v.PerPage
	if perPage <= 0 {
		perPage = 20
	}
	if raw := r.URL.Query().Get("page_size"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			v.write(w, r, http.StatusBadRequest, map[string]any{"detail": "page_size must be a positive integer."})
			return 0, false
		}
		perPage = parsed
	}
	maxPerPage := v.MaxPerPage
	if maxPerPage <= 0 {
		maxPerPage = 100
	}
	if perPage > maxPerPage {
		perPage = maxPerPage
	}
	return perPage, true
}

type cursorToken struct {
	Field string `json:"f"`
	Value string `json:"v"`
}

func encodeCursor(field, value string) string {
	data, _ := json.Marshal(cursorToken{Field: field, Value: value})
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeCursor(raw string) (cursorToken, error) {
	var token cursorToken
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return token, errors.New("invalid cursor")
	}
	if err := json.Unmarshal(data, &token); err != nil || token.Field == "" {
		return token, errors.New("invalid cursor")
	}
	return token, nil
}

func (v *ViewSet[T]) listCursor(w http.ResponseWriter, r *web.Request, qs *orm.QuerySet[T], perPage int) {
	field := strings.TrimSpace(v.CursorField)
	if field == "" {
		field = v.LookupField
	}
	if field == "" {
		field = "ID"
	}
	canonical := v.fieldName(field)
	if canonical == "" {
		v.write(w, r, http.StatusInternalServerError, map[string]any{"detail": "CursorField is not a model field."})
		return
	}
	fieldInfo, _ := v.Serializer.byName[normalize(canonical)]
	qs = qs.OrderBy(canonical)
	if raw := strings.TrimSpace(r.URL.Query().Get("cursor")); raw != "" {
		token, err := decodeCursor(raw)
		if err != nil || token.Field != canonical {
			v.write(w, r, http.StatusBadRequest, map[string]any{"detail": "Invalid cursor."})
			return
		}
		value, err := v.filterValue(canonical, token.Value)
		if err != nil {
			v.write(w, r, http.StatusBadRequest, map[string]any{"detail": "Invalid cursor."})
			return
		}
		qs = qs.Filter(canonical+"__gt", value)
	}
	items, err := qs.Limit(int64(perPage + 1)).All(r.Context())
	if err != nil {
		v.writeServerError(w, r, err)
		return
	}
	var next any
	if len(items) > perPage {
		items = items[:perPage]
		last := reflect.ValueOf(&items[len(items)-1]).Elem()
		token := encodeCursor(canonical, cursorValue(last, fieldInfo))
		query := r.URL.Query()
		query.Del("page")
		query.Set("cursor", token)
		next = r.URL.Path + "?" + query.Encode()
	}
	v.write(w, r, http.StatusOK, map[string]any{
		"next":     next,
		"previous": nil,
		"results":  v.Serializer.SerializeManyWithContext(r.Context(), items),
	})
}

func (v *ViewSet[T]) retrieve(w http.ResponseWriter, r *web.Request) {
	object, err := v.fetch(r)
	if err != nil {
		v.writeObjectError(w, r, err)
		return
	}
	v.write(w, r, http.StatusOK, v.Serializer.Serialize(object))
}

func (v *ViewSet[T]) limitBody(w http.ResponseWriter, r *web.Request) {
	limit := v.MaxBodyBytes
	if limit <= 0 {
		limit = 32 << 20
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, limit)
	}
}

func (v *ViewSet[T]) create(w http.ResponseWriter, r *web.Request) {
	v.limitBody(w, r)
	input, uploaded, err := decodeRequest(r)
	defer releaseRequest(r, uploaded)
	if err != nil {
		v.writeDecodeError(w, r, err)
		return
	}
	object, err := v.Serializer.SaveWithFiles(r.Context(), input, uploaded, nil)
	if err != nil {
		v.writeSaveError(w, r, err)
		return
	}
	v.write(w, r, http.StatusCreated, v.Serializer.Serialize(object))
}

func (v *ViewSet[T]) update(w http.ResponseWriter, r *web.Request) {
	object, err := v.fetch(r)
	if err != nil {
		v.writeObjectError(w, r, err)
		return
	}
	v.limitBody(w, r)
	input, uploaded, err := decodeRequest(r)
	defer releaseRequest(r, uploaded)
	if err != nil {
		v.writeDecodeError(w, r, err)
		return
	}
	updated, err := v.Serializer.SaveWithFiles(r.Context(), input, uploaded, object)
	if err != nil {
		v.writeSaveError(w, r, err)
		return
	}
	v.write(w, r, http.StatusOK, v.Serializer.Serialize(updated))
}

func (v *ViewSet[T]) destroy(w http.ResponseWriter, r *web.Request) {
	object, err := v.fetch(r)
	if err != nil {
		v.writeObjectError(w, r, err)
		return
	}
	if err := orm.Delete(r.Context(), object); err != nil {
		v.writeServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (v *ViewSet[T]) fetch(r *web.Request) (*T, error) {
	field := v.LookupField
	if field == "" {
		field = "ID"
	}
	param := v.LookupParam
	if param == "" {
		param = "id"
	}
	raw := r.Param(param)
	if raw == "" {
		return nil, errs.ErrDoesNotExist
	}
	value := any(raw)
	if schemaField, ok := v.Serializer.byName[normalize(field)]; ok && isIntegerType(schemaField.Type) {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, errs.ErrDoesNotExist
		}
		value = parsed
	}
	return v.queryset(r).Filter(field, value).Get(r.Context())
}

func (v *ViewSet[T]) applyFilters(qs *orm.QuerySet[T], r *web.Request) (*orm.QuerySet[T], error) {
	query := r.URL.Query()
	if term := strings.TrimSpace(query.Get("search")); term != "" && len(v.SearchFields) > 0 {
		var condition *orm.QExpr
		for _, field := range v.SearchFields {
			name := v.fieldName(field)
			if name == "" {
				continue
			}
			next := orm.Q(name+"__icontains", term)
			if condition == nil {
				condition = next
			} else {
				condition = condition.Or(next)
			}
		}
		if condition != nil {
			qs = qs.FilterQ(condition)
		}
	}
	if ordering := strings.TrimSpace(query.Get("ordering")); ordering != "" && len(v.OrderingFields) > 0 {
		allowed := make(map[string]bool, len(v.OrderingFields))
		for _, field := range v.OrderingFields {
			if name := v.fieldName(field); name != "" {
				allowed[name] = true
			}
		}
		var terms []string
		for _, term := range strings.Split(ordering, ",") {
			term = strings.TrimSpace(term)
			if term == "" {
				continue
			}
			sign := ""
			name := term
			if strings.HasPrefix(term, "-") {
				sign = "-"
				name = term[1:]
			}
			canonical := v.fieldName(name)
			if canonical == "" || !allowed[canonical] {
				return nil, errors.New("ordering field " + term + " is not allowed")
			}
			terms = append(terms, sign+canonical)
		}
		if len(terms) > 0 {
			qs = qs.OrderBy(terms...)
		}
	}
	for _, field := range v.FilterFields {
		name := v.fieldName(field)
		if name == "" {
			continue
		}
		raw, ok := query[name]
		if !ok {
			raw, ok = query[fieldJSONName(name)]
		}
		if !ok {
			raw, ok = query[strings.ToLower(name)]
		}
		if !ok || len(raw) == 0 {
			continue
		}
		value, err := v.filterValue(name, raw[0])
		if err != nil {
			return nil, err
		}
		qs = qs.Filter(name, value)
	}
	return qs, nil
}

func (v *ViewSet[T]) fieldName(name string) string {
	field, ok := v.Serializer.byName[normalize(name)]
	if !ok {
		return ""
	}
	return field.Name
}

func (v *ViewSet[T]) filterValue(name, raw string) (any, error) {
	field, ok := v.Serializer.byName[normalize(name)]
	if !ok {
		return raw, nil
	}
	switch {
	case isIntegerType(field.Type):
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, errors.New(name + " must be an integer")
		}
		return parsed, nil
	case field.Type == "FloatField" || field.Type == "DecimalField":
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, errors.New(name + " must be a number")
		}
		return parsed, nil
	case field.Type == "BooleanField":
		return raw == "1" || strings.EqualFold(raw, "true") || strings.EqualFold(raw, "yes"), nil
	default:
		return raw, nil
	}
}

func isIntegerType(kind string) bool {
	switch kind {
	case "IntegerField", "BigIntegerField", "SmallIntegerField", "AutoField", "BigAutoField", "PositiveIntegerField", "PositiveSmallIntegerField":
		return true
	default:
		return false
	}
}

func decodeJSON(r *web.Request) (map[string]any, error) {
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	var input map[string]any
	if err := decoder.Decode(&input); err != nil {
		return nil, fmt.Errorf("invalid JSON body: %w", err)
	}
	if input == nil {
		return nil, errors.New("JSON body must be an object")
	}
	normalizeNumbers(input)
	return input, nil
}

// normalizeNumbers replaces json.Number values: integers become int64 (or stay
// as their digits when they do not fit) and other numbers float64.
func normalizeNumbers(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizeNumbers(item)
		}
	case []any:
		for i, item := range typed {
			typed[i] = normalizeNumbers(item)
		}
	case json.Number:
		text := typed.String()
		if !strings.ContainsAny(text, ".eE") {
			if integer, err := typed.Int64(); err == nil {
				return integer
			}
			return text
		}
		if number, err := typed.Float64(); err == nil {
			return number
		}
		return text
	}
	return value
}

// releaseRequest removes the temporary files of a multipart request. net/http
// only does so for the request it created, not for copies made by WithContext.
func releaseRequest(r *web.Request, uploaded map[string][]*files.UploadedFile) {
	for _, list := range uploaded {
		for _, file := range list {
			_ = file.Close()
		}
	}
	if r.MultipartForm != nil {
		_ = r.MultipartForm.RemoveAll()
	}
}

func (v *ViewSet[T]) writeDecodeError(w http.ResponseWriter, r *web.Request, err error) {
	if web.IsBodyTooLarge(err) {
		v.write(w, r, http.StatusRequestEntityTooLarge, map[string]any{"detail": "Request body is too large."})
		return
	}
	v.write(w, r, http.StatusBadRequest, map[string]any{"detail": err.Error()})
}

func decodeRequest(r *web.Request) (map[string]any, map[string][]*files.UploadedFile, error) {
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			return nil, nil, fmt.Errorf("invalid multipart body: %w", err)
		}
		input := make(map[string]any)
		uploaded := make(map[string][]*files.UploadedFile)
		closeUploaded := func() {
			for _, list := range uploaded {
				for _, file := range list {
					_ = file.Close()
				}
			}
		}
		if r.MultipartForm != nil {
			for name, values := range r.MultipartForm.Value {
				if len(values) == 1 {
					input[name] = values[0]
				} else {
					input[name] = append([]string(nil), values...)
				}
			}
			for name, headers := range r.MultipartForm.File {
				for _, header := range headers {
					file, err := files.FromMultipart(header)
					if err != nil {
						closeUploaded()
						return nil, nil, err
					}
					uploaded[name] = append(uploaded[name], file)
				}
			}
		}
		return input, uploaded, nil
	}
	if strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
		if err := r.ParseForm(); err != nil {
			return nil, nil, fmt.Errorf("invalid form body: %w", err)
		}
		input := make(map[string]any, len(r.PostForm))
		for name, values := range r.PostForm {
			if len(values) == 1 {
				input[name] = values[0]
			} else {
				input[name] = append([]string(nil), values...)
			}
		}
		return input, nil, nil
	}
	if input, handled, err := decodeFormatRequest(r); handled {
		return input, nil, err
	}
	input, err := decodeJSON(r)
	return input, nil, err
}

func pageURL(r *web.Request, page int, ok bool) any {
	if !ok {
		return nil
	}
	query := r.URL.Query()
	query.Set("page", strconv.Itoa(page))
	return r.URL.Path + "?" + query.Encode()
}

func (v *ViewSet[T]) writeObjectError(w http.ResponseWriter, r *web.Request, err error) {
	if errors.Is(err, errs.ErrDoesNotExist) {
		v.write(w, r, http.StatusNotFound, map[string]any{"detail": "Not found."})
		return
	}
	v.writeServerError(w, r, err)
}

func (v *ViewSet[T]) writeSaveError(w http.ResponseWriter, r *web.Request, err error) {
	var validation *ValidationError
	if errors.As(err, &validation) {
		v.write(w, r, http.StatusBadRequest, map[string]any{"errors": validation.Errors})
		return
	}
	v.writeServerError(w, r, err)
}

func (v *ViewSet[T]) writeForbidden(w http.ResponseWriter, r *web.Request) {
	v.write(w, r, http.StatusForbidden, map[string]any{"detail": "You do not have permission to perform this action."})
}

func (v *ViewSet[T]) writeUnauthorized(w http.ResponseWriter, r *web.Request) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="api"`)
	v.write(w, r, http.StatusUnauthorized, map[string]any{"detail": "Authentication credentials were not provided or are invalid."})
}

func (v *ViewSet[T]) writeServerError(w http.ResponseWriter, r *web.Request, err error) {
	v.write(w, r, http.StatusInternalServerError, map[string]any{"detail": "Internal server error."})
	_ = err
}
