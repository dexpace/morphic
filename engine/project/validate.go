// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dexpace/morphic/pathfold"
)

// ErrRootsShared reports two targets whose output roots are one directory, or
// one inside the other, under the path fold.
var ErrRootsShared = errors.New("two targets share an output root")

// Validate holds a project to what every run needs of one, however it was
// built (docs/emitters/contract/project.md): every key passes
// TargetKey.Validate, every Output is non-empty and absolute, every Options a
// JSON object, and no two roots are shared, which wraps ErrRootsShared. Keys
// are walked in byte order, so the first refusal is one on every run. Plan is
// not refused here: Build reports a policy's faults.
func Validate(project Project) error {
	keys := slices.Sorted(maps.Keys(project.Targets))
	roots := make([][]string, 0, len(keys))
	for _, key := range keys {
		target := project.Targets[key]
		if err := key.Validate(); err != nil {
			return fmt.Errorf("project: target key %.64q: %w", key, err)
		}
		if err := checkTarget(target); err != nil {
			return fmt.Errorf("project: target %.64q: %w", key, err)
		}
		root := rootSegments(target.Output)
		for earlier, other := range roots {
			if isPrefix(other, root) || isPrefix(root, other) {
				return fmt.Errorf("project: targets %.64q and %.64q, at %.64q and %.64q: %w",
					keys[earlier], key, project.Targets[keys[earlier]].Output, target.Output, ErrRootsShared)
			}
		}
		roots = append(roots, root)
	}
	return nil
}

// checkTarget refuses a target whose output is empty or relative, or whose
// options are no valid JSON object.
func checkTarget(target Target) error {
	if target.Output == "" || !filepath.IsAbs(target.Output) {
		return fmt.Errorf("output %.64q is not an absolute path", target.Output)
	}
	if !target.Options.IsValid() || target.Options.Kind() != '{' {
		return fmt.Errorf("options %.64q are no JSON object", string(target.Options))
	}
	return nil
}

// rootSegments returns output cleaned and split into its segments, each
// folded as a file system compares names: a file system's root has none, so
// it is a prefix of every path. Windows is not built, so no volume leads one
// (docs/emitters/write-integrate.md).
func rootSegments(output string) []string {
	var segments []string
	for segment := range strings.SplitSeq(filepath.Clean(output), string(filepath.Separator)) {
		if segment != "" {
			segments = append(segments, pathfold.Fold(segment))
		}
	}
	return segments
}

// isPrefix reports whether prefix's segments lead segments.
func isPrefix(prefix, segments []string) bool {
	return len(prefix) <= len(segments) && slices.Equal(prefix, segments[:len(prefix)])
}
