// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestCharacterNamesVersion1_HoldTheDocumentsTable reads version 1's table from
// naming.md, which states it, so the document and the code hold one copy each.
func TestCharacterNamesVersion1_HoldTheDocumentsTable(t *testing.T) {
	t.Parallel()
	document, err := os.ReadFile(filepath.Join(irtest.RepoRoot(t), "docs", "emitters", "refine", "naming.md"))
	require.NoError(t, err)
	if diff := cmp.Diff(documentedCharacterNames(t, string(document)), naming.CharacterNamesVersion1()); diff != "" {
		t.Errorf("version 1's character names differ from naming.md's (-document +code):\n%s", diff)
	}
}

// documentedCharacterNames reads the text block under naming.md's heading on
// names with no words as pairs of a sequence and its words, a code point
// written U+XXXX standing for itself.
func documentedCharacterNames(t *testing.T, document string) naming.CharacterNames {
	t.Helper()
	_, section, found := strings.Cut(document, "## A name with no words takes its characters' names")
	require.True(t, found, "naming.md holds the section")
	_, block, found := strings.Cut(section, "```text\n")
	require.True(t, found, "the section holds a text block")
	block, _, found = strings.Cut(block, "```")
	require.True(t, found, "the text block ends")
	fields := strings.Fields(block)
	require.Zero(t, len(fields)%2, "the block holds pairs")
	names := naming.CharacterNames{}
	for i := 0; i < len(fields); i += 2 {
		sequence := fields[i]
		if code, isCodePoint := strings.CutPrefix(sequence, "U+"); isCodePoint {
			value, err := strconv.ParseUint(code, 16, 32)
			require.NoError(t, err, "%q is a code point", sequence)
			sequence = string(rune(value))
		}
		require.NotContains(t, names, sequence, "naming.md names %q twice", sequence)
		names[sequence] = fields[i+1]
	}
	return names
}

func TestCharacterNamesVersion1_IsANewMapEachCall(t *testing.T) {
	t.Parallel()
	first := naming.CharacterNamesVersion1()
	first["="] = "other"
	assert.Equal(t, "equal", naming.CharacterNamesVersion1()["="])
}

func TestCharacterNamesVersion1_PassesItsOwnCheck(t *testing.T) {
	t.Parallel()
	_, err := naming.NewTables(nil, naming.CharacterNamesVersion1(), caseTables(t))
	assert.NoError(t, err)
}
