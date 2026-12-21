package main

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/openfga/language/pkg/go/storefile"
	"github.com/openfga/language/pkg/go/validation"
)

func generatedJSON(t *testing.T, build func(string) ([]byte, error)) map[string]any {
	t.Helper()

	data, err := build(storefileDir)
	require.NoError(t, err)

	var schema map[string]any
	require.NoError(t, json.Unmarshal(data, &schema))

	return schema
}

func property(t *testing.T, schema map[string]any, name string) map[string]any {
	t.Helper()

	properties, ok := schema["properties"].(map[string]any)
	require.True(t, ok)

	prop, ok := properties[name].(map[string]any)
	require.True(t, ok, "missing property %s", name)

	return prop
}

// matches reports whether a value passes the pattern, allOf and anyOf
// constraints of a string schema, using Go's regexp.
func matches(t *testing.T, schema map[string]any, value string) bool {
	t.Helper()

	if p, ok := schema["pattern"].(string); ok && !regexp.MustCompile(p).MatchString(value) {
		return false
	}

	if allOf, ok := schema["allOf"].([]any); ok {
		for _, sub := range allOf {
			subSchema, ok := sub.(map[string]any)
			require.True(t, ok)

			if !matches(t, subSchema, value) {
				return false
			}
		}
	}

	if anyOf, ok := schema["anyOf"].([]any); ok {
		for _, sub := range anyOf {
			subSchema, ok := sub.(map[string]any)
			require.True(t, ok)

			if matches(t, subSchema, value) {
				return true
			}
		}

		return false
	}

	return true
}

// patterns collects every pattern in a schema.
func patterns(node any, found *[]string) {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			if p, ok := child.(string); ok && key == "pattern" {
				*found = append(*found, p)
			}

			patterns(child, found)
		}
	case []any:
		for _, child := range value {
			patterns(child, found)
		}
	}
}

func TestSchemaPatternsCompileWithGoRegexp(t *testing.T) {
	t.Parallel()

	schemas, err := generateSchemas(storefileDir)
	require.NoError(t, err)

	for name, data := range schemas {
		var schema any
		require.NoError(t, json.Unmarshal(data, &schema))

		found := []string{}
		patterns(schema, &found)

		for _, p := range found {
			_, err := regexp.Compile(p)
			require.NoError(t, err, "%s: %s", name, p)
		}
	}
}

func TestUserAndObjectFormatsAgreeWithTheValidator(t *testing.T) {
	t.Parallel()

	tuple := definition(t, generatedJSON(t, tuplesSchema), "tupleKey")
	user := property(t, tuple, "user")
	object := property(t, tuple, "object")

	values := []string{
		"user:anne", "user:*", "group:eng#member", "document:2021-budget", "folder:a/b.c|d+e@f",
		"user", "user:", ":anne", "user:anne#", "user:#member", "user anne:1", "group:*#member", "a:b",
		"document:" + strings.Repeat("x", 260), "group:" + strings.Repeat("x", 250) + "#member",
	}

	for _, value := range values {
		require.Equal(t, validation.ValidateUser(value), matches(t, user, value), "user %q", value)
		require.Equal(t, validation.ValidateObject(value), matches(t, object, value), "object %q", value)
	}
}

func TestTupleFormatsFollowTheValidationRules(t *testing.T) {
	t.Parallel()

	tuple := definition(t, generatedJSON(t, tuplesSchema), "tupleKey")
	require.Equal(t, "^"+string(validation.RuleRelation)+"$", property(t, tuple, "relation")["pattern"])
	require.Equal(t, []any{"user", "relation", "object"}, tuple["required"])

	condition := definition(t, generatedJSON(t, tuplesSchema), "relationshipCondition")
	require.Equal(t, "^"+string(validation.RuleCondition)+"$", property(t, condition, "name")["pattern"])
}

func TestTuplesFileIsAListOfTuples(t *testing.T) {
	t.Parallel()

	schema := generatedJSON(t, tuplesSchema)
	require.Equal(t, "array", schema["type"])
	require.Equal(t, map[string]any{"$ref": "#/definitions/tupleKey"}, schema["items"])
}

func TestCheckSetsExactlyOneUserAndObjectField(t *testing.T) {
	t.Parallel()

	check := definition(t, generatedJSON(t, storeSchema), "modelTestCheck")
	require.Equal(t, []any{"assertions"}, check["required"])
	require.Equal(t, []any{
		map[string]any{"oneOf": []any{
			map[string]any{"required": []any{"user"}},
			map[string]any{"required": []any{"users"}},
		}},
		map[string]any{"oneOf": []any{
			map[string]any{"required": []any{"object"}},
			map[string]any{"required": []any{"objects"}},
		}},
	}, check["allOf"])

	users := property(t, check, "users")
	require.InDelta(t, 1, users["minItems"], 0)
	require.Contains(t, users["items"], "anyOf")

	objects := property(t, check, "objects")
	require.InDelta(t, 1, objects["minItems"], 0)
	require.Contains(t, objects["items"], "allOf")
}

func TestStoreFieldsUseTheDocComments(t *testing.T) {
	t.Parallel()

	store := generatedJSON(t, storeSchema)
	require.Equal(t, "The authorization model, takes precedence over model_file.", property(t, store, "model")["description"])

	check := definition(t, store, "modelTestCheck")
	require.Equal(t, "Several users to run the same assertions for.", property(t, check, "users")["description"])
}

func TestFieldRulesNameRealFields(t *testing.T) {
	t.Parallel()

	types := map[string]reflect.Type{}
	for _, value := range []any{
		storefile.StoreData{}, storefile.ModelTest{}, storefile.ModelTestCheck{}, storefile.ModelTestListObjects{},
		storefile.ModelTestListUsers{}, storefile.ModelTestListUsersAssertion{}, storefile.TupleKey{},
		storefile.RelationshipCondition{}, storefile.UserTypeFilter{},
	} {
		typ := reflect.TypeOf(value)
		types[typ.Name()] = typ
	}

	for key := range fieldRules {
		typeName, fieldName, _ := strings.Cut(key, ".")
		typ, ok := types[typeName]
		require.True(t, ok, key)

		_, ok = typ.FieldByName(fieldName)
		require.True(t, ok, key)
	}
}
