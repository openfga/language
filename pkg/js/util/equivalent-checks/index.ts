/**
 * Groups BatchCheck checks that are certain to get the same answer, so an SDK can send each of them
 * once and copy the answer back to every original check. This is "Resolve"; each SDK copies the
 * answers back itself ("Expand").
 *
 * The rules are the RFC's (openfga/rfcs#40):
 * https://github.com/openfga/rfcs/blob/main/20261106-sdk-batch-check-merge-equivalent-checks.md
 * They match pkg/go/utils/equivalentchecks, and tests/data/equivalent-checks-cases.json pins both.
 *
 * Resolve takes plain data, as JSON.parse produces it: check fields, context and contextual tuples
 * made of plain objects (prototype Object.prototype or null) and arrays, holding JSON values. A
 * context holding anything else, such as a class instance, Date, undefined or NaN, isn't merged.
 * Callers that may have other values copy their checks into that form once, for example with
 * JSON.parse(JSON.stringify(checks)), and send that copy.
 *
 * A check that takes more than 1,000,000 characters to compare (MAX_KEY_LENGTH) isn't merged.
 *
 * openfga/js-sdk copies this folder at a pinned commit, so import only files in this folder.
 */
export { Aliases } from "./aliases";
export type { AuthorizationModelLike, Check, Condition, Group, Tuple } from "./types";
