package orm

import "testing"

type relationSQLTypeParent struct {
	Model
	Name string `foundry:"CharField,max_length=50"`
}

func (relationSQLTypeParent) Meta() Meta {
	return Meta{TableName: "relation_sqltype_parents"}
}

type relationSQLTypeChild struct {
	Model
	Parent FK[relationSQLTypeParent] `foundry:"ForeignKey,on_delete=CASCADE,null"`
	Owner  FK[relationSQLTypeParent] `foundry:"OneToOne,on_delete=SET_NULL,null"`
}

func (relationSQLTypeChild) Meta() Meta {
	return Meta{TableName: "relation_sqltype_children"}
}

func init() {
	_ = TryRegister[relationSQLTypeParent]()
	_ = TryRegister[relationSQLTypeChild]()
}

func TestRelationSchemaUsesBaseSQLType(t *testing.T) {
	schema, err := SchemaFor[relationSQLTypeChild]()
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, field := range schema.Fields {
		if field.Type != "ForeignKey" && field.Type != "OneToOne" {
			continue
		}
		if field.SQLType != "bigint" {
			t.Errorf("%s SQLType = %q, want bigint", field.Name, field.SQLType)
		}
		if !field.Null {
			t.Errorf("%s should be nullable", field.Name)
		}
		found[field.Name] = true
	}
	if !found["Parent"] || !found["Owner"] {
		t.Fatalf("relation fields missing from schema: %+v", schema.Fields)
	}
}
