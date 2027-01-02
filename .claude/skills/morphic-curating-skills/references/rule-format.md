# Rule format

A rule stays within 150 words by `wc -w`, heading and key included, or becomes two, the first
citing the second. A cut made to fit the cap never drops a fact the rule's Probe needs or anything
a closing issue asked for, such as a platform's spelling, a step or an option.
`.claude/skills/morphic-reviewing-prs/references/claims-and-process.md#cut-against-mains-words`
checks a cut for what `main`'s words held, and
`.claude/skills/morphic-shipping-prs/references/closing-issues.md#closing-issue-verified-at-its-site`
for each step a closing issue's Direction asks. No narrative, dates or first person, and no count a
command beside it does not derive, bar a Why's evidence, measured as the Probe asks. That evidence
is pinned by an issue, a merged PR or a revision
(`references/rule-format.md#pin-a-revision-where-it-stays`), never by a claim resting on an open
PR's moving head. A Why may name an open PR as its evidence's source when the pin is durable; the
PR adding the citation is such a pin, merged by the time the citation lands. Whether a Probe
quoting what a command prints names the revision it held at is #2544's question.
`gh pr view <N> --json state --jq .state` prints a cited PR's `OPEN`, `CLOSED` or `MERGED`. Cite a
rule as `references/<file>.md#<key>`, from another skill by its full path.

A heading or key a change writes names the rule's subject in one phrase, and the Rule alone says
what to do (`.claude/skills/morphic-designing-code/references/design-rules.md#domain-terminology`).
A key the change leaves as it was stays, whatever its heading becomes, as other files cite it.

## Pin a revision to `main` or to the PR whose head holds it
`pin-a-revision-where-it-stays`

- **Rule.** A revision a Why, a Probe or a document cites is on `main`, or is named with the PR
  whose head holds it (#N's `<sha>`): after a squash merge only `pull/<N>/head` reaches a branch's
  commits, an open PR's head there too.
- **Why.** Skills cited revisions of open and squashed PRs, such as #1340's `4cb221a80`, naming no
  PR holding them (#2379, #2498).
- **Probe.** `git merge-base --is-ancestor <sha> origin/main; echo $?` prints 0 for a revision on
  `main`. Off it, `gh api 'repos/{owner}/{repo}/commits/<sha>/pulls?per_page=100' --jq '.[].number'` lists the
  PRs holding it, the cited #N among them, and
  `git fetch -q origin pull/<N>/head && git merge-base --is-ancestor <sha> FETCH_HEAD; echo $?`
  prints 0. Either check prints 1 outside it, 128 for a hash the clone lacks; the API call exits 1
  for one GitHub lacks.

## Hold a rule's heading and key to its Rule's scope after every edit to either
`heading-matches-the-rule`

- **Rule.** After every edit to a rule's heading, key or Rule, hold the heading, and a key the change
  writes, to the Rule's scope: its subject covers each actor, moment and case the Rule does. Neither
  may be narrower, sending a reader past the rule, or wider, sending one for a case it lacks. No
  lint judges scope; author and reviewer do.
- **Why.** Headings disagreed with their Rule in #1338, #1510 and #2379, which headed
  `.claude/skills/morphic-planning-work/references/large-changes.md#re-search-the-tracker-before-the-build`
  for a design reviewed over days while its Rule asked before every build (#2402).
- **Probe.** `git diff -U20 origin/main...HEAD -- .claude/skills | grep -E -A1 '^[-+ ](## |- \*\*Rule\.)'`
  prints each heading and key near a change beside its Rule's opening; with #2379's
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

## Domain-terminology citation
`domain-terminology-citation`

- **Rule.** Each `SKILL.md`, a new one included, cites
  `.claude/skills/morphic-designing-code/references/design-rules.md#domain-terminology` where its
  work makes or judges a name, saying which names those are, as an agent loads the skill for its
  work and not the one for writing code.
- **Why.** #2534 made the naming rule strict, but at `dafb5a081` only `morphic-designing-code`'s
  `SKILL.md` cited it, so the skills for planning, testing and shipping led to none.
- **Probe.** `go test ./internal/archtest -run TestSkills_DomainTerminologyCitation` names each
  `SKILL.md` lacking the citation.
