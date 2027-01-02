// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// agreement is what the conjuncts of one allOf write for the position holding
// it, entry by entry: the first conjunct's rendering of each, the entries two
// conjuncts render apart, and what the conjuncts of each bound say of it
// together. It is a set over the conjuncts, so no order decides what agrees.
type agreement struct {
	loweringContext schemactx.Context
	first           map[string]foldRendering
	split           map[string]bool
	bounds          map[string]*boundReading
	// formats is each conjunct's format, which agree where they nest
	// (formatsNest).
	formats []*schemaast.Schema
	// unrendered is, for each conjunct, the entries it writes that render to
	// no value, an extension no JSON holds among them, which report themselves
	// and agree with nothing.
	unrendered map[*schemaast.Schema]map[string]bool
}

// newAgreement returns an agreement no conjunct has written to, reading each
// conjunct's value bounds in its dialect (exclusiveIsBoolean).
func newAgreement(loweringContext schemactx.Context) *agreement {
	return &agreement{loweringContext: loweringContext, first: map[string]foldRendering{}, split: map[string]bool{},
		bounds: map[string]*boundReading{}, unrendered: map[*schemaast.Schema]map[string]bool{}}
}

// write records what conjunct writes for the position and returns its entries,
// rendering each once: the first conjunct's is compared with every later one's.
func (a *agreement) write(conjunct *schemaast.Schema) []string {
	var entries []string
	var cons *ir.Constraints
	read := false
	for _, key := range conjunct.Keys {
		keyword := key.Name
		entry, fold := foldKey(a.loweringContext, conjunct, keyword)
		if !fold || unmodeled.WritesKeywordLeftOut(conjunct, keyword) {
			continue
		}
		entries = append(entries, entry)
		rendered, compared := a.render(conjunct, keyword, entry)
		if !compared {
			continue
		}
		if held, ok := a.first[entry]; !ok {
			a.first[entry] = rendered
		} else if !held.agrees(rendered) {
			a.split[entry] = true
		}
		if entry == "format" {
			a.formats = append(a.formats, conjunct)
		}
		if !isBound(entry) {
			continue
		}
		if !read {
			cons, read = writtenBounds(a.loweringContext, conjunct), true
		}
		a.bound(entry).add(boundOf(entry, cons))
	}
	return entries
}

// render returns entry rendered for comparison, and false for an extension no
// JSON holds: every keeping leaves it out (unmodeled.ExtensionDropCause), so
// it cannot set two conjuncts apart. An entry rendering to no value is noted
// unrendered.
func (a *agreement) render(conjunct *schemaast.Schema, keyword, entry string) (foldRendering, bool) {
	_, noJSON := unmodeled.ExtensionDropCause(conjunct, keyword)
	var rendered foldRendering
	if !noJSON {
		rendered = foldValue(a.loweringContext, conjunct, entry)
	}
	if noJSON || rendered.err != nil {
		if a.unrendered[conjunct] == nil {
			a.unrendered[conjunct] = map[string]bool{}
		}
		a.unrendered[conjunct][entry] = true
	}
	return rendered, !noJSON
}

// writtenBounds returns the bounds conjunct writes, read in its dialect
// (exclusiveIsBoolean), as the conjuncts of each bound intersect them. A bound
// no decimal spells, or in the other form than the dialect's, is the rule
// table's to report (docs/compilers/openapi.md#constraints). What else it warns
// of and keeps, the lowering does where it reads an entry that folds; an entry
// kept apart is kept whole instead. Nothing this reading places is kept, so it
// places at the zero provenance.DocLocator.
func writtenBounds(loweringContext schemactx.Context, conjunct *schemaast.Schema) *ir.Constraints {
	cons, _, _ := annotation.Constraints(conjunct, annotation.AllBounds, exclusiveIsBoolean(loweringContext, conjunct), "", provenance.DocLocator{})
	return merge.Constraints(cons, heldCollectionBounds(conjunct))
}

// isBound reports whether entry is a bound whose conjuncts agree by intersecting: a
// value bound or a count. A uniqueItems that folds is `true` (referenceHolds),
// so its conjuncts agree by rendering it alike.
func isBound(entry string) bool {
	return slices.Contains(valueConstraintKeywords, entry) || entry == "minItems" || entry == "maxItems"
}

// bound returns the reading of the value bound entry, starting one.
func (a *agreement) bound(entry string) *boundReading {
	reading, ok := a.bounds[entry]
	if !ok {
		reading = &boundReading{}
		a.bounds[entry] = reading
	}
	return reading
}

// apart reports whether the conjuncts of entry disagree, so none of them folds:
// a bound agrees where the values its conjuncts state intersect, as a
// redeclared field's bounds do (merge.Constraints), and any entry agrees where
// every conjunct renders it alike.
func (a *agreement) apart(entry string) bool {
	if reading, ok := a.bounds[entry]; ok && reading.valuesIntersect() {
		return false
	}
	if entry == "format" && formatsNest(a.formats) {
		return false
	}
	return a.split[entry]
}

// formatsNest reports whether the formats conjuncts write nest pairwise, so the
// narrowest names them all (formatConjunct), as a narrower bound does for a
// wider one.
func formatsNest(conjunctList []*schemaast.Schema) bool {
	for i, a := range conjunctList {
		for _, b := range conjunctList[i+1:] {
			if !formatsRelate(a, b) {
				return false
			}
		}
	}
	return true
}

// formatsRelate reports whether the formats a and b write nest, one within the
// other.
func formatsRelate(a, b *schemaast.Schema) bool {
	primitiveA, knownA := writtenFormatPrimitive(a)
	primitiveB, knownB := writtenFormatPrimitive(b)
	if !knownA || !knownB {
		return writtenFormat(a) == writtenFormat(b)
	}
	rel := typeformat.Relate(primitiveA, primitiveB)
	return rel == typeformat.Same || rel == typeformat.ANarrower || rel == typeformat.BNarrower
}

// writtenFormatPrimitive returns the primitive the format schema writes
// selects, whether or not schema declares a type.
func writtenFormatPrimitive(schema *schemaast.Schema) (ir.PrimitiveKind, bool) {
	if primitive, ok := formatPrimitive(schema); ok {
		return primitive, true
	}
	return typelessFormatPrimitive(schema, func(ir.PrimitiveKind) bool { return true })
}

// boundReading is what the conjuncts of one bound say of it together.
type boundReading struct {
	// intersection is what they say together, nil before one states a value.
	intersection *ir.Constraints
	// disjoint marks two values no one value states (merge.IntersectsWithoutDisagreement).
	disjoint bool
}

// add records one conjunct's reading of the bound. A conjunct whose keyword
// fills no field, a 3.0 exclusive modifier with no bound beside it, one of
// false, or a value the reader refused, states nothing a value needs to
// intersect, so it parts no conjunct: where its entry folds, its own reading is
// reported and kept there.
func (b *boundReading) add(bound ir.Constraints) {
	switch {
	case bound == ir.Constraints{}:
	case b.intersection == nil:
		b.intersection = &bound
	case !merge.IntersectsWithoutDisagreement(b.intersection, &bound):
		b.disjoint = true
	default:
		b.intersection = merge.Constraints(b.intersection, &bound)
	}
}

// valuesIntersect reports whether the values the conjuncts state intersect.
// Whether two intersect is a set's answer: an ordered bound always intersects
// another, and one with no order, or a literal no decimal holds, intersects
// only one written alike.
func (b *boundReading) valuesIntersect() bool { return !b.disjoint }

// boundOf returns the fields of cons the bound keyword entry fills. A 3.0
// exclusive modifier moves the bound beside it, so a minimum and its exclusive
// form share a pair of fields, and the maximum's likewise.
func boundOf(entry string, cons *ir.Constraints) ir.Constraints {
	if cons == nil {
		return ir.Constraints{}
	}
	switch entry {
	case "minimum", "exclusiveMinimum":
		return ir.Constraints{Min: cons.Min, ExclusiveMin: cons.ExclusiveMin}
	case "maximum", "exclusiveMaximum":
		return ir.Constraints{Max: cons.Max, ExclusiveMax: cons.ExclusiveMax}
	case "multipleOf":
		return ir.Constraints{MultipleOf: cons.MultipleOf}
	case "minLength":
		return ir.Constraints{MinLength: cons.MinLength}
	case "maxLength":
		return ir.Constraints{MaxLength: cons.MaxLength}
	case "minProperties":
		return ir.Constraints{MinProperties: cons.MinProperties}
	case "maxProperties":
		return ir.Constraints{MaxProperties: cons.MaxProperties}
	case "pattern":
		return ir.Constraints{Pattern: cons.Pattern}
	case "minItems":
		return ir.Constraints{MinItems: cons.MinItems}
	case "maxItems":
		return ir.Constraints{MaxItems: cons.MaxItems}
	default:
		return ir.Constraints{}
	}
}
