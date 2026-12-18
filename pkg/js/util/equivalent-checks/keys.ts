import type { Check, Condition, Tuple } from "./types";

/** The most contextual tuples the server accepts on a check. A check with more is sent as is. */
const MAX_CONTEXTUAL_TUPLES = 100;

// The key of no context, no contextual tuples or no condition.
const ABSENT = "-";

/** Thrown for a value that can't be compared. */
class NotComparable extends Error {}

/** A contextual tuple, read once. Its condition is keyed only for a check that could merge. */
export interface TupleItem {
  /** A key of the tuple's user, relation and object. */
  readonly fields: string;
  readonly condition: unknown;
}

/** What one pass over a check's contextual tuples finds. */
export interface Tuples {
  /** Whether the check must be sent as is. */
  readonly asIs: boolean;
  /** The tuples, or undefined for no contextual tuples. */
  readonly items?: readonly TupleItem[];
}

const AS_IS: Tuples = { asIs: true };
const NO_TUPLES: Tuples = { asIs: false };

/**
 * Reads a check's contextual tuples once. The check is sent as is if they aren't a list of tuples
 * with string fields, if there are more than the server accepts, or if they repeat a user,
 * relation and object, whatever their conditions.
 */
export function readTuples(check: Check): Tuples {
  try {
    const tuples: unknown = check.contextualTuples;
    if (tuples === undefined || tuples === null) {
      return NO_TUPLES;
    }
    if (!Array.isArray(tuples) || tuples.length > MAX_CONTEXTUAL_TUPLES) {
      return AS_IS;
    }

    const seen = new Set<string>();
    const items: TupleItem[] = [];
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
      items.push({ fields, condition });
    }

    return { asIs: false, items };
  } catch {
    // A getter or proxy that threw while the tuples were read.
    return AS_IS;
  }
}

/**
 * Builds the keys of checks that could merge. Create one per resolve call: it keeps the key of
 * each context object, so a context shared by many checks is walked once.
 */
export class Keys {
  // An ID for each context key, so a check's key stays short however large its context is.
  private readonly ids = new Map<string, number>();
  // The ID of each context object's key, or null if it can't be compared.
  private readonly contexts = new WeakMap<object, number | null>();

  /**
   * Returns a key that's equal only for checks with these fields whose context and contextual
   * tuples the server sees as equal, or undefined if they can't be compared.
   */
  check(check: Check, fields: string, tuples: readonly TupleItem[] | undefined): string | undefined {
    try {
      const context = this.context(check);
      if (tuples === undefined) {
        return fields + context + ABSENT;
      }

      // Sorted, so order doesn't matter but repeats would.
      const keys = tuples.map((tuple) => tuple.fields + this.condition(tuple.condition));
      return `${fields}${context}[${keys.sort().join("")}]`;
    } catch {
      // Not plain data, a cycle, nesting too deep for the stack, or a getter or proxy that threw.
      return undefined;
    }
  }

  // The key of the owner's context. Throws if it can't be compared.
  private context(owner: { readonly context?: unknown }): string {
    const context = owner.context;
    if (context === undefined || context === null) {
      return ABSENT;
    }
    if (typeof context !== "object" || Array.isArray(context)) {
      throw new NotComparable();
    }

    let id = this.contexts.get(context);
    if (id === undefined) {
      // Stays null if the walk throws, so a context that can't be compared is walked once.
      this.contexts.set(context, null);
      id = this.idOf(appendValue("", context));
      this.contexts.set(context, id);
    }
    if (id === null) {
      throw new NotComparable();
    }
    return `{${id}}`;
  }

  // The key of a tuple's condition. Throws if it can't be compared.
  private condition(condition: unknown): string {
    if (condition === undefined || condition === null) {
      return ABSENT;
    }

    const { name } = condition as Partial<Condition>;
    if (typeof name !== "string") {
      throw new NotComparable();
    }
    return appendString("", name) + this.context(condition as Partial<Condition>);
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
