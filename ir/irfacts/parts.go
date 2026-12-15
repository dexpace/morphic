// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import "github.com/dexpace/morphic/ir"

// typeParts is what one type names, by what each named type is to a value of it
// (docs/ir/derived-facts.md): held, the types of the values it holds, encoded
// ones included; composed, those whose members it includes; alias, the type a
// scalar names; and args, its properties' field arguments, which a client
// writes to select a field.
//
// A discriminator, a default or example value, an encoding's wire type, a
// template argument and an availability record name types too, but none puts a
// value of that type in a value of this one, so none is a part.
type typeParts struct {
	held     []ir.TypeID
	composed []ir.TypeID
	alias    ir.TypeID
	args     []ir.TypeID
}

// read replaces p with the parts of typeDef, keeping the storage of its slices.
// A nil or typed-nil typeDef has none.
func (p *typeParts) read(typeDef ir.TypeDef) {
	p.held, p.composed, p.args, p.alias = p.held[:0], p.composed[:0], p.args[:0], ""
	if ir.IsNilTypeDef(typeDef) {
		return
	}
	switch node := typeDef.(type) {
	case *ir.Model:
		p.model(node)
	case *ir.Union:
		for i := range node.Variants {
			p.held = appendTarget(p.held, node.Variants[i].Type.Target)
		}
	case *ir.List:
		p.held = appendDecoded(appendTarget(p.held, node.ElementType.Target), node.Encoding)
	case *ir.MapT:
		p.held = appendTarget(appendRef(p.held, node.Key), node.Value.Target)
	case *ir.Tuple:
		p.held = appendRef(appendRefs(p.held, node.ElementTypes), node.Rest)
	case *ir.Scalar:
		if node.Base != nil {
			p.alias = node.Base.Target
		}
		p.held = appendDecoded(p.held, node.Encoding)
	case *ir.Primitive, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// Primitive, Enum, Literal, External and Any name no type a value holds.
	default:
	}
}

// model reads a model's parts: its properties, what their encodings decode to
// and their field arguments, its catch-all's value, key and patterns, and its
// Base, Implements and Mixins.
func (p *typeParts) model(model *ir.Model) {
	for i := range model.Properties {
		property := &model.Properties[i]
		p.held = appendDecoded(appendTarget(p.held, property.Type.Target), property.Encoding)
		for j := range property.Args {
			p.args = appendDecoded(appendTarget(p.args, property.Args[j].Type.Target), property.Args[j].Encoding)
		}
	}
	if extra := model.AdditionalProperties; extra != nil {
		p.held = appendRef(appendRef(p.held, extra.Value), extra.Key)
		for i := range extra.Patterns {
			p.held = appendTarget(p.held, extra.Patterns[i].Value.Target)
		}
	}
	p.composed = appendRefs(appendRef(p.composed, model.Base), model.Implements)
	p.composed = appendRefs(p.composed, model.Mixins)
}

// appendTarget appends id unless it is empty, which names no type.
func appendTarget(dst []ir.TypeID, id ir.TypeID) []ir.TypeID {
	if id == "" {
		return dst
	}
	return append(dst, id)
}

// appendRef appends the target of typeRef, if there is a reference at all.
func appendRef(dst []ir.TypeID, typeRef *ir.TypeRef) []ir.TypeID {
	if typeRef == nil {
		return dst
	}
	return appendTarget(dst, typeRef.Target)
}

// appendDecoded appends the type encoding says an encoded value holds once
// decoded, if there is an encoding and it says one.
func appendDecoded(dst []ir.TypeID, encoding *ir.Encoding) []ir.TypeID {
	if encoding == nil {
		return dst
	}
	return appendRef(dst, encoding.Schema)
}

// appendRefs appends the target of each reference in rs.
func appendRefs(dst []ir.TypeID, rs []ir.TypeRef) []ir.TypeID {
	for i := range rs {
		dst = appendTarget(dst, rs[i].Target)
	}
	return dst
}
