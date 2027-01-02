// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dexpace/morphic/jsonerror"
	"github.com/dexpace/morphic/pathfmt"
	"github.com/dexpace/morphic/pathfold"
)

const sha256HexLength = 64

// maxReservedSpellingBytes bounds a spelling of a reserved name: a fold holds
// no fewer characters than what it folds, and a character is at most
// utf8.UTFMax bytes.
const maxReservedSpellingBytes = utf8.UTFMax *
	max(len(FileName), len(PendingName), len(PendingTemporaryName))

// schemaHeader reads schemaVersion alone; a pointer tells an absent or null
// schema version from a present one.
type schemaHeader struct {
	SchemaVersion *int `json:"schemaVersion"`
}

func checkSchemaVersion(raw []byte, kind string) error {
	var header schemaHeader
	if err := json.Unmarshal(raw, &header); err != nil {
		return fmt.Errorf("decode %s: %w", kind, jsonerror.Format(err))
	}
	if header.SchemaVersion == nil {
		return fmt.Errorf("decode %s: schemaVersion is missing", kind)
	}
	version := *header.SchemaVersion
	if version > SchemaVersion {
		return fmt.Errorf("decode %s: schemaVersion %d exceeds supported schemaVersion %d: %w",
			kind, version, SchemaVersion, ErrNewerVersion)
	}
	if version < 1 {
		return fmt.Errorf("decode %s: schemaVersion %d must be at least 1", kind, version)
	}
	return nil
}

func checkManifest(manifest Manifest) error {
	if manifest.Target == "" {
		return errors.New("target is empty")
	}
	if manifest.OptionsVersion < 1 {
		return fmt.Errorf("optionsVersion %d must be at least 1", manifest.OptionsVersion)
	}
	if err := ValidateInputs(manifest.Inputs); err != nil {
		return err
	}
	seen := make(map[string]bool, len(manifest.Files))
	for _, entry := range manifest.Files {
		if err := ValidatePath(entry.Path); err != nil {
			return err
		}
		if seen[entry.Path] {
			return fmt.Errorf("duplicate path %s", pathfmt.Quote(entry.Path))
		}
		seen[entry.Path] = true
		if err := checkDigest(entry.Path, entry.Digest); err != nil {
			return err
		}
	}
	return nil
}

// ValidateInputs returns nil if every field of inputs is non-empty, or an error
// naming the first empty field without quoting any field's value.
func ValidateInputs(inputs Inputs) error {
	if inputs.DocumentDigest == "" {
		return errors.New("inputs.documentDigest is empty")
	}
	if inputs.PlanDigest == "" {
		return errors.New("inputs.planDigest is empty")
	}
	if inputs.MorphicBuild == "" {
		return errors.New("inputs.morphicBuild is empty")
	}
	if inputs.ConfigDigest == "" {
		return errors.New("inputs.configDigest is empty")
	}
	return nil
}

func checkJournal(journal WriteJournal) error {
	if journal.Target == "" {
		return errors.New("target is empty")
	}
	return checkJournalDigests(journal.FileDigests)
}

func checkJournalDigests(fileDigests map[string][]string) error {
	for _, listedPath := range slices.Sorted(maps.Keys(fileDigests)) {
		if err := ValidatePath(listedPath); err != nil {
			return err
		}
		digests := fileDigests[listedPath]
		if len(digests) == 0 {
			return fmt.Errorf("path %s has no digest", pathfmt.Quote(listedPath))
		}
		seenDigests := make(map[string]bool, len(digests))
		for _, digest := range digests {
			if err := checkDigest(listedPath, digest); err != nil {
				return err
			}
			if seenDigests[digest] {
				return fmt.Errorf("path %s repeats digest %.64q", pathfmt.Quote(listedPath), digest)
			}
			seenDigests[digest] = true
		}
	}
	return nil
}

// ValidatePath returns nil if a manifest may list listedPath, or an error
// naming the path and a rule it breaks (docs/emitters/emit/rules.md). The
// rules read the string alone, so the verdict is the same on every host: the
// path holds no backslash, is clean ([path.Clean] leaves it as written), is
// not ".", does not start with "/", is not ".." and does not start with "../",
// its first segment does not fold to a reserved manifest name, and no segment
// folds to [TemporaryName]. A path a generation writes must pass it and also
// hold each segment to [pathfold.ValidateSegment].
func ValidatePath(listedPath string) error {
	if err := checkLocalPath(listedPath); err != nil {
		return err
	}
	if isReservedPath(listedPath) {
		return fmt.Errorf("path %s uses a reserved manifest name", pathfmt.Quote(listedPath))
	}
	for segment := range strings.SplitSeq(listedPath, "/") {
		if isTemporaryName(segment) {
			return fmt.Errorf("path %s uses the reserved temporary file name %s", pathfmt.Quote(listedPath), TemporaryName)
		}
	}
	return nil
}

func checkLocalPath(listedPath string) error {
	if strings.ContainsRune(listedPath, '\\') {
		return fmt.Errorf("path %s contains a backslash", pathfmt.Quote(listedPath))
	}
	if path.Clean(listedPath) != listedPath {
		return fmt.Errorf("path %s is not clean", pathfmt.Quote(listedPath))
	}
	if listedPath == "." {
		return fmt.Errorf("path %s does not name a file", pathfmt.Quote(listedPath))
	}
	if strings.HasPrefix(listedPath, "/") {
		return fmt.Errorf("path %s is absolute", pathfmt.Quote(listedPath))
	}
	if listedPath == ".." || strings.HasPrefix(listedPath, "../") {
		return fmt.Errorf("path %s climbs above the output root", pathfmt.Quote(listedPath))
	}
	return nil
}

func isReservedPath(listedPath string) bool {
	first, _, _ := strings.Cut(listedPath, "/")
	if len(first) > maxReservedSpellingBytes {
		return false
	}
	// The names are their own folds (TestFold_LeavesEachReservedNameAsWritten),
	// so only the listed segment is folded.
	folded := pathfold.Fold(first)
	return folded == FileName || folded == PendingName || folded == PendingTemporaryName
}

// isTemporaryName reports whether segment folds to TemporaryName. A fold
// begins with a dot only where what it folds does
// (TestFold_BeginsWithADotOnlyWhereANameDoes), so no other segment is folded:
// folding each one doubles what decoding a manifest costs.
func isTemporaryName(segment string) bool {
	return strings.HasPrefix(segment, ".") && len(segment) <= maxReservedSpellingBytes && pathfold.Fold(segment) == TemporaryName
}

func checkDigest(listedPath, digest string) error {
	hexDigits, ok := strings.CutPrefix(digest, digestPrefix)
	if !ok || len(hexDigits) != sha256HexLength {
		return fmt.Errorf("path %s has invalid digest %.64q", pathfmt.Quote(listedPath), digest)
	}
	for i := range len(hexDigits) {
		character := hexDigits[i]
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return fmt.Errorf("path %s has invalid digest %.64q", pathfmt.Quote(listedPath), digest)
		}
	}
	return nil
}
