// Package compilerkit stands for the framework, where every rule's subject is
// allowed: it owns the registry and the grammars.
package compilerkit

import (
	"net/url"

	"github.com/dexpace/morphic/ir"
)

// AnyID is an ID the framework spells, which a compiler may name.
const AnyID ir.TypeID = "type/compile/any"

// Untyped is a string the framework declares, which a compiler may not make an
// ID of.
const Untyped = "type/compile/untyped"

// Framework builds, writes, spells and names, which draws nothing but the
// fragment decoding, which the framework is not excused.
func Framework(doc *ir.Document, name string) (ir.Naming, error) {
	reg := ir.TypeRegistry{}
	reg[ir.TypeID(name)] = nil
	reg["type/compile/any"] = nil
	doc.Types = reg
	_, err := url.QueryUnescape(name) // want "reffragmentdecode: url.QueryUnescape reads a $ref fragment otherwise than refuri.Pointer; use refuri.Pointer"
	return ir.Naming{Source: name, Canonical: name, Hint: name}, err
}
