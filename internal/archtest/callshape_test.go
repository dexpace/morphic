// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/callgraph/rta"
	"golang.org/x/tools/go/callgraph/vta"
	"golang.org/x/tools/go/ssa"

	"github.com/dexpace/morphic/ir/irtest"
)

// unimportedCallBaseline counts the calls each production package, by its path
// below the module, makes into each other one it does not import, directly or
// through others: calls only a function, an interface or a type argument handed
// to the caller can make, which no import rule sees.
// TestCallShape_HeldToTheBaseline fails when a count rises, and when one falls
// until it is lowered here (GitHub #1478). A call of a kind an entry keeps, such
// as a pass's walk callback, raises its count the way an allowlist entry is
// added. Each entry says what its calls are.
var unimportedCallBaseline = map[string]map[string]int{
	"compilers": {
		// The registry calls the methods of each compiler it holds, DecodeOptions
		// among them as it resolves a compiler's options: a designed seam.
		"compilers/openapi": 6,
	},
	"compilers/compilerkit": {
		// The settlement queue runs what a lowering deferred, once the registry
		// is whole and in order (#898), as operation's form parts and item
		// defaults and its stream elements are, and
		// TypeInterner.ReserveNodeAtCoordinate's queue builds a node a reference names
		// that no lowering built: designed seams. TypeInterner.Intern also calls the
		// build schema hands it before it returns: an immediate callback.
		"compilers/openapi/internal/operation": 3,
		"compilers/openapi/internal/schema":    7,
	},
	"compilers/openapi/internal/reftable": {
		// reftable.Config's six functions, which #1488 keeps under #1477's
		// rule: I/O (Open), policy reftable may not import (Locate, Map,
		// Refuse), and two readings of a document's rows, which load holds and
		// reftable may not import, asked only of a document a reference opens,
		// so no list made before binding holds them (Dialect, KeysByURI):
		// designed seams, one kind.
		"compilers/openapi/internal/load": 6,
	},
	"compilers/openapi/internal/load": {
		// DocumentReader, through which load reads the documents references and
		// overlays name, and judges a document read before for an asker its
		// first read stated no bound for: I/O at a designed seam.
		"engine":           2,
		"engine/docloader": 6,
	},
	"compilers/openapi/internal/schemactx": {
		// Memoize and FixupStore each call the function they are handed
		// before they return: immediate callbacks. operation's are a union's
		// file reading, the store of what parts read of unions, and the store
		// of the run's memo of its alias chains.
		"compilers/openapi/internal/operation": 3,
		"compilers/openapi/internal/schema":    36,
	},
	"compilers/openapi/internal/merge": {
		// What a fold asks the walk that declared the field, through
		// merge.FieldDeclarationContext: IsComposedOf three times, DeclarationsEquivalent three
		// times, and SynthesizeType, InstanceTypeAcceptance, TypesEquivalent, CompareTypeAnnotations, Interned,
		// InDiscriminatorHierarchy and Primitive, which interns the primitive a
		// format meets a kind at, once each.
		// merge.DeclarationConstructRenderer, a lazy render of a declaration
		// nobody may keep. The predicate SelectBase calls before it returns, an
		// immediate callback. Each is a designed seam (GitHub #1478).
		"compilers/openapi/internal/schema": 15,
	},
	"compilers/openapi/internal/yamltree": {
		// What yamltree.Walk calls as it visits and leaves a node: traversal
		// callbacks.
		"compilers/openapi/internal/sourceparse": 1,
		"compilers/openapi/internal/load":        3,
		"compilers/openapi/internal/specrules":   3,
		"compilers/openapi/internal/overlay":     3,
		"compilers/openapi/internal/treescan":    2,
	},
	"compilers/openapi/internal/specrules": {
		// specrules.Options' Locate, OnObjectVisited, Skip, OnValueValidated,
		// Referenced, SchemaRulesAtRoot and OnDeferredSchema, which #1488 keeps
		// under #1477's rule: the checker places its own findings, and the nodes
		// their messages name, to drop the repeat an alias makes, a policy, and
		// the others observe or steer the walk, SchemaRulesAtRoot answering the
		// rows of each schema it enters and OnDeferredSchema taking each it leaves
		// unread: traversal callbacks.
		"compilers/openapi/internal/load": 30,
	},
	"compilers/openapi/internal/promotion": {
		// Promoter.Referent calls the function it is handed before it returns: an
		// immediate callback.
		"compilers/openapi/internal/schema": 1,
	},
	"compilers/openapi/internal/provenance": {
		// provenance.NodeLocator's Pointers, a node's pointer in the tree it places, read
		// off an index built on the first node asked about, under the context of
		// the load reading the tree: a lazily built index.
		"compilers/openapi/internal/load":     1,
		"compilers/openapi/internal/treescan": 1,
	},
	"compilers/openapi/internal/docpath": {
		// DirectoryLocator, through which FileResolver asks the reader where a
		// directory lies: I/O at a designed seam, as DocumentReader is load's.
		"engine":           1,
		"engine/docloader": 2,
	},
	"compilers/openapi/internal/unmodeled": {
		// TakeString calls the valid predicate annotation hands it before it
		// returns: an immediate callback.
		"compilers/openapi/internal/annotation": 1,
	},
	"compilers/openapi/internal/schema": {
		// LowerComponentSchemas ranges over the statements of the component
		// schemas the run hands it, read as it asks for each: a traversal
		// callback. A parameter's UseSiteKeywordPreserver keeps what an entry of its
		// schema writes that the parameter has no field for: a designed seam.
		"compilers/openapi":                    1,
		"compilers/openapi/internal/operation": 1,
	},
	"stronglyconnected": {
		// What a Search asks of the graph its Visitor reads and tells of each
		// vertex it leaves and each component it closes, ir's composition walk,
		// value admission walk, property-count search and model-component
		// search, and the schema package's one component walk, the visitors:
		// traversal callbacks.
		"compilers/openapi/internal/schema": 3,
		"ir":                                12,
	},
	"engine/internal/atomicfile": {
		// Replace and ReplaceInRoot call the fill they are handed before they
		// return: an immediate callback.
		"engine/cache":    1,
		"engine/filesync": 1,
		"engine/irwrite":  1,
	},
	"internal/harness": {
		// A format's Cases, which the harness asks for its axes, and for the
		// document at a case where it checks the case, where a shard compiles a
		// neighbour and where a spelling's finding quotes its partner; the
		// Relocate a case's Equal hands the spelling oracle, called on each
		// string and member name of an encoding and on each report's pointer
		// and node; and the pick CheckCases is handed: designed seams. The
		// OpenAPI cases are two products, each answering every call on Cases.
		"cmd/morphic-harness":           1,
		"internal/harness/openapicases": 12,
	},
	"ir": {
		// ir.Visitor, ir.FilteredVisitor and the ForEach walks: traversal
		// callbacks (WalkFilter is the optional-interface seam ir asks each
		// filtered visitor for). The lookup an ir.AliasChainIndex and an
		// ir.ValueChecker read their types through, and the
		// ir.AliasChainStep implementations an ir.AliasChainValues is built of,
		// operation's, merge's, httpconventions' and passes's run memos among them:
		// designed seams (GitHub #1478). And the fold's
		// ir.FormatChecker, which the reader asks what ir cannot read:
		// an immediate callback (GitHub #2208).
		"compilers/openapi":                          2,
		"compilers/openapi/internal/httpconventions": 2,
		"compilers/openapi/internal/merge":           10,
		"compilers/openapi/internal/operation":       2,
		"compilers/openapi/internal/promotion":       1,
		"compilers/openapi/internal/schema":          3,
		"emitters/plan":                              1,
		"engine/report":                              1,
		"internal/census":                            1,
		"internal/harness":                           1,
		"ir/irfacts":                                 5,
		"ir/irverify":                                3,
		"passes":                                     20,
	},
}

// unimportedCallRatchet is how a difference from unimportedCallBaseline reads.
var unimportedCallRatchet = ratchet{
	name:   "unimportedCallBaseline",
	counts: unimportedCallBaseline,
	what:   "calls into",
	rise: "each reaches a package the caller's does not import, which no import rule sees; hand the " +
		"caller a value instead, or, for a call of a kind the table keeps, raise the count, giving a new " +
		"pair an entry that says what its calls are (GitHub #1488)",
}

// TestCallShape_HeldToTheBaseline holds the calls each production package makes
// into packages it does not import to unimportedCallBaseline. A run that
// analyzed nothing finds no call, and fails each count the table holds. A count
// does not say which calls make it up, so a call removed and another added in
// one pair leave it as it was. Nor does it see a call back that runs through a
// library, as through a function sync.OnceFunc wraps: only the edges between the
// module's own functions are read, as a library's own interface calls reach
// every type implementing them.
func TestCallShape_HeldToTheBaseline(t *testing.T) {
	t.Parallel()
	program := moduleProgram(t)
	calls, err := unimportedCalls(program)
	require.NoError(t, err)

	root := irtest.RepoRoot(t)
	sites := make(map[string]map[string][]string, len(calls))
	for caller, byCallee := range calls {
		sites[caller] = make(map[string][]string, len(byCallee))
		for callee, at := range byCallee {
			for _, call := range at {
				sites[caller][callee] = append(sites[caller][callee], relPosition(call.at, root)+" calls "+call.callee)
			}
		}
	}
	for _, finding := range baselineFindings(unimportedCallRatchet, sites) {
		t.Error(finding)
	}
}

// unimportedCall is one call from a package into one it does not import: where
// the call is, and the function it reaches, named within its package.
type unimportedCall struct {
	at     token.Position
	callee string
}

// unimportedCalls returns each call programValue's call graph holds from one of
// its packages into another that the caller's does not import, directly or
// through others, keyed by the two packages' names in programValue.own. A call
// is a call site and a function it reaches, counted once however many instances
// of a generic function hold either. Calls made by excludedCallerPackage,
// protocol calls and the bodies of range-over-func loops are left out.
func unimportedCalls(programValue program) (map[string]map[string][]unimportedCall, error) {
	graph := callGraph(programValue)
	imports := importsOf(programValue.own)

	type key struct {
		site   token.Pos
		callee *ssa.Function
	}
	seen := map[key]bool{}
	out := map[string]map[string][]unimportedCall{}
	err := callgraph.GraphVisitEdges(graph, func(e *callgraph.Edge) error {
		caller, callee := declaredFunc(e.Caller.Func), declaredFunc(e.Callee.Func)
		if e.Site == nil || caller.Pkg == nil || callee.Pkg == nil {
			return fmt.Errorf("the call graph holds a call from %s to %s that no source makes", e.Caller.Func, e.Callee.Func)
		}
		from, ownCaller := programValue.own[caller.Pkg]
		to, ownCallee := programValue.own[callee.Pkg]
		unimported := ownCaller && ownCallee && caller.Pkg != callee.Pkg && !imports[caller.Pkg][callee.Pkg.Pkg]
		if !unimported || from == excludedCallerPackage || protocolCall(e.Site) || rangeBody(callee) {
			return nil
		}
		keyValue := key{callPos(e.Site), callee}
		if !keyValue.site.IsValid() {
			return fmt.Errorf("%s calls %s at no position in the source, so the call cannot be counted once",
				e.Caller.Func, e.Callee.Func)
		}
		if seen[keyValue] {
			return nil
		}
		seen[keyValue] = true
		if out[from] == nil {
			out[from] = map[string][]unimportedCall{}
		}
		out[from][to] = append(out[from][to], unimportedCall{programValue.ssa.Fset.Position(keyValue.site), callee.RelString(callee.Pkg.Pkg)})
		return nil
	})
	sortCalls(out)
	return out, err
}

// callPos returns where site is in the source. The call a range-over-func loop
// makes of its iterator has no position of its own, so it is placed where the
// body it hands the iterator is: at the loop.
func callPos(site ssa.CallInstruction) token.Pos {
	if pos := site.Pos(); pos.IsValid() {
		return pos
	}
	if args := site.Common().Args; len(args) == 1 {
		if body, isClosure := args[0].(*ssa.MakeClosure); isClosure {
			if fn, isFunc := body.Fn.(*ssa.Function); isFunc && rangeBody(fn) {
				return fn.Pos()
			}
		}
	}
	return token.NoPos
}

// sortCalls sorts each pair's calls by where they are, then by what they reach,
// as the call graph's map yields its edges in no order.
func sortCalls(calls map[string]map[string][]unimportedCall) {
	for _, byCallee := range calls {
		for _, at := range byCallee {
			slices.SortFunc(at, func(a, b unimportedCall) int {
				return cmp.Or(cmp.Compare(a.at.Filename, b.at.Filename), cmp.Compare(a.at.Offset, b.at.Offset),
					cmp.Compare(a.callee, b.callee))
			})
		}
	}
}

// callGraph returns the call graph of what programValue's packages can run:
// variable type analysis over the functions rapid type analysis reaches from
// each function they declare and each package's initializer, seeded with the
// graph rapid type analysis builds. ssautil.AllFunctions is no basis: it
// answers differently from call to call on one program, and a wrapper it leaves
// out takes its calls with it. Neither a generic function, which rapid type
// analysis cannot start from, nor one of a package testHelperPackages names,
// which may serve tests alone, is a root: each is reached from its callers, if
// it has any.
func callGraph(programValue program) *callgraph.Graph {
	roots := make([]*ssa.Function, 0, len(programValue.funcs)+len(programValue.own))
	for _, sourceFunc := range programValue.funcs {
		if _, forTests := testHelperPackages[sourceFunc.pkg]; !forTests && sourceFunc.fn.TypeParams().Len() == 0 {
			roots = append(roots, sourceFunc.fn)
		}
	}
	for _, pkg := range slices.SortedFunc(maps.Keys(programValue.own), func(a, b *ssa.Package) int {
		return cmp.Compare(a.Pkg.Path(), b.Pkg.Path())
	}) {
		roots = append(roots, pkg.Func("init"))
	}
	reached := rta.Analyze(roots, true /* buildCallGraph */)
	funcs := make(map[*ssa.Function]bool, len(reached.Reachable))
	for fn := range reached.Reachable {
		funcs[fn] = true
	}
	// VTA keeps one node for each struct field and for the elements of each
	// slice, map or channel type, so a call of what one holds is credited with
	// all that any reached function stores in one: a count can hold a call no
	// run makes (TestCallShape_CreditsEachCallWithAllItsTypeHolds).
	graph := vta.CallGraph(funcs, reached.CallGraph)
	graph.DeleteSyntheticNodes()
	return graph
}

// excludedCallerPackage is the package whose calls are not counted: panicguard
// runs the code its caller hands it, so each call it makes into another package
// runs back up. So a function the caller was handed and passes on to panicguard
// as it is goes unseen, as a call back through a library does
// (TestCallShape_MissesAFunctionHandedOnToTheRunner).
const excludedCallerPackage = "panicguard"

// importsOf returns, for each package of own, the packages it imports, directly
// or through others.
func importsOf(own map[*ssa.Package]string) map[*ssa.Package]map[*types.Package]bool {
	out := make(map[*ssa.Package]map[*types.Package]bool, len(own))
	for p := range own {
		reached := map[*types.Package]bool{}
		queue := slices.Clone(p.Pkg.Imports())
		for len(queue) > 0 {
			q := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			if !reached[q] {
				reached[q] = true
				queue = append(queue, q.Imports()...)
			}
		}
		out[p] = reached
	}
	return out
}

// declaredFunc returns the function the source declares for fn: the generic
// function of an instance, an anonymous one inside an instance included, and fn
// itself otherwise. Its Pkg is the package declaring it, which an anonymous
// function shares with the one enclosing it and a synthetic wrapper lacks.
func declaredFunc(fn *ssa.Function) *ssa.Function {
	if origin := fn.Origin(); origin != nil {
		return origin
	}
	return fn
}

// protocolCall reports whether site calls, through any interface, a method
// named as one of the standard library's protocols names it, which a type
// anywhere may implement: Error, String, Format, GoString and Unwrap.
func protocolCall(site ssa.CallInstruction) bool {
	call := site.Common()
	if !call.IsInvoke() {
		return false
	}
	switch call.Method.Name() {
	case "Error", "String", "Format", "GoString", "Unwrap":
		return true
	default:
		return false
	}
}

// rangeBody reports whether fn is the body of a range-over-func loop, which
// the iterator calls as a for statement runs its body.
func rangeBody(fn *ssa.Function) bool {
	_, isRange := fn.Syntax().(*ast.RangeStmt)
	return isRange
}

// syntheticPackage is one package syntheticPackages builds: its import path,
// which is also its name in the result, and its one file's source.
type syntheticPackage struct {
	path, src string
}

// syntheticPackages builds each of srcs as a package of its own, in order, so
// that one may import any before it by its path, and returns them as the
// call-shape check reads a program.
func syntheticPackages(t *testing.T, srcs ...syntheticPackage) program {
	t.Helper()
	fset := token.NewFileSet()
	prog := ssa.NewProgram(fset, ssa.InstantiateGenerics)
	programValue := program{ssa: prog, own: map[*ssa.Package]string{}}
	built := map[string]*types.Package{}
	for _, src := range srcs {
		f := parseSyntheticFile(t, fset, src.path+".go", src.src, parser.SkipObjectResolution)
		files, info := []*ast.File{f}, newInfo()
		checked := typeCheckSyntheticPackage(t, fset, src.path, files, info, built, nil)
		built[src.path] = checked
		programValue.own[prog.CreatePackage(checked, files, info, true /* importable */)] = src.path
		funcs, err := declaredFuncs(prog, src.path, files, info)
		require.NoError(t, err)
		programValue.funcs = append(programValue.funcs, funcs...)
	}
	prog.Build()
	return programValue
}

// lowerAndUpper returns the two packages most fixtures are written as, lower
// and upper, which imports it, each source given without its package clause or
// upper's import.
func lowerAndUpper(lower, upper string) []syntheticPackage {
	return []syntheticPackage{
		{"lower", "package lower\n" + lower},
		{"upper", "package upper\nimport \"lower\"\n" + upper},
	}
}

// syntheticUnimportedCounts returns how many calls unimportedCalls finds for
// each pair of pkgs.
func syntheticUnimportedCounts(t *testing.T, pkgs []syntheticPackage) map[string]map[string]int {
	t.Helper()
	calls, err := unimportedCalls(syntheticPackages(t, pkgs...))
	require.NoError(t, err)
	out := make(map[string]map[string]int, len(calls))
	for caller, byCallee := range calls {
		out[caller] = make(map[string]int, len(byCallee))
		for callee, at := range byCallee {
			out[caller][callee] = len(at)
		}
	}
	return out
}

// TestCallShape_CountsAPlantedRelay plants the shape the baseline exists for:
// lower stores a function and calls it later, and upper, which imports lower,
// hands it a closure. The call lower makes counts against the import direction,
// and upper's own call into lower does not.
func TestCallShape_CountsAPlantedRelay(t *testing.T) {
	t.Parallel()
	assert.Equal(t, map[string]map[string]int{"lower": {"upper": 1}}, syntheticUnimportedCounts(t, lowerAndUpper(
		`type Index struct{ later func() }
func New(later func()) *Index { return &Index{later: later} }
func (x *Index) Settle() { x.later() }`,
		`var settled int
func Plant() { lower.New(func() { settled++ }).Settle() }`)))
}

// TestCallShape_CountsWhatIsHandedDownAndCalled plants ways upper can hand lower
// a function, an interface or a type argument whose method lower then calls,
// each of which counts once.
func TestCallShape_CountsWhatIsHandedDownAndCalled(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, lower, upper string }{
		{"a method value stored and called later", `var held func() int
func Hold(f func() int) { held = f }
func Run() int { return held() }`, `type T struct{}
func (T) n() int { return 1 }
func Plant() { lower.Hold(T{}.n); _ = lower.Run() }`},
		{"an interface", `type Visitor interface{ Visit() }
func Walk(v Visitor) { v.Visit() }`, `type v struct{}
func (v) Visit() {}
func Plant() { lower.Walk(v{}) }`},
		{"a method promoted from an embedded type, through its wrapper", `type Visitor interface{ Visit() }
func Walk(v Visitor) { v.Visit() }`, `type inner struct{}
func (inner) Visit() {}
type outer struct{ inner }
func Plant() { lower.Walk(&outer{}) }`},
		{"a String method value: only an interface call of one is a protocol call", `var held func() string
func Hold(f func() string) { held = f }
func Run() string { return held() }`, `type T struct{}
func (T) String() string { return "" }
func Plant() { lower.Hold(T{}.String); _ = lower.Run() }`},
		{"a method of a type argument", `type Visitor interface{ Visit() }
func Walk[V Visitor](v V) { v.Visit() }`, `type v struct{}
func (*v) Visit() {}
func Plant() { lower.Walk(&v{}) }`},
		{"a String method of a type argument: it is called on its type, through no interface", `type Stringer interface{ String() string }
func Show[S Stringer](s S) string { return s.String() }`, `type v struct{}
func (v) String() string { return "" }
func Plant() string { return lower.Show(v{}) }`},
		{"a deferred call", `func Run(f func()) { defer f() }`, `func Plant() { lower.Run(func() {}) }`},
		{"a goroutine", `func Run(f func()) { go f() }`, `func Plant() { lower.Run(func() {}) }`},
		{"a function sent over a channel", `var queue = make(chan func(), 1)
func Send(f func()) { queue <- f }
func Run() { (<-queue)() }`, `func Plant() { lower.Send(func() {}); lower.Run() }`},
		{"a function held in a map", `var held = map[string]func(){}
func Hold(f func()) { held["f"] = f }
func Run() { held["f"]() }`, `func Plant() { lower.Hold(func() {}); lower.Run() }`},
		{"a function a package initializer hands down", `var held func()
func Hold(f func()) bool { held = f; return true }
func Run() { held() }`, `var _ = lower.Hold(func() {})`},
		{"an iterator a range-over-func loop runs: its call has no position of its own",
			`func Sum(seq func(func(int) bool)) (n int) { for x := range seq { n += x }; return n }`,
			`func each(yield func(int) bool) { _ = yield(1) }
func Plant() int { return lower.Sum(each) }`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := syntheticUnimportedCounts(t, lowerAndUpper(tc.lower, tc.upper))
			assert.Equal(t, map[string]map[string]int{"lower": {"upper": 1}}, got)
		})
	}
}

// TestCallShape_CountsEachSiteAndFunctionOnce plants one site reaching several
// functions, and sites and functions that instances of a generic function
// share: a call is a site and a function it reaches, whatever the instances.
func TestCallShape_CountsEachSiteAndFunctionOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, lower, upper string
		want               int
	}{
		{"one site reaching two functions counts each", `func Run(f func()) { f() }`, `func a() {}
func b() {}
func Plant() { lower.Run(a); lower.Run(b) }`, 2},
		{"a site in a generic function counts once for the function its instances reach",
			`func Apply[T any](v T, f func()) { f() }`, `func done() {}
func Plant() { lower.Apply(1, done); lower.Apply("", done) }`, 1},
		{"a generic function reached through two instances counts once", `func Run(f func()) { f() }`,
			`func each[T any]() {}
func Plant() { lower.Run(each[int]); lower.Run(each[string]) }`, 1},
		{"a site in a closure of a generic function counts", `func Apply[T any](f func()) { func() { f() }() }`,
			`func done() {}
func Plant() { lower.Apply[int](done) }`, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := syntheticUnimportedCounts(t, lowerAndUpper(tc.lower, tc.upper))
			assert.Equal(t, map[string]map[string]int{"lower": {"upper": tc.want}}, got)
		})
	}
}

// TestCallShape_MissesACallBackThroughALibrary pins what the count does not
// see: upper hands lower a function that lower has a library wrap and calls
// later, and another that lower hands a library to call, so each call back
// into upper is made by the library.
func TestCallShape_MissesACallBackThroughALibrary(t *testing.T) {
	t.Parallel()
	program := syntheticPackages(t,
		syntheticPackage{"lib", `package lib
func Once(f func()) func() { done := false; return func() { if !done { done = true; f() } } }
func Each(xs []int, f func(int)) { for _, x := range xs { f(x) } }`},
		syntheticPackage{"lower", `package lower
import "lib"
var held func()
func Hold(f func()) { held = lib.Once(f) }
func Run() { held() }
func Sweep(f func(int)) { lib.Each([]int{1}, f) }`},
		syntheticPackage{"upper", `package upper
import "lower"
func Plant() { lower.Hold(func() {}); lower.Run(); lower.Sweep(func(int) {}) }`})
	for pkg, name := range program.own {
		if name == "lib" {
			delete(program.own, pkg) // a library, as the standard library is to the module
		}
	}
	calls, err := unimportedCalls(program)
	require.NoError(t, err)
	assert.Empty(t, calls)
}

// TestCallShape_MissesAFunctionHandedOnToTheRunner pins what leaving the
// excluded caller's calls out costs: lower hands panicguard the function upper
// handed it, so the call into upper is panicguard's, and goes unseen. Called
// inside a closure of lower's own, it is lower's call, and counts.
func TestCallShape_MissesAFunctionHandedOnToTheRunner(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, run string
		want      map[string]map[string]int
	}{
		{"handed on as it is", "panicguard.Catch(f)", map[string]map[string]int{}},
		{"called in a closure of lower's", "panicguard.Catch(func() { f() })",
			map[string]map[string]int{"lower": {"upper": 1}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, syntheticUnimportedCounts(t, []syntheticPackage{
				{excludedCallerPackage, "package panicguard\nfunc Catch(f func()) { f() }"},
				{"lower", "package lower\nimport \"panicguard\"\nfunc Run(f func()) { " + tc.run + " }"},
				{"upper", "package upper\nimport \"lower\"\nfunc Plant() { lower.Run(func() {}) }"},
			}))
		})
	}
}

// TestCallShape_CreditsEachCallWithAllItsTypeHolds pins where the count reaches
// too far: a and b each hand a function, through a struct field, a slice, a map
// or a channel, to a function of lower's that only it calls, yet each of
// lower's two sites is credited with both functions. Handed as a parameter,
// each function is credited to the one site it reaches.
func TestCallShape_CreditsEachCallWithAllItsTypeHolds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, held, call, hand string
		want                   int
	}{
		{"a struct field", "c struct{ F func() }", "c.F()", "struct{ F func() }{F: func() {}}", 2},
		{"a slice", "fs []func()", "fs[0]()", "[]func(){func() {}}", 2},
		{"a map", "m map[string]func()", `m["x"]()`, `map[string]func(){"x": func() {}}`, 2},
		{"a channel", "c chan func()", "(<-c)()",
			"func() chan func() { c := make(chan func(), 1); c <- func() {}; return c }()", 2},
		{"a parameter", "f func()", "f()", "func() {}", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lower := fmt.Sprintf("package lower\nfunc RunA(%[1]s) { %[2]s }\nfunc RunB(%[1]s) { %[2]s }", tc.held, tc.call)
			got := syntheticUnimportedCounts(t, []syntheticPackage{
				{"lower", lower},
				{"a", "package a\nimport \"lower\"\nfunc Plant() { lower.RunA(" + tc.hand + ") }"},
				{"b", "package b\nimport \"lower\"\nfunc Plant() { lower.RunB(" + tc.hand + ") }"},
			})
			assert.Equal(t, map[string]map[string]int{"lower": {"a": tc.want, "b": tc.want}}, got)
		})
	}
}

// TestCallShape_LeavesOutWhatOnlyTestsReach plants the shape that a test-helper
// package's variadic walk takes: no binary calls it, but the analysis reads one
// []Visitor as any other, so it seems to call each visitor upper hands lower's
// walk. Named as a package testHelperPackages lists, it is no root and counts
// nothing; named otherwise, it counts, so the fixture reaches the analysis.
func TestCallShape_LeavesOutWhatOnlyTestsReach(t *testing.T) {
	t.Parallel()
	require.NotEmpty(t, testHelperPackages, "the fixture must be named as a test-helper package")
	support := slices.Sorted(maps.Keys(testHelperPackages))[0]
	tests := []struct {
		name, path string
		want       map[string]map[string]int
	}{
		{"a test-helper package", support, map[string]map[string]int{"lower": {"upper": 1}}},
		{"any other package", "measure", map[string]map[string]int{"lower": {"upper": 1}, "measure": {"upper": 1}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pkgs := append(lowerAndUpper(`type Visitor interface{ Visit() }
func Walk(vs ...Visitor) { for _, v := range vs { v.Visit() } }`, `type v struct{}
func (v) Visit() {}
func Plant() { lower.Walk(v{}) }`), syntheticPackage{tc.path, `package measure
import "lower"
func Visits(vs ...lower.Visitor) { for _, v := range vs { v.Visit() } }`})
			assert.Equal(t, tc.want, syntheticUnimportedCounts(t, pkgs))
		})
	}
}

// TestCallShape_LeavesOutWhatDoesNotRunBack plants each call the count leaves
// out, where the call graph holds it: a protocol call, a range-over-func body,
// calls within a package and down the import direction, a call into a package
// the caller imports through another, and a call the excluded caller makes.
func TestCallShape_LeavesOutWhatDoesNotRunBack(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		pkgs []syntheticPackage
	}{
		{"a protocol method called through an interface", lowerAndUpper(
			`func Describe(err error) string { return err.Error() }`, `type failure struct{}
func (failure) Error() string { return "" }
func Plant() string { return lower.Describe(failure{}) }`)},
		{"the body of a range-over-func loop", lowerAndUpper(`func Each(yield func(int) bool) { _ = yield(1) }`,
			`var sum int
func Plant() { for n := range lower.Each { sum += n } }`)},
		{"a call within a package or down the import direction", lowerAndUpper(`func Leaf() {}`,
			`func local() {}
func Plant() { g := local; g(); f := lower.Leaf; f() }`)},
		{"a call into a package imported through another", []syntheticPackage{
			{"base", "package base\nfunc Leaf() {}"},
			{"mid", "package mid\nimport \"base\"\nvar Handle = base.Leaf"},
			{"top", "package top\nimport \"mid\"\nfunc Plant() { mid.Handle() }"},
		}},
		{"a call the excluded caller makes", []syntheticPackage{
			{excludedCallerPackage, "package panicguard\nfunc Catch(f func()) { f() }"},
			{"top", "package top\nimport \"panicguard\"\nfunc Plant() { panicguard.Catch(func() {}) }"},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, syntheticUnimportedCounts(t, tc.pkgs))
		})
	}
}
