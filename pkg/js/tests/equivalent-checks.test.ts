import { beforeEach, describe, expect, it } from "@jest/globals";
import { Aliases, type AuthorizationModelLike, type Check, type Group, type Tuple } from "../util/equivalent-checks";
import { reaches } from "../util/equivalent-checks/model";

function alias(relation: string): object {
  return { computedUserset: { relation } };
}

// define viewer: [user], define can_view: viewer
const MODEL: AuthorizationModelLike = {
  type_definitions: [
    { type: "user" },
    { type: "document", relations: { viewer: { this: {} }, can_view: alias("viewer") } },
  ],
};
const ALIASES = new Aliases(MODEL);

function check(correlationId: string, fields: Partial<Check> = {}): Check {
  return { correlationId, user: "user:anne", relation: "can_view", object: "document:1", ...fields };
}

// One line per group: "<sent id> <relation> <member ids>", with " (as is)" for a check sent as is.
function summary(checks: readonly Check[], groups: readonly Group[]): string[] {
  return groups.map((group) => {
    const ids = group.members.map((member) => checks[member].correlationId).join(",");
    return `${group.correlationId} ${group.relation} ${ids}${group.asIs ? " (as is)" : ""}`;
  });
}

function resolve(checks: readonly Check[], aliases: Aliases = ALIASES): string[] {
  return summary(checks, aliases.resolve(checks));
}

// A value whose deepest number is `depth` levels below the top-level object.
function nested(depth: number): object {
  let value: unknown = 1;
  for (let level = 0; level < depth; level++) {
    value = { k: value };
  }
  return value as object;
}

// count numbers, 0 to count - 1.
function numbers(count: number): number[] {
  return Array.from({ length: count }, (_, index) => index);
}

// An object with `keys` members, k0 to k(keys - 1), all 0.
function wideObject(keys: number): Record<string, number> {
  const value: Record<string, number> = {};
  for (let index = 0; index < keys; index++) {
    value[`k${index}`] = 0;
  }
  return value;
}

// A tree-shaped context holding `count` values: itself, a list, and count - 2 numbers in the list.
function withValues(count: number): object {
  return { k: Array.from({ length: count - 2 }, (_, index) => index) };
}

// [v, v], where each v is [v, v] and so on `times` levels down to true: 2^(times + 1) - 2 values
// that share `times` lists. The lists count the reads of their items in reads.count, and throw
// after 10 million.
function sharedLists(times: number, reads: { count: number }): unknown {
  let value: unknown = true;
  for (let level = 0; level < times; level++) {
    value = new Proxy([value, value], {
      getOwnPropertyDescriptor(target, key) {
        reads.count++;
        if (reads.count > 10000000) {
          throw new Error("read 10 million values");
        }
        return Reflect.getOwnPropertyDescriptor(target, key);
      },
    });
  }
  return value;
}

// Like nested, with lists below the top-level object: { k: [[...[1]...]] }.
function nestedLists(depth: number): object {
  let value: unknown = 1;
  for (let level = 1; level < depth; level++) {
    value = [value];
  }
  return { k: value };
}

function withObjectPrototype<T extends object>(value: T): T {
  return Object.setPrototypeOf(value, Object.prototype);
}

// JSON.stringify sends a JSON.rawJSON value as its text. Node 20 doesn't have JSON.rawJSON.
function rawJSONValues(): [string, unknown][] {
  const rawJSON = (JSON as { rawJSON?: (text: string) => object }).rawJSON;
  return rawJSON === undefined ? [] : [["a JSON.rawJSON value", rawJSON("true")]];
}

function withHole(): unknown[] {
  const list = [1, 2, 3];
  delete list[1];
  return list;
}

class Point {
  x = 1;
}

class List extends Array<number> {}

class TupleList extends Array<Tuple> {}

class TupleClass {
  user = "user:anne";
  relation = "viewer";
  object = "document:2";
}

class ConditionClass {
  name = "c";
}

let calls = 0;
beforeEach(() => {
  calls = 0;
});

// Gives target a property whose getter counts its calls and throws.
function throwingGetter<T extends object>(target: T, key: string): T {
  return Object.defineProperty(target, key, {
    get: () => {
      calls++;
      throw new Error("boom");
    },
    enumerable: true,
    configurable: true,
  });
}

// Gives target a property whose getter counts its calls.
function withGetter<T extends object>(target: T, key: string, value: unknown): T {
  return Object.defineProperty(target, key, {
    get: () => {
      calls++;
      return value;
    },
    enumerable: true,
    configurable: true,
  });
}

describe("Aliases.resolve", () => {
  describe("values that can't be compared", () => {
    it.each<[string, unknown]>([
      ["a Date", new Date(0)],
      ["a Map", new Map([["k", 1]])],
      ["a Set", new Set([1])],
      ["a class instance", new Point()],
      ["a typed array", new Uint8Array(1)],
      ["a list subclass", List.from([1])],
      ["a boxed number", Object(1)],
      // JSON.stringify sends what's inside a boxed primitive, whatever its prototype.
      ["a boxed Boolean with Object.prototype", withObjectPrototype(new Boolean(false))],
      ["a boxed String with Object.prototype", withObjectPrototype(new String("ab"))],
      [
        "a boxed Number with Object.prototype",
        Object.assign(withObjectPrototype(new Number(1)), { [Symbol.toPrimitive]: () => 5 }),
      ],
      [
        "a boxed Boolean that says it's an Object",
        Object.assign(withObjectPrototype(new Boolean(true)), { [Symbol.toStringTag]: "Object" }),
      ],
      ...rawJSONValues(),
      // JSON.stringify can't send a BigInt, boxed or not.
      ["a boxed BigInt without a prototype", Object.setPrototypeOf(Object(BigInt(1)), null)],
      ["a boxed BigInt with Object.prototype", withObjectPrototype(Object(BigInt(1)))],
      ["a boxed BigInt with keys", Object.assign(Object.setPrototypeOf(Object(BigInt(1)), null), { a: 1 })],
      ["a BigInt", BigInt(1)],
      ["NaN", NaN],
      ["Infinity", Infinity],
      ["-Infinity", -Infinity],
      ["an undefined property", undefined],
      ["a function", () => 1],
      ["a symbol", Symbol("x")],
      ["a list with a hole", withHole()],
      ["a list with undefined", [undefined]],
      ["an object with toJSON", { toJSON: () => "x" }],
      ["a list with toJSON", Object.assign([1], { toJSON: () => "x" })],
      ["nesting deeper than 100", nested(100)],
      ["very deep nesting", nested(100_000)],
      [
        "a proxy that throws",
        new Proxy(
          {},
          {
            getPrototypeOf() {
              throw new Error("boom");
            },
          },
        ),
      ],
    ])("does not merge %s, and other checks still merge", (_, value) => {
      const checks = [
        check("a", { context: { x: value } }),
        check("b", { context: { x: value } }),
        check("c"),
        check("d"),
      ];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b", "merged-1 viewer c,d"]);
    });

    it.each<[string, unknown]>([
      ["a string", "x"],
      ["a number", 1],
      ["a list", ["x"]],
      ["a Date", new Date(0)],
    ])("does not merge a context that is %s", (_, context) => {
      const checks = [check("a", { context: context as object }), check("b", { context: context as object })];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b"]);
    });

    it("does not merge a condition context that can't be compared", () => {
      const contextualTuples = [
        { user: "user:anne", relation: "viewer", object: "document:2", condition: { name: "c", context: { x: NaN } } },
      ];
      const checks = [check("a", { contextualTuples }), check("b", { contextualTuples })];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b"]);
    });

    it("does not merge a condition whose name isn't a string", () => {
      const contextualTuples = [
        { user: "user:anne", relation: "viewer", object: "document:2", condition: { name: 1, context: {} } },
      ] as unknown as Tuple[];
      const checks = [check("a", { contextualTuples }), check("b", { contextualTuples })];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b"]);
    });

    // The context object is at depth 0, so in { a: { b: 1 } } the 1 is at depth 2.
    it.each<[string, (depth: number) => object]>([
      ["objects", nested],
      ["lists", nestedLists],
    ])("compares %s 100 levels deep, but not 101", (_, build) => {
      const at100 = [check("a", { context: build(100) }), check("b", { context: build(100) })];
      const at101 = [check("a", { context: build(101) }), check("b", { context: build(101) })];

      expect(resolve(at100)).toEqual(["merged-1 viewer a,b"]);
      expect(resolve(at101)).toEqual(["a viewer a", "b viewer b"]);
    });

    // Each JSON value counts once: the context itself, and every object member's value and list
    // item at any depth.
    it("compares a context holding 100,000 values, but not 100,001", () => {
      const at100000 = [check("a", { context: withValues(100000) }), check("b", { context: withValues(100000) })];
      const at100001 = [check("a", { context: withValues(100001) }), check("b", { context: withValues(100001) })];

      expect(resolve(at100000)).toEqual(["merged-1 viewer a,b"]);
      expect(resolve(at100001)).toEqual(["a viewer a", "b viewer b"]);
    });

    // Without the limit, walking these would never end. The lists count their reads and give up
    // after 10 million, so a broken limit fails the test instead of hanging it.
    it.each<[string, (value: unknown) => Partial<Check>]>([
      ["a context", (value) => ({ context: { x: value } })],
      [
        "a condition context",
        (value) => ({
          contextualTuples: [
            {
              user: "user:anne",
              relation: "viewer",
              object: "document:2",
              condition: { name: "c", context: { x: value } },
            },
          ],
        }),
      ],
    ])("does not merge %s that holds 2^51 values through shared lists, and stops early", (_, fields) => {
      const reads = { count: 0 };
      const checks = [
        check("a", fields(sharedLists(50, reads))),
        check("b", fields(sharedLists(50, reads))),
        check("c"),
        check("d"),
      ];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b", "merged-1 viewer c,d"]);
      expect(reads.count).toBeLessThan(1000000);
    });

    // The counts pkg/go/utils/equivalentchecks pins in TestEveryValueCountsOnce. Each context is padded
    // with a list, which adds itself and its items, to exactly 100,000 values, which merge, and to
    // 100,001, which can't be compared, so even two equal ones don't merge.
    it.each<[string, number, () => Record<string, unknown>]>([
      ["{}", 1, () => ({})],
      ['{"a": 1}', 2, () => ({ a: 1 })],
      ['{"a": null, "b": {}}', 3, () => ({ a: null, b: {} })],
      ['{"a": [1, "x", true]}', 5, () => ({ a: [1, "x", true] })],
      ['{"a": []}', 2, () => ({ a: [] })],
      ['{"a": {"b": {}}}', 3, () => ({ a: { b: {} } })],
      [
        "the same list under two keys",
        5,
        () => {
          const list = [1];
          return { a: list, b: list };
        },
      ],
    ])("counts %s as %i", (_, count, build) => {
      const padded = (total: number) => ({ ...build(), pad: Array.from({ length: total - count - 1 }, (_, i) => i) });
      const checks = [
        check("a", { context: padded(100000) }),
        check("b", { context: padded(100000) }),
        check("c", { context: padded(100001) }),
        check("d", { context: padded(100001) }),
      ];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b", "c viewer c", "d viewer d"]);
    });

    // An object or list with more members than the values left is rejected before its keys are
    // sorted or its members read. That must reject exactly what counting value by value would.
    it.each<[string, (total: number) => object]>([
      ["one wide object", (total) => wideObject(total - 1)],
      ["one wide list", (total) => withValues(total)],
      ["a list, then a wide object", (total) => ({ a: numbers(50000), z: wideObject(total - 50003) })],
      ["a list that fills the limit, then one more value", (total) => ({ a: numbers(total - 3), b: 1 })],
    ])("compares %s of 100,000 values, but not 100,001", (_, build) => {
      const checks = [
        check("a", { context: build(100000) }),
        check("b", { context: build(100000) }),
        check("c", { context: build(100001) }),
        check("d", { context: build(100001) }),
      ];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b", "c viewer c", "d viewer d"]);
    });

    it("rejects an object with more keys than values left without reading its members", () => {
      const keys = 150000;
      let reads = 0;
      const context = () =>
        new Proxy(wideObject(keys), {
          getOwnPropertyDescriptor(target, key) {
            reads++;
            return Reflect.getOwnPropertyDescriptor(target, key);
          },
        });

      expect(resolve([check("a", { context: context() }), check("b", { context: context() })])).toEqual([
        "a viewer a",
        "b viewer b",
      ]);
      // Object.keys reads each key's descriptor once. Reading members too would add 100,000.
      expect(reads).toBeLessThan(2 * (keys + 1000));
    });

    it("counts the values of each context on its own", () => {
      const fields = (): Partial<Check> => ({
        context: withValues(60000),
        contextualTuples: [
          {
            user: "user:anne",
            relation: "viewer",
            object: "document:2",
            condition: { name: "c", context: withValues(60000) },
          },
        ],
      });

      expect(resolve([check("a", fields()), check("b", fields())])).toEqual(["merged-1 viewer a,b"]);
    });

    it("does not merge an object without a prototype that has a rawJSON property, like JSON.rawJSON makes", () => {
      const rawJSONShape = () => ({ x: Object.assign(Object.create(null), { rawJSON: "true" }) });
      const checks = [check("a", { context: rawJSONShape() }), check("b", { context: rawJSONShape() })];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b"]);
    });

    it("merges an ordinary object with a rawJSON property", () => {
      const checks = [
        check("a", { context: { x: { rawJSON: "true" } } }),
        check("b", { context: { x: { rawJSON: "true" } } }),
      ];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b"]);
    });

    it("merges empty objects, with or without a prototype", () => {
      const checks = [check("a", { context: { x: {} } }), check("b", { context: { x: Object.create(null) } })];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b"]);
    });

    it("merges an object without a prototype", () => {
      const checks = [
        check("a", { context: Object.assign(Object.create(null), { x: 1 }) }),
        check("b", { context: { x: 1 } }),
      ];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b"]);
    });
  });

  describe("context", () => {
    it.each<[string, object, object, boolean]>([
      ["1 and 1.0", { x: 1 }, JSON.parse('{"x": 1.0}'), true],
      ["integers that are the same double", { x: 9007199254740992 }, JSON.parse('{"x": 9007199254740993}'), true],
      ["-0 and -0", { x: -0 }, JSON.parse('{"x": -0.0}'), true],
      ["0 and -0", { x: 0 }, { x: -0 }, false],
      ["0 and -0 in a list", { x: [0] }, { x: [-0] }, false],
      ["true and 1", { x: true }, { x: 1 }, false],
      ["null and a missing field", { x: null }, {}, false],
      ["keys in a different order", { a: 1, b: { c: 2, d: 3 } }, { b: { d: 3, c: 2 }, a: 1 }, true],
      ["lists in a different order", { x: [1, 2] }, { x: [2, 1] }, false],
      ["lists with a repeated item", { x: [1] }, { x: [1, 1] }, false],
      ["a string and a list holding it", { x: "a" }, { x: ["a"] }, false],
      ["strings that look like JSON", { x: '{"a":1}' }, { x: { a: 1 } }, false],
    ])("compares %s", (_, first, second, merged) => {
      const checks = [check("a", { context: first }), check("b", { context: second })];

      expect(resolve(checks)).toEqual(merged ? ["merged-1 viewer a,b"] : ["a viewer a", "b viewer b"]);
    });

    it("treats null as no context, which differs from {}", () => {
      const checks = [check("a", { context: null }), check("b"), check("c", { context: {} })];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b", "c viewer c"]);
    });

    it("treats null as no contextual tuples, which differs from []", () => {
      const checks = [check("a", { contextualTuples: null }), check("b"), check("c", { contextualTuples: [] })];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b", "c viewer c"]);
    });

    it("treats a null condition as no condition", () => {
      const tuple = { user: "user:anne", relation: "viewer", object: "document:2" };
      const checks = [
        check("a", { contextualTuples: [{ ...tuple, condition: null }] }),
        check("b", { contextualTuples: [tuple] }),
      ];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b"]);
    });

    it("only reads the context of checks that could merge", () => {
      let reads = 0;
      const context = () =>
        new Proxy(
          { x: 1 },
          {
            getPrototypeOf(target) {
              reads++;
              return Reflect.getPrototypeOf(target);
            },
            ownKeys(target) {
              reads++;
              return Reflect.ownKeys(target);
            },
          },
        );

      const otherUsers = [check("a", { context: context() }), check("b", { user: "user:bob", context: context() })];
      expect(resolve(otherUsers)).toEqual(["a viewer a", "b viewer b"]);
      expect(reads).toBe(0);

      const sameUser = [check("a", { context: context() }), check("b", { context: context() })];
      expect(resolve(sameUser)).toEqual(["merged-1 viewer a,b"]);
      expect(reads).toBeGreaterThan(0);
    });
  });

  describe("getters", () => {
    it.each<[string, () => Partial<Check>]>([
      ["in the context", () => ({ context: withGetter({}, "x", 1) })],
      ["in a nested object", () => ({ context: { x: { y: withGetter({}, "z", 1) } } })],
      ["as a list item", () => ({ context: { x: withGetter([1, 2], "1", 2) } })],
      [
        "in a condition context",
        () => ({
          contextualTuples: [
            {
              user: "user:anne",
              relation: "viewer",
              object: "document:2",
              condition: { name: "c", context: withGetter({}, "x", 1) },
            },
          ],
        }),
      ],
      ["as a setter", () => ({ context: Object.defineProperty({}, "x", { set: () => calls++, enumerable: true }) })],
    ])("does not merge a value with a getter %s, and never calls it", (_, fields) => {
      const checks = [check("a", fields()), check("b", fields()), check("c"), check("d")];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b", "merged-1 viewer c,d"]);
      expect(calls).toBe(0);
    });

    // A getter could throw, which would fail the whole batch, or return something else when the
    // check is sent.
    it("sends as is a check whose contextualTuples field is a getter, and never calls it", () => {
      const checks = [throwingGetter(check("a"), "contextualTuples"), check("b"), check("c")];

      expect(resolve(checks)).toEqual(["a can_view a (as is)", "merged-1 viewer b,c"]);
      expect(calls).toBe(0);
    });

    it("does not merge a check whose context field is a getter, and never calls it", () => {
      const checks = [
        throwingGetter(check("a"), "context"),
        throwingGetter(check("b"), "context"),
        check("c"),
        check("d"),
      ];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b", "merged-1 viewer c,d"]);
      expect(calls).toBe(0);
    });

    it.each<[string, () => object]>([
      ["an object", () => ({})],
      ["an object without a prototype", () => Object.create(null)],
    ])("does not merge %s with a Symbol.toStringTag getter, and never calls it", (_, build) => {
      const tagged = () =>
        Object.defineProperty(build(), Symbol.toStringTag, {
          get: () => {
            calls++;
            return "Object";
          },
        });
      const checks = [check("a", { context: { x: tagged() } }), check("b", { context: { x: tagged() } })];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b"]);
      expect(calls).toBe(0);
    });

    // JSON.stringify would call it to unbox the number.
    it("does not merge a boxed Number with Object.prototype, and never calls its Symbol.toPrimitive", () => {
      const boxed = () =>
        Object.assign(withObjectPrototype(new Number(1)), {
          [Symbol.toPrimitive]: () => {
            calls++;
            return 5;
          },
        });
      const checks = [check("a", { context: { x: boxed() } }), check("b", { context: { x: boxed() } })];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b"]);
      expect(calls).toBe(0);
    });

    it("does not merge a getter with the value it returns", () => {
      const checks = [check("a", { context: withGetter({}, "x", 1) }), check("b", { context: { x: 1 } })];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b"]);
      expect(calls).toBe(0);
    });
  });

  describe("contextual tuples that might not be sent the way they look", () => {
    const TUPLE: Tuple = { user: "user:anne", relation: "viewer", object: "document:2" };
    it.each<[string, () => unknown[]]>([
      ["a list with toJSON", () => Object.assign([{ ...TUPLE }], { toJSON: () => [TUPLE] })],
      ["a list subclass", () => TupleList.from([{ ...TUPLE }])],
      ["a list item that is a getter", () => withGetter([{ ...TUPLE }], "0", TUPLE)],
      ["a tuple with toJSON", () => [{ ...TUPLE, toJSON: () => TUPLE }]],
      ["a tuple that is a class instance", () => [new TupleClass()]],
      ["a getter for the user", () => [withGetter({ relation: "viewer", object: "document:2" }, "user", "user:anne")]],
      [
        "a getter for the relation",
        () => [withGetter({ user: "user:anne", object: "document:2" }, "relation", "viewer")],
      ],
      [
        "a getter for the object",
        () => [withGetter({ user: "user:anne", relation: "viewer" }, "object", "document:2")],
      ],
      ["a getter for the condition", () => [withGetter({ ...TUPLE }, "condition", { name: "c" })]],
      [
        "a user that isn't enumerable",
        () => [Object.defineProperty({ relation: "viewer", object: "document:2" }, "user", { value: "user:anne" })],
      ],
      ["a condition with toJSON", () => [{ ...TUPLE, condition: { name: "c", toJSON: () => ({ name: "c" }) } }]],
      ["a condition that is a class instance", () => [{ ...TUPLE, condition: new ConditionClass() }]],
      [
        "a condition that is a boxed BigInt without a prototype",
        () => [{ ...TUPLE, condition: Object.assign(Object.setPrototypeOf(Object(BigInt(1)), null), { name: "c" }) }],
      ],
      [
        "a condition that is a boxed String with Object.prototype",
        () => [{ ...TUPLE, condition: Object.assign(withObjectPrototype(new String("c")), { name: "c" }) }],
      ],
      ["a getter for the condition name", () => [{ ...TUPLE, condition: withGetter({}, "name", "c") }]],
      ["a getter for the condition context", () => [{ ...TUPLE, condition: withGetter({ name: "c" }, "context", {}) }]],
    ])("sends as is a check with %s, and never calls a getter", (_, tuples) => {
      const checks = [
        check("a", { contextualTuples: tuples() as Tuple[] }),
        check("b", { contextualTuples: tuples() as Tuple[] }),
        check("c"),
      ];

      expect(resolve(checks)).toEqual(["a can_view a (as is)", "b can_view b (as is)", "c viewer c"]);
      expect(calls).toBe(0);
    });

    it("sends as is a lone check whose tuples would be sent as repeats", () => {
      const contextualTuples = Object.assign([{ ...TUPLE }], { toJSON: () => [TUPLE, TUPLE] });

      expect(resolve([check("a", { contextualTuples })])).toEqual(["a can_view a (as is)"]);
    });

    it("sends as is a check whose contextual tuples throw while they're read", () => {
      const throwing = () =>
        new Proxy([{ ...TUPLE }], {
          getOwnPropertyDescriptor() {
            throw new Error("can't read this");
          },
        }) as Tuple[];
      const checks = [
        check("a", { contextualTuples: throwing() }),
        check("b", { contextualTuples: throwing() }),
        check("c"),
      ];

      expect(resolve(checks)).toEqual(["a can_view a (as is)", "b can_view b (as is)", "c viewer c"]);
    });

    it("merges tuples and conditions without a prototype", () => {
      const plain = (value: object) => Object.assign(Object.create(null), value);
      const checks = [
        check("a", {
          contextualTuples: [plain({ ...TUPLE, condition: plain({ name: "c", context: plain({ x: 1 }) }) })],
        }),
        check("b", { contextualTuples: [{ ...TUPLE, condition: { name: "c", context: { x: 1 } } }] }),
      ];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b"]);
    });
  });

  describe("checks sent as is", () => {
    it.each<[string, Partial<Check>]>([
      ["a user that isn't a string", { user: undefined as unknown as string }],
      ["a relation that isn't a string", { relation: 1 as unknown as string }],
      ["contextual tuples that aren't a list", { contextualTuples: "x" as unknown as [] }],
      ["a contextual tuple that isn't an object", { contextualTuples: [null as unknown as never] }],
      [
        "a contextual tuple whose user isn't a string",
        { contextualTuples: [{ user: 1 as unknown as string, relation: "viewer", object: "document:2" }] },
      ],
    ])("sends as is a check with %s", (_, fields) => {
      const checks = [check("a", fields), check("b", fields)];

      expect(resolve(checks)).toEqual(
        checks.map((item) => `${item.correlationId} ${item.relation} ${item.correlationId} (as is)`),
      );
    });
  });

  describe("alias trees", () => {
    // Aliases are listed before the relations they point to, and there are two trees, a broken
    // chain and loops in the same type.
    const aliasTrees = new Aliases({
      type_definitions: [
        { type: "user" },
        {
          type: "document",
          relations: {
            member: alias("writer"),
            writer: alias("owner"),
            admin: alias("owner"),
            owner: { this: {} },
            can_edit: alias("editor"),
            editor: { this: {} },
            via_stale: alias("stale"),
            stale: alias("removed"),
            loop_a: alias("loop_b"),
            loop_b: alias("loop_a"),
            self: alias("self"),
          },
        },
      ],
    });

    it.each<[string, string, string, string | null]>([
      ["an alias listed before its target", "user:anne", "member", "owner"],
      ["a second tree", "user:anne", "can_edit", "editor"],
      ["a userset on a sibling branch", "document:1#admin", "writer", "owner"],
      ["a userset on a sibling branch of a chain", "document:1#admin", "member", "owner"],
      ["a userset under the relation checked", "document:1#member", "writer", "owner"],
      ["a userset in the chain", "document:1#writer", "member", null],
      ["a userset that is the relation checked", "document:1#writer", "writer", null],
      ["a userset that is the final relation", "document:1#owner", "admin", null],
      ["a userset in another tree", "document:1#editor", "member", "owner"],
      ["a check in another tree", "document:1#member", "can_edit", "editor"],
      ["a userset on another object", "document:2#writer", "member", "owner"],
      ["an alias of a broken chain", "user:anne", "via_stale", null],
      ["a broken chain", "user:anne", "stale", null],
      ["a userset on a broken chain", "document:1#stale", "member", "owner"],
      ["a loop", "user:anne", "loop_a", null],
      ["an alias of itself", "user:anne", "self", null],
      ["a userset on a loop", "document:1#loop_a", "member", "owner"],
    ])("resolves %s", (_, user, relation, final) => {
      const [group] = aliasTrees.resolve([check("a", { user, relation })]);

      expect(group.asIs ? null : group.relation).toBe(final);
    });

    it.each<[string, object]>([
      ["an alias of a relation on another object", { computedUserset: { object: "parent", relation: "viewer" } }],
      ["direct types and an alias", { this: {}, computedUserset: { relation: "viewer" } }],
      ["a union with a single child", { union: { child: [alias("viewer")] } }],
      [
        "a relation from a parent",
        { tupleToUserset: { tupleset: { relation: "parent" }, computedUserset: { relation: "viewer" } } },
      ],
      ["an alias with no relation", { computedUserset: { relation: "" } }],
      ["a computedUserset of null", { computedUserset: null }],
    ])("doesn't follow %s", (_, canView) => {
      const aliases = new Aliases({
        type_definitions: [
          { type: "user" },
          { type: "document", relations: { viewer: { this: {} }, can_view: canView } },
        ],
      });

      expect(resolve([check("a", { relation: "viewer" }), check("b")], aliases)).toEqual([
        "a viewer a",
        "b can_view b",
      ]);
    });

    it("follows an alias whose other fields are null", () => {
      const canView = {
        computedUserset: { object: "", relation: "viewer" },
        this: null,
        union: null,
        difference: null,
      };
      const aliases = new Aliases({
        type_definitions: [
          { type: "user" },
          { type: "document", relations: { viewer: { this: {} }, can_view: canView } },
        ],
      });

      expect(resolve([check("a", { relation: "viewer" }), check("b")], aliases)).toEqual(["merged-1 viewer a,b"]);
    });

    it("resolves a chain of 10,000 aliases", () => {
      // r0 -> r1 -> ... -> r9999, listed in both orders.
      const length = 10_000;
      const relations: Record<string, object> = {};
      for (let index = 0; index < length - 1; index++) {
        relations[`r${index}`] = alias(`r${index + 1}`);
      }
      relations[`r${length - 1}`] = { this: {} };
      const reversed = Object.fromEntries(Object.entries(relations).reverse());

      for (const typeRelations of [relations, reversed]) {
        const aliases = new Aliases({
          type_definitions: [{ type: "user" }, { type: "document", relations: typeRelations }],
        });
        const checks = [
          check("a", { relation: "r0" }),
          check("b", { user: "document:1#r5000", relation: "r0" }),
          check("c", { user: "document:1#r0", relation: "r5000" }),
        ];

        expect(resolve(checks, aliases)).toEqual(["a r9999 a", "b r0 b (as is)", "c r9999 c"]);
      }
    });

    it("resolves 10,000 aliases of one relation", () => {
      const relations: Record<string, object> = { viewer: { this: {} } };
      for (let index = 0; index < 10_000; index++) {
        relations[`alias${index}`] = alias("viewer");
      }
      const aliases = new Aliases({ type_definitions: [{ type: "user" }, { type: "document", relations }] });
      const checks = [
        check("a", { relation: "alias0" }),
        check("b", { relation: "alias9999" }),
        check("c", { user: "document:1#alias0", relation: "alias9999" }),
      ];

      expect(resolve(checks, aliases)).toEqual(["merged-1 viewer a,b", "c viewer c"]);
    });

    it("follows the aliases of each type separately", () => {
      const aliases = new Aliases({
        type_definitions: [
          { type: "user" },
          { type: "folder", relations: { viewer: { this: {} }, can_view: { this: {} } } },
          { type: "document", relations: { viewer: { this: {} }, can_view: alias("viewer") } },
        ],
      });
      const checks = [check("a", { object: "folder:1" }), check("b", { object: "document:1" })];

      expect(resolve(checks, aliases)).toEqual(["a can_view a", "b viewer b"]);
    });

    it("uses the last of repeated type definitions", () => {
      const aliases = new Aliases({
        type_definitions: [
          { type: "user" },
          { type: "document", relations: { viewer: { this: {} }, can_view: { this: {} } } },
          { type: "document", relations: { viewer: { this: {} }, can_view: alias("viewer") } },
        ],
      });

      expect(resolve([check("a")], aliases)).toEqual(["a viewer a"]);
    });

    it("reads relations named like properties of Object.prototype", () => {
      const model = JSON.parse(`{
        "type_definitions": [
          { "type": "user" },
          { "type": "document", "relations": {
            "__proto__": { "this": {} },
            "constructor": { "computedUserset": { "relation": "__proto__" } },
            "toString": { "computedUserset": { "relation": "constructor" } }
          } }
        ]
      }`);
      const checks = [check("a", { relation: "toString" }), check("b", { relation: "hasOwnProperty" })];

      expect(resolve(checks, new Aliases(model))).toEqual(["a __proto__ a", "b hasOwnProperty b (as is)"]);
    });
  });

  describe("correlation IDs", () => {
    it("numbers merged groups in order and skips caller IDs", () => {
      const checks = [
        check("merged-1", { relation: "viewer" }),
        check("x"),
        check("y", { user: "user:bob" }),
        check("z", { user: "user:bob" }),
        check("merged-3", { user: "user:carl" }),
      ];

      expect(resolve(checks)).toEqual([
        "merged-2 viewer merged-1,x",
        "merged-4 viewer y,z",
        "merged-3 viewer merged-3",
      ]);
    });
  });

  it("returns no groups for no checks", () => {
    expect(ALIASES.resolve([])).toEqual([]);
  });

  it("gives the same groups every time", () => {
    const checks = [
      check("a"),
      check("b", { context: { x: [1, { y: 2 }] } }),
      check("c", { context: { x: [1, { y: 2 }] } }),
      check("d", { user: "document:1#viewer" }),
      check("e", { relation: "viewer" }),
    ];

    const first = ALIASES.resolve(checks);

    expect(ALIASES.resolve(checks)).toEqual(first);
    expect(new Aliases(MODEL).resolve(checks)).toEqual(first);
    expect(summary(checks, first)).toEqual(["merged-1 viewer a,e", "merged-2 viewer b,c", "d can_view d (as is)"]);
  });

  it("doesn't change the checks", () => {
    const checks = [
      check("a", {
        context: { x: [1, { y: -0 }] },
        contextualTuples: [
          { user: "user:anne", relation: "viewer", object: "document:2", condition: { name: "c", context: { z: 1 } } },
        ],
      }),
      check("b", { context: { x: [1, { y: -0 }] }, contextualTuples: [] }),
      check("c", { user: "document:1#viewer" }),
    ];
    const before = structuredClone(checks);

    new Aliases(MODEL).resolve(deepFreeze(checks));

    expect(checks).toEqual(before);
  });
});

describe("new Aliases", () => {
  it.each<[string, unknown]>([
    ["null", null],
    ["undefined", undefined],
    ["a string", "{}"],
    ["a list", []],
    ["type_definitions that aren't a list", { type_definitions: {} }],
    ["a type definition that isn't an object", { type_definitions: [null] }],
    ["a type definition without a type", { type_definitions: [{ relations: {} }] }],
    ["a type definition with an empty type", { type_definitions: [{ type: "" }] }],
    ["relations that aren't an object", { type_definitions: [{ type: "document", relations: [] }] }],
    // Like the Go version, which reads the model into typed fields.
    ["a relation that is a string", relations({ a: "x" })],
    ["a relation that is a number", relations({ a: 5 })],
    ["a relation that is a list", relations({ a: [] })],
    ["a computedUserset that is a string", relations({ a: { computedUserset: "b" } })],
    ["a computedUserset that is a list", relations({ a: { computedUserset: [] } })],
    ["a computedUserset string next to direct types", relations({ a: { this: {}, computedUserset: "b" } })],
    ["a computedUserset relation that isn't a string", relations({ a: { computedUserset: { relation: 5 } } })],
    [
      "a computedUserset object that isn't a string",
      relations({ a: { computedUserset: { object: 5, relation: "b" } } }),
    ],
  ])("throws for %s", (_, model) => {
    expect(() => new Aliases(model as AuthorizationModelLike)).toThrow(TypeError);
  });

  it("names the field that has the wrong type", () => {
    expect(() => new Aliases(relations({ viewer: { this: {} }, a: { computedUserset: "b" } }))).toThrow(
      'type_definitions[1].relations["a"].computedUserset must be an object',
    );
  });

  // Also like the Go version: null counts as absent, and fields that are only checked for being
  // there can hold anything.
  it.each<[string, Record<string, unknown>, string]>([
    ["a relation that is null", { a: null }, "a a a"],
    ["a computedUserset that is null", { a: { computedUserset: null } }, "a a a"],
    ["a computedUserset relation that is null", { a: { computedUserset: { relation: null } } }, "a a a"],
    ["a computedUserset object that is null", { a: { computedUserset: { object: null, relation: "b" } } }, "a b a"],
    ["an unknown key in a computedUserset", { a: { computedUserset: { relation: "b", extra: 5 } } }, "a b a"],
    ["direct types that aren't an object", { a: { this: "x", computedUserset: { relation: "b" } } }, "a a a"],
    ["a union that isn't an object", { a: { union: 5 } }, "a a a"],
  ])("accepts %s", (_, typeRelations, sent) => {
    const aliases = new Aliases(relations({ b: { this: {} }, ...typeRelations }));

    expect(resolve([check("a", { relation: "a" })], aliases)).toEqual([sent]);
  });

  it.each<[string, AuthorizationModelLike]>([
    ["{}", {}],
    ["null type_definitions", { type_definitions: null }],
    ["no type definitions", { type_definitions: [] }],
    ["types without relations", { type_definitions: [{ type: "user" }, { type: "document", relations: null }] }],
  ])("sends everything as is for a model with %s", (_, model) => {
    const checks = [check("a"), check("b")];

    expect(resolve(checks, new Aliases(model))).toEqual(["a can_view a (as is)", "b can_view b (as is)"]);
  });

  it("accepts the JSON a model is read as", () => {
    const aliases = new Aliases(JSON.parse(JSON.stringify(MODEL)));

    expect(resolve([check("a"), check("b", { relation: "viewer" })], aliases)).toEqual(["merged-1 viewer a,b"]);
  });
});

// A model with a user type and a document type with these relations.
function relations(documentRelations: Record<string, unknown>): AuthorizationModelLike {
  return { type_definitions: [{ type: "user" }, { type: "document", relations: documentRelations }] };
}

function deepFreeze<T>(value: T): T {
  if (typeof value === "object" && value !== null) {
    Object.values(value).forEach(deepFreeze);
    Object.freeze(value);
  }
  return value;
}

describe("reaches", () => {
  const relations = new Map([
    ["owner", { aliasOf: undefined, final: "owner" }],
    ["writer", { aliasOf: "owner", final: "owner" }],
    ["member", { aliasOf: "writer", final: "owner" }],
    ["admin", { aliasOf: "owner", final: "owner" }],
  ]);

  it.each<[string, string, boolean]>([
    ["member", "member", true],
    ["member", "writer", true],
    ["member", "owner", true],
    ["member", "admin", false],
    ["owner", "writer", false],
    ["unknown", "owner", false],
  ])("from %s to %s is %s", (from, target, want) => {
    expect(reaches(relations, from, target)).toBe(want);
  });
});

describe("more than 100 contextual tuples", () => {
  it("sends the check as is, since the server rejects it", () => {
    const tuples = (count: number): Tuple[] =>
      Array.from({ length: count }, (_, index) => ({
        user: "user:anne",
        relation: "viewer",
        object: `document:${index + 2}`,
      }));
    const checks = [
      check("a", { contextualTuples: tuples(100) }),
      check("b", { contextualTuples: tuples(100) }),
      check("c", { contextualTuples: tuples(101) }),
      check("d", { contextualTuples: tuples(101) }),
    ];

    expect(resolve(checks)).toEqual(["merged-1 viewer a,b", "c can_view c (as is)", "d can_view d (as is)"]);
  });
});
