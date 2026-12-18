import type { Check, Condition, Tuple } from "./types";

/** The most contextual tuples the server accepts on a check. A check with more is sent as is. */
const MAX_CONTEXTUAL_TUPLES = 100;

// The key of no context, no contextual tuples or no condition.
const ABSENT = "-";

/** Thrown for a value that can't be compared. */
class NotComparable extends Error {}

/** What one pass over a check's contextual tuples finds. */
export interface TuplesKey {
  /** Whether the check must be sent as is. */
  readonly asIs: boolean;
  /** Equal only for the same tuples in any order, or undefined if they can't be compared. */
  readonly key?: string;
}

const AS_IS: TuplesKey = { asIs: true };

/**
 * Builds the keys of checks' contexts and contextual tuples. Create one per resolve call: it keeps
 * the key of each context object, so a context shared by many checks is walked once.
 */
export class Keys {
  // An ID for each context key, so a check's key stays short however large its context is.
  private readonly ids = new Map<string, number>();
  // The ID of each context object's key, or null if it can't be compared.
  private readonly contexts = new WeakMap<object, number | null>();

  /**
   * Returns a key of the owner's context that's equal only for contexts the server sees as equal,
   * or undefined if it can't be compared.
   */
  context(owner: { readonly context?: unknown }): string | undefined {
    try {
      const context = owner.context;
      if (context === undefined || context === null) {
        return ABSENT;
      }
      if (typeof context !== "object" || Array.isArray(context)) {
        return undefined;
      }

      let id = this.contexts.get(context);
      if (id === undefined) {
        // Stays null if the walk throws, so a context that can't be compared is walked once.
        this.contexts.set(context, null);
        id = this.idOf(appendValue("", context));
        this.contexts.set(context, id);
      }
      return id === null ? undefined : `{${id}}`;
    } catch {
      // Not plain data, a cycle, nesting too deep for the stack, or a getter or proxy that threw.
      return undefined;
    }
  }

  /**
   * Reads a check's contextual tuples once. The check is sent as is if they aren't a list of
   * tuples with string fields, if there are more than the server accepts, or if they repeat a
   * user, relation and object, whatever their conditions.
   */
  contextualTuples(check: Check): TuplesKey {
    try {
      const tuples: unknown = check.contextualTuples;
      if (tuples === undefined || tuples === null) {
        return { asIs: false, key: ABSENT };
      }
      if (!Array.isArray(tuples) || tuples.length > MAX_CONTEXTUAL_TUPLES) {
        return AS_IS;
      }

      const seen = new Set<string>();
      const keys: string[] = [];
      let comparable = true;
      for (let index = 0; index < tuples.length; index++) {
        const tuple: unknown = tuples[index];
        if (typeof tuple !== "object" || tuple === null) {
          return AS_IS;
        }

        const { user, relation, object, condition } = tuple as Partial<Tuple>;
        if (typeof user !== "string" || typeof relation !== "string" || typeof object !== "string") {
          return AS_IS;
        }

        const fields = stringsKey(user, relation, object);
        if (seen.has(fields)) {
          return AS_IS;
        }
        seen.add(fields);

        const key = this.condition(condition);
        if (key === undefined) {
          comparable = false;
        }
        keys.push(fields + key);
      }

      // Sorted, so order doesn't matter but repeats would.
      return { asIs: false, key: comparable ? `[${keys.sort().join("")}]` : undefined };
    } catch {
      // A getter or proxy that threw while the tuples were read.
      return AS_IS;
    }
  }

  // The key of a tuple's condition, or undefined if it can't be compared.
  private condition(condition: unknown): string | undefined {
    if (condition === undefined || condition === null) {
      return ABSENT;
    }

    const { name } = condition as Partial<Condition>;
    const context = this.context(condition as Partial<Condition>);
    return typeof name !== "string" || context === undefined ? undefined : appendString("", name) + context;
  }

  private idOf(key: string): number {
    let id = this.ids.get(key);
    if (id === undefined) {
      id = this.ids.size;
      this.ids.set(key, id);
    }
    return id;
  }
}

/** Returns a key of the strings, in order. */
export function stringsKey(...texts: string[]): string {
  return texts.reduce(appendString, "");
}

/**
 * Appends a key of the value: equal only for values the server sees as equal, with object keys
 * sorted. Throws for anything but plain data.
 */
export function appendValue(key: string, value: unknown): string {
  switch (typeof value) {
    case "boolean":
      return key + (value ? "t" : "f");
    case "number":
      if (!Number.isFinite(value)) {
        throw new NotComparable();
      }
      // A condition can tell 0 and -0 apart, but String(-0) is "0".
      return appendString(`${key}d`, Object.is(value, -0) ? "-0" : String(value));
    case "string":
      return appendString(`${key}s`, value);
    case "object":
      if (value === null) {
        return `${key}n`;
      }
      return Array.isArray(value) ? appendList(key, value) : appendObject(key, value);
    default:
      // undefined, bigint, symbol or function.
      throw new NotComparable();
  }
}

function appendList(key: string, list: readonly unknown[]): string {
  if (Object.getPrototypeOf(list) !== Array.prototype) {
    throw new NotComparable();
  }

  // Not forEach, which skips holes. A hole reads as undefined, which can't be compared.
  key += "[";
  for (let index = 0; index < list.length; index++) {
    key = appendValue(key, list[index]);
  }
  return `${key}]`;
}

function appendObject(key: string, object: object): string {
  const prototype = Object.getPrototypeOf(object);
  if (prototype !== Object.prototype && prototype !== null) {
    throw new NotComparable();
  }

  key += "{";
  for (const name of Object.keys(object).sort()) {
    key = appendValue(appendString(key, name), (object as Readonly<Record<string, unknown>>)[name]);
  }
  return `${key}}`;
}

// Appends text with its length first, so it can't run into what follows.
function appendString(key: string, text: string): string {
  return `${key}${text.length}:${text}`;
}
