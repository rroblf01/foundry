package orm

import (
	"reflect"
	"testing"
	"time"
)

type fastScanParent struct {
	Model
	Name string `foundry:"CharField,max_length=50"`
}

func (fastScanParent) Meta() Meta { return Meta{TableName: "fast_scan_parents"} }

type fastScanChild struct {
	Model
	Parent   FK[fastScanParent] `foundry:"ForeignKey,on_delete=CASCADE"`
	Note     string             `foundry:"CharField,max_length=80"`
	When     *time.Time         `foundry:"DateTimeField,null,blank"`
	Optional *string            `foundry:"CharField,max_length=40,null,blank"`
}

func (fastScanChild) Meta() Meta { return Meta{TableName: "fast_scan_children"} }

func init() {
	Register[fastScanParent]()
	Register[fastScanChild]()
}

func TestScanFastValuesSupportsForeignKeysAndPointers(t *testing.T) {
	meta, err := metaFor[fastScanChild]()
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 28, 10, 30, 0, 0, time.UTC)
	text := "opcional"
	values := make([]any, len(meta.Fields))
	for i, field := range meta.Fields {
		switch field.GoName {
		case "ID":
			values[i] = int64(7)
		case "Parent":
			values[i] = int64(42)
		case "Note":
			values[i] = "hola"
		case "When":
			values[i] = stamp
		case "Optional":
			values[i] = text
		default:
			t.Fatalf("unexpected field %s", field.GoName)
		}
	}
	child := fastScanChild{}
	if ok, err := meta.scanFastValues(reflect.ValueOf(&child).Elem(), meta.Fields, values); err != nil || !ok {
		t.Fatalf("scanFastValues ok=%v err=%v", ok, err)
	}
	if child.ID != 7 || child.Parent.ID != 42 || child.Note != "hola" {
		t.Fatalf("scalar fields = %+v", child)
	}
	if child.When == nil || !child.When.Equal(stamp) {
		t.Fatalf("When = %v, want %v", child.When, stamp)
	}
	if child.Optional == nil || *child.Optional != text {
		t.Fatalf("Optional = %v", child.Optional)
	}

	// NULL pointer columns clear the destination without falling back.
	for i, field := range meta.Fields {
		if field.GoName == "When" || field.GoName == "Optional" || field.GoName == "Parent" {
			values[i] = nil
		}
	}
	if ok, err := meta.scanFastValues(reflect.ValueOf(&child).Elem(), meta.Fields, values); err != nil || !ok {
		t.Fatalf("scanFastValues with nulls ok=%v err=%v", ok, err)
	}
	if child.When != nil || child.Optional != nil || child.Parent.ID != 0 {
		t.Fatalf("nullable fields after nulls = %+v", child)
	}
}
