// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
)

// TestPackage_KeepsNoStateButItsSentinels holds the package-level variables the
// package declares to its sentinel errors, and its code to writing no
// package-level variable, its own or another package's, so no function keeps
// state between calls, as a cache filled on a first call would, which a row of
// TestValues_AreSafeForConcurrentUse reaches only while no earlier call has
// filled it. A sentinel holds an error, which only an assignment or its address
// taken can change.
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
	assert.Empty(t, packageVariableWrites(pkg.Fset, pkg.Syntax, pkg.Info))
}

// TestPackageVariableWrites_FindsEachWayToWriteOne plants each way Go writes a
// variable, applied to a package-level one of the planted package or another,
// beside reads and writes of a local, so the walk the package is held by is
// seen to find each.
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
		{"a method value of a pointer receiver taken from it", "set := record.set\n\tset()", true},
		{"copy into it", "copy(table, []int{1})", true},
		{"clear of it", "clear(index)", true},
		{"delete from it", "delete(index, \"k\")", true},
		{"an assignment to another package's variable", "other.Args = nil", true},
		{"another package's variable's address taken", "_ = &other.Args", true},
		{"a read", "_ = state + table[0] + record.n", false},
		{"a local declared and written", "local := 1\n\tlocal++\n\t_ = local", false},
		{"a method of a value receiver called on it", "record.get()", false},
		{"a read of another package's variable", "_ = other.Args", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset, files, info := plantedStatePackage(t, tc.body)
			writes := packageVariableWrites(fset, files, info)
			if tc.found {
				assert.Len(t, writes, 1, "%q writes a package-level variable once", tc.body)
				return
			}
			assert.Empty(t, writes, "%q writes no package-level variable", tc.body)
		})
	}
}

// plantedStatePackage type-checks a package declaring a variable of each shape
// and a function of body, importing another planted package that declares one,
// and returns what packageVariableWrites reads. Both are type-checked from
// source, so the test reads no package the toolchain installed.
func plantedStatePackage(t *testing.T, body string) (*token.FileSet, []*ast.File, *types.Info) {
	t.Helper()
	fset := token.NewFileSet()
	otherFile, err := parser.ParseFile(fset, "other.go", "package other\n\nvar Args []string\n", 0)
	require.NoError(t, err)
	other, err := (&types.Config{}).Check("other", fset, []*ast.File{otherFile}, nil)
	require.NoError(t, err)
	source := "package planted\n\nimport \"other\"\n\nvar _ = other.Args\n\n" +
		"type counter struct{ n int }\n\n" +
		"func (c *counter) set() { c.n = 1 }\n\n" +
		"func (c counter) get() int { return c.n }\n\n" +
		"var (\n\tstate   int\n\ttable   = []int{0}\n\tindex   = map[string]int{}\n\trecord  counter\n\tpointer = new(int)\n)\n\n" +
		"func planted() {\n\t" + body + "\n}\n"
	file, err := parser.ParseFile(fset, "planted.go", source, 0)
	require.NoError(t, err)
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	_, err = (&types.Config{Importer: plantedImporter{"other": other}}).Check("planted", fset, []*ast.File{file}, info)
	require.NoError(t, err)
	return fset, []*ast.File{file}, info
}

// plantedImporter imports the packages it holds, by path, and no other.
type plantedImporter map[string]*types.Package

// Import returns the package planted at path.
func (imported plantedImporter) Import(path string) (*types.Package, error) {
	pkg, held := imported[path]
	if !held {
		return nil, fmt.Errorf("%s is not planted", path)
	}
	return pkg, nil
}

// packageVariableWrites returns where files write a package-level variable,
// their own package's or another's, each way Go writes one: an assignment, an
// increment or decrement, a range clause assigning it, its address taken,
// explicitly or by a method of a pointer receiver called on it or taken from it
// as a value, and copy, clear or delete applied to it. A slice, map, pointer or
// channel the variable holds can also be written through a value copied from
// it, such as an argument a call is handed, which the walk does not follow.
func packageVariableWrites(fset *token.FileSet, files []*ast.File, info *types.Info) []string {
	var writes []string
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			for _, target := range writeTargets(node, info) {
				variable := writtenVariable(target, info)
				if variable != nil && variable.Pkg() != nil && variable.Parent() == variable.Pkg().Scope() {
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
	case *ast.SelectorExpr:
		if takesReceiverAddress(node, info) {
			return []ast.Expr{node.X}
		}
	case *ast.CallExpr:
		builtin, isIdentifier := node.Fun.(*ast.Ident)
		if !isIdentifier || len(node.Args) == 0 {
			return nil
		}
		if _, isBuiltin := info.Uses[builtin].(*types.Builtin); isBuiltin &&
			(builtin.Name == "copy" || builtin.Name == "clear" || builtin.Name == "delete") {
			return node.Args[:1]
		}
	default:
	}
	return nil
}

// takesReceiverAddress reports whether selector names a method of a pointer
// receiver, which takes its receiver's address whether called or taken as a
// value. A method expression's receiver names a type, which writtenVariable
// finds no variable in.
func takesReceiverAddress(selector *ast.SelectorExpr, info *types.Info) bool {
	selection := info.Selections[selector]
	if selection == nil {
		return false
	}
	method, isMethod := selection.Obj().(*types.Func)
	if !isMethod {
		return false
	}
	_, isPointer := method.Signature().Recv().Type().(*types.Pointer)
	return isPointer
}

// writtenVariable returns the variable expr's selectors, indexes, slices and
// dereferences start from, a package-qualified one included, or nil where they
// start from none.
func writtenVariable(expr ast.Expr, info *types.Info) *types.Var {
	for {
		switch inner := expr.(type) {
		case *ast.Ident:
			variable, _ := info.Uses[inner].(*types.Var)
			return variable
		case *ast.SelectorExpr:
			if qualifier, isIdentifier := inner.X.(*ast.Ident); isIdentifier {
				if _, isPackage := info.Uses[qualifier].(*types.PkgName); isPackage {
					expr = inner.Sel
					continue
				}
			}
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
