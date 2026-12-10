package transformer_test

import (
	"testing"

	"github.com/openfga/language/pkg/go/transformer"
)

// addSeeds adds one input from each loaded test case to the seed corpus.
func addSeeds[T any](f *testing.F, load func() ([]T, error), input func(T) string) {
	f.Helper()

	testCases, err := load()
	if err != nil {
		f.Fatal(err)
	}

	for _, testCase := range testCases {
		f.Add(input(testCase))
	}
}

func FuzzTransformDSLToJSON(f *testing.F) {
	addSeeds(f, loadValidTransformerTestCases, func(testCase validTestCase) string { return testCase.DSL })
	addSeeds(f, loadInvalidDslSyntaxTestCases, func(testCase invalidDslSyntaxTestCase) string { return testCase.DSL })

	f.Fuzz(func(t *testing.T, dsl string) {
		jsonString, err := transformer.TransformDSLToJSON(dsl)
		if err != nil {
			return
		}

		if _, err := transformer.TransformJSONStringToDSL(jsonString); err != nil {
			t.Fatalf("DSL that transformed to JSON could not be transformed back: %v\nJSON: %s", err, jsonString)
		}
	})
}

func FuzzTransformJSONStringToDSL(f *testing.F) {
	addSeeds(f, loadValidTransformerTestCases, func(testCase validTestCase) string { return testCase.JSON })
	addSeeds(f, loadInvalidJSONSyntaxTestCases, func(testCase invalidJSONSyntaxTestCase) string { return testCase.JSON })
	addSeeds(f, loadModuleTestCases, func(testCase moduleTestCase) string { return testCase.JSON })

	f.Fuzz(func(_ *testing.T, jsonString string) {
		_, _ = transformer.TransformJSONStringToDSL(jsonString)
	})
}

func FuzzTransformModFile(f *testing.F) {
	addSeeds(f, loadModFileTestCases, func(testCase fgdModFileTestCase) string { return testCase.ModFile })

	f.Fuzz(func(_ *testing.T, data string) {
		_, _ = transformer.TransformModFile(data)
	})
}
