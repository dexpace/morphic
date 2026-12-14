// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"go/ast"
	"go/constant"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
)

// module is the import path each package of this module begins with.
const module = "github.com/dexpace/morphic/"

// callsRefusingNothing returns the functions of the module's other packages
// that Generate's checks call and that refuse nothing, with what each answers.
func callsRefusingNothing() map[string]string {
	return map[string]string{
		"ir.HasError":   "whether a finding is an error, which says why nothing was written",
		"pathfold.Fold": "the key the tree compares a segment by",
	}
}

// TestGenerate_EveryRefusalHasAnEntry holds generateEntries to Generate's own
// code: each error checkOutput, or a function of the package it reaches,
// builds wrapping no other, and each function of another of the module's
// packages it names, is an entry's or one callsRefusingNothing lists, and each
// they list is one it reaches. A refusal added to Generate's checks fails here
// until an entry, with its step, holds it.
func TestGenerate_EveryRefusalHasAnEntry(t *testing.T) {
	t.Parallel()
	loaded, err := decls.Load(module + "emitters")
	require.NoError(t, err)

	reached := refusalsReached(t, loaded, "checkOutput")

	listed := map[string]bool{}
	for _, entry := range generateEntries() {
		for _, mark := range slices.Concat(entry.refusals, entry.calls) {
			assert.Falsef(t, listed[mark], "%s marks two entries", mark)
			listed[mark] = true
		}
	}
	for call := range callsRefusingNothing() {
		listed[call] = true
	}
	assert.Equal(t, slices.Sorted(maps.Keys(listed)), reached, "a refusal Generate reaches has no entry, or an entry none")
}

// refusalsReached returns, sorted, what root and each function of loaded it
// reaches refuse with: the format of each error built by errors.New or
// fmt.Errorf wrapping no other, and each function of another of the module's
// packages named, as package.Name. A call outside the module, or through a
// value, returning an error is reported as unread, and so is a format that is
// no constant.
func refusalsReached(t *testing.T, loaded *decls.Package, root string) []string {
	t.Helper()
	bodies := functionBodies(loaded)
	start, isFunc := loaded.Types.Scope().Lookup(root).(*types.Func)
	require.Truef(t, isFunc, "the package declares no function %s", root)

	found := map[string]bool{}
	queue, seen := []*types.Func{start}, map[*types.Func]bool{start: true}
	for len(queue) > 0 {
		require.LessOrEqual(t, len(seen), len(bodies), "a function reached has no body read")
		body := bodies[queue[0]]
		queue = queue[1:]
		for node := range ast.Preorder(body) {
			for _, reached := range marksOf(loaded, node, found) {
				if !seen[reached] {
					seen[reached] = true
					queue = append(queue, reached)
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// functionBodies returns the body of each function and method loaded
// declares, keyed by its object.
func functionBodies(loaded *decls.Package) map[*types.Func]*ast.BlockStmt {
	bodies := map[*types.Func]*ast.BlockStmt{}
	for _, file := range loaded.Syntax {
		for _, decl := range file.Decls {
			declared, isFunc := decl.(*ast.FuncDecl)
			if !isFunc || declared.Body == nil {
				continue
			}
			if object, isObject := loaded.Info.Defs[declared.Name].(*types.Func); isObject {
				bodies[object] = declared.Body
			}
		}
	}
	return bodies
}

// marksOf adds to found what node refuses with, and returns the function of
// loaded it names, which the walk reads next.
func marksOf(loaded *decls.Package, node ast.Node, found map[string]bool) []*types.Func {
	switch node := node.(type) {
	case *ast.Ident:
		return identMark(loaded, node, found)
	case *ast.CallExpr:
		if mark, refuses := callMark(loaded, node); refuses {
			found[mark] = true
		}
	}
	return nil
}

// identMark adds to found the function of another of the module's packages
// ident names, or the error a package variable it names holds, and returns
// the function of loaded it names.
func identMark(loaded *decls.Package, ident *ast.Ident, found map[string]bool) []*types.Func {
	switch named := loaded.Info.Uses[ident].(type) {
	case *types.Func:
		if named.Pkg() == loaded.Types {
			return []*types.Func{named.Origin()}
		}
		if strings.HasPrefix(named.Pkg().Path(), module) {
			found[named.Pkg().Name()+"."+named.Name()] = true
		}
	case *types.Var:
		if named.Parent() == named.Pkg().Scope() && returnsAnError(named.Type()) {
			found["unread: the error "+named.Pkg().Name()+"."+named.Name()+" holds"] = true
		}
	}
	return nil
}

// callMark returns what call refuses with, where Generate's own code builds
// the error or calls outside the module for one: an error's format, or a note
// that what it refuses with is unread.
func callMark(loaded *decls.Package, call *ast.CallExpr) (string, bool) {
	var called *types.Func
	switch function := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		called, _ = loaded.Info.Uses[function].(*types.Func)
	case *ast.SelectorExpr:
		called, _ = loaded.Info.Uses[function.Sel].(*types.Func)
	}
	position := loaded.Fset.Position(call.Pos()).String()
	switch {
	case called != nil && (called.FullName() == "errors.New" || called.FullName() == "fmt.Errorf"):
		format := loaded.Info.Types[call.Args[0]].Value
		if format == nil || format.Kind() != constant.String {
			return "unread: an error formatted from no constant at " + position, true
		}
		text := constant.StringVal(format)
		return text, !strings.Contains(text, "%w")
	case called != nil && (called.Pkg() == loaded.Types || strings.HasPrefix(called.Pkg().Path(), module)):
		return "", false
	case returnsAnError(loaded.Info.TypeOf(call)):
		return "unread: a call returning an error at " + position, true
	default:
		return "", false
	}
}

// returnsAnError reports whether a call of type result returns an error.
func returnsAnError(result types.Type) bool {
	errorType := types.Universe.Lookup("error").Type()
	tuple, isTuple := result.(*types.Tuple)
	if !isTuple {
		return result != nil && types.Identical(result, errorType)
	}
	for variable := range tuple.Variables() {
		if types.Identical(variable.Type(), errorType) {
			return true
		}
	}
	return false
}
