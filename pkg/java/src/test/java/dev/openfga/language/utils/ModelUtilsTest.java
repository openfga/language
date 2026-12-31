// ModelUtilsTest.java
package dev.openfga.language.utils;

import static org.junit.jupiter.api.Assertions.*;

import dev.openfga.language.DslToJsonTransformer;
import dev.openfga.sdk.api.model.*;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.stream.Stream;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.Arguments;
import org.junit.jupiter.params.provider.MethodSource;

public class ModelUtilsTest {
    private TypeDefinition getTypeDefWithModules() {
        return new TypeDefinition()
                .type("type1")
                .relations(Map.of(
                        "relation1", new Userset(),
                        "relation2", new Userset(),
                        "relation3", new Userset(),
                        "relation4", new Userset()))
                .metadata(new Metadata()
                        .module("type_module1")
                        .relations(Map.of(
                                "relation1",
                                new RelationMetadata().module("module1"),
                                "relation2",
                                new RelationMetadata().module(""),
                                "relation3",
                                new RelationMetadata(),
                                "relation5",
                                new RelationMetadata())));
    }

    private TypeDefinition getTypeDefWithoutModules() {
        return new TypeDefinition().type("type2").relations(Map.of("relation7", new Userset()));
    }

    @Test
    public void testGetModuleForObjectTypeRelation_RelationExistsAndHasModule() throws Exception {
        String result = ModelUtils.getModuleForObjectTypeRelation(getTypeDefWithModules(), "relation1");
        assertEquals("module1", result);
    }

    @Test
    public void testGetModuleForObjectTypeRelation_RelationExistsButHasEmptyModule_TypeHasModule() throws Exception {
        String result = ModelUtils.getModuleForObjectTypeRelation(getTypeDefWithModules(), "relation2");
        assertEquals("type_module1", result);
    }

    @Test
    public void testGetModuleForObjectTypeRelation_RelationExistsButNoModule_TypeHasModule() throws Exception {
        String result = ModelUtils.getModuleForObjectTypeRelation(getTypeDefWithModules(), "relation3");
        assertEquals("type_module1", result);
    }

    @Test
    public void testGetModuleForObjectTypeRelation_RelationExistsButNoMetadata_TypeHasModule() throws Exception {
        String result = ModelUtils.getModuleForObjectTypeRelation(getTypeDefWithModules(), "relation4");
        assertEquals("type_module1", result);
    }

    @Test
    public void testGetModuleForObjectTypeRelation_RelationDoesNotExist() {
        Exception exception = assertThrows(Exception.class, () -> {
            ModelUtils.getModuleForObjectTypeRelation(getTypeDefWithModules(), "relation5");
        });

        assertEquals("relation relation5 does not exist in type type1", exception.getMessage());
    }

    @Test
    public void testGetModuleForObjectTypeRelation_RelationDoesNotExist2() {
        Exception exception = assertThrows(Exception.class, () -> {
            ModelUtils.getModuleForObjectTypeRelation(getTypeDefWithModules(), "relation6");
        });

        assertEquals("relation relation6 does not exist in type type1", exception.getMessage());
    }

    @Test
    public void testGetModuleForObjectTypeRelation_RelationExistsButNoModule_TypeNoModule() throws Exception {
        String result = ModelUtils.getModuleForObjectTypeRelation(getTypeDefWithoutModules(), "relation7");
        assertEquals(null, result);
    }

    @Test
    public void testIsRelationAssignable_RelationHasThis() {
        Userset relDef = new Userset();
        relDef.setThis(new Object());

        boolean result = ModelUtils.isRelationAssignable(relDef);
        assertTrue(result);
    }

    @Test
    public void testIsRelationAssignable_RelationHasUnionWithThis() {
        Userset relDef = new Userset();
        Usersets union = new Usersets();
        Userset innerRelDef = new Userset();
        innerRelDef.setThis(new Object());
        union.setChild(List.of(innerRelDef));
        relDef.setUnion(union);

        boolean result = ModelUtils.isRelationAssignable(relDef);
        assertTrue(result);
    }

    @Test
    public void testIsRelationAssignable_RelationHasIntersectionWithThis() {
        Userset relDef = new Userset();
        Usersets intersection = new Usersets();
        Userset innerRelDef = new Userset();
        innerRelDef.setThis(new Object());
        intersection.setChild(List.of(innerRelDef));
        relDef.setIntersection(intersection);

        boolean result = ModelUtils.isRelationAssignable(relDef);
        assertTrue(result);
    }

    @Test
    public void testIsRelationAssignable_RelationHasDifferenceWithBaseThis() {
        Userset relDef = new Userset();
        Difference difference = new Difference();
        Userset innerRelDef = new Userset();
        innerRelDef.setThis(new Object());
        difference.setBase(innerRelDef);
        relDef.setDifference(difference);

        boolean result = ModelUtils.isRelationAssignable(relDef);
        assertTrue(result);
    }

    @Test
    public void testIsRelationAssignable_RelationHasDifferenceWithSubtractThis() {
        Userset relDef = new Userset();
        Difference difference = new Difference();
        Userset innerRelDef = new Userset();
        innerRelDef.setThis(new Object());
        difference.setSubtract(innerRelDef);
        relDef.setDifference(difference);

        boolean result = ModelUtils.isRelationAssignable(relDef);
        assertTrue(result);
    }

    @Test
    public void testIsRelationAssignable_RelationHasNoAssignableKeys() {
        Userset relDef = new Userset();
        Usersets union = new Usersets();
        Usersets intersection = new Usersets();
        intersection.setChild(List.of(new Userset()));
        Userset intersectionUserset = new Userset();
        intersectionUserset.setIntersection(intersection);
        union.setChild(List.of(intersectionUserset));
        relDef.setUnion(union);

        boolean result = ModelUtils.isRelationAssignable(relDef);
        assertFalse(result);
    }

    private static final String BASE_MODEL =
            """
            model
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
            """;

    private static SourceInfo sourceInfo(String file) {
        var sourceInfo = new SourceInfo();
        sourceInfo.setFile(file);
        return sourceInfo;
    }

    private static AuthorizationModel parseModel(String dsl) {
        var result = new DslToJsonTransformer().parseDsl(dsl);
        assertTrue(result.getErrors().isEmpty(), () -> "unexpected errors: " + result.getErrors());
        return result.getAuthorizationModel();
    }

    private static Stream<Arguments> modelEquivalenceCases() {
        return Stream.of(
                Arguments.of("same model", BASE_MODEL, true),
                Arguments.of(
                        "types and relations in a different order",
                        """
                        model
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
                        """,
                        true),
                Arguments.of(
                        "directly related user types and union and intersection children in a different order",
                        """
                        model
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
                        """,
                        true),
                Arguments.of(
                        "condition expression with different surrounding whitespace",
                        """
                        model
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
                        """,
                        true),
                Arguments.of(
                        "added relation",
                        BASE_MODEL.replace(
                                "    define approver: editor and owner",
                                "    define approver: editor and owner\n    define commenter: [user]"),
                        false),
                Arguments.of(
                        "removed directly related user type",
                        BASE_MODEL.replace("define member: [user, group#member]", "define member: [user]"),
                        false),
                Arguments.of(
                        "union changed to intersection",
                        BASE_MODEL.replace(
                                "define editor: [user, group#member with in_office] or owner",
                                "define editor: [user, group#member with in_office] and owner"),
                        false),
                Arguments.of(
                        "changed condition expression",
                        BASE_MODEL.replace("ip.in_cidr(\"10.0.0.0/8\")", "ip.in_cidr(\"192.168.0.0/16\")"),
                        false),
                Arguments.of("wildcard dropped", BASE_MODEL.replace("[user, user:*]", "[user]"), false),
                Arguments.of(
                        "condition dropped from a type restriction",
                        BASE_MODEL.replace("group#member with in_office", "group#member"),
                        false),
                Arguments.of(
                        "condition parameter type changed", BASE_MODEL.replace("ip: ipaddress", "ip: string"), false),
                Arguments.of("schema version changed", BASE_MODEL.replace("schema 1.1", "schema 1.2"), false));
    }

    @ParameterizedTest(name = "{0}")
    @MethodSource("modelEquivalenceCases")
    public void testAreModelsEquivalent(String name, String dsl, boolean equivalent) {
        var base = parseModel(BASE_MODEL);
        var model = parseModel(dsl);

        assertEquals(equivalent, ModelUtils.areModelsEquivalent(base, model));
        assertEquals(equivalent, ModelUtils.areModelsEquivalent(model, base));
    }

    @Test
    public void testAreModelsEquivalent_IgnoresModelIds() {
        var model1 = parseModel(BASE_MODEL);
        model1.setId("model-1");
        var model2 = parseModel(BASE_MODEL);
        model2.setId("model-2");

        assertTrue(ModelUtils.areModelsEquivalent(model1, model2));
    }

    @Test
    public void testAreModelsEquivalent_FlattensNestedUnions() {
        var flat = parseModel(
                """
                model
                  schema 1.1
                type user
                type document
                  relations
                    define viewer: [user] or owner or editor
                    define owner: [user]
                    define editor: [user]
                """);
        var nested = parseModel(
                """
                model
                  schema 1.1
                type user
                type document
                  relations
                    define viewer: [user] or owner or editor
                    define owner: [user]
                    define editor: [user]
                """);

        var documentType = nested.getTypeDefinitions().stream()
                .filter(typeDefinition -> typeDefinition.getType().equals("document"))
                .findFirst()
                .orElseThrow();
        var children = documentType.getRelations().get("viewer").getUnion().getChild();
        var nestedUnion = new Usersets();
        nestedUnion.setChild(new ArrayList<>(children.subList(1, children.size())));
        var nestedUserset = new Userset();
        nestedUserset.setUnion(nestedUnion);

        var replacement = new ArrayList<Userset>();
        replacement.add(children.get(0));
        replacement.add(nestedUserset);
        documentType.getRelations().get("viewer").getUnion().setChild(replacement);

        assertTrue(ModelUtils.areModelsEquivalent(flat, nested));
    }

    @Test
    public void testAreModelsEquivalent_ComparesModuleAndFileNames() {
        var model1 = parseModel(BASE_MODEL);
        var model2 = parseModel(BASE_MODEL);
        var model3 = parseModel(BASE_MODEL);

        var documentType2 = model2.getTypeDefinitions().stream()
                .filter(typeDefinition -> typeDefinition.getType().equals("document"))
                .findFirst()
                .orElseThrow();
        documentType2.getMetadata().setModule("core");
        documentType2.getMetadata().setSourceInfo(sourceInfo("document.fga"));

        var documentType3 = model3.getTypeDefinitions().stream()
                .filter(typeDefinition -> typeDefinition.getType().equals("document"))
                .findFirst()
                .orElseThrow();
        documentType3.getMetadata().setModule("core");
        documentType3.getMetadata().setSourceInfo(sourceInfo("document.fga"));

        assertFalse(ModelUtils.areModelsEquivalent(model1, model2));
        assertTrue(ModelUtils.areModelsEquivalent(model2, model3));
    }

    @Test
    public void testAreModelsEquivalent_IgnoresEmptyMetadata() {
        var model1 = parseModel(BASE_MODEL);
        var model2 = parseModel(BASE_MODEL);

        var userType = model2.getTypeDefinitions().stream()
                .filter(typeDefinition -> typeDefinition.getType().equals("user"))
                .findFirst()
                .orElseThrow();
        userType.setMetadata(new Metadata()
                .module("")
                .sourceInfo(sourceInfo(""))
                .relations(Map.of(
                        "viewer",
                        new RelationMetadata()
                                .module("")
                                .sourceInfo(sourceInfo(""))
                                .directlyRelatedUserTypes(new ArrayList<>()))));

        assertTrue(ModelUtils.areModelsEquivalent(model1, model2));
    }

    @Test
    public void testAreModelsEquivalent_ComparesConditionModuleAndFileNames() {
        var model1 = parseModel(BASE_MODEL);
        var model2 = parseModel(BASE_MODEL);
        var model3 = parseModel(BASE_MODEL);

        model2.getConditions()
                .get("in_office")
                .setMetadata(new ConditionMetadata().module("core").sourceInfo(sourceInfo("conditions.fga")));
        model3.getConditions()
                .get("in_office")
                .setMetadata(new ConditionMetadata().module("core").sourceInfo(sourceInfo("conditions.fga")));

        assertFalse(ModelUtils.areModelsEquivalent(model1, model2));
        assertTrue(ModelUtils.areModelsEquivalent(model2, model3));
    }

    @Test
    public void testAreModelsEquivalent_KeepsDifferenceOperandOrder() {
        var model1 = parseModel(BASE_MODEL);
        var model2 = parseModel(BASE_MODEL);

        var viewer = model2.getTypeDefinitions().stream()
                .filter(typeDefinition -> typeDefinition.getType().equals("document"))
                .findFirst()
                .orElseThrow()
                .getRelations()
                .get("viewer");
        var difference = viewer.getDifference();
        var base = difference.getBase();
        difference.setBase(difference.getSubtract());
        difference.setSubtract(base);

        assertFalse(ModelUtils.areModelsEquivalent(model1, model2));
    }

    @Test
    public void testAreModelsEquivalent_IgnoresDuplicateChildren() {
        var model1 = parseModel(BASE_MODEL);
        var model2 = parseModel(BASE_MODEL);

        var viewer = model2.getTypeDefinitions().stream()
                .filter(typeDefinition -> typeDefinition.getType().equals("document"))
                .findFirst()
                .orElseThrow()
                .getRelations()
                .get("viewer");
        var children = viewer.getDifference().getBase().getUnion().getChild();
        var duplicated = new ArrayList<Userset>(children);
        duplicated.addAll(children);
        viewer.getDifference().getBase().getUnion().setChild(duplicated);

        assertTrue(ModelUtils.areModelsEquivalent(model1, model2));
    }

    @Test
    public void testAreModelsEquivalent_NullModels() {
        var model = parseModel(BASE_MODEL);

        assertTrue(ModelUtils.areModelsEquivalent(null, null));
        assertFalse(ModelUtils.areModelsEquivalent(model, null));
        assertFalse(ModelUtils.areModelsEquivalent(null, model));
    }
}
