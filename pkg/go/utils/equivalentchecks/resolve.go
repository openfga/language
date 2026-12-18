package equivalentchecks

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// mergedIDPrefix starts the correlation ID of a merged group, followed by its number.
const mergedIDPrefix = "merged-"

// maxContextualTuples is the most contextual tuples the server accepts on a check.
const maxContextualTuples = 100

// Check is one check of a BatchCheck call.
type Check struct {
	CorrelationID string
	User          string
	Relation      string
	Object        string

	// Context is nil for no context. The package docs say how contexts are compared.
	Context map[string]any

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
	Context map[string]any
}

// Group is one check to send, and the checks its answer is copied to.
type Group struct {
	// CorrelationID is the ID to send: the caller's for a group of one, or merged-N.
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

// Resolve returns one group per check to send, in the order of each group's first check.
// Correlation IDs must be unique.
func (a *Aliases) Resolve(checks []Check) []Group {
	finals := a.finalRelations(checks)
	groups := groupChecks(checks, finals)
	setCorrelationIDs(groups, checks)

	return groups
}

// checkFinal is the final relation of a check, or asIs if it's sent as is.
type checkFinal struct {
	final string
	asIs  bool
}

// finalRelations returns the final relation of each check.
func (a *Aliases) finalRelations(checks []Check) []checkFinal {
	finals := make([]checkFinal, len(checks))

	for i := range checks {
		final, ok := a.finalRelation(&checks[i])
		finals[i] = checkFinal{final: final, asIs: !ok}
	}

	return finals
}

// groupChecks puts each check in a group, without correlation IDs. Groups keep the order
// of their first check.
func groupChecks(checks []Check, finals []checkFinal) []Group {
	// Comparing context and contextual tuples is the slow part, so it's only done for
	// checks that share a final relation, user and object with another check.
	checksPerKey := make(map[checkKey]int, len(checks))

	for i := range checks {
		if !finals[i].asIs {
			checksPerKey[checkKey{finals[i].final, checks[i].User, checks[i].Object}]++
		}
	}

	groups := make([]Group, 0, len(checks))
	// The index in groups of each group that other checks can join.
	groupIndex := map[groupKey]int{}

	for i := range checks {
		check := &checks[i]
		if finals[i].asIs {
			groups = append(groups, Group{Relation: check.Relation, Members: []int{i}, AsIs: true})

			continue
		}

		key := checkKey{finals[i].final, check.User, check.Object}
		if checksPerKey[key] > 1 {
			// A check with a context json.Marshal can't encode is a group of its own.
			if fullKey, ok := groupKeyOf(check, key); ok {
				if index, found := groupIndex[fullKey]; found {
					groups[index].Members = append(groups[index].Members, i)

					continue
				}

				groupIndex[fullKey] = len(groups)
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

	asked, known := relations[check.Relation]
	if !known || asked.final == "" {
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

		// The legacy Check algorithm can answer these differently (see the package docs).
		if userType == objectType && userID == objectID && reaches(relations, check.Relation, userRelation) {
			return "", false
		}
	}

	// The server rejects more tuples, and the answer can depend on which repeat it reads first.
	if len(check.ContextualTuples) > maxContextualTuples || repeatsATuple(check.ContextualTuples) {
		return "", false
	}

	return asked.final, true
}

// validUTF8 reports whether every string sent with a check is valid UTF-8, since JSON
// encoding turns invalid UTF-8 into U+FFFD.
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

// repeatsATuple reports whether two tuples share a user, relation and object. It gets at most
// maxContextualTuples, so a nested loop is enough.
func repeatsATuple(tuples []Tuple) bool {
	for i := range tuples {
		for j := i + 1; j < len(tuples); j++ {
			if tuples[i].User == tuples[j].User && tuples[i].Relation == tuples[j].Relation &&
				tuples[i].Object == tuples[j].Object {
				return true
			}
		}
	}

	return false
}
