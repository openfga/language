package validation

import (
	"testing"

	"github.com/openfga/language/pkg/go/transformer"
)

func FuzzValidateDSL(f *testing.F) {
	suite, err := NewYAMLTestRunner(sharedDataDir).LoadTestSuite("dsl-semantic-validation-cases.yaml")
	if err != nil {
		f.Fatal(err)
	}

	for _, testCase := range suite.TestCases {
		f.Add(testCase.DSL)
	}

	f.Fuzz(func(_ *testing.T, dsl string) {
		model, err := transformer.TransformDSLToProto(dsl)
		if err != nil {
			return
		}

		_ = ValidateDSL(model, dsl)
		_ = ValidateJSON(model)
	})
}
