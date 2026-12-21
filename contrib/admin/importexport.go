package admin

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

// ImportOptions controls CSV import behavior.
type ImportOptions struct {
	// Update loads rows by primary key when the CSV includes an id column.
	Update bool
	// DryRun validates every row without saving.
	DryRun bool
	// StopOnError stops at the first invalid row.
	StopOnError bool
	// Delimiter separates multiple M2M values in a cell. It defaults to "|".
	Delimiter string
}

// ImportError reports one invalid row.
type ImportError struct {
	Row    int                 `json:"row"`
	Errors map[string][]string `json:"errors"`
}

// ImportResult summarises a CSV import.
type ImportResult struct {
	Created int           `json:"created"`
	Updated int           `json:"updated"`
	Skipped int           `json:"skipped"`
	Errors  []ImportError `json:"errors,omitempty"`
}

// ExportCSV writes models as CSV with snake_case headers. Foreign keys export
// as their target primary key and M2M relations as "|"-separated keys.
func ExportCSV[T any](ctx context.Context, w io.Writer, models []T) error {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return err
	}
	writer := csv.NewWriter(w)
	headers := make([]string, 0, len(schema.Fields)+len(schema.ManyToMany))
	for _, field := range schema.Fields {
		headers = append(headers, snakeCaseName(field.Name))
	}
	for _, relation := range schema.ManyToMany {
		headers = append(headers, snakeCaseName(relation.Name))
	}
	if err := writer.Write(headers); err != nil {
		return err
	}
	for i := range models {
		value := reflect.ValueOf(models[i])
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				continue
			}
			value = value.Elem()
		}
		row := make([]string, 0, len(headers))
		for _, field := range schema.Fields {
			fieldValue := value.FieldByName(field.Name)
			row = append(row, exportFieldValue(fieldValue, field))
		}
		for _, relation := range schema.ManyToMany {
			row = append(row, exportM2MValue(ctx, value, relation.Name))
		}
		if err := writer.Write(row); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func exportFieldValue(value reflect.Value, field orm.SchemaField) string {
	if !value.IsValid() {
		return ""
	}
	if field.Type == "ForeignKey" || field.Type == "OneToOne" {
		key := value.FieldByName("Key")
		if key.IsValid() && !key.IsNil() {
			return fmt.Sprint(key.Interface())
		}
		id := value.FieldByName("ID")
		if id.IsValid() && id.Int() != 0 {
			return strconv.FormatInt(id.Int(), 10)
		}
		return ""
	}
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	switch typed := value.Interface().(type) {
	case time.Time:
		return typed.UTC().Format(time.RFC3339Nano)
	case string:
		return typed
	case []byte:
		return string(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(typed)
	}
}

func exportM2MValue(ctx context.Context, value reflect.Value, name string) string {
	fieldValue := value.FieldByName(name)
	if !fieldValue.IsValid() || !fieldValue.CanAddr() {
		return ""
	}
	method := fieldValue.Addr().MethodByName("All")
	if !method.IsValid() {
		return ""
	}
	result := method.Call([]reflect.Value{reflect.ValueOf(ctx)})
	if len(result) != 2 || !result[1].IsNil() || result[0].Kind() != reflect.Slice {
		return ""
	}
	parts := make([]string, 0, result[0].Len())
	for i := 0; i < result[0].Len(); i++ {
		item := result[0].Index(i)
		if item.Kind() == reflect.Pointer {
			if item.IsNil() {
				continue
			}
			item = item.Elem()
		}
		pk := item.FieldByName("ID")
		if pk.IsValid() {
			parts = append(parts, fmt.Sprint(pk.Interface()))
		}
	}
	return strings.Join(parts, "|")
}

// ImportCSV reads CSV rows and validates/saves them through ModelForm.
func ImportCSV[T any](ctx context.Context, r io.Reader, options ImportOptions) (ImportResult, error) {
	var result ImportResult
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return result, err
	}
	delimiter := options.Delimiter
	if delimiter == "" {
		delimiter = "|"
	}
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return result, fmt.Errorf("admin: read CSV header: %w", err)
	}
	fieldsByHeader := make(map[string]string, len(header))
	for _, field := range schema.Fields {
		fieldsByHeader[normalizeHeader(snakeCaseName(field.Name))] = field.Name
		fieldsByHeader[normalizeHeader(field.Name)] = field.Name
	}
	m2mByHeader := make(map[string]string, len(schema.ManyToMany))
	for _, relation := range schema.ManyToMany {
		m2mByHeader[normalizeHeader(snakeCaseName(relation.Name))] = relation.Name
		m2mByHeader[normalizeHeader(relation.Name)] = relation.Name
	}
	pkName := "ID"
	pkField := orm.SchemaField{Name: "ID", Type: "AutoField"}
	if len(schema.PrimaryKey) > 0 {
		for _, field := range schema.Fields {
			if field.Column == schema.PrimaryKey[0] {
				pkName = field.Name
				pkField = field
				break
			}
		}
	} else {
		for _, field := range schema.Fields {
			if field.PrimaryKey {
				pkName = field.Name
				pkField = field
				break
			}
		}
	}
	idColumn := -1
	for index, name := range header {
		normalized := normalizeHeader(name)
		if normalized == "id" || normalized == normalizeHeader(pkName) || normalized == normalizeHeader(snakeCaseName(pkName)) || normalized == "pk" {
			idColumn = index
		}
	}
	rowNumber := 1
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return result, fmt.Errorf("admin: read CSV row %d: %w", rowNumber+1, err)
		}
		rowNumber++
		values := make(url.Values)
		idRaw := ""
		for index, raw := range record {
			if index >= len(header) {
				break
			}
			cell := strings.TrimSpace(raw)
			if index == idColumn {
				idRaw = cell
				continue
			}
			key := normalizeHeader(header[index])
			if fieldName, ok := fieldsByHeader[key]; ok {
				values.Set(fieldName, cell)
			} else if relationName, ok := m2mByHeader[key]; ok {
				if cell != "" {
					for _, part := range strings.Split(cell, delimiter) {
						part = strings.TrimSpace(part)
						if part != "" {
							values.Add(relationName, part)
						}
					}
				}
			}
		}
		var existing *T
		if options.Update && idRaw != "" {
			lookup := any(idRaw)
			if isNumericField(pkField) {
				parsed, err := strconv.ParseInt(idRaw, 10, 64)
				if err != nil {
					result.Errors = append(result.Errors, ImportError{Row: rowNumber - 1, Errors: map[string][]string{pkName: {"invalid primary key"}}})
					result.Skipped++
					if options.StopOnError {
						return result, nil
					}
					continue
				}
				lookup = parsed
			}
			found, err := orm.Objects[T]().Filter(pkName, lookup).First(ctx)
			if err != nil && !errors.Is(err, errs.ErrDoesNotExist) {
				return result, err
			}
			if err == nil {
				existing = found
			} else if !errors.Is(err, errs.ErrDoesNotExist) {
				return result, err
			}
		}
		form, err := forms.NewModelForm[T]()
		if err != nil {
			return result, err
		}
		if existing != nil {
			if err := form.SetInitialModel(ctx, existing); err != nil {
				form.Close()
				return result, err
			}
		}
		form.Bind(values)
		if !form.IsValid() {
			result.Errors = append(result.Errors, ImportError{Row: rowNumber - 1, Errors: form.Errors()})
			result.Skipped++
			form.Close()
			if options.StopOnError {
				return result, nil
			}
			continue
		}
		if options.DryRun {
			if existing != nil {
				result.Updated++
			} else {
				result.Created++
			}
			form.Close()
			continue
		}
		model := existing
		if model == nil {
			model = new(T)
		}
		if err := form.Save(ctx, model); err != nil {
			result.Errors = append(result.Errors, ImportError{Row: rowNumber - 1, Errors: map[string][]string{"non_field_errors": {err.Error()}}})
			result.Skipped++
			form.Close()
			if options.StopOnError {
				return result, nil
			}
			continue
		}
		form.Close()
		if existing != nil {
			result.Updated++
		} else {
			result.Created++
		}
	}
	return result, nil
}

// ExportCSVHandler streams a model queryset as a CSV download.
func ExportCSVHandler[T any](filename string, queryset func(*web.Request) (*orm.QuerySet[T], error)) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		qs := orm.Objects[T]()
		if queryset != nil {
			var err error
			qs, err = queryset(r)
			if err != nil {
				web.BadRequest(w, r, err.Error())
				return
			}
		}
		models, err := qs.All(r.Context())
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if filename == "" {
			filename = "export.csv"
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(filename, `"`, "")+`"`)
		if err := ExportCSV(r.Context(), w, models); err != nil {
			http.Error(w, "Could not export CSV.", http.StatusInternalServerError)
		}
	}
}

// ImportCSVHandler accepts a multipart "file" or a text/csv request body and
// returns the ImportResult as JSON.
func ImportCSVHandler[T any](options ImportOptions) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var reader io.Reader = r.Body
		if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				status, detail := http.StatusBadRequest, "invalid multipart body"
				if web.IsBodyTooLarge(err) {
					status, detail = http.StatusRequestEntityTooLarge, "request body is too large"
				}
				writeImportJSON(w, status, map[string]any{"detail": detail})
				return
			}
			file, _, err := r.FormFile("file")
			if err != nil {
				writeImportJSON(w, http.StatusBadRequest, map[string]any{"detail": "missing file field"})
				return
			}
			defer file.Close()
			reader = file
		}
		result, err := ImportCSV[T](r.Context(), reader, options)
		if err != nil {
			writeImportJSON(w, http.StatusBadRequest, map[string]any{"detail": err.Error()})
			return
		}
		writeImportJSON(w, http.StatusOK, result)
	}
}

func writeImportJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func normalizeHeader(name string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), "_", ""))
}

func isNumericField(field orm.SchemaField) bool {
	switch field.Type {
	case "AutoField", "BigAutoField", "IntegerField", "BigIntegerField", "SmallIntegerField":
		return true
	default:
		return false
	}
}

func snakeCaseName(name string) string {
	runes := []rune(name)
	var builder strings.Builder
	for index, r := range runes {
		if r >= 'A' && r <= 'Z' {
			previousLower := index > 0 && runes[index-1] >= 'a' && runes[index-1] <= 'z'
			nextLower := index+1 < len(runes) && runes[index+1] >= 'a' && runes[index+1] <= 'z'
			if index > 0 && (previousLower || nextLower) {
				builder.WriteByte('_')
			}
			builder.WriteRune(r + ('a' - 'A'))
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}
