package migrations

import (
	"fmt"
	"testing"
)

func BenchmarkSquashOptimizer(b *testing.B) {
	operations := make([]Operation, 0, 400)
	for i := 0; i < 200; i++ {
		operations = append(operations,
			AddField{Model: "M", Field: FieldDef{Name: fmt.Sprintf("F%d", i), Column: fmt.Sprintf("f%d", i)}},
			AlterField{Model: "M", Field: FieldDef{Name: fmt.Sprintf("F%d", i), Column: fmt.Sprintf("f%d", i), Type: "TextField"}},
		)
	}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = optimizeOperations(operations)
	}
}

func BenchmarkMigrationGraph(b *testing.B) {
	all := make([]*Migration, 0, 500)
	for i := 0; i < 500; i++ {
		migration := &Migration{App: "bench", Name: fmt.Sprintf("%04d", i)}
		if i > 0 {
			migration.Dependencies = []Dependency{{App: "bench", Name: fmt.Sprintf("%04d", i-1)}}
		}
		all = append(all, migration)
	}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := BuildGraph(all); err != nil {
			b.Fatal(err)
		}
	}
}
