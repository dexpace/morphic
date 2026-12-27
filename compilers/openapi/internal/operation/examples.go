// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"encoding/json/jsontext"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/speakeasy-api/openapi/sequencedmap"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// exampleList lowers a single example node and a plural example map into value
// examples, in source order. An unconvertible node is skipped with a warning
// diagnostic rather than silently. The singular `example` keyword is a bare
// value with nowhere to hang a name or summary, so it lowers to a value alone.
func exampleList(serviceContext servicectx.Context, single *yaml.Node, plural *sequencedmap.Map[string, *soa.ReferencedExample], pointer jsontext.Pointer) ([]ir.Example, []ir.Diagnostic) {
	var out []ir.Example
	var diags []ir.Diagnostic
	if single != nil {
		var exDiags []ir.Diagnostic
		out, exDiags = annotation.AppendExample(out, ir.Example{}, single, serviceContext.Place(), pointer, "example")
		diags = append(diags, exDiags...)
	}
	if plural == nil {
		return out, diags
	}
	for name, re := range plural.All() {
		var pluralDiags []ir.Diagnostic
		out, pluralDiags = appendPluralExample(serviceContext, out, re, pointer, name)
		diags = append(diags, pluralDiags...)
	}
	return out, diags
}

// appendPluralExample lowers one named entry of a plural `examples` map with the
// annotations that surround its value: the map key names the example, and its
// summary and description travel with it. An entry written as a $ref holds no
// value of its own — the value lives in the referenced component — so its
// diagnostic is stamped at the reference site rather than at a `value` node this
// entry never had; an inline entry is stamped at its own `value` or
// `dataValue`. Only this hop
// is de-referenced: an enclosing $ref'd response or parameter is already
// flattened into pointer.
func appendPluralExample(serviceContext servicectx.Context, out []ir.Example, re *soa.ReferencedExample, pointer jsontext.Pointer, name string) ([]ir.Example, []ir.Diagnostic) {
	// The declaration pointer, not the entry's, is where an Example Object's own
	// keywords are written: a $ref entry holds none of them. ir.Example carries an
	// Unmodeled map, so neither the object's x-* nor its undeclared keys need a
	// scope.
	use := jsonpointer.Append(pointer, "examples", name)
	ex, dc, decl := servicectx.ResolveObjectRef[soa.Example](serviceContext, re, use)
	if ex == nil {
		return out, nil
	}
	ext, diags := annotation.ExtensionsFrom(ex.GetExtensions(), dc.Place(), decl)
	diags = append(diags, unmodeled.UnknownKeysIn(&ext, ex, dc.Place(), decl)...)
	beside, besideDiags := servicectx.UnmodeledRefSiblings[soa.Example](serviceContext, re, use, true)
	ext = unmodeled.MergeUnmodeled(ext, beside)
	diags = append(diags, besideDiags...)
	if name == "" {
		diags = append(diags, keepEmptyName(serviceContext, &ext, use)...)
	}
	// A summary or description beside a $ref of the entry's chain documents this
	// use of the example (GitHub #610).
	docs := refmodel.FoldRefDocs[soa.Example](serviceContext.Bindings(), re, ir.Docs{Summary: ex.GetSummary(), Description: ex.GetDescription()})
	proto := ir.Example{
		Name:        name,
		Summary:     docs.Summary,
		Description: docs.Description,
		ExternalURL: ex.GetExternalValue(),
		Unmodeled:   ext,
	}
	appended, exDiags := appendExampleValue(serviceContext, dc, out, proto, ex, re, pointer, decl, name)
	return appended, append(diags, exDiags...)
}

// keepEmptyName keeps the empty key of the examples entry at use, which
// ir.Example.Name reads as no name, on the example's own Unmodeled as
// openapi:examples/key (docs/compilers/openapi.md#example-values), with an info
// there. No key of the Example Object can spell it, as one holding a "/" is
// escaped, so an undeclared name key the object writes stays its own entry.
func keepEmptyName(serviceContext servicectx.Context, ext *ir.Unmodeled, use jsontext.Pointer) []ir.Diagnostic {
	unmodeled.KeepInto(ext, unmodeled.EntryKey("examples", "key"), ir.RawValue(`""`),
		ir.ReasonDegradedLowering, serviceContext.Place().At(use))
	return []ir.Diagnostic{serviceContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, use,
		"examples entry is keyed by the empty string, which ir.Example.Name reads as no name; the key is kept under Unmodeled")}
}

// appendExampleValue appends the entry under the annotations proto already
// carries. Its data lowers into Value from the spelling it was written in,
// `value` or 3.2's `dataValue` (GitHub #612). A spelling ir.Example has no field
// for is kept verbatim at decl, the entry's declaration, rather than dropped:
// 3.2's `serializedValue` whatever it is written beside, and a `dataValue`
// written beside `value`, which the rule table reports. An entry with no value in
// any spelling is an empty stub, dropped with a warning.
func appendExampleValue(serviceContext, dc servicectx.Context, out []ir.Example, proto ir.Example, ex *soa.Example,
	re *soa.ReferencedExample, pointer, decl jsontext.Pointer, name string,
) ([]ir.Example, []ir.Diagnostic) {
	serialized, diags := keepExampleSpelling(dc, &proto.Unmodeled, ex.GetCore().SerializedValue.ValueNode,
		"serializedValue", ir.ReasonUnimplemented, decl, "serializedValue has no ir.Example home")
	value, data := ex.GetValue(), ex.GetDataValue()
	switch {
	case value != nil:
		if data != nil {
			_, dataDiags := keepExampleSpelling(dc, &proto.Unmodeled, data, "dataValue",
				ir.ReasonDegradedLowering, decl, "dataValue is written beside value, which lowered")
			diags = append(diags, dataDiags...)
		}
		appended, valueDiags := appendExampleData(serviceContext, out, proto, re, value, pointer, name, "value")
		return appended, append(diags, valueDiags...)
	case data != nil:
		appended, dataDiags := appendExampleData(serviceContext, out, proto, re, data, pointer, name, "dataValue")
		return appended, append(diags, dataDiags...)
	case serialized || proto.ExternalURL != "":
		return append(out, proto), diags
	}
	return out, append(diags, serviceContext.DiagAt(ir.SeverityWarning, diag.DegradedConstruct,
		jsonpointer.Append(pointer, "examples", name), "example declares no value"))
}

// appendExampleData lowers one example node under keyword — the spelling it was
// written with — stamping the failure pointer where the value is written: at the
// reference site for a $ref entry, which holds no node of its own, and at its own
// keyword for an inline one.
func appendExampleData(serviceContext servicectx.Context, out []ir.Example, proto ir.Example,
	re *soa.ReferencedExample, node *yaml.Node, pointer jsontext.Pointer, name, keyword string,
) ([]ir.Example, []ir.Diagnostic) {
	if re.IsReference() {
		return annotation.AppendExample(out, proto, node, serviceContext.Place(), pointer, "examples", name)
	}
	return annotation.AppendExample(out, proto, node, serviceContext.Place(), pointer, "examples", name, keyword)
}

// keepExampleSpelling keeps the node an Example Object writes under keyword
// verbatim on unmodeled, at the keyword's own pointer beneath decl, and
// announces it with why. node is the parser's own reading of the field, so a
// value merged in through `<<` is kept like one written directly. It reports
// whether anything was kept.
func keepExampleSpelling(serviceContext servicectx.Context, keptMap *ir.Unmodeled, node *yaml.Node, keyword string,
	reason ir.UnmodeledReason, decl jsontext.Pointer, why string,
) (bool, []ir.Diagnostic) {
	at := jsonpointer.Append(decl, keyword)
	kept, diags := unmodeled.KeepNodeInto(keptMap, unmodeled.EntryKey("", keyword), node, reason, serviceContext.Place().At(at))
	if !kept {
		return false, diags
	}
	return true, append(diags, serviceContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, at,
		"%s; kept verbatim under Unmodeled", why))
}
