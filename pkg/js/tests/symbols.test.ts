import { describe, expect, it } from "@jest/globals";
import { parseSymbols, SymbolDeclaration, SymbolReference, SymbolSpan } from "../transformer";

const model = [
  "model",
  "  schema 1.1",
  "type user",
  "type team",
  "  relations",
  "    define member: [user, team#member, team:*]",
  "type document",
  "  relations",
  "    define parent: [team]",
  "    define viewer: [user with active] or member from parent",
  "    # define commented: [user]",
  "condition active(x: int) { x > 0 }",
  "condition matches_template(body: string) {",
  "  body == '''",
  "type user",
  "'''",
  "}",
].join("\n");

function text(source: string, { start, end }: SymbolSpan): string {
  return source.slice(start, end);
}

function declarations(source: string): [string, string, string | undefined][] {
  const { types, conditions } = parseSymbols(source);
  return [
    ...types.flatMap(({ declaration, relations }) => [
      declaration,
      ...relations.map((relation) => relation.declaration),
    ]),
    ...conditions.flatMap(({ declaration, parameters }) => [declaration, ...parameters]),
  ].map(({ kind, nameSpan, owner }: SymbolDeclaration) => [kind, text(source, nameSpan), owner]);
}

function references(source: string): [string, string, string | undefined][] {
  return parseSymbols(source).references.map((reference: SymbolReference) => [
    reference.kind,
    text(source, reference.span),
    reference.kind === "relation" ? `${reference.type}${reference.tupleset ? ` from ${reference.tupleset}` : ""}` : "",
  ]);
}

describe("parseSymbols", () => {
  it("lists declarations with their owners", () => {
    expect(declarations(model)).toEqual([
      ["type", "user", undefined],
      ["type", "team", undefined],
      ["relation", "member", "team"],
      ["type", "document", undefined],
      ["relation", "parent", "document"],
      ["relation", "viewer", "document"],
      ["condition", "active", undefined],
      ["conditionParam", "x", "active"],
      ["condition", "matches_template", undefined],
      ["conditionParam", "body", "matches_template"],
    ]);
  });

  it("spans whole declarations", () => {
    const { types, conditions } = parseSymbols(model);
    expect(text(model, types[1].declaration.span)).toBe(
      ["type team", "  relations", "    define member: [user, team#member, team:*]"].join("\n"),
    );
    expect(text(model, types[2].relations[1].declaration.span)).toBe(
      "define viewer: [user with active] or member from parent",
    );
    expect(text(model, conditions[1].declaration.span)).toBe(
      ["condition matches_template(body: string) {", "  body == '''", "type user", "'''", "}"].join("\n"),
    );
    expect(text(model, conditions[1].parameters[0].span)).toBe("body: string");
  });

  it("lists references in type definitions", () => {
    expect(references(model)).toEqual([
      ["type", "user", ""],
      ["type", "team", ""],
      ["relation", "member", "team"],
      ["type", "team", ""],
      ["type", "team", ""],
      ["condition", "active", ""],
      ["type", "user", ""],
      ["relation", "member", "document from parent"],
      ["relation", "parent", "document"],
    ]);
    expect(parseSymbols(model).references[0]).toMatchObject({ enclosingType: "team" });
  });

  it("lists the types directly assignable to each relation", () => {
    const [, team, document] = parseSymbols(model).types;
    expect(team.relations[0].directTypes).toEqual(["user"]);
    expect(document.relations.map(({ directTypes }) => directTypes)).toEqual([["team"], ["user"]]);
  });

  it("tags module declarations and marks `extend type` headers as references to the base type", () => {
    const source = [
      "module confluence",
      "",
      "extend type organization",
      "  relations",
      "    define can_create_page: member",
      "",
      "type space // a comment",
      "  relations",
      "    define organization: [organization]",
      "condition active(x: int) { x > 0 }",
    ].join("\n");
    const { types, conditions, references } = parseSymbols(source);

    expect(types.map(({ declaration }) => [declaration.name, declaration.module, declaration.extension])).toEqual([
      ["organization", "confluence", true],
      ["space", "confluence", false],
    ]);
    expect(types[1].relations.map(({ declaration, directTypes }) => [declaration.name, directTypes])).toEqual([
      ["organization", ["organization"]],
    ]);
    expect(conditions[0].declaration.module).toBe("confluence");
    expect(references[0]).toEqual({
      kind: "type",
      name: "organization",
      excludeExtensions: true,
      span: types[0].declaration.nameSpan,
      enclosingType: "organization",
      module: "confluence",
    });
  });

  it("skips `//` and `#` comments at the end of a line, with or without a space before them", () => {
    const source = [
      "model",
      "  schema 1.1",
      "type user",
      "type folder // a comment",
      "  relations",
      "    define viewer: [user] // a comment",
      "    define editor: [user]// a comment",
      "    define owner: [user] # a comment",
      "    define can_view: viewer or editor or owner",
    ].join("\n");

    expect(declarations(source)).toEqual([
      ["type", "user", undefined],
      ["type", "folder", undefined],
      ["relation", "viewer", "folder"],
      ["relation", "editor", "folder"],
      ["relation", "owner", "folder"],
      ["relation", "can_view", "folder"],
    ]);
    expect(references(source).slice(-3)).toEqual([
      ["relation", "viewer", "folder"],
      ["relation", "editor", "folder"],
      ["relation", "owner", "folder"],
    ]);
  });

  it.each([
    ["LF", "\n"],
    ["CRLF", "\r\n"],
  ])("keeps going past unfinished definitions (%s)", (_, eol) => {
    const source = [
      "model",
      "  schema 1.1",
      "type user-group",
      "type broken",
      "  relations",
      "    define incomplete:",
      "    define incomplete_from: member from ",
      "type company/team",
      "  relations",
      "    define can.read: [user-group]",
    ].join(eol);

    expect(() => parseSymbols(source)).not.toThrow();
    expect(declarations(source)).toEqual([
      ["type", "user-group", undefined],
      ["type", "broken", undefined],
      ["relation", "incomplete", "broken"],
      ["relation", "incomplete_from", "broken"],
      ["type", "company/team", undefined],
      ["relation", "can.read", "company/team"],
    ]);
    expect(references(source)).toEqual([["type", "user-group", ""]]);
  });

  it("reports offsets in an indented model, as embedded in a .fga.yaml file", () => {
    const indented = model
      .split("\n")
      .map((line) => `  ${line}`)
      .join("\n");
    expect(declarations(indented)).toEqual(declarations(model));
    expect(references(indented)).toEqual(references(model));
  });
});
