// Package llm contains the models that turn a brief into an answer.
package llm

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Mock stands in for a real model. It knows a few English phrases for every condition, and the Turkish
// wording of the example brief. It never ignores a word: if one doesn't belong to a phrase it knows,
// the answer is that it can't use this part of the brief.
type Mock struct{}

// answer is the JSON that segment.ParseAnswer expects.
type answer struct {
	Answer segment.AnswerType `json:"answer"`
	Rule   *rule              `json:"rule,omitzero"`
	Parts  []string           `json:"parts,omitzero"`
}

// ProposeAudience implements segment.Model. The same brief always gets the same answer.
func (Mock) ProposeAudience(_ context.Context, request segment.Request) ([]byte, error) {
	b := read(request.Brief, request.Cities)
	a := answer{Answer: segment.AnswerNoAudience}
	if parts := b.unused(); len(parts) > 0 {
		a = answer{Answer: segment.AnswerUnsupported, Parts: parts}
	} else if len(b.conditions) > 0 {
		a = answer{Answer: segment.AnswerRule, Rule: &rule{b.conditions}}
	} else if b.everyone {
		a = answer{Answer: segment.AnswerEveryone}
	}
	data, err := json.Marshal(a)
	if err != nil {
		return nil, fmt.Errorf("write the mock answer: %w", err)
	}
	return data, nil
}
