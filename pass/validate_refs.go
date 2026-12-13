// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// checkDanglingRefs reports every typed-ID reference one walk kept that
// resolves to no entry in the registry declaring its class — a TypeRef.Target
// into doc.Types, a SchemeUse.Scheme into doc.Auth.
//
// Sites and registries come from reflection over the document's own shape
// (ir.IDReferences, which ir/irverify resolves through too), not a list of
// field names, which would drift behind the IR unnoticed. Integer-index
// references are enumerated by hand in validate_indices.go, and ir.PropertyID
// is checkPropertyIDRefs's. Provenance.Source is irverify's: a stale index is a
// compiler bug, and this pass's own ir.NoSource diagnostics would make a
// document-wide check report its own output.
func checkDanglingRefs(refs *ir.IDReferences, truncated bool) []ir.Diagnostic {
	var diags []ir.Diagnostic
	if truncated {
		diags = append(diags, diag(ir.SeverityError, "ir/walk-truncated",
			"document nests deeper or unfolds larger than the bounded reference walk reads; some references went unchecked",
			ir.DocumentPath))
	}
	for _, ref := range byLocation(refs.Unresolved(truncated)) {
		noun := ir.RefNoun(ref.Class)
		diags = append(diags, diag(ir.SeverityError, "ir/dangling-"+noun+"-ref",
			fmt.Sprintf("%s reference %q at %s resolves to no %s in the registry", noun, ref.ID, ref.Path, noun),
			ref.Path))
	}
	return diags
}

// checkEmptyRefs reports every reference the walk found empty where its position
// requires one, as ir/empty-<noun>-ref, in the words irverify reports it in.
// Which positions admit an empty ID is ir's table, read by both checkers, so a
// check here that reads a required ID leaves an empty one to this family and
// the defect draws one code (GitHub #575). An entity's own empty ID and an
// empty TypeRef.Target are out of its scope, held by irverify alone.
func checkEmptyRefs(empty *ir.EmptyReferences) []ir.Diagnostic {
	found := empty.List()
	if len(found) == 0 {
		return nil
	}
	slices.SortStableFunc(found, func(a, b ir.EmptyReference) int { return strings.Compare(a.Path, b.Path) })
	diags := make([]ir.Diagnostic, 0, len(found))
	for _, ref := range found {
		diags = append(diags, diag(ir.SeverityError, ref.Code(), ref.Message(), ref.Path))
	}
	return diags
}

// checkPropertyIDRefs reports every PropertyID a document carries that names no
// property it declares, unless the walk reading both was cut short: it then
// read part of the declarations, so it claims nothing, and checkDanglingRefs
// reports the cut.
//
// A property is a position inside its model and addresses no registry, so
// checkDanglingRefs cannot see a PropertyID. The claim is membership: the ID
// names a property declared somewhere. Reflection supplies the sites but not
// each path's root, which only a hand-kept list of fields could add;
// checkDiscriminators makes the model-scoped claim for Discriminator.Property,
// whose root is the model declaring it.
func checkPropertyIDRefs(properties *propertyIDSites, refs *ir.IDReferences, truncated bool) []ir.Diagnostic {
	if truncated {
		return nil
	}
	dangling := byLocation(properties.dangling(refs))
	diags := make([]ir.Diagnostic, 0, len(dangling))
	for _, ref := range dangling {
		diags = append(diags, diag(ir.SeverityError, "ir/dangling-property-ref",
			fmt.Sprintf("prop reference %q at %s resolves to no property declared in the document", ref.ID, ref.Path),
			ref.Path))
	}
	return diags
}

// byLocation sorts sites by location, in place, and returns them.
//
// Distinct sites have distinct paths in every shape the IR declares, but two
// embedded structs contributing a same-named promoted field would collide; a
// stable sort keeps the deterministic walk order in that case rather than
// leaving the pair to sort.Interface's unspecified swap order. Determinism
// (invariant 7) rests on the ordered map walk: sorting cannot repair a site set
// whose membership varies under a randomized walk of an aliased graph.
func byLocation(sites []ir.IDReference) []ir.IDReference {
	slices.SortStableFunc(sites, func(a, b ir.IDReference) int {
		return strings.Compare(a.Path, b.Path)
	})
	return sites
}

var (
	// propertyIDType is the reflect.Type of ir.PropertyID. A PropertyID
	// references no document-level registry — a property is a position inside its
	// model — so both halves of resolving one come from the walk itself.
	propertyIDType                = reflect.TypeFor[ir.PropertyID]()
	constraintsType               = reflect.TypeFor[ir.Constraints]()
	patternPropertiesType         = reflect.TypeFor[ir.PatternProperties]()
	constraintsPatternIndex       = fieldIndex(constraintsType, "Pattern")
	patternPropertiesPatternIndex = fieldIndex(patternPropertiesType, "Pattern")
)

// fieldIndex returns the top-level field index of name on structType.
func fieldIndex(structType reflect.Type, name string) int {
	field, _ := structType.FieldByName(name)
	return field.Index[0]
}

// propertyIDSites gathers, as an ir.Visitor, the ir.PropertyID references a
// walk visits that may not resolve (each with its path kept unspelled) and
// every regex pattern declared in Constraints or PatternProperties so the
// run's PatternCache can pre-admit them in canonical order.
//
// PropertyIDs visited as map keys (Content.Encoding, checked by
// checkEncodingKeys) and those refs has already declared are left out.
type propertyIDSites struct {
	refs     *ir.IDReferences
	sites    []ir.IDReference
	paths    ir.PathLog
	patterns []string
}

// Visit records any declared regex pattern on Constraints or PatternProperties
// (pruning their children, which hold no PropertyID) and keeps any unresolved
// PropertyID reference.
func (p *propertyIDSites) Visit(value reflect.Value, at ir.WalkPath) bool {
	if value.Kind() == reflect.Struct {
		return p.visitStruct(value)
	}
	if value.Kind() != reflect.String || value.Type() != propertyIDType || value.String() == "" || at.IsMapKey() {
		return true
	}
	if p.refs.Declares(propertyIDType, value.String()) {
		return true
	}
	p.sites = append(p.sites, ir.IDReference{Class: propertyIDType, ID: value.String()})
	p.paths.Record(at)
	return true
}

// visitStruct records any non-empty Pattern on ir.Constraints or
// ir.PatternProperties and returns false to prune their children, which carry
// no PropertyID.
func (p *propertyIDSites) visitStruct(value reflect.Value) bool {
	switch value.Type() {
	case constraintsType:
		if pattern := value.Field(constraintsPatternIndex).String(); pattern != "" {
			p.patterns = append(p.patterns, pattern)
		}
		return false
	case patternPropertiesType:
		if pattern := value.Field(patternPropertiesPatternIndex).String(); pattern != "" {
			p.patterns = append(p.patterns, pattern)
		}
		return false
	default:
		return true
	}
}

// dangling returns, in walk order, the references p kept that name no
// property refs declares now the walk is over, each with its path. Only these
// have their paths spelled.
func (p *propertyIDSites) dangling(refs *ir.IDReferences) []ir.IDReference {
	if !slices.ContainsFunc(p.sites, func(idReference ir.IDReference) bool { return !refs.Declares(propertyIDType, idReference.ID) }) {
		return nil
	}
	var out []ir.IDReference
	for i, at := range p.paths.All() {
		if idReference := p.sites[i]; !refs.Declares(propertyIDType, idReference.ID) {
			idReference.Path = at.String()
			out = append(out, idReference)
		}
	}
	return out
}
