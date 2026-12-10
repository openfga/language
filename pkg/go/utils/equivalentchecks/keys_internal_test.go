package equivalentchecks

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestAppendCanonicalRejectsWhatMarshalNeverWrites covers the checks appendCanonical makes
// on its input, which json.Marshal's output always passes.
func TestAppendCanonicalRejectsWhatMarshalNeverWrites(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		input     string
		useNumber bool
		depth     int
	}{
		"too deep":                           {"1", true, maxDepth + 1},
		"no value":                           {"", true, 0},
		"a float64 instead of a json.Number": {"1", false, 0},
		"a number too large in a list":       {"[1e400]", true, 0},
		"a list cut short":                   {"[1", true, 0},
		"an object key that isn't a string":  {"{1}", true, 0},
		"an object cut short":                {"{", true, 0},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			decoder := json.NewDecoder(strings.NewReader(test.input))
			if test.useNumber {
				decoder.UseNumber()
			}

			if key, ok := appendCanonical(nil, decoder, test.depth); ok {
				t.Fatalf("got key %q, want false", key)
			}
		})
	}
}
