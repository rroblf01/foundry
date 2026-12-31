package admin

import (
	"context"
	"errors"
	"fmt"
	"html"
	"reflect"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/contrib/contenttypes"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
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
		Label:          schema.Name,
		fields:         editableNames,
		schema:         schema,
		editable:       true,
		prefix:         prefix,
		parentField:    parentField,
		Extra:          1,
		CanDelete:      true,
		CanDeleteExtra: true,
		enctype:        "application/x-www-form-urlencoded",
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
		target.renderWithPrefix = func(r *web.Request, parentID int64, usePrefix string) (string, error) {
			rows, err := loadInlineRows(r.Context(), parentID, *target)
			if err != nil {
				return "", err
			}
			formset, ids, err := bindInlineFormSet[T](r, usePrefix, editableNames, rows, *target)
			if err != nil {
				return "", err
			}
			basePath := target.BasePath
			if basePath == "" {
				basePath = "/admin/"
			}
			return renderInlineFormSet(formset.FormSet, r, usePrefix, target.Label, ids, *target, basePath)
		}
		target.render = func(r *web.Request, parentID int64) (string, error) {
			return target.renderWithPrefix(r, parentID, inlinePrefix(*target))
		}
		target.saveWithPrefix = func(ctx context.Context, r *web.Request, parentID int64, usePrefix string) error {
			return saveInlineFormSet[T](ctx, r, parentID, usePrefix, parentField, pkName, editableNames, *target)
		}
		target.save = func(ctx context.Context, r *web.Request, parentID int64) error {
			return target.saveWithPrefix(ctx, r, parentID, inlinePrefix(*target))
		}
	}
	inline.bind = bind
	bind(&inline)
	return inline
}

// Bind re-applies the inline's generated render/save functions after its
// options were changed. Registrations do this automatically; direct callers
// that mutate an inline returned by InlineFor must call it before use.
func (inline *Inline) Bind() {
	if inline == nil {
		return
	}
	bindInlineTree(inline, inline.BasePath)
}

func inlinePrefix(inline Inline) string {
	if inline.prefix != "" {
		return inline.prefix
	}
	if inline.schema.Name != "" {
		return "inline-" + strings.ToLower(inline.schema.Name)
	}
	label := strings.TrimSpace(strings.ToLower(inline.Label))
	var builder strings.Builder
	for _, r := range label {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			builder.WriteRune(r)
		} else if builder.Len() > 0 {
			builder.WriteByte('-')
		}
	}
	name := strings.Trim(builder.String(), "-")
	if name == "" {
		name = "inline"
	}
	return "inline-" + name
}

func bindInlineTree(inline *Inline, basePath string) {
	if inline.bind != nil {
		inline.bind(inline)
	}
	if basePath != "" && inline.BasePath == "" {
		inline.BasePath = basePath
	}
	for i := range inline.Nested {
		bindInlineTree(&inline.Nested[i], basePath)
	}
}

func bindInlineWithParent(inline *Inline, parent orm.SchemaModel, basePath string) {
	if inline.generic {
		inline.parentApp = parent.AppLabel
		inline.parentModel = parent.Name
	}
	bindInlineTree(inline, basePath)
	for i := range inline.Nested {
		bindInlineWithParent(&inline.Nested[i], inline.schema, basePath)
	}
}

func cloneInline(inline Inline) Inline {
	out := inline
	if len(inline.Nested) > 0 {
		out.Nested = make([]Inline, len(inline.Nested))
		for i, child := range inline.Nested {
			out.Nested[i] = cloneInline(child)
		}
	}
	return out
}

// GenericInlineFor builds an editable inline for a model using a generic
// foreign key (ContentType + ObjectID fields, normally from embedding
// contenttypes.GenericForeignKey). The parent content type is filled
// automatically from the admin registration of the parent model.
func GenericInlineFor[T any](contentTypeField, objectIDField string, fields ...string) Inline {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		panic(err)
	}
	if contentTypeField == "" {
		contentTypeField = "ContentType"
	}
	if objectIDField == "" {
		objectIDField = "ObjectID"
	}
	if _, ok := fieldByName(schema, contentTypeField); !ok {
		panic(fmt.Sprintf("admin: inline content type field %q not found on %s", contentTypeField, schema.Name))
	}
	if _, ok := fieldByName(schema, objectIDField); !ok {
		panic(fmt.Sprintf("admin: inline object id field %q not found on %s", objectIDField, schema.Name))
	}
	editableNames := make([]string, 0, len(fields))
	for _, name := range fields {
		if name == contentTypeField || name == objectIDField {
			continue
		}
		if field, ok := fieldByName(schema, name); ok && !field.PrimaryKey {
			editableNames = append(editableNames, name)
		}
	}
	if len(fields) == 0 {
		for _, field := range schema.Fields {
			if field.PrimaryKey || field.Name == contentTypeField || field.Name == objectIDField {
				continue
			}
			editableNames = append(editableNames, field.Name)
		}
	}
	allNames := make([]string, 0, len(schema.Fields))
	for _, field := range schema.Fields {
		allNames = append(allNames, field.Name)
	}
	pkName := primaryKeyName(schema)
	prefix := "inline-" + strings.ToLower(schema.Name)
	inline := Inline{
		Label:            schema.Name,
		fields:           editableNames,
		schema:           schema,
		editable:         true,
		prefix:           prefix,
		generic:          true,
		contentTypeField: contentTypeField,
		objectIDField:    objectIDField,
		Extra:            1,
		CanDelete:        true,
		CanDeleteExtra:   true,
		enctype:          "application/x-www-form-urlencoded",
	}
	for _, name := range editableNames {
		field, _ := fieldByName(schema, name)
		if field.Type == "FileField" || field.Type == "ImageField" {
			inline.enctype = "multipart/form-data"
		}
	}
	bind := func(target *Inline) {
		target.list = func(ctx context.Context, parentID int64) ([]map[string]any, error) {
			return genericInlineRows[T](ctx, *target, parentID, allNames)
		}
		target.renderWithPrefix = func(r *web.Request, parentID int64, usePrefix string) (string, error) {
			rows, err := loadInlineRows(r.Context(), parentID, *target)
			if err != nil {
				return "", err
			}
			formset, ids, err := bindInlineFormSet[T](r, usePrefix, editableNames, rows, *target)
			if err != nil {
				return "", err
			}
			basePath := target.BasePath
			if basePath == "" {
				basePath = "/admin/"
			}
			return renderInlineFormSet(formset.FormSet, r, usePrefix, target.Label, ids, *target, basePath)
		}
		target.render = func(r *web.Request, parentID int64) (string, error) {
			return target.renderWithPrefix(r, parentID, inlinePrefix(*target))
		}
		target.saveWithPrefix = func(ctx context.Context, r *web.Request, parentID int64, usePrefix string) error {
			return saveInlineFormSet[T](ctx, r, parentID, usePrefix, objectIDField, pkName, editableNames, *target)
		}
		target.save = func(ctx context.Context, r *web.Request, parentID int64) error {
			return target.saveWithPrefix(ctx, r, parentID, inlinePrefix(*target))
		}
	}
	inline.bind = bind
	bind(&inline)
	return inline
}

// GenericTabularInlineFor is the tabular presentation of GenericInlineFor.
func GenericTabularInlineFor[T any](contentTypeField, objectIDField string, fields ...string) Inline {
	inline := GenericInlineFor[T](contentTypeField, objectIDField, fields...)
	inline.Style = "tabular"
	return inline
}

// GenericStackedInlineFor is the stacked presentation of GenericInlineFor.
func GenericStackedInlineFor[T any](contentTypeField, objectIDField string, fields ...string) Inline {
	inline := GenericInlineFor[T](contentTypeField, objectIDField, fields...)
	inline.Style = "stacked"
	return inline
}

func genericInlineRows[T any](ctx context.Context, inline Inline, parentID int64, names []string) ([]map[string]any, error) {
	if parentID <= 0 {
		return nil, nil
	}
	ct, err := contenttypes.Get(ctx, inline.parentApp, strings.ToLower(inline.parentModel))
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	records, err := orm.Objects[T]().
		Filter(inline.contentTypeField, ct.ID).
		Filter(inline.objectIDField, parentID).
		Values(ctx, names...)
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
			if field, ok := byName[name]; ok {
				row[name] = record[field.Column]
			}
		}
		out = append(out, row)
	}
	return out, nil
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

func loadInlineRows(ctx context.Context, parentID int64, inline Inline) ([]map[string]any, error) {
	if parentID <= 0 {
		return nil, nil
	}
	if inline.Queryset != nil {
		return inline.Queryset(ctx, parentID)
	}
	if inline.list != nil {
		return inline.list(ctx, parentID)
	}
	return nil, nil
}

func inlineExtra(inline Inline, ctx context.Context) int {
	if inline.GetExtra != nil {
		extra := inline.GetExtra(ctx)
		if extra < 0 {
			return 0
		}
		return extra
	}
	if inline.Extra <= 0 {
		return 1
	}
	return inline.Extra
}

func inlineMinNum(inline Inline, ctx context.Context) int {
	if inline.GetMinNum != nil {
		value := inline.GetMinNum(ctx)
		if value < 0 {
			return 0
		}
		return value
	}
	return inline.MinNum
}

func inlineMaxNum(inline Inline, ctx context.Context) int {
	if inline.GetMaxNum != nil {
		value := inline.GetMaxNum(ctx)
		if value < 0 {
			return 0
		}
		return value
	}
	return inline.MaxNum
}

func applyInlineFormfieldHooks[T any](ctx context.Context, formset *forms.ModelFormSet[T], inline Inline) {
	for _, modelForm := range formset.ModelForms() {
		for _, formField := range modelForm.Fields() {
			schemaField, ok := fieldByName(inline.schema, formField.Name)
			if !ok {
				for _, relation := range inline.schema.ManyToMany {
					if relation.Name == formField.Name {
						schemaField = orm.SchemaField{Name: relation.Name, Type: "ManyToMany"}
						ok = true
						break
					}
				}
			}
			if inline.FormfieldForDbField != nil {
				inline.FormfieldForDbField(ctx, nil, schemaField, formField)
			}
			if !ok {
				continue
			}
			switch schemaField.Type {
			case "ForeignKey", "OneToOne":
				if inline.FormfieldForForeignKey != nil {
					inline.FormfieldForForeignKey(ctx, nil, schemaField, formField)
				}
			case "ManyToMany":
				if inline.FormfieldForManyToMany != nil {
					inline.FormfieldForManyToMany(ctx, nil, schemaField, formField)
				}
			}
			if len(schemaField.Choices) > 0 && inline.FormfieldForChoiceField != nil {
				inline.FormfieldForChoiceField(ctx, nil, schemaField, formField)
			}
		}
	}
}

// InlineQueryset installs a typed queryset hook on an inline built with
// InlineFor/EditableInlineFor. The hook runs before rows are loaded.
func InlineQueryset[T any](inline *Inline, parentField string, hook func(ctx context.Context, qs *orm.QuerySet[T]) *orm.QuerySet[T]) {
	if inline == nil {
		return
	}
	schema := inline.schema
	names := make([]string, 0, len(schema.Fields))
	for _, field := range schema.Fields {
		names = append(names, field.Name)
	}
	inline.Queryset = func(ctx context.Context, parentID int64) ([]map[string]any, error) {
		if parentID <= 0 {
			return nil, nil
		}
		qs := orm.Objects[T]().Filter(parentField, parentID)
		if hook != nil {
			qs = hook(ctx, qs)
		}
		records, err := qs.Values(ctx, names...)
		if err != nil {
			return nil, err
		}
		byName := make(map[string]orm.SchemaField, len(schema.Fields))
		for _, field := range schema.Fields {
			byName[field.Name] = field
		}
		rows := make([]map[string]any, 0, len(records))
		for _, record := range records {
			row := make(map[string]any, len(names))
			for _, name := range names {
				row[name] = record[byName[name].Column]
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
}

func bindInlineFormSet[T any](r *web.Request, prefix string, fields []string, rows []map[string]any, inline Inline) (*forms.ModelFormSet[T], []string, error) {
	if r.Method == "POST" && r.PostFormValue(prefix+"-TOTAL_FORMS") != "" {
		formset, err := forms.NewModelFormSet[T](prefix, 0, fields...)
		if err != nil {
			return nil, nil, err
		}
		formset.SetCanDelete(inline.CanDelete)
		formset.SetCanDeleteExtra(inline.CanDeleteExtra)
		minNum, maxNum := inlineMinNum(inline, r.Context()), inlineMaxNum(inline, r.Context())
		if minNum > 0 || maxNum > 0 {
			formset.SetLimits(minNum, maxNum)
		}
		applyInlineFormfieldHooks(r.Context(), formset, inline)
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
	extra := inlineExtra(inline, r.Context())
	count := len(rows) + extra
	formset, err := forms.NewModelFormSet[T](prefix, count, fields...)
	if err != nil {
		return nil, nil, err
	}
	formset.SetInitialForms(len(rows))
	formset.SetCanDelete(inline.CanDelete)
	formset.SetCanDeleteExtra(inline.CanDeleteExtra)
	minNum, maxNum := inlineMinNum(inline, r.Context()), inlineMaxNum(inline, r.Context())
	if minNum > 0 || maxNum > 0 {
		formset.SetLimits(minNum, maxNum)
	}
	applyInlineFormfieldHooks(r.Context(), formset, inline)
	ids := make([]string, count)
	for index, row := range rows {
		formset.ModelForms()[index].SetInitial(row)
		if raw, ok := row["ID"]; ok && raw != nil {
			ids[index] = fmt.Sprint(raw)
		}
	}
	return formset, ids, nil
}

func renderInlineFormSet(formset *forms.FormSet, r *web.Request, prefix, label string, ids []string, inline Inline, basePath string) (string, error) {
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
	nestedHTML := make(map[int]string)
	if len(inline.Nested) > 0 {
		user, _ := auth.CurrentUser(r)
		for index := range formset.Forms() {
			id := ""
			if index < len(ids) {
				id = ids[index]
			}
			if r.Method == "POST" {
				if submitted := r.PostFormValue(prefix + "-" + strconv.Itoa(index) + "-id"); submitted != "" {
					id = submitted
				}
			}
			parentID := int64(0)
			if id != "" {
				if parsed, err := strconv.ParseInt(id, 10, 64); err == nil && parsed > 0 {
					parentID = parsed
				}
			}
			var nestedBuilder strings.Builder
			for _, child := range inline.Nested {
				if child.Permission != "" && !inlineAllowed(r.Context(), user, child) {
					continue
				}
				childPrefix := prefix + "-" + strconv.Itoa(index) + "-" + inlinePrefix(child)
				rendered, err := child.renderWithPrefix(r, parentID, childPrefix)
				if err != nil {
					return "", err
				}
				nestedBuilder.WriteString(rendered)
			}
			nestedHTML[index] = nestedBuilder.String()
		}
	}
	before := func(index int) string {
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
	}
	var after func(int) string
	if len(inline.Nested) > 0 {
		after = func(index int) string { return nestedHTML[index] }
	}
	builder.WriteString(formset.AsDivWithAround(before, after))
	builder.WriteString(`</div>`)
	return builder.String(), nil
}

func saveInlineFormSet[T any](ctx context.Context, r *web.Request, parentID int64, prefix, parentField, pkName string, fields []string, inline Inline) error {
	formset, err := forms.NewModelFormSet[T](prefix, 0, fields...)
	if err != nil {
		return err
	}
	defer formset.Close()
	formset.SetCanDelete(inline.CanDelete)
	formset.SetCanDeleteExtra(inline.CanDeleteExtra)
	minNum, maxNum := inlineMinNum(inline, ctx), inlineMaxNum(inline, ctx)
	if minNum > 0 || maxNum > 0 {
		formset.SetLimits(minNum, maxNum)
	}
	applyInlineFormfieldHooks(ctx, formset, inline)
	// ctx carries the transaction saving the parent: relation lookups made
	// while validating must run inside it, or SQLite would wait for itself.
	if err := formset.BindStreamingRequest(r.Request.WithContext(ctx)); err != nil {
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
		if inline.generic {
			ok, err := genericInlineBelongsTo(ctx, reflect.ValueOf(object).Elem(), inline, parentID)
			if err != nil {
				return err
			}
			if !ok {
				return errs.ImproperlyConfigured("admin: inline row %d does not belong to this parent", id)
			}
		} else if inlineParentID(reflect.ValueOf(object).Elem(), parentField) != parentID {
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
		if inline.generic {
			setGenericInlineParent(ctx, reflect.ValueOf(model).Elem(), inline, parentID)
			return
		}
		setInlineParent(reflect.ValueOf(model).Elem(), parentField, parentID)
	}
	if _, err := formset.SaveWithObjects(ctx, existing); err != nil {
		return err
	}
	if len(inline.Nested) > 0 {
		user, _ := auth.CurrentUser(r)
		for index := 0; index < total; index++ {
			if formset.Deleted(index) {
				continue
			}
			saved := formset.SavedAt(index)
			if saved == nil {
				continue
			}
			childID, err := adminObjectID(saved)
			if err != nil {
				return err
			}
			for _, child := range inline.Nested {
				if child.Permission != "" && !inlineAllowed(ctx, user, child) {
					continue
				}
				childPrefix := prefix + "-" + strconv.Itoa(index) + "-" + inlinePrefix(child)
				if err := child.saveWithPrefix(ctx, r, childID, childPrefix); err != nil {
					return err
				}
			}
		}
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
		if field.Type == "ManyToMany" {
			continue
		}
		target := value.FieldByName(field.Name)
		if !target.IsValid() {
			continue
		}
		if field.Type == "ForeignKey" || field.Type == "OneToOne" {
			if key := relationKey(target); key != nil {
				out[field.Name] = key
			}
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

func genericInlineBelongsTo(ctx context.Context, value reflect.Value, inline Inline, parentID int64) (bool, error) {
	ct, err := contenttypes.Get(ctx, inline.parentApp, strings.ToLower(inline.parentModel))
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return false, nil
		}
		return false, err
	}
	ctField := value.FieldByName(inline.contentTypeField)
	idField := value.FieldByName(inline.objectIDField)
	if !ctField.IsValid() || !idField.IsValid() {
		return false, nil
	}
	return ctField.FieldByName("ID").Int() == ct.ID && idField.Int() == parentID, nil
}

func setGenericInlineParent(ctx context.Context, value reflect.Value, inline Inline, parentID int64) {
	ct, err := contenttypes.Get(ctx, inline.parentApp, strings.ToLower(inline.parentModel))
	if err != nil {
		return
	}
	ctField := value.FieldByName(inline.contentTypeField)
	idField := value.FieldByName(inline.objectIDField)
	if !ctField.IsValid() || !idField.IsValid() {
		return
	}
	if target := ctField.FieldByName("ID"); target.IsValid() && target.CanSet() {
		target.SetInt(ct.ID)
	}
	if loaded := ctField.FieldByName("Value"); loaded.IsValid() && loaded.CanSet() {
		loaded.Set(reflect.ValueOf(ct))
	}
	if idField.CanSet() {
		idField.SetInt(parentID)
	}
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

// relationKey returns the primary key a foreign key field holds, or nil.
func relationKey(field reflect.Value) any {
	if key := field.FieldByName("Key"); key.IsValid() && !key.IsNil() {
		return key.Interface()
	}
	if id := field.FieldByName("ID"); id.IsValid() && id.Int() != 0 {
		return id.Int()
	}
	return nil
}
