// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathfmt"
	"github.com/dexpace/morphic/pathfold"
)

// CodeConfigOutdated reports, as info, a default of the project's
// configuration that moved between the version a file states and the current
// one.
const CodeConfigOutdated = "engine/outdated-project-version"

// Config is the project configuration a run generates from. It is safe for
// concurrent reads while its Targets map and each Target's Options bytes are
// not changed.
type Config struct {
	// PlanPolicy is the policy the plan is built under (docs/emitters/plan/policy.md).
	PlanPolicy plan.Policy
	// Targets holds each target the project configures, by key.
	Targets map[emitters.TargetKey]Target
}

// Target is one target's output root and options. It is safe for concurrent
// reads while its Options bytes are not changed.
type Target struct {
	// Output is the target's output root, absolute.
	Output string
	// Options is the target's own configuration, undecoded: only the target
	// knows its shape (docs/emitters/contract/options.md).
	Options jsontext.Value
}

// file is the project configuration as its file writes it, in the current
// shape: the plan policy and each target's options are held as raw JSON,
// decoded by their own rules.
type file struct {
	PlanPolicy jsontext.Value                    `json:"planPolicy,omitzero"`
	Targets    map[emitters.TargetKey]fileTarget `json:"targets,omitempty"`
}

// fileTarget is one target as the file writes it.
type fileTarget struct {
	Output  string         `json:"output,omitempty"`
	Options jsontext.Value `json:"options,omitzero"`
}

// projectSchema holds each version of the project's configuration, built
// afresh on each call: version 1, which leaves nothing unset a default fills.
func projectSchema() options.Schema[file] {
	return options.Schema[file]{Versions: []options.Version[file]{{}}}
}

// Decode reads raw, a project configuration, as every versioned configuration
// is read (docs/emitters/contract/project.md), resolving a relative output
// against directory, the absolute path of the directory holding the file. It
// returns the config, which Validate holds, and the upgrade reports: the
// project's own under CodeConfigOutdated, then the plan's policy's under
// plan.CodePolicyOutdated. A fault is an error, the invocation's.
func Decode(raw []byte, directory string) (Config, []ir.Diagnostic, error) {
	if !filepath.IsAbs(directory) {
		return Config{}, nil, fmt.Errorf("project: directory %s is not an absolute path", pathfmt.Quote(directory))
	}
	written, _, report, err := options.Decode(projectSchema(), raw, CodeConfigOutdated)
	if err != nil {
		return Config{}, nil, fmt.Errorf("project: %w", err)
	}
	if written.PlanPolicy == nil {
		return Config{}, nil, errors.New(`project: no "planPolicy" member, so no policy anyone chose; write "planPolicy": {"version": 1} for that version's defaults`)
	}
	policy, _, planReport, err := plan.DecodePolicy(written.PlanPolicy)
	if err != nil {
		return Config{}, nil, fmt.Errorf("project: planPolicy: %w", err)
	}
	targets, err := decodeTargets(written.Targets, directory)
	if err != nil {
		return Config{}, nil, err
	}
	decoded := Config{PlanPolicy: policy, Targets: targets}
	if err = Validate(decoded); err != nil {
		return Config{}, nil, err
	}
	return decoded, append(report, planReport...), nil
}

// decodeTargets returns each target the file writes, its output resolved
// against directory, walking the keys in byte order so the first refusal is
// one on every run.
func decodeTargets(written map[emitters.TargetKey]fileTarget, directory string) (map[emitters.TargetKey]Target, error) {
	targets := make(map[emitters.TargetKey]Target, len(written))
	for _, key := range slices.Sorted(maps.Keys(written)) {
		target := written[key]
		if target.Output == "" {
			return nil, fmt.Errorf(`project: target %.64q: empty "output"`, key)
		}
		if target.Options == nil {
			return nil, fmt.Errorf(`project: target %.64q: "options" is absent`, key)
		}
		output, err := resolveOutput(target.Output, directory)
		if err != nil {
			return nil, fmt.Errorf("project: target %.64q: output %s: %w", key, pathfmt.Quote(target.Output), err)
		}
		targets[key] = Target{Output: output, Options: target.Options}
	}
	return targets, nil
}

// resolveOutput returns output as an absolute root. One written absolute is
// cleaned as given. One written relative is read with "/" between its
// segments and cleaned; each segment it then names but the ".." segments that
// lead it, and a "." that is all of it, must be one every file system writes,
// and it is joined to directory, absolute, never to the working directory.
func resolveOutput(output, directory string) (string, error) {
	if filepath.IsAbs(output) {
		return filepath.Clean(output), nil
	}
	cleaned := path.Clean(output)
	if cleaned == "." {
		return filepath.Clean(directory), nil
	}
	named := strings.Split(cleaned, "/")
	for len(named) > 0 && named[0] == ".." {
		named = named[1:]
	}
	for _, segment := range named {
		if err := pathfold.ValidateSegment(segment); err != nil {
			return "", fmt.Errorf("segment %.64q %w", segment, err)
		}
	}
	return filepath.Join(directory, filepath.FromSlash(cleaned)), nil
}
