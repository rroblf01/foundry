package messages

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMessageLevel(t *testing.T) {
	var texts []string
	handler := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Add(r, Debug, "hidden")
		Add(r, Info, "info")
		SetLevel(r, Debug)
		Add(r, Debug, "debug")
		SetLevel(r, Warning)
		Add(r, Success, "dropped")
		Add(r, "custom", "custom")
		SetLevel(r, "")
		Add(r, Debug, "hidden again")
		for _, message := range Get(r) {
			texts = append(texts, message.Text)
		}
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	if got := len(texts); got != 3 || texts[0] != "info" || texts[1] != "debug" || texts[2] != "custom" {
		t.Fatalf("messages = %q", texts)
	}
}
