package forms

import (
	"net/url"
	"testing"
)

func FuzzFormBinding(f *testing.F) {
	f.Add("Alice", "42")
	f.Add("", "-1")
	f.Fuzz(func(t *testing.T, name, age string) {
		form := New(Char("name"), Integer("age"))
		form.Bind(url.Values{"name": {name}, "age": {age}})
		_ = form.Errors()
		_ = form.CleanedData()
		_ = form.AsDiv()
	})
}
