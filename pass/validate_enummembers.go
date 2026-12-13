// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchstate"
)

// maxNamedEnumMembers bounds how many refused enum members one
// pass/enum-member-outside-bounds diagnostic names before summarizing the rest.
const maxNamedEnumMembers = 5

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
// some of its members, naming up to maxNamedEnumMembers members with the bounds
// refusing each (pass/enum-member-outside-bounds, docs/ir/enums.md#bounds); a
// member the reader cannot judge is not named. A closed enum whose bounds
// refuse every member is the compiler's to report (openapi/unsatisfiable-schema),
// and one whose bounds admit no value of its kind is pass/bounds-admit-no-value's.
func checkMembersOutsideBounds(ctx context.Context, doc *ir.Document, chains *aliasChains, admission *valueAdmission, live []ir.TypeID) ([]ir.Diagnostic, error) {
	bounds := boundsCheck{types: doc.Types, chains: chains, counts: chains.counts}
	var diags []ir.Diagnostic
	for _, id := range live {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		enum, ok := doc.Types[id].(*ir.Enum)
		// A Flags enum combines bit constants by bitwise OR, so Constraints
		// binds the combined bitmask rather than individual members
		// (docs/ir/enums.md#bounds).
		if !ok || enum.Flags || enum.Constraints == nil {
			continue
		}
		named, refused, err := findRefusedMembers(ctx, admission, id, enum)
		if err != nil {
			return nil, err
		}
		if admission.unjudged != nil {
			break
		}
		if refused == 0 || enum.Closed && refused == len(enum.Members) || bounds.typeUnsatisfiable(id, enum) != "" {
			continue
		}
		diags = append(diags, diagAt("pass/enum-member-outside-bounds",
			"enum lists members its own bounds refuse, so no instance is one of them: "+
				refusedMembers(admission, enum, named, refused)+"; drop the refused members or widen the enum bounds",
			string(id), enum.Provenance))
	}
	return diags, nil
}

// findRefusedMembers counts the members of enum refused by enum.Constraints in
// one budgeted pass and records the first maxNamedEnumMembers indices.
func findRefusedMembers(ctx context.Context, admission *valueAdmission, id ir.TypeID, enum *ir.Enum) (named []int, refused int, err error) {
	node := string(id)
	for i := range enum.Members {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if memberRefused(admission, enum.Constraints, &enum.Members[i], node, enum.Provenance) {
			if len(named) < maxNamedEnumMembers {
				named = append(named, i)
			}
			refused++
		}
		if admission.unjudged != nil {
			break
		}
	}
	return named, refused, nil
}

// memberRefused reports whether the run's budgeted value admission reader
// refuses enumMember's value against constraints alone.
func memberRefused(admission *valueAdmission, constraints *ir.Constraints, enumMember *ir.EnumMember, node string, from ir.Provenance) bool {
	return admission.constraintsAdmit(constraints, enumMember.Value, node, from) == ir.AdmitsNo
}

// refusedMembers spells up to maxNamedEnumMembers refused members of enum in
// member order, with the bounds and limits refusing each, summarizing any
// remaining refused count.
func refusedMembers(admission *valueAdmission, enum *ir.Enum, named []int, refused int) string {
	spelled := make([]string, 0, len(named)+1)
	for _, index := range named {
		value := enum.Members[index].Value
		spelled = append(spelled, memberText(value)+" by its "+boundsRefusing(admission, enum.Constraints, value))
	}
	if more := refused - len(named); more > 0 {
		spelled = append(spelled, fmt.Sprintf("and %d more", more))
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
		if constraints.SetsKeyword(keyword) && admission.explainConstraints(holdingAlone(constraints, keyword), value) == ir.AdmitsNo {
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
