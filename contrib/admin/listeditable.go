package admin

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

const listEditablePrefix = "list_editable_"

// saveListEditable validates and saves the in-place changelist edits. The
// returned submitted values are used to re-render the page on validation
// errors.
func (admin *ModelAdmin) saveListEditable(r *web.Request, user *auth.User) ([]string, map[int64]map[string]string, error) {
	editable := make(map[string]bool, len(admin.Options.ListEditable))
	for _, name := range admin.Options.ListEditable {
		editable[name] = true
	}
	submitted := make(map[int64]map[string]string)
	for key, values := range r.PostForm {
		if !strings.HasPrefix(key, listEditablePrefix) {
			continue
		}
		id, field, ok := parseListEditableName(strings.TrimPrefix(key, listEditablePrefix))
		if !ok {
			continue
		}
		if field == "presence" {
			if submitted[id] == nil {
				submitted[id] = make(map[string]string)
			}
			continue
		}
		if !editable[field] {
			continue
		}
		if submitted[id] == nil {
			submitted[id] = make(map[string]string)
		}
		if len(values) > 0 {
			submitted[id][field] = values[0]
		} else {
			submitted[id][field] = ""
		}
	}
	if len(submitted) == 0 {
		return nil, submitted, nil
	}
	ids := make([]int64, 0, len(submitted))
	for id := range submitted {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	type pendingEdit struct {
		id     int64
		form   Form
		object any
		before map[string]any
	}
	var pending []pendingEdit
	var messages []string
	for _, id := range ids {
		object, err := admin.get(r.Context(), id)
		if err != nil {
			if errors.Is(err, errs.ErrDoesNotExist) {
				messages = append(messages, fmt.Sprintf("Row %d: object no longer exists.", id))
				continue
			}
			return nil, submitted, err
		}
		form, err := admin.newListForm()
		if err != nil {
			return nil, submitted, err
		}
		values := url.Values{}
		for _, name := range admin.Options.ListEditable {
			values.Set(name, submitted[id][name])
		}
		form.Bind(values)
		if !form.IsValid() {
			for field, fieldMessages := range form.Errors() {
				for _, message := range fieldMessages {
					if field == "" {
						messages = append(messages, fmt.Sprintf("Row %d: %s", id, message))
					} else {
						messages = append(messages, fmt.Sprintf("Row %d, %s: %s", id, field, message))
					}
				}
			}
			continue
		}
		before, err := admin.rowValues(r.Context(), id)
		if err != nil {
			return nil, submitted, err
		}
		pending = append(pending, pendingEdit{id: id, form: form, object: object, before: before})
	}
	if len(messages) > 0 {
		return messages, submitted, nil
	}
	err := orm.Atomic(r.Context(), func(ctx context.Context) error {
		for _, edit := range pending {
			if err := edit.form.SaveExisting(ctx, edit.object); err != nil {
				return err
			}
			after, err := admin.rowValues(ctx, edit.id)
			if err != nil {
				return err
			}
			if err := recordLog(ctx, user, admin, "change", edit.id,
				objectLabel(ctx, admin, edit.id), changedFieldMessage(edit.before, after)); err != nil {
				return err
			}
		}
		return nil
	})
	return nil, submitted, err
}

func parseListEditableName(raw string) (int64, string, bool) {
	index := strings.IndexByte(raw, '_')
	if index <= 0 || index == len(raw)-1 {
		return 0, "", false
	}
	id, err := strconv.ParseInt(raw[:index], 10, 64)
	if err != nil || id <= 0 {
		return 0, "", false
	}
	return id, raw[index+1:], true
}

func listInputValue(field orm.SchemaField, value any) string {
	if boolean, ok := value.(bool); ok {
		if boolean {
			return "on"
		}
		return ""
	}
	if stamp, ok := value.(time.Time); ok {
		switch field.Type {
		case "DateField":
			return stamp.Format("2006-01-02")
		case "TimeField":
			return stamp.Format("15:04:05")
		default:
			return stamp.Format("2006-01-02 15:04:05")
		}
	}
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func listEditableInput(id int64, name string, field orm.SchemaField, value string) string {
	inputName := listEditablePrefix + strconv.FormatInt(id, 10) + "_" + name
	if field.Type == "BooleanField" {
		checked := ""
		if value != "" {
			checked = " checked"
		}
		return `<input type="checkbox" name="` + html.EscapeString(inputName) + `" value="on"` + checked + `>`
	}
	inputType := "text"
	switch field.Type {
	case "IntegerField", "BigIntegerField", "SmallIntegerField", "PositiveIntegerField":
		inputType = "number"
	case "FloatField", "DecimalField":
		inputType = "number"
		return `<input type="` + inputType + `" step="any" name="` + html.EscapeString(inputName) + `" value="` + html.EscapeString(value) + `">`
	case "DateField":
		inputType = "date"
	case "DateTimeField":
		inputType = "datetime-local"
		return `<input type="` + inputType + `" step="1" name="` + html.EscapeString(inputName) + `" value="` + html.EscapeString(value) + `">`
	case "TimeField":
		inputType = "time"
		return `<input type="` + inputType + `" step="1" name="` + html.EscapeString(inputName) + `" value="` + html.EscapeString(value) + `">`
	}
	return `<input type="` + inputType + `" name="` + html.EscapeString(inputName) + `" value="` + html.EscapeString(value) + `">`
}
