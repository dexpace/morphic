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
	// terminologyRuleSkill is the skill whose reference holds the rule on domain
	// terminology.
	terminologyRuleSkill = "morphic-designing-code"
	// terminologyRuleFile holds the rule, from terminologyRuleSkill's directory.
	terminologyRuleFile = "references/design-rules.md"
	// terminologyRuleKey is the rule's key.
	terminologyRuleKey = "domain-terminology"
)

// TestSkills_DomainTerminologyCitation fails when a skill does not cite the rule
// on domain terminology by the path that leads to it. An agent loads the skill
// for its work, not the one for writing code, so a rule only that one cites is
// never met by the others.
func TestSkills_DomainTerminologyCitation(t *testing.T) {
	t.Parallel()
	skills := filepath.Join(irtest.RepoRoot(t), filepath.FromSlash(keydoc.SkillsTree))
	rules, err := os.ReadFile(filepath.Join(skills, terminologyRuleSkill, filepath.FromSlash(terminologyRuleFile)))
	require.NoError(t, err)
	declared := slices.Contains(strings.Split(string(rules), "\n"), "`"+terminologyRuleKey+"`")
	require.True(t, declared, "%s declares no rule %s", terminologyRuleFile, terminologyRuleKey)

	files, err := filepath.Glob(filepath.Join(skills, "*", skillFileName))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	var missingCitation []string
	for _, file := range files {
		text, err := os.ReadFile(file)
		require.NoError(t, err)
		skill := filepath.Base(filepath.Dir(file))
		if !strings.Contains(string(text), terminologyRuleCitation(skill)) {
			file := path.Join(keydoc.SkillsTree, skill, skillFileName)
			missingCitation = append(missingCitation, file+" cites no "+terminologyRuleCitation(skill))
		}
	}
	assert.Empty(t, missingCitation)
}

// terminologyRuleCitation returns the code span in which skill cites the rule:
// from its own directory in the skill that holds it, and from the repository's
// root in any other.
func terminologyRuleCitation(skill string) string {
	rule := terminologyRuleFile + "#" + terminologyRuleKey
	if skill != terminologyRuleSkill {
		rule = path.Join(keydoc.SkillsTree, terminologyRuleSkill, rule)
	}
	return "`" + rule + "`"
}
