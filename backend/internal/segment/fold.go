package segment

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

var plainLetters = strings.NewReplacer("ı", "i", "ş", "s", "ğ", "g", "ü", "u", "ö", "o", "ç", "c", "’", "'")

// Fold makes different spellings the same, such as "İSTANBUL", "İstanbul" and "istanbul".
func Fold(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) { // an accent that is stored separately from its letter
			return -1
		}
		return unicode.ToLower(r)
	}, text)
	return plainLetters.Replace(text)
}

// checkCities refuses an audience that ignores a city in the brief. It can't tell what the city means, so
// it also refuses "everyone" for "Tell everyone about our new shop in Istanbul".
func checkCities(brief string, answer Answer, cities []string) error {
	if answer.Type != AnswerRule && answer.Type != AnswerEveryone {
		return nil
	}
	words := " " + strings.Join(strings.FieldsFunc(Fold(brief), func(r rune) bool { return !unicode.IsLetter(r) }), " ")
	for _, city := range cities {
		named := strings.Contains(words, " "+Fold(city)) // also with an ending, as in "Istanbulda"
		used := slices.ContainsFunc(answer.Rule.conditions, func(c condition) bool { return slices.Contains(c.cities, city) })
		if named && !used {
			return fmt.Errorf("the brief names the city %q, but the audience ignores it", city)
		}
	}
	return nil
}
