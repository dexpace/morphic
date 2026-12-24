// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"iter"
	"maps"
	"slices"

	"github.com/dexpace/morphic/emitters/manifest"
)

// temporaryPaths returns the temporary path in each directory holding a path of
// paths, manifest.TemporaryName, in byte order and each once.
func temporaryPaths(paths iter.Seq[string]) []string {
	directories := make(map[string]bool)
	for requestedPath := range paths {
		directory, _ := split(requestedPath)
		directories[directory] = true
	}
	temporaries := make([]string, 0, len(directories))
	for directory := range directories {
		temporaries = append(temporaries, join(directory, manifest.TemporaryName))
	}
	slices.Sort(temporaries)
	return temporaries
}

// pruneLeftoverTemporaryFiles plans removed each file an interrupted write left
// (docs/emitters/write-integrate.md): the regular file stored under
// manifest.TemporaryName in a directory of a path the pending manifest records,
// whose temporary paths leftovers are. A run makes a temporary file only once a
// pending manifest recording a path beside it has landed, and each one after
// that records the path too until a run has finished. A file stored under
// another case of the name, which a volume can resolve it to, no run made.
func (r *reconciler) pruneLeftoverTemporaryFiles(leftovers []string) {
	for _, temporary := range leftovers {
		at := r.read(temporary)
		if _, name := split(at.storedPath); at.kind == kindFile && name == manifest.TemporaryName {
			r.prune(temporary, at.storedPath)
		}
	}
}

// refuseTemporaryNamesInUse refuses the plan for what its owner holds at a path
// of temporaries, the temporary path in each directory its pending manifest
// records a path in: anything, where the plan writes there, and a file, where
// it does not, since the run after an interrupted one would take it for a
// leftover.
func (r *reconciler) refuseTemporaryNamesInUse(temporaries []string) {
	written := make(map[string]bool)
	for _, temporary := range temporaryPaths(maps.Keys(r.writes)) {
		written[temporary] = true
	}
	for _, temporary := range temporaries {
		at := r.read(temporary)
		switch at.kind {
		case kindFile:
			if !r.prunedStoredPaths[at.storedPath] {
				r.temporaryNamesInUse = append(r.temporaryNamesInUse, at.storedPath)
			}
		case kindDirectory, kindOther:
			if written[temporary] {
				r.temporaryNamesInUse = append(r.temporaryNamesInUse, at.storedPath)
			}
		default:
			// Nothing is at the name, or its directory is not made yet.
		}
	}
}
