// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync

import (
	"path"
	"slices"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
)

// Root returns the output root c writes under.
func (c Changeset) Root() string { return c.root }

// Target returns the key of the target whose generation c writes.
func (c Changeset) Target() emitters.TargetKey { return c.target }

// Blocked reports whether an error leaves c nothing to do: reconciliation drew
// one, or its generation reported one and holds no artifact. It writes, prunes
// and preserves nothing and leaves its root unchanged; a caller tells it from
// a changeset that changes nothing because the root is up to date.
func (c Changeset) Blocked() bool { return c.refused }

// WritePaths returns the path of each file c writes, in byte order, a copy.
func (c Changeset) WritePaths() []string {
	paths := make([]string, 0, len(c.writes))
	for _, write := range c.writes {
		paths = append(paths, write.path)
	}
	return paths
}

// PrunePaths returns the path of each file of the SDK c prunes, in byte order,
// a copy. A temporary file an interrupted write left is pruned too, and left
// out here: it was never one of them, as no generation or manifest holds its
// name.
func (c Changeset) PrunePaths() []string {
	return slices.DeleteFunc(slices.Clone(c.prunes), func(pruned string) bool {
		return path.Base(pruned) == manifest.TemporaryName
	})
}

// PreservedPaths returns each tracked path c preserves as user-edited, in byte
// order, a copy.
func (c Changeset) PreservedPaths() []string {
	return slices.Clone(c.edited)
}
