package equivalentchecks_test

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/openfga/language/pkg/go/equivalentchecks"
)

// documentModel is define viewer: [user] and define can_view: viewer.
const documentModel = `{
  "schema_version": "1.1",
  "type_definitions": [
    {"type": "user"},
    {
      "type": "document",
      "relations": {
        "viewer": {"this": {}},
        "can_view": {"computedUserset": {"object": "", "relation": "viewer"}}
      }
    }
  ]
}`

func newAliases(t testing.TB, model string) *equivalentchecks.Aliases {
	t.Helper()

	aliases, err := equivalentchecks.NewAliases([]byte(model))
	require.NoError(t, err)

	return aliases
}

func check(id string, context any) equivalentchecks.Check {
	return equivalentchecks.Check{
		CorrelationID: id,
		User:          "user:anne",
		Relation:      "can_view",
		Object:        "document:1",
		Context:       context,
	}
}

func checkWithConditionContext(id string, context any) equivalentchecks.Check {
	c := check(id, nil)
	c.ContextualTuples = []equivalentchecks.Tuple{{
		User:      "user:anne",
		Relation:  "viewer",
		Object:    "document:2",
		Condition: &equivalentchecks.Condition{Name: "c", Context: context},
	}}

	return c
}

func group(id, relation string, members ...int) equivalentchecks.Group {
	return equivalentchecks.Group{CorrelationID: id, Relation: relation, Members: members}
}

func asIs(id, relation string, member int) equivalentchecks.Group {
	return equivalentchecks.Group{CorrelationID: id, Relation: relation, Members: []int{member}, AsIs: true}
}

// nested returns depth objects, one inside the other, around the number 1.
func nested(depth int) any {
	var value any = 1
	for range depth {
		value = map[string]any{"k": value}
	}

	return value
}

func TestValuesThatCantBeComparedAreNotMerged(t *testing.T) {
	t.Parallel()

	cycle := map[string]any{}
	cycle["self"] = cycle

	values := map[string]any{
		"NaN":                         map[string]any{"x": math.NaN()},
		"infinity":                    map[string]any{"x": math.Inf(-1)},
		"a number too large":          map[string]any{"x": json.Number("1e400")},
		"a channel":                   map[string]any{"x": make(chan int)},
		"a function":                  map[string]any{"x": func() {}},
		"a cycle":                     cycle,
		"nesting deeper than 100":     nested(101),
		"a repeated key":              json.RawMessage(`{"x": 1, "x": 1}`),
		"a repeated key in a list":    map[string]any{"x": []any{json.RawMessage(`{"y": 1, "y": 2}`)}},
		"invalid JSON":                json.RawMessage(`{`),
		"a list at the top level":     []any{"x"},
		"a string at the top level":   "x",
		"a number at the top level":   1,
		"a boolean at the top level":  true,
		"a struct that isn't encoded": struct{ X chan int }{},
	}

	aliases := newAliases(t, documentModel)

	for name, value := range values {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			groups := aliases.Resolve([]equivalentchecks.Check{check("a", value), check("b", value)})
			require.Equal(t, []equivalentchecks.Group{group("a", "viewer", 0), group("b", "viewer", 1)}, groups)
		})

		t.Run(name+" in a condition", func(t *testing.T) {
			t.Parallel()

			groups := aliases.Resolve([]equivalentchecks.Check{
				checkWithConditionContext("a", value),
				checkWithConditionContext("b", value),
			})
			require.Equal(t, []equivalentchecks.Group{group("a", "viewer", 0), group("b", "viewer", 1)}, groups)
		})
	}
}

func TestNestingUpTo100IsCompared(t *testing.T) {
	t.Parallel()

	aliases := newAliases(t, documentModel)

	groups := aliases.Resolve([]equivalentchecks.Check{check("a", nested(100)), check("b", nested(100))})
	require.Equal(t, []equivalentchecks.Group{group("merged-1", "viewer", 0, 1)}, groups)

	groups = aliases.Resolve([]equivalentchecks.Check{check("a", nested(101)), check("b", nested(101))})
	require.Equal(t, []equivalentchecks.Group{group("a", "viewer", 0), group("b", "viewer", 1)}, groups)
}

func TestAValueThatCantBeComparedDoesNotStopOtherChecksMerging(t *testing.T) {
	t.Parallel()

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{
		check("a", map[string]any{"x": math.NaN()}),
		check("b", nil),
		checkWithConditionContext("c", make(chan int)),
		check("d", nil),
	})

	require.Equal(t, []equivalentchecks.Group{
		group("a", "viewer", 0),
		group("merged-1", "viewer", 1, 3),
		group("c", "viewer", 2),
	}, groups)
}

// mustNotBeEncoded fails the test if Resolve encodes it.
type mustNotBeEncoded struct {
	t *testing.T
}

func (value mustNotBeEncoded) MarshalJSON() ([]byte, error) {
	value.t.Error("the context of a check that can't merge with another was encoded")

	return []byte(`{}`), nil
}

func TestOnlyComparesValuesOfChecksThatCouldMerge(t *testing.T) {
	t.Parallel()

	value := mustNotBeEncoded{t}
	otherUser := check("b", value)
	otherUser.User = "user:bob"
	otherRelation := checkWithConditionContext("c", value)
	otherRelation.Relation = "unknown"
	repeatedAsIs := otherRelation
	repeatedAsIs.CorrelationID = "d"

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{
		check("a", value),
		otherUser,
		otherRelation,
		repeatedAsIs,
	})

	require.Equal(t, []equivalentchecks.Group{
		group("a", "viewer", 0),
		group("b", "viewer", 1),
		asIs("c", "unknown", 2),
		asIs("d", "unknown", 3),
	}, groups)
}

func TestNumbersCompareAsDoubles(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		a, b  any
		merge bool
	}{
		{"int and float64", 1, 1.0, true},
		{"int64 and uint8", int64(7), uint8(7), true},
		{"float32 and float64", float32(1.5), 1.5, true},
		{"json.Number and float64", json.Number("1.50"), 1.5, true},
		{"json.Number with an exponent", json.Number("15e-1"), 1.5, true},
		{"integers that are the same double", int64(9007199254740993), float64(9007199254740992), true},
		{"the largest uint64 and 2^64", uint64(math.MaxUint64), math.Ldexp(1, 64), true},
		// The server, like strconv.ParseFloat, reads a number too small for a double as 0.
		{"a number that underflows and 0", json.Number("1e-400"), 0, true},
		{"a negative number that underflows and -0", json.Number("-1e-400"), math.Copysign(0, -1), true},
		{"0 and -0", 0, math.Copysign(0, -1), false},
		{"0 and json.Number -0", 0, json.Number("-0"), false},
		{"true and 1", true, 1, false},
		{"a string and a number", "1", 1, false},
		{"null and 0", nil, 0, false},
	}

	aliases := newAliases(t, documentModel)

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			groups := aliases.Resolve([]equivalentchecks.Check{
				check("a", map[string]any{"x": test.a}),
				check("b", map[string]any{"x": test.b}),
			})

			if test.merge {
				require.Equal(t, []equivalentchecks.Group{group("merged-1", "viewer", 0, 1)}, groups)
			} else {
				require.Equal(t, []equivalentchecks.Group{group("a", "viewer", 0), group("b", "viewer", 1)}, groups)
			}
		})
	}
}

func TestContextIsComparedByItsJSONEncoding(t *testing.T) {
	t.Parallel()

	type context struct {
		X int    `json:"x"`
		Y string `json:"y,omitempty"`
	}

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{
		check("a", context{X: 1}),
		check("b", map[string]any{"x": 1}),
		check("c", &context{X: 1}),
		check("d", json.RawMessage(` { "x" : 1.0 } `)),
		check("e", map[string]int{"x": 1}),
	})

	require.Equal(t, []equivalentchecks.Group{group("merged-1", "viewer", 0, 1, 2, 3, 4)}, groups)
}

func TestContextThatEncodesToNullIsNoContext(t *testing.T) {
	t.Parallel()

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{
		check("a", nil),
		check("b", map[string]any(nil)),
		check("c", (*map[string]any)(nil)),
		check("d", json.RawMessage(`null`)),
		check("e", map[string]any{}),
		checkWithConditionContext("f", nil),
		checkWithConditionContext("g", map[string]any(nil)),
		checkWithConditionContext("h", map[string]any{}),
	})

	require.Equal(t, []equivalentchecks.Group{
		group("merged-1", "viewer", 0, 1, 2, 3),
		group("e", "viewer", 4),
		group("merged-2", "viewer", 5, 6),
		group("h", "viewer", 7),
	}, groups)
}

func TestNoContextualTuplesDontMatchAnEmptyList(t *testing.T) {
	t.Parallel()

	empty := check("b", nil)
	empty.ContextualTuples = []equivalentchecks.Tuple{}
	alsoEmpty := check("c", nil)
	alsoEmpty.ContextualTuples = []equivalentchecks.Tuple{}

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{check("a", nil), empty, alsoEmpty})

	require.Equal(t, []equivalentchecks.Group{group("a", "viewer", 0), group("merged-1", "viewer", 1, 2)}, groups)
}

func TestALongAliasChainIsResolved(t *testing.T) {
	t.Parallel()

	// r0 -> r1 -> ... -> r9999, far deeper than a recursive walk would want to go.
	const length = 10_000

	relations := make(map[string]any, length)
	for i := range length - 1 {
		relations[fmt.Sprintf("r%d", i)] = map[string]any{"computedUserset": map[string]any{"relation": fmt.Sprintf("r%d", i+1)}}
	}

	relations[fmt.Sprintf("r%d", length-1)] = map[string]any{"this": map[string]any{}}

	model, err := json.Marshal(map[string]any{
		"type_definitions": []any{
			map[string]any{"type": "user"},
			map[string]any{"type": "document", "relations": relations},
		},
	})
	require.NoError(t, err)

	userset := func(id, userRelation, relation string) equivalentchecks.Check {
		return equivalentchecks.Check{
			CorrelationID: id,
			User:          "document:1#" + userRelation,
			Relation:      relation,
			Object:        "document:1",
		}
	}

	first := check("a", nil)
	first.Relation = "r0"

	groups := newAliases(t, string(model)).Resolve([]equivalentchecks.Check{
		first,
		userset("b", "r5000", "r0"),
		userset("c", "r0", "r5000"),
	})

	require.Equal(t, []equivalentchecks.Group{
		group("a", "r9999", 0),
		asIs("b", "r0", 1),
		group("c", "r9999", 2),
	}, groups)
}

// aliasTreesModel has aliases listed before the relations they point to, two trees and a
// broken chain in the same type:
//
//	define member: writer
//	define writer: owner
//	define admin: owner
//	define owner: [user]
//	define can_edit: editor
//	define editor: [user]
//	define via_stale: stale
//	define stale: removed (missing)
const aliasTreesModel = `{
  "type_definitions": [
    {"type": "user"},
    {
      "type": "document",
      "relations": {
        "member": {"computedUserset": {"relation": "writer"}},
        "writer": {"computedUserset": {"relation": "owner"}},
        "admin": {"computedUserset": {"relation": "owner"}},
        "owner": {"this": {}},
        "can_edit": {"computedUserset": {"relation": "editor"}},
        "editor": {"this": {}},
        "via_stale": {"computedUserset": {"relation": "stale"}},
        "stale": {"computedUserset": {"relation": "removed"}}
      }
    }
  ]
}`

func TestSeveralAliasTrees(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		user     string
		relation string
		final    string // empty: sent as is
	}{
		{"alias listed before its target", "user:anne", "member", "owner"},
		{"second tree", "user:anne", "can_edit", "editor"},
		{"userset on a sibling branch", "document:1#admin", "writer", "owner"},
		{"userset on a sibling branch of a chain", "document:1#admin", "member", "owner"},
		{"userset under the relation checked", "document:1#member", "writer", "owner"},
		{"userset in the chain", "document:1#writer", "member", ""},
		{"userset is the relation checked", "document:1#writer", "writer", ""},
		{"userset is the final relation", "document:1#owner", "admin", ""},
		{"userset in another tree", "document:1#editor", "member", "owner"},
		{"check in another tree", "document:1#member", "can_edit", "editor"},
		{"userset in the chain on another object", "document:2#writer", "member", "owner"},
		{"alias of a broken chain", "user:anne", "via_stale", ""},
		{"broken chain", "user:anne", "stale", ""},
		{"userset on a broken chain", "document:1#stale", "member", "owner"},
	}

	aliases := newAliases(t, aliasTreesModel)

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			groups := aliases.Resolve([]equivalentchecks.Check{
				{CorrelationID: "a", User: test.user, Relation: test.relation, Object: "document:1"},
			})

			expected := group("a", test.final, 0)
			if test.final == "" {
				expected = asIs("a", test.relation, 0)
			}

			require.Equal(t, []equivalentchecks.Group{expected}, groups)
		})
	}
}

func modelWithCanView(canView string) string {
	return `{"type_definitions": [{"type": "user"}, {"type": "document", "relations": {
		"viewer": {"this": {}},
		"can_view": ` + canView + `
	}}]}`
}

func TestRewritesThatOnlyLookLikeAliasesAreNotFollowed(t *testing.T) {
	t.Parallel()

	rewrites := map[string]string{
		"a computedUserset with an object":   `{"computedUserset": {"object": "parent", "relation": "viewer"}}`,
		"a computedUserset with no relation": `{"computedUserset": {"object": ""}}`,
		"direct types and a computedUserset": `{"this": {}, "computedUserset": {"relation": "viewer"}}`,
		"a union with one child":             `{"union": {"child": [{"computedUserset": {"relation": "viewer"}}]}}`,
		"an intersection with one child":     `{"intersection": {"child": [{"computedUserset": {"relation": "viewer"}}]}}`,
		"a difference": `{"difference": {
			"base": {"computedUserset": {"relation": "viewer"}},
			"subtract": {"computedUserset": {"relation": "viewer"}}
		}}`,
		"a tupleToUserset": `{"tupleToUserset": {
			"tupleset": {"relation": "viewer"},
			"computedUserset": {"relation": "viewer"}
		}}`,
		"a null userset": `null`,
	}

	for name, rewrite := range rewrites {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			viewer := check("a", nil)
			viewer.Relation = "viewer"

			groups := newAliases(t, modelWithCanView(rewrite)).Resolve([]equivalentchecks.Check{viewer, check("b", nil)})
			require.Equal(t, []equivalentchecks.Group{group("a", "viewer", 0), group("b", "can_view", 1)}, groups)
		})
	}
}

func TestNullKeysCountAsAbsent(t *testing.T) {
	t.Parallel()

	model := modelWithCanView(`{
		"this": null,
		"computedUserset": {"object": null, "relation": "viewer"},
		"tupleToUserset": null,
		"union": null,
		"intersection": null,
		"difference": null
	}`)

	viewer := check("a", nil)
	viewer.Relation = "viewer"

	groups := newAliases(t, model).Resolve([]equivalentchecks.Check{viewer, check("b", nil)})
	require.Equal(t, []equivalentchecks.Group{group("merged-1", "viewer", 0, 1)}, groups)
}

func TestChainsThatLoopOrPointToAMissingRelationAreSentAsIs(t *testing.T) {
	t.Parallel()

	model := `{"type_definitions": [{"type": "user"}, {"type": "document", "relations": {
		"self": {"computedUserset": {"relation": "self"}},
		"ping": {"computedUserset": {"relation": "pong"}},
		"pong": {"computedUserset": {"relation": "ping"}},
		"to_loop": {"computedUserset": {"relation": "ping"}},
		"dangling": {"computedUserset": {"relation": "missing"}},
		"to_dangling": {"computedUserset": {"relation": "dangling"}}
	}}]}`

	relations := []string{"self", "ping", "pong", "to_loop", "dangling", "to_dangling"}
	checks := []equivalentchecks.Check{}
	expected := []equivalentchecks.Group{}

	for _, relation := range relations {
		for _, suffix := range []string{"", "-repeat"} {
			c := check(relation+suffix, nil)
			c.Relation = relation
			expected = append(expected, asIs(c.CorrelationID, relation, len(checks)))
			checks = append(checks, c)
		}
	}

	require.Equal(t, expected, newAliases(t, model).Resolve(checks))
}

func TestTheLastDefinitionOfATypeIsUsed(t *testing.T) {
	t.Parallel()

	model := `{"type_definitions": [
		{"type": "user"},
		{"type": "document", "relations": {"viewer": {"this": {}}}},
		{"type": "document", "relations": {
			"viewer": {"this": {}},
			"can_view": {"computedUserset": {"relation": "viewer"}}
		}}
	]}`

	groups := newAliases(t, model).Resolve([]equivalentchecks.Check{check("a", nil)})
	require.Equal(t, []equivalentchecks.Group{group("a", "viewer", 0)}, groups)
}

// checksForEveryRule returns new checks, with new values, that hit every rule.
func checksForEveryRule() []equivalentchecks.Check {
	withTuples := func(id string, tuples ...equivalentchecks.Tuple) equivalentchecks.Check {
		c := check(id, map[string]any{"list": []any{1, "a", map[string]any{"b": true}}})
		c.ContextualTuples = tuples

		return c
	}

	tuple := func(object string, context any) equivalentchecks.Tuple {
		return equivalentchecks.Tuple{
			User:      "user:anne",
			Relation:  "viewer",
			Object:    object,
			Condition: &equivalentchecks.Condition{Name: "c", Context: context},
		}
	}

	userset := check("userset", nil)
	userset.User = "document:1#viewer"

	unknown := check("unknown", nil)
	unknown.Object = "folder:1"

	return []equivalentchecks.Check{
		withTuples("a", tuple("document:2", map[string]any{"x": 1}), tuple("document:3", nil)),
		withTuples("b", tuple("document:3", nil), tuple("document:2", map[string]any{"x": 1.0})),
		withTuples("c", tuple("document:2", nil), tuple("document:2", nil)),
		check("d", map[string]any{"x": math.NaN()}),
		check("merged-1", nil),
		check("e", nil),
		userset,
		unknown,
	}
}

func TestResolveDoesNotChangeItsInput(t *testing.T) {
	t.Parallel()

	checks := checksForEveryRule()
	groups := newAliases(t, documentModel).Resolve(checks)

	require.Len(t, groups, 6)

	// NaN != NaN, so compare everything but the NaN check, whose context must still be
	// the same map.
	nan := checks[3].Context.(map[string]any)
	require.True(t, math.IsNaN(nan["x"].(float64)))
	require.Len(t, nan, 1)

	expected := checksForEveryRule()
	checks[3].Context, expected[3].Context = nil, nil
	require.Equal(t, expected, checks)
}

func TestResolveIsDeterministic(t *testing.T) {
	t.Parallel()

	var model strings.Builder

	model.WriteString(`{"type_definitions": [{"type": "user"}`)

	for typeIndex := range 5 {
		fmt.Fprintf(&model, `, {"type": "type%d", "relations": {"r0": {"this": {}}`, typeIndex)

		for i := 1; i < 30; i++ {
			fmt.Fprintf(&model, `, "r%d": {"computedUserset": {"relation": "r%d"}}`, i, i/2)
		}

		model.WriteString(`}}`)
	}

	model.WriteString(`]}`)

	checks := []equivalentchecks.Check{}

	for i := range 300 {
		checks = append(checks, equivalentchecks.Check{
			CorrelationID: fmt.Sprintf("c%d", i),
			User:          fmt.Sprintf("type%d:%d#r%d", i%3, i%2, i%7),
			Relation:      fmt.Sprintf("r%d", i%29),
			Object:        fmt.Sprintf("type%d:%d", i%5, i%2),
			Context:       map[string]any{"a": i % 2, "b": []any{"x", i % 3}},
		})
	}

	first := newAliases(t, model.String()).Resolve(checks)
	require.Less(t, len(first), len(checks))

	for range 20 {
		require.Equal(t, first, newAliases(t, model.String()).Resolve(checks))
	}
}

func TestResolveWithNoChecks(t *testing.T) {
	t.Parallel()

	aliases := newAliases(t, documentModel)

	require.Empty(t, aliases.Resolve(nil))
	require.Empty(t, aliases.Resolve([]equivalentchecks.Check{}))
}

func TestNewAliasesRejectsInvalidModels(t *testing.T) {
	t.Parallel()

	models := map[string]string{
		"empty":                      ``,
		"null":                       `null`,
		"a list":                     `[]`,
		"a string":                   `"model"`,
		"cut short":                  `{"type_definitions": [`,
		"two values":                 `{} {}`,
		"type_definitions object":    `{"type_definitions": {}}`,
		"a type that isn't a string": `{"type_definitions": [{"type": 1}]}`,
		"relations list":             `{"type_definitions": [{"type": "document", "relations": []}]}`,
		"a computedUserset string":   `{"type_definitions": [{"type": "document", "relations": {"a": {"computedUserset": "b"}}}]}`,
	}

	for name, model := range models {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			aliases, err := equivalentchecks.NewAliases([]byte(model))
			require.Error(t, err)
			require.Nil(t, aliases)
		})
	}
}

func TestAModelWithoutTypesSendsEverythingAsIs(t *testing.T) {
	t.Parallel()

	for _, model := range []string{`{}`, `{"type_definitions": []}`, `{"type_definitions": null}`} {
		groups := newAliases(t, model).Resolve([]equivalentchecks.Check{check("a", nil), check("b", nil)})
		require.Equal(t, []equivalentchecks.Group{asIs("a", "can_view", 0), asIs("b", "can_view", 1)}, groups, model)
	}
}

func TestTheZeroAliasesSendsEverythingAsIs(t *testing.T) {
	t.Parallel()

	var aliases equivalentchecks.Aliases

	groups := aliases.Resolve([]equivalentchecks.Check{check("a", nil)})
	require.Equal(t, []equivalentchecks.Group{asIs("a", "can_view", 0)}, groups)
}

func BenchmarkResolve(b *testing.B) {
	// Ten relations per type that end at four final relations, like the RFC's measurements.
	model := `{"type_definitions": [{"type": "user"}, {"type": "document", "relations": {
		"owner": {"this": {}},
		"editor": {"union": {"child": [{"this": {}}, {"computedUserset": {"relation": "owner"}}]}},
		"viewer": {"union": {"child": [{"this": {}}, {"computedUserset": {"relation": "editor"}}]}},
		"blocked": {"this": {}},
		"can_delete": {"computedUserset": {"relation": "owner"}},
		"can_change_owner": {"computedUserset": {"relation": "can_delete"}},
		"can_edit": {"computedUserset": {"relation": "editor"}},
		"can_comment": {"computedUserset": {"relation": "can_edit"}},
		"can_view": {"computedUserset": {"relation": "viewer"}},
		"can_share": {"computedUserset": {"relation": "can_view"}}
	}}]}`
	relations := []string{
		"owner", "editor", "viewer", "blocked", "can_delete",
		"can_change_owner", "can_edit", "can_comment", "can_view", "can_share",
	}

	checks := make([]equivalentchecks.Check, 0, 1000)
	for i := range 1000 {
		var context any
		if i%4 == 0 {
			context = map[string]any{"ip": "10.0.0.1", "time": json.Number("1735689600")}
		}

		checks = append(checks, equivalentchecks.Check{
			CorrelationID: fmt.Sprintf("c%d", i),
			User:          fmt.Sprintf("user:%d", i/40),
			Relation:      relations[i%len(relations)],
			Object:        fmt.Sprintf("document:%d", i/10%4),
			Context:       context,
		})
	}

	aliases := newAliases(b, model)

	b.ReportAllocs()

	for b.Loop() {
		aliases.Resolve(checks)
	}
}
