package dev.openfga.language.validation;

import dev.openfga.language.errors.*;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collection;
import java.util.List;
import java.util.Set;
import java.util.regex.Pattern;

class ValidationErrorsBuilder {

    private final String[] lines;
    private final List<ModelValidationSingleError> errors = new ArrayList<>();

    ValidationErrorsBuilder(String[] lines) {
        this.lines = lines;
    }

    private ErrorProperties buildErrorProperties(String message, int lineIndex, String symbol) {
        return buildErrorProperties(message, lineIndex, symbol, null);
    }

    private ErrorProperties buildErrorProperties(
            String message, int lineIndex, String symbol, WordResolver wordResolver) {

        var properties = new ErrorProperties(null, null, message);

        if (lines != null && lineIndex >= 0 && lineIndex < lines.length) {
            var rawLine = lines[lineIndex];
            var wordIdx = 0;
            var width = symbol.length();

            var words = wordsSpan(rawLine, symbol);
            if (words != null) {
                wordIdx = words[0];
                width = words[1] - words[0];
            } else {
                wordIdx = wordIndex(rawLine, symbol);
            }

            if (wordResolver != null) {
                wordIdx = wordResolver.resolve(wordIdx, rawLine, symbol);
                width = symbol.length();
            }

            properties.setLine(new StartEnd(lineIndex, lineIndex));
            properties.setColumn(new StartEnd(wordIdx, wordIdx + width));
        }

        return properties;
    }

    /**
     * Whether the character at {@code index} of {@code line} can be part of a name: IDENTIFIER allows letters, digits,
     * {@code _} and {@code -}, and EXTENDED_IDENTIFIER adds {@code .} and {@code /} (OpenFGALexer.g4). Go's
     * {@code utils.IsNameByte} uses the same set. An index outside the line is not a name character.
     */
    private static boolean isNameChar(String line, int index) {
        if (index < 0 || index >= line.length()) {
            return false;
        }

        var c = line.charAt(index);
        return (c >= 'a' && c <= 'z')
                || (c >= 'A' && c <= 'Z')
                || (c >= '0' && c <= '9')
                || c == '_'
                || c == '-'
                || c == '.'
                || c == '/';
    }

    /**
     * Whether the character at {@code index} of {@code line} separates tokens within a DSL line: a space, tab or form
     * feed, as the lexer's WHITESPACE allows.
     */
    private static boolean isInlineSpace(String line, int index) {
        if (index < 0 || index >= line.length()) {
            return false;
        }

        var c = line.charAt(index);
        return c == ' ' || c == '\t' || c == '\f';
    }

    /**
     * Returns where symbol starts on rawLine, preferring a match that is not part of a longer name, so {@code view} is
     * found on its own rather than inside {@code viewer} or {@code can-view}. With no such match it falls back to the
     * first occurrence anywhere, and to 0 when symbol is absent. A symbol that does not begin and end with a name
     * character, such as {@code user:*}, is looked up as a plain substring. Go's {@code wordIndex} does the same.
     */
    private static int wordIndex(String rawLine, String symbol) {
        if (symbol.isEmpty()) {
            return 0;
        }

        if (isNameChar(symbol, 0) && isNameChar(symbol, symbol.length() - 1)) {
            for (var pos = rawLine.indexOf(symbol); pos >= 0; pos = rawLine.indexOf(symbol, pos + 1)) {
                if (!isNameChar(rawLine, pos - 1) && !isNameChar(rawLine, pos + symbol.length())) {
                    return pos;
                }
            }
        }

        return Math.max(rawLine.indexOf(symbol), 0);
    }

    /**
     * Finds a symbol of several words, such as {@code owner from parent}. It is written with single spaces, but its
     * words may be separated by any run of spaces, tabs or form feeds in the source, so they are matched across such
     * runs and the match spans them as written. As in {@link #wordIndex}, the match is not part of a longer name.
     * Returns the start and end of the match, or null for a single word or no match. Go's {@code wordsSpan} does the
     * same.
     */
    private static int[] wordsSpan(String rawLine, String symbol) {
        var words =
                Arrays.stream(symbol.split(" ")).filter(word -> !word.isEmpty()).toArray(String[]::new);
        if (words.length < 2) {
            return null;
        }

        for (var start = rawLine.indexOf(words[0]); start >= 0; start = rawLine.indexOf(words[0], start + 1)) {
            var end = wordsEnd(rawLine, start, words);
            if (end >= 0) {
                return new int[] {start, end};
            }
        }

        return null;
    }

    /**
     * Returns where words end on rawLine when they start at start, each separated from the next by at least one space,
     * tab or form feed, or -1 when they do not match there.
     */
    private static int wordsEnd(String rawLine, int start, String[] words) {
        var first = words[0];
        var last = words[words.length - 1];
        if (isNameChar(first, 0) && isNameChar(rawLine, start - 1)) {
            return -1;
        }

        var end = start + first.length();
        for (var i = 1; i < words.length; i++) {
            var gap = end;
            while (isInlineSpace(rawLine, gap)) {
                gap++;
            }

            if (gap == end || !rawLine.startsWith(words[i], gap)) {
                return -1;
            }

            end = gap + words[i].length();
        }

        if (isNameChar(last, last.length() - 1) && isNameChar(rawLine, end)) {
            return -1;
        }

        return end;
    }

    /**
     * Finds a type restriction's symbol after the relation's {@code :}, so it marks the restriction rather than a
     * relation key sharing its name. Returns -1 for a line with no {@code :}. Go's {@code atRestriction} does the
     * same.
     */
    private static int restrictionIndex(String rawLine, String symbol) {
        var colon = rawLine.indexOf(':');
        return colon < 0 ? -1 : colon + 1 + wordIndex(rawLine.substring(colon + 1), symbol);
    }

    /**
     * Finds symbol as the operand of a {@code from} clause. The {@code from} keyword stands on its own, after the
     * start of the line or a space, tab or form feed, so a {@code from} inside a name such as {@code from_parent} is
     * not taken for it, and the operand is the whole name after it. Returns -1 when no clause has it.
     */
    private static int fromClauseOperandIndex(String rawLine, String symbol) {
        var matcher = Pattern.compile("(?:^|[ \\t\\f])from[ \\t\\f]+(" + Pattern.quote(symbol) + ")(?![A-Za-z0-9_./-])")
                .matcher(rawLine);
        return matcher.find() ? matcher.start(1) : -1;
    }

    public void raiseSchemaVersionRequired(int lineIndex, String symbol) {
        var errorProperties = buildErrorProperties("schema version required", lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.SchemaVersionRequired);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseInvalidSchemaVersion(int lineIndex, String symbol) {
        var errorProperties = buildErrorProperties("invalid schema " + symbol, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.InvalidSchema);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseSchemaVersionUnsupported(int lineIndex, String symbol) {
        var errorProperties = buildErrorProperties("schema version no longer supported", lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.SchemaVersionUnsupported);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseReservedTypeName(int lineIndex, String symbol) {
        var errorProperties = buildErrorProperties(
                "a type cannot be named '" + Keyword.SELF + "' or '" + Keyword.THIS + "'.", lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.ReservedTypeKeywords);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseInvalidName(int lineIndex, String symbol, String clause) {
        raiseInvalidName(lineIndex, symbol, clause, null);
    }

    public void raiseInvalidName(int lineIndex, String symbol, String clause, String typeName) {
        var messageStart =
                typeName != null ? "relation '" + symbol + "' of type '" + typeName + "'" : "type '" + symbol + "'";
        var message = messageStart + " does not match naming rule: '" + clause + "'.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.InvalidName);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseReservedRelationName(int lineIndex, String symbol) {
        var errorProperties = buildErrorProperties(
                "a relation cannot be named '" + Keyword.SELF + "' or '" + Keyword.THIS + "'.", lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.ReservedRelationKeywords);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseDuplicateRelationName(int lineIndex, String symbol) {}

    public void raiseInvalidRelationError(int lineIndex, String symbol, Collection<String> validRelations) {
        var invalid = !validRelations.contains(symbol);
        if (invalid) {
            var message = "the relation `" + symbol + "` does not exist.";
            var errorProperties = buildErrorProperties(message, lineIndex, symbol);
            var metadata = new ValidationMetadata(symbol, ValidationError.MissingDefinition);
            errors.add(new ModelValidationSingleError(errorProperties, metadata));
        }
    }

    public void raiseAssignableRelationMustHaveTypes(int lineIndex, String symbol) {
        // Mirror the JS behavior: fall back to an empty value when the line
        // cannot be resolved instead of throwing ArrayIndexOutOfBoundsException.
        var actualValue = "";
        if (lines != null && lineIndex >= 0 && lineIndex < lines.length) {
            var rawLine = lines[lineIndex];
            actualValue = rawLine.contains("[")
                    ? rawLine.substring(rawLine.indexOf('['), rawLine.lastIndexOf(']') + 1)
                    : "self";
        }
        var message = "assignable relation '" + actualValue + "' must have types";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.AssignableRelationsMustHaveType);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseInvalidType(int lineIndex, String symbol, String typeName) {
        var message = "`" + typeName + "` is not a valid type.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol, (wordIdx, rawLine, value) -> {
            // InvalidType should mark the value, not the key
            var restriction = restrictionIndex(rawLine, value);
            return restriction >= 0 ? restriction : wordIdx;
        });
        var metadata = new ValidationMetadata(symbol, ValidationError.InvalidType);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseInvalidConditionNameInParameter(
            int lineIndex, String symbol, String typeName, String relationName, String conditionName) {
        var message = "`" + conditionName + "` is not a defined condition in the model.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata =
                new ValidationMetadata(symbol, ValidationError.ConditionNotDefined, relationName, typeName, null);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseAssignableTypeWildcardRelation(int lineIndex, String symbol) {
        var message = "type restriction `" + symbol + "` cannot contain both wildcard and relation";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.TypeRestrictionCannotHaveWildcardAndRelation);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseInvalidTypeRelation(int lineIndex, String symbol, String typeName, String relationName) {
        var message = "`" + relationName + "` is not a valid relation for `" + typeName + "`.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata =
                new ValidationMetadata(symbol, ValidationError.InvalidRelationType, relationName, typeName, null);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseInvalidRelationOnTupleset(
            int lineIndex,
            String symbol,
            String typeName,
            String typeDef,
            String relationName,
            String offendingRelation,
            String parent) {
        var message = "the `" + offendingRelation + "` relation definition on type `" + typeDef + "` is not valid: `"
                + offendingRelation + "` does not exist on `" + parent + "`, which is of type `" + typeName + "`.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata =
                new ValidationMetadata(symbol, ValidationError.InvalidRelationOnTupleset, relationName, typeName, null);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseTupleUsersetRequiresDirect(int lineIndex, String symbol) {
        var message = "`" + symbol + "` relation used inside from allows only direct relation.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol, (wordIndex, rawLine, value) -> {
            var operand = fromClauseOperandIndex(rawLine, value);
            return operand >= 0 ? operand : wordIndex;
        });
        var metadata = new ValidationMetadata(symbol, ValidationError.TuplesetNotDirect);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseDuplicateTypeName(int lineIndex, String symbol) {
        var message = "the type `" + symbol + "` is a duplicate.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.DuplicatedError);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseDuplicateTypeRestriction(int lineIndex, String symbol, String relationName) {
        var message = "the type restriction `" + symbol + "` is a duplicate in the relation `" + relationName + "`.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.DuplicatedError, symbol, null, null);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseDuplicateType(int lineIndex, String symbol, String relationName) {
        var message = "the partial relation definition `" + symbol + "` is a duplicate in the relation `" + relationName
                + "`.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.DuplicatedError, symbol, null, null);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseNoEntryPointLoop(int lineIndex, String symbol, String typeName) {
        var message = "`" + symbol + "` is an impossible relation for `" + typeName + "` (potential loop).";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.RelationNoEntrypoint, symbol, null, null);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseNoEntryPoint(int lineIndex, String symbol, String typeName) {
        var message = "`" + symbol + "` is an impossible relation for `" + typeName + "` (no entrypoint).";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.RelationNoEntrypoint, symbol, null, null);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseUnusedCondition(int lineIndex, String symbol) {
        var message = "`" + symbol + "` condition is not used in the model.";
        var errorProperties = buildErrorProperties(message, lineIndex, symbol);
        var metadata = new ValidationMetadata(symbol, ValidationError.ConditionNotUsed, null, null, symbol);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseDifferentNestedConditionName(String conditionKey, String nestedConditionName) {
        var message = "condition key is `" + conditionKey + "` but nested name property is " + nestedConditionName;
        var errorProperties = buildErrorProperties(message, 0, nestedConditionName);
        var metadata = new ValidationMetadata(
                nestedConditionName, ValidationError.DifferentNestedConditionName, null, null, null);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public void raiseMultipleModulesInSingleFile(String file, Set<String> modules) {
        var modulesString = String.join(", ", modules);
        var message = "file " + file + " would contain multiple module definitions (" + modulesString
                + ") when transforming to DSL. Only one module can be defined per file.";
        var errorProperties = buildErrorProperties(message, 0, file);
        var metadata = new ValidationMetadata(file, ValidationError.MultipleModulesInFile, null, null, null);
        errors.add(new ModelValidationSingleError(errorProperties, metadata));
    }

    public boolean isEmpty() {
        return errors.isEmpty();
    }

    public void throwIfNotEmpty() throws DslErrorsException {
        if (!errors.isEmpty()) {
            throw new DslErrorsException(errors);
        }
    }
}
