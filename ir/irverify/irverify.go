// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"cmp"
	"reflect"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// Violation is one structural defect found in an ir.Document: an internal
// compiler bug, never a spec-author problem (that is ir.Diagnostic). Code is a
// stable, slash-namespaced string; Path locates the offending node.
type Violation struct {
	// Code is a stable, slash-namespaced identifier for the defect class.
	Code string
	// Message is a human-readable description of the specific defect. Text it
	// takes from the document is strconv.Quote'd, so it is valid UTF-8 whatever
	// the document holds (GitHub #400); Path is not yet (GitHub #739).
	Message string
	// Path locates the offending node within the document.
	Path string
}

// Verify runs every structural invariant check over doc and returns the
// violations, sorted by (Code, Path) for deterministic output. A structurally
// sound document yields nil.
//
// A check builds a path, or any other string, only for a violation, so a value
// with nothing wrong costs it no allocation but a step a map or a log it keeps
// may grow by, beyond what its readers make: the set ir.Inferred.IsCanonical
// makes of a long list, and the names a jsontext decoder keeps of a large
// object to refuse a duplicate.
func Verify(doc *ir.Document) []Violation {
	return verify(doc, ir.WalkDocument)
}

// walkFunc is how verify walks the document: ir.WalkDocument, unless a test is
// counting the walks or cutting one short.
type walkFunc func(root any, path string, visitors ...ir.Visitor) bool

// verify is Verify walking the document with walk.
func verify(doc *ir.Document, walk walkFunc) []Violation {
	if doc == nil {
		return []Violation{{Code: "ir/nil-document", Message: "document is nil"}}
	}

	vs := checkRegistryKeys(doc)
	vs = append(vs, checkIDs(doc)...)
	vs = append(vs, checkPrimitiveIDs(doc)...)
	vs = append(vs, checkPrimitiveKinds(doc)...)
	vs = append(vs, checkAuthKinds(doc)...)
	vs = append(vs, checkModelEnums(doc)...)
	vs = append(vs, checkVersions(doc)...)
	vs = append(vs, checkEnumMemberKinds(doc)...)
	vs = append(vs, checkUnresolvedSchemes(doc)...)
	vs = append(vs, checkOAuthScopes(doc)...)
	vs = append(vs, checkUnions(doc)...)
	vs = append(vs, checkDiscriminatorRoutes(doc)...)
	vs = append(vs, checkAffectedNodes(doc)...)
	vs = append(vs, checkMaps(doc)...)
	vs = append(vs, checkMapKeys(doc)...)
	vs = append(vs, checkCatchAlls(doc)...)
	vs = append(vs, checkBoundKinds(doc)...)
	vs = append(vs, checkRequires(doc)...)
	vs = append(vs, checkVersion(doc)...)
	vs = append(vs, checkDocument(doc)...)
	// checkDocument reports a document with no sources once, as
	// ir/sources-absent, so the walk need not report each node indexing it.
	vs = append(vs, runWalkChecks(doc, doc, ir.DocumentPath, walk, true)...)
	return sorted(vs)
}

// diagnosticsPath is the root a violation VerifyDiagnostics reports is placed
// under.
const diagnosticsPath = "diagnostics"

// VerifyDiagnostics holds diags, diagnostics a stage reports beside or on its
// document, to what Verify holds Document.Diagnostics to, read against sources
// as a document's diagnostics are against its Sources: the walking checks,
// every one, over diags alone. Each Path reads diags as diagnostics,
// diagnostics[0] being diags[0], and the result is sorted as Verify sorts.
// Against an empty table only ir.NoSource is admitted, since no document is
// there to report the table once, as Verify's ir/sources-absent does.
func VerifyDiagnostics(diags []ir.Diagnostic, sources []ir.SourceInfo) []Violation {
	return sorted(runWalkChecks(&ir.Document{Sources: sources}, diags, diagnosticsPath, ir.WalkDocument, false))
}

// sorted orders vs by (Code, Path). Stable: two violations can share a (Code,
// Path) — an embedded field contributes no path segment, so two promoted fields
// of the same name would collide — and a stable sort leaves those in the walk's
// deterministic order rather than an unspecified one.
func sorted(vs []Violation) []Violation {
	slices.SortStableFunc(vs, func(a, b Violation) int {
		return cmp.Or(cmp.Compare(a.Code, b.Code), cmp.Compare(a.Path, b.Path))
	})
	return vs
}

// declarations is the identities a document's nodes declare, each with its
// path kept unspelled for pathsAt, plus whether the walk that read them was cut
// short.
//
// The walk every check shares reads them, and two checks need them once it is
// over: checkDuplicateIDs to hold each to being declared once, and
// checkIDSpaces to place each in a declared namespace. checkReferentialIntegrity
// reads only the truncation, since ir.IDReferences reads the identities a
// reference resolves against itself.
//
// The zero value says the document declares none and the walk ran to its end.
type declarations struct {
	collected *ir.IDDeclarations
	truncated bool
}

// list returns the declarations, in walk order.
func (d declarations) list() []ir.IDDeclaration {
	if d.collected == nil {
		return nil
	}
	return d.collected.List()
}

// pathsAt spells the path of each declaration at a position in at, keyed by
// that position, so a check spells only the paths it reports.
func (d declarations) pathsAt(at map[int]bool) map[int]string {
	if d.collected == nil {
		return nil
	}
	paths := make(map[int]string, len(at))
	for i, path := range d.collected.Paths() {
		if at[i] {
			paths[i] = path.String()
		}
	}
	return paths
}

var (
	_ ir.CycleVisitor    = (*walkCheck)(nil)
	_ ir.CycleVisitor    = filteredCheck{}
	_ ir.FilteredVisitor = filteredCheck{}
)

// walkCheck is one check's part in the walk every check shares: visit is shown
// each value the walk reaches (narrowed by filter when non-nil), as an
// ir.Visitor's Visit is, and report returns what the check found once the walk
// is over, given the declarations the same walk read. filter names the values
// visit reads; a check that prunes off the path to its carriers takes none,
// since a filter descends past every value it skips. A nil visit is shown
// nothing, and a nil cycle is told of no cycle.
type walkCheck struct {
	filter *ir.WalkFilter
	visit  func(v reflect.Value, at ir.WalkPath) bool
	cycle  func(at, entered ir.WalkPath, ref reflect.Type)
	report func(decls declarations) []Violation
}

// Visit calls c.visit, so a *walkCheck is an ir.Visitor.
func (c *walkCheck) Visit(value reflect.Value, at ir.WalkPath) bool {
	return c.visit != nil && c.visit(value, at)
}

// Cycle calls c.cycle, so a *walkCheck is an ir.CycleVisitor.
func (c *walkCheck) Cycle(at, entered ir.WalkPath, ref reflect.Type) {
	if c.cycle != nil {
		c.cycle(at, entered, ref)
	}
}

// filteredCheck adapts a *walkCheck declaring a non-nil filter to
// ir.FilteredVisitor so ir.WalkDocument dispatches only matching values to it.
type filteredCheck struct{ *walkCheck }

// WalkFilter returns the check's declared interest filter.
func (c filteredCheck) WalkFilter() ir.WalkFilter { return *c.filter }

// visitor returns c as an ir.Visitor, implementing ir.FilteredVisitor when c
// declares a filter.
func (c *walkCheck) visitor() ir.Visitor {
	if c.filter == nil {
		return c
	}
	return filteredCheck{c}
}

// reporting is the report of a check whose visits find everything it reports:
// it hands back *vs as the walk left it.
func reporting(vs *[]Violation) func(declarations) []Violation {
	return func(declarations) []Violation { return *vs }
}

// walkChecks are the checks that reach their subject through the walk. Each is
// built afresh for the document it checks, since it gathers what it finds as the
// walk goes. emptyTableReported says whether a check outside the walk reports a
// document with no sources (sourceOutOfRange).
func walkChecks(emptyTableReported bool) []func(*ir.Document) walkCheck {
	return []func(*ir.Document) walkCheck{
		checkReferentialIntegrity,
		checkTypeRefs,
		checkDuplicateIDs,
		checkDeclaredIDs,
		checkIDSpaces,
		checkNaming,
		checkStringLists,
		checkRawPayloads,
		checkProvenance(emptyTableReported),
		checkIndices,
		checkDecimalLiterals,
		checkInferred,
		checkStability,
		checkDocRefs,
		checkUTF8,
		checkValues,
		checkCycles,
		checkEmptyRefs,
		checkIdempotency,
		checkStreamingModes,
		checkEnums,
		checkWebhookRoutes,
		checkCallbacks,
		checkInteractions,
		checkExampleArms,
		checkParamChoices,
		checkContentStreams,
		checkCatchAllEncodings,
		checkLinkValues,
		checkPrefixHeaders,
		checkPrefixBindings,
		checkEntityRefs,
		checkUnreferencedAnonymousTypes,
	}
}

// runWalkChecks runs every walking check, built for doc, over root in one walk
// from path, and folds the walk's truncation into one ir/walk-truncated
// violation at path. root is doc itself, or findings read against its Sources.
// emptyTableReported says whether a document check reports an empty table
// once, admitting source 0 there.
//
// Truncation is a fact about the document, not a check, so it is reported once,
// whether the depth cap or a visitor's limit of values cut the walk. Not
// reporting it left pruning walks silently under-checking a too-deep document
// (GitHub #55); one walk has one flag, which no check can drop.
func runWalkChecks(doc *ir.Document, root any, path string, walk walkFunc, emptyTableReported bool) []Violation {
	vs, truncated := walkWith(doc, root, path, walk, walkChecks(emptyTableReported))
	if !truncated {
		return vs
	}
	return append(vs, Violation{
		Code:    "ir/walk-truncated",
		Message: "document nests deeper or unfolds larger than the bounded walk reads; part of it went unchecked",
		Path:    path,
	})
}

// walkWith builds each of checks for doc and walks root, from path, once for
// all of them, reading the declarations in the same walk. It returns what they
// report, in the order given, and whether the walk was cut short.
func walkWith(doc *ir.Document, root any, path string, walk walkFunc,
	checks []func(*ir.Document) walkCheck,
) ([]Violation, bool) {
	ids, built, visitors := walkVisitors(doc, checks)
	decls := declarations{collected: ids, truncated: walk(root, path, visitors...)}

	reports := make([][]Violation, len(built))
	for i, walkCheck := range built {
		reports[i] = walkCheck.report(decls)
	}
	return slices.Concat(reports...), decls.truncated
}

// walkVisitors builds each of checks for doc and returns them, the collector
// of the document's declarations, and the visitors one walk carries for all of
// them, the collector first.
func walkVisitors(doc *ir.Document, checks []func(*ir.Document) walkCheck) (*ir.IDDeclarations, []walkCheck, []ir.Visitor) {
	ids := &ir.IDDeclarations{}
	built := make([]walkCheck, len(checks))
	visitors := make([]ir.Visitor, 0, 1+len(checks))
	visitors = append(visitors, ids)
	for i, newCheck := range checks {
		built[i] = newCheck(doc)
		visitors = append(visitors, built[i].visitor())
	}
	return ids, built, visitors
}

// checkRegistryKeys asserts every entry of each flat, ID-keyed registry
// (Types, Channels, Messages, Auth, Servers) is keyed by its own node ID and
// that the key is non-empty (invariant #3). Each registry contributes
// symmetric empty-*-id and *-id-mismatch violations.
//
// A nil type definition is reported rather than dereferenced — Common() panics
// on one — which is what keeps Verify a report-only oracle that never crashes on
// a malformed document. The walk-based checks already tolerate nil entries.
func checkRegistryKeys(doc *ir.Document) []Violation {
	var vs []Violation
	for id, typeDef := range doc.Types {
		if ir.IsNilTypeDef(typeDef) {
			vs = append(vs, Violation{
				Code:    "ir/nil-type",
				Message: "types registry has a nil type definition",
				Path:    typePath(id),
			})
			continue
		}
		vs = registryKey(vs, "type", "types", string(id), string(typeDef.Common().ID))
	}
	for id, ch := range doc.Channels {
		vs = registryKey(vs, "channel", "channels", string(id), string(ch.ID))
	}
	for id, message := range doc.Messages {
		vs = registryKey(vs, "message", "messages", string(id), string(message.ID))
	}
	for id, scheme := range doc.Auth {
		vs = registryKey(vs, "auth", "auth", string(id), string(scheme.ID))
	}
	for id, server := range doc.Servers {
		vs = registryKey(vs, "server", "servers", string(id), string(server.ID))
	}
	return vs
}

// typePath spells where a check that ranges over the type registry reports the
// entry id. A check spells it only once it has a violation to place there.
func typePath(id ir.TypeID) string {
	return "types[" + string(id) + "]"
}

// registryKey checks one registry entry: key must be non-empty and equal the
// node's own ID. noun is the diagnostic-code singular ("type", "channel", …) and
// reg is the path/message registry label ("types", "channels", …).
func registryKey(vs []Violation, noun, reg, key, nodeID string) []Violation {
	if key == "" {
		return append(vs, Violation{
			Code:    "ir/empty-" + noun + "-id",
			Message: reg + " registry has an empty key",
			Path:    reg + `[""]`,
		})
	}
	if key != nodeID {
		return append(vs, Violation{
			Code:    "ir/" + noun + "-id-mismatch",
			Message: "registry key " + strconv.Quote(key) + " disagrees with node ID " + strconv.Quote(nodeID),
			Path:    reg + "[" + key + "]",
		})
	}
	return vs
}
