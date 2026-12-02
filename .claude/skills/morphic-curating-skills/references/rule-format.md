# Rule format

A rule stays within 150 words by `wc -w`, heading and key included, or becomes two, the first
citing the second. A cut made to fit the cap never drops a fact the rule's Probe needs or anything
a closing issue asked for, such as a platform's spelling, a step or an option.
`.claude/skills/morphic-reviewing-prs/references/claims-and-process.md#cut-against-mains-words`
checks a cut for what `main`'s words held, and
`.claude/skills/morphic-shipping-prs/references/closing-issues.md#closing-issue-met-at-its-site`
for each step a closing issue's Direction asks. No narrative, dates or first person, and no count a
command beside it does not derive, bar a Why's evidence, measured as the Probe asks and pinned by an
issue, a merged PR or a revision, never an open PR. A Why may cite the PR that adds the citation,
when that PR's own work showed the failure: the citation lands only if that PR merges, so by then
it cites a merged PR. `gh pr view <N> --json state --jq .state` prints `OPEN` or `CLOSED` for an
unmerged PR. Cite a rule as `references/<file>.md#<key>`, from another skill by its full path;
after an edit, its heading follows its Rule (`references/rule-format.md#heading-matches-the-rule`)
and a citation or topic line still reaches it (`references/rule-format.md#each-rule-is-routed`).

## Hold a rule's heading and key to its Rule's scope after every edit to either
`heading-matches-the-rule`

- **Rule.** After every edit to a rule's heading or key, or to its Rule, read the heading and key
  against the Rule's scope: who acts, when, and which cases. Neither may be narrower, sending a
  reader past the rule, or wider, sending one to it for a case it does not cover. No lint judges
  scope: the author reads it, and the reviewer.
- **Why.** Headings disagreed with their Rule in #1338, #1510 and #2379, which headed
  `.claude/skills/morphic-planning-work/references/large-changes.md#re-search-the-tracker-before-the-build`
  for a design reviewed over days while its Rule asked before every build (#2402).
- **Probe.** `git diff -U20 origin/main...HEAD -- .claude/skills | grep -E -A1 '^[-+ ](## |- \*\*Rule\.)'`
  prints each heading and key near a change beside its Rule's opening; with
  `67bbcf87a` for `HEAD`, that heading beside "Right before the build starts".

## Route each rule a change adds, moves or rewords, and keep each topic line it shortens whole
`each-rule-is-routed`

- **Rule.** Each rule a change adds, moves or rewords is reached by a citation, or by the topics
  its file's line in its `SKILL.md` gives (under References in most skills). A topic line a change
  shortens still covers every rule its file holds. The skills lint checks that each citation names
  a rule, not that each rule is named.
- **Why.** #2379 cut topics from three References lines whose files still held the rules, and
  added `.claude/skills/morphic-verifying-changes/references/differentials.md#memo-across-charged-walks`
  cited from nowhere and outside its file's topics (#2406).
- **Probe.** For each such key,
  `git grep -n -F '#<key>' -- .claude CLAUDE.md AGENTS.md CONTRIBUTING.md docs` lists its
  citations; with none, read its file's topic line. `grep -n '^## ' <file>` lists the rules a
  shortened line must still cover.
