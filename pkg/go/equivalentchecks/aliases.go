package equivalentchecks

import (
	"maps"
	"slices"
)

// Aliases knows where every relation of an authorization model ends after following its
// aliases. Make it once per model with NewAliases and keep it: Resolve only reads it, so
// it's safe for concurrent use.
type Aliases struct {
	// types maps each type to its relations. A relation maps to nil if its chain of aliases
	// loops or points to a missing relation.
	types map[string]map[string]*resolvedRelation
}

// NewAliases reads an authorization model in its JSON form, as the API returns it, and
// works out where every relation ends after following its aliases. Do this once per model.
//
// It reads only type_definitions[].type and type_definitions[].relations, where each
// relation is a userset with this, computedUserset, tupleToUserset, union, intersection
// or difference. Keys must match exactly, so "Type" isn't type. Other keys are ignored,
// a key set to null counts as absent, and a key that appears twice keeps its last value.
// If a type is defined twice, the last definition is used. It returns an error if modelJSON
// isn't a JSON object, if a type definition has no type, or if a field it reads has the
// wrong JSON type.
func NewAliases(modelJSON []byte) (*Aliases, error) {
	definitions, err := readTypeDefinitions(modelJSON)
	if err != nil {
		return nil, err
	}

	types := make(map[string]map[string]*resolvedRelation, len(definitions))
	for _, definition := range definitions {
		types[definition.name] = resolveAliases(definition.aliasTargets)
	}

	return &Aliases{types: types}, nil
}

// resolvedRelation is where a relation ends after following its aliases.
//
// The relations that end at the same final relation form a tree, with each relation
// under the one it aliases. A depth-first walk of the tree gives each relation a start
// when the walk reaches it, and an end when the walk has finished everything under it.
// So the relations under a relation, and only those, have a start in its [start, end).
//
// For example, with define owner: [user], define writer: owner, define admin: owner and
// define member: writer, the walk gives the numbers below. It takes the aliases of a
// relation in reverse name order, so writer comes before admin.
//
//	owner          [0, 4)
//	    writer     [1, 3)
//	        member [2, 3)
//	    admin      [3, 4)
//
// Following member's aliases reaches writer, because 1 <= 2 < 3, and owner, because
// 0 <= 2 < 4. It doesn't reach admin, because 2 isn't in [3, 4).
type resolvedRelation struct {
	final      string
	start, end int
}

// passesThrough reports whether following r's aliases reaches other.
func (r *resolvedRelation) passesThrough(other *resolvedRelation) bool {
	return other != nil && other.start <= r.start && r.start < other.end
}

// resolveAliases follows the aliases of every relation of a type. A relation maps to nil
// if its chain points to a missing relation or loops.
//
// Each relation that isn't an alias is a final relation. A depth-first walk of its tree
// of aliases numbers every relation in it, as described in resolvedRelation. A chain
// that points to a missing relation or loops never reaches a final relation, so its
// relations aren't in any tree and stay nil.
//
// Each relation is visited at most twice and nothing recurses, so a long chain can't make
// this slow or run out of stack.
func resolveAliases(aliasTargets map[string]string) map[string]*resolvedRelation {
	// Sorted, so map order can't change the numbering.
	names := slices.Sorted(maps.Keys(aliasTargets))

	resolved := make(map[string]*resolvedRelation, len(names))
	aliasedBy := map[string][]string{}
	finals := []string{}

	for _, name := range names {
		resolved[name] = nil

		if target := aliasTargets[name]; target != "" {
			aliasedBy[target] = append(aliasedBy[target], name)
		} else {
			finals = append(finals, name)
		}
	}

	// A relation stays on the stack until everything under it is done, so it's seen twice:
	// first to set its start, then its end. A relation aliases only one relation, so no
	// walk reaches a relation twice.
	starts := make(map[string]int, len(names))
	position := 0
	stack := []string{}

	for _, final := range finals {
		stack = append(stack, final)

		for len(stack) > 0 {
			name := stack[len(stack)-1]

			start, seen := starts[name]
			if !seen {
				starts[name] = position
				position++
				stack = append(stack, aliasedBy[name]...)

				continue
			}

			// Everything under it is done.
			stack = stack[:len(stack)-1]
			resolved[name] = &resolvedRelation{final: final, start: start, end: position}
		}
	}

	return resolved
}
