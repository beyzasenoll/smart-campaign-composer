package content

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// What a text can have at most, in characters.
const (
	maxSMS     = 160
	maxSubject = 80
	maxBody    = 5000
)

// ProblemKind says what is wrong with a text. The page has the words for it.
type ProblemKind string

// Everything that can be wrong with a text.
const (
	Empty           ProblemKind = "empty"
	LineBreak       ProblemKind = "line_break"
	UnknownVariable ProblemKind = "unknown_variable"
	TooLong         ProblemKind = "too_long"
)

// Problem is a reason why a draft isn't ready.
type Problem struct {
	Part    Part        `json:"part"`
	Kind    ProblemKind `json:"kind"`
	Found   string      `json:"found,omitzero"`   // for UnknownVariable
	Limit   int         `json:"limit,omitzero"`   // for TooLong
	Longest int         `json:"longest,omitzero"` // for TooLong: the most characters anyone would get
	People  int         `json:"people,omitzero"`  // for TooLong: how many recipients it affects, except for the body
}

// String says it in words that help a model to correct it.
func (p Problem) String() string {
	switch p.Kind {
	case Empty:
		return fmt.Sprintf("%s is empty", p.Part)
	case LineBreak:
		return fmt.Sprintf("%s has a line break", p.Part)
	case UnknownVariable:
		return fmt.Sprintf("%s contains %q, but braces are only allowed for %s and %s", p.Part, p.Found, firstName, city)
	case TooLong:
		return fmt.Sprintf("%s has up to %d characters with the variables filled in, but only %d are allowed", p.Part, p.Longest, p.Limit)
	}
	return fmt.Sprintf("%s: %s", p.Part, p.Kind)
}

// Split says that phone networks would send the SMS in several parts.
type Split struct {
	People int `json:"people"`
	Parts  int `json:"parts"` // the most that anyone would get
}

// Check is the result of checking a draft. The draft is ready if there are no problems.
type Check struct {
	Problems []Problem
	Split    *Split // nil if nobody gets several parts
}

// CheckDraft looks for everything that is wrong with a draft for these recipients. It never changes a text.
func CheckDraft(d Draft, recipients []segment.Group) Check {
	sms := Problem{Part: SMS, Kind: TooLong, Limit: maxSMS}
	subject := Problem{Part: Subject, Kind: TooLong, Limit: maxSubject}
	var split Split
	for _, group := range recipients {
		text := d.For(group)
		sms.measure(text.SMS, group.BySMS)
		subject.measure(text.Subject, group.ByEmail)
		if parts := smsParts(text.SMS); parts > 1 && group.BySMS > 0 {
			split.People += group.BySMS
			split.Parts = max(split.Parts, parts)
		}
	}
	// Everyone gets nearly the same body, so its limit is for the text with variables.
	body := Problem{Part: Body, Kind: TooLong, Limit: maxBody}
	if length := utf8.RuneCountInString(d.Body); length > maxBody {
		body.Longest = length
	}

	var c Check
	for _, part := range []struct {
		text    string
		tooLong Problem
	}{{d.SMS, sms}, {d.Subject, subject}, {d.Body, body}} {
		c.Problems = append(c.Problems, checkText(part.tooLong.Part, part.text)...)
		if part.tooLong.Longest > 0 {
			c.Problems = append(c.Problems, part.tooLong)
		}
	}
	if split.People > 0 {
		c.Split = &split
	}
	return c
}

// measure adds the people who would get this text, if it is too long.
func (p *Problem) measure(text string, people int) {
	if length := utf8.RuneCountInString(text); length > p.Limit && people > 0 {
		p.Longest = max(p.Longest, length)
		p.People += people
	}
}

var (
	variables = regexp.MustCompile(regexp.QuoteMeta(firstName) + "|" + regexp.QuoteMeta(city))

	// Something that was meant as a variable, or else a single brace.
	braces = regexp.MustCompile(`\{+[^{}\n]{0,40}\}+|[{}]`)
)

// checkText finds what is wrong with a text for every recipient.
func checkText(part Part, text string) []Problem {
	if strings.TrimSpace(segment.CleanBrief(text)) == "" {
		return []Problem{{Part: part, Kind: Empty}}
	}
	var problems []Problem
	if part == Subject && strings.ContainsAny(text, "\n\r\v\f\u0085\u2028\u2029") {
		problems = append(problems, Problem{Part: part, Kind: LineBreak})
	}
	var found []string
	for _, rest := range variables.Split(text, -1) {
		for _, f := range braces.FindAllString(rest, -1) {
			if !slices.Contains(found, f) {
				found = append(found, f)
				problems = append(problems, Problem{Part: part, Kind: UnknownVariable, Found: f})
			}
		}
	}
	return problems
}
