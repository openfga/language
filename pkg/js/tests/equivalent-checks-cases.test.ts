// Runs the shared equivalent-checks cases in tests/data, which every SDK's Resolve must pass, through
// the package's equivalentChecks export.
import { describe, expect, it } from "@jest/globals";
import * as fs from "fs";
import * as path from "path";
import { equivalentChecks } from "../index";

type Check = equivalentChecks.Check;
type Group = equivalentChecks.Group;
type Tuple = equivalentChecks.Tuple;

interface CheckJSON {
  id: string;
  user: string;
  relation: string;
  object: string;
  context?: object;
  contextual_tuples?: Tuple[];
}

interface SentJSON extends CheckJSON {
  for: string[];
}

interface Case {
  name: string;
  model: object;
  checks: CheckJSON[];
  expected_sent: SentJSON[];
}

const CASES_FILE = path.join(__dirname, "..", "..", "..", "tests", "data", "equivalent-checks-cases.json");
const CASES: Case[] = JSON.parse(fs.readFileSync(CASES_FILE, "utf-8")).cases;

// What an SDK does: turn its own check into a Check, passing context and contextual tuples as they
// are. Absent stays undefined, and [] stays [].
function toCheck(check: CheckJSON): Check {
  return {
    correlationId: check.id,
    user: check.user,
    relation: check.relation,
    object: check.object,
    context: check.context,
    contextualTuples: check.contextual_tuples,
  };
}

// What an SDK does: build the check to send from the group's first check.
function toSent(checks: readonly Check[], group: Group): Check {
  return { ...checks[group.members[0]], relation: group.relation, correlationId: group.correlationId };
}

function sentAsJSON(sent: Check, forIds: string[]): SentJSON {
  const result: SentJSON = {
    id: sent.correlationId,
    user: sent.user,
    relation: sent.relation,
    object: sent.object,
    for: forIds,
  };
  if (sent.context !== undefined && sent.context !== null) {
    result.context = sent.context;
  }
  if (sent.contextualTuples !== undefined && sent.contextualTuples !== null) {
    result.contextual_tuples = sent.contextualTuples;
  }
  return result;
}

describe("shared equivalent-checks cases", () => {
  it("reads every case", () => {
    // At least the 68 cases there were when this test was written. More can be added.
    expect(CASES.length).toBeGreaterThanOrEqual(68);
  });

  it.each(CASES.map((testCase) => [testCase.name, testCase] as const))("%s", (_, testCase) => {
    const checks = testCase.checks.map(toCheck);

    const groups = new equivalentChecks.Aliases(testCase.model).resolve(checks);

    // toEqual compares numbers with Object.is, so 0 and -0 differ here too.
    const sent = groups.map((group) => toSent(checks, group));
    const forIds = groups.map((group) => group.members.map((member) => checks[member].correlationId));
    expect(sent.map((item, index) => sentAsJSON(item, forIds[index]))).toEqual(testCase.expected_sent);

    // toEqual can't tell whether a value was copied, so also make sure the first check's values
    // are sent unchanged.
    groups.forEach((group, index) => {
      const first = testCase.checks[group.members[0]];
      expect(sent[index].context).toBe(first.context);
      expect(sent[index].contextualTuples).toBe(first.contextual_tuples);
    });
  });
});
