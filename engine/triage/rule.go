// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package triage

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// ErrInvalidRule reports a rule no run can apply as written. It is a Go error
// rather than a diagnostic: the caller configured the run wrong, and the spec
// is not at fault.
var ErrInvalidRule = errors.New("invalid triage rule")

// Rule is what a caller rules about the diagnostics of one code: the severity
// they are overridden to, or that those at one place are suppressed.
//
// A rule naming no place applies to every diagnostic of its code; one naming a
// place rules every diagnostic there, one reported later included, and
// outranks a rule of its code naming none. A suppression names a place, so it
// suppresses nothing its code reports elsewhere. A place can hold a whole
// scope: a pass places a collision between two of the document's types at its
// node, "document" (#1825).
type Rule struct {
	// Code is the code a diagnostic carries, matched exactly: no part of it is
	// a pattern.
	Code string `json:"code"`
	// Pointer places the rule at the diagnostics this JSON Pointer locates in
	// the spec, the run's first source. The empty pointer places nothing, and a
	// diagnostic in another source has no place a rule names (#1804).
	Pointer jsontext.Pointer `json:"pointer,omitempty"`
	// Node places the rule at the diagnostics located at this node
	// (ir.Provenance.Node): an IR pass's about the document, or a compiler's
	// naming what it decided, as the member a fold settled.
	Node string `json:"node,omitempty"`
	// Severity is what the diagnostics the rule matches are overridden to,
	// empty for a rule that suppresses them.
	Severity ir.Severity `json:"severity,omitempty"`
	// Suppress suppresses the diagnostics the rule matches: they fail a run at
	// no threshold, and a renderer counts them rather than showing each.
	Suppress bool `json:"suppress,omitzero"`
	// Reason says why, for whoever reads the rule next. Every rule gives one.
	Reason string `json:"reason"`
}

// Ruleset is a list of rules once checked, indexed by what a diagnostic is
// matched on. Its zero value holds no rule and leaves each diagnostic as
// reported.
type Ruleset struct {
	rules []Rule
	// byKey indexes each rule by its code and the place it names, a rule naming
	// none under empty locators.
	byKey map[key]int
}

// key is what a rule matches a diagnostic on: its code, and the pointer or the
// node it names, each empty when it names no such place.
type key struct {
	code, pointer, node string
}

// keyOf returns rule's key.
func keyOf(rule Rule) key {
	return key{code: rule.Code, pointer: string(rule.Pointer), node: rule.Node}
}

// NewRuleset checks each of rules and indexes them, in the order given. A
// refusal is an error wrapping ErrInvalidRule that names the rule's position
// and code: a rule failing check, or two ruling the same diagnostics, since
// which of them applies would be a precedence no reader of the rules can see.
func NewRuleset(rules []Rule) (Ruleset, error) {
	if len(rules) == 0 {
		return Ruleset{}, nil
	}
	ruleset := Ruleset{rules: slices.Clone(rules), byKey: make(map[key]int, len(rules))}
	for i, rule := range ruleset.rules {
		why := check(rule)
		if earlier, ruled := ruleset.byKey[keyOf(rule)]; why == "" && ruled {
			why = fmt.Sprintf("rules the findings rule %d rules", earlier)
		}
		if why != "" {
			return Ruleset{}, fmt.Errorf("triage: rule %d (code %q): %s: %w", i, rule.Code, why, ErrInvalidRule)
		}
		ruleset.byKey[keyOf(rule)] = i
	}
	return ruleset, nil
}

// check returns why rule cannot be applied as written, or "" when it can.
func check(rule Rule) string {
	switch {
	case rule.Code == "":
		return "names no code"
	case strings.Contains(rule.Code, "*"):
		return "writes a wildcard, but a code is matched exactly"
	case rule.Pointer != "" && !rule.Pointer.IsValid():
		return fmt.Sprintf("pointer %q is not an RFC 6901 JSON Pointer", string(rule.Pointer))
	case rule.Pointer != "" && rule.Node != "":
		return "names a pointer and a node, where a rule names one place"
	case rule.Suppress && rule.Severity != "":
		return "both overrides severity and suppresses"
	case rule.Suppress && rule.Pointer == "" && rule.Node == "":
		return "suppresses without naming a place, which a suppression names"
	case !rule.Suppress && rule.Severity == "":
		return "neither overrides severity nor suppresses"
	case !rule.Suppress && !rule.Severity.Valid():
		return fmt.Sprintf("severity %q is not one of %s", string(rule.Severity), strings.Join(ir.SeverityNames(), ", "))
	case strings.TrimSpace(rule.Reason) == "":
		return "gives no reason"
	default:
		return ""
	}
}
