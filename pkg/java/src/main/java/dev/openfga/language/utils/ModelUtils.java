package dev.openfga.language.utils;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.MapperFeature;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.SerializationFeature;
import dev.openfga.sdk.api.model.AuthorizationModel;
import dev.openfga.sdk.api.model.Condition;
import dev.openfga.sdk.api.model.ConditionMetadata;
import dev.openfga.sdk.api.model.ConditionParamTypeRef;
import dev.openfga.sdk.api.model.Difference;
import dev.openfga.sdk.api.model.Metadata;
import dev.openfga.sdk.api.model.ObjectRelation;
import dev.openfga.sdk.api.model.RelationMetadata;
import dev.openfga.sdk.api.model.RelationReference;
import dev.openfga.sdk.api.model.SourceInfo;
import dev.openfga.sdk.api.model.TupleToUserset;
import dev.openfga.sdk.api.model.TypeDefinition;
import dev.openfga.sdk.api.model.Userset;
import dev.openfga.sdk.api.model.Usersets;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;

public class ModelUtils {
    /**
     * getModuleForObjectTypeRelation returns the module for the given object type and relation in that type.
     *
     * @param typeDef  A TypeDefinition object which contains metadata about the type.
     * @param relation A string representing the relation whose module is to be retrieved.
     * @return A string representing the module for the given object type and relation.
     * @throws Exception An error if the relation does not exist.
     */
    public static String getModuleForObjectTypeRelation(TypeDefinition typeDef, String relation) throws Exception {
        Map<String, Userset> relations = typeDef.getRelations();
        if (relations == null || !relations.containsKey(relation)) {
            throw new Exception("relation " + relation + " does not exist in type " + typeDef.getType());
        }

        Metadata metadata = typeDef.getMetadata();
        if (metadata == null || metadata.getRelations() == null) {
            return null;
        }

        RelationMetadata relationMetadata = metadata.getRelations().get(relation);
        if (relationMetadata == null
                || relationMetadata.getModule() == null
                || relationMetadata.getModule().isEmpty()) {
            return metadata.getModule();
        }

        return relationMetadata.getModule();
    }

    /**
     * isRelationAssignable returns true if the relation is assignable, as in the relation definition has a key "this" or
     * any of its children have a key "this".
     *
     * @param relDef A Userset object representing a relation definition.
     * @return A boolean representing whether the relation definition has a key "this".
     */
    public static boolean isRelationAssignable(Userset relDef) {
        if (relDef == null) {
            return false;
        }

        if (relDef.getThis() != null) {
            return true;
        } else if (relDef.getUnion() != null) {
            for (Userset child : relDef.getUnion().getChild()) {
                if (isRelationAssignable(child)) {
                    return true;
                }
            }
        } else if (relDef.getIntersection() != null) {
            for (Userset child : relDef.getIntersection().getChild()) {
                if (isRelationAssignable(child)) {
                    return true;
                }
            }
        } else if (relDef.getDifference() != null) {
            var diff = relDef.getDifference();
            if (isRelationAssignable(diff.getBase()) || isRelationAssignable(diff.getSubtract())) {
                return true;
            }
        }

        // ComputedUserset and TupleToUserset are not assignable
        return false;
    }

    private static final ObjectMapper CANONICAL_MAPPER = createCanonicalMapper();

    private static ObjectMapper createCanonicalMapper() {
        var mapper = new ObjectMapper();
        mapper.setConfig(mapper.getSerializationConfig()
                .with(MapperFeature.SORT_PROPERTIES_ALPHABETICALLY)
                .with(SerializationFeature.ORDER_MAP_ENTRIES_BY_KEYS));

        return mapper;
    }

    private static String canonicalJson(Object value) {
        try {
            return CANONICAL_MAPPER.writeValueAsString(value);
        } catch (JsonProcessingException e) {
            throw new IllegalStateException("failed to serialize authorization model", e);
        }
    }

    /**
     * areModelsEquivalent returns true if the two authorization models define the same types, relations and
     * conditions, so that writing one of them when the other is the latest model of a store would not change any
     * authorization decision.
     *
     * <p>The comparison ignores:
     * - the model IDs
     * - the order of type definitions, of directly related user types and of the children of a union or intersection
     * - how unions and intersections are nested, e.g. `a or (b or c)` is equivalent to `a or b or c`
     * - empty metadata, module and source file fields
     * - leading and trailing whitespace in condition expressions
     *
     * <p>Module and source file names that are set are compared, so moving a type, relation or condition to another
     * module or file makes the models different and the model gets written again.
     *
     * <p>The order of the base and subtracted sets of an exclusion (`but not`) is kept, since swapping them changes the
     * meaning of the relation.
     *
     * @param model1 An AuthorizationModel object.
     * @param model2 An AuthorizationModel object.
     * @return A boolean representing whether the two models are equivalent.
     */
    public static boolean areModelsEquivalent(AuthorizationModel model1, AuthorizationModel model2) {
        if (model1 == null || model2 == null) {
            return model1 == model2;
        }

        return canonicalJson(normalizeModel(model1)).equals(canonicalJson(normalizeModel(model2)));
    }

    private static AuthorizationModel normalizeModel(AuthorizationModel model) {
        var normalized = new AuthorizationModel();
        normalized.setSchemaVersion(model.getSchemaVersion());

        List<TypeDefinition> typeDefinitions = new ArrayList<>();
        if (model.getTypeDefinitions() != null) {
            for (var typeDefinition : model.getTypeDefinitions()) {
                if (typeDefinition != null) {
                    typeDefinitions.add(normalizeTypeDefinition(typeDefinition));
                }
            }
        }
        typeDefinitions.sort(Comparator.comparing(
                typeDefinition -> typeDefinition.getType() == null ? "" : typeDefinition.getType()));
        normalized.setTypeDefinitions(typeDefinitions);

        Map<String, Condition> conditions = new HashMap<>();
        if (model.getConditions() != null) {
            for (var entry : model.getConditions().entrySet()) {
                if (entry.getValue() != null) {
                    conditions.put(entry.getKey(), normalizeCondition(entry.getValue()));
                }
            }
        }
        if (!conditions.isEmpty()) {
            normalized.setConditions(conditions);
        }

        return normalized;
    }

    private static TypeDefinition normalizeTypeDefinition(TypeDefinition typeDefinition) {
        var normalized = new TypeDefinition();
        normalized.setType(typeDefinition.getType());

        Map<String, Userset> relations = new HashMap<>();
        if (typeDefinition.getRelations() != null) {
            for (var entry : typeDefinition.getRelations().entrySet()) {
                if (entry.getValue() != null) {
                    relations.put(entry.getKey(), normalizeUserset(entry.getValue()));
                }
            }
        }
        if (!relations.isEmpty()) {
            normalized.setRelations(relations);
        }

        var metadata = normalizeMetadata(typeDefinition.getMetadata());
        if (metadata != null) {
            normalized.setMetadata(metadata);
        }

        return normalized;
    }

    private static Metadata normalizeMetadata(Metadata metadata) {
        if (metadata == null) {
            return null;
        }

        var normalized = new Metadata();
        var module = emptyToNull(metadata.getModule());
        if (module != null) {
            normalized.setModule(module);
        }

        var sourceInfo = normalizeSourceInfo(metadata.getSourceInfo());
        if (sourceInfo != null) {
            normalized.setSourceInfo(sourceInfo);
        }

        Map<String, RelationMetadata> relations = new HashMap<>();
        if (metadata.getRelations() != null) {
            for (var entry : metadata.getRelations().entrySet()) {
                var relationMetadata = normalizeRelationMetadata(entry.getValue());
                if (relationMetadata != null) {
                    relations.put(entry.getKey(), relationMetadata);
                }
            }
        }
        if (!relations.isEmpty()) {
            normalized.setRelations(relations);
        }

        if (module == null && sourceInfo == null && relations.isEmpty()) {
            return null;
        }

        return normalized;
    }

    private static RelationMetadata normalizeRelationMetadata(RelationMetadata metadata) {
        if (metadata == null) {
            return null;
        }

        var normalized = new RelationMetadata();
        var module = emptyToNull(metadata.getModule());
        if (module != null) {
            normalized.setModule(module);
        }

        var sourceInfo = normalizeSourceInfo(metadata.getSourceInfo());
        if (sourceInfo != null) {
            normalized.setSourceInfo(sourceInfo);
        }

        Map<String, RelationReference> userTypes = new TreeMap<>();
        if (metadata.getDirectlyRelatedUserTypes() != null) {
            for (var reference : metadata.getDirectlyRelatedUserTypes()) {
                if (reference != null) {
                    var normalizedReference = normalizeRelationReference(reference);
                    userTypes.put(canonicalJson(normalizedReference), normalizedReference);
                }
            }
        }
        if (!userTypes.isEmpty()) {
            normalized.setDirectlyRelatedUserTypes(new ArrayList<>(userTypes.values()));
        }

        if (module == null && sourceInfo == null && userTypes.isEmpty()) {
            return null;
        }

        return normalized;
    }

    private static RelationReference normalizeRelationReference(RelationReference reference) {
        var normalized = new RelationReference();
        normalized.setType(reference.getType());

        var relation = emptyToNull(reference.getRelation());
        if (relation != null) {
            normalized.setRelation(relation);
        }

        if (reference.getWildcard() != null) {
            normalized.setWildcard(reference.getWildcard());
        }

        var condition = emptyToNull(reference.getCondition());
        if (condition != null) {
            normalized.setCondition(condition);
        }

        return normalized;
    }

    private static SourceInfo normalizeSourceInfo(SourceInfo sourceInfo) {
        if (sourceInfo == null || isEmpty(sourceInfo.getFile())) {
            return null;
        }

        var normalized = new SourceInfo();
        normalized.setFile(sourceInfo.getFile());
        return normalized;
    }

    private static ConditionMetadata normalizeConditionMetadata(ConditionMetadata metadata) {
        if (metadata == null) {
            return null;
        }

        var module = emptyToNull(metadata.getModule());
        var sourceInfo = normalizeSourceInfo(metadata.getSourceInfo());
        if (module == null && sourceInfo == null) {
            return null;
        }

        var normalized = new ConditionMetadata();
        if (module != null) {
            normalized.setModule(module);
        }
        if (sourceInfo != null) {
            normalized.setSourceInfo(sourceInfo);
        }

        return normalized;
    }

    private static Condition normalizeCondition(Condition condition) {
        var normalized = new Condition();
        normalized.setName(condition.getName());
        normalized.setExpression(
                condition.getExpression() == null
                        ? ""
                        : condition.getExpression().strip());

        Map<String, ConditionParamTypeRef> parameters = new HashMap<>();
        if (condition.getParameters() != null) {
            for (var entry : condition.getParameters().entrySet()) {
                if (entry.getValue() != null) {
                    parameters.put(entry.getKey(), normalizeParamTypeRef(entry.getValue()));
                }
            }
        }
        if (!parameters.isEmpty()) {
            normalized.setParameters(parameters);
        }

        var metadata = normalizeConditionMetadata(condition.getMetadata());
        if (metadata != null) {
            normalized.setMetadata(metadata);
        }

        return normalized;
    }

    private static ConditionParamTypeRef normalizeParamTypeRef(ConditionParamTypeRef reference) {
        var normalized = new ConditionParamTypeRef();
        normalized.setTypeName(reference.getTypeName());

        if (reference.getGenericTypes() != null && !reference.getGenericTypes().isEmpty()) {
            List<ConditionParamTypeRef> genericTypes = new ArrayList<>();
            for (var genericType : reference.getGenericTypes()) {
                if (genericType != null) {
                    genericTypes.add(normalizeParamTypeRef(genericType));
                }
            }
            if (!genericTypes.isEmpty()) {
                normalized.setGenericTypes(genericTypes);
            }
        }

        return normalized;
    }

    private static Userset normalizeUserset(Userset userset) {
        if (userset == null) {
            return null;
        }

        if (userset.getUnion() != null) {
            var children = normalizeChildren(userset.getUnion().getChild(), true);
            if (children.size() == 1) {
                return children.get(0);
            }

            var normalized = new Userset();
            var union = new Usersets();
            union.setChild(children);
            normalized.setUnion(union);
            return normalized;
        }

        if (userset.getIntersection() != null) {
            var children = normalizeChildren(userset.getIntersection().getChild(), false);
            if (children.size() == 1) {
                return children.get(0);
            }

            var normalized = new Userset();
            var intersection = new Usersets();
            intersection.setChild(children);
            normalized.setIntersection(intersection);
            return normalized;
        }

        if (userset.getDifference() != null) {
            var normalized = new Userset();
            var difference = new Difference();
            difference.setBase(normalizeUserset(userset.getDifference().getBase()));
            difference.setSubtract(normalizeUserset(userset.getDifference().getSubtract()));
            normalized.setDifference(difference);
            return normalized;
        }

        var copy = new Userset();
        if (userset.getThis() != null) {
            copy.setThis(userset.getThis());
        }
        if (userset.getComputedUserset() != null) {
            copy.setComputedUserset(normalizeObjectRelation(userset.getComputedUserset()));
        }
        if (userset.getTupleToUserset() != null) {
            var tupleToUserset = new TupleToUserset();
            if (userset.getTupleToUserset().getTupleset() != null) {
                tupleToUserset.setTupleset(
                        normalizeObjectRelation(userset.getTupleToUserset().getTupleset()));
            }
            if (userset.getTupleToUserset().getComputedUserset() != null) {
                tupleToUserset.setComputedUserset(
                        normalizeObjectRelation(userset.getTupleToUserset().getComputedUserset()));
            }
            copy.setTupleToUserset(tupleToUserset);
        }
        return copy;
    }

    private static ObjectRelation normalizeObjectRelation(ObjectRelation relation) {
        var normalized = new ObjectRelation();
        var object = emptyToNull(relation.getObject());
        if (object != null) {
            normalized.setObject(object);
        }
        var relationName = emptyToNull(relation.getRelation());
        if (relationName != null) {
            normalized.setRelation(relationName);
        }
        return normalized;
    }

    private static List<Userset> normalizeChildren(List<Userset> children, boolean union) {
        List<Userset> flattened = new ArrayList<>();
        if (children != null) {
            for (var child : children) {
                var normalized = normalizeUserset(child);
                if (normalized == null) {
                    continue;
                }

                var nested = union ? normalized.getUnion() : normalized.getIntersection();
                if (nested != null) {
                    if (nested.getChild() != null) {
                        flattened.addAll(nested.getChild());
                    }
                    continue;
                }

                flattened.add(normalized);
            }
        }

        Map<String, Userset> unique = new TreeMap<>();
        for (var child : flattened) {
            unique.put(canonicalJson(child), child);
        }

        return new ArrayList<>(unique.values());
    }

    private static boolean isEmpty(String value) {
        return value == null || value.isEmpty();
    }

    private static String emptyToNull(String value) {
        return isEmpty(value) ? null : value;
    }
}
