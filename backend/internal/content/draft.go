// Package content checks the texts of a campaign, and asks a model to write them.
package content

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Part is one of the texts of a campaign.
type Part string

// The texts of a campaign, in the order in which the marketer sees them.
const (
	SMS     Part = "sms"
	Subject Part = "subject"
	Body    Part = "body"
)

// The only variables that a text can contain.
const (
	firstName = "{{first_name}}"
	city      = "{{city}}"
)

// Draft is the text of a campaign, with variables that each recipient's data replaces.
type Draft struct {
	SMS     string `json:"sms"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// For returns the draft as the people in the group get it. The replacer reads each text only once, so a name
// that looks like a variable stays as it is.
func (d Draft) For(group segment.Group) Draft {
	values := strings.NewReplacer(firstName, group.FirstName, city, group.City)
	return Draft{values.Replace(d.SMS), values.Replace(d.Subject), values.Replace(d.Body)}
}

// DraftSchema returns the JSON schema of the answers that ParseDraft accepts. A model writes the texts in the
// order of the schema. A Go map has no order, so this part is fixed text.
func DraftSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           jsontext.Value(`{"sms":{"type":"string"},"subject":{"type":"string"},"body":{"type":"string"}}`),
		"required":             []Part{SMS, Subject, Body},
		"additionalProperties": false,
	}
}

// ParseDraft reads the JSON answer of a model. It doesn't check whether the draft is ready.
func ParseDraft(data []byte) (Draft, error) {
	// A pointer is nil when the value is missing or null.
	var input struct {
		SMS     *string `json:"sms"`
		Subject *string `json:"subject"`
		Body    *string `json:"body"`
	}
	if err := json.Unmarshal(data, &input, json.RejectUnknownMembers(true)); err != nil {
		return Draft{}, fmt.Errorf("not a valid draft: %w", err)
	}
	var problems []error
	value := func(part Part, text *string) string {
		if text == nil {
			problems = append(problems, fmt.Errorf("%s is missing", part))
			return ""
		}
		if strings.ContainsRune(*text, 0) {
			problems = append(problems, fmt.Errorf("%s contains the character U+0000", part)) // PostgreSQL can't save it
		}
		return *text
	}
	d := Draft{value(SMS, input.SMS), value(Subject, input.Subject), value(Body, input.Body)}
	if len(problems) > 0 {
		return Draft{}, errors.Join(problems...)
	}
	return d, nil
}

// unfinished reads the JSON answer of a model while it is still arriving.
type unfinished struct {
	data []byte
	seen Draft
}

// add reads the next piece of the answer, and passes on what is new in the texts. It closes the text and the
// object itself. If that gives no valid JSON, for example in the middle of "\u015f", it waits for more.
func (u *unfinished) add(piece string, onText func(Part, string)) {
	u.data = append(u.data, piece...)
	for _, end := range []string{`"}`, `}`, ``} {
		var d Draft
		if json.Unmarshal(append(u.data[:len(u.data):len(u.data)], end...), &d) != nil {
			continue
		}
		for _, text := range []struct {
			part      Part
			seen, now string
		}{{SMS, u.seen.SMS, d.SMS}, {Subject, u.seen.Subject, d.Subject}, {Body, u.seen.Body, d.Body}} {
			if added, ok := strings.CutPrefix(text.now, text.seen); ok && added != "" {
				onText(text.part, added)
			}
		}
		u.seen = d
		return
	}
}
