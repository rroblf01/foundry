package orm

import "testing"

type shorthandParent struct {
	Model
}

type shorthandChild struct {
	Model
	Parent FK[shorthandParent] `foundry:"on_delete=CASCADE,related_name=children"`
}

func TestForeignKeyTagWithoutType(t *testing.T) {
	Register[shorthandParent]()
	Register[shorthandChild]()
	meta, err := metaFor[shorthandChild]()
	if err != nil {
		t.Fatal(err)
	}
	field := meta.FieldFor("Parent")
	if field == nil || field.Relation != ForeignKey || field.OnDelete != "CASCADE" || field.RelatedName != "children" {
		t.Fatalf("field = %+v", field)
	}
}
