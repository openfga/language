// Package equivalentchecks finds the checks in a BatchCheck call that are certain to get
// the same answer, so an SDK can send each of them once and copy the answer back to every
// original check.
//
// Two kinds of checks merge:
//
//   - Aliases: a relation defined as just another relation on the same object, like
//     define can_share: can_view. A chain of aliases is followed to its final relation,
//     the first relation that isn't an alias.
//   - Exact repeats: the same check passed more than once.
//
// Checks merge only if their final relation, user, object, context and contextual tuples
// all match. A context matches only if the server would get exactly the same values:
// numbers are compared as doubles, including the sign of zero; key order in objects
// doesn't matter; order and repeats in lists do. No context doesn't match an empty one,
// and no contextual tuples don't match an empty list. Contextual tuples can be in any
// order. A value that can't be compared exactly is not merged.
//
// Only plain JSON values can be compared: maps with string keys, slices, arrays, numbers,
// bools, nil and strings in valid UTF-8. A context holding anything else, like a struct,
// time.Time, []byte (which encodes as base64), json.RawMessage or a type with its own
// MarshalJSON, is not merged. Nor is a context with more than 100,000 values, so a value
// that shares parts with itself can't make comparing it take longer than sending it. Every
// JSON value counts once: the context itself, and each member value and list element at
// any depth. Keys don't count, and a pointer counts as the value it holds.
//
// Every group is sent with its final relation, a group of one too. These checks are sent
// exactly as written, with the caller's relation, and are never merged:
//
//   - A check whose object type, relation, user type or userset relation isn't in the model.
//   - A userset on the same object whose relation is anywhere in the chain, like
//     document:1#can_view checking can_share on document:1. The legacy Check algorithm
//     treats a userset as having its own relation on its own object at every step of a
//     chain, so a merged check could get a different answer. The weighted graph algorithm
//     doesn't, so this rule can go once servers no longer use the legacy one:
//     https://openfga.dev/blog/weighted-graph-upcoming-changes#5-self-referential-usersets
//   - A check whose contextual tuples repeat a user, relation and object, whatever their
//     conditions: the answer can depend on which one the server reads first.
//     https://github.com/openfga/openfga/pull/3410 makes the server reject them, but
//     servers without it accept them.
//   - A check with more than 100 contextual tuples, which the server rejects anyway.
//   - A check whose user, relation or object, or a contextual tuple's user, relation,
//     object or condition name, isn't valid UTF-8. JSON encoding turns invalid UTF-8 into
//     U+FFFD, so two different strings could reach the server as the same one.
//
// Read each model once with [NewAliases] and keep the result. It takes the JSON of the
// AuthorizationModel object, which is the authorization_model of a ReadAuthorizationModel
// response, not the response itself. Send the checks with the same authorization model ID:
// the aliases hold only for the model that was read. It reads only type_definitions[].type
// and type_definitions[].relations, where each relation is a userset with this,
// computedUserset, tupleToUserset, union, intersection or difference. Keys must match
// exactly, so "Type" isn't type. Other keys are ignored, a key set to null counts as
// absent, and a key that appears twice keeps its last value. If a type is defined twice,
// the last definition is used. It returns an error if the model isn't a JSON object, if
// type_definitions is missing, null or empty (as in the response that wraps the model), if
// a type definition has no type, or if a field it reads has the wrong JSON type.
//
// [Aliases.Resolve] puts every check in exactly one group, and doesn't change its input.
// The same model and checks, in the same order, always give the same groups and
// correlation IDs. A group of one, and every check sent as is, keeps the caller's
// correlation ID. A merged group gets merged-1, merged-2 and so on, in the order of the
// groups, skipping any ID a caller uses, so caller IDs must be unique.
//
// The rules are in the RFC:
// https://github.com/openfga/rfcs/blob/main/20261106-sdk-batch-check-merge-equivalent-checks.md
// Every SDK runs the shared cases in tests/data/equivalent-checks-cases.json, so ports
// of this package give the same groups.
//
// The package is its own module with no requirements, so SDKs that import it don't pick
// up gRPC or protobuf, in the build or the module graph.
package equivalentchecks
