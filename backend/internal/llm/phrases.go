package llm

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

type rule struct {
	Conditions []condition `json:"conditions"`
}

type condition struct {
	Field    string         `json:"field"`
	Operator string         `json:"operator"`
	Cities   []string       `json:"cities,omitzero"`
	Days     int            `json:"days,omitzero"`
	Amount   jsontext.Value `json:"amount,omitzero"`

	place int // the first word of its phrase in the brief, not part of the answer
}

// The conditions of a rule are sorted in this order, so the same audience gives the same answer.
var fieldOrder = []string{"city", "signup", "last_cart_add", "last_purchase", "total_spent"}

// Words that say nothing about the audience wherever they are. Keep this list short: every word here is
// ignored. "But", "who", "or" and "not" must never be here. "Everyone but those in Istanbul" would
// otherwise select exactly the wrong people. For the same reason, "but" belongs to a phrase only where it
// can't mean "except": between a filled cart and "didn't buy", and in "but not in Istanbul".
var fillers = []string{
	".", ",", "and", "to", "for", "please", "remind", "tell", "notify", "contact", "invite", "message", "send", "offer", "give",
	"ve", "hatirlat", "gonder",
}

// Parts of the phrases below. All of them see folded words with one space in between.
const (
	who  = `(?:who |that )?`
	have = `(?:have |has )?`
	but  = `(?:, )?(?:but |and )?` // only inside a phrase, never at its start

	period     = `(?:in|within|over|during) the (?:last|past) (\d+) (days?|weeks?)`
	bought     = `(?:bought|purchased|ordered|made a purchase|placed an order)`
	buy        = `(?:buy|purchase|order|make a purchase|place an order)`
	filledCart = `(?:left|added|put|placed) (?:items?|products?|something) (?:in|into|to) (?:their|the) (?:cart|basket)`
	leftCart   = `abandoned (?:their|a) (?:cart|basket)`

	haveNotBought = `(?:(?:have not|haven't|has not|hasn't) ` + bought + `|(?:did not|didn't) ` + buy + `)`
	withoutBuying = `without (?:buying|purchasing|ordering|a purchase)`
	never         = have + `never ` + bought + `(?: anything)?`
	notBought     = `(?:` + haveNotBought + `|` + withoutBuying + `|without checking out)(?: anything| them)?`

	amount = `(\S+) (?:lira|liras|tl|try)`

	people        = `(?:customers|people|shoppers|users)`
	everyone      = `(?:everyone|everybody|(?:all|every)(?: of)?(?: our| the)? (?:customer|customers|people|shoppers|users))`
	turkishPeople = `(?:musterilere|kullanicilara)`

	tone        = `(?:friendly|warm|polite|cheerful|casual|formal|professional|short|brief|concise|simple)`
	tones       = tone + `(?:(?: ,)?(?: and| but)? ` + tone + `)*`
	turkishTone = `(?:samimi|sicak|kibar|kisa|sade)`
)

// phrase is a way to express conditions. Its groups are the parts of the match in parentheses.
type phrase struct {
	pattern *regexp.Regexp
	read    func(groups []string) []condition
}

// Longer phrases come first. Otherwise a part of them would be taken for something else.
var conditionPhrases = []phrase{
	{whole(who + have + `(?:` + filledCart + `|` + leftCart + `) ` + period + `(?: ,)? but ` + never), func(g []string) []condition {
		return []condition{within("last_cart_add", g[0], g[1]), neverBought}
	}},
	// Only after filling a cart can "without buying" mean "not since then".
	{whole(who + have + filledCart + ` ` + period + ` ` + but + notBought + ` ` + period), func(g []string) []condition {
		return []condition{within("last_cart_add", g[0], g[1]), notWithin("last_purchase", g[2], g[3])}
	}},
	{whole(who + have + filledCart + ` ` + period + ` ` + but + notBought + `(?: since)?`), cartWithoutPurchase},
	{whole(who + have + leftCart + ` ` + period + `(?: ` + but + notBought + `(?: since)?)?`), cartWithoutPurchase},
	{whole(`son (\d+) (gun)(?:de| icinde) sepetine urun (?:koyup|ekleyip) (?:satin almayan|alisveris yapmayan)`), cartWithoutPurchase},
	{whole(who + have + `(?:` + leftCart + `|` + filledCart + ` ` + but + notBought + `(?: since)?)`), func([]string) []condition {
		return []condition{notSinceCart}
	}},
	{whole(who + have + filledCart + ` ` + period), func(g []string) []condition {
		return []condition{within("last_cart_add", g[0], g[1])}
	}},

	{whole(who + `(?:` + haveNotBought + `(?: anything)?|` + never + `|` + withoutBuying + `(?: anything)?|with no purchases?) ` + period),
		func(g []string) []condition { return []condition{notWithin("last_purchase", g[0], g[1])} }},
	{whole(who + never), func([]string) []condition { return []condition{neverBought} }},
	{whole(who + have + bought + `(?: something| anything)? ` + period), func(g []string) []condition {
		return []condition{within("last_purchase", g[0], g[1])}
	}},

	{whole(who + have + `(?:signed up|registered|joined) ` + period), func(g []string) []condition {
		return []condition{within("signup", g[0], g[1])}
	}},
	{whole(who + have + `(?:signed up|registered|joined) (?:more than|over) (\d+) (days?|weeks?) ago`), func(g []string) []condition {
		return []condition{{Field: "signup", Operator: "more_than_days_ago", Days: days(g[0], g[1])}}
	}},

	{whole(who + have + `spent at least ` + amount + ` ` + period), spent("at_least")},
	{whole(who + have + `spent ` + amount + ` or more ` + period), spent("at_least")},
	{whole(who + have + `spent (?:at most|no more than|up to) ` + amount + ` ` + period), spent("at_most")},
	{whole(who + have + `spent ` + amount + ` or less ` + period), spent("at_most")},
}

// cityPhrases returns the phrases for the cities in our data. All others stay unknown words.
func cityPhrases(cities []string) []phrase {
	if len(cities) == 0 {
		return nil
	}
	names := map[string]string{}
	var patterns []string
	for _, city := range cities {
		name := segment.Fold(city)
		names[name] = city
		patterns = append(patterns, regexp.QuoteMeta(name))
	}
	city := `(?:` + strings.Join(patterns, `|`) + `)`
	and := `(?: , and | , or | , | and | or )`
	live := `(?:live |living |based |located )?(?:in|from) `
	not := `(?:(?:are |is |do |does )?not |aren't |isn't |don't |doesn't )`

	find := regexp.MustCompile(`\b` + city + `\b`)
	read := func(operator string) func([]string) []condition {
		return func(g []string) []condition {
			c := condition{Field: "city", Operator: operator}
			for _, name := range find.FindAllString(g[0], -1) {
				c.Cities = append(c.Cities, names[name])
			}
			return []condition{c}
		}
	}
	return []phrase{
		// "Not in Istanbul or in Ankara" can mean two things, so "in" can't be repeated here.
		{whole(`(?:` + who + not + live + `|but not (?:in|from) |outside (?:of )?)(` + city + `(?:` + and + city + `)*)`), read("not_in")},
		{whole(who + `(?:are |is )?` + live + `(` + city + `(?:` + and + `(?:in |from )?` + city + `)*)`), read("in")},
		{whole(`(` + city + `)'?[dt][ae](?:ki| oturan| yasayan)`), read("in")},
	}
}

var (
	everyonePhrase = whole(everyone)
	peoplePhrase   = whole(`(?:(?:our|the|all) )?` + people + `|those|` + turkishPeople)

	// What the message should say, and how. It has no effect yet.
	messagePhrases = []*regexp.Regexp{
		whole(`(?:them )?(?:about )?(?:a |the |our |their )?\d+ (?:%|percent) (?:off|discount)`),
		whole(`(?:them )?(?:about )?free (?:shipping|delivery)`),
		whole(`(?:about|of) their (?:cart|basket)`),
		whole(`(?:a )?(?:message|reminder)`),
		whole(`(?:sound|be|keep it|make it) ` + tones),
		whole(`(?:write )?(?:in |use )?a ` + tones + ` (?:tone|style|voice|message)`),
		whole(`% \d+ indirim(?:i| hatirlatmasi)?`),
		whole(turkishTone + `(?:(?: ve| ama)? ` + turkishTone + `)* (?:bir dille yaz|olsun)`),
	}
)

// whole returns a pattern that matches complete words only.
func whole(pattern string) *regexp.Regexp {
	return regexp.MustCompile(`(?:^| )(?:` + pattern + `)(?: |$)`)
}

var (
	notSinceCart = condition{Field: "last_purchase", Operator: "not_since_last_cart_add"}
	neverBought  = condition{Field: "last_purchase", Operator: "never"}
)

func cartWithoutPurchase(g []string) []condition {
	return []condition{within("last_cart_add", g[0], g[1]), notSinceCart}
}

func within(field, number, unit string) condition {
	return condition{Field: field, Operator: "within_days", Days: days(number, unit)}
}

func notWithin(field, number, unit string) condition {
	return condition{Field: field, Operator: "not_within_days", Days: days(number, unit)}
}

func spent(operator string) func([]string) []condition {
	return func(g []string) []condition {
		return []condition{{Field: "total_spent", Operator: operator, Amount: lira(g[0]), Days: days(g[1], g[2])}}
	}
}

// days returns 0, which no rule allows, for a number that is too large for Go.
func days(number, unit string) int {
	n, err := strconv.Atoi(number)
	if err != nil || n > 1000 {
		return 0
	}
	if strings.HasPrefix(unit, "week") {
		return n * 7
	}
	return n
}

var thousands = regexp.MustCompile(`^\d{1,3}(?:,\d{3})+(?:\.\d+)?$`)

// lira turns "1,499.90" into 1499.90. The rule check refuses everything that isn't a plain number.
func lira(number string) jsontext.Value {
	if thousands.MatchString(number) {
		number = strings.ReplaceAll(number, ",", "")
	}
	return jsontext.Value(number)
}

// brief is a brief in which every word is marked as used or not.
type brief struct {
	original   string
	words      []word
	used       []bool
	cities     []string
	conditions []condition
	everyone   bool
}

func read(original string, cities []string) *brief {
	b := &brief{original: original, words: splitWords(original), cities: cities}
	b.used = make([]bool, len(b.words))

	for _, p := range slices.Concat(cityPhrases(cities), conditionPhrases) {
		b.use(p.pattern, func(place int, groups []string) bool { return b.add(place, p.read(groups)) })
	}
	// A second group of people would need an "or" between conditions, which a rule can't express.
	hasPeople := false
	onlyOnce := func(int, []string) bool {
		first := !hasPeople
		hasPeople = true
		return first
	}
	b.use(everyonePhrase, func(place int, groups []string) bool {
		b.everyone = true
		return onlyOnce(place, groups)
	})
	b.use(peoplePhrase, onlyOnce)
	for _, pattern := range messagePhrases {
		b.use(pattern, func(int, []string) bool { return true })
	}
	slices.SortFunc(b.conditions, func(x, y condition) int {
		return cmp.Or(
			cmp.Compare(slices.Index(fieldOrder, x.Field), slices.Index(fieldOrder, y.Field)),
			cmp.Compare(x.Operator, y.Operator),
		)
	})
	return b
}

// use looks for the pattern in the words that aren't used yet. It marks the words of each match as used
// if accept agrees. The place is the number of the first word.
func (b *brief) use(pattern *regexp.Regexp, accept func(place int, groups []string) bool) {
	for first := 0; first < len(b.words); {
		// Only words next to each other can form a phrase, so used ones separate the text.
		last := first
		for last < len(b.words) && !b.used[last] {
			last++
		}
		if last == first {
			first++
			continue
		}
		var text strings.Builder
		var starts []int // where each word starts in the text
		for _, w := range b.words[first:last] {
			if text.Len() > 0 {
				text.WriteByte(' ')
			}
			starts = append(starts, text.Len())
			text.WriteString(w.text)
		}
		match := pattern.FindStringSubmatchIndex(text.String())
		if match == nil {
			first = last
			continue
		}
		var groups []string
		for i := 2; i < len(match); i += 2 {
			if match[i] < 0 {
				groups = append(groups, "")
				continue
			}
			groups = append(groups, text.String()[match[i]:match[i+1]])
		}
		from, _ := slices.BinarySearch(starts, match[0])
		to, _ := slices.BinarySearch(starts, match[1])
		accepted := accept(first+from, groups)
		for i := first + from; i < first+to; i++ {
			b.used[i] = accepted
		}
		first += to
	}
}

// add accepts the conditions if a rule can contain them, and if the brief hasn't said anything of the
// same kind before. Two cities in different places would otherwise mean people who live in both. After
// "not in Istanbul and", it isn't clear whether "in Ankara" is excluded too, so that isn't accepted.
func (b *brief) add(place int, conditions []condition) bool {
	for i, c := range conditions {
		conditions[i].place = place
		for _, other := range b.conditions {
			sameKind := other.Field == c.Field && other.Operator == c.Operator
			afterNotIn := c.Field == "city" && c.Operator == "in" && other.Operator == "not_in" && other.place < place
			if sameKind || afterNotIn {
				return false
			}
		}
	}
	data, err := json.Marshal(rule{conditions})
	if err != nil {
		return false // for example an amount that isn't a number
	}
	if _, err := segment.Parse(data, b.cities); err != nil {
		return false
	}
	b.conditions = append(b.conditions, conditions...)
	return true
}

// unused returns the parts of the brief that belong to no phrase, as they are written in the brief.
func (b *brief) unused() []string {
	var parts []string
	start, end := -1, -1 // the current part, or -1
	finish := func() {
		if start >= 0 {
			parts = append(parts, strings.Join(strings.Fields(b.original[start:end]), " "))
		}
		start = -1
	}
	for i, w := range b.words {
		switch {
		case b.used[i], w.text == ".", w.text == ",":
			finish()
		case slices.Contains(fillers, w.text):
			// It belongs to the part if an unknown word follows.
		default:
			if start < 0 {
				start = w.start
			}
			end = w.end
		}
	}
	finish()
	return parts
}
