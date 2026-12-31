// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/keydoc"
	"github.com/dexpace/morphic/ir/irtest"
)

const (
	// namingRuleFile holds the naming rule, from the skill that owns it.
	namingRuleFile = "references/design-rules.md"
	// namingRuleKey is the key of the rule that every name is a domain term.
	namingRuleKey = "every-name-is-a-domain-term"
)

// TestSkills_EachCitesTheNamingRule fails when a skill does not lead to the
// naming rule. An agent loads the skill for its work, not the one for writing
// code, so a rule only that one cites is never met by the others.
func TestSkills_EachCitesTheNamingRule(t *testing.T) {
	t.Parallel()
	skills := filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(keydoc.SkillsTree))
	rules, err := os.ReadFile(filepath.Join(skills, "morphic-designing-code", filepath.FromSlash(namingRuleFile)))
	require.NoError(t, err)
	require.Contains(t, string(rules), "\n`"+namingRuleKey+"`\n", "the naming rule moved or changed its key")

	files, err := filepath.Glob(filepath.Join(skills, "*", skillFileName))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	var uncited []string
	for _, file := range files {
		text, err := os.ReadFile(file)
		require.NoError(t, err)
		if !strings.Contains(string(text), namingRuleFile+"#"+namingRuleKey+"`") {
			uncited = append(uncited, path.Join(keydoc.SkillsTree, filepath.Base(filepath.Dir(file)), skillFileName))
		}
	}
	assert.Empty(t, uncited, "each skill cites %s#%s beside the names its work makes", namingRuleFile, namingRuleKey)
}
