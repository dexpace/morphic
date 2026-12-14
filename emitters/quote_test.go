// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
)

// unprintable is a rune quoting escapes to its widest form, \U0010fffd: one
// past U+FFFF that strconv does not count printable.
const unprintable = "\U0010FFFD"

// maxQuotedBytes is the most bytes one quote quoteBounded writes: quotation
// marks around 64 runes, each escaped at worst as \U0010ffff is.
const maxQuotedBytes = len(`""`) + 64*len(`\U0010ffff`)

// quotesPerBreach is the most quotes one breach message carries. Four forms
// carry three. A code, a key or a successor breaking the key grammar is
// quoted beside the segment and the character it holds, around checkSegment
// in key.go. A path the tree in paths.go refuses for a node already there is
// quoted beside the segment and that node's spelling, and one breaking a rule
// of pathfold.Portable beside the segment and the character or device name
// Portable's error quotes. A path whose header line does not hold the marker
// is quoted beside its placement and GeneratedMarker, in header.go. Every
// other form quotes fewer.
const quotesPerBreach = 3

// breachWordsBytes is room for what a breach writes beside its quotes: the
// call, the key go every test registers, indices, the rule and ErrContract's
// text. A key is written bare and no rule caps its length, so the bound holds
// for a key of a test's length alone.
const breachWordsBytes = 300

// maxBreachLength bounds, in bytes, a breach's message whatever the length of
// what the target wrote: its words and at most quotesPerBreach quotes, each
// at most maxQuotedBytes. A panic's text is barrier's to bound, at 4 KiB, so
// a row's panic says little.
const maxBreachLength = breachWordsBytes + quotesPerBreach*maxQuotedBytes

// TestQuoteBounded_CutsAtSixtyFourRunes holds the one quote the package
// writes to the first 64 runes of what it quotes, counted in runes and not
// bytes, and to the whole of a shorter string.
func TestQuoteBounded_CutsAtSixtyFourRunes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "a short string", text: "go", want: `"go"`},
		{name: "a thousand ASCII runes", text: strings.Repeat("a", 1000), want: `"` + strings.Repeat("a", 64) + `"`},
		{name: "a thousand two-byte runes", text: strings.Repeat("é", 1000), want: `"` + strings.Repeat("é", 64) + `"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, emitters.QuoteBounded(tc.text))
		})
	}
}

// TestQuoteBounded_WritesAtMostMaxQuotedBytes holds every quote of a
// thousand runes to maxQuotedBytes, for each form quoting writes a rune in:
// as it is, at up to four bytes, and escaped as \x, \u and \U. The widest
// reaches it exactly, so the bound is the worst case and no looser.
func TestQuoteBounded_WritesAtMostMaxQuotedBytes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		rune  string
		bytes int
	}{
		{name: "a four-byte printable rune", rune: "\U0001F600", bytes: 4},
		{name: "a byte that is not UTF-8", rune: "\xff", bytes: len(`\xff`)},
		{name: "a control character", rune: "\x00", bytes: len(`\x00`)},
		{name: "an unprintable rune below U+FFFF", rune: "\u0085", bytes: len(`\u0085`)},
		{name: "an unprintable rune past U+FFFF", rune: unprintable, bytes: len(`\U0010fffd`)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			quoted := emitters.QuoteBounded(strings.Repeat(tc.rune, 1000))

			assert.Len(t, quoted, len(`""`)+64*tc.bytes)
			assert.LessOrEqual(t, len(quoted), maxQuotedBytes)
		})
	}
	assert.Len(t, emitters.QuoteBounded(strings.Repeat(unprintable, 1000)), maxQuotedBytes,
		"the widest quote is not the bound")
}

// TestSources_QuoteOnlyThroughQuoteBounded reads every non-test Go file of
// package emitters and refuses each way its source spells a quote outside
// quoteBounded: a format verb that quotes, and a call of a strconv or jsontext
// function quoting a string. An unbounded quote lets a target's string size
// the message, and a bound written at each site is one a site can drop.
// quoteBounded's own quote is found exactly once, so moving it is noticed. It
// cannot see a verb built by concatenation, such as "%"+"q", nor text inside
// another package's error it wraps: the target's own, and a
// barrier.PanicError, which barrier bounds.
func TestSources_QuoteOnlyThroughQuoteBounded(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	fset := token.NewFileSet()
	var read int
	var exempt, found []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		read++
		quoters, dotted := quotingImports(t, file)
		for _, spec := range dotted {
			found = append(found, fset.Position(spec.Pos()).String())
		}
		for _, decl := range file.Decls {
			if function, ok := decl.(*ast.FuncDecl); ok && function.Recv == nil && function.Name.Name == "quoteBounded" {
				exempt = append(exempt, quotingSites(t, fset, decl, quoters)...)
				continue
			}
			found = append(found, quotingSites(t, fset, decl, quoters)...)
		}
	}
	require.NotZero(t, read, "no source file was read")
	assert.Len(t, exempt, 1, "quoteBounded's own quote is not found once: %v", exempt)
	assert.Empty(t, found, "a quote outside quoteBounded")
}

// TestQuotes_MatchesEachVerbThatQuotes holds the sweep's verb matcher to its
// breadth: %q under each flag, width, precision and argument index, and %#v,
// which quotes a string; and not %%q, a percent sign and a letter.
func TestQuotes_MatchesEachVerbThatQuotes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		format string
		quotes bool
	}{
		{format: "%q", quotes: true},
		{format: "%.64q", quotes: true},
		{format: "%5q", quotes: true},
		{format: "%-q", quotes: true},
		{format: "%*q", quotes: true},
		{format: "%[1]q", quotes: true},
		{format: "%#v", quotes: true},
		{format: "%%q", quotes: false},
	}
	for _, tc := range tests {
		t.Run(tc.format, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.quotes, quotes(tc.format))
		})
	}
}

// quotingVerb matches a format verb that quotes: %q in any of its forms, and
// %#v, which quotes a string.
var quotingVerb = regexp.MustCompile(`%(?:[-+# 0-9.*\[\]]*q|[-+ 0-9.*\[\]]*#[-+# 0-9.*\[\]]*v)`)

// quotes reports whether format holds a verb that quotes, once each %% is
// taken out.
func quotes(format string) bool {
	return quotingVerb.MatchString(strings.ReplaceAll(format, "%%", ""))
}

// quotingPackage returns the name a package declares for itself where its
// functions named Quote… or AppendQuote… quote a string, and whether path is
// one such package.
func quotingPackage(path string) (string, bool) {
	switch path {
	case "strconv":
		return "strconv", true
	case "encoding/json/jsontext":
		return "jsontext", true
	default:
		return "", false
	}
}

// quotingImports returns the name file imports each quoting package under,
// and the import specs that dot-import one, whose functions no selector names.
func quotingImports(t *testing.T, file *ast.File) (map[string]bool, []*ast.ImportSpec) {
	t.Helper()
	names := make(map[string]bool)
	var dotted []*ast.ImportSpec
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		require.NoError(t, err)
		name, quoting := quotingPackage(path)
		if !quoting {
			continue
		}
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "." {
			dotted = append(dotted, spec)
		}
		names[name] = true
	}
	return names, dotted
}

// quotingSites returns the position of each quote under node: a string
// literal holding a verb that quotes, and a selector naming a function
// Quote… or AppendQuote… of a package quoters names.
func quotingSites(t *testing.T, fset *token.FileSet, node ast.Node, quoters map[string]bool) []string {
	t.Helper()
	var positions []string
	ast.Inspect(node, func(visited ast.Node) bool {
		switch visited := visited.(type) {
		case *ast.BasicLit:
			if visited.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(visited.Value)
			require.NoError(t, err)
			if quotes(text) {
				positions = append(positions, fset.Position(visited.Pos()).String())
			}
		case *ast.SelectorExpr:
			base, ok := visited.X.(*ast.Ident)
			name := visited.Sel.Name
			if ok && quoters[base.Name] && (strings.HasPrefix(name, "Quote") || strings.HasPrefix(name, "AppendQuote")) {
				positions = append(positions, fset.Position(visited.Pos()).String())
			}
		default:
		}
		return true
	})
	return positions
}
