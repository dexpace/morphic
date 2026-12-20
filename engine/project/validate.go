// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/pathfold"
)

// ErrRootsShared reports two targets whose output roots are one directory, or
// one inside the other, under the path fold.
var ErrRootsShared = errors.New("two targets share an output root")

// Validate holds a project to what every run needs of one, however it was
// built (docs/emitters/contract/project.md): every key passes
// TargetKey.Validate, every Output is non-empty and absolute, every Options a
// JSON object, and no two roots are shared, which wraps ErrRootsShared. Keys
// are walked in byte order, and the roots then in order of their folded
// segments, so the first refusal is one on every run. Plan is not refused
// here: Build reports a policy's faults.
func Validate(project Project) error {
	keys := slices.Sorted(maps.Keys(project.Targets))
	for _, key := range keys {
		if err := key.Validate(); err != nil {
			return fmt.Errorf("project: target key %.64q: %w", key, err)
		}
		if err := checkTarget(project.Targets[key]); err != nil {
			return fmt.Errorf("project: target %.64q: %w", key, err)
		}
	}
	return checkRoots(project, keys)
}

// keyedRoot is a target's key beside its root's folded segments.
type keyedRoot struct {
	key      emitters.TargetKey
	segments []string
}

// checkRoots refuses two targets of project whose roots are one directory or
// one inside the other. Sorted by their folded segments, a root holding
// another sorts before it, and every root between the two shares it as a
// prefix, so comparing each root with the one before it finds a shared pair
// wherever one exists, in n log n rather than n² comparisons. keys are in
// byte order, which the stable sort keeps among equal roots.
func checkRoots(project Project, keys []emitters.TargetKey) error {
	roots := make([]keyedRoot, 0, len(keys))
	for _, key := range keys {
		roots = append(roots, keyedRoot{key: key, segments: rootSegments(project.Targets[key].Output)})
	}
	slices.SortStableFunc(roots, func(a, b keyedRoot) int { return slices.Compare(a.segments, b.segments) })
	for index := 1; index < len(roots); index++ {
		holder, held := roots[index-1], roots[index]
		if !isPrefix(holder.segments, held.segments) {
			continue
		}
		first, second := min(holder.key, held.key), max(holder.key, held.key)
		return fmt.Errorf("project: targets %.64q and %.64q, at %s and %s: %w", first, second,
			quoteRoot(project.Targets[first].Output), quoteRoot(project.Targets[second].Output), ErrRootsShared)
	}
	return nil
}

// checkTarget refuses a target whose output is empty or relative, or whose
// options are no valid JSON object.
func checkTarget(target Target) error {
	if target.Output == "" || !filepath.IsAbs(target.Output) {
		return fmt.Errorf("output %s is not an absolute path", quoteRoot(target.Output))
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

// maxQuotedRoot bounds the runes of an output root a message quotes.
const maxQuotedRoot = 64

// quoteRoot returns root quoted for a message: whole up to maxQuotedRoot
// runes, else its last runes after an ellipsis, since a root's tail is what
// tells it from another root of the same project. It cuts at a byte offset,
// so a byte that is no UTF-8 stays escaped as itself.
func quoteRoot(root string) string {
	if utf8.RuneCountInString(root) <= maxQuotedRoot {
		return strconv.Quote(root)
	}
	start := len(root)
	for range maxQuotedRoot - 1 {
		_, size := utf8.DecodeLastRuneInString(root[:start])
		start -= size
	}
	return strconv.Quote("…" + root[start:])
}
