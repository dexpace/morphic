// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/repodoc"
	"github.com/dexpace/morphic/internal/specdoc"
	"github.com/dexpace/morphic/ir/irtest"
)

var (
	// testNameSpan is a span of code that is a test's name alone, optionally
	// qualified by its package's name and followed by a subtest path, which is
	// not read.
	testNameSpan = regexp.MustCompile(`^(?:([a-z][a-z0-9]*)\.)?(Test[A-Za-z0-9_]*)(?:/\S*)?$`)
	// runPattern is the pattern a go test command's -run flag takes, quoted or
	// bare, before any shell operator ends the command.
	runPattern = regexp.MustCompile(`\bgo test\b[^;&|]*?\s--?run[= ]('[^']*'|"[^"]*"|[^\s'"]+)`)
	// runAlternative is an alternative of a -run pattern that is a test's name
	// alone, anchored or not.
	runAlternative = regexp.MustCompile(`^\^?(Test[A-Za-z0-9_]*)\$?$`)
	// tableRow is a row of a Markdown table, which every table here opens
	// with a pipe, indented by at most three spaces.
	tableRow = regexp.MustCompile(`^ {0,3}\|`)
)

// testNamePlaceholders are the names written as a test's that refer to no
// test, each with the reason.
var testNamePlaceholders = map[string]string{
	"TestFunc_Scenario": "the root guidance's naming convention, spelled as a shape",
	"TestName":          "the root guidance's command running one test, spelled as a shape",
	"package.TestName":  "the lowering specification's citation form, spelled as a shape",
}

// namedTest is a test a document names, with the package qualifying it, empty
// where nothing does, the -run alternative naming it, nil where a span names
// it alone, and the text naming it as the document writes it: a span whole, a
// subtest's path included, or a -run alternative with its anchors, which
// decide what it matches.
type namedTest struct {
	run                        *regexp.Regexp
	packageName, name, written string
}

// declaredIn reports whether declared holds the test's name, or a test in the
// family the name prefixes, in the test's package, or in any package where it
// has none. A -run alternative takes only a test it matches as go test -run
// matches one, so `^TestFamily$` takes no TestFamily_ test.
func (t namedTest) declaredIn(declared map[string]map[string]bool) bool {
	for name, declaringPackages := range declared {
		if name != t.name && !strings.HasPrefix(name, t.name+"_") {
			continue
		}
		if t.run != nil && !t.run.MatchString(name) {
			continue
		}
		if t.packageName == "" || declaringPackages[t.packageName] {
			return true
		}
	}
	return false
}

// qualifiedName returns the test's name as pkg.TestName, or as TestName where
// nothing qualifies it.
func (t namedTest) qualifiedName() string {
	if t.packageName == "" {
		return t.name
	}
	return t.packageName + "." + t.name
}

// TestDocuments_NameOnlyTestsThatExist reads every Markdown document of the
// repository, the skills' among them, and fails on a span of code naming a
// test, alone or in a go test command's -run pattern, that no test file
// declares, or, written as pkg.TestName, none of package pkg's does. The
// documents send a reader to a test by name — the contributor guide's steps
// each name the check that fails when the step is missed — so a test renamed or
// moved without them sends the reader nowhere.
func TestDocuments_NameOnlyTestsThatExist(t *testing.T) {
	t.Parallel()
	root := irtest.RepoRoot(t)
	declared, err := declaredTests(root)
	require.NoError(t, err)
	require.NotEmpty(t, declared, "found no test, so this proves nothing")
	problems, named, err := testNameProblems(root, declared)
	require.NoError(t, err)
	require.NotZero(t, named, "found no test named in a document, so this proves nothing")
	for _, p := range problems {
		t.Error(p)
	}
}

// testNameProblems reports each test a Markdown document in the
// repodoc.WalkRoots under root names that declared lacks, and counts the
// names it read. A span naming a family by its prefix, `TestLoweringSpec` for
// the TestLoweringSpec_ tests, names a test when declaredIn finds one in that
// family. It reads a name only in one line's span, as the span whole or in a go
// test command's -run pattern, so it holds no -skip pattern, no other command's
// pattern, no span wrapped across lines and no name in prose.
func testNameProblems(root string, declared map[string]map[string]bool) ([]string, int, error) {
	var problems []string
	named := 0
	visit := func(path string) error {
		relativePath := repodoc.Rel(root, path)
		if filepath.Ext(path) != ".md" || slices.Contains(strings.Split(relativePath, "/"), "testdata") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		found, read := documentTestProblems(relativePath, string(text), declared)
		problems, named = append(problems, found...), named+read
		return nil
	}
	if err := repodoc.WalkRepositoryFiles(root, visit); err != nil {
		return nil, 0, err
	}
	return problems, named, nil
}

// documentTestProblems reports each test the Markdown text of the document at
// relativePath names that declared lacks, and counts the names it read.
func documentTestProblems(relativePath, text string, declared map[string]map[string]bool) ([]string, int) {
	var problems []string
	named := 0
	for i, line := range strings.Split(text, "\n") {
		for _, span := range specdoc.InlineCodeSpans(line) {
			for _, test := range spanTests(renderedSpan(line, span)) {
				if testNamePlaceholders[test.qualifiedName()] != "" {
					continue
				}
				named++
				if test.declaredIn(declared) {
					continue
				}
				which := "no test file"
				if test.packageName != "" {
					which = "no test file of package " + test.packageName
				}
				problems = append(problems, fmt.Sprintf("%s:%d names %q, which %s declares", relativePath, i+1, test.written, which))
			}
		}
	}
	return problems, named
}

// renderedSpan returns span as its line renders it: a table row writes a pipe
// in a span as \|, which renders as the pipe a -run pattern's alternatives are
// split by. Outside a table, \| stays as written.
func renderedSpan(line, span string) string {
	if !tableRow.MatchString(line) {
		return span
	}
	return strings.ReplaceAll(span, `\|`, "|")
}

// spanTests returns each test a span of code names: the span itself where it
// is a test's name alone, or each alternative of a go test command's -run
// pattern that is one. A subtest's pattern, past a slash, is not read, nor is
// an alternative wider than a name, which names no one test.
func spanTests(span string) []namedTest {
	if nameMatch := testNameSpan.FindStringSubmatch(span); nameMatch != nil {
		return []namedTest{{packageName: nameMatch[1], name: nameMatch[2], written: span}}
	}
	var tests []namedTest
	for _, command := range runPattern.FindAllStringSubmatch(span, -1) {
		topLevel, _, _ := strings.Cut(strings.Trim(command[1], `'"`), "/")
		for alternative := range strings.SplitSeq(topLevel, "|") {
			if alternativeMatch := runAlternative.FindStringSubmatch(alternative); alternativeMatch != nil {
				tests = append(tests, namedTest{
					run: regexp.MustCompile(alternative), name: alternativeMatch[1], written: alternative,
				})
			}
		}
	}
	return tests
}

// declaredTests returns the name of every test function the test files under
// root declare, a top-level Test… taking a *testing.T alone, with the names of
// the packages declaring it. An external test package counts as the package it
// tests, the name a document qualifies its tests by.
func declaredTests(root string) (map[string]map[string]bool, error) {
	out := map[string]map[string]bool{}
	err := walkGoFiles(root, func(rel string, _ *token.FileSet, f *ast.File) {
		if !strings.HasSuffix(rel, "_test.go") {
			return
		}
		pkg := strings.TrimSuffix(f.Name.Name, "_test")
		testingNames := importNames(f)["testing"]
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && takesTestingT(fn, testingNames) {
				if out[fn.Name.Name] == nil {
					out[fn.Name.Name] = map[string]bool{}
				}
				out[fn.Name.Name][pkg] = true
			}
		}
	})
	return out, err
}

// takesTestingT reports whether fn is a test function: TestName(t *testing.T),
// with testing written as one of testingNames, the names its file imports the
// package under.
func takesTestingT(fn *ast.FuncDecl, testingNames []string) bool {
	if fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") || fn.Type.Params.NumFields() != 1 {
		return false
	}
	star, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && slices.Contains(testingNames, pkg.Name) && sel.Sel.Name == "T"
}

// TestTestNameProblems_ReportsANameNoTestDeclares plants names in Markdown a
// test declares, a family prefix, a subtest, a placeholder, also under a real
// package, a name inside a longer span or another command's -run, and names
// nothing declares, in a document, a skill and under testdata, each bare,
// qualified by its package, the wrong one and one no file has, and in -run
// patterns: a family's prefix anchored at its end, a span's second command,
// and an escaped pipe in a table row and an indented code block. One test file
// imports testing under another name, one a package sharing only testing's
// name.
func TestTestNameProblems_ReportsANameNoTestDeclares(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeDocFile(t, filepath.Join(root, "a", "a_test.go"),
		"package a\n\nimport \"testing\"\n\nfunc TestReal(t *testing.T) {}\n\n"+
			"func TestFamily_One(t *testing.T) {}\n\nfunc TestFamily_TestFamily(t *testing.T) {}\n\n"+
			"func TestHelper() {}\n")
	writeDocFile(t, filepath.Join(root, "a", "b.go"), "package a\n\nfunc TestNotATest(t *testing.T) {}\n")
	writeDocFile(t, filepath.Join(root, "b", "b_test.go"),
		"package b_test\n\nimport \"testing\"\n\nfunc TestOther(t *testing.T) {}\n")
	writeDocFile(t, filepath.Join(root, "c", "c_test.go"), `package c

import (
	tst "testing"

	"example.com/testing"
)

func TestAliased(t *tst.T) {}

func TestImpostor(t *testing.T) {}
`)
	writeDocFile(t, filepath.Join(root, "GUIDE.md"), "Run `TestReal`, `TestFamily`, `TestReal/sub` and\n"+
		"`TestFunc_Scenario`; `TestGone(t)` is a call, `gotest -run TestGone` no command.\n"+
		"`TestGone` and `TestHelper` and `TestNotATest`.\n"+
		"`a.TestReal`, `a.TestFamily`, `b.TestOther/sub` and `package.TestName`.\n"+
		"`b.TestReal`, `c.TestReal` and `a.TestName`.\n"+
		"`go test ./a -run TestReal`, `go test -run=TestFamily/Sub ./a`, `go test -v --run '^TestOther$'`,\n"+
		"`go test ./a -run '^TestFamily$'`, `go test ./a -run '^TestFamily_One$|^TestFamily'` and `go test ./a -run 'TestFamily$'`.\n"+
		"`go test ./a -run 'TestReal|TestRea|Test.*Wide' -update`, `go test -run \"TestAliased|^TestGone$/^row$\"`,\n"+
		"`go test ./x -run '^TestName$'`, `go test -run '<Test>'`, `go vet ./a && go test ./a -run TestHelper`,\n"+
		"`go test ./a | grep -run TestGone`.\n"+
		"   | A row | `go test ./a -run 'TestGone\\|TestReal'` |\n"+
		"Outside a table `go test ./a -run 'TestGone\\|TestReal'` escapes a pipe.\n"+
		"`cargo test -run TestGone`, `go tests -run TestGone` and `go test ./dry-run TestGone` take no -run.\n"+
		"`go test ./a -run TestReal && go test ./b -run TestGone` runs two commands.\n"+
		"\n    | `go test ./a -run 'TestGone\\|TestReal'` | indents a code block, not a table.\n")
	writeDocFile(t, filepath.Join(root, filepath.FromSlash(repodoc.SkillsTree), "s", "SKILL.md"),
		"`TestReal`, `TestGone` and `go test ./a -run 'TestOther|TestGone'`, `TestGone/sub`.\n")
	writeDocFile(t, filepath.Join(root, "x", "testdata", "fixture.md"), "`TestUnread`\n")
	writeDocFile(t, filepath.Join(root, ".hidden", "h.md"), "`TestUnreadHidden`\n")

	declared, err := declaredTests(root)
	require.NoError(t, err)
	assert.Equal(t, map[string]map[string]bool{
		"TestReal":              {"a": true},
		"TestFamily_One":        {"a": true},
		"TestFamily_TestFamily": {"a": true},
		"TestOther":             {"b": true},
		"TestAliased":           {"c": true},
	}, declared, "a test is recorded under its package, an external test package's under the package it tests, "+
		"and testing is read under the name its file imports it as")

	problems, named, err := testNameProblems(root, declared)
	require.NoError(t, err)
	assert.Equal(t, 35, named, "each name read is counted once")
	assert.Equal(t, []string{
		`GUIDE.md:3 names "TestGone", which no test file declares`,
		`GUIDE.md:3 names "TestHelper", which no test file declares`,
		`GUIDE.md:3 names "TestNotATest", which no test file declares`,
		`GUIDE.md:5 names "b.TestReal", which no test file of package b declares`,
		`GUIDE.md:5 names "c.TestReal", which no test file of package c declares`,
		`GUIDE.md:5 names "a.TestName", which no test file of package a declares`,
		`GUIDE.md:7 names "^TestFamily$", which no test file declares`,
		`GUIDE.md:8 names "TestRea", which no test file declares`,
		`GUIDE.md:8 names "^TestGone$", which no test file declares`,
		`GUIDE.md:9 names "TestHelper", which no test file declares`,
		`GUIDE.md:11 names "TestGone", which no test file declares`,
		`GUIDE.md:14 names "TestGone", which no test file declares`,
		repodoc.SkillsTree + `/s/SKILL.md:1 names "TestGone", which no test file declares`,
		repodoc.SkillsTree + `/s/SKILL.md:1 names "TestGone", which no test file declares`,
		repodoc.SkillsTree + `/s/SKILL.md:1 names "TestGone/sub", which no test file declares`,
	}, problems)

	_, _, err = testNameProblems(filepath.Join(root, "absent"), declared)
	require.ErrorIs(t, err, fs.ErrNotExist)
}
