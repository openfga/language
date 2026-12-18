package equivalentchecks_test

import (
	"encoding/json"
	"testing"

	"github.com/openfga/language/pkg/go/utils/equivalentchecks"
)

// TestValuesThatCouldEncodeAlikeAreNotMerged pins how keys are built. Each pair holds
// different values that would get the same key if a length or a bracket were left out.
// Contexts are keyed by json.Marshal, so their pairs guard a change to that.
func TestValuesThatCouldEncodeAlikeAreNotMerged(t *testing.T) {
	t.Parallel()

	contexts := []struct {
		name string
		a, b string
	}{
		{"strings split in different places", `{"x": ["as", "b"]}`, `{"x": ["a", "sb"]}`},
		{"keys split in different places", `{"a": null, "b": true}`, `{"anb": true}`},
		{"a list that ends in a different place", `{"x": [[1], 2]}`, `{"x": [[1, 2]]}`},
		{"a list that starts in a different place", `{"x": [[1], []]}`, `{"x": [[[1]]]}`},
		{"an object that ends in a different place", `{"x": {"a": 1}, "y": 2}`, `{"x": {"a": 1, "y": 2}}`},
		{"an object and a list", `{"x": {"a": 1}}`, `{"x": ["a", 1]}`},
		{"null and false", `{"x": null}`, `{"x": false}`},
	}

	aliases := newAliases(t, documentModel)
	separate := []equivalentchecks.Group{group("a", "viewer", 0), group("b", "viewer", 1)}

	for _, test := range contexts {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			a, b := decodeObject(t, test.a), decodeObject(t, test.b)
			requireEqual(t, separate, aliases.Resolve([]equivalentchecks.Check{check("a", a), check("b", b)}))
		})

		t.Run(test.name+" in a condition", func(t *testing.T) {
			t.Parallel()

			a, b := decodeObject(t, test.a), decodeObject(t, test.b)
			requireEqual(t, separate, aliases.Resolve([]equivalentchecks.Check{
				checkWithConditionContext("a", a),
				checkWithConditionContext("b", b),
			}))
		})
	}

	t.Run("contextual tuples whose fields split in different places", func(t *testing.T) {
		t.Parallel()

		first := check("a", nil)
		first.ContextualTuples = []equivalentchecks.Tuple{{User: "user:ab", Relation: "c", Object: "document:1"}}
		second := check("b", nil)
		second.ContextualTuples = []equivalentchecks.Tuple{{User: "user:a", Relation: "bc", Object: "document:1"}}

		requireEqual(t, separate, aliases.Resolve([]equivalentchecks.Check{first, second}))
	})

	t.Run("no condition and a condition with no name", func(t *testing.T) {
		t.Parallel()

		first := check("a", nil)
		first.ContextualTuples = []equivalentchecks.Tuple{{User: "user:a", Relation: "viewer", Object: "document:1"}}
		second := check("b", nil)
		second.ContextualTuples = []equivalentchecks.Tuple{{
			User: "user:a", Relation: "viewer", Object: "document:1", Condition: &equivalentchecks.Condition{},
		}}

		requireEqual(t, separate, aliases.Resolve([]equivalentchecks.Check{first, second}))
	})
}

func decodeObject(t *testing.T, text string) map[string]any {
	t.Helper()

	var object map[string]any
	requireNoError(t, json.Unmarshal([]byte(text), &object))

	return object
}
