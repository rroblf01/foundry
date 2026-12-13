package admin

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/contrib/auth"
	"github.com/rroblf01/foundry/db"
	"github.com/rroblf01/foundry/orm"
	"github.com/rroblf01/foundry/web"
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
}

// Meta sets the Django-compatible table name.
func (LogEntry) Meta() orm.Meta {
	return orm.Meta{TableName: "admin_log_entry", Ordering: []string{"-ActionTime"}}
}

func init() { _ = orm.TryRegister[LogEntry]() }

// Install creates the admin history table. Projects normally create it with a
// migration; this helper keeps the admin usable in tests and embedded apps.
func Install(ctx context.Context, connection db.DB) error {
	sqlite := strings.EqualFold(connection.Dialect().Name(), "sqlite")
	id := "BIGSERIAL PRIMARY KEY"
	intType := "BIGINT"
	timestamp := "TIMESTAMPTZ"
	if sqlite {
		id = "INTEGER PRIMARY KEY"
		intType = "INTEGER"
		timestamp = "TEXT"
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
		change_message TEXT NOT NULL
	)`, id, timestamp, intType, intType)
	_, err := connection.Exec(ctx, statement)
	if err != nil {
		return fmt.Errorf("admin: install history: %w", err)
	}
	return nil
}

func recordLog(ctx context.Context, user *auth.User, admin *ModelAdmin, action string, objectID int64, objectRepr, message string) error {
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
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	message = fmt.Sprintf("%s (selected IDs: %s)", message, strings.Join(parts, ", "))
	for _, id := range ids {
		if err := recordLog(ctx, user, admin, actionName, id, objectRepr(admin, id), message); err != nil {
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
	object, err := admin.get(r.Context(), id)
	if err != nil {
		web.NotFound(w, r)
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
	var builder strings.Builder
	fmt.Fprintf(&builder, `<p>%s</p>`, html.EscapeString(objectDisplay(admin, object, id)))
	if len(entries) == 0 {
		fmt.Fprintf(&builder, `<p class="muted">%s</p>`, html.EscapeString(siteText(r.Context(), "No history entries.")))
	} else {
		builder.WriteString(`<table><thead><tr><th scope="col">When</th><th scope="col">User</th><th scope="col">Action</th><th scope="col">Message</th></tr></thead><tbody>`)
		for _, entry := range entries {
			fmt.Fprintf(&builder, `<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
				html.EscapeString(entry.ActionTime.Format("2006-01-02 15:04:05")),
				html.EscapeString(entry.Actor),
				html.EscapeString(entry.Action),
				html.EscapeString(entry.ChangeMessage))
		}
		builder.WriteString(`</tbody></table>`)
	}
	fmt.Fprintf(&builder, `<p><a class="button secondary" href="%s%s/%s/%d/change/">%s</a></p>`,
		html.EscapeString(admin.Site.Prefix()), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), id,
		html.EscapeString(siteText(r.Context(), "Back to edit")))
	page(w, r, user, "History: "+admin.VerboseName, builder.String())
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
		object := html.EscapeString(entry.ObjectRepr)
		if entry.ObjectID > 0 {
			object = fmt.Sprintf(`<a href="%s%s/%s/%d/change/">%s</a>`,
				html.EscapeString(admin.Site.Prefix()), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name),
				entry.ObjectID, object)
		}
		fmt.Fprintf(&rows, `<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
			html.EscapeString(entry.ActionTime.Format("2006-01-02 15:04:05")),
			html.EscapeString(entry.Actor),
			html.EscapeString(entry.Action),
			object,
			html.EscapeString(entry.ChangeMessage))
		visible++
	}
	if visible == 0 {
		fmt.Fprintf(&builder, `<p class="muted">%s</p>`, html.EscapeString(siteText(ctx, "No recent actions.")))
		return builder.String(), nil
	}
	builder.WriteString(`<table><thead><tr><th>When</th><th>User</th><th>Action</th><th>Object</th><th>Message</th></tr></thead><tbody>`)
	builder.WriteString(rows.String())
	builder.WriteString(`</tbody></table>`)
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
	builder.WriteString(`<form method="get" class="actions">`)
	fmt.Fprintf(&builder, `<input type="text" name="app" value="%s" placeholder="App">`, html.EscapeString(r.URL.Query().Get("app")))
	fmt.Fprintf(&builder, `<input type="text" name="model" value="%s" placeholder="Model">`, html.EscapeString(r.URL.Query().Get("model")))
	fmt.Fprintf(&builder, `<input type="text" name="actor" value="%s" placeholder="User">`, html.EscapeString(r.URL.Query().Get("actor")))
	builder.WriteString(`<select name="action"><option value="">All actions</option>`)
	for _, action := range []string{"add", "change", "delete"} {
		selected := ""
		if r.URL.Query().Get("action") == action {
			selected = " selected"
		}
		fmt.Fprintf(&builder, `<option value="%s"%s>%s</option>`, action, selected, action)
	}
	builder.WriteString(`</select>`)
	fmt.Fprintf(&builder, `<input type="text" name="q" value="%s" placeholder="Object">`, html.EscapeString(r.URL.Query().Get("q")))
	builder.WriteString(`<button class="button" type="submit">Filter</button></form>`)
	if len(entries) == 0 {
		builder.WriteString(`<p class="muted">No history entries.</p>`)
	} else {
		builder.WriteString(`<table><thead><tr><th scope="col">When</th><th scope="col">User</th><th scope="col">Action</th><th scope="col">Object</th><th scope="col">Message</th></tr></thead><tbody>`)
		for _, entry := range entries {
			object := html.EscapeString(entry.ObjectRepr)
			if entry.ObjectID > 0 {
				if admin, found := site.Lookup(entry.AppLabel, strings.ToLower(entry.ModelName)); found {
					object = fmt.Sprintf(`<a href="%s%s/%s/%d/change/">%s</a>`,
						html.EscapeString(admin.Site.Prefix()), html.EscapeString(admin.AppLabel),
						strings.ToLower(admin.Name), entry.ObjectID, object)
				}
			}
			fmt.Fprintf(&builder, `<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
				html.EscapeString(entry.ActionTime.Format("2006-01-02 15:04:05")),
				html.EscapeString(entry.Actor), html.EscapeString(entry.Action), object,
				html.EscapeString(entry.ChangeMessage))
		}
		builder.WriteString(`</tbody></table>`)
	}
	page(w, r, user, "History", builder.String())
}
