# Commits, PR text and scope

How to meet `CLAUDE.md`'s commit, PR and tracker rules, which no gate step reads.

## State a deliberate limitation at the code or rule that has it
`limitation-stated-where-it-lives`

- **Rule.** A limit left out of scope, a library limitation relied on, a known defect whose
  reproducer is removed, or a part of an issue declined is stated in a comment at the function or
  call that has it, or in the skill rule prescribing the mechanism, naming its tracking issue
  (`references/commits-and-prs.md#limitation-searched-on-what-it-names`), and in the PR body, in the
  same commit. A partly addressed issue is referenced, not closed.
- **Why.** Readers reach the code first; a limitation recorded only in a PR body, commit or tracker
  is invisible to whoever next edits that function (#239, #270). A skill rule named one of two
  gaps its PR body recorded (#1153).
- **Probe.** Quote, from where the Rule places it, the sentence stating each limitation the body or
  commits state; an issue number alone is none.

## Search the tracker on what a limitation names
`limitation-searched-on-what-it-names`

- **Rule.** Search for each limitation a body states on the tool or behaviour it names, not on the
  construct the change decides, and have it cite what turns up or say no issue exists. An issue it
  names takes `references/commits-and-prs.md#limitation-names-a-filed-issue`.
- **Why.** A gap in `--explain` read as a decision while #693 tracked it, which searches on the
  construct do not return (#1191).
- **Probe.** List each limitation beside its
  `gh issue list --state all --limit 1000 --search "<tool or behaviour>"`.

## Name a limitation's issue by a number the tracker holds
`limitation-names-a-filed-issue`

- **Rule.** Each issue a stated limitation names is `#` and digits, filed before the push. A
  placeholder for one still to file is filed first, and its number replaces it in the
  comment, the rule and the body.
- **Why.** #1498 named `#NEW-CATCHALL` in a doc comment, a normative Status line and its body, and
  six days on no such issue existed, every check green: `TestDocuments_LinksResolve` reads no `#`
  before letters (#1659).
- **Probe.** `gh issue view <N> --json url --jq .url` prints an `/issues/` URL for each issue a
  limitation names, where a pull request's number prints `/pull/`, and the push checklist's `cs`
  grep prints no `#` before capitals.

## Hold every commit subject, PR title and body to the message rules
`commit-and-pr-message-form`

- **Rule.** Every commit subject and the PR title are imperative Conventional Commits with no final
  period, within 72 characters counting the ` (#N)` a squash appends to the title and a branch's one
  commit, landing under its subject. A breaking commit carries `!` and explains the break in its
  body. No text carries attribution or session artifacts
  (`references/commits-and-prs.md#harness-attribution-yields`). No CI checks these (#1417).
- **Why.** Over-length and prose subjects land via squash, unfixable without rewriting a pushed
  branch; a break the title alone marks is invisible in branch history (#834, #157). A one-commit
  branch landed at 73 (#1232); a replaced subject was measured with the number (#1345).
- **Probe.** The push checklist; on an open PR,
  `python3.14 .claude/skills/morphic-shipping-prs/scripts/subjects.py --base origin/<base> --pushed origin/<branch> N "$(gh pr view N --json title --jq .title)"`
  and its artifact greps.

## Read a branch's own commits against the branch it targets
`own-commits-against-the-base`

- **Rule.** A branch's own subjects are those on its first-parent line that neither `origin/main`
  nor the branch it targets reaches, merges left out, as `subjects.py --base origin/<base>` reads
  them; its artifact grep reads every commit those two lack, merges included, as a default squash
  pastes them. A branch that left a stack also passes its former base's tip as a `--base`; the
  artifact grep does not.
- **Why.** Reading `origin/main..HEAD`, the checklist flagged a base PR's subject over the cap
  under a stacked PR's number (#1332), and a branch that left a stack read 55 commits as its own,
  of which 7 were (#1351), and one started on a moved `main` read `main`'s commits as its own
  (#1522 at b4795b61a).
- **Probe.** `git rev-list --count --first-parent --no-merges HEAD --not origin/main origin/<base>`
  matches the count `subjects.py` prints.

## Refuse what lands or a push adds, and disclose a pushed subject breaking the rules
`pushed-subject-is-disclosed`

- **Rule.** The push checklist passes the branch as pushed, `subjects.py --pushed origin/<branch>`,
  and a review the head it fetched. `subjects.py` counts its commits as the branch's own
  (`references/commits-and-prs.md#own-commits-against-the-base`), printing a finding on one as a
  `pushed commit`, and refuses only the title, what the push adds and a branch's one commit, whose
  subject lands until a second lands the title: a pushed commit is never rewritten. The body names
  each pushed commit printed.
- **Why.** Once a 73-character subject was pushed on #1689, the checklist refused every later push,
  so each round's fixes went up outside it, skipping the skills lint it gates (#1697).
- **Probe.** With a pushed subject over the cap and a later commit, `subjects.py --pushed` exits 0,
  printing a `pushed commit`; with that commit alone, it exits 1.

## The repository's rule overrides a harness's attribution reminder
`harness-attribution-yields`

- **Rule.** An agent harness reminding its sessions to end a PR body with a generated-with line, or
  a commit with attribution trailers, is overridden by
  `references/commits-and-prs.md#commit-and-pr-message-form`, as the reminder defers to project
  instructions: neither carries one, bar a line
  `references/commits-and-prs.md#client-appended-line-stays` keeps. One a pushed commit holds
  stays, as the branch is never rewritten: the body names the commit and says the squash body is set
  at merge, as the default paste carries it onto `main`.
- **Why.** #1387's body ended with a generated-with line and a session link that no PR below it in
  its stack carried, its reviewer settling the clash unaided (#1387); two branches' reviews each
  ruled alone on such a trailer (#1557).
- **Probe.** The push checklist's artifact grep finds attribution only in a commit the body names
  or that line.

## Leave a generated-with line the client appends to every write, and tell the maintainer
`client-appended-line-stays`

- **Rule.** Where the GitHub client appends a generated-with line to each body or comment it
  writes, that line stays: rewriting the body only appends it again. The author tells the
  maintainer, who can delete it in the web interface. An edit of a fetched body drops the appended
  lines before its greps and send, and a grep's hit on that line alone in a stored body is the
  client's.
- **Why.** #2353's body, sent from a file the artifact grep found clean, was stored ending in such
  a line, so `references/commits-and-prs.md#harness-attribution-yields` could not be met (#2542),
  and the send chain over #2543's fetched body stopped there (#2543).
- **Probe.** After a write, `diff <(gh api repos/{owner}/{repo}/pulls/<N> --jq .body) <file sent>`
  prints only a rule and the generated-with line on #2543.

## Name a measured input by what it is, never by where it came from
`input-named-by-what-it-is`

- **Rule.** A PR's text and a commit message state an input they measure by what it is, such as the
  construct a schema writes or the API a spec describes, never by the third-party tool, repository
  or test suite it came from, nor by corpus counts identifying one. The golden spec stays nameable,
  as `CLAUDE.md` names it the thing measured.
- **Why.** Test plans named a generator project's spec, by repository and file, as a check's input,
  and counted the generator suites a corpus was drawn from; the push checklist's greps passed them,
  and only a later read caught each (#553, #1690).
- **Probe.** `gh pr view N --json title,body --jq '.title, .body' | grep -nE 'https?://|[[:alnum:]_.-]+\.(ya?ml|json|proto|graphql|tsp|smithy)([^[:alnum:]]|$)'`
  lists each link and spec file named; read each for the source it identifies.

## Hold a commit body when it is pushed and the landing body at merge
`body-lands-at-merge`

- **Rule.** A commit body could land on `main` as written when it is pushed. A later commit making
  it stale is no finding, as a pushed branch is never rewritten and the body that lands is the one
  set at merge. A merge keeping the default paste edits a stale body out.
- **Why.** The repository's setting pastes every branch body while merges set their own, and a
  pushed body cannot change: `1b22933d` on #1233 went stale, and a review had to work out whether to
  report it.
- **Probe.** `git log -25 --first-parent --format=%b origin/main` shows the bodies merges set, and
  `gh api 'repos/{owner}/{repo}' --jq .squash_merge_commit_message` what an unedited squash pastes.

## Open a pull request without labels
`pr-takes-no-labels`

- **Rule.** `gh pr create` takes no `--label`: labels are an issue's, set as `CLAUDE.md`'s "Filing
  issues" says, and Dependabot's `dependencies` is the one exception.
- **Why.** A labelled pull request shows in the label listings issue triage and tier audits read,
  and with no rule saying otherwise, #1691 was opened with an issue's labels (#1693).
- **Probe.** `gh pr list --state merged --limit 40 --json number,labels --jq '.[] | select(.labels | length > 0) | "\(.number) \(.labels | map(.name) | join(","))"'`
  prints only Dependabot's.

## Settle a PR's scope before its second review round
`scope-settled-by-the-second-round`

- **Rule.** From a PR's second review round, an issue joins it only when its fix changes the PR's
  own mechanism, bar a stacked child's issues a landing PR carries
  (`references/closing-issues.md#closing-keywords`). Any other goes in a PR of its own, reviewed
  alongside and converging on its own.
- **Why.** #1532 took on six more issues during its review, and four of its seventh round's six
  findings sat in their content (#1532).
- **Probe.** For each issue, bar a stacked child's, that a closing keyword in the body names
  (`references/closing-issues.md#closing-keywords`) and the body as the PR opened did not, the body
  names the change its fix makes to the PR's mechanism. The opening body is the `diff` that
  `gh api graphql -f query='{repository(owner:"dexpace",name:"morphic"){pullRequest(number:<N>){userContentEdits(last:1){nodes{diff}}}}}'`
  prints, or the body itself when it prints none; `closingIssuesReferences` is empty on a stacked
  PR.

## Check recorded decisions before changing code, pinning test controls or filing issues
`follow-recorded-decisions`

- **Rule.** Before changing or adding a line a decision may cover, search open and closed issues
  for the file, symbol or construct, and follow the decision or state the departure in code and PR
  body. Search too for each behaviour the PR's tests pin as correct or as a control, and read the
  normative docs before filing an issue questioning one. A recorded blocking edge must not
  contradict why the item was split out.
- **Why.** Changes settled questions issues had framed (#404, #379, #158); a pointer a closed issue
  had ruled out was written beside a component (#296, #107); a test pinned as a control what an open
  issue called a defect (#542, #534).
- **Probe.** `gh issue list --state all --limit 1000 --search "<file, symbol or construct>"`; the
  PR body cites each hit.

## Keep in the change a reversal its own new check forces
`forced-reversal-stays-in-the-change`

- **Rule.** When a change's own new check or invariant forces a recorded decision to flip, and the
  record asks for no change of its own, the reversal stays in that change, not in a prerequisite
  PR, cited at the line it changes, in the PR body and, for the IR, in its version-history entry,
  each with a reason that holds on its own. Any other departure takes
  `references/commits-and-prs.md#follow-recorded-decisions`.
- **Why.** #2149's new reachability check forced it to move a schema keyed `""` out of the anonymous
  namespace #405 had recorded; a review asked for that reversal as a prerequisite PR, and the
  maintainer kept it in #2149 (#2149).
- **Probe.** `gh pr view <N> --json body --jq .body | grep -n '#<decision>'` and
  `git grep -n '#<decision>'` each print the cited reversal.

## Mark removed/altered public API or widened unsealed interfaces breaking
`exported-api-change-needs-bang`

- **Rule.** A change that removes or changes an exported identifier outside an `internal/` or
  `main` package, or adds a method to an exported interface with no unexported method, breaks
  callers or implementations outside the repository, even with nothing inside it affected: the
  title carries `!`, the commit body explains the break, and the PR body has a Breaking section.
- **Why.** `compile.NewTypes` lost its parameter in a PR titled as a plain `fix` until review added
  `!` (#551); `compilers/compilerkit` is the framework other compilers build on, and earlier
  removals there were marked breaking (#239, #496).
- **Probe.** For each public package changed, write export data in worktrees of the merge base
  and head with
  `go run golang.org/x/exp/cmd/apidiff@v0.0.0-20260410095643-746e56fc9e2f -w <file> <import path>`,
  then compare with
  `go run golang.org/x/exp/cmd/apidiff@v0.0.0-20260410095643-746e56fc9e2f <old> <new>`. It
  misses struct tags, which `ir` holds by `TestIRVersion_PinsTheEncodedShape`.

## Edit a posted PR body from its live copy
`edit-pr-body-from-live-copy`

- **Rule.** Build an edited body from the live one, not a local draft, after fetching the branch
  to see who else works on it. Fetch it with
  `gh pr view <N> --json body --template '{{.body}}'`, which adds no newline, and apply it behind
  `references/commits-and-prs.md#send-only-what-the-fetch-produced` with
  `gh api -X PATCH repos/<owner>/<repo>/pulls/<N> -F body=@<file>`, not `--input`, which sends the
  file as the request. Anchor a scripted edit on the text as written, line breaks included, and
  stop when an anchor is absent.
- **Why.** A body rebuilt from a stale draft erased another author's rewrite (#1143), and
  `gh pr edit` applied a body and never exited (#724). `--jq .body` appends a newline, so each
  edit added a blank line, and 26 gathered unnoticed (#1143).
- **Probe.** Fetch it back the same way and `cmp` it with the file sent.

## State the head in a PR body, and each round's fixes in its commits
`body-states-the-head`

- **Rule.** A PR body states the head: its Summary and Test plan as they now hold, rewritten in
  place when a commit changes what they say, and a sentence about CI's gate as
  `references/commits-and-prs.md#ci-sentence-names-the-heads-run` says. What a review round fixed
  is told in that round's commit messages, never appended to the body as a log of rounds.
- **Why.** #1522's body gained a paragraph per review round saying what it fixed, which each later
  round's reader re-read and re-checked against the tree (#1530).
- **Probe.** Read `gh pr view <N> --json body --jq .body`: each sentence holds of the head, and none
  tells what a round or an earlier commit changed, bar what
  `references/commits-and-prs.md#earlier-tree-names-its-commit` allows.

## State CI's gate in a body once the head's own run has concluded
`ci-sentence-names-the-heads-run`

- **Rule.** A body sentence about CI's gate names the head and its run's conclusion, written once
  that run has concluded. An edit made as its push lands, when
  `.claude/skills/morphic-verifying-changes/references/claims.md#pr-claims-match-evidence` asks,
  meets that run just started, so it states the local run alone, at its commit. After each push
  the author comes back once the head's run has concluded, reads it by
  `.claude/skills/morphic-reviewing-prs/references/rounds.md#gate-run-by-workflow`, and edits the
  sentence to it from the live copy (`references/commits-and-prs.md#edit-pr-body-from-live-copy`).
- **Why.** #2512's body, last edited 15 seconds after its head's run started, still named the head
  before's run once the head's own had passed (#2518).
- **Probe.** Each sentence about CI in
  `gh pr view <N> --json headRefOid,body --jq '.headRefOid, .body'` names the head, and
  `.claude/skills/morphic-reviewing-prs/references/rounds.md#gate-run-by-workflow`'s command at that
  head prints the conclusion it states.

## A sentence about an earlier tree names its commit
`earlier-tree-names-its-commit`

- **Rule.** A body sentence saying what a named commit's tree does under a named plant, as a Test
  plan's before and after does to show a test bites, holds of the head as a fact about that commit
  and remains true. One naming no commit, as "before X" does, names it or says what the head's tree
  shows.
- **Why.** "Before the severity assertion both stayed green" left a review to rank it or pass it,
  and 6 of the last 60 merged bodies held the form (#1514, #1595).
- **Probe.** For each such sentence, its plant rerun at the commit it names.

## Send only a body the fetch produced
`send-only-what-the-fetch-produced`

- **Rule.** Gate a body's send on its fetch in one command, keeping the fetched copy to restore
  from: a failed fetch leaves an empty or partial file, and sending it replaces the description.
  `references/commits-and-prs.md#grep-an-edited-body-before-its-send` adds the greps, and
  `references/closing-issues.md#count-closing-issues-by-keyword` gives `closes`:
  `f=$(mktemp) && gh pr view <N> --json body --template '{{.body}}' > "$f" && test -s "$f" && [ "$(closes "$f")" -eq <closing count> ] && cp "$f" "$f.orig" && <edit "$f"> && ! grep -niE "${pat:?}" "$f" && ! grep -nE "${cs:?}" "$f" && gh api -X PATCH repos/<owner>/<repo>/pulls/<N> -F body=@"$f"`.
- **Why.** A timed-out fetch left an empty file that a send outside the `&&` chain put on #1322
  (#1322), and a fetch from a removed worktree wrote one on #1219 (#1219).
- **Probe.** With `<N>` set to 0, the command stops at the fetch and sends nothing.

## Grep an edited body before its send
`grep-an-edited-body-before-its-send`

- **Rule.** An edited body's send runs behind the push checklist's greps over the edited file, with
  its `pat` and `cs`, as `references/commits-and-prs.md#send-only-what-the-fetch-produced` chains
  them: an edit made once the push lands brings text the checklist never read. A fetched body's
  client-appended lines are dropped first (`references/commits-and-prs.md#client-appended-line-stays`),
  `perl -0pi -e 's/\n*---\n_Generated by \[Claude Code\]\([^)]*\)_\n*\z/\n/' "$f"` leaving
  the body as sent.
- **Why.** The checklist grepped the body that the edit after the push replaced, so a sentence
  written for that push reached the live body unread (#1589).
- **Probe.** With no edit the chain reaches its send, and an edit adding a line the pattern holds
  stops it there.

## Read CI after a push: a conflicting PR gets no run, and the body waits for the head's
`read-ci-after-a-push`

- **Rule.** After a push, read `mergeable` beside the checks: GitHub starts no `pull_request` run
  for a PR it cannot merge, so an empty check list with `CONFLICTING` is no run, and the next step
  is to merge `main`, not to wait. The newest run is then for an older commit, and says nothing of
  the head. Once the head's run concludes, its author states it in the body by
  `references/commits-and-prs.md#ci-sentence-names-the-heads-run`.
- **Why.** A wait for #1210's checks ran nine minutes after #1238 landed a conflicting edit, with
  no run to wait for and the newest run on the commit before the head (#1210).
- **Probe.** `gh pr view <N> --json mergeable,statusCheckRollup --jq '{m:.mergeable,n:(.statusCheckRollup|length)}'`.

## Read a body about the OpenAPI rules for the words they retire
`retired-words-in-a-body`

- **Rule.** A PR changing `docs/compilers/openapi.md` or `compilers/openapi` describes the rules,
  so its title and body, before each is sent, are read for the words
  `.claude/skills/morphic-designing-code/references/design-rules.md#retired-words-in-their-scope`
  retires, its Probe's word alternation in
  `awk 'tolower($0) ~ /(^|[^[:alnum:]])(<words>)([^[:alnum:]]|$)/ {print NR": "$0}'`, each hit
  read for its sense as a diff's is.
- **Why.** The review of #2353 found retired words in its body by hand, twice, which neither of the
  push checklist's greps reads (#2555).
- **Probe.** Over a body line "Root is what an alias stands over.", the `awk` prints it, and the
  checklist's `pat` and `cs` greps print nothing.

## Where `gh` reaches only REST, read with the REST form of each porcelain command
`gh-porcelain-rest-forms`

- **Rule.** Where porcelain answers `GitHub GraphQL is not available`, read through `gh api`:
  `gh issue list --search` as
  `gh api -X GET search/issues -f q='repo:dexpace/morphic is:issue <terms>' -f per_page=100 -f page=<n>`,
  paged until one holds fewer than 100, its query needing `is:issue` or `is:pull-request`;
  `gh issue view <N>` as `gh api repos/{owner}/{repo}/issues/<N>` and its `/comments`, paged alike,
  fields by `references/closing-issues.md#gh-issue-and-list-fields-in-rest`;
  `gh pr view <N> --json` as `gh api repos/{owner}/{repo}/pulls/<N>`, its fields by
  `references/commits-and-prs.md#gh-pr-fields-in-rest`; CI by
  `references/commits-and-prs.md#gh-porcelain-rest-ci`; lists and writes by
  `references/commits-and-prs.md#gh-porcelain-rest-lists-and-writes`.
- **Why.** A session whose `gh` reached REST alone met a refusal naming no route, and HTTP 422
  searching without `is:issue` (#2557); an unpaged search or comments read stops at 30
  (#2543).
- **Probe.** `gh api -X GET search/issues -f q='repo:dexpace/morphic precision'` exits with HTTP
  422, and with `is:issue` prints the matches.

## Read a pull request's REST fields by their own names and values
`gh-pr-fields-in-rest`

- **Rule.** `pulls/<N>` names and values its fields apart from `gh pr view --json`, and a name it
  lacks reads as empty, not as an error: `headRefOid` is `.head.sha`, `headRefName` `.head.ref`,
  `baseRefName` `.base.ref`, and `mergedAt` `.merged_at`; `state` is `open` or `closed`, a merged
  pull request one whose `.merged_at` is set; `mergeable` is `true`, `false` for a conflict, or
  `null` while GitHub computes it. `closingIssuesReferences` has no form: count by
  `references/closing-issues.md#count-closing-issues-by-keyword`; a sidebar link is a `connected`
  event no `disconnected` undoes in `issues/<N>/timeline?per_page=100&page=<n>`.
- **Why.** `--jq .headRefOid` over `pulls/<N>` printed an empty line and exited 0, a merged
  pull request's `.state` read `closed`, and #2543's keyword links made no event (#2543).
- **Probe.** `gh api repos/dexpace/morphic/pulls/2481 --jq '[.state, .merged_at] | @tsv'` prints
  `closed` beside a time;
  `gh api 'repos/dexpace/morphic/issues/1498/timeline?per_page=100' --jq '.[].subject.number // empty'`
  prints the linked 604.

## Where `gh` reaches only REST, read CI through `gh api` with the porcelain's filters
`gh-porcelain-rest-ci`

- **Rule.** `gh run list --commit <sha> --workflow <file> --event <event>` reads
  `gh api "repos/{owner}/{repo}/actions/workflows/<file>/runs?head_sha=<sha>&event=<event>&per_page=100"`,
  keeping each filter the porcelain passed, and each run's jobs `actions/runs/<id>/jobs?per_page=100`;
  `statusCheckRollup` reads `commits/<sha>/check-runs?per_page=100`; `gh run view --log` reads
  `actions/jobs/<id>/logs` by `references/commits-and-prs.md#read-a-ci-jobs-log`; and
  `gh run watch` rereads `actions/runs/<id>` until its `status` is `completed`.
- **Why.** A `repos/{owner}/{repo}/actions/runs?head_sha=<sha>` form dropped the gate's workflow
  and event, so at a commit `main`'s pushes and schedules ran on it listed their runs where the
  pull request had none (#2543).
- **Probe.** At `cfb366317`'s full SHA, `repos/{owner}/{repo}/actions/runs?head_sha=<sha>` lists
  `gate` schedule and push runs, and `actions/workflows/gate.yml/runs?head_sha=<sha>&event=pull_request`
  lists none.

## Where `gh` reaches only REST, list and write through `gh api` too
`gh-porcelain-rest-lists-and-writes`

- **Rule.** Beside `references/commits-and-prs.md#gh-porcelain-rest-forms`'s reads:
  `gh issue list --state <s>` and `gh pr list` read
  `gh api 'repos/{owner}/{repo}/issues?state=<s>&per_page=100&page=<n>'` and `pulls?...` alike,
  paged until a page comes back empty, an issue page holding pull requests marked `pull_request`;
  and `gh label list` reads `labels?per_page=100`. `gh issue create` and `gh pr create` POST to `issues` and
  `pulls`, `gh issue edit` and `gh pr edit` PATCH `issues/<N>` and `pulls/<N>`, a body read by
  `-F body=@<file>`. `gh api graphql` has none, and a refused styleguide route takes a clone of
  `https://github.com/dexpace/styleguide`.
- **Why.** The first rule's reads left lists, labels, checks and writes the skills prescribe with
  no form, which `gh` refused alike, though `gh run` answers over REST (#2557).
- **Probe.** `gh api 'repos/dexpace/morphic/labels?per_page=100' --jq length` prints the labels'
  count where `gh label list` answers HTTP 403.

## Read a CI job's log, and check its exit and size
`read-a-ci-jobs-log`

- **Rule.** Read a job's log with `gh run view <run> --log --job <job>`, the job's id from
  `gh run view <run> --json jobs`, or mid-run or where `gh` reaches only REST with
  `gh api repos/<owner>/<repo>/actions/jobs/<job>/logs`, which on gh 2.102.1 exits 1 writing
  nothing for a log holding escape sequences without `--allow-escape-sequences`, a flag gh 2.89.0
  refuses as unknown. Check each read's exit and size: a count over an empty file is a false zero.
- **Why.** A review found no rule naming the command, and the obvious one wrote 0 bytes; mid-run,
  `gh run view` refused a finished job's log (#1602). gh 2.89.0 failed on the flag (#2543).
- **Probe.** `gh run view <run> --log --job <job> | wc -c`, or the REST read's, flagged on gh
  2.102.1 alone, prints more than 0.

## Re-read the prose when a review round changes the design
`reread-prose-after-a-redesign`

- **Rule.** After a round changes the design, re-read against the new design the whole doc comment
  of every function whose contract changed, the commit messages, the PR body from its first
  sentence, the normative rule for the behaviour, and the neighbours' cross-references (the same,
  beside, above) around anything inserted. Read your own earlier rewrites as unreviewed.
- **Why.** A final round found five stale sentences the redesign never touched (#541); a stated
  limit falsified universals in other packages (#562); a fix left the normative rule stating the
  old bound (#1140).
- **Probe.** `git grep -n` each changed contract's old wording and number, and the issue a limit
  cites.
