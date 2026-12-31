import {
  areModelsEquivalent,
  getModuleForObjectTypeRelation,
  isRelationAssignable,
  isModelModular,
} from "./model_utils";
import { transformDSLToJSONObject } from "../transformer";
import { AuthorizationModel, TypeDefinition, Userset, Usersets, Difference } from "@openfga/sdk";
import { describe } from "@jest/globals";

describe("model_utils", () => {
  describe("getModuleForObjectTypeRelation", () => {
    const typeDefWithModule: TypeDefinition = {
      type: "type1",
      relations: {
        relation1: {},
        relation2: {},
        relation3: {},
        relation4: {},
      },
      metadata: {
        module: "type_module1",
        relations: {
          relation1: { module: "module1" },
          relation2: { module: "" },
          relation3: {},
          relation5: {},
        },
      },
    };

    const typeDefWithoutModule: TypeDefinition = {
      type: "type2",
      relations: {
        relation7: {},
      },
    };

    test("Relation exists and has a module", () => {
      const result = getModuleForObjectTypeRelation(typeDefWithModule, "relation1");
      expect(result).toBe("module1");
    });

    test("Relation exists but has an empty string as a module, type has a module", () => {
      const result = getModuleForObjectTypeRelation(typeDefWithModule, "relation2");
      expect(result).toBe("type_module1");
    });

    test("Relation exists but does not have a module, type has a module", () => {
      const result = getModuleForObjectTypeRelation(typeDefWithModule, "relation3");
      expect(result).toBe("type_module1");
    });

    test("Relation exists but does not have metadata, type has a module", () => {
      const result = getModuleForObjectTypeRelation(typeDefWithModule, "relation4");
      expect(result).toBe("type_module1");
    });

    test("Relation does not exist", () => {
      expect(() => {
        getModuleForObjectTypeRelation(typeDefWithModule, "relation5");
      }).toThrow("relation relation5 does not exist in type type1");
    });

    test("Relation does not exist 2", () => {
      expect(() => {
        getModuleForObjectTypeRelation(typeDefWithModule, "relation6");
      }).toThrow("relation relation6 does not exist in type type1");
    });

    test("Relation exists but does not have a module, type does not have a module", () => {
      const result = getModuleForObjectTypeRelation(typeDefWithoutModule, "relation7");
      expect(result).toBeUndefined();
    });
  });

  describe("isRelationAssignable", () => {
    test("Relation definition has a key 'this'", () => {
      const relDef: Userset = { this: {} };
      expect(isRelationAssignable(relDef)).toBe(true);
    });

    test("Relation definition has a key 'union' with a child that has a key 'this'", () => {
      const relDef: Userset = { union: { child: [{ this: {} }] } as Usersets };
      expect(isRelationAssignable(relDef)).toBe(true);
    });

    test("Relation definition has a key 'intersection' with a child that has a key 'this'", () => {
      const relDef: Userset = { intersection: { child: [{ this: {} }] } as Usersets };
      expect(isRelationAssignable(relDef)).toBe(true);
    });

    test("Relation definition has a key 'difference' with base having a key 'this'", () => {
      const relDef: Userset = { difference: { base: { this: {} }, subtract: {} } as Difference };
      expect(isRelationAssignable(relDef)).toBe(true);
    });

    test("Relation definition has a key 'difference' with subtract having a key 'this'", () => {
      const relDef: Userset = { difference: { base: {}, subtract: { this: {} } } as Difference };
      expect(isRelationAssignable(relDef)).toBe(true);
    });

    test("Relation definition does not have any assignable keys", () => {
      const relDef: Userset = { union: { child: [{ intersection: { child: [{}] } }] } as Usersets };
      expect(isRelationAssignable(relDef)).toBe(false);
    });
  });

  describe("isModelModular", () => {
    test("Model with schema 1.2 and type with module is modular", () => {
      const model = {
        id: "test",
        schema_version: "1.2",
        type_definitions: [
          {
            type: "user",
            relations: {
              viewer: {},
            },
            metadata: {
              module: "user_module",
            },
          },
        ],
      } as AuthorizationModel;
      expect(isModelModular(model)).toBe(true);
    });

    test("Model with schema 1.2 and relation with module is modular", () => {
      const model = {
        id: "test",
        schema_version: "1.2",
        type_definitions: [
          {
            type: "document",
            relations: {
              viewer: {},
            },
            metadata: {
              relations: {
                viewer: { module: "viewer_module" },
              },
            },
          },
        ],
      } as AuthorizationModel;
      expect(isModelModular(model)).toBe(true);
    });

    test("Model with schema 1.1 and type with module is not modular", () => {
      const model = {
        id: "test",
        schema_version: "1.1",
        type_definitions: [
          {
            type: "user",
            relations: {
              viewer: {},
            },
            metadata: {
              module: "user_module",
            },
          },
        ],
      } as AuthorizationModel;
      expect(isModelModular(model)).toBe(false);
    });

    test("Model with schema 1.2 but no modules is not modular", () => {
      const model = {
        id: "test",
        schema_version: "1.2",
        type_definitions: [
          {
            type: "user",
            relations: {
              viewer: {},
            },
          },
        ],
      } as AuthorizationModel;
      expect(isModelModular(model)).toBe(false);
    });

    test("Model with schema 1.2 and empty string module is not modular", () => {
      const model = {
        id: "test",
        schema_version: "1.2",
        type_definitions: [
          {
            type: "user",
            relations: {
              viewer: {},
            },
            metadata: {
              module: "",
            },
          },
        ],
      } as AuthorizationModel;
      expect(isModelModular(model)).toBe(false);
    });

    test("Model with schema 1.2, no type module, but relation with module is modular", () => {
      const model = {
        id: "test",
        schema_version: "1.2",
        type_definitions: [
          {
            type: "document",
            relations: {
              viewer: {},
              editor: {},
            },
            metadata: {
              relations: {
                editor: { module: "editor_module" },
              },
            },
          },
        ],
      } as AuthorizationModel;
      expect(isModelModular(model)).toBe(true);
    });

    test("Model with no schema version throws error", () => {
      const model = {
        id: "test",
        schema_version: undefined as unknown as string,
        type_definitions: [
          {
            type: "user",
            relations: {
              viewer: {},
            },
            metadata: {
              module: "user_module",
            },
          },
        ],
      } as AuthorizationModel;
      expect(() => isModelModular(model)).toThrow("Unsupported schema version: undefined");
    });

    test("Model with unsupported schema version throws error", () => {
      const model = {
        id: "test",
        schema_version: "2.0",
        type_definitions: [
          {
            type: "user",
            relations: {
              viewer: {},
            },
            metadata: {
              module: "user_module",
            },
          },
        ],
      } as AuthorizationModel;
      expect(() => isModelModular(model)).toThrow("Unsupported schema version: 2.0");
    });

    test("Model with empty type definitions is not modular", () => {
      const model = {
        id: "test",
        schema_version: "1.2",
        type_definitions: [],
      } as AuthorizationModel;
      expect(isModelModular(model)).toBe(false);
    });
  });
});

describe("areModelsEquivalent", () => {
  const baseModel = `model
  schema 1.1

type user

type group
  relations
    define member: [user, group#member]

type document
  relations
    define blocked: [user]
    define owner: [user]
    define editor: [user, group#member with in_office] or owner
    define viewer: ([user, user:*] or editor or owner) but not blocked
    define approver: editor and owner

condition in_office(ip: ipaddress) {
  ip.in_cidr("10.0.0.0/8")
}
`;

  const testCases: { name: string; dsl: string; equivalent: boolean }[] = [
    { name: "same model", dsl: baseModel, equivalent: true },
    {
      name: "types and relations in a different order",
      dsl: `model
  schema 1.1

type document
  relations
    define approver: editor and owner
    define viewer: ([user, user:*] or editor or owner) but not blocked
    define editor: [user, group#member with in_office] or owner
    define owner: [user]
    define blocked: [user]

type group
  relations
    define member: [user, group#member]

type user

condition in_office(ip: ipaddress) {
  ip.in_cidr("10.0.0.0/8")
}
`,
      equivalent: true,
    },
    {
      name: "directly related user types and union and intersection children in a different order",
      dsl: `model
  schema 1.1

type user

type group
  relations
    define member: [group#member, user]

type document
  relations
    define blocked: [user]
    define owner: [user]
    define editor: [group#member with in_office, user] or owner
    define viewer: ([user:*, user] or owner or editor) but not blocked
    define approver: owner and editor

condition in_office(ip: ipaddress) {
  ip.in_cidr("10.0.0.0/8")
}
`,
      equivalent: true,
    },
    {
      name: "condition expression with different surrounding whitespace",
      dsl: `model
  schema 1.1

type user

type group
  relations
    define member: [user, group#member]

type document
  relations
    define blocked: [user]
    define owner: [user]
    define editor: [user, group#member with in_office] or owner
    define viewer: ([user, user:*] or editor or owner) but not blocked
    define approver: editor and owner

condition in_office(ip: ipaddress) {

  ip.in_cidr("10.0.0.0/8")

}
`,
      equivalent: true,
    },
    {
      name: "added relation",
      dsl: baseModel.replace(
        "    define approver: editor and owner",
        "    define approver: editor and owner\n    define commenter: [user]",
      ),
      equivalent: false,
    },
    {
      name: "removed directly related user type",
      dsl: baseModel.replace("define member: [user, group#member]", "define member: [user]"),
      equivalent: false,
    },
    {
      name: "union changed to intersection",
      dsl: baseModel.replace(
        "define editor: [user, group#member with in_office] or owner",
        "define editor: [user, group#member with in_office] and owner",
      ),
      equivalent: false,
    },
    {
      name: "changed condition expression",
      dsl: baseModel.replace('ip.in_cidr("10.0.0.0/8")', 'ip.in_cidr("192.168.0.0/16")'),
      equivalent: false,
    },
    {
      name: "wildcard dropped",
      dsl: baseModel.replace("[user, user:*]", "[user]"),
      equivalent: false,
    },
    {
      name: "condition dropped from a type restriction",
      dsl: baseModel.replace("group#member with in_office", "group#member"),
      equivalent: false,
    },
    {
      name: "condition parameter type changed",
      dsl: baseModel.replace("ip: ipaddress", "ip: string"),
      equivalent: false,
    },
    {
      name: "schema version changed",
      dsl: baseModel.replace("schema 1.1", "schema 1.2"),
      equivalent: false,
    },
  ];

  const base = transformDSLToJSONObject(baseModel);

  testCases.forEach((testCase) => {
    test(testCase.name, () => {
      const model = transformDSLToJSONObject(testCase.dsl);

      expect(areModelsEquivalent(base, model)).toBe(testCase.equivalent);
      expect(areModelsEquivalent(model, base)).toBe(testCase.equivalent);
    });
  });

  test("model IDs are ignored", () => {
    const model1 = { ...transformDSLToJSONObject(baseModel), id: "model-1" };
    const model2 = { ...transformDSLToJSONObject(baseModel), id: "model-2" };

    expect(areModelsEquivalent(model1, model2)).toBe(true);
  });

  test("nested unions are flattened", () => {
    const flat = transformDSLToJSONObject(`model
  schema 1.1
type user
type document
  relations
    define viewer: [user] or owner or editor
    define owner: [user]
    define editor: [user]
`);
    const nested = JSON.parse(JSON.stringify(flat));
    const documentType = nested.type_definitions.find((typeDef: TypeDefinition) => typeDef.type === "document");
    const children = documentType.relations.viewer.union.child;
    documentType.relations.viewer.union.child = [children[0], { union: { child: [children[1], children[2]] } }];

    expect(areModelsEquivalent(flat, nested)).toBe(true);
  });

  test("module and source file names are compared", () => {
    const model1 = transformDSLToJSONObject(baseModel);
    const model2 = transformDSLToJSONObject(baseModel);
    const model3 = transformDSLToJSONObject(baseModel);
    const documentType = (model: typeof model1) =>
      model.type_definitions.find((typeDef) => typeDef.type === "document")!;

    documentType(model2).metadata = { module: "core", source_info: { file: "document.fga" } };
    documentType(model3).metadata = { module: "core", source_info: { file: "document.fga" } };

    expect(areModelsEquivalent(model1, model2)).toBe(false);
    expect(areModelsEquivalent(model2, model3)).toBe(true);
  });

  test("empty metadata is ignored", () => {
    const model1 = transformDSLToJSONObject(baseModel);
    const model2 = JSON.parse(JSON.stringify(model1));
    const userType = model2.type_definitions.find((typeDef: TypeDefinition) => typeDef.type === "user");

    userType.metadata = {
      module: "",
      source_info: { file: "" },
      relations: {
        viewer: { module: "", source_info: { file: "" }, directly_related_user_types: [] },
      },
    };

    expect(areModelsEquivalent(model1, model2)).toBe(true);
  });

  test("condition module and source file names are compared", () => {
    const model1 = transformDSLToJSONObject(baseModel);
    const model2 = JSON.parse(JSON.stringify(model1));
    const model3 = JSON.parse(JSON.stringify(model1));

    model2.conditions.in_office.metadata = { module: "core", source_info: { file: "cond.fga" } };
    model3.conditions.in_office.metadata = { module: "core", source_info: { file: "cond.fga" } };

    expect(areModelsEquivalent(model1, model2)).toBe(false);
    expect(areModelsEquivalent(model2, model3)).toBe(true);
  });

  test("difference operands keep their order", () => {
    const model1 = transformDSLToJSONObject(baseModel);
    const model2 = JSON.parse(JSON.stringify(model1));
    const viewer = (model: typeof model1) =>
      model.type_definitions.find((typeDef) => typeDef.type === "document")!.relations!.viewer;

    const difference = viewer(model2).difference!;
    viewer(model2).difference = { base: difference.subtract, subtract: difference.base };

    expect(areModelsEquivalent(model1, model2)).toBe(false);
  });

  test("duplicate children are ignored", () => {
    const model1 = transformDSLToJSONObject(baseModel);
    const model2 = JSON.parse(JSON.stringify(model1));
    const viewer = model2.type_definitions.find((typeDef: TypeDefinition) => typeDef.type === "document").relations
      .viewer;
    const children = viewer.difference.base.union.child;

    viewer.difference.base.union.child = [...children, ...children];

    expect(areModelsEquivalent(model1, model2)).toBe(true);
  });

  test("null and undefined models", () => {
    const model = transformDSLToJSONObject(baseModel);

    expect(areModelsEquivalent(null, null)).toBe(true);
    expect(areModelsEquivalent(undefined, undefined)).toBe(true);
    expect(areModelsEquivalent(model, null)).toBe(false);
    expect(areModelsEquivalent(null, model)).toBe(false);
  });
});
