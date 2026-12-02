// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchstate"
)

// checkDuplicateMemberIDs reports an enum that gives two members one ID.
//
// A member is identified by its value in its enum, and a repeated value's ID ends
// in its occurrence number, so a compiler following docs/ir/enums.md never
// trips this. A document that does has two members an emitter cannot tell
// apart, which is what keying collision resolution by ID
// (docs/emitters/refine/naming.md) rests on not happening. Every enum is read
// through the same map, so none costs one of its own.
func checkDuplicateMemberIDs(doc *ir.Document, live []ir.TypeID) []ir.Diagnostic {
	var diags []ir.Diagnostic
	var members scratchstate.Map[ir.EnumMemberID, bool]
	for _, id := range live {
		enum, ok := doc.Types[id].(*ir.Enum)
		if !ok {
			continue
		}
		seen := members.Emptied()
		for i, enumMember := range enum.Members {
			if enumMember.ID == "" {
				continue
			}
			if seen[enumMember.ID] {
				at := fmt.Sprintf("%s/members/%d", id, i)
				diags = append(diags, diag(ir.SeverityError, "pass/duplicate-enum-member-id",
					fmt.Sprintf("enum %s has more than one member with id %q", id, enumMember.ID), at))
			}
			seen[enumMember.ID] = true
		}
	}
	return diags
}

// checkMembersOutsideBounds reports each Enum some members of which its own
// Constraints refuse, as the run's value admission reader judges each, in one
// warning naming each such member and the bounds refusing it
// (pass/enum-member-outside-bounds, docs/ir/enums.md#bounds). A member the
// reader answers unknown for, as beside a Pattern, is not named. An enum every
// member of which they refuse holds no value of its set, which the source's
// compiler reports at the position (openapi/unsatisfiable-schema), so it draws
// nothing here.
func checkMembersOutsideBounds(doc *ir.Document, chains *aliasChains, live []ir.TypeID) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, id := range live {
		enum, ok := doc.Types[id].(*ir.Enum)
		if !ok || enum.Constraints == nil {
			continue
		}
		refused := 0
		for i := range enum.Members {
			if memberRefused(chains, id, &enum.Members[i]) {
				refused++
			}
		}
		if refused == 0 || refused == len(enum.Members) {
			continue
		}
		diags = append(diags, diagAt("pass/enum-member-outside-bounds",
			"enum lists members its own bounds refuse, so no instance is one of them: "+refusedMembers(chains, id, enum),
			string(id), enum.Provenance))
	}
	return diags
}

// memberRefused reports whether the run's value admission reader refuses
// enumMember's value against the enum the type id names, which lists it, so
// only the enum's bounds can.
func memberRefused(chains *aliasChains, id ir.TypeID, enumMember *ir.EnumMember) bool {
	return chains.admission.Admits(ir.TypeRef{Target: id}, enumMember.Value) == ir.AdmitsNo
}

// refusedMembers spells each member of enum, the type id names, that its
// bounds refuse (memberRefused), in member order, with the bounds refusing it.
func refusedMembers(chains *aliasChains, id ir.TypeID, enum *ir.Enum) string {
	var spelled []string
	for i := range enum.Members {
		if memberRefused(chains, id, &enum.Members[i]) {
			value := enum.Members[i].Value
			spelled = append(spelled, memberText(value)+" by "+boundsRefusing(enum.Constraints, value))
		}
	}
	return strings.Join(spelled, "; ")
}

// memberText spells a member's value for a message: a string quoted, a number
// as written, and any other, bytes being the one other kind a bound refuses,
// by its member key (ir.EnumMemberKey).
func memberText(value ir.Value) string {
	if value.Kind == ir.ValueString {
		return strconv.Quote(value.String)
	}
	if value.Kind == ir.ValueNumber {
		return string(value.Number)
	}
	key, _ := ir.EnumMemberKey(value)
	return key
}

// memberBound is one bound that can refuse an enum member, named by its IR JSON
// member: alone is the set holding constraints' value of it and nothing else,
// with that value spelled.
type memberBound struct {
	name  string
	alone func(constraints *ir.Constraints) (*ir.Constraints, string)
}

// memberBounds are the bounds ir refuses a number, a string or bytes by
// (ir.ConstraintsAdmit). A Pattern, a Precision and a Scale refuse none, as ir
// does not read them; TestMemberBounds_NameEveryBoundIrRefusesAMemberBy holds
// the list to the Constraints fields ir refuses a member by.
var memberBounds = [...]memberBound{
	{"min", func(constraints *ir.Constraints) (*ir.Constraints, string) {
		return &ir.Constraints{Min: constraints.Min}, decimalText(constraints.Min)
	}},
	{"exclusiveMin", func(constraints *ir.Constraints) (*ir.Constraints, string) {
		return &ir.Constraints{ExclusiveMin: constraints.ExclusiveMin}, decimalText(constraints.ExclusiveMin)
	}},
	{"max", func(constraints *ir.Constraints) (*ir.Constraints, string) {
		return &ir.Constraints{Max: constraints.Max}, decimalText(constraints.Max)
	}},
	{"exclusiveMax", func(constraints *ir.Constraints) (*ir.Constraints, string) {
		return &ir.Constraints{ExclusiveMax: constraints.ExclusiveMax}, decimalText(constraints.ExclusiveMax)
	}},
	{"multipleOf", func(constraints *ir.Constraints) (*ir.Constraints, string) {
		return &ir.Constraints{MultipleOf: constraints.MultipleOf}, decimalText(constraints.MultipleOf)
	}},
	{"minLength", func(constraints *ir.Constraints) (*ir.Constraints, string) {
		return &ir.Constraints{MinLength: constraints.MinLength}, countText(constraints.MinLength)
	}},
	{"maxLength", func(constraints *ir.Constraints) (*ir.Constraints, string) {
		return &ir.Constraints{MaxLength: constraints.MaxLength}, countText(constraints.MaxLength)
	}},
}

// boundsRefusing names each of memberBounds that constraints set and that
// refuses value held alone, with its value, joined by "and".
func boundsRefusing(constraints *ir.Constraints, value ir.Value) string {
	var names []string
	for _, bound := range memberBounds {
		alone, limit := bound.alone(constraints)
		if ir.ConstraintsAdmit(alone, value) == ir.AdmitsNo {
			names = append(names, bound.name+" "+limit)
		}
	}
	return strings.Join(names, " and ")
}

// decimalText spells a numeric bound as written, "" where it is unset.
func decimalText(bigVal *ir.BigVal) string {
	if bigVal == nil {
		return ""
	}
	return string(*bigVal)
}

// countText spells a count bound, "" where it is unset.
func countText(count *int64) string {
	if count == nil {
		return ""
	}
	return strconv.FormatInt(*count, 10)
}
