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

// benchmarkModel is a model shape that NewAliases and Resolve are benchmarked on.
type benchmarkModel struct {
	name                    string
	types, relationsPerType int

	// relation returns the userset of relation ri.
	relation func(i int) map[string]any
}

var benchmarkModels = []benchmarkModel{
	{"20 types x 10 relations", 20, 10, mixedRelation},
	{"200 types x 40 relations", 200, 40, mixedRelation},
	{"500 types x 100 relations", 500, 100, mixedRelation},
	{"a chain of 1000 aliases", 1, 1000, chainRelation},
	{"1000 aliases of one relation", 1, 1000, wideRelation},
}

func computedUserset(relation int) map[string]any {
	return map[string]any{"computedUserset": map[string]any{"relation": fmt.Sprintf("r%d", relation)}}
}

// mixedRelation repeats a direct relation or tuple-to-userset, a chain of three aliases of
// it, and a union with a computedUserset.
func mixedRelation(i int) map[string]any {
	switch {
	case i == 0:
		return map[string]any{"this": map[string]any{}}
	case i%5 == 0:
		return map[string]any{"tupleToUserset": map[string]any{
			"tupleset":        map[string]any{"relation": "r0"},
			"computedUserset": map[string]any{"relation": "r0"},
		}}
	case i%5 == 4:
		return map[string]any{"union": map[string]any{"child": []any{
			map[string]any{"this": map[string]any{}},
			computedUserset(i - 1),
		}}}
	default:
		return computedUserset(i - 1)
	}
}

// chainRelation makes ri an alias of ri-1, so the last relation ends a chain through all.
func chainRelation(i int) map[string]any {
	if i == 0 {
		return map[string]any{"this": map[string]any{}}
	}

	return computedUserset(i - 1)
}

// wideRelation makes every relation but r0 an alias of r0.
func wideRelation(i int) map[string]any {
	if i == 0 {
		return map[string]any{"this": map[string]any{}}
	}

	return computedUserset(0)
}

// json returns the model in the API's JSON form, with metadata, and the relations r0, r1
// and so on in the types type0, type1 and so on.
func (m benchmarkModel) json() []byte {
	definitions := []any{map[string]any{"type": "user"}}

	for typeIndex := range m.types {
		relations := map[string]any{}
		metadata := map[string]any{}

		for i := range m.relationsPerType {
			name := fmt.Sprintf("r%d", i)
			relations[name] = m.relation(i)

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
	for _, shape := range benchmarkModels {
		model := shape.json()

		b.Run(shape.name, func(b *testing.B) {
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
