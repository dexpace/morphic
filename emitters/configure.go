// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/panicguard"
)

// ConfiguredTarget is a target configured: the key it is registered under, the
// generator its Configure returned and the configuration that generator
// reported, each held to the contract. Only Registry.Configure builds one, so
// no generator runs under another target's key. Its zero value names no target.
type ConfiguredTarget struct {
	key           TargetKey
	generator     Generator
	configuration Configuration
}

// Configure binds the target registered under key to the generator its
// Configure returns for raw, one JSON object the target receives its own copy
// of, and returns its findings
// (docs/emitters/contract/emitter.md#the-checked-calls), reading neither key
// nor capabilities again. A nil registry, an unregistered key, wrapping
// ErrUnknownTarget, and raw that is not one valid object are caller mistakes;
// the target's own error comes back wrapped with the key, unless it carries
// ErrUnknownTarget or ErrContract or wraps past maxErrorsWrapped errors. That,
// and any other fault, a panic among them, is a breach wrapping ErrContract. On
// failure the ConfiguredTarget is zero and no findings return.
func (r *Registry) Configure(key TargetKey, raw []byte) (ConfiguredTarget, []ir.Diagnostic, error) {
	if r == nil {
		return ConfiguredTarget{}, nil, errors.New("emitters: configure: nil registry")
	}
	target, found := r.targets[key]
	if !found {
		return ConfiguredTarget{}, nil, fmt.Errorf("emitters: configure %s: %w", quoteBounded(string(key)), ErrUnknownTarget)
	}
	if value := jsontext.Value(raw); !value.IsValid() || value.Kind() != '{' {
		return ConfiguredTarget{}, nil, fmt.Errorf("emitters: configure %s: configuration is not one valid JSON object", key)
	}

	var (
		generator Generator
		diags     []ir.Diagnostic
		err       error
	)
	if caught := panicguard.Catch(func() { generator, diags, err = target.emitter.Configure(bytes.Clone(raw)) }); caught != nil {
		return ConfiguredTarget{}, nil, contractf("emitters: configure %s: Configure: %w", key, caught)
	}
	// The target may keep the findings it returned and change them later, so
	// they are copied before anything reads them, and the copy is what is
	// checked and returned.
	diags = copyDiagnostics(diags)
	if err != nil {
		return ConfiguredTarget{}, nil, wrapTargetError(key, err)
	}
	if isNilTarget(generator) {
		return ConfiguredTarget{}, nil, contractf("emitters: configure %s: Configure returned a nil generator and no error", key)
	}
	if err = validateDiagnostics(key, diags, nil); err != nil {
		return ConfiguredTarget{}, nil, contractf("emitters: configure %s: %w", key, err)
	}
	if err = refuseNoArtifacts(key, diags, "configuring writes nothing"); err != nil {
		return ConfiguredTarget{}, nil, contractf("emitters: configure %s: %w", key, err)
	}
	if err = checkUpgradeReport(key, diags); err != nil {
		return ConfiguredTarget{}, nil, contractf("emitters: configure %s: %w", key, err)
	}

	configuration, err := configurationOf(key, generator)
	if err != nil {
		return ConfiguredTarget{}, nil, err
	}
	return ConfiguredTarget{key: key, generator: generator, configuration: configuration}, diags, nil
}

// wrapTargetError returns what Configure reports for err, the target keyed
// key's own error: err wrapped with the key, or, where wrappingFault finds
// one, a breach naming the fault and quoting err's text without wrapping err,
// so the breach carries no sentinel the target claimed. Finding a fault runs
// err's Is and Unwrap, and quoting err its Error, so each runs behind a
// barrier, and a panic there is a breach too.
func wrapTargetError(key TargetKey, err error) error {
	var fault, text string
	if caught := panicguard.Catch(func() {
		if fault = wrappingFault(err); fault != "" {
			text = err.Error()
		}
	}); caught != nil {
		return contractf("emitters: configure %s: Configure's error: %w", key, caught)
	}
	if fault != "" {
		return contractf("emitters: configure %s: Configure returned an error %s: %s", key, fault, quoteBounded(text))
	}
	// This wrap calls err's Error outside the barrier, where fmt turns a panic
	// into text of any length, and a caller's errors.Is runs err's methods
	// again: what a target's error can run past here is #2520.
	return fmt.Errorf("emitters: configure %s: %w", key, err)
}

// wrappingFault says why a target's error may not be wrapped, or "" where it
// may: it wraps more errors than maxErrorsWrapped, or carries under errors.Is
// one of the sentinels only the registry assigns, ErrContract named first. The
// count comes first, since errors.Is bounds no chain: over one that never ends
// it hangs or overflows the stack, which no barrier recovers.
func wrappingFault(err error) string {
	switch {
	case !wrapsAtMost(err, maxErrorsWrapped):
		return fmt.Sprintf("wrapping more than %d errors", maxErrorsWrapped)
	case errors.Is(err, ErrContract):
		return "carrying ErrContract, which only the registry assigns"
	case errors.Is(err, ErrUnknownTarget):
		return "carrying ErrUnknownTarget, which only the registry assigns"
	default:
		return ""
	}
}

// maxErrorsWrapped bounds the errors a target's own error may wrap, one reached
// along two paths counted at each, as errors.Is visits it. No refusal of a
// configuration needs so many, so past it the chain is taken never to end.
const maxErrorsWrapped = 1024

// wrapsAtMost reports whether err wraps at most limit errors, itself aside,
// counting each before pushing so the pending stack never grows past limit.
func wrapsAtMost(err error, limit int) bool {
	pending := []error{err}
	var enqueued int
	for len(pending) > 0 {
		next := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		// Asked of the error itself, as errors.Is asks each it visits: one with
		// neither method wraps nothing.
		switch wrapping := next.(type) {
		case interface{ Unwrap() error }:
			if wrapped := wrapping.Unwrap(); wrapped != nil {
				if enqueued >= limit {
					return false
				}
				enqueued++
				pending = append(pending, wrapped)
			}
		case interface{ Unwrap() []error }:
			children := wrapping.Unwrap()
			if len(children) > limit-enqueued {
				return false
			}
			enqueued += len(children)
			pending = append(pending, children...)
		default:
		}
	}
	return true
}

// checkUpgradeReport returns nil for findings that are the upgrade report
// alone, the one thing configuring reports (docs/emitters/contract/options.md):
// each an info finding, coded under emitters/<key>/ and so relaying none,
// whose own provenance and related entries name no node, since configuring
// reads no document. Otherwise it returns an error naming the first finding
// outside it and the rule broken. It runs after validateDiagnostics, so each code
// and severity it reads is one that check admitted.
func checkUpgradeReport(key TargetKey, diags []ir.Diagnostic) error {
	namespace := "emitters/" + string(key) + "/"
	for index, diag := range diags {
		if diag.Severity != ir.SeverityInfo {
			return fmt.Errorf("diagnostic %d is %s, where the upgrade report is info", index, diag.Severity)
		}
		if !strings.HasPrefix(diag.Code, namespace) {
			return fmt.Errorf("diagnostic %d is coded %s, outside %s, where the upgrade report is the target's own",
				index, quoteBounded(diag.Code), namespace)
		}
		if named, found := firstNamedNode(diag); found {
			return fmt.Errorf("diagnostic %d names node %s, but configuring reads no document", index, quoteBounded(named))
		}
	}
	return nil
}

// firstNamedNode returns the node diag's own provenance names, or else the
// first a related entry's names, and whether any does.
func firstNamedNode(diag ir.Diagnostic) (string, bool) {
	if diag.Provenance.Node != "" {
		return diag.Provenance.Node, true
	}
	for _, related := range diag.Related {
		if related.Provenance.Node != "" {
			return related.Provenance.Node, true
		}
	}
	return "", false
}

// configurationOf reads generator's configuration behind a barrier and holds
// it to the contract (checkConfiguration). Each failure, a panic among them, is
// a breach of the target keyed key.
func configurationOf(key TargetKey, generator Generator) (Configuration, error) {
	var configuration Configuration
	if caught := panicguard.Catch(func() { configuration = generator.Configuration() }); caught != nil {
		return Configuration{}, contractf("emitters: configure %s: Configuration: %w", key, caught)
	}
	if err := checkConfiguration(configuration); err != nil {
		return Configuration{}, contractf("emitters: configure %s: %w", key, err)
	}
	return configuration, nil
}

// checkConfiguration returns nil for a configuration of version 1 or later
// whose canonical form checkCanonical admits, and otherwise an error naming the
// rule broken.
func checkConfiguration(configuration Configuration) error {
	if configuration.Version < 1 {
		return fmt.Errorf("configuration version %d is below 1", configuration.Version)
	}
	return checkCanonical(configuration.Canonical)
}

// checkCanonical returns nil for a canonical configuration in the one form
// a configuration is digested in (docs/emitters/contract/options.md): a JSON
// object that canonicalizes, its integers kept as written, to itself byte for
// byte. Otherwise it returns an error naming the rule broken. It quotes
// jsontext's error bounded rather than wrapping it, since that error quotes
// what the target wrote whole. Canonicalizing runs on a copy, which the
// conversion from canonical makes.
func checkCanonical(canonical string) error {
	value := jsontext.Value(canonical)
	if value.Kind() != '{' {
		return fmt.Errorf("canonical configuration %s is not a JSON object", quoteBounded(canonical))
	}
	if err := value.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
		return fmt.Errorf("canonical configuration %s does not canonicalize: %s",
			quoteBounded(canonical), quoteBounded(err.Error()))
	}
	if string(value) != canonical {
		return fmt.Errorf("canonical configuration %s differs from its canonical form %s",
			quoteBounded(canonical), quoteBounded(string(value)))
	}
	return nil
}
