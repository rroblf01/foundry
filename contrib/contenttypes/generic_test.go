package contenttypes

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

type genericOwner struct {
	orm.Model
	Name string `foundry:"CharField,max_length=80"`
}

func (genericOwner) Meta() orm.Meta {
	return orm.Meta{TableName: "ct_generic_owners", AppLabel: "ctgeneric"}
}

type genericTagged struct {
	orm.Model
	GenericForeignKey
	Tag string `foundry:"CharField,max_length=80"`
}

func (genericTagged) Meta() orm.Meta {
	return orm.Meta{TableName: "ct_generic_tagged", AppLabel: "ctgeneric"}
}

type genericComment struct {
	orm.Model
	GenericForeignKey
	Body string `foundry:"TextField"`
}

func (genericComment) Meta() orm.Meta {
	return orm.Meta{TableName: "ct_generic_comments", AppLabel: "ctgeneric"}
}

func init() {
	_ = orm.TryRegister[genericOwner]()
	_ = orm.TryRegister[genericTagged]()
	_ = orm.TryRegister[genericComment]()
}

func TestGenericForeignKeySetGetAndRelation(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "generic.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE ct_generic_owners (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE ct_generic_tagged (id INTEGER PRIMARY KEY, content_type_id INTEGER NOT NULL, object_id INTEGER NOT NULL, tag TEXT NOT NULL)`,
		`CREATE TABLE ct_generic_comments (id INTEGER PRIMARY KEY, content_type_id INTEGER NOT NULL, object_id INTEGER NOT NULL, body TEXT NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	owner := &genericOwner{Name: "Post one"}
	if err := orm.Create(ctx, owner); err != nil {
		t.Fatal(err)
	}
	tag := &genericTagged{Tag: "go"}
	if err := tag.Set(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if tag.ContentType.ID == 0 || tag.ObjectID != owner.ID {
		t.Fatalf("generic fields = contentType %d object %d", tag.ContentType.ID, tag.ObjectID)
	}
	if err := orm.Create(ctx, tag); err != nil {
		t.Fatal(err)
	}
	loaded, err := orm.Objects[genericTagged]().Get(ctx, "ID", tag.ID)
	if err != nil {
		t.Fatal(err)
	}
	object, err := loaded.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	gotOwner, ok := object.(*genericOwner)
	if !ok || gotOwner.ID != owner.ID || gotOwner.Name != owner.Name {
		t.Fatalf("generic object = %#v", object)
	}

	// GenericRelation reverse query and Add helper.
	var relation GenericRelation[genericComment]
	if count, err := relation.Count(ctx, owner); err != nil || count != 0 {
		t.Fatalf("initial count = %d, %v", count, err)
	}
	if err := relation.Add(ctx, owner, &genericComment{Body: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := relation.Add(ctx, owner, &genericComment{Body: "second"}); err != nil {
		t.Fatal(err)
	}
	comments, err := relation.All(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 2 || comments[0].Body != "first" || comments[1].Body != "second" {
		t.Fatalf("comments = %+v", comments)
	}
	// Another owner must not see the first owner's comments.
	other := &genericOwner{Name: "Post two"}
	if err := orm.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	if count, err := relation.Count(ctx, other); err != nil || count != 0 {
		t.Fatalf("other count = %d, %v", count, err)
	}

	// Empty generic relation returns ErrDoesNotExist.
	empty := &genericTagged{}
	if _, err := empty.Get(ctx); !errors.Is(err, errs.ErrDoesNotExist) {
		t.Fatalf("unset generic relation error = %v", err)
	}
}
