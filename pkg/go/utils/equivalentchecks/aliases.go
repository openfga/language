package equivalentchecks

// Aliases holds where each relation of a model ends after following its aliases. Make it
// once per model with NewAliases; it's safe for concurrent use.
type Aliases struct {
	// types maps each type to its relations.
	types map[string]map[string]relation
}

// relation is one relation of a type.
type relation struct {
	// final is where its chain of aliases ends, or "" if the chain loops or points to a
	// missing relation.
	final string

	// Following the aliases of a relation with a final relation reaches this one exactly
	// when that relation's enter is in [enter, exit).
	enter, exit int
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
		types[definition.name] = resolveAliases(definition.relations)
	}

	return &Aliases{types: types}, nil
}

// resolveAliases finds each relation's final relation and numbers a walk of each alias
// tree, so reaches is two comparisons. It visits each relation twice and doesn't recurse.
func resolveAliases(definitions []relationDefinition) map[string]relation {
	relations := make(map[string]relation, len(definitions))
	aliasedBy := map[string][]string{}

	for _, definition := range definitions {
		relations[definition.name] = relation{}

		if definition.aliasOf != "" {
			aliasedBy[definition.aliasOf] = append(aliasedBy[definition.aliasOf], definition.name)
		}
	}

	// A step enters a relation, or exits it once every relation aliasing it is numbered.
	type step struct {
		name  string
		enter int
		exit  bool
	}

	var stack []step

	position := 0

	// Each tree starts at a relation that isn't an alias, so a chain that loops or points
	// to a missing relation is in no tree and keeps no final relation.
	for _, root := range definitions {
		if root.aliasOf != "" {
			continue
		}

		stack = append(stack, step{name: root.name})

		for len(stack) > 0 {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]

			if top.exit {
				relations[top.name] = relation{final: root.name, enter: top.enter, exit: position}

				continue
			}

			stack = append(stack, step{name: top.name, enter: position, exit: true})
			position++

			for _, alias := range aliasedBy[top.name] {
				stack = append(stack, step{name: alias})
			}
		}
	}

	return relations
}

// reaches reports whether following the aliases of from, from included, reaches target.
// From must have a final relation.
func reaches(from, target relation) bool {
	return target.enter <= from.enter && from.enter < target.exit
}
