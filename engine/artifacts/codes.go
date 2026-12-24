// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

// The codes planning reports (docs/emitters/write-integrate.md), each carrying
// ir.NoSource, since an output file is no place in a spec.
const (
	// CodeFirstGeneration is an info: the root holds no manifest.
	CodeFirstGeneration = "engine/first-generation"
	// CodeFileEdited is a warning: a file either manifest tracks was edited by
	// its owner, and is kept as it is.
	CodeFileEdited = "engine/file-edited"
	// CodeArtifactWouldOverwrite is an error: a write would replace or pass
	// through what its owner holds, so nothing is written to the root.
	CodeArtifactWouldOverwrite = "engine/artifact-would-overwrite"
	// CodeManifestForeign is an error: the root holds another target's
	// manifest or pending manifest.
	CodeManifestForeign = "engine/manifest-foreign"
	// CodeManifestNewer is an error: a manifest of a newer schema than this
	// build reads.
	CodeManifestNewer = "engine/manifest-newer"
	// CodeManifestUnreadable is an error: what stands at a manifest's name is
	// no manifest, a directory or a symlink among them.
	CodeManifestUnreadable = "engine/manifest-unreadable"
)
