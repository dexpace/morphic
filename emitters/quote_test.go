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

// TestSources_QuoteOnlyThroughQuoteBounded reads every non-test Go file of
// package emitters and refuses each string literal holding a format verb that
// quotes, %q in any of its forms, outside quoteBounded: a quote no bound
// holds lets a target's string size the message, and a bound written at each
// site is one a site can drop. quoteBounded's own verb is found exactly once,
// so moving it is noticed. A verb built by concatenation is not seen.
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
		for _, decl := range file.Decls {
			if function, ok := decl.(*ast.FuncDecl); ok && function.Recv == nil && function.Name.Name == "quoteBounded" {
				exempt = append(exempt, quotingLiterals(t, fset, decl)...)
				continue
			}
			found = append(found, quotingLiterals(t, fset, decl)...)
		}
	}
	require.NotZero(t, read, "no source file was read")
	assert.Len(t, exempt, 1, "quoteBounded's own verb is not found once: %v", exempt)
	assert.Empty(t, found, "a verb that quotes outside quoteBounded")
}

// quoting matches a format verb that quotes, as %q, %.64q or %[1]q do, once
// each %% is taken out.
var quoting = regexp.MustCompile(`%[-+# 0-9.*\[\]]*q`)

// quotingLiterals returns the position of each string literal under node
// holding a format verb that quotes.
func quotingLiterals(t *testing.T, fset *token.FileSet, node ast.Node) []string {
	t.Helper()
	var positions []string
	ast.Inspect(node, func(visited ast.Node) bool {
		literal, ok := visited.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return true
		}
		text, err := strconv.Unquote(literal.Value)
		require.NoError(t, err)
		if quoting.MatchString(strings.ReplaceAll(text, "%%", "")) {
			positions = append(positions, fset.Position(literal.Pos()).String())
		}
		return true
	})
	return positions
}
