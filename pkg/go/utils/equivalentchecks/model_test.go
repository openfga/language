package equivalentchecks_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/openfga/language/pkg/go/utils/equivalentchecks"
)

// resolveViewerAndCanView resolves a viewer check and a can_view check on the same object.
func resolveViewerAndCanView(t *testing.T, model string) []equivalentchecks.Group {
	t.Helper()

	viewer := check("a", nil)
	viewer.Relation = "viewer"

	return newAliases(t, model).Resolve([]equivalentchecks.Check{viewer, check("b", nil)})
}

// TestModelKeysMustMatchExactly makes sure a key that differs only in case is ignored,
// as the JS and Python versions do. Decoding into a struct would read it as the
// lower-case key, since encoding/json ignores case there.
func TestModelKeysMustMatchExactly(t *testing.T) {
	t.Parallel()

	merged := []equivalentchecks.Group{group("merged-1", "viewer", 0, 1)}
	canViewIsFinal := []equivalentchecks.Group{group("a", "viewer", 0), group("b", "can_view", 1)}
	bothAsIs := []equivalentchecks.Group{asIs("a", "viewer", 0), asIs("b", "can_view", 1)}

	tests := []struct {
		name  string
		model string
		want  []equivalentchecks.Group
	}{
		{"ComputedUserset", modelWithCanView(`{"ComputedUserset": {"relation": "viewer"}}`), canViewIsFinal},
		{"Relation", modelWithCanView(`{"computedUserset": {"Relation": "viewer"}}`), canViewIsFinal},
		{"Object", modelWithCanView(`{"computedUserset": {"relation": "viewer", "Object": "parent"}}`), merged},
		{
			"Relations",
			`{"type_definitions": [{"type": "user"}, {"type": "document", "Relations": {
				"viewer": {"this": {}},
				"can_view": {"computedUserset": {"relation": "viewer"}}
			}}]}`,
			bothAsIs,
		},
	}

	// Each of these would stop can_view from being an alias if it were spelled right.
	for _, key := range []string{"This", "TupleToUserset", "Union", "Intersection", "Difference"} {
		tests = append(tests, struct {
			name  string
			model string
			want  []equivalentchecks.Group
		}{key, modelWithCanView(`{"computedUserset": {"relation": "viewer"}, "` + key + `": {}}`), merged})
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			requireEqual(t, test.want, resolveViewerAndCanView(t, test.model))
		})
	}

	t.Run("Type_Definitions", func(t *testing.T) {
		t.Parallel()

		aliases, err := equivalentchecks.NewAliases([]byte(`{"Type_Definitions": [{"type": "user"}]}`))
		if err == nil || !strings.Contains(err.Error(), "no type_definitions") || aliases != nil {
			t.Fatalf("got %v and error %v, want an error that there are no type_definitions", aliases, err)
		}
	})

	t.Run("Type", func(t *testing.T) {
		t.Parallel()

		aliases, err := equivalentchecks.NewAliases([]byte(`{"type_definitions": [{"Type": "document"}]}`))
		if err == nil || !strings.Contains(err.Error(), "type_definitions[0] has no type") || aliases != nil {
			t.Fatalf("got %v and error %v, want an error that type_definitions[0] has no type", aliases, err)
		}

		requireEqual(t, []equivalentchecks.Group{asIs("a", "viewer", 0), asIs("b", "can_view", 1)}, resolveViewerAndCanView(t,
			`{"type_definitions": [{"type": "user"}, {"type": "folder", "Type": "document", "relations": {
				"viewer": {"this": {}},
				"can_view": {"computedUserset": {"relation": "viewer"}}
			}}]}`))
	})
}

// TestARepeatedModelKeyKeepsItsLastValue matches JSON.parse in JS and json.loads in
// Python: the last value replaces the earlier one, it isn't merged with it.
func TestARepeatedModelKeyKeepsItsLastValue(t *testing.T) {
	t.Parallel()

	merged := []equivalentchecks.Group{group("merged-1", "viewer", 0, 1)}
	canViewIsFinal := []equivalentchecks.Group{group("a", "viewer", 0), group("b", "can_view", 1)}

	tests := []struct {
		name  string
		model string
		want  []equivalentchecks.Group
	}{
		{
			"computedUserset with an object, then without",
			modelWithCanView(`{"computedUserset": {"relation": "viewer", "object": "parent"}, "computedUserset": {"relation": "viewer"}}`),
			merged,
		},
		{
			"computedUserset, then null",
			modelWithCanView(`{"computedUserset": {"relation": "viewer"}, "computedUserset": null}`),
			canViewIsFinal,
		},
		{
			"type",
			`{"type_definitions": [{"type": "user"}, {"type": "folder", "type": "document", "relations": {
				"viewer": {"this": {}},
				"can_view": {"computedUserset": {"relation": "viewer"}}
			}}]}`,
			merged,
		},
		{
			"relations, the last without viewer",
			`{"type_definitions": [{"type": "user"}, {"type": "document",
				"relations": {"viewer": {"this": {}}},
				"relations": {"can_view": {"computedUserset": {"relation": "viewer"}}}
			}]}`,
			[]equivalentchecks.Group{asIs("a", "viewer", 0), asIs("b", "can_view", 1)},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			requireEqual(t, test.want, resolveViewerAndCanView(t, test.model))
		})
	}
}

// largeModel returns a model in the API's JSON form, with metadata, and relationsPerType
// relations in each type: a direct relation, then aliases, unions and tuple-to-usersets
// in turn.
func largeModel(types, relationsPerType int) []byte {
	definitions := []any{map[string]any{"type": "user"}}

	for typeIndex := range types {
		relations := map[string]any{}
		metadata := map[string]any{}

		for i := range relationsPerType {
			name := fmt.Sprintf("r%d", i)

			switch {
			case i == 0:
				relations[name] = map[string]any{"this": map[string]any{}}
			case i%3 == 1:
				relations[name] = map[string]any{"computedUserset": map[string]any{"relation": fmt.Sprintf("r%d", i-1)}}
			case i%3 == 2:
				relations[name] = map[string]any{"union": map[string]any{"child": []any{
					map[string]any{"this": map[string]any{}},
					map[string]any{"computedUserset": map[string]any{"relation": "r0"}},
				}}}
			default:
				relations[name] = map[string]any{"tupleToUserset": map[string]any{
					"tupleset":        map[string]any{"relation": "r0"},
					"computedUserset": map[string]any{"relation": "r0"},
				}}
			}

			metadata[name] = map[string]any{"directly_related_user_types": []any{
				map[string]any{"type": "user"},
				map[string]any{"type": "user", "wildcard": map[string]any{}},
			}}
		}

		definitions = append(definitions, map[string]any{
			"type":      fmt.Sprintf("type%d", typeIndex),
			"relations": relations,
			"metadata":  map[string]any{"relations": metadata},
		})
	}

	model, err := json.Marshal(map[string]any{"schema_version": "1.1", "type_definitions": definitions})
	if err != nil {
		panic(err)
	}

	return model
}

func BenchmarkNewAliases(b *testing.B) {
	for _, size := range []struct{ types, relationsPerType int }{{20, 10}, {200, 40}} {
		model := largeModel(size.types, size.relationsPerType)

		b.Run(fmt.Sprintf("%d types x %d relations", size.types, size.relationsPerType), func(b *testing.B) {
			b.SetBytes(int64(len(model)))
			b.ReportAllocs()

			for b.Loop() {
				if _, err := equivalentchecks.NewAliases(model); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
