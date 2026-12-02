// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// IfThenElseRaw combines the present if/then/else arms into one raw JSON
// object, and names the arms it combines.
func IfThenElseRaw(schema *statement.Schema) (ir.RawValue, []string, error) {
	return CombinedRaw(schema, "if", "then", "else")
}

// ContainsRaw combines contains/minContains/maxContains into one raw JSON
// object, and names the keywords it combines.
func ContainsRaw(schema *statement.Schema) (ir.RawValue, []string, error) {
	raw, keys, _, err := containsCombined(schema, renderAsWritten)
	return raw, keys, err
}

// containsCombined is ContainsRaw rendering each member by render
// (combineKept).
func containsCombined(schema *statement.Schema, render memberRendering) (ir.RawValue, []string, []jsontext.Pointer, error) {
	if schema == nil || schema.Array == nil {
		return nil, nil, nil, nil
	}
	if array := schema.Array; array.Contains == (statement.Subschema{}) && array.MinContains == nil && array.MaxContains == nil {
		return nil, nil, nil, nil
	}
	keywords, _ := combinedKeywords(containsLabel)
	return combineKept(schema, render, keywords...)
}

// ExamplesRaw combines example and examples into one raw JSON object, and names
// the keywords it combines: Set.Examples holds the two as one list.
func ExamplesRaw(schema *statement.Schema) (ir.RawValue, []string, error) {
	return CombinedRaw(schema, "example", "examples")
}

// ClosesAfterComposition reports whether schema's closure after composition is
// live: it writes `unevaluatedProperties: false` and no additionalProperties,
// which would evaluate every property the keyword could apply to (JSON Schema
// 2020-12 §11.3). It reads the adjacent keyword alone; whether every evaluator
// the keyword reaches is one the IR types, as a closed model needs, is the
// schema package's to read.
func ClosesAfterComposition(schema *statement.Schema) bool {
	return schema.ObjectKeywords().UnevaluatedProperties.SchemaValueForm().ReadsFalse() && saysNothingBeside(schema, "unevaluatedProperties", Dialect{}) == ""
}

// unevaluatedRaw renders the entry holding kept, each keyword that says nothing
// beside the keyword written next to it that leaves it nothing to apply to
// (saysNothingBeside), and names its unevaluated keywords alone, which are what
// its provenance is asked about: the keyword beside one that says nothing is
// context the entry holds whoever wrote it. It leaves out each vendor extension
// no JSON holds, as a keep does (RenderDroppingExtensions), returning those
// extensions' pointers.
func unevaluatedRaw(schema *statement.Schema, kept []keptUnevaluated) (ir.RawValue, []string, []jsontext.Pointer, error) {
	if len(kept) == 0 {
		return nil, nil, nil, nil
	}
	raw, _, dropped, err := combineKept(schema, RenderDroppingExtensions, unevaluatedMembers(kept)...)
	names := make([]string, 0, len(kept))
	for _, keptUnevaluated := range kept {
		names = append(names, keptUnevaluated.keyword)
	}
	return raw, names, dropped, err
}

// keptUnevaluated is one unevaluated keyword an entry keeps, and the keyword
// written beside it that leaves it saying nothing, "" for a live one.
type keptUnevaluated struct {
	keyword       string
	saysNothingBy string
}

// unevaluatedKept returns the unevaluated keywords schema writes that an entry
// keeps, in keyword order. typed says which of them the node holds, which are
// left out, and dialect says where schema's dialect reads the elements past a
// prefix. It asks the typed values first, so a schema writing neither, nearly
// every one, costs no read of its node.
func unevaluatedKept(schema *statement.Schema, typed Typed, dialect Dialect) []keptUnevaluated {
	var out []keptUnevaluated
	keep := func(keyword string) {
		out = append(out, keptUnevaluated{keyword: keyword, saysNothingBy: saysNothingBeside(schema, keyword, dialect)})
	}
	if up := schema.ObjectKeywords().UnevaluatedProperties.SchemaValueForm(); up != statement.Unwritten && (up.ReadsFalse() && !typed.Closure || !up.ReadsFalse() && !typed.CatchAll) {
		keep("unevaluatedProperties")
	}
	if schema.ArrayKeywords().UnevaluatedItems.SchemaValueForm() != statement.Unwritten && !typed.Items {
		keep("unevaluatedItems")
	}
	return out
}

// unevaluatedMembers returns the members an entry holding kept writes, each
// keyword that says nothing after the keyword that leaves it so, which a
// consumer reading the entry beside what its position types then reads as the
// source does.
func unevaluatedMembers(kept []keptUnevaluated) []string {
	out := make([]string, 0, 2*len(kept))
	for _, keptUnevaluated := range kept {
		if keptUnevaluated.saysNothingBy != "" {
			out = append(out, keptUnevaluated.saysNothingBy)
		}
		out = append(out, keptUnevaluated.keyword)
	}
	return out
}

// saysNothingBeside returns the keyword schema writes beside keyword, an unevaluated
// one, that evaluates every location keyword could apply to, and "" where
// schema writes none. Beside unevaluatedProperties that is an
// additionalProperties of any value (JSON Schema 2020-12 §10.3.2.3). Beside
// unevaluatedItems it is an `items` schema (§10.3.1.2), or, where dialect reads
// an `items` list as a tuple, the additionalItems written beside it (2019-09
// §9.3.1.2). An `items` list any other dialect reads is no schema, and
// evaluates nothing.
func saysNothingBeside(schema *statement.Schema, keyword string, dialect Dialect) string {
	if keyword == "unevaluatedProperties" {
		if schema.ObjectKeywords().AdditionalProperties.SchemaValueForm() != statement.Unwritten {
			return "additionalProperties"
		}
		return ""
	}
	if items := keyNode(schema, "items"); items != nil && items.Kind == yaml.SequenceNode {
		if dialect.ListedTuple && keyNode(schema, "additionalItems") != nil {
			return "additionalItems"
		}
		return ""
	}
	if schema.ArrayKeywords().Items.SchemaValueForm() != statement.Unwritten {
		return "items"
	}
	return ""
}

// unevaluatedNote words the report of an unevaluated entry holding kept: as any
// validation-only entry's, but naming each keyword that says nothing and the
// keyword that leaves it so, which the entry holds beside it.
func unevaluatedNote(kept []keptUnevaluated) string {
	var clauses []string
	for _, keptUnevaluated := range kept {
		if keptUnevaluated.saysNothingBy == "" {
			continue
		}
		unit := "property"
		if keptUnevaluated.keyword == "unevaluatedItems" {
			unit = "element"
		}
		clauses = append(clauses, fmt.Sprintf("%s beside %s applies to no %s, since %s evaluates each one it would",
			keptUnevaluated.keyword, keptUnevaluated.saysNothingBy, unit, keptUnevaluated.saysNothingBy))
	}
	switch {
	case len(clauses) == 0:
		return validationOnlyMessage("unevaluated")
	case len(kept) == 1:
		return clauses[0] + "; both kept verbatim under Unmodeled"
	default:
		return strings.Join(clauses, "; ") + "; " + validationOnlyMessage("unevaluated")
	}
}

// CombinedRaw renders the keys schema writes, of those given, as one raw JSON
// object, and names the keys written; nothing written yields no object rather
// than an empty one. The entry built from it has no position of its own, so
// those keys are what its provenance is asked about (GitHub #534). They are
// named beside a conversion error as well, because the report that takes the
// place of an entry that could not be kept is attributed as the entry would
// have been.
func CombinedRaw(schema *statement.Schema, keys ...string) (ir.RawValue, []string, error) {
	raw, written, _, err := combineKept(schema, renderAsWritten, keys...)
	return raw, written, err
}

// combineKept is CombinedRaw rendering each member by render, and returns, from
// schema, the pointer of each part of a member that render left out.
func combineKept(schema *statement.Schema, render memberRendering, keys ...string) (ir.RawValue, []string, []jsontext.Pointer, error) {
	members, written, dropped, err := presentMembers(schema, render, keys...)
	if err != nil || len(members) == 0 {
		return nil, written, dropped, err
	}
	raw, err := jsonObject(members)
	return raw, written, dropped, err
}

// presentMembers renders each of the given keywords schema writes by render, as
// a raw JSON member in the order given, and names them. A keyword written as
// `null` states nothing, so it is read as left out.
//
// A member that cannot be converted fails the whole combination rather than
// being skipped: the entry is presented as the verbatim source, so dropping a
// member would restate GitHub #144 in miniature. The error names the first such
// member, and the keywords present are returned in full even then, since the
// report of the failure is attributed by all of them.
func presentMembers(schema *statement.Schema, render memberRendering, keys ...string) ([]rawMember, []string, []jsontext.Pointer, error) {
	var members []rawMember
	var present []string
	var dropped []jsontext.Pointer
	var failed error
	for _, k := range keys {
		node := keyNode(schema, k)
		if node == nil {
			continue
		}
		present = append(present, k)
		raw, left, err := render(node)
		for _, at := range left {
			dropped = append(dropped, ids.Ptr(k)+at)
		}
		switch {
		case err == nil:
			members = append(members, rawMember{key: k, val: raw})
		case failed == nil:
			failed = fmt.Errorf("%s: %w", k, err)
		}
	}
	if failed != nil {
		return nil, present, nil, failed
	}
	return members, present, dropped, nil
}

// memberRendering renders the YAML node of one member of a combined object as
// the JSON the object holds, and returns the pointer, from node, of each part
// it left out. validationOnlyAt keeps by RenderDroppingExtensions, which leaves
// out each vendor extension no JSON holds, and the exported readers render by
// renderAsWritten, which leaves out nothing.
type memberRendering func(node *yaml.Node) (ir.RawValue, []jsontext.Pointer, error)

// renderAsWritten is RawFromNode as a memberRendering: it leaves out nothing,
// so a vendor extension no JSON holds fails the rendering.
func renderAsWritten(node *yaml.Node) (ir.RawValue, []jsontext.Pointer, error) {
	raw, err := RawFromNode(node)
	return raw, nil, err
}

// rawMember is one key/raw-JSON pair of a combined validation-only object.
type rawMember struct {
	key string
	val ir.RawValue
}

// jsonObject renders ordered raw members into a JSON object; combine is what
// keeps an empty set from reaching it. Unlike rawConv.mapping, member order here
// is the caller's — a fixed handful of JSON Schema keywords in keyword order —
// and is preserved rather than sorted.
func jsonObject(members []rawMember) (ir.RawValue, error) {
	var builder strings.Builder
	builder.WriteByte('{')
	for i, rawMember := range members {
		if i > 0 {
			builder.WriteByte(',')
		}
		key, err := jsontext.AppendQuote(nil, rawMember.key)
		if err != nil {
			return nil, fmt.Errorf("member %q: %w", rawMember.key, err)
		}
		builder.Write(key)
		builder.WriteByte(':')
		builder.Write(rawMember.val)
	}
	builder.WriteByte('}')
	return ir.RawValue(builder.String()), nil
}

// validationOnlyAt collects the validation-only keywords
// (docs/ir/boundaries.md#validation-only-constructs) a schema declares that the
// IR does not model, keeping each verbatim and announcing it, `dependencies`
// among them where dialect defines it. role says whether schema is the schema
// written at the position or a folded allOf entry, whose unevaluated keywords
// stay with the entry (schema.foldKey), and typed is unevaluatedKept's.
//
// Site-only: these constrain the value at the position that wrote them.
func validationOnlyAt(schema *statement.Schema, pointer jsontext.Pointer, doc provenance.Doc, dialect Dialect, role SchemaRole, typed Typed) (ir.Unmodeled, []ir.Provenance, KeptReports) {
	var unmodeled ir.Unmodeled
	var unpreserved []ir.Provenance
	var reports KeptReports

	// A keyword kept at its own node goes through KeepValidationOnlyKeyword.
	// The entries combining several keywords into one object — if/then/else,
	// contains, unevaluated — go through keepCombinedValidationOnly, because no
	// single keyword names those.
	keepKeyword := func(keyword string) {
		kept, kwDiags := KeepValidationOnlyKeyword(&unmodeled, schema, keyword, pointer, doc)
		if !kept && len(kwDiags) > 0 {
			unpreserved = append(unpreserved, doc.At(pointer+ids.Ptr(keyword)))
		}
		reports = append(reports, ReportsOf(EntryKey("", keyword), kwDiags...)...)
	}

	if schema.LogicKeywords().Not.SchemaValueForm() != statement.Unwritten {
		keepKeyword("not")
	}
	ifThenElse, _ := combinedKeywords(ifThenElseLabel)
	if ite, iteKeys, iteDropped, iteErr := combineKept(schema, RenderDroppingExtensions, ifThenElse...); ite != nil || iteErr != nil {
		key := EntryKey("", ifThenElseLabel)
		reports = append(reports, ReportsOf(key, DroppedExtensionDiags(doc.At(pointer), iteDropped)...)...)
		reports = append(reports, keepCombinedValidationOnly(&unmodeled, &unpreserved, pointer, doc,
			key, ite, iteErr, validationOnlyMessage("if/then/else"), iteKeys...)...)
	}
	// An empty dependency map is the keyword left out, and keeps nothing
	// (docs/compilers/openapi.md#validation-only).
	if schema != nil && schema.Logic != nil && len(schema.Logic.DependentSchemas) > 0 {
		keepKeyword("dependentSchemas")
	}
	// dependentRequired has no oas3.Schema field to gate on
	// (docs/parser-library.md#unmodeled-keywords), which is why it was once
	// silently dropped where its sibling dependentSchemas was kept. Its raw node
	// is the only reading, and an absent one keeps nothing.
	if !WritesEmptyDependencyMap(schema, "dependentRequired") {
		keepKeyword("dependentRequired")
	}
	if dialect.Dependencies && !WritesEmptyDependencyMap(schema, "dependencies") {
		// The drafts before 2019-09 spell dependentSchemas and dependentRequired
		// as one keyword, kept as they are (docs/compilers/openapi.md#validation-only).
		keepKeyword("dependencies")
	}
	if schema.ObjectKeywords().PropertyNames.SchemaValueForm() != statement.Unwritten {
		keepKeyword("propertyNames")
	}
	if craw, cKeys, cDropped, cErr := containsCombined(schema, RenderDroppingExtensions); craw != nil || cErr != nil {
		key := EntryKey("", containsLabel)
		reports = append(reports, ReportsOf(key, DroppedExtensionDiags(doc.At(pointer), cDropped)...)...)
		reports = append(reports, keepCombinedValidationOnly(&unmodeled, &unpreserved, pointer, doc,
			key, craw, cErr, validationOnlyMessage(containsLabel), cKeys...)...)
	}
	if role != PositionSchema {
		return unmodeled, unpreserved, reports
	}
	kept := unevaluatedKept(schema, typed, dialect)
	if unevaluated, uKeys, uDropped, uErr := unevaluatedRaw(schema, kept); unevaluated != nil || uErr != nil {
		key := EntryKey("", unevaluatedLabel)
		reports = append(reports, ReportsOf(key, DroppedExtensionDiags(doc.At(pointer), uDropped)...)...)
		reports = append(reports, keepCombinedValidationOnly(&unmodeled, &unpreserved, pointer, doc,
			key, unevaluated, uErr, unevaluatedNote(kept), uKeys...)...)
	}
	return unmodeled, unpreserved, reports
}

// ValidationOnlyOf keeps what validationOnlyAt keeps of schema, written at
// pointer in dialect as the schema at a position, of the kept keywords the
// caller names: an entry several keywords combine into where it holds one of
// them (ValidationOnlyKeywordsOf), each reported as written beside an allOf.
// What it keeps no entry of, it reports nothing of. An unevaluated keyword on
// an entry is always unread, so none is dropped.
func ValidationOnlyOf(schema *statement.Schema, keptKeywords []string, pointer jsontext.Pointer, doc provenance.Doc, dialect Dialect,
) (ir.Unmodeled, []ir.Provenance, KeptReports) {
	kept, unpreserved, reports := validationOnlyAt(schema, pointer, doc, dialect, PositionSchema, Typed{})
	for key := range kept {
		if !slices.ContainsFunc(ValidationOnlyKeywordsOf(key), func(keyword string) bool { return slices.Contains(keptKeywords, keyword) }) {
			delete(kept, key)
			reports = slices.DeleteFunc(reports, func(report KeptReport) bool { return report.Key == key })
		}
	}
	return kept, unpreserved, reports
}

// The labels the key of a validation-only entry several keywords combine into
// ends in, which combinedKeywords maps to those keywords.
const (
	ifThenElseLabel  = "if-then-else"
	containsLabel    = "contains"
	unevaluatedLabel = "unevaluated"
)

// combinedKeywords returns the keywords the validation-only entry whose key
// ends in label holds, in the order its object writes them, and false for a
// label naming one keyword alone.
func combinedKeywords(label string) ([]string, bool) {
	switch label {
	case ifThenElseLabel:
		return []string{"if", "then", "else"}, true
	case containsLabel:
		return []string{"contains", "minContains", "maxContains"}, true
	case unevaluatedLabel:
		return []string{"unevaluatedProperties", "unevaluatedItems"}, true
	default:
		return nil, false
	}
}

// ValidationOnlyKeywordsOf returns the keywords the validation-only entry under
// key holds: those it combines, else the one it is kept under, and none for a
// key naming no keyword (EntryKeyword).
func ValidationOnlyKeywordsOf(key string) []string {
	label, named := EntryKeyword(key)
	if !named {
		return nil
	}
	if combined, ok := combinedKeywords(label); ok {
		return combined
	}
	return []string{label}
}

// keepCombinedValidationOnly takes the conversion's error alongside its payload
// so an entry that could not be converted is reported rather than passed on as
// an absent one — the two were indistinguishable here before GitHub #144.
//
// The entry is located at pointer and attributed by combined, the keywords it
// folds together, and so is the report that takes the place of it when it cannot be
// kept (with each failed keyword's provenance appended to unpreserved). note is
// what the report of one kept says.
func keepCombinedValidationOnly(unmodeled *ir.Unmodeled, unpreserved *[]ir.Provenance,
	pointer jsontext.Pointer, doc provenance.Doc, key string, raw ir.RawValue, err error, note string, combined ...string,
) KeptReports {
	from := make([]jsontext.Pointer, 0, len(combined))
	for _, keyword := range combined {
		from = append(from, pointer+ids.Ptr(keyword))
	}
	entry := doc.At(pointer, from...)
	if err != nil {
		for _, at := range from {
			*unpreserved = append(*unpreserved, doc.At(at))
		}
		return ReportsOf(key, unpreservableDiag(key, entry, err))
	}
	return ReportsOf(key, keepValidationOnlyInto(unmodeled, key, raw, entry, doc.At(pointer), note)...)
}
