package views

import (
	"net/http/httptest"
	"testing"

	"github.com/rroblf01/foundry/v3/web"
)

func TestGetListOr404(t *testing.T) {
	request := &web.Request{Request: httptest.NewRequest("GET", "/", nil)}
	recorder := httptest.NewRecorder()
	if GetListOr404(recorder, request, []int{}, nil) || recorder.Code != 404 {
		t.Fatalf("empty list = %d", recorder.Code)
	}
	if !GetListOr404(httptest.NewRecorder(), request, []int{1}, nil) {
		t.Fatal("non-empty list rejected")
	}
}
