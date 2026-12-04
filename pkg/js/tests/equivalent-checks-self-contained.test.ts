// openfga/js-sdk copies equivalent-checks/ at a pinned commit, so it must not use anything outside
// the folder: no other pkg/js modules, no packages (antlr4, ajv, yaml, @openfga/sdk), and no Node
// or DOM APIs.
import { describe, expect, it } from "@jest/globals";
import * as fs from "fs";
import * as path from "path";
import * as ts from "typescript";

const FOLDER = path.join(__dirname, "..", "equivalent-checks");
const FILES = fs
  .readdirSync(FOLDER)
  .filter((name) => name.endsWith(".ts"))
  .map((name) => path.join(FOLDER, name));

// Every module a file names: imports, exports, import("..."), require("...") and import types.
function moduleNames(file: string): string[] {
  const source = ts.createSourceFile(file, fs.readFileSync(file, "utf-8"), ts.ScriptTarget.Latest, true);
  const names: string[] = [];
  const text = (node: ts.Node | undefined) => (node !== undefined && ts.isStringLiteralLike(node) ? node.text : "?");

  const visit = (node: ts.Node) => {
    if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier !== undefined) {
      names.push(text(node.moduleSpecifier));
    } else if (ts.isImportEqualsDeclaration(node) && ts.isExternalModuleReference(node.moduleReference)) {
      names.push(text(node.moduleReference.expression));
    } else if (
      ts.isCallExpression(node) &&
      (node.expression.kind === ts.SyntaxKind.ImportKeyword ||
        (ts.isIdentifier(node.expression) && node.expression.text === "require"))
    ) {
      names.push(text(node.arguments[0]));
    } else if (ts.isImportTypeNode(node) && ts.isLiteralTypeNode(node.argument)) {
      names.push(text(node.argument.literal));
    }
    ts.forEachChild(node, visit);
  };
  visit(source);

  return names.concat(
    source.referencedFiles.map((reference) => reference.fileName),
    source.typeReferenceDirectives.map((reference) => `types:${reference.fileName}`),
  );
}

describe("equivalent-checks folder", () => {
  it("has files", () => {
    expect(FILES.length).toBeGreaterThan(0);
  });

  it.each(FILES.map((file) => [path.basename(file), file]))("%s only imports files in the folder", (_, file) => {
    const outside = moduleNames(file).filter(
      (name) => !name.startsWith("./") || path.dirname(path.resolve(FOLDER, name)) !== FOLDER,
    );

    expect(outside).toEqual([]);
  });

  it("compiles on its own with only ES2015, and no Node or DOM types", () => {
    const program = ts.createProgram(FILES, {
      target: ts.ScriptTarget.ES2015,
      module: ts.ModuleKind.CommonJS,
      moduleResolution: ts.ModuleResolutionKind.Node10,
      lib: ["lib.es2015.d.ts"],
      types: [],
      strict: true,
      noEmit: true,
    });

    const errors = ts
      .getPreEmitDiagnostics(program)
      .map((diagnostic) => ts.flattenDiagnosticMessageText(diagnostic.messageText, "\n"));
    const outside = program
      .getSourceFiles()
      .filter(
        (source) =>
          !program.isSourceFileDefaultLibrary(source) && path.dirname(path.resolve(source.fileName)) !== FOLDER,
      )
      .map((source) => source.fileName);

    expect(errors).toEqual([]);
    expect(outside).toEqual([]);
  });
});
