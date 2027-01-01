package segment

import (
	"cmp"
	"maps"
	"slices"
)

// AnswerSchema returns the JSON schema of the answers that ParseAnswer accepts. It can't express
// everything: days are limited, for example, and "parts" belongs to only one type of answer. Every key is
// required, and null where it has no meaning, because the API follows such schemas best.
func AnswerSchema(cities []string) map[string]any {
	city := map[string]any{"type": "string"}
	if len(cities) > 0 { // the API refuses an empty list of choices
		city["enum"] = cities
	}
	cityList := map[string]any{"type": "array", "items": city}

	var conditions []any
	for _, k := range slices.SortedFunc(maps.Keys(supported), func(a, b kind) int {
		return cmp.Or(cmp.Compare(a.field, b.field), cmp.Compare(a.operator, b.operator))
	}) {
		properties := map[string]any{
			"field":    map[string]any{"type": "string", "const": k.field},
			"operator": map[string]any{"type": "string", "const": k.operator},
		}
		needs := supported[k]
		if needs.cities {
			properties["cities"] = cityList
		}
		if needs.days {
			properties["days"] = map[string]any{"type": "integer"}
		}
		if needs.amount {
			properties["amount"] = map[string]any{"type": "number"}
		}
		conditions = append(conditions, objectSchema(properties))
	}
	rule := objectSchema(map[string]any{
		"conditions": map[string]any{"type": "array", "items": map[string]any{"anyOf": conditions}},
	})
	return objectSchema(map[string]any{
		"answer": map[string]any{
			"type": "string",
			"enum": []AnswerType{AnswerRule, AnswerEveryone, AnswerUnsupported, AnswerNoAudience},
		},
		"rule":         orNull(rule),
		"parts":        map[string]any{"type": []string{"array", "null"}, "items": map[string]any{"type": "string"}},
		"other_cities": map[string]any{"type": []string{"array", "null"}, "items": city},
	})
}

func objectSchema(properties map[string]any) map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             slices.Sorted(maps.Keys(properties)),
		"additionalProperties": false,
	}
}

func orNull(schema map[string]any) map[string]any {
	return map[string]any{"anyOf": []any{schema, map[string]any{"type": "null"}}}
}
