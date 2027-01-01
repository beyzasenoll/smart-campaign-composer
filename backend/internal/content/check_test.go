package content_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Ada and Muhammed Abdurrahman have the shortest and the longest name in these tests.
var (
	ada        = segment.Group{FirstName: "Ada", City: "Izmir", BySMS: 3, ByEmail: 5}
	ayse       = segment.Group{FirstName: "Ayşe", City: "Ankara", BySMS: 2, ByEmail: 1}
	muhammed   = segment.Group{FirstName: "Muhammed Abdurrahman", City: "Istanbul", BySMS: 4, ByEmail: 2}
	onlyEmail  = segment.Group{FirstName: "Muhammed Abdurrahman", City: "Istanbul", ByEmail: 2}
	onlySMS    = segment.Group{FirstName: "Muhammed Abdurrahman", City: "Istanbul", BySMS: 4}
	everyGroup = []segment.Group{ada, ayse, muhammed}
)

// with returns a draft that is ready, except for what the change does to it.
func with(change func(*content.Draft)) content.Draft {
	d := content.Draft{SMS: "Hi {{first_name}}!", Subject: "News for {{first_name}}", Body: "Hi {{first_name}},\n\nsee you in {{city}}."}
	change(&d)
	return d
}

func TestDraftFor(t *testing.T) {
	t.Parallel()

	got := content.Draft{
		SMS:     "{{first_name}}, {{first_name}} in {{city}}",
		Subject: "{{city}}{{first_name}}",
		Body:    "No variable",
	}.For(segment.Group{FirstName: "Ayşe", City: "Ankara"})
	if want := (content.Draft{SMS: "Ayşe, Ayşe in Ankara", Subject: "AnkaraAyşe", Body: "No variable"}); got != want {
		t.Errorf("For = %+v, want %+v", got, want)
	}

	// A value is never read again, whatever it looks like.
	got = content.Draft{SMS: "{{first_name}} {{city}}", Subject: "{{first_name}}"}.For(segment.Group{FirstName: "{{city}}", City: "{{first_name}} $1"})
	if want := (content.Draft{SMS: "{{city}} {{first_name}} $1", Subject: "{{city}}"}); got != want {
		t.Errorf("For = %+v, want %+v", got, want)
	}
}

func TestCheckDraftText(t *testing.T) {
	t.Parallel()

	sms := func(text string) content.Draft { return with(func(d *content.Draft) { d.SMS = text }) }
	subject := func(text string) content.Draft { return with(func(d *content.Draft) { d.Subject = text }) }
	body := func(text string) content.Draft { return with(func(d *content.Draft) { d.Body = text }) }
	unknown := func(part content.Part, found ...string) []content.Problem {
		var problems []content.Problem
		for _, f := range found {
			problems = append(problems, content.Problem{Part: part, Kind: content.UnknownVariable, Found: f})
		}
		return problems
	}
	only := func(part content.Part, kind content.ProblemKind) []content.Problem {
		return []content.Problem{{Part: part, Kind: kind}}
	}

	tests := []struct {
		name  string
		draft content.Draft
		want  []content.Problem
	}{
		{"ready", with(func(*content.Draft) {}), nil},
		{"no variables", content.Draft{SMS: "a", Subject: "b", Body: "c"}, nil},
		{"variables next to each other", sms("{{first_name}}{{city}}"), nil},

		{"other variable", sms("Hi {{email}}"), unknown(content.SMS, "{{email}}")},
		{"in the subject", subject("Hi {{last_name}}"), unknown(content.Subject, "{{last_name}}")},
		{"in the body", body("Hi {{phone}}"), unknown(content.Body, "{{phone}}")},
		{"each one once", sms("{{email}} {{phone}} {{email}}"), unknown(content.SMS, "{{email}}", "{{phone}}")},
		{"spaces inside", sms("Hi {{ first_name }}"), unknown(content.SMS, "{{ first_name }}")},
		{"capital letters", sms("Hi {{First_Name}}"), unknown(content.SMS, "{{First_Name}}")},
		{"single braces", sms("Hi {first_name}"), unknown(content.SMS, "{first_name}")},
		{"one brace too many", sms("Hi {{{first_name}}}"), unknown(content.SMS, "{", "}")},
		{"one brace too few", sms("Hi {{first_name}"), unknown(content.SMS, "{{first_name}")},
		{"only a brace", sms("Hi } there"), unknown(content.SMS, "}")},
		{"never closed", sms("Hi {{first_name"), unknown(content.SMS, "{")},
		{"empty variable", sms("Hi {{}}"), unknown(content.SMS, "{{}}")},
		{"one variable inside another", sms("{{first_{{city}}name}}"), unknown(content.SMS, "{", "}")},
		{"a whole sentence in braces", body("{" + strings.Repeat("a", 200) + "}"), unknown(content.Body, "{", "}")},

		{"empty SMS", sms(""), only(content.SMS, content.Empty)},
		{"empty subject", subject(""), only(content.Subject, content.Empty)},
		{"empty body", body(""), only(content.Body, content.Empty)},
		{"blank", body(" \n\t\u00a0"), only(content.Body, content.Empty)},
		{"only invisible characters", sms("\u200b \ufeff"), only(content.SMS, content.Empty)},

		{"line break in the subject", subject("Hi\nthere"), only(content.Subject, content.LineBreak)},
		{"old line break in the subject", subject("Hi\rthere"), only(content.Subject, content.LineBreak)},
		{"rare line break in the subject", subject("Hi\u2028there"), only(content.Subject, content.LineBreak)},
		{"line break at the end of the subject", subject("Hi\n"), only(content.Subject, content.LineBreak)},
		{"line break elsewhere", content.Draft{SMS: "a\nb", Subject: "c", Body: "d\r\ne"}, nil},

		{"body with 5,000 characters", body(strings.Repeat("ş", 5000)), nil},
		{"body with 5,001 characters", body(strings.Repeat("ş", 5001)),
			[]content.Problem{{Part: content.Body, Kind: content.TooLong, Limit: 5000, Longest: 5001}}},
		// 14 characters with the variable, but 20 for Muhammed Abdurrahman.
		{"body is measured before filling in", body(strings.Repeat("a", 4986) + "{{first_name}}"), nil},

		{"everything at once", content.Draft{SMS: " ", Subject: "{{x}}\n", Body: "{" + strings.Repeat("a", 5000)}, []content.Problem{
			{Part: content.SMS, Kind: content.Empty},
			{Part: content.Subject, Kind: content.LineBreak},
			{Part: content.Subject, Kind: content.UnknownVariable, Found: "{{x}}"},
			{Part: content.Body, Kind: content.UnknownVariable, Found: "{"},
			{Part: content.Body, Kind: content.TooLong, Limit: 5000, Longest: 5001},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := content.CheckDraft(tt.draft, everyGroup).Problems; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("problems = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// Limits count for what people get, not for the text with variables.
func TestCheckDraftLengthForEachRecipient(t *testing.T) {
	t.Parallel()

	smsWith := func(characters string) content.Draft {
		return with(func(d *content.Draft) { d.SMS = "{{first_name}}" + characters })
	}
	subjectWith := func(characters string) content.Draft {
		return with(func(d *content.Draft) { d.Subject = "{{first_name}}" + characters })
	}
	tooLong := func(part content.Part, limit, longest, people int) []content.Problem {
		return []content.Problem{{Part: part, Kind: content.TooLong, Limit: limit, Longest: longest, People: people}}
	}
	tests := []struct {
		name       string
		draft      content.Draft
		recipients []segment.Group
		want       []content.Problem
	}{
		{"160 for the longest name", smsWith(strings.Repeat("a", 140)), everyGroup, nil},
		{"161 for the longest name", smsWith(strings.Repeat("a", 141)), everyGroup, tooLong(content.SMS, 160, 161, 4)},
		{"161 for the shortest name", smsWith(strings.Repeat("a", 158)), everyGroup, tooLong(content.SMS, 160, 178, 9)},
		{"longest name first", smsWith(strings.Repeat("a", 158)), []segment.Group{muhammed, ayse, ada}, tooLong(content.SMS, 160, 178, 9)},
		{"ş is one character", smsWith(strings.Repeat("ş", 140)), everyGroup, nil},
		{"an emoji is one character", smsWith(strings.Repeat("🙂", 140)), everyGroup, nil},
		{"long name can't get SMS", smsWith(strings.Repeat("a", 150)), []segment.Group{ada, onlyEmail}, nil},
		{"nobody can get SMS", smsWith(strings.Repeat("a", 150)), []segment.Group{onlyEmail}, nil},

		{"80 for the longest name", subjectWith(strings.Repeat("ş", 60)), everyGroup, nil},
		{"81 for the longest name", subjectWith(strings.Repeat("ş", 61)), everyGroup, tooLong(content.Subject, 80, 81, 2)},
		{"long name can't get email", subjectWith(strings.Repeat("a", 70)), []segment.Group{ada, onlySMS}, nil},

		// "{{city}}" has more characters than "Izmir".
		{"161 before filling in, 158 after", with(func(d *content.Draft) { d.SMS = "{{city}}" + strings.Repeat("a", 153) }), []segment.Group{ada}, nil},
		{"both channels", content.Draft{SMS: strings.Repeat("a", 161), Subject: strings.Repeat("a", 81), Body: "a"}, everyGroup,
			append(tooLong(content.SMS, 160, 161, 9), tooLong(content.Subject, 80, 81, 8)...)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := content.CheckDraft(tt.draft, tt.recipients).Problems; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("problems = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCheckDraftSplitSMS(t *testing.T) {
	t.Parallel()

	const gsm = "@£$¥èéùìòÇØøÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./09:;<=>?¡AZÄÖÑÜ§¿azäöñüà\n\r"
	repeat := strings.Repeat
	tests := []struct {
		name string
		text string
		want int // parts
	}{
		{"160 simple characters", repeat("a", 160), 1},
		{"161 simple characters", repeat("a", 161), 2},
		{"two full parts", repeat("a", 306), 2},
		{"three parts", repeat("a", 307), 3},
		{"every simple character", repeat("a", 160-len([]rune(gsm))) + gsm, 1},
		{"70 with a Turkish letter", "ş" + repeat("a", 69), 1},
		{"71 with a Turkish letter", "ş" + repeat("a", 70), 2},
		{"small ç isn't a simple character, unlike Ç", "ç" + repeat("a", 70), 2},
		{"two full parts with a Turkish letter", "ş" + repeat("a", 133), 2},
		{"three parts with a Turkish letter", "ş" + repeat("a", 134), 3},
		{"euro counts twice", "€" + repeat("a", 158), 1},
		{"euro counts twice, one too many", "€" + repeat("a", 159), 2},
		{"all that count twice", `^\[~]|€` + repeat("a", 160-14), 1},
		{"all that count twice, one too many", `^\[~]|€` + repeat("a", 160-13), 2},
		{"emoji counts twice", "🙂" + repeat("a", 68), 1},
		{"emoji counts twice, one too many", "🙂" + repeat("a", 69), 2},
		// The two halves of such a character stay together, so the first part has one place less.
		{"euro at the end of a part", repeat("a", 152) + "€" + repeat("a", 152), 3},
		{"emoji at the end of a part", repeat("a", 66) + "🙂" + repeat("a", 66), 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := content.CheckDraft(with(func(d *content.Draft) { d.SMS = tt.text }), []segment.Group{ada}).Split
			switch {
			case tt.want == 1 && got != nil:
				t.Errorf("split = %+v, want none", *got)
			case tt.want > 1 && (got == nil || *got != content.Split{People: 3, Parts: tt.want}):
				t.Errorf("split = %+v, want %d parts for 3 people", got, tt.want)
			}
		})
	}
}

func TestCheckDraftSplitForSomeRecipients(t *testing.T) {
	t.Parallel()

	draft := with(func(d *content.Draft) { d.SMS = "{{first_name}}" + strings.Repeat("a", 100) })
	got := content.CheckDraft(draft, everyGroup)
	if len(got.Problems) > 0 {
		t.Errorf("problems = %+v, want none, because a split SMS is allowed", got.Problems)
	}
	if got.Split == nil || *got.Split != (content.Split{People: ayse.BySMS, Parts: 2}) {
		t.Errorf("split = %+v, want 2 parts only for Ayşe", got.Split)
	}

	// Ada gets 3 parts and Ayşe 5. The marketer has to know the worst case, but only for those who get an SMS.
	draft.SMS = "{{first_name}}" + strings.Repeat("a", 320)
	longer := segment.Group{FirstName: strings.Repeat("ş", 70), City: "Izmir", ByEmail: 1}
	for _, recipients := range [][]segment.Group{{ada, ayse, longer}, {longer, ayse, ada}} {
		if got := content.CheckDraft(draft, recipients).Split; got == nil || *got != (content.Split{People: 5, Parts: 5}) {
			t.Errorf("split = %+v, want up to 5 parts for 5 people", got)
		}
	}
}

func TestCheckDraftPreview(t *testing.T) {
	t.Parallel()

	draft := content.Draft{SMS: "{{first_name}}!", Subject: "{{city}}", Body: "{{first_name}} in {{city}}"}
	inAntalya := segment.Group{FirstName: "Mert", City: "Antalya", ByEmail: 1}
	tests := []struct {
		name       string
		recipients []segment.Group
		want       content.Draft
	}{
		// Each text has its own longest version, and only people on its channel count.
		{"longest for each text", []segment.Group{ada, ayse, inAntalya}, content.Draft{SMS: "Ayşe!", Subject: "Antalya", Body: "Mert in Antalya"}},
		{"in another order", []segment.Group{inAntalya, ayse, ada}, content.Draft{SMS: "Ayşe!", Subject: "Antalya", Body: "Mert in Antalya"}},
		{"nobody by SMS", []segment.Group{onlyEmail}, content.Draft{Subject: "Istanbul", Body: "Muhammed Abdurrahman in Istanbul"}},
		{"nobody by email", []segment.Group{onlySMS}, content.Draft{SMS: "Muhammed Abdurrahman!"}},
		// "ş" has two bytes, but is one character.
		{"characters, not bytes", []segment.Group{{FirstName: "şşş", City: "a", BySMS: 1}, {FirstName: "aaaa", City: "a", BySMS: 1}}, content.Draft{SMS: "aaaa!"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := content.CheckDraft(draft, tt.recipients).Preview; got != tt.want {
				t.Errorf("preview = %+v, want %+v", got, tt.want)
			}
		})
	}
}
