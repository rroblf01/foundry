package query

import "strings"

// NormalizeRelationType converts PostgreSQL serial pseudo-types used by a
// referenced primary key into the base integer type required for a foreign key
// column. Using serial/bigserial directly on a nullable relation adds an
// implicit NOT NULL constraint in PostgreSQL.
func NormalizeRelationType(sqlType string) string {
	trimmed := strings.TrimSpace(sqlType)
	switch strings.ToLower(trimmed) {
	case "serial", "serial4":
		return "integer"
	case "bigserial", "serial8":
		return "bigint"
	case "smallserial", "serial2":
		return "smallint"
	}
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "bigserial"):
		return "bigint"
	case strings.HasPrefix(lower, "smallserial"):
		return "smallint"
	case strings.HasPrefix(lower, "serial"):
		return "integer"
	default:
		return sqlType
	}
}

// NormalizeColumnType returns the SQL type to use for a column. Referencing
// columns use the base type of their target instead of serial pseudo-types.
func NormalizeColumnType(sqlType string, references *Reference) string {
	if references == nil {
		return sqlType
	}
	return NormalizeRelationType(sqlType)
}
