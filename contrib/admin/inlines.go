package admin

import (
	"context"
	"fmt"
	"html"
	"reflect"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/forms"
	"github.com/rroblf01/foundry/orm"
	"github.com/rroblf01/foundry/web"
)

// EditableInlineFor builds an inline that can create, edit and delete related
// rows from the parent change page. fields limits the editable Go fields; the
// parent foreign key and primary key are handled automatically.
func EditableInlineFor[T any](parentField string, fields ...string) Inline {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		panic(err)
	}
	parent, ok := fieldByName(schema, parentField)
	if !ok || (parent.Type != "ForeignKey" && parent.Type != "OneToOne") {
		panic(fmt.Sprintf("admin: inline parent field %q is not a foreign key on %s", parentField, schema.Name))
	}
	editableNames := editableInlineFields(schema, parentField, fields)
	allNames := make([]string, 0, len(schema.Fields))
	for _, field := range schema.Fields {
		allNames = append(allNames, field.Name)
	}
	pkName := primaryKeyName(schema)
	prefix := "inline-" + strings.ToLower(schema.Name)
	inline := Inline{
		Label:     schema.Name,
		fields:    editableNames,
		schema:    schema,
		editable:  true,
		prefix:    prefix,
		Extra:     1,
		CanDelete: true,
		enctype:   "application/x-www-form-urlencoded",
	}
	for _, name := range editableNames {
		field, _ := fieldByName(schema, name)
		if field.Type == "FileField" || field.Type == "ImageField" {
			inline.enctype = "multipart/form-data"
		}
	}
	inline.list = func(ctx context.Context, parentID int64) ([]map[string]any, error) {
		rows, err := inlineRows[T](ctx, parentField, parentID, allNames)
		if err != nil {
			return nil, err
		}
		return rows, nil
	}
	bind := func(target *Inline) {
		target.render = func(r *web.Request, parentID int64) (string, error) {
			var rows []map[string]any
			if parentID > 0 {
				loaded, err := inlineRows[T](r.Context(), parentField, parentID, allNames)
				if err != nil {
					return "", err
				}
				rows = loaded
			}
			formset, ids, err := bindInlineFormSet[T](r, prefix, editableNames, rows, *target)
			if err != nil {
				return "", err
			}
			basePath := target.BasePath
			if basePath == "" {
				basePath = "/admin/"
			}
			return renderInlineFormSet(formset.FormSet, r, prefix, target.Label, ids, *target, basePath), nil
		}
		target.save = func(ctx context.Context, r *web.Request, parentID int64) error {
			return saveInlineFormSet[T](ctx, r, parentID, prefix, parentField, pkName, editableNames, *target)
		}
	}
	inline.bind = bind
	bind(&inline)
	return inline
}

// TabularInlineFor builds an editable inline rendered as a table.
func TabularInlineFor[T any](parentField string, fields ...string) Inline {
	inline := EditableInlineFor[T](parentField, fields...)
	inline.Style = "tabular"
	return inline
}

// StackedInlineFor builds an editable inline rendered as stacked forms.
func StackedInlineFor[T any](parentField string, fields ...string) Inline {
	inline := EditableInlineFor[T](parentField, fields...)
	inline.Style = "stacked"
	return inline
}

func editableInlineFields(schema orm.SchemaModel, parentField string, requested []string) []string {
	names := append([]string(nil), requested...)
	if len(names) == 0 {
		for _, field := range schema.Fields {
			if field.PrimaryKey || field.Name == parentField {
				continue
			}
			if field.Type == "ForeignKey" || field.Type == "OneToOne" {
				continue
			}
			names = append(names, field.Name)
		}
	}
	filtered := names[:0]
	for _, name := range names {
		if name == parentField {
			continue
		}
		if field, ok := fieldByName(schema, name); ok && !field.PrimaryKey {
			filtered = append(filtered, name)
		}
	}
	return filtered
}

func fieldByName(schema orm.SchemaModel, name string) (orm.SchemaField, bool) {
	for _, field := range schema.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return orm.SchemaField{}, false
}

func inlineRows[T any](ctx context.Context, parentField string, parentID int64, names []string) ([]map[string]any, error) {
	if parentID <= 0 {
		return nil, nil
	}
	records, err := orm.Objects[T]().Filter(parentField, parentID).Values(ctx, names...)
	if err != nil {
		return nil, err
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	byName := make(map[string]orm.SchemaField, len(schema.Fields))
	for _, field := range schema.Fields {
		byName[field.Name] = field
	}
	out := make([]map[string]any, 0, len(records))
	for _, record := range records {
		row := make(map[string]any, len(names))
		for _, name := range names {
			field := byName[name]
			row[name] = record[field.Column]
		}
		out = append(out, row)
	}
	return out, nil
}

func bindInlineFormSet[T any](r *web.Request, prefix string, fields []string, rows []map[string]any, inline Inline) (*forms.ModelFormSet[T], []string, error) {
	if r.Method == "POST" && r.PostFormValue(prefix+"-TOTAL_FORMS") != "" {
		formset, err := forms.NewModelFormSet[T](prefix, 0, fields...)
		if err != nil {
			return nil, nil, err
		}
		formset.SetCanDelete(inline.CanDelete)
		if inline.MinNum > 0 || inline.MaxNum > 0 {
			formset.SetLimits(inline.MinNum, inline.MaxNum)
		}
		if err := formset.BindStreamingRequest(r.Request); err != nil {
			return nil, nil, err
		}
		ids := make([]string, formset.TotalForms())
		for index := range ids {
			ids[index] = r.PostFormValue(prefix + "-" + strconv.Itoa(index) + "-id")
			if ids[index] == "" || index >= len(formset.ModelForms()) {
				continue
			}
			for _, row := range rows {
				if raw, ok := row["ID"]; ok && fmt.Sprint(raw) == ids[index] {
					formset.ModelForms()[index].SetInitial(row)
					break
				}
			}
		}
		return formset, ids, nil
	}
	extra := inline.Extra
	if extra <= 0 {
		extra = 1
	}
	count := len(rows) + extra
	formset, err := forms.NewModelFormSet[T](prefix, count, fields...)
	if err != nil {
		return nil, nil, err
	}
	formset.SetCanDelete(inline.CanDelete)
	formset.SetLimits(inline.MinNum, inline.MaxNum)
	ids := make([]string, count)
	for index, row := range rows {
		formset.ModelForms()[index].SetInitial(row)
		if raw, ok := row["ID"]; ok && raw != nil {
			ids[index] = fmt.Sprint(raw)
		}
	}
	return formset, ids, nil
}

func renderInlineFormSet(formset *forms.FormSet, r *web.Request, prefix, label string, ids []string, inline Inline, basePath string) string {
	defer formset.Close()
	var builder strings.Builder
	class := "inline-formset"
	if inline.Style != "" {
		class += " inline-" + inline.Style
	}
	builder.WriteString(`<div class="` + html.EscapeString(class) + `">`)
	fmt.Fprintf(&builder, `<h2>%s</h2>`, html.EscapeString(label))
	messages := append([]string(nil), formset.ManagementErrors()...)
	for _, form := range formset.Forms() {
		for field, fieldMessages := range form.Errors() {
			for _, message := range fieldMessages {
				if field != "" {
					messages = append(messages, field+": "+message)
				} else {
					messages = append(messages, message)
				}
			}
		}
	}
	if len(messages) > 0 {
		builder.WriteString(`<ul class="errors">`)
		for _, message := range messages {
			fmt.Fprintf(&builder, `<li>%s</li>`, html.EscapeString(message))
		}
		builder.WriteString(`</ul>`)
	}
	builder.WriteString(formset.AsDivWith(func(index int) string {
		id := ""
		if index < len(ids) {
			id = ids[index]
		}
		if r.Method == "POST" {
			if submitted := r.PostFormValue(prefix + "-" + strconv.Itoa(index) + "-id"); submitted != "" {
				id = submitted
			}
		}
		if id == "" {
			return ""
		}
		hidden := `<input type="hidden" name="` + html.EscapeString(prefix+"-"+strconv.Itoa(index)+"-id") +
			`" value="` + html.EscapeString(id) + `">`
		if inline.ShowChangeLink && inline.schema.Table != "" {
			hidden += fmt.Sprintf(`<a class="button secondary" href="%s%s/%s/%s/change/">%s</a>`,
				html.EscapeString(basePath), html.EscapeString(inline.schema.AppLabel),
				strings.ToLower(inline.schema.Name), html.EscapeString(id), html.EscapeString(inline.Label))
		}
		return hidden
	}))
	builder.WriteString(`</div>`)
	return builder.String()
}

func saveInlineFormSet[T any](ctx context.Context, r *web.Request, parentID int64, prefix, parentField, pkName string, fields []string, inline Inline) error {
	formset, err := forms.NewModelFormSet[T](prefix, 0, fields...)
	if err != nil {
		return err
	}
	defer formset.Close()
	formset.SetCanDelete(inline.CanDelete)
	if inline.MinNum > 0 || inline.MaxNum > 0 {
		formset.SetLimits(inline.MinNum, inline.MaxNum)
	}
	if err := formset.BindStreamingRequest(r.Request); err != nil {
		return err
	}
	total := formset.TotalForms()
	existing := make([]*T, total)
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return err
	}
	for index := 0; index < total; index++ {
		raw := r.PostFormValue(prefix + "-" + strconv.Itoa(index) + "-id")
		if raw == "" {
			continue
		}
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return errs.ImproperlyConfigured("admin: invalid inline primary key %q", raw)
		}
		object, err := orm.Objects[T]().Filter(pkName, id).First(ctx)
		if err != nil {
			return err
		}
		if inlineParentID(reflect.ValueOf(object).Elem(), parentField) != parentID {
			return errs.ImproperlyConfigured("admin: inline row %d does not belong to this parent", id)
		}
		existing[index] = object
		if index < len(formset.ModelForms()) {
			formset.ModelForms()[index].SetInitial(inlineInitialValues(reflect.ValueOf(object).Elem(), schema))
		}
	}
	if !formset.IsValid() {
		return formSetValidationError(formset.FormSet)
	}
	formset.Prepare = func(model *T) {
		setInlineParent(reflect.ValueOf(model).Elem(), parentField, parentID)
	}
	if _, err := formset.SaveWithObjects(ctx, existing); err != nil {
		return err
	}
	for index := 0; index < total; index++ {
		if formset.Deleted(index) && existing[index] != nil {
			if err := orm.Delete(ctx, existing[index]); err != nil {
				return err
			}
		}
	}
	return nil
}

func inlineInitialValues(value reflect.Value, schema orm.SchemaModel) map[string]any {
	out := make(map[string]any, len(schema.Fields))
	for _, field := range schema.Fields {
		if field.Type == "ForeignKey" || field.Type == "OneToOne" || field.Type == "ManyToMany" {
			continue
		}
		target := value.FieldByName(field.Name)
		if !target.IsValid() {
			continue
		}
		out[field.Name] = target.Interface()
	}
	return out
}

func setInlineParent(value reflect.Value, parentField string, parentID int64) {
	field := value.FieldByName(parentField)
	if !field.IsValid() {
		return
	}
	id := field.FieldByName("ID")
	if id.IsValid() && id.CanSet() {
		id.SetInt(parentID)
	}
	loaded := field.FieldByName("Value")
	if loaded.IsValid() && loaded.CanSet() {
		loaded.SetZero()
	}
}

func inlineParentID(value reflect.Value, parentField string) int64 {
	field := value.FieldByName(parentField)
	if !field.IsValid() {
		return 0
	}
	id := field.FieldByName("ID")
	if !id.IsValid() {
		return 0
	}
	return id.Int()
}

func formSetValidationError(formset *forms.FormSet) error {
	validation := &errs.ValidationError{}
	for _, message := range formset.ManagementErrors() {
		validation.Add("", "%s", message)
	}
	for _, form := range formset.Forms() {
		for field, messages := range form.Errors() {
			for _, message := range messages {
				validation.Add(field, "%s", message)
			}
		}
	}
	return validation
}
