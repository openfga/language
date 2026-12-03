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

// plainJSON reports whether value holds only plain JSON values: nil, bools, numbers,
// strings in valid UTF-8, and slices, arrays, maps with string keys and pointers holding
// them. The depth of the context itself is 0.
//
// Encoding these calls no method of the caller's types, so the JSON can't change between
// this call and the SDK's, and every string reaches the server unchanged. JSON encoding
// turns invalid UTF-8 into U+FFFD, which could make two different values equal.
func plainJSON(value reflect.Value, depth int) bool {
	if depth > maxDepth {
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

		return plainJSONItems(value, depth)
	case reflect.Array:
		return plainJSONItems(value, depth)
	case reflect.Map:
		return plainJSONMap(value, depth)
	default:
		// Structs, complex numbers, channels, functions and unsafe pointers.
		return false
	}
}

func plainJSONItems(list reflect.Value, depth int) bool {
	for i := range list.Len() {
		if !plainJSON(list.Index(i), depth+1) {
			return false
		}
	}

	return true
}

func plainJSONMap(object reflect.Value, depth int) bool {
	keyType := object.Type().Key()
	if keyType.Kind() != reflect.String || hasEncodingMethod(keyType) {
		return false
	}

	members := object.MapRange()
	for members.Next() {
		if !utf8.ValidString(members.Key().String()) || !plainJSON(members.Value(), depth+1) {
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
