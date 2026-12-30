package forms

import "testing"

func TestLabelFromName(t *testing.T) {
	for name, want := range map[string]string{
		"Name": "Name", "FirstName": "First name", "IsStaff": "Is staff", "ID": "ID",
		"APIKey": "API key", "UserID": "User ID", "created_at": "Created at", "Line2Text": "Line2 text", "": "",
	} {
		if got := LabelFromName(name); got != want {
			t.Errorf("LabelFromName(%q) = %q, want %q", name, got, want)
		}
	}
	if got := fieldLabel("first name", "FirstName"); got != "First name" {
		t.Errorf("verbose label = %q", got)
	}
}
