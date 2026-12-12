package postgres

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestDecodeExtendedTypes(t *testing.T) {
	numbers, err := decodeText(oidInt4Array, []byte("{1,2,NULL}"))
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers.([]any); len(got) != 3 || got[0] != int64(1) || got[1] != int64(2) || got[2] != nil {
		t.Fatalf("int array = %#v", got)
	}
	text, err := decodeText(oidTextArray, []byte(`{"a,b","c\\d",NULL}`))
	if err != nil {
		t.Fatal(err)
	}
	values := text.([]any)
	if len(values) != 3 || values[0] != "a,b" || values[1] != `c\d` || values[2] != nil {
		t.Fatalf("text array = %#v", values)
	}
	if uuid, err := decodeText(oidUUID, []byte("123e4567-e89b-12d3-a456-426614174000")); err != nil || uuid != "123e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("uuid = %#v, %v", uuid, err)
	}
	if data, err := decodeText(oidJSONB, []byte(`{"a":1}`)); err != nil || !bytes.Equal(data.([]byte), []byte(`{"a":1}`)) {
		t.Fatalf("jsonb = %#v, %v", data, err)
	}
	if inet, err := decodeText(oidInet, []byte("192.0.2.1")); err != nil || inet != "192.0.2.1" {
		t.Fatalf("inet = %#v, %v", inet, err)
	}
}

func TestEncodeExtendedTypes(t *testing.T) {
	if encoded, err := encodeText([]string{"a", "b,c"}); err != nil || string(encoded) != `{a,"b,c"}` {
		t.Fatalf("text array = %q, %v", encoded, err)
	}
	if encoded, err := encodeText([]int64{1, 2}); err != nil || string(encoded) != "{1,2}" {
		t.Fatalf("int array = %q, %v", encoded, err)
	}
	var id [16]byte
	for i := range id {
		id[i] = byte(i)
	}
	if encoded, err := encodeText(id); err != nil || string(encoded) != "00010203-0405-0607-0809-0a0b0c0d0e0f" {
		t.Fatalf("uuid = %q, %v", encoded, err)
	}
}

func TestIntegrationExtendedTypes(t *testing.T) {
	pool := requireDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_type_test`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE foundry_type_test (
		id UUID PRIMARY KEY,
		tags TEXT[] NOT NULL,
		nums INTEGER[],
		addr INET,
		meta JSONB,
		day DATE,
		at TIMESTAMPTZ
	)`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_type_test`)
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	at := time.Date(2026, 12, 12, 10, 30, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO foundry_type_test (id, tags, nums, addr, meta, day, at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		"123e4567-e89b-12d3-a456-426614174000", []string{"go", "db"}, []int64{1, 2, 3},
		"192.0.2.1", `{"ok":true}`, day, at); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT id, tags, nums, addr, meta, day, at FROM foundry_type_test`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("no row")
	}
	var id string
	var tags []string
	var nums []int64
	var addr string
	var meta []byte
	var gotDay, gotAt time.Time
	if err := rows.Scan(&id, &tags, &nums, &addr, &meta, &gotDay, &gotAt); err != nil {
		t.Fatal(err)
	}
	if id != "123e4567-e89b-12d3-a456-426614174000" || len(tags) != 2 || tags[0] != "go" || len(nums) != 3 || nums[2] != 3 || addr != "192.0.2.1" {
		t.Fatalf("row = %q %v %v %q", id, tags, nums, addr)
	}
	if !bytes.Equal(meta, []byte(`{"ok": true}`)) && !bytes.Equal(meta, []byte(`{"ok":true}`)) {
		t.Fatalf("meta = %s", meta)
	}
	if !gotDay.Equal(day) || !gotAt.Equal(at) {
		t.Fatalf("dates = %v / %v", gotDay, gotAt)
	}
}
