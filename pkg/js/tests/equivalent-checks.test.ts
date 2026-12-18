import { beforeEach, describe, expect, it } from "@jest/globals";
import { Aliases, type AuthorizationModelLike, type Check, type Group, type Tuple } from "../util/equivalent-checks";
import { appendValue, Keys, MAX_KEY_LENGTH, readTuples, stringsKey } from "../util/equivalent-checks/keys";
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

// A value whose deepest value is `depth` levels below the top-level object.
function nested(depth: number, value: unknown = 1): object {
  for (let level = 0; level < depth; level++) {
    value = { k: value };
  }
  return value as object;
}

// An object that holds itself.
function cycle(): object {
  const value: Record<string, unknown> = { a: 1 };
  value.self = { list: [value] };
  return value;
}

function withHole(): unknown[] {
  const list = [1, 2, 3];
  delete list[1];
  return list;
}

// A contextual tuple on document:2 with a condition named c that has this context.
function conditionTuple(context: unknown, object = "document:2"): Tuple {
  return { user: "user:anne", relation: "viewer", object, condition: { name: "c", context: context as object } };
}

class Point {
  x = 1;
}

class List extends Array<number> {}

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
      ["an object that holds itself", cycle()],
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
      ["an object that holds itself", cycle()],
    ])("does not merge a context that is %s", (_, context) => {
      const checks = [check("a", { context: context as object }), check("b", { context: context as object })];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b"]);
    });

    it.each<[string, unknown]>([
      ["NaN", { x: NaN }],
      ["a class instance", new Point()],
      ["an object that holds itself", cycle()],
    ])("does not merge a condition context with %s", (_, context) => {
      const contextualTuples = [conditionTuple(context)];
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

    it("does not throw for nesting 10,000 levels deep", () => {
      const checks = [check("a", { context: nested(10_000) }), check("b", { context: nested(10_000) })];

      expect(() => ALIASES.resolve(checks)).not.toThrow();
    });

    it("merges nesting 1,000 levels deep", () => {
      const checks = [check("a", { context: nested(1000) }), check("b", { context: nested(1000) })];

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
      ["true and false", { x: true }, { x: false }, false],
      ["null and a missing field", { x: null }, {}, false],
      ["keys in a different order", { a: 1, b: { c: 2, d: 3 } }, { b: { d: 3, c: 2 }, a: 1 }, true],
      ["lists in a different order", { x: [1, 2] }, { x: [2, 1] }, false],
      ["lists with a repeated item", { x: [1] }, { x: [1, 1] }, false],
      ["a string and a list holding it", { x: "a" }, { x: ["a"] }, false],
      ["strings that look like JSON", { x: '{"a":1}' }, { x: { a: 1 } }, false],
      ["strings that look like a key", { x: "a", y: "b" }, { x: "a1:ys1:b" }, false],
      ["quotes and backslashes", { x: '"\\' }, JSON.parse('{"x": "\\"\\\\"}'), true],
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

    it("only reads the contexts of checks that could merge", () => {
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

      const inConditions = [
        check("a", { contextualTuples: [conditionTuple(context())] }),
        check("b", { user: "user:bob", contextualTuples: [conditionTuple(context())] }),
      ];
      expect(resolve(inConditions)).toEqual(["a viewer a", "b viewer b"]);
      expect(reads).toBe(0);

      const sameUser = [check("a", { context: context() }), check("b", { context: context() })];
      expect(resolve(sameUser)).toEqual(["merged-1 viewer a,b"]);
      expect(reads).toBeGreaterThan(0);
    });
  });

  describe("shared contexts", () => {
    // Counts the times a context's keys are listed.
    function counted(value: object, reads: { count: number }): object {
      return new Proxy(value, {
        ownKeys(target) {
          reads.count++;
          return Reflect.ownKeys(target);
        },
      });
    }

    it("walks a context shared by many checks once", () => {
      const reads = { count: 0 };
      const context = counted({ x: 1 }, reads);
      const checks = Array.from({ length: 100 }, (_, index) => check(`c${index}`, { context }));

      expect(resolve(checks)).toHaveLength(1);
      expect(reads.count).toBe(1);
    });

    it("walks a condition context shared by many checks once", () => {
      const reads = { count: 0 };
      const contextualTuples = [conditionTuple(counted({ x: 1 }, reads))];
      const checks = Array.from({ length: 100 }, (_, index) => check(`c${index}`, { contextualTuples }));

      expect(resolve(checks)).toHaveLength(1);
      expect(reads.count).toBe(1);
    });

    it("walks a shared context that can't be compared once", () => {
      const reads = { count: 0 };
      const context = counted({ x: NaN }, reads);
      const checks = Array.from({ length: 100 }, (_, index) => check(`c${index}`, { context }));

      expect(resolve(checks)).toHaveLength(100);
      expect(reads.count).toBe(1);
    });

    it("merges equal contexts that are different objects", () => {
      const checks = [check("a", { context: { x: [1] } }), check("b", { context: { x: [1] } })];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b"]);
    });

    it("walks the context again on the next call", () => {
      const reads = { count: 0 };
      const context = counted({ x: 1 }, reads);
      const checks = [check("a", { context }), check("b", { context })];

      ALIASES.resolve(checks);
      ALIASES.resolve(checks);

      expect(reads.count).toBe(2);
    });
  });

  describe("key length limit", () => {
    const longString = (length: number) => "a".repeat(length);

    it("merges a check whose key is MAX_KEY_LENGTH long, but not one character longer", () => {
      // The key of a check without contextual tuples is its fields, its context's key and "-".
      const context = (length: number) => ({ x: longString(length) });
      const keyLength = (length: number) =>
        stringsKey("viewer", "user:anne", "document:1").length + appendValue("", context(length)).length + 1;
      const length = 999_954;
      expect(keyLength(length)).toBe(MAX_KEY_LENGTH);

      const at = [check("a", { context: context(length) }), check("b", { context: context(length) })];
      const over = [check("a", { context: context(length + 1) }), check("b", { context: context(length + 1) })];

      expect(resolve(at)).toEqual(["merged-1 viewer a,b"]);
      expect(resolve(over)).toEqual(["a viewer a", "b viewer b"]);
    });

    it.each<[string, () => Partial<Check>]>([
      ["a context", () => ({ context: { x: longString(MAX_KEY_LENGTH) } })],
      ["a condition context", () => ({ contextualTuples: [conditionTuple({ x: longString(MAX_KEY_LENGTH) })] })],
      [
        "a context and a condition context together",
        () => ({
          context: { x: longString(MAX_KEY_LENGTH / 2) },
          contextualTuples: [conditionTuple({ x: longString(MAX_KEY_LENGTH / 2) })],
        }),
      ],
      ["a user", () => ({ user: `user:${longString(MAX_KEY_LENGTH)}` })],
    ])("does not merge a check whose key is too long because of %s", (_, fields) => {
      const checks = [check("a", fields()), check("b", fields()), check("c"), check("d")];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b", "merged-1 viewer c,d"]);
    });

    it("sends as is a check whose contextual tuples are too long to key", () => {
      const user = `user:${longString(MAX_KEY_LENGTH)}`;
      const contextualTuples = [{ user, relation: "viewer", object: "document:2" }];

      expect(resolve([check("a", { contextualTuples }), check("b", { contextualTuples })])).toEqual([
        "a can_view a (as is)",
        "b can_view b (as is)",
      ]);
    });

    it("doesn't throw for a user of 200,000,000 characters in the check and its tuples", () => {
      const user = `user:${longString(200_000_000)}`;
      const contextualTuples = [
        { user, relation: "viewer", object: "document:2" },
        { user, relation: "can_view", object: "document:2" },
      ];
      const checks = [
        check("a", { user, contextualTuples }),
        check("b", { user, contextualTuples }),
        check("c", { user }),
        check("d", { user }),
      ];

      expect(resolve(checks)).toEqual(["a can_view a (as is)", "b can_view b (as is)", "c viewer c", "d viewer d"]);
    });

    it("stops early on a context that reuses one list, and doesn't merge it", () => {
      // [v, v] 26 times over: 2^27 values in 26 lists. The lists count the reads of their items.
      const reads = { count: 0 };
      let value: unknown = true;
      for (let level = 0; level < 26; level++) {
        value = new Proxy([value, value], {
          get(target, key, receiver) {
            reads.count++;
            return Reflect.get(target, key, receiver);
          },
        });
      }
      const context = { x: value };
      const checks = [check("a", { context }), check("b", { context }), check("c"), check("d")];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b", "merged-1 viewer c,d"]);
      expect(reads.count).toBeLessThan(2 * MAX_KEY_LENGTH);
    });
  });

  describe("getters", () => {
    // Getters, own or inherited, are read like any property, since the SDK reads a check's fields
    // before copying them.
    it("does not merge class instances whose context getters return different contexts", () => {
      class EuCheck {
        correlationId = "a";
        user = "user:anne";
        relation = "can_view";
        object = "document:1";
        get context() {
          return { region: "eu" };
        }
      }
      class UsCheck {
        correlationId = "b";
        user = "user:anne";
        relation = "viewer";
        object = "document:1";
        get context() {
          return { region: "us" };
        }
      }

      expect(resolve([new EuCheck(), new UsCheck()])).toEqual(["a viewer a", "b viewer b"]);
      expect(resolve([new EuCheck(), Object.assign(new EuCheck(), { correlationId: "b" })])).toEqual([
        "merged-1 viewer a,b",
      ]);
    });

    it.each<[string, () => Partial<Check>, () => Partial<Check>]>([
      ["in the context", () => ({ context: withGetter({}, "x", 1) }), () => ({ context: { x: 1 } })],
      ["as a list item", () => ({ context: { x: withGetter([1, 2], "1", 2) } }), () => ({ context: { x: [1, 2] } })],
      [
        "in a condition context",
        () => ({ contextualTuples: [conditionTuple(withGetter({}, "x", 1))] }),
        () => ({ contextualTuples: [conditionTuple({ x: 1 })] }),
      ],
      [
        "for a tuple's user",
        () => ({
          contextualTuples: [withGetter({ relation: "viewer", object: "document:2" }, "user", "user:anne") as Tuple],
        }),
        () => ({ contextualTuples: [{ user: "user:anne", relation: "viewer", object: "document:2" }] }),
      ],
    ])("merges a getter %s with the value it returns", (_, withAGetter, plain) => {
      const checks = [check("a", withAGetter()), check("b", plain())];

      expect(resolve(checks)).toEqual(["merged-1 viewer a,b"]);
      expect(calls).toBeGreaterThan(0);
    });

    it.each<[string, () => Partial<Check>]>([
      ["in the context", () => ({ context: throwingGetter({}, "x") })],
      ["in a condition context", () => ({ contextualTuples: [conditionTuple(throwingGetter({}, "x"))] })],
    ])("does not merge a value with a getter that throws %s", (_, fields) => {
      const checks = [check("a", fields()), check("b", fields()), check("c"), check("d")];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b", "merged-1 viewer c,d"]);
    });

    it("does not merge a check whose context getter throws", () => {
      const checks = [
        throwingGetter(check("a"), "context"),
        throwingGetter(check("b"), "context"),
        check("c"),
        check("d"),
      ];

      expect(resolve(checks)).toEqual(["a viewer a", "b viewer b", "merged-1 viewer c,d"]);
    });

    it("sends as is a check whose contextualTuples getter throws", () => {
      const checks = [throwingGetter(check("a"), "contextualTuples"), check("b"), check("c")];

      expect(resolve(checks)).toEqual(["a can_view a (as is)", "merged-1 viewer b,c"]);
    });
  });

  describe("contextual tuples", () => {
    const TUPLE: Tuple = { user: "user:anne", relation: "viewer", object: "document:2" };

    it.each<[string, Tuple[]]>([
      ["the same tuple", [TUPLE, { ...TUPLE }]],
      ["the same tuple with different conditions", [conditionTuple({ x: 1 }), conditionTuple({ x: 2 })]],
      ["the same tuple after one whose condition can't be compared", [conditionTuple({ x: NaN }), TUPLE, TUPLE]],
    ])("sends as is a check that repeats %s", (_, contextualTuples) => {
      expect(resolve([check("a", { contextualTuples }), check("b")])).toEqual(["a can_view a (as is)", "b viewer b"]);
    });

    it("sends as is a check whose contextual tuples throw while they're read", () => {
      const throwing = () =>
        new Proxy([{ ...TUPLE }], {
          get() {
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

    it("keeps a tuple's key short, whatever its condition context holds", () => {
      const withTuple = check("a", { contextualTuples: [conditionTuple({ x: '"' })] });

      expect(new Keys().check(withTuple, "f", readTuples(withTuple).items)).toBe(
        "f-[9:user:anne6:viewer10:document:21:c{0}]",
      );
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

  // Without types every check would be sent as is, so merging would be silently off.
  it.each<[string, unknown]>([
    ["{}", {}],
    ["type_definitions that are null", { type_definitions: null }],
    ["type_definitions that are empty", { type_definitions: [] }],
    ["the ReadAuthorizationModel response instead of its authorization_model", { authorization_model: MODEL }],
  ])("throws for a model with %s", (_, model) => {
    expect(() => new Aliases(model as AuthorizationModelLike)).toThrow(
      new TypeError(
        "The authorization model has no type_definitions (for a ReadAuthorizationModel response, pass its authorization_model)",
      ),
    );
  });

  it("sends everything as is for a model with types without relations", () => {
    const aliases = new Aliases({ type_definitions: [{ type: "user" }, { type: "document", relations: null }] });

    expect(resolve([check("a"), check("b")], aliases)).toEqual(["a can_view a (as is)", "b can_view b (as is)"]);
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

describe("appendValue", () => {
  it("writes each string once, with its length first, at any depth", () => {
    expect(appendValue("", { d: [null, true, false, 1.5], c: -0, a: ['"', { b: '\\"' }] })).toBe(
      '{1:a[s1:"{1:bs2:\\"}]1:cd2:-01:d[ntfd3:1.5]}',
    );
  });

  it("grows by the same length for each level of nesting", () => {
    for (const depth of [1, 10, 100]) {
      expect(appendValue("", nested(depth, '"'))).toHaveLength(5 * depth + 4);
    }
  });
});
