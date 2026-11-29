// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package statement

import (
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// equatesToAbsence reports whether key, written in a schema rules read, holds
// the value JSON Schema or OpenAPI equates with its keyword's absence, in a
// dialect defining that keyword (docs/compilers/openapi.md#null-keywords): a
// flag false (Validation 2020-12 §9.3, §9.4), a count floor 0, an empty
// `required` where the dialect admits one, at 3.0 a false `nullable` or
// boolean exclusive bound, and an empty `pattern`, which matches every string.
// An applicator never is, nor `format`, an annotation whose value is
// collected.
func equatesToAbsence(key Key, rules specrules.SchemaRules) bool {
	if !key.Defined() || key.Null {
		return false
	}
	node := nodeview.Deref(key.Node)
	switch key.Name {
	case "readOnly", "writeOnly", "deprecated", "uniqueItems", "nullable":
		return writesFalse(node)
	case "exclusiveMinimum", "exclusiveMaximum":
		return rules.Takes(key.Name, specrules.Boolean) && writesFalse(node)
	case "minLength", "minItems", "minProperties":
		return writesZero(node)
	case "required":
		return node != nil && node.Kind == yaml.SequenceNode && len(node.Content) == 0 && rules.AdmitsEmptyList(key.Name)
	case "pattern":
		return node != nil && node.Kind == yaml.ScalarNode && node.ShortTag() == "!!str" && node.Value == ""
	default:
		return false
	}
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
