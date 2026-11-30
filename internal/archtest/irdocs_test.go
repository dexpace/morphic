// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/keydoc"
	"github.com/dexpace/morphic/ir/irtest"
)

// irDocs is the tree of the IR's design documents, relative to the repository's
// root, and irMap the heading its README maps them under.
const (
	irDocs = "docs/ir"
	irMap  = "Where each part lives"
)

// retiredTest is this file, whose strings plant the form it refuses.
const retiredTest = "internal/archtest/irdocs_test.go"

// retiredStem is in every retired name and in few files, so a file without it
// is passed over: retiredCitation has no literal prefix to search for, and tries
// every byte of what it reads.
const retiredStem = "-design"

// retiredCitation is a design tree's name from when it was a single page, read
// from a word's start: "their-design" cites none.
var retiredCitation = regexp.MustCompile(`\b(?:ir|emitter)` + retiredStem)

// TestIRDocs_RootMapsEveryDocument fails on a document under the tree that its
// README's map does not link, so the map stays the way in to every document.
func TestIRDocs_RootMapsEveryDocument(t *testing.T) {
	t.Parallel()
	unmapped, mapped, err := unmappedDocuments(filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(irDocs)), irMap)
	require.NoError(t, err)
	require.NotZero(t, mapped, "the map links no document, so this proves nothing")
	for _, doc := range unmapped {
		t.Errorf("%s/README.md links no %s under %q", irDocs, doc, irMap)
	}
}

// TestDocuments_CiteNoRetiredPage refuses a design tree's name from when it was
// one page. That name and its section numbers name nothing now, so no check can
// hold them to the tree, and they return by habit if nothing stops them.
func TestDocuments_CiteNoRetiredPage(t *testing.T) {
	t.Parallel()
	problems, err := retiredCitations(irtest.RepoRoot(t))
	require.NoError(t, err)
	for _, p := range problems {
		t.Error(p)
	}
}

// retiredCitations reports each use under root of a design tree's former name,
// in a Go, Markdown or YAML file. The root's walk passes over every directory
// whose name starts with a dot, so the skills are walked on their own. This
// test's own file is left unread.
func retiredCitations(root string) ([]string, error) {
	var problems []string
	for _, tree := range []string{".", skillsTree} {
		err := keydoc.Walk(root, tree, func(path string) error {
			rel := keydoc.Rel(root, path)
			if rel == retiredTest || !slices.Contains([]string{".go", ".md", ".yaml", ".yml"}, filepath.Ext(path)) {
				return nil
			}
			text, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			problems = append(problems, retiredIn(rel, text)...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return problems, nil
}

// retiredIn reports each use of a design tree's former name in text, the
// contents of the file at rel.
func retiredIn(rel string, text []byte) []string {
	if !bytes.Contains(text, []byte(retiredStem)) {
		return nil
	}
	var problems []string
	for _, m := range retiredCitation.FindAllIndex(text, -1) {
		line := 1 + strings.Count(string(text[:m[0]]), "\n")
		problems = append(problems, fmt.Sprintf("%s:%d names a design tree as one page", rel, line))
	}
	return problems
}

// TestRetiredCitations_ReportsEachForm plants each spelling the page was cited
// by, and its name alone, beside citations of the tree and words that end in
// the name, in the root and in a skill.
func TestRetiredCitations_ReportsEachForm(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeDocFile(t, filepath.Join(root, filepath.FromSlash(skillsTree), "s", "SKILL.md"),
		"Their-design and repair-design work cite no page.\nSee ir-design §4.3.\n")
	writeDocFile(t, filepath.Join(root, filepath.FromSlash(skillsTree), "s", "references", "r.md"),
		"Or `emitter-design.md`, or their-design.\n")
	writeDocFile(t, filepath.Join(root, "a", "a.go"), "package a\n\n"+
		"// Cites ir-design §4.3, and ir-design\n// §4.4, and `ir-design.md` §5.\n"+
		"// Also docs/emitter-design.md, docs/ir/models.md and docs/emitters/README.md.\n")
	writeDocFile(t, filepath.Join(root, "doc.md"), "See `ir-design.md §4.7`, or the ir-design tree.\n"+
		"Or ir-design/models.md.\n")
	writeDocFile(t, filepath.Join(root, "spec.yaml"), "# ir-design §4.8\n")
	writeDocFile(t, filepath.Join(root, "spec.yml"), "# ir-design §4.9\n")
	writeDocFile(t, filepath.Join(root, "notes.txt"), "ir-design §1\n")
	writeDocFile(t, filepath.Join(root, ".hidden", "h.md"), "ir-design §1\n")

	problems, err := retiredCitations(root)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"a/a.go:3 names a design tree as one page",
		"a/a.go:3 names a design tree as one page",
		"a/a.go:4 names a design tree as one page",
		"a/a.go:5 names a design tree as one page",
		"doc.md:1 names a design tree as one page",
		"doc.md:1 names a design tree as one page",
		"doc.md:2 names a design tree as one page",
		"spec.yaml:1 names a design tree as one page",
		"spec.yml:1 names a design tree as one page",
		".claude/skills/s/SKILL.md:2 names a design tree as one page",
		".claude/skills/s/references/r.md:1 names a design tree as one page",
	}, problems)
}
