package validation

import (
	"fmt"
	"strings"
	"testing"

	"github.com/openfga/language/pkg/go/transformer"
)

// Each relation aliases the one before it; base is directly assignable.
func buildDeepChainDSL(depth int) string {
	var b strings.Builder
	b.WriteString("model\n  schema 1.1\ntype user\n")
	b.WriteString("type doc\n  relations\n")
	b.WriteString("    define base: [user]\n")
	prev := "base"
	for i := 0; i < depth; i++ {
		name := fmt.Sprintf("r%d", i)
		fmt.Fprintf(&b, "    define %s: %s\n", name, prev)
		prev = name
	}
	return b.String()
}

// Only the last member has an entry point. The others reference themselves.
func buildWideUnionDSL(width int) string {
	var b strings.Builder
	b.WriteString("model\n  schema 1.1\ntype user\n")
	b.WriteString("type doc\n  relations\n")
	b.WriteString("    define base: [user]\n")
	members := make([]string, 0, width)
	for i := 0; i < width; i++ {
		name := fmt.Sprintf("m%d", i)
		target := name
		if i == width-1 {
			target = "base"
		}
		fmt.Fprintf(&b, "    define %s: %s\n", name, target)
		members = append(members, name)
	}
	fmt.Fprintf(&b, "    define wide: %s\n", strings.Join(members, " or "))
	return b.String()
}

// entryPointsFor transforms the DSL and runs the entry-point phase alone.
func entryPointsFor(t *testing.T, dsl string) []*Finding {
	t.Helper()

	model, err := transformer.TransformDSLToProto(dsl)
	if err != nil {
		t.Fatalf("failed to transform DSL: %v", err)
	}

	return ExtractAllAs[*Finding](validateEntryPoints(newIndex(model), newSource(dsl)))
}

// TestCycleDetection_DeepChainTerminatesWithEntry checks that a chain of a
// thousand computed usersets ending in a direct assignment resolves with an
// entry point.
func TestCycleDetection_DeepChainTerminatesWithEntry(t *testing.T) {
	findings := entryPointsFor(t, buildDeepChainDSL(1000))

	if len(findings) > 0 {
		t.Fatalf("deep computed-userset chain ending in a direct assignment should "+
			"have an entry point, got %d findings: %v", len(findings), findings)
	}
}

// TestCycleDetection_WideUnionTerminatesWithEntry checks that a union keeps
// looking past members with no entry point: `wide` resolves through its last
// member, after 999 that loop.
func TestCycleDetection_WideUnionTerminatesWithEntry(t *testing.T) {
	const width = 1000
	findings := entryPointsFor(t, buildWideUnionDSL(width))

	for _, finding := range findings {
		if finding.Metadata.Relation == "wide" {
			t.Fatalf("union with a resolvable last member should have an entry "+
				"point, but got finding: %s", finding.Message)
		}
	}

	// Each looping member is reported on its own.
	if len(findings) != width-1 {
		t.Fatalf("expected %d no-entry-point findings, got %d", width-1, len(findings))
	}
}

func wideIntersection(tb testing.TB, width int) *index {
	tb.Helper()

	var b strings.Builder
	b.WriteString("model\n  schema 1.1\ntype user\ntype doc\n  relations\n")
	operands := make([]string, width)
	for i := range width {
		name := fmt.Sprintf("r%04d", i)
		fmt.Fprintf(&b, "    define %s: [user]\n", name)
		operands[width-1-i] = name
	}
	fmt.Fprintf(&b, "    define wide: %s\n", strings.Join(operands, " and "))

	model, err := transformer.TransformDSLToProto(b.String())
	if err != nil {
		tb.Fatal(err)
	}

	return newIndex(model)
}

func TestCycleDetection_WideIntersection(t *testing.T) {
	const width = 1024
	g := newEntryGraph(wideIntersection(t, width))
	wide := g.relations[relationRef{"doc", "wide"}]
	if len(g.ready) != width {
		t.Fatalf("got %d ready inputs, want %d", len(g.ready), width)
	}

	// Deliver r1023 through r0000 in operand order. Each notification must
	// account for one operand, even when the whole prefix is already satisfied.
	for i := width - 1; i >= 0; i-- {
		name := fmt.Sprintf("r%04d", i)
		propagateEntries([]*entryNode{g.relations[relationRef{"doc", name}]})
		if wide.remaining != i {
			t.Fatalf("after %s: %d operands remaining, want %d", name, wide.remaining, i)
		}
	}
	if got := wide.result(); got != entryFound {
		t.Fatalf("wide: got %v, want an entry point", got)
	}
}

func BenchmarkEntryPointsWideIntersection(b *testing.B) {
	for _, width := range []int{256, 512, 1024, 2048} {
		b.Run(fmt.Sprint(width), func(b *testing.B) {
			idx := wideIntersection(b, width)
			b.ReportAllocs()
			for b.Loop() {
				resolveEntryPoints(idx)
			}
		})
	}
}

func TestCycleDetection_SelfReferentialChainIsLoop(t *testing.T) {
	findings := entryPointsFor(t, `model
  schema 1.1
type user
type doc
  relations
    define a: b
    define b: c
    define c: a`)

	if len(findings) == 0 {
		t.Fatal("self-referential computed chain a->b->c->a should be reported as " +
			"having no entry point")
	}
}

// TestCycleDetection_UnionSiblingIsolation checks that a looping union member
// does not stop the union from finding a sibling's entry point: `mixed: loops or
// direct` resolves through direct.
func TestCycleDetection_UnionSiblingIsolation(t *testing.T) {
	findings := entryPointsFor(t, `model
  schema 1.1
type user
type doc
  relations
    define direct: [user]
    define loops: selfref
    define selfref: loops
    define mixed: loops or direct`)

	// `loops` and `selfref` legitimately have no entry point and are reported.
	// `mixed` and `direct` must NOT be reported.
	for _, finding := range findings {
		if strings.Contains(finding.Message, "mixed") || strings.Contains(finding.Message, "`direct`") {
			t.Fatalf("relation with a resolvable union branch should have an entry "+
				"point, but got finding: %s", finding.Message)
		}
	}
}

func TestCycleDetection_IntersectionSiblingIsolation(t *testing.T) {
	findings := entryPointsFor(t, `model
  schema 1.1
type user
type doc
  relations
    define x: [user]
    define a: [doc#x]
    define b: [doc#x]
    define r: a and b`)

	for _, finding := range findings {
		t.Errorf("unexpected finding: %s", finding.Message)
	}
}

const ladderDepth = 40

// Both relations at each level depend on both relations at the level below.
func buildLadderDSL(operator, a0, b0 string) string {
	var b strings.Builder
	b.WriteString("model\n  schema 1.1\ntype user\n")
	b.WriteString("type doc\n  relations\n")
	fmt.Fprintf(&b, "    define a0: %s\n    define b0: %s\n", a0, b0)
	for i := 1; i <= ladderDepth; i++ {
		fmt.Fprintf(&b, "    define a%d: a%d %s b%d\n", i, i-1, operator, i-1)
		fmt.Fprintf(&b, "    define b%d: a%d %s b%d\n", i, i-1, operator, i-1)
	}
	return b.String()
}

func TestCycleDetection_SharedDependencies(t *testing.T) {
	tests := []struct {
		name     string
		dsl      string
		findings int
	}{
		{
			name: "intersections",
			dsl:  buildLadderDSL("and", "[user]", "[user]"),
		},
		{
			name: "differences",
			dsl:  buildLadderDSL("but not", "[user]", "[user]"),
		},
		{
			name:     "unions over a loop",
			dsl:      buildLadderDSL("or", "b0", "a0"),
			findings: 2*ladderDepth + 2,
		},
		{
			name:     "unions around a cycle",
			dsl:      buildLadderDSL("or", fmt.Sprintf("a%d", ladderDepth), "a0"),
			findings: 2*ladderDepth + 2,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			findings := entryPointsFor(t, test.dsl)

			if len(findings) != test.findings {
				t.Fatalf("expected %d findings, got %d: %v", test.findings, len(findings), findings)
			}

			for _, finding := range findings {
				if !strings.HasSuffix(finding.Message, "(potential loop).") {
					t.Errorf("expected a potential loop, got: %s", finding.Message)
				}
			}
		})
	}
}
