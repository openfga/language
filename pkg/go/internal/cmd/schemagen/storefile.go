package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/openfga/language/pkg/go/storefile"
	"github.com/openfga/language/pkg/go/validation"
)

const (
	storeSchemaID          = "https://raw.githubusercontent.com/openfga/language/main/schemas/store.schema.json"
	storeSchemaTitle       = "OpenFGA store file"
	storeSchemaDescription = "A store file (.fga.yaml) as used by `fga model test` and `fga store import`. " +
		"Generated from pkg/go/storefile by pkg/go/internal/cmd/schemagen, do not edit by hand."

	tuplesSchemaID          = "https://raw.githubusercontent.com/openfga/language/main/schemas/tuples.schema.json"
	tuplesSchemaTitle       = "OpenFGA tuples file"
	tuplesSchemaDescription = "A list of relationship tuples, as read by `fga tuple write --file` and the " +
		"`tuples` and `tuple_file` fields of a store file. Generated from pkg/go/storefile by " +
		"pkg/go/internal/cmd/schemagen, do not edit by hand."
)

// fieldRule adds what the Go types can't express to a field of the store file types.
type fieldRule struct {
	// required means the field must be present.
	required bool
	// format returns the constraints of the string, or of each string in a list.
	format func() map[string]any
	// minItems is the smallest length of a list that is set.
	minItems int
}

// fieldRules holds the rules of the store file fields, keyed by type and Go field name.
var fieldRules = map[string]fieldRule{
	"TupleKey.User":                     {required: true, format: userFormat},
	"TupleKey.Relation":                 {required: true, format: relationFormat},
	"TupleKey.Object":                   {required: true, format: objectFormat},
	"RelationshipCondition.Name":        {required: true, format: conditionFormat},
	"ModelTestCheck.User":               {format: userFormat},
	"ModelTestCheck.Users":              {format: userFormat, minItems: 1},
	"ModelTestCheck.Object":             {format: objectFormat},
	"ModelTestCheck.Objects":            {format: objectFormat, minItems: 1},
	"ModelTestCheck.Assertions":         {required: true},
	"ModelTestListObjects.User":         {required: true, format: userFormat},
	"ModelTestListObjects.Type":         {required: true, format: typeFormat},
	"ModelTestListObjects.Assertions":   {required: true},
	"ModelTestListUsers.Object":         {required: true, format: objectFormat},
	"ModelTestListUsers.UserFilter":     {required: true},
	"ModelTestListUsers.Assertions":     {required: true},
	"ModelTestListUsersAssertion.Users": {format: userFormat},
	"UserTypeFilter.Type":               {required: true, format: typeFormat},
	"UserTypeFilter.Relation":           {format: relationFormat},
}

// typeRules holds the rules that span several fields of a type.
var typeRules = map[string]map[string]any{
	// Like storefile's Validate, a check sets exactly one of user and users, and of object and objects.
	"ModelTestCheck": {
		"allOf": []any{
			map[string]any{"oneOf": requireEach([]string{"user", "users"})},
			map[string]any{"oneOf": requireEach([]string{"object", "objects"})},
		},
	},
}

// The formats below follow the validation package. Go's regexp has no
// lookaheads, so a value that must match two rules gets one pattern per rule.

func pattern(format string, rules ...any) map[string]any {
	return map[string]any{"pattern": fmt.Sprintf(format, rules...)}
}

func typeFormat() map[string]any {
	return pattern("^%s$", validation.RuleType)
}

func relationFormat() map[string]any {
	return pattern("^%s$", validation.RuleRelation)
}

func conditionFormat() map[string]any {
	return pattern("^%s$", validation.RuleCondition)
}

// objectFormat follows validation.ValidateObject.
func objectFormat() map[string]any {
	return map[string]any{"allOf": []any{
		pattern("^%s:%s$", validation.RuleType, validation.RuleID),
		pattern("^%s$", validation.RuleObject),
	}}
}

// userFormat follows validation.ValidateUser: a userset, an object or a wildcard.
func userFormat() map[string]any {
	return map[string]any{"anyOf": []any{
		pattern("^%s:%s#%s$", validation.RuleType, validation.RuleID, validation.RuleRelation),
		objectFormat(),
		pattern("^%s:\\*$", validation.RuleType),
	}}
}

// storeSchema returns the JSON schema of a store file. dir is the source folder of
// the storefile package, whose field doc comments become the descriptions.
func storeSchema(dir string) ([]byte, error) {
	g, err := newStructGenerator(dir)
	if err != nil {
		return nil, err
	}

	root := g.object(reflect.TypeFor[storefile.StoreData]())
	root["$schema"] = "http://json-schema.org/draft-07/schema#"
	root["$id"] = storeSchemaID
	root["title"] = storeSchemaTitle
	root["description"] = storeSchemaDescription
	root["definitions"] = g.definitions

	return encode(root)
}

// tuplesSchema returns the JSON schema of a tuples file.
func tuplesSchema(dir string) ([]byte, error) {
	g, err := newStructGenerator(dir)
	if err != nil {
		return nil, err
	}

	root := g.value(reflect.TypeFor[[]storefile.TupleKey]())
	root["$schema"] = "http://json-schema.org/draft-07/schema#"
	root["$id"] = tuplesSchemaID
	root["title"] = tuplesSchemaTitle
	root["description"] = tuplesSchemaDescription
	root["definitions"] = g.definitions

	return encode(root)
}

// structGenerator builds JSON schemas from Go struct types.
type structGenerator struct {
	// docs holds the field doc comments, keyed by type and field name.
	docs        map[string]string
	definitions map[string]any
}

func newStructGenerator(dir string) (*structGenerator, error) {
	docs, err := fieldDocs(dir)
	if err != nil {
		return nil, err
	}

	return &structGenerator{docs: docs, definitions: map[string]any{}}, nil
}

// object returns the schema of a struct.
func (g *structGenerator) object(t reflect.Type) map[string]any {
	properties := map[string]any{}
	required := []string{}

	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" {
			name = field.Name
		}

		key := t.Name() + "." + field.Name
		rule := fieldRules[key]

		schema := g.value(field.Type)
		applyRule(schema, rule)

		if doc := g.docs[key]; doc != "" {
			schema["description"] = doc
		}

		properties[name] = schema

		if rule.required {
			required = append(required, name)
		}
	}

	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           properties,
	}

	if len(required) > 0 {
		schema["required"] = required
	}

	for key, value := range typeRules[t.Name()] {
		schema[key] = value
	}

	return schema
}

// applyRule adds a field's format and length rules to its schema.
func applyRule(schema map[string]any, rule fieldRule) {
	if rule.minItems > 0 {
		schema["minItems"] = rule.minItems
	}

	if rule.format == nil {
		return
	}

	target := schema
	if items, ok := schema["items"].(map[string]any); ok {
		target = items
	}

	for key, value := range rule.format() {
		target[key] = value
	}
}

// value returns the schema of a value of a Go type.
func (g *structGenerator) value(t reflect.Type) map[string]any {
	switch t.Kind() {
	case reflect.Pointer:
		return g.value(t.Elem())
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": g.value(t.Elem())}
	case reflect.Map:
		if t.Elem().Kind() == reflect.Interface {
			return map[string]any{"type": "object"}
		}

		return map[string]any{"type": "object", "additionalProperties": g.value(t.Elem())}
	case reflect.Struct:
		return g.ref(t)
	default:
		return map[string]any{}
	}
}

// ref returns a reference to the definition of a struct, creating it if needed.
func (g *structGenerator) ref(t reflect.Type) map[string]any {
	name := strings.ToLower(t.Name()[:1]) + t.Name()[1:]
	if _, ok := g.definitions[name]; !ok {
		g.definitions[name] = map[string]any{}
		g.definitions[name] = g.object(t)
	}

	return map[string]any{"$ref": "#/definitions/" + name}
}

// fieldDocs reads the doc comments of the struct fields in the Go files of dir.
func fieldDocs(dir string) (map[string]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}

	docs := map[string]string{}
	fset := token.NewFileSet()

	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}

		parsed, err := parser.ParseFile(fset, file, nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}

		ast.Inspect(parsed, func(node ast.Node) bool {
			spec, ok := node.(*ast.TypeSpec)
			if !ok {
				return true
			}

			if structType, ok := spec.Type.(*ast.StructType); ok {
				for _, field := range structType.Fields.List {
					for _, name := range field.Names {
						docs[spec.Name.Name+"."+name.Name] = strings.Join(strings.Fields(field.Doc.Text()), " ")
					}
				}
			}

			return false
		})
	}

	if len(docs) == 0 {
		return nil, fmt.Errorf("no struct fields found in %s", dir)
	}

	return docs, nil
}
