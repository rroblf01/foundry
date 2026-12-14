package orm

import (
	"context"
	"testing"
)

func BenchmarkNestedLookupJoin(b *testing.B) {
	benchmarkNestedLookup(b, false)
}

func BenchmarkNestedLookupSubquery(b *testing.B) {
	benchmarkNestedLookup(b, true)
}

func benchmarkNestedLookup(b *testing.B, subquery bool) {
	connection, err := sqliteBenchmarkDB(b.TempDir() + "/join-bench.db")
	if err != nil {
		b.Fatal(err)
	}
	previous := dbOverride
	dbOverride = connection
	defer func() {
		dbOverride = previous
		_ = connection.Close()
	}()
	ctx := context.Background()
	if err := seedJoinBenchmark(ctx, connection); err != nil {
		b.Fatal(err)
	}
	run := func() {
		var count int
		var err error
		if subquery {
			items, queryErr := Objects[joinPerson]().FilterQ(Q("Address__City__Country__Name", "Country 1")).All(ctx)
			count, err = len(items), queryErr
		} else {
			items, queryErr := Objects[joinPerson]().Filter("Address__City__Country__Name", "Country 1").All(ctx)
			count, err = len(items), queryErr
		}
		if err != nil {
			b.Fatal(err)
		}
		if count == 0 {
			b.Fatal("no rows matched")
		}
	}
	run()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		run()
	}
}
