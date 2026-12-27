// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"encoding/json/jsontext"
	"reflect"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

var (
	provenanceType   = reflect.TypeFor[ir.Provenance]()
	relatedType      = reflect.TypeFor[ir.Related]()
	provenanceFilter = ir.WalkFilter{Types: []reflect.Type{provenanceType, relatedType}}
)

// checkProvenance builds the check that every Provenance.Source addresses an
// entry of Document.Sources, with locators that source can have. Sources is a
// slice, not an ID-keyed registry, so no registry resolves the index, and a
// stale one points a report at an unloaded file. emptyTableReported says
// whether a document check reports an empty table once, admitting source 0
// there.
//
// It is document-wide, not scoped to one carrier: the defect reads alike on a
// type, a diagnostic or an Unmodeled entry, and one walk reaches each. A
// diagnostic's related entry is held to naming something, and what its role
// says it does (appendRelatedViolations).
func checkProvenance(emptyTableReported bool) func(*ir.Document) walkCheck {
	return func(doc *ir.Document) walkCheck {
		var vs []Violation
		declared := len(doc.Sources)
		return walkCheck{
			filter: &provenanceFilter,
			visit: func(value reflect.Value, at ir.WalkPath) bool {
				if value.Kind() == reflect.Struct && value.Type() == relatedType {
					vs = appendRelatedViolations(vs, value, at)
					return true
				}
				if value.Kind() != reflect.Struct || value.Type() != provenanceType {
					return true
				}
				src := int(value.FieldByName("Source").Int())
				if sourceOutOfRange(src, declared, emptyTableReported) {
					vs = append(vs, Violation{
						Code: "ir/provenance-source-out-of-range",
						Message: "provenance source " + strconv.Itoa(src) + " does not address one of " +
							strconv.Itoa(declared) + " declared sources",
						Path: at.String(),
					})
				}
				vs = appendLocatorViolations(vs, value, src, at)
				vs = appendWriterViolation(vs, doc.Sources, src, int(value.FieldByName("WrittenBy").Int()), at)
				return false // Provenance holds no nested Provenance
			},
			report: reporting(&vs),
		}
	}
}

// appendRelatedViolations reports a related entry whose Provenance names
// nothing, whatever its role: no node, on ir.NoSource, where no pointer or
// position may be set either, so the finding concerns no other place at all;
// and one of role ir.RelatedAffectedNode naming no node, wherever it points, since
// the role says the finding decided one, and a consumer listing what a finding
// decided reads the node and nothing else. An entry of that role naming neither
// draws both.
func appendRelatedViolations(vs []Violation, related reflect.Value, at ir.WalkPath) []Violation {
	prov := related.FieldByName("Provenance")
	named := prov.FieldByName("Node").String() != ""
	if !named && int(prov.FieldByName("Source").Int()) == ir.NoSource {
		vs = append(vs, Violation{
			Code:    "ir/empty-related",
			Message: "diagnostic's related entry names no place and no node",
			Path:    at.String() + ".Provenance",
		})
	}
	if ir.RelatedRole(related.FieldByName("Role").String()) != ir.RelatedAffectedNode || named {
		return vs
	}
	return append(vs, Violation{
		Code:    "ir/empty-related-provenance",
		Message: "diagnostic's related entry says the finding decided a node and names none",
		Path:    at.String() + ".Provenance",
	})
}

// checkDecidedNodes asserts each related entry of a document's findings saying
// the finding decided a node names one the document holds: a type of its
// registry, or a property one of its models declares
// (docs/ir/provenance.md#related-places). A node pruning removed or no stage
// minted leaves a consumer listing what a finding decided with nothing to
// read. An entry naming no node is ir/empty-related-provenance's.
func checkDecidedNodes(doc *ir.Document) []Violation {
	var vs []Violation
	var held map[string]bool
	for i, diagnostic := range doc.Diagnostics {
		for j, related := range diagnostic.Related {
			node := related.Provenance.Node
			if related.Role != ir.RelatedAffectedNode || node == "" {
				continue
			}
			if held == nil {
				held = heldNodes(doc)
			}
			if held[node] {
				continue
			}
			vs = append(vs, Violation{
				Code:    "ir/dangling-decided-node",
				Message: "diagnostic says it decided node " + strconv.Quote(node) + ", which the document does not hold",
				Path:    ir.DocumentPath + ".Diagnostics[" + strconv.Itoa(i) + "].Related[" + strconv.Itoa(j) + "].Provenance",
			})
		}
	}
	return vs
}

// heldNodes is the set of the nodes a finding may decide that doc holds: each
// type of its registry, and each property its models declare.
func heldNodes(doc *ir.Document) map[string]bool {
	held := make(map[string]bool, len(doc.Types))
	for id, typeDef := range doc.Types {
		held[string(id)] = true
		model, isModel := typeDef.(*ir.Model)
		if !isModel || ir.IsNilTypeDef(typeDef) {
			continue
		}
		for _, property := range model.Properties {
			held[string(property.ID)] = true
		}
	}
	return held
}

// appendWriterViolation reports a WrittenBy that names no overlay writing into
// src (docs/ir/provenance.md): 0 says src wrote it, and any other index must be
// an overlay entry of sources other than src itself, since only an overlay
// writes into a document it is not. On ir.NoSource there is no document to
// write into, so any writer is reported.
func appendWriterViolation(vs []Violation, sources []ir.SourceInfo, src, writer int, at ir.WalkPath) []Violation {
	if writer == 0 {
		return vs
	}
	why := ""
	switch {
	case writer < 0 || writer >= len(sources):
		why = "addresses none of " + strconv.Itoa(len(sources)) + " declared sources"
	case src == ir.NoSource:
		why = "names a writer for a provenance that names no source to write into"
	case writer == src:
		why = "names the source itself, which 0 already says"
	case !sources[writer].IsOverlay():
		why = "names a source that is no overlay, and only an overlay writes into another document"
	default:
		return vs
	}
	return append(vs, Violation{
		Code:    "ir/provenance-writer",
		Message: "provenance writer " + strconv.Itoa(writer) + " " + why,
		Path:    at.String() + ".WrittenBy",
	})
}

// appendLocatorViolations reports the locators prov cannot hold: a pointer that
// is not RFC 6901, a position that is not 1-based, and either one on
// ir.NoSource, where there is no file for it to be inside.
//
// The pointer is checked with jsontext.Pointer.IsValid, which refuses a '~'
// that escapes nothing — a form a consumer walking the pointer with that type's
// methods would misread. IsValid refuses ill-formed UTF-8 too, but those bytes
// are checkUTF8's to report, under the one code every string answers to, so the
// grammar is read with them replaced rather than reported a second time.
func appendLocatorViolations(vs []Violation, prov reflect.Value, src int, at ir.WalkPath) []Violation {
	pointer := prov.FieldByName("Pointer").String()
	position := prov.FieldByName("Position")
	line := position.FieldByName("Line").Int()
	column := position.FieldByName("Column").Int()
	positioned := line != 0 || column != 0

	if !jsontext.Pointer(strings.ToValidUTF8(pointer, "\uFFFD")).IsValid() {
		vs = append(vs, Violation{
			Code:    "ir/provenance-pointer-malformed",
			Message: "provenance pointer " + strconv.Quote(pointer) + " is not an RFC 6901 JSON Pointer",
			Path:    at.String(),
		})
	}
	if positioned && (line < 1 || column < 0) {
		vs = append(vs, Violation{
			Code: "ir/provenance-position-malformed",
			Message: "provenance position " + strconv.FormatInt(line, 10) + ":" +
				strconv.FormatInt(column, 10) + " is not a 1-based line with a column of 0 or more",
			Path: at.String(),
		})
	}
	if src == ir.NoSource && (pointer != "" || positioned) {
		vs = append(vs, Violation{
			Code:    "ir/provenance-locator-without-source",
			Message: "provenance locates a construct inside a source but names none",
			Path:    at.String(),
		})
	}
	return vs
}

// sourceOutOfRange reports whether index fails to address one of declared
// sources.
//
// ir.NoSource is in range everywhere: it is the declared way to say a node
// addresses no input file, as every diagnostic an IR pass emits about the
// document itself does. Holding those diagnostics to the source table would
// make a document less valid the more spec problems the validator found. No
// other negative index is admitted: a second, undeclared sentinel is the drift
// this check exists to catch.
//
// Against an empty table, 0 is admitted where emptyTableReported, as Verify's
// ir/sources-absent reports the table once; findings read alone admit only
// ir.NoSource.
func sourceOutOfRange(index, declared int, emptyTableReported bool) bool {
	if declared == 0 && index == 0 && emptyTableReported {
		return false
	}
	return !ir.Provenance{Source: index}.InTable(declared)
}
