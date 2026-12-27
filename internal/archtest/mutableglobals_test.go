// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestExportedMutableGlobals_AreNotShared holds every production package to
// handing out no mutable global it holds (GitHub #1316), as
// exportedMutableGlobals reads one. A list a package exports is one value every
// importer shares, so a caller that sorts or appends to it changes what every
// other reader sees; a package hands out a predicate or a copy instead.
func TestExportedMutableGlobals_AreNotShared(t *testing.T) {
	t.Parallel()
	pkgs, err := productionLoad()
	require.NoError(t, err)
	root := irtest.RepoRoot(t)
	var found []string
	for _, loadedPackage := range pkgs {
		for _, shared := range exportedMutableGlobals(loadedPackage) {
			found = append(found, relPosition(loadedPackage.Fset.Position(shared.pos), root)+": "+shared.name)
		}
	}
	if len(found) > 0 {
		t.Errorf("each of these hands out a mutable global its package holds, which every importer then shares:\n  %s\n"+
			"hand out a predicate that answers what callers ask of it, or a copy of it (slices.Clone, "+
			"maps.Clone), instead of the value itself",
			strings.Join(found, "\n  "))
	}
}

// syntheticMutableGlobals hands out a mutable global in each way
// exportedMutableGlobals finds one, above the values it does not: a copy, an
// immutable element copied into a fresh slice, an array of plain values
// returned by value, a fresh map key, a received value, a closure's return,
// another package's call, a recursion with no list in it, an unexported
// function and one declared without a body. Passing a list through a parameter,
// receiver or method value is outside this check. Cycle meets two locals
// assigned each other before the list.
const syntheticMutableGlobals = `package planted

import "lib"

var (
	list        = [...]string{"a"}
	table       = map[string]bool{"a": true}
	lists       = map[string][]string{"a": {"b"}}
	words       = Keywords{"a"}
	held        = struct{ list []string }{list: []string{"a"}}
	pointer     = &table
	listPointer = &list
	anyList     any = list[:]
	channel     = make(chan []string, 1)
)

type Keywords []string

type PointerLoop *PointerLoop

type Chain struct {
	Next *Chain
	Name string
}

type inner struct{ List []string }

type wrapper struct{ inner }

type Settings struct{ List []string }

var (
	settings      = Settings{List: []string{"a"}}
	arrayed       = struct{ Names [1]string }{}
	sliceArray    = [1][]string{list[:]}
	mapArray      = [1]map[string]bool{table}
	settingsArray = [1]Settings{settings}
)

var (
	SliceList         = []string{"a"}
	ArrayList         = [...]string{"a"}
	KeywordSet        = map[string]bool{"a": true}
	PointerToList     = &list
	DoublePointerList = &listPointer
	Count             = len(list)
	Planted           = struct{ List []string }{List: []string{"a"}}
	Nested            = struct{ Inner struct{ List []string } }{}
	Pointed           = &struct{ List []string }{}
	Embedded          = wrapper{}
	Arrayed           = struct{ Names [1]string }{}
	Hidden            = struct{ list []string }{}
	Linked            = Chain{}
	SelfPointing      PointerLoop
)

func Sliced() []string { return list[:] }

func Shared() Settings { return settings }

func Composite() Settings { return Settings{List: list[:]} }

func CompositeAddr() *Settings { return &Settings{List: list[:]} }

func Table() map[string]bool { return table }

func Field() []string { return held.list }

func Imported() []string { return lib.Shared }

func Indexed() []string { return lists["a"] }

func Dereferenced() map[string]bool { return *pointer }

func Address() *[1]string { return &list }

func DoublePointer() **[1]string { return &listPointer }

func ArrayOfSlices() [1][]string { return sliceArray }

func ArrayOfMaps() [1]map[string]bool { return mapArray }

func ArrayOfStructs() [1]Settings { return settingsArray }

func ArrayOfPointers() [1]*[1]string { return [1]*[1]string{&list} }

func Asserted() []string { return anyList.([]string) }

func MapKey() map[*[1]string]int { return map[*[1]string]int{&list: 1} }

func Converted() []string { return []string(words) }

func Appended() []string { return append(list[:0], "c") }

func ThroughCall() []string { return unexported() }

func ThroughGeneric() []string { return give[int]() }

func ThroughGenericPair() []string { return givePair[int, string]() }

func ThroughMethod() []string { return Holder{}.helper() }

func Several() (int, []string) { return pair() }

func ThroughLocal() []string {
	each := list[:]
	return each
}

func Declared() []string {
	var each = list[:]
	return each
}

func Named() (each []string) {
	each = list[:]
	return
}

func Looked() []string {
	each, _ := lists["a"]
	return each
}

func Taken() []string {
	_, each := pair()
	return each
}

func Ranged() []string {
	for _, each := range lists {
		return each
	}
	return nil
}

func Cycle() []string {
	var each []string
	other := each
	each = other
	each = list[:]
	return each
}

func StructFieldAssign() Settings {
	var out Settings
	out.List = list[:]
	return out
}

func MapIndexAssign() map[string][]string {
	out := map[string][]string{}
	out["k"] = list[:]
	return out
}

func SliceIndexAssign() [][]string {
	out := make([][]string, 1)
	out[0] = list[:]
	return out
}

func TypeSwitched() []string {
	switch value := anyList.(type) {
	case []string:
		return value
	}
	return nil
}

func ThroughGenericMethod() []string { return Generic[int]{}.helper() }

func GenericReturn[T ~[]string]() T { return T(list[:]) }

type StoredArray interface{ ~[1]string }

type GenericHolder[T StoredArray] struct {
	Copy T
	Ref  *T
}

func GenericStoredIface[T StoredArray]() GenericHolder[T] {
	return GenericHolder[T]{Ref: any(&list).(*T)}
}

func StarAssign() *[]string {
	out := new([]string)
	*out = list[:]
	return out
}

func StarFieldAssign() *Settings {
	out := &Settings{}
	(*out).List = list[:]
	return out
}

func AppendElem() [][]string { return append([][]string(nil), list[:]) }

func MapKeyIndexAssign() map[*[1]string]int {
	out := map[*[1]string]int{}
	out[&list] = 1
	return out
}

type AnySettings struct {
	List []string
	Any  any
}

func AnyFieldAssign() AnySettings {
	var out AnySettings
	out.Any = list[:]
	return out
}

func MultiReturnFieldAssign() Settings {
	var out Settings
	_, out.List = pair()
	return out
}

func MultiReturnAnyFieldAssign() AnySettings {
	var out AnySettings
	_, out.Any = pair()
	return out
}

type Holder struct{}

func (Holder) Method() (int, []string) { return 0, list[:] }

type Generic[T any] struct{}

// None below is found.

func (Holder) helper() []string { return list[:] }

func (Generic[T]) helper() []string { return list[:] }

func pair() (int, []string) { return 0, list[:] }

func unexported() []string { return list[:] }

func give[T any]() []string { return list[:] }

func givePair[A, B any]() []string { return list[:] }

func Copied() []string { return append([]string(nil), list[:]...) }

func CopiedElem() []string { return []string{list[0]} }

func CopiedElemIndexed() []string {
	out := make([]string, 1)
	out[0] = list[0]
	return out
}

func RecoverSlice() []string { return recover().([]string) }

func Array() [1]string { return list }

func ArrayOfChains() [1]Chain { return [1]Chain{} }

func Built() Settings { return Settings{List: []string{"a"}} }

func FreshMapKey() map[*[1]string]int { return map[*[1]string]int{new([1]string): 1} }

func AssertedFresh() []string {
	var fresh any = []string{"a"}
	return fresh.([]string)
}

func ArrayInside() struct{ Names [1]string } { return arrayed }

func Received() []string { return <-channel }

func Inner() []string {
	inner := func() []string { return list[:] }
	return inner()
}

func Library() []string { return lib.Fresh() }

func Recursive() []string {
	if len(list) > 1 {
		return Recursive()
	}
	return nil
}

func Ext() []string
`

// TestExportedMutableGlobals_FindsEachCase holds exportedMutableGlobals to
// syntheticMutableGlobals: each way it hands out a mutable global it holds is
// found, and nothing else is.
func TestExportedMutableGlobals_FindsEachCase(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	libraryFile := parseSyntheticFile(t, fset, "lib.go",
		"package lib\n\nvar Shared = []string{\"a\"}\n\nfunc Fresh() []string { return []string{\"a\"} }\n", 0)
	library := typeCheckSyntheticPackage(t, fset, "lib", []*ast.File{libraryFile}, nil, nil, nil)
	file := parseSyntheticFile(t, fset, "planted.go", syntheticMutableGlobals, 0)
	info := &types.Info{
		Types:     map[ast.Expr]types.TypeAndValue{},
		Defs:      map[*ast.Ident]types.Object{},
		Uses:      map[*ast.Ident]types.Object{},
		Implicits: map[ast.Node]types.Object{},
	}
	planted := typeCheckSyntheticPackage(t, fset, "planted", []*ast.File{file}, info, map[string]*types.Package{"lib": library}, nil)
	assert.Equal(t, []string{
		"func Address", "func AnyFieldAssign", "func AppendElem", "func Appended",
		"func ArrayOfMaps", "func ArrayOfPointers", "func ArrayOfSlices",
		"func ArrayOfStructs", "func Asserted", "func Composite",
		"func CompositeAddr", "func Converted", "func Cycle", "func Declared",
		"func Dereferenced", "func DoublePointer", "func Field", "func GenericReturn",
		"func GenericStoredIface", "func Holder.Method", "func Imported", "func Indexed",
		"func Looked", "func MapIndexAssign", "func MapKey", "func MapKeyIndexAssign",
		"func MultiReturnAnyFieldAssign", "func MultiReturnFieldAssign", "func Named",
		"func Ranged", "func Several", "func Shared", "func SliceIndexAssign",
		"func Sliced", "func StarAssign", "func StarFieldAssign",
		"func StructFieldAssign", "func Table", "func Taken", "func ThroughCall",
		"func ThroughGeneric", "func ThroughGenericMethod", "func ThroughGenericPair",
		"func ThroughLocal", "func ThroughMethod", "func TypeSwitched", "var ArrayList",
		"var Arrayed", "var DoublePointerList", "var Embedded", "var KeywordSet",
		"var Nested", "var Planted", "var Pointed", "var PointerToList", "var SliceList",
	}, exportedMutableGlobalNames(exportedMutableGlobals(&decls.Package{Types: planted, Info: info, Syntax: []*ast.File{file}, Fset: fset})))
}

// exportedMutableGlobalNames returns the name of each of shared.
func exportedMutableGlobalNames(shared []exportedMutableGlobal) []string {
	names := make([]string, len(shared))
	for i, item := range shared {
		names[i] = item.name
	}
	return names
}

// exportedMutableGlobal is one symbol a package exports that hands out a
// mutable global it holds: what it is ("var Name", "func Name") and where it is
// declared.
type exportedMutableGlobal struct {
	name string
	pos  token.Pos
}

// exportedMutableGlobals returns, sorted by name, what loadedPackage exports
// that hands out mutable package-level state: each package-level variable of a
// mutable container type (listType), and each function or method a result of
// which is package-level storage (sharedReader.result).
func exportedMutableGlobals(loadedPackage *decls.Package) []exportedMutableGlobal {
	var found []exportedMutableGlobal
	for variable := range loadedPackage.Objects[*types.Var]() {
		if variable.Exported() && listType(variable.Type(), true) {
			found = append(found, exportedMutableGlobal{"var " + variable.Name(), variable.Pos()})
		}
	}
	reader := &sharedReader{info: loadedPackage.Info, declarations: map[*types.Func]*ast.FuncDecl{}, assigned: map[*types.Var][]assignment{}}
	for _, file := range loadedPackage.Syntax {
		for _, declaration := range file.Decls {
			if function, ok := declaration.(*ast.FuncDecl); ok && function.Body != nil {
				if object, ok := reader.info.Defs[function.Name].(*types.Func); ok {
					reader.declarations[object] = function
				}
				reader.record(function.Body)
			}
		}
	}
	shares := func(function *types.Func) bool {
		results := function.Signature().Results()
		for i := range results.Len() {
			reader.followed = map[any]bool{}
			if listType(results.At(i).Type(), false) && reader.result(function, i) {
				return true
			}
		}
		return false
	}
	for function, declaration := range reader.declarations {
		if function.Exported() && shares(function) {
			name := declaration.Name.Name
			if declaration.Recv != nil {
				name = types.ExprString(declaration.Recv.List[0].Type) + "." + name
			}
			found = append(found, exportedMutableGlobal{"func " + name, declaration.Pos()})
		}
	}
	slices.SortFunc(found, func(a, b exportedMutableGlobal) int { return strings.Compare(a.name, b.name) })
	return found
}

// listType reports whether a value of type held shares a list it points at: a
// slice, a map, an array where stored holds or whose elements share a list, a
// struct with such a field another package can reach, a type parameter whose
// constraint admits one, or any pointer chain to one. Seen types bound cycles.
func listType(held types.Type, stored bool) bool {
	checker := listChecker{
		seenStructs:    map[structRead]bool{},
		seenPointers:   map[*types.Pointer]bool{},
		seenInterfaces: map[interfaceRead]bool{},
	}
	return checker.shares(held, stored)
}

// structRead pairs a struct type with whether its storage is held in place.
type structRead struct {
	structure *types.Struct
	stored    bool
}

// interfaceRead pairs an interface type with whether its storage is held in place.
type interfaceRead struct {
	interfaceType *types.Interface
	stored        bool
}

// listChecker tracks visited types across one listType check.
type listChecker struct {
	seenStructs    map[structRead]bool
	seenPointers   map[*types.Pointer]bool
	seenInterfaces map[interfaceRead]bool
}

// shares reports whether held shares a list, unwrapping any pointer chain.
func (c *listChecker) shares(held types.Type, stored bool) bool {
	for pointer, ok := held.Underlying().(*types.Pointer); ok; pointer, ok = held.Underlying().(*types.Pointer) {
		if c.seenPointers[pointer] {
			return false
		}
		c.seenPointers[pointer] = true
		held, stored = pointer.Elem(), true
	}
	switch value := held.Underlying().(type) {
	case *types.Slice, *types.Map:
		return true
	case *types.Array:
		return stored || c.shares(value.Elem(), false)
	case *types.Struct:
		return c.structShares(value, stored)
	case *types.Interface:
		return c.interfaceShares(value, stored)
	default:
		return false
	}
}

// interfaceShares reports whether any type-set term of interfaceType shares a
// list.
func (c *listChecker) interfaceShares(interfaceType *types.Interface, stored bool) bool {
	key := interfaceRead{interfaceType, stored}
	if c.seenInterfaces[key] {
		return false
	}
	c.seenInterfaces[key] = true
	for embedded := range interfaceType.EmbeddedTypes() {
		if union, ok := embedded.(*types.Union); ok {
			for term := range union.Terms() {
				if c.shares(term.Type(), stored) {
					return true
				}
			}
			continue
		}
		if c.shares(embedded, stored) {
			return true
		}
	}
	return false
}

// structShares reports whether any exported or embedded field of structure
// shares a list.
func (c *listChecker) structShares(structure *types.Struct, stored bool) bool {
	key := structRead{structure, stored}
	if c.seenStructs[key] {
		return false
	}
	c.seenStructs[key] = true
	for field := range structure.Fields() {
		if (field.Exported() || field.Embedded()) && c.shares(field.Type(), stored) {
			return true
		}
	}
	return false
}

// assignment is one value a local variable is assigned: value, or where value
// is a call whose results several variables take, its result at index.
type assignment struct {
	value ast.Expr
	index int
}

// resultOf is one result of a function, the one at index.
type resultOf struct {
	function *types.Func
	index    int
}

// sharedReader reads whether a value is storage a package-level variable
// holds, through the functions the package declares and the values assigned
// each local variable. followed records each local and result read, so each is
// read once, which bounds the walk.
type sharedReader struct {
	info         *types.Info
	declarations map[*types.Func]*ast.FuncDecl
	assigned     map[*types.Var][]assignment
	followed     map[any]bool
}

// record records each value body assigns a variable, a closure's included: by
// an assignment (including field, map-element, slice-element, and dereference
// mutations), a declaration, a range, or a type switch binding.
func (r *sharedReader) record(body *ast.BlockStmt) {
	pair := func(targets, values []ast.Expr) {
		for i, target := range targets {
			name, unwrapped := unwrapTarget(target)
			if name == nil {
				continue
			}
			variable, isVariable := r.info.ObjectOf(name).(*types.Var)
			if !isVariable {
				continue
			}
			if unwrapped {
				r.recordIndexKeys(target, variable)
			}
			switch {
			case len(values) == len(targets):
				if !unwrapped || r.assignsList(target, values[i], 0) {
					r.assigned[variable] = append(r.assigned[variable], assignment{values[i], 0})
				}
			case len(values) == 1:
				if !unwrapped || r.assignsList(target, values[0], i) {
					r.assigned[variable] = append(r.assigned[variable], assignment{values[0], i})
				}
			}
		}
	}
	ast.Inspect(body, func(node ast.Node) bool {
		switch statement := node.(type) {
		case *ast.AssignStmt:
			pair(statement.Lhs, statement.Rhs)
		case *ast.ValueSpec:
			names := make([]ast.Expr, 0, len(statement.Names))
			for _, name := range statement.Names {
				names = append(names, name)
			}
			pair(names, statement.Values)
		case *ast.RangeStmt:
			pair([]ast.Expr{statement.Key, statement.Value}, []ast.Expr{statement.X, statement.X})
		case *ast.TypeSwitchStmt:
			r.recordTypeSwitch(statement)
		default:
		}
		return true
	})
}

// unwrapTarget strips selector, index, and dereference steps from target to
// find its base identifier, reporting whether any step was stripped.
func unwrapTarget(target ast.Expr) (*ast.Ident, bool) {
	unwrapped := false
	for {
		switch expression := ast.Unparen(target).(type) {
		case *ast.SelectorExpr:
			target, unwrapped = expression.X, true
		case *ast.IndexExpr:
			target, unwrapped = expression.X, true
		case *ast.StarExpr:
			target, unwrapped = expression.X, true
		case *ast.Ident:
			return expression, unwrapped
		default:
			return nil, false
		}
	}
}

// assignsList reports whether assigning result index of value into target
// writes a list-typed value (so copying an immutable scalar element does not
// mark a freshly allocated container).
func (r *sharedReader) assignsList(target, value ast.Expr, index int) bool {
	if targetType := r.info.TypeOf(target); targetType != nil && listType(targetType, false) {
		return true
	}
	valueType := r.info.TypeOf(value)
	if tuple, ok := valueType.(*types.Tuple); ok && index < tuple.Len() {
		valueType = tuple.At(index).Type()
	}
	return valueType != nil && listType(valueType, false)
}

// recordIndexKeys records any list-typed map key inserted through a target's
// index chain onto variable.
func (r *sharedReader) recordIndexKeys(target ast.Expr, variable *types.Var) {
	for current := ast.Unparen(target); ; {
		switch expression := current.(type) {
		case *ast.SelectorExpr:
			current = ast.Unparen(expression.X)
		case *ast.StarExpr:
			current = ast.Unparen(expression.X)
		case *ast.IndexExpr:
			if containerType := r.info.TypeOf(expression.X); containerType != nil {
				if _, isMap := containerType.Underlying().(*types.Map); isMap {
					if keyType := r.info.TypeOf(expression.Index); keyType != nil && listType(keyType, false) {
						r.assigned[variable] = append(r.assigned[variable], assignment{expression.Index, 0})
					}
				}
			}
			current = ast.Unparen(expression.X)
		default:
			return
		}
	}
}

// recordTypeSwitch records the switched expression on each implicit case
// variable of statement.
func (r *sharedReader) recordTypeSwitch(statement *ast.TypeSwitchStmt) {
	guard, ok := statement.Assign.(*ast.AssignStmt)
	if !ok || len(guard.Rhs) != 1 || statement.Body == nil {
		return
	}
	switched := guard.Rhs[0]
	for _, entry := range statement.Body.List {
		clause, isClause := entry.(*ast.CaseClause)
		if !isClause {
			continue
		}
		if variable, isVar := r.info.Implicits[clause].(*types.Var); isVar {
			r.assigned[variable] = append(r.assigned[variable], assignment{switched, 0})
		}
	}
}

// result reports whether a return of function, not a closure's, gives its
// result at index storage a package-level variable holds: a bare return its
// named result, and a return of one call that call's result. A function the
// package does not declare gives none.
func (r *sharedReader) result(function *types.Func, index int) bool {
	declaration, declared := r.declarations[function]
	if !declared || r.followed[resultOf{function, index}] {
		return false
	}
	r.followed[resultOf{function, index}] = true
	shared := false
	ast.Inspect(declaration.Body, func(node ast.Node) bool {
		returned, isReturn := node.(*ast.ReturnStmt)
		_, closure := node.(*ast.FuncLit)
		switch {
		case shared || closure:
			return false
		case !isReturn:
		case len(returned.Results) == 0:
			shared = r.variable(function.Signature().Results().At(index))
		case len(returned.Results) > index:
			shared = r.storage(returned.Results[index])
		default:
			shared = r.called(returned.Results[0], index)
		}
		return true
	})
	return shared
}

// storage reports whether expression is storage a package-level variable of
// any package holds: the variable, a field, an index, a slice, an address or
// the pointee of one, a type assertion of one, a composite literal embedding
// such a list-typed element or map key, a conversion of one, a builtin's first
// argument or an append call's list-typed element arguments, or a result of a
// function the package declares.
func (r *sharedReader) storage(expression ast.Expr) bool {
	switch value := ast.Unparen(expression).(type) {
	case *ast.Ident:
		variable, ok := r.info.Uses[value].(*types.Var)
		return ok && r.variable(variable)
	case *ast.SelectorExpr:
		return r.storage(value.Sel) || r.storage(value.X)
	case *ast.IndexExpr:
		return r.storage(value.X)
	case *ast.SliceExpr:
		return r.storage(value.X)
	case *ast.StarExpr:
		return r.storage(value.X)
	case *ast.TypeAssertExpr:
		return r.storage(value.X)
	case *ast.UnaryExpr:
		return value.Op == token.AND && r.storage(value.X)
	case *ast.CompositeLit:
		return r.compositeStorage(value)
	case *ast.CallExpr:
		if called := r.info.Types[value.Fun]; called.IsType() || called.IsBuiltin() {
			if len(value.Args) == 0 {
				return false
			}
			if r.storage(value.Args[0]) {
				return true
			}
			return called.IsBuiltin() && r.isAppendCall(value.Fun) && r.appendedListStorage(value)
		}
		return r.called(value, 0)
	default:
		return false
	}
}

// isAppendCall reports whether fun resolves to the predeclared append builtin.
func (r *sharedReader) isAppendCall(fun ast.Expr) bool {
	ident, ok := ast.Unparen(fun).(*ast.Ident)
	if !ok {
		return false
	}
	builtin, isBuiltin := r.info.Uses[ident].(*types.Builtin)
	return isBuiltin && builtin.Name() == "append"
}

// appendedListStorage reports whether any appended element argument of an
// append call embeds list-typed package-level storage, unwrapping slice element
// types for variadic ... arguments so copying scalar elements stays clean.
func (r *sharedReader) appendedListStorage(call *ast.CallExpr) bool {
	if call.Ellipsis.IsValid() && len(call.Args) == 2 {
		arg := call.Args[1]
		argType := r.info.TypeOf(arg)
		if argType == nil {
			return false
		}
		sliceType, isSlice := argType.Underlying().(*types.Slice)
		return isSlice && listType(sliceType.Elem(), false) && r.storage(arg)
	}
	return slices.ContainsFunc(call.Args[1:], r.listStorage)
}

// compositeStorage reports whether literal embeds a list-typed element from
// package-level storage, checking both keys and values of map literals.
func (r *sharedReader) compositeStorage(literal *ast.CompositeLit) bool {
	literalType := r.info.TypeOf(literal)
	isMap := false
	if literalType != nil {
		_, isMap = literalType.Underlying().(*types.Map)
	}
	for _, element := range literal.Elts {
		if keyValue, ok := element.(*ast.KeyValueExpr); ok {
			if isMap && r.listStorage(keyValue.Key) {
				return true
			}
			element = keyValue.Value
		}
		if r.listStorage(element) {
			return true
		}
	}
	return false
}

// listStorage reports whether expression has a list type and refers to
// package-level storage.
func (r *sharedReader) listStorage(expression ast.Expr) bool {
	expressionType := r.info.TypeOf(expression)
	return expressionType != nil && listType(expressionType, false) && r.storage(expression)
}

// called reports whether expression calls, by name (including instantiated
// generic functions and methods), a function the package declares whose result
// at index is storage a package-level variable holds.
func (r *sharedReader) called(expression ast.Expr, index int) bool {
	call, isCall := ast.Unparen(expression).(*ast.CallExpr)
	if !isCall {
		return false
	}
	calleeExpr := ast.Unparen(call.Fun)
	switch indexed := calleeExpr.(type) {
	case *ast.IndexExpr:
		calleeExpr = ast.Unparen(indexed.X)
	case *ast.IndexListExpr:
		calleeExpr = ast.Unparen(indexed.X)
	}
	var name *ast.Ident
	switch function := calleeExpr.(type) {
	case *ast.Ident:
		name = function
	case *ast.SelectorExpr:
		name = function.Sel
	default:
		return false
	}
	callee, ok := r.info.Uses[name].(*types.Func)
	return ok && r.result(callee.Origin(), index)
}

// variable reports whether variable is one a package scope declares, or a
// local one assigned storage such a variable holds.
func (r *sharedReader) variable(variable *types.Var) bool {
	if variable.Parent() == variable.Pkg().Scope() {
		return true
	}
	if r.followed[variable] {
		return false
	}
	r.followed[variable] = true
	return slices.ContainsFunc(r.assigned[variable], func(assigned assignment) bool {
		if assigned.index == 0 {
			return r.storage(assigned.value)
		}
		return r.called(assigned.value, assigned.index)
	})
}
