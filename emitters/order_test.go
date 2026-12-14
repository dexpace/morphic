// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
	"github.com/dexpace/morphic/pathfold"
)

// pass is a part of Generate's checks, which reads all it checks before the
// next part reads anything (docs/emitters/contract/emitter.md#the-checked-calls).
type pass int

const (
	pathsPass pass = iota
	headersPass
	findingsPass
	somethingSaidPass
)

// readsEachArtifactWhole reports whether p holds one artifact to all its
// checks before reading the next, so that of two artifacts it names the
// earlier, whichever check each breaks.
func (p pass) readsEachArtifactWhole() bool {
	return p == pathsPass || p == headersPass
}

// unit is what a check is broken at: one artifact, one finding, or the
// output as a whole.
type unit int

const (
	atAnArtifact unit = iota
	atAFinding
	atTheOutput
)

// writing is whether a check can be broken beside an artifact, where no
// artifact is written, or either way.
type writing int

const (
	eitherWay writing = iota
	besideAnArtifact
	withNoArtifact
)

// The checks Generate runs, in the order the contract gives them.
const (
	byteOrderCheck      = "byte order"
	lexicalCheck        = "manifest.CheckPath"
	portableCheck       = "pathfold.Portable"
	directoryCheck      = "a directory in the tree"
	fileNameLengthCheck = "a file name's length"
	fileInTheTreeCheck  = "a file in the tree"
	placementCheck      = "the header's placement"
	markerCheck         = "the header's marker"
	verifyFindingsCheck = "irverify.VerifyFindings"
	namespaceCheck      = "the code's namespace"
	besideCheck         = "no-artifacts beside an artifact"
	warningCheck        = "no-artifacts as a warning"
	somethingSaidCheck  = "something said"
)

// orderCheck is one check Generate runs: the pass it belongs to, what it is
// broken at, where it can be broken, an output breaking it at its last
// artifact or finding, or whole, with each path under a directory, and the
// words of its breach of an output at an item, where the output breaks it
// there. The item of a check at the output is not read.
type orderCheck struct {
	alone   func(directory string) emitters.EmitterOutput
	breach  func(output emitters.EmitterOutput, item int) (string, bool)
	name    string
	pass    pass
	unit    unit
	writing writing
}

// generateChecks returns every check Generate runs, in the order
// docs/emitters/contract/emitter.md#the-checked-calls gives them.
func generateChecks() []orderCheck {
	fatal := func(diag *ir.Diagnostic) { diag.Severity = "fatal" }
	codedOutside := func(diag *ir.Diagnostic) { diag.Code = "openapi/x" }
	atInfo := func(diag *ir.Diagnostic) { *diag = noArtifactsAt(ir.SeverityInfo) }
	return []orderCheck{
		pathCheck(byteOrderCheck, breachOfByteOrder, "b", "a"),
		pathCheck(lexicalCheck, breachOfCheckPath, "x//y"),
		pathCheck(portableCheck, breachOfPortable, "x."),
		pathCheck(directoryCheck, breachOfDirectory, "A", "a/x"),
		pathCheck(fileNameLengthCheck, breachOfFileNameLength, fileNameTooLong),
		pathCheck(fileInTheTreeCheck, breachOfFileInTheTree, "A", "a"),
		headerCheck(placementCheck, breachOfPlacement, "top", goHeader),
		headerCheck(markerCheck, breachOfMarker, emitters.HeaderFirstLine, "package x\n"),
		findingCheck(verifyFindingsCheck, findingsPass, eitherWay, breachOfVerifyFindings, sayingOne(fatal)),
		findingCheck(namespaceCheck, findingsPass, eitherWay, breachOfNamespace, sayingOne(codedOutside)),
		findingCheck(besideCheck, somethingSaidPass, besideAnArtifact, breachOfNoArtifactsBeside, noArtifactsBesideOne),
		findingCheck(warningCheck, somethingSaidPass, withNoArtifact, breachOfNoArtifactsWarning, sayingOne(atInfo)),
		{name: somethingSaidCheck, pass: somethingSaidPass, unit: atTheOutput, writing: withNoArtifact,
			breach: breachOfNothingSaid, alone: func(string) emitters.EmitterOutput { return emitters.EmitterOutput{} }},
	}
}

// fileNameTooLong is a file name of one byte more than manifest.MaxFileNameBytes.
var fileNameTooLong = strings.Repeat("a", manifest.MaxFileNameBytes+1)

// pathCheck returns a check of the paths pass, broken by the last of paths,
// each put under the directory alone is handed.
func pathCheck(name string, breach func(emitters.EmitterOutput, int) (string, bool), paths ...string) orderCheck {
	alone := func(directory string) emitters.EmitterOutput {
		under := make([]string, 0, len(paths))
		for _, artifactPath := range paths {
			under = append(under, directory+"/"+artifactPath)
		}
		return emitters.EmitterOutput{Artifacts: artifactsAt(under...)}
	}
	return orderCheck{name: name, pass: pathsPass, unit: atAnArtifact, writing: besideAnArtifact, alone: alone, breach: breach}
}

// headerCheck returns a check of the headers pass, broken by one artifact
// placing its marker at placement and holding content.
func headerCheck(name string, breach func(emitters.EmitterOutput, int) (string, bool),
	placement emitters.HeaderPlacement, content string,
) orderCheck {
	alone := func(directory string) emitters.EmitterOutput {
		return emitters.EmitterOutput{Artifacts: []emitters.Artifact{
			{Path: directory + "/x.go", Content: []byte(content), Header: placement},
		}}
	}
	return orderCheck{name: name, pass: headersPass, unit: atAnArtifact, writing: besideAnArtifact, alone: alone, breach: breach}
}

// findingCheck returns a check of checkPass broken at a finding.
func findingCheck(name string, checkPass pass, where writing, breach func(emitters.EmitterOutput, int) (string, bool),
	alone func(string) emitters.EmitterOutput,
) orderCheck {
	return orderCheck{name: name, pass: checkPass, unit: atAFinding, writing: where, alone: alone, breach: breach}
}

// sayingOne returns an output of no artifact and one finding, a warning at
// source 0 with change applied.
func sayingOne(change func(*ir.Diagnostic)) func(string) emitters.EmitterOutput {
	return func(string) emitters.EmitterOutput {
		diag := warningAtTheSource()
		change(&diag)
		return emitters.EmitterOutput{Diagnostics: []ir.Diagnostic{diag}}
	}
}

// noArtifactsBesideOne returns an output of one artifact under directory and
// the no-artifacts warning.
func noArtifactsBesideOne(directory string) emitters.EmitterOutput {
	return emitters.EmitterOutput{
		Artifacts:   artifactsAt(directory + "/x.go"),
		Diagnostics: []ir.Diagnostic{noArtifactsAt(ir.SeverityWarning)},
	}
}

// pathOf returns the path of output's artifact at item, and false where it
// has none there.
func pathOf(output emitters.EmitterOutput, item int) (string, bool) {
	if item < 0 || item >= len(output.Artifacts) {
		return "", false
	}
	return output.Artifacts[item].Path, true
}

// breachOfByteOrder returns the words of the breach of output's artifact at
// item where its path sorts before the one before it.
func breachOfByteOrder(output emitters.EmitterOutput, item int) (string, bool) {
	artifactPath, found := pathOf(output, item)
	if !found || item == 0 || artifactPath >= output.Artifacts[item-1].Path {
		return "", false
	}
	return atPath(item, artifactPath) + "sorts before the path of the artifact before it", true
}

// breachOfCheckPath returns the words of the breach of output's artifact at
// item where manifest.CheckPath refuses its path.
func breachOfCheckPath(output emitters.EmitterOutput, item int) (string, bool) {
	artifactPath, found := pathOf(output, item)
	if !found {
		return "", false
	}
	if err := manifest.CheckPath(artifactPath); err != nil {
		return atPath(item, artifactPath) + err.Error(), true
	}
	return "", false
}

// breachOfPortable returns the words of the breach of output's artifact at
// item where pathfold.Portable refuses a segment of its path, the first.
func breachOfPortable(output emitters.EmitterOutput, item int) (string, bool) {
	artifactPath, found := pathOf(output, item)
	if !found {
		return "", false
	}
	for index, segment := range strings.Split(artifactPath, "/") {
		if err := pathfold.Portable(segment); err != nil {
			return atSegment(item, artifactPath, index, segment) + err.Error(), true
		}
	}
	return "", false
}

// folded returns segments folded one at a time and joined by "/", which is
// how the tree compares a path's segments with those placed before.
func folded(segments []string) string {
	foldedSegments := make([]string, 0, len(segments))
	for _, segment := range segments {
		foldedSegments = append(foldedSegments, pathfold.Fold(segment))
	}
	return strings.Join(foldedSegments, "/")
}

// placedAt returns the segments of the first of earlier, the paths before
// one, whose own segments fold as segments do for as many, and false where
// none does: what the tree holds where that path's segments lead.
func placedAt(earlier []emitters.Artifact, segments []string) ([]string, bool) {
	key := folded(segments)
	for _, artifact := range earlier {
		placed := strings.Split(artifact.Path, "/")
		if len(placed) >= len(segments) && folded(placed[:len(segments)]) == key {
			return placed, true
		}
	}
	return nil, false
}

// breachOfDirectory returns the words of the breach of output's artifact at
// item where a directory of its path is a file an earlier path placed, or a
// directory it spelled otherwise, the first such.
func breachOfDirectory(output emitters.EmitterOutput, item int) (string, bool) {
	artifactPath, found := pathOf(output, item)
	if !found {
		return "", false
	}
	segments := strings.Split(artifactPath, "/")
	for depth := 1; depth < len(segments); depth++ {
		placed, found := placedAt(output.Artifacts[:item], segments[:depth])
		if !found {
			continue
		}
		spelling := placed[depth-1]
		switch {
		case len(placed) == depth:
			return atSegment(item, artifactPath, depth-1, segments[depth-1]) +
				fmt.Sprintf("a file %s is there, where a directory must pass", emitters.QuoteBounded(spelling)), true
		case spelling != segments[depth-1]:
			return atSegment(item, artifactPath, depth-1, segments[depth-1]) +
				fmt.Sprintf("the directory is spelled %s already", emitters.QuoteBounded(spelling)), true
		}
	}
	return "", false
}

// breachOfFileNameLength returns the words of the breach of output's artifact
// at item where its file's name is longer than manifest.MaxFileNameBytes.
func breachOfFileNameLength(output emitters.EmitterOutput, item int) (string, bool) {
	artifactPath, found := pathOf(output, item)
	if !found {
		return "", false
	}
	segments := strings.Split(artifactPath, "/")
	last := len(segments) - 1
	if len(segments[last]) <= manifest.MaxFileNameBytes {
		return "", false
	}
	return atSegment(item, artifactPath, last, segments[last]) +
		fmt.Sprintf("a file name is longer than %d bytes", manifest.MaxFileNameBytes), true
}

// breachOfFileInTheTree returns the words of the breach of output's artifact
// at item where its path folds as an earlier path or a directory of one.
func breachOfFileInTheTree(output emitters.EmitterOutput, item int) (string, bool) {
	artifactPath, found := pathOf(output, item)
	if !found {
		return "", false
	}
	segments := strings.Split(artifactPath, "/")
	placed, found := placedAt(output.Artifacts[:item], segments)
	if !found {
		return "", false
	}
	last := len(segments) - 1
	what := "a directory"
	if len(placed) == len(segments) {
		what = "a file"
	}
	return atSegment(item, artifactPath, last, segments[last]) +
		fmt.Sprintf("%s %s is already there", what, emitters.QuoteBounded(placed[last])), true
}

// atHeader returns the words a breach of output's artifact at item opens with
// where its header breaks a rule.
func atHeader(output emitters.EmitterOutput, item int) string {
	artifact := output.Artifacts[item]
	return atPath(item, artifact.Path) + "header " + emitters.QuoteBounded(string(artifact.Header)) + ": "
}

// breachOfPlacement returns the words of the breach of output's artifact at
// item where its Header is none of the three placements.
func breachOfPlacement(output emitters.EmitterOutput, item int) (string, bool) {
	if _, found := pathOf(output, item); !found {
		return "", false
	}
	switch output.Artifacts[item].Header {
	case emitters.HeaderFirstLine, emitters.HeaderSecondLine, emitters.HeaderNone:
		return "", false
	default:
		return atHeader(output, item) + notAPlacement, true
	}
}

// breachOfMarker returns the words of the breach of output's artifact at item
// where the line its Header names lacks the marker within latestMarkerEnd.
func breachOfMarker(output emitters.EmitterOutput, item int) (string, bool) {
	if _, found := pathOf(output, item); !found {
		return "", false
	}
	artifact := output.Artifacts[item]
	if artifact.Header != emitters.HeaderFirstLine && artifact.Header != emitters.HeaderSecondLine {
		return "", false
	}
	if artifact.Header.Marked(artifact.Content[:min(len(artifact.Content), latestMarkerEnd)]) {
		return "", false
	}
	return atHeader(output, item) + notOnTheLine, true
}

// diagnosticOf returns output's finding at item, and false where it has none
// there.
func diagnosticOf(output emitters.EmitterOutput, item int) (ir.Diagnostic, bool) {
	if item < 0 || item >= len(output.Diagnostics) {
		return ir.Diagnostic{}, false
	}
	return output.Diagnostics[item], true
}

// breachOfVerifyFindings returns the words of the breach naming the first
// violation irverify.VerifyFindings reports of output's finding at item.
func breachOfVerifyFindings(output emitters.EmitterOutput, item int) (string, bool) {
	at := fmt.Sprintf("findings[%d]", item)
	for _, violation := range irverify.VerifyFindings(output.Diagnostics, oneSourceDocument().Sources) {
		if violation.Path == at || strings.HasPrefix(violation.Path, at+".") {
			return fmt.Sprintf("finding breaks %s at %s", violation.Code, violation.Path), true
		}
	}
	return "", false
}

// breachOfNamespace returns the words of the breach of output's finding at
// item where its code is in neither namespace the target keyed go reports in.
func breachOfNamespace(output emitters.EmitterOutput, item int) (string, bool) {
	diag, found := diagnosticOf(output, item)
	if !found || strings.HasPrefix(diag.Code, "emitters/go/") || strings.HasPrefix(diag.Code, "emitters/naming/") {
		return "", false
	}
	return fmt.Sprintf("diagnostic %d: code %s is in neither emitters/go/ nor emitters/naming/",
		item, emitters.QuoteBounded(diag.Code)), true
}

// noArtifacts is the code with which the target keyed go says a generation
// wrote nothing.
const noArtifacts = "emitters/go/no-artifacts"

// breachOfNoArtifactsBeside returns the words of the breach of output's
// finding at item where it is coded no-artifacts beside an artifact.
func breachOfNoArtifactsBeside(output emitters.EmitterOutput, item int) (string, bool) {
	diag, found := diagnosticOf(output, item)
	if !found || len(output.Artifacts) == 0 || diag.Code != noArtifacts {
		return "", false
	}
	return fmt.Sprintf("diagnostic %d is coded %s, but a generation wrote an artifact", item, noArtifacts), true
}

// breachOfNoArtifactsWarning returns the words of the breach of output's
// finding at item where, with no artifact, it is coded no-artifacts and is
// no warning.
func breachOfNoArtifactsWarning(output emitters.EmitterOutput, item int) (string, bool) {
	diag, found := diagnosticOf(output, item)
	if !found || len(output.Artifacts) > 0 || diag.Code != noArtifacts || diag.Severity == ir.SeverityWarning {
		return "", false
	}
	return fmt.Sprintf("diagnostic %d is coded %s at %s, where that code is a warning", item, noArtifacts, diag.Severity), true
}

// breachOfNothingSaid returns the words of the breach of output where it
// holds no artifact and says nothing of why.
func breachOfNothingSaid(output emitters.EmitterOutput, _ int) (string, bool) {
	warned := slices.ContainsFunc(output.Diagnostics, func(diag ir.Diagnostic) bool {
		return diag.Code == noArtifacts && diag.Severity == ir.SeverityWarning
	})
	if len(output.Artifacts) > 0 || warned || ir.HasError(output.Diagnostics) {
		return "", false
	}
	return "no artifact was written, and neither an error nor a warning coded " + noArtifacts + " says why", true
}

// arrangement is how an output breaks two checks: both at one artifact or
// one finding, or in one output where one is broken at something else, or
// the later check at an earlier artifact or finding than the earlier.
type arrangement string

const (
	together   arrangement = "together"
	laterFirst arrangement = "the later first"
)

// arrangements returns each arrangement the order tells apart for two checks:
// both broken together, and, where both are broken at an artifact or both at
// a finding, the later broken first.
func arrangements(earlier, later orderCheck) []arrangement {
	if earlier.unit == later.unit && earlier.unit != atTheOutput {
		return []arrangement{together, laterFirst}
	}
	return []arrangement{together}
}

// namesTheLater reports whether Generate names the later of two checks the
// arrangement breaks: only where the later is broken at an earlier artifact
// in a pass holding each artifact to all its checks before the next.
func namesTheLater(earlier, later orderCheck, how arrangement) bool {
	return how == laterFirst && earlier.pass == later.pass && earlier.pass.readsEachArtifactWhole()
}

// pairKey is two checks, the earlier in Generate's order first, and how an
// output breaks them.
type pairKey struct {
	earlier, later string
	how            arrangement
}

// pairRow is an output breaking two checks, with the artifact or finding at
// which it breaks each.
type pairRow struct {
	output             emitters.EmitterOutput
	earlierAt, laterAt int
}

// lastItem returns the index of output's last artifact or last finding, as
// unit names; a check at the output reads none.
func lastItem(what unit, output emitters.EmitterOutput) int {
	switch what {
	case atAnArtifact:
		return len(output.Artifacts) - 1
	case atAFinding:
		return len(output.Diagnostics) - 1
	default:
		return 0
	}
}

// composed returns an output breaking earlier and later as how says, built
// from each check's output alone, and false where no rule here builds one.
// The later first puts the later's output under a, then the earlier's under
// b; together joins the artifacts breaking a path check to the header or the
// findings breaking the later; a check at the output is broken by the
// earlier's output alone. Two path checks or two finding checks broken
// together need a row of pairsWritten.
func composed(earlier, later orderCheck, how arrangement) (pairRow, bool) {
	switch {
	case how == laterFirst:
		first, second := later.alone("a"), earlier.alone("b")
		output := emitters.EmitterOutput{
			Artifacts:   slices.Concat(first.Artifacts, second.Artifacts),
			Diagnostics: slices.Concat(first.Diagnostics, second.Diagnostics),
		}
		return pairRow{output: output, earlierAt: lastItem(earlier.unit, output), laterAt: lastItem(later.unit, first)}, true
	case later.unit == atTheOutput:
		output := earlier.alone("b")
		return pairRow{output: output, earlierAt: lastItem(earlier.unit, output)}, true
	case earlier.unit == atAnArtifact && later.unit == atAFinding:
		output := emitters.EmitterOutput{Artifacts: earlier.alone("b").Artifacts, Diagnostics: later.alone("a").Diagnostics}
		return pairRow{output: output, earlierAt: lastItem(atAnArtifact, output), laterAt: lastItem(atAFinding, output)}, true
	case earlier.pass == pathsPass && later.pass == headersPass:
		output := earlier.alone("b")
		item := lastItem(atAnArtifact, output)
		header := later.alone("a").Artifacts[0]
		output.Artifacts[item].Header, output.Artifacts[item].Content = header.Header, header.Content
		return pairRow{output: output, earlierAt: item, laterAt: item}, true
	default:
		return pairRow{}, false
	}
}

// pairsWritten returns an output breaking each two path checks at one
// artifact, and each two finding checks at one finding, which no rule of
// composed builds.
func pairsWritten() map[pairKey]pairRow {
	at := func(item int, paths ...string) pairRow {
		return pairRow{output: emitters.EmitterOutput{Artifacts: artifactsAt(paths...)}, earlierAt: item, laterAt: item}
	}
	saying := func(artifacts []emitters.Artifact, diag ir.Diagnostic) pairRow {
		return pairRow{output: emitters.EmitterOutput{Artifacts: artifacts, Diagnostics: []ir.Diagnostic{diag}}}
	}
	fatal := func(code string) ir.Diagnostic {
		diag := warningAtTheSource()
		diag.Severity, diag.Code = "fatal", code
		return diag
	}
	kelvin, fits := "\u212A", strings.Repeat("a", manifest.MaxFileNameBytes-1)
	return map[pairKey]pairRow{
		{byteOrderCheck, lexicalCheck, together}:            at(1, "b", "a//c"),
		{byteOrderCheck, portableCheck, together}:           at(1, "b", "a."),
		{byteOrderCheck, directoryCheck, together}:          at(2, "a", "b", "A/x"),
		{byteOrderCheck, fileNameLengthCheck, together}:     at(1, "b", "a"+fileNameTooLong),
		{byteOrderCheck, fileInTheTreeCheck, together}:      at(2, "a", "b", "A"),
		{lexicalCheck, portableCheck, together}:             at(0, "a./b//c"),
		{lexicalCheck, directoryCheck, together}:            at(1, "A", "a//b"),
		{lexicalCheck, fileNameLengthCheck, together}:       at(0, "x//"+fileNameTooLong),
		{portableCheck, directoryCheck, together}:           at(1, "A", "a/b."),
		{portableCheck, fileNameLengthCheck, together}:      at(0, "a./"+fileNameTooLong),
		{portableCheck, fileInTheTreeCheck, together}:       at(1, "\uFFFD", "\xff"),
		{directoryCheck, fileNameLengthCheck, together}:     at(1, "A", "a/"+fileNameTooLong),
		{directoryCheck, fileInTheTreeCheck, together}:      at(1, "Models/x", "models/X"),
		{fileNameLengthCheck, fileInTheTreeCheck, together}: at(1, "k"+fits, kelvin+fits),
		{verifyFindingsCheck, namespaceCheck, together}:     saying(artifactsAt("x.go"), fatal("openapi/x")),
		{verifyFindingsCheck, besideCheck, together}:        saying(artifactsAt("x.go"), fatal(noArtifacts)),
		{verifyFindingsCheck, warningCheck, together}:       saying(nil, fatal(noArtifacts)),
	}
}

// pairsThatCannotMeet returns why no output breaks each two checks as the
// key says, beyond those one only beside an artifact and the other only where
// none is written break, which cannotMeet reads.
func pairsThatCannotMeet() map[pairKey]string {
	const codedInTheNamespace = "a finding coded no-artifacts is coded in the target's namespace"
	return map[pairKey]string{
		{lexicalCheck, fileInTheTreeCheck, together}: `a path manifest.CheckPath refuses holds a "\", an empty, "." ` +
			`or ".." segment, or a first segment folding to a reserved name, and so folds as no path admitted before it`,
		{placementCheck, markerCheck, together}:  "a header outside the placements names no line to hold the marker",
		{namespaceCheck, besideCheck, together}:  codedInTheNamespace,
		{namespaceCheck, warningCheck, together}: codedInTheNamespace,
	}
}

// cannotMeet returns why no output breaks earlier and later where one is
// broken only beside an artifact and the other only where none is written.
func cannotMeet(earlier, later orderCheck) (string, bool) {
	if earlier.writing == eitherWay || later.writing == eitherWay || earlier.writing == later.writing {
		return "", false
	}
	return fmt.Sprintf("one of %s and %s is broken only beside an artifact, the other only where none is written",
		earlier.name, later.name), true
}

// TestGenerate_NamesEachCheckAlone holds each check of generateChecks to the
// words of its breach, on the output breaking it alone, so the words a pair
// asserts absent are words Generate writes.
func TestGenerate_NamesEachCheckAlone(t *testing.T) {
	t.Parallel()
	for _, check := range generateChecks() {
		t.Run(check.name, func(t *testing.T) {
			t.Parallel()
			output := check.alone("d")
			words, broken := check.breach(output, lastItem(check.unit, output))
			require.Truef(t, broken, "the output alone breaks no %s", check.name)

			generation, err := boundOf(t, stubGenerator{configuration: firstVersion, output: output}).Generate(
				t.Context(), inputOf(t, oneSourceDocument()))

			assertBreach(t, generation, err, words)
		})
	}
}

// TestGenerate_NamesTheFirstBreachOfEveryTwoChecks holds Generate to the
// order docs/emitters/contract/emitter.md#the-checked-calls gives, over every
// two of its checks and each arrangement the order tells apart: both broken
// together, which names the earlier, and the later at an earlier artifact or
// finding, which names the later only within the paths or the headers. Each
// arrangement has an output composed or written, or a reason none exists, so
// a check added to generateChecks fails here until each of its pairs is
// settled. Each output breaks both checks where its row says.
func TestGenerate_NamesTheFirstBreachOfEveryTwoChecks(t *testing.T) {
	t.Parallel()
	checks := generateChecks()
	written, reasons := pairsWritten(), pairsThatCannotMeet()
	listed := 0
	for index, earlier := range checks {
		for _, later := range checks[index+1:] {
			for _, how := range arrangements(earlier, later) {
				key := pairKey{earlier: earlier.name, later: later.name, how: how}
				_, reasoned := reasons[key]
				row, wrote := written[key]
				listed += boolCount(reasoned) + boolCount(wrote)
				_, readable := cannotMeet(earlier, later)
				composedRow, composes := composed(earlier, later, how)
				switch {
				case boolCount(reasoned)+boolCount(readable)+boolCount(wrote) > 1:
					t.Errorf("%s before %s, %s: settled twice", earlier.name, later.name, how)
				case reasoned || readable:
				case wrote && composes:
					t.Errorf("%s before %s, %s: written, though composed", earlier.name, later.name, how)
				case wrote:
					assertNamesTheFirstBreach(t, earlier, later, how, row)
				case composes:
					assertNamesTheFirstBreach(t, earlier, later, how, composedRow)
				default:
					t.Errorf("%s before %s, %s: no output and no reason none exists", earlier.name, later.name, how)
				}
			}
		}
	}
	assert.Equal(t, len(written)+len(reasons), listed, "a row or a reason names no two checks in their order")
}

// boolCount returns 1 for true and 0 for false.
func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}

// assertNamesTheFirstBreach asserts row breaks earlier and later where it
// says, and that Generate names the breach of the one the order names first.
func assertNamesTheFirstBreach(t *testing.T, earlier, later orderCheck, how arrangement, row pairRow) {
	t.Helper()
	t.Run(fmt.Sprintf("%s before %s, %s", earlier.name, later.name, how), func(t *testing.T) {
		t.Parallel()
		named, other, namedAt, otherAt := earlier, later, row.earlierAt, row.laterAt
		if namesTheLater(earlier, later, how) {
			named, other, namedAt, otherAt = later, earlier, row.laterAt, row.earlierAt
		}
		words, broken := named.breach(row.output, namedAt)
		require.Truef(t, broken, "the output breaks %s at no %d", named.name, namedAt)
		otherWords, broken := other.breach(row.output, otherAt)
		require.Truef(t, broken, "the output breaks %s at no %d", other.name, otherAt)

		bound := boundOf(t, stubGenerator{configuration: firstVersion, output: row.output})
		generation, err := bound.Generate(t.Context(), inputOf(t, oneSourceDocument()))

		assertBreach(t, generation, err, words)
		assert.NotContains(t, err.Error(), otherWords, "the breach named is not the first")
	})
}

// oneCheckTwice is an output breaking one check at two artifacts, segments or
// findings, with the words of the breach Generate names, and an output
// breaking it at the other alone, with the words of that breach.
type oneCheckTwice struct {
	both, otherAlone emitters.EmitterOutput
	name             string
	named, other     string
}

// breachesOfOneCheck returns, for each check that reads several artifacts,
// segments or findings, an output breaking it at two: Generate names the
// first, and of irverify's violations the first it reports, by code and then
// by path compared as text.
func breachesOfOneCheck() []oneCheckTwice {
	headers := func(first emitters.HeaderPlacement) emitters.EmitterOutput {
		output := petOutput()
		output.Artifacts = append(output.Artifacts,
			emitters.Artifact{Path: "z1.go", Content: []byte(goHeader), Header: first},
			emitters.Artifact{Path: "z2.go", Content: []byte("package x\n"), Header: emitters.HeaderFirstLine})
		return output
	}
	fatal := func(diag *ir.Diagnostic) { diag.Severity = "fatal" }
	unchanged := func(*ir.Diagnostic) {}
	codedAs := func(code string) func(*ir.Diagnostic) { return func(diag *ir.Diagnostic) { diag.Code = code } }
	saying := func(diags ...ir.Diagnostic) emitters.EmitterOutput { return emitters.EmitterOutput{Diagnostics: diags} }
	fatalAt := func(indexes ...int) emitters.EmitterOutput {
		changes := slices.Repeat([]func(*ir.Diagnostic){unchanged}, slices.Max(indexes))
		for _, index := range indexes {
			changes[index-1] = fatal
		}
		return petOutputWith(changes...)
	}
	return []oneCheckTwice{
		{name: "two segments pathfold.Portable refuses",
			both: emitters.EmitterOutput{Artifacts: artifactsAt("a./b.")}, named: `segment 0 "a."`,
			otherAlone: emitters.EmitterOutput{Artifacts: artifactsAt("a/b.")}, other: `segment 1 "b."`},
		{name: "two directories the tree refuses",
			both:       emitters.EmitterOutput{Artifacts: artifactsAt("Models/a", "models/a/y")},
			named:      `segment 0 "models": the directory is spelled "Models" already`,
			otherAlone: emitters.EmitterOutput{Artifacts: artifactsAt("Models/a", "Models/a/y")},
			other:      `segment 1 "a": a file "a" is there`},
		{name: "two artifacts whose headers break",
			both: headers(""), named: `artifact 1 path "z1.go"`,
			otherAlone: headers(emitters.HeaderNone), other: `artifact 2 path "z2.go"`},
		{name: "two findings irverify refuses by one rule",
			both: fatalAt(1, 2), named: "ir/unknown-severity at findings[1].Severity",
			otherAlone: fatalAt(2), other: "findings[2]"},
		{name: "two findings irverify refuses by one rule, the tenth before the second as text",
			both: fatalAt(2, 10), named: "ir/unknown-severity at findings[10].Severity",
			otherAlone: fatalAt(2), other: "at findings[2].Severity"},
		{name: "two codes outside the namespaces",
			both: petOutputWith(codedAs("openapi/x"), codedAs("graphql/y")), named: `diagnostic 1: code "openapi/x"`,
			otherAlone: petOutputWith(unchanged, codedAs("graphql/y")), other: `code "graphql/y"`},
		{name: "two no-artifacts findings beside an artifact",
			both: petOutputWith(codedAs(noArtifacts), codedAs(noArtifacts)), named: "diagnostic 1 is coded " + noArtifacts,
			otherAlone: petOutputWith(unchanged, codedAs(noArtifacts)), other: "diagnostic 2 is coded"},
		{name: "two no-artifacts findings that are no warning",
			both:       saying(noArtifactsAt(ir.SeverityInfo), noArtifactsAt(ir.SeverityError)),
			named:      "diagnostic 0 is coded " + noArtifacts + " at info",
			otherAlone: saying(noArtifactsAt(ir.SeverityWarning), noArtifactsAt(ir.SeverityError)),
			other:      "diagnostic 1 is coded"},
	}
}

// TestGenerate_NamesTheFirstBreachOfOneCheck holds an output breaking one
// check twice to the breach breachesOfOneCheck names, so which artifact,
// segment or finding a target hears of follows the documented order. Each
// other breach is drawn alone first, so a row naming the first is no accident
// of the other never firing.
func TestGenerate_NamesTheFirstBreachOfOneCheck(t *testing.T) {
	t.Parallel()
	for _, tc := range breachesOfOneCheck() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			input := inputOf(t, oneSourceDocument())
			_, alone := boundOf(t, stubGenerator{configuration: firstVersion, output: tc.otherAlone}).Generate(t.Context(), input)
			require.ErrorIs(t, alone, emitters.ErrContract, "the other breach alone is no breach")
			require.ErrorContains(t, alone, tc.other)

			generation, err := boundOf(t, stubGenerator{configuration: firstVersion, output: tc.both}).Generate(t.Context(), input)

			assertBreach(t, generation, err, tc.named)
			assert.NotContains(t, err.Error(), tc.other, "the breach named is not the first")
		})
	}
}
