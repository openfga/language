package equivalentchecks_test

import (
	"reflect"
	"testing"
)

// The module has no requirements, so its tests use only the standard library.

// requireEqual stops the test if got isn't deeply equal to want.
func requireEqual(t testing.TB, want, got any) {
	t.Helper()

	if !reflect.DeepEqual(want, got) {
		t.Fatalf("not equal\n got: %+v\nwant: %+v", got, want)
	}
}

// requireNoError stops the test if err isn't nil.
func requireNoError(t testing.TB, err error) {
	t.Helper()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
