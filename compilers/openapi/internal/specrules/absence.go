// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
)

// EquatesToAbsence reports whether value, written under the keyword name in a
// schema r reads, holds the value JSON Schema or OpenAPI equates with the
// keyword's absence, in a dialect defining that keyword
// (docs/compilers/openapi.md#null-keywords): a flag false (Validation 2020-12
// §9.3, §9.4), a count floor 0, an empty `required` where the dialect admits
// one, at 3.0 a false `nullable` or boolean exclusive bound, and an empty
// `pattern`, which matches every string. An applicator never is, nor `format`,
// an annotation whose value is collected.
func (r SchemaRules) EquatesToAbsence(name string, value *yaml.Node) bool {
	if slot, _ := r.Slot(name); slot == SlotUnknown || WritesNull(value) {
		return false
	}
	node := nodeview.Deref(value)
	switch name {
	case "readOnly", "writeOnly", "deprecated", "uniqueItems", "nullable":
		return writesFalse(node)
	case "exclusiveMinimum", "exclusiveMaximum":
		return r.Takes(name, Boolean) && writesFalse(node)
	case "minLength", "minItems", "minProperties":
		return writesZero(node)
	case "required":
		return node != nil && node.Kind == yaml.SequenceNode && len(node.Content) == 0 && r.AdmitsEmptyList(name)
	case "pattern":
		return node != nil && node.Kind == yaml.ScalarNode && node.ShortTag() == "!!str" && node.Value == ""
	default:
		return false
	}
}

// ReadsValue reports whether value, written under the keyword name in a schema
// r reads, says something of the instance as a key's value does
// (ValueIsRead), r saying whether it defines the keyword and whether its
// value equates with its absence.
func (r SchemaRules) ReadsValue(name string, value *yaml.Node) bool {
	slot, _ := r.Slot(name)
	return ValueIsRead(name, slot != SlotUnknown, WritesNull(value), r.EquatesToAbsence(name, value))
}

// ValueIsRead reports whether the value of a key named name is read, given
// whether the rows define the keyword, whether the value is null and whether
// it equates with the keyword's absence: none so equated, which says nothing,
// and any other but a null, which is read only where the keyword holds an
// instance, as const, default and example do, or where the rows define no
// keyword of that name, whose null is a value
// (docs/compilers/openapi.md#null-keywords).
func ValueIsRead(name string, defined, null, equatesToAbsence bool) bool {
	switch {
	case equatesToAbsence:
		return false
	case !null, !defined:
		return true
	default:
		return name == "const" || name == "default" || name == "example"
	}
}

// WritesNull reports whether value, its alias followed, is a null.
func WritesNull(value *yaml.Node) bool {
	value = nodeview.Deref(value)
	return value != nil && value.Kind == yaml.ScalarNode && value.ShortTag() == "!!null"
}

// writesFalse reports whether node is the boolean false.
func writesFalse(node *yaml.Node) bool {
	if node == nil || node.Kind != yaml.ScalarNode || node.ShortTag() != "!!bool" {
		return false
	}
	value, err := strconv.ParseBool(node.Value)
	return err == nil && !value
}

// writesZero reports whether node is a number equal to zero, however written:
// `0`, `-0`, `0.0` or `0e3`.
func writesZero(node *yaml.Node) bool {
	if node == nil || node.Kind != yaml.ScalarNode {
		return false
	}
	switch node.ShortTag() {
	case "!!int":
		value, err := strconv.ParseInt(node.Value, 0, 64)
		return err == nil && value == 0
	case "!!float":
		mantissa, _, _ := strings.Cut(strings.ToLower(strings.TrimLeft(node.Value, "+-")), "e")
		return strings.ContainsRune(mantissa, '0') && strings.Trim(mantissa, "0.") == ""
	default:
		return false
	}
}
