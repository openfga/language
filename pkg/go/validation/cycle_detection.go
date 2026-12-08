package validation

import (
	"maps"
	"slices"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
)

// validateEntryPoints reports relations that have no entry point. Such a
// relation is impossible: it never leads to a direct assignment of a concrete
// type or wildcard, either because its rewrites lead into a cycle (potential
// loop) or because they end somewhere else (no entrypoint).
func validateEntryPoints(idx *index, src source) error {
	var fs []*Finding

	relations := resolveEntryPoints(idx)
	for _, typeDef := range idx.model.GetTypeDefinitions() {
		if len(typeDef.GetRelations()) == 0 {
			continue
		}

		typeName := typeDef.GetType()
		typeLine := src.typeLine(typeName)

		for _, name := range slices.Sorted(maps.Keys(typeDef.GetRelations())) {
			var finding *Finding
			switch relations.of(typeName, name) {
			case entryFound:
				continue
			case entryLoop:
				finding = noEntryPointLoop(name, typeName)
			default:
				finding = noEntryPoint(name, typeName)
			}

			finding.at(src, src.relationLine(name, typeLine))
			finding.File, finding.Metadata.Module = relationMeta(typeDef, name)
			fs = append(fs, finding)
		}
	}

	return joinFindings(fs...)
}

type relationRef struct {
	typeName, relationName string
}

// entryPoint is what resolveEntryPoints finds for a relation or a rewrite.
type entryPoint uint8

const (
	entryUnchecked entryPoint = iota // Not resolved yet.
	entryFound                       // Leads to a direct assignment.
	entryMissing                     // Does not, and its walk finds no cycle.
	entryLoop                        // Does not, and its walk finds a cycle.
)

// entryNode is a relation or one of its rewrites. It has an entry point once
// remaining reaches 0. A direct assignment of a concrete type or wildcard
// starts at 0. Any other direct assignment, a tuple-to-userset, a computed
// userset or a union needs one input with an entry point, and an intersection
// or difference needs every operand to have one.
type entryNode struct {
	remaining  int          // Inputs still needed for an entry point.
	dependents []*entryNode // Nodes that have this one as an input.

	// The nodes the walk for a loop follows from here: the relation of a
	// computed userset, or the operands of a union, intersection or difference.
	// A direct assignment and a tuple-to-userset have none, so a loop through
	// them is not reported, as in pkg/js.
	operands   []*entryNode
	requireAll bool // An intersection or difference.
	status     entryPoint
}

type entryPoints map[relationRef]*entryNode

// of returns what was found for typeName#name. A relation the model does not
// define has no entry point.
func (e entryPoints) of(typeName, name string) entryPoint {
	return e[relationRef{typeName, name}].result()
}

type entryGraph struct {
	idx       *index
	relations entryPoints
	ready     []*entryNode
}

// resolveEntryPoints finds whether each relation in idx has an entry point,
// with the results pkg/js's hasEntryPointOrLoop gives, without walking every
// path out of each relation.
//
// The relations with an entry point are the least fixed point of the rewrites:
// propagateEntries starts from the direct assignments of a concrete type or
// wildcard, and marks each node once its required inputs are marked.
//
// For a relation left without one, hasEntryPointOrLoop reports a potential
// loop when its walk comes back to a relation already on its path. The walk
// follows computed usersets and every operand of a union, but only the first
// operand without an entry point of an intersection or difference. The
// result method takes the same walk as a depth-first search that keeps each
// node's result, so no node is walked twice.
func resolveEntryPoints(idx *index) entryPoints {
	g := newEntryGraph(idx)
	propagateEntries(g.ready)
	return g.relations
}

// newEntryGraph builds a node for every relation and its rewrites, and queues
// the nodes that need no input to have an entry point.
func newEntryGraph(idx *index) *entryGraph {
	count := 0
	for _, typeDef := range idx.types {
		count += len(typeDef.GetRelations())
	}
	nodes := make([]entryNode, count)
	g := &entryGraph{idx: idx, relations: make(entryPoints, count)}
	for typeName, typeDef := range idx.types {
		for name, rewrite := range typeDef.GetRelations() {
			if name != "" && rewrite != nil {
				g.relations[relationRef{typeName, name}] = &nodes[0]
				nodes = nodes[1:]
			}
		}
	}
	for ref, node := range g.relations {
		g.build(node, ref, idx.userset(ref.typeName, ref.relationName))
	}

	return g
}

// propagateEntries marks the ready nodes as having an entry point, and readies
// each dependent once its last required input is marked. Each node becomes
// ready once.
func propagateEntries(ready []*entryNode) {
	for len(ready) > 0 {
		last := len(ready) - 1
		node := ready[last]
		ready = ready[:last]
		node.status = entryFound

		for _, parent := range node.dependents {
			if parent.remaining == 0 {
				continue
			}
			parent.remaining--
			if parent.remaining == 0 {
				ready = append(ready, parent)
			}
		}
	}
}

// dependOn makes input one of n's inputs. A nil input stands for a relation
// the model does not define, which never provides an entry point.
func (n *entryNode) dependOn(input *entryNode) {
	if input != nil {
		input.dependents = append(input.dependents, n)
	}
}

// build sets up n for rewrite, which belongs to the relation ref.
func (g *entryGraph) build(n *entryNode, ref relationRef, rewrite *openfgav1.Userset) {
	n.remaining = 1
	switch op := rewrite.GetUserset().(type) {
	case *openfgav1.Userset_This:
		for _, restriction := range g.idx.directTypeRestrictions(ref.typeName, ref.relationName) {
			name := restriction.GetRelation()
			if name == "" { // A concrete type or wildcard.
				n.remaining = 0
				break
			}
			target := g.relations[relationRef{restriction.GetType(), name}]
			if target == nil {
				// A missing userset ends the list; earlier restrictions still count.
				break
			}
			n.dependOn(target)
		}
	case *openfgav1.Userset_TupleToUserset:
		tupleset := op.TupleToUserset.GetTupleset().GetRelation()
		computed := op.TupleToUserset.GetComputedUserset().GetRelation()
		if tupleset == "" || computed == "" || !g.idx.relationDefined(ref.typeName, tupleset) {
			break
		}
		for _, restriction := range g.idx.directTypeRestrictions(ref.typeName, tupleset) {
			n.dependOn(g.relations[relationRef{restriction.GetType(), computed}])
		}
	case *openfgav1.Userset_ComputedUserset:
		n.operands = []*entryNode{g.relations[relationRef{ref.typeName, op.ComputedUserset.GetRelation()}]}
	case *openfgav1.Userset_Union:
		n.operands = g.operands(ref, op.Union.GetChild()...)
	case *openfgav1.Userset_Intersection:
		n.requireAll = true
		n.operands = g.operands(ref, op.Intersection.GetChild()...)
	case *openfgav1.Userset_Difference:
		n.requireAll = true
		n.operands = g.operands(ref, op.Difference.GetBase(), op.Difference.GetSubtract())
	}

	if n.requireAll {
		n.remaining = len(n.operands)
	}
	for _, operand := range n.operands {
		n.dependOn(operand)
	}
	if n.remaining == 0 {
		g.ready = append(g.ready, n)
	}
}

// operands returns the nodes for the operands of a set operation: the relation
// node for a computed userset, so relations shared between rewrites are
// resolved once, and a new node for any other rewrite.
func (g *entryGraph) operands(ref relationRef, children ...*openfgav1.Userset) []*entryNode {
	operands := make([]*entryNode, len(children))
	for i, child := range children {
		if computed := child.GetComputedUserset(); computed != nil {
			operands[i] = g.relations[relationRef{ref.typeName, computed.GetRelation()}]
			continue
		}
		operands[i] = &entryNode{}
		g.build(operands[i], ref, child)
	}

	return operands
}

// result returns entryFound for a node propagateEntries marked. For any other
// node it walks the operands and returns entryLoop when the walk reaches a node
// it is still resolving, which closes a cycle, and entryMissing otherwise. A
// node keeps its result, which holds for every walk that reaches it.
func (n *entryNode) result() entryPoint {
	if n == nil {
		return entryMissing
	}
	if n.status != entryUnchecked {
		return n.status
	}

	// Revisiting this node on the current path proves a loop.
	n.status = entryLoop
	for _, operand := range n.operands {
		result := operand.result()
		if result == entryLoop {
			return entryLoop
		}
		// Intersections and differences report only their first failing operand.
		if n.requireAll && result == entryMissing {
			break
		}
	}
	n.status = entryMissing
	return entryMissing
}
