# Round readers

Who runs a round's angles, and how a delegated reader is briefed, housed and audited.
`references/rounds.md` says how a round runs and when the loop ends.

## Fan a review out only when asked, an angle to a reader
`fan-out-an-angle-to-a-reader`

- **Rule.** A review runs its angles in one reader by default, bar the fresh one of each round after
  the first (`references/readers.md#fresh-reader-for-the-second-round`), the two of a split round
  (`references/readers.md#split-whole-reads-from-what-moved`) and one a cell takes
  (`references/readers.md#cell-sized-by-the-change-gets-a-reader`). When asked to fan out, give each
  reader one angle and the code, briefed by `references/readers.md#brief-a-reader-to-its-cells`, in
  a directory of its own (`references/readers.md#reader-owns-its-directory`), with no conclusion of
  yours and, for Correctness, no PR body, so that independent reads stay independent. What returns
  goes through `references/rounds.md#disprove-each-finding` and
  `references/readers.md#audit-what-a-reader-cleared` before it counts.
- **Why.** A finding comes back in the same confident register whether or not it holds, as the
  review of #1162's twelve PRs counted false alarms in both its readers (#1162).
- **Probe.** Each reader's brief names one angle and its directory, and holds no finding of
  another's.

## Give each round from the second on an unanchored reader
`fresh-reader-for-the-second-round`

- **Rule.** From the second round, one fresh agent runs the angles, or two in a split round
  (`references/readers.md#split-whole-reads-from-what-moved`), given the PR, this skill and its own
  directory holding the merged tree (`references/readers.md#reader-owns-its-directory`), nothing
  earlier but cell names, what `references/later-rounds.md#nit-round-checks-its-fixes` asks and
  each mechanism `references/later-rounds.md#brief-names-each-repeat-mechanism` names. Its brief
  follows `references/readers.md#brief-a-reader-to-its-cells`. The main session disproves each
  returned finding and audits each clearance (`references/rounds.md#disprove-each-finding`,
  `references/readers.md#audit-what-a-reader-cleared`) before it counts. Where no agent can run, the
  main session rereads the merged diff before its own notes.
- **Why.** Fixes #1329's rounds proposed each passed a prototype of its own property and failed a
  sibling document's requirement, seen a round later (#1402); seven finders on #1016 ran 55 minutes
  before one returned (#1016).
- **Probe.** The reader's brief holds nothing earlier than the Rule allows, and names a budget and
  directory.

## Brief a reader to reach each of its cells
`brief-a-reader-to-its-cells`

- **Rule.** Start each delegated reader by `references/readers.md#start-readers-at-xhigh`. Its brief
  names each cell, sets a tool-call budget summed from a share per cell, asks for a running list of
  what it reproduced, and holds `references/readers.md#reader-batches-its-calls` and
  `references/readers.md#reader-bounds-its-commands`. The reader reaches each cell or states why it
  cannot here; budget left unspent is no reason, as each cell named unreached is one more round
  (`references/rounds.md#review-ends-with-nothing-left`).
- **Why.** #1532's seventh reader stopped at 51 of about 80 budgeted tool calls, naming five cells
  unreached, as its brief allowed (#1532, #1542).
- **Probe.** The reader's brief names each cell with its share and the budget as the shares' sum,
  and the report runs each cell or quotes why it could not.

## Start delegated readers at effort `xhigh` where supported, never a smaller model
`start-readers-at-xhigh`

- **Rule.** Start each delegated reader at effort `xhigh` where the host has an effort setting, and
  never on a smaller model than the session's, set on the call that starts the reader rather than in
  its brief: `effort: "xhigh"` on Claude Code's `Agent` tool, or `Model: "inherit"` where the host
  exposes model choice without an `effort` parameter.
- **Why.** #1532's readers started without effort set ran at the session's (#1532, #1542); #2272
  showed the old Probe read an 83-call Antigravity reader as 0, and #2543 a fork as a reader.
- **Probe.** Run the host's effort query from `references/readers.md#transcript-probes-per-host` on
  the starting session's transcript (a reader's own records only the effort it ran at): each
  reader's row reads `xhigh` or `inherit`, a fork's `unset`, and empty output from a transcript
  marks the cell unreached.

## Brief a reader to batch its calls
`reader-batches-its-calls`

- **Rule.** A delegated reader's brief asks it to send independent reads and commands in one turn,
  and to write bulky output to a file in its directory and read it in parts with `grep` or `head`.
- **Why.** Each API call re-reads the whole context, yet #1532's readers of rounds 2 to 7 batched at
  most 4 of their 40 to 67 (#1532, #1542); #2272 showed the single-schema Probe read an 83-call
  Antigravity reader as blank.
- **Probe.** The reader's brief asks both, and the host's batching query in
  `references/readers.md#transcript-probes-per-host` prints its turns and batched turns; empty
  output from a transcript marks the cell unreached.

## Match each transcript probe to the host's schema
`transcript-probes-per-host`

- **Rule.** On the host's transcript, run the queries for that host's schema; empty output from a
  transcript marks the cell unreached, never clean; with no file, take
  `references/readers.md#no-transcript-reads-the-calls`.
  - Claude Code: effort
    `jq -r 'select(.type=="assistant") | .message.content[]? | select(.type=="tool_use" and .name=="Agent") | [.input.subagent_type,.input.description,.input.effort//"unset"]|@tsv'`;
    batching
    `jq -r 'select(.type=="assistant") | "\(.message.id) \([.message.content[]? | select(.type=="tool_use")] | length)"' | awk '{n[$1]+=$2} END {for (i in n) {c++; b+=n[i]>1}; if (c) print c, b}'`.
  - Antigravity: effort
    `jq -r '.tool_calls[]? | select(.name=="invoke_subagent") | .args.Model // "unset"'`; batching
    `jq -r 'select(.tool_calls? != null) | (.tool_calls | length)' | awk '{c++; b+=$1>1} END {if (c) print c, b}'`.
- **Why.** Claude Code's `.message.content[]` queries returned `0` and blank on an 83-call
  Antigravity transcript with 29 turns and 23 batched (#2272).
- **Probe.** Run the host's queries on a recorded transcript and confirm non-zero turns.

## Read effort and batching from the calls where the host writes no transcript
`no-transcript-reads-the-calls`

- **Rule.** Where no transcript exists at the path a host's queries read, as remote Antigravity
  writes none at the `transcript.jsonl` path `invoke_subagent` returns, the report names the path
  found missing and settles the effort and batching cells from the calls: the `Model` or `effort`
  argument quoted from each call that started a reader, and each reader's turns and batched turns
  from its hand-back. A transcript present whose query prints nothing stays unreached
  (`references/readers.md#transcript-probes-per-host`).
- **Why.** On remote Antigravity neither the session nor its 20 readers wrote a transcript, so those
  cells stayed unreached on every round and no review could end
  (`references/rounds.md#review-ends-with-nothing-left`, #2502).
- **Probe.** `test -e <path>; echo $?` prints 1 for the path the report names, beside each quoted
  call.

## Brief a reader to bound long commands and confirm trial merges
`reader-bounds-its-commands`

- **Rule.** A delegated reader's brief asks it to bound each command that can outlast a few minutes
  by what it walks or a limit of its own, never the tool's timeout alone, and to build each trial
  merge by `.claude/skills/morphic-shipping-prs/references/merging-main.md#trial-merge-happened`.
- **Why.** A command of #1532's sixth round returned after 47 minutes despite a 10-minute tool
  timeout (#1532, #1542).
- **Probe.** The reader's brief asks both.

## Give a delegated reader a directory of its own, and write nowhere else
`reader-owns-its-directory`

- **Rule.** A delegated reader's brief names a new directory only it writes, holding a detached
  worktree of the merged tree, and forbids writing elsewhere: the reviewer's files and harnesses,
  the main checkout and the repository's refs, bar the objects and worktrees it adds. What the
  reviewer reruns is checked across the hand-off by `references/readers.md#one-harness-directory`,
  and the main session appends the round's report from the hand-back
  (`references/later-rounds.md#keep-each-rounds-report`).
- **Why.** A reader vetting the Go blocks #1337's reviewer vetted rewrote the reviewer's harness
  `go.mod`, so its `go vet` failed, and would have checked the reader's tree had it resolved
  (#1529). A reader of #1522 fetched six refs into the repository (#1522). #2559's barred readers
  left its report unkept through round four (#2513).
- **Probe.** The reader's brief names the directory and the prohibition.

## Keep every harness under one directory, fingerprinted across each hand-off
`one-harness-directory`

- **Rule.** Keep every harness the reviewer will rerun, such as a probe or a script injecting
  mutants, under one directory outside the tree and every reader's, so that one fingerprint covers
  them. Fingerprint it before each hand-off and after the hand-back, and rebuild what changed before
  rerunning any of it.
- **Why.** #1532's main session reran a harness after a reader's hand-back that it had not
  fingerprinted before the hand-off (#1532).
- **Probe.** Before the hand-off, with `<list>` outside the directory,
  `find -L <harness directory> -type f -exec cksum {} + | sort > <list> && test -s <list>`, and
  after the hand-back `find -L <harness directory> -type f -exec cksum {} + | sort | diff <list> -`,
  which prints nothing or names each file to rebuild.

## Split a round reading what moved, when it carries whole reads, between two readers
`split-whole-reads-from-what-moved`

- **Rule.** A round reading what moved (`references/later-rounds.md#later-rounds-read-what-moved`)
  carrying whole reads goes to two parallel readers, each in its own directory. One takes what
  moved, the PR body, whose claims it checks against the diff, and each other cell the round
  carries. The other takes the whole reads, the closing issues with their comments, read as
  `.claude/skills/morphic-shipping-prs/references/closing-issues.md#closing-issue-read-whole` says,
  tracker searches and evidence outside the repository, without reviewing the diff. The main session
  merges both reports and disproves each finding. A round of the diff and body alone keeps one
  reader; neither half splits by file (`references/readers.md#no-split-by-file`).
- **Why.** #1532's seventh reader left five cells unreached, the closing issues read whole and an
  issue's Direction among them (#1532).
- **Probe.** Each brief of a split round names its half and its directory.

## Never split a round's reading by file
`no-split-by-file`

- **Rule.** No round divides the files it reads between readers: a split round's diff half and each
  fan-out reader hold all of them, as a defect can sit between two files.
- **Why.** On #1532, a reader holding both files found a departure disagreeing with the sweep rule
  it cites (#1532).
- **Probe.** No two briefs of one round each name part of the files it reads.

## Give a cell the change sizes past one reader's budget a reader of its own
`cell-sized-by-the-change-gets-a-reader`

- **Rule.** Where a cell's work grows with the change past one reader's budget, as the commands
  `references/claims-and-process.md#run-prescribed-commands` runs or the spans
  `references/claims-and-process.md#cut-against-mains-words` places, the round gives that cell a
  reader of its own holding every file (`references/readers.md#no-split-by-file`) and a share of the
  disk (`references/readers.md#readers-share-the-disk`), reviewing nothing else, whose report names
  what it left unreached. A later round runs the cell again, as an earlier round's verdicts describe
  another tree.
- **Why.** #2543's eighth reader ran about 40 commands of about 110 edited rules. From the ninth, a
  reader of the commands alone ran 108 of 130 rule blocks, the rest holding none or not runnable
  there, and one of the removed spans reached every span (#2579).
- **Probe.** Each brief names its one cell, and each report counts what it left unreached.

## Give readers run at once a share of the disk each
`readers-share-the-disk`

- **Rule.** Before readers run at once, read free disk (`df -h /`) and give each brief a share and
  a floor, below which it frees its own caches before a run, each worker's `GOCACHE` bounded as
  `.claude/skills/morphic-verifying-changes/references/mutation.md#mutant-run-owns-its-cache` says.
  Before the next round, remove each finished reader's directory and worktree, its cited probe logs
  kept aside.
- **Why.** In #2543's eleventh round three readers left 1.2 GB free and a build failed with
  `no space left on device`, beside 6.9 GB of finished rounds' directories. Later briefs named a 5
  or 7 GB share and a 3 GB floor, the directories went after each round, and no later round
  records a full disk (#2591).
- **Probe.** Each brief names its share and floor; before the next round, `git worktree list` names
  none of the last round's readers.

## Name the skills each reader loaded, and leave an angle without its skills unreached
`round-names-loaded-skills`

- **Rule.** A round's report names the skills each of its readers loaded, the main session's
  included. An angle run without the skills `SKILL.md`'s table names for it leaves its cells
  unreached, whatever it found.
- **Why.** Four rounds of #1937, #1938 and #1940 left angles' skills unloaded, three loading the
  review skill alone, while #1940's first round, asked to name what it loaded, loaded every angle's
  (#1937, #1938, #1940).
- **Probe.** The report's `skills` line names, for each reader, every skill the table lists for the
  angles it ran.

## Read each cell a reader resolved against what its rule asks
`audit-what-a-reader-cleared`

- **Rule.** Before a delegated reader's round counts, read each cell its report settles against
  the rule that cell answers to, and reopen one settled on less than it asks: a mutant judged
  equivalent on this tree's inputs alone
  (`.claude/skills/morphic-verifying-changes/references/mutation.md#equivalent-means-every-input`),
  an issue or file read in part, a class sampled
  (`references/claims-and-process.md#sweep-each-claim-class`). The next round reads it.
- **Why.** On #1522, round 3 judged a mutant dropping `normpath` equivalent because no path on the
  tree held a `.` or `..` segment, and round 4 cleared #1266's asks on lines cut at about 450
  characters; the round after each found a defect there (#1522).
- **Probe.** Each round's report lists the cells it reopened, each with what its clearance lacked.
