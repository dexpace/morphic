// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package triage

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// Finding is one diagnostic after a Ruleset has been applied to it.
type Finding struct {
	// Diagnostic is the diagnostic as its stage reported it, its own severity
	// included.
	Diagnostic ir.Diagnostic `json:"diagnostic"`
	// Severity is the effective severity: the rule's, or the reported one when
	// no rule overrides it.
	Severity ir.Severity `json:"severity"`
	// Suppressed reports that a rule suppressed the finding, which then fails a
	// run at no threshold.
	Suppressed bool `json:"suppressed,omitzero"`
	// Rule is the rule that matched the finding, or nil for none.
	Rule *Rule `json:"rule,omitzero"`
}

// Apply evaluates each of diags under s, index for index, and returns the rules
// that matched none of them, in the order s holds them. A diagnostic meets one
// rule: the one placed at its pointer in the spec, else the one placed at its
// node, else the one naming its code alone. A severity no rule matches is left
// as reported, unknown ones included, which the caller judges.
//
// Each Finding.Rule points into a copy of s's rules made for the call, so one
// call's findings share nothing with another's.
func (s Ruleset) Apply(diags []ir.Diagnostic) ([]Finding, []Rule) {
	rules := slices.Clone(s.rules)
	matched := make([]bool, len(rules))
	var findings []Finding
	if len(diags) > 0 {
		findings = make([]Finding, len(diags))
	}
	for i, diagnostic := range diags {
		findings[i] = Finding{Diagnostic: diagnostic, Severity: diagnostic.Severity}
		at, ok := s.match(diagnostic)
		if !ok {
			continue
		}
		matched[at] = true
		rule := &rules[at]
		findings[i].Rule = rule
		if rule.Suppress {
			findings[i].Suppressed = true
			continue
		}
		findings[i].Severity = rule.Severity
	}

	var unused []Rule
	for i, rule := range rules {
		if !matched[i] {
			unused = append(unused, rule)
		}
	}
	return findings, unused
}

// match returns the position of the rule diagnostic meets, and false when it
// meets none. A pointer places diagnostic in the spec only when diagnostic is
// in source 0, as a pointer locates a position of its own source alone.
func (s Ruleset) match(diagnostic ir.Diagnostic) (int, bool) {
	prov := diagnostic.Provenance
	if prov.Pointer != "" && prov.Source == 0 {
		if at, ok := s.byKey[key{code: diagnostic.Code, pointer: string(prov.Pointer)}]; ok {
			return at, true
		}
	}
	if prov.Node != "" {
		if at, ok := s.byKey[key{code: diagnostic.Code, node: prov.Node}]; ok {
			return at, true
		}
	}
	at, ok := s.byKey[key{code: diagnostic.Code}]
	return at, ok
}
