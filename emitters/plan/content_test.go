// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"encoding/json/v2"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// sendsContents gives an operation a request offering a content of each of
// mediaTypes, in order.
func sendsContents(mediaTypes ...string) func(*ir.Operation) {
	return func(o *ir.Operation) {
		o.Request = &ir.Payload{Contents: make([]ir.Content, len(mediaTypes))}
		for index, mediaType := range mediaTypes {
			o.Request.Contents[index] = ir.Content{MediaType: mediaType, Type: ir.TypeRef{Target: "type/string"}}
		}
	}
}

// electionCase is one request whose content a ranking elects: want indexes
// the content elected.
type electionCase struct {
	name       string
	ranking    []string
	mediaTypes []string
	want       int
}

// electionCases returns the requests the election is held to
// (docs/emitters/plan/responses.md#one-choice). Each is written so the
// content elected is not the one a simpler rule would take: where a ranking
// decides, the content it elects is not the smaller key.
func electionCases() []electionCase {
	scim := []string{"application/scim+json", "multipart/form-data"}
	return []electionCase{
		{"unranked keys compare as written", nil, []string{"application/json", "Application/xml"}, 1},
		{"one normal form compares as written", nil, []string{"text/plain;charset=UTF-8", "text/plain"}, 1},
		{"one key twice goes to the earlier", nil, []string{"application/json", "application/json"}, 0},
		{"json ranks a +json suffix", []string{"json"}, []string{"application/atom+xml", "application/vnd.api+json"}, 1},
		{"json ranks application/json", []string{"json"}, []string{"application/atom+xml", "application/json"}, 1},
		{"form", []string{"form"}, []string{"application/json", "application/x-www-form-urlencoded"}, 1},
		{"multipart", []string{"multipart"}, []string{"application/json", "multipart/form-data"}, 1},
		{"binary", []string{"binary"}, []string{"application/json", "application/octet-stream"}, 1},
		{"a class ranks a key in its normal form", []string{"json"},
			[]string{"APPLICATION/xml", "Application/JSON; charset=utf-8"}, 1},
		{"a class entry is read in normal form", []string{" Multipart ; x=y"},
			[]string{"application/json", "multipart/form-data"}, 1},
		{"an unranked key comes after a ranked one", []string{"text/plain"},
			[]string{"application/json", "text/plain"}, 1},
		{"a media type entry is read in normal form", []string{"Text/Plain; charset=utf-8"},
			[]string{"application/json", "text/plain"}, 1},
		{"the earlier entry ranks first", []string{"binary", "form"},
			[]string{"application/x-www-form-urlencoded", "application/octet-stream"}, 1},
		{"a media type's own entry decides before a class", []string{"json", "multipart", "application/scim+json"}, scim, 1},
		{"a class ranks a key it admits by its earliest entry", []string{"multipart", "binary", "json"},
			[]string{"application/octet-stream", "multipart/mixed+json"}, 1},
		{"one content", []string{"json"}, []string{"text/csv"}, 0},
	}
}

// electionDoc returns a document holding an operation for each of cases, its
// ID the case's index, and one for the API to send offering the contents of
// the first case.
func electionDoc(cases []electionCase) *ir.Document {
	operations := make([]ir.Operation, 0, len(cases)+1)
	for index, tc := range cases {
		operations = append(operations, operation(caseOperation(index), sendsContents(tc.mediaTypes...)))
	}
	operations = append(operations, operation("operation/sent", func(o *ir.Operation) {
		o.Bindings.HTTP = []ir.HTTPBinding{{Method: "POST", Inbound: ir.HTTPInboundWebhook}}
		sendsContents(cases[0].mediaTypes...)(o)
	}))
	return documentOf(ir.Service{ID: "service/one", Groups: []ir.OperationGroup{group("group/one", "", operations)}})
}

// caseOperation returns the ID of the operation electionDoc declares for the
// case at index.
func caseOperation(index int) ir.OperationID {
	return ir.OperationID(fmt.Sprintf("operation/%02d", index))
}

// contentOf returns the request content of the operation id of doc, at
// index.
func contentOf(t *testing.T, doc *ir.Document, id ir.OperationID, index int) *ir.Content {
	t.Helper()
	for i := range doc.Services[0].Groups[0].Operations {
		if declared := &doc.Services[0].Groups[0].Operations[i]; declared.ID == id {
			return &declared.Request.Contents[index]
		}
	}
	require.FailNow(t, "no operation", "%s", id)
	return nil
}

// TestBuild_ElectsTheRequestContent holds RequestContent to the election
// (docs/emitters/plan/responses.md#one-choice): the least rank, an entry
// naming the media type before a class entry, then the smaller key as written,
// then the earlier, each an element of the document's own contents, and none
// marked Inferred. An operation the API sends elects the same way.
func TestBuild_ElectsTheRequestContent(t *testing.T) {
	t.Parallel()
	for index, tc := range electionCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cases := []electionCase{tc}
			doc := electionDoc(cases)

			built := build(t, doc, plan.Policy{ContentRanking: tc.ranking})

			got := built.Ops[caseOperation(0)].RequestContent
			require.NotNil(t, got)
			assert.Same(t, contentOf(t, doc, caseOperation(0), tc.want), got, "case %d elects %q, got %q",
				index, tc.mediaTypes[tc.want], got.MediaType)
			assert.Nil(t, built.Ops[caseOperation(0)].Inferred, "a stated ranking marks nothing")
			assert.Same(t, contentOf(t, doc, "operation/sent", tc.want), built.Ops["operation/sent"].RequestContent,
				"an operation the API sends elects alike")
		})
	}
}

// TestBuild_ElectsNoContentWhereTheRequestHasNone holds RequestContent to nil
// for an operation with no request and for one whose request offers no
// content.
func TestBuild_ElectsNoContentWhereTheRequestHasNone(t *testing.T) {
	t.Parallel()
	doc := documentOf(ir.Service{ID: "service/one", Groups: []ir.OperationGroup{group("group/one", "", []ir.Operation{
		operation("operation/no-request", nil),
		operation("operation/no-content", func(o *ir.Operation) { o.Request = &ir.Payload{} }),
		operation("operation/one-content", sendsContents("text/csv")),
	})}})

	built := build(t, doc, plan.Policy{ContentRanking: []string{"json"}})

	assert.Nil(t, built.Ops["operation/no-request"].RequestContent)
	assert.Nil(t, built.Ops["operation/no-content"].RequestContent)
	assert.Same(t, contentOf(t, doc, "operation/one-content", 0), built.Ops["operation/one-content"].RequestContent)
}

// TestBuild_ReportsAnInvalidRankingEntry holds Build to reporting, in entry
// order, each ContentRanking entry that is neither a class nor a media type
// and each repeating an earlier one's normal form, as an error naming its
// index and its text bounded, and to planning as if those entries were left
// out.
func TestBuild_ReportsAnInvalidRankingEntry(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 200)
	ranking := []string{
		"", "jsn", "a/b/c", "/plain", "text/", "form", "json", "JSON",
		"text/plain", "text/plain; charset=x", long, " Text/Plain ",
	}
	cases := []electionCase{
		{"form before an unranked key", nil, []string{"application/atom+xml", "application/x-www-form-urlencoded"}, 1},
		{"json after form", nil, []string{"application/x-www-form-urlencoded", "application/json"}, 0},
		{"text/plain after json", nil, []string{"text/plain", "application/json"}, 1},
		{"text/plain before an unranked key", nil, []string{"application/atom+xml", "text/plain"}, 1},
	}
	doc := electionDoc(cases)

	built, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{ContentRanking: ranking})

	want := []struct {
		index int
		why   string
	}{
		{0, "is neither a content class nor a media type"},
		{1, "is neither a content class nor a media type"},
		{2, "is neither a content class nor a media type"},
		{3, "is neither a content class nor a media type"},
		{4, "is neither a content class nor a media type"},
		{7, "repeats entry 6"},
		{9, "repeats entry 8"},
		{10, "is neither a content class nor a media type"},
		{11, "repeats entry 8"},
	}
	require.Len(t, diagnostics, len(want))
	for i, finding := range diagnostics {
		assert.Equal(t, ir.SeverityError, finding.Severity)
		assert.Equal(t, "emitters/plan/policy-invalid", finding.Code)
		assert.Equal(t, ir.Provenance{Source: ir.NoSource}, finding.Provenance)
		quoted := strconv.Quote(ranking[want[i].index])
		if want[i].index == 10 {
			quoted = strconv.Quote(long[:64]) + "…"
		}
		assert.Equal(t, fmt.Sprintf("ContentRanking entry %d, %s, %s, so the plan ranks contents as if it were left out",
			want[i].index, quoted, want[i].why), finding.Message)
	}

	cleaned := build(t, electionDoc(cases), plan.Policy{ContentRanking: []string{"form", "json", "text/plain"}})
	for index, tc := range cases {
		assert.Same(t, contentOf(t, doc, caseOperation(index), tc.want), built.Ops[caseOperation(index)].RequestContent,
			"%s", tc.name)
		assert.Equal(t, cleaned.Ops[caseOperation(index)].RequestContent, built.Ops[caseOperation(index)].RequestContent,
			"%s: the ranking with its invalid entries left out elects alike", tc.name)
	}
}

// TestBuild_ReportsTheRankingAfterTheTypes holds the plan's findings to one
// order: the types' findings, then the ranking's, then the finding that the
// document does not encode.
func TestBuild_ReportsTheRankingAfterTheTypes(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Name: "not UTF-8: \xff", Types: ir.TypeRegistry{
		"type/a": &ir.Union{ID: "type/a", WireTagged: true, Discriminator: &ir.Discriminator{}},
	}}

	_, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{ContentRanking: []string{"jsn", "xml"}})

	got := make([]string, 0, len(diagnostics))
	for _, finding := range diagnostics {
		got = append(got, finding.Code)
	}
	assert.Equal(t, []string{
		"emitters/plan/discriminator-unlocated",
		"emitters/plan/policy-invalid",
		"emitters/plan/policy-invalid",
		"emitters/plan/unencodable",
	}, got)
}

// TestPolicy_ContentRankingMovesTheVersion holds the ranking to being part of
// the policy a plan's version hashes, an entry and its order moving it, and a
// nil and an empty ranking, which rank nothing, leaving it where the zero
// policy has it (T-31). A ranking round-trips as data, an empty one decoding
// as nil.
func TestPolicy_ContentRankingMovesTheVersion(t *testing.T) {
	t.Parallel()
	version := func(ranking []string) string {
		return build(t, widgetDoc(), plan.Policy{ContentRanking: ranking}).Version
	}
	zero := version(nil)

	assert.Equal(t, zero, version([]string{}), "an empty ranking is the zero policy's")
	moved := map[string]string{
		"json":       version([]string{"json"}),
		"json, form": version([]string{"json", "form"}),
		"form, json": version([]string{"form", "json"}),
	}
	seen := map[string]string{zero: "the zero policy"}
	for what, got := range moved {
		assert.NotContains(t, seen, got, "%s shares a version with %s", what, seen[got])
		seen[got] = what
	}

	for _, tc := range []struct{ ranking, decoded []string }{
		{nil, nil},
		{[]string{}, nil},
		{[]string{"json", "text/plain"}, []string{"json", "text/plain"}},
	} {
		raw, err := json.Marshal(plan.Policy{ContentRanking: tc.ranking}, ir.CanonicalOptions())
		require.NoError(t, err)
		var decoded plan.Policy
		require.NoError(t, json.Unmarshal(raw, &decoded))
		assert.Empty(t, cmp.Diff(plan.Policy{ContentRanking: tc.decoded}, decoded), "%s (-want +decoded)", raw)
	}
}

// rankedRequests returns a document of size operations, each offering two
// contents, and a ranking of size media types naming one content of each.
func rankedRequests(size int) (*ir.Document, plan.Policy) {
	operations := make([]ir.Operation, size)
	ranking := make([]string, size)
	for index := range size {
		ranked := fmt.Sprintf("application/x-%04d", index)
		operations[index] = operation(caseOperation(index), sendsContents("application/a", ranked))
		ranking[index] = ranked
	}
	doc := documentOf(ir.Service{ID: "service/one", Groups: []ir.OperationGroup{group("group/one", "", operations)}})
	return doc, plan.Policy{ContentRanking: ranking}
}

// TestBuild_ContentRankingCostsLinearBytes holds Build to linear byte growth
// when the operations and the ranking grow together, pinning that the ranking
// is read once for the run rather than once for each operation, which would
// grow with their product. It does not run in parallel because MemStats is
// process-wide.
func TestBuild_ContentRankingCostsLinearBytes(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	sizes := [3]int{64, 128, 256}
	var bytes [3]float64
	for index, baseSize := range sizes {
		bytes[index] = buildBytesAround(t, baseSize, rankedRequests, func(t *testing.T, size int, built *plan.Plan) {
			t.Helper()
			require.Len(t, built.Ops, size)
			require.Equal(t, "application/x-0000", built.Ops[caseOperation(0)].RequestContent.MediaType)
		})
	}
	costtest.AssertMarginalGrowth(t, sizes, bytes, "bytes")
}
