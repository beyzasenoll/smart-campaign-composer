package llm

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// word is a word, a number or a symbol of a brief.
type word struct {
	text       string // as the phrases expect it: lower case, without accents
	start, end int    // its place in the brief
}

// Most punctuation ends a phrase, like a full stop.
const punctuation = `.!?;:()[]"“”„«»'‘’-–—`

func splitWords(brief string) []word {
	var words []word
	for start := 0; start < len(brief); {
		r, size := utf8.DecodeRuneInString(brief[start:])
		end := start + size
		switch {
		case unicode.IsSpace(r):
		case isWordRune(r):
			end = start + wordLength(brief[start:])
			words = append(words, word{segment.Fold(brief[start:end]), start, end})
		case strings.ContainsRune(punctuation, r):
			words = append(words, word{".", start, end})
		default:
			words = append(words, word{string(r), start, end})
		}
		start = end
	}
	return words
}

// wordLength also covers signs inside a word, such as "didn't", "left-handed" and "1,499.90".
func wordLength(text string) int {
	length := 0
	var previous rune
	for length < len(text) {
		r, size := utf8.DecodeRuneInString(text[length:])
		next, _ := utf8.DecodeRuneInString(text[length+size:])
		inside := strings.ContainsRune("'’-", r) && isWordRune(previous) && isWordRune(next) ||
			strings.ContainsRune(".,", r) && unicode.IsDigit(previous) && unicode.IsDigit(next)
		if !isWordRune(r) && !inside {
			break
		}
		length += size
		previous = r
	}
	return length
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}
