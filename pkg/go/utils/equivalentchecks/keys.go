package equivalentchecks

import (
	"encoding/json"
	"slices"
	"strconv"
)

// absent is the key of no context, no contextual tuples or no condition. Every other key
// starts with '{', '[' or a digit, so it can't be mistaken for absent.
const absent = "-"

// contextKey returns the context's json.Marshal encoding, which is what the SDK sends, or
// false if it can't be encoded.
func contextKey(context map[string]any) (string, bool) {
	if context == nil {
		return absent, true
	}

	encoded, err := json.Marshal(context)
	if err != nil {
		return "", false
	}

	return string(encoded), true
}

// contextualTuplesKey returns a key that's equal for two lists only if they hold the same
// tuples, in any order.
func contextualTuplesKey(tuples []Tuple) (string, bool) {
	if tuples == nil {
		return absent, true
	}

	keys := make([]string, len(tuples))

	for i := range tuples {
		key, ok := tupleKey(&tuples[i])
		if !ok {
			return "", false
		}

		keys[i] = key
	}

	// Sorted, so order doesn't matter but repeats do.
	slices.Sort(keys)

	key := []byte{'['}
	for _, tupleKey := range keys {
		key = appendString(key, tupleKey)
	}

	return string(append(key, ']')), true
}

func tupleKey(tuple *Tuple) (string, bool) {
	key := appendString(nil, tuple.User)
	key = appendString(key, tuple.Relation)
	key = appendString(key, tuple.Object)

	if tuple.Condition == nil {
		return string(append(key, absent...)), true
	}

	context, ok := contextKey(tuple.Condition.Context)
	if !ok {
		return "", false
	}

	key = appendString(key, tuple.Condition.Name)

	return string(append(key, context...)), true
}

// appendString appends text with its length first, so it can't run into what follows.
func appendString(key []byte, text string) []byte {
	key = strconv.AppendInt(key, int64(len(text)), 10)
	key = append(key, ':')

	return append(key, text...)
}
