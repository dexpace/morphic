// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"cmp"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"

	"github.com/dexpace/morphic/ir/irtest"
	"github.com/dexpace/morphic/stronglyconnected"
)

// loweringRecursions are every recursion among the lowerings in
// compilers/openapi, and why each is allowed to be recursive.
//
// A set of more than one is mutual recursion: none of its lowerings can be
// tested or moved alone, so the set changes together. A set of one calls
// itself; it is pinned too, because recursion is permitted only against an
// explicit depth counter and this check says which functions need one.
//
// A set is bound by the call graph, not the receiver. Sets are listed longest
// first, ties broken by first member, the order the pin produces.
var loweringRecursions = [][]string{
	// The schema walk. Lowering a schema resolves the references inside it, and
	// resolving a reference lowers what it names. micro-compiler-design §5
	// records this as the reason schema, compose and resolve cannot be separated
	// into packages.
	schemaRecursion,
	// The null answer and the union reading. A schema's answer is settled by a
	// walk of its own stack (walkComponents), but where the nullable-inference
	// policy may lift a null branch of its union, or its oneOf may refuse a
	// null two branches leave in, the schema reads that union
	// (settleUnionNull), which reads the answers of what its conjunction holds,
	// settled before it, through nullAnswerReadingsOf and the settled reading
	// of its conjunction (settledNullRead), and so does the reading of a value
	// set against a union a $ref names (judgeReferencedUnions). A union reading
	// asked while another is under way is not read and is reported
	// (nullAnswerMemo.readingUnionNull), so the walk nests once.
	{
		"NullAlone", "admitsRestNull", "branchOverlapOf", "cutRest", "judgeReferencedUnions",
		"loweredUnionBranchOverlap", "nullAnswerReadingsOf", "nullBranch", "oneOfLeavesNullTwice",
		"policyWidens", "readBranchOverlaps", "readConjunctionRest", "readLoweredUnion",
		"readUnionBesideRest", "restNullWithoutUnions", "restOfConjunction", "schemaAdmitsNull",
		"settleNullComponent", "settleUnionNull", "settledNullRead",
	},
	// Callbacks. An operation may declare callbacks, each of which is a path item
	// holding operations of its own (docs/ir/http-binding.md), so the operation
	// lowering reaches itself through them. Bounded by maxCallbackNesting, the
	// callbacks an operation whose own lower may be nested in.
	{"lowerCallbackOperations", "lowerCallbacks", "lowerOperation", "mountPathItem", "operationCallbacks"},
	// Whether one conjunct restates another. Two lists compare by their elements,
	// each read the same way, down what `items` nests. Each step reads a schema,
	// which spends the budget maxAdmissionReads holds it to.
	{"admissionReader.holds", "admissionReader.itemsWithin", "admissionReader.restates"},
	// The key an enum entry is compared by when the enum repeats it. A list's or
	// an object's key is built from its elements', each a value keyed the same
	// way. Bounded by maxValueKeyDepth.
	{"listKey", "objectKey", "valueKey"},
	// Multipart body parts. A body may compose with allOf instead of declaring
	// properties, and each branch is a schema whose parts are read the same way.
	// Bounded by maxPartRefHops.
	{"bodyParts"},
}

// schemaRecursion is the largest of them, named because the design refers to it
// directly and #176's package split is sized by it. Its exported names are how
// operation lowering enters; the rest stays unexported. Scalar hoisters and
// encoding readers join via contentSchema, as does the Encoding a restriction
// of a reference carries (restrictionEncoding), and discriminator lowering,
// refReserver.drain and promiseKeptTargets join because targets can hoist
// sub-schemas. The step keeping a discriminator whole hoists nothing itself,
// queueing what its values name for promiseKeptTargets, so keeping is out.
var schemaRecursion = []string{
	"LowerTypeRef", "LowerUseSiteRef", "buildComposedVariant", "buildListedTuple", "buildOwnNode", "buildPlacedUnion",
	"buildTuple", "buildUnion", "composeExpansion", "composeMixin", "composeModel", "composeOneReference",
	"composedVariant", "conjoinedVariant", "contentSchemaRef", "contentWriting.contentSchema",
	"discriminatorDefault", "discriminatorMapping", "fillAllOf", "fillCatchAll",
	"fillComposedAdditional", "fillModelProperties", "fillRefEntry", "hierarchyRoute", "hoistScalar",
	"hoistSubSchema", "hoistUseHome", "internOwnNode", "keepFilteredEntries", "keepUncomposedRefs", "kindVariant", "lower",
	"lowerAllOf", "lowerArray", "lowerBesideUnmodeledUnion", "lowerCoDeclaredUnion", "lowerComposedUnion",
	"lowerConjunctionUnion", "lowerDiscriminator", "lowerDispatched", "lowerDistributedUnion",
	"lowerFilteredMembersPastBudget", "lowerMembersFilteredByRest", "lowerModelAt", "lowerNoLiveUnion",
	"lowerOneOfAnyOf", "lowerPrincipal", "lowerReferenceTarget", "lowerSchemaNode",
	"lowerSubtypeUnion", "lowerTypeArrayUnion", "lowerTypeList", "lowerTypeVariant", "lowerTyped",
	"lowerTyping", "mintUnion", "patternProperties", "promiseKeptTargets", "refConjoinedVariant",
	"refReserver.drain", "refSiteRef", "refTypeRef", "resolveAt", "resolvePassedOverRefs", "resolvePointer",
	"resolveSchemaRef", "restrictionEncoding", "routeEntry", "scalarEncoding", "scalarTypeID", "schemaNode",
	"schemaRefHomed", "splitKindsUnion", "splitVariant", "typeUnevaluatedCatchAll", "unionOfVariants",
	"useHome",
}

// loweringPackages are the directories whose sources the call graph reads,
// repo-relative. A lowering is a function over the immutable context, so a
// package declaring one belongs here — which is a fact about the tree, and
// TestLoweringCallGraph_ReadsEveryPackageThatLowers derives it rather than
// trusting this list.
var loweringPackages = []string{
	"compilers/openapi",
	"compilers/openapi/internal/auth",
	"compilers/openapi/internal/docmeta",
	"compilers/openapi/internal/operation",
	"compilers/openapi/internal/schema",
	"compilers/openapi/internal/servers",
}

// TestLoweringRecursion_IsOnlyTheKnownCycles pins which lowerings are
// recursive, and holds the answer to the sets above.
//
// The graph is read from the type checker rather than from syntax alone: a
// parser has to guess what each name refers to, and every wrong guess is an
// edge missed or invented, which the pin cannot tell from a real change.
//
// Every cycle is asserted, not only the largest, or a new recursion could
// appear anywhere else unnoticed.
func TestLoweringRecursion_IsOnlyTheKnownCycles(t *testing.T) {
	t.Parallel()
	graphs := loweringCallGraphs(t)
	require.NotEmpty(t, graphs, "no lowerings found; the load or the package path changed")

	cycles := make([][]string, 0, len(loweringRecursions))
	for _, graph := range graphs {
		cycles = append(cycles, cyclesOf(graph)...)
	}
	// Ties are broken by first member because there is more than one pair now,
	// and the sort is not stable: length alone would leave the two pairs in
	// whichever order the sort happened to land them.
	slices.SortFunc(cycles, func(a, b []string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a[0], b[0]))
	})
	require.NotEmpty(t, cycles, "the schema walk is mutually recursive; finding none means the graph is wrong")

	if !slices.EqualFunc(loweringRecursions, cycles, slices.Equal[[]string]) {
		t.Error(recursionChangeMessage(loweringRecursions, cycles))
	}
}

// recursionChangeMessage says how the recursion found differs from the one
// pinned: the cycles found and not pinned, those pinned and not found, each on
// a line of its own and sorted, and what to do about either. Equal sets that
// differ only in order are said to, because they have no cycle to list.
func recursionChangeMessage(pinned, found [][]string) string {
	asLines := func(cycles [][]string) map[string]bool {
		lines := map[string]bool{}
		for _, cycle := range cycles {
			lines["{"+strings.Join(cycle, ", ")+"}"] = true
		}
		return lines
	}
	pinnedLines, foundLines := asLines(pinned), asLines(found)
	added := slices.Sorted(maps.Keys(foundLines))
	added = slices.DeleteFunc(added, func(line string) bool { return pinnedLines[line] })
	removed := slices.Sorted(maps.Keys(pinnedLines))
	removed = slices.DeleteFunc(removed, func(line string) bool { return foundLines[line] })

	var message strings.Builder
	message.WriteString("the lowering call graph's recursion changed in compilers/openapi:\n")
	if len(added) == 0 && len(removed) == 0 {
		message.WriteString("  the cycles are the pinned ones, listed in another order; list them in loweringRecursions " +
			"longest first, ties by first member\n")
	}
	for _, line := range added {
		message.WriteString("  new cycle:      " + line + "\n")
	}
	for _, line := range removed {
		message.WriteString("  cycle now gone: " + line + "\n")
	}
	message.WriteString("what to do: a new recursion is allowed only against a depth counter checked against a " +
		"named cap, so bound it that way, then update loweringRecursions in internal/archtest/recursion_test.go " +
		"(this file), with the reason the cycle is allowed; for a cycle now gone, delete its entry there")
	return message.String()
}

// TestRecursionChangeMessage_ListsOnlyTheDifference holds the failure text to
// the cycles that differ, each on its own line, and to the instruction.
func TestRecursionChangeMessage_ListsOnlyTheDifference(t *testing.T) {
	t.Parallel()
	pinned := [][]string{{"a", "b"}, {"c"}}
	tests := []struct {
		name  string
		found [][]string
		lines []string
		not   []string
	}{
		{
			name:  "one added, one gone",
			found: [][]string{{"a", "b"}, {"d", "e"}},
			lines: []string{"  new cycle:      {d, e}\n", "  cycle now gone: {c}\n"},
			not:   []string{"{a, b}", "listed in another order"},
		},
		{
			name:  "the same cycles in another order",
			found: [][]string{{"c"}, {"a", "b"}},
			lines: []string{"listed in another order"},
			not:   []string{"new cycle:", "cycle now gone:"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			message := recursionChangeMessage(pinned, tt.found)
			for _, line := range tt.lines {
				assert.Contains(t, message, line)
			}
			for _, absent := range tt.not {
				assert.NotContains(t, message, absent)
			}
			assert.Contains(t, message, "depth counter checked against a named cap")
			assert.Contains(t, message, "loweringRecursions in internal/archtest/recursion_test.go")
		})
	}
}

// cyclesOf returns graph's recursions, each sorted: every strongly connected
// set of more than one function, and every function that calls itself.
func cyclesOf(graph map[string]map[string]bool) [][]string {
	var cycles [][]string
	for _, c := range stronglyConnected(graph) {
		if len(c) == 1 && !graph[c[0]][c[0]] {
			continue
		}
		slices.Sort(c)
		cycles = append(cycles, c)
	}
	return cycles
}

// typedPkg is one type-checked package of the lowering: its path, its
// production files and what the checker resolved in them.
type typedPkg struct {
	path  string
	files []*ast.File
	info  *types.Info
}

// loweringCallGraphs maps each lowering package to its call graph: every
// function it declares with a body, keyed "name" or "Recv.name", to the ones it
// names.
//
// An edge is any identifier the type checker resolves to another node: a call, a
// function handed on as a value, or a method reached through a value. A call
// through an interface method names no declaration, so it records nothing. Each
// package is graphed alone, so a name two declare, as auth and servers do
// NewRegistry, stays apart; an edge between packages closes no cycle, as Go
// refuses the import it would need.
func loweringCallGraphs(t *testing.T) map[string]map[string]map[string]bool {
	t.Helper()
	pkgs := typedPackages(t, loweringPackages)
	out := make(map[string]map[string]map[string]bool, len(pkgs))
	for _, pkg := range pkgs {
		out[strings.TrimPrefix(pkg.path, module+"/")] = callGraphOf(t, []typedPkg{pkg})
	}
	return out
}

// typedPackages type-checks dirs, repo-relative, and fails unless every one
// loads clean, since a pin over a package it did not load reads nothing there.
func typedPackages(t *testing.T, dirs []string) []typedPkg {
	t.Helper()
	patterns := make([]string, len(dirs))
	for i, dir := range dirs {
		patterns[i] = "./" + dir
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports,
		Dir: irtest.RepoRoot(t),
	}
	loaded, err := packages.Load(cfg, patterns...)
	require.NoError(t, err)
	require.Len(t, loaded, len(patterns), "a package did not load; the pin no longer reads it")

	pkgs := make([]typedPkg, 0, len(loaded))
	for _, p := range loaded {
		require.Empty(t, p.Errors, "type-check %s", p.PkgPath)
		pkgs = append(pkgs, typedPkg{path: p.PkgPath, files: p.Syntax, info: p.TypesInfo})
	}
	return pkgs
}

// graphNode is one function of the graph: the body its edges are read from,
// and what the checker resolved in that body's package.
type graphNode struct {
	body *ast.BlockStmt
	info *types.Info
}

// callGraphOf builds the graph over pkgs, one namespace across all of them.
// Go allows one name in two packages; the graph would keep one and drop the
// other's edges, so a collision is refused rather than resolved. A recursion
// closed through a variable a function literal is bound to has no node to
// close on, so it is refused too.
func callGraphOf(t *testing.T, pkgs []typedPkg) map[string]map[string]bool {
	t.Helper()
	names := map[*types.Func]string{}
	nodes := map[string]graphNode{}
	for _, typedPkg := range pkgs {
		for _, fd := range funcDecls(typedPkg.files) {
			fn, ok := typedPkg.info.Defs[fd.Name].(*types.Func)
			require.True(t, ok, "%s is not a function to the type checker", fd.Name.Name)
			name := nodeName(fn)
			_, taken := nodes[name]
			require.False(t, taken, "two lowerings are named %q; the call graph cannot tell them apart", name)
			require.Empty(t, literalRecursion(fd.Body, typedPkg.info),
				"%s recurses through a function literal's variable, which the call graph cannot name; "+
					"declare the recursion as a function", name)
			names[fn] = name
			nodes[name] = graphNode{body: fd.Body, info: typedPkg.info}
		}
	}

	graph := make(map[string]map[string]bool, len(nodes))
	for name, graphNode := range nodes {
		graph[name] = calleesIn(graphNode.body, graphNode.info, names)
	}
	return graph
}

// calleesIn returns the nodes that body refers to, by what the checker resolved
// each identifier to: a local shadowing a node's name is not an edge, nor is a
// field of the same name.
func calleesIn(body *ast.BlockStmt, info *types.Info, names map[*types.Func]string) map[string]bool {
	out := map[string]bool{}
	for n := range ast.Preorder(body) {
		id, isIdent := n.(*ast.Ident)
		if !isIdent {
			continue
		}
		fn, isFunc := info.Uses[id].(*types.Func)
		if !isFunc {
			continue
		}
		if name, held := names[fn.Origin()]; held {
			out[name] = true
		}
	}
	return out
}

// literalRecursion returns, in source order, each variable body binds a
// function literal to that the literal reaches again through the variables the
// bound literals use. Such a cycle closes on no declaration; one closed through
// a declaration is the graph's, since a literal's body belongs to what holds
// it. A literal held in a field is not followed (#2008).
func literalRecursion(body *ast.BlockStmt, info *types.Info) []string {
	var order []*types.Var
	uses := map[*types.Var]map[*types.Var]bool{}
	for v, lit := range boundLiterals(body, info) {
		if uses[v] == nil {
			order = append(order, v)
			uses[v] = map[*types.Var]bool{}
		}
		for n := range ast.Preorder(lit.Body) {
			if id, isIdent := n.(*ast.Ident); isIdent {
				if w, isVar := info.Uses[id].(*types.Var); isVar {
					uses[v][w] = true
				}
			}
		}
	}

	var out []string
	for _, v := range order {
		if reachesItself(uses, v) {
			out = append(out, v.Name())
		}
	}
	return out
}

// reachesItself reports whether v is among the variables it reaches in uses.
// Each variable is expanded once, so the walk ends on a cycle.
func reachesItself(uses map[*types.Var]map[*types.Var]bool, v *types.Var) bool {
	seen := map[*types.Var]bool{}
	next := slices.Collect(maps.Keys(uses[v]))
	for len(next) > 0 {
		w := next[len(next)-1]
		next = next[:len(next)-1]
		if w == v {
			return true
		}
		if !seen[w] {
			seen[w] = true
			next = slices.AppendSeq(next, maps.Keys(uses[w]))
		}
	}
	return false
}

// boundLiterals yields, in source order, each function literal body assigns or
// declares to a variable, with that variable.
func boundLiterals(body *ast.BlockStmt, info *types.Info) iter.Seq2[*types.Var, *ast.FuncLit] {
	return func(yield func(*types.Var, *ast.FuncLit) bool) {
		for n := range ast.Preorder(body) {
			names, values := binding(n)
			if len(names) != len(values) {
				continue
			}
			for i, value := range values {
				lit, isLit := value.(*ast.FuncLit)
				v, isVar := info.ObjectOf(names[i]).(*types.Var)
				if isLit && isVar && !yield(v, lit) {
					return
				}
			}
		}
	}
}

// binding returns the names n binds and the values it binds them to: an
// assignment's or a var declaration's. A left side that is no bare name, such
// as a field, is nil.
func binding(n ast.Node) ([]*ast.Ident, []ast.Expr) {
	switch s := n.(type) {
	case *ast.AssignStmt:
		names := make([]*ast.Ident, len(s.Lhs))
		for i, e := range s.Lhs {
			names[i], _ = e.(*ast.Ident)
		}
		return names, s.Rhs
	case *ast.ValueSpec:
		return s.Names, s.Values
	default:
		return nil, nil
	}
}

// funcDecls returns the functions in files that have a body.
func funcDecls(files []*ast.File) []*ast.FuncDecl {
	var out []*ast.FuncDecl
	for _, f := range files {
		for _, d := range f.Decls {
			fd, isFunc := d.(*ast.FuncDecl)
			if !isFunc || fd.Body == nil {
				continue
			}
			out = append(out, fd)
		}
	}
	return out
}

// nodeName keys a function "name", or "Recv.name" for a method, so a method and
// a free function of one name stay distinguishable. The receiver is keyed by the
// type it declares, through any pointer or alias it was spelled with.
func nodeName(fn *types.Func) string {
	recv := fn.Signature().Recv()
	if recv == nil {
		return fn.Name()
	}
	typ := types.Unalias(recv.Type())
	if ptr, isPtr := typ.(*types.Pointer); isPtr {
		typ = types.Unalias(ptr.Elem())
	}
	if named, isNamed := typ.(*types.Named); isNamed {
		return named.Obj().Name() + "." + fn.Name()
	}
	return fn.Name()
}

// syntheticCallGraph type-checks src, which imports nothing, and returns its
// call graph.
func syntheticCallGraph(t *testing.T, src string) map[string]map[string]bool {
	t.Helper()
	return callGraphOf(t, []typedPkg{syntheticTypedPackage(t, src)})
}

// syntheticTypedPackage type-checks src, which imports nothing.
func syntheticTypedPackage(t *testing.T, src string) typedPkg {
	t.Helper()
	fset := token.NewFileSet()
	f := parseSyntheticFile(t, fset, "synthetic.go", src, 0)
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	typeCheckSyntheticPackage(t, fset, "p", []*ast.File{f}, info, nil, nil)
	return typedPkg{files: []*ast.File{f}, info: info}
}

// TestLiteralRecursion_FindsACycleThroughBoundVariables plants the recursions
// callGraphOf refuses because no node of its graph can close them, and the
// shapes that are the graph's own or no recursion at all (#2008).
func TestLiteralRecursion_FindsACycleThroughBoundVariables(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{"a literal calling its own variable", `package p
func a() { var rec func(); rec = func() { rec() }; rec() }`, []string{"rec"}},
		{"two literals calling each other", `package p
func a() { var ping, pong func(); ping = func() { pong() }; pong = func() { ping() }; ping() }`,
			[]string{"ping", "pong"}},
		{"a declared literal calling one assigned later", `package p
func a() { var pong func(); var ping = func() { pong() }; pong = func() { ping() }; ping() }`,
			[]string{"ping", "pong"}},
		{"a literal reaching itself through one it holds", `package p
func a() { var out func(); out = func() { in := func() { out() }; in() }; out() }`,
			[]string{"out", "in"}},
		{"a literal calling the declaration holding it is the graph's", `package p
func a() { f := func() { a() }; f() }`, nil},
		{"a literal calling an earlier value of its variable", `package p
func a() { f := func() {}; prev := f; f = func() { prev() }; f() }`, nil},
		{"a literal held in a field is not followed", `package p
func a() { var s struct{ f func() }; s.f = func() { s.f() }; s.f() }`, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			typedPkg := syntheticTypedPackage(t, tc.src)
			decls := funcDecls(typedPkg.files)
			require.Len(t, decls, 1)
			assert.Equal(t, tc.want, literalRecursion(decls[0].Body, typedPkg.info))
		})
	}
}

// TestLoweringCallGraph_FollowsWhatTheTypeCheckerResolves plants sources whose
// edges are decided by what the checker resolves a name to: the references a
// parser alone gets wrong, and the ones that must stay out of the graph.
func TestLoweringCallGraph_FollowsWhatTheTypeCheckerResolves(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want map[string]map[string]bool
	}{
		{"multi-result bind types the receiver", `package p
type T struct{}
func (T) hop() { m, _ := mk(); m.hop() }
func mk() (T, bool) { return T{}, true }`,
			map[string]map[string]bool{"T.hop": {"T.hop": true, "mk": true}, "mk": {}}},
		{"function value is an edge", `package p
func a() { f := b; f() }
func b() { a() }`,
			map[string]map[string]bool{"a": {"b": true}, "b": {"a": true}}},
		{"shadowing local is not an edge", `package p
func a() { b() }
func b() { a := 1; _ = a }`,
			map[string]map[string]bool{"a": {"b": true}, "b": {}}},
		{"method of an instantiated type resolves to its declaration", `package p
type L[T any] struct{}
func (L[T]) walk() { a() }
func a() { var l L[int]; l.walk() }`,
			map[string]map[string]bool{"L.walk": {"a": true}, "a": {"L.walk": true}}},
		{"method declared through an alias keys by its type", `package p
type T struct{}
type A = T
func (A) m() { f() }
func (*A) n() { f() }
func f() { T{}.m(); (&T{}).n() }`,
			map[string]map[string]bool{"T.m": {"f": true}, "T.n": {"f": true}, "f": {"T.m": true, "T.n": true}}},
		{"call through an interface records nothing", `package p
type I interface{ m() }
type T struct{}
func (T) m() { use(nil) }
func use(i I) { i.m() }`,
			map[string]map[string]bool{"T.m": {"use": true}, "use": {}}},
		{"a closure's body belongs to the function that holds it", `package p
func a() { func() { b() }() }
func b() {}`,
			map[string]map[string]bool{"a": {"b": true}, "b": {}}},
		{"a field named like a node is not an edge", `package p
type T struct{ b int }
func a(t T) int { return t.b }
func b() {}`,
			map[string]map[string]bool{"a": {}, "b": {}}},
		{"a composite literal's key is not an edge", `package p
type T struct{ b int }
func a() T { return T{b: 1} }
func b() {}`,
			map[string]map[string]bool{"a": {}, "b": {}}},
		{"a key and a value spelled the same are one edge", `package p
type T struct{ b func() }
func a() T { return T{b: b} }
func b() {}`,
			map[string]map[string]bool{"a": {"b": true}, "b": {}}},
		{"a method handed on as a value is an edge", `package p
type T struct{}
func (T) m() {}
func a(t T) { apply(t.m) }
func apply(f func()) { f() }`,
			map[string]map[string]bool{"T.m": {}, "a": {"T.m": true, "apply": true}, "apply": {}}},
		{"a promoted method resolves to the embedded type's declaration", `package p
type U struct{}
func (U) m() {}
type E struct{ U }
func a(e E) { e.m() }`,
			map[string]map[string]bool{"U.m": {}, "a": {"U.m": true}}},
		{"a method on a range variable resolves", `package p
type U struct{}
func (U) m() {}
func a(us []U) { for _, u := range us { u.m() } }`,
			map[string]map[string]bool{"U.m": {}, "a": {"U.m": true}}},
		{"a method on a type switch's binding resolves", `package p
type U struct{}
func (U) m() {}
func a(x any) { switch v := x.(type) { case U: v.m() } }`,
			map[string]map[string]bool{"U.m": {}, "a": {"U.m": true}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, syntheticCallGraph(t, tc.src))
		})
	}
}

// stronglyConnected returns the graph's strongly connected components through
// the shared Tarjan implementation in stronglyconnected. Every edge names a
// node of the graph, because calleesIn records no other, so only recursion
// within the packages read is described.
func stronglyConnected(graph map[string]map[string]bool) [][]string {
	names := slices.Sorted(maps.Keys(graph))
	index := make(map[string]int, len(names))
	for i, name := range names {
		index[name] = i
	}
	adjacency := make([][]int, len(names))
	for i, name := range names {
		for _, target := range slices.Sorted(maps.Keys(graph[name])) {
			if j, ok := index[target]; ok {
				adjacency[i] = append(adjacency[i], j)
			}
		}
	}
	raw := stronglyconnected.Components(adjacency)
	comps := make([][]string, len(raw))
	for i, members := range raw {
		comp := make([]string, len(members))
		for j, member := range members {
			comp[j] = names[member]
		}
		comps[i] = comp
	}
	return comps
}

// TestLoweringCallGraph_RecordsAHandoffAsAnEdge holds the graph to the fix for
// GitHub #210. Reading call position alone misses the edge from each of these
// two functions to one it decides by and hands on by name.
//
// It asserts the edges rather than the cycles because none of them closes one
// today: a dependency the graph cannot see is unheld whether or not it currently
// changes an answer, and that was the whole finding.
func TestLoweringCallGraph_RecordsAHandoffAsAnEdge(t *testing.T) {
	t.Parallel()
	graph := loweringCallGraphs(t)["compilers/openapi/internal/schema"]

	handoffs := map[string]string{
		"enumNullAnswer":   "isNullValue",
		"setsDeclareShape": "branchDeclaresShape",
	}
	for from, to := range handoffs {
		require.Contains(t, graph, from, "the graph no longer holds %q", from)
		assert.True(t, graph[from][to],
			"%q hands %q on as a value, which is an edge; the graph records only calls again", from, to)
	}
}

// TestLoweringCallGraph_RecordsAMethodEdge holds the graph to the fix for
// GitHub #224 on the tree rather than on a planted source. The null answer's
// walk calls its own methods through its receiver, and a graph built from free
// functions alone described every one of those edges as absent. None closes a
// cycle: an edge the graph cannot see is unheld whether or not it currently
// changes an answer.
func TestLoweringCallGraph_RecordsAMethodEdge(t *testing.T) {
	t.Parallel()
	graph := loweringCallGraphs(t)["compilers/openapi/internal/schema"]

	edges := [][2]string{
		{"admissionWalk.settle", "admissionWalk.readOne"},
		{"admissionWalk.settle", "admissionWalk.narrowCycleKinds"},
		{"admissionWalk.narrowCycleKinds", "admissionWalk.readOne"},
		{"admissionWalk.settle", "admissionWalk.conditionalRead"},
	}
	for _, e := range edges {
		// Membership is read with a comma-ok rather than require.Contains, which
		// would print every node in the graph and its edges before the message.
		_, held := graph[e[0]]
		require.True(t, held, "the graph no longer holds %q", e[0])
		assert.True(t, graph[e[0]][e[1]],
			"%q reaches %q through its receiver; the graph records only free functions again", e[0], e[1])
	}
}

// TestLoweringCallGraph_ResolvesAMethodOnAValue holds the graph to the fix for
// GitHub #323 on the tree. Each edge names a method and so decides which
// lowering runs; a graph resolving only the declaring method's own receiver
// described every one as absent. The bases cover the shapes these packages
// write: a constructor's local, a pointer parameter, a composite literal; the
// multi-result bind they no longer write is planted beside them.
//
// Not every selector reaches a node: soleAnchorSite reads its sites through
// c.DynamicAnchorSites, a method of a type lowering declares, and no package
// this pin reads holds a node for it. It adds no edge.
func TestLoweringCallGraph_ResolvesAMethodOnAValue(t *testing.T) {
	t.Parallel()
	graphs := loweringCallGraphs(t)

	edges := [][3]string{
		{"compilers/openapi/internal/schema", "settleNullCycle", "nullCycle.fixpoint"},     // cycle := newNullCycle(c, members)
		{"compilers/openapi/internal/operation", "LowerService", "serviceGroups.finalize"}, // groups := newServiceGroups()
		{"compilers/openapi/internal/operation", "lowerPathItem", "serviceGroups.place"},   // a *serviceGroups parameter
		{"compilers/openapi/internal/operation", "lowerWebhooks", "serviceGroups.group"},   // the same, in the other caller
		{"compilers/openapi", "optionsFrom", "Options.withDefaults"},                       // Options{}.withDefaults()
	}
	for _, e := range edges {
		graph := graphs[e[0]]
		_, held := graph[e[1]]
		require.True(t, held, "the graph of %s no longer holds %q", e[0], e[1])
		assert.True(t, graph[e[1]][e[2]],
			"%q names %q, which decides which lowering runs; the selector is unresolved again", e[1], e[2])
	}
}

// TestLoweringCallGraph_ReadsEveryPackageThatLowers derives the set of packages
// the pin has to read, instead of trusting the list beside it.
//
// A lowering is a function over the immutable context (micro-compiler-design
// §4), so a package declaring one holds lowerings by definition. A package added
// without being listed is a directory the pin silently stops reading: its
// recursions never appear, the pinned sets still match, and nothing says so.
// That is the same class of unheld invariant as the value edges this file was
// changed for — one level up, in the input rather than the graph.
func TestLoweringCallGraph_ReadsEveryPackageThatLowers(t *testing.T) {
	t.Parallel()
	derived := packagesTaking(t, "schemactx.Context", "servicectx.Context")
	require.NotEmpty(t, derived, "no package declares a lowering; the walk or the context type moved")
	listed := slices.Sorted(slices.Values(loweringPackages))

	assert.Equal(t, derived, listed,
		"the packages this pin reads must be the packages that lower; a listed one that no longer "+
			"lowers is dead, and an unlisted one is a recursion the pin cannot see")
}

// TestWholeDocumentReaders_DoNotRecurse holds the packages that read the
// finished document, and take it rather than the context, to what the pin
// above holds the lowerings: no recursion it does not name, and it names none
// of theirs. Each package is graphed alone, so a name two of them declare, as
// each policy's Enabled is, stays apart; that loses no cycle, since Go refuses
// the import that would let a callee's package call back. The packages are
// derived, as the lowerings' are, by the type they take.
func TestWholeDocumentReaders_DoNotRecurse(t *testing.T) {
	t.Parallel()
	var readers []string
	for _, dir := range packagesTaking(t, "*irindex.Index") {
		if !slices.Contains(loweringPackages, dir) {
			readers = append(readers, dir)
		}
	}
	require.Contains(t, readers, "compilers/openapi/internal/pagination",
		"the derivation misses a known reader; the walk or the document type moved")

	for _, pkg := range typedPackages(t, readers) {
		assert.Empty(t, cyclesOf(callGraphOf(t, []typedPkg{pkg})),
			"%s recurses; recursion needs an explicit depth bound, and a pin as the lowerings' have", pkg.path)
	}
}

// packagesTaking returns, sorted and repo-relative, the directories under
// compilers whose production files declare a function with a parameter
// spelled as one of typs, such as "schemactx.Context".
func packagesTaking(t *testing.T, typs ...string) []string {
	t.Helper()
	root := irtest.RepoRoot(t)
	found := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(root, "compilers"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isProductionGoFile(d.Name()) {
			return err
		}
		f, parseErr := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if parseErr != nil {
			return parseErr
		}
		if !declaresParam(f, typs) {
			return nil
		}
		rel, relErr := filepath.Rel(root, filepath.Dir(p))
		if relErr != nil {
			return relErr
		}
		found[filepath.ToSlash(rel)] = true
		return nil
	})
	require.NoError(t, err)
	return slices.Sorted(maps.Keys(found))
}

// declaresParam reports whether f declares a function with a parameter
// spelled as one of typs: "schemactx.Context" and "servicectx.Context" are the schema
// and the service lowerings' contexts taken by value, which is what every
// lowering in this compiler is.
func declaresParam(f *ast.File, typs []string) bool {
	for _, d := range f.Decls {
		fn, isFunc := d.(*ast.FuncDecl)
		if !isFunc || fn.Type.Params == nil {
			continue
		}
		for _, p := range fn.Type.Params.List {
			if slices.Contains(typs, types.ExprString(p.Type)) {
				return true
			}
		}
	}
	return false
}
