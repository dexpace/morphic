// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/harness"
)

// record is a record of three lines under a comment, a blank line among them.
const record = "# found by the spelling oracle\n" +
	"a/x\tkept record\tkept-key\n" +
	"\n" +
	"b/x\tkind\tdecorated-object\n" +
	"c/x\tbase\tunclassified\n"

// reasons are the reasons record's lines may give.
func reasons() map[string]string {
	return map[string]string{"kept-key": "#1989", "decorated-object": "#1874"}
}

func readRecord(t *testing.T) harness.FindingsBaseline {
	t.Helper()
	baseline, err := harness.ReadFindingsBaseline([]byte(record))
	require.NoError(t, err)
	return baseline
}

// TestRecorded_EachDisagreementLandsInItsOwnReturn holds Evaluate's four
// returns apart: a finding the baseline does not list, one it lists with
// another Signature, a line no finding names, and a line whose reason is no
// key.
func TestRecorded_EachDisagreementLandsInItsOwnReturn(t *testing.T) {
	found := []harness.Finding{{"d/x", "new"}, {"b/x", "kind,base"}, {"c/x", "base"}}

	unlisted, changed, stale, unreasoned := readRecord(t).Evaluate(found, reasons())

	assert.Equal(t, []string{"d/x\tnew"}, unlisted)
	assert.Equal(t, []string{`b/x: listed "kind", found "kind,base"`}, changed)
	assert.Equal(t, []string{"a/x\tkept record"}, stale)
	assert.Equal(t, []string{"c/x\tunclassified"}, unreasoned)
}

// TestRecorded_AStaleLineFails pins that a fix leaves no line behind it: a
// line whose finding is gone is reported, and the rest agree.
func TestRecorded_AStaleLineFails(t *testing.T) {
	found := []harness.Finding{{"b/x", "kind"}, {"c/x", "base"}}

	unlisted, changed, stale, _ := readRecord(t).Evaluate(found, reasons())

	assert.Empty(t, unlisted)
	assert.Empty(t, changed)
	assert.Equal(t, []string{"a/x\tkept record"}, stale)
}

// TestRecorded_WriteKeepsEachReason pins Write against ReadFindingsBaseline:
// what it writes reads back, each line found again keeps its own reason, a new
// line is unclassified, and a line not found is gone.
func TestRecorded_WriteKeepsEachReason(t *testing.T) {
	found := []harness.Finding{{"c/x", "base"}, {"b/x", "kind"}, {"a/x", "kept record"}, {"e/x", "new"}}

	out := readRecord(t).Write("found by the spelling oracle\n\nrewritten by -update", found)

	assert.Equal(t, "# found by the spelling oracle\n#\n# rewritten by -update\n"+
		"a/x\tkept record\tkept-key\n"+
		"b/x\tkind\tdecorated-object\n"+
		"c/x\tbase\tunclassified\n"+
		"e/x\tnew\tunclassified\n", string(out))
	back, err := harness.ReadFindingsBaseline(out)
	require.NoError(t, err)
	unlisted, changed, stale, unreasoned := back.Evaluate(found, reasons())
	assert.Empty(t, unlisted)
	assert.Empty(t, changed)
	assert.Empty(t, stale)
	assert.Equal(t, []string{"c/x\tunclassified", "e/x\tunclassified"}, unreasoned)
}

// TestRecorded_WriteOfAWhatNoLineHolds pins Write's limit: a Signature that is
// empty or holds a tab writes a line ReadFindingsBaseline refuses.
func TestRecorded_WriteOfAWhatNoLineHolds(t *testing.T) {
	for _, sig := range []string{"", "kind\tbase"} {
		_, err := harness.ReadFindingsBaseline(harness.FindingsBaseline{}.Write("", []harness.Finding{{Name: "a/x", Signature: sig}}))
		require.Error(t, err, "%q", sig)
		assert.Contains(t, err.Error(), "want name, signature and reason", "%q", sig)
	}
}

func TestReadRecorded_RefusesWhatNoRecordHolds(t *testing.T) {
	for _, tc := range []struct{ name, data, want string }{
		{"two fields", "a/x\tkind\n", "baseline line 1: want name, signature and reason"},
		{"four fields", "# c\na/x\tkind\tr\tmore\n", "baseline line 2: want name, signature and reason"},
		{"an empty field", "a/x\t\tr\n", "baseline line 1: want name, signature and reason"},
		{"a name listed twice", "a/x\tkind\tr\nb/x\tk\tr\na/x\tbase\tr\n", `baseline line 3: "a/x" is listed twice`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := harness.ReadFindingsBaseline([]byte(tc.data))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestRecorded_ExplainsAFindingAtItsCoreName(t *testing.T) {
	baseline := readRecord(t)
	assert.True(t, baseline.Matches(harness.Finding{Name: "b/y", Signature: "kind"}, "b/x"))
	assert.False(t, baseline.Matches(harness.Finding{Name: "b/y", Signature: "base"}, "b/x"), "another Signature")
	assert.False(t, baseline.Matches(harness.Finding{Name: "b/y", Signature: "kind"}, "b/y"), "no line at that name")
}

// caseResults are a run's results: one case each oracle passes, one the
// spelling and presence oracles find something in, one a panic ended, and one
// a panic ended after the spelling oracle found what the baseline lists.
func caseResults() []harness.Result {
	return []harness.Result{
		{Spec: "a/x", CoreEquivalent: "a/x", Outcome: harness.OutcomeOK, OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleSpelling, Outcome: harness.OutcomeOK},
		}},
		{Spec: "b/y", CoreEquivalent: "b/x", Outcome: harness.OutcomeSpellingDependent, Detail: "kind\nthe diff", OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleSpelling, Outcome: harness.OutcomeSpellingDependent, Detail: "kind\nthe diff"},
			{Oracle: harness.OraclePresence, Outcome: harness.OutcomeNotCarried, Detail: "changes nothing"},
			{Oracle: harness.OracleInstance, SkipReason: harness.SkipNoInstance},
		}},
		{Spec: "c/x", CoreEquivalent: "c/x", Outcome: harness.OutcomePanic, Detail: "boom", OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleSpelling, SkipReason: harness.SkipNotReached},
		}},
		{Spec: "a/y", CoreEquivalent: "a/x", Outcome: harness.OutcomePanic, Detail: "presence exploded", OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleSpelling, Outcome: harness.OutcomeSpellingDependent, Detail: "kept record"},
			{Oracle: harness.OraclePresence, SkipReason: harness.SkipNotReached},
		}},
	}
}

func TestFindings_AreTheFirstLineOfWhatAnOracleFound(t *testing.T) {
	results := caseResults()
	assert.Equal(t, []harness.Finding{{Name: "b/y", Signature: "kind"}, {Name: "a/y", Signature: "kept record"}},
		harness.Findings(results, harness.OracleSpelling))
	assert.Equal(t, []harness.Finding{{Name: "b/y", Signature: "changes nothing"}},
		harness.Findings(results, harness.OraclePresence))
	assert.Empty(t, harness.Findings(results, harness.OracleInstance))
}

// TestUnexplained_KeepsWhatNoRecordExplains pins what a run reports: a fault,
// whole even where the baseline explains what an oracle found before it, and a
// finding no baseline lists at its case's core name, with the oracle results
// the baseline explains taken out.
func TestUnexplained_KeepsWhatNoRecordExplains(t *testing.T) {
	results := caseResults()
	baselines := map[harness.Oracle]harness.FindingsBaseline{harness.OracleSpelling: readRecord(t)}

	got := harness.Unexplained(results, baselines)

	require.Len(t, got, 3)
	assert.Equal(t, harness.Result{
		Spec: "b/y", CoreEquivalent: "b/x", Outcome: harness.OutcomeNotCarried, Detail: "changes nothing",
		OracleResults: []harness.OracleResult{{Oracle: harness.OraclePresence, Outcome: harness.OutcomeNotCarried, Detail: "changes nothing"}},
	}, got[0])
	assert.Equal(t, results[2], got[1])
	assert.Equal(t, results[3], got[2])
	assert.Contains(t, harness.Report(got), "presence exploded", "the report names the fault beside the finding")

	bare := harness.Unexplained(results, nil)
	require.Len(t, bare, 3, "with no baseline, every finding remains")
	assert.Equal(t, harness.OutcomeSpellingDependent, bare[0].Outcome)
	assert.Equal(t, results[1].OracleResults[:2], bare[0].OracleResults)
}

// TestResult_FaultedTellsAFaultFromAFinding holds Faulted to each outcome a
// result takes: a fault is an outcome no oracle result of the result failed on.
func TestResult_FaultedTellsAFaultFromAFinding(t *testing.T) {
	results := caseResults()
	for i, want := range []bool{false, false, true, true} {
		assert.Equal(t, want, results[i].Faulted(), results[i].Spec)
	}
	panicked := harness.Result{Outcome: harness.OutcomePanic, OracleResults: []harness.OracleResult{
		{Oracle: harness.OracleNoPanic, Outcome: harness.OutcomePanic, Detail: "boom"},
	}}
	assert.False(t, panicked.Faulted(), "a spec's panic is the no-panic oracle's finding")
	assert.True(t, harness.Result{Outcome: harness.OutcomeError}.Faulted())
}

// TestFindings_ListTheDeclinesARecordHolds pins the skips a baseline lists as
// it lists a finding: any case oracle's error diagnostic and the instance
// oracle's unevaluated instance, as "skipped: <reason>", and no other skip.
// Unexplained keeps one its baseline does not list as a finding of
// OutcomeSkipped.
func TestFindings_ListTheDeclinesARecordHolds(t *testing.T) {
	results := []harness.Result{
		{Spec: "g/p", CoreEquivalent: "g/p", Outcome: harness.OutcomeOK, OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleSpelling, SkipReason: harness.SkipNoPartner},
			{Oracle: harness.OraclePresence, SkipReason: harness.SkipErrorDiagnostic},
			{Oracle: harness.OracleInstance, SkipReason: harness.SkipErrorDiagnostic},
		}},
		{Spec: "g/q", CoreEquivalent: "g/q", Outcome: harness.OutcomeOK, OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleInstance, SkipReason: harness.SkipNotEvaluated},
		}},
		{Spec: "g/r", CoreEquivalent: "g/r", Outcome: harness.OutcomeOK, OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleSpelling, SkipReason: harness.SkipRelocationCollides},
			{Oracle: harness.OraclePresence, SkipReason: harness.SkipNoConstruct},
			{Oracle: harness.OracleInstance, SkipReason: harness.SkipNoInstance},
		}},
		{Spec: "g/s", CoreEquivalent: "g/s", Outcome: harness.OutcomeOK, OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleSpelling, SkipReason: harness.SkipErrorDiagnostic},
		}},
	}
	refused := harness.Finding{Name: "g/p", Signature: "skipped: error diagnostic"}
	assert.Equal(t, []harness.Finding{refused, {Name: "g/q", Signature: "skipped: not evaluated"}},
		harness.Findings(results, harness.OracleInstance))
	assert.Equal(t, []harness.Finding{refused}, harness.Findings(results, harness.OraclePresence))
	assert.Equal(t, []harness.Finding{{Name: "g/s", Signature: "skipped: error diagnostic"}},
		harness.Findings(results, harness.OracleSpelling))

	baseline, err := harness.ReadFindingsBaseline([]byte("g/p\tskipped: error diagnostic\tremote\n"))
	require.NoError(t, err)
	got := harness.Unexplained(results, map[harness.Oracle]harness.FindingsBaseline{
		harness.OraclePresence: baseline, harness.OracleInstance: baseline,
	})
	unevaluated := harness.OracleResult{Oracle: harness.OracleInstance, Outcome: harness.OutcomeSkipped, Detail: "skipped: not evaluated"}
	uncompiled := harness.OracleResult{Oracle: harness.OracleSpelling, Outcome: harness.OutcomeSkipped, Detail: "skipped: error diagnostic"}
	assert.Equal(t, []harness.Result{
		{Spec: "g/q", CoreEquivalent: "g/q", Outcome: harness.OutcomeSkipped, Detail: "skipped: not evaluated", OracleResults: []harness.OracleResult{unevaluated}},
		{Spec: "g/s", CoreEquivalent: "g/s", Outcome: harness.OutcomeSkipped, Detail: "skipped: error diagnostic", OracleResults: []harness.OracleResult{uncompiled}},
	}, got)
	assert.False(t, got[0].Faulted())
	assert.Equal(t, "g/q skipped skipped: not evaluated\ng/s skipped skipped: error diagnostic\n", harness.Report(got))

	got = harness.Unexplained(results, map[harness.Oracle]harness.FindingsBaseline{harness.OracleInstance: baseline})
	require.Len(t, got, 3, "the presence oracle's skip remains where its baseline does not list it")
	assert.Equal(t, "g/p", got[0].Spec)
	assert.Equal(t, harness.OraclePresence, got[0].OracleResults[0].Oracle)
}

// spelt is the result of a case whose spelling found sig, projecting to
// coreEquivalent and naming parts.
func spelt(spec, coreEquivalent, sig string, parts ...string) harness.Result {
	return harness.Result{Spec: spec, CoreEquivalent: coreEquivalent, Parts: parts, Outcome: harness.OutcomeSpellingDependent,
		Detail: sig + "\nthe diff", OracleResults: []harness.OracleResult{
			{Oracle: harness.OracleSpelling, Outcome: harness.OutcomeSpellingDependent, Detail: sig + "\nthe diff"},
		}}
}

// TestUnexplained_ATwoKeywordFindingIsNewWhereNeitherPartDiffers pins how a
// spelling found at a case writing two keywords is read: explained where every
// place it differs at is one a spelling of either part differs at in the same
// run, and left to report at a place neither does, a part outside the run
// adding none. A presence finding is read against the baseline alone, and a
// line at a case's own name explains what it lists.
func TestUnexplained_ATwoKeywordFindingIsNewWhereNeitherPartDiffers(t *testing.T) {
	carriesNothing := harness.OracleResult{Oracle: harness.OraclePresence, Outcome: harness.OutcomeNotCarried,
		Detail: "changes nothing"}
	alone := spelt("none/s", "none/none", "types.unmodeled")
	alone.OracleResults = append(alone.OracleResults, carriesNothing)
	both := spelt("k/s", "k/none", "types.kind", "k/none", "none/s")
	both.OracleResults = append(both.OracleResults, carriesNothing)
	results := []harness.Result{
		spelt("k/none", "k/none", "types.kind"),
		alone,
		spelt("k/t", "k/none", "types.kind,types.unmodeled", "k/none", "none/s"),
		spelt("k/u", "k/none", "types.kind,types.base", "k/none", "none/s"),
		both,
		spelt("k/v", "k/none", "types.kind", "k/none", "gone/x"),
		spelt("q/v", "q/none", "types.kind", "gone/x"),
		spelt("own/s", "own/none", "listed"),
	}
	lines := "k/none\ttypes.kind\tr\nnone/s\ttypes.unmodeled\tr\nown/s\tlisted\tr\n"
	spelling, err := harness.ReadFindingsBaseline([]byte(lines))
	require.NoError(t, err)
	presence, err := harness.ReadFindingsBaseline([]byte("none/s\tchanges nothing\tr\n"))
	require.NoError(t, err)

	got := harness.Unexplained(results, map[harness.Oracle]harness.FindingsBaseline{
		harness.OracleSpelling: spelling, harness.OraclePresence: presence})

	left := map[string]harness.Oracle{}
	for _, result := range got {
		require.Len(t, result.OracleResults, 1, result.Spec)
		left[result.Spec] = result.OracleResults[0].Oracle
	}
	assert.Equal(t, map[string]harness.Oracle{
		"k/u": harness.OracleSpelling, "k/s": harness.OraclePresence, "q/v": harness.OracleSpelling,
	}, left)
	assert.Equal(t, []string{"k/none", "none/s"}, got[0].Parts, "a result left keeps the parts it names")
}
