package i18n

import (
	"fmt"
	"strconv"
	"strings"
)

// pluralCategoryOrder is the canonical CLDR ordering used for gettext plural
// forms. Only categories present for a locale are exposed.
var pluralCategoryOrder = []string{"zero", "one", "two", "few", "many", "other"}

type pluralRange struct {
	low  int
	high int
}

type pluralRelation struct {
	operand string
	mod     int
	negate  bool
	ranges  []pluralRange
}

type pluralCondition []pluralRelation

type pluralRuleSet struct {
	order []string
	rules map[string][]pluralCondition
}

var pluralPrograms = buildPluralPrograms()

// pluralProbes cover the integer values used to decide whether a CLDR
// category can occur for integer counts. Decimal-only categories such as the
// Czech "many" (v != 0) are excluded from the gettext plural order.
var pluralProbes = func() []int {
	probes := make([]int, 0, 230)
	for n := 0; n <= 200; n++ {
		probes = append(probes, n)
	}
	probes = append(probes, 1000, 1001, 10000, 10001, 100000, 100001,
		1000000, 1000001, 2000000, 3000000)
	return probes
}()

func buildPluralPrograms() map[string]*pluralRuleSet {
	programs := make(map[string]*pluralRuleSet, len(cldrPluralRules))
	for locale, categories := range cldrPluralRules {
		set := &pluralRuleSet{rules: make(map[string][]pluralCondition, len(categories))}
		for _, category := range pluralCategoryOrder {
			expression, ok := categories[category]
			if !ok {
				continue
			}
			expression = strings.Join(strings.Fields(expression), " ")
			var conditions []pluralCondition
			if expression == "" {
				conditions = []pluralCondition{{}}
			} else {
				parsed, err := parsePluralExpression(expression)
				if err != nil {
					panic(fmt.Sprintf("i18n: invalid CLDR plural rule %s/%s: %v", locale, category, err))
				}
				conditions = parsed
			}
			if !pluralCategoryReachable(conditions) {
				continue
			}
			set.order = append(set.order, category)
			set.rules[category] = conditions
		}
		programs[locale] = set
	}
	return programs
}

func pluralCategoryReachable(conditions []pluralCondition) bool {
	for _, n := range pluralProbes {
		for _, condition := range conditions {
			if condition.matches(n) {
				return true
			}
		}
	}
	return false
}

func parsePluralExpression(expression string) ([]pluralCondition, error) {
	var conditions []pluralCondition
	for _, alternative := range strings.Split(expression, " or ") {
		var condition pluralCondition
		for _, part := range strings.Split(alternative, " and ") {
			relation, err := parsePluralRelation(strings.TrimSpace(part))
			if err != nil {
				return nil, err
			}
			condition = append(condition, relation)
		}
		conditions = append(conditions, condition)
	}
	return conditions, nil
}

func parsePluralRelation(part string) (pluralRelation, error) {
	fields := strings.Fields(part)
	relation := pluralRelation{}
	var operator, rangeText string
	switch {
	case len(fields) == 3:
		relation.operand = fields[0]
		operator = fields[1]
		rangeText = fields[2]
	case len(fields) == 5 && fields[1] == "%":
		relation.operand = fields[0]
		mod, err := strconv.Atoi(fields[2])
		if err != nil {
			return relation, fmt.Errorf("invalid modulus in %q", part)
		}
		relation.mod = mod
		operator = fields[3]
		rangeText = fields[4]
	default:
		return relation, fmt.Errorf("unsupported relation %q", part)
	}
	if operator != "=" && operator != "!=" {
		return relation, fmt.Errorf("unsupported operator %q", operator)
	}
	relation.negate = operator == "!="
	for _, item := range strings.Split(rangeText, ",") {
		low, high, err := parsePluralRange(item)
		if err != nil {
			return relation, err
		}
		relation.ranges = append(relation.ranges, pluralRange{low: low, high: high})
	}
	if len(relation.ranges) == 0 {
		return relation, fmt.Errorf("empty range in %q", part)
	}
	return relation, nil
}

func parsePluralRange(item string) (int, int, error) {
	if bounds := strings.Split(item, ".."); len(bounds) == 2 {
		low, err := strconv.Atoi(bounds[0])
		if err != nil {
			return 0, 0, fmt.Errorf("invalid range %q", item)
		}
		high, err := strconv.Atoi(bounds[1])
		if err != nil {
			return 0, 0, fmt.Errorf("invalid range %q", item)
		}
		return low, high, nil
	}
	value, err := strconv.Atoi(item)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid value %q", item)
	}
	return value, value, nil
}

func pluralOperandValue(operand string, n int) int {
	switch operand {
	case "n", "i":
		return n
	case "v", "w", "f", "t", "e", "c":
		// PluralCategory handles integer counts, so all decimal operands are
		// zero and the exponent/compact operands are absent.
		return 0
	default:
		return 0
	}
}

func (relation pluralRelation) matches(n int) bool {
	value := pluralOperandValue(relation.operand, n)
	if relation.mod > 0 {
		value %= relation.mod
	}
	for _, candidate := range relation.ranges {
		if value >= candidate.low && value <= candidate.high {
			return !relation.negate
		}
	}
	return relation.negate
}

func (condition pluralCondition) matches(n int) bool {
	for _, relation := range condition {
		if !relation.matches(n) {
			return false
		}
	}
	return true
}

func pluralRulesFor(locale string) *pluralRuleSet {
	key := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
	if set, ok := pluralPrograms[key]; ok {
		return set
	}
	if index := strings.IndexByte(key, '-'); index > 0 {
		if set, ok := pluralPrograms[key[:index]]; ok {
			return set
		}
	}
	return nil
}

// PluralCategory returns the CLDR plural category for an integer count in a
// locale. The rules are generated from CLDR supplemental/plurals.json.
// Unknown locales use the one/other rule.
func PluralCategory(locale string, n int) string {
	if n < 0 {
		n = -n
	}
	set := pluralRulesFor(locale)
	if set == nil {
		if n == 1 {
			return "one"
		}
		return "other"
	}
	for _, category := range set.order {
		for _, condition := range set.rules[category] {
			if condition.matches(n) {
				return category
			}
		}
	}
	return "other"
}

// PluralCategories returns the gettext plural-form order for locale. The order
// follows the CLDR categories present for the locale.
func PluralCategories(locale string) []string {
	if set := pluralRulesFor(locale); set != nil {
		return append([]string(nil), set.order...)
	}
	return []string{"one", "other"}
}

func pluralIndex(locale string, n int) int {
	category := PluralCategory(locale, n)
	for index, candidate := range PluralCategories(locale) {
		if candidate == category {
			return index
		}
	}
	return 0
}
