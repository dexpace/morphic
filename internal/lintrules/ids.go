// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package lintrules

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// idDerivations refuses a compiler other than compilers/compilerkit building an ir
// ID itself, or a compilerkit.Space from anything but one string literal. The
// derivation stays with the compiler, but the grammar around it does not: the
// kind prefix, the namespace, and a minted node's own namespace (GitHub #162).
// A namespace assembled from data can lose the separator before the path
// (GitHub #141).
//
// An ID type is one ir declares with a name ending in ID, and generic code is
// held through its type parameters. passes and irverify convert an ID back to
// look a node up, so only compilers are held.
func (l layout) idDerivations() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "idderivations",
		Doc:  "refuse a compiler deriving an ir ID or a compilerkit.Space otherwise than through the framework",
		Run:  l.runIDDerivations,
	}
}

const (
	convertedID  = "converts a value to ir.%s outside compilers/compilerkit; %s"
	spelledID    = "spells an ir.%s as a constant outside compilers/compilerkit; %s"
	gluedID      = "glues an ir.%s together outside compilers/compilerkit; %s"
	spaceMessage = "builds a compilerkit.Space from something other than one string literal; a namespace is a literal, or the path glued onto it loses its separator"
	paramMessage = "builds a value of the type parameter %s, which an ir ID or a compilerkit.Space satisfies, outside compilers/compilerkit; derive each ID with the compilerkit function of its kind, such as compilerkit.TypeID(space, path), and take it as an argument"
)

// derivation says what to do instead of building the ir ID type named kind:
// the function of compilers/compilerkit that derives it, or, for a kind none
// derives yet, that one is to be added there. It is held to compilers/compilerkit
// by TestDerivation_NamesTheFunctionsCompileDeclares.
func derivation(kind string) string {
	switch kind {
	case "ChannelID", "MessageID":
		return "compilers/compilerkit has no function for ir." + kind + " yet; add one there rather than building it here"
	default:
		return "derive it with compilerkit." + kind + "(space, path)"
	}
}

func (l layout) runIDDerivations(pass *analysis.Pass) (any, error) {
	path := pass.Pkg.Path()
	if !l.within(path, "compilers") || l.within(path, "compilers/compilerkit") {
		return nil, nil
	}
	idCheckValue := idCheck{pass: pass, ids: idTypes(imported(pass.Pkg, irPath))}
	if space := typeNamed(pass.Pkg, compilerkitPath, "Space"); space != nil {
		idCheckValue.space = space.Type()
	}
	if len(idCheckValue.ids) == 0 && idCheckValue.space == nil {
		return nil, nil // a package that reaches neither builds none of them
	}
	for _, f := range productionFiles(pass) {
		ast.Inspect(f, func(n ast.Node) bool { return !idCheckValue.reported(n) })
	}
	return nil, nil
}

// idTypes returns the ID types ir declares, or none when ir is nil.
func idTypes(ir *types.Package) map[types.Type]string {
	ids := map[types.Type]string{}
	if ir == nil {
		return ids
	}
	for _, name := range ir.Scope().Names() {
		if tn, ok := ir.Scope().Lookup(name).(*types.TypeName); ok && strings.HasSuffix(name, "ID") {
			ids[tn.Type()] = name
		}
	}
	return ids
}

// idCheck finds the IDs and namespaces one compiler package builds itself. One
// filled through reflect, by a decoder writing an ID-typed field say, is out of
// its sight.
type idCheck struct {
	pass *analysis.Pass
	// ids names each of ir's ID types.
	ids map[types.Type]string
	// space is compilerkit.Space, or nil when the package reaches none.
	space types.Type
}

// reported reports n when it builds an ID or a namespace, and says whether it
// did, so what n holds is not reported again.
func (c idCheck) reported(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.CallExpr:
		return c.conversion(n)
	case *ast.BinaryExpr:
		return c.glued(n.Pos(), c.pass.TypesInfo.TypeOf(n))
	case *ast.AssignStmt:
		return n.Tok == token.ADD_ASSIGN && c.glued(n.Pos(), c.pass.TypesInfo.TypeOf(n.Lhs[0]))
	case ast.Expr:
		return c.constant(n)
	default:
		return false
	}
}

// conversion reports a conversion to an ID type, one to compilerkit.Space of
// anything but a string literal, and one to a type parameter either satisfies
// of a value not already of it.
func (c idCheck) conversion(call *ast.CallExpr) bool {
	// A call that converts nothing has a function's type in Fun, never an ID's
	// or a namespace's, nor a type parameter's that a string type satisfies.
	tv := c.pass.TypesInfo.Types[call.Fun]
	if name, isID := c.idType(tv.Type); isID {
		c.pass.Reportf(call.Pos(), convertedID, name, derivation(name))
		return true
	}
	if c.isSpace(tv.Type) && !stringLiteral(call.Args[0]) {
		c.pass.Reportf(call.Pos(), spaceMessage)
		return true
	}
	if name, isParam := c.param(tv.Type); isParam && !types.Identical(c.pass.TypesInfo.TypeOf(call.Args[0]), tv.Type) {
		c.pass.Reportf(call.Pos(), paramMessage, name)
		return true
	}
	return false
}

// glued reports an ID, a namespace or a value of a type parameter either
// satisfies, of type t, that a + or a += builds: the only operators that yield
// a string.
func (c idCheck) glued(pos token.Pos, t types.Type) bool {
	if name, isID := c.idType(t); isID {
		c.pass.Reportf(pos, gluedID, name, derivation(name))
		return true
	}
	if c.isSpace(t) {
		c.pass.Reportf(pos, spaceMessage)
		return true
	}
	if name, isParam := c.param(t); isParam {
		c.pass.Reportf(pos, paramMessage, name)
		return true
	}
	return false
}

// constant reports a string constant that becomes an ID, unless it is empty
// or names an ID constant, whose declaration is where its literal is read; one
// that becomes a compilerkit.Space, unless it is a string literal or names a
// compilerkit.Space constant; and a non-empty one that becomes a value of a type
// parameter either satisfies.
func (c idCheck) constant(e ast.Expr) bool {
	tv := c.pass.TypesInfo.Types[e]
	if tv.Value == nil || c.namesConstant(e, tv.Type) {
		return false
	}
	if name, isID := c.idType(tv.Type); isID && constant.StringVal(tv.Value) != "" {
		c.pass.Reportf(e.Pos(), spelledID, name, derivation(name))
		return true
	}
	if c.isSpace(tv.Type) && !stringLiteral(e) {
		c.pass.Reportf(e.Pos(), spaceMessage)
		return true
	}
	// Such a constant is a string: it is one of every type the parameter admits.
	if name, isParam := c.param(tv.Type); isParam && constant.StringVal(tv.Value) != "" {
		c.pass.Reportf(e.Pos(), paramMessage, name)
		return true
	}
	return false
}

// namesConstant reports whether e names a constant declared with type t.
func (c idCheck) namesConstant(e ast.Expr, t types.Type) bool {
	var id *ast.Ident
	switch e := e.(type) {
	case *ast.Ident:
		id = e
	case *ast.SelectorExpr:
		id = e.Sel
	default:
		return false
	}
	obj, ok := c.pass.TypesInfo.Uses[id].(*types.Const)
	return ok && types.Identical(obj.Type(), t)
}

// idType names the ID type t is, through an alias.
func (c idCheck) idType(t types.Type) (string, bool) {
	name, ok := c.ids[types.Unalias(t)]
	return name, ok
}

// param names the type parameter t is when an ID type or compilerkit.Space
// satisfies it, so an instantiation can make t either. No alias denotes a type
// parameter. A generic declared outside the compilers is out of sight.
func (c idCheck) param(t types.Type) (string, bool) {
	p, ok := t.(*types.TypeParam)
	if !ok {
		return "", false
	}
	for id := range c.ids {
		if satisfies(id, p) {
			return p.Obj().Name(), true
		}
	}
	if c.space != nil && satisfies(c.space, p) {
		return p.Obj().Name(), true
	}
	return "", false
}

// isSpace reports whether t is compilerkit.Space.
func (c idCheck) isSpace(t types.Type) bool {
	return c.space != nil && t != nil && types.Identical(t, c.space)
}

// stringLiteral reports whether e is one string literal.
func stringLiteral(e ast.Expr) bool {
	lit, ok := ast.Unparen(e).(*ast.BasicLit)
	return ok && lit.Kind == token.STRING
}
