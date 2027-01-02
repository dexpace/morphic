# Closing issues

Which issues a pull request closes, and how to show each is finished before a report says it is.

## Close only the issues the PR finishes, one keyword each
`closing-keywords`

- **Rule.** On merge, GitHub closes each issue that `close`, `fix` or `resolve`, in any tense and
  case, colon or not, precedes as `#N` or `<owner>/<repo>#N` anywhere in the body
  (`references/closing-issues.md#keyword-before-reference-closes`), and a
  keyword reaches only the reference after it. Write one `Closes #N` line per finished issue,
  narrate other work with other verbs ("landed"), and give a stack landing through one PR every
  child's `Closes #N`: a keyword links only in a PR based on `main`. A sidebar link closes one too
  (`references/closing-issues.md#closing-sidebar-link`).
- **Why.** "closed #907", written about another PR, made #948 claim #907; #1016 wrote a line per
  issue, since a list after one keyword closes its first alone; #464 left its stack's issues open.
- **Probe.** Read each (`references/closing-issues.md#closing-issue-read-whole`), and compare the
  numbers by `references/closing-issues.md#closing-sidebar-link`.

## A keyword directly before a reference closes it, negated or not
`keyword-before-reference-closes`

- **Rule.** A closing keyword directly before `#N`, a colon between them or not, closes `#N`
  however the sentence around it reads: a negation such as "not closed: #N" still closes it. Words
  between the keyword and the reference link nothing. Name an issue left open with another word
  ("left open", "related").
- **Why.** #1900's first body wrote `closed: #1368` inside a negation (`38:closed: #1368`, #1902).
  "fixed here: #299" on #301, "fixed in the loader, not here: #872" on #727 and "closes no issue:
  #2083" on #2132 closed none of them on merge (#2538).
- **Probe.** Run `grep -noiE "${kw:?}"`
  (`references/closing-issues.md#count-closing-issues-by-keyword`) on the body and verify
  `gh pr view <N> --json closingIssuesReferences` lists no unintended issue.

## Count a body's closing issues by every keyword GitHub links
`count-closing-issues-by-keyword`

- **Rule.** Count a body's closing issues by each keyword GitHub links, in a bullet or
  comma-separated list as on its own line:
  `closes() { : "${kw:?}" && grep -oiE "${kw:?}" "$1" | grep -oE '[0-9]+$' | sort -u | wc -l; }`, with
  `kw='(^|[^[:alnum:]_])(close[sd]?|fix(e[sd])?|resolve[sd]?):? +([[:alnum:]_.-]+/[[:alnum:]_.-]+)?#[0-9]+'`.
  A count of lines opening `Closes #` misses the rest, though
  `references/closing-issues.md#closing-keywords` still writes one line per issue.
- **Why.** #2481 merged `Closes #2457, closes #2094, closes #2459.` and closed all three, which
  `grep -c '^Closes #'` counts as one; on #2354's body as #2497 read it, 1 against 75 linked issues
  (#2497).
- **Probe.** `b=$(mktemp) && gh api repos/dexpace/morphic/pulls/2481 --jq .body > "$b" && closes "$b"`
  prints 3, and each issue's `closed_at`
  (`gh api repos/dexpace/morphic/issues/<n> --jq .closed_at`) sits within seconds of the PR's
  `merged_at` (`--jq .merged_at` on the same pull).

## Unlink from the sidebar an issue the PR does not finish
`closing-sidebar-link`

- **Rule.** An issue linked in the PR's Development sidebar closes on merge with no keyword in the
  body. A partly addressed issue is unlinked there as well as left without a keyword.
- **Why.** #1498's body only referenced #604, whose union-branch half it left open, while a sidebar
  link would have closed #604 on its merge (#1658).
- **Probe.** Seconds after each body edit, as the field lags, compare
  `gh pr view <N> --json closingIssuesReferences` with the body's `grep -noiE "${kw:?}"`
  (`references/closing-issues.md#count-closing-issues-by-keyword`). A number only the first lists
  is a sidebar link, removed or given a `Closes` line.

## Read each issue a PR closes whole, and again before saying it closes
`closing-issue-read-whole`

- **Rule.** For each closing issue (keyword or sidebar link,
  `references/closing-issues.md#closing-keywords`), read
  `gh issue view <number or URL> --json state,stateReason,body,comments,updatedAt` when the PR opens
  and again before a report says it closes. A closed issue's closing comment is a recorded decision,
  its reference leaving the body; a comment or body edit is part of the ask; each `## Out of scope`
  item or deferred alternative (`references/closing-issues.md#closing-issue-open-questions`) naming
  pending work goes to an open issue, stated where
  `references/commits-and-prs.md#limitation-stated-where-it-lives` places it.
- **Why.** #1210 kept `Closes #1251` after #1251 closed as not planned, and missed asks in eight
  issues' comments or later edits; closing #1433 would have stated an out-of-scope case nowhere
  (#1210, #1435).
- **Probe.** The report gives each closing issue's `updatedAt` as last read, none newer, then
  `references/closing-issues.md#closing-issue-changes-after-its-commit` and
  `references/closing-issues.md#closing-issue-verified-at-its-site`.

## Meet each comment and body edit a closing issue drew after its settling commit
`closing-issue-changes-after-its-commit`

- **Rule.** For each closing issue, list what changed after the last commit whose message, read
  whole, names it: each comment from `issues/<N>/comments?per_page=100&page=<n>` with a later
  `updated_at`, and the body wherever the issue's `updated_at` is later, diffed against a fetch made
  since the commit, else read whole, as `updated_at` holds the latest change alone. Meet each at a
  named site, as `references/closing-issues.md#closing-issue-verified-at-its-site` asks, or carry it
  to an open issue the body names, and fetch again before reporting it closed.
- **Why.** On #2543, comments on #2438, #2513 and #2564 after their settling commits went unmet;
  a one-line `git log --grep` missed #2517, #2536 and #2537, named on wrapped lines; and #2570's
  comment was edited mid-round (#2584).
- **Probe.** The report lists, per closing issue, each such comment or edit with its verdict.

## Carry every question a closing issue leaves for its own decision
`closing-issue-open-questions`

- **Rule.** A question a closing issue leaves for a decision of its own, out of scope or not, goes
  to an open issue the body names, stated where
  `references/commits-and-prs.md#limitation-stated-where-it-lives` places it, unless the body
  answers it.
- **Why.** #1714 closed #1699 while dropping its open question ("wants its own decision"), which
  round 2 caught and #1716 now holds (#1717). Items phrased as "whether", "a separate question" or
  "filed beside this" passed the grep (#2352), as did an alternative left "for that issue to weigh"
  (#2363); body-only questions reached no rule (#2548).
- **Probe.** Read the issue's `## Out of scope` and `## Direction` sections whole, and
  `gh issue view <N> --json body,comments --jq '.body, .comments[].body' | grep -niE 'decision|decide|whether|own issue|separate|left open|later|beside|apart|alternative|weigh'`;
  each item and hit is matched to an open issue or the body's answer.

## Hold a closing issue's title and Direction to the head
`closing-issue-verified-at-its-site`

- **Rule.** Before a report says a PR closes an issue, read its title against the site it names on
  the head, where a defect it states must now be false, shown by its reproduction where it gives
  one (`references/closing-issues.md#closing-issue-reproduction-reruns`), an imperative done and a
  question answered, and match each step of its Direction to the line meeting it, or say in the
  body why none does.
- **Why.** At 78c30a744, #1522 closed #1294, #1326, #1348, #1362, #1461 and #1495 while the rule
  each named, in its title or its Direction, read as before, the fix sitting in a new rule the old
  one never cited, and dropped #1347's step running the gate steps after a failure (#1522).
- **Probe.** For each closing issue, quote the site its title names, as it reads at the head.
  Then `references/closing-issues.md#closing-issue-cited-in-the-tree`.

## Rewrite what calls a closing issue open or shows its old behaviour
`closing-issue-cited-in-the-tree`

- **Rule.** For each issue the PR closes, `git grep` the head for its number and for the input its
  reproduction writes, and read each hit. A sentence calling the issue open, planned or
  pending, or taking its input as an example of the old behaviour, is rewritten on the branch; a
  test or comment citing it as the reason for a fix stays.
- **Why.** At #1361's 3d7252950, after a round read each closing issue at its site, three documents
  still called #664, #668 and #987 open, one stating a rule the new field contradicted; at
  894da789c, #1647 kept two examples quoting #1309's input, which no number found (#1642).
- **Probe.** Over the closing issues' numbers,
  `git grep -nE '(#|issues/)(<N>|<M>)([^0-9]|$)' -- . ':!*.golden*' ':!docs/ir/version-history.md'`,
  then `git grep -nF '<a line of each reproduction>'`.

## Rerun a closing issue's reproduction on the base and on the head
`closing-issue-reproduction-reruns`

- **Rule.** Where an issue a PR closes reproduces its defect, by a script, an input or a command
  with its output, run it on the PR's base and on its head: the defect shows on the base and not
  on the head, or the report says why not. Reading the site its title names clears a fix
  made at one site of the mechanism while another beside it keeps the defect.
- **Why.** At #1619's 51bcb107, the review setup pinned `main=$(git rev-parse origin/main)` and
  merged `"$main"`, which read as meeting #1590's title, while its first merge still read
  `origin/$base`, `origin/main` itself for a PR on `main`, and #1590's reproduction failed that
  merge as it failed `main`'s (#1627).
- **Probe.** The report quotes each reproduction's output on the base and on the head
  (`references/closing-issues.md#closing-issue-fixed-upstream`).

## Close an issue only when this PR's own diff holds the fix
`closing-issue-fixed-upstream`

- **Rule.** Where a merge into the base, or a stacked base, already fixed an issue listed to close,
  the PR closes it only if its own diff holds the fix. Otherwise drop its `Closes` line, close the
  issue citing the PR that fixed it, and name that PR in the body; the base's reproduction then
  shows the fix, and the report says so.
- **Why.** #2098 carried `Closes` lines for #2011, #2017 and #1856's body case after upstream PRs
  had already landed those fixes (#2129).
- **Probe.** Run the issue's reproduction on the base; if the defect is already gone on the base,
  check `git log` for the commit that fixed it.

## Read an issue's or a list's REST fields by their own names and values
`gh-issue-and-list-fields-in-rest`

- **Rule.** Beside `references/commits-and-prs.md#gh-pr-fields-in-rest`, an issue read over REST
  names its `--json` fields otherwise, and a name it lacks reads as empty, not as an error: `url` is
  `.html_url`, as `.url` is the API's and names `/issues/` for a pull request too; `stateReason` is
  `.state_reason`, `updatedAt` `.updated_at` and `closedAt` `.closed_at`; `state` is `open` or
  `closed`. A pull-request list takes no `state=merged`, which REST ignores to list open ones: read
  `state=closed` and keep those whose `.merged_at` is set.
- **Why.** Through REST, #2543's `.url` named an issue where the number is a pull request,
  `.updatedAt` printed an empty line, and a `state=merged` list held open pull requests (#2543).
- **Probe.** `gh api repos/dexpace/morphic/issues/2543 --jq '[.url, .html_url] | @tsv'` prints
  `/issues/2543` beside `/pull/2543`.
