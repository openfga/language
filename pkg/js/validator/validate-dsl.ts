import type { AuthorizationModel, RelationReference, RelationMetadata, TypeDefinition, Userset } from "@openfga/sdk";
import { Keyword, ReservedKeywords } from "./keywords";
import { parseDSL } from "../transformer/dsltojson";
import { ConfigurationError, DSLSyntaxError, ModelValidationError, ModelValidationSingleError } from "../errors";
import { ExceptionCollector } from "../util/exceptions";
import { Rules } from "./validate-rules";

enum RelationDefOperator {
  Union = "union",
  Intersection = "intersection",
  Difference = "difference",
}

// Reserved condition name for inline expressions on a type restriction. Unlike
// named conditions it is not declared in the model's `conditions` block, so it
// is exempt from the "condition must be defined" validation.
const RESERVED_INLINE_EXPRESSION = "$expression";

interface ValidationRegex {
  rule: string;
  regex: RegExp;
}

interface ValidationOptions {
  typeValidation?: string;
  relationValidation?: string;
}

enum RewriteType {
  Direct = "direct",
  ComputedUserset = "computed_userset",
  TupleToUserset = "tuple_to_userset",
}

interface RelationTargetParserResult {
  target?: string;
  from?: string;
  rewrite: RewriteType;
}

const getTypeRestrictionString = (typeRestriction: RelationReference): string => {
  let typeRestrictionString = typeRestriction.type;
  if (typeRestriction.wildcard) {
    typeRestrictionString += ":*";
  } else if (typeRestriction.relation) {
    typeRestrictionString += `#${typeRestriction.relation}`;
  }

  if ((typeRestriction as RelationReference).condition) {
    typeRestrictionString += ` with ${(typeRestriction as RelationReference).condition}`;
  }

  return typeRestrictionString;
};

const getTypeRestrictions = (relatedTypes: Array<RelationReference>): string[] => {
  return relatedTypes.map((u) => getTypeRestrictionString(u));
};

const getRelationalParserResult = (userset: Userset): RelationTargetParserResult => {
  let target,
    from = undefined;

  if (userset.computedUserset) {
    target = userset.computedUserset.relation || undefined;
  } else {
    target = userset.tupleToUserset?.computedUserset?.relation || undefined;
    from = userset.tupleToUserset?.tupleset?.relation || undefined;
  }

  let rewrite = RewriteType.Direct;
  if (target) {
    rewrite = RewriteType.ComputedUserset;
  }
  if (from) {
    rewrite = RewriteType.TupleToUserset;
  }
  return { target, from, rewrite };
};

const getRelationDefName = (userset: Userset): string | undefined => {
  let relationDefName = userset.computedUserset?.relation;

  const parserResult = getRelationalParserResult(userset);
  if (parserResult.rewrite === RewriteType.ComputedUserset) {
    relationDefName = parserResult.target;
  } else if (parserResult.rewrite === RewriteType.TupleToUserset) {
    relationDefName = `${parserResult.target} from ${parserResult.from}`;
  }
  return relationDefName;
};

const deepCopy = <T>(object: T): T => {
  return JSON.parse(JSON.stringify(object));
};

// Ensure a relation is assignable, the rest of the checks are to ensure that no model has this as well as additional properties defined
const relationIsSingle = (currentRelation: Userset): boolean => {
  return (
    !Object.prototype.hasOwnProperty.call(currentRelation, RelationDefOperator.Union) &&
    !Object.prototype.hasOwnProperty.call(currentRelation, RelationDefOperator.Intersection) &&
    !Object.prototype.hasOwnProperty.call(currentRelation, RelationDefOperator.Difference)
  );
};

// Return all the allowable types for the specified type/relation
function allowableTypes(typeName: Record<string, TypeDefinition>, type: string, relation: string): [string[], boolean] {
  const allowedTypes: string[] = [];
  const currentRelations = typeName[type].relations![relation];
  const currentRelationMetadata = getTypeRestrictions(
    typeName[type].metadata?.relations![relation].directly_related_user_types || [],
  );

  const isValid = relationIsSingle(currentRelations);
  // for now, we assume that the type/relation must be single and rewrite is direct
  if (isValid) {
    const childDef = getRelationalParserResult(currentRelations);

    switch (childDef.rewrite) {
      case RewriteType.Direct: {
        allowedTypes.push(...currentRelationMetadata);
      }
    }
  }
  return [allowedTypes, isValid];
}

interface DestructedAssignableType {
  decodedType: string;
  decodedRelation?: string;
  isWildcard: boolean;
  decodedConditionName?: string;
}

// helper function to figure out whether the specified allowable types
// are tuple to user set.  If so, return the type and relationship.
// Otherwise, return null as relationship
const destructTupleToUserset = (allowableType: string): DestructedAssignableType => {
  const [tupleString, decodedConditionName] = allowableType.split(" with ");
  const isWildcard = tupleString.includes(":*");
  const splittedWords = tupleString.replace(":*", "").split("#");
  return { decodedType: splittedWords[0], decodedRelation: splittedWords[1], isWildcard, decodedConditionName };
};

// for the type/relation, whether there are any unique entry points, and if a loop is found
// if there are unique entry points (i.e., direct relations) then it will return true
// otherwise, it will follow its children to see if there are unique entry points
// if there is a loop during traversal, the function will return a boolean indicating so
function hasEntryPointOrLoop(
  typeMap: Record<string, TypeDefinition>,
  typeName: string,
  relationName: string | undefined,
  rewrite: Userset,
  visitedRecords: Record<string, Record<string, boolean>>,
): { hasEntry: boolean; loop: boolean } {
  // Deep copy
  const visited = deepCopy(visitedRecords);

  if (!relationName) {
    // nothing to do if relation is undefined
    return { hasEntry: false, loop: false };
  }

  if (!visited[typeName]) {
    visited[typeName] = {};
  }
  visited[typeName][relationName] = true;

  const currentRelation = typeMap[typeName].relations;
  if (!currentRelation || !currentRelation[relationName]) {
    return { hasEntry: false, loop: false };
  }

  const relationMetadata = typeMap[typeName].metadata?.relations;

  if (!typeMap[typeName].relations || !typeMap[typeName].relations![relationName]) {
    return { hasEntry: false, loop: false };
  }

  if (rewrite.this) {
    for (const assignableType of getTypeRestrictions(
      relationMetadata?.[relationName]?.directly_related_user_types || [],
    )) {
      const { decodedType, decodedRelation, isWildcard } = destructTupleToUserset(assignableType);
      if (!decodedRelation || isWildcard) {
        return { hasEntry: true, loop: false };
      }

      const assignableRelation = typeMap[decodedType].relations![decodedRelation];
      if (!assignableRelation) {
        return { hasEntry: false, loop: false };
      }

      if (visited[decodedType]?.[decodedRelation]) {
        continue;
      }

      const { hasEntry } = hasEntryPointOrLoop(typeMap, decodedType, decodedRelation, assignableRelation, visited);
      if (hasEntry) {
        return { hasEntry: true, loop: false };
      }
    }

    return { hasEntry: false, loop: false };
  } else if (rewrite.computedUserset) {
    const computedRelationName = rewrite.computedUserset.relation;
    if (!computedRelationName) {
      return { hasEntry: false, loop: false };
    }

    if (!typeMap[typeName].relations![computedRelationName]) {
      return { hasEntry: false, loop: false };
    }

    const computedRelation = typeMap[typeName].relations![computedRelationName];
    if (!computedRelation) {
      return { hasEntry: false, loop: false };
    }

    // Loop detected
    if (visited[typeName][computedRelationName]) {
      return { hasEntry: false, loop: true };
    }

    return hasEntryPointOrLoop(typeMap, typeName, computedRelationName, computedRelation, visited);
  } else if (rewrite.tupleToUserset) {
    const tuplesetRelationName = rewrite.tupleToUserset.tupleset.relation;
    const computedRelationName = rewrite.tupleToUserset.computedUserset.relation;

    if (!tuplesetRelationName || !computedRelationName) {
      return { hasEntry: false, loop: false };
    }

    const tuplesetRelation = typeMap[typeName].relations![tuplesetRelationName];
    if (!tuplesetRelation) {
      return { hasEntry: false, loop: false };
    }

    for (const assignableType of getTypeRestrictions(
      relationMetadata?.[tuplesetRelationName]?.directly_related_user_types || [],
    )) {
      const assignableRelation = typeMap[assignableType].relations![computedRelationName];
      if (assignableRelation) {
        if (visited[assignableType] && visited[assignableType][computedRelationName]) {
          continue;
        }

        const { hasEntry } = hasEntryPointOrLoop(
          typeMap,
          assignableType,
          computedRelationName,
          assignableRelation,
          visited,
        );
        if (hasEntry) {
          return { hasEntry: true, loop: false };
        }
      }
    }
    return { hasEntry: false, loop: false };
  } else if (rewrite.union) {
    let hasLoop = false;

    for (const child of rewrite.union.child) {
      const { hasEntry, loop } = hasEntryPointOrLoop(typeMap, typeName, relationName, child, deepCopy(visited));
      if (hasEntry) {
        return { hasEntry: true, loop: false };
      }
      hasLoop = hasLoop || loop;
    }
    return { hasEntry: false, loop: hasLoop };
  } else if (rewrite.intersection) {
    for (const child of rewrite.intersection.child) {
      const { hasEntry, loop } = hasEntryPointOrLoop(typeMap, typeName, relationName, child, deepCopy(visited));
      if (!hasEntry) {
        return { hasEntry: false, loop };
      }
    }
    return { hasEntry: true, loop: false };
  } else if (rewrite.difference) {
    const visited = deepCopy(visitedRecords);

    const baseResult = hasEntryPointOrLoop(typeMap, typeName, relationName, rewrite.difference.base, visited);
    if (!baseResult.hasEntry) {
      return { hasEntry: false, loop: baseResult.loop };
    }

    const subtractResult = hasEntryPointOrLoop(typeMap, typeName, relationName, rewrite.difference.subtract, visited);
    if (!subtractResult.hasEntry) {
      return { hasEntry: false, loop: subtractResult.loop };
    }

    return { hasEntry: true, loop: false };
  }

  return { hasEntry: false, loop: false };
}

// Collapse every run of inline whitespace into one space — space, tab and form
// feed are exactly what the lexer's WHITESPACE rule admits between tokens
// (OpenFGALexer.g4), so `define\towner:` must be found like `define owner:`.
// Anything else (nbsp, vertical tab) fails to lex and can never reach a lookup.
const normalizeWhitespace = (line: string) => line.trim().replace(/[ \t\f]+/g, " ");

const geConditionLineNumber = (conditionName: string, lines?: string[], skipIndex?: number) => {
  if (!skipIndex || skipIndex < 0) {
    skipIndex = 0;
  }
  if (!lines) {
    return undefined;
  }
  // Require `(` after the name so a condition name that is a prefix of another
  // (e.g. `less` vs `less_than`) cannot match the wrong line.
  const conditionPrefix = `condition ${conditionName}`;
  const index = lines.slice(skipIndex).findIndex((line: string) => {
    const normalized = normalizeWhitespace(line);
    return normalized.startsWith(conditionPrefix) && /^\s*\(/.test(normalized.slice(conditionPrefix.length));
  });
  return index === -1 ? -1 : index + skipIndex;
};

const getTypeLineNumber = (typeName: string, lines?: string[], skipIndex?: number) => {
  if (!skipIndex || skipIndex < 0) {
    skipIndex = 0;
  }
  if (!lines) {
    return undefined;
  }
  // Allow an optional trailing comment (e.g. `type page # module: ...`) after the type name.
  // The comment must be preceded by whitespace so a `#` glued to the name isn't treated as a comment.
  // Match the type name literally (it may contain regex metacharacters like `.`).
  const typePrefix = `type ${typeName}`;
  const index = lines.slice(skipIndex).findIndex((line: string) => {
    const normalized = normalizeWhitespace(line);
    return normalized.startsWith(typePrefix) && /^(\s+#.*)?$/.test(normalized.slice(typePrefix.length));
  });
  return index === -1 ? -1 : index + skipIndex;
};

const getRelationLineNumber = (relation: string, lines?: string[], skipIndex?: number) => {
  if (!skipIndex || skipIndex < 0) {
    skipIndex = 0;
  }
  if (!lines) {
    return undefined;
  }
  // Match the relation name literally (it may contain regex metacharacters like `.`).
  const relationPrefix = `define ${relation}`;
  const index = lines.slice(skipIndex).findIndex((line: string) => {
    const normalized = normalizeWhitespace(line);
    return normalized.startsWith(relationPrefix) && /^\s*:/.test(normalized.slice(relationPrefix.length));
  });
  return index === -1 ? -1 : index + skipIndex;
};

const getSchemaLineNumber = (schema: string, lines?: string[]) => {
  if (!lines) {
    return undefined;
  }

  // Allow an optional trailing comment (e.g. `schema 1.1 # ...`) after the schema version.
  // The comment must be preceded by whitespace so a `#` glued to the version isn't treated as a comment.
  // Match the schema version literally (it contains `.`).
  const schemaPrefix = `schema ${schema}`;
  const index = lines.slice(0).findIndex((line: string) => {
    const normalized = normalizeWhitespace(line);
    return normalized.startsWith(schemaPrefix) && /^(\s+#.*)?$/.test(normalized.slice(schemaPrefix.length));
  });

  // As findIndex returns -1 when it doesn't find the line, we want to return 0 instead
  if (index >= 1) {
    return index;
  } else {
    return 0;
  }
};

function checkForDuplicatesTypeNamesInRelation(
  collector: ExceptionCollector,
  relationDef: RelationMetadata,
  relationName: string,
  typeName: string,
  typeDefFile?: string,
  typeDefModule?: string,
  lines?: string[],
) {
  const typeNameSet = new Set();
  relationDef.directly_related_user_types?.forEach((typeDef) => {
    const typeDefName = getTypeRestrictionString(typeDef);

    if (typeNameSet.has(typeDefName)) {
      const typeIndex = getTypeLineNumber(typeDef.type, lines);
      const lineIndex = getRelationLineNumber(relationName, lines, typeIndex);
      const file = relationDef.source_info?.file || typeDefFile;
      const module = relationDef.module || typeDefModule;

      collector.raiseDuplicateTypeRestriction(typeDefName, relationName, typeName, { file, module }, lineIndex);
    }
    typeNameSet.add(typeDefName);
  });
}

// ensure no operand is repeated in a union or intersection, or subtracted from itself in a difference
function checkForDuplicatesInRelation(
  collector: ExceptionCollector,
  typeDef: TypeDefinition,
  relationName: string,
  lines?: string[],
) {
  const relationDef = typeDef.relations![relationName];
  // A relation added with `extend type` has the file and module of the extension.
  const relationMetadata = typeDef.metadata?.relations?.[relationName];
  const file = relationMetadata?.source_info?.file || typeDef.metadata?.source_info?.file;
  const module = relationMetadata?.module || typeDef.metadata?.module;

  // Union
  const relationUnionNameSet = new Set();
  relationDef.union?.child?.forEach((userset) => {
    const relationDefName = getRelationDefName(userset);
    if (relationDefName && relationUnionNameSet.has(relationDefName)) {
      const typeIndex = getTypeLineNumber(typeDef.type, lines);
      const lineIndex = getRelationLineNumber(relationName, lines, typeIndex);
      collector.raiseDuplicateType(relationDefName, relationName, typeDef.type, { file, module }, lineIndex);
    }
    relationUnionNameSet.add(relationDefName);
  });

  // Intersection
  const relationIntersectionNameSet = new Set();
  relationDef.intersection?.child?.forEach((userset) => {
    const relationDefName = getRelationDefName(userset);
    if (relationDefName && relationIntersectionNameSet.has(relationDefName)) {
      const typeIndex = getTypeLineNumber(typeDef.type, lines);
      const lineIndex = getRelationLineNumber(relationName, lines, typeIndex);
      collector.raiseDuplicateType(relationDefName, relationName, typeDef.type, { file, module }, lineIndex);
    }
    relationIntersectionNameSet.add(relationDefName);
  });

  // Difference
  if (Object.prototype.hasOwnProperty.call(relationDef, RelationDefOperator.Difference)) {
    const baseName = getRelationDefName(relationDef.difference!.base);
    const subtractName = getRelationDefName(relationDef.difference!.subtract);
    if (baseName && baseName === subtractName) {
      const typeIndex = getTypeLineNumber(typeDef.type, lines);
      const lineIndex = getRelationLineNumber(relationName, lines, typeIndex);
      collector.raiseDuplicateType(baseName, relationName, typeDef.type, { file, module }, lineIndex);
    }
  }
}

// helper function to ensure all childDefs are defined
function childDefDefined(
  collector: ExceptionCollector,
  typeMap: Record<string, TypeDefinition>,
  type: string,
  relation: string,
  childDef: RelationTargetParserResult,
  conditions: AuthorizationModel["conditions"] = {},
  lines?: string[],
) {
  const relations = typeMap[type].relations;
  if (!relations || !relations[relation]) {
    return;
  }

  const currentRelationMetadata = typeMap[type].metadata?.relations![relation];
  let file = currentRelationMetadata?.source_info?.file;
  if (!file) {
    file = typeMap[type].metadata?.source_info?.file;
  }

  let module = currentRelationMetadata?.module;
  if (!module) {
    module = typeMap[type].metadata?.module;
  }

  switch (childDef.rewrite) {
    case RewriteType.Direct: {
      // for this case, as long as the type / type+relation defined, we should be fine
      const fromPossibleTypes = getTypeRestrictions(currentRelationMetadata?.directly_related_user_types || []);
      if (!fromPossibleTypes.length) {
        const typeIndex = getTypeLineNumber(type, lines);
        const lineIndex = getRelationLineNumber(relation, lines, typeIndex);
        collector.raiseAssignableRelationMustHaveTypes(relation, lineIndex);
      }
      for (const item of fromPossibleTypes) {
        const { decodedType, decodedRelation, isWildcard, decodedConditionName } = destructTupleToUserset(item);
        if (!typeMap[decodedType]) {
          // Split line at definition as InvalidType should mark the value, not the key
          const typeIndex = getTypeLineNumber(type, lines);
          const lineIndex = getRelationLineNumber(relation, lines, typeIndex);
          collector.raiseInvalidType(decodedType, type, relation, { file, module }, lineIndex);
        }

        if (
          decodedConditionName &&
          decodedConditionName !== RESERVED_INLINE_EXPRESSION &&
          !conditions[decodedConditionName]
        ) {
          // condition name is not defined
          const typeIndex = getTypeLineNumber(type, lines);
          const lineIndex = getRelationLineNumber(relation, lines, typeIndex);
          collector.raiseInvalidConditionNameInParameter(
            `${decodedConditionName}`,
            type,
            relation,
            decodedConditionName,
            { file, module },
            lineIndex,
          );
        }

        if (isWildcard && decodedRelation) {
          // we cannot have both wild carded and relation at the same time
          const typeIndex = getTypeLineNumber(type, lines);
          const lineIndex = getRelationLineNumber(relation, lines, typeIndex);
          collector.raiseAssignableTypeWildcardRelation(item, type, relation, { file, module }, lineIndex);
        } else if (decodedRelation) {
          if (!typeMap[decodedType] || !typeMap[decodedType].relations![decodedRelation]) {
            // type/relation is not defined
            const typeIndex = getTypeLineNumber(type, lines);
            const lineIndex = getRelationLineNumber(relation, lines, typeIndex);
            collector.raiseInvalidTypeRelation(
              `${decodedType}#${decodedRelation}`,
              decodedType,
              relation,
              decodedRelation,
              type,
              lineIndex,
              { file, module },
            );
          }
        }
      }
      break;
    }
    case RewriteType.ComputedUserset: {
      if (childDef.target && !relations![childDef.target]) {
        const typeIndex = getTypeLineNumber(type, lines);
        const lineIndex = getRelationLineNumber(relation, lines, typeIndex);
        const value = childDef.target;

        collector.raiseInvalidRelationError(value, type, relation, Object.keys(relations), lineIndex, {
          file,
          module,
        });
      }
      break;
    }
    case RewriteType.TupleToUserset: {
      // for this case, we need to consider both the "from" and "relation"
      if (childDef.from && childDef.target) {
        // 1. Check to see if the childDef.from exists
        //    Ensure that the relation referenced in the from exists
        //    (e.g. ensures that `b` exists as a relation on the type in the case of `a from b`)
        if (!relations[childDef.from]) {
          const typeIndex = getTypeLineNumber(type, lines); // org
          const lineIndex = getRelationLineNumber(relation, lines, typeIndex); // has_assigned
          collector.raiseInvalidTypeRelation(
            `${childDef.target} from ${childDef.from}`,
            type,
            relation,
            childDef.from,
            type,
            lineIndex,
            { file, module },
          );
        } else {
          // 2. Ensure that the childDef.from relation is directly assignable
          //    That means that the relation referenced is:
          //    a. directly assignable
          //    b. not a rewrite (not union, intersection or exclusion)
          //    c. none of the directly assignable types contains a wildcard or a relation
          //    d. on every valid assignable type, ensure that the computed relation (e.g. a in a from b) is a relation on those types
          const [fromTypes, isValid] = allowableTypes(typeMap, type, childDef.from);
          if (isValid && fromTypes.length) {
            const childRelationNotValid = [];
            for (const item of fromTypes) {
              const { decodedType, decodedRelation, isWildcard } = destructTupleToUserset(item);
              if (isWildcard || decodedRelation) {
                // we cannot have both wildcard or decoded relation and relation at the same time
                const typeIndex = getTypeLineNumber(type, lines);
                const lineIndex = getRelationLineNumber(relation, lines, typeIndex);
                collector.raiseTupleUsersetRequiresDirect(childDef.from, type, relation, { file, module }, lineIndex);
              } else {
                // check to see if the relation is defined in any children
                if (!typeMap[decodedType] || !typeMap[decodedType].relations![childDef.target]) {
                  const typeIndex = getTypeLineNumber(type, lines);
                  const lineIndex = getRelationLineNumber(relation, lines, typeIndex);
                  childRelationNotValid.push({
                    symbol: `${childDef.target} from ${childDef.from}`,
                    typeName: decodedType,
                    relationName: childDef.target,
                    parent: childDef.from,
                    lineIndex,
                  });
                }
              }
            }
            // if none of the children have this relation defined, we should raise error.
            // otherwise, the relation is defined in at least 1 child and should be considered valid
            if (childRelationNotValid.length === fromTypes.length) {
              for (const item of childRelationNotValid) {
                const { lineIndex, symbol, typeName, relationName, parent } = item;
                collector.raiseInvalidRelationOnTupleset(
                  symbol,
                  typeName,
                  type,
                  relation,
                  relationName,
                  parent,
                  lineIndex,
                  {
                    module,
                    file,
                  },
                );
              }
            }
          } else {
            // the from is not allowed.  Only direct assignable types are allowed.
            const typeIndex = getTypeLineNumber(type, lines);
            const lineIndex = getRelationLineNumber(relation, lines, typeIndex);
            collector.raiseTupleUsersetRequiresDirect(childDef.from, type, relation, { module, file }, lineIndex);
          }
        }
      }
      break;
    }
  }
}

// ensure all the referenced relations are defined
function relationDefined(
  collector: ExceptionCollector,
  typeMap: Record<string, TypeDefinition>,
  type: string,
  relation: string,
  conditions: AuthorizationModel["conditions"],
  lines?: string[],
) {
  const relations = typeMap[type].relations;
  if (!relations || !relations[relation]) {
    return;
  }

  const currentRelation = { ...relations[relation] };
  const children: Userset[] = [currentRelation];

  while (children.length) {
    const child = children.shift();

    if (child?.union?.child.length) {
      children.push(...child.union.child);
    } else if (child?.intersection?.child.length) {
      children.push(...child.intersection.child);
    } else if (child?.difference?.base && child.difference.subtract) {
      children.push(child?.difference?.base, child.difference.subtract);
    } else if (child) {
      childDefDefined(collector, typeMap, type, relation, getRelationalParserResult(child), conditions, lines);
    }
  }
}

function modelValidation(
  collector: ExceptionCollector,
  errors: ModelValidationSingleError[],
  authorizationModel: AuthorizationModel,
  fileToModuleMap: Record<string, Set<string>>,
  //relationsPerType: Record<string, TransformedType>
  lines?: string[],
) {
  if (errors.length) {
    // no point in looking at directly assignable types if the model itself already
    // has other problems
    return;
  }

  const typeMap: Record<string, TypeDefinition> = {};
  const usedConditionNamesSet = new Set();
  authorizationModel.type_definitions?.forEach((typeDef) => {
    const typeName = typeDef.type;
    typeMap[typeName] = typeDef;
    for (const relationName in typeDef.metadata?.relations) {
      (typeDef.metadata?.relations[relationName].directly_related_user_types || []).forEach((typeRestriction) => {
        if (typeRestriction.condition) {
          usedConditionNamesSet.add(typeRestriction.condition);
        }
      });
    }
  });

  // first, validate to ensure all the relation are defined
  authorizationModel.type_definitions?.forEach((typeDef) => {
    const typeName = typeDef.type;

    // parse through each of the relations to do validation
    for (const relationDef in typeDef.relations) {
      relationDefined(collector, typeMap, typeName, relationDef, authorizationModel.conditions, lines);
    }
  });

  if (errors.length === 0) {
    const typeSet = new Set();
    authorizationModel.type_definitions?.forEach((typeDef) => {
      const typeName = typeDef.type;
      const file = typeDef.metadata?.source_info?.file;
      const module = typeDef.metadata?.module;
      // check for duplicate types
      if (typeSet.has(typeName)) {
        const typeIndex = getTypeLineNumber(typeName, lines);
        collector.raiseDuplicateTypeName(typeName, { file, module }, typeIndex);
      }
      typeSet.add(typeDef.type);

      // Only a directly assignable relation needs a metadata entry, so the relations are walked and a relation's
      // type restrictions are checked when it has one.
      for (const relationName in typeDef.relations) {
        const relationMetadata = typeDef.metadata?.relations?.[relationName];
        if (relationMetadata) {
          // check for duplicate type names in the relation
          checkForDuplicatesTypeNamesInRelation(
            collector,
            relationMetadata,
            relationName,
            typeName,
            file,
            module,
            lines,
          );
        }
        // check for duplicate relations
        checkForDuplicatesInRelation(collector, typeDef, relationName, lines);
      }
    });
  }

  // next, ensure all relation have entry point
  // we can skip if there are errors because errors (such as missing relations) will likely lead to no entries
  if (errors.length === 0) {
    authorizationModel.type_definitions?.forEach((typeDef) => {
      const typeName = typeDef.type;
      // parse through each of the relations to do validation
      for (const relationName in typeDef.relations) {
        const currentRelation = typeMap[typeName].relations;
        const currentRelationMetadata = typeDef.metadata?.relations![relationName];

        let file = currentRelationMetadata?.source_info?.file;
        if (!file) {
          file = typeDef.metadata?.source_info?.file;
        }

        let module = currentRelationMetadata?.module;
        if (!module) {
          module = typeDef.metadata?.module;
        }

        // Track the modules defined per file
        if (file && module) {
          if (!fileToModuleMap[file]) {
            fileToModuleMap[file] = new Set();
          }
          fileToModuleMap[file].add(module);
        }

        const { hasEntry, loop } = hasEntryPointOrLoop(
          typeMap,
          typeName,
          relationName,
          currentRelation![relationName],
          {},
        );
        if (!hasEntry) {
          const typeIndex = getTypeLineNumber(typeName, lines); //team 3, group 7,
          const lineIndex = getRelationLineNumber(relationName, lines, typeIndex); //viewer 6, viewer 10
          if (loop) {
            collector.raiseNoEntryPointLoop(relationName, typeName, { file, module }, lineIndex);
          } else {
            collector.raiseNoEntryPoint(relationName, typeName, { file, module }, lineIndex);
          }
        }
      }
    });
  }

  if (authorizationModel.conditions) {
    for (const [conditionName, condition] of Object.entries(authorizationModel.conditions)) {
      const module = condition.metadata?.module;
      const file = condition.metadata?.source_info?.file;
      // Track the modules defined per file
      if (file && module) {
        if (!fileToModuleMap[file]) {
          fileToModuleMap[file] = new Set();
        }
        fileToModuleMap[file].add(module);
      }

      // Ensure that the nested condition name matches
      if (conditionName != condition.name) {
        collector.raiseDifferentNestedConditionName(conditionName, condition.name);
      }

      // Ensure that the condition has been used
      if (!usedConditionNamesSet.has(conditionName)) {
        const conditionIndex = geConditionLineNumber(conditionName, lines);
        collector.raiseUnusedCondition(conditionName, { module, file }, conditionIndex);
      }
    }
  }
}

function populateRelations(
  collector: ExceptionCollector,
  authorizationModel: AuthorizationModel,
  typeRegex: ValidationRegex,
  relationRegex: ValidationRegex,
  fileToModuleMap: Record<string, Set<string>>,
  lines?: string[],
) {
  // Looking at the types
  authorizationModel.type_definitions?.forEach((typeDef) => {
    const typeName = typeDef.type;
    const file = typeDef.metadata?.source_info?.file;
    const module = typeDef.metadata?.module;

    // Track the modules defined per file
    if (file && module) {
      if (!fileToModuleMap[file]) {
        fileToModuleMap[file] = new Set();
      }
      fileToModuleMap[file].add(module);
    }

    if (typeName === Keyword.SELF || typeName === ReservedKeywords.THIS) {
      const lineIndex = getTypeLineNumber(typeName, lines);
      collector.raiseReservedTypeName(typeName, lineIndex, {
        file: typeDef.metadata?.source_info?.file,
        module: typeDef.metadata?.module,
      });
    }

    if (!typeRegex.regex.test(typeName)) {
      const lineIndex = getTypeLineNumber(typeName, lines);
      collector.raiseInvalidName(typeName, typeRegex.rule, undefined, lineIndex, {
        file: typeDef.metadata?.source_info?.file,
        module: typeDef.metadata?.module,
      });
    }

    for (const relationKey in typeDef.relations) {
      const relationName = relationKey;
      let relationMeta = typeDef.metadata?.relations?.[relationKey];
      if (!relationMeta?.module) {
        // relation belongs to typedef
        relationMeta = typeDef.metadata;
      }

      if (relationName === Keyword.SELF || relationName === ReservedKeywords.THIS) {
        const typeIndex = getTypeLineNumber(typeName, lines);
        const lineIndex = getRelationLineNumber(relationName, lines, typeIndex);
        collector.raiseReservedRelationName(relationName, lineIndex, {
          file: relationMeta?.source_info?.file,
          module: relationMeta?.module,
        });
      }

      if (!relationRegex.regex.test(relationName)) {
        const typeIndex = getTypeLineNumber(typeName, lines);
        const lineIndex = getRelationLineNumber(relationName, lines, typeIndex);
        collector.raiseInvalidName(relationName, relationRegex.rule, typeName, lineIndex, {
          file: relationMeta?.source_info?.file,
          module: relationMeta?.module,
        });
      }
    }
  });
}

/**
 * validateJSON - Given a JSON string, validates that it is a valid OpenFGA model
 * @param {string} dslString
 * @param {AuthorizationModel} authorizationModel
 * @param {ValidationOptions} options
 */
export function validateJSON(
  authorizationModel: AuthorizationModel,
  options: ValidationOptions = {},
  dslString?: string,
): void {
  const lines = dslString?.split("\n");
  const errors: ModelValidationSingleError[] = [];
  const collector = new ExceptionCollector(errors, lines);
  const typeValidation = options.typeValidation || `^${Rules.type}$`;
  const relationValidation = options.relationValidation || `^${Rules.relation}$`;
  const defaultRegex = new RegExp("[a-zA-Z]*");
  const fileToModuleMap: Record<string, Set<string>> = {};

  let typeRegex: ValidationRegex = {
    regex: defaultRegex,
    rule: typeValidation,
  };
  try {
    typeRegex = {
      regex: new RegExp(typeValidation),
      rule: typeValidation,
    };
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  } catch (e: any) {
    throw new ConfigurationError(`Incorrect type regex specification for ${typeValidation}`, e);
  }

  let relationRegex: ValidationRegex = {
    regex: defaultRegex,
    rule: relationValidation,
  };
  try {
    relationRegex = {
      regex: new RegExp(relationValidation),
      rule: relationValidation,
    };
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  } catch (e: any) {
    throw new ConfigurationError(`Incorrect relation regex specification for ${relationValidation}`, e);
  }

  populateRelations(collector, authorizationModel, typeRegex, relationRegex, fileToModuleMap, lines);

  const schemaVersion = authorizationModel.schema_version;

  if (!schemaVersion) {
    collector.raiseSchemaVersionRequired("", 0);
  }

  switch (schemaVersion) {
    case "1.0": {
      const lineIndex = getSchemaLineNumber(schemaVersion, lines);
      collector.raiseSchemaVersionUnsupported(schemaVersion, lineIndex);
      break;
    }
    case "1.1":
    case "1.2":
      modelValidation(collector, errors, authorizationModel, fileToModuleMap, lines);
      break;
    case undefined:
      break;
    default: {
      const lineIndex = getSchemaLineNumber(schemaVersion, lines);
      collector.raiseInvalidSchemaVersion(schemaVersion, lineIndex);
      break;
    }
  }

  for (const [file, modules] of Object.entries(fileToModuleMap)) {
    if (modules.size === 1) {
      continue;
    }

    collector.raiseMultipleModulesInSingleFile(file, modules);
  }

  if (errors.length) {
    throw new ModelValidationError(errors);
  }
}

/**
 * validateDSL - Given a string, validates that it is in valid FGA DSL syntax
 * @param {string} dsl
 * @param {ValidationOptions} options
 * @throws {DSLSyntaxError}
 */
export function validateDSL(dsl: string, options: ValidationOptions = {}): void {
  const { listener, errorListener } = parseDSL(dsl);

  if (errorListener.errors.length) {
    throw new DSLSyntaxError(errorListener.errors);
  }

  validateJSON(listener.authorizationModel as AuthorizationModel, options, dsl);
}
