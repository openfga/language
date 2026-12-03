import {
  ErrorMetadata,
  ErrorProperties,
  ModelValidationSingleError,
  ModuleTransformationSingleError,
  ValidationError,
} from "../errors";
import { Keyword, ReservedKeywords } from "../validator/keywords";

interface ValidationErrorProps {
  message: string;
  metadata: {
    symbol: string;
    errorType: ValidationError;
    relation?: string;
    typeName?: string;
    conditionName?: string;
    file?: string;
    module?: string;
    offendingType?: string;
  };
  lines?: string[];
  lineIndex?: number;
  customResolver?: (wordIndex: number, rawLine: string, symbol: string) => number;
}

interface BaseProps {
  errors: ModelValidationSingleError[];
  symbol: string;
  lines?: string[];
  lineIndex?: number;
  file?: string;
  module?: string;
  type?: string;
  relation?: string;
}

const createInvalidName = (props: BaseProps, clause: string, typeName?: string) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;
  const errorMessage =
    (typeName ? `relation '${symbol}' of type '${typeName}' ` : `type '${symbol}' `) +
    `does not match naming rule: '${clause}'.`;
  errors.push(
    constructValidationError({
      message: errorMessage,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.InvalidName, file, module },
    }),
  );
};

const createReservedTypeNameError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;
  errors.push(
    constructValidationError({
      message: `a type cannot be named '${Keyword.SELF}' or '${ReservedKeywords.THIS}'.`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.ReservedTypeKeywords, file, module },
    }),
  );
};

const createReservedRelationNameError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;
  errors.push(
    constructValidationError({
      message: `a relation cannot be named '${Keyword.SELF}' or '${ReservedKeywords.THIS}'.`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.ReservedRelationKeywords, file, module },
    }),
  );
};

const createTupleUsersetRequireDirectError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol, file, module, type, relation } = props;

  errors.push(
    constructValidationError({
      message: `\`${symbol}\` relation used inside from allows only direct relation.`,
      lines,
      lineIndex,
      customResolver: (wordIdx, rawLine, value) => fromClauseOperandIndex(rawLine, value) ?? wordIdx,
      metadata: { symbol, errorType: ValidationError.TuplesetNotDirect, file, module, typeName: type, relation },
    }),
  );
};

const createNoEntryPointLoopError = (props: BaseProps, typeName: string) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;
  errors.push(
    constructValidationError({
      message: `\`${symbol}\` is an impossible relation for \`${typeName}\` (potential loop).`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.RelationNoEntrypoint, relation: symbol, typeName, file, module },
    }),
  );
};

const createNoEntryPointError = (props: BaseProps, typeName: string) => {
  const { errors, lines, lineIndex, symbol, module, file } = props;
  errors.push(
    constructValidationError({
      message: `\`${symbol}\` is an impossible relation for \`${typeName}\` (no entrypoint).`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.RelationNoEntrypoint, relation: symbol, typeName, module, file },
    }),
  );
};
// targetType and targetRelation, typeRestriction
const createInvalidTypeRelationError = (
  props: BaseProps,
  typeName: string,
  relationName: string,
  offendingRelation: string,
  offendingType: string,
) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;
  errors.push(
    constructValidationError({
      message: `\`${offendingRelation}\` is not a valid relation for \`${typeName}\`.`,
      lines,
      lineIndex,
      metadata: {
        symbol,
        errorType: ValidationError.InvalidRelationType,
        relation: relationName,
        typeName,
        file,
        module,
        offendingType,
      },
    }),
  );
};

const createInvalidRelationOnTuplesetError = (
  props: BaseProps,
  typeName: string,
  typeDef: string,
  relationName: string,
  offendingRelation: string,
  parent: string,
) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;
  errors.push(
    constructValidationError({
      message: `the \`${offendingRelation}\` relation definition on type \`${typeDef}\` is not valid: \`${offendingRelation}\` does not exist on \`${parent}\`, which is of type \`${typeName}\`.`,
      lines,
      lineIndex,
      metadata: {
        symbol,
        errorType: ValidationError.InvalidRelationOnTupleset,
        relation: relationName,
        typeName: typeDef,
        file,
        module,
      },
    }),
  );
};

const createInvalidConditionNameInParameterError = (
  props: BaseProps,
  typeName: string,
  relationName: string,
  conditionName: string,
) => {
  const { errors, lines, lineIndex, symbol, module, file } = props;
  errors.push(
    constructValidationError({
      message: `\`${conditionName}\` is not a defined condition in the model.`,
      lines,
      lineIndex,
      metadata: {
        symbol,
        errorType: ValidationError.ConditionNotDefined,
        relation: relationName,
        typeName,
        file,
        module,
      },
    }),
  );
};

const createUnusedConditionError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol, module, file } = props;
  errors.push(
    constructValidationError({
      message: `\`${symbol}\` condition is not used in the model.`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.ConditionNotUsed, conditionName: symbol, module, file },
    }),
  );
};

const createInvalidTypeError = (props: BaseProps, typeName: string) => {
  const { errors, lines, lineIndex, symbol, file, module, relation } = props;
  errors.push(
    constructValidationError({
      message: `\`${symbol}\` is not a valid type.`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.InvalidType, typeName: typeName, file, module, relation },
      // InvalidType should mark the value, not the key
      customResolver: (wordIdx, rawLine, value) => restrictionIndex(rawLine, value) ?? wordIdx,
    }),
  );
};

const createAssignableRelationMustHaveTypesError = (props: BaseProps) => {
  const { errors, lines, lineIndex } = props;

  if (!lines?.length || lineIndex === undefined || lineIndex < 0) {
    const actualValue = "";
    errors.push(
      constructValidationError({
        message: `assignable relation '${actualValue}' must have types`,
        metadata: { symbol: actualValue, errorType: ValidationError.AssignableRelationsMustHaveType },
      }),
    );
    return;
  }

  const rawLine = lines[lineIndex];
  const actualValue = rawLine.includes("[") ? rawLine.slice(rawLine.indexOf("["), rawLine.lastIndexOf("]")) : "self";

  errors.push(
    constructValidationError({
      message: `assignable relation '${actualValue}' must have types`,
      lines,
      lineIndex,
      customResolver: (wordIdx, rawLine, symbol) => {
        wordIdx = rawLine.indexOf(symbol.substring(1));
        return wordIdx;
      },
      metadata: { symbol: actualValue, errorType: ValidationError.AssignableRelationsMustHaveType },
    }),
  );
};

const createDuplicateTypeNameError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;
  errors.push(
    constructValidationError({
      message: `the type \`${symbol}\` is a duplicate.`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.DuplicatedError, typeName: symbol, file, module },
    }),
  );
};

const createDuplicateTypeRestrictionError = (props: BaseProps, relationName: string, typeName: string) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;
  errors.push(
    constructValidationError({
      message: `the type restriction \`${symbol}\` is a duplicate in the relation \`${relationName}\`.`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.DuplicatedError, relation: relationName, typeName, file, module },
    }),
  );
};

const createDuplicateRelationError = (props: BaseProps, relationName: string, typeName: string) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;
  errors.push(
    constructValidationError({
      message: `the partial relation definition \`${symbol}\` is a duplicate in the relation \`${relationName}\`.`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.DuplicatedError, relation: relationName, typeName, file, module },
    }),
  );
};

const createDuplicateRelationshipDefinitionError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol, file, module } = props;

  if (!lines?.length || lineIndex === undefined || lineIndex < 0) {
    errors.push(
      new ModelValidationSingleError(
        {
          msg: `duplicate relationship definition \`${symbol}\`.`,
          file,
        },
        { symbol, errorType: ValidationError.DuplicatedError, module },
      ),
    );
    return;
  }

  const rawLine = lines[lineIndex];

  errors.push(
    new ModelValidationSingleError(
      {
        msg: `duplicate relationship definition \`${symbol}\`.`,
        line: {
          start: lineIndex,
          end: lineIndex,
        },
        column: {
          start: rawLine.indexOf(Keyword.DEFINE),
          end: rawLine.length,
        },
        file,
      },
      { symbol, errorType: ValidationError.DuplicatedError, module },
    ),
  );
};

const createAssignableTypeWildcardRelationError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol, file, module, type, relation } = props;
  errors.push(
    constructValidationError({
      message: `type restriction \`${symbol}\` cannot contain both wildcard and relation`,
      lines,
      lineIndex,
      metadata: {
        symbol,
        errorType: ValidationError.TypeRestrictionCannotHaveWildcardAndRelation,
        relation,
        typeName: type,
        module,
        file,
      },
    }),
  );
};

const createInvalidRelationError = (props: BaseProps, validRelations: string[]) => {
  const { errors, lines, lineIndex, symbol, file, module, type, relation } = props;
  const isInValid = !validRelations?.includes(symbol);
  if (isInValid) {
    errors.push(
      constructValidationError({
        message: `the relation \`${symbol}\` does not exist.`,
        lines,
        lineIndex,
        metadata: { symbol, errorType: ValidationError.MissingDefinition, relation, file, module, typeName: type },
      }),
    );
  }
};

export const createInvalidSchemaVersionError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol } = props;
  errors.push(
    constructValidationError({
      message: `invalid schema ${symbol}`,
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.InvalidSchema },
    }),
  );
};

export const createSchemaVersionRequiredError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol } = props;
  errors.push(
    constructValidationError({
      message: "schema version required",
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.SchemaVersionRequired },
    }),
  );
};

export const createSchemaVersionUnsupportedError = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol } = props;
  errors.push(
    constructValidationError({
      message: "schema version no longer supported",
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.SchemaVersionUnsupported },
    }),
  );
};

export const createMaximumOneDirectRelationship = (props: BaseProps) => {
  const { errors, lines, lineIndex, symbol } = props;
  errors.push(
    constructValidationError({
      message: "each relationship must have at most 1 set of direct relations defined.",
      lines,
      lineIndex,
      metadata: { symbol, errorType: ValidationError.AssignableRelationsMustHaveType },
      customResolver: (wordIdx, rawLine, symbol) => {
        wordIdx = rawLine.indexOf(symbol.substring(1));
        return wordIdx;
      },
    }),
  );
};

const createDifferentNestedConditionNameError = (props: BaseProps, condition: string, nestedConditionName: string) => {
  const { errors } = props;
  errors.push(
    constructValidationError({
      message: `condition key is \`${condition}\` but nested name property is ${nestedConditionName}`,
      metadata: { symbol: nestedConditionName, errorType: ValidationError.DifferentNestedConditionName },
    }),
  );
};

function createMultipleModuleInSingleFileError(props: BaseProps, file: string, modules: string[]) {
  const { errors } = props;
  errors.push(
    constructValidationError({
      message: `file ${file} would contain multiple module definitions (${modules.join(", ")}) when transforming to DSL. Only one module can be defined per file.`,
      metadata: { symbol: file, errorType: ValidationError.MultipleModulesInFile },
    }),
  );
}

const escapeRegExp = (value: string) => value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

// Finds symbol as the operand of a `from` clause. The `from` keyword stands on its own, after the start of the
// line or a space, tab or form feed, so a `from` inside a name such as `from_parent` is not taken for it, and the
// operand is the whole name after it.
export const fromClauseOperandIndex = (rawLine: string, symbol: string): number | undefined => {
  const match = new RegExp(`((?:^|[ \\t\\f])from[ \\t\\f]+)${escapeRegExp(symbol)}(?![A-Za-z0-9_./-])`).exec(rawLine);
  return match ? match.index + match[1].length : undefined;
};

// Whether char can be part of a name: IDENTIFIER allows letters, digits, `_` and `-`, and EXTENDED_IDENTIFIER adds `.`
// and `/` (OpenFGALexer.g4). Go's utils.IsNameByte uses the same set.
const isNameChar = (char: string | undefined): boolean => char !== undefined && /[A-Za-z0-9_./-]/.test(char);

// Whether char separates tokens within a DSL line: a space, tab or form feed, as the lexer's WHITESPACE allows.
const isInlineSpace = (char: string | undefined): boolean => char === " " || char === "\t" || char === "\f";

// Returns where symbol starts on rawLine, preferring a match that is not part of a longer name, so `view` is found on
// its own rather than inside `viewer` or `can-view`. With no such match it falls back to the first occurrence anywhere,
// and to 0 when symbol is absent. A symbol that does not begin and end with a name character, such as `user:*`, is
// looked up as a plain substring. Go's wordIndex does the same.
const wordIndex = (rawLine: string, symbol: string): number => {
  if (!symbol) {
    return 0;
  }

  if (isNameChar(symbol[0]) && isNameChar(symbol[symbol.length - 1])) {
    for (let pos = rawLine.indexOf(symbol); pos >= 0; pos = rawLine.indexOf(symbol, pos + 1)) {
      if (!isNameChar(rawLine[pos - 1]) && !isNameChar(rawLine[pos + symbol.length])) {
        return pos;
      }
    }
  }

  return Math.max(rawLine.indexOf(symbol), 0);
};

// Returns where words end on rawLine when they start at start, each separated from the next by at least one space, tab
// or form feed, or undefined when they do not match there. As in wordIndex, the match is not part of a longer name.
const wordsEnd = (rawLine: string, start: number, words: string[]): number | undefined => {
  const first = words[0];
  const last = words[words.length - 1];
  if (isNameChar(first[0]) && isNameChar(rawLine[start - 1])) {
    return undefined;
  }

  let end = start + first.length;
  for (const word of words.slice(1)) {
    let gap = end;
    while (isInlineSpace(rawLine[gap])) {
      gap++;
    }

    if (gap === end || !rawLine.startsWith(word, gap)) {
      return undefined;
    }

    end = gap + word.length;
  }

  if (isNameChar(last[last.length - 1]) && isNameChar(rawLine[end])) {
    return undefined;
  }

  return end;
};

// Locates symbol on rawLine. A symbol of several words, such as `owner from parent`, is written with single spaces but
// may be separated by any run of spaces, tabs or form feeds in the source, so its words are matched across such runs
// and it spans them as written. Any other symbol, or one whose words are not on the line, is located by wordIndex.
// Go's symbolColumn does the same.
export const symbolColumn = (rawLine: string, symbol: string): { start: number; end: number } => {
  const words = symbol.split(" ").filter((word) => word);
  if (words.length > 1) {
    for (let start = rawLine.indexOf(words[0]); start >= 0; start = rawLine.indexOf(words[0], start + 1)) {
      const end = wordsEnd(rawLine, start, words);
      if (end !== undefined) {
        return { start, end };
      }
    }
  }

  const start = wordIndex(rawLine, symbol);
  return { start, end: start + symbol.length };
};

// Finds a type restriction's symbol after the relation's `:`, so it marks the restriction rather than a relation key
// sharing its name. Returns undefined for a line with no `:`. Go's atRestriction does the same.
export const restrictionIndex = (rawLine: string, symbol: string): number | undefined => {
  const colon = rawLine.indexOf(":");
  return colon < 0 ? undefined : colon + 1 + wordIndex(rawLine.slice(colon + 1), symbol);
};

function constructValidationError(props: ValidationErrorProps): ModelValidationSingleError {
  const { message, lines, lineIndex, customResolver, metadata } = props;

  const errorProps: ErrorProperties = {
    msg: message,
    file: metadata.file,
  };

  const errorMetadata: ErrorMetadata = {
    symbol: metadata?.symbol,
    errorType: metadata.errorType,
    module: metadata.module,
    relation: metadata.relation,
    type: metadata.typeName,
    offendingType: metadata.offendingType,
  };

  if (lines?.length && lineIndex != undefined && lineIndex >= 0) {
    const rawLine = lines[lineIndex];
    const symbol = metadata.symbol || "";

    let column = symbolColumn(rawLine ?? "", symbol);

    if (typeof customResolver === "function") {
      const start = customResolver(column.start, rawLine, symbol);
      column = { start, end: start + symbol.length };
    }

    errorProps.line = { start: lineIndex, end: lineIndex };
    errorProps.column = column;
  }

  return new ModelValidationSingleError(errorProps, errorMetadata);
}

interface Meta {
  file?: string;
  module?: string;
}

export class ExceptionCollector {
  constructor(
    private errors: ModelValidationSingleError[],
    private lines?: string[],
  ) {}

  raiseInvalidName(symbol: string, clause: string, typeName?: string, lineIndex?: number, metadata?: Meta) {
    createInvalidName(
      { errors: this.errors, lines: this.lines, lineIndex, symbol, file: metadata?.file, module: metadata?.module },
      clause,
      typeName,
    );
  }

  raiseReservedTypeName(symbol: string, lineIndex?: number, metadata?: Meta) {
    createReservedTypeNameError({
      errors: this.errors,
      lines: this.lines,
      lineIndex,
      symbol,
      file: metadata?.file,
      module: metadata?.module,
    });
  }

  raiseReservedRelationName(symbol: string, lineIndex?: number, metadata?: Meta) {
    createReservedRelationNameError({
      errors: this.errors,
      lines: this.lines,
      lineIndex,
      symbol,
      file: metadata?.file,
      module: metadata?.module,
    });
  }

  raiseTupleUsersetRequiresDirect(symbol: string, type: string, relation: string, meta: Meta, lineIndex?: number) {
    createTupleUsersetRequireDirectError({
      errors: this.errors,
      lines: this.lines,
      lineIndex,
      symbol,
      file: meta.file,
      module: meta.module,
      relation,
      type,
    });
  }

  raiseDuplicateTypeName(symbol: string, meta: Meta, lineIndex?: number) {
    createDuplicateTypeNameError({
      errors: this.errors,
      lines: this.lines,
      lineIndex,
      symbol,
      module: meta.module,
      file: meta.file,
    });
  }

  raiseDuplicateTypeRestriction(
    symbol: string,
    relationName: string,
    typeName: string,
    meta: Meta,
    lineIndex?: number,
  ) {
    createDuplicateTypeRestrictionError(
      { errors: this.errors, lines: this.lines, lineIndex, symbol, module: meta.module, file: meta.file },
      relationName,
      typeName,
    );
  }

  raiseDuplicateType(symbol: string, relationName: string, typeName: string, meta: Meta, lineIndex?: number) {
    createDuplicateRelationError(
      { errors: this.errors, lines: this.lines, lineIndex, symbol, module: meta.module, file: meta.file },
      relationName,
      typeName,
    );
  }

  raiseDuplicateRelationshipDefinition(symbol: string, meta: Meta, lineIndex?: number) {
    createDuplicateRelationshipDefinitionError({
      errors: this.errors,
      lines: this.lines,
      lineIndex,
      symbol,
      module: meta.module,
      file: meta.file,
    });
  }

  raiseNoEntryPointLoop(symbol: string, typeName: string, meta: Meta, lineIndex?: number) {
    createNoEntryPointLoopError(
      { errors: this.errors, lines: this.lines, lineIndex, symbol, module: meta.module, file: meta.file },
      typeName,
    );
  }

  raiseNoEntryPoint(symbol: string, typeName: string, meta: Meta, lineIndex?: number) {
    createNoEntryPointError(
      { errors: this.errors, lines: this.lines, lineIndex, symbol, file: meta.file, module: meta.module },
      typeName,
    );
  }

  raiseInvalidRelationOnTupleset(
    symbol: string,
    typeName: string,
    typeDef: string,
    relationName: string,
    offendingRelation: string,
    parent: string,
    lineIndex?: number,
    meta?: Meta,
  ) {
    createInvalidRelationOnTuplesetError(
      {
        errors: this.errors,
        lines: this.lines,
        lineIndex,
        symbol,
        file: meta?.file,
        module: meta?.module,
      },
      typeName,
      typeDef,
      relationName,
      offendingRelation,
      parent,
    );
  }

  raiseInvalidTypeRelation(
    symbol: string,
    typeName: string,
    relationName: string,
    offendingRelation: string,
    offendingType: string,
    lineIndex?: number,
    meta?: Meta,
  ) {
    createInvalidTypeRelationError(
      {
        errors: this.errors,
        lines: this.lines,
        lineIndex,
        symbol,
        file: meta?.file,
        module: meta?.module,
      },
      typeName,
      relationName,
      offendingRelation,
      offendingType,
    );
  }

  raiseInvalidType(symbol: string, typeName: string, relation: string, meta: Meta, lineIndex?: number) {
    createInvalidTypeError(
      { errors: this.errors, lines: this.lines, lineIndex, symbol, module: meta.module, file: meta.file, relation },
      typeName,
    );
  }

  raiseAssignableRelationMustHaveTypes(symbol: string, lineIndex?: number) {
    createAssignableRelationMustHaveTypesError({ errors: this.errors, lines: this.lines, lineIndex, symbol });
  }

  raiseAssignableTypeWildcardRelation(symbol: string, type: string, relation: string, meta: Meta, lineIndex?: number) {
    createAssignableTypeWildcardRelationError({
      errors: this.errors,
      lines: this.lines,
      lineIndex,
      symbol,
      relation,
      type,
      module: meta.module,
      file: meta.file,
    });
  }

  raiseInvalidRelationError(
    symbol: string,
    type: string,
    relation: string,
    validRelations: string[],
    lineIndex?: number,
    metadata?: Meta,
  ) {
    createInvalidRelationError(
      {
        errors: this.errors,
        lines: this.lines,
        lineIndex,
        symbol,
        file: metadata?.file,
        module: metadata?.module,
        type,
        relation,
      },
      validRelations,
    );
  }

  raiseInvalidSchemaVersion(symbol: string, lineIndex?: number) {
    createInvalidSchemaVersionError({ errors: this.errors, lines: this.lines, lineIndex, symbol });
  }

  raiseSchemaVersionRequired(symbol: string, lineIndex?: number) {
    createSchemaVersionRequiredError({ errors: this.errors, lines: this.lines, lineIndex, symbol });
  }

  raiseSchemaVersionUnsupported(symbol: string, lineIndex?: number) {
    createSchemaVersionUnsupportedError({ errors: this.errors, lines: this.lines, lineIndex, symbol });
  }

  raiseMaximumOneDirectRelationship(symbol: string, lineIndex?: number) {
    createMaximumOneDirectRelationship({ errors: this.errors, lines: this.lines, lineIndex, symbol });
  }

  raiseInvalidConditionNameInParameter(
    symbol: string,
    typeName: string,
    relationName: string,
    conditionName: string,
    meta: Meta,
    lineIndex?: number,
  ) {
    createInvalidConditionNameInParameterError(
      { errors: this.errors, lines: this.lines, lineIndex, symbol, module: meta.module, file: meta.file },
      typeName,
      relationName,
      conditionName,
    );
  }

  raiseUnusedCondition(symbol: string, meta: Meta, lineIndex?: number) {
    createUnusedConditionError({
      errors: this.errors,
      lines: this.lines,
      lineIndex,
      symbol,
      module: meta.module,
      file: meta.file,
    });
  }

  raiseDifferentNestedConditionName(condition: string, nestedConditionName: string) {
    createDifferentNestedConditionNameError(
      {
        errors: this.errors,
        symbol: condition,
      },
      condition,
      nestedConditionName,
    );
  }

  raiseMultipleModulesInSingleFile(file: string, modules: Set<string>) {
    createMultipleModuleInSingleFileError(
      {
        errors: this.errors,
        lines: this.lines,
        symbol: file,
      },
      file,
      Array.from(modules),
    );
  }
}

interface TransformationErrorProps {
  message: string;
  metadata: {
    symbol: string;
    relation?: string;
    typeName?: string;
    conditionName?: string;
    file?: string;
  };
  lines?: string[];
  lineIndex?: number;
  customResolver?: (wordIndex: number, rawLine: string, symbol: string) => number;
}

export function constructTransformationError(props: TransformationErrorProps) {
  const { message, lines, lineIndex, metadata } = props;

  if (!lines?.length || lineIndex === undefined || lineIndex < 0) {
    return new ModuleTransformationSingleError(
      {
        msg: message,
      },
      { symbol: metadata?.symbol },
    );
  }

  const rawLine = lines[lineIndex];

  const re = new RegExp("\\b" + metadata.symbol + "\\b");
  let wordIdx = rawLine?.search(re);

  if (isNaN(wordIdx) || wordIdx === -1) {
    wordIdx = 0;
  }

  return new ModuleTransformationSingleError(
    {
      line: { start: lineIndex, end: lineIndex },
      column: { start: wordIdx, end: wordIdx + (metadata.symbol?.length || 0) },
      msg: message,
      file: metadata.file,
    },
    { symbol: metadata?.symbol },
  );
}
