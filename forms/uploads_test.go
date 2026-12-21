package forms

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/files"
	"github.com/rroblf01/foundry/v3/orm"
)

type uploadFile struct {
	name        string
	contentType string
	content     []byte
}

func multipartRequest(t *testing.T, fields map[string]string, uploads map[string]uploadFile) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	for name, upload := range uploads {
		contentType := upload.contentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		header := make(map[string][]string)
		header["Content-Disposition"] = []string{`form-data; name="` + name + `"; filename="` + upload.name + `"`}
		header["Content-Type"] = []string{contentType}
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(upload.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/upload", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

func pngBytes(t *testing.T) []byte { return pngBytesSize(t, 1, 1) }

func pngBytesSize(t *testing.T, width, height int) []byte {
	t.Helper()
	var buffer bytes.Buffer
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	picture.Set(0, 0, color.RGBA{G: 255, A: 255})
	if err := png.Encode(&buffer, picture); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestFormMultipartUpload(t *testing.T) {
	form := New(Char("title", Required()), File("attachment", Required()))
	if form.Enctype() != "multipart/form-data" {
		t.Fatalf("enctype = %q", form.Enctype())
	}
	request := multipartRequest(t,
		map[string]string{"title": "Report"},
		map[string]uploadFile{"attachment": {name: "report.txt", contentType: "text/plain", content: []byte("hello")}},
	)
	if err := form.BindRequest(request); err != nil {
		t.Fatal(err)
	}
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	uploaded, ok := form.CleanedData()["attachment"].(*files.UploadedFile)
	if !ok || uploaded.Filename != "report.txt" || string(uploaded.Bytes()) != "hello" {
		t.Fatalf("upload = %#v", form.CleanedData()["attachment"])
	}
	if !strings.Contains(form.AsDiv(), `type="file"`) || !strings.Contains(form.AsDiv(), `name="attachment"`) {
		t.Errorf("file widget missing:\n%s", form.AsDiv())
	}

	missing := New(File("attachment", Required()))
	missing.Bind(url.Values{})
	if missing.IsValid() {
		t.Fatal("missing file accepted")
	}
	if len(missing.Errors()["attachment"]) == 0 {
		t.Error("missing file has no error")
	}
}

func TestImageUploadValidation(t *testing.T) {
	valid := New(Image("picture", Required()))
	if err := valid.BindRequest(multipartRequest(t, nil, map[string]uploadFile{
		"picture": {name: "pic.png", contentType: "image/png", content: pngBytes(t)},
	})); err != nil {
		t.Fatal(err)
	}
	if !valid.IsValid() {
		t.Fatalf("valid image rejected: %v", valid.Errors())
	}

	invalid := New(Image("picture", Required()))
	if err := invalid.BindRequest(multipartRequest(t, nil, map[string]uploadFile{
		"picture": {name: "pic.png", contentType: "image/png", content: []byte("not an image")},
	})); err != nil {
		t.Fatal(err)
	}
	if invalid.IsValid() {
		t.Fatal("invalid image accepted")
	}
	if !strings.Contains(strings.Join(invalid.Errors()["picture"], " "), "valid image") {
		t.Errorf("errors = %v", invalid.Errors())
	}
}

type formUploadItem struct {
	orm.Model
	Title      string `foundry:"CharField,max_length=100"`
	Attachment string `foundry:"FileField,max_length=200"`
	Picture    string `foundry:"ImageField,max_length=200"`
}

func (formUploadItem) Meta() orm.Meta { return orm.Meta{TableName: "form_upload_items"} }

func init() { _ = orm.TryRegister[formUploadItem]() }

func TestModelFormFileUpload(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "uploads.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE form_upload_items (
		id INTEGER PRIMARY KEY,
		title TEXT NOT NULL,
		attachment TEXT NOT NULL,
		picture TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}

	storage := files.NewInMemoryStorage()
	form, err := NewModelForm[formUploadItem]()
	if err != nil {
		t.Fatal(err)
	}
	form.Storage = storage
	form.UploadTo = "uploads"
	if err := form.BindRequest(multipartRequest(t,
		map[string]string{"Title": "Report"},
		map[string]uploadFile{
			"Attachment": {name: "report.txt", contentType: "text/plain", content: []byte("report")},
			"Picture":    {name: "pic.png", contentType: "image/png", content: pngBytes(t)},
		},
	)); err != nil {
		t.Fatal(err)
	}
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	item := formUploadItem{}
	if err := form.Save(ctx, &item); err != nil {
		t.Fatalf("save: %v", err)
	}
	if !strings.HasPrefix(item.Attachment, "uploads/report") || !storage.Exists(item.Attachment) {
		t.Fatalf("attachment = %q", item.Attachment)
	}
	if !strings.HasPrefix(item.Picture, "uploads/pic") || !storage.Exists(item.Picture) {
		t.Fatalf("picture = %q", item.Picture)
	}
	reader, err := storage.Open(item.Attachment)
	if err != nil {
		t.Fatal(err)
	}
	var content bytes.Buffer
	if _, err := content.ReadFrom(reader); err != nil {
		t.Fatal(err)
	}
	reader.Close()
	if content.String() != "report" {
		t.Errorf("stored content = %q", content.String())
	}

	// Editing without a new upload keeps the existing path.
	edit, err := NewModelForm[formUploadItem]()
	if err != nil {
		t.Fatal(err)
	}
	edit.Storage = storage
	edit.UploadTo = "uploads"
	edit.SetInitial(map[string]any{
		"Title": item.Title, "Attachment": item.Attachment, "Picture": item.Picture,
	})
	edit.Bind(url.Values{"Title": {"Updated"}})
	if !edit.IsValid() {
		t.Fatalf("edit errors = %v", edit.Errors())
	}
	if err := edit.Save(ctx, &item); err != nil {
		t.Fatalf("edit save: %v", err)
	}
	if item.Title != "Updated" || !strings.HasPrefix(item.Attachment, "uploads/report") {
		t.Fatalf("edited item = %+v", item)
	}
}

func TestFormSetManagementAndValidation(t *testing.T) {
	factory := func() *Form { return New(Char("name", Required())) }
	formset := NewFormSet("items", factory, 2)
	if formset.TotalForms() != 2 || formset.InitialForms() != 2 {
		t.Fatalf("formset = %+v", formset)
	}
	values := url.Values{
		"items-TOTAL_FORMS":   {"3"},
		"items-INITIAL_FORMS": {"2"},
		"items-MIN_NUM_FORMS": {"1"},
		"items-MAX_NUM_FORMS": {"10"},
		"items-0-name":        {"first"},
		"items-1-name":        {"second"},
		"items-2-name":        {"third"},
	}
	formset.Bind(values)
	if !formset.IsValid() {
		t.Fatalf("errors = %v", formset.ErrorMessages())
	}
	if len(formset.Forms()) != 3 || formset.Forms()[2].CleanedData()["name"] != "third" {
		t.Fatalf("bound forms = %v", formset.Forms())
	}
	html := formset.AsDiv()
	for _, want := range []string{`name="items-TOTAL_FORMS"`, `name="items-0-name"`, `name="items-2-name"`} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML missing %q:\n%s", want, html)
		}
	}

	formset.SetCanDelete(true)
	deleting := url.Values{
		"items-TOTAL_FORMS":   {"2"},
		"items-INITIAL_FORMS": {"2"},
		"items-0-name":        {""},
		"items-0-DELETE":      {"on"},
		"items-1-name":        {"kept"},
	}
	formset.Bind(deleting)
	if !formset.IsValid() || !formset.Deleted(0) {
		t.Fatalf("delete formset errors = %v", formset.ErrorMessages())
	}

	missing := NewFormSet("items", factory, 1).Bind(url.Values{})
	if missing.IsValid() || len(missing.ManagementErrors()) == 0 {
		t.Fatal("missing management form accepted")
	}

	limited := NewFormSet("items", factory, 1)
	limited.SetLimits(0, 1)
	limited.Bind(url.Values{
		"items-TOTAL_FORMS": {"2"},
		"items-0-name":      {"a"},
		"items-1-name":      {"b"},
	})
	if limited.IsValid() || !strings.Contains(strings.Join(limited.ManagementErrors(), " "), "at most") {
		t.Fatalf("max limit not enforced: %v", limited.ManagementErrors())
	}

	adding := NewFormSet("items", factory, 1)
	if added := adding.AddForm(); added == nil || adding.TotalForms() != 2 {
		t.Fatalf("AddForm = %v, total = %d", added, adding.TotalForms())
	}
}

func TestFormSetMultipartFiles(t *testing.T) {
	formset := NewFormSet("files", func() *Form {
		return New(Char("name", Required()), File("attachment", Required()))
	}, 1)
	request := multipartRequest(t, map[string]string{
		"files-TOTAL_FORMS":   "2",
		"files-INITIAL_FORMS": "1",
		"files-0-name":        "first",
		"files-1-name":        "second",
	}, map[string]uploadFile{
		"files-0-attachment": {name: "one.txt", content: []byte("one")},
		"files-1-attachment": {name: "two.txt", content: []byte("two")},
	})
	if err := formset.BindRequest(request); err != nil {
		t.Fatal(err)
	}
	if formset.Enctype() != "multipart/form-data" {
		t.Fatalf("enctype = %q", formset.Enctype())
	}
	if !formset.IsValid() {
		t.Fatalf("errors = %v", formset.ErrorMessages())
	}
	for index, want := range []string{"one.txt", "two.txt"} {
		uploaded, ok := formset.Forms()[index].CleanedData()["attachment"].(*files.UploadedFile)
		if !ok || uploaded.Filename != want {
			t.Fatalf("form %d upload = %#v", index, formset.Forms()[index].CleanedData()["attachment"])
		}
	}
}

func TestModelFormSetSave(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "model_formset.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE reg_users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, age INTEGER, active INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}

	formset, err := NewModelFormSet[regUser]("users", 2)
	if err != nil {
		t.Fatal(err)
	}
	formset.SetCanDelete(true)
	formset.Bind(url.Values{
		"users-TOTAL_FORMS":   {"3"},
		"users-INITIAL_FORMS": {"0"},
		"users-0-Name":        {"Alice"},
		"users-0-Age":         {"30"},
		"users-0-Active":      {"on"},
		"users-1-Name":        {"Bob"},
		"users-1-Age":         {"25"},
		"users-1-Active":      {"on"},
		"users-2-Name":        {"Deleted"},
		"users-2-Age":         {"1"},
		"users-2-DELETE":      {"on"},
	})
	if !formset.IsValid() {
		t.Fatalf("errors = %v", formset.ErrorMessages())
	}
	models, err := formset.Save(ctx)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(models) != 2 || models[0].Name != "Alice" || models[1].Name != "Bob" {
		t.Fatalf("models = %+v", models)
	}
	count, err := orm.Objects[regUser]().Count(ctx)
	if err != nil || count != 2 {
		t.Fatalf("count = %d, %v", count, err)
	}

	invalid, err := NewModelFormSet[regUser]("users", 1)
	if err != nil {
		t.Fatal(err)
	}
	invalid.Bind(url.Values{
		"users-TOTAL_FORMS": {"1"},
		"users-0-Name":      {""},
	})
	if _, err := invalid.Save(ctx); err == nil {
		t.Fatal("invalid model formset saved")
	}
}

type validatedUploadItem struct {
	orm.Model
	Title      string `foundry:"CharField,max_length=100"`
	Attachment string `foundry:"FileField,max_length=200,upload_to=docs,extensions=txt|md,max_size=10"`
	Picture    string `foundry:"ImageField,max_length=200,upload_to=images,min_width=1,min_height=1,max_width=2,max_height=2"`
}

func (validatedUploadItem) Meta() orm.Meta { return orm.Meta{TableName: "validated_upload_items"} }

func init() { _ = orm.TryRegister[validatedUploadItem]() }

func TestUploadValidationAndPerFieldUploadTo(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "validated_uploads.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE validated_upload_items (
		id INTEGER PRIMARY KEY, title TEXT NOT NULL, attachment TEXT NOT NULL, picture TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	form := func() *ModelForm[validatedUploadItem] {
		f, err := NewModelForm[validatedUploadItem]()
		if err != nil {
			t.Fatal(err)
		}
		f.Storage = files.NewInMemoryStorage()
		return f
	}

	badExtension := form()
	if err := badExtension.BindRequest(multipartRequest(t, map[string]string{"Title": "bad"},
		map[string]uploadFile{"Attachment": {name: "report.pdf", content: []byte("x")}})); err != nil {
		t.Fatal(err)
	}
	if badExtension.IsValid() || len(badExtension.Errors()["Attachment"]) == 0 {
		t.Fatalf("bad extension accepted: %v", badExtension.Errors())
	}
	tooLarge := form()
	if err := tooLarge.BindRequest(multipartRequest(t, map[string]string{"Title": "large"},
		map[string]uploadFile{"Attachment": {name: "report.txt", content: []byte("12345678901")}})); err != nil {
		t.Fatal(err)
	}
	if tooLarge.IsValid() {
		t.Fatal("oversized file accepted")
	}
	badDimensions := form()
	if err := badDimensions.BindRequest(multipartRequest(t, map[string]string{"Title": "image"},
		map[string]uploadFile{
			"Attachment": {name: "report.txt", content: []byte("ok")},
			"Picture":    {name: "pic.png", content: pngBytesSize(t, 3, 3)},
		})); err != nil {
		t.Fatal(err)
	}
	if badDimensions.IsValid() {
		t.Fatal("oversized image dimensions accepted")
	}
	badImage := form()
	if err := badImage.BindRequest(multipartRequest(t, map[string]string{"Title": "image"},
		map[string]uploadFile{
			"Attachment": {name: "report.txt", content: []byte("ok")},
			"Picture":    {name: "pic.png", content: pngBytes(t)},
		})); err != nil {
		t.Fatal(err)
	}
	if !badImage.IsValid() {
		t.Fatalf("valid upload rejected: %v", badImage.Errors())
	}
	item := validatedUploadItem{}
	if err := badImage.Save(ctx, &item); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(item.Attachment, "docs/report") || !strings.HasPrefix(item.Picture, "images/pic") {
		t.Fatalf("upload paths = %q / %q", item.Attachment, item.Picture)
	}
}

func TestFormBindStreamingRequest(t *testing.T) {
	form := New(Char("title", Required()), File("attachment", Required()))
	request := multipartRequest(t,
		map[string]string{"title": "Streamed"},
		map[string]uploadFile{"attachment": {name: "stream.txt", contentType: "text/plain", content: []byte("streamed content")}},
	)
	if err := form.BindStreamingRequest(request); err != nil {
		t.Fatal(err)
	}
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	uploaded, ok := form.CleanedData()["attachment"].(*files.UploadedFile)
	if !ok || uploaded.Filename != "stream.txt" || string(uploaded.Bytes()) != "streamed content" {
		t.Fatalf("upload = %#v", form.CleanedData()["attachment"])
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFormBindStreamingRequestAfterMultipartParsed(t *testing.T) {
	form := New(Char("title", Required()), File("attachment", Required()))
	request := multipartRequest(t,
		map[string]string{"title": "Parsed"},
		map[string]uploadFile{"attachment": {name: "parsed.txt", contentType: "text/plain", content: []byte("parsed content")}},
	)
	// CSRF middleware parses multipart bodies to read the form token. Streaming
	// binding must fall back to the already parsed form instead of failing.
	if err := request.ParseMultipartForm(32 << 20); err != nil {
		t.Fatal(err)
	}
	if err := form.BindStreamingRequest(request); err != nil {
		t.Fatal(err)
	}
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	uploaded, ok := form.CleanedData()["attachment"].(*files.UploadedFile)
	if !ok || uploaded.Filename != "parsed.txt" || string(uploaded.Bytes()) != "parsed content" {
		t.Fatalf("upload = %#v", form.CleanedData()["attachment"])
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFormSetCanDeleteExtra(t *testing.T) {
	factory := func() *Form { return New(Char("name", Required())) }
	values := url.Values{
		"items-TOTAL_FORMS":   {"2"},
		"items-INITIAL_FORMS": {"1"},
		"items-0-name":        {"existing"},
		"items-1-name":        {"extra"},
		"items-1-DELETE":      {"on"},
	}
	formset := NewFormSet("items", factory, 1)
	formset.SetCanDelete(true)
	formset.SetCanDeleteExtra(false)
	formset.Bind(values)
	html := formset.AsDiv()
	if count := strings.Count(html, `value="on"> Delete`); count != 1 {
		t.Fatalf("delete checkboxes = %d, want 1:\n%s", count, html)
	}
	if formset.Deleted(1) {
		t.Fatal("delete on an extra row was accepted")
	}

	formset.SetCanDeleteExtra(true)
	html = formset.AsDiv()
	if count := strings.Count(html, `value="on"> Delete`); count != 2 {
		t.Fatalf("delete checkboxes with extra = %d, want 2", count)
	}
}

func TestFormBindStreamingRequestCleansUpOnError(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	boundary := "BOUNDARY"
	var body bytes.Buffer
	body.WriteString("--" + boundary + "\r\n")
	body.WriteString("Content-Disposition: form-data; name=\"attachment\"; filename=\"one.txt\"\r\n")
	body.WriteString("Content-Type: text/plain\r\n\r\n")
	body.WriteString("first file\r\n")
	body.WriteString("--" + boundary + "\r\n")
	body.WriteString("MalformedHeaderWithoutColon\r\n\r\n")
	request := httptest.NewRequest(http.MethodPost, "/upload", &body)
	request.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	form := New(Char("title"), File("attachment"))
	if err := form.BindStreamingRequest(request); err == nil {
		t.Fatal("malformed multipart accepted")
	}
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("streaming bind leaked %d temporary file(s)", len(entries))
	}
}
