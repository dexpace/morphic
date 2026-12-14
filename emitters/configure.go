// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"

	"github.com/dexpace/morphic/barrier"
	"github.com/dexpace/morphic/ir"
)

// Bound is a target configured: the key it is registered under, the generator
// its Configure returned and the configuration that generator reported, each
// held to the contract. Only Registry.Configure builds one, so no generator
// runs under another target's key. Its zero value names no target.
type Bound struct {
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
// ErrUnknownTarget or ErrContract. That, and any other fault, a panic among
// them, is a breach wrapping ErrContract. On failure the Bound is zero and no
// findings return.
func (r *Registry) Configure(key TargetKey, raw []byte) (Bound, []ir.Diagnostic, error) {
	if r == nil {
		return Bound{}, nil, errors.New("emitters: configure: nil registry")
	}
	target, found := r.targets[key]
	if !found {
		return Bound{}, nil, fmt.Errorf("emitters: configure %s: %w", quoteBounded(string(key)), ErrUnknownTarget)
	}
	if value := jsontext.Value(raw); !value.IsValid() || value.Kind() != '{' {
		return Bound{}, nil, fmt.Errorf("emitters: configure %s: configuration is not one valid JSON object", key)
	}

	var (
		generator Generator
		diags     []ir.Diagnostic
		err       error
	)
	if caught := barrier.Catch(func() { generator, diags, err = target.emitter.Configure(bytes.Clone(raw)) }); caught != nil {
		return Bound{}, nil, contractf("emitters: configure %s: Configure: %w", key, caught)
	}
	// The target may keep the findings it returned and change them later, so
	// they are copied before anything reads them, and the copy is what is
	// checked and returned.
	diags = copyDiagnostics(diags)
	if err != nil {
		return Bound{}, nil, targetsOwnError(key, err)
	}
	if isNilTarget(generator) {
		return Bound{}, nil, contractf("emitters: configure %s: Configure returned a nil generator and no error", key)
	}
	if err = checkFindings(key, diags, nil); err != nil {
		return Bound{}, nil, contractf("emitters: configure %s: %w", key, err)
	}
	if err = refuseNoArtifacts(key, diags, "configuring writes nothing"); err != nil {
		return Bound{}, nil, contractf("emitters: configure %s: %w", key, err)
	}
	if err = checkUpgradeReport(key, diags); err != nil {
		return Bound{}, nil, contractf("emitters: configure %s: %w", key, err)
	}

	configuration, err := configurationOf(key, generator)
	if err != nil {
		return Bound{}, nil, err
	}
	return Bound{key: key, generator: generator, configuration: configuration}, diags, nil
}

// targetsOwnError returns what Configure reports for err, the target keyed
// key's own error: err wrapped with the key, or, where err carries
// ErrContract or ErrUnknownTarget, which only the registry assigns, a breach
// naming that sentinel and quoting err's text without wrapping err, so the
// breach carries no sentinel the target claimed. Finding a sentinel runs err's
// Is and Unwrap, and quoting err its Error, so both run behind a barrier, and
// a panic there is a breach too.
func targetsOwnError(key TargetKey, err error) error {
	var (
		sentinel, text string
		carried        bool
	)
	// The barrier stops a panic alone. errors.Is bounds no chain, so an error
	// whose Unwrap returns itself hangs this call, and one whose Unwrap()
	// []error holds itself overflows the stack, which no barrier recovers. The
	// wrap below calls err's Error outside the barrier, where fmt turns a panic
	// into text. Bounding what a target's error can run is #2520.
	if caught := barrier.Catch(func() { sentinel, text, carried = registrySentinelCarried(err) }); caught != nil {
		return contractf("emitters: configure %s: Configure's error: %w", key, caught)
	}
	if carried {
		return contractf("emitters: configure %s: Configure returned an error carrying %s, which only the registry assigns: %s",
			key, sentinel, quoteBounded(text))
	}
	return fmt.Errorf("emitters: configure %s: %w", key, err)
}

// registrySentinelCarried returns the name of the first of ErrContract and
// ErrUnknownTarget that err carries under errors.Is, err's text, and true; or
// false where err carries neither.
func registrySentinelCarried(err error) (string, string, bool) {
	if errors.Is(err, ErrContract) {
		return "ErrContract", err.Error(), true
	}
	if errors.Is(err, ErrUnknownTarget) {
		return "ErrUnknownTarget", err.Error(), true
	}
	return "", "", false
}

// checkUpgradeReport returns nil for findings that are the upgrade report
// alone, the one thing configuring reports (docs/emitters/contract/options.md):
// each an info finding, coded under emitters/<key>/ and so relaying none,
// whose own provenance and related entries name no node, since configuring
// reads no document. Otherwise it returns an error naming the first finding
// outside it and the rule broken. It runs after checkFindings, so each code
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
		if node, named := nodeNamed(diag); named {
			return fmt.Errorf("diagnostic %d names node %s, but configuring reads no document", index, quoteBounded(node))
		}
	}
	return nil
}

// nodeNamed returns the node diag's own provenance names, or else the first a
// related entry's names, and whether any does.
func nodeNamed(diag ir.Diagnostic) (string, bool) {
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
// it to the contract: a version of 1 or later, and a canonical form
// checkConfiguration admits. Each failure, a panic among them, is a breach of
// the target keyed key.
func configurationOf(key TargetKey, generator Generator) (Configuration, error) {
	var configuration Configuration
	if caught := barrier.Catch(func() { configuration = generator.Configuration() }); caught != nil {
		return Configuration{}, contractf("emitters: configure %s: Configuration: %w", key, caught)
	}
	if configuration.Version < 1 {
		return Configuration{}, contractf("emitters: configure %s: configuration version %d is below 1",
			key, configuration.Version)
	}
	if err := checkConfiguration(configuration.Canonical); err != nil {
		return Configuration{}, contractf("emitters: configure %s: %w", key, err)
	}
	return configuration, nil
}

// checkConfiguration returns nil for a canonical configuration in the one form
// a configuration is digested in (docs/emitters/contract/options.md): a JSON
// object that canonicalizes, its integers kept as written, to itself byte for
// byte. Otherwise it returns an error naming the rule broken. It quotes
// jsontext's error bounded rather than wrapping it, since that error quotes
// what the target wrote whole. Canonicalizing runs on a copy, which the
// conversion from canonical makes.
func checkConfiguration(canonical string) error {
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
