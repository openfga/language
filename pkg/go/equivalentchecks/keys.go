package equivalentchecks

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
)

// maxDepth is how deep a value can be nested and still be compared, so comparing it can't
// run out of stack.
const maxDepth = 100

// absent is the key of no context, no contextual tuples or no condition. Every other key
// starts with '{', '[' or a digit, so it can't be mistaken for absent.
const absent = "-"

// contextKey returns a key that is the same for two contexts only if the server gets the
// same values for them, or false if the context can't be compared exactly.
//
// A context is compared by its JSON encoding, since that's what the SDK sends. Encoding
// fails for NaN, infinities, channels, functions and cycles, so those can't be compared.
func contextKey(context any) (string, bool) {
	if context == nil {
		return absent, true
	}

	encoded, err := json.Marshal(context)
	if err != nil {
		return "", false
	}

	// json.Marshal compacts its output, so the first byte tells the JSON type. A typed
	// nil, like a nil map, encodes to null, which the server reads as no context.
	switch {
	case bytes.Equal(encoded, []byte("null")):
		return absent, true
	case encoded[0] != '{':
		return "", false
	}

	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()

	key, ok := appendCanonical(nil, decoder, 0)
	if !ok {
		return "", false
	}

	return string(key), true
}

// contextualTuplesKey returns a key that is the same for two lists of contextual tuples
// only if they hold the same tuples, in any order, or false if a condition's context
// can't be compared exactly.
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

// appendCanonical reads one JSON value from decoder and appends a canonical form of it to
// key, or returns false if the value can't be compared exactly.
//
// Two values have the same canonical form only if the server sees them as equal. Numbers
// are compared as doubles, including the sign of zero, so 1 and 1.0 are the same but 0
// and -0 aren't. Object keys are sorted, list order is kept, and every part has a type
// tag or a length, so different values can't run together into the same key.
func appendCanonical(key []byte, decoder *json.Decoder, depth int) ([]byte, bool) {
	if depth > maxDepth {
		return nil, false
	}

	token, err := decoder.Token()
	if err != nil {
		return nil, false
	}

	switch token := token.(type) {
	case nil:
		return append(key, 'n'), true
	case bool:
		if token {
			return append(key, 't'), true
		}

		return append(key, 'f'), true
	case json.Number:
		// A number too large for a double fails. One too small reads as a zero with its
		// sign, as it does on the server.
		number, err := strconv.ParseFloat(token.String(), 64)
		if err != nil {
			return nil, false
		}

		return binary.BigEndian.AppendUint64(append(key, 'd'), math.Float64bits(number)), true
	case string:
		return appendString(append(key, 's'), token), true
	case json.Delim:
		if token == '[' {
			return appendList(key, decoder, depth)
		}

		return appendObject(key, decoder, depth)
	default:
		return nil, false
	}
}

func appendList(key []byte, decoder *json.Decoder, depth int) ([]byte, bool) {
	key = append(key, '[')

	for decoder.More() {
		var ok bool
		if key, ok = appendCanonical(key, decoder, depth+1); !ok {
			return nil, false
		}
	}

	// The closing ']'.
	if _, err := decoder.Token(); err != nil {
		return nil, false
	}

	return append(key, ']'), true
}

func appendObject(key []byte, decoder *json.Decoder, depth int) ([]byte, bool) {
	type member struct {
		name  string
		value []byte
	}

	members := []member{}

	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, false
		}

		name, _ := token.(string)

		value, ok := appendCanonical(nil, decoder, depth+1)
		if !ok {
			return nil, false
		}

		members = append(members, member{name, value})
	}

	// The closing '}'.
	if _, err := decoder.Token(); err != nil {
		return nil, false
	}

	slices.SortFunc(members, func(a, b member) int { return strings.Compare(a.name, b.name) })

	key = append(key, '{')

	for i, member := range members {
		// A key repeated by a json.RawMessage or a MarshalJSON method. The server could
		// reject it or keep either copy, so don't guess.
		if i > 0 && members[i-1].name == member.name {
			return nil, false
		}

		key = appendString(key, member.name)
		key = append(key, member.value...)
	}

	return append(key, '}'), true
}

// appendString appends text with its length first, so it can't run into what follows.
func appendString(key []byte, text string) []byte {
	key = strconv.AppendInt(key, int64(len(text)), 10)
	key = append(key, ':')

	return append(key, text...)
}
