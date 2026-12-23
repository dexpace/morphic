// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"slices"

	"github.com/dexpace/morphic/emitters"
)

// Root returns the output root p writes under.
func (p Planned) Root() string { return p.root }

// Target returns the key of the target whose generation p writes.
func (p Planned) Target() emitters.TargetKey { return p.target }

// Refused reports whether p's plan drew an error, so it writes, prunes and
// keeps nothing and leaves its root as it was; a caller tells it from a plan
// that changes nothing because the root is up to date.
func (p Planned) Refused() bool { return p.refused }

// Written returns the path of each file p writes, in byte order, a copy.
func (p Planned) Written() []string {
	paths := make([]string, 0, len(p.writes))
	for _, write := range p.writes {
		paths = append(paths, write.path)
	}
	return paths
}

// Pruned returns the path of each file of the SDK p prunes, in byte order, a
// copy. A file at a path listed only as a temporary name an interrupted write
// recorded is pruned too, and left out here: it was never one of them.
func (p Planned) Pruned() []string {
	return slices.DeleteFunc(slices.Clone(p.prunes), func(path string) bool {
		_, temporary := slices.BinarySearch(p.prunedTemporaries, path)
		return temporary
	})
}

// Kept returns each listed path p keeps as its owner's edit, in byte order, a
// copy. A link at a temporary name an interrupted write recorded is listed: no
// write makes a link, so it is its owner's, where Pruned leaves out a file
// there.
func (p Planned) Kept() []string {
	return slices.Clone(p.kept)
}
