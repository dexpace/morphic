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
	"github.com/dexpace/morphic/pathfold"
	"github.com/dexpace/morphic/pathquote"
)

const (
	sha256HexLength = 64
	// maxTemporaryDigits mirrors docs/emitters/write-integrate.md: a temporary
	// file's name is a dot, its file's name and a number of up to 19 digits.
	maxTemporaryDigits = 19
)

// MaxFileNameBytes is the most bytes a file's own name, its path's last
// segment, may hold: the writer replaces a file through a temporary one named
// a dot, the file's name and up to 19 digits, which must fit in one segment
// (docs/emitters/emit/rules.md).
const MaxFileNameBytes = pathfold.MaxSegmentBytes - len(".") - maxTemporaryDigits

// maxReservedSpellingBytes bounds a spelling of a reserved name: a fold holds
// no fewer characters than what it folds, and a character is at most
// utf8.UTFMax bytes.
const maxReservedSpellingBytes = utf8.UTFMax *
	max(len(FileName), len(PendingName), len(PendingTemporaryName))

// schemaHeader reads the schema alone; a pointer tells an absent or null
// schema from a present one.
type schemaHeader struct {
	Schema *int `json:"schema"`
}

func checkSchema(raw []byte, kind string) error {
	var header schemaHeader
	if err := json.Unmarshal(raw, &header); err != nil {
		return fmt.Errorf("decode %s: %w", kind, jsonerror.Describe(err))
	}
	if header.Schema == nil {
		return fmt.Errorf("decode %s: schema is missing", kind)
	}
	schema := *header.Schema
	if schema > Schema {
		return fmt.Errorf("decode %s: schema %d exceeds supported schema %d: %w",
			kind, schema, Schema, ErrNewerSchema)
	}
	if schema < 1 {
		return fmt.Errorf("decode %s: schema %d must be at least 1", kind, schema)
	}
	return nil
}

func checkManifest(manifest Manifest) error {
	if manifest.Target == "" {
		return errors.New("target is empty")
	}
	if manifest.Options < 1 {
		return fmt.Errorf("options version %d must be at least 1", manifest.Options)
	}
	if err := CheckInputs(manifest.Inputs); err != nil {
		return err
	}
	seen := make(map[string]bool, len(manifest.Files))
	for _, entry := range manifest.Files {
		if err := CheckPath(entry.Path); err != nil {
			return err
		}
		if seen[entry.Path] {
			return fmt.Errorf("duplicate path %s", pathquote.Quote(entry.Path))
		}
		seen[entry.Path] = true
		if err := checkDigest(entry.Path, entry.Digest); err != nil {
			return err
		}
	}
	return nil
}

// CheckInputs returns nil if every field of inputs is non-empty, or an error
// naming the first empty field without quoting any field's value.
func CheckInputs(inputs Inputs) error {
	if inputs.Doc == "" {
		return errors.New("inputs.doc is empty")
	}
	if inputs.Plan == "" {
		return errors.New("inputs.plan is empty")
	}
	if inputs.Emitter == "" {
		return errors.New("inputs.emitter is empty")
	}
	if inputs.Config == "" {
		return errors.New("inputs.config is empty")
	}
	return nil
}

func checkPending(pending Pending) error {
	if pending.Target == "" {
		return errors.New("target is empty")
	}
	if err := checkPendingKnown(pending.Known); err != nil {
		return err
	}
	return checkPendingTemporaryFiles(pending.TemporaryFiles, pending.Known)
}

func checkPendingKnown(known map[string][]string) error {
	for _, listedPath := range slices.Sorted(maps.Keys(known)) {
		if err := CheckPath(listedPath); err != nil {
			return err
		}
		digests := known[listedPath]
		if len(digests) == 0 {
			return fmt.Errorf("path %s has no digest", pathquote.Quote(listedPath))
		}
		seenDigests := make(map[string]bool, len(digests))
		for _, digest := range digests {
			if err := checkDigest(listedPath, digest); err != nil {
				return err
			}
			if seenDigests[digest] {
				return fmt.Errorf("path %s repeats digest %.64q", pathquote.Quote(listedPath), digest)
			}
			seenDigests[digest] = true
		}
	}
	return nil
}

// checkPendingTemporaryFiles admits a temporary file that is also a known path: a
// later generation can hold a name an earlier pending manifest recorded
// (docs/emitters/write-integrate.md, apply step 2). The planner reads a
// recorded name as a listed path whose every digest is known, so a file there
// is the generation's: written where the generation holds the path, pruned
// where it does not, and never kept as its owner's edit.
func checkPendingTemporaryFiles(temporaryFiles []string, known map[string][]string) error {
	seenTemporaryFiles := make(map[string]bool, len(temporaryFiles))
	for _, temporaryFile := range temporaryFiles {
		// Kept for its clearer message: checkTemporaryFile admits only a name beside a held path.
		if err := checkLocalPath(temporaryFile); err != nil {
			return err
		}
		if seenTemporaryFiles[temporaryFile] {
			return fmt.Errorf("duplicate temporary file %s", pathquote.Quote(temporaryFile))
		}
		seenTemporaryFiles[temporaryFile] = true
		if err := checkTemporaryFile(temporaryFile, known); err != nil {
			return err
		}
	}
	return nil
}

// CheckPath returns nil if a manifest may list listedPath, or an error naming
// the path and a rule it breaks (docs/emitters/emit/rules.md). The rules read
// the string alone, so the verdict is the same on every host: the path holds
// no backslash, is clean ([path.Clean] leaves it as written), is not ".", does
// not start with "/", is not ".." and does not start with "../", its first
// segment does not fold to a reserved manifest name, and no segment folds to
// [TemporaryName]. A path a generation writes must pass it and also hold each
// segment to [pathfold.Portable] and its file name to [MaxFileNameBytes].
func CheckPath(listedPath string) error {
	if err := checkLocalPath(listedPath); err != nil {
		return err
	}
	if isReservedPath(listedPath) {
		return fmt.Errorf("path %s uses a reserved manifest name", pathquote.Quote(listedPath))
	}
	for segment := range strings.SplitSeq(listedPath, "/") {
		if isTemporaryName(segment) {
			return fmt.Errorf("path %s uses the reserved temporary file name %s", pathquote.Quote(listedPath), TemporaryName)
		}
	}
	return nil
}

func checkLocalPath(listedPath string) error {
	if strings.ContainsRune(listedPath, '\\') {
		return fmt.Errorf("path %s contains a backslash", pathquote.Quote(listedPath))
	}
	if path.Clean(listedPath) != listedPath {
		return fmt.Errorf("path %s is not clean", pathquote.Quote(listedPath))
	}
	if listedPath == "." {
		return fmt.Errorf("path %s does not name a file", pathquote.Quote(listedPath))
	}
	if strings.HasPrefix(listedPath, "/") {
		return fmt.Errorf("path %s is absolute", pathquote.Quote(listedPath))
	}
	if listedPath == ".." || strings.HasPrefix(listedPath, "../") {
		return fmt.Errorf("path %s climbs above the output root", pathquote.Quote(listedPath))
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
		return fmt.Errorf("path %s has invalid digest %.64q", pathquote.Quote(listedPath), digest)
	}
	for i := range len(hexDigits) {
		character := hexDigits[i]
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return fmt.Errorf("path %s has invalid digest %.64q", pathquote.Quote(listedPath), digest)
		}
	}
	return nil
}

func checkTemporaryFile(temporaryFile string, known map[string][]string) error {
	dir, base := path.Split(temporaryFile)
	if !strings.HasPrefix(base, ".") {
		return fmt.Errorf("temporary file %s must start with a dot in its base name", pathquote.Quote(temporaryFile))
	}
	rest := base[1:]
	for digits := 1; digits <= maxTemporaryDigits && digits < len(rest); digits++ {
		digitStart := len(rest) - digits
		if rest[digitStart] < '0' || rest[digitStart] > '9' {
			break
		}
		targetName := rest[:digitStart]
		if dir == "" && targetName == FileName {
			return nil
		}
		if _, ok := known[dir+targetName]; ok {
			return nil
		}
	}
	return fmt.Errorf("temporary file %s matches no known path or %s", pathquote.Quote(temporaryFile), FileName)
}
