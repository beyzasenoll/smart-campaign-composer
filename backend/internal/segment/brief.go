package segment

import (
	"strings"
	"unicode"
)

// CleanBrief removes characters that nobody can see. They could split a city name, or hide text from the
// marketer that the model would read. An emoji made of several others falls apart into these.
func CleanBrief(brief string) string {
	return strings.Map(func(r rune) rune {
		invisible := unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
		if invisible || unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, brief)
}
