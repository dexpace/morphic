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
	slices.Sort(paths)
	return paths
}

// Pruned returns each listed path p prunes, in byte order, a copy. A file at
// a temporary name an interrupted write recorded is pruned too, and left out
// here: it was never one of the SDK's files.
func (p Planned) Pruned() []string {
	recorded := make(map[string]bool, len(p.temporaries))
	for _, temporary := range p.temporaries {
		recorded[temporary] = true
	}
	pruned := make([]string, 0, len(p.prunes))
	for _, path := range p.prunes {
		if !recorded[path] {
			pruned = append(pruned, path)
		}
	}
	slices.Sort(pruned)
	return pruned
}

// Kept returns each listed path p keeps as its owner's edit, in byte order, a
// copy. A link at a temporary name an interrupted write recorded is listed: no
// write makes a link, so it is its owner's, where Pruned leaves out a file
// there.
func (p Planned) Kept() []string {
	kept := slices.Clone(p.kept)
	slices.Sort(kept)
	return kept
}
