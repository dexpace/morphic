// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/panicguard"
	"github.com/dexpace/morphic/pathfmt"
)

// reservedFile is what exists at one of the root's reserved names: its kind,
// the bytes of a manifest or write journal read whole, and the digest the plan
// records.
type reservedFile struct {
	raw    []byte
	digest string
	kind   entryKind
	// tooLong marks a manifest or write journal holding more than
	// maxManifestBytes.
	tooLong bool
}

// reservedFiles is what exists at the root's three reserved names.
type reservedFiles struct {
	manifest, pending, temporary reservedFile
}

// observations returns what exists at each reserved name, as a plan records it.
func (r reservedFiles) observations() map[string]observation {
	return map[string]observation{
		manifest.FileName:             {kind: r.manifest.kind, digest: r.manifest.digest},
		manifest.PendingName:          {kind: r.pending.kind, digest: r.pending.digest},
		manifest.PendingTemporaryName: {kind: r.temporary.kind, digest: r.temporary.digest},
	}
}

// readReservedFiles reads the root's reserved names, by Lstat, since nothing
// can exist above the root's top.
func readReservedFiles(ctx context.Context, fsys rootFS) (reservedFiles, error) {
	var found reservedFiles
	var err error
	if found.manifest, err = readReservedFile(ctx, fsys, manifest.FileName); err != nil {
		return reservedFiles{}, err
	}
	if found.pending, err = readReservedFile(ctx, fsys, manifest.PendingName); err != nil {
		return reservedFiles{}, err
	}
	if found.temporary, err = readReservedFile(ctx, fsys, manifest.PendingTemporaryName); err != nil {
		return reservedFiles{}, err
	}
	return found, nil
}

// readReservedFile reads what exists at the reserved name. The manifest and
// the write journal are read whole up to maxManifestBytes; the temporary file
// both are written through is only digested, since the next run removes it
// before writing either.
func readReservedFile(ctx context.Context, fsys rootFS, name string) (reservedFile, error) {
	info, err := lstat(ctx, fsys, name)
	if errors.Is(err, fs.ErrNotExist) {
		return reservedFile{kind: kindNone}, nil
	}
	if err != nil {
		return reservedFile{}, fmt.Errorf("read %s: %w", pathfmt.Quote(name), err)
	}
	kind := kindOf(info.Mode().Type())
	if kind != kindFile {
		return reservedFile{kind: kind}, nil
	}
	if name == manifest.PendingTemporaryName {
		digest, _, digestErr := digestOf(ctx, fsys, name, make([]byte, digestBufferBytes))
		if digestErr != nil {
			return reservedFile{}, digestErr
		}
		return reservedFile{digest: digest, kind: kindFile}, nil
	}
	raw, err := readBounded(ctx, fsys, name)
	if err != nil {
		return reservedFile{}, err
	}
	if len(raw) > maxManifestBytes {
		return reservedFile{kind: kindFile, tooLong: true}, nil
	}
	return reservedFile{raw: raw, digest: manifest.Digest(raw), kind: kindFile}, nil
}

// readBounded reads the file name to its end or one byte past
// maxManifestBytes, whichever comes first, asking ctx before opening and
// before each read.
func readBounded(ctx context.Context, fsys rootFS, name string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw, err := readBoundedFile(ctx, fsys, name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", pathfmt.Quote(name), err)
	}
	return raw, nil
}

// readBoundedFile opens name and reads up to one byte past maxManifestBytes,
// joining any close error so readBounded wraps every file error once.
func readBoundedFile(ctx context.Context, fsys rootFS, name string) (raw []byte, err error) {
	file, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	return io.ReadAll(io.LimitReader(contextReader(ctx, file), maxManifestBytes+1))
}

// decodeReservedFiles decodes the manifest and the write journal, returning
// the error finding each draws
// (docs/emitters/write-integrate.md#what-the-manifest-records), and refuses a
// directory or a symlink at the temporary name both are written through, which
// those writes would meet after the verdict.
func decodeReservedFiles(root string, target emitters.TargetKey, reserved reservedFiles) (prior *manifest.Manifest, pending *manifest.WriteJournal, findings []ir.Diagnostic) {
	var refusals []placedDiagnostic
	refuse := func(name, code, why string) {
		message := fmt.Sprintf("%s under the output root %s %s, so nothing is written to the root", pathfmt.Quote(name), pathfmt.Quote(root), why)
		if code == CodeManifestInvalid {
			message += "; " + remedyAt(name)
		}
		refusals = append(refusals, newDiagnostic(name, ir.SeverityError, code, message))
	}
	// A reserved file that is no file, or too long, holds no bytes to decode,
	// and refuseReservedFile says so before it reads the decoding's error.
	decodedManifest, err := manifest.Decode(reserved.manifest.raw)
	refuseReservedFile(manifest.FileName, reserved.manifest, err, decodedManifest.Target, target, refuse)
	decodedPending, err := manifest.DecodeJournal(reserved.pending.raw)
	refuseReservedFile(manifest.PendingName, reserved.pending, err, decodedPending.Target, target, refuse)
	if reserved.temporary.kind != kindNone && reserved.temporary.kind != kindFile {
		refuse(manifest.PendingTemporaryName, CodeManifestInvalid, "cannot be read: it is "+kindName(reserved.temporary.kind))
	}
	if len(refusals) > 0 {
		return nil, nil, sortDiagnostics(refusals)
	}
	if reserved.manifest.kind == kindFile {
		prior = &decodedManifest
	}
	if reserved.pending.kind == kindFile {
		pending = &decodedPending
	}
	return prior, pending, nil
}

// moveAwayRemedy is how a run goes on without a manifest or a write journal.
const moveAwayRemedy = "copy out each file edited under this root and then move this away: " +
	"the next run can rewrite or remove such a file, as nothing tells it from the target's own"

// remedyAt returns what the root's owner does about something unreadable at the
// reserved name, whatever is there. Which edited files the next run would keep
// without it, write-integrate.md says; a message that listed them would leave
// one out, so it has each copied out first.
func remedyAt(name string) string {
	switch name {
	case manifest.FileName:
		return "put back the manifest the last run wrote, or, with none to put back, " + moveAwayRemedy
	case manifest.PendingName:
		return "unless a run is writing there now, " + moveAwayRemedy
	default:
		return "move it away: a run writes its manifest and its write journal through that name"
	}
}

// refuseReservedFile refuses what exists at the reserved name, found and
// decoded with err, its decoded target stated, where it is no manifest or
// write journal of target.
func refuseReservedFile(name string, found reservedFile, err error, stated string, target emitters.TargetKey, refuse func(name, code, why string)) {
	noun := "manifest"
	if name == manifest.PendingName {
		noun = "write journal"
	}
	switch {
	case found.kind == kindNone:
	case found.kind != kindFile:
		refuse(name, CodeManifestInvalid, "cannot be read: it is "+kindName(found.kind))
	case found.tooLong:
		refuse(name, CodeManifestInvalid, fmt.Sprintf("cannot be read: it holds more than %d MiB", maxManifestBytes>>20))
	case errors.Is(err, manifest.ErrNewerVersion):
		refuse(name, CodeManifestUnsupportedVersion, fmt.Sprintf("was written by a newer Morphic, of a %s schema past %d", noun, manifest.SchemaVersion))
	case err != nil:
		refuse(name, CodeManifestInvalid, "is no "+noun+": "+panicguard.FormatOneLine(err))
	case stated != string(target):
		refuse(name, CodeManifestTargetMismatch, fmt.Sprintf(
			"is target %.64q's, not %q's, and each target needs an output root of its own", stated, target))
	}
}

// kindName names what exists at a reserved name that is no file: a directory,
// or anything that is neither a regular file nor a directory, a symbolic link
// or a device among them.
func kindName(kind entryKind) string {
	if kind == kindDirectory {
		return "a directory"
	}
	return "neither a regular file nor a directory"
}
