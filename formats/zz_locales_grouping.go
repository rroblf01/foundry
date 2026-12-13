package formats

// Indian-style locales group the last three digits and then every two digits
// (for example 1,23,45,678). CLDR records this in the decimal pattern; the
// curated entries set the secondary group size explicitly.
func init() {
	for _, locale := range []string{
		"hi", "bn", "mr", "gu", "ta", "te", "ml", "pa",
		"as", "or", "sa", "kok", "ne",
	} {
		format, ok := locales[locale]
		if !ok {
			continue
		}
		format.NumberGroupingSecondary = 2
		locales[locale] = format
	}
}
