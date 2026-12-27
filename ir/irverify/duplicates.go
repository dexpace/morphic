// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"reflect"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

var (
	// propertyIDType is the reflect.Type of the one ID class checkDuplicateIDs
	// holds to a weaker claim than "declared once"; see there for why.
	propertyIDType = reflect.TypeFor[ir.PropertyID]()
	// propertyType is the node that class identifies, which is what has to be
	// fingerprinted to make that weaker claim.
	propertyType   = reflect.TypeFor[ir.Property]()
	propertyFilter = ir.WalkFilter{Types: []reflect.Type{propertyType}}
)

// identity is one declared ID together with the class it belongs to, which is
// the pair that has to be unique: an OperationID and a TypeID spelling the same
// string name two different nodes.
type identity struct {
	class reflect.Type
	id    string
}

// fingerprint is what separates one property from another (see
// checkDuplicateIDs): its source name, wire name and TypeRef target. It holds
// the property's own strings, so taking one copies no bytes, and two compare
// equal exactly when each part does.
type fingerprint struct {
	source, wire, target string
}

// checkDuplicateIDs asserts no two nodes declare the same identity (invariant
// #3), reporting each later declaration against the first. The registry maps
// cannot enforce it for classes they lack, such as operations, services and
// groups, so a shared ID resolves to whichever the reader reaches first.
//
// ir.PropertyID is held to a fingerprint instead: a response declared once in
// components is embedded by value at every use, each copy keeping the
// declaration's PropertyID (GitHub #107). Different properties on one
// PropertyID are the defect (#280). The fingerprint is source name, wire name
// and TypeRef target; a wider one flags every reused component.
func checkDuplicateIDs(*ir.Document) walkCheck {
	// The first property met on each PropertyID, and the later ones whose
	// fingerprint differs from it, each named by its PropertyID and how many
	// met on that PropertyID before it. The walk meets properties in the order
	// the declarations list them, so the first met is the PropertyID's first
	// declaration, and the n-th met its n-th.
	first := map[string]firstProperty{}
	differs := map[occurrence]bool{}
	return walkCheck{
		filter: &propertyFilter,
		visit: func(value reflect.Value, _ ir.WalkPath) bool {
			if value.Kind() != reflect.Struct || value.Type() != propertyType {
				return true
			}
			id, got := value.FieldByName("ID").String(), fingerprintOf(value)
			met, seen := first[id]
			if !seen {
				first[id] = firstProperty{fingerprint: got, met: 1}
				return true
			}
			if met.fingerprint != got {
				differs[occurrence{id: id, n: met.met}] = true
			}
			met.met++
			first[id] = met
			return true
		},
		report: func(decls declarations) []Violation {
			return duplicateIDs(decls, differs)
		},
	}
}

// firstProperty is the first property the walk met on a PropertyID, by its
// fingerprint, and how many it has met on that PropertyID so far.
type firstProperty struct {
	fingerprint fingerprint
	met         int
}

// occurrence names one declaration of an identity: the ID, and how many
// declarations of it came before this one.
type occurrence struct {
	id string
	n  int
}

// redeclaration is a declaration of an identity declared before it, by its
// position among the declarations and the first one's.
type redeclaration struct {
	at, first int
}

// duplicateIDs reports each declaration in decls of an identity declared before
// it, unless it is a property that is the first one's copy: differs holds the
// occurrences of the properties that are not. Only what it reports has its
// path spelled.
func duplicateIDs(decls declarations, differs map[occurrence]bool) []Violation {
	list := decls.list()
	type declared struct{ first, met int }
	seen := make(map[identity]declared, len(list))
	var again []redeclaration
	for i, idDeclaration := range list {
		key := identity{class: idDeclaration.IDType, id: idDeclaration.ID}
		before, taken := seen[key]
		if !taken {
			seen[key] = declared{first: i, met: 1}
			continue
		}
		seen[key] = declared{first: before.first, met: before.met + 1}
		if idDeclaration.IDType == propertyIDType && !differs[occurrence{id: idDeclaration.ID, n: before.met}] {
			continue // one property materialized at several paths, not two properties
		}
		again = append(again, redeclaration{at: i, first: before.first})
	}
	return redeclarationViolations(list, again, decls)
}

// redeclarationViolations reports each of again, spelling the paths of the
// declarations it names and no other.
func redeclarationViolations(list []ir.IDDeclaration, again []redeclaration, decls declarations) []Violation {
	if len(again) == 0 {
		return nil
	}
	at := make(map[int]bool, 2*len(again))
	for _, redeclaration := range again {
		at[redeclaration.at], at[redeclaration.first] = true, true
	}
	paths := decls.pathsAt(at)
	vs := make([]Violation, 0, len(again))
	for _, redeclaration := range again {
		idDeclaration := list[redeclaration.at]
		vs = append(vs, Violation{
			Code:    "ir/duplicate-" + ir.EntityKindName(idDeclaration.IDType) + "-id",
			Message: "id " + strconv.Quote(idDeclaration.ID) + " is declared here and at " + strconv.Quote(paths[redeclaration.first]),
			Path:    paths[redeclaration.at],
		})
	}
	return vs
}

// fingerprintOf reads what separates one property from another (see
// checkDuplicateIDs). It reads fields off the walked value rather than
// converting it back to an ir.Property, because a value the walk reached
// through an unexported field cannot be converted (see ir.WalkDocument);
// checkNaming's namingChannels reads its channels the same way.
func fingerprintOf(property reflect.Value) fingerprint {
	return fingerprint{
		source: property.FieldByName("Name").FieldByName("Source").String(),
		wire:   property.FieldByName("WireName").String(),
		target: property.FieldByName("Type").FieldByName("Target").String(),
	}
}
