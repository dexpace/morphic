// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// deadBranches marks, by index, each branch of the union holder writes that no
// instance of position's conjunction satisfies, as the union reading reads it
// (readLoweredUnion) where holder writes the union that conjunction chooses,
// read against everything else in it; none for any other union.
func deadBranches(loweringContext schemactx.Context, position, holder *schemaast.Schema) []bool {
	if loweredUnionWrittenBy(loweringContext, position, holder) {
		return readLoweredUnion(loweringContext, position).dead
	}
	branches := loweredKeyword(loweringContext, position, holder).branchesOf(holder)
	return make([]bool, len(branches))
}

// deadBranchAt is one branch of a union that dead marks, with where it is
// written.
type deadBranchAt struct {
	schemaStatement *schemaast.NormalizedSchema
	at              jsontext.Pointer
}

// deadOf returns the branches of holder, the union lowered for schema at
// pointer, that dead marks, in branch order.
func deadOf(loweringContext schemactx.Context, schema, holder *schemaast.Schema, pointer jsontext.Pointer, dead []bool) []deadBranchAt {
	key := loweredKeyword(loweringContext, schema, holder)
	branches := key.branchesOf(holder)
	var out []deadBranchAt
	for i, branch := range branches {
		if dead[i] {
			out = append(out, deadBranchAt{schemaStatement: loweringContext.Statements().Subschema(branch), at: key.branchAt(pointer, i)})
		}
	}
	return out
}

// keepDeadBranches keeps each branch of holder, written at holderPointer for
// the union distributed over position at pointer, that dead marks verbatim
// under unmodeled, the Union's Unmodeled (unionBranchKey), and reports them
// once at position (diagDeadBranches), the report of a branch it cannot keep
// paired with its key. Such a branch is no variant and lowers nowhere, so this
// is its one home.
func keepDeadBranches(loweringContext schemactx.Context, keptMap *ir.Unmodeled, position, holder *schemaast.Schema, holderPointer jsontext.Pointer,
	holderIsAllOfEntry, deadBranchesAdmitOnlyNull bool, dead []bool, deadRoutes []deadRoute, pointer jsontext.Pointer,
) unmodeled.KeptReports {
	var reports unmodeled.KeptReports
	all := true
	for _, deadBranchAt := range deadOf(loweringContext, position, holder, holderPointer, dead) {
		key := unionBranchKey(deadBranchAt.at)
		kept, keptDiags := keepNode(loweringContext, keptMap, key, deadBranchAt.schemaStatement.Node, ir.ReasonDegradedLowering, deadBranchAt.at)
		reports = append(reports, unmodeled.ReportsOf(key, keptDiags...)...)
		all = all && kept
	}
	return append(reports, unmodeled.ReportsOf("", diagDeadBranches(loweringContext, position, holder, holderPointer, holderIsAllOfEntry, deadBranchesAdmitOnlyNull, dead, deadRoutes, pointer, all)...)...)
}

// diagDeadBranches is the one warning position, written at pointer, draws whose
// union holder at holderPointer holds branches no instance of it satisfies, as
// dead marks them: it names each by its path from the position, with the kinds
// it admits, and says whether the union lives on in the others, keeping them
// where kept says each was stored, or the rest lowers alone.
func diagDeadBranches(loweringContext schemactx.Context, position, holder *schemaast.Schema, holderPointer jsontext.Pointer,
	holderIsAllOfEntry, deadBranchesAdmitOnlyNull bool, dead []bool, deadRoutes []deadRoute, pointer jsontext.Pointer, kept bool,
) []ir.Diagnostic {
	found := deadOf(loweringContext, position, holder, holderPointer, dead)
	if len(found) == 0 {
		return nil
	}
	names := make([]string, 0, len(found))
	for _, deadBranchAt := range found {
		names = append(names, pathFrom(pointer, deadBranchAt.at)+": "+deadBranchWords(loweringContext, deadBranchAt.schemaStatement))
	}
	report := deadReport{listed: strings.Join(names, ", "), deadCount: len(found), deadAdmitOnlyNull: deadBranchesAdmitOnlyNull, kept: kept,
		admits: readLoweredUnion(loweringContext, position).restKinds &^ kindNull}
	report.key = loweredKeyword(loweringContext, position, holder)
	report.branches = report.key.branchesOf(holder)
	if holderIsAllOfEntry {
		report.entryPath = pathFrom(pointer, holderPointer)
	}
	if hasLiveBranch(loweringContext, report.branches, dead) {
		report.routes = routesClause(deadRoutes, "it")
		if report.deadCount > 1 {
			report.routes = routesClause(deadRoutes, "them")
		}
		report.forbidsNull = !restNull(loweringContext, position, holder).mayAdmit(loweringContext)
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, pointer, "%s", report.withLiveBranches())}
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, pointer, "%s",
		report.withoutLiveBranch(loweringContext, position))}
}

// deadReport is what diagDeadBranches says of a union: its keyword and
// branches, the dead ones listed, and entryPath, the path from the position of
// the allOf entry it is written on, empty for a union beside the rest.
type deadReport struct {
	branches  []schemaast.Subschema
	key       unionKeyword
	entryPath string
	listed    string
	routes    string
	deadCount int
	// admits is what the rest admits, null aside.
	admits            kindSet
	deadAdmitOnlyNull bool
	// forbidsNull marks a rest keeping null out, and kept dead branches each
	// kept verbatim.
	forbidsNull, kept bool
}

// subject opens a report of a union beside its rest, which admits the kinds
// r.admits names, and null where it does not keep it out (r.forbidsNull), in
// which case a dead branch admits no null either: it returns the opening and
// how to say that a branch admits none of what the rest admits.
func (r deadReport) subject() (opening, neither string) {
	admits, none := "objects alone", "no object"
	if r.admits != kindObject {
		admits, none = "only an instance of type "+instanceWords(r.admits), "none of them"
	}
	if r.forbidsNull {
		return "the rest beside this " + string(r.key) + " admits " + admits + ", and", none
	}
	return "the rest beside this " + string(r.key) + " admits " + admits + ", null aside, and", none + " and no null"
}

// withLiveBranches is the report of dead branches beside live ones: they are no
// variants, kept verbatim where r.kept says so. A union on an entry is judged
// against the rest of the allOf, which may admit more kinds than an object,
// none a distributed branch admits.
func (r deadReport) withLiveBranches() string {
	verb, pronoun, rest := "admit", "them", "they are no variants of the union"
	if r.deadCount == 1 {
		verb, pronoun, rest = "admits", "it", "it is no variant of the union"
	}
	if r.kept {
		rest += ", kept verbatim under Unmodeled"
	}
	rest += r.routes
	if r.entryPath != "" {
		return fmt.Sprintf("%d of the %d branches of the %s on %s %s no value the rest of the allOf admits (%s), "+
			"so no instance satisfies %s: %s", r.deadCount, len(r.branches), r.key, r.entryPath, verb, r.listed, pronoun, rest)
	}
	if r.deadAdmitOnlyNull {
		return fmt.Sprintf("%d of the %d branches of this %s %s nothing but null, which the rest of this schema keeps "+
			"out (%s), so no instance satisfies %s: %s", r.deadCount, len(r.branches), r.key, verb, r.listed, pronoun, rest)
	}
	opening, neither := r.subject()
	return fmt.Sprintf("%s %d of its branches %s %s (%s), so no instance satisfies %s: %s",
		opening, r.deadCount, verb, neither, r.listed, pronoun, rest)
}

// withoutLiveBranch is the report of a union on an allOf entry no branch of
// which lives, each but its null ones dead: the schema lowers as the rest of
// its allOf. A null branch that rest's null leaves is a oneOf's two sharing it,
// which the oneOf refuses, so no instance satisfies the schema
// (readLoweredUnion).
func (r deadReport) withoutLiveBranch(loweringContext schemactx.Context, position *schemaast.Schema) string {
	but := ""
	if len(r.branches) > r.deadCount && nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Read(position)).mayAdmit(loweringContext) {
		but = " but its null ones"
	}
	return fmt.Sprintf("none of the %d branches of the %s on %s%s admits a value the rest of the allOf admits "+
		"(%s), so no instance satisfies this schema, which lowers as the rest of the allOf",
		len(r.branches), r.key, r.entryPath, but, r.listed)
}

// diagDeadEntryUnion is the one warning schema, written at pointer, draws where
// unionSite, the union on an entry of its allOf, keeps no branch beside the
// rest of it (unionLeavesNoBranch) and the report of conjuncts sharing no value
// (docs/compilers/openapi.md#allof-disjoint-conjuncts) reports nothing, as
// where a null branch of unionSite takes a null the rest admits, which the two
// then share; schema lowered as shape.
func diagDeadEntryUnion(loweringContext schemactx.Context, schema, holder *schemaast.Schema, holderPointer jsontext.Pointer,
	holderIsAllOfEntry, deadBranchesAdmitOnlyNull bool, deadRoutes []deadRoute, pointer jsontext.Pointer, shape string,
) []ir.Diagnostic {
	comp := allOfEntries(loweringContext, schema, pointer)
	if len(disjointNames(loweringContext, schema, comp.pointer, comp.entries)) > 0 {
		return nil
	}
	if refused := diagRefusedBranches(loweringContext, schema, pointer, shape); len(refused) > 0 {
		return refused
	}
	return diagDeadBranches(loweringContext, schema, holder, holderPointer, holderIsAllOfEntry, deadBranchesAdmitOnlyNull, deadBranches(loweringContext, schema, holder), deadRoutes, pointer, false)
}

// deadRouteKind is how the discriminator beside a union routes to a
// dead branch of it.
type deadRouteKind uint8

const (
	// routeByMapping is the mapping entry keyed tag, written to target.
	routeByMapping deadRouteKind = iota + 1
	// routeByDefaultMapping is the defaultMapping, written to target.
	routeByDefaultMapping
	// routeByComponentName is the implicit route by tag, the name of the
	// component the branch names, which writes nothing.
	routeByComponentName
)

// deadRoute is a route the discriminator beside a union takes to a
// dead branch of it, which routes to no variant, as kind says, by tag to
// target.
type deadRoute struct {
	tag, target string
	kind        deadRouteKind
}

// deadRoutesOf returns the routes the discriminator beside unionSite
// takes to a dead branch: each value of its mapping and its defaultMapping
// whose chain a dead branch meets first, every branch but a null one indexed as
// indexBranches indexes a variant's, and the name of each dead branch's
// component that no entry keys and no other branch names, which OpenAPI routes
// by. A union with no dead branch has none.
func deadRoutesOf(loweringContext schemactx.Context, schema, holder *schemaast.Schema, pointer jsontext.Pointer, discriminator *schemaast.Discriminator, dead []bool) []deadRoute {
	if discriminator == nil || !slices.Contains(dead, true) {
		return nil
	}
	key := loweredKeyword(loweringContext, schema, holder)
	branches := key.branchesOf(holder)
	branchIndex := newBranchIndex(nil)
	named := map[string][]int{}
	for index, branch := range branches {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		if nullBranch(loweringContext, schemaStatement) {
			continue
		}
		branchIndex.key(loweringContext, schemaStatement, key.branchAt(pointer, index), index)
		if name, _, ok := componentNamed(loweringContext.RefScope(), referenceOf(loweringContext, schemaStatement)); ok {
			named[name] = append(named[name], index)
		}
	}
	routesToDeadBranch := func(value string) bool {
		chain, ok := chainOf(loweringContext, discriminator, value)
		if !ok {
			return false
		}
		variantIndex, _, routed := branchIndex.route(chain)
		return routed && dead[variantIndex]
	}
	var out []deadRoute
	for _, mappingEntry := range discriminator.Mapping {
		if routesToDeadBranch(mappingEntry.Target) {
			out = append(out, deadRoute{kind: routeByMapping, tag: mappingEntry.Value, target: mappingEntry.Target})
		}
		delete(named, mappingEntry.Value) // an entry keying the name overrides its route
	}
	if defaultMapping := discriminator.DefaultMapping; defaultMapping != "" && routesToDeadBranch(defaultMapping) {
		out = append(out, deadRoute{kind: routeByDefaultMapping, target: defaultMapping})
	}
	for _, name := range slices.Sorted(maps.Keys(named)) {
		if branchIndexes := named[name]; len(branchIndexes) == 1 && dead[branchIndexes[0]] {
			out = append(out, deadRoute{kind: routeByComponentName, tag: name})
		}
	}
	return out
}

// keepDeadRoutes keeps on unmodeled each route of deadRoutes that the
// discriminator of union at discriminatorPointer writes to a dead branch, which
// union's Discriminator leaves out: verbatim, keyed by its path from union's
// position as the discriminator's extensions are (discriminatorScope),
// `openapi:discriminator/mapping/<tag>` beside the union, each report paired
// with its key. Where union holds no discriminator it is kept whole, unread.
func keepDeadRoutes(loweringContext schemactx.Context, keptMap *ir.Unmodeled, union *ir.Union, deadRoutes []deadRoute, discriminatorPointer jsontext.Pointer) unmodeled.KeptReports {
	if union.Discriminator == nil {
		return nil
	}
	owner, scope := discriminatorScope(discriminatorPointer, union.Provenance.Pointer)
	var reports unmodeled.KeptReports
	for _, deadRoute := range deadRoutes {
		var at jsontext.Pointer
		switch deadRoute.kind {
		case routeByMapping:
			at = jsonpointer.Append("", "mapping", deadRoute.tag)
		case routeByDefaultMapping:
			at = jsonpointer.Append("", "defaultMapping")
		case routeByComponentName:
			continue // an implicit route writes nothing to keep
		}
		node := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: deadRoute.target}
		key := "openapi:" + scope + string(at)
		_, keptDiags := keepNode(loweringContext, keptMap, key, node, ir.ReasonDegradedLowering, owner+at)
		reports = append(reports, unmodeled.ReportsOf(key, keptDiags...)...)
	}
	return reports
}

// routesClause is what the warning of dead branches says of the routes its
// discriminator takes to them (deadRoutes), pronoun naming the branches: none
// routes, and those it writes are kept. Each route is listed by the byte order
// of what the clause says of it, which puts the defaultMapping first, then the
// mapping keys and then the names, as no order of the mapping is the
// document's.
func routesClause(deadRoutes []deadRoute, pronoun string) string {
	if len(deadRoutes) == 0 {
		return ""
	}
	tags := make([]string, 0, len(deadRoutes))
	written := false
	for _, deadRoute := range deadRoutes {
		switch deadRoute.kind {
		case routeByMapping:
			tags = append(tags, "mapping "+strconv.Quote(deadRoute.tag))
		case routeByDefaultMapping:
			tags = append(tags, "defaultMapping")
		case routeByComponentName:
			tags = append(tags, "the name "+strconv.Quote(deadRoute.tag))
		}
		written = written || deadRoute.kind != routeByComponentName
	}
	slices.Sort(tags)
	clause := "; no tag of the discriminator routes to " + pronoun + " (" + strings.Join(tags, ", ") + ")"
	if written {
		clause += ", the routes it writes kept verbatim under Unmodeled"
	}
	return clause
}

// hasLiveBranch reports whether some branch of branches is neither dead nor
// null.
func hasLiveBranch(loweringContext schemactx.Context, branches []schemaast.Subschema, dead []bool) bool {
	for i, branch := range branches {
		if !dead[i] && !nullBranch(loweringContext, loweringContext.Statements().Subschema(branch)) {
			return true
		}
	}
	return false
}

// pathFrom is the path of at below the position written at pointer.
func pathFrom(pointer, at jsontext.Pointer) string {
	return strings.TrimPrefix(string(at), string(pointer)+"/")
}

// keepsDeadUnion reports whether schema, read at the position its bindings
// place it at, writes a union beside its rest none of whose branches an
// instance of the rest satisfies, which schema reports where it is written
// (diagDeadBranches), as the lowering reads a distribution there.
func keepsDeadUnion(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	at, placed := siteOf(schema)
	if !placed || !declaresUnion(schema) {
		return false
	}
	in, _ := schemactx.InDocument(loweringContext, at.Doc)
	_, leavesNoBranch := readLoweredUnion(in, schema).besideRest.(unionLeavesNoBranch)
	return hasUnionSiblings(loweringContext, schema) && leavesNoBranch
}

// unionBranchKey is the Unmodeled key a branch of a distributed union, written
// at at, is kept under: `openapi:<keyword>/<index>`, the last two tokens of at,
// its provenance saying where it is written, beside the rest or on an allOf
// entry, as an entry's own keywords are kept. A position distributes one union
// (readConjunction), so no two branches it keeps share a key.
func unionBranchKey(at jsontext.Pointer) string {
	index := strings.LastIndexByte(string(at), '/')
	keyword := strings.LastIndexByte(string(at[:index]), '/')
	return "openapi:" + string(at[keyword+1:])
}
