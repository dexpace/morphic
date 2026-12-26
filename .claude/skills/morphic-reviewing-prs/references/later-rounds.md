# Later rounds

What a round reads from the third on, when it questions earlier fix text
(`references/later-rounds.md#question-the-fixed-text-first`), narrows to fixes, widens on a miss,
or settles a repeat mechanism (`references/later-rounds.md#mechanism-found-twice-gets-a-sweep`,
named in the next brief by `references/later-rounds.md#brief-names-each-repeat-mechanism`, its rows
held by `references/later-rounds.md#sweep-rows-hold-every-refusal` and crossed by
`references/later-rounds.md#sweep-crosses-every-value`, a function's findings
counting as one by `references/later-rounds.md#one-functions-inputs-one-mechanism`,
a mechanism in prose, of surviving mutants or of a check's reach swept by
`references/later-rounds.md#sweep-a-mechanism-in-prose`,
`references/later-rounds.md#sweep-mutants-by-operator` and
`references/later-rounds.md#sweep-reach-by-a-plant-per-row`), each from the reports
`references/later-rounds.md#keep-each-rounds-report` keeps.
`references/rounds.md` says how a round runs and when the loop ends, and
`references/later-rounds.md#merged-pr-routes-its-findings` what a round does when its PR merges.

## Keep each round's report where the next round reads it
`keep-each-rounds-report`

- **Rule.** The main session appends each round's report, first line included, to
  `"$(git rev-parse --path-format=absolute --git-common-dir)/morphic-review/<N>.md"`, which every
  worktree and session of the clone shares (#2545) and no commit carries, and runs the Probe before
  hand-off. A later round's main session reads it before choosing what to read, its
  reader getting only what `references/readers.md#fresh-reader-for-the-second-round` allows. A
  round finding none, as in another clone, reads the whole change as the first two rounds do, its
  report saying why.
- **Why.** A round of #1647 at 894da789c found no comment, review, body line, ref or file holding
  earlier reports, so neither `<merged>` nor whether its `issue:` sat in a filled cell was
  known (#1649); #2512's file opened at round 3 (#2513).
- **Probe.** The file's last `Round` line names this round, its `merged` commit one
  `git cat-file -t` finds.

## Read what moved, from the third round on
`later-rounds-read-what-moved`

- **Rule.** From the third round, short of `references/later-rounds.md#nit-round-checks-its-fixes`,
  readers run every angle over each file both `git diff --name-only <merged> HEAD` and
  `git diff --name-only "$b"...<head>` list, `<merged>` the round before's commit and
  `<head>` the PR's unmerged head, read whole (`references/later-rounds.md#listed-file-read-whole`),
  and each line citing a rule changed there (`git grep -n '#<key>'`); each fix since, wording
  included, read by `references/rounds.md#deep-and-broad`; each unreached or reopened cell, named
  without findings; and the PR body, not the whole change
  (`references/later-rounds.md#missed-cell-widens-the-round`).
- **Why.** #1522's later rounds reread the whole change, though 12 of its 13 findings in rounds 3
  to 5 sat in what moved, the body, a refused clearance or an unlisted member (#1522, #1530); from
  the merged `HEAD`, a stacked PR's list held `main`'s files (#1614).
- **Probe.** The reader's brief lists those cells; the report runs or settles each.

## Read whole each file a later round lists, its moved hunks first
`listed-file-read-whole`

- **Rule.** A file `references/later-rounds.md#later-rounds-read-what-moved` lists is read whole,
  its moved hunks first: a line no commit since touched can hold a defect a fix makes reachable, or
  one no earlier round reached.
- **Why.** Reviewing #2543, round 3 read `declarations.py` whole and found its porcelain `git diff`
  following user configuration in lines no commit since round 2 had touched (#2553).
- **Probe.** The report names, for each listed file, the lines it read.

## From the third round, question whether earlier fix text is needed before repairing it
`question-the-fixed-text-first`

- **Rule.** From the third round on, answer a finding against text an earlier fix added by asking
  first whether that text is needed. Candidates start with removing it and narrowing it to what was
  measured, stating the limit where the rule lives; choose a new mechanism only where a consumer
  gets a wrong result without one.
- **Why.** #1783 (`0cd087ff6`) holds the version-stamp, event/URL and reserved-names rewrites #1790
  describes, where rounds 3 to 5 repeatedly repaired text earlier fixes had added until candidates
  started with removal and narrowing (#1790).
- **Probe.** For each fix, `git log -S'<sentence fixed>' --format='%h %s'` names the adding commit,
  and the report states whether that commit was a fix.

## From round 3, narrow a post-nit round whose fixes change no behaviour
`nit-round-checks-its-fixes`

- **Rule.** A nit-only round finds a `nit:` and no `issue:` or `question:`, or only an unreached or
  reopened cell. From round 3, the next round reads only
  `references/later-rounds.md#narrowed-round-reads-the-fixes` where every commit since fixes a
  finding without changing what production code, a script, rule or normative text does
  (`references/later-rounds.md#narrowing-reads-each-commit`), and no merge touched the change's
  files. Its brief (or report's `narrowed:` line when no agent runs) records that. An `issue:`
  sends the next round to `references/later-rounds.md#later-rounds-read-what-moved`; a wrong
  record, this one.
- **Why.** Whatever their fixes, such rounds took 34% of reviewer CPU for 17% of `issue:` findings
  (#1611); a `question:` beside a `nit:` read either way (#1617).
- **Probe.** `git diff --name-only <main the previous report records> "${main:?}"`, and the base's,
  share no file with `git diff --name-only "$b"...<head>`.

## Narrow a round only on a record of each commit since
`narrowing-reads-each-commit`

- **Rule.** Before narrowing by `references/later-rounds.md#nit-round-checks-its-fixes`, read each
  commit since in `git log --first-parent --no-merges -p <merged>..<head>`, as that rule's own
  condition holds a merge, and record beside it the finding it fixes and why it changes no
  command, condition, output or claim of what it touches: a rewording or a refill alone. A commit
  with no such record sends the round to `references/later-rounds.md#later-rounds-read-what-moved`.
- **Why.** Of eight recorded rounds from the third on after a nit-only round, one met the
  conditions, and its `issue:` sat in its fix. The one round read narrowed followed a commit
  changing rules' commands, and the next round, read whole, found an `issue:` outside its fixes
  (#1618).
- **Probe.** The record names every commit
  `git log --first-parent --no-merges --format=%h <merged>..<head>` lists, each with its finding
  and reason.

## A narrowed round reads the fixes, the body and the open cells
`narrowed-round-reads-the-fixes`

- **Rule.** A round `references/later-rounds.md#nit-round-checks-its-fixes` narrows runs no angle:
  it reads CI's run, each fix since by `references/rounds.md#deep-and-broad`, wording included, and
  each body sentence against the fixes, and runs each open cell, planting only for a fix's test. A
  merge adds `references/rounds.md#recheck-against-final-tree`.
- **Why.** Reading each fix only against the tree gave it less than the round it replaced did, and
  "each body sentence against them" named nothing for "them" (#1617).
- **Probe.** The report gives each fix's callers, callees and consumers read, each body sentence
  checked and each open cell's run.

## Widen a round only for a wrong result a filled cell missed
`missed-cell-widens-the-round`

- **Rule.** A defect in a cell an earlier round filled and no audit reopened, unchanged since,
  sends the next round over the whole change only when it is a wrong result of code, a script, a
  rule or normative text, or a test unable to catch a real failure. Any other, such as a false
  sentence in a body or comment, is fixed and the next round reads what moved.
- **Why.** Only a whole-change round met an ask in #1506's comments round 2 reported reading
  (#1522), while a body's clause sent a PR over its whole change for plants its reader called
  contrived (#1563).
- **Probe.** For such a finding, the main session says from earlier reports and `git log` whether
  its cell was filled and unchanged; a body sentence needs no date (#1588).

## Settle a mechanism found in two rounds with a derived sweep
`mechanism-found-twice-gets-a-sweep`

- **Rule.** Once one mechanism has drawn findings in two rounds, the next round settles it with a
  sweep test in the tree (in prose, `references/later-rounds.md#sweep-a-mechanism-in-prose`),
  written where the review fixes and else asked for in an `issue:`, not by reading for its next
  site: rows derived from what the code declares (every registry, keyword or route) or the
  specification, held by `references/later-rounds.md#sweep-expects-what-no-row-reads`, and a
  control, the fix reverted, reddening rows
  (`.claude/skills/morphic-verifying-changes/references/sweep-every-site.md#sweep-every-site-of-the-mechanism`).
- **Why.** Five mechanisms drew findings each round until swept: unbudgeted
  read paths (#1927), nondeterministic verdicts (#1926), readers of a registry key as an ID (#1938),
  overlays erasing a source's errors, and the YAML 1.1 number comparison, swept against both
  specifications (#1940).
- **Probe.** The report names the sweep test, its rows' source and the rows each control reddens,
  or the `issue:` asking for it.

## Name each mechanism found in two rounds in the next reader's brief
`brief-names-each-repeat-mechanism`

- **Rule.** The main session, which keeps the reports
  (`references/later-rounds.md#keep-each-rounds-report`), counts the rounds each mechanism drew
  findings in, grouped as `references/later-rounds.md#one-functions-inputs-one-mechanism` says,
  and names each found in two in the next round's brief as a cell: the mechanism, its rounds and
  each fix commit. The cell asks for
  `references/later-rounds.md#mechanism-found-twice-gets-a-sweep`'s sweep; the reader reads no
  earlier report. Where no agent runs, the main session applies that rule itself.
- **Why.** #2559's walk for writes to package-level variables missed a write form in rounds 12, 13
  and 14. Round 13's reader, briefed with the previous round's findings alone, asked for more rows,
  and round 14's rebuilt the history from the fix commits' bodies (#2580).
- **Probe.** The brief names each mechanism the kept reports show drawing findings in two rounds,
  with its rounds and fix commits.

## Sweep a mechanism in prose by a derived search and a planted sentence
`sweep-a-mechanism-in-prose`

- **Rule.** Where a mechanism's sites are document sentences, with no declaration to derive rows
  from or test to redden, its sweep is
  `.claude/skills/morphic-verifying-changes/references/sweep-every-site.md#sweep-prose-a-meaning-change-falsifies`'s
  search, also listing each term the new meaning needs, kept in the round's report, each hit
  judged. A sentence in the old form, planted in a copy of the tree, must be listed. A fact
  repeated across documents is stated once in a keyed one the others cite.
- **Why.** #2559 changed how colliding names are told apart, and three rounds in a row each found a
  document stating the old order, the last an amended sentence missing a term (#2564).
- **Probe.** The report holds the search, its hits with verdicts, and the planted sentence it
  listed.

## Count findings on one function's input classes as one mechanism
`one-functions-inputs-one-mechanism`

- **Rule.** For `references/later-rounds.md#mechanism-found-twice-gets-a-sweep`, findings on the
  input classes of one function are one mechanism, whatever property each names: what it stores, a
  threshold's side, an end two inputs share. The second asks for the sweep over that function's
  input classes, its expected answers derived from what the function should do.
- **Why.** #2559's `NewRuneSet` drew a finding three rounds running, on what it stored and then on
  each side of its merge's threshold; judged one mechanism, a sweep over every pair of ranges within
  a..g settled it, where two mechanisms would have asked for one more row (#2564).
- **Probe.** The report names the function each finding tests, and a sweep for any named twice.

## Sweep surviving mutants by swapping each operator alone
`sweep-mutants-by-operator`

- **Rule.** Where tests missing a planted defect draw findings in two rounds, swap each comparison
  and boolean operator in the change's production files alone (`<` and `<=`, `==` and `!=`, `&&`
  and `||`), and kill each survivor with a test or argue it equivalent
  (`.claude/skills/morphic-verifying-changes/references/mutation.md#equivalent-means-every-input`).
  A swap a test is known to catch is the control, and must redden.
- **Why.** A survivor's site is an operator, which no declaration lists; #2559's rounds four and
  five met survivors, and round five's 177 operator swaps of its 263 plants found them (#2564).
- **Probe.** The report lists each swap with its verdict, the control reddening.

## Plant each row a check declares, and list a library's rows by its enumeration
`sweep-reach-by-a-plant-per-row`

- **Rule.** Where a check's rows come from declarations, its control is the mechanism planted in
  each row, such as a write on a function's first call into each value the row hands it, run at
  the fix and before it: a declared row says a function has one, not what it reaches. Where the
  subject is a library's own types, derive the rows from the library's enumeration, held
  to it as `internal/decls` holds a kind list.
- **Why.** #2559's concurrency rows, one per exported function from its `d022828e`, passed a write
  into a handed value and a package cache through rounds eight to twelve, and its case-table sweep
  listed `golang.org/x/tools/go/ssa`'s value kinds by hand (#2564).
- **Probe.** The report lists each row's plant with its verdict at the fix and before it.

## Take a sweep's expected values from a source its subject reads on no row's path
`sweep-expects-what-no-row-reads`

- **Rule.** Each row of a sweep `references/later-rounds.md#mechanism-found-twice-gets-a-sweep`
  asks for takes its expected value from the specification or a source the code under test reads
  on no row's path, such as main's code, each row where the change departs from it labelled by
  hand: rows may list the code's declarations, never what each must do. Beside the reverted fix,
  two controls redden rows: a declared member dropped, and one added. #2541 reads the tree's
  sweeps against it.
- **Why.** At #2435's `0c5f8f53a`, a sweep reading rows and expectations off `PROSE_KEY_END`
  passed with its comma dropped, as reverting the fix left the declaration. #2171's `8eaae8b` took
  them from a table read on no row's path (#2441).
- **Probe.** The report names each row's source of expected values and the rows each control
  reddens.

## Make each input the suite refuses under a swept mechanism a row of the sweep
`sweep-rows-hold-every-refusal`

- **Rule.** Each input the suite's tests refuse under the mechanism a sweep settles is a row of it,
  or names the row holding its rule, as #2512's `082998db4` held `CheckPath`'s rule table to
  `checkedPaths`, every path its package's other tests refuse or admit. A control moves each such
  rule into a pass of its own, run after the others, and must redden rows.
- **Why.** At that commit, a sweep took one row per duty the contract's list of checked calls
  names, one link short of a code rule `TestGenerate_RefusesABreachOfTheFindings` refused, so a
  plant checking that rule in a second loop passed every test while changing which breach
  `Generate` names (#2515).
- **Probe.** The report lists each refusal test's inputs with the row holding each, and the rows
  the moved-rule control reddens.

## Cross a sweep's rows with each value and input class they act on
`sweep-crosses-every-value`

- **Rule.** A sweep `references/later-rounds.md#mechanism-found-twice-gets-a-sweep` asks for takes a
  row per value a field's type declares, and one per kind where they are open, as a JSON and a
  non-JSON media type. It crosses a field overriding others with each value of theirs, each row
  with the input classes its values act on, and an axis it gains with every row set and every
  disjunct of the condition its gap was seen in.
- **Why.** #2171's serialization sweep left, in turn, a declared value, an overridden field's value,
  an input class, a row set and a disjunct of one `if` off its rows, and each time a plant honouring
  it passed `go test ./...` (#2594).
- **Probe.** Plant, for each kind the Why lists, a value honoured only off the rows: rows redden.

## Route a round's findings once its PR merges while the round runs
`merged-pr-routes-its-findings`

- **Rule.** A round whose PR merges while it runs checks what landed against the head it read:
  the merge commit's subject and body (`git show -s <merge>`), what its first parent also changed,
  and `main`'s gate on it. It ranks its findings against the merged tree and routes each `issue:`
  and `nit:` to a follow-up pull request the author asks for, else to an issue citing the merge
  commit, the loop ending once each has a home.
- **Why.** #2171 merged as `489c46b65` mid-round; its reader found four `nit:`s, a squash body
  holding only the PR's link and #2559 sharing `docs/emitters/testing/mandatory-tests.md`, and left
  their routing to its session (#2615).
- **Probe.** `gh api repos/<owner>/<repo>/pulls/<N> --jq .merged_at` before the report; where set,
  the report names the merge commit, what landed and each finding's home.
