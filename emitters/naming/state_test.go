// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
)

// TestPackage_KeepsNoStateButItsSentinels holds the package-level variables the
// package declares to its sentinel errors, and its code to writing none of
// them after their declarations, so no function keeps state between calls, as
// a cache filled on a first call would, which a row of
// TestValues_AreSafeForConcurrentUse reaches only while no earlier call has
// filled it.
func TestPackage_KeepsNoStateButItsSentinels(t *testing.T) {
	t.Parallel()
	pkg, err := decls.Load("github.com/dexpace/morphic/emitters/naming")
	require.NoError(t, err)
	var variables []string
	for variable := range pkg.Objects[*types.Var]() {
		variables = append(variables, variable.Name())
	}
	assert.Equal(t, []string{"ErrName", "ErrRole", "ErrScope", "ErrTables"}, variables)
	require.NotEmpty(t, pkg.Syntax, "the package has no file to read")
	assert.Empty(t, packageVariableWrites(pkg.Fset, pkg.Syntax, pkg.Info, pkg.Types.Scope()))
}

// TestPackageVariableWrites_FindsEachWayToWriteOne plants each way Go writes a
// variable, applied to a package-level one, beside the same applied to a local
// and a declaration, so the walk the package is held by is seen to find each.
func TestPackageVariableWrites_FindsEachWayToWriteOne(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		found      bool
	}{
		{"an assignment", "state = 1", true},
		{"an assignment of several", "_, state = 1, 2", true},
		{"an increment", "state++", true},
		{"an assignment to an element", "table[0] = 1", true},
		{"an assignment to a field", "record.n = 1", true},
		{"an assignment to a map's entry", "index[\"k\"] = 1", true},
		{"an assignment through a dereference", "*pointer = 1", true},
		{"a range clause assigning it", "for state = range 3 {\n\t}", true},
		{"its address taken", "_ = &state", true},
		{"a method of a pointer receiver called on it", "record.set()", true},
		{"copy into it", "copy(table, []int{1})", true},
		{"clear of it", "clear(index)", true},
		{"delete from it", "delete(index, \"k\")", true},
		{"a read", "_ = state + table[0] + record.n", false},
		{"a local declared and written", "local := 1\n\tlocal++\n\t_ = local", false},
		{"a method of a value receiver called on it", "record.get()", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset, files, info, scope := plantedStatePackage(t, tc.body)
			writes := packageVariableWrites(fset, files, info, scope)
			if tc.found {
				assert.Len(t, writes, 1, "%q writes a package-level variable once", tc.body)
				return
			}
			assert.Empty(t, writes, "%q writes no package-level variable", tc.body)
		})
	}
}

// plantedStatePackage type-checks a package declaring a variable of each shape
// and a function of body, and returns what packageVariableWrites reads.
func plantedStatePackage(t *testing.T, body string) (*token.FileSet, []*ast.File, *types.Info, *types.Scope) {
	t.Helper()
	source := "package planted\n\n" +
		"type counter struct{ n int }\n\n" +
		"func (c *counter) set() { c.n = 1 }\n\n" +
		"func (c counter) get() int { return c.n }\n\n" +
		"var (\n\tstate   int\n\ttable   = []int{0}\n\tindex   = map[string]int{}\n\trecord  counter\n\tpointer = new(int)\n)\n\n" +
		"func planted() {\n\t" + body + "\n}\n"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "planted.go", source, 0)
	require.NoError(t, err)
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{Importer: importer.Default()}).Check("planted", fset, []*ast.File{file}, info)
	require.NoError(t, err)
	return fset, []*ast.File{file}, info, pkg.Scope()
}

// packageVariableWrites returns where files write a variable scope declares
// after its declaration, each way Go writes one: an assignment, an increment
// or decrement, a range clause assigning it, its address taken, explicitly or
// by calling a method of a pointer receiver on it, and copy, clear or delete
// applied to it.
func packageVariableWrites(fset *token.FileSet, files []*ast.File, info *types.Info, scope *types.Scope) []string {
	isPackageVariable := func(expr ast.Expr) bool {
		root := rootIdentifier(expr)
		if root == nil {
			return false
		}
		variable, isVariable := info.Uses[root].(*types.Var)
		return isVariable && variable.Parent() == scope
	}
	var writes []string
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			for _, target := range writeTargets(node, info) {
				if isPackageVariable(target) {
					writes = append(writes, fset.Position(target.Pos()).String())
				}
			}
			return true
		})
	}
	return writes
}

// writeTargets returns the expressions node writes, each way Go writes one.
func writeTargets(node ast.Node, info *types.Info) []ast.Expr {
	switch node := node.(type) {
	case *ast.AssignStmt:
		return node.Lhs
	case *ast.IncDecStmt:
		return []ast.Expr{node.X}
	case *ast.RangeStmt:
		if node.Tok == token.ASSIGN {
			return []ast.Expr{node.Key, node.Value}
		}
	case *ast.UnaryExpr:
		if node.Op == token.AND {
			return []ast.Expr{node.X}
		}
	case *ast.CallExpr:
		return callWriteTargets(node, info)
	default:
	}
	return nil
}

// callWriteTargets returns what a call writes: the receiver of a method of a
// pointer receiver, whose address the call takes, and the first argument of
// copy, clear or delete.
func callWriteTargets(call *ast.CallExpr, info *types.Info) []ast.Expr {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		selection := info.Selections[fun]
		if selection == nil || selection.Kind() != types.MethodVal {
			return nil
		}
		method, isMethod := selection.Obj().(*types.Func)
		if !isMethod {
			return nil
		}
		if _, isPointer := method.Signature().Recv().Type().(*types.Pointer); isPointer {
			return []ast.Expr{fun.X}
		}
	case *ast.Ident:
		if _, isBuiltin := info.Uses[fun].(*types.Builtin); isBuiltin && len(call.Args) > 0 &&
			(fun.Name == "copy" || fun.Name == "clear" || fun.Name == "delete") {
			return call.Args[:1]
		}
	default:
	}
	return nil
}

// rootIdentifier returns the identifier expr's selectors, indexes, slices and
// dereferences start from, or nil where it starts from no identifier.
func rootIdentifier(expr ast.Expr) *ast.Ident {
	for {
		switch inner := expr.(type) {
		case *ast.Ident:
			return inner
		case *ast.SelectorExpr:
			expr = inner.X
		case *ast.IndexExpr:
			expr = inner.X
		case *ast.IndexListExpr:
			expr = inner.X
		case *ast.SliceExpr:
			expr = inner.X
		case *ast.StarExpr:
			expr = inner.X
		case *ast.ParenExpr:
			expr = inner.X
		default:
			return nil
		}
	}
}
