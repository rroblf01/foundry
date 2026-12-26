package migrations

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

type crossMarketListing struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (crossMarketListing) Meta() orm.Meta {
	return orm.Meta{TableName: "cross_market_listings", AppLabel: "crossmarket"}
}

type crossLiveStream struct {
	orm.Model
	Listing orm.FK[crossMarketListing] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (crossLiveStream) Meta() orm.Meta {
	return orm.Meta{TableName: "cross_live_streams", AppLabel: "crosslive"}
}

func init() {
	_ = orm.TryRegister[crossMarketListing]()
	_ = orm.TryRegister[crossLiveStream]()
}

func TestMakeMigrationsInfersCrossAppDependencies(t *testing.T) {
	liveDir := t.TempDir()
	marketDir := t.TempDir()
	if err := apps.Register(apps.Config{Name: "example.com/crosslive", Label: "crosslive", Path: liveDir}); err != nil {
		t.Fatal(err)
	}
	if err := apps.Register(apps.Config{Name: "example.com/crossmarket", Label: "crossmarket", Path: marketDir}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMakeMigrations(context.Background(), env, []string{"crosslive", "crossmarket"}); err != nil {
		t.Fatal(err)
	}

	liveSource, err := os.ReadFile(filepath.Join(liveDir, "migrations", "0001_initial.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(liveSource), `Dependency{App: "crossmarket", Name: "0001_initial"}`) {
		t.Fatalf("live migration missing dependency on market:\n%s", liveSource)
	}
	marketSource, err := os.ReadFile(filepath.Join(marketDir, "migrations", "0001_initial.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(marketSource), `Dependency{App: "crosslive"`) {
		t.Fatalf("market migration has unexpected dependency on live:\n%s", marketSource)
	}
}

func TestInferCrossAppDependenciesSkipsPrerequisiteOwnedTables(t *testing.T) {
	table := "cross_dep_prerequisite_table"
	RegisterTablePrerequisite([]string{table}, func(context.Context, db.DB) error { return nil })
	operations := []Operation{
		CreateModel{
			Name:  "PrerequisiteItem",
			Table: "cross_dep_prerequisite_items",
			Fields: []FieldDef{
				{Name: "Owner", Column: "owner_id", Type: "ForeignKey", SQLType: "bigint",
					TargetTable: table, TargetColumn: "id", OnDelete: "CASCADE"},
			},
		},
	}
	dependencies := inferCrossAppDependencies("cross_dep_prerequisite_app", operations, map[string]string{
		table: "auth",
	}, nil)
	if len(dependencies) != 0 {
		t.Fatalf("prerequisite table produced migration dependencies: %v", dependencies)
	}
}

func TestInferCrossAppDependenciesSkipsUnregisteredApps(t *testing.T) {
	operations := []Operation{
		CreateModel{
			Name:  "ExternalItem",
			Table: "cross_dep_external_items",
			Fields: []FieldDef{
				{Name: "Owner", Column: "owner_id", Type: "ForeignKey", SQLType: "bigint",
					TargetTable: "cross_dep_external_table", TargetColumn: "id", OnDelete: "CASCADE"},
			},
		},
	}
	dependencies := inferCrossAppDependencies("cross_dep_external_app", operations, map[string]string{
		"cross_dep_external_table": "cross_dep_unregistered_integration",
	}, nil)
	if len(dependencies) != 0 {
		t.Fatalf("unregistered target app produced migration dependencies: %v", dependencies)
	}
}

func TestInferCrossAppDependenciesTargetSelection(t *testing.T) {
	Register("crossdepmarket", "0001_initial", nil)
	Register("crossdepmarket", "0002_more", nil, Dependency{App: "crossdepmarket", Name: "0001_initial"})
	operations := []Operation{
		CreateModel{Name: "Item", Table: "items", Fields: []FieldDef{{Name: "Target", TargetTable: "market_targets"}}},
		CreateModel{Name: "Ignored", Table: "ignored", Unmanaged: true, Fields: []FieldDef{{Name: "Target", TargetTable: "market_targets"}}},
		CreateJoinTable{Model: "Item", JoinTable: JoinTableDef{
			Table: "item_tags", OwnerTable: "items", TargetTable: "tag_targets",
		}},
	}
	tableApps := map[string]string{
		"market_targets": "crossdepmarket",
		"tag_targets":    "crossdeptags",
		"items":          "crossdepapp",
	}
	dependencies := inferCrossAppDependencies("crossdepapp", operations, tableApps, map[string]string{
		"crossdeptags": "0004_planned",
	})
	want := []Dependency{
		{App: "crossdepmarket", Name: "0002_more"},
		{App: "crossdeptags", Name: "0004_planned"},
	}
	if len(dependencies) != len(want) {
		t.Fatalf("dependencies = %v, want %v", dependencies, want)
	}
	for i := range want {
		if dependencies[i] != want[i] {
			t.Fatalf("dependencies = %v, want %v", dependencies, want)
		}
	}
}
