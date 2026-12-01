// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pass"
)

// The cases of a three-case product: nothing written, a keyword, and its other
// value. A case's source holds its name, which stands in below for what the
// case compiles to.
const (
	caseNone  = 0
	caseWrite = 1
	caseOther = 2
)

// presenceProduct is a product of the three cases, each writing the document
// write gives it, with its source holding its name.
func presenceProduct(write func(i int) CaseDocument) fake {
	axes := []Axis{coreAxis("c", "none", "kw", "kw~")}
	return fake{axes: axes, write: func(at []int) (CaseDocument, bool) {
		doc := write(at[0])
		doc.Sources = []compilers.Source{{Path: "spec.json", Data: []byte(axes[0].Values[at[0]].Name)}}
		return doc, true
	}}
}

// carriedDocs writes the keyword as a carried one: its case names the absent
// and the other case, as the cases of a format do.
func carriedDocs(i int) CaseDocument {
	if i != caseWrite {
		return CaseDocument{}
	}
	return CaseDocument{Absent: []int{caseNone}, Other: []int{caseOther}, Carried: true}
}

// swapDocuments makes each case compile to the document of the source's name
// in docs, drawing the diagnostics diags names, and a compile error where fail
// names the source.
func swapDocuments(t *testing.T, docs map[string]*ir.Document, diags map[string][]ir.Diagnostic, fail string) {
	t.Helper()
	swapCompile(t, func(_ context.Context, _ string, data []byte, _ []pass.Pass) (*ir.Document, []ir.Diagnostic, error) {
		if string(data) == fail {
			return nil, nil, assert.AnError
		}
		return docs[string(data)], diags[string(data)], nil
	})
}

// named returns the sound document titled name, as the case of that name compiles to.
func named(name string) *ir.Document {
	doc := soundDoc()
	doc.Name = name
	return doc
}

// presenceOf returns the presence verdict of the keyword's case of product
// fakeValue.
func presenceOf(t *testing.T, fakeValue fake) Verdict {
	t.Helper()
	res, ok := CheckCase(t.Context(), fakeValue, []int{caseWrite})
	require.True(t, ok)
	require.Equal(t, "kw", res.Spec)
	for _, verdict := range res.Verdicts {
		if verdict.Oracle == OraclePresence {
			return verdict
		}
	}
	t.Fatal("no presence verdict")
	return Verdict{}
}

// TestPresent_JudgesAKeywordAgainstItsNeighbours holds each outcome of the
// oracle to the three documents a case compiles to, as fake compiles stand
// for them: a name written is a document of that name.
func TestPresent_JudgesAKeywordAgainstItsNeighbours(t *testing.T) {
	for _, tc := range []struct {
		name    string
		write   func(i int) CaseDocument
		docs    map[string]string // what each case compiles to
		outcome Outcome
		detail  string
	}{
		{"carried and differing from both", carriedDocs,
			map[string]string{"none": "a", "kw": "b", "kw~": "c"}, OutcomeOK, ""},
		{"carried and equal to absent", carriedDocs,
			map[string]string{"none": "a", "kw": "a", "kw~": "c"}, OutcomeNotCarried, "changes nothing\nequal to none"},
		{"carried and equal to its other value", carriedDocs,
			map[string]string{"none": "a", "kw": "b", "kw~": "b"}, OutcomeNotCarried, "value discarded\nequal to kw~"},
		{"carried and equal to everything", carriedDocs,
			map[string]string{"none": "a", "kw": "a", "kw~": "a"}, OutcomeNotCarried, "changes nothing\nequal to none"},
		{"carried with no other value", func(i int) CaseDocument {
			doc := carriedDocs(i)
			doc.Other = nil
			return doc
		}, map[string]string{"none": "a", "kw": "b", "kw~": "b"}, OutcomeOK, ""},
		{"replacing and differing from its other value", replacingDocs,
			map[string]string{"none": "b", "kw": "b", "kw~": "c"}, OutcomeOK, ""},
		{"replacing and equal to its other value", replacingDocs,
			map[string]string{"none": "a", "kw": "b", "kw~": "b"}, OutcomeNotCarried, "value discarded\nequal to kw~"},
		{"replacing, nothing carrying it, and equal to its other value", replacingNotCarriedDocs,
			map[string]string{"none": "a", "kw": "b", "kw~": "b"}, OutcomeOK, ""},
		{"replacing, nothing carrying it, and differing from its other value", replacingNotCarriedDocs,
			map[string]string{"none": "b", "kw": "b", "kw~": "c"}, OutcomeNotCarried, "carried\nwhy not\ndiffers from kw~"},
		{"not carried and equal to absent", notCarriedDocs,
			map[string]string{"none": "a", "kw": "a", "kw~": "c"}, OutcomeOK, ""},
		{"not carried and differing from absent", notCarriedDocs,
			map[string]string{"none": "a", "kw": "b", "kw~": "b"}, OutcomeNotCarried,
			"carried\nwhy not\ndiffers from none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			docs := map[string]*ir.Document{}
			for n, title := range tc.docs {
				docs[n] = named(title)
			}
			swapDocuments(t, docs, nil, "")

			verdict := presenceOf(t, presenceProduct(tc.write))

			assert.True(t, verdict.Asked())
			assert.Equal(t, tc.outcome, verdict.Outcome)
			assert.Equal(t, tc.detail, verdict.Detail)
		})
	}
}

// replacingDocs writes the keyword as one replacing a member its target
// writes: the none case writes the keyword too, so it is no neighbour to compare.
func replacingDocs(i int) CaseDocument {
	doc := carriedDocs(i)
	doc.Replaces = true
	return doc
}

// replacingNotCarriedDocs writes the keyword as one replacing a member its
// target writes that nothing carries: it is held to its other value alone.
func replacingNotCarriedDocs(i int) CaseDocument {
	doc := notCarriedDocs(i)
	if i == caseWrite {
		doc.Replaces, doc.Other = true, []int{caseOther}
	}
	return doc
}

// notCarriedDocs writes the keyword as one nothing carries, with a reason.
func notCarriedDocs(i int) CaseDocument {
	if i != caseWrite {
		return CaseDocument{}
	}
	return CaseDocument{Absent: []int{caseNone}, Reason: "why not"}
}

// TestPresent_ComparesTheDocumentAlone holds the comparison to what the case
// says: a difference in the diagnostics or in the source table is none, so a
// keyword announced and dropped is found, and a case whose source text differs
// from its neighbour's does not read as different.
func TestPresent_ComparesTheDocumentAlone(t *testing.T) {
	announced := []ir.Diagnostic{{Severity: ir.SeverityWarning, Code: "openapi/validation-no-effect", Message: "noticed"}}
	docs := map[string]*ir.Document{"none": named("a"), "kw": named("a"), "kw~": named("c")}
	docs["kw"].Sources = []ir.SourceInfo{{Format: "openapi@3.1", Path: "api.yaml", Hash: "deadbeef"}}
	docs["kw"].Diagnostics = announced
	swapDocuments(t, docs, map[string][]ir.Diagnostic{"kw": announced}, "")

	verdict := presenceOf(t, presenceProduct(carriedDocs))

	assert.Equal(t, OutcomeNotCarried, verdict.Outcome, "a diagnostic and a source hash are no difference")
	assert.Equal(t, "changes nothing\nequal to none", verdict.Detail)
}

// TestPresent_LeavesTheKeptDocumentAsItWas holds the comparison to a copy: a
// shard keeps each document for the oracles after this one.
func TestPresent_LeavesTheKeptDocumentAsItWas(t *testing.T) {
	docs := map[string]*ir.Document{"none": named("a"), "kw": named("b"), "kw~": named("c")}
	diags := map[string][]ir.Diagnostic{"kw": {{Severity: ir.SeverityInfo, Code: "x/y", Message: "m"}}}
	docs["kw"].Diagnostics = diags["kw"]
	swapDocuments(t, docs, diags, "")
	fake := presenceProduct(carriedDocs)
	shard := newShard(fake, fake.axes, []int{caseWrite})

	_, ok := shard.check(t.Context(), []int{caseWrite})
	require.True(t, ok)

	kept, ok := shard.compile(t.Context(), []int{caseWrite})
	require.True(t, ok)
	assert.NotEmpty(t, kept.doc.Sources)
	assert.Equal(t, diags["kw"], kept.diags)
	assert.Equal(t, diags["kw"], kept.doc.Diagnostics)
}

func TestPresent_DeclinesWhatItCannotCompare(t *testing.T) {
	boom := []ir.Diagnostic{{Severity: ir.SeverityError, Code: "x/refused", Message: "refused"}}
	same := map[string]*ir.Document{"none": named("a"), "kw": named("b"), "kw~": named("c")}
	for _, tc := range []struct {
		name  string
		write func(i int) CaseDocument
		diags map[string][]ir.Diagnostic
		want  Decline
	}{
		{"an error diagnostic on the keyword's case", carriedDocs, map[string][]ir.Diagnostic{"kw": boom}, DeclineErrorDiagnostic},
		{"an error diagnostic on the absent case", carriedDocs, map[string][]ir.Diagnostic{"none": boom}, DeclineErrorDiagnostic},
		{"an error diagnostic on the other case", carriedDocs, map[string][]ir.Diagnostic{"kw~": boom}, DeclineErrorDiagnostic},
		{"an error diagnostic beside a keyword nothing carries", notCarriedDocs, map[string][]ir.Diagnostic{"none": boom}, DeclineErrorDiagnostic},
		{"a case that names no neighbour", func(int) CaseDocument { return CaseDocument{} }, nil, DeclineNoConstruct},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swapDocuments(t, same, tc.diags, "")

			verdict := presenceOf(t, presenceProduct(tc.write))

			assert.Equal(t, declined(OraclePresence, tc.want), verdict)
		})
	}
}

// TestPresent_AnErrorDiagnosticBesideAnUnreadNeighbourIsNotAsked holds the
// decline to the documents the case compares: a control's other case, which
// no verdict reads, draws its error unread, though the control names it.
func TestPresent_AnErrorDiagnosticBesideAnUnreadNeighbourIsNotAsked(t *testing.T) {
	boom := []ir.Diagnostic{{Severity: ir.SeverityError, Code: "x/refused", Message: "refused"}}
	docs := map[string]*ir.Document{"none": named("a"), "kw": named("a"), "kw~": named("c")}
	swapDocuments(t, docs, map[string][]ir.Diagnostic{"kw~": boom}, "")

	verdict := presenceOf(t, presenceProduct(func(i int) CaseDocument {
		doc := notCarriedDocs(i)
		if i == caseWrite {
			doc.Other = []int{caseOther}
		}
		return doc
	}))

	assert.Equal(t, passed(OraclePresence), verdict)
}

// TestPresent_AssertsWhatACaseMustSay holds the oracle to what a case's
// document promises: a keyword nothing carries gives a reason, and each
// document it compares encodes.
func TestPresent_AssertsWhatACaseMustSay(t *testing.T) {
	for _, tc := range []struct {
		name  string
		write func(i int) CaseDocument
		docs  map[string]*ir.Document
		want  string
	}{
		{"nothing carries it and says not why", func(i int) CaseDocument {
			doc := notCarriedDocs(i)
			doc.Reason = ""
			return doc
		}, map[string]*ir.Document{"none": named("a"), "kw": named("a")}, "says not why"},
		{"a replacement naming no other value", func(i int) CaseDocument {
			doc := replacingDocs(i)
			doc.Other = nil
			return doc
		}, map[string]*ir.Document{"none": named("a"), "kw": named("b"), "kw~": named("c")}, "names no other value"},
		{"a replacement nothing carries", func(i int) CaseDocument {
			doc := notCarriedDocs(i)
			doc.Replaces = true
			return doc
		}, map[string]*ir.Document{"none": named("a"), "kw": named("a")}, "names no other value"},
		{"a document that does not encode", carriedDocs,
			map[string]*ir.Document{"none": named("a"), "kw": badExtDoc(), "kw~": named("c")}, "does not encode"},
		{"a relocation naming no partner", func(i int) CaseDocument {
			doc := relocatedDocs(notCarriedDocs)(i)
			doc.Equal = nil
			return doc
		}, map[string]*ir.Document{"none": named("a"), "kw": named("a")}, "names no relocation"},
		{"a relocation of a neighbour a replacement does not compare", relocatedDocs(replacingDocs), map[string]*ir.Document{"none": named("a"), "kw": named("b"), "kw~": named("c")}, "does not compare"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swapDocuments(t, tc.docs, nil, "")
			res, ok := CheckCase(t.Context(), presenceProduct(tc.write), []int{caseWrite})
			require.True(t, ok)
			assert.Equal(t, OutcomePanic, res.Outcome)
			assert.Contains(t, res.Detail, tc.want)
		})
	}
}

// TestPresent_ACompileErrorIsAPanic holds a Go error compiling a case the
// oracle compares, as one outside the product draws, to a fault, as the
// other case oracles hold it, never a decline nothing records.
func TestPresent_ACompileErrorIsAPanic(t *testing.T) {
	docs := map[string]*ir.Document{"none": named("a"), "kw": named("b"), "kw~": named("c")}
	for _, tc := range []struct {
		name  string
		write func(i int) CaseDocument
		fail  string
		want  string
	}{
		{"a compile that fails", carriedDocs, "none", "harness: compile case [0]: "},
		{"a neighbour outside the product", func(i int) CaseDocument {
			doc := carriedDocs(i)
			if i == caseWrite {
				doc.Other = []int{caseOther + 1}
			}
			return doc
		}, "", "is outside the product"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swapDocuments(t, docs, nil, tc.fail)

			res, ok := CheckCase(t.Context(), presenceProduct(tc.write), []int{caseWrite})

			require.True(t, ok)
			assert.Equal(t, OutcomePanic, res.Outcome)
			assert.Contains(t, res.Detail, tc.want)
		})
	}
}

// TestPresent_ANeighbourTheCasesWriteNothingForIsAPanic holds a neighbour a
// document names to a case the product writes.
func TestPresent_ANeighbourTheCasesWriteNothingForIsAPanic(t *testing.T) {
	docs := map[string]*ir.Document{"none": named("a"), "kw": named("b"), "kw~": named("c")}
	swapDocuments(t, docs, nil, "")
	written := presenceProduct(carriedDocs)
	fakeValue := fake{axes: written.axes, write: func(at []int) (CaseDocument, bool) {
		if at[0] == caseNone {
			return CaseDocument{}, false
		}
		return written.write(at)
	}}

	res, ok := CheckCase(t.Context(), fakeValue, []int{caseWrite})

	require.True(t, ok)
	assert.Equal(t, OutcomePanic, res.Outcome)
	assert.Contains(t, res.Detail, "writes nothing")
}

// entryErased is the relocation of a spelling writing the keyword on an allOf
// entry into the coordinates of one writing it flat: it leaves "/allOf/0" out.
func entryErased(s string) string { return strings.ReplaceAll(s, "/allOf/0", "") }

// relocatedDocs writes the keyword as write does, its case written in another
// spelling than the case leaving it out, which entryErased relocates into.
func relocatedDocs(write func(i int) CaseDocument) func(i int) CaseDocument {
	return func(i int) CaseDocument {
		doc := write(i)
		if i == caseWrite {
			doc.Equal = &Equal{To: []int{caseNone}, Rule: "rule", Relocate: entryErased}
			doc.RelocateAbsent = true
		}
		return doc
	}
}

// TestPresent_ComparesAnotherSpellingRelocated holds a case whose neighbour
// leaving the keyword out is written in another spelling to the documents
// relocated: what relocation makes one is no difference, and a difference it
// leaves standing, as a keyword that changes the document draws, is found.
// The same documents compared as written differ by where they say it.
func TestPresent_ComparesAnotherSpellingRelocated(t *testing.T) {
	for _, tc := range []struct {
		name    string
		write   func(i int) CaseDocument
		docs    map[string]string
		outcome Outcome
		detail  string
	}{
		{"not carried, alike once relocated", relocatedDocs(notCarriedDocs),
			map[string]string{"none": "c", "kw": "c/allOf/0"}, OutcomeOK, ""},
		{"not carried, a difference relocation leaves", relocatedDocs(notCarriedDocs),
			map[string]string{"none": "c", "kw": "d/allOf/0"}, OutcomeNotCarried, "carried\nwhy not\ndiffers from none"},
		{"not carried, compared as written", notCarriedDocs,
			map[string]string{"none": "c", "kw": "c/allOf/0"}, OutcomeNotCarried, "carried\nwhy not\ndiffers from none"},
		{"carried, alike once relocated", relocatedDocs(carriedDocs),
			map[string]string{"none": "c", "kw": "c/allOf/0", "kw~": "e/allOf/0"}, OutcomeNotCarried, "changes nothing\nequal to none"},
		{"carried, a value alike once relocated", relocatedDocs(carriedDocs),
			map[string]string{"none": "c", "kw": "d/allOf/0", "kw~": "d"}, OutcomeNotCarried, "value discarded\nequal to kw~"},
		{"carried, differing from both", relocatedDocs(carriedDocs),
			map[string]string{"none": "c", "kw": "d/allOf/0", "kw~": "e/allOf/0"}, OutcomeOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			docs := map[string]*ir.Document{}
			for n, title := range tc.docs {
				docs[n] = named(title)
			}
			swapDocuments(t, docs, nil, "")

			verdict := presenceOf(t, presenceProduct(tc.write))

			assert.True(t, verdict.Asked())
			assert.Equal(t, tc.outcome, verdict.Outcome)
			assert.Equal(t, tc.detail, verdict.Detail)
		})
	}
}

// TestRelocatedTrees_DeclinesWhatItCannotCompare holds a relocated read to
// the spelling oracle's declines: two names of one object relocating to one,
// and a tree nesting past the bound. A text that is no JSON is a panic.
func TestRelocatedTrees_DeclinesWhatItCannotCompare(t *testing.T) {
	deep := strings.Repeat("[", maxSpellingDepth+2) + strings.Repeat("]", maxSpellingDepth+2)
	for _, tc := range []struct {
		name, text string
		want       Decline
	}{
		{"two names relocating to one", `{"c": 1, "c/allOf/0": 2}`, DeclineRelocationCollides},
		{"a tree nesting past the bound", deep, DeclineTooDeep},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trees, why := relocatedTrees([]string{`{"c": 1}`, tc.text}, entryErased)
			assert.Nil(t, trees)
			assert.Equal(t, tc.want, why)
		})
	}
	assert.Panics(t, func() { relocatedTrees([]string{"{"}, entryErased) }, "a text that is no JSON")
}

// TestPresent_DeclinesWhereRelocationCollides holds a case whose document
// names two places one once relocated to the spelling oracle's decline: the
// two cannot be compared by what they say.
func TestPresent_DeclinesWhereRelocationCollides(t *testing.T) {
	colliding := named("c")
	colliding.Unmodeled = ir.Unmodeled{
		"openapi:c":         {Reason: ir.ReasonVendorExtension, Value: ir.RawValue("1")},
		"openapi:c/allOf/0": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue("2")},
	}
	swapDocuments(t, map[string]*ir.Document{"none": named("c"), "kw": colliding}, nil, "")

	verdict := presenceOf(t, presenceProduct(relocatedDocs(notCarriedDocs)))

	assert.Equal(t, declined(OraclePresence, DeclineRelocationCollides), verdict)
}
