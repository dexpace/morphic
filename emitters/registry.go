// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/dexpace/morphic/panicguard"
)

// Registry holds the targets an engine may run, each under its key with the
// capabilities it declared (docs/emitters/contract/registry.md). It is a plain
// value the engine composes, with no package-level default, and its zero value
// is an empty registry. Register writes an unsynchronized map, so registration
// finishes before the registry is shared; Targets and Capabilities only read.
type Registry struct {
	targets map[TargetKey]registered
}

// registered is a target with the capabilities it declared when it
// registered. The registry reads them once, behind a barrier, and keeps the
// answer: a later read could panic outside the barrier, or answer otherwise
// than what was checked.
type registered struct {
	emitter      Emitter
	capabilities Capabilities
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{}
}

// Register adds emitter under the key it reports, with the capabilities it
// declares, each read once behind a barrier. It refuses a nil registry, a nil
// emitter or a nil one of kind pointer, func or chan, and a key already
// registered, as the caller's mistakes; and, wrapping ErrContract, a panic in
// either method, a key Validate refuses and capabilities breaking the
// lifecycle's rules. An error names the key bare once Validate admits it, and
// quoted before. On failure nothing is registered.
func (r *Registry) Register(emitter Emitter) error {
	if r == nil {
		return errors.New("emitters: register: nil registry")
	}
	if isNilTarget(emitter) {
		return errors.New("emitters: register: nil emitter")
	}
	key, capabilities, err := describe(emitter)
	if err != nil {
		return err
	}
	if err = key.Validate(); err != nil {
		return contractf("emitters: register: key %s: %w", quoteBounded(string(key)), err)
	}
	if err = checkCapabilities(key, capabilities); err != nil {
		return contractf("emitters: register %s: %w", key, err)
	}
	if _, taken := r.targets[key]; taken {
		return fmt.Errorf("emitters: register %s: already registered", key)
	}
	if r.targets == nil {
		r.targets = make(map[TargetKey]registered)
	}
	r.targets[key] = registered{emitter: emitter, capabilities: capabilities}
	return nil
}

// Targets returns the key of every registered target that is not hidden,
// sorted by bytes so a listing reads the same from run to run. A registry
// listing none, a nil one among them, answers an empty list and never nil, so
// a caller encoding it writes [].
func (r *Registry) Targets() []TargetKey {
	if r == nil {
		return []TargetKey{}
	}
	targets := make([]TargetKey, 0, len(r.targets))
	for _, key := range slices.Sorted(maps.Keys(r.targets)) {
		if r.targets[key].capabilities.Lifecycle != LifecycleHidden {
			targets = append(targets, key)
		}
	}
	return targets
}

// Capabilities returns what Register read of the target registered under key,
// a hidden one included, and true; or the zero Capabilities and false where no
// target is, as in a nil registry.
func (r *Registry) Capabilities(key TargetKey) (Capabilities, bool) {
	if r == nil {
		return Capabilities{}, false
	}
	target, found := r.targets[key]
	return target.capabilities, found
}

// describe reads emitter's key and then its capabilities, each behind a
// barrier of its own, so a breach names the method that panicked. The key is
// not yet admitted, so a panic in Capabilities quotes it, and a panic in
// Target leaves none to name.
func describe(emitter Emitter) (TargetKey, Capabilities, error) {
	var key TargetKey
	if err := panicguard.Catch(func() { key = emitter.Target() }); err != nil {
		return "", Capabilities{}, contractf("emitters: register: Target: %w", err)
	}
	var capabilities Capabilities
	if err := panicguard.Catch(func() { capabilities = emitter.Capabilities() }); err != nil {
		return "", Capabilities{}, contractf("emitters: register: key %s: Capabilities: %w", quoteBounded(string(key)), err)
	}
	return key, capabilities, nil
}

// checkCapabilities returns nil for capabilities stating a lifecycle of the
// four and naming a successor only where that is sunset, and otherwise an
// error naming the rule they break. A successor, where named, meets the key
// rule and is not key itself; whether it is registered is not asked, since it
// may register later.
func checkCapabilities(key TargetKey, capabilities Capabilities) error {
	successor := capabilities.Successor
	switch capabilities.Lifecycle {
	case LifecycleHidden, LifecycleExperimental, LifecycleStable:
		if successor != "" {
			return fmt.Errorf("successor %s on a target that is %s, not sunset",
				quoteBounded(string(successor)), capabilities.Lifecycle)
		}
		return nil
	case LifecycleSunset:
		if successor == "" {
			return nil
		}
		if err := successor.Validate(); err != nil {
			return fmt.Errorf("successor %s: %w", quoteBounded(string(successor)), err)
		}
		if successor == key {
			return fmt.Errorf("successor %s is the target's own key", quoteBounded(string(successor)))
		}
		return nil
	default:
		return fmt.Errorf("lifecycle %s is none of hidden, experimental, stable and sunset",
			quoteBounded(string(capabilities.Lifecycle)))
	}
}

// isNilTarget reports whether value is nil, or a nil of a kind whose nil value
// cannot serve a method that uses it: a pointer, a func or a chan. A nil slice
// or map serves a method that only reads it, so it is no nil target.
func isNilTarget(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Chan:
		return reflected.IsNil()
	default:
		return false
	}
}

// contractf returns a breach: the message format words, then ErrContract's
// text. Errorf lists what it wraps in its arguments' order, so ErrContract
// comes first and errors.Is(err, ErrContract), which a caller tests first,
// answers before it reaches what the target raised, whose methods may panic.
func contractf(format string, args ...any) error {
	return fmt.Errorf("%[2]w: %[1]w", ErrContract, fmt.Errorf(format, args...))
}
