package segment_test

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// object is the part of a JSON schema that these tests look at.
type object struct {
	Type       any               `json:"type"`
	Const      string            `json:"const"`
	Enum       []any             `json:"enum"`
	AnyOf      []object          `json:"anyOf"`
	Items      *object           `json:"items"`
	Properties map[string]object `json:"properties"`
	Required   []string          `json:"required"`
	Additional *bool             `json:"additionalProperties"`
}

// The schema and the parser must agree. Otherwise the model couldn't use a condition that we support, or
// would be led into an answer that we refuse.
func TestAnswerSchemaOffersEveryCondition(t *testing.T) {
	t.Parallel()

	root := answerSchema(t, knownCities)
	checkObjects(t, "answer", root)
	if want := []any{"rule", "everyone", "unsupported", "no_audience"}; !slices.Equal(root.Properties["answer"].Enum, want) {
		t.Errorf("answers = %v, want %v", root.Properties["answer"].Enum, want)
	}

	values := map[string]string{"cities": `["Ankara"]`, "days": `30`, "amount": `499.90`}
	conditions := root.Properties["rule"].AnyOf[0].Properties["conditions"].Items.AnyOf
	kinds := map[string]bool{}
	for _, c := range conditions {
		field, operator := c.Properties["field"].Const, c.Properties["operator"].Const
		kinds[field+" "+operator] = true
		sample := `{"field":"` + field + `","operator":"` + operator + `"`
		for _, name := range c.Required {
			if name != "field" && name != "operator" {
				sample += `,"` + name + `":` + values[name]
			}
		}
		if _, err := segment.Parse([]byte(rule(sample+"}")), knownCities); err != nil {
			t.Errorf("the schema allows %s}, but Parse says: %v", sample, err)
		}
	}
	want := []string{
		"city in", "city not_in", "last_cart_add within_days", "last_purchase never", "last_purchase not_since_last_cart_add",
		"last_purchase not_within_days", "last_purchase within_days", "signup more_than_days_ago", "signup within_days",
		"total_spent at_least", "total_spent at_most",
	}
	if got := slices.Sorted(maps.Keys(kinds)); !slices.Equal(got, want) {
		t.Errorf("conditions = %q, want %q", got, want)
	}
}

func TestAnswerSchemaNamesOnlyKnownCities(t *testing.T) {
	t.Parallel()

	root := answerSchema(t, knownCities)
	want := []any{"Ankara", "Istanbul", "Izmir"}
	if got := root.Properties["other_cities"].Items.Enum; !slices.Equal(got, want) {
		t.Errorf("other cities = %v, want %v", got, want)
	}
	for _, c := range root.Properties["rule"].AnyOf[0].Properties["conditions"].Items.AnyOf {
		if cities, ok := c.Properties["cities"]; ok && !slices.Equal(cities.Items.Enum, want) {
			t.Errorf("cities = %v, want %v", cities.Items.Enum, want)
		}
	}

	// The API refuses an empty list of choices.
	if got := answerSchema(t, nil).Properties["other_cities"].Items; got.Enum != nil || got.Type != "string" {
		t.Errorf("without cities, a city is %+v, want any text", got)
	}
}

// The API refuses an object that could have other keys, and we need to hear about every key.
func checkObjects(t *testing.T, name string, o object) {
	t.Helper()
	if o.Type == "object" {
		if o.Additional == nil || *o.Additional {
			t.Errorf("%s allows other keys", name)
		}
		if got := slices.Sorted(maps.Keys(o.Properties)); len(got) == 0 || !slices.Equal(got, slices.Sorted(slices.Values(o.Required))) {
			t.Errorf("%s requires %q of its keys %q, want all", name, o.Required, got)
		}
	}
	for key, value := range o.Properties {
		checkObjects(t, name+"."+key, value)
	}
	for _, value := range o.AnyOf {
		checkObjects(t, name, value)
	}
	if o.Items != nil {
		checkObjects(t, name+"[]", *o.Items)
	}
}

func answerSchema(t *testing.T, cities []string) object {
	t.Helper()
	data, err := json.Marshal(segment.AnswerSchema(cities))
	if err != nil {
		t.Fatalf("write the schema: %v", err)
	}
	var root object
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("read the schema: %v", err)
	}
	for _, name := range []string{"answer", "rule", "parts", "other_cities"} {
		if _, ok := root.Properties[name]; !ok {
			t.Fatalf("the schema has no %s: %s", name, data)
		}
	}
	return root
}
