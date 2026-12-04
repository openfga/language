package equivalentchecks

import (
	"encoding"
	"encoding/json"
	"reflect"
	"unicode/utf8"
)

var (
	jsonMarshalerType = reflect.TypeFor[json.Marshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

// maxValues is how many values a context can hold and still be compared. Shared
// references can make a small Go value expand exponentially: a list that holds the same
// list twice, built up 50 levels, is 50 slices in Go but 2^50 values in JSON. Capping the
// walk bounds what Resolve spends on a context, so turning the option on is never much
// slower than leaving it off: a bigger context isn't compared, and its check is sent
// unmerged.
//
// Every JSON value counts once: the context object itself, and each member value of an
// object and each element of a list, at any depth, whatever its type (null, bool, number,
// string, list or object). Object keys don't count, and a pointer or interface isn't a
// value of its own: the value it holds counts.
const maxValues = 100_000

// plainWalk walks one context, counting the values it visits.
type plainWalk struct {
	values int
}

// plainJSON reports whether value holds only plain JSON values, maxValues at most: nil,
// bools, numbers, strings in valid UTF-8, and slices, arrays, maps with string keys and
// pointers holding them. The depth of the context itself is 0.
//
// Encoding these calls no method of the caller's types, so the JSON can't change between
// this call and the SDK's, and every string reaches the server unchanged. JSON encoding
// turns invalid UTF-8 into U+FFFD, which could make two different values equal.
func (w *plainWalk) plainJSON(value reflect.Value, depth int) bool {
	w.values++
	if w.values > maxValues || depth > maxDepth {
		return false
	}

	// A chain of more than maxDepth pointers is taken as a cycle.
	for hops := 0; value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface; hops++ {
		if hops > maxDepth || hasEncodingMethod(value.Type()) {
			return false
		}

		if value.IsNil() {
			return true
		}

		value = value.Elem()
	}

	if hasEncodingMethod(value.Type()) {
		return false
	}

	switch value.Kind() {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	case reflect.String:
		return utf8.ValidString(value.String())
	case reflect.Slice:
		// json.Marshal writes a []byte as a base64 string.
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return false
		}

		return w.plainJSONItems(value, depth)
	case reflect.Array:
		return w.plainJSONItems(value, depth)
	case reflect.Map:
		return w.plainJSONMap(value, depth)
	default:
		// Structs, complex numbers, channels, functions and unsafe pointers.
		return false
	}
}

func (w *plainWalk) plainJSONItems(list reflect.Value, depth int) bool {
	for i := range list.Len() {
		if !w.plainJSON(list.Index(i), depth+1) {
			return false
		}
	}

	return true
}

func (w *plainWalk) plainJSONMap(object reflect.Value, depth int) bool {
	keyType := object.Type().Key()
	if keyType.Kind() != reflect.String || hasEncodingMethod(keyType) {
		return false
	}

	members := object.MapRange()
	for members.Next() {
		if !utf8.ValidString(members.Key().String()) || !w.plainJSON(members.Value(), depth+1) {
			return false
		}
	}

	return true
}

// hasEncodingMethod reports whether json.Marshal could call a method of the type to
// encode it.
func hasEncodingMethod(valueType reflect.Type) bool {
	pointerType := reflect.PointerTo(valueType)

	return valueType.Implements(jsonMarshalerType) || pointerType.Implements(jsonMarshalerType) ||
		valueType.Implements(textMarshalerType) || pointerType.Implements(textMarshalerType)
}
