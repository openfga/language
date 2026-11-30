package validation

import (
	"maps"
	"slices"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
)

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

type entryPoint uint8

const (
	entryUnchecked entryPoint = iota
	entryFound
	entryMissing
	entryLoop
)

type entryNode struct {
	remaining  int // Inputs still needed for an entry point.
	dependents []*entryNode

	// Only computed usersets and set operations forward loop findings.
	operands   []*entryNode
	requireAll bool
	status     entryPoint
}

type entryPoints map[relationRef]*entryNode

func (e entryPoints) of(typeName, name string) entryPoint {
	return e[relationRef{typeName, name}].result()
}

type entryGraph struct {
	idx       *index
	relations entryPoints
	ready     []*entryNode
}

func resolveEntryPoints(idx *index) entryPoints {
	g := newEntryGraph(idx)
	propagateEntries(g.ready)
	return g.relations
}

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

// Each node becomes ready once, when its last required input resolves.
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

func (n *entryNode) dependOn(input *entryNode) {
	if input != nil {
		input.dependents = append(input.dependents, n)
	}
}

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
