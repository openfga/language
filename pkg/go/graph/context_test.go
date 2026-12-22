package graph

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/stretchr/testify/require"

	language "github.com/openfga/language/pkg/go/transformer"
)

const ctxTestModel = `
model
  schema 1.1
type user
type group
  relations
    define member: [user, group#member]
type folder
  relations
    define parent: [folder]
    define owner: [user, group#member]
    define viewer: [user, user:*] or owner or viewer from parent
    define blocked: [user]
    define can_view: viewer but not blocked
    define can_edit: owner and viewer
`

// expensiveModel builds a model that is slow to turn into a graph: `folder#parent` has
// parentRestrictions copies of [folder] and `folder#viewer` is a union of ttus copies of
// `viewer from parent`, so every TTU walks every type restriction.
func expensiveModel(parentRestrictions, ttus int) *openfgav1.AuthorizationModel {
	restrictions := make([]*openfgav1.RelationReference, parentRestrictions)
	for i := range restrictions {
		restrictions[i] = &openfgav1.RelationReference{Type: "folder"}
	}

	children := make([]*openfgav1.Userset, 0, ttus+1)
	children = append(children, &openfgav1.Userset{Userset: &openfgav1.Userset_This{}})
	for range ttus {
		children = append(children, &openfgav1.Userset{Userset: &openfgav1.Userset_TupleToUserset{
			TupleToUserset: &openfgav1.TupleToUserset{
				Tupleset:        &openfgav1.ObjectRelation{Relation: "parent"},
				ComputedUserset: &openfgav1.ObjectRelation{Relation: "viewer"},
			},
		}})
	}

	return &openfgav1.AuthorizationModel{
		SchemaVersion: "1.1",
		TypeDefinitions: []*openfgav1.TypeDefinition{
			{Type: "user"},
			{
				Type: "folder",
				Relations: map[string]*openfgav1.Userset{
					"parent": {Userset: &openfgav1.Userset_This{}},
					"viewer": {Userset: &openfgav1.Userset_Union{Union: &openfgav1.Usersets{Child: children}}},
				},
				Metadata: &openfgav1.Metadata{Relations: map[string]*openfgav1.RelationMetadata{
					"parent": {DirectlyRelatedUserTypes: restrictions},
					"viewer": {DirectlyRelatedUserTypes: []*openfgav1.RelationReference{{Type: "user"}}},
				}},
			},
		},
	}
}

func cancelledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestNewAuthorizationModelGraphCancelled(t *testing.T) {
	t.Parallel()
	model := language.MustTransformDSLToProto(ctxTestModel)

	g, err := NewAuthorizationModelGraph(cancelledContext(), model)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, g)
}

func TestWeightedBuildCancelled(t *testing.T) {
	t.Parallel()
	model := language.MustTransformDSLToProto(ctxTestModel)

	g, err := NewWeightedAuthorizationModelGraphBuilder().Build(cancelledContext(), model)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, ErrInvalidModel)
	require.Nil(t, g)
}

func TestAssignWeightsCancelled(t *testing.T) {
	t.Parallel()
	model := language.MustTransformDSLToProto(ctxTestModel)

	// Build the graph without weights, then check that the weight phase stops on its own.
	wg := NewWeightedAuthorizationModelGraph()
	wgb := NewWeightedAuthorizationModelGraphBuilder()
	require.NoError(t, wgb.parseModel(newCtxChecker(context.Background()), wg, model))

	err := wg.AssignWeights(cancelledContext())
	require.ErrorIs(t, err, context.Canceled)
}

func TestBuildersStopOnDeadline(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("slow model")
	}
	model := expensiveModel(13000, 4800)
	const deadline = 100 * time.Millisecond
	// Generous enough for CI and -race, far below the multi-second unbounded build.
	const maxElapsed = 5 * deadline

	t.Run("weighted", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), deadline)
		defer cancel()

		start := time.Now()
		_, err := NewWeightedAuthorizationModelGraphBuilder().Build(ctx, model)
		elapsed := time.Since(start)

		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Less(t, elapsed, maxElapsed)
	})

	t.Run("legacy", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), deadline)
		defer cancel()

		start := time.Now()
		_, err := NewAuthorizationModelGraph(ctx, model)
		elapsed := time.Since(start)

		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Less(t, elapsed, maxElapsed)
	})
}

// A live (cancellable but never cancelled) context, which turns the ctx checks on, must
// produce exactly the same graph as context.Background(), which turns them off.
func TestBuildWithLiveContextMatchesBackground(t *testing.T) {
	t.Parallel()
	models := []string{ctxTestModel, `
model
  schema 1.1
type user
type document
  relations
    define parent: [document]
    define rel1: [user] or rel1 from parent
    define rel2: [user, document#rel2]
    define rel3: rel1 or rel2
`}
	for _, dsl := range models {
		model := language.MustTransformDSLToProto(dsl)

		want, wantErr := NewWeightedAuthorizationModelGraphBuilder().Build(context.Background(), model)
		require.NoError(t, wantErr)

		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		got, err := NewWeightedAuthorizationModelGraphBuilder().Build(ctx, model)
		cancel()
		require.NoError(t, err)
		requireSameWeightedGraph(t, want, got)

		legacyWant, err := NewAuthorizationModelGraph(context.Background(), model)
		require.NoError(t, err)
		ctx, cancel = context.WithTimeout(context.Background(), time.Hour)
		legacyGot, err := NewAuthorizationModelGraph(ctx, model)
		cancel()
		require.NoError(t, err)
		require.Equal(t, legacyWant.Nodes().Len(), legacyGot.Nodes().Len())
		require.Equal(t, legacyWant.Edges().Len(), legacyGot.Edges().Len())
		require.Equal(t, normalizeLegacyIDs(legacyWant.ids), normalizeLegacyIDs(legacyGot.ids))
	}
}

// Model errors keep their old identity and are not confused with cancellation.
func TestBuildKeepsModelErrors(t *testing.T) {
	t.Parallel()
	model := language.MustTransformDSLToProto(`
model
  schema 1.1
type user
type document
  relations
    define a: b
    define b: a
`)
	_, wantErr := NewWeightedAuthorizationModelGraphBuilder().Build(context.Background(), model)
	require.Error(t, wantErr)

	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	_, err := NewWeightedAuthorizationModelGraphBuilder().Build(ctx, model)
	require.Equal(t, wantErr.Error(), err.Error())
	require.False(t, errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded))
}

// normalizeLegacyIDs drops the random ULID suffix of legacy operator node labels.
func normalizeLegacyIDs(ids NodeLabelsToIDs) map[int64]string {
	out := make(map[int64]string, len(ids))
	for label, id := range ids {
		for _, op := range []string{UnionOperator, IntersectionOperator, ExclusionOperator} {
			if strings.HasPrefix(label, op+":") {
				label = op
			}
		}
		out[id] = label
	}
	return out
}

func requireSameWeightedGraph(t *testing.T, want, got *WeightedAuthorizationModelGraph) {
	t.Helper()
	require.Len(t, got.nodes, len(want.nodes))
	for id, wn := range want.nodes {
		gn, ok := got.nodes[id]
		require.True(t, ok, id)
		require.Equal(t, wn.weights, gn.weights, id)
		require.Equal(t, wn.nodeType, gn.nodeType, id)
		require.Equal(t, wn.tupleCycle, gn.tupleCycle, id)
		require.Equal(t, wn.recursiveRelation, gn.recursiveRelation, id)
		require.Equal(t, wn.directAssigns, gn.directAssigns, id)
	}
	require.Len(t, got.edges, len(want.edges))
	for id, wes := range want.edges {
		ges := got.edges[id]
		require.Len(t, ges, len(wes), id)
		for i := range wes {
			require.Equal(t, wes[i].from.uniqueLabel, ges[i].from.uniqueLabel, id)
			require.Equal(t, wes[i].to.uniqueLabel, ges[i].to.uniqueLabel, id)
			require.Equal(t, wes[i].edgeType, ges[i].edgeType, id)
			require.Equal(t, wes[i].weights, ges[i].weights, id)
			require.Equal(t, wes[i].conditions, ges[i].conditions, id)
			require.Equal(t, wes[i].tuplesetRelation, ges[i].tuplesetRelation, id)
		}
	}
}

func BenchmarkWeightedBuild(b *testing.B) {
	model := language.MustTransformDSLToProto(ctxTestModel)
	b.Run("BackgroundContext", func(b *testing.B) {
		ctx := context.Background()
		for b.Loop() {
			_, _ = NewWeightedAuthorizationModelGraphBuilder().Build(ctx, model)
		}
	})
	b.Run("CancellableContext", func(b *testing.B) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		for b.Loop() {
			_, _ = NewWeightedAuthorizationModelGraphBuilder().Build(ctx, model)
		}
	})
}

func BenchmarkLegacyBuild(b *testing.B) {
	model := language.MustTransformDSLToProto(ctxTestModel)
	b.Run("BackgroundContext", func(b *testing.B) {
		ctx := context.Background()
		for b.Loop() {
			_, _ = NewAuthorizationModelGraph(ctx, model)
		}
	})
	b.Run("CancellableContext", func(b *testing.B) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		for b.Loop() {
			_, _ = NewAuthorizationModelGraph(ctx, model)
		}
	})
}
