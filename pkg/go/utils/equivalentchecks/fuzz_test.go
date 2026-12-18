package equivalentchecks_test

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"testing"

	"github.com/openfga/language/pkg/go/utils/equivalentchecks"
)

// fuzzModel has aliases, a chain, a relation that isn't an alias and a loop.
const fuzzModel = `{"type_definitions": [
  {"type": "user"},
  {"type": "team", "relations": {"member": {"this": {}}}},
  {"type": "document", "relations": {
    "owner": {"this": {}},
    "editor": {"union": {"child": [{"this": {}}, {"computedUserset": {"relation": "owner"}}]}},
    "viewer": {"union": {"child": [{"this": {}}, {"computedUserset": {"relation": "editor"}}]}},
    "can_view": {"computedUserset": {"relation": "viewer"}},
    "can_comment": {"computedUserset": {"relation": "viewer"}},
    "can_edit": {"computedUserset": {"relation": "editor"}},
    "can_share": {"computedUserset": {"relation": "can_edit"}},
    "loop_a": {"computedUserset": {"relation": "loop_b"}},
    "loop_b": {"computedUserset": {"relation": "loop_a"}}
  }}
]}`

var (
	fuzzUsers = []string{
		"user:anne", "user:bob", "user:*", "team:eng#member",
		"document:1#viewer", "document:1#can_view", "document:2#editor", "document:1#loop_a",
	}
	fuzzRelations = []string{"viewer", "can_view", "can_comment", "editor", "can_edit", "can_share", "owner", "loop_a", "missing"}
	fuzzObjects   = []string{"document:1", "document:2", "team:eng", "document"}
	fuzzContexts  = []map[string]any{
		nil, {}, {"x": 1}, {"x": 1.0}, {"x": json.Number("1.0")}, {"x": math.Copysign(0, -1)}, {"x": "1"},
		{"x": []any{1, 2}}, {"x": []any{2, 1}}, {"x": math.NaN()}, {"x": map[string]any{"y": nil}},
	}
	fuzzTuple  = equivalentchecks.Tuple{User: "user:anne", Relation: "viewer", Object: "document:2"}
	fuzzTuples = [][]equivalentchecks.Tuple{
		nil,
		{},
		{fuzzTuple},
		{fuzzTuple, fuzzTuple},
		{{User: "user:anne", Relation: "viewer", Object: "document:2", Condition: &equivalentchecks.Condition{Name: "c", Context: map[string]any{"x": 1}}}},
	}
)

// fuzzChecks turns every 3 bytes into a check. Correlation IDs are unique, and some look
// like the IDs of merged groups.
func fuzzChecks(data []byte) []equivalentchecks.Check {
	var checks []equivalentchecks.Check

	for i := 0; i+2 < len(data) && len(checks) < 200; i += 3 {
		a, b, c := int(data[i]), int(data[i+1]), int(data[i+2])

		id := strconv.Itoa(len(checks))
		if b >= 128 {
			id = "merged-" + id
		}

		checks = append(checks, equivalentchecks.Check{
			CorrelationID:    id,
			User:             fuzzUsers[a%len(fuzzUsers)],
			Relation:         fuzzRelations[b%len(fuzzRelations)],
			Object:           fuzzObjects[(a/len(fuzzUsers))%len(fuzzObjects)],
			Context:          fuzzContexts[c%len(fuzzContexts)],
			ContextualTuples: fuzzTuples[(c/len(fuzzContexts))%len(fuzzTuples)],
		})
	}

	return checks
}

// FuzzResolve checks what SDKs rely on, for any mix of checks: every check is in exactly one
// group, correlation IDs are unique and never a caller's for a merged group, and a second
// run gives the same groups.
func FuzzResolve(f *testing.F) {
	f.Add([]byte{0, 1, 2, 0, 2, 2, 0, 3, 3, 0, 5, 3})
	f.Add(bytes.Repeat([]byte{4, 1, 20}, 30))
	f.Add([]byte("can_view can_share viewer editor"))

	aliases := newAliases(f, fuzzModel)

	f.Fuzz(func(t *testing.T, data []byte) {
		checks := fuzzChecks(data)
		groups := aliases.Resolve(checks)

		requireEveryCheckInOneGroup(t, groups, len(checks))
		requireEqual(t, groups, aliases.Resolve(checks))

		callerIDs := map[string]bool{}
		for i := range checks {
			callerIDs[checks[i].CorrelationID] = true
		}

		sent := map[string]bool{}
		for _, group := range groups {
			if sent[group.CorrelationID] {
				t.Fatalf("two groups have the ID %q", group.CorrelationID)
			}

			sent[group.CorrelationID] = true

			switch {
			case len(group.Members) == 1 && group.CorrelationID != checks[group.Members[0]].CorrelationID:
				t.Fatalf("group %+v doesn't keep its check's ID", group)
			case len(group.Members) > 1 && callerIDs[group.CorrelationID]:
				t.Fatalf("merged group %+v has a caller's ID", group)
			}
		}
	})
}
