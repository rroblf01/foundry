package orm

import (
	"context"
	"errors"
	"testing"

	"github.com/rroblf01/foundry/v3/errs"
)

type cleanArticle struct {
	Model
	Title  string `foundry:"CharField,max_length=5"`
	Note   string `foundry:"CharField,max_length=5,blank"`
	Status string `foundry:"CharField,max_length=2,choices=dr:Draft|pu:Published"`
	Views  int    `foundry:"IntegerField"`
}

func TestFullCleanAndDisplay(t *testing.T) {
	Register[cleanArticle]()
	ctx := context.Background()
	valid := &cleanArticle{Title: "Go", Status: "pu"}
	if err := FullClean(ctx, valid); err != nil {
		t.Fatalf("valid model: %v", err)
	}
	if got := Display(valid, "Status"); got != "Published" {
		t.Fatalf("Display = %q", got)
	}
	err := FullClean(ctx, &cleanArticle{Note: "toolong", Status: "xx"})
	var validation *errs.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("err = %v", err)
	}
	fields := validation.FieldMessages()
	for _, name := range []string{"Title", "Note", "Status"} {
		if len(fields[name]) != 1 {
			t.Errorf("%s: %v", name, fields[name])
		}
	}
	if len(fields) != 3 {
		t.Errorf("fields = %v", fields)
	}
}
