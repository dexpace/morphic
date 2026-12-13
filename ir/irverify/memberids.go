// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// checkMemberIDs asserts every enum member's ID lives where its enum does: in
// the namespace of the enum's TypeID and beneath its path.
//
// No node records a pointer for a member to agree with, so this scope is the
// only check tying a member's ID to its enum's.
//
// A malformed or empty member ID is skipped: checkDeclaredIDs reports those once.
// Each violation's path names its enum and member, so Verify's sort orders the
// report whatever order the registry is ranged in.
func checkMemberIDs(doc *ir.Document) []Violation {
	var vs []Violation
	for id, typeDef := range doc.Types {
		enum, isEnum := typeDef.(*ir.Enum)
		if !isEnum || enum == nil || !keyedByOwnID(string(id), string(enum.ID)) {
			continue // a key that is not the enum's ID is checkRegistryKeys' report
		}
		for i, enumMember := range enum.Members {
			if violation, bad := memberScopeViolation(id, enumMember.ID, i); bad {
				vs = append(vs, violation)
			}
		}
	}
	return vs
}

// memberScopeViolation reports whether member, the i-th of the enum identified
// by enumID, is outside that enum's namespace or path.
func memberScopeViolation(enumID ir.TypeID, member ir.EnumMemberID, i int) (Violation, bool) {
	space, spaceOK := ir.IDSpace(ir.IDKindEnumMember, string(member))
	path, hasPath := ir.IDPath(ir.IDKindEnumMember, string(member))
	enumSpace, enumSpaceOK := ir.IDSpace(ir.IDKindType, string(enumID))
	enumPath, enumHasPath := ir.IDPath(ir.IDKindType, string(enumID))
	if !spaceOK || !hasPath || !enumSpaceOK || !enumHasPath {
		return Violation{}, false
	}
	if space == enumSpace && beneath(path, enumPath) {
		return Violation{}, false
	}
	return Violation{
		Code: "ir/member-id-scope",
		Message: "member id " + strconv.Quote(string(member)) + " is not in the namespace " +
			strconv.Quote(enumSpace) + " and beneath the path " + strconv.Quote(enumPath) +
			" of its enum " + strconv.Quote(string(enumID)),
		Path: ir.DocumentPath + ".Types[" + string(enumID) + "].Members[" + strconv.Itoa(i) + "]",
	}, true
}

// beneath reports whether the ID path path lies strictly below parent: parent,
// then the ID separator, then at least one more byte. It compares the parts
// where they lie rather than joining parent and the separator to compare.
func beneath(path, parent string) bool {
	rest, under := strings.CutPrefix(path, parent)
	rest, separated := strings.CutPrefix(rest, ir.IDSeparator)
	return under && separated && rest != ""
}
