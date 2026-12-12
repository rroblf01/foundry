package sqlite

import "testing"

func FuzzParseSQL(f *testing.F) {
	f.Add(`SELECT 1`)
	f.Add(`CREATE TABLE t (a INTEGER PRIMARY KEY, b TEXT)`)
	f.Add(`INSERT INTO t (a, b) VALUES (1, 'x')`)
	f.Add(`UPDATE t SET b = 'y' WHERE a = 1`)
	f.Add(`DELETE FROM t WHERE a = 1`)
	f.Fuzz(func(t *testing.T, query string) {
		_, _ = parseSQL(query)
	})
}

func FuzzDecodeRecord(f *testing.F) {
	f.Add([]byte{0x01, 0x09})
	f.Add([]byte{0x02, 0x01, 0x01})
	f.Fuzz(func(t *testing.T, payload []byte) {
		_, _ = decodeRecord(payload)
	})
}
