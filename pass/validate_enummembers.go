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

// checkMembersOutsideBounds warns at each Enum whose own Constraints refuse
// some of its members, naming each member with the bounds and limits refusing
// it (pass/enum-member-outside-bounds, docs/ir/enums.md#bounds); a member the
// reader cannot judge is not named. An enum whose bounds refuse every member
// is the compiler's to report (openapi/unsatisfiable-schema), and one whose
// bounds admit no value of its kind is pass/bounds-admit-no-value's.
func checkMembersOutsideBounds(doc *ir.Document, chains *aliasChains, admission *valueAdmission, live []ir.TypeID) []ir.Diagnostic {
	bounds := boundsCheck{types: doc.Types, chains: chains, counts: chains.counts}
	var diags []ir.Diagnostic
	for _, id := range live {
		enum, ok := doc.Types[id].(*ir.Enum)
		if !ok || enum.Constraints == nil {
			continue
		}
		refused := 0
		for i := range enum.Members {
			if memberRefused(admission, enum.Constraints, &enum.Members[i]) {
				refused++
			}
		}
		if refused == 0 || refused == len(enum.Members) || bounds.typeUnsatisfiable(id, enum) != "" {
			continue
		}
		diags = append(diags, diagAt("pass/enum-member-outside-bounds",
			"enum lists members its own bounds refuse, so no instance is one of them: "+
				refusedMembers(admission, enum)+"; drop the refused members or widen the enum bounds",
			string(id), enum.Provenance))
	}
	return diags
}

// memberRefused reports whether the run's value admission reader refuses
// enumMember's value against constraints alone, reusing the run's pattern
// cache.
func memberRefused(admission *valueAdmission, constraints *ir.Constraints, enumMember *ir.EnumMember) bool {
	return admission.constraintsAdmit(constraints, enumMember.Value) == ir.AdmitsNo
}

// refusedMembers spells each member of enum that its bounds refuse
// (memberRefused), in member order, with the bounds and limits refusing it.
func refusedMembers(admission *valueAdmission, enum *ir.Enum) string {
	var spelled []string
	for i := range enum.Members {
		if memberRefused(admission, enum.Constraints, &enum.Members[i]) {
			value := enum.Members[i].Value
			spelled = append(spelled, memberText(value)+" by its "+boundsRefusing(admission, enum.Constraints, value))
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

// boundsRefusing spells each keyword constraints sets that refuses value held
// alone, with its written limit, formatted as an English series.
func boundsRefusing(admission *valueAdmission, constraints *ir.Constraints, value ir.Value) string {
	var clauses []string
	for keyword := range ir.ConstraintKeywords() {
		if constraints.SetsKeyword(keyword) && admission.constraintsAdmit(holdingAlone(constraints, keyword), value) == ir.AdmitsNo {
			written, isText := constraints.KeywordText(keyword)
			if isText {
				written = strconv.Quote(written)
			}
			clauses = append(clauses, keyword.String()+" of "+written)
		}
	}
	var series strings.Builder
	for i, clause := range clauses {
		series.WriteString(separator(i == 0, i == len(clauses)-1))
		series.WriteString(clause)
	}
	return series.String()
}

// holdingAlone is a new set holding constraints' value of keyword and of no
// other keyword.
func holdingAlone(constraints *ir.Constraints, keyword ir.ConstraintKeyword) *ir.Constraints {
	var others []ir.ConstraintKeyword
	for other := range ir.ConstraintKeywords() {
		if other != keyword {
			others = append(others, other)
		}
	}
	return constraints.WithoutKeywords(others...)
}
