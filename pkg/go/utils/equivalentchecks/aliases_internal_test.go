package equivalentchecks

import (
	"reflect"
	"testing"
)

func TestResolveAliases(t *testing.T) {
	t.Parallel()

	relations := resolveAliases(map[string]string{
		"owner":       "",
		"writer":      "owner",
		"admin":       "owner",
		"member":      "writer",
		"loopA":       "loopB",
		"loopB":       "loopA",
		"intoLoop":    "loopA",
		"broken":      "missing",
		"afterBroken": "broken",
	})

	want := map[string]relation{
		"owner":       {final: "owner"},
		"writer":      {aliasOf: "owner", final: "owner"},
		"admin":       {aliasOf: "owner", final: "owner"},
		"member":      {aliasOf: "writer", final: "owner"},
		"loopA":       {aliasOf: "loopB"},
		"loopB":       {aliasOf: "loopA"},
		"intoLoop":    {aliasOf: "loopA"},
		"broken":      {aliasOf: "missing"},
		"afterBroken": {aliasOf: "broken"},
	}
	if !reflect.DeepEqual(want, relations) {
		t.Fatalf("got %v, want %v", relations, want)
	}

	tests := []struct {
		from, target string
		want         bool
	}{
		{"member", "member", true},
		{"member", "writer", true},
		{"member", "owner", true},
		{"member", "admin", false},
		{"admin", "writer", false},
		{"owner", "writer", false},
	}

	for _, test := range tests {
		if got := reaches(relations, test.from, test.target); got != test.want {
			t.Fatalf("reaches(%s, %s) = %v, want %v", test.from, test.target, got, test.want)
		}
	}
}
