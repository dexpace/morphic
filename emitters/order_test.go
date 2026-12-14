// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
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

// step is one of the steps Generate holds an output to, in the order they run
// (docs/emitters/contract/emitter.md#the-checked-calls). The contract orders
// breaches by step, but Generate reads the paths and then the headers an
// artifact at a time, so there the earlier artifact's breach is named; which
// of one step's rules it names is the step's own.
type step int

const (
	byteOrderStep step = iota
	checkPathStep
	portableStep
	treeStep
	placementStep
	markerStep
	findingsStep
	somethingSaidStep
)

// pass returns the part of Generate's checks that runs s, each reading all it
// checks before the next reads anything: the paths, the headers, the findings
// and whether the output says something, in that order.
func (s step) pass() int {
	return [...]int{
		byteOrderStep: 0, checkPathStep: 0, portableStep: 0, treeStep: 0,
		placementStep: 1, markerStep: 1, findingsStep: 2, somethingSaidStep: 3,
	}[s]
}

// byArtifact reports whether s's pass takes an artifact through each of its
// steps before reading the next: the paths and the headers do.
func (s step) byArtifact() bool {
	return s.pass() <= placementStep.pass()
}

// unit is what an entry is broken at: one artifact, one finding, or the
// output as a whole.
type unit int

const (
	atAnArtifact unit = iota
	atAFinding
	atTheOutput
)

// writing is whether an entry can be broken beside an artifact, where no
// artifact is written, or either way.
type writing int

const (
	eitherWay writing = iota
	besideAnArtifact
	withNoArtifact
)

// The rules Generate holds an output to, each a refusal of its own code or a
// call to a check of another package it reports as one.
const (
	byteOrderRule        = "byte order"
	checkPathRule        = "manifest.CheckPath"
	portableRule         = "pathfold.Portable"
	directoryAtAFileRule = "a directory where a file is"
	directorySpelledRule = "a directory spelled otherwise"
	fileNameLengthRule   = "a file name's length"
	fileAtAFileRule      = "a file where a file is"
	fileAtADirectoryRule = "a file where a directory is"
	placementRule        = "the header's placement"
	markerRule           = "the header's marker"
	verifyFindingsRule   = "irverify.VerifyFindings"
	namespaceRule        = "the code's namespace"
	codeNameRule         = "the code's name"
	besideRule           = "no-artifacts beside an artifact"
	warningRule          = "no-artifacts as a warning"
	somethingSaidRule    = "something said"
)

// breachReader returns the words of the breach of an entry by output at item,
// and false where output does not break it there. An entry of the output
// reads no item.
type breachReader func(output emitters.EmitterOutput, item int) (string, bool)

// orderEntry is one rule Generate holds an output to: the step it runs in,
// what it is broken at, where it can be broken, the error texts it refuses
// with and the calls of another package it reports, as refusalsReached reads
// them, an output breaking it at its last artifact or finding, or whole, with
// each path under a directory, and the words of its breach.
type orderEntry struct {
	alone    func(directory string) emitters.EmitterOutput
	breach   breachReader
	name     string
	refusals []string
	calls    []string
	step     step
	unit     unit
	writing  writing
}

// refusing returns entry with the texts of the errors it refuses with.
func (entry orderEntry) refusing(refusals ...string) orderEntry {
	entry.refusals = refusals
	return entry
}

// calling returns entry with the calls of another package it reports.
func (entry orderEntry) calling(calls ...string) orderEntry {
	entry.calls = calls
	return entry
}

// generateEntries returns an entry for each error Generate's own code refuses
// an output with, and for each check of another package it calls, in the order
// of their steps. That is what makes it complete, and what
// TestGenerate_EveryRefusalHasAnEntry holds it to, so a refusal added to
// Generate's checks needs an entry naming its step.
func generateEntries() []orderEntry {
	fatal := func(diag *ir.Diagnostic) { diag.Severity = "fatal" }
	codedAs := func(code string) func(*ir.Diagnostic) { return func(diag *ir.Diagnostic) { diag.Code = code } }
	atInfo := func(diag *ir.Diagnostic) { *diag = noArtifactsAt(ir.SeverityInfo) }
	return []orderEntry{
		atArtifacts(byteOrderRule, byteOrderStep, pathsUnder("b", "a"), breachOfByteOrder).
			refusing("sorts before the path of the artifact before it"),
		atArtifacts(checkPathRule, checkPathStep, pathsUnder("x//y"), breachOfCheckPath).calling("manifest.CheckPath"),
		atArtifacts(portableRule, portableStep, pathsUnder("x."), breachOfPortable).calling("pathfold.Portable"),
		atArtifacts(directoryAtAFileRule, treeStep, pathsUnder("A", "a/x"), treeRule(directoryAtAFileRule)).
			refusing("a file %s is there, where a directory must pass"),
		atArtifacts(directorySpelledRule, treeStep, pathsUnder("A/x", "a/y"), treeRule(directorySpelledRule)).
			refusing("the directory is spelled %s already"),
		atArtifacts(fileNameLengthRule, treeStep, pathsUnder(fileNameTooLong), treeRule(fileNameLengthRule)).
			refusing("a file name is longer than %d bytes"),
		atArtifacts(fileAtAFileRule, treeStep, pathsUnder("c", "c"), treeRule(fileAtAFileRule)).
			refusing("a file %s is already there"),
		atArtifacts(fileAtADirectoryRule, treeStep, pathsUnder("A/x", "a"), treeRule(fileAtADirectoryRule)).
			refusing("a directory %s is already there"),
		atArtifacts(placementRule, placementStep, headerUnder("top", goHeader), breachOfPlacement).refusing(notAPlacement),
		atArtifacts(markerRule, markerStep, headerUnder(emitters.HeaderFirstLine, "package x\n"), breachOfMarker).
			refusing("the line does not hold %s within the first %d bytes"),
		atFindings(verifyFindingsRule, findingsStep, eitherWay, sayingOne(fatal), breachOfVerifyFindings).
			calling("irverify.VerifyFindings").refusing("finding breaks %s at %s"),
		atFindings(namespaceRule, findingsStep, eitherWay, sayingOne(codedAs("openapi/x")), breachOfNamespace).
			refusing("code %s is in neither emitters/%s/ nor emitters/%s/"),
		atFindings(codeNameRule, findingsStep, eitherWay, sayingOne(codedAs("emitters/go/a/b")), breachOfCodeName).
			refusing(`segment "" is empty`, `segment %s holds %s, which is no lowercase ASCII letter, digit or "-"`,
				`segment %s begins with "-", not a letter or a digit`),
		atFindings(besideRule, somethingSaidStep, besideAnArtifact, noArtifactsBesideOne, breachOfNoArtifactsBeside).
			refusing("diagnostic %d is coded %s, but %s"),
		atFindings(warningRule, somethingSaidStep, withNoArtifact, sayingOne(atInfo), breachOfNoArtifactsWarning).
			refusing("diagnostic %d is coded %s at %s, where that code is a warning"),
		{name: somethingSaidRule, step: somethingSaidStep, unit: atTheOutput, writing: withNoArtifact,
			alone: func(string) emitters.EmitterOutput { return emitters.EmitterOutput{} }, breach: breachOfNothingSaid,
			refusals: []string{"no artifact was written, and neither an error nor a warning coded %s says why"}},
	}
}

// atArtifacts returns an entry of a step at broken at an artifact.
func atArtifacts(name string, at step, alone func(string) emitters.EmitterOutput, breach breachReader) orderEntry {
	return orderEntry{name: name, step: at, unit: atAnArtifact, writing: besideAnArtifact, alone: alone, breach: breach}
}

// atFindings returns an entry of a step at broken at a finding.
func atFindings(name string, at step, where writing, alone func(string) emitters.EmitterOutput,
	breach breachReader,
) orderEntry {
	return orderEntry{name: name, step: at, unit: atAFinding, writing: where, alone: alone, breach: breach}
}

// fileNameTooLong is a file name of one byte more than manifest.MaxFileNameBytes.
var fileNameTooLong = strings.Repeat("a", manifest.MaxFileNameBytes+1)

// pathsUnder returns an output of an artifact at each of paths, put under the
// directory it is handed.
func pathsUnder(paths ...string) func(string) emitters.EmitterOutput {
	return func(directory string) emitters.EmitterOutput {
		under := make([]string, 0, len(paths))
		for _, artifactPath := range paths {
			under = append(under, directory+"/"+artifactPath)
		}
		return emitters.EmitterOutput{Artifacts: artifactsAt(under...)}
	}
}

// headerUnder returns an output of one artifact under the directory it is
// handed, placing its marker at placement and holding content.
func headerUnder(placement emitters.HeaderPlacement, content string) func(string) emitters.EmitterOutput {
	return func(directory string) emitters.EmitterOutput {
		return emitters.EmitterOutput{Artifacts: []emitters.Artifact{
			{Path: directory + "/x.go", Content: []byte(content), Header: placement},
		}}
	}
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

// treeRule returns the breach reader of rule, one of the tree's, which reads
// the output where the tree refuses an artifact by that rule.
func treeRule(rule string) breachReader {
	return func(output emitters.EmitterOutput, item int) (string, bool) {
		refused, words, found := treeBreach(output, item)
		return words, found && refused == rule
	}
}

// treeBreach returns which rule of the tree refuses output's artifact at item,
// against the paths before it, and the words of that breach: the first of its
// directories to meet a file or a directory spelled otherwise, then its file's
// name's length, then a file or a directory there.
func treeBreach(output emitters.EmitterOutput, item int) (string, string, bool) {
	artifactPath, found := pathOf(output, item)
	if !found {
		return "", "", false
	}
	segments, earlier := strings.Split(artifactPath, "/"), output.Artifacts[:item]
	at := func(index int, words, spelling string) string {
		return atSegment(item, artifactPath, index, segments[index]) + fmt.Sprintf(words, emitters.QuoteBounded(spelling))
	}
	for depth := 1; depth < len(segments); depth++ {
		placed, found := placedAt(earlier, segments[:depth])
		if !found {
			break
		}
		switch {
		case len(placed) == depth:
			return directoryAtAFileRule, at(depth-1, "a file %s is there, where a directory must pass", placed[depth-1]), true
		case placed[depth-1] != segments[depth-1]:
			return directorySpelledRule, at(depth-1, "the directory is spelled %s already", placed[depth-1]), true
		}
	}
	last := len(segments) - 1
	if len(segments[last]) > manifest.MaxFileNameBytes {
		return fileNameLengthRule, atSegment(item, artifactPath, last, segments[last]) +
			fmt.Sprintf("a file name is longer than %d bytes", manifest.MaxFileNameBytes), true
	}
	placed, found := placedAt(earlier, segments)
	switch {
	case !found:
		return "", "", false
	case len(placed) == len(segments):
		return fileAtAFileRule, at(last, "a file %s is already there", placed[last]), true
	default:
		return fileAtADirectoryRule, at(last, "a directory %s is already there", placed[last]), true
	}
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

// breachOfVerifyFindings returns the words of a breach naming a violation
// irverify.VerifyFindings reports of output's finding at item.
func breachOfVerifyFindings(output emitters.EmitterOutput, item int) (string, bool) {
	at := fmt.Sprintf("findings[%d]", item)
	for _, violation := range irverify.VerifyFindings(output.Diagnostics, oneSourceDocument().Sources) {
		if violation.Path == at || strings.HasPrefix(violation.Path, at+".") {
			return fmt.Sprintf("finding breaks %s at %s", violation.Code, violation.Path), true
		}
	}
	return "", false
}

// namespaceName returns what code names after the namespace the target keyed
// go reports in or relays from, and false where it is in neither.
func namespaceName(code string) (string, bool) {
	if name, found := strings.CutPrefix(code, "emitters/go/"); found {
		return name, true
	}
	return strings.CutPrefix(code, "emitters/naming/")
}

// breachOfNamespace returns the words of the breach of output's finding at
// item where its code is in neither namespace the target keyed go reports in.
func breachOfNamespace(output emitters.EmitterOutput, item int) (string, bool) {
	diag, found := diagnosticOf(output, item)
	if !found {
		return "", false
	}
	if _, inANamespace := namespaceName(diag.Code); inANamespace {
		return "", false
	}
	return fmt.Sprintf("diagnostic %d: code %s is in neither emitters/go/ nor emitters/naming/",
		item, emitters.QuoteBounded(diag.Code)), true
}

// breachOfCodeName returns the words of the breach of output's finding at item
// where its code, in a namespace the target keyed go reports in, names no one
// segment of the key grammar.
func breachOfCodeName(output emitters.EmitterOutput, item int) (string, bool) {
	diag, found := diagnosticOf(output, item)
	if !found {
		return "", false
	}
	name, inANamespace := namespaceName(diag.Code)
	if !inANamespace {
		return "", false
	}
	if err := emitters.CheckSegment(name); err != nil {
		return fmt.Sprintf("diagnostic %d: code %s: %s", item, emitters.QuoteBounded(diag.Code), err), true
	}
	return "", false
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

// arrangement is how an output breaks two entries: both at one artifact or
// one finding, or in one output where one is broken at something else; or
// each at an artifact or a finding of its own, the later's first or the
// earlier's.
type arrangement string

const (
	together     arrangement = "together"
	laterFirst   arrangement = "the later first"
	earlierFirst arrangement = "the earlier first"
)

// arrangements returns each way an output can break earlier and later that
// the order of steps tells apart: at one item and each at the first of two,
// where both are broken at an artifact or both at a finding, and in one output
// otherwise. An entry paired with itself is broken at two items.
func arrangements(earlier, later orderEntry) []arrangement {
	switch {
	case earlier.name == later.name && earlier.unit == atTheOutput:
		return nil
	case earlier.name == later.name:
		return []arrangement{earlierFirst}
	case earlier.unit != later.unit || earlier.unit == atTheOutput:
		return []arrangement{together}
	default:
		return []arrangement{together, laterFirst, earlierFirst}
	}
}

// promisedOrder returns which breach the contract has Generate name of two an
// output breaks as how says: -1 for earlier's, 1 for later's, and 0 where it
// leaves the choice to the step both run in. Passes and steps run in order,
// but the paths and the headers read an artifact at a time, so there the one
// at the earlier artifact is named.
func promisedOrder(earlier, later orderEntry, how arrangement) int {
	if byPass := cmp.Compare(earlier.step.pass(), later.step.pass()); byPass != 0 {
		return byPass
	}
	switch {
	case earlier.step.byArtifact() && how == earlierFirst:
		return -1
	case earlier.step.byArtifact() && how == laterFirst:
		return 1
	default:
		return cmp.Compare(earlier.step, later.step)
	}
}

// pairKey is two entries, the earlier in generateEntries first, and how an
// output breaks them.
type pairKey struct {
	earlier, later string
	how            arrangement
}

// pairRow is an output breaking two entries, with the artifact or finding at
// which it breaks each.
type pairRow struct {
	output             emitters.EmitterOutput
	earlierAt, laterAt int
}

// lastItem returns the index of output's last artifact or last finding, as
// what names; an entry of the output reads none.
func lastItem(what unit, output emitters.EmitterOutput) int {
	switch what {
	case atAnArtifact:
		return len(output.Artifacts) - 1
	case atAFinding:
		return len(output.Diagnostics) - 1
	case atTheOutput:
	}
	return 0
}

// composed returns an output breaking earlier and later as how says, built
// from each entry's output alone, and false where no rule here builds one.
// Where one is broken first, its output is put under a and the other's under
// b. Together, an entry of the output is broken by the earlier's output alone,
// the earlier's artifacts go beside the later's findings, and the earlier's
// last artifact takes the later's header. Two path entries or two finding
// entries broken together need a row of pairsWritten.
func composed(earlier, later orderEntry, how arrangement) (pairRow, bool) {
	switch {
	case how == earlierFirst:
		output, earlierAt, laterAt := concatenated(earlier, later)
		return pairRow{output: output, earlierAt: earlierAt, laterAt: laterAt}, true
	case how == laterFirst:
		output, laterAt, earlierAt := concatenated(later, earlier)
		return pairRow{output: output, earlierAt: earlierAt, laterAt: laterAt}, true
	case later.unit == atTheOutput:
		output := earlier.alone("b")
		return pairRow{output: output, earlierAt: lastItem(earlier.unit, output)}, true
	case earlier.unit == atAnArtifact && later.unit == atAFinding:
		output := emitters.EmitterOutput{Artifacts: earlier.alone("b").Artifacts, Diagnostics: later.alone("a").Diagnostics}
		return pairRow{output: output, earlierAt: lastItem(atAnArtifact, output), laterAt: lastItem(atAFinding, output)}, true
	case earlier.step.pass() == byteOrderStep.pass() && later.step.pass() == placementStep.pass():
		output := earlier.alone("b")
		item := lastItem(atAnArtifact, output)
		header := later.alone("a").Artifacts[0]
		output.Artifacts[item].Header, output.Artifacts[item].Content = header.Header, header.Content
		return pairRow{output: output, earlierAt: item, laterAt: item}, true
	default:
		return pairRow{}, false
	}
}

// concatenated returns first's output alone under a, then second's under b,
// and the item at which each is broken.
func concatenated(first, second orderEntry) (emitters.EmitterOutput, int, int) {
	before, after := first.alone("a"), second.alone("b")
	output := emitters.EmitterOutput{
		Artifacts:   slices.Concat(before.Artifacts, after.Artifacts),
		Diagnostics: slices.Concat(before.Diagnostics, after.Diagnostics),
	}
	return output, lastItem(first.unit, before), lastItem(second.unit, output)
}

// pairsWritten returns an output breaking each two path entries of different
// steps at one artifact, and each two finding entries of different steps at
// one finding, which no rule of composed builds.
func pairsWritten() map[pairKey]pairRow {
	at := func(item int, paths ...string) pairRow {
		return pairRow{output: emitters.EmitterOutput{Artifacts: artifactsAt(paths...)}, earlierAt: item, laterAt: item}
	}
	saying := func(artifacts []emitters.Artifact, diag ir.Diagnostic) pairRow {
		return pairRow{output: emitters.EmitterOutput{Artifacts: artifacts, Diagnostics: []ir.Diagnostic{diag}}}
	}
	fatalNoArtifacts := noArtifactsAt("fatal")
	return map[pairKey]pairRow{
		{byteOrderRule, checkPathRule, together}:        at(1, "b", "a//c"),
		{byteOrderRule, portableRule, together}:         at(1, "b", "a."),
		{byteOrderRule, directoryAtAFileRule, together}: at(2, "a", "b", "A/x"),
		{byteOrderRule, directorySpelledRule, together}: at(2, "a/x", "b", "A/y"),
		{byteOrderRule, fileNameLengthRule, together}:   at(1, "b", "a"+fileNameTooLong),
		{byteOrderRule, fileAtAFileRule, together}:      at(2, "a", "b", "A"),
		{byteOrderRule, fileAtADirectoryRule, together}: at(2, "a/x", "b", "A"),
		{checkPathRule, portableRule, together}:         at(0, "a./b//c"),
		{checkPathRule, directoryAtAFileRule, together}: at(1, "A", "a//b"),
		{checkPathRule, directorySpelledRule, together}: at(1, "A/x", "a//b"),
		{checkPathRule, fileNameLengthRule, together}:   at(0, "x//"+fileNameTooLong),
		{portableRule, directoryAtAFileRule, together}:  at(1, "A", "a/b."),
		{portableRule, directorySpelledRule, together}:  at(1, "A/x", "a/b."),
		{portableRule, fileNameLengthRule, together}:    at(0, "a./"+fileNameTooLong),
		{portableRule, fileAtAFileRule, together}:       at(1, "\uFFFD", "\xff"),
		{portableRule, fileAtADirectoryRule, together}:  at(1, "\uFFFD/x", "\xff"),
		{verifyFindingsRule, besideRule, together}:      saying(artifactsAt("x.go"), fatalNoArtifacts),
		{verifyFindingsRule, warningRule, together}:     saying(nil, fatalNoArtifacts),
	}
}

// pairsThatCannotMeet returns why no output breaks each two entries as the
// key says, beyond those one only beside an artifact and the other only where
// none is written break, which cannotMeet reads.
func pairsThatCannotMeet() map[pairKey]string {
	const refusedFoldsApart = `a path manifest.CheckPath refuses holds a "\", an empty, "." or ".." segment, ` +
		"or a first segment folding to a reserved name, so its file folds as nothing an admitted path placed"
	const codedWell = "a finding coded emitters/go/no-artifacts is coded in the target's namespace, by one segment"
	return map[pairKey]string{
		{checkPathRule, fileAtAFileRule, together}:      refusedFoldsApart,
		{checkPathRule, fileAtADirectoryRule, together}: refusedFoldsApart,
		{placementRule, markerRule, together}:           "a header outside the placements names no line to hold the marker",
		{namespaceRule, besideRule, together}:           codedWell,
		{namespaceRule, warningRule, together}:          codedWell,
		{codeNameRule, besideRule, together}:            codedWell,
		{codeNameRule, warningRule, together}:           codedWell,
	}
}

// cannotMeet reports whether no output breaks earlier and later, one broken
// only beside an artifact and the other only where none is written.
func cannotMeet(earlier, later orderEntry) bool {
	return earlier.writing != eitherWay && later.writing != eitherWay && earlier.writing != later.writing
}

// formatPattern returns a pattern matching each text format writes, each of
// its verbs standing for any text.
func formatPattern(format string) *regexp.Regexp {
	return regexp.MustCompile(regexp.MustCompile(`%[dqsU]`).ReplaceAllLiteralString(regexp.QuoteMeta(format), ".+"))
}

// TestGenerate_NamesEachRefusalAlone holds each entry of generateEntries to
// the words of its breach on the output breaking it alone, so the words a pair
// asserts absent are words Generate writes, and to one of the errors it says
// it refuses with, so each entry is the refusal it names.
func TestGenerate_NamesEachRefusalAlone(t *testing.T) {
	t.Parallel()
	for _, entry := range generateEntries() {
		t.Run(entry.name, func(t *testing.T) {
			t.Parallel()
			output := entry.alone("d")
			words, broken := entry.breach(output, lastItem(entry.unit, output))
			require.Truef(t, broken, "the output alone breaks no %s", entry.name)

			generation, err := boundOf(t, stubGenerator{configuration: firstVersion, output: output}).Generate(
				t.Context(), inputOf(t, oneSourceDocument()))

			assertBreach(t, generation, err, words)
			if len(entry.refusals) > 0 {
				assert.Truef(t, slices.ContainsFunc(entry.refusals, func(refusal string) bool {
					return formatPattern(refusal).MatchString(err.Error())
				}), "%s refuses by none of %q", entry.name, entry.refusals)
			}
		})
	}
}

// TestGenerate_NamesTheBreachItsStepsPutFirst holds Generate to the order the
// contract promises over every two entries of generateEntries, an entry with
// itself among them, and each arrangement the order tells apart: the earlier
// step's breach, but the earlier artifact's within the paths and within the
// headers. Where both are one step's, which is named is the step's own, and
// the pair is passed over. Each other arrangement has an output composed or
// written, or a reason none exists, and a reason or a row needed nowhere fails.
func TestGenerate_NamesTheBreachItsStepsPutFirst(t *testing.T) {
	t.Parallel()
	entries := generateEntries()
	written, reasons := pairsWritten(), pairsThatCannotMeet()
	listed := 0
	for index, earlier := range entries {
		for _, later := range entries[index:] {
			for _, how := range arrangements(earlier, later) {
				key := pairKey{earlier: earlier.name, later: later.name, how: how}
				row, wrote := written[key]
				_, reasoned := reasons[key]
				listed += boolCount(wrote) + boolCount(reasoned)
				settled, held, err := settle(earlier, later, how, row, wrote, reasoned)
				if err != nil {
					t.Errorf("%s: %v", pairName(earlier, later, how), err)
				}
				if held {
					assertNamesTheBreach(t, earlier, later, how, settled)
				}
			}
		}
	}
	assert.Equal(t, len(written)+len(reasons), listed, "a row or a reason names no two entries in their order")
}

// settle returns the output a pair is held to and true, or false where none
// is: where the contract leaves the choice to the step, no output can break
// both, or a reason says none can. It returns an error where the pair is
// settled twice, a row or a reason standing where none is needed, or not at
// all.
func settle(earlier, later orderEntry, how arrangement, row pairRow, wrote, reasoned bool) (pairRow, bool, error) {
	composedRow, composes := composed(earlier, later, how)
	leftToTheStep, apart := promisedOrder(earlier, later, how) == 0, cannotMeet(earlier, later)
	switch {
	case wrote && reasoned:
		return pairRow{}, false, errors.New("written and given a reason")
	case (wrote || reasoned) && leftToTheStep:
		return pairRow{}, false, errors.New("one step: which rule is named is the step's own, but it is settled")
	case (wrote || reasoned) && apart:
		return pairRow{}, false, errors.New("settled, though one is broken only beside an artifact, the other only with none")
	case (wrote || reasoned) && composes:
		return pairRow{}, false, errors.New("settled, though composed")
	case leftToTheStep, apart, reasoned:
		return pairRow{}, false, nil
	case wrote:
		return row, true, nil
	case composes:
		return composedRow, true, nil
	default:
		return pairRow{}, false, errors.New("no output and no reason none exists")
	}
}

// pairName returns how a subtest of two entries is named.
func pairName(earlier, later orderEntry, how arrangement) string {
	return fmt.Sprintf("%s before %s, %s", earlier.name, later.name, how)
}

// boolCount returns 1 for true and 0 for false.
func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}

// assertNamesTheBreach asserts row breaks earlier and later where it says, as
// how arranges them, and that Generate names the breach the contract orders
// first.
func assertNamesTheBreach(t *testing.T, earlier, later orderEntry, how arrangement, row pairRow) {
	t.Helper()
	t.Run(pairName(earlier, later, how), func(t *testing.T) {
		t.Parallel()
		if earlier.unit == later.unit && earlier.unit != atTheOutput {
			require.Equalf(t, how == together, row.earlierAt == row.laterAt, "the row is not %s", how)
			require.Equalf(t, how == laterFirst, row.laterAt < row.earlierAt, "the row is not %s", how)
		}
		named, other, namedAt, otherAt := earlier, later, row.earlierAt, row.laterAt
		if promisedOrder(earlier, later, how) > 0 {
			named, other, namedAt, otherAt = later, earlier, row.laterAt, row.earlierAt
		}
		words, broken := named.breach(row.output, namedAt)
		require.Truef(t, broken, "the output breaks %s at no %d", named.name, namedAt)
		otherWords, broken := other.breach(row.output, otherAt)
		require.Truef(t, broken, "the output breaks %s at no %d", other.name, otherAt)

		bound := boundOf(t, stubGenerator{configuration: firstVersion, output: row.output})
		generation, err := bound.Generate(t.Context(), inputOf(t, oneSourceDocument()))

		assertBreach(t, generation, err, words)
		assert.NotContains(t, err.Error(), otherWords, "the breach named is not the one the contract orders first")
	})
}
