// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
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

// choiceVersions are the OpenAPI versions every choice case is written at.
var choiceVersions = []string{"3.0.3", "3.1.0"}

// swapEntryIndices names, in a document's JSON, entry 0 of an allOf as entry 1
// and the other way round, so the document compiled from an allOf's entries in
// one order reads in the coordinates of the other; a key minted from an entry
// (allOf/-/k) names its entry alike.
var swapEntryIndices = strings.NewReplacer("allOf/0", "allOf/1", "allOf/1", "allOf/0",
	"allOf/-/0", "allOf/-/1", "allOf/-/1", "allOf/-/0")

// positionKey is the members of a node that say where its source lies in the
// file, which two spellings of one document never share.
var positionKey = map[string]bool{"position": true, "sources": true}

// withoutPositions returns tree without any member naming a position or the
// sources table, whatever it nests in.
func withoutPositions(tree any) any {
	switch x := tree.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for key, value := range x {
			if !positionKey[key] {
				out[key] = withoutPositions(value)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, value := range x {
			out[i] = withoutPositions(value)
		}
		return out
	default:
		return tree
	}
}

// normalizedChoice is doc as two entry orders or spellings are compared: its
// canonical JSON without sources, diagnostics or positions, renamed into one
// set of coordinates, and its findings as sorted "severity code pointer" lines.
type normalizedChoice struct {
	body     string
	findings []string
}

// jsonViewRewriter rewrites canonical JSON tokens in a single pass, optionally
// skipping subtrees, dropping named object members, renaming keys and string
// values, re-sorting any object whose keys changed, and refusing renamed key
// collisions.
type jsonViewRewriter struct {
	label        string
	skip         func([]byte) bool
	dropKeys     map[string]bool
	renameKey    func(string) string
	renameString func(string) string
}

// rewrite applies r to canonical JSON raw and returns the rewritten JSON text
// without a trailing newline.
func (r jsonViewRewriter) rewrite(raw []byte) (string, error) {
	if r.skip != nil && r.skip(raw) {
		return string(raw), nil
	}
	var buffer bytes.Buffer
	buffer.Grow(len(raw))
	encoder := jsontext.NewEncoder(&buffer)
	if err := r.writeValue(raw, encoder, 0); err != nil {
		return "", err
	}
	return string(bytes.TrimSuffix(buffer.Bytes(), []byte("\n"))), nil
}

// writeValue writes one JSON value raw into encoder, descending into objects
// and arrays up to maxJSONViewDepth.
func (r jsonViewRewriter) writeValue(raw []byte, encoder *jsontext.Encoder, depth int) error {
	if depth > maxJSONViewDepth {
		return fmt.Errorf("json nesting depth exceeds %d", maxJSONViewDepth)
	}
	if r.skip != nil && r.skip(raw) {
		return encoder.WriteValue(jsontext.Value(raw))
	}
	decoder := jsontext.NewDecoder(bytes.NewReader(raw))
	switch decoder.PeekKind() {
	case '"':
		token, err := decoder.ReadToken()
		if err != nil {
			return err
		}
		return encoder.WriteToken(jsontext.String(r.renameString(token.String())))
	case '{':
		return r.writeObject(decoder, encoder, depth)
	case '[':
		return r.writeArray(decoder, encoder, depth)
	default:
		return encoder.WriteValue(jsontext.Value(raw))
	}
}

// writeObject rewrites one JSON object from decoder into encoder, dropping
// members in r.dropKeys, renaming member keys with r.renameKey, re-sorting when
// any key changed, and failing on renamed key collisions.
func (r jsonViewRewriter) writeObject(decoder *jsontext.Decoder, encoder *jsontext.Encoder, depth int) error {
	if _, err := decoder.ReadToken(); err != nil {
		return err
	}
	type member struct {
		key   string
		value []byte
	}
	var members []member
	renamed := false
	for decoder.PeekKind() != '}' {
		keyToken, err := decoder.ReadToken()
		if err != nil {
			return err
		}
		key := keyToken.String()
		if r.dropKeys[key] {
			if err := decoder.SkipValue(); err != nil {
				return err
			}
			continue
		}
		value, err := decoder.ReadValue()
		if err != nil {
			return err
		}
		if next := r.renameKey(key); next != key {
			key = next
			renamed = true
		}
		members = append(members, member{key: key, value: slices.Clone(value)})
	}
	if _, err := decoder.ReadToken(); err != nil {
		return err
	}
	if renamed {
		slices.SortFunc(members, func(a, b member) int {
			return strings.Compare(a.key, b.key)
		})
		for i := 1; i < len(members); i++ {
			if members[i].key == members[i-1].key {
				return fmt.Errorf("%s: renamed key collision on %q", r.label, members[i].key)
			}
		}
	}
	if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, entry := range members {
		if err := encoder.WriteToken(jsontext.String(entry.key)); err != nil {
			return err
		}
		if err := r.writeValue(entry.value, encoder, depth+1); err != nil {
			return err
		}
	}
	return encoder.WriteToken(jsontext.EndObject)
}

// writeArray rewrites one JSON array from decoder into encoder.
func (r jsonViewRewriter) writeArray(decoder *jsontext.Decoder, encoder *jsontext.Encoder, depth int) error {
	if _, err := decoder.ReadToken(); err != nil {
		return err
	}
	if err := encoder.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for decoder.PeekKind() != ']' {
		value, err := decoder.ReadValue()
		if err != nil {
			return err
		}
		if err := r.writeValue(value, encoder, depth+1); err != nil {
			return err
		}
	}
	if _, err := decoder.ReadToken(); err != nil {
		return err
	}
	return encoder.WriteToken(jsontext.EndArray)
}

// normalizeChoiceJSON returns canonical JSON raw with every "position" and
// "sources" object member removed and rename applied to every string value and
// object member name, re-sorting any object whose member names changed and
// refusing any renamed key collision.
func normalizeChoiceJSON(raw []byte, rename func(string) string) (string, error) {
	return jsonViewRewriter{
		label:        "normalizeChoiceJSON",
		dropKeys:     positionKey,
		renameKey:    rename,
		renameString: rename,
	}.rewrite(raw)
}

// choiceView is doc as the comparison of two entry orders reads it: its
// JSON, renamed by rename into the first order's coordinates, with no sources
// table and no position, and its findings as a sorted multiset of severity,
// code and pointer, which leaves out the words of a message.
func choiceView(t *testing.T, doc *ir.Document, rename func(string) string) normalizedChoice {
	t.Helper()
	stripped := *doc
	stripped.Sources = nil
	stripped.Diagnostics = nil
	raw, err := json.Marshal(&stripped)
	require.NoError(t, err)
	body, err := normalizeChoiceJSON(raw, rename)
	require.NoError(t, err)
	findings := make([]string, 0, len(doc.Diagnostics))
	for _, diagnostic := range doc.Diagnostics {
		findings = append(findings, fmt.Sprintf("%s %s %s",
			diagnostic.Severity, diagnostic.Code, rename(string(diagnostic.Provenance.Pointer))))
	}
	slices.Sort(findings)
	return normalizedChoice{body: body, findings: findings}
}

// choiceDiff compares want and got as canonical strings first, unmarshaling
// to maps and calling cmp.Diff only when they differ so renamed key reorderings
// stay equal and real mismatches print a readable tree diff.
func choiceDiff(t *testing.T, want, got normalizedChoice) string {
	t.Helper()
	if want.body == got.body && slices.Equal(want.findings, got.findings) {
		return ""
	}
	var wantTree, gotTree map[string]any
	require.NoError(t, json.Unmarshal([]byte(want.body), &wantTree))
	require.NoError(t, json.Unmarshal([]byte(got.body), &gotTree))
	wantTree["findings"] = want.findings
	gotTree["findings"] = got.findings
	return cmp.Diff(wantTree, gotTree)
}

// TestJSONViewNormalizers_RefuseCollisionsAndDetectDiffs pins that the test
// JSON view helpers refuse renamed key collisions (adjacent and non-adjacent),
// re-sort objects after order-inverting renames, bound nesting at
// maxJSONViewDepth, preserve string values containing "position", and detect
// both document and finding mismatches through choiceDiff.
func TestJSONViewNormalizers_RefuseCollisionsAndDetectDiffs(t *testing.T) {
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
	pastLimit := []byte(strings.Repeat("[", maxJSONViewDepth+1) + "1" + strings.Repeat("]", maxJSONViewDepth+1))
	_, err = normalizeChoiceJSON(pastLimit, noEntry)
	require.ErrorContains(t, err, "nesting depth")

	got, err := normalizeChoiceJSON([]byte(`{"note":"position","position":{"line":1},"sources":[1]}`), noEntry)
	require.NoError(t, err)
	assert.Equal(t, `{"note":"position"}`, got)

	entryGot, err := entryIndexlessRewriter.rewrite([]byte(`{"types":{"type/a/allOf/0":{"ref":"type/a/allOf/0/x"},"type/a/allOf/1/b":1}}`))
	require.NoError(t, err)
	assert.Equal(t, `{"types":{"type/a/allOf/0":{"ref":"type/a/x"},"type/a/b":1}}`, entryGot)

	first := normalizedChoice{body: `{"a":1,"b":2}`, findings: []string{"info x /a"}}
	reordered := normalizedChoice{body: `{"b":2,"a":1}`, findings: []string{"info x /a"}}
	assert.Empty(t, choiceDiff(t, first, reordered), "reordered keys stay equal via cmp.Diff fallback (-first +reordered)")
	assert.NotEmpty(t, choiceDiff(t, first, normalizedChoice{body: `{"a":1,"b":3}`, findings: first.findings}))
	assert.NotEmpty(t, choiceDiff(t, first, normalizedChoice{body: first.body, findings: []string{"warning x /a"}}))
}

// compileInEveryOrder compiles the schemas build gives, once with the entries
// of each allOf as written and once swapped, each with the components as
// declared and reversed, and holds the four documents equal in the first
// order's coordinates. It returns the compile of the entries as written and
// the components as declared. The entries are two, since the swap names them
// by index.
func compileInEveryOrder(
	t *testing.T, version string, build func(swapped bool) []string,
) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	return compileInEveryOrderRenamed(t, version, build, func(text string, swapped bool) string {
		if swapped {
			return swapEntryIndices.Replace(text)
		}
		return text
	})
}

// entryNodes names no allOf entry in a document's JSON: the node that sits at
// an entry, whichever entry it is, and the key an entry is kept under, are read
// without the index.
var entryNodes = regexp.MustCompile(`/?allOf/(-/)?\d+`)

// withoutEntryIndices is compileInEveryOrder for a tie whose pick shows only in
// the entry a node sits at: the two orders compare equal once no entry has an
// index, which is all a tie among alike entries may change.
func withoutEntryIndices(
	t *testing.T, version string, build func(swapped bool) []string,
) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	return compileInEveryOrderRenamed(t, version, build, func(text string, _ bool) string {
		return entryNodes.ReplaceAllString(text, "")
	})
}

// compileInEveryOrderRenamed is compileInEveryOrder with the coordinates the
// two orders are compared in given by rename.
func compileInEveryOrderRenamed(
	t *testing.T, version string, build func(swapped bool) []string, rename func(text string, swapped bool) string,
) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	var (
		first  normalizedChoice
		doc    *ir.Document
		diags  []ir.Diagnostic
		anchor string
	)
	for _, swapped := range []bool{false, true} {
		for _, reversed := range []bool{false, true} {
			schemas := slices.Clone(build(swapped))
			if reversed {
				slices.Reverse(schemas)
			}
			name := fmt.Sprintf("swapped-%t-reversed-%t", swapped, reversed)
			got, found := compileAnnotationSpec(t, "choice", admissionSpec(version, "", schemas...))
			view := choiceView(t, got, func(text string) string { return rename(text, swapped) })
			if doc == nil {
				first, doc, diags, anchor = view, got, found, name
				continue
			}
			if diff := choiceDiff(t, first, view); diff != "" {
				t.Errorf("%s differs from %s (-%s +%s):\n%s", name, anchor, anchor, name, diff)
			}
		}
	}
	require.NotNil(t, doc)
	return doc, diags
}

// pairSchemas builds the schemas of a case that writes one allOf of two entries
// under the name given: the entries in the order a and b when swapped is
// false, in the order b and a otherwise. The others are written first, and beside is written
// beside the allOf.
func pairSchemas(
	swapped bool, name, a, b string, beside string, others ...string,
) []string {
	list, _, _ := composeEntries(swapped, a, b)
	if beside != "" {
		beside = ", " + beside
	}
	return append(slices.Clone(others), name+": {allOf: "+list+beside+"}")
}

// requireKeptEntries holds the Unmodeled entries of td to exactly the keys
// given, each kept for want of a home, which is how an entry is kept whole.
func requireKeptEntries(t *testing.T, td ir.TypeDef, what string, indices ...int) {
	t.Helper()
	keys := make([]string, 0, len(indices))
	for _, i := range indices {
		keys = append(keys, entryKey(i))
	}
	assert.Equal(t, degradedKept(keys...), keptOn(td), what)
}

// requireOneInfoAtEach holds the document to one report of a construct kept for
// want of a home at the entry of the component named at each index.
func requireOneInfoAtEach(t *testing.T, diags []ir.Diagnostic, name, what string, indices ...int) {
	t.Helper()
	for _, i := range indices {
		pointer := fmt.Sprintf("/components/schemas/%s/allOf/%d", name, i)
		assert.Equal(t, 1, degradedInfosUnder(diags, pointer), "%s: one report at %s", what, pointer)
	}
	assert.Equal(t, len(indices), degradedInfosAt(diags, name), "%s: the reports of %s", what, name)
}

// The entries the choice cases write, each a union naming its kinds.
const (
	oneStringInt   = "{oneOf: [{type: string}, {type: integer}]}"
	oneIntBool     = "{oneOf: [{type: integer}, {type: boolean}]}"
	anyNumberBool  = "{anyOf: [{type: number}, {type: boolean}]}"
	anyStringInt   = "{anyOf: [{type: string}, {type: integer}]}"
	objBody        = "type: object, properties: {x: {type: string}}"
	oneObjBranches = "oneOf: [{type: object, properties: {a: {type: string}}}, {type: object, properties: {b: {type: string}}}]"
	anyObjBranches = "anyOf: [{type: object, properties: {c: {type: string}}}, {type: object, properties: {d: {type: string}}}]"
)

// unionsUnder lists the IDs of the unions a document holds for the component
// named, at the component itself or under it.
func unionsUnder(doc *ir.Document, name string) []ir.TypeID {
	var ids []ir.TypeID
	for id, td := range doc.Types {
		if td.Kind() != ir.KindUnion {
			continue
		}
		if s := string(id); strings.Contains(s, "/schemas/"+name+"/") || strings.HasSuffix(s, "/schemas/"+name) {
			ids = append(ids, id)
		}
	}
	return ids
}
