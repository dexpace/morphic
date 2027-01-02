// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/internal/specdoc"
	"github.com/dexpace/morphic/ir/irtest"
)

// emitterDocs is the tree of the emitter's design documents, relative to the
// repository's root, and each path below is relative to it.
const (
	emitterDocs = "docs/emitters"
	emitterRoot = "README.md"
	emitterMap  = "The documents"
	sharedTable = "refine/lowering-table.md"
	sharedSteps = "refine/steps.md"
	targetsDir  = "targets"
	targetTable = "lowering.md"
	// constructHead and stepHead each open a kind of table, as its first cell.
	constructHead = "IR construct"
	stepHead      = "Step"
	// tableHeadRows are a table's header and its rule, which hold no construct.
	tableHeadRows = 2
	// layerDoc is the package layout, whose layer table opens on layerHead and
	// states each package's tier.
	layerDoc  = "packages.md"
	layerHead = "Package"
)

// commonDocumentList is the root's list of the documents every target has, each
// a span of code.
var commonDocumentList = regexp.MustCompile(`documents every target has \(([^)]*)\)`)

// TestEmitterDocs_EveryTargetAnswersEveryConstruct holds each target's lowering
// table to the shared one. One table with a column per target kept every row
// answered by every target at a glance; divided by target, a construct added
// for one would leave the others saying nothing, which is the gap the rule "a
// missing row is an IR bug" exists to surface. A row with an empty answer
// answers nothing.
func TestEmitterDocs_EveryTargetAnswersEveryConstruct(t *testing.T) {
	t.Parallel()
	docs := filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(emitterDocs))
	shared, err := tableConstructs(filepath.Join(docs, filepath.FromSlash(sharedTable)), constructHead)
	require.NoError(t, err)
	require.NotEmpty(t, shared, "found no construct, so this proves nothing")
	for _, target := range emitterTargets(t, docs) {
		answered, err := tableConstructs(filepath.Join(docs, targetsDir, target, targetTable), constructHead)
		require.NoError(t, err)
		for _, p := range constructProblems(target, shared, answered) {
			t.Error(p)
		}
	}
}

// TestEmitterDocs_EveryTargetHoldsTheCommonDocuments holds each target to the
// documents the root says every target has, so that list stays what a new
// target has to answer.
func TestEmitterDocs_EveryTargetHoldsTheCommonDocuments(t *testing.T) {
	t.Parallel()
	docs := filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(emitterDocs))
	common, err := commonDocuments(filepath.Join(docs, emitterRoot))
	require.NoError(t, err)
	require.NotEmpty(t, common, "the root lists no document, so this proves nothing")
	for _, target := range emitterTargets(t, docs) {
		for _, doc := range common {
			if _, err := os.Stat(filepath.Join(docs, targetsDir, target, doc+".md")); err != nil {
				t.Errorf("%s lacks a document every target has: %v", target, err)
			}
		}
	}
}

// TestEmitterDocs_TargetStepsAreCanonical fails on a step a target's step table
// names and the canonical list does not, so a step renamed or removed there
// leaves no row behind. A target's table holds only the steps it spells out.
func TestEmitterDocs_TargetStepsAreCanonical(t *testing.T) {
	t.Parallel()
	docs := filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(emitterDocs))
	canonical, err := tableConstructs(filepath.Join(docs, filepath.FromSlash(sharedSteps)), stepHead)
	require.NoError(t, err)
	require.NotEmpty(t, canonical, "found no step, so this proves nothing")
	spelled := 0
	for _, target := range emitterTargets(t, docs) {
		steps, err := tableConstructs(filepath.Join(docs, targetsDir, target, targetTable), stepHead)
		require.NoError(t, err)
		spelled += len(steps)
		for _, step := range steps {
			if !slices.Contains(canonical, step) {
				t.Errorf("%s spells out %s, which %s lists nowhere", target, step, sharedSteps)
			}
		}
	}
	require.NotZero(t, spelled, "no target spells out a step, so this proves nothing")
}

// TestEmitterDocs_RootMapsEveryDocument fails on a document under the tree that
// the root's map does not link, so the map stays the way in to every document.
func TestEmitterDocs_RootMapsEveryDocument(t *testing.T) {
	t.Parallel()
	docs := filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(emitterDocs))
	unmapped, mapped, err := unmappedDocuments(docs, emitterMap)
	require.NoError(t, err)
	require.NotZero(t, mapped, "the map links no document, so this proves nothing")
	for _, doc := range unmapped {
		t.Errorf("%s links no %s under %q", emitterRoot, doc, emitterMap)
	}
}

// TestEmitterDocs_KernelPackagesAreReservedKeys holds the first segments a
// target key may not take to the kernel the layer table states: the last
// element of each package path whose Tier is 0, 1 or 2 is a kernelPackage
// constant, and the constants are those alone. Validate refuses each, which
// holds its lookup to the constants by behaviour. Every row states a tier
// the table uses, so no kernel row drops out of the set by a typo.
func TestEmitterDocs_KernelPackagesAreReservedKeys(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile(filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(emitterDocs), layerDoc))
	require.NoError(t, err)
	rows := tableRows(proseLines(string(text)), layerHead)
	require.Greater(t, len(rows), tableHeadRows, "%s has no layer table opening on %q", layerDoc, layerHead)
	kernelTiers := []string{"0", "1", "2"}
	tiers := slices.Concat(kernelTiers, []string{"3", "4", "Layer 3"})
	var stated []string
	for _, row := range rows[tableHeadRows:] {
		packageCell, rest := cutCell(row)
		// cutCell reads from the pipe opening a cell, which rest has lost.
		tier, _ := cutCell("|" + rest)
		// A mistyped or blank tier would drop a kernel row from the set unseen.
		assert.Contains(t, tiers, tier, "%s states the tier %q", packageCell, tier)
		if slices.Contains(kernelTiers, tier) {
			stated = append(stated, filepath.Base(filepath.FromSlash(strings.Trim(packageCell, "`"))))
		}
	}
	require.NotEmpty(t, stated, "found no kernel row, so this proves nothing")

	loaded, err := decls.Load(module + "/emitters")
	require.NoError(t, err)
	consts, err := loaded.StringConsts("kernelPackage")
	require.NoError(t, err)
	declared := make([]string, len(consts))
	for i, kernel := range consts {
		declared[i] = kernel.Value
	}

	slices.Sort(stated)
	slices.Sort(declared)
	assert.Empty(t, cmp.Diff(stated, declared), "the layer table's kernel (-) against kernelPackage's constants (+)")
	for _, kernel := range declared {
		assert.Error(t, emitters.TargetKey(kernel).Validate(), "a key naming the kernel package %s", kernel)
	}
}

// TestEmitterDocs_GoCodeBlocks fails on a Go block of a document that does not
// parse or holds a comment in a comment, since the blocks declare the contract
// and rewrapping one as prose folds a field into the comment above it. A field
// with no comment of its own, folded so, leaves neither trace.
func TestEmitterDocs_GoCodeBlocks(t *testing.T) {
	t.Parallel()
	docs := filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(emitterDocs))
	parsed := 0
	err := filepath.WalkDir(docs, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".md" {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		blocks := goBlocks(string(text))
		parsed += len(blocks)
		for _, block := range blocks {
			if err := checkGoBlock(block); err != nil {
				t.Errorf("%s:%d: %v", path, block.line, err)
			}
		}
		return nil
	})
	require.NoError(t, err)
	require.NotZero(t, parsed, "found no Go block, so this proves nothing")
}

// goFence is a fence opening a block marked as Go, in any letter case and under
// either of its names, on a line of its own: one on a list marker's line or in a
// quotation is not read, and one marked `go.mod` is another language's.
var goFence = regexp.MustCompile("^\\s*(`{3,}|~{3,})\\s*(?i:go|golang)(?:[\\s,{]|$)")

// goBlock is a fenced block a document marks as Go: the line its fence is on,
// the fence as written and what the block holds.
type goBlock struct {
	line          int
	fence, source string
}

// goBlocks returns the fenced blocks of a Markdown document marked as Go. An
// indented fence, as a list item holds one, is read as one at the margin is, and
// a closing one may be longer than the one it closes.
func goBlocks(text string) []goBlock {
	var blocks []goBlock
	closing := ""
	for i, line := range strings.Split(text, "\n") {
		opening := goFence.FindStringSubmatch(line)
		switch {
		case closing != "" && strings.HasPrefix(strings.TrimSpace(line), closing) &&
			strings.Trim(strings.TrimSpace(line), closing[:1]) == "":
			closing = ""
		case closing != "":
			blocks[len(blocks)-1].source += line + "\n"
		case opening != nil:
			closing = opening[1]
			blocks = append(blocks, goBlock{line: i + 1, fence: strings.TrimSpace(line)})
		}
	}
	return blocks
}

// checkGoBlock reports a block whose fence spells Go another way than the
// documents do, one that parses neither as a file, as declarations nor as
// statements, and one holding a comment in a comment. An ellipsis, which a
// block writes for what it leaves out, is read as nothing.
func checkGoBlock(block goBlock) error {
	if block.fence != "```go" {
		return fmt.Errorf("a Go block opens on %q, not on ```go", block.fence)
	}
	source := strings.ReplaceAll(block.source, "…", "")
	forms := []string{source}
	if !strings.Contains("\n"+source, "\npackage ") {
		forms = []string{"package p;" + source, "package p;func _() {" + source + "}"}
	}
	var firstErr error
	for _, form := range forms {
		file, err := parser.ParseFile(token.NewFileSet(), "", form, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, group := range file.Comments {
			for _, comment := range group.List {
				if strings.Contains(comment.Text+" ", " // ") {
					return fmt.Errorf("a Go block holds a comment in a comment, as one rewrapped as prose does: %s", comment.Text)
				}
			}
		}
		return nil
	}
	return fmt.Errorf("a Go block does not parse: %w", firstErr)
}

// emitterTargets returns the name of each target under docs. A target is a
// directory, so a file beside one, such as the .DS_Store Finder leaves, is none.
func emitterTargets(t *testing.T, docs string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(docs, targetsDir))
	require.NoError(t, err)
	var targets []string
	for _, entry := range entries {
		if entry.IsDir() {
			targets = append(targets, entry.Name())
		}
	}
	require.NotEmpty(t, targets, "found no target, so this proves nothing")
	return targets
}

// commonDocuments returns the documents the root at path says every target has,
// each without its extension.
func commonDocuments(path string) ([]string, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	list := commonDocumentList.FindStringSubmatch(strings.Join(proseLines(string(text)), " "))
	if list == nil {
		return nil, nil
	}
	return specdoc.InlineCodeSpans(list[1]), nil
}

// tableConstructs returns the first column of the table opening on head in the
// Markdown file at path, its header and rule left out and each link read as its
// text: a citation's path differs with the depth of the file it is written in.
// A row with nothing after its first cell is left out too, as it answers
// nothing.
func tableConstructs(path, head string) ([]string, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	rows := tableRows(proseLines(string(text)), head)
	if len(rows) <= tableHeadRows {
		return nil, nil
	}
	var constructs []string
	for _, row := range rows[tableHeadRows:] {
		cell, rest := cutCell(row)
		if strings.Trim(rest, " |") != "" {
			constructs = append(constructs, inlineLink.ReplaceAllString(cell, "$1"))
		}
	}
	return constructs, nil
}

// tableRows returns the rows of the first table of lines opening on head, each
// with its indent trimmed, or nil when none does.
func tableRows(lines []string, head string) []string {
	var rows []string
	for _, line := range slices.Concat(lines, []string{""}) {
		switch {
		case tableRow.MatchString(line):
			rows = append(rows, strings.TrimLeft(line, " "))
		case len(rows) > 0 && strings.HasPrefix(rows[0], "| "+head+" |"):
			return rows
		default:
			rows = nil
		}
	}
	return nil
}

// cutCell returns the first cell of a table row and what follows it. A pipe
// separates cells unless a backslash escapes it, in a span of code or not, as
// GitHub renders a table.
func cutCell(row string) (cell, rest string) {
	for i := 1; i < len(row); i++ {
		if row[i] == '|' && row[i-1] != '\\' {
			return strings.TrimSpace(row[1:i]), row[i+1:]
		}
	}
	return strings.TrimSpace(row[1:]), ""
}

// constructProblems reports each construct of the shared table target's table
// does not answer, and each it lists that the shared one does not.
func constructProblems(target string, shared, answered []string) []string {
	var problems []string
	for _, construct := range shared {
		if !slices.Contains(answered, construct) {
			problems = append(problems, fmt.Sprintf("%s answers no row for %s", target, construct))
		}
	}
	for _, construct := range answered {
		if !slices.Contains(shared, construct) {
			problems = append(problems, fmt.Sprintf("%s lowers %s, which %s lists nowhere", target, construct, sharedTable))
		}
	}
	return problems
}

// unmappedDocuments returns, relative to docs, each Markdown document under it
// that the root's section headed section does not link, and counts the documents
// that section does. A link elsewhere in the root maps nothing: the IR's root
// links every document again under its former section numbers.
func unmappedDocuments(docs, section string) ([]string, int, error) {
	text, err := os.ReadFile(filepath.Join(docs, emitterRoot))
	if err != nil {
		return nil, 0, err
	}
	linked := map[string]bool{}
	for _, line := range sectionLines(string(text), section) {
		for _, m := range markdownLink.FindAllStringSubmatch(line, -1) {
			file, _, _ := strings.Cut(m[1], "#")
			linked[strings.TrimPrefix(file, "./")] = true
		}
	}
	var unmapped []string
	mapped := 0
	err = filepath.WalkDir(docs, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".md" {
			return err
		}
		rel, err := filepath.Rel(docs, path)
		if err != nil {
			return err
		}
		switch rel = filepath.ToSlash(rel); {
		case rel == emitterRoot:
		case linked[rel]:
			mapped++
		default:
			unmapped = append(unmapped, rel)
		}
		return nil
	})
	return unmapped, mapped, err
}

// sectionLines returns what linkLines reads of a Markdown document between the
// heading title and the next heading of any level. A heading is told from the
// prose, where a span of code in it survives: linkLines would empty one that is
// all code, and the section would run on past it.
func sectionLines(text, title string) []string {
	links := linkLines(text)
	var lines []string
	var inside bool
	for i, line := range proseLines(text) {
		if m := atxHeading.FindStringSubmatch(line); m != nil {
			inside = m[1] == title
			continue
		}
		if inside {
			lines = append(lines, links[i])
		}
	}
	return lines
}

// TestTableConstructs_ReadsTheNamedTable plants a target's table the way the
// real ones are written: a prose lead, an escaped pipe in a code span and out of
// one, a citation in a cell, a row with no answer, and a second table, indented,
// that ends the file with no newline after it. Each head reads its own table
// alone.
func TestTableConstructs_ReadsTheNamedTable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tables := filepath.Join(dir, "lowering.md")
	writeDocFile(t, tables, "# Table\n\nLead.\n\n| IR construct | Go |\n|---|---|\n"+
		"| `A \\| B` union | a |\n| plain ([see](../a.md#x)) | b \\| c |\n| C \\| D | d |\n|tight|e|\n| silent |  |\n"+
		"\n## Steps\n\n   | Step | Lowers |\n   |---|---|\n   | `S` | x |")
	headerOnly := filepath.Join(dir, "empty.md")
	writeDocFile(t, headerOnly, "# No table\n\n| IR construct | a header |\n|---|---|\n")

	tests := []struct {
		name, path, head string
		want             []string
	}{
		{"the first table", tables, constructHead, []string{"`A \\| B` union", "plain (see)", "C \\| D", "tight"}},
		{"the table after it", tables, stepHead, []string{"`S`"}},
		{"a head no table opens on", tables, "absent", nil},
		{"a table of no rows", headerOnly, constructHead, nil},
	}
	for _, tt := range tests {
		got, err := tableConstructs(tt.path, tt.head)
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.want, got, tt.name)
	}

	_, err := tableConstructs(filepath.Join(dir, "absent.md"), constructHead)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

// TestEmitterTargets_ReadsOnlyDirectories plants a file beside a target, which
// is no target, so a file browser's leavings do not fail every document test.
func TestEmitterTargets_ReadsOnlyDirectories(t *testing.T) {
	t.Parallel()
	docs := t.TempDir()
	writeDocFile(t, filepath.Join(docs, targetsDir, "go", "overview.md"), "# Go\n")
	writeDocFile(t, filepath.Join(docs, targetsDir, ".DS_Store"), "")
	assert.Equal(t, []string{"go"}, emitterTargets(t, docs))
}

// TestCommonDocuments_ReadsTheRootsList plants the root's list wrapped across
// lines beside a copy of its words in a fenced block, and a root that has none.
func TestCommonDocuments_ReadsTheRootsList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, text string
		want       []string
	}{
		{
			"a wrapped list",
			"```\nthe documents every target has (`fenced`)\n```\n\n" +
				"Each holds the documents every target has (`overview`,\n`lowering` and `errors`) and others (`not`).\n",
			[]string{"overview", "lowering", "errors"},
		},
		{"no list", "No list.\n", nil},
	}
	for _, tt := range tests {
		path := filepath.Join(t.TempDir(), "README.md")
		writeDocFile(t, path, tt.text)
		got, err := commonDocuments(path)
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.want, got, tt.name)
	}

	_, err := commonDocuments(filepath.Join(t.TempDir(), "absent.md"))
	require.ErrorIs(t, err, fs.ErrNotExist)
}

// TestConstructProblems_ReportsADriftEachWay plants a construct one table has
// and the other lacks, in each direction.
func TestConstructProblems_ReportsADriftEachWay(t *testing.T) {
	t.Parallel()
	assert.Empty(t, constructProblems("go", []string{"a", "b"}, []string{"b", "a"}), "order is no drift")
	assert.Equal(t, []string{
		"go answers no row for b",
		"go lowers c, which refine/lowering-table.md lists nowhere",
	}, constructProblems("go", []string{"a", "b"}, []string{"a", "c"}))
}

// TestUnmappedDocuments_ReportsADocumentTheRootOmits plants a document the map
// links with a fragment, one it links plainly, one it does not, and one linked
// only before the map and one only after it, past a heading that is all code,
// which it does not map either.
func TestUnmappedDocuments_ReportsADocumentTheRootOmits(t *testing.T) {
	t.Parallel()
	docs := t.TempDir()
	writeDocFile(t, filepath.Join(docs, "README.md"), "[d](d.md)\n\n## Map\n\n"+
		"[a](a.md#x) and [b](sub/b.md); `[c](c.md)`\n\n## `After`\n\n[e](e.md)\n")
	for _, doc := range []string{"a.md", filepath.Join("sub", "b.md"), "c.md", "d.md", "e.md"} {
		writeDocFile(t, filepath.Join(docs, doc), "# Doc\n")
	}
	writeDocFile(t, filepath.Join(docs, "sub", "data.txt"), "not a document\n")

	unmapped, mapped, err := unmappedDocuments(docs, "Map")
	require.NoError(t, err)
	assert.Equal(t, []string{"c.md", "d.md", "e.md"}, unmapped)
	assert.Equal(t, 2, mapped)

	unmapped, mapped, err = unmappedDocuments(docs, "No such heading")
	require.NoError(t, err)
	assert.Len(t, unmapped, 5)
	assert.Zero(t, mapped, "a map under no heading links nothing, which the tests refuse")

	_, _, err = unmappedDocuments(filepath.Join(docs, "absent"), "Map")
	require.ErrorIs(t, err, fs.ErrNotExist)
}

// TestGoBlocks_FencedBlocks plants a Go block at the margin, one in a list item,
// one in tildes under another spelling, one a longer fence closes, one left open
// into the next, two of other languages and one of none, and reads those marked
// as Go.
func TestGoBlocks_FencedBlocks(t *testing.T) {
	t.Parallel()
	text := "Lead.\n\n```go\ntype A struct{}\n```\n\n```kotlin\nclass B\n```\n\n```\nplain\n```\n\n" +
		"- item:\n  ```go\n  var c int\n  ```\n\n~~~ GoLang title=x\nvar d int\n```\n~~~\n\n" +
		"```go{1}\nvar e int\n````\n\n```go.mod\nmodule f\n```\n" +
		"\n```go\nvar g int\n```kotlin\nclass H\n```\n"
	assert.Equal(t, []goBlock{
		{3, "```go", "type A struct{}\n"},
		{16, "```go", "  var c int\n"},
		{20, "~~~ GoLang title=x", "var d int\n```\n"},
		{25, "```go{1}", "var e int\n"},
		{33, "```go", "var g int\n```kotlin\nclass H\n"},
	}, goBlocks(text))
}

// TestCheckGoBlock_BlockForms plants each form a block takes, and a struct whose
// second field a rewrap folded into the first one's comment: one leaving no Go,
// and one leaving Go without the field, and a variable folded into a comment
// below its first line.
func TestCheckGoBlock_BlockForms(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, fence, source, wantErr string
	}{
		{"a file", "```go", "package p\n\nimport \"time\"\n", ""},
		{"a file under a header", "```go", "// Code generated by p; DO NOT EDIT.\n\npackage p\n\nvar a int\n", ""},
		{"declarations", "```go", "type A struct{ B int }\n\nfunc C(a A) error\n", ""},
		{"statements", "```go", "a, err := b()\nc(a)\n", ""},
		{"an ellipsis", "```go", "type A struct { … } // the rest\n", ""},
		{"a URL in a comment", "```go", "var a int // see https://example.com/a\n", ""},
		{"another spelling of the fence", "```golang", "var a int\n", "not on ```go"},
		{"a comment wrapped into code", "```go", "type A struct {\n\tB bool // on: a\n\tdecoder C bool // off\n}\n", "does not parse"},
		{"a field in a comment", "```go", "type A struct {\n\tB bool // on C bool // off\n}\n", "a comment in a comment"},
		{"a comment folded before its marker", "```go", "type A struct {\n\tB bool // on C bool //\n\t// off\n}\n", "a comment in a comment"},
		{"a declaration in a comment's second line", "```go", "var a int\n\n// A is\n// one var b int // off\ntype A struct{}\n", "a comment in a comment"},
	}
	for _, tc := range tests {
		err := checkGoBlock(goBlock{line: 1, fence: tc.fence, source: tc.source})
		if tc.wantErr == "" {
			assert.NoError(t, err, tc.name)
			continue
		}
		assert.ErrorContains(t, err, tc.wantErr, tc.name)
	}
}
