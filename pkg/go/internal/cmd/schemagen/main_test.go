package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	schemasDir   = filepath.Join("..", "..", "..", "..", "..", "schemas")
	storefileDir = filepath.Join("..", "..", "..", "storefile")
)

// TestSchemasAreUpToDate fails when a checked in schema doesn't match what the
// generator produces from the current API definitions and store file types.
func TestSchemasAreUpToDate(t *testing.T) {
	t.Parallel()

	schemas, err := generateSchemas(storefileDir)
	require.NoError(t, err)
	require.Len(t, schemas, 3)

	for name, want := range schemas {
		got, err := os.ReadFile(filepath.Join(schemasDir, name))
		require.NoError(t, err)

		if strings.ReplaceAll(string(got), "\r\n", "\n") != string(want) {
			t.Fatalf("schemas/%s is out of date, run `make generate-schemas`. Generated schema:\n%s", name, want)
		}
	}
}

func generated(t *testing.T) map[string]any {
	t.Helper()

	data, err := authorizationModelSchema()
	require.NoError(t, err)

	var schema map[string]any
	require.NoError(t, json.Unmarshal(data, &schema))

	return schema
}

func definition(t *testing.T, schema map[string]any, name string) map[string]any {
	t.Helper()

	definitions, ok := schema["definitions"].(map[string]any)
	require.True(t, ok)

	def, ok := definitions[name].(map[string]any)
	require.True(t, ok, "missing definition %s", name)

	return def
}

func TestRootRequiresSchemaVersionButNotID(t *testing.T) {
	t.Parallel()

	schema := generated(t)
	require.Equal(t, []any{"schema_version"}, schema["required"])

	properties, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, properties, "type_definitions")
	// The API sets json_name to the snake_case name, so protojson rejects typeDefinitions.
	require.NotContains(t, properties, "typeDefinitions")
}

func TestUsersetSetsExactlyOneRewrite(t *testing.T) {
	t.Parallel()

	userset := definition(t, generated(t), "userset")
	require.InDelta(t, 1, userset["minProperties"], 0)
	require.InDelta(t, 1, userset["maxProperties"], 0)
	require.Equal(t, false, userset["additionalProperties"])
}

func TestUsersetRewritesAreNotNullable(t *testing.T) {
	t.Parallel()

	userset := definition(t, generated(t), "userset")
	properties, ok := userset["properties"].(map[string]any)
	require.True(t, ok)

	// {"intersection": null} reads as an empty userset, so the selected rewrite can't be null.
	for name, property := range properties {
		require.Contains(t, property, "$ref", name)
		require.NotContains(t, property, "anyOf", name)
	}
}

func TestTupleToUsersetOnlyTakesTheJSONName(t *testing.T) {
	t.Parallel()

	// fga model write and the JS transformer only read computedUserset.
	ttu := definition(t, generated(t), "tupleToUserset")
	require.Equal(t, []any{"tupleset", "computedUserset"}, ttu["required"])

	properties, ok := ttu["properties"].(map[string]any)
	require.True(t, ok)
	require.NotContains(t, properties, "computed_userset")
}

func TestFieldsTheAPIMarksRequiredAreRequired(t *testing.T) {
	t.Parallel()

	schema := generated(t)
	require.Contains(t, definition(t, schema, "condition")["required"], "expression")
	require.Contains(t, definition(t, schema, "conditionParamTypeRef")["required"], "type_name")
}

func TestRequiredListsNeedAnItem(t *testing.T) {
	t.Parallel()

	usersets := definition(t, generated(t), "usersets")
	properties, ok := usersets["properties"].(map[string]any)
	require.True(t, ok)

	child, ok := properties["child"].(map[string]any)
	require.True(t, ok)
	require.InDelta(t, 1, child["minItems"], 0)
}

func TestRelationReferenceAllowsOneOfRelationAndWildcard(t *testing.T) {
	t.Parallel()

	ref := definition(t, generated(t), "relationReference")
	require.Equal(t, []any{"type"}, ref["required"])
	require.Contains(t, ref["allOf"], map[string]any{"not": map[string]any{"anyOf": []any{
		map[string]any{"required": []any{"relation", "wildcard"}},
	}}})
}

func TestIgnoreEmptyPatternsAcceptAnEmptyString(t *testing.T) {
	t.Parallel()

	metadata := definition(t, generated(t), "metadata")
	properties, ok := metadata["properties"].(map[string]any)
	require.True(t, ok)

	module, ok := properties["module"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "string", module["type"])
	require.Len(t, module["anyOf"], 2)
}

func TestUsersetsRequireTheirChildren(t *testing.T) {
	t.Parallel()

	usersets := definition(t, generated(t), "usersets")
	require.Equal(t, []any{"child"}, usersets["required"])
}
