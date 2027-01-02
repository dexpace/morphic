// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// maxJSONViewDepth bounds recursive token walks in test JSON view helpers.
const maxJSONViewDepth = 256

// documentView is a compiled document normalized for structural comparison
// across spellings or declaration orders: its canonical JSON without sources or
// diagnostics, optionally rewritten into shared coordinates, alongside its
// diagnostics rendered as sorted "severity code pointer" lines.
type documentView struct {
	body     string
	findings []string
}

// buildDocumentView encodes doc without sources or diagnostics, rewrites its
// JSON with rewriter, and formats diags as sorted "severity code pointer" lines
// with renamePointer applied to each pointer.
func buildDocumentView(
	t *testing.T, doc *ir.Document, diags []ir.Diagnostic, rewriter jsonViewRewriter, renamePointer func(string) string,
) documentView {
	t.Helper()
	raw := []byte(encodedWithoutSourcesOrFindings(t, doc))
	body, err := rewriter.rewrite(raw)
	require.NoError(t, err)
	return documentView{body: body, findings: sortedFindingLines(diags, renamePointer)}
}

// relocatedDocumentView builds a documentView by applying relocate directly to
// the encoded document JSON and to each finding's pointer.
func relocatedDocumentView(
	t *testing.T, doc *ir.Document, diags []ir.Diagnostic, relocate func(string) string,
) documentView {
	t.Helper()
	return documentView{
		body:     relocate(encodedWithoutSourcesOrFindings(t, doc)),
		findings: sortedFindingLines(diags, relocate),
	}
}

// sortedFindingLines formats diags as sorted "severity code pointer" lines,
// applying renamePointer when non-nil.
func sortedFindingLines(diags []ir.Diagnostic, renamePointer func(string) string) []string {
	findings := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		pointer := string(diagnostic.Provenance.Pointer)
		if renamePointer != nil {
			pointer = renamePointer(pointer)
		}
		findings = append(findings, fmt.Sprintf("%s %s %s", diagnostic.Severity, diagnostic.Code, pointer))
	}
	slices.Sort(findings)
	return findings
}

// documentViewDiff compares want and got order-free without parsing numbers as
// float64, unmarshaling to maps only to print a readable diff when the
// reordered canonical bytes or findings genuinely differ.
func documentViewDiff(t *testing.T, want, got documentView) string {
	t.Helper()
	if want.body == got.body && slices.Equal(want.findings, got.findings) {
		return ""
	}
	wantOrdered := reorderJSONObjects(t, want.body)
	gotOrdered := reorderJSONObjects(t, got.body)
	if bytes.Equal(wantOrdered, gotOrdered) && slices.Equal(want.findings, got.findings) {
		return ""
	}
	var wantTree, gotTree map[string]any
	require.NoError(t, json.Unmarshal(wantOrdered, &wantTree))
	require.NoError(t, json.Unmarshal(gotOrdered, &gotTree))
	wantTree["findings"] = want.findings
	gotTree["findings"] = got.findings
	if diff := cmp.Diff(wantTree, gotTree); diff != "" {
		return diff
	}
	// Distinct large numbers can collapse to one float64 in map[string]any.
	return cmp.Diff(string(wantOrdered), string(gotOrdered))
}

// reorderJSONObjects formats raw with object members reordered canonically
// without altering JSON number precision.
func reorderJSONObjects(t *testing.T, raw string) []byte {
	t.Helper()
	value := jsontext.Value([]byte(raw))
	require.NoError(t, value.Format(jsontext.ReorderRawObjects(true)))
	return value
}

// viewContext tracks where in an IR Document's JSON the rewriter sits so
// dropProvenancePosition strips only IR Provenance.Position and never touches
// verbatim raw JSON under unmodeled values or protocol configs.
type viewContext uint8

const (
	viewContextIR viewContext = iota
	viewContextProvenance
	viewContextUnmodeledMap
	viewContextUnmodeledEntry
	viewContextRaw
)

// jsonViewRewriter rewrites canonical IR JSON tokens in one pass over a single
// jsontext.Decoder, optionally copying untouched input verbatim, dropping IR
// Provenance.Position outside verbatim raw values, renaming keys and string
// values (nil leaves text unchanged), re-sorting any object whose keys changed
// or any out-of-order verbatim raw object, and refusing renamed key collisions.
//
// It stays apart from internal/harness's relocatedTrees because it emits compact
// bytes directly for fast string equality and renames keys and string values
// with separate functions.
type jsonViewRewriter struct {
	label                  string
	copyVerbatim           func([]byte) bool
	dropProvenancePosition bool
	renameKey              func(string) string
	renameString           func(string) string
}

// rewrite applies r to canonical JSON raw in one pass over one decoder and
// returns the rewritten JSON text without a trailing newline.
func (r jsonViewRewriter) rewrite(raw []byte) (string, error) {
	if r.copyVerbatim != nil && r.copyVerbatim(raw) {
		return string(raw), nil
	}
	pass := viewPass{
		rewriter: r,
		decoder:  jsontext.NewDecoder(bytes.NewReader(raw)),
	}
	if r.renameKey != nil {
		pass.renamedKeys = map[string]string{}
	}
	if r.renameString != nil {
		pass.renamedStrings = map[string]string{}
	}
	out, err := pass.appendValue(make([]byte, 0, len(raw)), 0, viewContextIR)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// viewPass is one rewrite: the decoder it reads and separate memo tables for
// renamed keys and renamed string values, since the two renamers can differ.
type viewPass struct {
	rewriter       jsonViewRewriter
	decoder        *jsontext.Decoder
	renamedKeys    map[string]string
	renamedStrings map[string]string
}

// rename applies fn to text once per pass when fn is non-nil, caching in cache.
func renameCached(cache map[string]string, text string, fn func(string) string) string {
	if fn == nil {
		return text
	}
	if next, seen := cache[text]; seen {
		return next
	}
	next := fn(text)
	cache[text] = next
	return next
}

// appendValue appends the next rewritten JSON value from p.decoder to out.
func (p *viewPass) appendValue(out []byte, depth int, context viewContext) ([]byte, error) {
	if depth > maxJSONViewDepth {
		return nil, fmt.Errorf("%s: json nesting depth exceeds %d", p.rewriter.label, maxJSONViewDepth)
	}
	switch p.decoder.PeekKind() {
	case '"':
		token, err := p.decoder.ReadToken()
		if err != nil {
			return nil, err
		}
		renamed := renameCached(p.renamedStrings, token.String(), p.rewriter.renameString)
		return jsontext.AppendQuote(out, renamed)
	case '{':
		return p.appendObject(out, depth, context)
	case '[':
		return p.appendArray(out, depth, context)
	default:
		value, err := p.decoder.ReadValue()
		if err != nil {
			return nil, err
		}
		return append(out, value...), nil
	}
}

// appendArray appends the next rewritten JSON array from p.decoder to out.
func (p *viewPass) appendArray(out []byte, depth int, context viewContext) ([]byte, error) {
	if _, err := p.decoder.ReadToken(); err != nil {
		return nil, err
	}
	out = append(out, '[')
	for first := true; p.decoder.PeekKind() != ']'; first = false {
		if !first {
			out = append(out, ',')
		}
		var err error
		if out, err = p.appendValue(out, depth+1, context); err != nil {
			return nil, err
		}
	}
	if _, err := p.decoder.ReadToken(); err != nil {
		return nil, err
	}
	return append(out, ']'), nil
}

// childViewContext returns the context of member originalKey inside context.
func childViewContext(context viewContext, originalKey string) viewContext {
	switch context {
	case viewContextRaw:
		return viewContextRaw
	case viewContextUnmodeledMap:
		return viewContextUnmodeledEntry
	case viewContextUnmodeledEntry:
		if originalKey == "value" {
			return viewContextRaw
		}
		if originalKey == "provenance" {
			return viewContextProvenance
		}
		return viewContextIR
	default:
		switch originalKey {
		case "provenance":
			return viewContextProvenance
		case "unmodeled":
			return viewContextUnmodeledMap
		case "bindings", "options":
			return viewContextRaw
		default:
			return viewContextIR
		}
	}
}

// appendObject appends the next JSON object in place, dropping IR provenance
// positions when configured, renaming keys, and re-sorting only when a rename
// changed a key or a verbatim raw object arrived out of order.
func (p *viewPass) appendObject(out []byte, depth int, context viewContext) ([]byte, error) {
	if _, err := p.decoder.ReadToken(); err != nil {
		return nil, err
	}
	type member struct {
		key        string
		start, end int
	}
	var members []member
	renamed := false
	unsorted := false
	out = append(out, '{')
	body := len(out)
	for p.decoder.PeekKind() != '}' {
		keyToken, err := p.decoder.ReadToken()
		if err != nil {
			return nil, err
		}
		originalKey := keyToken.String()
		if p.rewriter.dropProvenancePosition && context == viewContextProvenance && originalKey == "position" {
			if err := p.decoder.SkipValue(); err != nil {
				return nil, err
			}
			continue
		}
		key := renameCached(p.renamedKeys, originalKey, p.rewriter.renameKey)
		if key != originalKey {
			renamed = true
		}
		if len(members) > 0 {
			if key < members[len(members)-1].key {
				unsorted = true
			}
			out = append(out, ',')
		}
		start := len(out)
		if out, err = jsontext.AppendQuote(out, key); err != nil {
			return nil, err
		}
		out = append(out, ':')
		if out, err = p.appendValue(out, depth+1, childViewContext(context, originalKey)); err != nil {
			return nil, err
		}
		members = append(members, member{key: key, start: start, end: len(out)})
	}
	if _, err := p.decoder.ReadToken(); err != nil {
		return nil, err
	}
	if renamed || (context == viewContextRaw && unsorted) {
		slices.SortStableFunc(members, func(a, b member) int { return strings.Compare(a.key, b.key) })
		if renamed {
			for i := 1; i < len(members); i++ {
				if members[i].key == members[i-1].key {
					return nil, fmt.Errorf("%s: renamed key collision on %q", p.rewriter.label, members[i].key)
				}
			}
		}
		written := slices.Clone(out[body:])
		out = out[:body]
		for i, m := range members {
			if i > 0 {
				out = append(out, ',')
			}
			out = append(out, written[m.start-body:m.end-body]...)
		}
	}
	return append(out, '}'), nil
}

// TestJSONViewRewriter_RefusesCollisionsAndPreservesSemantics pins that
// jsonViewRewriter refuses adjacent and non-adjacent renamed key collisions,
// re-sorts objects after order-inverting renames, keeps separate key and value
// rename caches, bounds array and object nesting at maxJSONViewDepth with its
// label, strips only IR Provenance.Position (keeping verbatim unmodeled
// "position"/"sources"), orders verbatim objects independently of member order,
// tolerates nil renamers, and catches large-integer precision diffs in
// documentViewDiff.
func TestJSONViewRewriter_RefusesCollisionsAndPreservesSemantics(t *testing.T) {
	t.Parallel()
	noEntry := func(text string) string { return entryNodes.ReplaceAllString(text, "") }
	for _, raw := range []string{
		`{"types":{"type/a/allOf/0/x":1,"type/a/allOf/1/x":2}}`,
		`{"types":{"type/a/allOf/0/x":1,"type/a/allOf/0/y":2,"type/a/allOf/1/x":3}}`,
	} {
		_, err := normalizeChoiceJSON([]byte(raw), noEntry)
		require.ErrorContains(t, err, "collision")
		_, err = entryIndexlessRewriter.rewrite([]byte(raw))
		require.ErrorContains(t, err, "collision")
	}

	reorderedInput := []byte(`{"types":{"type/a/allOf/0/z":1,"type/a/b":2}}`)
	reorderedGot, err := normalizeChoiceJSON(reorderedInput, noEntry)
	require.NoError(t, err)
	assert.Equal(t, `{"types":{"type/a/b":2,"type/a/z":1}}`, reorderedGot)
	entryReorderedGot, err := entryIndexlessRewriter.rewrite(reorderedInput)
	require.NoError(t, err)
	assert.Equal(t, `{"types":{"type/a/b":2,"type/a/z":1}}`, entryReorderedGot)

	atLimit := []byte(strings.Repeat("[", maxJSONViewDepth) + "1" + strings.Repeat("]", maxJSONViewDepth))
	atLimitGot, err := normalizeChoiceJSON(atLimit, noEntry)
	require.NoError(t, err)
	assert.Equal(t, string(atLimit), atLimitGot)
	pastArray := []byte(strings.Repeat("[", maxJSONViewDepth+1) + "1" + strings.Repeat("]", maxJSONViewDepth+1))
	_, err = normalizeChoiceJSON(pastArray, noEntry)
	require.ErrorContains(t, err, "normalizeChoiceJSON: json nesting depth")
	pastObject := []byte(strings.Repeat(`{"a":`, maxJSONViewDepth+1) + "1" + strings.Repeat("}", maxJSONViewDepth+1))
	_, err = normalizeChoiceJSON(pastObject, noEntry)
	require.ErrorContains(t, err, "normalizeChoiceJSON: json nesting depth")

	// Drops IR Provenance.Position but preserves "position" and "sources" inside
	// verbatim unmodeled values and plain string values.
	rawWithPositions := []byte(`{"note":"position","provenance":{"pointer":"/a","position":{"line":1}},"unmodeled":{"k":{"provenance":{"pointer":"/b","position":{"line":2}},"value":{"position":"keep","provenance":{"position":"keep"},"sources":[1]}}}}`)
	got, err := normalizeChoiceJSON(rawWithPositions, noEntry)
	require.NoError(t, err)
	assert.Equal(t, `{"note":"position","provenance":{"pointer":"/a"},"unmodeled":{"k":{"provenance":{"pointer":"/b"},"value":{"position":"keep","provenance":{"position":"keep"},"sources":[1]}}}}`, got)

	// Separate key vs string rename caches: the same string as key stays at its
	// entry while as a string value loses /allOf/0.
	entryGot, err := entryIndexlessRewriter.rewrite([]byte(`{"types":{"type/a/allOf/0":{"ref":"type/a/allOf/0","child":"type/a/allOf/0/x"},"type/a/allOf/1/b":1}}`))
	require.NoError(t, err)
	assert.Equal(t, `{"types":{"type/a/allOf/0":{"ref":"type/a","child":"type/a/x"},"type/a/b":1}}`, entryGot)

	// Nil renamers leave text unchanged without panicking.
	identityGot, err := (jsonViewRewriter{label: "identity", dropProvenancePosition: true}).rewrite([]byte(`{"provenance":{"pointer":"/a","position":{"line":1}}}`))
	require.NoError(t, err)
	assert.Equal(t, `{"provenance":{"pointer":"/a"}}`, identityGot)

	// Verbatim raw objects inside unmodeled compare equal regardless of member
	// order through entryTree.
	docA := &ir.Document{
		IRVersion: ir.IRVersion,
		Unmodeled: ir.Unmodeled{"k": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"b":2,"a":1}`)}},
	}
	docB := &ir.Document{
		IRVersion: ir.IRVersion,
		Unmodeled: ir.Unmodeled{"k": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"a":1,"b":2}`)}},
	}
	assert.Equal(t, entryTree(t, docA), entryTree(t, docB), "entryTree ignores verbatim raw object member order")

	first := documentView{body: `{"a":1,"b":2}`, findings: []string{"info x /a"}}
	reordered := documentView{body: `{"b":2,"a":1}`, findings: []string{"info x /a"}}
	assert.Empty(t, documentViewDiff(t, first, reordered), "reordered keys stay equal (-first +reordered)")
	assert.NotEmpty(t, documentViewDiff(t, first, documentView{body: `{"a":1,"b":3}`, findings: first.findings}))
	assert.NotEmpty(t, documentViewDiff(t, first, documentView{body: first.body, findings: []string{"warning x /a"}}))
	assert.NotEmpty(t, documentViewDiff(t,
		documentView{body: `{"maximum":9007199254740993}`},
		documentView{body: `{"maximum":9007199254740992}`}),
		"large integers past float64 precision must not compare equal")
}
