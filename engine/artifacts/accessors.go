// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"path"
	"slices"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
)

// Root returns the output root p writes under.
func (p WritePlan) Root() string { return p.root }

// Target returns the key of the target whose generation p writes.
func (p WritePlan) Target() emitters.TargetKey { return p.target }

// Refused reports whether an error leaves p nothing to do: its plan drew one,
// or its generation reported one and holds no artifact. It writes, prunes and
// keeps nothing and leaves its root as it was; a caller tells it from a plan
// that changes nothing because the root is up to date.
func (p WritePlan) Refused() bool { return p.refused }

// Writes returns the path of each file p writes, in byte order, a copy.
func (p WritePlan) Writes() []string {
	paths := make([]string, 0, len(p.writes))
	for _, write := range p.writes {
		paths = append(paths, write.path)
	}
	return paths
}

// Prunes returns the path of each file of the SDK p prunes, in byte order, a
// copy. A temporary file an interrupted write left is pruned too, and left out
// here: it was never one of them, as no generation or manifest holds its name.
func (p WritePlan) Prunes() []string {
	return slices.DeleteFunc(slices.Clone(p.prunes), func(pruned string) bool {
		return path.Base(pruned) == manifest.TemporaryName
	})
}

// Edited returns each tracked path p keeps as user-edited, in byte order, a
// copy.
func (p WritePlan) Edited() []string {
	return slices.Clone(p.edited)
}
