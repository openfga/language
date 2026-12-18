package equivalentchecks

// Aliases holds where each relation of a model ends after following its aliases. Make it
// once per model with NewAliases; it's safe for concurrent use.
type Aliases struct {
	// types maps each type to its relations.
	types map[string]map[string]relation
}

// relation is one relation of a type.
type relation struct {
	// aliasOf is the relation it aliases, or "" if it isn't an alias.
	aliasOf string

	// final is where its chain of aliases ends, or "" if the chain loops or points to a
	// missing relation.
	final string
}

// NewAliases reads the JSON of an AuthorizationModel object, not of a ReadAuthorizationModel
// response. The package docs say what it reads and when it fails.
func NewAliases(modelJSON []byte) (*Aliases, error) {
	definitions, err := readTypeDefinitions(modelJSON)
	if err != nil {
		return nil, err
	}

	types := make(map[string]map[string]relation, len(definitions))
	for _, definition := range definitions {
		types[definition.name] = resolveAliases(definition.aliasTargets)
	}

	return &Aliases{types: types}, nil
}

// resolveAliases works out the final relation of every relation of a type. Each relation
// is followed once, so a long chain can't make this slow.
func resolveAliases(aliasTargets map[string]string) map[string]relation {
	const (
		onChain = iota + 1
		done
	)

	relations := make(map[string]relation, len(aliasTargets))
	state := make(map[string]int, len(aliasTargets))

	for name := range aliasTargets {
		var chain []string

		final := ""

		for current := name; ; {
			target, exists := aliasTargets[current]
			if !exists || state[current] == onChain {
				// A missing relation or a loop: the chain has no final relation.
				break
			}

			if state[current] == done {
				final = relations[current].final

				break
			}

			chain = append(chain, current)
			state[current] = onChain

			if target == "" {
				final = current

				break
			}

			current = target
		}

		for _, link := range chain {
			relations[link] = relation{aliasOf: aliasTargets[link], final: final}
			state[link] = done
		}
	}

	return relations
}

// reaches reports whether following the aliases of from, from included, reaches target.
// The walk ends because from must have a final relation.
func reaches(relations map[string]relation, from, target string) bool {
	for name := from; name != ""; name = relations[name].aliasOf {
		if name == target {
			return true
		}
	}

	return false
}
