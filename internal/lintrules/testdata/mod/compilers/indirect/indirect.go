// Package indirect is a compiler that reaches ir only through
// compilers/compile, as a lowering package can: the rules find ir's types
// through that import, so what it builds of them draws all the same.
package indirect

import "github.com/dexpace/morphic/compilers/compile"

// Indirect fills a name channel and spells an ID without importing ir.
func Indirect() bool {
	n := compile.NamingHint("a")
	n.Hint = "b"                                                            // want "namechannels: ir.Naming.Hint is filled by something other than a call into ir or compilers/compile; use ir.NamingFor, compile.NamingHint or ir.CanonicalWords"
	return compile.OperationID(compile.Space("x"), "/p") == "operation/x/p" // want "idderivations: spells an ir.OperationID as a constant outside compilers/compile; derive it with compile.OperationID(space, path)"
}
