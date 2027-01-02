// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/repodoc"
	"github.com/dexpace/morphic/internal/specdoc"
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
	problems, err := terminologyCitationProblems(irtest.RepoRoot(t))
	require.NoError(t, err)
	for _, problem := range problems {
		t.Error(problem)
	}
}

// terminologyCitationProblems returns what keeps the skills of the tree at root
// from leading an agent to the rule on domain terminology: a file that does not
// declare it, each skill citing it by no path that leads there, and a tree with
// no skill to read.
func terminologyCitationProblems(root string) ([]string, error) {
	skills := filepath.Join(root, filepath.FromSlash(repodoc.SkillsTree))
	var problems []string
	ruleFile := filepath.Join(skills, terminologyRuleSkill, filepath.FromSlash(terminologyRuleFile))
	ruleText, err := os.ReadFile(ruleFile)
	if err != nil {
		return nil, err
	}
	if !declaresRule(string(ruleText), terminologyRuleKey) {
		problems = append(problems, fmt.Sprintf("%s declares no rule %s", repodoc.Rel(root, ruleFile), terminologyRuleKey))
	}

	// ReadDir, not Glob: a checkout's path may hold a pattern's characters.
	entries, err := os.ReadDir(skills)
	if err != nil {
		return nil, err
	}
	read := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		file := filepath.Join(skills, entry.Name(), skillFileName)
		text, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		read++
		if citation := terminologyRuleCitation(entry.Name()); !citesInProse(string(text), citation) {
			problems = append(problems, fmt.Sprintf("%s cites no `%s`", repodoc.Rel(root, file), citation))
		}
	}
	if read == 0 {
		problems = append(problems, repodoc.SkillsTree+" holds no skill")
	}
	return problems, nil
}

// terminologyRuleCitation returns the path by which skill cites the rule: from
// its own directory in the skill that holds it, and from the repository's root
// in any other.
func terminologyRuleCitation(skill string) string {
	rule := terminologyRuleFile + "#" + terminologyRuleKey
	if skill != terminologyRuleSkill {
		rule = path.Join(repodoc.SkillsTree, terminologyRuleSkill, rule)
	}
	return rule
}

// declaresRule reports whether a skill's reference declares the rule key: on a
// line of its own beneath the rule's heading, outside fenced code.
func declaresRule(text, key string) bool {
	lines := proseLines(withUnixNewlines(text))
	at := slices.Index(lines, "`"+key+"`")
	return at > 0 && strings.HasPrefix(lines[at-1], "## ")
}

// citesInProse reports whether a skill file's body holds citation as a span of
// code, outside its frontmatter and fenced code.
func citesInProse(text, citation string) bool {
	return slices.ContainsFunc(proseLines(skillBody(withUnixNewlines(text))), func(line string) bool {
		return slices.Contains(specdoc.InlineCodeSpans(line), citation)
	})
}

// skillBody returns a skill file's text after its frontmatter, or the whole of
// it where it opens with none.
func skillBody(text string) string {
	frontmatter, opened := strings.CutPrefix(text, "---\n")
	if !opened {
		return text
	}
	_, body, closed := strings.Cut(frontmatter, "\n---\n")
	if !closed {
		return text
	}
	return body
}

// withUnixNewlines returns text as a checkout that converts no line ending holds
// it.
func withUnixNewlines(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func TestTerminologyCitationProblems(t *testing.T) {
	t.Parallel()
	const (
		owner        = ".claude/skills/morphic-designing-code/SKILL.md"
		other        = ".claude/skills/other/SKILL.md"
		ruleDocument = ".claude/skills/morphic-designing-code/references/design-rules.md"
		declared     = "# Rules\n\n## Domain terminology\n`domain-terminology`\n\n- **Rule.** A name is a term.\n"
		local        = "`references/design-rules.md#domain-terminology`"
		full         = "`" + ruleDocument + "#domain-terminology`"
		header       = "---\nname: other\n---\n\n"
	)
	lacksOwner := owner + " cites no " + local
	lacksOther := other + " cites no " + full
	undeclared := ruleDocument + " declares no rule domain-terminology"

	for _, tc := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{name: "each skill's own path"},
		{name: "Windows line endings", files: map[string]string{
			ruleDocument: strings.ReplaceAll(declared, "\n", "\r\n"),
			other:        strings.ReplaceAll(header+"By "+full+".\n", "\n", "\r\n"),
		}},
		{name: "skill file with no frontmatter", files: map[string]string{other: "By " + full + ".\n"}},
		{name: "missing citation", files: map[string]string{other: header + "Names.\n"}, want: []string{lacksOther}},
		{name: "local path in another skill", files: map[string]string{other: header + local + "\n"}, want: []string{lacksOther}},
		{name: "full path in the owning skill", files: map[string]string{owner: header + full + "\n"}, want: []string{lacksOwner}},
		{name: "citation outside a code span", files: map[string]string{other: header + strings.Trim(full, "`") + "\n"}, want: []string{lacksOther}},
		{name: "citation in fenced code", files: map[string]string{other: header + "```markdown\n" + full + "\n```\n"}, want: []string{lacksOther}},
		{name: "citation in frontmatter", files: map[string]string{other: "---\nname: other # " + full + "\n---\n\nNames.\n"}, want: []string{lacksOther}},
		{name: "another rule's key", files: map[string]string{ruleDocument: "## Domain terminology\n`terminology`\n"}, want: []string{undeclared}},
		{name: "key in fenced code", files: map[string]string{ruleDocument: "```markdown\n" + declared + "```\n"}, want: []string{undeclared}},
		{name: "key beneath no heading", files: map[string]string{ruleDocument: "# Rules\n\n`domain-terminology`\n"}, want: []string{undeclared}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// A checkout's path may hold a pattern's characters.
			root := filepath.Join(t.TempDir(), "checkout[1]")
			files := map[string]string{
				ruleDocument: declared, owner: header + "By " + local + ".\n", other: header + "By " + full + ".\n",
				".claude/skills/.gitignore": "*.pyc\n", ".claude/skills/drafts/notes.md": "No skill.\n",
			}
			maps.Copy(files, tc.files)
			writeSkillTree(t, root, files)
			problems, err := terminologyCitationProblems(root)
			require.NoError(t, err)
			assert.Equal(t, tc.want, problems)
		})
	}
}

func TestTerminologyCitationProblems_TreeWithNoSkill(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	_, err := terminologyCitationProblems(root)
	require.ErrorIs(t, err, fs.ErrNotExist)

	writeSkillTree(t, root, map[string]string{
		repodoc.SkillsTree + "/" + terminologyRuleSkill + "/" + terminologyRuleFile: "## Domain terminology\n`domain-terminology`\n",
	})
	problems, err := terminologyCitationProblems(root)
	require.NoError(t, err)
	assert.Equal(t, []string{repodoc.SkillsTree + " holds no skill"}, problems)
}

// writeSkillTree writes each file, named from root, with its text.
func writeSkillTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o750))
		require.NoError(t, os.WriteFile(file, []byte(text), 0o600))
	}
}
