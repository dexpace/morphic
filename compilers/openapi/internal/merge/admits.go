// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import "github.com/dexpace/morphic/ir"

// admitsFormat reports whether value is a value of the string format named
// format, and whether the compiler holds that format's grammar at all, which
// the name alone decides. It holds one for a format the table pairs with no
// kind: time, RFC 3339's full-time, whose offset the time kind does not hold
// (docs/ir/primitives.md#offsets). A format the table pairs with a kind is
// judged as that kind, by ir.PrimitiveAdmits.
func admitsFormat(format string, value ir.Value) (admits, held bool) {
	switch format {
	case "time":
		return value.Kind == ir.ValueString && ir.ParsesRFC3339(value.String, ir.RFC3339FullTime), true
	default:
		return false, false
	}
}
