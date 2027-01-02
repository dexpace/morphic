// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
)

// walkLimits are the bounds of ir's walks. An exported function of ir naming
// one sets the bound a walk stops at, and so is a walk: a caller that ignores
// its stop reads part of a document as whole.
var walkLimits = []string{"MaxWalkValues", "MaxWalkSteps"}

// walkCaller is how one production function handles a walk that stopped.
type walkCaller struct {
	// truncationHandling says who reports the stop, or why none need.
	truncationHandling string
	// readers are the functions, keyed as the table is, that ask a collector
	// of ir's what the caller's walk collected, each handling the stop as
	// truncationHandling says.
	readers []string
	// optional marks a function that may no longer name a walk because its
	// truncation handling is read from another, so the table need not find it.
	optional bool
}

// validateReports is the truncation handling of every function whose walk
// Validate's own run reports for.
const validateReports = "the Validate run reports a stopped walk once: ir/walk-truncated"

// boundedWalkCallers is every production function outside ir that names one of
// walkNames, keyed "<package from the module root>.<function>", with how it
// handles truncation. ir owns the walks and handles its own truncation.
var boundedWalkCallers = map[string]walkCaller{
	"ir/irverify.Verify": {
		truncationHandling: "one ir/walk-truncated at the root; a reader claims no absence after it",
		readers: []string{"ir/irverify.checkReferentialIntegrity", "ir/irverify.checkEmptyRefs",
			"ir/irverify.list", "ir/irverify.pathsAt"},
	},
	"ir/irverify.VerifyDiagnostics": {truncationHandling: "one ir/walk-truncated at the root, through the walk Verify takes"},

	"passes.Validate": {
		truncationHandling: "checkDanglingRefs reports one ir/walk-truncated; a reader claims no absence after it",
		readers: []string{"passes.checkDanglingRefs", "passes.checkEmptyRefs", "passes.reportedHere",
			"passes.Visit", "passes.dangling"},
	},
	"passes.Run":                     {truncationHandling: "reads the stop, as before"},
	"passes.checkGroupWalkTruncated": {truncationHandling: "reads the stop through the facts' OperationsTruncated, reporting nothing where the reference walk reported", optional: true},
	"passes.forEachPayload":          {truncationHandling: validateReports},
	"passes.checkIdempotency":        {truncationHandling: validateReports},
	"passes.checkResponseIndices":    {truncationHandling: validateReports},
	"passes.checkLinkTargets":        {truncationHandling: validateReports},
	"passes.checkMessageBindings":    {truncationHandling: validateReports},
	"passes.checkOneWay":             {truncationHandling: validateReports},
	"passes.checkDefaultResponses":   {truncationHandling: validateReports},
	"passes.checkParamBindings":      {truncationHandling: validateReports},
	"passes.checkParamReferences":    {truncationHandling: validateReports},
	"passes.groups":                  {truncationHandling: "validate, last in every run, reports for the name reader"},
	"passes.headers":                 {truncationHandling: "validate, last in every run, reports for the name reader"},
	"passes.sortedOperations":        {truncationHandling: validateReports},
	"passes.graphqlReachableTypes":   {truncationHandling: "reads the stop; its type walks are cut only where the run's document walk is"},
	"passes.appendTypeIDs":           {truncationHandling: "cut only where the run's document walk is"},

	"ir/irfacts.document":            {truncationHandling: "Index.OperationsTruncated says the facts read from operations answer for part"},
	"ir/irfacts.callbackOperations":  {truncationHandling: "Index.OperationsTruncated says the facts read from operations answer for part"},
	"ir/irfacts.seedGroups":          {truncationHandling: "Index.OperationsTruncated says the facts read from operations answer for part"},
	"ir/irfacts.OperationsTruncated": {truncationHandling: "returns the stop, for the callers above and for Validate's group check"},

	"ir/irtest.UsedIDSpaces":     {truncationHandling: "returns the stop beside the spaces", readers: []string{"ir/irtest.UsedIDSpaces"}},
	"ir/irtest.AllocatingVisits": {truncationHandling: "lists a stopped walk as a path"},
	"internal/census.add":        {truncationHandling: "reads the stop"},
	"internal/harness.appendPruned": {
		truncationHandling: "a stopped walk only leaves fewer nodes exempted from comparison, never hiding a sequence-order difference",
	},
	"internal/harness.carriers": {
		truncationHandling: "a carrier a stopped walk did not reach skips its case as instance not found, so no instance is admitted unread",
	},
	"engine/report.unmodeledAtOrBelow": {truncationHandling: "reads the stop"},

	"emitters/plan.operationPlans": {truncationHandling: validateReports},

	"compilers/openapi/internal/promotion.UnreadExtensions": {
		truncationHandling: "its visitor prunes at every Unmodeled, so it stops only where a visitor shown everything does, and validate reports",
	},
	"compilers/openapi.attachUnmodeledTargets": {
		truncationHandling: "returns false on a stopped or cancelled walk so pruning is skipped and no live type is dropped; the caller checks ctx.Err() before returning the document",
	},
	"compilers/openapi.pruneUnreferencedTypes": {
		truncationHandling: "a stopped walk removes no type, so no live anonymous type is dropped",
	},
	"compilers/openapi.anonymousEdges": {
		truncationHandling: "ir.TypeEdges stops only inside a value, and no value this compiler lowers refers to a type",
	},
	"compilers/openapi/internal/schema.nodePairs": {
		truncationHandling: "a stopped walk leaves the IDs past it in the encodings compared, so two nodes naming others there read apart and none shows alike falsely",
	},
	"compilers/openapi/internal/schema.annotationsOf": {
		truncationHandling: "one node lies far within the walk's bounds, its values nesting no deeper than the compiler's own limit, so no walk of one stops",
	},
}

// walkNames returns ir's walks, read off ir: its exported functions that name
// one of walkLimits.
func walkNames(ir *decls.Package) []string {
	var names []string
	for _, limit := range walkLimits {
		for _, fn := range ir.FuncsUsing(ir.Types.Scope().Lookup(limit)) {
			if f, ok := ir.Types.Scope().Lookup(fn).(*types.Func); ok && f.Exported() {
				names = append(names, fn)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// collectorQueries returns, as "Type.Method", each exported method of an
// exported ir type that collects as a walk's visitor, bar Visit and Cycle: the
// questions a reader asks of what a walk collected.
func collectorQueries(ir *decls.Package) []string {
	visitor, ok := ir.Types.Scope().Lookup("Visitor").Type().Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var queries []string
	for tn := range ir.Objects[*types.TypeName]() {
		named, isNamed := tn.Type().(*types.Named)
		if !tn.Exported() || !isNamed || !types.Implements(types.NewPointer(named), visitor) {
			continue
		}
		for m := range named.Methods() {
			if m.Exported() && m.Name() != "Visit" && m.Name() != "Cycle" {
				queries = append(queries, tn.Name()+"."+m.Name())
			}
		}
	}
	slices.Sort(queries)
	return queries
}

// walkUses returns, for one package loadedPackage outside ir, the functions
// naming each of names in loadedPackage's own copy of ir, keyed as the table
// is: a name with no dot is a package-level object, and "Type.Method" a method.
func walkUses(loadedPackage *decls.Package, names []string) map[string][]string {
	rel := strings.TrimPrefix(loadedPackage.Types.Path(), module+"/")
	// Only a direct import names a walk, and only its own copy of ir holds the
	// objects: one reached through another package may be a stub.
	i := slices.IndexFunc(loadedPackage.Types.Imports(), func(imp *types.Package) bool { return imp.Path() == module+"/ir" })
	if rel == "ir" || i < 0 {
		return nil
	}
	scope := loadedPackage.Types.Imports()[i].Scope()
	uses := map[string][]string{}
	for _, name := range names {
		typ, method, isMethod := strings.Cut(name, ".")
		obj := scope.Lookup(typ)
		if isMethod && obj != nil {
			obj, _, _ = types.LookupFieldOrMethod(types.NewPointer(obj.Type()), true, obj.Pkg(), method)
		}
		if obj == nil {
			continue
		}
		for _, fn := range loadedPackage.FuncsUsing(obj) {
			uses[name] = append(uses[name], rel+"."+fn)
		}
		uses[name] = append(uses[name], valuesNaming(loadedPackage, rel, obj)...)
	}
	return uses
}

// valuesNaming returns rel.<name> for each package-level var or const of
// loadedPackage whose declaration names obj: a walk held in a func value is
// called through the value, which no function names the walk for, so the value
// answers for a stop.
func valuesNaming(loadedPackage *decls.Package, rel string, obj types.Object) []string {
	var out []string
	for _, f := range loadedPackage.Syntax {
		for _, decl := range f.Decls {
			gen, isGen := decl.(*ast.GenDecl)
			if !isGen {
				continue
			}
			for _, spec := range gen.Specs {
				value, isValue := spec.(*ast.ValueSpec)
				if isValue && namesObject(loadedPackage, value, obj) {
					out = append(out, rel+"."+value.Names[0].Name)
				}
			}
		}
	}
	return out
}

// namesObject reports whether node names obj anywhere in it.
func namesObject(loadedPackage *decls.Package, node ast.Node, obj types.Object) bool {
	for n := range ast.Preorder(node) {
		if ident, isIdent := n.(*ast.Ident); isIdent && loadedPackage.Info.Uses[ident] == obj {
			return true
		}
	}
	return false
}

// walkCallerFindings returns, sorted, a line for each function of pkgs that
// names one of walks and has no entry in table, each entry no such function
// matches unless it is optional, each function asking one of queries that no
// entry lists among its readers, and each listed reader asking none.
func walkCallerFindings(pkgs []*decls.Package, walks, queries []string, table map[string]walkCaller) []string {
	var findings []string
	found, read := map[string]bool{}, map[string]bool{}
	for _, loadedPackage := range pkgs {
		for name, fns := range walkUses(loadedPackage, walks) {
			for _, key := range fns {
				found[key] = true
				if _, listed := table[key]; !listed {
					findings = append(findings, fmt.Sprintf("%s names ir.%s and has no entry in boundedWalkCallers for a walk that stopped", key, name))
				}
			}
		}
		for name, fns := range walkUses(loadedPackage, queries) {
			for _, key := range fns {
				read[key] = true
				if !listsReader(table, key) {
					findings = append(findings, fmt.Sprintf("%s asks ir.%s of what a walk collected and is no caller's reader in boundedWalkCallers", key, name))
				}
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(table)) {
		if !found[key] && !table[key].optional {
			findings = append(findings, fmt.Sprintf("boundedWalkCallers lists %s, which names no walk", key))
		}
		for _, reader := range table[key].readers {
			if !read[reader] {
				findings = append(findings, fmt.Sprintf("boundedWalkCallers lists %s as a reader for %s, which asks no collector", reader, key))
			}
		}
	}
	slices.Sort(findings)
	return slices.Compact(findings)
}

// listsReader reports whether an entry of table lists key among its readers.
func listsReader(table map[string]walkCaller, key string) bool {
	for _, walkCaller := range table {
		if slices.Contains(walkCaller.readers, key) {
			return true
		}
	}
	return false
}

// irDecls returns ir's own load among pkgs.
func irDecls(t *testing.T, pkgs []*decls.Package) *decls.Package {
	t.Helper()
	i := slices.IndexFunc(pkgs, func(loadedPackage *decls.Package) bool { return loadedPackage.Types.Path() == module+"/ir" })
	require.GreaterOrEqual(t, i, 0, "the load holds ir")
	return pkgs[i]
}

// TestWalks_EveryCallerAnswersForAStop holds every production function that
// reads a document through one of ir's bounded walks to truncation handling for
// a walk that stopped, and every function asking an ir collector what a walk
// collected to a caller whose entry covers it, read off the code and not off a
// list kept beside it: one added without an entry, or one gone and left in the
// table, fails here. It cannot see a reader of a collector a package keeps
// itself, such as a check's own maps, nor one handed a stop as a bool.
func TestWalks_EveryCallerAnswersForAStop(t *testing.T) {
	t.Parallel()
	pkgs, err := productionLoad()
	require.NoError(t, err)
	ir := irDecls(t, pkgs)
	walks, queries := walkNames(ir), collectorQueries(ir)
	require.Equal(t, []string{"ForEachGroup", "ForEachOperation", "ForEachOperationAt", "TypeEdges", "WalkDocument", "WalkDocumentContext"}, walks,
		"the walks ir offers; a new one is held here once its callers are")
	require.NotEmpty(t, queries, "ir's collectors answer questions")

	for _, finding := range walkCallerFindings(pkgs, walks, queries, boundedWalkCallers) {
		t.Error(finding)
	}
	for key, walkCaller := range boundedWalkCallers {
		assert.NotEmpty(t, walkCaller.truncationHandling, "%s gives no truncation handling", key)
	}
}

// TestWalkCallerFindings_ReportsWhatTheTableDoesNotHold plants the failures the
// test above holds: a function added to passes that names a walk, whose result
// it drops, one asking a collector that no entry lists as a reader, and a
// table entry, and a reader, that no function matches.
func TestWalkCallerFindings_ReportsWhatTheTableDoesNotHold(t *testing.T) {
	// Not in parallel: go/types can race when two checks share an import
	// (golang/go#81122).
	base, err := decls.Load(module + "/passes")
	require.NoError(t, err)
	irPkg, err := decls.Load(module + "/ir")
	require.NoError(t, err)
	synthetic := typeCheckSyntheticFile(t, base, "zz_planted_walk.go", `package passes

import "github.com/dexpace/morphic/ir"

func plantedWalk(doc *ir.Document) { ir.WalkDocument(doc, "") }

var plantedValue = ir.WalkDocument

func plantedReader(refs *ir.IDReferences) bool { return refs.Declares(nil, "") }
`)

	table := map[string]walkCaller{"passes.ghost": {truncationHandling: "none", readers: []string{"passes.ghostReader"}}}
	for key, walkCaller := range boundedWalkCallers {
		if strings.HasPrefix(key, "passes.") {
			table[key] = walkCaller
		}
	}

	got := walkCallerFindings([]*decls.Package{synthetic}, walkNames(irPkg), collectorQueries(irPkg), table)

	assert.Equal(t, []string{
		"boundedWalkCallers lists passes.ghost, which names no walk",
		"boundedWalkCallers lists passes.ghostReader as a reader for passes.ghost, which asks no collector",
		"passes.plantedReader asks ir.IDReferences.Declares of what a walk collected and is no caller's reader in boundedWalkCallers",
		"passes.plantedValue names ir.WalkDocument and has no entry in boundedWalkCallers for a walk that stopped",
		"passes.plantedWalk names ir.WalkDocument and has no entry in boundedWalkCallers for a walk that stopped",
	}, got)
}
