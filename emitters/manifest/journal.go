// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/dexpace/morphic/jsonerror"
)

// WriteJournal records the file digests of an in-flight generation so an
// interrupted write recovers on the next run
// (docs/emitters/write-integrate.md).
type WriteJournal struct {
	// SchemaVersion is the schema version the manifest will state.
	SchemaVersion int `json:"schemaVersion"`
	// Target is the target the manifest will state.
	Target string `json:"target"`
	// FileDigests holds, for each path, every digest known to be the
	// generation's.
	FileDigests map[string][]string `json:"fileDigests,omitempty"`
}

// DecodeJournal reads a JSON write journal, checking [SchemaVersion] before
// strict decoding so a newer write journal returns [ErrNewerVersion] even with
// unknown members. Returned digests are sorted. An error is worded for a
// message, bounded and the same on every run.
func DecodeJournal(raw []byte) (WriteJournal, error) {
	if err := checkSchemaVersion(raw, "write journal"); err != nil {
		return WriteJournal{}, err
	}
	var decoded WriteJournal
	if err := json.Unmarshal(raw, &decoded, json.RejectUnknownMembers(true)); err != nil {
		return WriteJournal{}, fmt.Errorf("decode write journal: %w", jsonerror.Format(err))
	}
	if err := checkJournal(decoded); err != nil {
		return WriteJournal{}, fmt.Errorf("decode write journal: %w", err)
	}
	for _, digests := range decoded.FileDigests {
		slices.Sort(digests)
	}
	return decoded, nil
}

// EncodeJournal validates journal, sorts copies of its FileDigests slices
// without modifying the caller's map or slices, and encodes it as two-space
// indented deterministic JSON with a trailing newline.
func EncodeJournal(journal WriteJournal) ([]byte, error) {
	if journal.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("encode write journal: schemaVersion %d must be %d", journal.SchemaVersion, SchemaVersion)
	}
	if err := checkJournal(journal); err != nil {
		return nil, fmt.Errorf("encode write journal: %w", err)
	}
	canonical := WriteJournal{
		SchemaVersion: journal.SchemaVersion,
		Target:        journal.Target,
	}
	if len(journal.FileDigests) > 0 {
		canonical.FileDigests = make(map[string][]string, len(journal.FileDigests))
		for listedPath, digests := range journal.FileDigests {
			sortedDigests := slices.Clone(digests)
			slices.Sort(sortedDigests)
			canonical.FileDigests[listedPath] = sortedDigests
		}
	}
	raw, err := json.Marshal(canonical, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return nil, fmt.Errorf("encode write journal: %w", err)
	}
	return append(raw, '\n'), nil
}
