// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"go/ast"
	"go/types"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// deepDoc returns a document whose one example value nests past ir.MaxWalkDepth,
// so a walk over it is cut short.
func deepDoc() *ir.Document {
	value := ir.Value{Kind: ir.ValueNull}
	for range ir.MaxWalkDepth {
		value = ir.Value{Kind: ir.ValueList, List: []ir.Value{value}}
	}
	model := &ir.Model{ID: "type/x/M", Examples: []ir.Example{{Value: &value}}}
	return &ir.Document{Types: ir.TypeRegistry{model.ID: model}}
}

// TestVerify_ReportsTruncationOnce holds Verify to stating a cut-short walk once:
// it is one fact about the document, however many of the checks the walk carries
// reached past the cap.
func TestVerify_ReportsTruncationOnce(t *testing.T) {
	t.Parallel()
	var truncations int
	for _, violation := range Verify(deepDoc()) {
		if violation.Code != "ir/walk-truncated" {
			continue
		}
		truncations++
		assert.Equal(t, "document", violation.Path, "truncation is a fact about the document, not about a node")
		assert.Equal(t, "document nests deeper or unfolds larger than the bounded walk reads; part of it went unchecked",
			violation.Message)
	}
	assert.Equal(t, 1, truncations)
}

// runCheck runs the one walking check newCheck over doc as Verify runs every
// check: in one walk that reads the declarations too. It returns what the check
// reports and whether the walk was cut short.
func runCheck(newCheck func(*ir.Document) walkCheck, doc *ir.Document) ([]Violation, bool) {
	return walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument, []func(*ir.Document) walkCheck{newCheck})
}

// TestVerify_WalksTheDocumentOnce counts the walks Verify makes, through the walk
// verify is handed: one, carrying the declarations and every walking check. It
// is what holds the walking checks to sharing one traversal, which no result can
// show, since running each in a walk of its own reports the same. The counted
// run must also report what Verify does, so the count is of the real run.
func TestVerify_WalksTheDocumentOnce(t *testing.T) {
	t.Parallel()
	doc := deepDoc()
	var walks, visitors int
	got := verify(doc, func(root any, path string, vs ...ir.Visitor) bool {
		walks++
		visitors = len(vs)
		return ir.WalkDocument(root, path, vs...)
	})

	assert.Equal(t, 1, walks, "every walking check must share one walk of the document")
	assert.Equal(t, 1+len(walkChecks(true)), visitors, "the walk carries the declarations and every walking check")
	assert.Equal(t, Verify(doc), got, "the counted run reports what Verify does")
}

// TestWalkWith_ReportsInTheOrderGiven pins the order walkWith concatenates the
// reports in, which Verify's sort leaves visible only where two checks place one
// code at one path.
func TestWalkWith_ReportsInTheOrderGiven(t *testing.T) {
	t.Parallel()
	reportingOnly := func(code string) func(*ir.Document) walkCheck {
		return func(*ir.Document) walkCheck {
			return walkCheck{report: func(declarations) []Violation { return []Violation{{Code: code}} }}
		}
	}
	doc := &ir.Document{}
	got, truncated := walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument,
		[]func(*ir.Document) walkCheck{reportingOnly("second"), reportingOnly("first")})
	assert.False(t, truncated)
	assert.Equal(t, []Violation{{Code: "second"}, {Code: "first"}}, got)
}

// TestVerify_WalksOnlyThroughTheSharedWalk holds the other half, which counting
// cannot see: a check that walked the document itself would not go through the
// walk verify is handed. Of the traversals ir offers, irverify's production
// code may name only ir.WalkDocument, and only in Verify and VerifyDiagnostics,
// which hand it on.
func TestVerify_WalksOnlyThroughTheSharedWalk(t *testing.T) {
	t.Parallel()
	loadedPackage := verifyDecls(t)
	irAsSeen, reaches := loadedPackage.Imported(irPath)
	require.True(t, reaches, "this package must import ir")
	for traversal, want := range map[string][]string{
		"WalkDocument":     {"Verify", "VerifyDiagnostics"},
		"ForEachOperation": nil,
		"TypeEdges":        nil,
	} {
		obj := irAsSeen.Scope().Lookup(traversal)
		require.NotNil(t, obj, "the ir package must declare %s", traversal)
		assert.Equal(t, want, loadedPackage.FuncsUsing(obj), "the functions that walk the document through ir.%s", traversal)
	}
}

// TestWalkChecks_ListsEveryWalkingCheck holds walkChecks to every function shaped
// like a walking check, so none is written and left out of the walk, where it
// would check nothing.
func TestWalkChecks_ListsEveryWalkingCheck(t *testing.T) {
	t.Parallel()
	listed := map[string]bool{}
	for _, check := range walkChecks(true) {
		listed[checkName(check)] = true
	}
	shape, err := verifyDecls(t).Named("walkCheck")
	require.NoError(t, err)
	var shaped int
	for _, fn := range packageFuncs(t) {
		if !isCheckShaped(fn.sig, shape) {
			continue
		}
		shaped++
		assert.True(t, listed[fn.name], "%s is shaped like a walking check but is not in walkChecks", fn.name)
	}
	assert.Len(t, listed, shaped, "walkChecks lists each check once, and only functions shaped like one")
}

// checkName is a walkChecks entry's function name, without its package path:
// for a check another function builds, as checkProvenance does, that
// function's name. A name with no dot after its last slash is returned whole.
func checkName(check func(*ir.Document) walkCheck) string {
	full := runtime.FuncForPC(reflect.ValueOf(check).Pointer()).Name()
	parts := strings.Split(full[strings.LastIndex(full, "/")+1:], ".")
	if len(parts) < 2 {
		return full
	}
	return parts[1]
}

// packageFunc is one function this package's production sources declare: its
// name and its signature.
type packageFunc struct {
	name string
	sig  *types.Signature
}

// packageFuncs returns every function declared in this package's production
// sources, methods included.
func packageFuncs(t *testing.T) []packageFunc {
	t.Helper()
	loadedPackage := verifyDecls(t)
	var out []packageFunc
	for _, f := range loadedPackage.Syntax {
		for _, decl := range f.Decls {
			fn, isFunc := decl.(*ast.FuncDecl)
			if !isFunc {
				continue
			}
			obj, isFuncObj := loadedPackage.Info.Defs[fn.Name].(*types.Func)
			require.True(t, isFuncObj, "%s declares no function object", fn.Name.Name)
			sig, isSig := obj.Type().(*types.Signature)
			require.True(t, isSig, "%s has no signature", fn.Name.Name)
			out = append(out, packageFunc{name: fn.Name.Name, sig: sig})
		}
	}
	require.NotEmpty(t, out, "the package must declare functions")
	return out
}

// isCheckShaped reports whether sig is a walking check's: it takes the document
// and returns a walkCheck, or returns a function that does, as checkProvenance
// does.
func isCheckShaped(sig *types.Signature, shape types.Type) bool {
	if sig.Recv() != nil || sig.Results().Len() != 1 {
		return false
	}
	if built, builds := sig.Results().At(0).Type().(*types.Signature); builds {
		sig = built
	}
	params, results := sig.Params(), sig.Results()
	if params.Len() != 1 || results.Len() != 1 {
		return false
	}
	doc, isPtr := params.At(0).Type().(*types.Pointer)
	return isPtr && types.TypeString(doc.Elem(), nil) == irPath+".Document" &&
		types.Identical(results.At(0).Type(), shape)
}
