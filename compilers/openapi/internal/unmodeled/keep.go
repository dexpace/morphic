// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package unmodeled

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/ir"
)

// KeepInto records raw under key in unmodeled, located at from, or records
// nothing when there are no bytes to record.
//
// len rather than a nil comparison: nil and a zero-length slice are distinct
// states, and an empty payload is the worse of the two. It preserves no
// construct, and it fails the encoding of the whole document that carries it.
func KeepInto(unmodeled *ir.Unmodeled, key string, raw ir.RawValue,
	reason ir.UnmodeledReason, from ir.Provenance,
) {
	if len(raw) == 0 {
		return
	}
	if *unmodeled == nil {
		*unmodeled = ir.Unmodeled{}
	}
	(*unmodeled)[key] = ir.UnmodeledEntry{
		Reason:     reason,
		Value:      raw,
		Provenance: from,
	}
}

// KeepNodeInto converts node and records it under key, reporting a
// construct that reached the IR in no form at all rather than leaving its
// caller to announce a preservation that did not happen (GitHub #144).
//
// It reports whether an entry was written, which is what a caller with an
// announcement to make gates on. The three outcomes it distinguishes are the
// point: an absent node writes nothing and says nothing, because there was no
// construct; a converted one writes the entry; an unconvertible one writes
// nothing and yields the diagnostic that says so.
func KeepNodeInto(unmodeled *ir.Unmodeled, key string, node *yaml.Node,
	reason ir.UnmodeledReason, from ir.Provenance,
) (bool, []ir.Diagnostic) {
	return keepNodeWithMode(unmodeled, key, node, reason, from, dropObject)
}

// keepNodeWithMode renders node under mode and records it under key, returning
// whether an entry was written and any diagnostics raised.
func keepNodeWithMode(unmodeled *ir.Unmodeled, key string, node *yaml.Node,
	reason ir.UnmodeledReason, from ir.Provenance, mode dropMode,
) (bool, []ir.Diagnostic) {
	raw, dropped, err := renderDroppingExtensions(node, mode)
	if err != nil {
		return false, []ir.Diagnostic{unpreservableDiag(key, from, err)}
	}
	diags := DroppedExtensionDiags(from, dropped)
	if len(raw) == 0 {
		return false, diags
	}
	KeepInto(unmodeled, key, raw, reason, from)
	return true, diags
}

// DroppedExtensionDiags reports each vendor extension of dropped, relative to
// the construct at from, left out of what kept it (ExtensionDroppedDiag):
// every keeping that leaves an extension out reports it here.
func DroppedExtensionDiags(from ir.Provenance, dropped []DroppedExtension) []ir.Diagnostic {
	diags := make([]ir.Diagnostic, 0, len(dropped))
	for _, item := range dropped {
		place := from
		place.Pointer += item.Pointer
		diags = append(diags, ExtensionDroppedDiag(place, item.Cause))
	}
	return diags
}

// KeepSchemaKeyword is KeepNodeInto addressed by keyword: it keeps what
// schema, the schema at pointer, writes under keyword, keyed by EntryKey and
// located at the keyword itself. Those are the key and the position the census
// checks before keeping a keyword on its own (unrecorded). Deriving both here
// leaves no caller a way to have the census keep the keyword again under
// another key, or report a collision with this entry.
//
// An absent keyword is no construct: it keeps and places nothing, and nor
// does one written as it left out (WritesKeywordLeftOut), which says nothing.
func KeepSchemaKeyword(unmodeled *ir.Unmodeled, schema *schemaast.Schema, keyword string,
	reason ir.UnmodeledReason, pointer jsontext.Pointer, doc provenance.DocLocator,
) (bool, []ir.Diagnostic) {
	node := KeyNode(schema, keyword)
	if node == nil || WritesKeywordLeftOut(schema, keyword) {
		return false, nil
	}
	at := doc.At(jsonpointer.Append(pointer, keyword))
	if cause, dropped := ExtensionDropCause(schema, keyword); dropped {
		// A vendor extension no JSON holds is left out wherever it is kept, as
		// the extension reader leaves it out where written.
		return false, []ir.Diagnostic{ExtensionDroppedDiag(at, cause)}
	}
	return keepNodeWithMode(unmodeled, EntryKey("", keyword), node, reason, at, childDropMode(keyword, node))
}

// ExtensionDropCause reports whether keyword, written on schema, is a vendor
// extension whose value no JSON holds, and returns its conversion error cause
// for ExtensionDroppedDiag.
func ExtensionDropCause(schema *schemaast.Schema, keyword string) (string, bool) {
	node := KeyNode(schema, keyword)
	if !strings.HasPrefix(keyword, "x-") || node == nil {
		return "", false
	}
	_, err := RenderRawValue(node)
	if err == nil {
		return "", false
	}
	return err.Error(), true
}

// KeepValidationOnlyKeyword is KeepSchemaKeyword for a validation-only
// keyword: it keeps the keyword under ReasonValidationOnly, at its own node,
// which is what a validation emitter reports against, and announces it at
// pointer, the schema that wrote it. What KeepSchemaKeyword keeps nothing
// of, it announces nothing of, reporting whether the entry was written. A
// validation-only entry combining several keywords has no such node and is not
// kept here but by annotation.Read, which attributes it by the keywords it holds
// (GitHub #534).
func KeepValidationOnlyKeyword(unmodeled *ir.Unmodeled, schema *schemaast.Schema, keyword string,
	pointer jsontext.Pointer, doc provenance.DocLocator,
) (bool, []ir.Diagnostic) {
	kept, diags := KeepSchemaKeyword(unmodeled, schema, keyword, ir.ReasonValidationOnly, pointer, doc)
	if !kept {
		return false, diags
	}
	return true, append(diags, validationOnlyNote(doc.At(pointer), keyword))
}

// unpreservableDiag reports a construct the compiler could neither model nor
// keep verbatim, so nothing of it reached the IR.
//
// Error rather than the degradation severity its callers otherwise use: a
// degraded lowering still describes the source in a weaker shape, while this one
// leaves no trace at all, which is a losslessness failure rather than a
// compromise (GitHub #144).
//
// The vendor-extension reader (annotation.ExtensionsFrom) reports the same conversion
// failure as a warning and is deliberately left alone: it already branches on the
// error and never says it kept anything, so it is not the defect this
// code exists for.
func unpreservableDiag(key string, from ir.Provenance, err error) ir.Diagnostic {
	return diag.Newf(ir.SeverityError, diag.UnpreservableConstruct, from,
		"%s could not be kept verbatim under Unmodeled and is represented in the IR "+
			"in no form at all: %s", key, err.Error())
}

// keepValidationOnlyInto records a validation-only payload at entry and
// returns the one diagnostic announcing it at note, the schema that wrote it,
// saying message. An absent payload records nothing and announces nothing; an
// unconvertible one never reaches here, because its caller reports it through
// unpreservableDiag first.
func keepValidationOnlyInto(unmodeled *ir.Unmodeled, key string, raw ir.RawValue,
	entry, note ir.Provenance, message string,
) []ir.Diagnostic {
	if len(raw) == 0 {
		return nil
	}
	KeepInto(unmodeled, key, raw, ir.ReasonValidationOnly, entry)
	return []ir.Diagnostic{diag.Newf(ir.SeverityInfo, diag.ValidationOnlyKeyword, note, "%s", message)}
}

// validationOnlyNote announces the validation-only entry named label at note,
// the schema that wrote it: one info per entry kept, whichever reader kept it.
func validationOnlyNote(note ir.Provenance, label string) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.ValidationOnlyKeyword, note, "%s", validationOnlyMessage(label))
}

// validationOnlyMessage is what the report of the validation-only entry named
// label says.
func validationOnlyMessage(label string) string {
	return fmt.Sprintf("validation-only keyword %q kept verbatim under Unmodeled", label)
}

// CopyEntriesInto writes onto unmodeled a copy of each entry of source, its
// value cloned, for a reader keeping one set of entries on several carriers.
// Unlike MergeUnmodeled it never replaces an entry unmodeled holds: that one
// stays, and the entry from source is reported missing from unmodeled
// (diag.UnmodeledKeyCollision), in key order as the census reports.
// sources qualifies a holding construct written in another document.
func CopyEntriesInto(unmodeled *ir.Unmodeled, source ir.Unmodeled, sources []ir.SourceInfo) []ir.Diagnostic {
	if len(source) == 0 {
		return nil
	}
	if *unmodeled == nil {
		*unmodeled = make(ir.Unmodeled, len(source))
	}
	var taken []string
	for key, entry := range source {
		if _, held := (*unmodeled)[key]; held {
			taken = append(taken, key)
			continue
		}
		entry.Value = entry.Value.Clone()
		entry.Targets = maps.Clone(entry.Targets)
		(*unmodeled)[key] = entry
	}
	slices.Sort(taken)
	var diags []ir.Diagnostic
	for _, key := range taken {
		diags = append(diags, refusedCopyDiag(key, source[key].Provenance, (*unmodeled)[key].Provenance, sources))
	}
	return diags
}

// refusedCopyDiag reports an entry CopyEntriesInto left off a carrier that
// already holds its key, qualifying held with its document path when held and
// at come from different sources.
func refusedCopyDiag(entry string, at, held ir.Provenance, sources []ir.SourceInfo) ir.Diagnostic {
	holder := fmt.Sprintf("%q", held.Pointer)
	if held.Source != at.Source && held.Source >= 0 && held.Source < len(sources) && sources[held.Source].Path != "" {
		holder = fmt.Sprintf("%q in %s", held.Pointer, sources[held.Source].Path)
	}
	return diag.Newf(ir.SeverityWarning, diag.UnmodeledKeyCollision, at,
		"%s is already held by the construct at %s, so the node holding that construct keeps no copy of this one; "+
			"rename or remove one of the colliding keys to preserve both",
		entry, holder)
}

// MergeUnmodeled overlays source onto target, allocating target on first write.
func MergeUnmodeled(target, source ir.Unmodeled) ir.Unmodeled {
	if len(source) == 0 {
		return target
	}
	if target == nil {
		target = ir.Unmodeled{}
	}
	maps.Copy(target, source)
	return target
}
