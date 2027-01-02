// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package report

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/ir"
)

// errNoWriter reports a renderer handed no writer to render to.
var errNoWriter = errors.New("report: no writer to write to")

// Summary is what a run returned that the renderers read, taken from an
// engine.Result, beside what the driver adds: WriteText renders Findings,
// UnusedRules and Sources, and WriteJSON every field.
type Summary struct {
	// Failed is the run's verdict, engine.Result.Failed.
	Failed bool `json:"failed"`
	// Sources is the table each finding's Provenance.Source indexes,
	// engine.Result.Sources.
	Sources []ir.SourceInfo `json:"sources"`
	// Findings is every finding, the rules applied, engine.Result.Findings.
	Findings []triage.Finding `json:"findings"`
	// UnusedRules is engine.Result.UnusedRules: the rules no finding met.
	UnusedRules []triage.Rule `json:"unusedRules"`
	// Warnings is what kept the run from working as asked without failing it,
	// such as a cache it could not use, one line each, and never a finding.
	Warnings []string `json:"warnings"`
}

// TextOptions says how many of a run's findings WriteText shows one per line.
// Its zero value shows each finding no rule suppressed.
type TextOptions struct {
	// MinSeverity is the lowest severity shown one per line: a finding below
	// it is counted. Empty shows every severity.
	MinSeverity ir.Severity
	// MaxPerCode is how many findings of one code and severity are shown one
	// per line, the first in reported order, the rest counted. Zero shows each.
	MaxPerCode int
}

// lineWriter writes formatted lines to w until one write fails, and keeps that
// failure, so a renderer writing many lines reports the first and stops.
type lineWriter struct {
	w   io.Writer
	err error
}

// printf writes one formatted line unless an earlier write failed.
func (lw *lineWriter) printf(format string, args ...any) {
	if lw.err != nil {
		return
	}
	_, lw.err = fmt.Fprintf(lw.w, format, args...)
}

// groupKey is a code and the severity its findings carry.
type groupKey struct {
	severity ir.Severity
	code     string
}

// group is the findings of one code at one severity: how many are shown one
// per line and how many only counted.
type group struct {
	groupKey
	shown    int
	withheld int
}

// WriteText writes summary's findings to w for a person, one per line as
// "<severity> <code><location>: <message>" at the effective severity, in
// reported order, as many as opts admits. Then, indented so no line parser
// reads it as a finding: a line per code and severity it withheld findings of,
// the unused rules as findings are, and, once a finding was withheld or
// suppressed, a tally. It escapes every string a spec can write (printable).
//
// It refuses a nil w and options naming no severity or a negative count, and
// stops at the first write that fails, returning its error.
func WriteText(w io.Writer, summary Summary, opts TextOptions) error {
	if w == nil {
		return errNoWriter
	}
	minRank, err := opts.minRank()
	if err != nil {
		return err
	}
	lw := &lineWriter{w: w}
	var groups []*group
	byKey := map[groupKey]*group{}
	suppressed := 0
	for _, finding := range summary.Findings {
		if finding.Suppressed {
			suppressed++
			continue
		}
		at := groupKey{severity: finding.Severity, code: finding.Diagnostic.Code}
		groupValue, seen := byKey[at]
		if !seen {
			groupValue = &group{groupKey: at}
			byKey[at], groups = groupValue, append(groups, groupValue)
		}
		rank, ranked := finding.Severity.Rank()
		if (ranked && rank < minRank) || (opts.MaxPerCode > 0 && groupValue.shown == opts.MaxPerCode) {
			groupValue.withheld++
			continue
		}
		groupValue.shown++
		lw.printf("%s\n", line(finding, summary.Sources))
	}
	writeFooter(lw, summary, groups, suppressed, opts.MaxPerCode)
	return lw.err
}

// minRank returns the rank of the lowest severity o shows, or why o is invalid.
func (o TextOptions) minRank() (int, error) {
	if o.MaxPerCode < 0 {
		return 0, fmt.Errorf("report: %d findings of a code is no count to show", o.MaxPerCode)
	}
	if o.MinSeverity == "" {
		return 0, nil
	}
	rank, ranked := o.MinSeverity.Rank()
	if !ranked {
		return 0, fmt.Errorf("report: invalid severity %q", string(o.MinSeverity))
	}
	return rank, nil
}

// writeFooter writes what follows the findings WriteText shows: what it
// withheld of each group, the unused rules, and the tally once anything was
// withheld or suppressed.
func writeFooter(lw *lineWriter, summary Summary, groups []*group, suppressed, maxPerCode int) {
	withheld := suppressed
	for _, group := range groups {
		withheld += group.withheld
		switch {
		case group.withheld == 0:
		case group.shown > 0:
			lw.printf("  %d more %s %s not shown\n", group.withheld, printable(string(group.severity)), printable(group.code))
		default:
			lw.printf("  %d %s %s not shown\n", group.withheld, printable(string(group.severity)), printable(group.code))
		}
	}
	writeUnused(lw, summary.UnusedRules, maxPerCode)
	if withheld == 0 {
		return
	}
	counts := map[ir.Severity]int{}
	for _, finding := range summary.Findings {
		if !finding.Suppressed {
			counts[finding.Severity]++
		}
	}
	var tally strings.Builder
	for _, sev := range slices.Backward(ir.Severities()) {
		fmt.Fprintf(&tally, "%d %s, ", counts[sev], sev)
	}
	lw.printf("  %d of %d findings shown: %s%d suppressed\n", len(summary.Findings)-withheld, len(summary.Findings), tally.String(), suppressed)
}

// writeUnused writes a line naming each unused rule, the first perCode of each
// code when perCode is positive, then a line counting the rest of that code:
// a file of rules written for every finding of a spec can leave thousands
// unused once the spec is fixed.
func writeUnused(lw *lineWriter, unused []triage.Rule, perCode int) {
	var codes []string
	named, more := map[string]int{}, map[string]int{}
	for _, rule := range unused {
		if _, seen := named[rule.Code]; !seen {
			codes = append(codes, rule.Code)
		}
		if perCode > 0 && named[rule.Code] == perCode {
			more[rule.Code]++
			continue
		}
		named[rule.Code]++
		lw.printf("  triage rule for %s%s matched no diagnostic\n", printable(rule.Code), rulePlace(rule))
	}
	for _, code := range codes {
		if more[code] > 0 {
			lw.printf("  %d more of the triage rules for %s matched no diagnostic\n", more[code], printable(code))
		}
	}
}

// rulePlace spells where rule rules, leading space included: " at <pointer>",
// " at node <node>", or nothing for a rule naming its code alone.
func rulePlace(rule triage.Rule) string {
	switch {
	case rule.Pointer != "":
		return " at " + printable(string(rule.Pointer))
	case rule.Node != "":
		return " at node " + printable(rule.Node)
	default:
		return ""
	}
}

// line renders finding as WriteText writes it, newline aside.
func line(finding triage.Finding, sources []ir.SourceInfo) string {
	diagnostic := finding.Diagnostic
	return printable(string(finding.Severity)) + " " + printable(diagnostic.Code) + location(sources, diagnostic.Provenance) +
		writer(sources, diagnostic.Provenance) + ": " + printable(diagnostic.Message)
}

// location renders the "where" of a diagnostic line, leading space included,
// as the first of these that applies: " <path>:<line>:<column> (#<pointer>)"
// for a position and a pointer, the position first so editors link it;
// " <path>#<pointer>" for a pointer; " <path>:<line>:<column>" for a position;
// " <path>" for the source as a whole; and the bare node for an IR-space node.
//
// A locator whose index names no entry of sources is spelled without a path,
// and a finding naming neither a source nor a node prints nothing rather than
// a guess. Each part is escaped (printable).
func location(sources []ir.SourceInfo, prov ir.Provenance) string {
	path := printable(sourcePath(sources, prov.Source))
	pointer := printable(string(prov.Pointer))
	switch {
	case pointer != "" && prov.Position.Line > 0:
		return " " + onPath(path, ":", positionText(prov.Position)) + " (#" + pointer + ")"
	case pointer != "":
		return " " + onPath(path, "#", pointer)
	case prov.Position.Line > 0:
		return " " + onPath(path, ":", positionText(prov.Position))
	case path != "":
		return " " + path
	case prov.Node != "":
		return " " + printable(prov.Node)
	default:
		return ""
	}
}

// writer renders who wrote what prov locates, leading space included, as
// " (written by <path>)" when an input other than its Source did, and nothing
// otherwise, nor for a writer index naming no entry of sources.
func writer(sources []ir.SourceInfo, prov ir.Provenance) string {
	if prov.WrittenBy == 0 {
		return ""
	}
	path := sourcePath(sources, prov.WrittenBy)
	if path == "" {
		return ""
	}
	return " (written by " + printable(path) + ")"
}

// onPath spells locator against path, joined by sep, or alone when no path
// resolved.
func onPath(path, sep, locator string) string {
	if path == "" {
		return locator
	}
	return path + sep + locator
}

// positionText spells a position as <line>:<column>, or <line> alone when the
// producer knows no column.
func positionText(position ir.Position) string {
	if position.Column > 0 {
		return strconv.Itoa(position.Line) + ":" + strconv.Itoa(position.Column)
	}
	return strconv.Itoa(position.Line)
}

// sourcePath resolves a diagnostic's source index to its file path, returning
// "" when the index addresses no entry of sources.
func sourcePath(sources []ir.SourceInfo, source int) string {
	if source < 0 || source >= len(sources) {
		return ""
	}
	return sources[source].Path
}
