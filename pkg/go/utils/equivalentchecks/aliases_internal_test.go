package equivalentchecks

import (
	"reflect"
	"testing"
)

// TestTheAliasTreeExampleMatchesTheWalk keeps the example in the resolvedRelation comment
// true: it's the numbering this walk gives that model.
func TestTheAliasTreeExampleMatchesTheWalk(t *testing.T) {
	t.Parallel()

	aliases, err := NewAliases([]byte(`{"type_definitions": [{"type": "user"}, {"type": "document", "relations": {
		"owner": {"this": {}},
		"writer": {"computedUserset": {"relation": "owner"}},
		"admin": {"computedUserset": {"relation": "owner"}},
		"member": {"computedUserset": {"relation": "writer"}}
	}}]}`))
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]*resolvedRelation{
		"owner":  {final: "owner", start: 0, end: 4},
		"writer": {final: "owner", start: 1, end: 3},
		"member": {final: "owner", start: 2, end: 3},
		"admin":  {final: "owner", start: 3, end: 4},
	}

	if got := aliases.types["document"]; !reflect.DeepEqual(want, got) {
		for name, relation := range got {
			t.Logf("%-6s [%d, %d)", name, relation.start, relation.end)
		}

		t.Fatal("the walk no longer numbers the example as the resolvedRelation comment says")
	}
}
