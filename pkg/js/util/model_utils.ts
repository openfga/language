import {
  AuthorizationModel,
  Condition,
  ConditionMetadata,
  ConditionParamTypeRef,
  Difference,
  Metadata,
  ObjectRelation,
  RelationMetadata,
  RelationReference,
  SourceInfo,
  TupleToUserset,
  TypeDefinition,
  Userset,
  Usersets,
} from "@openfga/sdk";
import { getSchemaVersionFromString, checkSchemaVersionSupportsModules } from "./schema_version";

/**
 * getModuleForObjectTypeRelation - returns the module for the given object type and relation in that type.
 * @param typeDef - A TypeDefinition object which contains metadata about the type.
 * @param relation - A string representing the relation whose module is to be retrieved.
 * @return string - A string representing the module for the given object type and relation.
 * @error error - An error if the relation does not exist.
 */
export function getModuleForObjectTypeRelation(typeDef: TypeDefinition, relation: string): string | undefined {
  if (!typeDef.relations?.[relation]) {
    throw new Error(`relation ${relation} does not exist in type ${typeDef.type}`);
  }

  const relationsMetadata = typeDef?.metadata?.relations || {};
  const relationMetadata = relationsMetadata[relation];

  if (!relationMetadata?.module) {
    return typeDef?.metadata?.module || undefined;
  }

  return relationMetadata.module;
}

/**
 * isRelationAssignable - returns true if the relation is assignable, as in the relation definition has a key "this" or any of its children have a key "this".
 * @param relDef - A Userset object representing a relation definition.
 * @return boolean - A boolean representing whether the relation definition has a key "this".
 */
export function isRelationAssignable(relDef: Userset): boolean {
  for (const key of Object.keys(relDef)) {
    const val = relDef[key as keyof Userset];
    if (key === "this") {
      return true;
    }

    if (key === "union" || key === "intersection") {
      for (const item of (val as Usersets).child) {
        if (isRelationAssignable(item)) {
          return true;
        }
      }
    }

    if (key === "difference") {
      if (isRelationAssignable((val as Difference).base) || isRelationAssignable((val as Difference).subtract)) {
        return true;
      }
    }
  }

  // ComputedUserset and TupleToUserset are not assignable
  return false;
}

/**
 * isModelModular - returns true if the model is modular.
 * A model is modular if it has schema version 1.2 and has at least one relation or object that has a module defined in its metadata.
 * @param model - An AuthorizationModel object.
 * @return boolean - A boolean representing whether the model is modular.
 * @throws error - An error if the model's schema version is not recognized.
 */
export function isModelModular(model: AuthorizationModel): boolean {
  const schemaVersion = getSchemaVersionFromString(model.schema_version);
  if (!checkSchemaVersionSupportsModules(schemaVersion)) {
    return false;
  }

  // Check if any type definition has a module defined
  for (const typeDef of model.type_definitions || []) {
    // Check if the type itself has a module
    if (typeDef.metadata?.module) {
      return true;
    }

    // Check if any relation has a module defined
    const relationsMetadata = typeDef.metadata?.relations || {};
    for (const relationMetadata of Object.values(relationsMetadata)) {
      if (relationMetadata.module) {
        return true;
      }
    }
  }

  return false;
}

function compareStrings(a: string, b: string): number {
  if (a < b) {
    return -1;
  }
  if (a > b) {
    return 1;
  }
  return 0;
}

function canonicalStringify(value: unknown): string {
  if (value === null || typeof value !== "object") {
    return JSON.stringify(value);
  }

  if (Array.isArray(value)) {
    return `[${value.map(canonicalStringify).join(",")}]`;
  }

  const record = value as Record<string, unknown>;
  const entries = Object.keys(record)
    .filter((key) => record[key] !== undefined)
    .sort(compareStrings)
    .map((key) => `${JSON.stringify(key)}:${canonicalStringify(record[key])}`);

  return `{${entries.join(",")}}`;
}

function normalizeSourceInfo(sourceInfo?: SourceInfo): SourceInfo | undefined {
  if (!sourceInfo?.file) {
    return undefined;
  }

  return { file: sourceInfo.file };
}

function normalizeConditionMetadata(metadata?: ConditionMetadata): ConditionMetadata | undefined {
  const module = metadata?.module || undefined;
  const sourceInfo = normalizeSourceInfo(metadata?.source_info);

  if (!module && !sourceInfo) {
    return undefined;
  }

  return {
    ...(module ? { module } : {}),
    ...(sourceInfo ? { source_info: sourceInfo } : {}),
  };
}

function normalizeRelationReference(reference: RelationReference): RelationReference {
  return {
    type: reference.type,
    ...(reference.relation ? { relation: reference.relation } : {}),
    ...(reference.wildcard !== undefined && reference.wildcard !== null ? { wildcard: {} } : {}),
    ...(reference.condition ? { condition: reference.condition } : {}),
  };
}

function normalizeRelationMetadata(metadata: RelationMetadata): RelationMetadata | undefined {
  const module = metadata.module || undefined;
  const sourceInfo = normalizeSourceInfo(metadata.source_info);

  const userTypes = new Map<string, RelationReference>();
  for (const reference of metadata.directly_related_user_types || []) {
    const normalized = normalizeRelationReference(reference);
    userTypes.set(canonicalStringify(normalized), normalized);
  }

  const directlyRelatedUserTypes = [...userTypes.entries()]
    .sort(([a], [b]) => compareStrings(a, b))
    .map(([, reference]) => reference);

  if (!module && !sourceInfo && directlyRelatedUserTypes.length === 0) {
    return undefined;
  }

  return {
    ...(module ? { module } : {}),
    ...(sourceInfo ? { source_info: sourceInfo } : {}),
    ...(directlyRelatedUserTypes.length > 0 ? { directly_related_user_types: directlyRelatedUserTypes } : {}),
  };
}

function normalizeMetadata(metadata?: Metadata): Metadata | undefined {
  if (!metadata) {
    return undefined;
  }

  const module = metadata.module || undefined;
  const sourceInfo = normalizeSourceInfo(metadata.source_info);

  const relations: { [key: string]: RelationMetadata } = {};
  for (const [relation, relationMetadata] of Object.entries(metadata.relations || {})) {
    const normalized = normalizeRelationMetadata(relationMetadata);
    if (normalized) {
      relations[relation] = normalized;
    }
  }

  if (!module && !sourceInfo && Object.keys(relations).length === 0) {
    return undefined;
  }

  return {
    ...(module ? { module } : {}),
    ...(sourceInfo ? { source_info: sourceInfo } : {}),
    ...(Object.keys(relations).length > 0 ? { relations } : {}),
  };
}

function normalizeChildren(children: Userset[], nested: (child: Userset) => Userset[] | undefined): Userset[] {
  const flattened: Userset[] = [];

  for (const child of children) {
    const normalized = normalizeUserset(child);
    const grandChildren = nested(normalized);

    if (grandChildren !== undefined) {
      flattened.push(...grandChildren);
      continue;
    }

    flattened.push(normalized);
  }

  const unique = new Map<string, Userset>();
  for (const child of flattened) {
    unique.set(canonicalStringify(child), child);
  }

  return [...unique.entries()].sort(([a], [b]) => compareStrings(a, b)).map(([, child]) => child);
}

function normalizeObjectRelation(relation: ObjectRelation): ObjectRelation {
  return {
    ...(relation.object ? { object: relation.object } : {}),
    ...(relation.relation ? { relation: relation.relation } : {}),
  };
}

function normalizeUserset(userset: Userset): Userset {
  if (userset.union) {
    const children = normalizeChildren(userset.union.child || [], (child) => child.union?.child);
    if (children.length === 1) {
      return children[0];
    }

    return { union: { child: children } };
  }

  if (userset.intersection) {
    const children = normalizeChildren(userset.intersection.child || [], (child) => child.intersection?.child);
    if (children.length === 1) {
      return children[0];
    }

    return { intersection: { child: children } };
  }

  if (userset.difference) {
    return {
      difference: {
        base: normalizeUserset(userset.difference.base),
        subtract: normalizeUserset(userset.difference.subtract),
      },
    };
  }

  const normalized: Userset = {};

  if (userset.this !== undefined && userset.this !== null) {
    normalized.this = {};
  }

  if (userset.computedUserset) {
    normalized.computedUserset = normalizeObjectRelation(userset.computedUserset);
  }

  if (userset.tupleToUserset) {
    const tupleToUserset: TupleToUserset = {
      tupleset: normalizeObjectRelation(userset.tupleToUserset.tupleset),
      computedUserset: normalizeObjectRelation(userset.tupleToUserset.computedUserset),
    };
    normalized.tupleToUserset = tupleToUserset;
  }

  return normalized;
}

function normalizeTypeDefinition(typeDefinition: TypeDefinition): TypeDefinition {
  const relations: { [key: string]: Userset } = {};
  for (const [relation, userset] of Object.entries(typeDefinition.relations || {})) {
    relations[relation] = normalizeUserset(userset);
  }

  const metadata = normalizeMetadata(typeDefinition.metadata);

  return {
    type: typeDefinition.type,
    ...(Object.keys(relations).length > 0 ? { relations } : {}),
    ...(metadata ? { metadata } : {}),
  };
}

function normalizeParamTypeRef(reference: ConditionParamTypeRef): ConditionParamTypeRef {
  const genericTypes = (reference.generic_types || []).map(normalizeParamTypeRef);

  return {
    type_name: reference.type_name,
    ...(genericTypes.length > 0 ? { generic_types: genericTypes } : {}),
  };
}

function normalizeCondition(condition: Condition): Condition {
  const parameters: { [key: string]: ConditionParamTypeRef } = {};
  for (const [name, reference] of Object.entries(condition.parameters || {})) {
    parameters[name] = normalizeParamTypeRef(reference);
  }

  const metadata = normalizeConditionMetadata(condition.metadata);

  return {
    name: condition.name,
    expression: (condition.expression || "").trim(),
    ...(Object.keys(parameters).length > 0 ? { parameters } : {}),
    ...(metadata ? { metadata } : {}),
  };
}

function normalizeModel(model: AuthorizationModel | Omit<AuthorizationModel, "id">): AuthorizationModel {
  const typeDefinitions = (model.type_definitions || [])
    .map(normalizeTypeDefinition)
    .sort((a, b) => compareStrings(a.type, b.type));

  const conditions: { [key: string]: Condition } = {};
  for (const [name, condition] of Object.entries(model.conditions || {})) {
    conditions[name] = normalizeCondition(condition);
  }

  return {
    id: "",
    schema_version: model.schema_version,
    type_definitions: typeDefinitions,
    ...(Object.keys(conditions).length > 0 ? { conditions } : {}),
  };
}

/**
 * areModelsEquivalent returns true if the two authorization models define the same types, relations and
 * conditions, so that writing one of them when the other is the latest model of a store would not change any
 * authorization decision.
 *
 * The comparison ignores:
 * - the model IDs
 * - the order of type definitions, of directly related user types and of the children of a union or intersection
 * - how unions and intersections are nested, e.g. `a or (b or c)` is equivalent to `a or b or c`
 * - empty metadata, module and source file fields
 * - leading and trailing whitespace in condition expressions
 *
 * Module and source file names that are set are compared, so moving a type, relation or condition to another module
 * or file makes the models different and the model gets written again.
 *
 * The order of the base and subtracted sets of an exclusion (`but not`) is kept, since swapping them changes the
 * meaning of the relation.
 * @param model1 - An AuthorizationModel object.
 * @param model2 - An AuthorizationModel object.
 * @return boolean - A boolean representing whether the two models are equivalent.
 */
export function areModelsEquivalent(
  model1: AuthorizationModel | Omit<AuthorizationModel, "id"> | null | undefined,
  model2: AuthorizationModel | Omit<AuthorizationModel, "id"> | null | undefined,
): boolean {
  if (!model1 || !model2) {
    return !model1 && !model2;
  }

  return canonicalStringify(normalizeModel(model1)) === canonicalStringify(normalizeModel(model2));
}
