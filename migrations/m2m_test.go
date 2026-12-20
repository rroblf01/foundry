package migrations

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

type migM2MTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=50"`
}

func (migM2MTag) Meta() orm.Meta { return orm.Meta{TableName: "mig_m2m_tags"} }

type migM2MPost struct {
	orm.Model
	Title string             `foundry:"CharField,max_length=100"`
	Tags  orm.M2M[migM2MTag] `foundry:"ManyToMany"`
}

func (migM2MPost) Meta() orm.Meta { return orm.Meta{TableName: "mig_m2m_posts"} }

type migM2MReader struct {
	orm.Model
	Name string             `foundry:"CharField,max_length=100"`
	Tags orm.M2M[migM2MTag] `foundry:"ManyToMany,through=migM2MMembership"`
}

func (migM2MReader) Meta() orm.Meta { return orm.Meta{TableName: "mig_m2m_readers"} }

type migM2MMembership struct {
	orm.Model
	Reader orm.FK[migM2MReader] `foundry:"ForeignKey,on_delete=CASCADE"`
	Tag    orm.FK[migM2MTag]    `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (migM2MMembership) Meta() orm.Meta { return orm.Meta{TableName: "mig_m2m_memberships"} }

func init() {
	_ = orm.TryRegister[migM2MTag]()
	_ = orm.TryRegister[migM2MPost]()
	_ = orm.TryRegister[migM2MReader]()
	_ = orm.TryRegister[migM2MMembership]()
}

func TestManyToManyMigrationLifecycle(t *testing.T) {
	var postSchema, tagSchema orm.SchemaModel
	for _, model := range orm.Schema() {
		switch model.Name {
		case "migM2MPost":
			postSchema = model
		case "migM2MTag":
			tagSchema = model
		}
	}
	if postSchema.Table == "" || tagSchema.Table == "" {
		t.Fatal("m2m test models are not registered")
	}
	state := NewState()
	operations := Detect([]orm.SchemaModel{postSchema, tagSchema}, state)
	var createJoin CreateJoinTable
	found := false
	for _, operation := range operations {
		if join, ok := operation.(CreateJoinTable); ok {
			createJoin = join
			found = true
		}
	}
	if !found {
		t.Fatalf("Detect did not create a join table: %#v", operations)
	}
	if createJoin.JoinTable.Table != "mig_m2m_posts_tags" ||
		createJoin.JoinTable.OwnerColumn != "mig_m2_m_post_id" ||
		createJoin.JoinTable.TargetColumn != "mig_m2_m_tag_id" ||
		createJoin.JoinTable.OwnerTable != "mig_m2m_posts" ||
		createJoin.JoinTable.TargetTable != "mig_m2m_tags" {
		t.Fatalf("join table = %+v", createJoin.JoinTable)
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if remaining := Detect([]orm.SchemaModel{postSchema, tagSchema}, state); len(remaining) != 0 {
		t.Fatalf("migrations not stable after apply: %#v", remaining)
	}

	source, err := Generate("m2m_test", "0001_initial", operations)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "CreateJoinTable") {
		t.Fatalf("generated migration lacks join table operation:\n%s", source)
	}

	path := filepath.Join(t.TempDir(), "m2m.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	migration := &Migration{App: "m2m_test", Name: "0001_initial", Operations: operations}
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO mig_m2m_tags (id, name) VALUES (1, 'go')`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO mig_m2m_posts (id, title) VALUES (1, 'Hello')`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO mig_m2m_posts_tags (mig_m2_m_post_id, mig_m2_m_tag_id) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO mig_m2m_posts_tags (mig_m2_m_post_id, mig_m2_m_tag_id) VALUES (1, 1)`); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate join row error = %v", err)
	}
	if _, err := connection.Exec(ctx, `DELETE FROM mig_m2m_posts WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	rows, err := connection.Query(ctx, `SELECT count(*) FROM mig_m2m_posts_tags`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("no join count row")
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if count != 0 {
		t.Fatalf("join rows after cascade = %d", count)
	}
	// Dropping the M2M relation from the model drops the join table.
	without := postSchema
	without.ManyToMany = nil
	removeOps := Detect([]orm.SchemaModel{without, tagSchema}, state)
	var deleteJoin DeleteJoinTable
	foundDelete := false
	for _, operation := range removeOps {
		if deletion, ok := operation.(DeleteJoinTable); ok {
			deleteJoin = deletion
			foundDelete = true
		}
	}
	if !foundDelete || deleteJoin.Table != "mig_m2m_posts_tags" {
		t.Fatalf("remove operations = %#v", removeOps)
	}

	// Explicit through models are created as regular models, not implicit
	// join tables.
	var readerSchema, membershipSchema orm.SchemaModel
	for _, model := range orm.Schema() {
		switch model.Name {
		case "migM2MReader":
			readerSchema = model
		case "migM2MMembership":
			membershipSchema = model
		}
	}
	explicitOps := Detect([]orm.SchemaModel{postSchema, tagSchema, readerSchema, membershipSchema}, NewState())
	joinTables := 0
	for _, operation := range explicitOps {
		if join, ok := operation.(CreateJoinTable); ok {
			joinTables++
			if join.JoinTable.Table == membershipSchema.Table {
				t.Fatalf("explicit through table emitted as implicit join table: %#v", join)
			}
		}
	}
	if joinTables != 1 {
		t.Fatalf("implicit join table count with explicit through = %d: %#v", joinTables, explicitOps)
	}

	// The optimizer keeps join-table operations intact.
	if optimized := optimizeOperations(explicitOps); len(optimized) != len(explicitOps) {
		t.Fatalf("optimizer changed join-table operation count: %d -> %d", len(explicitOps), len(optimized))
	}

	// Unapplying the migration removes the join table before dropping the
	// referenced models; reapplying recreates the schema cleanly.
	if _, err := Unapply(ctx, connection, []*Migration{migration}, "m2m_test"); err != nil {
		t.Fatalf("unapply: %v", err)
	}
	if rows, err := connection.Query(ctx, `SELECT count(*) FROM mig_m2m_posts_tags`); err == nil {
		rows.Close()
		t.Fatal("join table still exists after unapply")
	}
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatalf("reapply: %v", err)
	}
	if rows, err := connection.Query(ctx, `SELECT count(*) FROM mig_m2m_posts_tags`); err != nil {
		t.Fatalf("reapplied join table query: %v", err)
	} else {
		rows.Close()
	}
}
