// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/dexpace/morphic/barrier"
	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathquote"
)

// record is what stands at one of the root's reserved names: its kind, the
// bytes of a manifest read whole, and the digest the plan records.
type record struct {
	raw    []byte
	digest string
	kind   entryKind
	// tooLong marks a manifest holding more than maxManifestBytes.
	tooLong bool
}

// records is what stands at the root's three reserved names.
type records struct {
	manifest, pending, temporary record
}

// readRecords reads the root's reserved names, by Lstat, since nothing can
// stand above the root's top.
func readRecords(ctx context.Context, read volume) (records, error) {
	var found records
	var err error
	if found.manifest, err = readRecord(ctx, read, manifest.FileName); err != nil {
		return records{}, err
	}
	if found.pending, err = readRecord(ctx, read, manifest.PendingName); err != nil {
		return records{}, err
	}
	if found.temporary, err = readRecord(ctx, read, manifest.PendingTemporaryName); err != nil {
		return records{}, err
	}
	return found, nil
}

// readRecord reads what stands at the reserved name. A manifest is read whole
// up to maxManifestBytes; the pending manifest's temporary file is only
// digested, since the next pending manifest is written over it.
func readRecord(ctx context.Context, read volume, name string) (record, error) {
	info, err := read.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return record{kind: kindNone}, nil
	}
	if err != nil {
		return record{}, fmt.Errorf("read %s: %w", pathquote.Quote(name), err)
	}
	kind := kindOf(info.Mode().Type())
	if kind != kindFile {
		return record{kind: kind}, nil
	}
	if name == manifest.PendingTemporaryName {
		digest, _, err := digestOf(ctx, read, name, make([]byte, digestBufferBytes))
		if err != nil {
			return record{}, err
		}
		return record{digest: digest, kind: kindFile}, nil
	}
	raw, err := readBounded(ctx, read, name)
	if err != nil {
		return record{}, err
	}
	if len(raw) > maxManifestBytes {
		return record{kind: kindFile, tooLong: true}, nil
	}
	return record{raw: raw, digest: manifest.Digest(raw), kind: kindFile}, nil
}

// readBounded reads the file name to its end or one byte past
// maxManifestBytes, whichever comes first, asking ctx before each read.
func readBounded(ctx context.Context, read volume, name string) (raw []byte, err error) {
	file, err := read.Open(name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", pathquote.Quote(name), err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	raw, err = io.ReadAll(io.LimitReader(stoppable(ctx, file), maxManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", pathquote.Quote(name), err)
	}
	return raw, nil
}

// decodeRecords decodes the manifest and the pending manifest, returning the
// error finding each draws (docs/emitters/write-integrate.md#what-the-manifest-records),
// and refuses a directory or a link at the pending manifest's temporary name,
// which the pending manifest's own write would meet after the verdict.
func decodeRecords(root string, target emitters.TargetKey, read records) (*manifest.Manifest, *manifest.Pending, []ir.Diagnostic) {
	var refusals []placedFinding
	refuse := func(name, code, why string) {
		refusals = append(refusals, newFinding(name, ir.SeverityError, code, fmt.Sprintf(
			"%s under the output root %s %s, so nothing is written to the root", pathquote.Quote(name), pathquote.Quote(root), why)))
	}
	prior, err := decodeRecord(read.manifest, manifest.Decode)
	refuseRecord(manifest.FileName, read.manifest, err, prior.Target, target, refuse)
	pending, err := decodeRecord(read.pending, manifest.DecodePending)
	refuseRecord(manifest.PendingName, read.pending, err, pending.Target, target, refuse)
	if read.temporary.kind != kindNone && read.temporary.kind != kindFile {
		refuse(manifest.PendingTemporaryName, CodeManifestUnreadable, "cannot be read: it is "+kindName(read.temporary.kind))
	}
	if len(refusals) > 0 {
		return nil, nil, sortFindings(refusals)
	}
	var priorAt *manifest.Manifest
	if read.manifest.kind == kindFile {
		priorAt = &prior
	}
	var pendingAt *manifest.Pending
	if read.pending.kind == kindFile {
		pendingAt = &pending
	}
	return priorAt, pendingAt, nil
}

// decodeRecord decodes a record standing as a file within the bound, and
// returns the zero T for any other.
func decodeRecord[T any](read record, decode func([]byte) (T, error)) (T, error) {
	if read.kind != kindFile || read.tooLong {
		var zero T
		return zero, nil
	}
	return decode(read.raw)
}

// refuseRecord refuses what stands at the reserved name, read and decoded with
// err, its decoded target stated, where it is no manifest of target.
func refuseRecord(name string, read record, err error, stated string, target emitters.TargetKey, refuse func(name, code, why string)) {
	switch {
	case read.kind == kindNone:
	case read.kind != kindFile:
		refuse(name, CodeManifestUnreadable, "cannot be read: it is "+kindName(read.kind))
	case read.tooLong:
		refuse(name, CodeManifestUnreadable, fmt.Sprintf("cannot be read: it holds more than %d MiB", maxManifestBytes>>20))
	case errors.Is(err, manifest.ErrNewerSchema):
		refuse(name, CodeManifestNewer, fmt.Sprintf("was written by a newer Morphic, of a manifest schema past %d", manifest.Schema))
	case err != nil:
		refuse(name, CodeManifestUnreadable, "is no manifest: "+barrier.Line(err))
	case stated != string(target):
		refuse(name, CodeManifestForeign, fmt.Sprintf("is target %.64q's, not %.64q's", stated, string(target)))
	}
}

// kindName names what stands at a reserved name that is no file: a
// directory, or anything that is neither a regular file nor a directory, a
// symbolic link or a device among them.
func kindName(kind entryKind) string {
	if kind == kindDirectory {
		return "a directory"
	}
	return "neither a regular file nor a directory"
}
