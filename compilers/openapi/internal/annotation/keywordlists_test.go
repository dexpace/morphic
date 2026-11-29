// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/internal/decls"
)

// TestKeywordLists_AreNotExported holds the annotation package to handing out
// no list of strings it holds (GitHub #1316): no exported package-level
// variable of a slice, array or map of strings, or a pointer to one, and no
// exported function or method returning such a slice, map or pointer that is
// not a copy. A result is a copy unless a return gives it a package-level
// variable's storage (sharedReader.storage); an array result always is. A list
// a package exports is one value every importer shares, so a caller that sorts
// or appends to it changes what every other reader sees.
func TestKeywordLists_AreNotExported(t *testing.T) {
	t.Parallel()
	loadedPackage, err := decls.Load("github.com/dexpace/morphic/compilers/openapi/internal/annotation")
	require.NoError(t, err)
	assert.Empty(t, sharedLists(loadedPackage), "a package exposes its list through a predicate or a copy")
}

// plantedLists is a package that hands out a list of strings it holds in each
// way sharedLists reads one, each declaration saying whether it is found,
// beside copies it may hand out instead.
const plantedLists = `package planted

import "lib"

var (
	list    = [...]string{"a", "b"}
	table   = map[string][]string{"a": {"b"}}
	held    = struct{ list []string }{list: []string{"a"}}
	pointer = &table
)

// Keywords is a named list type.
type Keywords []string

// The exported variables of a list type: each is found.
var (
	SliceList     = []string{"a"}
	ArrayList     = [...]string{"a"}
	KeywordSet    = map[string]bool{"a": true}
	PointerToList = &list
)

// Count is exported but no list, so it is not found.
var Count = len(list)

// Sliced hands out list's storage: found.
func Sliced() []string { return list[:] }

// ThroughLocal hands it out through a local variable: found.
func ThroughLocal() []string {
	held := list[:]
	return held
}

// Appended appends into list's storage, which has room: found.
func Appended() []string { return append(list[:0], "c") }

// Indexed hands out a list table holds: found.
func Indexed() []string { return table["a"] }

// Named hands out list's storage through a named result: found.
func Named() (out []string) {
	out = list[:]
	return
}

// Table hands out table itself: found.
func Table() map[string][]string { return table }

// Field hands out a list a variable's field holds: found.
func Field() []string { return held.list }

// Converted hands out list's storage as another type: found.
func Converted() Keywords { return Keywords(list[:]) }

// Address hands out list's address: found.
func Address() *[2]string { return &list }

// Dereferenced hands out what pointer points at: found.
func Dereferenced() map[string][]string { return *pointer }

// Imported hands out a list another package holds: found.
func Imported() []string { return lib.Shared }

// Ranged hands out a list table holds through a range: found.
func Ranged() []string {
	for _, each := range table {
		return each
	}
	return nil
}

// Looked hands out a list table holds through a comma-ok lookup: found.
func Looked() []string {
	each, _ := table["a"]
	return each
}

// Taken hands out the second of pair's results through a local: found.
func Taken() []string {
	_, each := pair()
	return each
}

// Holder holds a method that hands out list's storage.
type Holder struct{}

// Method hands out list's storage: found.
func (Holder) Method() []string { return list[:] }

// Cloned hands out a copy appended onto nil: not found.
func Cloned() []string { return append([]string(nil), list[:]...) }

// Array hands out list by value, which a return copies: not found.
func Array() [2]string { return list }

// Built hands out a list it built: not found.
func Built() []string {
	held := make([]string, 0, 1)
	return append(held, list[0])
}

// Nothing hands out nil: not found.
func Nothing() []string { return nil }

// Inner holds a closure that hands out list's storage, which Inner does not
// return: not found.
func Inner() []string {
	inner := func() []string { return list[:] }
	_ = inner
	return []string{"a"}
}

// Cycle hands out a list it built through two locals assigned each other:
// not found, and read once each.
func Cycle() []string {
	first := []string{"a"}
	second := first
	first = second
	return first
}

// unexported hands out list's storage to its own package alone: not found.
func unexported() []string { return list[:] }

// ThroughCall hands out what unexported does: found.
func ThroughCall() []string { return unexported() }

// Several hands out list's storage as the second of its results: found.
func Several() (int, []string) { return pair() }

// pair is Several's results.
func pair() (int, []string) { return 0, list[:] }
`

// libraryImporter imports library, the one package plantedLists imports.
type libraryImporter struct{ library *types.Package }

// Import returns library for its path, and fails for any other.
func (i libraryImporter) Import(path string) (*types.Package, error) {
	if path != i.library.Path() {
		return nil, fmt.Errorf("the planted package imports %s alone, not %s", i.library.Path(), path)
	}
	return i.library, nil
}

// TestSharedLists_FindsEachPlant holds sharedLists to plantedLists: each way
// it hands out a list it holds is found, and no copy is.
func TestSharedLists_FindsEachPlant(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	libraryFile, err := parser.ParseFile(fset, "lib.go", "package lib\n\nvar Shared = []string{\"a\"}\n", 0)
	require.NoError(t, err)
	library, err := (&types.Config{}).Check("lib", fset, []*ast.File{libraryFile}, nil)
	require.NoError(t, err)
	file, err := parser.ParseFile(fset, "planted.go", plantedLists, parser.ParseComments)
	require.NoError(t, err)
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
		Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	planted, err := (&types.Config{Importer: libraryImporter{library}}).Check("planted", fset, []*ast.File{file}, info)
	require.NoError(t, err)
	loadedPackage := &decls.Package{Types: planted, Info: info, Syntax: []*ast.File{file}, Fset: fset}
	assert.Equal(t, []string{
		"func Address", "func Appended", "func Converted", "func Dereferenced", "func Field", "func Holder.Method",
		"func Imported", "func Indexed", "func Looked", "func Named", "func Ranged", "func Several", "func Sliced",
		"func Table", "func Taken", "func ThroughCall", "func ThroughLocal",
		"var ArrayList", "var KeywordSet", "var PointerToList", "var SliceList",
	}, sharedLists(loadedPackage))
}

// sharedLists returns, sorted, what loadedPackage exports that hands out a
// list of strings it holds: each package-level variable of a list type
// (listType), and each function or method returning a list it does not copy
// (sharedReader.result). An array result is a copy, since a return copies an
// array.
func sharedLists(loadedPackage *decls.Package) []string {
	var found []string
	for variable := range loadedPackage.Objects[*types.Var]() {
		if variable.Exported() && listType(variable.Type()) {
			found = append(found, "var "+variable.Name())
		}
	}
	declarations := map[*types.Func]*ast.FuncDecl{}
	assigned := map[*types.Var][]assignment{}
	for _, file := range loadedPackage.Syntax {
		for _, declaration := range file.Decls {
			if function, ok := declaration.(*ast.FuncDecl); ok && function.Body != nil {
				if object, ok := loadedPackage.Info.Defs[function.Name].(*types.Func); ok {
					declarations[object] = function
				}
				recordAssignments(loadedPackage.Info, function.Body, assigned)
			}
		}
	}
	for function := range declarations {
		if !function.Exported() {
			continue
		}
		results := function.Signature().Results()
		for i := range results.Len() {
			_, array := results.At(i).Type().Underlying().(*types.Array)
			reader := sharedReader{info: loadedPackage.Info, declarations: declarations, assigned: assigned,
				locals: map[*types.Var]bool{}, results: map[resultOf]bool{}}
			if !array && listType(results.At(i).Type()) && reader.result(function, i) {
				found = append(found, "func "+qualifiedName(function))
				break
			}
		}
	}
	slices.Sort(found)
	return found
}

// listType reports whether a value of type listOf hands out the storage of a
// list of strings: a slice or array of them, a map with them as its keys or
// elements, or a pointer to one.
func listType(listOf types.Type) bool {
	if pointer, ok := listOf.Underlying().(*types.Pointer); ok {
		listOf = pointer.Elem()
	}
	switch list := listOf.Underlying().(type) {
	case *types.Slice:
		return stringType(list.Elem())
	case *types.Array:
		return stringType(list.Elem())
	case *types.Map:
		return stringType(list.Key()) || stringType(list.Elem())
	default:
		return false
	}
}

// stringType reports whether value is a string type, named or not.
func stringType(value types.Type) bool {
	basic, ok := value.Underlying().(*types.Basic)
	return ok && basic.Info()&types.IsString != 0
}

// qualifiedName is function's name, its receiver's type name before it for a
// method.
func qualifiedName(function *types.Func) string {
	receiver := function.Signature().Recv()
	if receiver == nil {
		return function.Name()
	}
	receiverType := receiver.Type()
	if pointer, ok := receiverType.(*types.Pointer); ok {
		receiverType = pointer.Elem()
	}
	if named, ok := types.Unalias(receiverType).(*types.Named); ok {
		return named.Obj().Name() + "." + function.Name()
	}
	return function.Name()
}

// assignment is one value a local variable is assigned: value, or where value
// is a call whose results several variables take, its result at index.
type assignment struct {
	value ast.Expr
	index int
}

// recordAssignments records in assigned each value body assigns to a variable,
// a closure's included: by an assignment, a declaration or a range, which
// assigns each element of what it ranges over.
func recordAssignments(info *types.Info, body *ast.BlockStmt, assigned map[*types.Var][]assignment) {
	record := func(target ast.Expr, value ast.Expr, index int) {
		if name, ok := target.(*ast.Ident); ok {
			if variable, ok := info.ObjectOf(name).(*types.Var); ok {
				assigned[variable] = append(assigned[variable], assignment{value: value, index: index})
			}
		}
	}
	pairs := func(targets []ast.Expr, values []ast.Expr) {
		for i, target := range targets {
			switch {
			case len(values) == len(targets):
				record(target, values[i], 0)
			case len(values) == 1:
				record(target, values[0], i)
			}
		}
	}
	ast.Inspect(body, func(node ast.Node) bool {
		switch statement := node.(type) {
		case *ast.AssignStmt:
			pairs(statement.Lhs, statement.Rhs)
		case *ast.ValueSpec:
			targets := make([]ast.Expr, 0, len(statement.Names))
			for _, name := range statement.Names {
				targets = append(targets, name)
			}
			pairs(targets, statement.Values)
		case *ast.RangeStmt:
			for _, target := range []ast.Expr{statement.Key, statement.Value} {
				record(target, statement.X, 0)
			}
		}
		return true
	})
}

// resultOf is one result of a function, the one at index.
type resultOf struct {
	function *types.Func
	index    int
}

// sharedReader reads whether a value a function returns is storage a
// package-level variable holds. It follows a local variable through each value
// assigned it and a call through the function the package declares, each
// once: locals and results record those visited, which bounds the walk.
type sharedReader struct {
	info         *types.Info
	declarations map[*types.Func]*ast.FuncDecl
	assigned     map[*types.Var][]assignment
	locals       map[*types.Var]bool
	results      map[resultOf]bool
}

// result reports whether a return of function gives its result at index
// storage a package-level variable holds. A function the package does not
// declare, and a return a closure makes, give none.
func (r sharedReader) result(function *types.Func, index int) bool {
	declaration, declared := r.declarations[function]
	if !declared || r.results[resultOf{function, index}] {
		return false
	}
	r.results[resultOf{function, index}] = true
	named := function.Signature().Results().At(index)
	shared := false
	ast.Inspect(declaration.Body, func(node ast.Node) bool {
		if _, closure := node.(*ast.FuncLit); closure || shared {
			return false
		}
		if returned, ok := node.(*ast.ReturnStmt); ok {
			shared = r.returned(returned, named, index)
		}
		return true
	})
	return shared
}

// returned reports whether returnStatement gives the result at index, declared
// as named, storage a package-level variable holds: a bare return gives what
// was assigned to named, and one call the results of the function it calls.
func (r sharedReader) returned(returnStatement *ast.ReturnStmt, named *types.Var, index int) bool {
	switch {
	case len(returnStatement.Results) == 0:
		return r.variable(named)
	case len(returnStatement.Results) > index:
		return r.storage(returnStatement.Results[index])
	}
	call, ok := ast.Unparen(returnStatement.Results[0]).(*ast.CallExpr)
	if !ok {
		return false
	}
	callee, ok := r.callee(call)
	return ok && r.result(callee, index)
}

// storage reports whether expression is storage a package-level variable
// holds: the variable, or what a local variable assigned it, a field, an
// index, a slice or the address of it, converted or not, or append's first
// argument, or the result of a function the package declares. Any other value
// is a copy.
func (r sharedReader) storage(expression ast.Expr) bool {
	switch value := ast.Unparen(expression).(type) {
	case *ast.Ident:
		variable, ok := r.info.Uses[value].(*types.Var)
		return ok && r.variable(variable)
	case *ast.SelectorExpr:
		if selection, ok := r.info.Selections[value]; ok {
			return selection.Kind() == types.FieldVal && r.storage(value.X)
		}
		return r.storage(value.Sel)
	case *ast.IndexExpr:
		return r.storage(value.X)
	case *ast.SliceExpr:
		return r.storage(value.X)
	case *ast.StarExpr:
		return r.storage(value.X)
	case *ast.UnaryExpr:
		return value.Op == token.AND && r.storage(value.X)
	case *ast.CallExpr:
		return r.call(value)
	default:
		return false
	}
}

// call reports whether what call returns is storage a package-level variable
// holds: a conversion's operand, append's first argument, or the result of a
// function the package declares.
func (r sharedReader) call(call *ast.CallExpr) bool {
	if r.info.Types[call.Fun].IsType() {
		return len(call.Args) == 1 && r.storage(call.Args[0])
	}
	if name, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if builtin, ok := r.info.Uses[name].(*types.Builtin); ok {
			return builtin.Name() == "append" && len(call.Args) > 0 && r.storage(call.Args[0])
		}
	}
	callee, ok := r.callee(call)
	return ok && r.result(callee, 0)
}

// callee returns the function call calls by name, false for one it calls
// through a value.
func (r sharedReader) callee(call *ast.CallExpr) (*types.Func, bool) {
	var name *ast.Ident
	switch function := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		name = function
	case *ast.SelectorExpr:
		name = function.Sel
	default:
		return nil, false
	}
	callee, ok := r.info.Uses[name].(*types.Func)
	return callee, ok
}

// variable reports whether variable is one the package scope declares, or a
// local one assigned storage such a variable holds.
func (r sharedReader) variable(variable *types.Var) bool {
	if variable.Pkg() != nil && variable.Parent() == variable.Pkg().Scope() {
		return true
	}
	if r.locals[variable] {
		return false
	}
	r.locals[variable] = true
	return slices.ContainsFunc(r.assigned[variable], r.assignedStorage)
}

// assignedStorage reports whether assigned gives its variable storage a
// package-level variable holds: its value, or the result at its index of the
// function its value calls. The flag of value, ok = m[key] holds none.
func (r sharedReader) assignedStorage(assigned assignment) bool {
	if assigned.index == 0 {
		return r.storage(assigned.value)
	}
	call, ok := ast.Unparen(assigned.value).(*ast.CallExpr)
	if !ok {
		return false
	}
	callee, ok := r.callee(call)
	return ok && r.result(callee, assigned.index)
}

// TestDialectKeyword_IsMembership holds the predicate a reader outside the
// package asks in place of searching the list: the dialect's keywords are
// members, and another keyword is not.
func TestDialectKeyword_IsMembership(t *testing.T) {
	t.Parallel()
	for keyword, want := range map[string]bool{
		"$id": true, "$schema": true, "$vocabulary": true,
		"$comment": false, "id": false, "": false,
	} {
		assert.Equal(t, want, annotation.DialectKeyword(keyword), "%q", keyword)
	}
}

// TestDecidedKeyword_IsMembership holds the predicate that replaced the
// exported list: the keywords another reader decides are members, and the
// dialect's own and an unknown keyword are not.
func TestDecidedKeyword_IsMembership(t *testing.T) {
	t.Parallel()
	for keyword, want := range map[string]bool{
		"$comment":       true,
		"$dynamicAnchor": true,
		"$dynamicRef":    true,
		"$id":            false,
		"$schema":        false,
		"bogus":          false,
		"":               false,
	} {
		assert.Equal(t, want, annotation.DecidedKeyword(keyword), "%q", keyword)
	}
	assert.ElementsMatch(t, []string{"$comment", "$dynamicAnchor", "$dynamicRef"}, annotation.DecidedKeywordList())
}
