package equivalentchecks

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strconv"
)

// maxDepth is how deep a value can be nested and still be compared, so comparing it can't
// run out of stack.
const maxDepth = 100

// absent is the key of no context, no contextual tuples or no condition. Every other key
// starts with '{', '[' or a digit, so it can't be mistaken for absent.
const absent = "-"

// contextKey returns a key that's equal for two contexts only if the server gets the same
// values, from json.Marshal's output, which is what the SDK sends.
func contextKey(context map[string]any) (string, bool) {
	if context == nil {
		return absent, true
	}

	var walk plainWalk
	if !walk.isPlainJSON(reflect.ValueOf(context), 0) {
		return "", false
	}

	// Encoding plain JSON values fails only for NaN, infinities and invalid json.Number.
	encoded, err := json.Marshal(context)
	if err != nil {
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

// appendCanonical appends the next JSON value from decoder to key, in a form that's equal
// only for values the server sees as equal. Every part has a type tag or a length.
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
	// json.Marshal writes map keys sorted, and every object here comes from a map, so the
	// members are appended as they're read.
	key = append(key, '{')

	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, false
		}

		name, _ := token.(string)
		key = appendString(key, name)

		var ok bool
		if key, ok = appendCanonical(key, decoder, depth+1); !ok {
			return nil, false
		}
	}

	// The closing '}'.
	if _, err := decoder.Token(); err != nil {
		return nil, false
	}

	return append(key, '}'), true
}

// appendString appends text with its length first, so it can't run into what follows.
func appendString(key []byte, text string) []byte {
	key = strconv.AppendInt(key, int64(len(text)), 10)
	key = append(key, ':')

	return append(key, text...)
}
