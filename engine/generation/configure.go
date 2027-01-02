// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package generation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/ir"
)

// The warnings a run reports of a target's lifecycle, once per run in which
// the target runs (docs/emitters/contract/registry.md#capabilities).
const (
	// CodeTargetExperimental warns that a hidden or experimental target's
	// output may change in any release.
	CodeTargetExperimental = "engine/target-experimental"
	// CodeTargetSunset warns that a target is being retired, naming its
	// successor where it has one.
	CodeTargetSunset = "engine/target-sunset"
)

var (
	// ErrNoTargets reports a run asked to generate that names no target.
	ErrNoTargets = errors.New("the run names no target")
	// ErrUnconfiguredTarget reports a target the run names that the project
	// does not configure.
	ErrUnconfiguredTarget = errors.New("the project configures no such target")
)

// ConfiguredTargets is the targets a run names, each configured with its
// options, in byte order of key, with the policy their plan is built under and
// the diagnostics configuring them reported. Only Configure builds one; its
// zero value names no target, and Run refuses it. It is safe for concurrent
// use if the targets it holds are.
type ConfiguredTargets struct {
	policy      plan.Policy
	targets     []emitters.ConfiguredTarget
	diagnostics []ir.Diagnostic
}

// Configure binds each target in targets to the options projectConfig gives it,
// before the spec is read, so a configuration a target refuses fails the run
// first. It refuses, the first that applies: a nil ctx or registry; an empty
// list, ErrNoTargets; a key named twice; a config Validate refuses; in byte
// order of key, one the registry lacks, wrapping emitters.ErrUnknownTarget and
// listing the targets it shows, or one the config does not configure,
// ErrUnconfiguredTarget; and only then Registry.Configure's error, as it is.
// So none is configured while a key is unknown or unconfigured, nor once ctx is
// done.
func Configure(ctx context.Context, registry *emitters.Registry, projectConfig project.Config, targets []emitters.TargetKey) (ConfiguredTargets, error) {
	if ctx == nil {
		return ConfiguredTargets{}, errors.New("generation: configure: nil context")
	}
	if registry == nil {
		return ConfiguredTargets{}, errors.New("generation: configure: nil registry")
	}
	keys, err := namedOnce(targets)
	if err != nil {
		return ConfiguredTargets{}, err
	}
	if err = project.Validate(projectConfig); err != nil {
		return ConfiguredTargets{}, err
	}
	lifecycles, err := capabilitiesOf(registry, projectConfig, keys)
	if err != nil {
		return ConfiguredTargets{}, err
	}

	configured := ConfiguredTargets{policy: projectConfig.PlanPolicy, targets: make([]emitters.ConfiguredTarget, 0, len(keys))}
	for index, key := range keys {
		if err = ctx.Err(); err != nil {
			return ConfiguredTargets{}, fmt.Errorf("generation: configure: stop before target %q: %w", key, err)
		}
		target, report, configureErr := registry.Configure(key, projectConfig.Targets[key].Options)
		if configureErr != nil {
			return ConfiguredTargets{}, configureErr
		}
		configured.targets = append(configured.targets, target)
		configured.diagnostics = append(configured.diagnostics, lifecycleWarnings(key, lifecycles[index])...)
		configured.diagnostics = append(configured.diagnostics, report...)
	}
	return configured, nil
}

// Diagnostics returns the diagnostics configuring the targets reported, a copy:
// for each key in byte order, its lifecycle warning, then the upgrade report
// its Configure returned.
func (c ConfiguredTargets) Diagnostics() []ir.Diagnostic {
	return slices.Clone(c.diagnostics)
}

// namedOnce returns targets sorted by bytes, refusing an empty list and a key
// named twice, the first repeat in the order given.
func namedOnce(targets []emitters.TargetKey) ([]emitters.TargetKey, error) {
	if len(targets) == 0 {
		return nil, fmt.Errorf("generation: configure: %w", ErrNoTargets)
	}
	seen := make(map[emitters.TargetKey]bool, len(targets))
	for _, key := range targets {
		if seen[key] {
			return nil, fmt.Errorf("generation: configure: target %.64q is named twice", key)
		}
		seen[key] = true
	}
	return slices.Sorted(slices.Values(targets)), nil
}

// capabilitiesOf returns the capabilities of each of keys, which are sorted,
// walking them in that order, each asked of the registry and then of
// projectConfig before the next: a key the registry lacks is refused, listing
// the targets it shows, and a key projectConfig does not configure is too.
func capabilitiesOf(registry *emitters.Registry, projectConfig project.Config, keys []emitters.TargetKey) ([]emitters.Capabilities, error) {
	capabilities := make([]emitters.Capabilities, 0, len(keys))
	for _, key := range keys {
		declared, registered := registry.Capabilities(key)
		if !registered {
			return nil, fmt.Errorf("generation: configure: target %.64q (%s): %w", key, targetsShown(registry.Targets()), emitters.ErrUnknownTarget)
		}
		if _, ok := projectConfig.Targets[key]; !ok {
			return nil, fmt.Errorf("generation: configure: target %q: %w", key, ErrUnconfiguredTarget)
		}
		capabilities = append(capabilities, declared)
	}
	return capabilities, nil
}

// targetsShown says which targets a message offers in place of an unknown one:
// keys, quoted and in the order given, or that there is none to name. Each is
// quoted whole: a registered key is valid, so cutting it would name a target
// the registry does not hold.
func targetsShown(keys []emitters.TargetKey) string {
	if len(keys) == 0 {
		return "this build offers no target"
	}
	quoted := make([]string, 0, len(keys))
	for _, key := range keys {
		quoted = append(quoted, strconv.Quote(string(key)))
	}
	return "the targets are " + strings.Join(quoted, ", ")
}

// lifecycleWarnings returns the warning a run reports of the target keyed key
// for its lifecycle: hidden and experimental each draw
// CodeTargetExperimental, sunset CodeTargetSunset naming its successor where
// it has one, and stable nothing.
func lifecycleWarnings(key emitters.TargetKey, capabilities emitters.Capabilities) []ir.Diagnostic {
	var code, message string
	switch capabilities.Lifecycle {
	case emitters.LifecycleStable:
		return nil
	case emitters.LifecycleHidden, emitters.LifecycleExperimental:
		code = CodeTargetExperimental
		message = fmt.Sprintf("target %q is %s: its output may change in any release", key, capabilities.Lifecycle)
	case emitters.LifecycleSunset:
		code = CodeTargetSunset
		message = fmt.Sprintf("target %q is being retired", key)
		if capabilities.Successor != "" {
			message += fmt.Sprintf("; generate its successor %q instead", capabilities.Successor)
		}
	}
	return []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityWarning, code, message, ir.Provenance{Source: ir.NoSource})}
}
