// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/keydoc"
	"github.com/dexpace/morphic/ir/irtest"
)

const (
	// namingRuleSkill is the skill whose reference holds the naming rule.
	namingRuleSkill = "morphic-designing-code"
	// namingRuleFile holds the rule, from namingRuleSkill's directory.
	namingRuleFile = "references/design-rules.md"
	// namingRuleKey is the key of the rule that every name is a domain term.
	namingRuleKey = "every-name-is-a-domain-term"
)

// TestSkills_EachCitesTheNamingRule fails when a skill does not cite the naming
// rule by the path that leads to it. An agent loads the skill for its work, not
// the one for writing code, so a rule only that one cites is never met by the
// others.
func TestSkills_EachCitesTheNamingRule(t *testing.T) {
	t.Parallel()
	skills := filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(keydoc.SkillsTree))
	rules, err := os.ReadFile(filepath.Join(skills, namingRuleSkill, filepath.FromSlash(namingRuleFile)))
	require.NoError(t, err)
	declared := slices.Contains(strings.Split(string(rules), "\n"), "`"+namingRuleKey+"`")
	require.True(t, declared, "%s declares no rule %s", namingRuleFile, namingRuleKey)

	files, err := filepath.Glob(filepath.Join(skills, "*", skillFileName))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	var missingCitation []string
	for _, file := range files {
		text, err := os.ReadFile(file)
		require.NoError(t, err)
		skill := filepath.Base(filepath.Dir(file))
		if !strings.Contains(string(text), namingRuleCitation(skill)) {
			missingCitation = append(missingCitation, path.Join(keydoc.SkillsTree, skill, skillFileName))
		}
	}
	assert.Empty(t, missingCitation, "each cites %s", namingRuleCitation(""))
}

// namingRuleCitation returns the code span in which skill cites the naming
// rule: from its own directory in the skill that holds it, and from the
// repository's root in any other.
func namingRuleCitation(skill string) string {
	rule := namingRuleFile + "#" + namingRuleKey
	if skill != namingRuleSkill {
		rule = path.Join(keydoc.SkillsTree, namingRuleSkill, rule)
	}
	return "`" + rule + "`"
}
