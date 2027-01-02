// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/pathfmt"
	"github.com/dexpace/morphic/pathfold"
)

// pathRuleCase is a generation whose paths break a rule over paths, and the
// words its breach holds. A rule over a whole path names no segment. Where the
// paths break two rules, oneOf holds the words of each, of which the breach
// holds one, since which is named is no part of the contract.
type pathRuleCase struct {
	name      string
	paths     []string
	words     []string
	oneOf     []string
	wholePath bool
}

// artifactsAt returns an artifact at each of paths, in order, each placing
// its generated-by line nowhere, so only its path can break a duty.
func artifactsAt(paths ...string) []emitters.Artifact {
	artifacts := make([]emitters.Artifact, 0, len(paths))
	for _, artifactPath := range paths {
		artifacts = append(artifacts, emitters.Artifact{Path: artifactPath, Header: emitters.HeaderNone})
	}
	return artifacts
}

// generateAt returns what the target keyed go generates where it returns an
// artifact at each of paths and says nothing.
func generateAt(t *testing.T, paths []string) (emitters.TargetOutput, error) {
	t.Helper()
	output := emitters.Output{Artifacts: artifactsAt(paths...)}
	configuredTarget := configuredTargetOf(t, stubGenerator{configuration: firstVersion, output: output})
	return configuredTarget.Generate(t.Context(), inputOf(t, oneSourceDocument()))
}

// atPath returns the words a breach of artifact index at artifactPath opens
// with: its index and its path, quoted.
func atPath(index int, artifactPath string) string {
	return fmt.Sprintf("artifact %d path %s: ", index, pathfmt.Quote(artifactPath))
}

// atSegment returns the words a breach of a segment rule opens with: the
// artifact's index and path, then the segment's index and the segment, each
// quoted on its own.
func atSegment(index int, artifactPath string, segmentIndex int, segment string) string {
	return atPath(index, artifactPath) + fmt.Sprintf("segment %d %s: ", segmentIndex, emitters.QuoteBounded(segment))
}

// portableRuleCase is a generation whose one artifact holds segment as a
// directory, since the rules hold for every segment and not a file's own name
// alone, and the breach naming the segment, then the rule pathfold.ValidateSegment
// refuses it by.
func portableRuleCase(name, segment, rule string) pathRuleCase {
	artifactPath := segment + "/y.go"
	return pathRuleCase{name: name, paths: []string{artifactPath}, words: []string{atSegment(0, artifactPath, 0, segment) + rule}}
}

// deviceNameCases returns a case for each Windows device name
// docs/emitters/emit/rules.md lists, as a directory before a dot, in lower
// and in upper case.
func deviceNameCases() []pathRuleCase {
	names := []string{
		"con", "prn", "aux", "nul", "conin$", "conout$",
		"com0", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9", "com¹", "com²", "com³",
		"lpt0", "lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9", "lpt¹", "lpt²", "lpt³",
	}
	cases := make([]pathRuleCase, 0, 2*len(names))
	for _, name := range names {
		rule := fmt.Sprintf("is the Windows device name %q", name)
		cases = append(cases,
			portableRuleCase("the device name "+name, name+".x", rule),
			portableRuleCase("the device name "+name+" in upper case", strings.ToUpper(name)+".X", rule))
	}
	return cases
}

// refusedCharacterCases returns a case for each character Windows refuses in
// a name that can reach a segment, docs/emitters/emit/rules.md's list but the
// slash, which parts segments, and the backslash, which manifest.ValidatePath
// refuses too, so lexicalCases holds it.
func refusedCharacterCases() []pathRuleCase {
	characters := []rune{'<', '>', ':', '"', '|', '?', '*'}
	for character := rune(0x00); character <= 0x1F; character++ {
		characters = append(characters, character)
	}
	cases := make([]pathRuleCase, 0, len(characters))
	for _, character := range characters {
		cases = append(cases, portableRuleCase(fmt.Sprintf("the character %U", character),
			"a"+string(character)+"b", fmt.Sprintf("holds %q, which Windows refuses in a name", character)))
	}
	return cases
}

// reservedNameCases returns, for each name the manifest reserves, a case
// writing it in upper case, and one writing it as a directory, and the same of
// the temporary file's name at the root and below it.
func reservedNameCases() []pathRuleCase {
	names := []string{manifest.FileName, manifest.PendingName, manifest.PendingTemporaryName}
	temporaries := []string{manifest.TemporaryName, ".MORPHIC.TMP", "models/deep/" + manifest.TemporaryName, "models/.Morphic.Tmp/x.go"}
	const temporaryRule = "uses the reserved temporary file name .morphic.tmp"
	cases := make([]pathRuleCase, 0, len(temporaries)+2*len(names))
	for _, reserved := range temporaries {
		cases = append(cases, pathRuleCase{name: "the temporary file at " + reserved, paths: []string{reserved}, wholePath: true,
			words: []string{atPath(0, reserved), temporaryRule}})
	}
	for _, name := range names {
		upper, directory := strings.ToUpper(name), name+"/x.go"
		cases = append(cases,
			pathRuleCase{name: name + " in upper case", paths: []string{upper}, wholePath: true,
				words: []string{atPath(0, upper), "uses a reserved manifest name"}},
			pathRuleCase{name: name + " as a directory", paths: []string{directory}, wholePath: true,
				words: []string{atPath(0, directory), "uses a reserved manifest name"}})
	}
	return cases
}

// lexicalCases returns a case for each path manifest.ValidatePath refuses by
// its spelling alone, with the words of the rule it breaks and of the rule
// pathfold.ValidateSegment refuses one of its segments by, which each breaks too.
func lexicalCases() []pathRuleCase {
	const empty, dot = "is empty", "ends in a dot or a space"
	rules := []struct{ path, rule, portable string }{
		{path: "", rule: "is not clean", portable: empty},
		{path: "/a", rule: "is absolute", portable: empty},
		{path: `a\b`, rule: "contains a backslash", portable: `holds '\\', which Windows refuses in a name`},
		{path: "a/./b", rule: "is not clean", portable: dot},
		{path: "a//b", rule: "is not clean", portable: empty},
		{path: "a/", rule: "is not clean", portable: empty},
		{path: ".", rule: "does not name a file", portable: dot},
		{path: "..", rule: "climbs above the output root", portable: dot},
		{path: "../a", rule: "climbs above the output root", portable: dot},
	}
	cases := make([]pathRuleCase, 0, len(rules))
	for _, rule := range rules {
		cases = append(cases, pathRuleCase{name: fmt.Sprintf("the path %q", rule.path), paths: []string{rule.path},
			words: []string{atPath(0, rule.path)}, oneOf: []string{rule.rule, rule.portable}})
	}
	return cases
}

// treeCases returns a case for each rule the paths of one generation break
// together: their order, one path twice, a path that is a directory of
// another, and a directory spelled two ways, each by bytes and by the fold,
// wherever the pair meets in the tree. It also holds a file name one byte
// longer than a segment may be, and a file and a directory not UTF-8 beside one
// spelled with U+FFFD, which the fold joins them with though no file system
// does: each is refused by pathfold.ValidateSegment's rule, since the tree folds only
// what that admitted.
func treeCases() []pathRuleCase {
	const decomposed, composed = "e\u0301", "\u00E9"
	return []pathRuleCase{
		{name: "out of order", paths: []string{"b", "a"}, wholePath: true,
			words: []string{atPath(1, "a") + "sorts before the path of the artifact before it"}},
		{name: "two artifacts on one path", paths: []string{"a.go", "a.go"},
			words: []string{atSegment(1, "a.go", 0, "a.go") + `a file "a.go" is already there`}},
		{name: "two artifacts on one path by the fold", paths: []string{"A.go", "a.go"},
			words: []string{atSegment(1, "a.go", 0, "a.go") + `a file "A.go" is already there`}},
		{name: "a file beside a directory of its name", paths: []string{"a", "a/b"},
			words: []string{atSegment(1, "a/b", 0, "a") + `a file "a" is there, where a directory must pass`}},
		{name: "a file beside a directory of its name by the fold", paths: []string{"A", "a/b"},
			words: []string{atSegment(1, "a/b", 0, "a") + `a file "A" is there, where a directory must pass`}},
		{name: "a directory beside a file of its name by the fold", paths: []string{"A/b", "a"},
			words: []string{atSegment(1, "a", 0, "a") + `a directory "A" is already there`}},
		{name: "A.go/x beside a.go", paths: []string{"A.go/x", "a.go"},
			words: []string{atSegment(1, "a.go", 0, "a.go") + `a directory "A.go" is already there`}},
		{name: "Models beside models/x.go", paths: []string{"Models", "models/x.go"},
			words: []string{atSegment(1, "models/x.go", 0, "models") + `a file "Models" is there, where a directory must pass`}},
		{name: "Models/a.go beside models/b.go", paths: []string{"Models/a.go", "models/b.go"},
			words: []string{atSegment(1, "models/b.go", 0, "models") + `the directory is spelled "Models" already`}},
		{name: "Models/a.go beside models/sub/b.go", paths: []string{"Models/a.go", "models/sub/b.go"},
			words: []string{atSegment(1, "models/sub/b.go", 0, "models") + `the directory is spelled "Models" already`}},
		{name: "a decomposed directory beside a composed file", paths: []string{decomposed + "/x", composed},
			words: []string{atSegment(1, composed, 0, composed) + "a directory " + emitters.QuoteBounded(decomposed) + " is already there"}},
		{name: "a decomposed directory beside a composed directory", paths: []string{decomposed + "/x", composed + "/y"},
			words: []string{atSegment(1, composed+"/y", 0, composed) + "the directory is spelled " + emitters.QuoteBounded(decomposed) + " already"}},
		{name: "a file name of 256 bytes", paths: []string{strings.Repeat("a", 256)},
			words: []string{atSegment(0, strings.Repeat("a", 256), 0, strings.Repeat("a", 256)) + "is longer than 255 bytes"}},
		{name: "a file not UTF-8 beside one the fold joins it with", paths: []string{"a\uFFFD", "a\xff"},
			words: []string{atSegment(1, "a\xff", 0, "a\xff") + "is not UTF-8"}},
		{name: "a directory not UTF-8 beside one the fold joins it with", paths: []string{"x/a\uFFFD/y", "x/a\xff/z"},
			words: []string{atSegment(1, "x/a\xff/z", 1, "a\xff") + "is not UTF-8"}},
	}
}

// directorySegmentCases returns a case for each rule pathfold.ValidateSegment holds
// a segment to beside its characters, each at a directory position.
func directorySegmentCases() []pathRuleCase {
	return []pathRuleCase{
		portableRuleCase("86 three-byte characters", strings.Repeat("日", 86), "is longer than 255 bytes"),
		portableRuleCase("an unassigned code point", "a\u0378", "holds U+0378, which Unicode leaves unassigned"),
		portableRuleCase("the noncharacter U+FDD0", "a\uFDD0", "holds U+FDD0, which Unicode leaves unassigned"),
		portableRuleCase("31 marks", "a"+strings.Repeat("\u0301", 31), "holds more than 30 combining marks in a row"),
		portableRuleCase("aux.v1.go", "aux.v1.go", `is the Windows device name "aux"`),
		portableRuleCase("nul .txt", "nul .txt", `is the Windows device name "nul"`),
		portableRuleCase("a segment not UTF-8", "a\xff", "is not UTF-8"),
		portableRuleCase("a trailing dot", "a.", "ends in a dot or a space"),
		portableRuleCase("a trailing space", "a ", "ends in a dot or a space"),
		portableRuleCase("63 unprintable runes and a control character",
			strings.Repeat(unprintable, 63)+"\x01", `holds '\x01', which Windows refuses in a name`),
		portableRuleCase("a long segment of wide escapes", strings.Repeat(unprintable, 1000), "is longer than 255 bytes"),
	}
}

// TestGenerate_RefusesABreachOfAPathRule holds a generation to each rule over
// its paths docs/emitters/emit/rules.md states: a breach naming the artifact,
// its path and the rule, and for a rule over a segment the segment, with a
// zero TargetOutput. A pair that collides only under the fold is refused
// whichever the byte order places first, as a file or as a directory. A path
// breaking two rules draws the words of one.
func TestGenerate_RefusesABreachOfAPathRule(t *testing.T) {
	t.Parallel()
	tests := treeCases()
	tests = append(tests, reservedNameCases()...)
	tests = append(tests, lexicalCases()...)
	tests = append(tests, directorySegmentCases()...)
	tests = append(tests, deviceNameCases()...)
	tests = append(tests, refusedCharacterCases()...)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			generation, err := generateAt(t, tc.paths)

			assertBreach(t, generation, err, tc.words...)
			assertHoldsOneOf(t, err, tc.oneOf)
			if tc.wholePath {
				assert.NotContains(t, err.Error(), ": segment ", "a rule over a whole path named a segment")
			}
		})
	}
}

// TestGenerate_AdmitsWhatThePathRulesAllow holds a generation whose paths
// keep every rule, each at its limit where it has one, to the artifacts it
// returned: a segment that is long in bytes but not in characters, a directory
// and a file named by as many bytes as a segment may hold, characters the
// rules leave alone, and paths that fold apart.
func TestGenerate_AdmitsWhatThePathRulesAllow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		paths []string
	}{
		{name: "85 three-byte characters as a directory holding a file", paths: []string{strings.Repeat("日", 85) + "/x.go"}},
		{name: "a 255-byte directory segment", paths: []string{strings.Repeat("a", 255) + "/x.go"}},
		{name: "a 255-byte file name", paths: []string{strings.Repeat("a", 255)}},
		{name: "a private-use code point", paths: []string{"a\uE000.go"}},
		{name: "30 marks", paths: []string{"a" + strings.Repeat("\u0301", 30) + ".go"}},
		{name: "85 conjoining vowels as a directory holding a file", paths: []string{strings.Repeat("\u1161", 85) + "/x.go"}},
		{name: "a space inside a segment", paths: []string{"a b/c d.go"}},
		{name: "A.go/x beside b.go", paths: []string{"A.go/x", "b.go"}},
		{name: "files in one directory spelled alike", paths: []string{"Models/a.go", "Models/b.go", "Models/sub/c.go"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			generation, err := generateAt(t, tc.paths)

			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(artifactsAt(tc.paths...), generation.Artifacts))
		})
	}
}

// pathsThreeDirectoriesDeep returns count sorted paths, each a file three
// directories deep, sixteen files to a directory.
func pathsThreeDirectoriesDeep(count int) []string {
	paths := make([]string, 0, count)
	for index := range count {
		paths = append(paths, fmt.Sprintf("group%03d/models/sub/file%04d.go", index/16, index))
	}
	return paths
}

// pathsDeep returns eight sorted paths, each a file depth directories deep in
// the one chain of directories they share.
func pathsDeep(depth int) []string {
	var directories strings.Builder
	for level := range depth {
		fmt.Fprintf(&directories, "level%03d/", level)
	}
	paths := make([]string, 0, 8)
	for index := range 8 {
		paths = append(paths, fmt.Sprintf("%sfile%d.go", directories.String(), index))
	}
	return paths
}

// segmentBytes returns the bytes the segments of paths hold, the slashes
// parting them left out.
func segmentBytes(paths []string) int {
	var total int
	for _, artifactPath := range paths {
		for segment := range strings.SplitSeq(artifactPath, "/") {
			total += len(segment)
		}
	}
	return total
}

// TestCheckPaths_FoldsEachSegmentOnce holds the path duties to handing the
// fold they are given each segment of each path once, alone: exactly the
// segments' bytes at n, 2n and 4n artifacts three directories deep and at
// depths d, 2d and 4d, so linear. Folding ancestors whole, refolding earlier
// paths, or slicing a folded path's prefixes reddens it. It is blind to work
// handing that fold nothing: a scan of children kept in a slice, and a fold
// called directly, as manifest.ValidatePath folds a short segment a reserved name
// may match. A change that skips refolding a byte-equal segment updates it.
func TestCheckPaths_FoldsEachSegmentOnce(t *testing.T) {
	t.Parallel()
	const (
		artifacts = 64
		depth     = 16
	)
	tests := []struct {
		name  string
		paths []string
	}{
		{name: "n artifacts", paths: pathsThreeDirectoriesDeep(artifacts)},
		{name: "2n artifacts", paths: pathsThreeDirectoriesDeep(2 * artifacts)},
		{name: "4n artifacts", paths: pathsThreeDirectoriesDeep(4 * artifacts)},
		{name: "depth d", paths: pathsDeep(depth)},
		{name: "depth 2d", paths: pathsDeep(2 * depth)},
		{name: "depth 4d", paths: pathsDeep(4 * depth)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var folded int
			countingFold := func(segment string) string {
				assert.NotContains(t, segment, "/", "the fold was handed more than one segment")
				folded += len(segment)
				return pathfold.Fold(segment)
			}

			err := emitters.CheckPaths(artifactsAt(tc.paths...), countingFold)

			require.NoError(t, err)
			assert.Equal(t, segmentBytes(tc.paths), folded, "bytes folded")
		})
	}
}
