package equivalentchecks

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// The model is read through maps, not structs, because encoding/json matches struct field
// names case-insensitively, and the JS and Python versions match keys exactly.

var (
	errNoModel = errors.New("equivalentchecks: the authorization model is null")
	errNoTypes = errors.New("equivalentchecks: the authorization model has no type_definitions " +
		"(for a ReadAuthorizationModel response, pass its authorization_model)")
)

// jsonObject is a JSON object's members by exact key. It's nil for null.
type jsonObject map[string]json.RawMessage

// typeDefinition is the part of a type definition NewAliases reads.
type typeDefinition struct {
	name string

	// relations are sorted by name.
	relations []relationDefinition
}

// relationDefinition is a relation and the relation it aliases, or "" if it isn't an alias.
type relationDefinition struct {
	name, aliasOf string
}

// readTypeDefinitions reads the type definitions of a model in its JSON form.
func readTypeDefinitions(modelJSON []byte) ([]typeDefinition, error) {
	var model jsonObject
	if err := json.Unmarshal(modelJSON, &model); err != nil {
		return nil, fmt.Errorf("equivalentchecks: can't read the authorization model: %w", err)
	}

	if model == nil {
		return nil, errNoModel
	}

	var definitions []jsonObject
	if err := decodeMember(model, "type_definitions", &definitions); err != nil {
		return nil, fmt.Errorf("equivalentchecks: can't read the authorization model: %w", err)
	}

	// Without types every check would be sent as is, so merging would be silently off.
	if len(definitions) == 0 {
		return nil, errNoTypes
	}

	result := make([]typeDefinition, 0, len(definitions))

	for i, definition := range definitions {
		read, err := readTypeDefinition(definition)
		if err != nil {
			return nil, fmt.Errorf("equivalentchecks: can't read type_definitions[%d]: %w", i, err)
		}

		// Missing, null and "" all read as "". No valid model has such a type.
		if read.name == "" {
			return nil, fmt.Errorf("equivalentchecks: type_definitions[%d] has no type", i)
		}

		result = append(result, read)
	}

	return result, nil
}

func readTypeDefinition(definition jsonObject) (typeDefinition, error) {
	var name string
	if err := decodeMember(definition, "type", &name); err != nil {
		return typeDefinition{}, err
	}

	var relations map[string]jsonObject
	if err := decodeMember(definition, "relations", &relations); err != nil {
		return typeDefinition{}, err
	}

	definitions := make([]relationDefinition, 0, len(relations))

	// Sorted, so a model with several errors always reports the same one, and the walk in
	// resolveAliases always numbers relations the same way.
	for _, relation := range slices.Sorted(maps.Keys(relations)) {
		target, err := aliasTarget(relations[relation])
		if err != nil {
			return typeDefinition{}, fmt.Errorf("relations[%q]: %w", relation, err)
		}

		definitions = append(definitions, relationDefinition{name: relation, aliasOf: target})
	}

	return typeDefinition{name: name, relations: definitions}, nil
}

// aliasTarget returns the relation an alias points to, or "" if the userset isn't a lone
// computedUserset on the same object. A union with one child isn't an alias.
func aliasTarget(userset jsonObject) (string, error) {
	var computedUserset jsonObject
	if err := decodeMember(userset, "computedUserset", &computedUserset); err != nil {
		return "", err
	}

	var object, relation string
	if err := decodeMember(computedUserset, "object", &object); err != nil {
		return "", err
	}

	if err := decodeMember(computedUserset, "relation", &relation); err != nil {
		return "", err
	}

	for _, key := range []string{"this", "tupleToUserset", "union", "intersection", "difference"} {
		if !isNull(userset[key]) {
			return "", nil
		}
	}

	if object != "" {
		return "", nil
	}

	return relation, nil
}

// decodeMember decodes the member with exactly this key into value. A missing or null
// member leaves value as it is.
func decodeMember(object jsonObject, key string, value any) error {
	member := object[key]
	if isNull(member) {
		return nil
	}

	if err := json.Unmarshal(member, value); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}

	return nil
}

// isNull reports whether a member is missing or null.
func isNull(member json.RawMessage) bool {
	return member == nil || string(member) == "null"
}
