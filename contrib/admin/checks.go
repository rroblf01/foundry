package admin

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/checks"
	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/orm"
)

func init() {
	checks.Register([]string{"admin"}, runAdminChecks)
}

func runAdminChecks(_ context.Context, _ *conf.Settings) []checks.Check {
	models := make(map[string]orm.SchemaModel)
	for _, model := range orm.Schema() {
		models[model.Table] = model
	}
	adminTables := make(map[string]bool)
	for _, admin := range Registered() {
		adminTables[admin.Schema.Table] = true
	}
	var out []checks.Check
	for _, registered := range Registered() {
		model, ok := models[registered.Schema.Table]
		if !ok {
			out = append(out, checks.Check{ID: "admin.E001", Level: checks.Error,
				Message: fmt.Sprintf("Admin model %s is not registered in the ORM.", registered.Name)})
			continue
		}
		fields := make(map[string]bool, len(model.Fields))
		for _, field := range model.Fields {
			fields[field.Name] = true
		}
		relations := make(map[string]orm.SchemaField, len(model.Fields))
		for _, field := range model.Fields {
			relations[field.Name] = field
		}
		m2mFields := make(map[string]bool, len(model.ManyToMany))
		for _, relation := range model.ManyToMany {
			m2mFields[relation.Name] = true
		}
		fieldTypes := make(map[string]bool, len(model.Fields))
		for _, field := range model.Fields {
			fieldTypes[field.Type] = true
		}
		for _, key := range sortedMapKeys(registered.Options.FieldOverrides) {
			override := registered.Options.FieldOverrides[key]
			if len(override.Attrs) == 0 && override.Widget == nil {
				out = append(out, checks.Check{ID: "admin.E260", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s has an empty FieldOverrides entry for %q.",
						registered.Name, key)})
			}
			if containsString(registered.Options.ReadOnlyFields, key) {
				out = append(out, checks.Check{ID: "admin.E262", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s overrides read-only field %q.",
						registered.Name, key)})
			}
			if containsString(registered.Options.Exclude, key) {
				out = append(out, checks.Check{ID: "admin.E263", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s overrides excluded field %q.",
						registered.Name, key)})
			}
			if containsString(registered.Options.ListEditable, key) {
				out = append(out, checks.Check{ID: "admin.E275", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s overrides list-editable field %q; the changelist editor ignores the override.",
						registered.Name, key)})
			}
			for _, attribute := range sortedMapKeys(override.Attrs) {
				if attribute == "" {
					out = append(out, checks.Check{ID: "admin.E287", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s has an empty attribute name in FieldOverrides %q.",
							registered.Name, key)})
					continue
				}
				if strings.ContainsAny(attribute, " \t\r\n") {
					out = append(out, checks.Check{ID: "admin.E288", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s has whitespace in FieldOverrides attribute %q.",
							registered.Name, attribute)})
				}
				if strings.HasPrefix(strings.ToLower(attribute), "on") {
					out = append(out, checks.Check{ID: "admin.E290", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s uses inline event handler attribute %q.",
							registered.Name, attribute)})
				}
				value := strings.ToLower(override.Attrs[attribute])
				if strings.Contains(value, "javascript:") {
					out = append(out, checks.Check{ID: "admin.E291", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s uses a javascript: value in FieldOverrides attribute %q.",
							registered.Name, attribute)})
				}
				if strings.Contains(value, "vbscript:") || strings.Contains(value, "data:text/html") {
					out = append(out, checks.Check{ID: "admin.E292", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s uses a dangerous URL scheme in FieldOverrides attribute %q.",
							registered.Name, attribute)})
				}
				if strings.Contains(value, "data:image/svg+xml") {
					out = append(out, checks.Check{ID: "admin.E295", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s uses an SVG data URI in FieldOverrides attribute %q.",
							registered.Name, attribute)})
				}
				if strings.EqualFold(attribute, "srcdoc") {
					out = append(out, checks.Check{ID: "admin.E296", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s uses srcdoc in FieldOverrides.", registered.Name)})
				}
				switch strings.ToLower(attribute) {
				case "name":
					out = append(out, checks.Check{ID: "admin.E299", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s overrides the form field name in FieldOverrides %q.",
							registered.Name, key)})
				case "type":
					out = append(out, checks.Check{ID: "admin.E300", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s overrides the input type in FieldOverrides %q.",
							registered.Name, key)})
				case "value":
					out = append(out, checks.Check{ID: "admin.E301", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s overrides the input value in FieldOverrides %q.",
							registered.Name, key)})
				case "id":
					out = append(out, checks.Check{ID: "admin.E302", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s overrides the input id in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "aria-label") && strings.TrimSpace(override.Attrs[attribute]) == "" {
					out = append(out, checks.Check{ID: "admin.E303", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s sets an empty aria-label in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "class") && override.Attrs[attribute] != "" &&
					strings.TrimSpace(override.Attrs[attribute]) == "" {
					out = append(out, checks.Check{ID: "admin.E332", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s sets a whitespace-only class in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "placeholder") && override.Attrs[attribute] != "" &&
					strings.TrimSpace(override.Attrs[attribute]) == "" {
					out = append(out, checks.Check{ID: "admin.E333", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s sets a whitespace-only placeholder in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "title") && override.Attrs[attribute] != "" &&
					strings.TrimSpace(override.Attrs[attribute]) == "" {
					out = append(out, checks.Check{ID: "admin.E334", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s sets a whitespace-only title in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "alt") && override.Attrs[attribute] != "" &&
					strings.TrimSpace(override.Attrs[attribute]) == "" {
					out = append(out, checks.Check{ID: "admin.E335", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s sets a whitespace-only alt in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "role") && strings.TrimSpace(override.Attrs[attribute]) == "" {
					out = append(out, checks.Check{ID: "admin.E336", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s sets an empty role in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "tabindex") {
					raw := strings.TrimSpace(override.Attrs[attribute])
					index, err := strconv.Atoi(raw)
					switch {
					case err != nil:
						out = append(out, checks.Check{ID: "admin.E338", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s sets a non-integer tabindex %q in FieldOverrides %q.",
								registered.Name, raw, key)})
					case index > 0:
						out = append(out, checks.Check{ID: "admin.E337", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s sets positive tabindex %d in FieldOverrides %q.",
								registered.Name, index, key)})
					}
				}
				if strings.EqualFold(attribute, "aria-describedby") && strings.TrimSpace(override.Attrs[attribute]) == "" {
					out = append(out, checks.Check{ID: "admin.E339", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s sets an empty aria-describedby in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "aria-labelledby") && strings.TrimSpace(override.Attrs[attribute]) == "" {
					out = append(out, checks.Check{ID: "admin.E340", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s sets an empty aria-labelledby in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "aria-hidden") {
					switch strings.ToLower(strings.TrimSpace(override.Attrs[attribute])) {
					case "true", "false":
					default:
						out = append(out, checks.Check{ID: "admin.E341", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s sets aria-hidden to %q in FieldOverrides %q; use true or false.",
								registered.Name, override.Attrs[attribute], key)})
					}
				}
				if strings.EqualFold(attribute, "inputmode") {
					switch strings.ToLower(strings.TrimSpace(override.Attrs[attribute])) {
					case "none", "text", "decimal", "numeric", "tel", "search", "email", "url":
					default:
						out = append(out, checks.Check{ID: "admin.E342", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s sets invalid inputmode %q in FieldOverrides %q.",
								registered.Name, override.Attrs[attribute], key)})
					}
				}
				if strings.EqualFold(attribute, "autocomplete") && strings.TrimSpace(override.Attrs[attribute]) == "" {
					out = append(out, checks.Check{ID: "admin.E343", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s sets an empty autocomplete in FieldOverrides %q.",
							registered.Name, key)})
				}
				if strings.EqualFold(attribute, "dir") {
					switch strings.ToLower(strings.TrimSpace(override.Attrs[attribute])) {
					case "ltr", "rtl", "auto":
					default:
						out = append(out, checks.Check{ID: "admin.E344", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s sets invalid dir %q in FieldOverrides %q.",
								registered.Name, override.Attrs[attribute], key)})
					}
				}
				hasAttr := func(name string) bool {
					for candidate := range override.Attrs {
						if strings.EqualFold(candidate, name) {
							return true
						}
					}
					return false
				}
				if strings.EqualFold(attribute, "disabled") {
					if hasAttr("required") {
						out = append(out, checks.Check{ID: "admin.E304", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s sets both disabled and required in FieldOverrides %q.",
								registered.Name, key)})
					}
					if hasAttr("readonly") {
						out = append(out, checks.Check{ID: "admin.E305", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s sets both disabled and readonly in FieldOverrides %q.",
								registered.Name, key)})
					}
				}
				if strings.EqualFold(attribute, "style") && strings.Contains(value, "expression(") {
					out = append(out, checks.Check{ID: "admin.E293", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s uses a CSS expression in FieldOverrides style.",
							registered.Name)})
				}
			}
			if fields[key] || m2mFields[key] || fieldTypes[key] {
				continue
			}
			out = append(out, checks.Check{ID: "admin.E237", Level: checks.Warning,
				Message: fmt.Sprintf("Admin %s overrides %q, which matches no field or field type.",
					registered.Name, key)})
		}
		for _, key := range sortedMapKeys(registered.Options.DisplayFuncs) {
			if registered.Options.DisplayFuncs[key] == nil {
				out = append(out, checks.Check{ID: "admin.E259", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s has a nil DisplayFuncs entry for %q.",
						registered.Name, key)})
			}
		}
		if registered.Options.ListPerPage < 0 {
			out = append(out, checks.Check{ID: "admin.E238", Level: checks.Error,
				Message: fmt.Sprintf("Admin %s has a negative ListPerPage.", registered.Name)})
		}
		if registered.Options.ListMaxShowAll < 0 {
			out = append(out, checks.Check{ID: "admin.E239", Level: checks.Error,
				Message: fmt.Sprintf("Admin %s has a negative ListMaxShowAll.", registered.Name)})
		}
		if registered.Options.VerboseName != "" && strings.TrimSpace(registered.Options.VerboseName) == "" {
			out = append(out, checks.Check{ID: "admin.E252", Level: checks.Warning,
				Message: fmt.Sprintf("Admin %s has a whitespace-only VerboseName.", registered.Name)})
		}
		if registered.Options.EmptyValueDisplay != "" && strings.TrimSpace(registered.Options.EmptyValueDisplay) == "" {
			out = append(out, checks.Check{ID: "admin.E253", Level: checks.Warning,
				Message: fmt.Sprintf("Admin %s has a whitespace-only EmptyValueDisplay.", registered.Name)})
		}
		if registered.Options.ListPerPage > 0 && registered.Options.ListMaxShowAll > 0 &&
			registered.Options.ListMaxShowAll < registered.Options.ListPerPage {
			out = append(out, checks.Check{ID: "admin.E254", Level: checks.Error,
				Message: fmt.Sprintf("Admin %s caps ListMaxShowAll below ListPerPage.", registered.Name)})
		}
		if registered.Options.ListPerPage > 0 && registered.Options.ListMaxShowAll > 0 &&
			registered.Options.ListMaxShowAll == registered.Options.ListPerPage {
			out = append(out, checks.Check{ID: "admin.E274", Level: checks.Warning,
				Message: fmt.Sprintf("Admin %s cannot show all results when ListMaxShowAll equals ListPerPage.",
					registered.Name)})
		}
		if registered.Options.ListPerPage > 1000 {
			out = append(out, checks.Check{ID: "admin.E317", Level: checks.Warning,
				Message: fmt.Sprintf("Admin %s has a very large ListPerPage (%d).",
					registered.Name, registered.Options.ListPerPage)})
		}
		if registered.Options.ListMaxShowAll > 100000 {
			out = append(out, checks.Check{ID: "admin.E318", Level: checks.Warning,
				Message: fmt.Sprintf("Admin %s has a very large ListMaxShowAll (%d).",
					registered.Name, registered.Options.ListMaxShowAll)})
		}
		checkFields := func(names []string, option string, id string) {
			for _, name := range names {
				if !fields[name] {
					out = append(out, checks.Check{ID: id, Level: checks.Error,
						Message: fmt.Sprintf("Admin %s references unknown field %q in %s.",
							registered.Name, name, option)})
				}
			}
		}
		checkDuplicates := func(names []string, option, id string) {
			seen := make(map[string]bool, len(names))
			for _, name := range names {
				if seen[name] {
					out = append(out, checks.Check{ID: id, Level: checks.Error,
						Message: fmt.Sprintf("Admin %s repeats %q in %s.", registered.Name, name, option)})
				}
				seen[name] = true
			}
		}
		checkFields(registered.Options.ListDisplay, "ListDisplay", "admin.E002")
		checkDuplicates(registered.Options.ListFilter, "ListFilter", "admin.E146")
		for _, name := range registered.Options.ListFilter {
			if !fields[name] && !m2mFields[name] {
				out = append(out, checks.Check{ID: "admin.E345", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s references unknown field %q in ListFilter.",
						registered.Name, name)})
			}
			if m2mFields[name] {
				out = append(out, checks.Check{ID: "admin.E221", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists M2M field %q in ListFilter.",
						registered.Name, name)})
			}
			if field, ok := relations[name]; ok && (field.Type == "JSONField" || field.Type == "BinaryField") {
				out = append(out, checks.Check{ID: "admin.E226", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s filters unsupported field %q.",
						registered.Name, name)})
			}
			if field, ok := relations[name]; ok && (field.Type == "FileField" || field.Type == "ImageField") {
				out = append(out, checks.Check{ID: "admin.E268", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s filters file field %q as text.",
						registered.Name, name)})
			}
			if field, ok := relations[name]; ok && (field.Type == "DurationField" || field.Type == "TimeField") {
				out = append(out, checks.Check{ID: "admin.E321", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s filters %s field %q as text.",
						registered.Name, field.Type, name)})
			}
			if field, ok := relations[name]; ok && field.TargetTable != "" && !adminTables[field.TargetTable] {
				out = append(out, checks.Check{ID: "admin.E223", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s filters relation %q whose target has no admin.",
						registered.Name, name)})
			}
			if field, ok := relations[name]; ok && field.Type == "TextField" {
				out = append(out, checks.Check{ID: "admin.E212", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s filters on TextField %q; this may be expensive.",
						registered.Name, name)})
			}
		}
		for _, name := range registered.Options.ListFilter {
			if strings.TrimSpace(name) == "" {
				out = append(out, checks.Check{ID: "admin.E183", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s has an empty ListFilter entry.", registered.Name)})
			}
		}
		for _, term := range registered.Options.Ordering {
			name := strings.TrimSpace(term)
			if strings.HasPrefix(name, "-") {
				name = strings.TrimSpace(name[1:])
			}
			lower := strings.ToLower(name)
			switch {
			case strings.HasSuffix(lower, "__nulls_first"):
				name = name[:len(name)-len("__nulls_first")]
			case strings.HasSuffix(lower, "__nulls_last"):
				name = name[:len(name)-len("__nulls_last")]
			}
			name = strings.TrimSpace(name)
			if name == "" {
				out = append(out, checks.Check{ID: "admin.E240", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s has an empty Ordering entry.", registered.Name)})
				continue
			}
			if m2mFields[name] {
				out = append(out, checks.Check{ID: "admin.E242", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s orders by M2M field %q.", registered.Name, name)})
				continue
			}
			if !fields[name] {
				out = append(out, checks.Check{ID: "admin.E241", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s references unknown field %q in Ordering.", registered.Name, name)})
			}
		}
		if strings.Contains(registered.Options.DateHierarchy, "__") {
			out = append(out, checks.Check{ID: "admin.E184", Level: checks.Error,
				Message: fmt.Sprintf("Admin %s DateHierarchy must be a direct field name.", registered.Name)})
		}
		searchNames := make([]string, len(registered.Options.SearchFields))
		for i, token := range registered.Options.SearchFields {
			searchNames[i] = searchFieldName(token)
		}
		checkDuplicates(registered.Options.SearchFields, "SearchFields", "admin.E147")
		for _, token := range registered.Options.SearchFields {
			name := searchFieldName(token)
			if field, ok := relations[name]; ok && (field.Type == "JSONField" || field.Type == "BinaryField") {
				out = append(out, checks.Check{ID: "admin.E225", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s searches unsupported field %q.",
						registered.Name, name)})
			}
			if parts := strings.SplitN(name, "__", 2); len(parts) == 2 {
				if field, ok := relations[parts[0]]; ok && (field.Type == "JSONField" || field.Type == "BinaryField") {
					out = append(out, checks.Check{ID: "admin.E230", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s searches inside unsupported field %q.",
							registered.Name, parts[0])})
				}
			}
			if field, ok := relations[name]; ok &&
				(field.Type == "ForeignKey" || field.Type == "OneToOne" || field.Type == "ManyToMany") &&
				!strings.Contains(name, "__") {
				out = append(out, checks.Check{ID: "admin.E204", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s searches relation %q without a nested field.",
						registered.Name, name)})
			}
			if parts := strings.SplitN(name, "__", 2); len(parts) == 2 {
				if field, ok := relations[parts[0]]; ok && field.TargetTable != "" {
					target, found := models[field.TargetTable]
					if !found || !searchPathExists(models, target, parts[1]) {
						out = append(out, checks.Check{ID: "admin.E207", Level: checks.Error,
							Message: fmt.Sprintf("Admin %s searches unknown nested field %q.",
								registered.Name, name)})
					}
				}
			}
			if strings.Contains(name, "__") && searchPathEndsInRelation(models, model, name) {
				out = append(out, checks.Check{ID: "admin.E224", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s search path %q ends in a relation.",
						registered.Name, name)})
			}
			if field, ok := searchPathFinalField(models, model, name); ok && (field.Type == "JSONField" || field.Type == "BinaryField") {
				out = append(out, checks.Check{ID: "admin.E231", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s searches inside unsupported field %q.",
						registered.Name, name)})
			}
			if strings.Count(name, "__") > 1 {
				if !deepSearchPathExists(models, model, name) {
					out = append(out, checks.Check{ID: "admin.E210", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s searches unknown deep field %q.",
							registered.Name, name)})
				}
			}
			trimmed := strings.TrimSpace(token)
			if strings.HasPrefix(trimmed, "^") || strings.HasPrefix(trimmed, "@") {
				operatorName := searchFieldName(trimmed)
				if field, ok := searchPathFinalField(models, model, operatorName); ok &&
					field.TargetTable == "" && field.Type != "JSONField" && field.Type != "BinaryField" &&
					!isTextFieldType(field.Type) {
					out = append(out, checks.Check{ID: "admin.E257", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s uses a text search operator on non-text field %q.",
							registered.Name, operatorName)})
				}
			}
			if !strings.HasPrefix(trimmed, "=") && !strings.HasPrefix(trimmed, "^") && !strings.HasPrefix(trimmed, "@") {
				if field, ok := searchPathFinalField(models, model, name); ok &&
					field.TargetTable == "" && field.Type != "JSONField" && field.Type != "BinaryField" &&
					!isTextFieldType(field.Type) {
					out = append(out, checks.Check{ID: "admin.E276", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s uses contains search on non-text field %q.",
							registered.Name, name)})
				}
			}
			if strings.HasPrefix(trimmed, "=") {
				operatorName := searchFieldName(trimmed)
				if field, ok := searchPathFinalField(models, model, operatorName); ok && field.TargetTable == "" {
					if field.Type == "DurationField" || field.Type == "TimeField" {
						out = append(out, checks.Check{ID: "admin.E323", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s searches %s field %q as exact text.",
								registered.Name, field.Type, operatorName)})
					}
					if field.Type == "DateField" || field.Type == "DateTimeField" {
						out = append(out, checks.Check{ID: "admin.E324", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s searches %s field %q as exact text.",
								registered.Name, field.Type, operatorName)})
					}
					if field.Type == "BooleanField" {
						out = append(out, checks.Check{ID: "admin.E327", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s searches boolean field %q as exact text.",
								registered.Name, operatorName)})
					}
					if field.Type == "FileField" || field.Type == "ImageField" {
						out = append(out, checks.Check{ID: "admin.E328", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s searches file field %q as exact text.",
								registered.Name, operatorName)})
					}
					switch field.Type {
					case "IntegerField", "BigIntegerField", "SmallIntegerField",
						"PositiveIntegerField", "PositiveBigIntegerField", "PositiveSmallIntegerField",
						"AutoField", "BigAutoField", "SmallAutoField",
						"FloatField", "DecimalField":
						out = append(out, checks.Check{ID: "admin.E330", Level: checks.Warning,
							Message: fmt.Sprintf("Admin %s searches numeric field %q as exact text.",
								registered.Name, operatorName)})
					}
				}
			}
			if parts := strings.Split(name, "__"); len(parts) > 1 && isLookupSuffix(parts[len(parts)-1]) {
				out = append(out, checks.Check{ID: "admin.E269", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s includes lookup %q in SearchFields; use an operator prefix.",
						registered.Name, parts[len(parts)-1])})
			}
			if strings.TrimSpace(searchFieldName(token)) == "" {
				out = append(out, checks.Check{ID: "admin.E178", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s has an empty SearchFields entry.", registered.Name)})
			} else if strings.HasSuffix(trimmed, "__") {
				out = append(out, checks.Check{ID: "admin.E202", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s SearchFields entry %q ends with an empty lookup.",
						registered.Name, token)})
			} else if trimmed != "" && strings.ContainsAny(trimmed[:1], "-!~+$?%") {
				out = append(out, checks.Check{ID: "admin.E190", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s uses an invalid SearchFields prefix in %q.",
						registered.Name, token)})
			}
		}
		for _, token := range registered.Options.SearchFields {
			name := searchFieldName(token)
			if field, ok := relations[name]; ok && (field.Type == "JSONField" || field.Type == "BinaryField") {
				out = append(out, checks.Check{ID: "admin.E225", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s searches unsupported field %q.",
						registered.Name, name)})
			}
			if parts := strings.SplitN(name, "__", 2); len(parts) == 2 {
				if field, ok := relations[parts[0]]; ok && (field.Type == "JSONField" || field.Type == "BinaryField") {
					out = append(out, checks.Check{ID: "admin.E230", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s searches inside unsupported field %q.",
							registered.Name, parts[0])})
				}
			}
			if m2mFields[name] && !strings.Contains(name, "__") {
				out = append(out, checks.Check{ID: "admin.E222", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s searches M2M field %q without a nested lookup.",
						registered.Name, name)})
			}
		}
		// Paths through relations are validated by E207 and E210.
		var directNames []string
		for _, name := range searchNames {
			if !strings.Contains(name, "__") {
				directNames = append(directNames, name)
			}
		}
		checkFields(directNames, "SearchFields", "admin.E004")
		checkDuplicates(registered.Options.Fields, "Fields", "admin.E148")
		checkFields(registered.Options.Fields, "Fields", "admin.E008")
		if len(registered.Options.Fields) > 0 {
			for _, name := range registered.Options.ReadOnlyFields {
				if !containsString(registered.Options.Fields, name) {
					out = append(out, checks.Check{ID: "admin.E278", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s lists read-only field %q outside Fields.",
							registered.Name, name)})
				}
			}
		}
		checkDuplicates(registered.Options.Exclude, "Exclude", "admin.E149")
		checkFields(registered.Options.Exclude, "Exclude", "admin.E009")
		checkDuplicates(registered.Options.ReadOnlyFields, "ReadOnlyFields", "admin.E150")
		checkFields(registered.Options.ReadOnlyFields, "ReadOnlyFields", "admin.E010")
		for _, name := range registered.Options.ReadOnlyFields {
			if containsString(registered.Options.Exclude, name) {
				out = append(out, checks.Check{ID: "admin.E201", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists %q in both Exclude and ReadOnlyFields.",
						registered.Name, name)})
			}
		}
		checkDuplicates(registered.Options.ListEditable, "ListEditable", "admin.E151")
		checkFields(registered.Options.ListEditable, "ListEditable", "admin.E121")
		checkDuplicates(registered.Options.ListSelectRelated, "ListSelectRelated", "admin.E152")
		checkFields(registered.Options.ListSelectRelated, "ListSelectRelated", "admin.E124")
		checkDuplicates(registered.Options.RawIdFields, "RawIdFields", "admin.E153")
		checkDuplicates(registered.Options.AutocompleteFields, "AutocompleteFields", "admin.E154")
		checkDuplicates(registered.Options.FilterHorizontal, "FilterHorizontal", "admin.E155")
		checkDuplicates(registered.Options.FilterVertical, "FilterVertical", "admin.E156")
		checkDuplicates(registered.Options.RadioFields, "RadioFields", "admin.E157")
		checkDuplicates(registered.Options.ListDisplayLinks, "ListDisplayLinks", "admin.E158")
		checkDuplicates(registered.Options.SortableBy, "SortableBy", "admin.E159")
		overlap := func(first, second []string, firstOption, secondOption, id string) {
			values := make(map[string]bool, len(first))
			for _, name := range first {
				values[name] = true
			}
			for _, name := range second {
				if values[name] {
					out = append(out, checks.Check{ID: id, Level: checks.Error,
						Message: fmt.Sprintf("Admin %s lists %q in both %s and %s.",
							registered.Name, name, firstOption, secondOption)})
				}
			}
		}
		overlap(registered.Options.FilterHorizontal, registered.Options.FilterVertical,
			"FilterHorizontal", "FilterVertical", "admin.E162")
		overlap(registered.Options.RawIdFields, registered.Options.AutocompleteFields,
			"RawIdFields", "AutocompleteFields", "admin.E163")
		overlap(registered.Options.RadioFields, append(append([]string(nil), registered.Options.FilterHorizontal...), registered.Options.FilterVertical...),
			"RadioFields", "filter widgets", "admin.E187")
		overlap(registered.Options.AutocompleteFields, append(append([]string(nil), registered.Options.FilterHorizontal...), registered.Options.FilterVertical...),
			"AutocompleteFields", "filter widgets", "admin.E189")
		overlap(registered.Options.RadioFields, registered.Options.ReadOnlyFields,
			"RadioFields", "ReadOnlyFields", "admin.E213")
		overlap(append(append([]string(nil), registered.Options.FilterHorizontal...), registered.Options.FilterVertical...), registered.Options.ReadOnlyFields,
			"filter widgets", "ReadOnlyFields", "admin.E214")
		overlap(registered.Options.RawIdFields, registered.Options.ReadOnlyFields,
			"RawIdFields", "ReadOnlyFields", "admin.E215")
		overlap(registered.Options.AutocompleteFields, registered.Options.ReadOnlyFields,
			"AutocompleteFields", "ReadOnlyFields", "admin.E216")
		overlap(registered.Options.AutocompleteFields, registered.Options.RadioFields,
			"AutocompleteFields", "RadioFields", "admin.E220")
		overlap(append(append([]string(nil), registered.Options.FilterHorizontal...), registered.Options.FilterVertical...), registered.Options.Exclude,
			"filter widgets", "Exclude", "admin.E227")
		overlap(append(append([]string(nil), registered.Options.RawIdFields...), registered.Options.AutocompleteFields...), registered.Options.Exclude,
			"raw/autocomplete fields", "Exclude", "admin.E228")
		overlap(registered.Options.RadioFields, registered.Options.Exclude,
			"RadioFields", "Exclude", "admin.E229")
		for _, name := range registered.Options.ListSelectRelated {
			if field, ok := relations[name]; ok && field.TargetTable == "" {
				out = append(out, checks.Check{ID: "admin.E125", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists non-relation field %q in ListSelectRelated.",
						registered.Name, name)})
			}
		}
		for _, name := range registered.Options.RawIdFields {
			field, ok := relations[name]
			if !ok {
				out = append(out, checks.Check{ID: "admin.E128", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s references unknown field %q in RawIdFields.",
						registered.Name, name)})
			} else if field.TargetTable == "" {
				out = append(out, checks.Check{ID: "admin.E129", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists non-relation field %q in RawIdFields.",
						registered.Name, name)})
			}
		}
		for _, name := range registered.Options.AutocompleteFields {
			targetTable := ""
			for _, field := range model.Fields {
				if field.Name == name && field.TargetTable != "" {
					targetTable = field.TargetTable
					break
				}
			}
			for _, relation := range model.ManyToMany {
				if relation.Name == name {
					targetTable = relation.TargetTable
					break
				}
			}
			if targetTable == "" {
				out = append(out, checks.Check{ID: "admin.E130", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists unknown or non-relation field %q in AutocompleteFields.",
						registered.Name, name)})
				continue
			}
			var target *ModelAdmin
			for _, candidate := range Registered() {
				if candidate.Schema.Table == targetTable {
					target = candidate
					break
				}
			}
			if target == nil {
				out = append(out, checks.Check{ID: "admin.E131", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s autocomplete field %q targets a model without an admin.",
						registered.Name, name)})
			} else if len(target.Options.SearchFields) == 0 {
				out = append(out, checks.Check{ID: "admin.E132", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s autocomplete field %q targets an admin without SearchFields.",
						registered.Name, name)})
			}
		}
		if name := registered.Options.DateHierarchy; name != "" {
			field, ok := relations[name]
			if !ok {
				out = append(out, checks.Check{ID: "admin.E126", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s references unknown field %q in DateHierarchy.",
						registered.Name, name)})
			} else if field.Type != "DateField" && field.Type != "DateTimeField" {
				out = append(out, checks.Check{ID: "admin.E127", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists non-date field %q in DateHierarchy.",
						registered.Name, name)})
			}
		}
		displayNames := make(map[string]bool, len(registered.Options.ListDisplay))
		for _, name := range registered.Options.ListDisplay {
			if displayNames[name] {
				out = append(out, checks.Check{ID: "admin.E143", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s repeats %q in ListDisplay.", registered.Name, name)})
			}
			displayNames[name] = true
			if m2mFields[name] {
				if _, ok := registered.Options.DisplayFuncs[name]; !ok {
					out = append(out, checks.Check{ID: "admin.E264", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s lists M2M field %q in ListDisplay without DisplayFuncs.",
							registered.Name, name)})
				}
				continue
			}
			if field, ok := relations[name]; ok && (field.Type == "JSONField" || field.Type == "BinaryField") {
				if _, ok := registered.Options.DisplayFuncs[name]; !ok {
					out = append(out, checks.Check{ID: "admin.E294", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s lists raw %s field %q in ListDisplay without DisplayFuncs.",
							registered.Name, field.Type, name)})
				}
			}
			if fields[name] {
				continue
			}
			if _, ok := registered.Options.DisplayFuncs[name]; ok || registered.computed[name] {
				continue
			}
			out = append(out, checks.Check{ID: "admin.E249", Level: checks.Error,
				Message: fmt.Sprintf("Admin %s lists %q in ListDisplay without a field or DisplayFuncs entry.",
					registered.Name, name)})
		}
		for _, name := range registered.Options.ListDisplayLinks {
			if !displayNames[name] {
				out = append(out, checks.Check{ID: "admin.E133", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists %q in ListDisplayLinks but not in ListDisplay.",
						registered.Name, name)})
			}
			if m2mFields[name] {
				if _, ok := registered.Options.DisplayFuncs[name]; !ok {
					out = append(out, checks.Check{ID: "admin.E265", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s links M2M field %q without DisplayFuncs.",
							registered.Name, name)})
				}
			}
		}
		for _, name := range registered.Options.SortableBy {
			if !displayNames[name] {
				out = append(out, checks.Check{ID: "admin.E134", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists %q in SortableBy but not in ListDisplay.",
						registered.Name, name)})
			}
			mapped := registered.Options.DisplayOrderFields[name]
			effective := name
			if mapped != "" {
				effective = mapped
			}
			if !fields[effective] {
				out = append(out, checks.Check{ID: "admin.E243", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists non-field column %q in SortableBy.",
						registered.Name, name)})
			}
			if _, ok := registered.Options.DisplayFuncs[name]; ok && mapped == "" {
				out = append(out, checks.Check{ID: "admin.E306", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s sorts %q by its raw value despite DisplayFuncs.",
						registered.Name, name)})
			}
			if field, ok := relations[effective]; ok && field.TargetTable != "" {
				out = append(out, checks.Check{ID: "admin.E307", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s sorts relation %q by its raw ID.",
						registered.Name, name)})
			}
			if field, ok := relations[effective]; ok && (field.Type == "JSONField" || field.Type == "BinaryField") {
				out = append(out, checks.Check{ID: "admin.E308", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s sorts unsupported field %q in SortableBy.",
						registered.Name, name)})
			}
			if field, ok := relations[effective]; ok && field.Type == "TextField" {
				out = append(out, checks.Check{ID: "admin.E309", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s sorts TextField %q in SortableBy.",
						registered.Name, name)})
			}
			if field, ok := relations[effective]; ok && (field.Type == "DurationField" || field.Type == "TimeField") {
				out = append(out, checks.Check{ID: "admin.E325", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s sorts %s field %q in SortableBy.",
						registered.Name, field.Type, name)})
			}
			if field, ok := relations[effective]; ok && (field.Type == "FileField" || field.Type == "ImageField") {
				out = append(out, checks.Check{ID: "admin.E326", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s sorts file field %q in SortableBy.",
						registered.Name, name)})
			}
		}
		for _, name := range sortedMapKeys(registered.Options.DisplayLabels) {
			if !displayNames[name] {
				out = append(out, checks.Check{ID: "admin.E234", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s labels %q, which is not in ListDisplay.",
						registered.Name, name)})
			}
			if label := registered.Options.DisplayLabels[name]; label != "" && strings.TrimSpace(label) == "" {
				out = append(out, checks.Check{ID: "admin.E286", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s has a whitespace-only DisplayLabels value for %q.",
						registered.Name, name)})
			}
			if label := registered.Options.DisplayLabels[name]; label == "" {
				out = append(out, checks.Check{ID: "admin.E320", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s has an empty DisplayLabels value for %q.",
						registered.Name, name)})
			}
		}
		for _, name := range sortedMapKeys(registered.Options.DisplayFuncs) {
			if !displayNames[name] {
				out = append(out, checks.Check{ID: "admin.E235", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s customises %q, which is not in ListDisplay.",
						registered.Name, name)})
			}
		}
		for _, name := range registered.Options.ListSelectRelated {
			if displayNames[name] {
				continue
			}
			out = append(out, checks.Check{ID: "admin.E236", Level: checks.Warning,
				Message: fmt.Sprintf("Admin %s selects related field %q, which is not in ListDisplay.",
					registered.Name, name)})
		}
		for _, name := range registered.Options.RadioFields {
			field, ok := relations[name]
			if !ok || len(field.Choices) == 0 {
				out = append(out, checks.Check{ID: "admin.E135", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists %q in RadioFields without choices.",
						registered.Name, name)})
			}
		}
		for _, name := range registered.Options.ListEditable {
			for _, link := range registered.Options.ListDisplayLinks {
				if name == link {
					out = append(out, checks.Check{ID: "admin.E164", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s lists %q in both ListEditable and ListDisplayLinks.",
							registered.Name, name)})
				}
			}
		}
		formFields := make(map[string]bool)
		switch {
		case len(registered.Options.Fieldsets) > 0:
			for _, fieldset := range registered.Options.Fieldsets {
				for _, field := range fieldset.Fields {
					formFields[field.Name] = true
				}
			}
		case len(registered.Options.Fields) > 0:
			for _, name := range registered.Options.Fields {
				formFields[name] = true
			}
		default:
			for _, field := range model.Fields {
				formFields[field.Name] = true
			}
		}
		for target, sources := range registered.Options.PrepopulatedFields {
			if target != "" && !formFields[target] {
				out = append(out, checks.Check{ID: "admin.E217", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s prepopulates field %q outside the form.",
						registered.Name, target)})
			}
			if containsString(registered.Options.ListEditable, target) {
				out = append(out, checks.Check{ID: "admin.E193", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s prepopulates editable-in-list field %q.",
						registered.Name, target)})
			}
			if target == "" {
				out = append(out, checks.Check{ID: "admin.E206", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s has a PrepopulatedFields entry without a target.", registered.Name)})
			}
			if len(sources) == 0 {
				out = append(out, checks.Check{ID: "admin.E205", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s prepopulates %q without sources.", registered.Name, target)})
			}
			seenSources := make(map[string]bool, len(sources))
			for _, source := range sources {
				if field, ok := relations[source]; ok && field.TargetTable != "" {
					out = append(out, checks.Check{ID: "admin.E208", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s prepopulates %q from relation %q.",
							registered.Name, target, source)})
				}
				if field, ok := relations[source]; ok && field.TargetTable == "" && !isPrepopulatedTarget(field.Type) {
					out = append(out, checks.Check{ID: "admin.E289", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s prepopulates %q from non-text field %q.",
							registered.Name, target, source)})
				}
				if seenSources[source] {
					out = append(out, checks.Check{ID: "admin.E198", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s prepopulates %q from repeated source %q.",
							registered.Name, target, source)})
				}
				seenSources[source] = true
				if source == target {
					out = append(out, checks.Check{ID: "admin.E196", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s prepopulates %q from itself.",
							registered.Name, target)})
				}
				if containsString(registered.Options.Exclude, source) {
					out = append(out, checks.Check{ID: "admin.E191", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s prepopulates from excluded field %q.",
							registered.Name, source)})
				}
				if containsString(registered.Options.ReadOnlyFields, source) {
					out = append(out, checks.Check{ID: "admin.E192", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s prepopulates from read-only field %q.",
							registered.Name, source)})
				}
			}
			if field, ok := relations[target]; ok {
				if field.TargetTable != "" || !isPrepopulatedTarget(field.Type) {
					out = append(out, checks.Check{ID: "admin.E173", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s prepopulates non-text field %q.",
							registered.Name, target)})
				}
			}
			if containsString(registered.Options.Exclude, target) {
				out = append(out, checks.Check{ID: "admin.E175", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s prepopulates excluded field %q.",
						registered.Name, target)})
			}
			for _, readonly := range registered.Options.ReadOnlyFields {
				if target == readonly {
					out = append(out, checks.Check{ID: "admin.E165", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s prepopulates read-only field %q.",
							registered.Name, target)})
				}
			}
			if _, ok := relations[target]; !ok {
				out = append(out, checks.Check{ID: "admin.E136", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s prepopulates unknown field %q.", registered.Name, target)})
			}
			for _, source := range sources {
				if _, ok := relations[source]; !ok {
					out = append(out, checks.Check{ID: "admin.E137", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s prepopulates %q from unknown field %q.",
							registered.Name, target, source)})
				}
			}
		}
		actionNames := make(map[string]bool, len(registered.Options.Actions))
		actionLabels := make(map[string]bool, len(registered.Options.Actions))
		for _, action := range registered.Options.Actions {
			if strings.TrimSpace(action.Label) == "" && action.Label != "" {
				out = append(out, checks.Check{ID: "admin.E199", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s action %q has a whitespace-only label.",
						registered.Name, action.Name)})
			}
			if action.Label != "" {
				if actionLabels[action.Label] {
					out = append(out, checks.Check{ID: "admin.E180", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s repeats action label %q.", registered.Name, action.Label)})
				}
				actionLabels[action.Label] = true
			}
			if action.Permission != "" && !validPermissionCodename(action.Permission) {
				out = append(out, checks.Check{ID: "admin.E194", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s action %q has invalid Permission %q.",
						registered.Name, action.Name, action.Permission)})
			}
			if action.Permission != "" &&
				!strings.HasSuffix(action.Permission, "_"+strings.ToLower(model.Name)) {
				out = append(out, checks.Check{ID: "admin.E271", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s action %q has Permission %q for another model.",
						registered.Name, action.Name, action.Permission)})
			}
			if action.Permission != "" && !validPermissionPrefix(action.Permission) {
				out = append(out, checks.Check{ID: "admin.E272", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s action %q has non-standard Permission %q.",
						registered.Name, action.Name, action.Permission)})
			}
			if action.Permission != "" && action.LogAction == "delete" && !strings.HasPrefix(action.Permission, "delete_") {
				out = append(out, checks.Check{ID: "admin.E310", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s delete action %q does not require a delete permission.",
						registered.Name, action.Name)})
			}
			if action.Permission != "" && action.LogAction == "change" && !strings.HasPrefix(action.Permission, "change_") {
				out = append(out, checks.Check{ID: "admin.E311", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s change action %q does not require a change permission.",
						registered.Name, action.Name)})
			}
			if action.Permission != "" && action.LogAction == "add" && !strings.HasPrefix(action.Permission, "add_") {
				out = append(out, checks.Check{ID: "admin.E314", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s add action %q does not require an add permission.",
						registered.Name, action.Name)})
			}
			if action.Permission != "" && action.LogAction != "add" && strings.HasPrefix(action.Permission, "add_") {
				out = append(out, checks.Check{ID: "admin.E315", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s action %q requires an add permission but does not log additions.",
						registered.Name, action.Name)})
			}
			if action.Permission != "" && action.LogAction != "delete" && strings.HasPrefix(action.Permission, "delete_") {
				out = append(out, checks.Check{ID: "admin.E316", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s action %q requires a delete permission but does not log deletions.",
						registered.Name, action.Name)})
			}
			if action.LogMessage != "" && strings.TrimSpace(action.LogMessage) == "" {
				out = append(out, checks.Check{ID: "admin.E203", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s action %q has a whitespace-only LogMessage.",
						registered.Name, action.Name)})
			}
			if action.BatchSize < 0 {
				out = append(out, checks.Check{ID: "admin.E185", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s action %q has a negative BatchSize.",
						registered.Name, action.Name)})
			}
			if action.LogAction == "delete" && !action.RequiresConfirmation {
				out = append(out, checks.Check{ID: "admin.E211", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s delete action %q does not require confirmation.",
						registered.Name, action.Name)})
			}
			if action.LogAction == "delete" && action.Permission == "" {
				out = append(out, checks.Check{ID: "admin.E331", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s delete action %q has no permission.",
						registered.Name, action.Name)})
			}
			if action.LogAction != "" && action.LogAction != "add" && action.LogAction != "change" && action.LogAction != "delete" {
				out = append(out, checks.Check{ID: "admin.E182", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s action %q has invalid LogAction %q.",
						registered.Name, action.Name, action.LogAction)})
			}
			if action.LogAction == "add" {
				out = append(out, checks.Check{ID: "admin.E250", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s action %q logs additions but runs on selected objects.",
						registered.Name, action.Name)})
			}
			if actionNames[action.Name] {
				out = append(out, checks.Check{ID: "admin.E138", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s registers action %q more than once.",
						registered.Name, action.Name)})
			}
			actionNames[action.Name] = true
			if strings.TrimSpace(action.Name) == "" {
				out = append(out, checks.Check{ID: "admin.E145", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s registers an action without a name.", registered.Name)})
			} else if !validActionName(action.Name) {
				out = append(out, checks.Check{ID: "admin.E161", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s action %q is not a valid identifier.", registered.Name, action.Name)})
			}
			if action.Label == "" || action.Run == nil {
				out = append(out, checks.Check{ID: "admin.E139", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s action %q needs a label and a Run function.",
						registered.Name, action.Name)})
			}
		}
		if registered.Options.DateHierarchy != "" && containsString(registered.Options.ListEditable, registered.Options.DateHierarchy) {
			out = append(out, checks.Check{ID: "admin.E233", Level: checks.Warning,
				Message: fmt.Sprintf("Admin %s edits DateHierarchy field %q in the changelist.",
					registered.Name, registered.Options.DateHierarchy)})
		}
		for _, name := range registered.Options.ListEditable {
			if field, ok := relations[name]; ok && field.Unique && !field.PrimaryKey {
				out = append(out, checks.Check{ID: "admin.E232", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s edits unique field %q in the changelist.",
						registered.Name, name)})
			}
			if field, ok := relations[name]; ok && (field.Type == "JSONField" || field.Type == "BinaryField") {
				out = append(out, checks.Check{ID: "admin.E226", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists unsupported field %q in ListEditable.",
						registered.Name, name)})
			}
			if field, ok := relations[name]; ok && field.Type == "TextField" {
				out = append(out, checks.Check{ID: "admin.E218", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s edits TextField %q in the changelist.",
						registered.Name, name)})
			}
			if containsString(registered.Options.ReadOnlyFields, name) {
				out = append(out, checks.Check{ID: "admin.E177", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists read-only field %q in ListEditable.",
						registered.Name, name)})
			}
			if _, ok := registered.Options.DisplayFuncs[name]; ok {
				out = append(out, checks.Check{ID: "admin.E273", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s edits %q in ListEditable, so its DisplayFuncs is ignored.",
						registered.Name, name)})
			}
			if field, ok := relations[name]; ok {
				if field.PrimaryKey || field.Auto || field.AutoNow || field.AutoNowAdd {
					out = append(out, checks.Check{ID: "admin.E166", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s lists non-editable field %q in ListEditable.",
							registered.Name, name)})
				}
				if !field.Editable {
					out = append(out, checks.Check{ID: "admin.E266", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s lists editable=false field %q in ListEditable.",
							registered.Name, name)})
				}
				if field.Type == "FileField" || field.Type == "ImageField" {
					out = append(out, checks.Check{ID: "admin.E267", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s edits file field %q in the changelist.",
							registered.Name, name)})
				}
				if field.Type == "ForeignKey" || field.Type == "OneToOne" || field.Type == "ManyToMany" {
					out = append(out, checks.Check{ID: "admin.E167", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s lists relation %q in ListEditable.",
							registered.Name, name)})
				}
			}
			if !displayNames[name] {
				out = append(out, checks.Check{ID: "admin.E122", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists %q in ListEditable but not in ListDisplay.",
						registered.Name, name)})
			}
			if len(registered.Options.ListDisplay) > 0 && registered.Options.ListDisplay[0] == name {
				out = append(out, checks.Check{ID: "admin.E123", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s cannot use the first ListDisplay column %q in ListEditable.",
						registered.Name, name)})
			}
		}
		fieldsetFields := make(map[string]bool)
		fieldsetNames := make(map[string]bool)
		for _, name := range append(append([]string(nil), registered.Options.FilterHorizontal...), registered.Options.FilterVertical...) {
			if !m2mFields[name] {
				out = append(out, checks.Check{ID: "admin.E168", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s lists non-M2M field %q in a filter widget.",
						registered.Name, name)})
			}
		}
		if len(registered.Options.Fields) > 0 && len(registered.Options.Fieldsets) > 0 {
			out = append(out, checks.Check{ID: "admin.E169", Level: checks.Error,
				Message: fmt.Sprintf("Admin %s cannot specify both Fields and Fieldsets.", registered.Name)})
		}
		if len(registered.Options.Fields) > 0 && len(registered.Options.Exclude) > 0 {
			out = append(out, checks.Check{ID: "admin.E170", Level: checks.Error,
				Message: fmt.Sprintf("Admin %s cannot specify both Fields and Exclude.", registered.Name)})
		}
		for _, fieldset := range registered.Options.Fieldsets {
			if fieldset.Classes != "" && strings.TrimSpace(fieldset.Classes) == "" {
				out = append(out, checks.Check{ID: "admin.E282", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s has a whitespace-only fieldset Classes.", registered.Name)})
			}
			if fieldset.Description != "" && strings.TrimSpace(fieldset.Description) == "" {
				out = append(out, checks.Check{ID: "admin.E283", Level: checks.Warning,
					Message: fmt.Sprintf("Admin %s has a whitespace-only fieldset Description.", registered.Name)})
			}
			if fieldset.Name != "" && strings.TrimSpace(fieldset.Name) == "" {
				out = append(out, checks.Check{ID: "admin.E244", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s has a whitespace-only fieldset name.", registered.Name)})
			}
			if fieldset.Name != "" && fieldsetNames[fieldset.Name] {
				out = append(out, checks.Check{ID: "admin.E160", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s repeats fieldset name %q.", registered.Name, fieldset.Name)})
			}
			fieldsetNames[fieldset.Name] = true
			if len(fieldset.Fields) == 0 {
				out = append(out, checks.Check{ID: "admin.E197", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s has a fieldset with no fields.", registered.Name)})
			}
			for _, field := range fieldset.Fields {
				if field.Classes != "" && strings.TrimSpace(field.Classes) == "" {
					out = append(out, checks.Check{ID: "admin.E284", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s has a whitespace-only field Classes.", registered.Name)})
				}
				if field.Description != "" && strings.TrimSpace(field.Description) == "" {
					out = append(out, checks.Check{ID: "admin.E285", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s has a whitespace-only field Description.", registered.Name)})
				}
				if field.Name != "" && strings.TrimSpace(field.Name) == "" {
					out = append(out, checks.Check{ID: "admin.E245", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s has a whitespace-only fieldset field name.",
							registered.Name)})
				}
				checkFields([]string{field.Name}, "Fieldsets", "admin.E007")
				if containsString(registered.Options.Exclude, field.Name) {
					out = append(out, checks.Check{ID: "admin.E171", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s lists excluded field %q in Fieldsets.",
							registered.Name, field.Name)})
				}
				if containsString(registered.Options.Fields, field.Name) {
					out = append(out, checks.Check{ID: "admin.E172", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s lists field %q in both Fields and Fieldsets.",
							registered.Name, field.Name)})
				}
				if fieldsetFields[field.Name] {
					out = append(out, checks.Check{ID: "admin.E142", Level: checks.Error,
						Message: fmt.Sprintf("Admin %s repeats field %q across fieldsets.", registered.Name, field.Name)})
				}
				fieldsetFields[field.Name] = true
			}
		}
		if len(registered.Options.Fieldsets) > 0 {
			for _, name := range registered.Options.ReadOnlyFields {
				if !fieldsetFields[name] {
					out = append(out, checks.Check{ID: "admin.E279", Level: checks.Warning,
						Message: fmt.Sprintf("Admin %s lists read-only field %q outside Fieldsets.",
							registered.Name, name)})
				}
			}
		}
		inlineKeys := make(map[string]bool)
		var checkInline func(inline Inline)
		checkInline = func(inline Inline) {
			key := inline.Label
			if inline.schema.Table != "" {
				key = inline.schema.Table
			}
			if key != "" && inlineKeys[key] {
				out = append(out, checks.Check{ID: "admin.E144", Level: checks.Error,
					Message: fmt.Sprintf("Admin %s registers inline %q more than once.", registered.Name, key)})
			}
			inlineKeys[key] = true
			if inline.Permission != "" && !validPermissionCodename(inline.Permission) {
				out = append(out, checks.Check{ID: "admin.E195", Level: checks.Error,
					Message: fmt.Sprintf("Inline %s on %s has invalid Permission %q.",
						inline.Label, registered.Name, inline.Permission)})
			}
			if inline.Permission != "" && inline.schema.Name != "" &&
				!strings.HasSuffix(inline.Permission, "_"+strings.ToLower(inline.schema.Name)) {
				out = append(out, checks.Check{ID: "admin.E270", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s has Permission %q for another model.",
						inline.Label, registered.Name, inline.Permission)})
			}
			if inline.Permission != "" &&
				!strings.HasPrefix(inline.Permission, "view_") &&
				!strings.HasPrefix(inline.Permission, "change_") {
				out = append(out, checks.Check{ID: "admin.E312", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s has a non-view/change Permission %q.",
						inline.Label, registered.Name, inline.Permission)})
			}
			if inline.Permission != "" && inline.editable && strings.HasPrefix(inline.Permission, "view_") {
				out = append(out, checks.Check{ID: "admin.E313", Level: checks.Warning,
					Message: fmt.Sprintf("Editable inline %s on %s uses a view permission.",
						inline.Label, registered.Name)})
			}
			if inline.editable && len(inline.fields) == 0 && inline.render == nil && inline.save == nil {
				out = append(out, checks.Check{ID: "admin.E181", Level: checks.Error,
					Message: fmt.Sprintf("Editable inline %s on %s has no fields.", inline.Label, registered.Name)})
			}
			if inline.MaxNum > 0 && inline.Extra > inline.MaxNum {
				out = append(out, checks.Check{ID: "admin.E219", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s renders more extra rows than MaxNum.",
						inline.Label, registered.Name)})
			}
			if inline.Extra < 0 {
				out = append(out, checks.Check{ID: "admin.E140", Level: checks.Error,
					Message: fmt.Sprintf("Inline %s on %s has a negative Extra.", inline.Label, registered.Name)})
			}
			if inline.MinNum < 0 || inline.MaxNum < 0 {
				out = append(out, checks.Check{ID: "admin.E179", Level: checks.Error,
					Message: fmt.Sprintf("Inline %s on %s has a negative MinNum/MaxNum.", inline.Label, registered.Name)})
			}
			if inline.MaxNum > 0 && inline.MinNum > inline.MaxNum {
				out = append(out, checks.Check{ID: "admin.E141", Level: checks.Error,
					Message: fmt.Sprintf("Inline %s on %s has MinNum greater than MaxNum.", inline.Label, registered.Name)})
			}
			if inline.Style != "" && inline.Style != "tabular" && inline.Style != "stacked" {
				out = append(out, checks.Check{ID: "admin.E246", Level: checks.Error,
					Message: fmt.Sprintf("Inline %s on %s has invalid Style %q.",
						inline.Label, registered.Name, inline.Style)})
			}
			if inline.Style != "" && !inline.editable {
				out = append(out, checks.Check{ID: "admin.E298", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s sets Style but is not editable.",
						inline.Label, registered.Name)})
			}
			if inline.ShowChangeLink && inline.schema.Table == "" {
				out = append(out, checks.Check{ID: "admin.E258", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s links to a custom inline without a model.",
						inline.Label, registered.Name)})
			}
			if inline.ShowChangeLink && inline.schema.Table != "" && !adminTables[inline.schema.Table] {
				out = append(out, checks.Check{ID: "admin.E247", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s links to a model without an admin.",
						inline.Label, registered.Name)})
			}
			if inline.CanDelete && !inline.editable {
				out = append(out, checks.Check{ID: "admin.E248", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s enables CanDelete but is not editable.",
						inline.Label, registered.Name)})
			}
			if inline.CanDelete && inline.MaxNum > 0 && inline.MinNum == inline.MaxNum {
				out = append(out, checks.Check{ID: "admin.E277", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s enables CanDelete with a fixed row count.",
						inline.Label, registered.Name)})
			}
			if inline.Extra > 0 && inline.MaxNum > 0 && inline.MinNum == inline.MaxNum {
				out = append(out, checks.Check{ID: "admin.E319", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s renders extra rows despite a fixed row count.",
						inline.Label, registered.Name)})
			}
			if inline.Extra > 0 && !inline.editable {
				out = append(out, checks.Check{ID: "admin.E251", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s renders extra rows but is not editable.",
						inline.Label, registered.Name)})
			}
			if inline.schema.Table == "" && inline.render == nil && inline.save == nil && len(inline.fields) == 0 {
				out = append(out, checks.Check{ID: "admin.E281", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s has no model, render function or fields.",
						inline.Label, registered.Name)})
			}
			if inline.MinNum > 0 && !inline.editable {
				out = append(out, checks.Check{ID: "admin.E255", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s sets MinNum but is not editable.",
						inline.Label, registered.Name)})
			}
			if inline.MaxNum > 0 && !inline.editable {
				out = append(out, checks.Check{ID: "admin.E256", Level: checks.Warning,
					Message: fmt.Sprintf("Inline %s on %s sets MaxNum but is not editable.",
						inline.Label, registered.Name)})
			}
			if inline.Label == "" {
				out = append(out, checks.Check{ID: "admin.E005", Level: checks.Warning,
					Message: fmt.Sprintf("Inline on %s has no label.", registered.Name)})
			} else if strings.TrimSpace(inline.Label) == "" {
				out = append(out, checks.Check{ID: "admin.E200", Level: checks.Error,
					Message: fmt.Sprintf("Inline on %s has a whitespace-only label.", registered.Name)})
			}
			inlineFields := make(map[string]bool, len(inline.schema.Fields))
			for _, field := range inline.schema.Fields {
				inlineFields[field.Name] = true
			}
			seenInlineFields := make(map[string]bool, len(inline.fields))
			for _, name := range inline.fields {
				for _, schemaField := range inline.schema.Fields {
					if schemaField.Name == name && schemaField.TargetTable == registered.Schema.Table {
						out = append(out, checks.Check{ID: "admin.E280", Level: checks.Warning,
							Message: fmt.Sprintf("Inline %s on %s includes its parent foreign key %q.",
								inline.Label, registered.Name, name)})
					}
				}
				if seenInlineFields[name] {
					out = append(out, checks.Check{ID: "admin.E261", Level: checks.Error,
						Message: fmt.Sprintf("Inline %s on %s repeats field %q.",
							inline.Label, registered.Name, name)})
				}
				seenInlineFields[name] = true
				if !inlineFields[name] {
					out = append(out, checks.Check{ID: "admin.E006", Level: checks.Error,
						Message: fmt.Sprintf("Inline %s on %s references unknown field %q.",
							inline.Label, registered.Name, name)})
				}
			}
			for _, nested := range inline.Nested {
				checkInline(nested)
			}
		}
		for _, inline := range registered.Options.Inlines {
			checkInline(inline)
		}
	}
	return out
}

func validActionName(name string) bool {
	for i, r := range name {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return name != ""
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func validPermissionPrefix(codename string) bool {
	for _, prefix := range []string{"add_", "change_", "delete_", "view_"} {
		if strings.HasPrefix(codename, prefix) {
			return true
		}
	}
	return false
}

func isLookupSuffix(name string) bool {
	switch name {
	case "exact", "iexact", "contains", "icontains", "startswith", "istartswith",
		"endswith", "iendswith", "in", "gt", "gte", "lt", "lte", "isnull", "regex", "iregex":
		return true
	}
	return false
}

func isTextFieldType(fieldType string) bool {
	switch fieldType {
	case "CharField", "TextField", "SlugField", "EmailField", "URLField":
		return true
	}
	return false
}

func isPrepopulatedTarget(fieldType string) bool {
	switch fieldType {
	case "CharField", "SlugField", "TextField", "EmailField", "URLField":
		return true
	}
	return false
}

func validPermissionCodename(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r == '_' || r == '.' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

func schemaFieldExists(schema orm.SchemaModel, name string) bool {
	for _, field := range schema.Fields {
		if field.Name == name {
			return true
		}
	}
	return false
}

func schemaField(schema orm.SchemaModel, name string) (orm.SchemaField, bool) {
	for _, field := range schema.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return orm.SchemaField{}, false
}

// searchField is schemaField extended with many-to-many relations, which a
// search path can go through.
func searchField(schema orm.SchemaModel, name string) (orm.SchemaField, bool) {
	for _, relation := range schema.ManyToMany {
		if relation.Name == name {
			return orm.SchemaField{Name: name, Type: "ManyToMany", TargetTable: relation.TargetTable}, true
		}
	}
	return schemaField(schema, name)
}

func searchPathExists(models map[string]orm.SchemaModel, schema orm.SchemaModel, path string) bool {
	current := schema
	parts := strings.Split(path, "__")
	for i, part := range parts {
		field, ok := searchField(current, part)
		if !ok {
			return false
		}
		if i == len(parts)-1 {
			return true
		}
		if field.TargetTable == "" {
			return false
		}
		next, ok := models[field.TargetTable]
		if !ok {
			return false
		}
		current = next
	}
	return true
}

func deepSearchPathExists(models map[string]orm.SchemaModel, schema orm.SchemaModel, token string) bool {
	parts := strings.Split(token, "__")
	if len(parts) < 2 {
		return true
	}
	first, ok := searchField(schema, parts[0])
	if !ok || first.TargetTable == "" {
		return false
	}
	target, ok := models[first.TargetTable]
	if !ok {
		return false
	}
	return searchPathExists(models, target, strings.Join(parts[1:], "__"))
}

func searchPathEndsInRelation(models map[string]orm.SchemaModel, schema orm.SchemaModel, token string) bool {
	parts := strings.Split(token, "__")
	current := schema
	for i, part := range parts {
		field, ok := searchField(current, part)
		if !ok {
			return false
		}
		if i == len(parts)-1 {
			return field.TargetTable != ""
		}
		if field.TargetTable == "" {
			return false
		}
		next, ok := models[field.TargetTable]
		if !ok {
			return false
		}
		current = next
	}
	return false
}

func searchPathFinalField(models map[string]orm.SchemaModel, schema orm.SchemaModel, token string) (orm.SchemaField, bool) {
	parts := strings.Split(token, "__")
	current := schema
	for i, part := range parts {
		field, ok := searchField(current, part)
		if !ok {
			return orm.SchemaField{}, false
		}
		if i == len(parts)-1 {
			return field, true
		}
		if field.TargetTable == "" {
			return orm.SchemaField{}, false
		}
		next, ok := models[field.TargetTable]
		if !ok {
			return orm.SchemaField{}, false
		}
		current = next
	}
	return orm.SchemaField{}, false
}

func sortedMapKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
