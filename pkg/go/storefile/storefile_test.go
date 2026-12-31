package storefile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/openfga/language/pkg/go/storefile"
)

func TestParseStoreTestData(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		dir     string
		wantErr string
	}{
		{dir: "00-valid-model"},
		{dir: "01-valid-model-file"},
		// A store file without a model parses; whether it needs one is up to the caller.
		{dir: "02-missing-model"},
		{dir: "03-additional-properties", wantErr: "field unexpected_field not found"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.dir, func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(filepath.Join("../../../tests/data/stores", testCase.dir, "store.fga.yaml"))
			require.NoError(t, err)

			storeData, err := storefile.Parse(data)
			if testCase.wantErr != "" {
				require.ErrorContains(t, err, testCase.wantErr)

				return
			}

			require.NoError(t, err)
			require.NoError(t, storeData.Validate())
		})
	}
}

func TestParseAllFields(t *testing.T) {
	t.Parallel()

	storeData, err := storefile.Parse([]byte(`
name: Store
model_file: model.fga
tuple_file: tuples.yaml
tuple_files:
  - more-tuples.yaml
  - more-tuples.jsonl
tuples:
  - user: user:anne
    relation: viewer
    object: document:roadmap
    condition:
      name: in_office_hours
      context:
        hour: 9
tests:
  - name: test
    description: a test
    tuple_file: test-tuples.csv
    tuples:
      - user: group:eng#member
        relation: viewer
        object: document:roadmap
    check:
      - users: [user:anne, user:beth]
        objects: [document:roadmap]
        context:
          hour: 10
        assertions:
          viewer: true
    list_objects:
      - user: user:anne
        type: document
        context:
          hour: 10
        assertions:
          viewer: [document:roadmap]
    list_users:
      - object: document:roadmap
        user_filter:
          - type: user
          - type: group
            relation: member
        context:
          hour: 10
        assertions:
          viewer:
            users: [user:anne, group:eng#member]
`))
	require.NoError(t, err)
	require.NoError(t, storeData.Validate())

	hour10 := map[string]any{"hour": 10}
	hour9 := map[string]any{"hour": 9}

	assert.Equal(t, &storefile.StoreData{
		Name:       "Store",
		ModelFile:  "model.fga",
		TupleFile:  "tuples.yaml",
		TupleFiles: []string{"more-tuples.yaml", "more-tuples.jsonl"},
		Tuples: []storefile.TupleKey{{
			User:      "user:anne",
			Relation:  "viewer",
			Object:    "document:roadmap",
			Condition: &storefile.RelationshipCondition{Name: "in_office_hours", Context: hour9},
		}},
		Tests: []storefile.ModelTest{{
			Name:        "test",
			Description: "a test",
			TupleFile:   "test-tuples.csv",
			Tuples:      []storefile.TupleKey{{User: "group:eng#member", Relation: "viewer", Object: "document:roadmap"}},
			Check: []storefile.ModelTestCheck{{
				Users:      []string{"user:anne", "user:beth"},
				Objects:    []string{"document:roadmap"},
				Context:    hour10,
				Assertions: map[string]bool{"viewer": true},
			}},
			ListObjects: []storefile.ModelTestListObjects{{
				User:       "user:anne",
				Type:       "document",
				Context:    hour10,
				Assertions: map[string][]string{"viewer": {"document:roadmap"}},
			}},
			ListUsers: []storefile.ModelTestListUsers{{
				Object:     "document:roadmap",
				UserFilter: []storefile.UserTypeFilter{{Type: "user"}, {Type: "group", Relation: "member"}},
				Context:    hour10,
				Assertions: map[string]storefile.ModelTestListUsersAssertion{
					"viewer": {Users: []string{"user:anne", "group:eng#member"}},
				},
			}},
		}},
	}, storeData)
}

func TestParseRejectsUnknownFields(t *testing.T) {
	t.Parallel()

	testCases := map[string]string{
		"top level": `
model_file: model.fga
tuple_filez: tuples.yaml
`,
		"list objects relation": `
tests:
  - list_objects:
      - user: user:anne
        type: document
        relation: viewer
        assertions:
          viewer: []
`,
		"user filter": `
tests:
  - list_users:
      - object: document:roadmap
        user_filter:
          - type: group
            relaton: member
        assertions:
          viewer:
            users: []
`,
		"tuple": `
tuples:
  - user: user:anne
    relation: viewer
    object: document:roadmap
    extra: 1
`,
	}

	for name, data := range testCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := storefile.Parse([]byte(data))
			require.ErrorContains(t, err, "not found in type")
		})
	}
}

func TestParseEmpty(t *testing.T) {
	t.Parallel()

	_, err := storefile.Parse(nil)
	require.Error(t, err)
}

func TestValidate(t *testing.T) {
	t.Parallel()

	assertions := map[string]bool{"viewer": true}

	testCases := map[string]struct {
		check   storefile.ModelTestCheck
		wantErr []error
	}{
		"user and object": {
			check: storefile.ModelTestCheck{User: "user:anne", Object: "document:a", Assertions: assertions},
		},
		"users": {
			check: storefile.ModelTestCheck{Users: []string{"user:anne", "user:beth"}, Object: "document:a", Assertions: assertions},
		},
		"objects": {
			check: storefile.ModelTestCheck{User: "user:anne", Objects: []string{"document:a", "document:b"}, Assertions: assertions},
		},
		"user and users": {
			check:   storefile.ModelTestCheck{User: "user:anne", Users: []string{"user:beth"}, Object: "document:a", Assertions: assertions},
			wantErr: []error{storefile.ErrUserAndUsersConflict},
		},
		"object and objects": {
			check:   storefile.ModelTestCheck{User: "user:anne", Object: "document:a", Objects: []string{"document:b"}, Assertions: assertions},
			wantErr: []error{storefile.ErrObjectAndObjectsConflict},
		},
		"no user or object": {
			check:   storefile.ModelTestCheck{Assertions: assertions},
			wantErr: []error{storefile.ErrUserRequired, storefile.ErrObjectRequired},
		},
		"empty users and objects": {
			check:   storefile.ModelTestCheck{Users: []string{}, Objects: []string{}, Assertions: assertions},
			wantErr: []error{storefile.ErrUserRequired, storefile.ErrObjectRequired},
		},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			storeData := storefile.StoreData{Tests: []storefile.ModelTest{{
				Name:  "test",
				Check: []storefile.ModelTestCheck{testCase.check},
			}}}

			err := storeData.Validate()
			if len(testCase.wantErr) == 0 {
				require.NoError(t, err)

				return
			}

			for _, wantErr := range testCase.wantErr {
				require.ErrorIs(t, err, wantErr)
			}

			var checkErr *storefile.CheckError
			require.ErrorAs(t, err, &checkErr)
			assert.Equal(t, "test", checkErr.Test)
			assert.Equal(t, 0, checkErr.Index)
			assert.Contains(t, err.Error(), "test test check 0: ")
		})
	}
}

func TestEffectiveUsersAndObjects(t *testing.T) {
	t.Parallel()

	single := storefile.ModelTestCheck{User: "user:anne", Object: "document:a"}
	assert.Equal(t, []string{"user:anne"}, single.EffectiveUsers())
	assert.Equal(t, []string{"document:a"}, single.EffectiveObjects())

	several := storefile.ModelTestCheck{Users: []string{"user:anne", "user:beth"}, Objects: []string{"document:a", "document:b"}}
	assert.Equal(t, []string{"user:anne", "user:beth"}, several.EffectiveUsers())
	assert.Equal(t, []string{"document:a", "document:b"}, several.EffectiveObjects())
}

// The CLI writes store files from these types in `fga store export`, so the
// fields it leaves out must stay the same.
func TestMarshal(t *testing.T) {
	t.Parallel()

	storeData := storefile.StoreData{
		Name:   "Store",
		Model:  "model\n  schema 1.1\ntype user\n",
		Tuples: []storefile.TupleKey{{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}},
		Tests: []storefile.ModelTest{{
			Name: "test",
			Check: []storefile.ModelTestCheck{{
				User:       "user:anne",
				Object:     "document:roadmap",
				Assertions: map[string]bool{"viewer": true},
			}},
			ListObjects: []storefile.ModelTestListObjects{{
				User:       "user:anne",
				Type:       "document",
				Assertions: map[string][]string{"viewer": {"document:roadmap"}},
			}},
		}},
	}

	data, err := yaml.Marshal(storeData)
	require.NoError(t, err)

	assert.Equal(t, `name: Store
model: |
    model
      schema 1.1
    type user
tuples:
    - user: user:anne
      relation: viewer
      object: document:roadmap
tests:
    - name: test
      check:
        - user: user:anne
          object: document:roadmap
          assertions:
            viewer: true
      list_objects:
        - user: user:anne
          type: document
          assertions:
            viewer:
                - document:roadmap
`, string(data))
}
