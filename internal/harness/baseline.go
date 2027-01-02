// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// unclassified is the reason Write gives a line it adds. No reason map names
// it, so Compare holds the line unreasoned until someone gives it one.
const unclassified = "unclassified"

// Finding is what an oracle found at one case: the case's name, and Signature,
// the first line of the oracle result's Detail.
type Finding struct{ Name, Signature string }

// FindingsBaseline is an oracle's known findings at the core cases, by name,
// each with its signature and the reason it is recorded: a file of lines
// "name<TAB>signature<TAB>reason", a line starting "#" a comment.
type FindingsBaseline map[string]baselineEntry

// baselineEntry is one line of a FindingsBaseline.
type baselineEntry struct{ signature, reason string }

// ReadFindingsBaseline reads a baseline file. A line that is not a comment,
// blank, or three non-empty fields between tabs, and a name listed twice, are
// errors.
func ReadFindingsBaseline(data []byte) (FindingsBaseline, error) {
	baseline := FindingsBaseline{}
	n := 0
	for line := range strings.Lines(string(data)) {
		n++
		line = strings.TrimSuffix(line, "\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || slices.Contains(fields, "") {
			return nil, fmt.Errorf("harness: baseline line %d: want name, signature and reason between tabs, got %q", n, line)
		}
		if _, dup := baseline[fields[0]]; dup {
			return nil, fmt.Errorf("harness: baseline line %d: %q is listed twice", n, fields[0])
		}
		baseline[fields[0]] = baselineEntry{signature: fields[1], reason: fields[2]}
	}
	return baseline, nil
}

// Compare checks findings, every finding an oracle made at the core cases,
// against b, whose reasons must be keys of reasons. It returns, each sorted, a
// finding b does not list, one it lists with another Signature, a line naming
// no finding, and a line whose reason reasons does not name, such as
// "unclassified".
func (b FindingsBaseline) Compare(findings []Finding, reasons map[string]string) (unlisted, changed, stale, unreasoned []string) {
	seen := make(map[string]bool, len(findings))
	for _, finding := range findings {
		seen[finding.Name] = true
		entry, ok := b[finding.Name]
		switch {
		case !ok:
			unlisted = append(unlisted, finding.Name+"\t"+finding.Signature)
		case entry.signature != finding.Signature:
			changed = append(changed, fmt.Sprintf("%s: listed %q, found %q", finding.Name, entry.signature, finding.Signature))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(b)) {
		if !seen[name] {
			stale = append(stale, name+"\t"+b[name].signature)
		}
		if _, ok := reasons[b[name].reason]; !ok {
			unreasoned = append(unreasoned, name+"\t"+b[name].reason)
		}
	}
	slices.Sort(unlisted)
	slices.Sort(changed)
	return unlisted, changed, stale, unreasoned
}

// Matches reports whether b lists finding at as, with finding's Signature: as
// is finding's case's own name, or the name of the core case it projects to
// (Result.CoreProjection).
func (b FindingsBaseline) Matches(finding Finding, as string) bool {
	entry, ok := b[as]
	return ok && entry.signature == finding.Signature
}

// Write renders findings as a baseline ReadFindingsBaseline reads back: header
// as comment lines, then a line per finding, by name, keeping the reason b
// gives its name, and "unclassified" for a name b does not list. A Signature
// that is empty or holds a tab writes a line ReadFindingsBaseline refuses, so
// an oracle's signature line is neither.
func (b FindingsBaseline) Write(header string, findings []Finding) []byte {
	var out strings.Builder
	for line := range strings.Lines(header) {
		out.WriteString(strings.TrimRight("# "+strings.TrimSuffix(line, "\n"), " ") + "\n")
	}
	sorted := slices.SortedFunc(slices.Values(findings), func(a, b Finding) int { return cmp.Compare(a.Name, b.Name) })
	for _, finding := range sorted {
		reason := unclassified
		if entry, ok := b[finding.Name]; ok {
			reason = entry.reason
		}
		out.WriteString(finding.Name + "\t" + finding.Signature + "\t" + reason + "\n")
	}
	return []byte(out.String())
}

// Findings returns what oracle found in each of results, in their order, and
// each skip its baseline lists as it lists a finding (listed), whose Signature
// is "skipped: <reason>".
func Findings(results []Result, oracle Oracle) []Finding {
	var out []Finding
	for _, result := range results {
		for _, oracleResult := range result.OracleResults {
			if oracleResult.Oracle == oracle && listed(oracleResult) {
				out = append(out, findingOf(result, oracleResult))
			}
		}
	}
	return out
}

// listed reports whether a baseline lists oracleResult: a failure, or one of
// the two skips no case should draw. A case is written to compile and each
// group to be evaluated, so a document that draws an error and an instance
// nothing evaluated show as a new finding does. A spelling the oracle cannot
// compare, for a relocation that collides or a document nested too deep, is
// listed by none.
func listed(oracleResult OracleResult) bool {
	return oracleResult.Failed() || oracleResult.SkipReason == SkipErrorDiagnostic || oracleResult.SkipReason == SkipInstanceNotFound
}

// findingOf is the Finding oracleResult, a result of caseResult a baseline
// lists, makes.
func findingOf(caseResult Result, oracleResult OracleResult) Finding {
	if !oracleResult.Evaluated() {
		return Finding{Name: caseResult.Spec, Signature: skippedSignature(oracleResult.SkipReason)}
	}
	findingSignature, _, _ := strings.Cut(oracleResult.Detail, "\n")
	return Finding{Name: caseResult.Spec, Signature: findingSignature}
}

// skippedSignature is the Signature of a skip for reason.
func skippedSignature(reason SkipReason) string { return "skipped: " + string(reason) }

// Unexplained returns, of results, those baselines do not explain: a result a
// fault ended (Result.Faulted), whole, and one with a finding (explained) its
// oracle's baseline does not explain, which holds the oracle results of such
// findings alone, the first its outcome. A skip the baseline lists as a
// finding and does not list here is held as a finding of OutcomeSkipped, so
// whatever reads findings reads it.
func Unexplained(results []Result, baselines map[Oracle]FindingsBaseline) []Result {
	run := byName(results)
	var out []Result
	for _, result := range results {
		if result.Faulted() {
			out = append(out, result)
			continue
		}
		var left []OracleResult
		for _, oracleResult := range result.OracleResults {
			if !listed(oracleResult) || explained(baselines[oracleResult.Oracle], run, result, oracleResult) {
				continue
			}
			if !oracleResult.Evaluated() {
				oracleResult = OracleResult{Oracle: oracleResult.Oracle, Outcome: OutcomeSkipped, Detail: skippedSignature(oracleResult.SkipReason)}
			}
			left = append(left, oracleResult)
		}
		if len(left) > 0 {
			out = append(out, Result{Spec: result.Spec, CoreProjection: result.CoreProjection, Parts: result.Parts, Outcome: left[0].Outcome,
				Detail: left[0].Detail, OracleResults: left})
		}
	}
	return out
}

// byName indexes the results naming parts (Result.Parts) by name, and nil
// where none does.
func byName(results []Result) map[string]Result {
	if !slices.ContainsFunc(results, func(result Result) bool { return len(result.Parts) > 0 }) {
		return nil
	}
	out := make(map[string]Result, len(results))
	for _, result := range results {
		out[result.Spec] = result
	}
	return out
}

// explained reports whether baseline, or run, the results of the same run by
// name, explains oracleResult, a result of caseResult its baseline lists:
// baseline matches what oracleResult found at caseResult's own name or at the
// core case caseResult projects to; or oracleResult is a spelling of a case
// writing two keywords whose every place it differs at, a part of its
// Signature, is a place a spelling of either part differs at in run. Each part
// is held to the baselines itself, so a place forgiven here is one already
// baselined or reported where it sits alone.
func explained(baseline FindingsBaseline, run map[string]Result, caseResult Result, oracleResult OracleResult) bool {
	finding := findingOf(caseResult, oracleResult)
	if baseline.Matches(finding, caseResult.Spec) || baseline.Matches(finding, caseResult.CoreProjection) {
		return true
	}
	if oracleResult.Oracle != OracleSpelling || len(caseResult.Parts) == 0 {
		return false
	}
	places := map[string]bool{}
	for _, name := range caseResult.Parts {
		part, ok := run[name]
		if !ok {
			continue
		}
		for _, partResult := range part.OracleResults {
			if partResult.Oracle == oracleResult.Oracle && listed(partResult) {
				for place := range strings.SplitSeq(findingOf(part, partResult).Signature, ",") {
					places[place] = true
				}
			}
		}
	}
	for place := range strings.SplitSeq(finding.Signature, ",") {
		if !places[place] {
			return false
		}
	}
	return true
}
