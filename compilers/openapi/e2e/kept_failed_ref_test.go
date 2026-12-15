// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// keptFailedRefObject is an entry beside a failed $ref that declares a member.
const keptFailedRefObject = "{type: object, properties: {b: {type: string}}}"

// keptBesideARef is the warnings a 3.0 document draws for each keyword written
// beside a $ref at the pointer given, which 3.0 ignores and 3.1 applies.
func keptBesideARef(version, entry string, keywords ...string) []keptFinding {
	if version != "3.0.3" {
		return nil
	}
	var out []keptFinding
	for _, keyword := range keywords {
		out = append(out, keptFinding{
			severity: ir.SeverityWarning, code: diag.LaterVersionConstruct, at: entry + "/" + keyword,
		})
	}
	return out
}

func TestKeptFailedRef_TheFailureIsReportedOnceWhereTheRefIsWritten(t *testing.T) {
	t.Parallel()
	for _, version := range keptKeywordVersions {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			schemas := []string{
				"Y: {allOf: [{$ref: '#/components/schemas/Ghost', minLength: 2}, " + keptFailedRefObject + "]}",
				"Z: {allOf: [{$ref: '#/components/schemas/Ghost', x-a: 1}, " + keptFailedRefObject + "]}",
			}
			inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
				_, diags := compileAnnotationSpec(t, "failed", admissionSpec(version, "", schemas...))
				var errs []ir.Diagnostic
				for _, diagnostic := range diags {
					if diagnostic.Severity == ir.SeverityError {
						errs = append(errs, diagnostic)
					}
				}
				require.Len(t, errs, 2, "one error for each failed $ref: %v", errs)
				for _, diagnostic := range errs {
					require.Equal(t, diag.UnresolvedRef, diagnostic.Code)
				}
			})
		})
	}
}

func TestKeptFailedRef_AUnionBranchWithAFailedRefIsKeptWhole(t *testing.T) {
	t.Parallel()
	for _, version := range keptKeywordVersions {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			schemas := []string{
				"YUnion: {type: object, properties: {b: {type: string}}, " +
					"oneOf: [{$ref: '#/components/schemas/Ghost', description: why}]}",
			}
			inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
				doc, _ := compileAnnotationSpec(t, "union", admissionSpec(version, "", schemas...))
				requireKeptKeywords(t, "YUnion", keptKeywordsOf(doc, "YUnion"), degradedKept("openapi:oneOf"),
					"/components/schemas/YUnion/oneOf", false)
			})
		})
	}
}

func TestKeptFailedRef_AResolvedRefKeepsWhatIsWrittenBesideIt(t *testing.T) {
	t.Parallel()
	for _, version := range keptKeywordVersions {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			schemas := []string{
				"Ok: {type: object}",
				"YOk: {allOf: [{$ref: '#/components/schemas/Ok', description: why, properties: {a: {type: string}}, minLength: 2}]}",
			}
			inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
				doc, diags := compileAnnotationSpec(t, "resolved", admissionSpec(version, "", schemas...))
				// What the entry writes beside its $ref is a conjunct of the
				// composition: the member merges, the note is the model's, and
				// only the bound a model cannot hold is kept.
				requireKeptKeywords(t, "YOk", keptKeywordsOf(doc, "YOk"),
					degradedKept("openapi:minLength"), "/components/schemas/YOk/allOf/0", false)
				yok := requireModelNode(t, doc, componentID("YOk"))
				assert.Equal(t, []string{"a"}, propertyNames(yok), "the member beside the $ref merges")
				assert.Equal(t, "why", yok.Docs.Description)
				keptFindingsUnder(t, diags, "YOk", append([]keptFinding{
					keptDegraded("/allOf/0", "minLength"),
				}, keptBesideARef(version, "/allOf/0", "description", "properties", "minLength")...))
			})
		})
	}
}

// keptUnresolved is the error a $ref naming nothing draws where it is written.
func keptUnresolved(at, target string) keptFinding {
	return keptFinding{severity: ir.SeverityError, code: diag.UnresolvedRef, at: at, words: []string{target}}
}

// TestKeptFailedRef_EveryKeyBesideAFailedRefIsKeptAndTheFailureReportedOnce
// holds a $ref naming nothing beside keywords on an entry, in either order of
// the entries and alone: it admits every kind and cuts nothing, so each
// position lowers as the same entry without the $ref, the reference kept once
// and its failure reported once.
func TestKeptFailedRef_EveryKeyBesideAFailedRefIsKeptAndTheFailureReportedOnce(t *testing.T) {
	t.Parallel()
	const ghost = "{$ref: '#/components/schemas/Ghost', description: why, properties: {a: {type: string}}, minLength: 2}"
	for _, version := range keptKeywordVersions {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			schemas := []string{
				"Y: {allOf: [" + ghost + ", " + keptFailedRefObject + "]}",
				"YRev: {allOf: [" + keptFailedRefObject + ", " + ghost + "]}",
				"YAlone: {allOf: [" + ghost + "]}",
			}
			inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
				doc := requireLowersWithoutRefs(t, version, schemas, []string{"$ref: '#/components/schemas/Ghost', "}, 3)
				for _, name := range []string{"Y", "YRev"} {
					_, ok := propertyByWire(requireModelOf(t, doc, name), "b")
					assert.True(t, ok, "%s: the member the other conjunct declares is typed", name)
				}
			})
		})
	}
}

func TestKeptFailedRef_SeveralFailedRefsAreKeptByAscendingReferenceText(t *testing.T) {
	t.Parallel()
	for _, version := range keptKeywordVersions {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			schemas := []string{
				"First: {allOf: [{$ref: '#/components/schemas/Ghost'}, {$ref: '#/components/schemas/Ghost2'}, " + keptFailedRefObject + "]}",
				"Second: {allOf: [{$ref: '#/components/schemas/Ghost2'}, {$ref: '#/components/schemas/Ghost'}, " + keptFailedRefObject + "]}",
			}
			inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
				doc, diags := compileAnnotationSpec(t, "ghosts", admissionSpec(version, "", schemas...))
				for _, name := range []string{"First", "Second"} {
					got := keptKeywordsOf(doc, name)
					require.Equal(t, degradedKept("openapi:$ref/0", "openapi:$ref/1"), keptKeywordReasons(got), name)
					assert.Equal(t, `"#/components/schemas/Ghost"`, got["openapi:$ref/0"][0].value, name)
					assert.Equal(t, `"#/components/schemas/Ghost2"`, got["openapi:$ref/1"][0].value, name)
				}
				keptFindingsUnder(t, diags, "First", []keptFinding{
					keptUnresolved("/allOf/0", "Ghost"), keptUnresolved("/allOf/1", "Ghost2"),
				})
				keptFindingsUnder(t, diags, "Second", []keptFinding{
					keptUnresolved("/allOf/0", "Ghost2"), keptUnresolved("/allOf/1", "Ghost"),
				})
			})
		})
	}
}

// TestKeptFailedRef_ARefInsideAnEntryOrAtAnItemIsKept holds a $ref naming
// nothing inside a wrapper entry and at a list's element: each lowers as the
// same schema without the $ref, the reference kept once.
func TestKeptFailedRef_ARefInsideAnEntryOrAtAnItemIsKept(t *testing.T) {
	t.Parallel()
	const ghost = "{$ref: '#/components/schemas/Ghost', minLength: 2}"
	for _, version := range keptKeywordVersions {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			schemas := []string{
				"Nest: {allOf: [{allOf: [" + ghost + "]}, " + keptFailedRefObject + "]}",
				"Items: {type: array, items: {allOf: [" + ghost + "]}}",
			}
			inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
				requireLowersWithoutRefs(t, version, schemas, []string{"$ref: '#/components/schemas/Ghost', "}, 2)
			})
		})
	}
}

func TestKeptFailedRef_ARefOnALoopIsKeptLikeOneThatNamesNothing(t *testing.T) {
	t.Parallel()
	for _, version := range keptKeywordVersions {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			// Self's first entry names itself: the chain of $refs it starts leads
			// back to it, and lands on no schema. Into's entry names a schema on a
			// loop, which admits every kind, so Into lowers as over a schema
			// writing nothing: the $ref and its bound kept, no Base.
			schemas := []string{
				"LA: {$ref: '#/components/schemas/LB'}",
				"LB: {$ref: '#/components/schemas/LA'}",
				"Self: {allOf: [{$ref: '#/components/schemas/Self/allOf/0', minLength: 2}, " + keptFailedRefObject + "]}",
				"Into: {allOf: [{$ref: '#/components/schemas/LA', minLength: 2}, " + keptFailedRefObject + "]}",
			}
			inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
				doc, diags := compileAnnotationSpec(t, "loop", admissionSpec(version, "", schemas...))
				got := keptKeywordsOf(doc, "Self")
				require.Equal(t, degradedKept("openapi:$ref", "openapi:minLength"), keptKeywordReasons(got), "Self")
				assert.Equal(t, `"#/components/schemas/Self/allOf/0"`, got["openapi:$ref"][0].value)
				into := keptKeywordsOf(doc, "Into")
				assert.Contains(t, into, "openapi:$ref", "Into: the reference is kept")
				assert.Contains(t, into, "openapi:minLength", "Into: the bound beside it is kept")
				assert.Nil(t, requireModelOf(t, doc, "Into").Base, "Into: the loop is no base")
				var cycles int
				for _, diagnostic := range diags {
					if diagnostic.Severity == ir.SeverityError {
						require.Equal(t, diag.CyclicRef, diagnostic.Code, "a loop is reported by the cycle's own finding")
						cycles++
					}
				}
				assert.Equal(t, 2, cycles, "each loop is reported once")
			})
		})
	}
}
