package equivalentchecks_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/openfga/language/pkg/go/utils/equivalentchecks"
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
	requireNoError(t, err)

	return aliases
}

func check(id string, context map[string]any) equivalentchecks.Check {
	return equivalentchecks.Check{
		CorrelationID: id,
		User:          "user:anne",
		Relation:      "can_view",
		Object:        "document:1",
		Context:       context,
	}
}

func checkWithConditionContext(id string, context map[string]any) equivalentchecks.Check {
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

// celsius writes itself as a string, like "20C".
type celsius float64

func (c celsius) MarshalJSON() ([]byte, error) {
	return json.Marshal(strconv.FormatFloat(float64(c), 'f', -1, 64) + "C")
}

// tag writes itself as text. It isn't a string, so json.Marshal calls MarshalText for keys too.
type tag int

func (t tag) MarshalText() ([]byte, error) {
	return []byte("tag-" + strconv.Itoa(int(t))), nil
}

var errEncoding = errors.New("can't encode")

// failsJSON and failsText can't be encoded.
type (
	failsJSON struct{}
	failsText int
)

func (failsJSON) MarshalJSON() ([]byte, error) { return nil, errEncoding }

func (failsText) MarshalText() ([]byte, error) { return nil, errEncoding }

func TestValuesThatCantBeEncodedAreNotMerged(t *testing.T) {
	t.Parallel()

	cycle := map[string]any{}
	cycle["self"] = cycle

	values := map[string]map[string]any{
		"NaN":                            {"x": math.NaN()},
		"infinity":                       {"x": math.Inf(-1)},
		"an invalid json.Number":         {"x": json.Number("1x")},
		"a complex number":               {"x": complex(1, 2)},
		"a channel":                      {"x": make(chan int)},
		"a function":                     {"x": func() {}},
		"a map cycle":                    cycle,
		"a map with bool keys":           {"x": map[bool]any{true: 1}},
		"a struct with a channel":        {"x": struct{ C chan int }{}},
		"a MarshalJSON error":            {"x": []any{failsJSON{}}},
		"a MarshalText error":            {"x": failsText(1)},
		"a MarshalText error in a key":   {"x": map[failsText]any{1: 1}},
		"invalid JSON from a RawMessage": {"x": json.RawMessage(`{`)},
	}

	aliases := newAliases(t, documentModel)
	simple := map[string]any{"x": 1}

	// The two checks with values that can be encoded still merge.
	expected := []equivalentchecks.Group{group("a", "viewer", 0), group("b", "viewer", 1), group("merged-1", "viewer", 2, 3)}

	for name, value := range values {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			groups := aliases.Resolve([]equivalentchecks.Check{
				check("a", value),
				check("b", value),
				check("c", simple),
				check("d", simple),
			})
			requireEqual(t, expected, groups)
		})

		t.Run(name+" in a condition", func(t *testing.T) {
			t.Parallel()

			groups := aliases.Resolve([]equivalentchecks.Check{
				checkWithConditionContext("a", value),
				checkWithConditionContext("b", value),
				checkWithConditionContext("c", simple),
				checkWithConditionContext("d", simple),
			})
			requireEqual(t, expected, groups)
		})
	}
}

// panicsJSON panics when it's encoded.
type panicsJSON struct{}

func (panicsJSON) MarshalJSON() ([]byte, error) { panic("can't encode") }

// TestAPanicWhileEncodingReachesTheCaller pins that Resolve doesn't recover the panic,
// which sending the context would hit too.
func TestAPanicWhileEncodingReachesTheCaller(t *testing.T) {
	t.Parallel()

	defer func() {
		if recover() == nil {
			t.Fatal("Resolve didn't panic")
		}
	}()

	newAliases(t, documentModel).Resolve([]equivalentchecks.Check{
		check("a", map[string]any{"x": panicsJSON{}}),
		check("b", nil),
	})
}

func TestAValueThatCantBeEncodedDoesNotStopOtherChecksMerging(t *testing.T) {
	t.Parallel()

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{
		check("a", map[string]any{"x": math.NaN()}),
		check("b", nil),
		checkWithConditionContext("c", map[string]any{"x": make(chan int)}),
		check("d", nil),
	})

	requireEqual(t, []equivalentchecks.Group{
		group("a", "viewer", 0),
		group("merged-1", "viewer", 1, 3),
		group("c", "viewer", 2),
	}, groups)
}

// Not parallel: AllocsPerRun changes GOMAXPROCS while it runs.
func TestOnlyComparesValuesOfChecksThatCouldMerge(t *testing.T) {
	aliases := newAliases(t, documentModel)
	allocations := func(checks []equivalentchecks.Check) int {
		return int(testing.AllocsPerRun(10, func() { aliases.Resolve(checks) }))
	}

	shared := func(context map[string]any) []equivalentchecks.Check {
		return []equivalentchecks.Check{check("a", context), checkWithConditionContext("b", context)}
	}

	unshared := func(context map[string]any) []equivalentchecks.Check {
		otherUser := check("b", context)
		otherUser.User = "user:bob"
		otherRelation := checkWithConditionContext("c", context)
		otherRelation.Relation = "unknown"
		repeatedAsIs := otherRelation
		repeatedAsIs.CorrelationID = "d"

		return []equivalentchecks.Check{check("a", context), otherUser, otherRelation, repeatedAsIs}
	}

	small := map[string]any{"x": 1}
	large := make(map[string]any, 1000)

	for i := range 1000 {
		large[strconv.Itoa(i)] = []any{i, "value"}
	}

	// Comparing a large context allocates more, so the size of the values of checks that
	// can't merge with another must not change how much Resolve allocates.
	if fewer, more := allocations(shared(small)), allocations(shared(large)); fewer >= more {
		t.Fatalf("comparing a large context made %d allocations, a small one %d", more, fewer)
	}

	requireEqual(t, allocations(unshared(small)), allocations(unshared(large)))
}

func TestInvalidUTF8InAnIdentityIsSentAsIs(t *testing.T) {
	t.Parallel()

	withTuple := func(id string, change func(*equivalentchecks.Tuple)) equivalentchecks.Check {
		c := checkWithConditionContext(id, nil)
		change(&c.ContextualTuples[0])

		return c
	}

	tests := map[string]func(id string) equivalentchecks.Check{
		"user": func(id string) equivalentchecks.Check {
			c := check(id, nil)
			c.User = "user:\xff"

			return c
		},
		"relation": func(id string) equivalentchecks.Check {
			c := check(id, nil)
			c.Relation = "can_view\xff"

			return c
		},
		"object": func(id string) equivalentchecks.Check {
			c := check(id, nil)
			c.Object = "document:\xff"

			return c
		},
		"contextual tuple user": func(id string) equivalentchecks.Check {
			return withTuple(id, func(tuple *equivalentchecks.Tuple) { tuple.User = "user:\xff" })
		},
		"contextual tuple relation": func(id string) equivalentchecks.Check {
			return withTuple(id, func(tuple *equivalentchecks.Tuple) { tuple.Relation = "viewer\xff" })
		},
		"contextual tuple object": func(id string) equivalentchecks.Check {
			return withTuple(id, func(tuple *equivalentchecks.Tuple) { tuple.Object = "document:\xff" })
		},
		"condition name": func(id string) equivalentchecks.Check {
			return withTuple(id, func(tuple *equivalentchecks.Tuple) { tuple.Condition.Name = "c\xff" })
		},
	}

	aliases := newAliases(t, documentModel)

	for name, newCheck := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			a, b := newCheck("a"), newCheck("b")
			groups := aliases.Resolve([]equivalentchecks.Check{a, b, check("c", nil), check("d", nil)})

			requireEqual(t, []equivalentchecks.Group{
				asIs("a", a.Relation, 0),
				asIs("b", b.Relation, 1),
				group("merged-1", "viewer", 2, 3),
			}, groups)
		})
	}
}

// Both reach the server as document:U+FFFD, so this is a userset on the same object
// whose relation is the one asked for.
func TestAUsersetOnTheSameObjectAfterEncodingIsSentAsIs(t *testing.T) {
	t.Parallel()

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{{
		CorrelationID: "a",
		User:          "document:\xff#can_view",
		Relation:      "can_view",
		Object:        "document:\xfe",
	}})

	requireEqual(t, []equivalentchecks.Group{asIs("a", "can_view", 0)}, groups)
}

// Both users reach the server as user:U+FFFD, so the tuples repeat a user, relation and
// object, and the server's answer could depend on their order.
func TestContextualTuplesThatRepeatAfterEncodingAreSentAsIs(t *testing.T) {
	t.Parallel()

	tuple := func(user, condition string) equivalentchecks.Tuple {
		return equivalentchecks.Tuple{
			User:      user,
			Relation:  "viewer",
			Object:    "document:1",
			Condition: &equivalentchecks.Condition{Name: condition},
		}
	}

	first := check("a", nil)
	first.ContextualTuples = []equivalentchecks.Tuple{tuple("user:\xff", "c1"), tuple("user:\xfe", "c2")}
	second := check("b", nil)
	second.ContextualTuples = []equivalentchecks.Tuple{tuple("user:\xfe", "c2"), tuple("user:\xff", "c1")}

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{first, second})

	requireEqual(t, []equivalentchecks.Group{asIs("a", "can_view", 0), asIs("b", "can_view", 1)}, groups)
}

func TestContextsAreComparedByTheirJSON(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		a, b  any
		merge bool
	}{
		{"int and float64", 1, 1.0, true},
		{"int64 and uint8", int64(7), uint8(7), true},
		{"float32 and float64", float32(1.5), 1.5, true},
		{"json.Number and float64", json.Number("1.5"), 1.5, true},
		{"json.Number too big for a double", json.Number("1e400"), json.Number("1e400"), true},
		{"a struct and a map", struct{ X int }{1}, map[string]any{"X": 1}, true},
		{"a struct and a pointer to it", struct{ X int }{1}, &struct{ X int }{1}, true},
		{"time.Time and its text", at, "2026-01-01T00:00:00Z", true},
		{"[]byte and its base64", []byte("abc"), "YWJj", true},
		{"json.RawMessage and its value", json.RawMessage(` [1, 2] `), []any{1, 2}, true},
		{"a MarshalJSON method and its output", celsius(20), "20C", true},
		{"a MarshalText method and its output", tag(1), "tag-1", true},
		{"MarshalText keys and their text", map[tag]int{1: 1}, map[string]any{"tag-1": 1}, true},
		{"int keys and their text", map[int]any{1: "y"}, map[string]any{"1": "y"}, true},
		// json.Marshal writes invalid UTF-8 as U+FFFD. Before Go 1.27 it writes the escape
		// \ufffd, so it doesn't match U+FFFD itself. Either way it merges only if sent the same.
		{"different invalid UTF-8", "\xff", "\xfe", true},
		{"invalid UTF-8 and U+FFFD", "\xff", "\ufffd", sameJSON("\xff", "\ufffd")},
		{"json.Number 1 and 1.0", json.Number("1"), json.Number("1.0"), false},
		{"json.Number with an exponent", json.Number("15e-1"), 1.5, false},
		{"integers that are the same double", int64(9007199254740993), float64(9007199254740992), false},
		{"0 and -0", 0, math.Copysign(0, -1), false},
		{"0 and json.Number -0", 0, json.Number("-0"), false},
		{"true and 1", true, 1, false},
		{"a string and a number", "1", 1, false},
		{"null and 0", nil, 0, false},
		{"lists in a different order", []any{1, 2}, []any{2, 1}, false},
	}

	aliases := newAliases(t, documentModel)
	merged := []equivalentchecks.Group{group("merged-1", "viewer", 0, 1)}
	separate := []equivalentchecks.Group{group("a", "viewer", 0), group("b", "viewer", 1)}

	for _, test := range tests {
		want := separate
		if test.merge {
			want = merged
		}

		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			requireEqual(t, want, aliases.Resolve([]equivalentchecks.Check{
				check("a", map[string]any{"x": test.a}),
				check("b", map[string]any{"x": test.b}),
			}))
		})

		t.Run(test.name+" in a condition", func(t *testing.T) {
			t.Parallel()

			requireEqual(t, want, aliases.Resolve([]equivalentchecks.Check{
				checkWithConditionContext("a", map[string]any{"x": test.a}),
				checkWithConditionContext("b", map[string]any{"x": test.b}),
			}))
		})
	}
}

func TestValuesOfDifferentGoTypesAreComparedByTheirJSON(t *testing.T) {
	t.Parallel()

	type name string

	type attributes map[name]any

	one := 1
	value := func(v any) map[string]any { return map[string]any{"v": v} }

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{
		check("a", value(map[string]any{"x": 1, "list": []any{"a", 2}})),
		check("b", value(map[string]any{"x": 1.0, "list": []any{"a", json.Number("2")}})),
		check("c", value(&map[string]any{"x": int8(1), "list": [2]any{"a", uint(2)}})),
		check("d", value(attributes{"x": &one, "list": []any{name("a"), float32(2)}})),
		check("e", value(map[name]any{"list": []any{"a", 2}, "x": json.Number("1")})),
		check("f", value(map[string]int{"x": 1})),
	})

	requireEqual(t, []equivalentchecks.Group{group("merged-1", "viewer", 0, 1, 2, 3, 4), group("f", "viewer", 5)}, groups)
}

func TestNilIsNoContextAndATypedNilValueIsNull(t *testing.T) {
	t.Parallel()

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{
		check("a", nil),
		check("b", nil),
		check("c", map[string]any{}),
		checkWithConditionContext("d", nil),
		checkWithConditionContext("e", nil),
		checkWithConditionContext("f", map[string]any{}),
		check("g", map[string]any{"x": nil}),
		check("h", map[string]any{"x": map[string]any(nil)}),
		check("i", map[string]any{"x": (*int)(nil)}),
	})

	requireEqual(t, []equivalentchecks.Group{
		group("merged-1", "viewer", 0, 1),
		group("c", "viewer", 2),
		group("merged-2", "viewer", 3, 4),
		group("f", "viewer", 5),
		group("merged-3", "viewer", 6, 7, 8),
	}, groups)
}

func TestNoContextualTuplesDontMatchAnEmptyList(t *testing.T) {
	t.Parallel()

	empty := check("b", nil)
	empty.ContextualTuples = []equivalentchecks.Tuple{}
	alsoEmpty := check("c", nil)
	alsoEmpty.ContextualTuples = []equivalentchecks.Tuple{}

	groups := newAliases(t, documentModel).Resolve([]equivalentchecks.Check{check("a", nil), empty, alsoEmpty})

	requireEqual(t, []equivalentchecks.Group{group("a", "viewer", 0), group("merged-1", "viewer", 1, 2)}, groups)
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
	requireNoError(t, err)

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

	requireEqual(t, []equivalentchecks.Group{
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
		// The walk gives editor [0, 2), owner [2, 6), writer [3, 5) and admin [5, 6), so in
		// these two the relation checked starts where the userset's range ends.
		{"userset on a branch that ends where the check starts", "document:1#writer", "admin", "owner"},
		{"userset in the tree just before", "document:1#editor", "owner", "owner"},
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

			requireEqual(t, []equivalentchecks.Group{expected}, groups)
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
			requireEqual(t, []equivalentchecks.Group{group("a", "viewer", 0), group("b", "can_view", 1)}, groups)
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
	requireEqual(t, []equivalentchecks.Group{group("merged-1", "viewer", 0, 1)}, groups)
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

	requireEqual(t, expected, newAliases(t, model).Resolve(checks))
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
	requireEqual(t, []equivalentchecks.Group{group("a", "viewer", 0)}, groups)
}

// checksForEveryRule returns new checks, with new values, that hit every rule.
func checksForEveryRule() []equivalentchecks.Check {
	withTuples := func(id string, tuples ...equivalentchecks.Tuple) equivalentchecks.Check {
		c := check(id, map[string]any{"list": []any{1, "a", map[string]any{"b": true}}})
		c.ContextualTuples = tuples

		return c
	}

	tuple := func(object string, context map[string]any) equivalentchecks.Tuple {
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

	if len(groups) != 6 {
		t.Fatalf("got %d groups, want 6: %+v", len(groups), groups)
	}

	// NaN != NaN, so compare everything but the NaN check, whose context must still be
	// the same map.
	if nan := checks[3].Context; len(nan) != 1 || !math.IsNaN(nan["x"].(float64)) {
		t.Fatalf("the NaN context changed: %v", nan)
	}

	expected := checksForEveryRule()
	checks[3].Context, expected[3].Context = nil, nil
	requireEqual(t, expected, checks)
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
	if len(first) >= len(checks) {
		t.Fatalf("nothing merged: %d groups for %d checks", len(first), len(checks))
	}

	for range 20 {
		requireEqual(t, first, newAliases(t, model.String()).Resolve(checks))
	}
}

func TestResolveWithNoChecks(t *testing.T) {
	t.Parallel()

	aliases := newAliases(t, documentModel)

	for _, checks := range [][]equivalentchecks.Check{nil, {}} {
		if groups := aliases.Resolve(checks); len(groups) != 0 {
			t.Fatalf("got groups for no checks: %+v", groups)
		}
	}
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
		"no type":                    `{"type_definitions": [{"relations": {"viewer": {"this": {}}}}]}`,
		"an empty type":              `{"type_definitions": [{"type": ""}]}`,
		"a null type":                `{"type_definitions": [{"type": null}]}`,
		"a null type definition":     `{"type_definitions": [null]}`,
		"relations list":             `{"type_definitions": [{"type": "document", "relations": []}]}`,
		"a computedUserset string":   `{"type_definitions": [{"type": "document", "relations": {"a": {"computedUserset": "b"}}}]}`,
		"a computedUserset object that isn't a string":   `{"type_definitions": [{"type": "document", "relations": {"a": {"computedUserset": {"object": 1, "relation": "b"}}}}]}`,
		"a computedUserset relation that isn't a string": `{"type_definitions": [{"type": "document", "relations": {"a": {"computedUserset": {"relation": 1}}}}]}`,
	}

	for name, model := range models {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			aliases, err := equivalentchecks.NewAliases([]byte(model))
			if err == nil || aliases != nil {
				t.Fatalf("got %v and error %v, want an error", aliases, err)
			}
		})
	}
}

func TestNewAliasesNamesTheTypeDefinitionWithoutAType(t *testing.T) {
	t.Parallel()

	_, err := equivalentchecks.NewAliases([]byte(`{"type_definitions": [{"type": "user"}, {"relations": {}}]}`))
	if err == nil || !strings.Contains(err.Error(), "type_definitions[1] has no type") {
		t.Fatalf("got error %v, want one naming type_definitions[1]", err)
	}
}

// TestNewAliasesRejectsAModelWithoutTypeDefinitions makes sure merging can't be silently
// off, as it would be if every check were sent as is.
func TestNewAliasesRejectsAModelWithoutTypeDefinitions(t *testing.T) {
	t.Parallel()

	models := map[string]string{
		"an empty object":                    `{}`,
		"null type_definitions":              `{"type_definitions": null}`,
		"empty type_definitions":             `{"type_definitions": []}`,
		"a ReadAuthorizationModel response":  `{"authorization_model": ` + documentModel + `}`,
		"a model with only its other fields": `{"id": "01J", "schema_version": "1.1", "conditions": {}}`,
	}

	for name, model := range models {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			aliases, err := equivalentchecks.NewAliases([]byte(model))
			if err == nil || !strings.Contains(err.Error(), "no type_definitions") || aliases != nil {
				t.Fatalf("got %v and error %v, want an error that there are no type_definitions", aliases, err)
			}
		})
	}
}

func TestTheZeroAliasesSendsEverythingAsIs(t *testing.T) {
	t.Parallel()

	var aliases equivalentchecks.Aliases

	groups := aliases.Resolve([]equivalentchecks.Check{check("a", nil)})
	requireEqual(t, []equivalentchecks.Group{asIs("a", "can_view", 0)}, groups)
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
		var context map[string]any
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

// benchmarkChecks returns count checks on a benchmark model. Every other user is a userset
// on the same object, so its check follows the chain of the relation checked.
func benchmarkChecks(shape benchmarkModel, count int) []equivalentchecks.Check {
	checks := make([]equivalentchecks.Check, 0, count)

	for i := range count {
		object := fmt.Sprintf("type%d:%d", i%shape.types, i/shape.types%4)

		user := fmt.Sprintf("user:%d", i/8)
		if i%2 == 1 {
			user = fmt.Sprintf("%s#r%d", object, i*13%shape.relationsPerType)
		}

		checks = append(checks, equivalentchecks.Check{
			CorrelationID: fmt.Sprintf("c%d", i),
			User:          user,
			Relation:      fmt.Sprintf("r%d", shape.relationsPerType-1-i*7%shape.relationsPerType),
			Object:        object,
		})
	}

	return checks
}

func BenchmarkResolveOnLargeModels(b *testing.B) {
	for _, shape := range benchmarkModels {
		aliases := newAliases(b, string(shape.json()))

		for _, count := range []int{50, 1000} {
			checks := benchmarkChecks(shape, count)

			b.Run(fmt.Sprintf("%s/%d checks", shape.name, count), func(b *testing.B) {
				b.ReportAllocs()

				for b.Loop() {
					aliases.Resolve(checks)
				}
			})
		}
	}
}

func TestACheckWithMoreThan100ContextualTuplesIsSentAsIs(t *testing.T) {
	t.Parallel()

	withTuples := func(id string, count int) equivalentchecks.Check {
		c := check(id, nil)
		for i := range count {
			c.ContextualTuples = append(c.ContextualTuples, equivalentchecks.Tuple{
				User: "user:anne", Relation: "viewer", Object: fmt.Sprintf("document:%d", i+2),
			})
		}

		return c
	}

	checks := []equivalentchecks.Check{withTuples("a", 100), withTuples("b", 100), withTuples("c", 101), withTuples("d", 101)}

	requireEqual(t, []equivalentchecks.Group{
		group("merged-1", "viewer", 0, 1),
		asIs("c", "can_view", 2),
		asIs("d", "can_view", 3),
	}, newAliases(t, documentModel).Resolve(checks))
}

// sameJSON reports whether json.Marshal writes a and b the same way.
func sameJSON(a, b any) bool {
	encodedA, errA := json.Marshal(a)
	encodedB, errB := json.Marshal(b)

	return errA == nil && errB == nil && string(encodedA) == string(encodedB)
}
