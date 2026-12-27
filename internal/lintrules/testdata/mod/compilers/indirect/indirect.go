// Package indirect is a compiler that reaches ir only through
// compilers/compilerkit, as a lowering package can: the rules find ir's types
// through that import, so what it builds of them draws all the same.
package indirect

import "github.com/dexpace/morphic/compilers/compilerkit"

// Indirect fills a name channel and spells an ID without importing ir.
func Indirect() bool {
	n := compilerkit.NamingHint("a")
	n.Hint = "b"                                                                    // want "namingfields: ir.Naming.Hint is filled by something other than a call into ir or compilers/compilerkit; use ir.NamingFor, compilerkit.NamingHint or ir.CanonicalWords"
	return compilerkit.OperationID(compilerkit.Space("x"), "/p") == "operation/x/p" // want "idderivations: spells an ir.OperationID as a constant outside compilers/compilerkit; derive it with compilerkit.OperationID(space, path)"
}
