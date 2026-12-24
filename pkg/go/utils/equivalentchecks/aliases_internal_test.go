package equivalentchecks

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
)

func TestResolveAliases(t *testing.T) {
	t.Parallel()

	// Sorted by name, as readTypeDefinition gives them.
	relations := resolveAliases([]relationDefinition{
		{"admin", "owner"},
		{"afterBroken", "broken"},
		{"broken", "missing"},
		{"intoLoop", "loopA"},
		{"loopA", "loopB"},
		{"loopB", "loopA"},
		{"member", "writer"},
		{"owner", ""},
		{"writer", "owner"},
	})

	// The walk takes the aliases of a relation in reverse name order.
	want := map[string]relation{
		"owner":       {final: "owner", enter: 0, exit: 4},
		"writer":      {final: "owner", enter: 1, exit: 3},
		"member":      {final: "owner", enter: 2, exit: 3},
		"admin":       {final: "owner", enter: 3, exit: 4},
		"loopA":       {},
		"loopB":       {},
		"intoLoop":    {},
		"broken":      {},
		"afterBroken": {},
	}
	if !reflect.DeepEqual(want, relations) {
		t.Fatalf("got %v, want %v", relations, want)
	}

	tests := []struct {
		from, target string
		want         bool
	}{
		{"member", "member", true},
		{"member", "writer", true},
		{"member", "owner", true},
		{"member", "admin", false},
		{"admin", "writer", false},
		{"owner", "writer", false},
		// Relations without a final relation have an empty range, even one starting at 0.
		{"owner", "broken", false},
		{"member", "loopA", false},
	}

	for _, test := range tests {
		if got := reaches(relations[test.from], relations[test.target]); got != test.want {
			t.Fatalf("reaches(%s, %s) = %v, want %v", test.from, test.target, got, test.want)
		}
	}
}

// TestResolveAliasesMatchesWalkingEachChain compares the numbering with following each
// chain step by step, on random models with trees, loops and missing relations.
func TestResolveAliasesMatchesWalkingEachChain(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewPCG(1, 2))

	for range 50 {
		count := 1 + random.IntN(60)
		aliasOf := map[string]string{}
		definitions := make([]relationDefinition, 0, count)

		for i := range count {
			target := ""
			if choice := random.IntN(10); choice > 2 {
				// Relations up to count+4, so some are missing.
				target = fmt.Sprintf("r%02d", random.IntN(count+5))
			}

			name := fmt.Sprintf("r%02d", i)
			aliasOf[name] = target
			definitions = append(definitions, relationDefinition{name, target})
		}

		relations := resolveAliases(definitions)

		for _, from := range definitions {
			chain, final := walkChain(aliasOf, from.name)
			if relations[from.name].final != final {
				t.Fatalf("%v: %s has final %q, want %q", aliasOf, from.name, relations[from.name].final, final)
			}

			if final == "" {
				continue
			}

			for _, target := range definitions {
				if got, want := reaches(relations[from.name], relations[target.name]), chain[target.name]; got != want {
					t.Fatalf("%v: reaches(%s, %s) = %v, want %v", aliasOf, from.name, target.name, got, want)
				}
			}
		}
	}
}

// walkChain follows the aliases of from one step at a time, and returns the relations on
// the chain and its final relation, or "" if it loops or points to a missing relation.
func walkChain(aliasOf map[string]string, from string) (map[string]bool, string) {
	chain := map[string]bool{}

	for name := from; ; name = aliasOf[name] {
		target, exists := aliasOf[name]
		if !exists || chain[name] {
			return chain, ""
		}

		chain[name] = true

		if target == "" {
			return chain, name
		}
	}
}
