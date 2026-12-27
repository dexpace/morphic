// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/ir"
)

// FailThreshold is the lowest severity a finding is rated at that fails a run,
// spelled as that severity, or FailOnNone. The engine evaluates a run once its
// passes have reported and its triage has applied to their diagnostics, again
// once a run's targets have generated and their writes are reconciled, and
// records the verdict as Result.Failed, so the CLI's exit status and any other
// driver's decision to go on rest on one rule rather than on each caller's
// reading of the diagnostics.
type FailThreshold string

// The thresholds a run takes, from the default through the stricter ones to
// FailOnNone, the most lenient. The zero value is FailOnError.
const (
	// FailOnError fails a run on an error: the document may say something the
	// spec does not, so nothing should be built on it unasked.
	FailOnError = FailThreshold(ir.SeverityError)
	// FailOnWarning fails a run on a warning too, for a stricter gate.
	FailOnWarning = FailThreshold(ir.SeverityWarning)
	// FailOnInfo fails a run on any diagnostic, for a gate that admits nothing
	// the compiler had to note, a construct it degraded among them.
	FailOnInfo = FailThreshold(ir.SeverityInfo)
	// FailOnNone fails only a run that produced no document, for a caller that
	// wants the document whatever its diagnostics say.
	FailOnNone FailThreshold = "none"
)

// ErrUnknownFailThreshold reports a RunOptions.FailOn naming no threshold. It
// is a Go error rather than a diagnostic for the reason ErrUnknownPass is: the
// run was misconfigured, and the spec is not at fault.
var ErrUnknownFailThreshold = errors.New("unknown fail-on threshold")

// errUnknownSeverity reports a stage that broke its contract by reporting a
// diagnostic of a severity the IR does not define. No threshold can rank it,
// and ranking it below them all would let a misspelt error through every gate.
var errUnknownSeverity = errors.New("unknown diagnostic severity")

// ParseFailThreshold reads a threshold spelled as its value, for a caller
// taking it as text. The empty string is refused here, unlike in RunOptions: a
// caller that read text was handed a value, and an empty one is a mistake to
// report rather than the default to assume.
func ParseFailThreshold(s string) (FailThreshold, error) {
	if s == "" {
		return "", unknownFailThreshold(s)
	}
	if _, err := FailThreshold(s).resolve(); err != nil {
		return "", err
	}
	return FailThreshold(s), nil
}

// threshold is a FailThreshold that resolve accepted: the rank of the least
// severe finding that fails a run. FailOnNone's lies past every severity's, so
// no finding reaches it. Being a type of its own keeps an unresolved
// FailThreshold from judging a run, and its zero value fails a run on every
// finding no rule suppressed, so a threshold never resolved fails closed.
type threshold int

// resolve reads f as the threshold a run is evaluated at, the zero value as
// FailOnError, and refuses a value naming none.
func (f FailThreshold) resolve() (threshold, error) {
	if f == "" {
		f = FailOnError
	}
	if f == FailOnNone {
		return threshold(len(ir.Severities())), nil
	}
	if rank, known := ir.Severity(f).Rank(); known {
		return threshold(rank), nil
	}
	return 0, unknownFailThreshold(string(f))
}

// unknownFailThreshold reports s as naming no threshold, and names every one
// that exists, most severe first.
func unknownFailThreshold(s string) error {
	names := append(ir.SeverityNames(), string(FailOnNone))
	return fmt.Errorf("engine: fail-on %q (known: %s): %w", s, strings.Join(names, ", "), ErrUnknownFailThreshold)
}

// fails reports whether a run that produced doc and findings fails at t: it
// fails when it holds no document, and otherwise when a finding no rule
// suppressed is at t or above. A finding reported at a severity the IR does
// not declare is refused at every threshold, FailOnNone's included, whatever a
// rule overrides it to, because a stage that broke its contract is the caller's
// to hear about whatever gate they chose.
func (t threshold) fails(doc *ir.Document, findings []triage.Finding) (bool, error) {
	failed := doc == nil
	for _, finding := range findings {
		diagnostic := finding.Diagnostic
		if !diagnostic.Severity.Valid() {
			return false, fmt.Errorf("engine: diagnostic %q has severity %q: %w",
				diagnostic.Code, diagnostic.Severity, errUnknownSeverity)
		}
		rank, ranked := finding.Severity.Rank()
		if !ranked {
			return false, fmt.Errorf("engine: diagnostic %q is rated at severity %q: %w",
				diagnostic.Code, finding.Severity, errUnknownSeverity)
		}
		failed = failed || !finding.Suppressed && threshold(rank) >= t
	}
	return failed, nil
}

// evaluate applies the run's rules to res's diagnostics, records the findings
// and unused rules on res, and sets Result.Failed at the run's threshold. It
// returns res, or the error fails refused it with.
//
// changesets is what the run reconciled to write, nil before it generates. A
// rule is shown to have outlived its diagnostic only where the run ran all that
// reports its code (targetRun.unusedRules). A run that produced no document
// stopped short of most of the diagnostics a rule is written for, so it lists
// none.
func (r preparedRun) evaluate(res *Result, changesets []filesync.Changeset) (*Result, error) {
	findings, unmatched := r.rules.Apply(res.Diagnostics)
	failed, err := r.failOn.fails(res.Document, findings)
	if err != nil {
		return nil, err
	}
	var unused []triage.Rule
	if res.Document != nil {
		unused = r.targetRun.unusedRules(unmatched, changesets)
	}
	res.Findings, res.UnusedRules, res.Failed = findings, unused, failed
	return res, nil
}
