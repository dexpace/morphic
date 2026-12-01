# Rule format

A rule stays within 150 words by `wc -w`, heading and key included, or becomes two, the first
citing the second. A cut made to fit the cap never drops a fact the rule's Probe needs or anything
a closing issue asked for, such as a platform's spelling, a step or an option.
`.claude/skills/morphic-reviewing-prs/references/claims-and-process.md#cut-against-mains-words`
checks a cut for what `main`'s words held, and
`.claude/skills/morphic-shipping-prs/references/closing-issues.md#closing-issue-met-at-its-site`
for each step a closing issue's Direction asks. No narrative, dates or first person, and no count a
command beside it does not derive, bar a Why's evidence, measured as the Probe asks and pinned by an
issue, a merged PR or a revision, never an open PR. A Why may cite the PR that adds its rule, when
that PR's own work showed the failure: the rule lands only if that PR merges, so by then it is a
merged PR.
`gh api 'repos/{owner}/{repo}/issues/<N>' --jq 'select(.pull_request) | .pull_request.merged_at // .state'`
prints `open` or `closed` for an unmerged PR, which pins nothing but the rule it adds. Cite a rule
as `references/<file>.md#<key>`, from another skill by its full path.
