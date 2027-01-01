package segment

import (
	"fmt"
	"regexp"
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

// What can follow the name of a city in Turkish, in folded letters: "Bursada", "Bursadakiler", "Bursaya",
// "Bursanin", "Bursali", "Bursalilardan".
const (
	caseEnding    = `(?:n?[dt][ae]n?|[yn]?[aeiu]|n?[iu]n|y?l[ae])`
	turkishEnding = `(?:(?:[dt][ae]ki|l[iu])(?:l[ae]r)?` + caseEnding + `?|` + caseEnding + `)`
)

// namesCity reports whether a text contains the city as a word of its own, or with a Turkish ending.
func namesCity(text, city string) bool {
	words := strings.FieldsFunc(Fold(text), func(r rune) bool { return !unicode.IsLetter(r) })
	pattern := regexp.MustCompile(`(?:^| )` + regexp.QuoteMeta(Fold(city)) + turkishEnding + `?(?: |$)`)
	return pattern.MatchString(strings.Join(words, " "))
}

// checkCities refuses an audience that ignores a city in the brief. Only the model can tell that a city
// isn't about the audience, as in "Tell everyone about our new shop in Istanbul". It has to say so, and the
// marketer sees it.
func checkCities(brief string, answer Answer, cities []string) error {
	if answer.Type != AnswerRule && answer.Type != AnswerEveryone {
		return nil
	}
	for _, city := range cities {
		named, listed := namesCity(brief, city), slices.Contains(answer.OtherCities, city)
		switch {
		case named && !listed && !answer.Rule.uses(city):
			return fmt.Errorf("the brief names the city %q, but it is neither in a condition nor in other_cities", city)
		case listed && !named:
			return fmt.Errorf("other_cities lists %q, which isn't in the brief", city)
		}
	}
	return nil
}
