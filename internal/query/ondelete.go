package query

import "strings"

// NormalizeOnDelete maps Django-style on_delete values accepted by the ORM to
// SQL actions understood by database engines.
func NormalizeOnDelete(action string) string {
	switch strings.ToUpper(strings.TrimSpace(action)) {
	case "":
		return ""
	case "CASCADE":
		return "CASCADE"
	case "PROTECT", "RESTRICT":
		return "RESTRICT"
	case "SET_NULL", "SET NULL":
		return "SET NULL"
	case "SET_DEFAULT", "SET DEFAULT":
		return "SET DEFAULT"
	case "DO_NOTHING", "NO ACTION":
		return "NO ACTION"
	default:
		return strings.ToUpper(strings.TrimSpace(action))
	}
}
