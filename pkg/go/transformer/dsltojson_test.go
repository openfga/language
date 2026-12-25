package transformer_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"

	"github.com/openfga/language/pkg/go/transformer"
)

func TestDSLToJSONTransformerForValidCases(t *testing.T) {
	t.Parallel()

	testCases, err := loadValidTransformerTestCases()
	if err != nil {
		t.Fatal(err)
	}

	for _, testCase := range testCases {
		t.Run(testCase.Name, func(t *testing.T) {
			t.Parallel()

			if testCase.Skip {
				t.Skip()
			}

			jsonString, err := transformer.TransformDSLToJSON(testCase.DSL)

			require.NoError(t, err)

			expectedAuthModel := &openfgav1.AuthorizationModel{}
			err = protojson.Unmarshal([]byte(testCase.JSON), expectedAuthModel)
			require.NoError(t, err)

			jsonBytes, err := protojson.Marshal(expectedAuthModel)
			require.NoError(t, err)

			require.JSONEq(t, string(jsonBytes), jsonString)
		})
	}
}

func TestDSLToJSONTransformerForSyntaxErrorCases(t *testing.T) {
	t.Parallel()

	testCases, err := loadInvalidDslSyntaxTestCases()
	if err != nil {
		t.Fatal(err)
	}

	for _, testCase := range testCases {
		t.Run(testCase.Name, func(t *testing.T) {
			t.Parallel()

			_, err := transformer.TransformDSLToJSON(testCase.DSL)

			errorsCount := len(testCase.ExpectedErrors)
			if errorsCount == 0 {
				require.NoError(t, err)
			} else {
				require.Error(t, err)

				// unfortunately antlr is throwing different error messages in Go and JS - considering that at the moment
				//  we care that it errors for syntax errors more than we care about the error messages matching,
				//  esp. in Go as we are not building a language server on top of the returned errors yet
				//  actual matching error strings is safe to ignore for now
				// require.EqualErrorf(t, err, testCase.GetErrorString(), "")
			} //nolint:wsl
		})
	}
}

func TestDSLToJSONSyntaxErrorsExposePositionAndMessage(t *testing.T) {
	t.Parallel()

	// The error is on the second line, at the first column: `type` where `schema` is expected.
	_, err := transformer.TransformDSLToJSON("model\ntype user")
	require.Error(t, err)

	var multi *transformer.OpenFgaDslSyntaxMultipleError
	require.True(t, errors.As(err, &multi))

	var syntaxErr *transformer.OpenFgaDslSyntaxError
	for _, item := range multi.Unwrap() {
		if errors.As(item, &syntaxErr) {
			break
		}
	}
	require.NotNil(t, syntaxErr, "expected a syntax error in %v", multi.Unwrap())

	// Line and column are zero-based.
	require.Equal(t, 1, syntaxErr.Line)
	require.Equal(t, 0, syntaxErr.Column)
	require.Equal(t, "mismatched input 'type' expecting 'schema'", syntaxErr.Msg)
	// Error() keeps rendering the same message.
	require.Equal(t, "syntax error at line=1, column=0: mismatched input 'type' expecting 'schema'", syntaxErr.Error())
}
