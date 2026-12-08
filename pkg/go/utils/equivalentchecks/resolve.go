package equivalentchecks

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// mergedIDPrefix starts the correlation ID of a merged group, followed by its number.
const mergedIDPrefix = "merged-"

// Check is one check of a BatchCheck call.
type Check struct {
	CorrelationID string
	User          string
	Relation      string
	Object        string

	// Context is nil, or a nil map or pointer, for no context. Otherwise it's compared by
	// its JSON encoding, and only a map with string keys holding plain JSON values can be
	// compared: nil, bools, numbers, json.Number, strings in valid UTF-8, and slices,
	// arrays, maps and pointers holding these. A check whose context holds anything else,
	// like a struct, time.Time, []byte, json.RawMessage or a type with a MarshalJSON or
	// MarshalText method, isn't merged. Nor is a context with more than 100,000 values in
	// all, counting the context itself and every member and list element at any depth.
	Context any

	// ContextualTuples is nil for no contextual tuples. A non-nil empty slice is an empty
	// list, which doesn't match nil.
	ContextualTuples []Tuple
}

// Tuple is a contextual tuple of a check.
type Tuple struct {
	User     string
	Relation string
	Object   string

	// Condition is nil for a tuple without a condition.
	Condition *Condition
}

// Condition is the condition of a contextual tuple.
type Condition struct {
	Name string

	// Context is compared like Check.Context.
	Context any
}

// Group is one check to send, and the checks its answer is copied to.
type Group struct {
	// CorrelationID is the ID to send. A group of one, and every check sent as is, keeps
	// the caller's ID. A merged group gets merged-1, merged-2 and so on, in the order of
	// the groups, skipping any ID a caller already uses.
	CorrelationID string

	// Relation is the relation to send: the final relation, or the caller's relation when
	// AsIs is true.
	Relation string

	// Members are the indexes of the checks in the group, in ascending order. The check at
	// Members[0] gives the user, object, context and contextual tuples to send.
	Members []int

	// AsIs is true for a check sent exactly as written: with the caller's relation and ID,
	// and never merged, not even with an exact repeat.
	AsIs bool
}

// checkKey is what checks must share before their context and contextual tuples are
// worth comparing.
type checkKey struct {
	final, user, object string
}

// groupKey is the same for checks that are certain to get the same answer.
type groupKey struct {
	checkKey

	context, contextualTuples string
}

// Resolve groups the checks that are certain to get the same answer. It returns one group
// per check to send, in the order of each group's first check, and every check is in
// exactly one group.
//
// Resolve doesn't change checks or a. It doesn't validate correlation IDs: they must be
// unique, or a merged group could get an ID a caller uses.
func (a *Aliases) Resolve(checks []Check) []Group {
	finals, asIs := a.finalRelations(checks)
	groups := groupChecks(checks, finals, asIs)
	setCorrelationIDs(groups, checks)

	return groups
}

// finalRelations returns the final relation of each check, and whether it's sent as is.
func (a *Aliases) finalRelations(checks []Check) ([]string, []bool) {
	finals := make([]string, len(checks))
	asIs := make([]bool, len(checks))

	for i := range checks {
		final, ok := a.finalRelation(&checks[i])
		finals[i], asIs[i] = final, !ok
	}

	return finals, asIs
}

// groupChecks puts each check in a group, without correlation IDs. Groups keep the order
// of their first check.
func groupChecks(checks []Check, finals []string, asIs []bool) []Group {
	// Comparing context and contextual tuples is the slow part, so it's only done for
	// checks that share a final relation, user and object with another check.
	shared := make(map[checkKey]int, len(checks))

	for i := range checks {
		if !asIs[i] {
			shared[checkKey{finals[i], checks[i].User, checks[i].Object}]++
		}
	}

	groups := make([]Group, 0, len(checks))
	// Where each group that other checks can join is in groups.
	positions := map[groupKey]int{}

	for i := range checks {
		check := &checks[i]
		if asIs[i] {
			groups = append(groups, Group{Relation: check.Relation, Members: []int{i}, AsIs: true})

			continue
		}

		key := checkKey{finals[i], check.User, check.Object}
		if shared[key] > 1 {
			// A check whose values can't be compared is a group of its own.
			if fullKey, ok := groupKeyOf(check, key); ok {
				if position, found := positions[fullKey]; found {
					groups[position].Members = append(groups[position].Members, i)

					continue
				}

				positions[fullKey] = len(groups)
			}
		}

		groups = append(groups, Group{Relation: key.final, Members: []int{i}})
	}

	return groups
}

func groupKeyOf(check *Check, key checkKey) (groupKey, bool) {
	context, ok := contextKey(check.Context)
	if !ok {
		return groupKey{}, false
	}

	contextualTuples, ok := contextualTuplesKey(check.ContextualTuples)
	if !ok {
		return groupKey{}, false
	}

	return groupKey{key, context, contextualTuples}, true
}

// setCorrelationIDs keeps the caller's ID for a group of one, and numbers merged groups in
// order, skipping IDs a caller uses, so a group's answer can't be taken for one check's.
func setCorrelationIDs(groups []Group, checks []Check) {
	// Only needed once a group merges.
	var callerIDs map[string]bool

	next := 1

	for i := range groups {
		group := &groups[i]
		if len(group.Members) == 1 {
			group.CorrelationID = checks[group.Members[0]].CorrelationID

			continue
		}

		if callerIDs == nil {
			callerIDs = make(map[string]bool, len(checks))
			for j := range checks {
				callerIDs[checks[j].CorrelationID] = true
			}
		}

		group.CorrelationID, next = mergedID(next, callerIDs)
	}
}

// mergedID returns the first merged-N, from N = next on, that no caller uses, and the
// number to try for the next merged group.
func mergedID(next int, callerIDs map[string]bool) (string, int) {
	for {
		id := mergedIDPrefix + strconv.Itoa(next)
		next++

		if !callerIDs[id] {
			return id, next
		}
	}
}

// finalRelation returns the relation to send a check with, or false to send it as is.
func (a *Aliases) finalRelation(check *Check) (string, bool) {
	if !validUTF8(check) {
		return "", false
	}

	objectType, objectID, ok := strings.Cut(check.Object, ":")
	relations, known := a.types[objectType]

	if !ok || !known {
		return "", false
	}

	resolved, known := relations[check.Relation]
	if !known || resolved == nil {
		return "", false
	}

	userType, userRest, ok := strings.Cut(check.User, ":")
	userRelations, known := a.types[userType]

	if !ok || !known {
		return "", false
	}

	userID, userRelation, isUserset := strings.Cut(userRest, "#")
	if isUserset {
		if _, known := userRelations[userRelation]; !known {
			return "", false
		}

		// The legacy Check algorithm says a userset always has its own relation on its own
		// object, at every step of a chain, so a merged check could get a different answer.
		// The weighted graph algorithm drops this rule, so this can go once supported
		// servers no longer use the legacy one:
		// https://openfga.dev/blog/weighted-graph-upcoming-changes#5-self-referential-usersets
		if userType == objectType && userID == objectID && resolved.passesThrough(relations[userRelation]) {
			return "", false
		}
	}

	// The server's answer can depend on which of these tuples it reads first.
	// https://github.com/openfga/openfga/pull/3410 makes the server reject copies with
	// different conditions, but servers without it still accept them.
	if repeatsATuple(check.ContextualTuples) {
		return "", false
	}

	return resolved.final, true
}

// validUTF8 reports whether the user, relation and object of a check and of its
// contextual tuples, and the names of their conditions, are valid UTF-8. JSON encoding
// turns invalid UTF-8 into U+FFFD, so two strings that differ here could reach the server
// as the same one, and the rules that compare them would be wrong.
func validUTF8(check *Check) bool {
	if !utf8.ValidString(check.User) || !utf8.ValidString(check.Relation) || !utf8.ValidString(check.Object) {
		return false
	}

	for i := range check.ContextualTuples {
		tuple := &check.ContextualTuples[i]
		if !utf8.ValidString(tuple.User) || !utf8.ValidString(tuple.Relation) || !utf8.ValidString(tuple.Object) {
			return false
		}

		if tuple.Condition != nil && !utf8.ValidString(tuple.Condition.Name) {
			return false
		}
	}

	return true
}

// repeatsATuple reports whether two tuples have the same user, relation and object,
// whatever their conditions.
func repeatsATuple(tuples []Tuple) bool {
	if len(tuples) < 2 {
		return false
	}

	seen := make(map[[3]string]bool, len(tuples))

	for i := range tuples {
		key := [3]string{tuples[i].User, tuples[i].Relation, tuples[i].Object}
		if seen[key] {
			return true
		}

		seen[key] = true
	}

	return false
}
