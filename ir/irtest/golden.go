// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irtest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dexpace/morphic/ir"
)

var update = flag.Bool("update", false, "rewrite golden files instead of comparing")

// Update reports whether -update was passed to go test.
func Update() bool { return *update }

// encodeGolden serializes doc as a golden stores it: deterministic indented
// JSON with a trailing newline, without the irVersion member. Both WriteGolden
// and compareGolden encode through this one function, so the golden writer and
// the golden comparer cannot disagree about what "the golden encoding" is.
// Both screen out a nil or foreign-stamped doc first, so one never reaches
// here.
func encodeGolden(doc *ir.Document) ([]byte, error) {
	unstamped := *doc
	unstamped.IRVersion = ""
	raw, err := json.Marshal(&unstamped, jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// stampError reports a document a golden cannot stand for: one not stamped
// with ir.IRVersion. A golden leaves the stamp out, so this check is what
// still asserts it.
func stampError(doc *ir.Document) error {
	if doc.IRVersion != ir.IRVersion {
		return fmt.Errorf("document stamped irVersion %q, not ir.IRVersion %s", doc.IRVersion, ir.IRVersion)
	}
	return nil
}

// WriteGolden serializes doc deterministically, without its irVersion, and
// writes it to path, creating parent directories as needed. An empty path, a
// nil document and one not stamped with ir.IRVersion are caller errors,
// refused before anything is written.
//
// A nil document is worth refusing rather than encoding: it marshals to the
// four bytes "null", which every later run with a nil document matches, so a
// golden written from one asserts nothing while looking like a snapshot.
func WriteGolden(path string, doc *ir.Document) error {
	if path == "" {
		return errors.New("irtest: write golden: empty path")
	}
	if doc == nil {
		return errors.New("irtest: write golden: nil document")
	}
	if err := stampError(doc); err != nil {
		return fmt.Errorf("irtest: write golden %s: %w", path, err)
	}
	raw, err := encodeGolden(doc)
	if err != nil {
		return fmt.Errorf("irtest: marshal golden %s: %w", path, err)
	}
	return writeBytes(path, raw)
}

// writeBytes writes raw to path, creating parent directories as needed.
func writeBytes(path string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("irtest: mkdir for golden %s: %w", path, err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("irtest: write golden %s: %w", path, err)
	}
	return nil
}

// testingT is the subset of *testing.T that the golden compares rely on. It exists
// so the abort/failure branches can be exercised with a recording stub instead
// of aborting a real test.
type testingT interface {
	Helper()
	Failed() bool
	Fatalf(format string, args ...any)
	Errorf(format string, args ...any)
}

// CompareGolden compares doc against the golden file at goldenPath, or
// rewrites it when -update is set. Failures include a full diff. An empty
// goldenPath, a nil document and one not stamped with ir.IRVersion each fail
// the test immediately: this is a test helper, so refusing loudly is the only
// channel it has.
func CompareGolden(t *testing.T, goldenPath string, doc *ir.Document) {
	t.Helper()
	compareGolden(t, goldenPath, doc)
}

// compareGolden holds the comparison logic against the minimal testingT surface.
// The preconditions precede the -update branch, so a bad call is refused the
// same way whether the golden is being compared or rewritten.
func compareGolden(testingTValue testingT, goldenPath string, doc *ir.Document) {
	testingTValue.Helper()
	if goldenPath == "" {
		testingTValue.Fatalf("irtest: compare golden: empty golden path")
	}
	if doc == nil {
		testingTValue.Fatalf("irtest: compare golden: nil document")
	}
	if err := stampError(doc); err != nil {
		testingTValue.Fatalf("irtest: compare golden %s: %v", goldenPath, err)
	}
	raw, err := encodeGolden(doc)
	if err != nil {
		testingTValue.Fatalf("marshal document: %v", err)
	}
	compareBytes(testingTValue, goldenPath, raw)
}

// CompareBytes compares got against the golden file at path, or rewrites it
// when -update is set. It refuses an empty path, and under -update a test that
// has already failed, so a regression cannot be written into its own golden.
// Failures include a full diff.
//
// resolver_oracle_test.go of internal/harness and oracle_test.go of the
// canary declare their own -update and rewrite a list they merge reasons into,
// which is not a byte compare, so they stay out.
func CompareBytes(t *testing.T, path string, got []byte) {
	t.Helper()
	compareBytes(t, path, got)
}

// compareBytes is CompareBytes against the minimal testingT surface.
func compareBytes(testingTValue testingT, path string, got []byte) {
	testingTValue.Helper()
	if path == "" {
		testingTValue.Fatalf("irtest: compare golden: empty golden path")
	}
	if Update() {
		if testingTValue.Failed() {
			testingTValue.Fatalf("irtest: update golden %s: the test has already failed, so the golden is left as it was", path)
		}
		if err := writeBytes(path, got); err != nil {
			testingTValue.Fatalf("update golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		testingTValue.Fatalf("read golden %s (run with -update to create): %v", path, err)
	}
	if diff := cmp.Diff(string(want), string(got)); diff != "" {
		testingTValue.Errorf("golden mismatch for %s (-golden +got); -update rewrites it:\n%s", path, diff)
	}
}

// ReadGolden decodes the golden at path into the document it stands for,
// stamped with ir.IRVersion, which the golden leaves out. The Document decoder
// reads the result, so a golden that stores a stamp of its own is refused as
// a duplicate member, like anything else that decoder refuses.
func ReadGolden(path string) (*ir.Document, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("irtest: read golden: %w", err)
	}
	body := bytes.TrimLeft(raw, jsonSpace)
	if len(body) == 0 || body[0] != '{' {
		return nil, fmt.Errorf("irtest: read golden %s: not a JSON object", path)
	}
	members := body[1:]
	sep := ","
	if rest := bytes.TrimLeft(members, jsonSpace); len(rest) > 0 && rest[0] == '}' {
		sep = ""
	}

	// The version is MAJOR.MINOR.PATCH, so Go's quoting of it is JSON's.
	stamped := slices.Concat([]byte(`{"irVersion":`+strconv.Quote(ir.IRVersion)+sep), members)
	var doc ir.Document
	if err := json.Unmarshal(stamped, &doc); err != nil {
		return nil, fmt.Errorf("irtest: read golden %s: %w", path, err)
	}
	return &doc, nil
}

// jsonSpace is the whitespace JSON allows between tokens (RFC 8259 §2).
const jsonSpace = " \t\n\r"

// CorpusGoldens returns the slash-separated paths of every committed IR golden
// (*.golden.json) under the repository's testdata directory, relative to
// testdata and sorted.
func CorpusGoldens(t *testing.T) []string {
	t.Helper()
	return corpusGoldens(t, filepath.Join(RepoRoot(t), "testdata"))
}

// corpusGoldens is CorpusGoldens over root against the minimal testingT
// surface so tests can exercise its failure branches.
func corpusGoldens(testingTValue testingT, root string) []string {
	testingTValue.Helper()
	var documents []string
	err := fs.WalkDir(os.DirFS(root), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".golden.json") {
			return nil
		}
		documents = append(documents, path)
		return nil
	})
	if err != nil {
		testingTValue.Fatalf("irtest: walk corpus goldens under %s: %v", root, err)
	}
	if len(documents) == 0 {
		testingTValue.Fatalf("irtest: found no IR golden under %s", root)
	}
	slices.Sort(documents)
	return documents
}
