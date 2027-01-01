package segment

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
)

// AnswerType says how the model understood a brief.
type AnswerType string

// The only answers a model can give.
const (
	AnswerRule        AnswerType = "rule"
	AnswerEveryone    AnswerType = "everyone"    // only if the brief says so
	AnswerUnsupported AnswerType = "unsupported" // at least one part can't be expressed as a condition
	AnswerNoAudience  AnswerType = "no_audience" // the brief doesn't say who should get the message
)

// Answer is a checked answer of the model.
type Answer struct {
	Type        AnswerType
	Rule        Rule     // for AnswerRule and AnswerEveryone
	Unsupported []string // for AnswerUnsupported: the parts of the brief we can't filter by
}

// ParseAnswer checks the JSON answer of a model. Each type of answer has its own values and refuses all
// others, so an answer can't say two things at once.
func ParseAnswer(data []byte, cities []string) (Answer, error) {
	// A pointer is nil when the value is missing or null.
	var input struct {
		Answer AnswerType      `json:"answer"`
		Rule   *jsontext.Value `json:"rule"`
		Parts  []string        `json:"parts"`
	}
	if err := unmarshal(data, &input); err != nil {
		return Answer{}, fmt.Errorf("not a valid answer: %w", err)
	}

	answer := Answer{Type: input.Answer}
	switch input.Answer {
	case AnswerRule, AnswerEveryone, AnswerUnsupported, AnswerNoAudience:
	default:
		return Answer{}, fmt.Errorf("answer %q is unknown", input.Answer)
	}
	if err := checkPresence("rule", input.Answer == AnswerRule, input.Rule != nil); err != nil {
		return Answer{}, err
	}
	if err := checkPresence("parts", input.Answer == AnswerUnsupported, input.Parts != nil); err != nil {
		return Answer{}, err
	}

	switch input.Answer {
	case AnswerRule:
		rule, err := Parse(*input.Rule, cities)
		if err != nil {
			return Answer{}, err
		}
		answer.Rule = rule
	case AnswerEveryone:
		answer.Rule = Rule{everyone: true}
	case AnswerUnsupported:
		if len(input.Parts) == 0 {
			return Answer{}, errors.New("parts is empty")
		}
		for i, part := range input.Parts {
			if strings.TrimSpace(part) == "" {
				return Answer{}, fmt.Errorf("part %d is blank", i+1)
			}
		}
		answer.Unsupported = input.Parts
	}
	return answer, nil
}

// checkPresence refuses a value that is missing, or that is given where it has no meaning.
func checkPresence(name string, needed, given bool) error {
	switch {
	case needed && !given:
		return fmt.Errorf("%s is missing", name)
	case given && !needed:
		return fmt.Errorf("%s doesn't belong here", name)
	}
	return nil
}
