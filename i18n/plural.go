package i18n

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// pluralCategoryOrder is the canonical CLDR ordering used for gettext plural
// forms. Only categories present for a locale are exposed.
var pluralCategoryOrder = []string{"zero", "one", "two", "few", "many", "other"}

type pluralRange struct {
	low  float64
	high float64
}

type pluralRelation struct {
	operand string
	mod     int
	negate  bool
	ranges  []pluralRange
}

type pluralCondition []pluralRelation

type pluralRuleSet struct {
	order    []string
	allOrder []string
	rules    map[string][]pluralCondition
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
			set.allOrder = append(set.allOrder, category)
			set.rules[category] = conditions
			if pluralCategoryReachable(conditions) {
				set.order = append(set.order, category)
			}
		}
		programs[locale] = set
	}
	return programs
}

func pluralCategoryReachable(conditions []pluralCondition) bool {
	for _, n := range pluralProbes {
		operands := integerOperands(n)
		for _, condition := range conditions {
			if condition.matches(operands) {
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

func parsePluralRange(item string) (float64, float64, error) {
	if bounds := strings.Split(item, ".."); len(bounds) == 2 {
		low, err := strconv.ParseFloat(bounds[0], 64)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid range %q", item)
		}
		high, err := strconv.ParseFloat(bounds[1], 64)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid range %q", item)
		}
		return low, high, nil
	}
	value, err := strconv.ParseFloat(item, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid value %q", item)
	}
	return value, value, nil
}

type pluralOperands struct {
	n float64
	i float64
	v float64
	w float64
	f float64
	t float64
	e float64
	c float64
}

func integerOperands(n int) pluralOperands {
	value := float64(n)
	return pluralOperands{n: value, i: value}
}

func pluralOperandValue(operand string, operands pluralOperands) float64 {
	switch operand {
	case "n":
		return operands.n
	case "i":
		return operands.i
	case "v":
		return operands.v
	case "w":
		return operands.w
	case "f":
		return operands.f
	case "t":
		return operands.t
	case "e":
		return operands.e
	case "c":
		return operands.c
	default:
		return 0
	}
}

func (relation pluralRelation) matches(operands pluralOperands) bool {
	value := pluralOperandValue(relation.operand, operands)
	if relation.mod > 0 {
		value = math.Mod(value, float64(relation.mod))
	}
	// CLDR range lists (for example 0..1) enumerate integer values; a
	// fractional n such as 0.5 is not inside 0..1.
	integral := math.Trunc(value) == value
	for _, candidate := range relation.ranges {
		if integral && value >= candidate.low && value <= candidate.high {
			return !relation.negate
		}
	}
	return relation.negate
}

func (condition pluralCondition) matches(operands pluralOperands) bool {
	for _, relation := range condition {
		if !relation.matches(operands) {
			return false
		}
	}
	return true
}

// PluralCategoryDecimal returns the CLDR plural category for a decimal string,
// preserving visible fraction digits (for example "1" and "1.0" differ).
func PluralCategoryDecimal(locale, value string) (string, error) {
	operands, err := decimalOperands(value)
	if err != nil {
		return "", err
	}
	set := pluralRulesFor(locale)
	if set == nil {
		if operands.n == 1 && operands.v == 0 {
			return "one", nil
		}
		return "other", nil
	}
	for _, category := range set.allOrder {
		for _, condition := range set.rules[category] {
			if condition.matches(operands) {
				return category, nil
			}
		}
	}
	return "other", nil
}

func decimalOperands(value string) (pluralOperands, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return pluralOperands{}, fmt.Errorf("plural: empty decimal")
	}
	text = strings.TrimPrefix(text, "+")
	text = strings.TrimPrefix(text, "-")
	if strings.ContainsAny(text, "eEcC") {
		number, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return pluralOperands{}, err
		}
		return integerOperands(int(math.Abs(number))), nil
	}
	parts := strings.SplitN(text, ".", 2)
	integerText := parts[0]
	if integerText == "" {
		integerText = "0"
	}
	fractionText := ""
	if len(parts) == 2 {
		fractionText = parts[1]
	}
	integer, err := strconv.ParseFloat(integerText, 64)
	if err != nil {
		return pluralOperands{}, err
	}
	fraction := 0.0
	if fractionText != "" {
		fraction, err = strconv.ParseFloat("0."+fractionText, 64)
		if err != nil {
			return pluralOperands{}, err
		}
	}
	n := integer + fraction
	visible := float64(len(fractionText))
	trimmed := strings.TrimRight(fractionText, "0")
	withoutTrailing := float64(len(trimmed))
	fractionValue := 0.0
	if fractionText != "" {
		fractionValue, err = strconv.ParseFloat(fractionText, 64)
		if err != nil {
			// Very long fractions can overflow ParseFloat; keep the visible
			// digits as a normalized float instead.
			fractionValue, _ = strconv.ParseFloat("0."+fractionText, 64)
			fractionValue *= math.Pow10(len(fractionText))
		}
	}
	trimmedValue := 0.0
	if trimmed != "" {
		trimmedValue, _ = strconv.ParseFloat(trimmed, 64)
	}
	return pluralOperands{
		n: n, i: integer, v: visible, w: withoutTrailing, f: fractionValue, t: trimmedValue,
	}, nil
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
	operands := integerOperands(n)
	for _, category := range set.order {
		for _, condition := range set.rules[category] {
			if condition.matches(operands) {
				return category
			}
		}
	}
	return "other"
}

// PluralCategoryFloat returns the CLDR category for a float using its shortest
// decimal representation. Use PluralCategoryDecimal to preserve trailing zeros.
func PluralCategoryFloat(locale string, value float64) string {
	category, err := PluralCategoryDecimal(locale, strconv.FormatFloat(math.Abs(value), 'f', -1, 64))
	if err != nil {
		return "other"
	}
	return category
}

// PluralCategories returns the gettext plural-form order for locale. The order
// follows the CLDR categories present for the locale.
func PluralCategories(locale string) []string {
	if set := pluralRulesFor(locale); set != nil {
		return append([]string(nil), set.order...)
	}
	return []string{"one", "other"}
}

// PluralCategoriesFloat returns every CLDR category for the locale, including
// categories that only occur with decimal operands.
func PluralCategoriesFloat(locale string) []string {
	if set := pluralRulesFor(locale); set != nil {
		return append([]string(nil), set.allOrder...)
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
