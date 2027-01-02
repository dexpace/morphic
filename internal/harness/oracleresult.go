// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// Oracle names one of the checks Check applies to a spec.
type Oracle string

// The oracles, in the order Check applies them. Each finds one Outcome, which
// Oracle.finds names.
const (
	OracleNoPanic           Oracle = "no-panic"
	OracleInvariants        Oracle = "invariants"
	OracleNoErrorDiagnostic Oracle = "no-error-diagnostic"
	OracleRoundTrip         Oracle = "round-trip"
	OracleDeterminism       Oracle = "determinism"
	OracleIdempotence       Oracle = "idempotence"
	OracleOrder             Oracle = "order-invariance"
	OracleSequenceOrder     Oracle = "sequence-order-invariance"
)

// The case oracles, in the order CheckCase applies them: the first two compare
// a case with a neighbour, the third holds it to the instances it writes
// (CaseDocument says which).
const (
	// OracleSpelling holds a case to the partner spelling it must equal.
	OracleSpelling Oracle = "spelling"
	// OraclePresence holds a case to the case leaving its construct out and
	// to the case writing its other value.
	OraclePresence Oracle = "presence"
	// OracleInstance holds each valid instance a case writes as a default to
	// the type it compiles to.
	OracleInstance Oracle = "instance"
)

// Oracles returns every oracle in the order Check applies them.
func Oracles() []Oracle {
	return []Oracle{
		OracleNoPanic, OracleInvariants, OracleNoErrorDiagnostic, OracleRoundTrip,
		OracleDeterminism, OracleIdempotence, OracleOrder, OracleSequenceOrder,
	}
}

// CaseOracles returns every case oracle in the order CheckCase applies them.
func CaseOracles() []Oracle {
	return []Oracle{OracleSpelling, OraclePresence, OracleInstance}
}

// finds returns the outcome o reports when it fires, and false for a name that
// is no oracle.
func (o Oracle) finds() (Outcome, bool) {
	switch o {
	case OracleNoPanic:
		return OutcomePanic, true
	case OracleInvariants:
		return OutcomeViolations, true
	case OracleNoErrorDiagnostic:
		return OutcomeErrorDiag, true
	case OracleRoundTrip:
		return OutcomeRoundTrip, true
	case OracleDeterminism:
		return OutcomeNondeterministic, true
	case OracleIdempotence:
		return OutcomeNonIdempotent, true
	case OracleOrder:
		return OutcomeOrderDependent, true
	case OracleSequenceOrder:
		return OutcomeSequenceOrderDependent, true
	case OracleSpelling:
		return OutcomeSpellingDependent, true
	case OraclePresence:
		return OutcomeNotCarried, true
	case OracleInstance:
		return OutcomeInstanceExcluded, true
	default:
		return "", false
	}
}

// idle returns why oracle, a case oracle, skips a case when the case's document
// gives it nothing to compare, and "" for an oracle that is none. A case oracle
// CheckCase holds no entry for is skipped with this reason.
func idle(oracle Oracle) SkipReason {
	switch oracle {
	case OracleSpelling:
		return SkipNoPartner
	case OraclePresence:
		return SkipNoConstruct
	case OracleInstance:
		return SkipNoInstance
	default:
		return ""
	}
}

// notReached is why an oracle a fault ended the run before is skipped.
func notReached(Oracle) SkipReason { return SkipNotReached }

// SkipReason explains why an oracle did not evaluate a spec. A sweep counts
// each reason (Summary), so an oracle that could not run is never read as one
// that passed.
type SkipReason string

// Why an oracle skips a spec. The reasons after SkipNoDocument are the two
// order oracles' alone: what a permutation cannot rewrite faithfully, or
// leaves nothing to compare.
const (
	// SkipNotReached: the run ended before the oracle, as Result.Outcome
	// says: a panic, a Go error, or a source no registered compiler takes.
	SkipNotReached SkipReason = "not reached"
	// SkipNoDocument: the compile refused the source, so there is no
	// document to hold to the oracle.
	SkipNoDocument SkipReason = "no document"
	// SkipNotYAML: the source does not parse as YAML, so it cannot be
	// permuted.
	SkipNotYAML SkipReason = "not YAML"
	// SkipDuplicateKey: a mapping declares one key twice, so reversing it
	// changes which declaration wins.
	SkipDuplicateKey SkipReason = "duplicate key"
	// SkipAnchorRedefined: two nodes carry one anchor name, so moving them
	// can rebind an alias to the other.
	SkipAnchorRedefined SkipReason = "anchor redefined"
	// SkipTooDeep: the source nests deeper than any document the compiler
	// admits, or what the sequence-order oracle compares nests past its own
	// bound.
	SkipTooDeep SkipReason = "too deep"
	// SkipTooManyDocuments: the source is a stream of more documents than
	// the rewrite reads.
	SkipTooManyDocuments SkipReason = "too many documents"
	// SkipUnencodable: the parsed source does not encode again.
	SkipUnencodable SkipReason = "does not re-encode"
	// SkipPermutationUnparsable: the permuted source does not parse again,
	// which is the rewrite's own fault.
	SkipPermutationUnparsable SkipReason = "permutation does not parse"
	// SkipNothingToPermute: the permutation changes nothing, so both orders
	// are one: no mapping holds two entries, or no allOf or required sequence
	// of two or more is the sequence-order oracle's to reverse.
	SkipNothingToPermute SkipReason = "nothing to permute"
	// SkipReencodingNoSpec: the source re-encoded reads as no spec any
	// registered compiler takes, so there is no baseline to compare with.
	SkipReencodingNoSpec SkipReason = "re-encoding is no spec"
	// SkipReencodingRefused: the source compiles to a document and its
	// re-encoding to none, so the two orders would compare a refusal the
	// rewrite made rather than what the source compiles to.
	SkipReencodingRefused SkipReason = "re-encoding refused"
	// SkipReadsAnotherFile: the source's compile reads another file, which
	// can name an element of a sequence by its index. The sequence-order
	// oracle reverses the source alone and reads no other file's references,
	// so reversing would change what such a reference names.
	SkipReadsAnotherFile SkipReason = "reads another file"
	// SkipReferenceCycle: nodes beneath the sequences the sequence-order
	// oracle reverses name each other in a cycle of two or more. What tells
	// such nodes apart would follow which of them the comparison met first,
	// not what they say.
	SkipReferenceCycle SkipReason = "reference cycle"
)

// Why a case oracle skips a case.
const (
	// SkipNoPartner: the case names no spelling it must equal.
	SkipNoPartner SkipReason = "no partner"
	// SkipRelocationCollides: two names of one object read alike once
	// relocated to the partner's coordinates, so the comparison would lose one.
	SkipRelocationCollides SkipReason = "relocation collides"
	// SkipNoConstruct: the case names no case leaving its construct out,
	// as for the case writing no construct and for a construct's other value.
	SkipNoConstruct SkipReason = "no construct"
	// SkipNoInstance: the case writes no instance.
	SkipNoInstance SkipReason = "no instance"
	// SkipInstanceNotFound: the compiled document does not hold an instance
	// where the case wrote it, so nothing evaluated it.
	SkipInstanceNotFound SkipReason = "instance not found"
	// SkipErrorDiagnostic: a document the oracle compares draws an error
	// diagnostic, so it compares a refusal rather than what the case says.
	SkipErrorDiagnostic SkipReason = "error diagnostic"
)

// OracleResult is one oracle's result for one spec: it evaluated and passed
// (Outcome is OutcomeOK), evaluated and failed (Outcome is the oracle's
// failure outcome, described by Detail), or was skipped (SkipReason explains
// why, and Outcome is empty).
type OracleResult struct {
	// Oracle is the oracle answering.
	Oracle Oracle
	// Outcome is OutcomeOK or the oracle's failure outcome; empty exactly when
	// skipped.
	Outcome Outcome
	// SkipReason is why the oracle did not evaluate the spec; empty exactly
	// when evaluated.
	SkipReason SkipReason
	// Detail describes a failure; empty otherwise.
	Detail string
}

// Evaluated reports whether the oracle evaluated the spec.
func (r OracleResult) Evaluated() bool { return r.SkipReason == "" }

// Failed reports whether the oracle evaluated the spec and found a failure.
func (r OracleResult) Failed() bool { return r.Evaluated() && r.Outcome != OutcomeOK }

// passed is oracle's result on a spec it evaluated with no failure.
func passed(oracle Oracle) OracleResult { return OracleResult{Oracle: oracle, Outcome: OutcomeOK} }

// failed is oracle's result on a spec that failed with detail. A detail is
// required: a failure nobody can read is no failure.
func failed(oracle Oracle, detail string) OracleResult {
	outcome, ok := oracle.finds()
	if !ok || detail == "" {
		panic(fmt.Sprintf("harness: finding %q by %q", detail, oracle))
	}
	return OracleResult{Oracle: oracle, Outcome: outcome, Detail: detail}
}

// skipped is oracle's result on a spec it did not evaluate, for reason why.
func skipped(oracle Oracle, why SkipReason) OracleResult {
	if why == "" {
		panic(fmt.Sprintf("harness: %q skipped for no reason", oracle))
	}
	return OracleResult{Oracle: oracle, SkipReason: why}
}

// resultOf returns the OracleResult of o for a check reporting ok, or a failure
// with detail.
func (o Oracle) resultOf(detail string, ok bool) OracleResult {
	if ok {
		return passed(o)
	}
	return failed(o, detail)
}

// tally is what Summary counts for one oracle.
type tally struct {
	evaluated, failed int
	skipped           map[SkipReason]int
}

// Summary renders, for each oracle in Check's order, how many of the results
// it evaluated, how many failed, and how many were skipped, by reason. A result
// missing an oracle's entry, which no Check returns, counts as not reached.
func Summary(results []Result) string { return summary(results, Oracles()) }

// CaseSummary renders what Summary does of CheckCases' results, for each case
// oracle in CheckCase's order.
func CaseSummary(results []Result) string { return summary(results, CaseOracles()) }

// summary renders, for each of oracles in order, what Summary says of it.
func summary(results []Result, oracles []Oracle) string {
	tallies := make(map[Oracle]*tally, len(oracles))
	for _, oracle := range oracles {
		tallies[oracle] = &tally{skipped: map[SkipReason]int{}}
	}
	for _, result := range results {
		answered := map[Oracle]OracleResult{}
		for _, oracleResult := range result.OracleResults {
			answered[oracleResult.Oracle] = oracleResult
		}
		for _, oracle := range oracles {
			count(tallies[oracle], answered[oracle])
		}
	}

	width := 0
	for _, oracle := range oracles {
		width = max(width, utf8.RuneCountInString(string(oracle)))
	}
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "%-*s %9s %6s %7s\n", width, "oracle", "evaluated", "failed", "skipped")
	for _, oracle := range oracles {
		counts := tallies[oracle]
		line := fmt.Sprintf("%-*s %9d %6d %7d", width, oracle, counts.evaluated, counts.failed, total(counts.skipped))
		if reasons := reasonsOf(counts.skipped); reasons != "" {
			line += "  " + reasons
		}
		_, _ = fmt.Fprintln(&b, line)
	}
	return b.String()
}

// count adds result to counts; a zero OracleResult is an oracle the Result has
// no entry for.
func count(counts *tally, result OracleResult) {
	switch {
	case result.Oracle == "":
		counts.skipped[SkipNotReached]++
	case !result.Evaluated():
		counts.skipped[result.SkipReason]++
	default:
		counts.evaluated++
		if result.Failed() {
			counts.failed++
		}
	}
}

// total is how many skips byReason holds.
func total(byReason map[SkipReason]int) int {
	n := 0
	for _, c := range byReason {
		n += c
	}
	return n
}

// reasonsOf renders byReason as "reason count" pairs, most frequent first and
// alphabetical among equals, so a summary reads the same on every run.
func reasonsOf(byReason map[SkipReason]int) string {
	reasons := slices.SortedFunc(maps.Keys(byReason), func(a, b SkipReason) int {
		return cmp.Or(cmp.Compare(byReason[b], byReason[a]), cmp.Compare(a, b))
	})
	parts := make([]string, len(reasons))
	for i, reason := range reasons {
		parts[i] = fmt.Sprintf("%s %d", reason, byReason[reason])
	}
	return strings.Join(parts, ", ")
}
