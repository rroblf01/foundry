package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
)

// editorKey carries the staff user performing an admin request.
type editorKey struct{}

// RegisterAuth adds Users and Groups to the default admin site, like the admin
// classes django.contrib.auth ships. Models already registered are left as
// they are, so a project may register its own version first.
func RegisterAuth() error { return RegisterAuthOn(DefaultSite) }

// RegisterAuthOn is RegisterAuth for a specific admin site.
func RegisterAuthOn(site *AdminSite) error {
	if site == nil {
		site = DefaultSite
	}
	if _, exists := site.lookupKey("auth/user"); !exists {
		if err := RegisterOn[auth.User](site, userAdminOptions()); err != nil {
			return err
		}
	}
	if _, exists := site.lookupKey("auth/group"); !exists {
		return RegisterOn[auth.Group](site, Options{
			ListDisplay:      []string{"Name"},
			SearchFields:     []string{"Name"},
			Ordering:         []string{"Name"},
			FilterHorizontal: []string{"Permissions"},
			FormfieldForManyToMany: func(_ context.Context, _ any, _ orm.SchemaField, field *forms.Field) {
				field.LabelFunc = permissionLabel
				field.Required = false
			},
		})
	}
	return nil
}

func userAdminOptions() Options {
	return Options{
		ListDisplay:     []string{"Username", "Email", "FirstName", "LastName", "IsStaff"},
		ListFilter:      []string{"IsStaff", "IsSuperuser", "IsActive"},
		SearchFields:    []string{"Username", "Email", "FirstName", "LastName"},
		Ordering:        []string{"Username"},
		SensitiveFields: []string{"Password"},
		GetForm: func(ctx context.Context, object any) (Form, error) {
			editor, _ := ctx.Value(editorKey{}).(*auth.User)
			existing, _ := object.(*auth.User)
			return newUserForm(editor, existing)
		},
	}
}

// permissionLabel tells apart permissions of models that share a name, like
// Django's "app | model | name".
func permissionLabel(item any) string {
	switch permission := item.(type) {
	case *auth.Permission:
		return permission.AppLabel + " | " + permission.Name
	case auth.Permission:
		return permission.AppLabel + " | " + permission.Name
	}
	return fmt.Sprint(item)
}

// userForm is a ModelForm for users that never exposes the password hash: the
// add form asks for a password twice and the change form optionally sets a new
// one.
type userForm struct {
	*modelForm[auth.User]
	existing *auth.User
}

// newUserForm builds the add form (existing == nil) or the change form. Only
// superusers may edit staff status, groups and permissions, so that the right
// to change users cannot be used to gain other rights.
func newUserForm(editor, existing *auth.User) (Form, error) {
	fields := []string{"Username"}
	if existing != nil {
		fields = append(fields, "FirstName", "LastName", "Email", "IsActive")
		if editor != nil && editor.IsSuperuser {
			fields = append(fields, "IsStaff", "IsSuperuser", "Groups", "UserPermissions")
		}
	}
	inner, err := forms.NewModelForm[auth.User](fields...)
	if err != nil {
		return nil, err
	}
	for _, field := range inner.Fields() {
		if field.Name != "Groups" && field.Name != "UserPermissions" {
			continue
		}
		if field.Name == "UserPermissions" {
			field.LabelFunc = permissionLabel
		}
		field.Required = false
		relation := field
		inner.SetFieldWidget(field.Name, func(ctx context.Context, values []string, name, id string) string {
			return filterSelectWidget(relation.ModelOptions(ctx), values, name, id, false)
		})
	}
	password := forms.Password("password1", forms.Label("Password"))
	confirmation := forms.Password("password2", forms.Label("Password confirmation"))
	if existing != nil {
		password.Label = "New password"
		password.Help = "Leave both fields empty to keep the current password."
		confirmation.Label = "New password confirmation"
	}
	password.Required = existing == nil
	confirmation.Required = existing == nil
	inner.AddField(password, confirmation)
	return &userForm{modelForm: &modelForm[auth.User]{inner: inner}, existing: existing}, nil
}

func (f *userForm) passwords() (string, string) {
	data := f.inner.CleanedData()
	first, _ := data["password1"].(string)
	second, _ := data["password2"].(string)
	return first, second
}

// IsValid also checks that the passwords match and pass the validators.
func (f *userForm) IsValid() bool {
	if !f.inner.IsValid() {
		return false
	}
	password, confirmation := f.passwords()
	if password == "" && confirmation == "" {
		return true
	}
	if password != confirmation {
		f.inner.AddFieldError("password2", "The two password fields didn’t match.")
		return false
	}
	candidate := auth.User{}
	if f.existing != nil {
		candidate = *f.existing
	}
	if username, ok := f.inner.CleanedData()["Username"].(string); ok {
		candidate.Username = username
	}
	if err := auth.ValidatePassword(password, &candidate); err != nil {
		var validation *errs.ValidationError
		if errors.As(err, &validation) {
			messages := validation.Messages()
			for _, list := range validation.FieldMessages() {
				messages = append(messages, list...)
			}
			f.inner.AddFieldError("password2", strings.Join(messages, " "))
		} else {
			f.inner.AddFieldError("password2", err.Error())
		}
		return false
	}
	return true
}

func (f *userForm) SaveNew(ctx context.Context) (any, error) {
	user := &auth.User{IsActive: true}
	password, _ := f.passwords()
	if err := user.SetPassword(password); err != nil {
		return nil, err
	}
	if err := f.inner.Save(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

func (f *userForm) SaveExisting(ctx context.Context, model any) error {
	user, ok := model.(*auth.User)
	if !ok {
		return errs.ImproperlyConfigured("admin: unexpected model type %T", model)
	}
	if password, _ := f.passwords(); password != "" {
		if err := user.SetPassword(password); err != nil {
			return err
		}
	}
	return f.inner.Save(ctx, user)
}
