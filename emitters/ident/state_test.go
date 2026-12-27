// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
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
	pkg, err := decls.Load("github.com/dexpace/morphic/emitters/ident")
	require.NoError(t, err)
	var variables []string
	for variable := range pkg.Objects[*types.Var]() {
		variables = append(variables, variable.Name())
	}
	assert.Equal(t, []string{"ErrInvalidRole", "ErrInvalidScope", "ErrInvalidTables", "ErrUnrenderableName"}, variables)
	require.NotEmpty(t, pkg.Syntax, "the package has no file to read")
	assert.Empty(t, packageVariableWrites(pkg.Fset, pkg.Syntax, pkg.Info))
}

// TestPackageVariableWrites_FindsEachWayToWriteOne plants each way Go writes a
// variable, applied to a package-level one of the planted package or another,
// beside reads and writes of a local, so the walk the package is held by is
// seen to find each. Its builtins and its assignment, increment and unary
// operators are read from go/types, go/token and what go/parser accepts, so a
// builtin, or an assignment, increment or unary operator, a toolchain adds
// draws a row or fails.
func TestPackageVariableWrites_FindsEachWayToWriteOne(t *testing.T) {
	t.Parallel()
	tokens := goTokens(t)
	rows := slices.Concat(handWrittenWrites(), builtinWrites(t), statementOperatorWrites(t, tokens), unaryOperatorWrites(t, tokens))
	named := map[string]string{}
	for _, row := range rows {
		require.NotContains(t, named, row.body, "rows %q and %q plant one body", named[row.body], row.name)
		named[row.body] = row.name
	}
	for _, tc := range rows {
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

// TestBuiltinWriteTargets_TakesNothingFromACallWithNoArgument hands the walk's
// builtin reader each writer called with no argument, which no program
// type-checks but a tree built by hand holds, so its guard is seen to keep it
// from reading an argument that is not there.
func TestBuiltinWriteTargets_TakesNothingFromACallWithNoArgument(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"append", "clear", "close", "copy", "delete"} {
		callee := ast.NewIdent(name)
		info := &types.Info{Uses: map[*ast.Ident]types.Object{callee: types.Universe.Lookup(name)}}
		assert.Empty(t, builtinWriteTargets(&ast.CallExpr{Fun: callee}, info), "%s called with no argument", name)
	}
}

// stateWrite is a row of TestPackageVariableWrites_FindsEachWayToWriteOne: a
// function body, and whether it writes a package-level variable once.
type stateWrite struct {
	name, body string
	found      bool
}

// handWrittenWrites returns the rows no declaration lists: the write forms
// no builtin or operator row spells, a receive written as a statement among
// them, each way to name a variable, reads beside a write, each type-dependent
// check through a literal and a defined type, the receiver check through an
// alias, and controls that write no package-level variable.
func handWrittenWrites() []stateWrite {
	return []stateWrite{
		{"an assignment of several", "_, state = 1, 2", true},
		{"a declaration of a local of its name", "state := 1\n\t_ = state", false},
		{"an assignment to an element", "table[0] = 1", true},
		{"an assignment to a field", "record.n = 1", true},
		{"an assignment to a map's entry", "index[\"k\"] = 1", true},
		{"an assignment through a dereference", "*pointer = 1", true},
		{"a range clause assigning it as its key", "for state = range 3 {\n\t}", true},
		{"a range clause assigning it as its value", "for _, state = range table {\n\t}", true},
		{"an assignment to it in parentheses", "(state) = 1", true},
		{"an array of it sliced", "view := array[:]\n\tview[0] = 1", true},
		{"an array of a defined type sliced", "_ = paired[:]", true},
		{"an array of it sliced by another variable", "_ = array[state:]", true},
		{"a method of a pointer receiver called on it", "record.set()", true},
		{"a method of a pointer receiver declared through an alias", "record.reset()", true},
		{"a method value of a pointer receiver taken from it", "set := record.set\n\tset()", true},
		{"copy into a slice of it", "copy(table[1:], []int{1})", true},
		{"a send on it", "queue <- 1", true},
		{"a send on it of another variable", "queue <- state", true},
		{"a receive from it", "<-queue", true},
		{"a range clause receiving from it", "for range queue {\n\t}", true},
		{"a range clause receiving from a defined channel", "for range lined {\n\t}", true},
		{"an assignment to another package's variable", "other.Args = nil", true},
		{"another package's variable's address taken", "_ = &other.Args", true},
		{"another package's variable written through an import name", "renamed.Args = nil", true},
		{"a read", "_ = state + table[0] + record.n", false},
		{"a local declared and written", "local := 1\n\tlocal++\n\t_ = local", false},
		{"a method of a value receiver called on it", "record.get()", false},
		{"a method of a value receiver declared through an alias", "_ = record.peek()", false},
		{"a read of another package's variable", "_ = other.Args", false},
		{"a slice of it sliced", "_ = table[:1]", false},
		{"a range clause over it declaring its variables", "for key, value := range table {\n\t\t_, _ = key, value\n\t}", false},
		{"a local function named as a builtin that writes", "copy := func([]int, []int) {}\n\tcopy(table, nil)", false},
	}
}

// builtinCall is how a row calls one builtin: call applies it to a
// package-level variable, as its first argument where it takes one, and later,
// for a writer taking more than one, to a local with the variable later alone,
// %s standing for the builtin in each.
type builtinCall struct {
	call, later string
	writes      bool
}

// builtinWrites returns a row for each builtin the universe declares, called by
// its name and through parentheses, and one for each later argument a writer
// reads, failing where a builtin has no call or a call names no builtin.
func builtinWrites(t *testing.T) []stateWrite {
	t.Helper()
	calls := map[string]builtinCall{
		"append":  {"_ = %s(table, 1)", "_ = %s([]int(nil), table...)", true},
		"cap":     {"_ = %s(table)", "", false},
		"clear":   {"%s(index)", "", true},
		"close":   {"%s(queue)", "", true},
		"complex": {"_ = %s(ratio, 1)", "", false},
		"copy":    {"%s(table, []int{1})", "%s(make([]int, 1), table)", true},
		"delete":  {"%s(index, \"k\")", "%s(map[int]int{}, state)", true},
		"imag":    {"_ = %s(number)", "", false},
		"len":     {"_ = %s(table)", "", false},
		"make":    {"_ = %s([]int, state)", "", false},
		"max":     {"_ = %s(state, 1)", "", false},
		"min":     {"_ = %s(state, 1)", "", false},
		"new":     {"_ = %s(state)", "", false},
		"panic":   {"%s(state)", "", false},
		"print":   {"%s(state)", "", false},
		"println": {"%s(state)", "", false},
		"real":    {"_ = %s(number)", "", false},
		"recover": {"_ = %s()", "", false},
	}
	var rows []stateWrite
	builtins, laters := 0, 0
	for _, name := range types.Universe.Names() {
		if _, isBuiltin := types.Universe.Lookup(name).(*types.Builtin); !isBuiltin {
			continue
		}
		call, held := calls[name]
		require.True(t, held, "the universe declares the builtin %s, which no row calls", name)
		delete(calls, name)
		builtins++
		require.Equal(t, call.writes && callArguments(t, fmt.Sprintf(call.call, name)) > 1, call.later != "",
			"the builtin %s has a later-argument call exactly where it writes and its call passes more than one argument", name)
		rows = append(rows,
			stateWrite{"the builtin " + name, fmt.Sprintf(call.call, name), call.writes},
			stateWrite{"the builtin " + name + " in parentheses", fmt.Sprintf(call.call, "("+name+")"), call.writes})
		if call.later != "" {
			laters++
			rows = append(rows, stateWrite{"the builtin " + name + " reading it later", fmt.Sprintf(call.later, name), false})
		}
	}
	require.Empty(t, calls, "rows call what the universe declares no builtin")
	require.Len(t, rows, 2*builtins+laters, "two rows for each builtin and one for each later-argument call")
	return rows
}

// goTokens returns each Token constant go/token declares, exported or not,
// read through internal/decls, so the operator rows read every token it
// declares and no value it does not.
func goTokens(t *testing.T) []token.Token {
	t.Helper()
	pkg, err := decls.Load("go/token")
	require.NoError(t, err)
	tokenType, err := pkg.Named("Token")
	require.NoError(t, err)
	var tokens []token.Token
	for declared := range pkg.Objects[*types.Const]() {
		if !types.Identical(declared.Type(), tokenType) {
			continue
		}
		value, exact := constant.Int64Val(declared.Val())
		require.True(t, exact, "go/token declares %s at no int64", declared.Name())
		tokens = append(tokens, token.Token(value))
	}
	require.NotEmpty(t, tokens, "go/token declares no Token constant")
	return tokens
}

// statementOperatorWrites returns a row for each assignment or increment
// statement go/parser reads "state op 2" or "state op" as, op each Token
// go/token declares, but :=, which declares, each named by the token it read.
// The assignments read must be "=" and each binary operator go/token gives
// precedence 4 or 5 before "=", the specification's add_op and mul_op, each of
// which an int takes, and the increments ++ and --.
func statementOperatorWrites(t *testing.T, tokens []token.Token) []stateWrite {
	t.Helper()
	var rows []stateWrite
	assignments, increments, binary := []string{}, []string{}, []string{"="}
	for _, operator := range tokens {
		if operator.Precedence() >= 4 {
			binary = append(binary, operator.String()+"=")
		}
		for _, form := range []string{"$variable " + operator.String() + " $value", "$variable" + operator.String()} {
			first, _ := parsedStatement(filled(form, "state", "2"))
			var read string
			switch statement := first.(type) {
			case *ast.AssignStmt:
				if statement.Tok == token.DEFINE {
					continue
				}
				read = statement.Tok.String()
				assignments = append(assignments, read)
			case *ast.IncDecStmt:
				read = statement.Tok.String()
				increments = append(increments, read)
			default:
				continue
			}
			body, typeChecks := firstTypeChecking(t, form, []string{"state", "2"})
			require.True(t, typeChecks, "go/parser reads %q as a statement no planted variable type-checks", form)
			rows = append(rows, stateWrite{"a statement by " + read, body, true})
		}
	}
	require.ElementsMatch(t, binary, assignments, "the assignments go/parser reads")
	require.ElementsMatch(t, []string{"++", "--"}, increments, "the increments go/parser reads")
	require.Len(t, rows, len(assignments)+len(increments), "a row for each statement go/parser reads")
	return rows
}

// unaryOperatorWrites returns a row for each unary expression go/parser reads
// "op" followed by a variable as, op each Token go/token declares, named by the
// operator it read and over the first planted variable it type-checks with, a
// write where it takes an address or receives. The operators read must be the
// specification's unary_op but *, which it reads as a dereference, and ~,
// which alone must type-check with no variable.
func unaryOperatorWrites(t *testing.T, tokens []token.Token) []stateWrite {
	t.Helper()
	var rows []stateWrite
	var read, untyped []string
	for _, declared := range tokens {
		parsed, err := parser.ParseExpr(declared.String() + "state")
		unary, isUnary := parsed.(*ast.UnaryExpr)
		// No form go/parser reads with an error is a unary expression under the
		// toolchain go.mod names, but a later one could return part of one.
		if err != nil || !isUnary {
			continue
		}
		operator := unary.Op
		read = append(read, operator.String())
		body, typeChecks := firstTypeChecking(t, "_ = "+operator.String()+"$variable", []string{"state", "", "flag", "", "queue", ""})
		if !typeChecks {
			untyped = append(untyped, operator.String())
			continue
		}
		writes := operator == token.AND || operator == token.ARROW
		rows = append(rows, stateWrite{"the unary operator " + operator.String(), body, writes})
	}
	require.ElementsMatch(t, []string{"+", "-", "!", "^", "&", "<-", "~"}, read,
		"the unary operators go/parser reads: the specification's unary_op but *, a dereference to it, and ~")
	require.Equal(t, []string{"~"}, untyped, "the unary operators no planted variable type-checks with")
	require.Len(t, rows, len(read)-len(untyped), "a row for each unary operator a planted variable type-checks with")
	return rows
}

// firstTypeChecking returns form filled by the first pair of operands, a
// variable and a value, the planted package type-checks with, and whether any
// pair does.
func firstTypeChecking(t *testing.T, form string, operands []string) (string, bool) {
	t.Helper()
	require.Zero(t, len(operands)%2, "operands come in pairs")
	for pair := 0; pair < len(operands); pair += 2 {
		body := filled(form, operands[pair], operands[pair+1])
		if _, _, _, err := checkPlantedStatePackage(body); err == nil {
			return body, true
		}
	}
	return "", false
}

// filled returns form with $variable and $value replaced, which no operator's
// spelling holds, as a format verb could be.
func filled(form, variable, value string) string {
	return strings.NewReplacer("$variable", variable, "$value", value).Replace(form)
}

// parsedStatement returns the first statement go/parser reads body as, inside
// a function, and whether it reads body. The function is written first, so it
// is the file's first declaration, and each body sent begins with a statement.
func parsedStatement(body string) (ast.Stmt, bool) {
	file, err := parser.ParseFile(token.NewFileSet(), "statement.go", "package p\n\nfunc f() {\n\t"+body+"\n}\n", 0)
	if err != nil {
		return nil, false
	}
	function, _ := file.Decls[0].(*ast.FuncDecl)
	return function.Body.List[0], true
}

// callArguments returns how many arguments body's call passes, body being a
// call or an assignment of one.
func callArguments(t *testing.T, body string) int {
	t.Helper()
	first, parsed := parsedStatement(body)
	require.True(t, parsed, "%q does not parse", body)
	var expression ast.Expr
	switch statement := first.(type) {
	case *ast.ExprStmt:
		expression = statement.X
	case *ast.AssignStmt:
		expression = statement.Rhs[0]
	default:
	}
	call, isCall := expression.(*ast.CallExpr)
	require.True(t, isCall, "%q is neither a call nor an assignment of one", body)
	return len(call.Args)
}

// plantedStatePackage type-checks a package declaring a variable of each shape
// and a function of body, importing another planted package that declares one,
// and returns what packageVariableWrites reads, failing t where it does not
// type-check.
func plantedStatePackage(t *testing.T, body string) (*token.FileSet, []*ast.File, *types.Info) {
	t.Helper()
	fset, files, info, err := checkPlantedStatePackage(body)
	require.NoError(t, err, "the plant must type-check, or it proves nothing")
	return fset, files, info
}

// checkPlantedStatePackage type-checks the planted package of body. Both
// packages are type-checked from source, so it reads no package the toolchain
// installed.
func checkPlantedStatePackage(body string) (*token.FileSet, []*ast.File, *types.Info, error) {
	fset := token.NewFileSet()
	otherFile, err := parser.ParseFile(fset, "other.go", "package other\n\nvar Args []string\n", 0)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parse the other package: %w", err)
	}
	other, err := (&types.Config{}).Check("other", fset, []*ast.File{otherFile}, nil)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("check the other package: %w", err)
	}
	source := "package planted\n\nimport (\n\t\"other\"\n\trenamed \"other\"\n)\n\nvar _, _ = other.Args, renamed.Args\n\n" +
		"type counter struct{ n int }\n\n" +
		"func (c *counter) set() { c.n = 1 }\n\n" +
		"func (c counter) get() int { return c.n }\n\n" +
		"type (\n\tpair           [2]int\n\tlane           chan int\n\tcounterPointer = *counter\n\tcounterValue   = counter\n)\n\n" +
		"func (c counterPointer) reset() { c.n = 0 }\n\n" +
		"func (c counterValue) peek() int { return c.n }\n\n" +
		"var (\n\tstate   int\n\tflag    bool\n\tratio   float64\n\tnumber  complex128\n\ttable   = []int{0}\n\tarray   [2]int\n\tpaired  pair\n" +
		"\tindex   = map[string]int{}\n\trecord  counter\n\tpointer = new(int)\n\tqueue   = make(chan int, 1)\n\tlined   = make(lane, 1)\n)\n\n" +
		"func planted() {\n\t" + body + "\n}\n"
	file, err := parser.ParseFile(fset, "planted.go", source, 0)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parse the planted package: %w", err)
	}
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	if _, err = (&types.Config{Importer: plantedImporter{"other": other}}).Check("planted", fset, []*ast.File{file}, info); err != nil {
		return nil, nil, nil, fmt.Errorf("check the planted package: %w", err)
	}
	return fset, []*ast.File{file}, info, nil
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
// increment or decrement, a range clause assigning it or receiving from it, a
// channel send or receive, its address taken, explicitly, by slicing it where
// it is an array, or by a pointer-receiver method called on it or taken as a
// value, and append, clear, close, copy or delete applied to it. The walk does
// not follow a value copied from the variable, through which a slice, map,
// pointer or channel it holds can be written too.
func packageVariableWrites(fset *token.FileSet, files []*ast.File, info *types.Info) []string {
	var writes []string
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			for _, target := range writeTargets(node, info) {
				variable := writtenVariable(target, info)
				// A nil package's scope is the universe's, which declares no variable.
				if variable != nil && variable.Parent() == variable.Pkg().Scope() {
					writes = append(writes, fset.Position(target.Pos()).String())
				}
			}
			return true
		})
	}
	return writes
}

// writeTargets returns the expressions the visited node writes, each way Go
// writes one.
func writeTargets(visited ast.Node, info *types.Info) []ast.Expr {
	switch node := visited.(type) {
	case *ast.AssignStmt:
		return node.Lhs
	case *ast.IncDecStmt:
		return []ast.Expr{node.X}
	case *ast.RangeStmt:
		return rangeWriteTargets(node, info)
	case *ast.SendStmt:
		return []ast.Expr{node.Chan}
	case *ast.UnaryExpr:
		if node.Op == token.AND || node.Op == token.ARROW {
			return []ast.Expr{node.X}
		}
	case *ast.SliceExpr:
		if _, isArray := info.TypeOf(node.X).Underlying().(*types.Array); isArray {
			return []ast.Expr{node.X}
		}
	case *ast.SelectorExpr:
		if takesReceiverAddress(node, info) {
			return []ast.Expr{node.X}
		}
	case *ast.CallExpr:
		return builtinWriteTargets(node, info)
	default:
	}
	return nil
}

// rangeWriteTargets returns what a range clause writes: its key and value, and
// the channel it receives from. A key or value the clause declares is a
// definition, in which writtenVariable finds no variable.
func rangeWriteTargets(clause *ast.RangeStmt, info *types.Info) []ast.Expr {
	targets := []ast.Expr{clause.Key, clause.Value}
	if _, isChannel := info.TypeOf(clause.X).Underlying().(*types.Chan); isChannel {
		targets = append(targets, clause.X)
	}
	return targets
}

// builtinWriteTargets returns the first argument of a call of append, clear,
// close, copy or delete, which each write. A callee that is no identifier
// asserts to a nil identifier, which uses no builtin.
func builtinWriteTargets(call *ast.CallExpr, info *types.Info) []ast.Expr {
	builtin, _ := ast.Unparen(call.Fun).(*ast.Ident)
	// No writer called with no argument type-checks, but a tree built by hand
	// can hold one, which TestBuiltinWriteTargets_TakesNothingFromACallWithNoArgument
	// sends.
	if _, isBuiltin := info.Uses[builtin].(*types.Builtin); !isBuiltin || len(call.Args) == 0 {
		return nil
	}
	switch builtin.Name {
	case "append", "clear", "close", "copy", "delete":
		return call.Args[:1]
	default:
		return nil
	}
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
	_, isPointer := types.Unalias(method.Signature().Recv().Type()).(*types.Pointer)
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
