// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync

// The codes reconciliation reports (docs/emitters/write-integrate.md), each
// carrying ir.NoSource, since an output file is no place in a spec.
const (
	// CodeManifestAbsent is an info: the root holds no manifest.
	CodeManifestAbsent = "engine/manifest-absent"
	// CodeFileEdited is a warning: a file the manifest or the journal tracks
	// was edited by its owner, and is kept as it is.
	CodeFileEdited = "engine/file-edited"
	// CodeArtifactWouldOverwrite is an error: a write would replace or pass
	// through what its owner holds, so nothing is written to the root.
	CodeArtifactWouldOverwrite = "engine/artifact-would-overwrite"
	// CodeManifestTargetMismatch is an error: the root holds another target's
	// manifest or write journal.
	CodeManifestTargetMismatch = "engine/manifest-target-mismatch"
	// CodeManifestUnsupportedVersion is an error: a manifest or write journal
	// of a newer schema than this build reads.
	CodeManifestUnsupportedVersion = "engine/unsupported-manifest-version"
	// CodeManifestInvalid is an error: what stands at the manifest's or the
	// write journal's name is not one, a directory or a symlink among them, or
	// what stands at the name of the temporary file both are written through is
	// no file.
	CodeManifestInvalid = "engine/invalid-manifest"
)
