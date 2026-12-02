// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
	"strings"

	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/compileddoc"
	"github.com/dexpace/morphic/compilers/openapi/internal/componentlookup"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/service"
	"github.com/dexpace/morphic/ir"
)

const (
	// defaultResponseKey is the responses-map key OpenAPI reserves for the
	// catch-all response, spelled once so the pointer that response is lowered
	// under and the parse that recognizes the key cannot drift apart.
	defaultResponseKey = "default"
	// statusKeyLen is the width of every responses-map key that names a status,
	// whether digits ("200") or a wildcard range ("2XX").
	statusKeyLen = 3
)

// lowerResponses lowers an operation's responses onto operation
// (docs/ir/responses.md): each status below 400, or a key naming no status, to
// Responses and each from 400 to Errors, in source order, as RFC 9110 classes
// them, and the default, which answers every status the others leave and so
// states neither class, to Default. operationDeclPtr is the operation's own
// declaration pointer, so a $ref'd response interns its content once at its
// component pointer rather than once per mount site (issue #107). Each
// response's links go to loweringState's, which resolves them once the service
// is whole.
func lowerResponses(serviceContext service.Ctx, loweringState operationLoweringState, operation *ir.Operation, src *soa.Operation, operationDeclPtr jsontext.Pointer) []ir.Diagnostic {
	// GetResponses never returns nil (it addresses an always-present map), so the
	// loop simply yields nothing when no responses are declared.
	resps := src.GetResponses()
	var diags []ir.Diagnostic
	// Every key read, by the range it resolved to: the map is keyed by the
	// spelling, so two spellings of one range are two entries here and one
	// condition in the IR. Collisions are reported after the loop, once per
	// range, so the report does not depend on which spelling came first.
	byRange := map[ir.StatusRange][]string{}
	for code, rr := range resps.All() {
		// The key's own entry, kept apart from rptr: a $ref'd response resolves
		// to its component, and a fault in the operation's map is sited at the
		// map. Sited at the component it named no operation, and the second
		// operation to make the same mistake lost its warning to the first,
		// since the diagnostic stream dedups on full identity.
		entry := operationDeclPtr + ids.Ptr("responses", code)
		r, rc, rptr := service.Declared[soa.Response](serviceContext, rr, entry)
		if r == nil {
			continue
		}
		beside, besideDiags := service.Beside[soa.Response](serviceContext, rr, entry, true)
		diags = append(diags, besideDiags...)
		rng, named := statusRange(code)
		if !named {
			diags = append(diags, invalidStatusKeyDiag(serviceContext, code, entry))
		} else {
			byRange[rng] = append(byRange[rng], code)
		}
		// An unreadable key always takes the else branch, because statusRange pairs
		// a false with the zero range and that is no error range. It has to: an
		// ErrorCase would carry a fault classified from a range nothing derived,
		// and its Conditions would assert a status the key never named — where
		// statusConditions lets the success side record no status at all.
		// TestStatusRange_NamesNoStatus is what pins the pairing.
		if isErrorRange(rng) {
			ec, drafts, ecDiags := lowerErrorCase(rc, loweringState, r, code, rng, rptr, rr)
			ec.Unmodeled = annotation.MergeUnmodeled(ec.Unmodeled, beside)
			diags = append(diags, ecDiags...)
			loweringState.links.add(operation.ID, responseSlot{list: compileddoc.ListErrors, index: len(operation.Errors)}, drafts)
			operation.Errors = append(operation.Errors, ec)
		} else {
			resp, drafts, respDiags := lowerResponse(rc, loweringState, r, code, statusConditions(rng, named), rptr, rr)
			resp.Unmodeled = annotation.MergeUnmodeled(resp.Unmodeled, beside)
			diags = append(diags, respDiags...)
			loweringState.links.add(operation.ID, responseSlot{list: compileddoc.ListResponses, index: len(operation.Responses)}, drafts)
			operation.Responses = append(operation.Responses, resp)
		}
	}
	diags = append(diags, lowerDefaultResponse(serviceContext, loweringState, operation, resps, operationDeclPtr)...)
	return append(diags, duplicateStatusKeyDiags(serviceContext, byRange, operationDeclPtr+ids.Ptr("responses"))...)
}

// lowerDefaultResponse lowers the responses map's default, if it declares one,
// to operation.Default, whose conditions are the catch-all. OpenAPI says it
// answers every status no other key names, which takes in successes and
// failures alike (docs/ir/responses.md), so the compiler classes it as neither:
// whether it is the success response, an error, or both is a reading of the
// API, which the plan makes under its policy.
func lowerDefaultResponse(serviceContext service.Ctx, loweringState operationLoweringState, operation *ir.Operation,
	resps *soa.Responses, operationDeclPtr jsontext.Pointer,
) []ir.Diagnostic {
	use := operationDeclPtr + ids.Ptr("responses", defaultResponseKey)
	def, dc, dptr := service.Declared[soa.Response](serviceContext, resps.GetDefault(), use)
	if def == nil {
		return nil
	}
	resp, drafts, diags := lowerResponse(dc, loweringState, def, defaultResponseKey,
		statusConditions(statusRange(defaultResponseKey)), dptr, resps.GetDefault())
	beside, besideDiags := service.Beside[soa.Response](serviceContext, resps.GetDefault(), use, true)
	resp.Unmodeled = annotation.MergeUnmodeled(resp.Unmodeled, beside)
	diags = append(diags, besideDiags...)
	operation.Default = &resp
	loweringState.links.add(operation.ID, responseSlot{list: compileddoc.ListDefault}, drafts)
	return diags
}

// duplicateStatusKeyDiags reports each status range more than one responses-map
// key resolved to, at the map itself. Ranges are visited in order and the keys
// of each sorted, so the same map reads the same however it was written.
func duplicateStatusKeyDiags(serviceContext service.Ctx, byRange map[ir.StatusRange][]string, mapPtr jsontext.Pointer) []ir.Diagnostic {
	var diags []ir.Diagnostic
	ranges := slices.SortedFunc(maps.Keys(byRange), func(a, b ir.StatusRange) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	for _, rng := range ranges {
		keys := byRange[rng]
		if len(keys) < 2 {
			continue
		}
		slices.Sort(keys)
		diags = append(diags, duplicateStatusKeyDiag(serviceContext, keys, mapPtr))
	}
	return diags
}

// lowerResponse lowers one success or default response: its naming, status
// condition, payload (all media types), headers and docs, and drafts its
// links. code is the responses-map key the response is declared under and
// conds is what that key resolved to, which is nothing at all when it named no
// status (see statusConditions). ref is the entry the document wrote there,
// which carries the summary and description a Reference Object may put beside
// its $ref.
func lowerResponse(serviceContext service.Ctx, loweringState operationLoweringState, response *soa.Response, code string, conds ir.ResponseConditions, rptr jsontext.Pointer, ref *soa.ReferencedResponse) (ir.Response, []linkDraft, []ir.Diagnostic) {
	parts, diags := lowerResponseParts(serviceContext, loweringState, response, code, rptr, ref)
	resp := ir.Response{
		Name:       parts.name,
		Conditions: conds,
		Payload:    parts.payload,
		Headers:    parts.headers,
		Docs:       parts.docs,
		Unmodeled:  parts.unmodeled,
	}
	return resp, parts.links, diags
}

// responseParts is everything a Response Object lowers to before its status
// class decides which node carries it: an ir.Response and an ir.ErrorCase are
// two lowerings of one source object, and this is the half they share.
type responseParts struct {
	name      ir.Naming
	payload   *ir.Payload
	headers   []ir.Header
	docs      ir.Docs
	unmodeled ir.Unmodeled
	links     []linkDraft
}

// lowerResponseParts lowers what a Response Object declares regardless of the
// status it answers to: naming, payload, headers, docs and extensions, and the
// drafts of its links.
//
// It is one function for both status classes so nothing can depend on which
// class reached a declaration first: a response mounted as a success and an
// error interns its body once, so two naming fallbacks would rename it when
// paths are reordered. The use-site docs fold over ref, the entry written here,
// must agree across classes for the same reason (GitHub #610).
func lowerResponseParts(serviceContext service.Ctx, loweringState operationLoweringState, response *soa.Response, code string, rptr jsontext.Pointer, ref *soa.ReferencedResponse) (responseParts, []ir.Diagnostic) {
	headers, diags := lowerHeaders(serviceContext, loweringState, response.GetHeaders(), rptr)
	payload, payloadDiags := lowerPayload(serviceContext, loweringState, response.GetContent(), rptr)
	diags = append(diags, payloadDiags...)
	parts := responseParts{name: responseName(code), payload: payload, headers: headers}
	summary, taken, summaryDiags := responseSummary(serviceContext, &parts.unmodeled, response, rptr)
	diags = append(diags, summaryDiags...)
	parts.docs = componentlookup.UseDocs[soa.Response](serviceContext.Bindings(), ref, ir.Docs{Summary: summary, Description: response.GetDescription()})
	links, linkDiags := draftLinks(serviceContext, response, rptr)
	parts.links = links
	diags = append(diags, linkDiags...)
	return parts, append(diags, preserveResponseExtras(serviceContext, &parts.unmodeled, response, rptr, taken...)...)
}

// responseSummary reads the summary OpenAPI 3.2 gives a Response Object, which
// the parser's model names no member for (GitHub #615), and returns the keys it
// read for the census to leave alone. It reads at every version, as load
// reports the key below 3.2 (diag.LaterVersionConstruct).
func responseSummary(serviceContext service.Ctx, unmodeled *ir.Unmodeled, response *soa.Response, rptr jsontext.Pointer) (string, []string, []ir.Diagnostic) {
	summary, read, diags := annotation.TakeString(unmodeled, response.GetRootNode(), "summary", nil, serviceContext.Place(), rptr, "")
	if !read {
		return "", nil, diags
	}
	return summary, []string{"summary"}, diags
}

// preserveResponseExtras keeps what a Response Object declares that has no home
// on its node: its x-* extensions, and the undefined keys other than taken
// (responseSummary's). One helper serves ir.Response and ir.ErrorCase, so
// neither keeps a construct the other drops (GitHub #275).
func preserveResponseExtras(serviceContext service.Ctx, unmodeled *ir.Unmodeled, response *soa.Response, rptr jsontext.Pointer, taken ...string) []ir.Diagnostic {
	ext, diags := annotation.ExtensionsFrom(response.GetExtensions(), serviceContext.Place(), rptr)
	*unmodeled = annotation.MergeUnmodeled(*unmodeled, ext)
	return append(diags, annotation.UnknownKeysIn(unmodeled, response, serviceContext.Place(), rptr, taken...)...)
}

// responseName builds a success response's neutral naming. OpenAPI names no
// response, so the hint docs/ir/responses.md allows is the status key: "200",
// "2_xx", or the shared mint for a key with no word in it (GitHub #259).
//
// It is the key as declared, not the range it parses to, so "2XX" is not named
// by a spelling its document never used, nor a key naming no status by the
// catch-all range (GitHub #262). Source stays empty: a components/responses key
// names a reusable definition, not this mount of it.
//
// The error side calls this too, since ErrorCase.Name is Response.Name (GitHub
// #422).
func responseName(code string) ir.Naming {
	return compile.NamingHint(code)
}

// lowerErrorCase lowers one error response into an ErrorCase: naming, status
// condition, payload, headers, docs and fault classification, and drafts its
// links.
//
// Everything but the condition and the fault is lowerResponseParts' work, the
// helper the success side calls, so a shared declaration lowers one way (GitHub
// #422). code is the responses-map key, the only record of how the source
// spelled a status its range cannot state ("4XX"); ref is the entry written
// here.
func lowerErrorCase(serviceContext service.Ctx, loweringState operationLoweringState, response *soa.Response, code string, rng ir.StatusRange, rptr jsontext.Pointer, ref *soa.ReferencedResponse) (ir.ErrorCase, []linkDraft, []ir.Diagnostic) {
	parts, diags := lowerResponseParts(serviceContext, loweringState, response, code, rptr, ref)
	ec := ir.ErrorCase{
		Name:       parts.name,
		Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{rng}},
		Payload:    parts.payload,
		Headers:    parts.headers,
		Fault:      faultFor(rng),
		Docs:       parts.docs,
		Unmodeled:  parts.unmodeled,
	}
	return ec, parts.links, diags
}

// statusRange maps an OpenAPI response key to an inclusive status range: "200"
// → {200,200}, "4XX" → {400,499}, "default" → {0,0} (docs/ir/responses.md). ok
// reports whether the key named a status, and a false always comes paired with
// the zero range; callers route on that.
//
// Past "default", a key is three characters over one leading digit: OpenAPI
// defines exactly the wildcards 1XX through 5XX and HTTP codes 100 through 599,
// and every character is checked, so "1XY" and "9XX" are refused (GitHub #262).
//
// "default" names the catch-all, the zero range, which lowerDefaultResponse
// asks for: soa.Responses carries it on its own Default field, apart from the
// keys the map loop reads.
func statusRange(code string) (ir.StatusRange, bool) {
	if code == defaultResponseKey {
		return ir.StatusRange{}, true
	}
	if len(code) != statusKeyLen || code[0] < '1' || code[0] > '5' {
		return ir.StatusRange{}, false
	}
	base := int(code[0]-'0') * 100
	if isWildcard(code[1]) && isWildcard(code[2]) {
		return ir.StatusRange{From: base, To: base + 99}, true
	}
	rest, ok := twoDigits(code[1], code[2])
	if !ok {
		return ir.StatusRange{}, false
	}
	return ir.StatusRange{From: base + rest, To: base + rest}, true
}

// isWildcard reports whether b is the wildcard character of a status range.
// OpenAPI writes it uppercase; lowercase is read too, because the reading is
// unambiguous and documents in the wild spell it both ways.
func isWildcard(b byte) bool { return b == 'X' || b == 'x' }

// twoDigits reads the tens and units of a status-code key, reporting false when
// either character is not a digit. It is what separates "200" from "20A" and
// from the half-wildcard "2X0", neither of which names a status.
func twoDigits(tens, units byte) (int, bool) {
	if tens < '0' || tens > '9' || units < '0' || units > '9' {
		return 0, false
	}
	return int(tens-'0')*10 + int(units-'0'), true
}

// statusConditions records the status a response applies to, or no status at
// all when its key named none.
//
// Not the catch-all: {0,0} is what "default" lowers to, so folding an
// unreadable key into it makes a typo indistinguishable from a declared
// default, and a document with both gets two responses claiming the catch-all.
// Nothing is lost by declining to guess: the key survives as the response's
// name hint, and the warning beside it carries its pointer.
func statusConditions(rng ir.StatusRange, ok bool) ir.ResponseConditions {
	if !ok {
		return ir.ResponseConditions{}
	}
	return ir.ResponseConditions{StatusCodes: []ir.StatusRange{rng}}
}

// invalidStatusKeyDiag reports a responses-map key that names no status.
//
// A warning rather than an error: the response itself lowers completely — body,
// headers, docs, name — and only the status it answers to is unknown, so the
// document still compiles to IR worth having. It also keeps an input carrying
// one in reach of FuzzCompile, which skips an input that draws an error and so
// would hold none of its oracles to the case that provokes it.
func invalidStatusKeyDiag(serviceContext service.Ctx, code string, entry jsontext.Pointer) ir.Diagnostic {
	return serviceContext.DiagAt(ir.SeverityWarning, diag.InvalidStatusKey, entry,
		"response key %q is no status code, no 1XX-5XX range, and not %s; "+
			"the response is kept with no status condition", code, defaultResponseKey)
}

// duplicateStatusKeyDiag reports the responses-map keys, sorted, that resolve
// to one status range.
//
// A warning, and every response is kept: no key is wrong on its own, and
// dropping one would choose a winner on declaration order. The caller is told
// the entries answer to one status and cannot be told apart by name or
// condition. It is sited at the map and names all the keys, so the report reads
// the same from either spelling of the map.
func duplicateStatusKeyDiag(serviceContext service.Ctx, keys []string, mapPtr jsontext.Pointer) ir.Diagnostic {
	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = strconv.Quote(k)
	}
	return serviceContext.DiagAt(ir.SeverityWarning, diag.DuplicateStatusKey, mapPtr,
		"response keys %s name one status range; all are kept, "+
			"and they reach the IR with the same name and condition", strings.Join(quoted, ", "))
}

// isErrorRange reports whether a status range denotes an error: from 400, the
// client and server error classes of RFC 9110 §15.5 and §15.6.
func isErrorRange(statusRange ir.StatusRange) bool { return statusRange.From >= 400 }

// faultFor classifies a status range as RFC 9110 classes it: a 4xx status is a
// client error and a 5xx one a server error, the status code's own meaning
// rather than a reading of the API (docs/ir/responses.md). Any other range,
// which no ErrorCase holds, is neither.
func faultFor(statusRange ir.StatusRange) string {
	switch {
	case statusRange.From >= 400 && statusRange.From <= 499:
		return "client"
	case statusRange.From >= 500 && statusRange.From <= 599:
		return "server"
	default:
		return ""
	}
}
