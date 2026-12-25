// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/ir"
)

// testTarget is the key every generation here is of.
const testTarget emitters.TargetKey = "go"

// inputs is what every generation here was built from.
var inputs = manifest.Inputs{Doc: "doc", Plan: "plan", Emitter: "morphic devel go1.27", Config: "config"}

// testRoot is the output root every plan over a memory volume is made under.
const testRoot = "/sdk"

// volumes names each kind of memory volume, joining names that fold alike or
// none.
var volumes = []struct {
	name  string
	joins bool
}{{name: "joins none", joins: false}, {name: "joins names folding alike", joins: true}}

// marked returns body as a generated file holding the marker on its first
// line.
func marked(body string) string { return "// " + emitters.GeneratedMarker + "\n" + body }

// markedAtTheHeadsEnd returns a first line holding the marker as its last
// bytes, the line padded so the marker ends past bytes after the
// emitters.MaxHeaderBytes a plan reads of a file's start.
func markedAtTheHeadsEnd(past int) string {
	line := "// " + emitters.GeneratedMarker
	return strings.Repeat("x", emitters.MaxHeaderBytes-len(line)+past) + line
}

// generationHolding returns a generation of testTarget holding each path of files at
// its content, marked on its first line, but those plain names, which hold
// no marker, and, of no file, warning that there is none.
func generationHolding(files map[string]string, plain ...string) emitters.Generation {
	held := emitters.Generation{Target: testTarget, Configuration: emitters.Configuration{Version: 1, Canonical: "{}"}}
	for _, artifactPath := range slices.Sorted(maps.Keys(files)) {
		artifact := emitters.Artifact{Path: artifactPath, Content: []byte(marked(files[artifactPath])), Header: emitters.HeaderFirstLine}
		if slices.Contains(plain, artifactPath) {
			artifact = emitters.Artifact{Path: artifactPath, Content: []byte(files[artifactPath]), Header: emitters.HeaderNone}
		}
		held.Artifacts = append(held.Artifacts, artifact)
	}
	return sayingWhyEmpty(held)
}

// sayingWhyEmpty returns held, warning that there is no artifact where it holds
// none, as the contract asks.
func sayingWhyEmpty(held emitters.Generation) emitters.Generation {
	if len(held.Artifacts) == 0 {
		held.Diagnostics = []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityWarning, "emitters/"+string(testTarget)+"/no-artifacts",
			"the document declares nothing", ir.Provenance{Source: ir.NoSource})}
	}
	return held
}

// manifestOf returns the manifest of testTarget recording each path at the
// digest of its content.
func manifestOf(t *testing.T, files map[string]string) string {
	t.Helper()
	recorded := manifest.Manifest{Schema: manifest.Schema, Target: string(testTarget), Options: 1, Inputs: inputs}
	for _, trackedPath := range slices.Sorted(maps.Keys(files)) {
		recorded.Files = append(recorded.Files, manifest.File{Path: trackedPath, Digest: manifest.Digest([]byte(files[trackedPath]))})
	}
	raw, err := manifest.Encode(recorded)
	require.NoError(t, err)
	return string(raw)
}

// pendingOf returns a pending manifest of testTarget recording each path at the
// digests of its contents.
func pendingOf(t *testing.T, known map[string][]string) string {
	t.Helper()
	pending := manifest.Pending{Schema: manifest.Schema, Target: string(testTarget), Known: make(map[string][]string)}
	for trackedPath, contents := range known {
		for _, content := range contents {
			pending.Known[trackedPath] = append(pending.Known[trackedPath], manifest.Digest([]byte(content)))
		}
	}
	raw, err := manifest.EncodePending(pending)
	require.NoError(t, err)
	return string(raw)
}

// planOn plans held over memory, failing t on a Go error, and holds each finding
// to its severity.
func planOn(t *testing.T, memory *fakeMemoryVolume, held emitters.Generation) (artifacts.Description, []ir.Diagnostic) {
	t.Helper()
	planned, findings, err := artifacts.PlanOn(t.Context(), memory.opener(), testRoot, held, inputs)
	require.NoError(t, err)
	assertSeverities(t, findings)
	return artifacts.Describe(planned), findings
}

// writtenPaths returns the paths a plan writes.
func writtenPaths(described artifacts.Description) []string {
	paths := make([]string, 0, len(described.Writes))
	for _, write := range described.Writes {
		paths = append(paths, write.Path)
	}
	return paths
}

// assertSeverities holds each finding to the severity its code is documented at
// (docs/emitters/write-integrate.md): a threshold and a report's floor read it.
func assertSeverities(t *testing.T, findings []ir.Diagnostic) {
	t.Helper()
	for _, finding := range findings {
		severity := ir.SeverityError
		switch finding.Code {
		case artifacts.CodeFirstGeneration:
			severity = ir.SeverityInfo
		case artifacts.CodeFileEdited:
			severity = ir.SeverityWarning
		}
		assert.Equal(t, severity, finding.Severity, finding.Code)
	}
}

// placed returns each finding as its code and the path its message names
// first, or its code alone for a first generation, which names the root.
func placed(findings []ir.Diagnostic) []string {
	var found []string
	for _, finding := range findings {
		if finding.Code == artifacts.CodeFirstGeneration {
			found = append(found, finding.Code)
			continue
		}
		quoted, err := strconv.QuotedPrefix(finding.Message[strings.IndexByte(finding.Message, '"'):])
		if err != nil {
			found = append(found, finding.Code+" "+finding.Message)
			continue
		}
		named, err := strconv.Unquote(quoted)
		if err != nil {
			named = quoted
		}
		found = append(found, finding.Code+" "+named)
	}
	return found
}

// manifestFiles returns the entries of the encoded manifest raw, each path at
// its digest.
func manifestFiles(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	decoded, err := manifest.Decode(raw)
	require.NoError(t, err)
	files := make(map[string]string, len(decoded.Files))
	for _, file := range decoded.Files {
		files[file.Path] = file.Digest
	}
	return files
}

// digestOf returns the digest content takes.
func digestOf(content string) string { return manifest.Digest([]byte(content)) }
