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

// maxValues is how many values a context can hold and still be compared, so a context that
// shares parts with itself can't make comparing it slow. The package docs say what counts.
const maxValues = 100_000

// plainWalk walks one context, counting the values it visits.
type plainWalk struct {
	values int
}

// isPlainJSON reports whether value holds only plain JSON values, maxValues at most: nil,
// bools, numbers, strings in valid UTF-8, and slices, arrays, maps with string keys and
// pointers holding them. The depth of the context itself is 0.
//
// Encoding these calls no method of the caller's types, so the JSON can't change between
// this call and the SDK's, and every string reaches the server unchanged. JSON encoding
// turns invalid UTF-8 into U+FFFD, which could make two different values equal.
func (w *plainWalk) isPlainJSON(value reflect.Value, depth int) bool {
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

		return w.isPlainJSONItems(value, depth)
	case reflect.Array:
		return w.isPlainJSONItems(value, depth)
	case reflect.Map:
		return w.isPlainJSONMap(value, depth)
	default:
		// Structs, complex numbers, channels, functions and unsafe pointers.
		return false
	}
}

func (w *plainWalk) isPlainJSONItems(list reflect.Value, depth int) bool {
	for i := range list.Len() {
		if !w.isPlainJSON(list.Index(i), depth+1) {
			return false
		}
	}

	return true
}

func (w *plainWalk) isPlainJSONMap(object reflect.Value, depth int) bool {
	keyType := object.Type().Key()
	if keyType.Kind() != reflect.String || hasEncodingMethod(keyType) {
		return false
	}

	members := object.MapRange()
	for members.Next() {
		if !utf8.ValidString(members.Key().String()) || !w.isPlainJSON(members.Value(), depth+1) {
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
