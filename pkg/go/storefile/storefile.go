// Package storefile defines the OpenFGA store file format (.fga.yaml), as read by
// `fga model test` and `fga store import`.
package storefile

import (
	"bytes"
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

// Errors a check can have, returned by Validate inside a *CheckError.
var (
	ErrUserAndUsersConflict     = errors.New("cannot contain both 'user' and 'users'")
	ErrUserRequired             = errors.New("must specify 'user' or 'users'")
	ErrObjectAndObjectsConflict = errors.New("cannot contain both 'object' and 'objects'")
	ErrObjectRequired           = errors.New("must specify 'object' or 'objects'")
)

// StoreData is a store file.
type StoreData struct {
	// The store name.
	Name string `json:"name" yaml:"name"`
	// The authorization model, takes precedence over model_file.
	Model string `json:"model" yaml:"model"`
	// The path of the authorization model file.
	ModelFile string `json:"model_file" yaml:"model_file,omitempty"`
	// The tuples to write to the store.
	Tuples []TupleKey `json:"tuples" yaml:"tuples"`
	// The path of a tuple file.
	TupleFile string `json:"tuple_file" yaml:"tuple_file,omitempty"`
	// The paths of several tuple files.
	TupleFiles []string `json:"tuple_files" yaml:"tuple_files,omitempty"`
	// The tests to run against the store.
	Tests []ModelTest `json:"tests" yaml:"tests"`
}

// ModelTest is a named group of checks, list objects and list users calls.
type ModelTest struct {
	// The test name.
	Name string `json:"name" yaml:"name"`
	// The test description.
	Description string `json:"description" yaml:"description,omitempty"`
	// Tuples added to the store's tuples for this test.
	Tuples []TupleKey `json:"tuples" yaml:"tuples,omitempty"`
	// The path of a tuple file with tuples added for this test.
	TupleFile string `json:"tuple_file" yaml:"tuple_file,omitempty"`
	// The check assertions.
	Check []ModelTestCheck `json:"check" yaml:"check"`
	// The list objects assertions.
	ListObjects []ModelTestListObjects `json:"list_objects" yaml:"list_objects,omitempty"`
	// The list users assertions.
	ListUsers []ModelTestListUsers `json:"list_users" yaml:"list_users,omitempty"`
}

// ModelTestCheck asserts the result of a check for each relation. It sets exactly
// one of User and Users, and exactly one of Object and Objects.
type ModelTestCheck struct {
	// The user.
	User string `json:"user,omitempty" yaml:"user,omitempty"`
	// Several users to run the same assertions for.
	Users []string `json:"users,omitempty" yaml:"users,omitempty"`
	// The object.
	Object string `json:"object,omitempty" yaml:"object,omitempty"`
	// Several objects to run the same assertions for.
	Objects []string `json:"objects,omitempty" yaml:"objects,omitempty"`
	// The context used to evaluate conditions.
	Context map[string]any `json:"context" yaml:"context,omitempty"`
	// The expected result for each relation.
	Assertions map[string]bool `json:"assertions" yaml:"assertions"`
}

// ModelTestListObjects asserts the objects of a type a user has each relation with.
type ModelTestListObjects struct {
	// The user.
	User string `json:"user" yaml:"user"`
	// The object type.
	Type string `json:"type" yaml:"type"`
	// The context used to evaluate conditions.
	Context map[string]any `json:"context" yaml:"context,omitempty"`
	// The expected objects for each relation.
	Assertions map[string][]string `json:"assertions" yaml:"assertions"`
}

// ModelTestListUsers asserts the users that have each relation with an object.
type ModelTestListUsers struct {
	// The object.
	Object string `json:"object" yaml:"object"`
	// The types of users to list.
	UserFilter []UserTypeFilter `json:"user_filter" yaml:"user_filter"`
	// The context used to evaluate conditions.
	Context map[string]any `json:"context" yaml:"context,omitempty"`
	// The expected users for each relation.
	Assertions map[string]ModelTestListUsersAssertion `json:"assertions" yaml:"assertions"`
}

// ModelTestListUsersAssertion is the expected result of a list users call for one relation.
type ModelTestListUsersAssertion struct {
	// The expected users.
	Users []string `json:"users" yaml:"users"`
}

// TupleKey is a relationship tuple.
type TupleKey struct {
	// The user, e.g. user:anne, group:eng#member or user:*.
	User string `json:"user" yaml:"user"`
	// The relation.
	Relation string `json:"relation" yaml:"relation"`
	// The object, e.g. document:roadmap.
	Object string `json:"object" yaml:"object"`
	// The condition the tuple is written with.
	Condition *RelationshipCondition `json:"condition,omitempty" yaml:"condition,omitempty"`
}

// RelationshipCondition is the condition of a tuple.
type RelationshipCondition struct {
	// The condition name.
	Name string `json:"name" yaml:"name"`
	// The context stored with the tuple.
	Context map[string]any `json:"context,omitempty" yaml:"context,omitempty"`
}

// UserTypeFilter selects the users a list users call returns.
type UserTypeFilter struct {
	// The user type.
	Type string `json:"type" yaml:"type"`
	// The relation, to list usersets of the type.
	Relation string `json:"relation,omitempty" yaml:"relation,omitempty"`
}

// Parse decodes a store file. Like the CLI, it rejects fields it doesn't know. It
// doesn't load the files the store refers to or validate the result.
func Parse(data []byte) (*StoreData, error) {
	var storeData StoreData

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	if err := decoder.Decode(&storeData); err != nil {
		return nil, fmt.Errorf("failed to parse store file: %w", err)
	}

	return &storeData, nil
}

// CheckError is a problem with one check, such as setting both user and users.
type CheckError struct {
	// The name of the test the check is in.
	Test string
	// The position of the check in the test.
	Index int
	// The problem, one of the Err values.
	Err error
}

func (e *CheckError) Error() string {
	return fmt.Sprintf("test %s check %d: %v", e.Test, e.Index, e.Err)
}

func (e *CheckError) Unwrap() error {
	return e.Err
}

// Validate checks the rules of the format that decoding can't, like a check setting
// exactly one of user and users. It returns every problem it finds, each as a
// *CheckError. It doesn't check the store against its model.
func (s *StoreData) Validate() error {
	var errs []error

	for i := range s.Tests {
		test := &s.Tests[i]

		for index := range test.Check {
			check := &test.Check[index]

			switch {
			case check.User != "" && len(check.Users) > 0:
				errs = append(errs, &CheckError{Test: test.Name, Index: index, Err: ErrUserAndUsersConflict})
			case check.User == "" && len(check.Users) == 0:
				errs = append(errs, &CheckError{Test: test.Name, Index: index, Err: ErrUserRequired})
			}

			switch {
			case check.Object != "" && len(check.Objects) > 0:
				errs = append(errs, &CheckError{Test: test.Name, Index: index, Err: ErrObjectAndObjectsConflict})
			case check.Object == "" && len(check.Objects) == 0:
				errs = append(errs, &CheckError{Test: test.Name, Index: index, Err: ErrObjectRequired})
			}
		}
	}

	return errors.Join(errs...)
}

// EffectiveUsers returns the users the check runs for.
func (c *ModelTestCheck) EffectiveUsers() []string {
	if len(c.Users) > 0 {
		return c.Users
	}

	return []string{c.User}
}

// EffectiveObjects returns the objects the check runs for.
func (c *ModelTestCheck) EffectiveObjects() []string {
	if len(c.Objects) > 0 {
		return c.Objects
	}

	return []string{c.Object}
}
