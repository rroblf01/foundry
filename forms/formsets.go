package forms

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/files"
)

// FormSet manages multiple copies of a form, including Django's management
// form fields (TOTAL_FORMS, INITIAL_FORMS, MIN_NUM_FORMS and MAX_NUM_FORMS).
type FormSet struct {
	Prefix string

	factory    func() *Form
	beforeBind func()
	forms      []*Form
	deleted    []bool
	data       url.Values
	files      map[int]map[string][]*files.UploadedFile

	total          int
	initial        int
	minNum         int
	maxNum         int
	empty          []bool
	canDelete      bool
	canDeleteExtra bool
	bound          bool
	errors         []string
	ctx            context.Context

	cleaners      []func(*FormSet) error
	nonFormErrors []string
	cleaned       bool
}

// NewFormSet creates count forms with the given prefix. factory must return a
// fresh form with unprefixed field names.
func NewFormSet(prefix string, factory func() *Form, count int) *FormSet {
	if count < 0 {
		count = 0
	}
	formset := &FormSet{
		Prefix:         prefix,
		factory:        factory,
		total:          count,
		initial:        count,
		maxNum:         1000,
		canDeleteExtra: true,
	}
	formset.forms = make([]*Form, count)
	formset.deleted = make([]bool, count)
	for i := 0; i < count; i++ {
		formset.forms[i] = formset.newForm(i)
	}
	return formset
}

func (fs *FormSet) newForm(index int) *Form {
	var form *Form
	if fs.factory != nil {
		form = fs.factory()
	}
	if form == nil {
		form = New()
	}
	form.OmitRequiredAttribute = true
	form.SetPrefix(fs.formPrefix(index))
	return form
}

func (fs *FormSet) formPrefix(index int) string {
	if fs.Prefix == "" {
		return strconv.Itoa(index)
	}
	return fs.Prefix + "-" + strconv.Itoa(index)
}

// SetCanDelete enables the DELETE checkbox on each form.
func (fs *FormSet) SetCanDelete(enabled bool) { fs.canDelete = enabled }

// CanDelete reports whether deletion is enabled.
func (fs *FormSet) CanDelete() bool { return fs.canDelete }

// SetCanDeleteExtra controls whether DELETE checkboxes are rendered for extra
// (new) rows. Existing rows always keep their checkbox when deletion is on.
func (fs *FormSet) SetCanDeleteExtra(enabled bool) { fs.canDeleteExtra = enabled }

// SetLimits sets MIN_NUM_FORMS and MAX_NUM_FORMS.
func (fs *FormSet) SetLimits(min, max int) {
	if min < 0 {
		min = 0
	}
	if max < 0 {
		max = 0
	}
	fs.minNum, fs.maxNum = min, max
}

// Forms returns every form, including deleted ones.
func (fs *FormSet) Forms() []*Form { return fs.forms }

// Deleted reports whether form index is marked for deletion.
func (fs *FormSet) Deleted(index int) bool {
	if !fs.canDeleteExtra && index >= fs.initial {
		return false
	}
	return index >= 0 && index < len(fs.deleted) && fs.deleted[index]
}

// InitialForms returns INITIAL_FORMS.
func (fs *FormSet) InitialForms() int { return fs.initial }

// SetInitialForms marks the first n rows as existing (initial) rows. Extra
// rows start at index n and are the only ones affected by
// SetCanDeleteExtra(false).
func (fs *FormSet) SetInitialForms(count int) {
	if count < 0 {
		count = 0
	}
	if count > len(fs.forms) {
		count = len(fs.forms)
	}
	fs.initial = count
}

// TotalForms returns TOTAL_FORMS.
func (fs *FormSet) TotalForms() int { return len(fs.forms) }

// ManagementErrors returns errors in the management form.
func (fs *FormSet) ManagementErrors() []string { return fs.errors }

// ErrorMessages returns management errors followed by every form error.
func (fs *FormSet) ErrorMessages() []string {
	out := fs.NonFormErrors()
	for _, form := range fs.forms {
		for _, messages := range form.Errors() {
			out = append(out, messages...)
		}
	}
	return out
}

// AddForm appends a blank form and increments TOTAL_FORMS.
func (fs *FormSet) AddForm() *Form {
	form := fs.newForm(len(fs.forms))
	fs.forms = append(fs.forms, form)
	fs.deleted = append(fs.deleted, false)
	return form
}

// Bind attaches submitted values, expanding the prefixed management fields.
// SetContext attaches the context used to localize validation messages.
func (fs *FormSet) SetContext(ctx context.Context) *FormSet {
	fs.ctx = ctx
	return fs
}

func (fs *FormSet) context() context.Context {
	if fs.ctx == nil {
		return context.Background()
	}
	return fs.ctx
}

func (fs *FormSet) Bind(values url.Values) *FormSet {
	if fs.beforeBind != nil {
		fs.beforeBind()
	}
	fs.data = values
	fs.files = nil
	fs.bind()
	return fs
}

// BindFiles attaches uploaded files after Bind.
func (fs *FormSet) BindFiles(uploaded map[int]map[string][]*files.UploadedFile) *FormSet {
	fs.files = uploaded
	fs.bound = true
	for index, form := range fs.forms {
		if files, ok := uploaded[index]; ok {
			form.BindFiles(files)
		}
	}
	return fs
}

// BindStreamingRequest parses multipart formset data with MultipartReader and
// stores file parts in temporary files. Call Close when done.
func (fs *FormSet) BindStreamingRequest(r *http.Request) error {
	if r.MultipartForm != nil {
		// A middleware (for example CSRF token extraction) already parsed the
		// multipart body; MultipartReader cannot be used after that.
		return fs.BindRequest(r)
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		return fs.BindRequest(r)
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return err
	}
	values := make(url.Values)
	uploaded := make(map[int]map[string][]*files.UploadedFile)
	fail := func(err error) error {
		closeIntUploaded(uploaded)
		return err
	}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(err)
		}
		name := part.FormName()
		if name == "" {
			part.Close()
			continue
		}
		if part.FileName() == "" {
			data, err := io.ReadAll(io.LimitReader(part, (1<<20)+1))
			part.Close()
			if err != nil {
				return fail(err)
			}
			if len(data) > 1<<20 {
				return fail(errors.New("forms: form field exceeds the 1 MiB limit"))
			}
			values.Add(name, string(data))
			continue
		}
		index, field, ok := fs.parseFileKey(name)
		if !ok {
			part.Close()
			continue
		}
		file, err := files.FromPartStream(part, 64<<20)
		part.Close()
		if err != nil {
			return fail(err)
		}
		if uploaded[index] == nil {
			uploaded[index] = make(map[string][]*files.UploadedFile)
		}
		uploaded[index][field] = append(uploaded[index][field], file)
	}
	fs.Bind(values)
	fs.BindFiles(uploaded)
	return nil
}

func closeIntUploaded(uploaded map[int]map[string][]*files.UploadedFile) {
	for _, fields := range uploaded {
		for _, list := range fields {
			for _, file := range list {
				_ = file.Close()
			}
		}
	}
}

// Close releases temporary files backing uploaded files.
func (fs *FormSet) Close() error {
	var first error
	for _, fields := range fs.files {
		for _, list := range fields {
			for _, file := range list {
				if err := file.Close(); err != nil && first == nil {
					first = err
				}
			}
		}
	}
	fs.files = nil
	return first
}

// BindRequest parses urlencoded or multipart formset data.
func (fs *FormSet) BindRequest(r *http.Request) error {
	fs.ctx = r.Context()
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			return err
		}
		uploaded := make(map[int]map[string][]*files.UploadedFile)
		for key, headers := range r.MultipartForm.File {
			index, field, ok := fs.parseFileKey(key)
			if !ok {
				continue
			}
			if uploaded[index] == nil {
				uploaded[index] = make(map[string][]*files.UploadedFile)
			}
			for _, header := range headers {
				file, err := files.FromMultipart(header)
				if err != nil {
					closeIntUploaded(uploaded)
					return err
				}
				uploaded[index][field] = append(uploaded[index][field], file)
			}
		}
		fs.Bind(r.MultipartForm.Value)
		fs.BindFiles(uploaded)
		return nil
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	fs.Bind(r.PostForm)
	return nil
}

func (fs *FormSet) parseFileKey(key string) (int, string, bool) {
	prefix := fs.Prefix
	if prefix == "" {
		parts := strings.SplitN(key, "-", 2)
		if len(parts) != 2 {
			return 0, "", false
		}
		index, err := strconv.Atoi(parts[0])
		if err != nil || index < 0 {
			return 0, "", false
		}
		return index, parts[1], true
	}
	rest, ok := strings.CutPrefix(key, prefix+"-")
	if !ok {
		return 0, "", false
	}
	parts := strings.SplitN(rest, "-", 2)
	if len(parts) != 2 {
		return 0, "", false
	}
	index, err := strconv.Atoi(parts[0])
	if err != nil || index < 0 {
		return 0, "", false
	}
	return index, parts[1], true
}

func (fs *FormSet) bind() {
	fs.bound = true
	fs.errors = nil
	fs.nonFormErrors, fs.cleaned = nil, false
	total, ok := fs.management("TOTAL_FORMS")
	if !ok {
		fs.errors = append(fs.errors, translate(fs.context(), "ManagementForm data is missing or has been tampered with."))
		total = len(fs.forms)
	}
	if total < 0 {
		fs.errors = append(fs.errors, translate(fs.context(), "TOTAL_FORMS cannot be negative."))
		total = 0
	}
	if max, ok := fs.management("MAX_NUM_FORMS"); ok {
		fs.maxNum = max
	}
	if min, ok := fs.management("MIN_NUM_FORMS"); ok {
		fs.minNum = min
	}
	if fs.maxNum >= 0 && total > fs.maxNum {
		fs.errors = append(fs.errors, fmt.Sprintf(translate(fs.context(), "Please submit at most %d forms."), fs.maxNum))
		total = fs.maxNum
	}
	if min, ok := fs.management("INITIAL_FORMS"); ok {
		fs.initial = min
	}
	if total < fs.minNum {
		fs.errors = append(fs.errors, fmt.Sprintf(translate(fs.context(), "Please submit at least %d forms."), fs.minNum))
	}

	forms := make([]*Form, total)
	deleted := make([]bool, total)
	empty := make([]bool, total)
	for i := 0; i < total; i++ {
		form := fs.newForm(i)
		form.SetContext(fs.context())
		values := make(url.Values)
		hasData := false
		for _, field := range form.Fields() {
			// What the row showed before being edited: submitting it unchanged
			// does not make an extra row count.
			shown := ""
			if i >= fs.initial {
				shown = form.Value(field.Name)
				if shown == "" && field.Type == TypeChoice && field.EmptyLabel == "" && len(field.Choices) > 0 {
					shown = field.Choices[0].Value
				}
			}
			for _, input := range field.inputNames() {
				if raw, ok := fs.data[fs.indexedKey(i, input)]; ok {
					values[input] = append([]string(nil), raw...)
					if submitted := strings.TrimSpace(strings.Join(raw, "")); submitted != "" && !unchanged(field, submitted, shown) {
						hasData = true
					}
				}
			}
		}
		if raw, ok := fs.data[fs.indexedKey(i, "DELETE")]; ok {
			deleted[i] = strings.TrimSpace(first(raw)) != ""
		}
		form.Bind(values)
		if fs.files != nil {
			if uploaded, ok := fs.files[i]; ok {
				form.BindFiles(uploaded)
				if len(uploaded) > 0 {
					hasData = true
				}
			}
		}
		// Extra forms with no submitted data are ignored, matching Django's
		// empty_permitted behavior for extra rows.
		if i >= fs.initial && !hasData && !deleted[i] {
			empty[i] = true
		}
		forms[i] = form
	}
	fs.forms = forms
	fs.deleted = deleted
	fs.empty = empty
	fs.total = total
}

func (fs *FormSet) management(name string) (int, bool) {
	if fs.data == nil {
		return 0, false
	}
	key := name
	if fs.Prefix != "" {
		key = fs.Prefix + "-" + name
	}
	raw, ok := fs.data[key]
	if !ok || len(raw) == 0 {
		return 0, false
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw[0]))
	if err != nil {
		return 0, false
	}
	return value, true
}

func (fs *FormSet) indexedKey(index int, name string) string {
	prefix := fs.formPrefix(index)
	if prefix == "" {
		return name
	}
	return prefix + "-" + name
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// Empty reports whether an extra form row had no submitted data and is
// therefore ignored.
func (fs *FormSet) Empty(index int) bool {
	return index >= 0 && index < len(fs.empty) && fs.empty[index]
}

// IsValid validates the management form, every non-deleted form and then the
// Clean hooks.
func (fs *FormSet) IsValid() bool {
	valid := len(fs.errors) == 0
	for index, form := range fs.forms {
		if fs.Deleted(index) || fs.Empty(index) {
			continue
		}
		if !form.IsValid() {
			valid = false
		}
	}
	fs.clean()
	return valid && len(fs.nonFormErrors) == 0
}

// Clean registers Django's formset clean(): fn runs after the forms have been
// validated, for checks across them. A returned error is a non-form error.
// Skip deleted and empty rows and rows that are not valid.
//
//	formset.Clean(func(fs *forms.FormSet) error {
//		seen := map[any]bool{}
//		for i, form := range fs.Forms() {
//			if fs.Deleted(i) || fs.Empty(i) || !form.IsValid() {
//				continue
//			}
//			if title := form.CleanedData()["title"]; seen[title] {
//				return errors.New("Titles must be distinct.")
//			} else {
//				seen[title] = true
//			}
//		}
//		return nil
//	})
func (fs *FormSet) Clean(fn func(*FormSet) error) *FormSet {
	fs.cleaners = append(fs.cleaners, fn)
	fs.nonFormErrors, fs.cleaned = nil, false
	return fs
}

func (fs *FormSet) clean() {
	if !fs.bound || fs.cleaned {
		return
	}
	fs.cleaned = true
	for _, clean := range fs.cleaners {
		err := clean(fs)
		if err == nil {
			continue
		}
		var validation *errs.ValidationError
		if !errors.As(err, &validation) {
			fs.nonFormErrors = append(fs.nonFormErrors, errorMessage(fs.context(), err))
			continue
		}
		for _, message := range validation.Messages() {
			fs.nonFormErrors = append(fs.nonFormErrors, translate(fs.context(), message))
		}
		for _, messages := range validation.FieldMessages() {
			for _, message := range messages {
				fs.nonFormErrors = append(fs.nonFormErrors, translate(fs.context(), message))
			}
		}
	}
}

// NonFormErrors returns the management errors and those of the Clean hooks.
func (fs *FormSet) NonFormErrors() []string {
	return append(append([]string(nil), fs.errors...), fs.nonFormErrors...)
}

// Enctype returns multipart/form-data when any form has a file field.
func (fs *FormSet) Enctype() string {
	for _, form := range fs.forms {
		if form.Enctype() == "multipart/form-data" {
			return "multipart/form-data"
		}
	}
	return "application/x-www-form-urlencoded"
}

// ManagementForm renders the hidden management fields.
func (fs *FormSet) ManagementForm() string {
	name := func(field string) string {
		if fs.Prefix == "" {
			return field
		}
		return fs.Prefix + "-" + field
	}
	return fmt.Sprintf(`<input type="hidden" name="%s" value="%d">
<input type="hidden" name="%s" value="%d">
<input type="hidden" name="%s" value="%d">
<input type="hidden" name="%s" value="%d">`,
		name("TOTAL_FORMS"), len(fs.forms),
		name("INITIAL_FORMS"), fs.initial,
		name("MIN_NUM_FORMS"), fs.minNum,
		name("MAX_NUM_FORMS"), fs.maxNum,
	)
}

// AsDiv renders the management form and every form.
func (fs *FormSet) AsDiv() string { return fs.AsDivWith(nil) }

// AsDivWith is AsDiv with extra HTML injected inside each form fieldset. It is
// used by admin inlines to render hidden primary keys.
func (fs *FormSet) AsDivWith(extra func(index int) string) string {
	return fs.AsDivWithAround(extra, nil)
}

// AsDivWithAround renders like AsDivWith and also invokes after after the
// form fields and delete checkbox of each row. Admin inlines use it to place
// nested child inlines inside the parent row.
func (fs *FormSet) AsDivWithAround(before, after func(index int) string) string {
	var builder strings.Builder
	builder.WriteString(`<div class="formset">`)
	builder.WriteString(fs.ManagementForm())
	for _, message := range fs.nonFormErrors {
		fmt.Fprintf(&builder, `<ul class="errorlist nonfield"><li>%s</li></ul>`, html.EscapeString(message))
	}
	for index, form := range fs.forms {
		builder.WriteString(`<fieldset class="formset-form">`)
		if before != nil {
			builder.WriteString(before(index))
		}
		builder.WriteString(form.AsDiv())
		if fs.canDelete && (fs.canDeleteExtra || index < fs.initial) {
			fmt.Fprintf(&builder, `<label><input type="checkbox" name="%s" value="on"> Delete</label>`,
				fs.indexedKey(index, "DELETE"))
		}
		if after != nil {
			builder.WriteString(after(index))
		}
		builder.WriteString(`</fieldset>`)
	}
	builder.WriteString(`</div>`)
	return builder.String()
}

// unchanged reports whether a submitted value is the one the form showed.
func unchanged(field *Field, submitted, shown string) bool {
	if field.Type == TypeBoolean {
		return shown == "true" && (submitted == "on" || submitted == "true")
	}
	return submitted == shown
}
