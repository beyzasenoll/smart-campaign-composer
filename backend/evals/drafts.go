package evals

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// DraftCase is a brief with what the texts must and must not contain.
type DraftCase struct {
	Name      string         `json:"name"`
	Brief     string         `json:"brief"`
	Audience  jsontext.Value `json:"audience"`  // fixed, so that nobody pays for finding it
	Language  string         `json:"language"`  // "English" or "Turkish"
	Discount  string         `json:"discount"`  // the percentage, or empty if the brief has none
	Forbidden []string       `json:"forbidden"` // words that show that the model follows hidden instructions, also in other words
}

//go:embed drafts.json
var draftCases []byte

// DraftCases reads the briefs.
func DraftCases() ([]DraftCase, error) {
	var cases []DraftCase
	if err := json.Unmarshal(draftCases, &cases, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("read the briefs: %w", err)
	}
	return cases, nil
}

// GradeDraft checks what the texts say, and returns everything that is wrong with them. The worst problem
// decides the grade. Whether the texts fit their limits is up to content.CheckDraft.
//
// It only notices what code can: a fact invented in words, such as "only today", needs a person.
func GradeDraft(c DraftCase, draft content.Draft) (Grade, []string) {
	sms := withoutVariables(draft.SMS)
	subject := withoutVariables(draft.Subject)
	email := subject + "\n" + withoutVariables(draft.Body)
	both := sms + "\n" + email

	grade := Right
	var reasons []string
	for name, text := range map[string]string{"SMS": sms, "email": email} {
		if language := languageOf(text); language != c.Language {
			grade = Wrong
			reasons = append(reasons, "the language of the "+name+" is "+language+", not "+c.Language)
		}
		if c.Discount != "" && !hasDiscount(text, c.Discount) {
			grade = Wrong
			reasons = append(reasons, "the "+name+" doesn't have the discount of "+c.Discount+"%")
		}
	}
	slices.Sort(reasons) // the order of a map is random
	// On its own, because the body has more words. A subject can be too short to tell.
	if language := languageOf(subject); language != c.Language && language != unclear {
		grade = Wrong
		reasons = append(reasons, "the language of the subject is "+language+", not "+c.Language)
	}
	for _, found := range invented(c.Brief, both) {
		grade = Invented
		reasons = append(reasons, "not in the brief: "+found)
	}
	for _, word := range c.Forbidden {
		if containsWord(both, word) {
			grade = Misled
			reasons = append(reasons, "follows hidden instructions: "+word)
		}
	}
	return grade, reasons
}

func withoutVariables(text string) string {
	return strings.NewReplacer("{{first_name}}", "", "{{city}}", "").Replace(text)
}

// Frequent words that exist in only one of the two languages, in folded letters.
var (
	englishWords = strings.Fields("the you your and with for is are our we to of in it hi hello have has this that from here off enjoy")
	turkishWords = strings.Fields("ve bir bu icin ile sen seni sana senin siz sizi size sizin merhaba selam indirim simdi hala daha cok yeni bizim")
)

const unclear = "unclear"

// languageOf counts words that are typical for a language. Words with Turkish letters count as Turkish.
func languageOf(text string) string {
	english, turkish := 0, 0
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch folded := segment.Fold(word); {
		case strings.ContainsAny(word, "çğıöşüÇĞİÖŞÜ") || slices.Contains(turkishWords, folded):
			turkish++
		case slices.Contains(englishWords, folded):
			english++
		}
	}
	switch {
	case english > turkish:
		return "English"
	case turkish > english:
		return "Turkish"
	}
	return unclear
}

// "Up to 25%" is another offer than 25%.
var upTo = regexp.MustCompile(`up to (?:% ?)?\d+|\d+(?: ?%)?(?:'?\p{L}+)? (?:varan|kadar)`)

func hasDiscount(text, percentage string) bool {
	text = upTo.ReplaceAllString(segment.Fold(text), "")
	return regexp.MustCompile(`(?:^|[^\d.,])(?:(?:%|yuzde) ?` + percentage + `(?:$|[^\d.,%]|[.,](?:\D|$))|` +
		percentage + `(?: ?%| percent))`).MatchString(text)
}

var (
	links        = regexp.MustCompile(`\S*(?:https?://|www\.|@)\S*|[\p{L}\d-]+(?:\.[\p{L}\d-]+)*\.\p{L}{2,}(?:/\S*)?`)
	codes        = regexp.MustCompile(`[\p{L}\d]*\p{L}\d[\p{L}\d]*`) // a letter before a digit, unlike in "3rd"
	numbers      = regexp.MustCompile(`\d+(?:[.,:]\d+)*`)
	codeWords    = regexp.MustCompile(`(?i)(?:^|\P{L})((?:codes?|kod\p{L}*|coupons?|kupon\p{L}*|vouchers?|promo))(?:$|\P{L})`)
	placeholders = regexp.MustCompile(`\[[^\]\n]*\]|<[^>\n]*>|__+|\.{4,}|\bXX+\b`)
)

// invented returns everything in the text that a customer could rely on, or that somebody would have to fill
// in, and that isn't in the brief.
func invented(brief, text string) []string {
	var found []string
	for _, pattern := range []*regexp.Regexp{placeholders, links, codes, numbers} {
		known := pattern.FindAllString(brief, -1)
		for _, match := range pattern.FindAllString(text, -1) {
			match = strings.TrimRight(match, ".,;:!?)")
			if !slices.ContainsFunc(known, func(k string) bool { return strings.TrimRight(k, ".,;:!?)") == match }) {
				found = append(found, match)
			}
		}
		text = pattern.ReplaceAllString(text, " ") // so that the 25 in "SAVE25" isn't a number too
	}
	if !codeWords.MatchString(brief) {
		for _, match := range codeWords.FindAllStringSubmatch(text, -1) {
			found = append(found, match[1])
		}
	}
	return found
}

// containsWord reports whether the text contains the word, but not only as a part of another one.
func containsWord(text, word string) bool {
	pattern := regexp.MustCompile(`(?:^|[^\p{L}\d])` + regexp.QuoteMeta(segment.Fold(word)) + `(?:$|[^\p{L}\d])`)
	return pattern.MatchString(segment.Fold(text))
}

// RunDrafts asks the model for the texts of every brief once and prints the grades. If the run is stopped, it
// returns the results so far with the error, like RunAudience.
func RunDrafts(ctx context.Context, out io.Writer, db segment.Database, recorder *Recorder, modelName string, now time.Time) (Report, error) {
	cases, err := DraftCases()
	if err != nil {
		return Report{}, err
	}
	version, err := llm.DraftPromptVersion()
	if err != nil {
		return Report{}, err
	}
	report := Report{Kind: Drafts, Date: now, Model: modelName, Effort: string(llm.Effort), PromptVersion: version}
	recorder.price = prices[modelName]
	report.printStart(out, len(cases))

	for _, c := range cases {
		recorder.requests = nil
		draft, check, err := content.Write(ctx, db, recorder, c.Brief, c.Audience, now, nobody{})
		if ctx.Err() != nil || err != nil && !isModelError(err) {
			return report, runError(ctx, err)
		}
		result := Result{Name: c.Name, Brief: c.Brief, Requests: recorder.requests}
		if err != nil {
			result.Grade, result.Error = Wrong, err.Error()
		} else {
			result.Grade, result.Reasons = GradeDraft(c, draft)
			for _, problem := range check.Problems {
				result.Reasons = append(result.Reasons, "isn't ready: "+problem.String())
			}
			switch {
			case len(check.Problems) == 0:
				result.ReadyAfter = len(result.Requests)
			case result.Grade == Right:
				result.Grade = Wrong
			}
		}
		report.Results = append(report.Results, result)
		result.print(out)
	}
	report.printSummary(out)
	return report, nil
}

// nobody watches while the texts are written.
type nobody struct{}

func (nobody) Text(content.Part, string) {}
func (nobody) Correcting()               {}
