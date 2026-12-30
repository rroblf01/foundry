package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/contrib/contenttypes"
	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

// LogEntry is the admin change history, the counterpart of Django's
// admin.LogEntry.
type LogEntry struct {
	orm.Model
	ActionTime    time.Time         `foundry:"DateTimeField,auto_now_add"`
	User          orm.FK[auth.User] `foundry:"ForeignKey,on_delete=SET_NULL,null,related_name=admin_log_entries"`
	Actor         string            `foundry:"CharField,max_length=150,blank"`
	AppLabel      string            `foundry:"CharField,max_length=100"`
	ModelName     string            `foundry:"CharField,max_length=100"`
	ObjectID      int64             `foundry:"BigIntegerField"`
	ObjectRepr    string            `foundry:"CharField,max_length=255"`
	Action        string            `foundry:"CharField,max_length=10"`
	ChangeMessage string            `foundry:"TextField,blank"`
	// Snapshot is a JSON object with the object's field values immediately
	// before the change. Entries without a snapshot cannot be reverted.
	Snapshot string `foundry:"TextField,blank"`
}

// Meta sets the Django-compatible table name.
func (LogEntry) Meta() orm.Meta {
	return orm.Meta{TableName: "admin_log_entry", Ordering: []string{"-ActionTime"}}
}

func init() {
	_ = orm.TryRegister[LogEntry]()
	// "migrate" creates the table, as auth does with its own.
	migrations.RegisterTablePrerequisite([]string{"admin_log_entry"}, installHistory)
}

// Install creates the admin history table and the content types table.
// "migrate" creates them; call it directly in tests and embedded apps.
func Install(ctx context.Context, connection db.DB) error {
	if err := installHistory(ctx, connection); err != nil {
		return err
	}
	// Generic inlines are part of the admin package, so install the content
	// types table alongside the history table to keep dumpdata/admin usable.
	if err := contenttypes.Install(ctx, connection); err != nil {
		return fmt.Errorf("admin: install content types: %w", err)
	}
	return nil
}

func installHistory(ctx context.Context, connection db.DB) error {
	dialect := strings.ToLower(connection.Dialect().Name())
	id := "BIGSERIAL PRIMARY KEY"
	intType := "BIGINT"
	timestamp := "TIMESTAMPTZ"
	snapshot := `TEXT NOT NULL DEFAULT ''`
	addSnapshot := `ALTER TABLE admin_log_entry ADD COLUMN snapshot TEXT NOT NULL DEFAULT ''`
	switch dialect {
	case "sqlite":
		id = "INTEGER PRIMARY KEY"
		intType = "INTEGER"
		timestamp = "TEXT"
	case "mysql":
		id = "BIGINT AUTO_INCREMENT PRIMARY KEY"
		timestamp = "DATETIME(6)"
		// MySQL/MariaDB reject literal defaults on TEXT columns.
		snapshot = "TEXT NOT NULL"
		addSnapshot = "ALTER TABLE admin_log_entry ADD COLUMN snapshot TEXT NOT NULL"
	}
	statement := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS admin_log_entry (
		id %s,
		action_time %s NOT NULL,
		user_id %s,
		actor TEXT NOT NULL,
		app_label TEXT NOT NULL,
		model_name TEXT NOT NULL,
		object_id %s NOT NULL,
		object_repr TEXT NOT NULL,
		action TEXT NOT NULL,
		change_message TEXT NOT NULL,
		snapshot %s
	)`, id, timestamp, intType, intType, snapshot)
	_, err := connection.Exec(ctx, statement)
	if err != nil {
		return fmt.Errorf("admin: install history: %w", err)
	}
	// Older installations predate the snapshot column.
	if _, err := connection.Exec(ctx, addSnapshot); err != nil {
		// The column already exists or the backend rejects the duplicate.
		_ = err
	}
	return nil
}

func recordLog(ctx context.Context, user *auth.User, admin *ModelAdmin, action string, objectID int64, objectRepr, message string) error {
	return recordLogSnapshot(ctx, user, admin, action, objectID, objectRepr, message, nil)
}

func recordLogSnapshot(ctx context.Context, user *auth.User, admin *ModelAdmin, action string, objectID int64, objectRepr, message string, snapshot map[string]any) error {
	if user == nil {
		return nil
	}
	entry := &LogEntry{
		Actor:         user.Username,
		AppLabel:      admin.AppLabel,
		ModelName:     admin.Name,
		ObjectID:      objectID,
		ObjectRepr:    objectRepr,
		Action:        action,
		ChangeMessage: message,
	}
	if len(snapshot) > 0 {
		encoded, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		entry.Snapshot = string(encoded)
	}
	if err := entry.User.Set(user); err != nil {
		return err
	}
	return orm.Create(ctx, entry)
}

func recordBulkAction(ctx context.Context, user *auth.User, admin *ModelAdmin, action *Action, ids []int64) error {
	actionName := action.LogAction
	if actionName == "" {
		actionName = "change"
	}
	message := action.LogMessage
	if message == "" {
		message = action.Label
	}
	if message == "" {
		message = action.Name
	}
	for _, id := range ids {
		if err := recordLog(ctx, user, admin, actionName, id, objectLabel(ctx, admin, id), message); err != nil {
			return err
		}
	}
	return nil
}

func objectRepr(admin *ModelAdmin, objectID int64) string {
	return fmt.Sprintf("%s %d", admin.VerboseName, objectID)
}

func objectDisplay(admin *ModelAdmin, object any, objectID int64) string {
	if stringer, ok := object.(fmt.Stringer); ok {
		if text := strings.TrimSpace(stringer.String()); text != "" {
			return text
		}
	}
	return objectRepr(admin, objectID)
}

func changedFieldMessage(before, after map[string]any) string {
	var changed []string
	for name, value := range before {
		if fmt.Sprint(value) != fmt.Sprint(after[name]) {
			changed = append(changed, fmt.Sprintf("%s (%v -> %v)", name, value, after[name]))
		}
	}
	for name, value := range after {
		if _, ok := before[name]; !ok {
			changed = append(changed, fmt.Sprintf("%s (-> %v)", name, value))
		}
	}
	if len(changed) == 0 {
		return ""
	}
	sortStrings(changed)
	return "Changed " + strings.Join(changed, ", ")
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

func decodeSnapshot(schema orm.SchemaModel, raw string) (map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var values map[string]any
	if err := decoder.Decode(&values); err != nil {
		return nil, err
	}
	for _, field := range schema.Fields {
		value, ok := values[field.Name]
		if !ok {
			continue
		}
		converted, err := snapshotValue(field, value)
		if err != nil {
			return nil, fmt.Errorf("snapshot field %s: %w", field.Name, err)
		}
		values[field.Name] = converted
	}
	return values, nil
}

func snapshotValue(field orm.SchemaField, value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	switch field.Type {
	case "IntegerField", "BigIntegerField", "SmallIntegerField",
		"PositiveIntegerField", "PositiveBigIntegerField", "PositiveSmallIntegerField",
		"AutoField", "BigAutoField", "SmallAutoField", "ForeignKey", "OneToOne":
		switch typed := value.(type) {
		case json.Number:
			number, err := typed.Int64()
			if err != nil {
				return nil, err
			}
			return number, nil
		case float64:
			return int64(typed), nil
		case string:
			number, err := strconv.ParseInt(typed, 10, 64)
			if err != nil {
				return nil, err
			}
			return number, nil
		}
	case "FloatField", "DecimalField":
		switch typed := value.(type) {
		case json.Number:
			number, err := typed.Float64()
			if err != nil {
				return nil, err
			}
			return number, nil
		case float64:
			return typed, nil
		case string:
			number, err := strconv.ParseFloat(typed, 64)
			if err != nil {
				return nil, err
			}
			return number, nil
		}
	case "BooleanField":
		switch typed := value.(type) {
		case bool:
			return typed, nil
		case json.Number:
			return typed.String() != "0", nil
		case float64:
			return typed != 0, nil
		}
	case "DateField":
		if text, ok := value.(string); ok {
			if stamp, err := time.Parse("2006-01-02", text); err == nil {
				return stamp, nil
			}
			return db.ParseTime(text)
		}
	case "DateTimeField":
		if text, ok := value.(string); ok {
			return db.ParseTime(text)
		}
	case "TimeField":
		if text, ok := value.(string); ok {
			return db.ParseTime(text)
		}
	}
	return value, nil
}

func historyRevert(w http.ResponseWriter, r *web.Request) {
	admin, user, ok := requireModel(w, r, "change")
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		web.BadRequest(w, r, "Revert requires POST.")
		return
	}
	id, err := r.ParamInt("id")
	if err != nil {
		web.NotFound(w, r)
		return
	}
	logID, err := r.ParamInt("log")
	if err != nil {
		web.NotFound(w, r)
		return
	}
	entry, err := orm.Objects[LogEntry]().Get(r.Context(), "ID", logID)
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if entry.AppLabel != admin.AppLabel || entry.ModelName != admin.Name || entry.ObjectID != id {
		web.NotFound(w, r)
		return
	}
	if entry.Snapshot == "" {
		web.BadRequest(w, r, "This history entry has no snapshot and cannot be reverted.")
		return
	}
	permission := "change"
	switch entry.Action {
	case "add":
		permission = "delete"
	case "delete":
		permission = "add"
	case "change":
		permission = "change"
	}
	if allowed, err := admin.permissionAllowed(r.Context(), user, permission, nil); err != nil {
		web.ServerError(w, r, err)
		return
	} else if !allowed {
		web.PermissionDenied(w, r)
		return
	}
	var values map[string]any
	if entry.Action != "add" {
		values, err = decodeSnapshot(admin.Schema, entry.Snapshot)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
	}
	err = orm.Atomic(r.Context(), func(ctx context.Context) error {
		if entry.Action == "add" {
			if err := admin.deleteIDs(ctx, []int64{id}); err != nil {
				return err
			}
		} else if err := admin.restoreValues(ctx, id, values); err != nil {
			return err
		}
		return admin.logChange(ctx, user, id, objectLabel(ctx, admin, id),
			fmt.Sprintf("Reverted history entry %d", entry.ID))
	})
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	admin.messageUser(r, user, "success", "History entry reverted.")
	http.Redirect(w, r.Request, fmt.Sprintf("%s%s/%s/%d/history/",
		admin.Site.Prefix(), admin.AppLabel, strings.ToLower(admin.Name), id), http.StatusFound)
}

func historyView(w http.ResponseWriter, r *web.Request) {
	admin, user, ok := requireModel(w, r, "view")
	if !ok {
		return
	}
	id, err := r.ParamInt("id")
	if err != nil {
		web.NotFound(w, r)
		return
	}
	object, objectErr := admin.get(r.Context(), id)
	if objectErr != nil && !errors.Is(objectErr, errs.ErrDoesNotExist) {
		web.ServerError(w, r, objectErr)
		return
	}
	entries, err := orm.Objects[LogEntry]().
		Filter("AppLabel", admin.AppLabel).
		Filter("ModelName", admin.Name).
		Filter("ObjectID", id).
		OrderBy("-ActionTime").
		Limit(100).
		All(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	if objectErr != nil && len(entries) == 0 {
		web.NotFound(w, r)
		return
	}
	label := objectRepr(admin, id)
	if objectErr == nil {
		label = objectDisplay(admin, object, id)
	} else {
		for _, entry := range entries {
			if text := strings.TrimSpace(entry.ObjectRepr); text != "" {
				label = text
				break
			}
		}
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, `<p>%s</p>`, html.EscapeString(label))
	if len(entries) == 0 {
		fmt.Fprintf(&builder, `<p class="muted">%s</p>`, html.EscapeString(siteText(r.Context(), "No history entries.")))
	} else {
		revertable := false
		for _, entry := range entries {
			if entry.Snapshot != "" {
				revertable = true
				break
			}
		}
		builder.WriteString(`<table><thead><tr><th scope="col">When</th><th scope="col">User</th><th scope="col">Action</th><th scope="col">Message</th>`)
		if revertable {
			builder.WriteString(`<th scope="col">Revert</th>`)
		}
		builder.WriteString(`</tr></thead><tbody>`)
		for _, entry := range entries {
			fmt.Fprintf(&builder, `<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td>`,
				html.EscapeString(entry.ActionTime.Format("2006-01-02 15:04:05")),
				html.EscapeString(entry.Actor),
				html.EscapeString(entry.Action),
				html.EscapeString(entry.ChangeMessage))
			if revertable {
				if entry.Snapshot == "" {
					builder.WriteString(`<td></td>`)
				} else {
					fmt.Fprintf(&builder, `<td><form class="inline" method="post" action="%s%s/%s/%d/history/%d/revert/">%s<button class="button secondary" type="submit">%s</button></form></td>`,
						html.EscapeString(admin.Site.Prefix()), html.EscapeString(admin.AppLabel),
						strings.ToLower(admin.Name), id, entry.ID, csrfField(r),
						html.EscapeString(siteText(r.Context(), "Revert")))
				}
			}
			builder.WriteString(`</tr>`)
		}
		builder.WriteString(`</tbody></table>`)
	}
	if objectErr == nil {
		fmt.Fprintf(&builder, `<p><a class="button secondary" href="%s%s/%s/%d/change/">%s</a></p>`,
			html.EscapeString(admin.Site.Prefix()), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), id,
			html.EscapeString(siteText(r.Context(), "Back to edit")))
	} else {
		fmt.Fprintf(&builder, `<p><a class="button secondary" href="%s">%s</a></p>`,
			html.EscapeString(listPath(admin)), html.EscapeString(siteText(r.Context(), "Back")))
	}
	page(w, r, user, "History: "+admin.VerboseName, builder.String())
}

func historyObjectLink(admin *ModelAdmin, entry *LogEntry) string {
	label := html.EscapeString(entry.ObjectRepr)
	if entry.ObjectID <= 0 || admin == nil {
		return label
	}
	base := fmt.Sprintf("%s%s/%s/%d", admin.Site.Prefix(), admin.AppLabel, strings.ToLower(admin.Name), entry.ObjectID)
	if entry.Action == "delete" {
		return fmt.Sprintf(`<a href="%s/history/">%s</a>`, html.EscapeString(base), label)
	}
	return fmt.Sprintf(`<a href="%s/change/">%s</a>`, html.EscapeString(base), label)
}

// recentActions renders the latest history entries the user may view.
func recentActions(ctx context.Context, user *auth.User, limit int) (string, error) {
	if limit <= 0 {
		limit = 10
	}
	entries, err := orm.Objects[LogEntry]().OrderBy("-ActionTime").Limit(int64(limit * 10)).All(ctx)
	if err != nil {
		return "", err
	}
	var builder strings.Builder
	builder.WriteString(`<section class="recent-actions">`)
	fmt.Fprintf(&builder, `<h2>%s</h2>`, html.EscapeString(siteText(ctx, "Recent actions")))
	visible := 0
	var rows strings.Builder
	for _, entry := range entries {
		if visible >= limit {
			break
		}
		admin, ok := siteFrom(ctx).Lookup(entry.AppLabel, strings.ToLower(entry.ModelName))
		if !ok {
			continue
		}
		if user == nil {
			continue
		}
		if !user.IsSuperuser {
			allowed, err := user.HasPerm(ctx, "view_"+strings.ToLower(admin.Name))
			if err != nil || !allowed {
				continue
			}
		}
		object := historyObjectLink(admin, &entry)
		fmt.Fprintf(&rows, `<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
			html.EscapeString(entry.ActionTime.Format("2006-01-02 15:04:05")),
			html.EscapeString(entry.Actor),
			html.EscapeString(entry.Action),
			object,
			html.EscapeString(entry.ChangeMessage))
		visible++
	}
	if visible == 0 {
		fmt.Fprintf(&builder, `<p class="muted">%s</p></section>`, html.EscapeString(siteText(ctx, "No recent actions.")))
		return builder.String(), nil
	}
	builder.WriteString(`<table><thead><tr><th scope="col">When</th><th scope="col">User</th><th scope="col">Action</th><th scope="col">Object</th><th scope="col">Message</th></tr></thead><tbody>`)
	builder.WriteString(rows.String())
	builder.WriteString(`</tbody></table></section>`)
	return builder.String(), nil
}

// adminHistory renders the global change history with basic filters.
func adminHistory(w http.ResponseWriter, r *web.Request) {
	user, ok := staffUser(w, r)
	if !ok {
		return
	}
	query := r.Context()
	site := siteFrom(query)
	records := orm.Objects[LogEntry]().OrderBy("-ActionTime").Limit(200)
	if app := strings.TrimSpace(r.URL.Query().Get("app")); app != "" {
		records = records.Filter("AppLabel", app)
	}
	if model := strings.TrimSpace(r.URL.Query().Get("model")); model != "" {
		records = records.Filter("ModelName", model)
	}
	if action := strings.TrimSpace(r.URL.Query().Get("action")); action != "" {
		records = records.Filter("Action", action)
	}
	if actor := strings.TrimSpace(r.URL.Query().Get("actor")); actor != "" {
		records = records.Filter("Actor", actor)
	}
	if term := strings.TrimSpace(r.URL.Query().Get("q")); term != "" {
		records = records.Filter("ObjectRepr__icontains", term)
	}
	entries, err := records.All(query)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	var builder strings.Builder
	builder.WriteString(`<form method="get" class="actions history-filters">`)
	builder.WriteString(`<label class="filter-field"><span class="filter-label">App</span><input type="text" name="app" value="` + html.EscapeString(r.URL.Query().Get("app")) + `" placeholder="App"></label>`)
	builder.WriteString(`<label class="filter-field"><span class="filter-label">Model</span><input type="text" name="model" value="` + html.EscapeString(r.URL.Query().Get("model")) + `" placeholder="Model"></label>`)
	builder.WriteString(`<label class="filter-field"><span class="filter-label">User</span><input type="text" name="actor" value="` + html.EscapeString(r.URL.Query().Get("actor")) + `" placeholder="User"></label>`)
	builder.WriteString(`<label class="filter-field"><span class="filter-label">Action</span><select name="action"><option value="">All actions</option>`)
	for _, action := range []string{"add", "change", "delete"} {
		selected := ""
		if r.URL.Query().Get("action") == action {
			selected = " selected"
		}
		fmt.Fprintf(&builder, `<option value="%s"%s>%s</option>`, action, selected, action)
	}
	builder.WriteString(`</select></label>`)
	builder.WriteString(`<label class="filter-field"><span class="filter-label">Object</span><input type="text" name="q" value="` + html.EscapeString(r.URL.Query().Get("q")) + `" placeholder="Object"></label>`)
	builder.WriteString(`<button class="button" type="submit">Filter</button></form>`)
	if len(entries) == 0 {
		builder.WriteString(`<p class="muted">No history entries.</p>`)
	} else {
		builder.WriteString(`<table><thead><tr><th scope="col">When</th><th scope="col">User</th><th scope="col">Action</th><th scope="col">Object</th><th scope="col">Message</th></tr></thead><tbody>`)
		for _, entry := range entries {
			admin, ok := site.Lookup(entry.AppLabel, strings.ToLower(entry.ModelName))
			if !user.IsSuperuser {
				if !ok || admin == nil {
					continue
				}
				allowed, err := user.HasPerm(query, "view_"+strings.ToLower(admin.Name))
				if err != nil {
					web.ServerError(w, r, err)
					return
				}
				if !allowed {
					continue
				}
			}
			object := historyObjectLink(admin, &entry)
			fmt.Fprintf(&builder, `<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
				html.EscapeString(entry.ActionTime.Format("2006-01-02 15:04:05")),
				html.EscapeString(entry.Actor), html.EscapeString(entry.Action), object,
				html.EscapeString(entry.ChangeMessage))
		}
		builder.WriteString(`</tbody></table>`)
	}
	page(w, r, user, "History", builder.String())
}
