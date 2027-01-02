package graphql

import (
	"github.com/dexpace/morphic/compilers/compilerkit"
	frame "github.com/dexpace/morphic/internal/lintrules/testdata/mod/compilers/compilerkit"
	"github.com/dexpace/morphic/ir"
	irx "github.com/dexpace/morphic/ir"
)

const anyTypeID ir.TypeID = "type/graphql/any" // want "idderivations: spells an ir.TypeID as a constant outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"

const aliasedID irx.OperationID = "o/aliased" // want "idderivations: spells an ir.OperationID as a constant outside compilers/compilerkit; derive it with compilerkit.OperationID(space, path)"

const untyped = "type/graphql/untyped"

const gluedConst ir.TypeID = "type/" + "graphql" // want "idderivations: glues an ir.TypeID together outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"

const fixedSpace compilerkit.Space = "graphql"

const untypedSpace = "graphql"

const gluedSpace compilerkit.Space = "graph" + "ql" // want "idderivations: builds a compilerkit.Space from something other than one string literal; a namespace is a literal, or the path glued onto it loses its separator"

var keptA, keptB compilerkit.Space = `alpha`, "beta"

var copied compilerkit.Space = fixedSpace

// typeID names ir.TypeID otherwise.
type typeID = ir.TypeID

func lookupType(ir.TypeID) {}

// as converts to its type parameter, which an ID or compilerkit.Space satisfies.
func as[T ~string](s string) T {
	return T(s) // want "idderivations: builds a value of the type parameter T, which an ir ID or a compilerkit.Space satisfies, outside compilers/compilerkit; derive each ID with the compilerkit function of its kind, such as compilerkit.TypeID(space, path), and take it as an argument"
}

// glue joins two values of its type parameter.
func glue[T ~string](a, b T) T {
	return a + b // want "idderivations: builds a value of the type parameter T, which an ir ID or a compilerkit.Space satisfies, outside compilers/compilerkit; derive each ID with the compilerkit function of its kind, such as compilerkit.TypeID(space, path), and take it as an argument"
}

// extend glues onto a value of its type parameter in place.
func extend[T ~string](t T) T {
	t += "/x" // want "idderivations: builds a value of the type parameter T, which an ir ID or a compilerkit.Space satisfies, outside compilers/compilerkit; derive each ID with the compilerkit function of its kind, such as compilerkit.TypeID(space, path), and take it as an argument"
	return t
}

// spell spells a value of its type parameter as a constant.
func spell[T ~string]() T {
	return "type/graphql/generic" // want "idderivations: builds a value of the type parameter T, which an ir ID or a compilerkit.Space satisfies, outside compilers/compilerkit; derive each ID with the compilerkit function of its kind, such as compilerkit.TypeID(space, path), and take it as an argument"
}

// operationID converts to a type parameter only an ID satisfies.
func operationID[T interface{ ir.OperationID }](s string) T {
	return T(s) // want "idderivations: builds a value of the type parameter T, which an ir ID or a compilerkit.Space satisfies, outside compilers/compilerkit; derive each ID with the compilerkit function of its kind, such as compilerkit.TypeID(space, path), and take it as an argument"
}

// namespace converts to a type parameter only compilerkit.Space satisfies.
func namespace[S interface{ compilerkit.Space }](s string) S {
	return S(s) // want "idderivations: builds a value of the type parameter S, which an ir ID or a compilerkit.Space satisfies, outside compilers/compilerkit; derive each ID with the compilerkit function of its kind, such as compilerkit.TypeID(space, path), and take it as an argument"
}

// blank, same and number build nothing an ID can be: an empty constant, a
// value already of the type parameter, and one no ID satisfies.
func blank[T ~string]() T    { return "" }
func same[T ~string](t T) T  { return T(t) }
func number[N ~int](i int) N { return N(i) }

func plantIDs(doc *ir.Document, pointer string, existing ir.OperationID, s compilerkit.Space) ir.TypeID {
	_ = ir.TypeID("type/graphql" + pointer)     // want "idderivations: converts a value to ir.TypeID outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	_ = ir.PropertyID(pointer)                  // want "idderivations: converts a value to ir.PropertyID outside compilers/compilerkit; derive it with compilerkit.PropertyID(space, path)"
	_ = irx.EnumMemberID(pointer)               // want "idderivations: converts a value to ir.EnumMemberID outside compilers/compilerkit; derive it with compilerkit.EnumMemberID(space, path)"
	_ = ir.OperationID(existing)                // want "idderivations: converts a value to ir.OperationID outside compilers/compilerkit; derive it with compilerkit.OperationID(space, path)"
	_ = ir.ChannelID(pointer)                   // want "idderivations: converts a value to ir.ChannelID outside compilers/compilerkit; compilers/compilerkit has no function for ir.ChannelID yet; add one there rather than building it here"
	_ = ir.MessageID(pointer)                   // want "idderivations: converts a value to ir.MessageID outside compilers/compilerkit; compilers/compilerkit has no function for ir.MessageID yet; add one there rather than building it here"
	_ = typeID(pointer)                         // want "idderivations: converts a value to ir.TypeID outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	_ = ir.TypeRef{Target: "type/graphql/ref"}  // want "idderivations: spells an ir.TypeID as a constant outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	_ = doc.Types["type/graphql/key"]           // want "idderivations: spells an ir.TypeID as a constant outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	lookupType("type/graphql/arg")              // want "idderivations: spells an ir.TypeID as a constant outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	var fromUntyped ir.TypeID = untyped         // want "idderivations: spells an ir.TypeID as a constant outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	var fromFramework ir.TypeID = frame.Untyped // want "idderivations: spells an ir.TypeID as a constant outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	var aliasedType typeID = "type/graphql/a"   // want "idderivations: spells an ir.TypeID as a constant outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	parent := fromUntyped + "/items"            // want "idderivations: glues an ir.TypeID together outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	parent += "/0"                              // want "idderivations: glues an ir.TypeID together outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	switch parent {
	case "type/graphql/case": // want "idderivations: spells an ir.TypeID as a constant outside compilers/compilerkit; derive it with compilerkit.TypeID(space, path)"
	}
	_ = compilerkit.Space(pointer)                                        // want "idderivations: builds a compilerkit.Space from something other than one string literal; a namespace is a literal, or the path glued onto it loses its separator"
	_ = compilerkit.Space('A')                                            // want "idderivations: builds a compilerkit.Space from something other than one string literal; a namespace is a literal, or the path glued onto it loses its separator"
	_ = compilerkit.Space(rune(65))                                       // want "idderivations: builds a compilerkit.Space from something other than one string literal; a namespace is a literal, or the path glued onto it loses its separator"
	_ = compilerkit.OperationID(compilerkit.Space("graphql"+pointer), "") // want "idderivations: builds a compilerkit.Space from something other than one string literal; a namespace is a literal, or the path glued onto it loses its separator"
	_ = compilerkit.OperationID(untypedSpace, pointer)                    // want "idderivations: builds a compilerkit.Space from something other than one string literal; a namespace is a literal, or the path glued onto it loses its separator"
	_ = compilerkit.OperationID("graph"+"ql", pointer)                    // want "idderivations: builds a compilerkit.Space from something other than one string literal; a namespace is a literal, or the path glued onto it loses its separator"
	s += "/x"                                                             // want "idderivations: builds a compilerkit.Space from something other than one string literal; a namespace is a literal, or the path glued onto it loses its separator"

	_ = compilerkit.OperationID(fixedSpace, pointer)
	_ = compilerkit.OperationID(compilerkit.Space("graphql"), pointer)
	_ = compilerkit.OperationID("graphql", pointer)
	_ = compilerkit.OperationID(("graphql"), pointer)
	_ = compilerkit.Space(("graphql"))
	_ = compilerkit.OperationID(s, pointer)
	_ = as[ir.TypeID](pointer)
	if existing == "" || doc.Types[anyTypeID] == nil || doc.Types[frame.AnyID] == nil {
		return ""
	}
	_, _, _ = keptA, keptB, copied
	_, _, _, _ = aliasedID, gluedConst, gluedSpace, fromFramework
	return aliasedType
}
