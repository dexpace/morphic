// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/ssa"
)

// namingTree is the package, below the module, whose production code asks what
// a character is of the CaseTables it is given, never of the Go release building
// Morphic (docs/emitters/refine/naming.md); the packages beneath it ask alike.
const namingTree = "emitters/ident"

// Why each route's answers rename no symbol a generation shipped.
const (
	wordGrammarRoute = "the IR's word grammar: TestIRVersion_PinsTheNames pins its answers beside the Unicode " +
		"version of the release it runs on, so a release moving a word moves IRVersion"
	pathFoldRoute = "the path fold: TestFold_EveryCharacterEqualsItsGolden holds every fold committed, so a " +
		"release adds only the folds of characters it newly assigns"
	messageRoute = "message, from which no identifier is read"
)

// releaseTableRoutes names each function through which emitters/ident's
// production code may reach the Unicode data of the Go release building it,
// with why what it returns renames nothing. The sweep reads into none of them,
// and an entry it never reaches fails.
var releaseTableRoutes = map[string]string{
	"ir.CanonicalWords":                  wordGrammarRoute,
	"ir.HasCanonicalWords":               wordGrammarRoute,
	"ir.IsWordRune":                      wordGrammarRoute,
	"ir.SourceWords":                     wordGrammarRoute,
	"pathfold.Fold":                      pathFoldRoute,
	"fmt.Errorf":                         "an error's " + messageRoute,
	"emitters/ident.CollisionDiagnostic": "a warning's " + messageRoute,
	"crypto/sha256.Sum256":               "the SHA-256 of bytes, whose interface calls reach a hash, which reads no character",
}

// TestReleaseTables_NamingReachesThemThroughARouteAlone holds every function
// emitters/ident's production packages declare, and each one's initializer, to
// reaching the Go release's Unicode data through a releaseTableRoutes entry
// alone, so a toolchain upgrade renames no symbol. It derives what each
// function reaches, where a list of the standard library's readers kept by hand
// left some out.
func TestReleaseTables_NamingReachesThemThroughARouteAlone(t *testing.T) {
	t.Parallel()
	programValue := moduleProgram(t)
	roots := treeFunctions(programValue, namingTree)
	require.NotEmpty(t, roots, "%s declares no function, so this proves nothing", namingTree)
	for _, problem := range releaseTableReads(programValue.ssa, roots, releaseTableRoutes) {
		t.Error(problem)
	}
}

// treeFunctions returns the functions the packages at and beneath tree declare,
// with each package's initializer, which holds its variables' initial values.
func treeFunctions(programValue program, tree string) []*ssa.Function {
	inTree := func(pkg string) bool { return pkg == tree || strings.HasPrefix(pkg, tree+"/") }
	var functions []*ssa.Function
	for _, declared := range programValue.funcs {
		if inTree(declared.pkg) {
			functions = append(functions, declared.fn)
		}
	}
	initializers := map[string]*ssa.Function{}
	for pkg, rel := range programValue.own {
		if inTree(rel) {
			initializers[rel] = pkg.Func("init")
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(initializers)) {
		functions = append(functions, initializers[rel])
	}
	return functions
}

// packageInitializer is how SSA marks the function that gives a package's
// variables their initial values.
const packageInitializer = "package initializer"

// tableSweep is the state of one sweep: the function each reached one was
// first reached from, those still to read, the routes reached, and what it found.
type tableSweep struct {
	prog      *ssa.Program
	routes    map[string]string
	reachedBy map[*ssa.Function]*ssa.Function
	queue     []*ssa.Function
	routed    map[string]bool
	problems  []string
}

// releaseTableReads returns what a sweep from roots finds: each variable of the
// release's Unicode data read, and the calls to it; each interface call, whose
// callee it cannot know; and each route it never reaches. It reads into no
// route. It follows each static call, each function the code it reads names,
// and the initializer of each variable's own package, which may derive it from
// the data. It follows no value, a function among them, that code it never
// reads stores: an initializer of a package whose variables it never reads, or
// a function the swept code never calls.
func releaseTableReads(prog *ssa.Program, roots []*ssa.Function, routes map[string]string) []string {
	sweep := tableSweep{prog: prog, routes: routes, reachedBy: map[*ssa.Function]*ssa.Function{},
		routed: map[string]bool{}}
	for _, root := range roots {
		sweep.reach(root, nil)
	}
	for len(sweep.queue) > 0 {
		function := sweep.queue[0]
		sweep.queue = sweep.queue[1:]
		sweep.read(function)
	}
	for _, route := range slices.Sorted(maps.Keys(routes)) {
		if !sweep.routed[route] {
			sweep.problems = append(sweep.problems, unreachedRoute(route))
		}
	}
	slices.Sort(sweep.problems)
	return slices.Compact(sweep.problems)
}

// reach queues function, first named by caller, nil for a root, unless it was
// reached before or a route names it. An initializer one calls is an import's,
// swept where a variable of its package is read, so it is not queued here.
func (sweep *tableSweep) reach(function, caller *ssa.Function) {
	if caller != nil && caller.Synthetic == packageInitializer && function.Synthetic == packageInitializer {
		return
	}
	sweep.enqueue(function, caller)
}

// enqueue queues function, first reached from caller, nil for a root, unless
// it was reached before or a route names it: an initializer as any other, as
// read does for each variable it reads, whatever reads it.
func (sweep *tableSweep) enqueue(function, caller *ssa.Function) {
	if _, reached := sweep.reachedBy[function]; reached {
		return
	}
	sweep.reachedBy[function] = caller
	if _, isRoute := sweep.routes[sweptName(function)]; isRoute {
		sweep.routed[sweptName(function)] = true
		return
	}
	sweep.queue = append(sweep.queue, function)
}

// read queues each function function's instructions name, and records each
// variable of Unicode data they read and each interface call they make.
func (sweep *tableSweep) read(function *ssa.Function) {
	for _, block := range function.Blocks {
		for _, instruction := range block.Instrs {
			if call, isCall := instruction.(ssa.CallInstruction); isCall && call.Common().IsInvoke() {
				sweep.problems = append(sweep.problems, interfaceCall(sweep.path(function), call.Common().Method.FullName()))
			}
			for _, operand := range instruction.Operands(nil) {
				switch value := (*operand).(type) {
				case *ssa.Function:
					sweep.reach(value, function)
				case *ssa.Global:
					sweep.enqueue(value.Pkg.Func("init"), function)
					if unicodeData(sweep.prog.Fset, value) && !initializes(function, value) {
						sweep.problems = append(sweep.problems, readsUnicodeData(sweep.path(function), globalName(value)))
					}
				}
			}
		}
	}
}

// initializes reports whether function is the initializer of global's
// package, which writes the variable rather than reading it.
func initializes(function *ssa.Function, global *ssa.Global) bool {
	return function.Synthetic == packageInitializer && function.Pkg == global.Pkg
}

// path returns the calls from a root to function, each by sweptName.
func (sweep *tableSweep) path(function *ssa.Function) string {
	var names []string
	for at := function; at != nil; at = sweep.reachedBy[at] {
		names = append(names, sweptName(at))
	}
	slices.Reverse(names)
	return strings.Join(names, " -> ")
}

// unicodeData reports whether global holds Unicode data as the Go release
// building Morphic, or a module it builds, ships it: a variable of unicode, of
// the file strconv copies its print tables into, of golang.org/x/text, or of
// golang.org/x/net/idna, the last two as a module or as the standard library
// vendors them.
func unicodeData(fset *token.FileSet, global *ssa.Global) bool {
	path := strings.TrimPrefix(global.Pkg.Pkg.Path(), "vendor/")
	switch path {
	case "unicode", "golang.org/x/text", "golang.org/x/net/idna":
		return true
	case "strconv":
		return filepath.Base(fset.Position(global.Pos()).Filename) == "isprint.go"
	default:
		return strings.HasPrefix(path, "golang.org/x/text/")
	}
}

// sweptName names function as releaseTableRoutes keys it: its package's path,
// below the module for one of its own, a dot and nodeName's key, an instance
// as its generic function; one with no declaration, such as a closure, by its
// SSA name.
func sweptName(function *ssa.Function) string {
	if function.Origin() != nil {
		function = function.Origin()
	}
	if declared, isDeclared := function.Object().(*types.Func); isDeclared {
		return strings.TrimPrefix(declared.Pkg().Path(), module+"/") + "." + nodeName(declared)
	}
	return strings.TrimPrefix(function.String(), module+"/")
}

// globalName names global by its package's path, below the module for one of
// its own, and its name.
func globalName(global *ssa.Global) string {
	return strings.TrimPrefix(global.Pkg.Pkg.Path(), module+"/") + "." + global.Name()
}

// readsUnicodeData, interfaceCall and unreachedRoute spell the problems
// releaseTableReads reports.
func readsUnicodeData(path, global string) string {
	return path + " reads " + global + ", Unicode data of the Go release building it: ask the case tables, " +
		"or name a route in releaseTableRoutes with why its answers rename nothing"
}

func interfaceCall(path, method string) string {
	return path + " calls " + method + ", whose callee the sweep cannot know: call a function, " +
		"or name the caller in releaseTableRoutes with why it reads no Unicode data"
}

func unreachedRoute(route string) string {
	return route + ": the sweep never reaches it, so its releaseTableRoutes entry goes"
}

// TestReleaseTables_ReportsEachWayToThem sweeps from functions of the program
// the module builds that reach Unicode data each way the sweep follows, and from
// some that reach none, so it is seen to report what it exists to and to pass
// what it should. A row's reads is a text one problem holds, or "" for none.
func TestReleaseTables_ReportsEachWayToThem(t *testing.T) {
	t.Parallel()
	prog := moduleProgram(t).ssa
	tests := []struct {
		name, function, reads string
		routes                map[string]string
	}{
		{"a call reaches unicode", "strings.ToUpper", " reads unicode.", nil},
		{"an iterator reaches unicode", "strings.FieldsSeq", " reads unicode.", nil},
		{"a function value handed on reaches unicode", "strings.Fields", " reads unicode.", nil},
		{"bytes reach unicode", "bytes.EqualFold", " reads unicode.", nil},
		{"regexp reaches unicode", "regexp.MustCompile", " reads unicode.", nil},
		{"go/token reaches unicode", "go/token.IsExported", " reads unicode.", nil},
		{"quoting reaches strconv's copy", "strconv.Quote", " reads strconv.isPrint", nil},
		{"graphic quoting reaches strconv's copy", "strconv.QuoteToGraphic", " reads strconv.isGraphic", nil},
		{"fmt's verbs reach strconv's copy", "fmt.Sprintf", " reads strconv.is", nil},
		{"x/text holds its own", "golang.org/x/text/unicode/norm.Form.String", " reads golang.org/x/text/", nil},
		{"the vendored idna holds its own", "vendor/golang.org/x/net/idna.ToASCII", " reads vendor/golang.org/x/net/idna.", nil},
		{"the word grammar reaches unicode", "github.com/dexpace/morphic/ir.CanonicalWords", " reads unicode.", nil},
		{"the path fold reaches unicode", "github.com/dexpace/morphic/pathfold.Fold", " reads unicode.", nil},
		{"an interface call is refused", "crypto/sha256.Sum256", " calls (hash.Hash).", nil},
		{"a route is not read into", "strings.ToUpper", "", map[string]string{"strings.ToUpper": "planted"}},
		{"a route named as a value is not read into", "strings.Fields", "", map[string]string{"unicode.IsSpace": "planted"}},
		{"a builder reads none", "strings.Builder.WriteString", "", nil},
		{"a function value never named reaches none", "strings.ContainsFunc", "", nil},
		{"parsing a number reads none", "strconv.ParseInt", "", nil},
		{"formatting a number reads none", "strconv.FormatInt", "", nil},
		{"hex reads none", "encoding/hex.EncodeToString", "", nil},
		{"decoding UTF-8 reads none", "unicode/utf8.DecodeRuneInString", "", nil},
		{"a character's name reads none", "github.com/dexpace/morphic/emitters/ident.characterName", "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := programFunction(t, prog, tc.function)
			problems := releaseTableReads(prog, []*ssa.Function{root}, tc.routes)
			if tc.reads == "" {
				assert.Empty(t, problems)
				return
			}
			assert.True(t, slices.ContainsFunc(problems, func(problem string) bool {
				return strings.Contains(problem, tc.reads)
			}), "no problem holds %q: %q", tc.reads, problems)
		})
	}
}

// TestReleaseTables_RefusesARouteItNeverReaches holds a route no swept function
// reaches to a problem, so an entry cannot outlive its reason.
func TestReleaseTables_RefusesARouteItNeverReaches(t *testing.T) {
	t.Parallel()
	prog := moduleProgram(t).ssa
	root := programFunction(t, prog, "strconv.Itoa")
	problems := releaseTableReads(prog, []*ssa.Function{root}, map[string]string{"strings.ToUpper": "planted"})
	assert.Equal(t, []string{unreachedRoute("strings.ToUpper")}, problems)
}

// programFunction returns the function of prog name gives: a package's path, a
// dot, and a function's name or a type's and its method's.
func programFunction(t *testing.T, prog *ssa.Program, name string) *ssa.Function {
	t.Helper()
	slash := max(strings.LastIndex(name, "/"), 0)
	dot := slash + strings.Index(name[slash:], ".")
	pkg := prog.ImportedPackage(name[:dot])
	require.NotNil(t, pkg, "the program holds no package %s", name[:dot])
	declaredName, method, isMethod := strings.Cut(name[dot+1:], ".")
	if !isMethod {
		function := pkg.Func(declaredName)
		require.NotNil(t, function, "%s declares no function %s", name[:dot], declaredName)
		return function
	}
	named := pkg.Pkg.Scope().Lookup(declaredName)
	require.NotNil(t, named, "%s declares no type %s", name[:dot], declaredName)
	selection := prog.MethodSets.MethodSet(types.NewPointer(named.Type())).Lookup(pkg.Pkg, method)
	require.NotNil(t, selection, "%s has no method %s", declaredName, method)
	return prog.MethodValue(selection)
}

// TestReleaseTables_FollowsTheWritesOfAVariableItStates plants a row for each
// way a package-level variable is given its value, and each form the value
// takes, the data, a function, a closure or a variable's address: the sweep
// follows a write by code it reads, its own package's initializer and another
// package's whose variable it reads among them, and, the limit
// releaseTableReads states, no write by code it never reads. Two more rows
// hold an initializer writing the data, reading none, and one variable read
// twice, reported once.
func TestReleaseTables_FollowsTheWritesOfAVariableItStates(t *testing.T) {
	t.Parallel()
	const data = `package unicode
var Table = []int{1}`
	const derived = `package derived
import "unicode"
var Upper = unicode.Table[0] + 1`
	const registry = `package reg
var Table []int`
	const writer = `package writer
import ("reg"; "unicode")
var Marker int
func init() { reg.Table = unicode.Table }`
	const function = `package unicode
var Table = []int{1}
func IsUpper(character int) bool { return Table[0] == character }`
	tests := []struct {
		name    string
		sources []string
		want    []string
	}{
		{"its initializer derives it, read by a function", []string{data, `package planted
import "unicode"
var derived = unicode.Table[0] + 1
func read() int { return derived }`},
			[]string{readsUnicodeData("planted.read -> planted.init", "unicode.Table")}},
		{"its initializer derives it through a call", []string{data, `package planted
import "unicode"
var derived = build()
func build() int { return unicode.Table[0] }
func read() int { return derived }`},
			[]string{readsUnicodeData("planted.read -> planted.init -> planted.build", "unicode.Table")}},
		{"its package's func init sets it", []string{data, `package planted
import "unicode"
var derived int
func init() { derived = unicode.Table[0] }
func read() int { return derived }`},
			[]string{readsUnicodeData("planted.read -> planted.init -> planted.init", "unicode.Table")}},
		{"another package derives it, read by an initializer", []string{data, derived, `package planted
import "derived"
var copied = derived.Upper`},
			[]string{readsUnicodeData("planted.init -> derived.init", "unicode.Table")}},
		{"a function the swept code calls sets it", []string{data, `package planted
import "unicode"
var derived int
func set() { derived = unicode.Table[0] }
func read() int { set(); return derived }`},
			[]string{readsUnicodeData("planted.read -> planted.set", "unicode.Table")}},
		{"another package's initializer sets it, followed where a variable of its package is read", []string{
			data, registry, writer, `package planted
import ("reg"; "writer")
func read() int { return reg.Table[0] + writer.Marker }`},
			[]string{readsUnicodeData("planted.read -> writer.init -> writer.init", "unicode.Table")}},
		{"another package's initializer sets it, not followed where none of its package is read", []string{
			data, registry, writer, `package planted
import ("reg"; _ "writer")
func read() int { return reg.Table[0] }`}, nil},
		{"its initializer stores a function", []string{function, `package planted
import "unicode"
var check = unicode.IsUpper
func read() bool { return check(1) }`},
			[]string{readsUnicodeData("planted.read -> planted.init -> unicode.IsUpper", "unicode.Table")}},
		{"its initializer stores a closure", []string{data, `package planted
import "unicode"
var check = makeCheck()
func makeCheck() func() int { offset := 0; return func() int { return unicode.Table[offset] } }
func read() int { return check() }`},
			[]string{readsUnicodeData("planted.read -> planted.init -> planted.makeCheck -> planted.makeCheck$1", "unicode.Table")}},
		{"its initializer stores a closure an instance of a generic function makes", []string{data, `package planted
import "unicode"
var check = get[int]()
func get[E any]() func() int { return func() int { return unicode.Table[0] } }
func read() int { return check() }`},
			[]string{readsUnicodeData("planted.read -> planted.init -> planted.get -> planted.get$1", "unicode.Table")}},
		{"its initializer stores the data's address", []string{data, `package planted
import "unicode"
var table = &unicode.Table
func read() int { return (*table)[0] }`},
			[]string{readsUnicodeData("planted.read -> planted.init", "unicode.Table")}},
		{"a function the swept code never calls sets it, not followed", []string{data, `package planted
import "unicode"
var derived int
func set() { derived = unicode.Table[0] }
func read() int { return derived }`}, nil},
		{"the data's own initializer writes it", []string{`package unicode
var Table = []int{1}
func read() int { return Table[0] }`},
			[]string{readsUnicodeData("unicode.read", "unicode.Table")}},
		{"a variable read twice by one function is reported once", []string{`package unicode
var Table = []int{1}
func read() int { return Table[0] + Table[0] }`},
			[]string{readsUnicodeData("unicode.read", "unicode.Table")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			last := syntheticTablePackages(t, tc.sources...)
			root := last.Func("read")
			if root == nil {
				root = last.Func("init")
			}
			assert.Equal(t, tc.want, releaseTableReads(last.Prog, []*ssa.Function{root}, nil))
		})
	}
}

// syntheticTablePackages builds sources as one program, each a package at the
// path its clause names, importing only those before it, every function with
// its body, and returns the last.
func syntheticTablePackages(t *testing.T, sources ...string) *ssa.Package {
	t.Helper()
	require.NotEmpty(t, sources, "a plant needs a package")
	fset := token.NewFileSet()
	prog := ssa.NewProgram(fset, ssa.InstantiateGenerics)
	checked := map[string]*types.Package{}
	var last *ssa.Package
	for i, source := range sources {
		file, err := parser.ParseFile(fset, fmt.Sprintf("planted%d.go", i), source, 0)
		require.NoError(t, err)
		info := newInfo()
		config := &types.Config{Importer: importerFunc(func(path string) (*types.Package, error) {
			if pkg, found := checked[path]; found {
				return pkg, nil
			}
			return nil, fmt.Errorf("the plant imports %s, which no source before it declares", path)
		})}
		pkg, err := config.Check(file.Name.Name, fset, []*ast.File{file}, info)
		require.NoError(t, err)
		checked[pkg.Path()] = pkg
		last = prog.CreatePackage(pkg, []*ast.File{file}, info, true /* importable */)
	}
	prog.Build()
	return last
}

// TestTreeFunctions_TakesEachPackageBeneathAndItsInitializer holds treeFunctions
// to the packages at and beneath a tree, each with its initializer, and to no
// package whose path only begins with the tree's: what emitters/ident, with
// no package beneath it and an initializer reading no table, cannot show.
func TestTreeFunctions_TakesEachPackageBeneathAndItsInitializer(t *testing.T) {
	t.Parallel()
	programValue := moduleProgram(t)
	functions := treeFunctions(programValue, "compilers/openapi")
	names := make([]string, 0, len(functions))
	for _, function := range functions {
		names = append(names, sweptName(function))
	}
	assert.Contains(t, names, "compilers/openapi.init")
	assert.Contains(t, names, "compilers/openapi/internal/load.init")
	assert.True(t, slices.ContainsFunc(names, func(name string) bool {
		return strings.HasPrefix(name, "compilers/openapi/internal/load.") && !strings.HasSuffix(name, ".init")
	}), "no function of compilers/openapi/internal/load is taken")
	assert.False(t, slices.ContainsFunc(names, func(name string) bool {
		return !strings.HasPrefix(name, "compilers/openapi.") && !strings.HasPrefix(name, "compilers/openapi/")
	}), "a function outside the tree is taken: %q", names)
	assert.Empty(t, treeFunctions(programValue, "compilers/open"))
}
