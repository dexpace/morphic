// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
)

// TestExportedLists_AreNotShared holds every production package to handing out
// no list it holds (GitHub #1316), as sharedLists reads one. A list a package
// exports is one value every importer shares, so a caller that sorts or
// appends to it changes what every other reader sees; a package hands out a
// predicate or a copy instead.
func TestExportedLists_AreNotShared(t *testing.T) {
	t.Parallel()
	pkgs, err := productionLoad()
	require.NoError(t, err)
	var found []string
	for _, loadedPackage := range pkgs {
		for _, shared := range sharedLists(loadedPackage) {
			found = append(found, loadedPackage.Types.Path()+": "+shared)
		}
	}
	assert.Empty(t, found, "a package exposes its list through a predicate or a copy")
}

// plantedLists hands out a list it holds in each way sharedLists finds, beside
// a copy, an array returned by value, a closure's return, an unexported
// function and one declared without a body, which it does not. Cycle follows
// two locals assigned each other before the one assigned the list.
const plantedLists = `package planted

var (
	list  = [...]string{"a"}
	table = map[string]bool{"a": true}
)

var (
	SliceList  = []string{"a"}
	ArrayList  = [...]string{"a"}
	KeywordSet = map[string]bool{"a": true}
	Count      = len(list)
)

func Sliced() []string { return list[:] }

func Table() map[string]bool { return table }

func ThroughLocal() []string {
	held := list[:]
	return held
}

type Holder struct{}

func (Holder) Method() (int, []string) { return 0, list[:] }

func Copied() []string { return append([]string(nil), list[:]...) }

func Array() [1]string { return list }

func Inner() []string {
	inner := func() []string { return list[:] }
	return inner()
}

func unexported() []string { return list[:] }

func Ext() []string

func Cycle() []string {
	var held []string
	other := held
	held = other
	held = list[:]
	return held
}
`

// TestSharedLists_FindsEachPlant holds sharedLists to plantedLists: each way it
// hands out a list it holds is found, and nothing else is.
func TestSharedLists_FindsEachPlant(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "planted.go", plantedLists, 0)
	require.NoError(t, err)
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	planted, err := (&types.Config{}).Check("planted", fset, []*ast.File{file}, info)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"func Cycle", "func Holder.Method", "func Sliced", "func Table", "func ThroughLocal",
		"var ArrayList", "var KeywordSet", "var SliceList",
	}, sharedLists(&decls.Package{Types: planted, Info: info, Syntax: []*ast.File{file}, Fset: fset}))
}

// sharedLists returns, sorted, what loadedPackage exports that hands out a list
// it holds: each package-level variable of a slice, array or map type, and
// each function or method returning a slice or map that is a package-level
// variable or a slice of one, directly or through a local variable
// (returnsStorage). An array result is a copy, as is what any call returns.
func sharedLists(loadedPackage *decls.Package) []string {
	var found []string
	for variable := range loadedPackage.Objects[*types.Var]() {
		switch variable.Type().Underlying().(type) {
		case *types.Slice, *types.Array, *types.Map:
			if variable.Exported() {
				found = append(found, "var "+variable.Name())
			}
		default:
		}
	}
	for _, file := range loadedPackage.Syntax {
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || !function.Name.IsExported() || function.Body == nil || !returnsStorage(loadedPackage.Info, function.Body) {
				continue
			}
			name := function.Name.Name
			if function.Recv != nil {
				name = types.ExprString(function.Recv.List[0].Type) + "." + name
			}
			found = append(found, "func "+name)
		}
	}
	slices.Sort(found)
	return found
}

// returnsStorage reports whether a return in body, not a closure's, gives a
// slice or map that is a package-level variable, a slice of one, or a local
// variable assigned one. Each local is followed once, which bounds the walk.
func returnsStorage(info *types.Info, body *ast.BlockStmt) bool {
	assigned := map[*types.Var][]ast.Expr{}
	var returned []ast.Expr
	ast.Inspect(body, func(node ast.Node) bool {
		switch statement := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			for i, target := range statement.Lhs {
				name, isName := target.(*ast.Ident)
				variable, isVariable := info.ObjectOf(name).(*types.Var)
				if isName && isVariable && len(statement.Rhs) == len(statement.Lhs) {
					assigned[variable] = append(assigned[variable], statement.Rhs[i])
				}
			}
		case *ast.ReturnStmt:
			returned = append(returned, statement.Results...)
		default:
		}
		return true
	})
	followed := map[*types.Var]bool{}
	var storage func(ast.Expr) bool
	storage = func(expression ast.Expr) bool {
		switch value := ast.Unparen(expression).(type) {
		case *ast.SliceExpr:
			return storage(value.X)
		case *ast.Ident:
			variable, ok := info.Uses[value].(*types.Var)
			if !ok || followed[variable] {
				return false
			}
			followed[variable] = true
			return variable.Pkg() != nil && variable.Parent() == variable.Pkg().Scope() ||
				slices.ContainsFunc(assigned[variable], storage)
		default:
			return false
		}
	}
	return slices.ContainsFunc(returned, func(result ast.Expr) bool {
		switch info.TypeOf(result).Underlying().(type) {
		case *types.Slice, *types.Map:
			return storage(result)
		default:
			return false
		}
	})
}
