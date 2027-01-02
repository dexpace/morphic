// Package plain is a compiler reaching neither ir nor compilers/compilerkit. It
// builds and spells their look-alikes, which draws nothing: the rules read
// what a name resolves to, not how it is spelled.
package plain

import (
	"github.com/dexpace/morphic/internal/lintrules/testdata/mod/lookalike/compilerkit"
	"github.com/dexpace/morphic/internal/lintrules/testdata/mod/lookalike/ir"
)

// Lookalikes builds each from name.
func Lookalikes(name string) (ir.TypeRegistry, ir.OperationID, compilerkit.Space, ir.Naming) {
	reg := ir.TypeRegistry{}
	reg[name] = 1
	n := ir.Naming{Canonical: name}
	n.Hint = name
	return reg, ir.OperationID(name), compilerkit.Space(name + "x"), n
}
