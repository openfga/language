package equivalentchecks_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/openfga/language/pkg/go/utils/equivalentchecks"
)

// minSharedCases is how many cases the file had when this test was last changed, so a
// truncated or partly read file fails while new cases don't need a change here.
const minSharedCases = 70

type sharedCases struct {
	Note  string       `json:"note"`
	Cases []sharedCase `json:"cases"`
}

type sharedCase struct {
	Name         string          `json:"name"`
	Model        json.RawMessage `json:"model"`
	Checks       []caseCheck     `json:"checks"`
	ExpectedSent []any           `json:"expected_sent"`
}

type caseCheck struct {
	ID               string         `json:"id"`
	User             string         `json:"user"`
	Relation         string         `json:"relation"`
	Object           string         `json:"object"`
	Context          map[string]any `json:"context"`
	ContextualTuples []caseTuple    `json:"contextual_tuples"`
}

type caseTuple struct {
	User      string         `json:"user"`
	Relation  string         `json:"relation"`
	Object    string         `json:"object"`
	Condition *caseCondition `json:"condition"`
}

type caseCondition struct {
	Name    string         `json:"name"`
	Context map[string]any `json:"context"`
}

// TestSharedCases runs the cases every SDK runs, from tests/data/equivalent-checks-cases.json.
func TestSharedCases(t *testing.T) {
	t.Parallel()

	file, err := os.Open("../../../../tests/data/equivalent-checks-cases.json")
	requireNoError(t, err)

	defer file.Close()

	// Numbers stay as written, so comparing a sent context to the expected one also checks
	// it's the first check's: 1.0 and 1 merge, but json.Number("1.0") != json.Number("1").
	decoder := json.NewDecoder(file)
	decoder.UseNumber()
	decoder.DisallowUnknownFields()

	var cases sharedCases
	requireNoError(t, decoder.Decode(&cases))

	if len(cases.Cases) < minSharedCases {
		t.Fatalf("got %d shared cases, want at least %d", len(cases.Cases), minSharedCases)
	}

	for _, testCase := range cases.Cases {
		t.Run(testCase.Name, func(t *testing.T) {
			t.Parallel()

			aliases, err := equivalentchecks.NewAliases(testCase.Model)
			requireNoError(t, err)

			checks := make([]equivalentchecks.Check, 0, len(testCase.Checks))
			for _, check := range testCase.Checks {
				checks = append(checks, check.toCheck())
			}

			groups := aliases.Resolve(checks)

			requireEveryCheckInOneGroup(t, groups, len(checks))

			sent := make([]any, 0, len(groups))
			for _, group := range groups {
				sent = append(sent, sentAsJSON(group, checks))
			}

			requireEqual(t, testCase.ExpectedSent, sent)
		})
	}
}

func (check caseCheck) toCheck() equivalentchecks.Check {
	var tuples []equivalentchecks.Tuple

	// A present but empty list stays a non-nil empty slice: it doesn't match no tuples.
	if check.ContextualTuples != nil {
		tuples = make([]equivalentchecks.Tuple, 0, len(check.ContextualTuples))

		for _, tuple := range check.ContextualTuples {
			var condition *equivalentchecks.Condition
			if tuple.Condition != nil {
				condition = &equivalentchecks.Condition{Name: tuple.Condition.Name, Context: tuple.Condition.Context}
			}

			tuples = append(tuples, equivalentchecks.Tuple{
				User:      tuple.User,
				Relation:  tuple.Relation,
				Object:    tuple.Object,
				Condition: condition,
			})
		}
	}

	return equivalentchecks.Check{
		CorrelationID:    check.ID,
		User:             check.User,
		Relation:         check.Relation,
		Object:           check.Object,
		Context:          check.Context,
		ContextualTuples: tuples,
	}
}

// sentAsJSON builds the check an SDK sends for a group, in the shape of expected_sent.
func sentAsJSON(group equivalentchecks.Group, checks []equivalentchecks.Check) map[string]any {
	first := checks[group.Members[0]]
	sent := map[string]any{
		"id":       group.CorrelationID,
		"user":     first.User,
		"relation": group.Relation,
		"object":   first.Object,
	}

	if first.Context != nil {
		sent["context"] = first.Context
	}

	if first.ContextualTuples != nil {
		tuples := make([]any, 0, len(first.ContextualTuples))
		for _, tuple := range first.ContextualTuples {
			tuples = append(tuples, tupleAsJSON(tuple))
		}

		sent["contextual_tuples"] = tuples
	}

	ids := make([]any, 0, len(group.Members))
	for _, member := range group.Members {
		ids = append(ids, checks[member].CorrelationID)
	}

	sent["for"] = ids

	return sent
}

func tupleAsJSON(tuple equivalentchecks.Tuple) map[string]any {
	result := map[string]any{"user": tuple.User, "relation": tuple.Relation, "object": tuple.Object}

	if tuple.Condition != nil {
		condition := map[string]any{"name": tuple.Condition.Name}
		if tuple.Condition.Context != nil {
			condition["context"] = tuple.Condition.Context
		}

		result["condition"] = condition
	}

	return result
}

// requireEveryCheckInOneGroup checks what an SDK relies on to copy answers back.
func requireEveryCheckInOneGroup(t *testing.T, groups []equivalentchecks.Group, checks int) {
	t.Helper()

	seen := make([]bool, checks)

	for _, group := range groups {
		switch {
		case len(group.Members) == 0:
			t.Fatalf("group %+v has no members", group)
		case !slices.IsSorted(group.Members):
			t.Fatalf("members aren't in ascending order: %v", group.Members)
		case group.AsIs && len(group.Members) != 1:
			t.Fatalf("a check sent as is is merged: %+v", group)
		}

		for _, member := range group.Members {
			if seen[member] {
				t.Fatalf("check %d is in two groups", member)
			}

			seen[member] = true
		}
	}

	if index := slices.Index(seen, false); index >= 0 {
		t.Fatalf("check %d isn't in any group", index)
	}
}
