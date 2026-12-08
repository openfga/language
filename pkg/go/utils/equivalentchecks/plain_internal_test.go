package equivalentchecks

import (
	"reflect"
	"testing"
)

// TestEveryValueCountsOnce pins what counts toward maxValues, so other ports can count
// the same way.
func TestEveryValueCountsOnce(t *testing.T) {
	t.Parallel()

	one := 1
	shared := []any{1}

	var noMap map[string]any

	tests := []struct {
		name    string
		context any
		values  int
	}{
		{"an empty object", map[string]any{}, 1},
		{"a member", map[string]any{"a": 1}, 2},
		{"null members", map[string]any{"a": nil, "b": noMap}, 3},
		{"a list and its elements", map[string]any{"a": []any{1, "x", true}}, 5},
		{"an empty list", map[string]any{"a": []any{}}, 2},
		{"an array", map[string]any{"a": [2]int{1, 2}}, 4},
		{"nested objects", map[string]any{"a": map[string]any{"b": map[string]any{}}}, 3},
		{"pointers count as what they hold", map[string]any{"a": &one, "b": &[]any{1}}, 4},
		{"a shared list counts each time it appears", map[string]any{"a": shared, "b": shared}, 5},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var walk plainWalk
			if !walk.isPlainJSON(reflect.ValueOf(test.context), 0) {
				t.Fatal("not plain JSON")
			}

			if walk.values != test.values {
				t.Fatalf("counted %d values, want %d", walk.values, test.values)
			}
		})
	}
}

// TestTheWalkStopsAfterMaxValues shows a context that expands exponentially costs a
// bounded walk: 2^50 values in JSON, but the walk stops at the first value over the cap.
func TestTheWalkStopsAfterMaxValues(t *testing.T) {
	t.Parallel()

	var value any = true
	for range 50 {
		value = []any{value, value}
	}

	var walk plainWalk
	if walk.isPlainJSON(reflect.ValueOf(map[string]any{"x": value}), 0) {
		t.Fatal("a context with 2^50 values was compared")
	}

	if walk.values != maxValues+1 {
		t.Fatalf("the walk visited %d values, want %d", walk.values, maxValues+1)
	}
}
